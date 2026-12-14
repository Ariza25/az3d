package amazon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/compliance"
	"az3d-backend/internal/marketplacehub/config"
	"az3d-backend/internal/marketplacehub/domain"
	"github.com/google/uuid"
)

// Provider is the isolated Amazon Selling Partner API (SP-API / Listings Items API v2021-08-01) adapter.
type Provider struct {
	cfg        config.AmazonConfig
	store      domain.Store
	httpClient *http.Client
	refreshMu  sync.Mutex
}

func NewProvider(cfg config.AmazonConfig, store domain.Store, httpClient *http.Client) *Provider {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Provider{
		cfg:        cfg,
		store:      store,
		httpClient: httpClient,
	}
}

func (p *Provider) ID() domain.MarketplaceID {
	return domain.MarketplaceAmazon
}

func (p *Provider) Info(ctx context.Context, accountKey string) (domain.MarketplaceInfo, error) {
	st, err := p.AuthStatus(ctx, accountKey)
	if err != nil {
		return domain.MarketplaceInfo{}, err
	}
	return domain.MarketplaceInfo{
		ID:            domain.MarketplaceAmazon,
		Name:          "Amazon (SP-API v2021-08-01)",
		Status:        "active",
		Configured:    st.Configured,
		Authenticated: st.Authenticated,
		SellerID:      st.SellerID,
		SellerName:    st.SellerName,
		Capabilities: []string{
			"lwa_auto_refresh",
			"import_template_from_sku_or_asin",
			"import_template_from_json",
			"product_type_definitions",
			"compliance_guard",
			"remote_validation_preview",
			"publish_put_listings_item",
			"store_metrics_overview",
			"store_metrics_pdf_report",
		},
	}, nil
}

// ImportTemplateFromReference imports an existing Amazon listing by Seller SKU (via Listings Items API)
// or by public product URL / ASIN (via Catalog Items API).
func (p *Provider) ImportTemplateFromReference(ctx context.Context, req domain.ImportFromReferenceRequest) (domain.ListingTemplate, error) {
	accountKey := firstNonEmpty(req.AccountKey, "default")
	parsed, err := ParseReference(req.Reference)
	if err != nil {
		return domain.ListingTemplate{}, err
	}

	var rawItem map[string]any
	var rawBytes []byte
	sourceID := ""

	if parsed.SKU != "" {
		rawItem, rawBytes, err = p.GetListingsItem(ctx, accountKey, parsed.SKU)
		if err != nil {
			return domain.ListingTemplate{}, err
		}
		sourceID = parsed.SKU
	} else {
		rawItem, rawBytes, err = p.GetCatalogItem(ctx, accountKey, parsed.ASIN)
		if err != nil {
			return domain.ListingTemplate{}, err
		}
		sourceID = parsed.ASIN
	}

	sanitized, meta := SanitizeListing(rawItem, p.resolveMarketplaceID())
	productType := asString(sanitized["productType"])
	attrs, _ := sanitized["attributes"].(map[string]any)
	desc := extractFirstAttrString(attrs, "product_description")

	name := firstNonEmpty(req.Name, extractFirstAttrString(attrs, "item_name"), sourceID, "Template Amazon")
	tpl := domain.ListingTemplate{
		ID:               "tpl_amz_" + uuid.NewString()[:8],
		Marketplace:      domain.MarketplaceAmazon,
		AccountKey:       accountKey,
		Name:             name,
		SourceURL:        parsed.Raw,
		SourceItemID:     sourceID,
		CategoryID:       productType,
		ModelType:        "amazon_sp_api_2021_08_01",
		Description:      desc,
		SanitizedPayload: sanitized,
		RawSourceJSON:    json.RawMessage(rawBytes),
		Metadata:         meta,
	}
	if err := p.store.SaveTemplate(ctx, tpl); err != nil {
		return domain.ListingTemplate{}, fmt.Errorf("save amazon template: %w", err)
	}
	return tpl, nil
}

// ImportTemplateFromRawJSON sanitizes an offline Amazon SP-API JSON and stores a reusable template.
func (p *Provider) ImportTemplateFromRawJSON(ctx context.Context, req domain.ImportFromRawJSONRequest) (domain.ListingTemplate, error) {
	if len(req.RawListingJSON) == 0 {
		return domain.ListingTemplate{}, domain.NewBadRequest("EMPTY_RAW_JSON", "Informe 'raw_listing_json' com o JSON do anúncio Amazon SP-API.", nil)
	}
	var raw map[string]any
	if err := json.Unmarshal(req.RawListingJSON, &raw); err != nil {
		return domain.ListingTemplate{}, domain.NewBadRequest("INVALID_JSON", "raw_listing_json inválido.", err.Error())
	}

	sanitized, meta := SanitizeListing(raw, p.resolveMarketplaceID())
	attrs, _ := sanitized["attributes"].(map[string]any)

	accountKey := firstNonEmpty(req.AccountKey, "default")
	desc := firstNonEmpty(req.Description, extractFirstAttrString(attrs, "product_description"))
	sourceID := firstNonEmpty(asString(meta["source_sku"]), asString(meta["source_asin"]))
	name := firstNonEmpty(req.Name, extractFirstAttrString(attrs, "item_name"), sourceID, "Template Amazon SP-API")

	tpl := domain.ListingTemplate{
		ID:               "tpl_amz_" + uuid.NewString()[:8],
		Marketplace:      domain.MarketplaceAmazon,
		AccountKey:       accountKey,
		Name:             name,
		SourceURL:        req.SourceURL,
		SourceItemID:     sourceID,
		CategoryID:       asString(sanitized["productType"]),
		ModelType:        "amazon_sp_api_2021_08_01",
		Description:      desc,
		SanitizedPayload: sanitized,
		RawSourceJSON:    req.RawListingJSON,
		Metadata:         meta,
	}
	if err := p.store.SaveTemplate(ctx, tpl); err != nil {
		return domain.ListingTemplate{}, err
	}
	return tpl, nil
}

// PrepareListing merges template + new product overrides and evaluates Amazon SP-API compliance rules.
func (p *Provider) PrepareListing(_ context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.PreparedListing, error) {
	payload, sku, description := MergeTemplateWithRequest(tpl, req, p.resolveMarketplaceID())

	var tplPics []string
	var tplGTIN string
	if tpl.Metadata != nil {
		if rawPics, ok := tpl.Metadata["template_picture_keys"].([]any); ok {
			for _, item := range rawPics {
				if s := asString(item); s != "" {
					tplPics = append(tplPics, s)
				}
			}
		} else if rawPicsStr, ok := tpl.Metadata["template_picture_keys"].([]string); ok {
			tplPics = rawPicsStr
		}
		tplGTIN = asString(tpl.Metadata["template_gtin"])
	}

	report := compliance.ValidatePayload(payload, description, compliance.Context{
		Marketplace:                domain.MarketplaceAmazon,
		ModelType:                  "amazon_sp_api_2021_08_01",
		SKU:                        sku,
		TemplatePictureKeys:        tplPics,
		TemplateGTIN:               tplGTIN,
		AllowReuseTemplatePictures: req.AllowReuseTemplatePictures,
		AllowReuseTemplateGTIN:     req.AllowReuseTemplateGTIN,
	})

	return domain.PreparedListing{
		Marketplace: domain.MarketplaceAmazon,
		TemplateID:  tpl.ID,
		ModelType:   "amazon_sp_api_2021_08_01",
		Payload:     payload,
		Description: description,
		Compliance:  report,
	}, nil
}

// ValidateListing executes local compliance checks followed by Amazon SP-API's official
// PUT /listings/2021-08-01/items/{sellerId}/{sku}?mode=VALIDATION_PREVIEW (dry-run).
func (p *Provider) ValidateListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.ValidationResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")
	prepared, err := p.PrepareListing(ctx, tpl, req)
	if err != nil {
		return domain.ValidationResult{}, err
	}

	res := domain.ValidationResult{
		Valid:       false,
		Marketplace: domain.MarketplaceAmazon,
		TemplateID:  tpl.ID,
		Payload:     prepared.Payload,
		Description: prepared.Description,
		Compliance:  prepared.Compliance,
	}
	if !prepared.Compliance.Passed {
		p.recordLog(ctx, accountKey, tpl.ID, "validate", "blocked_compliance", "", "", prepared.Payload, prepared.Compliance, "Bloqueado pelas diretrizes locais da Amazon.")
		return res, nil
	}

	sku := strings.TrimSpace(req.SKU)
	remote, err := p.PutListingsItem(ctx, accountKey, sku, prepared.Payload, true)
	if err != nil {
		p.recordLog(ctx, accountKey, tpl.ID, "validate", "failed", "", "", prepared.Payload, nil, err.Error())
		return res, err
	}

	res.RemoteChecked = true
	res.RemoteStatusCode = remote.StatusCode
	res.RemoteResponse = remote.JSON
	res.RemoteValid = isAmazonValidationSuccess(remote)
	res.Valid = prepared.Compliance.Passed && res.RemoteValid

	status := "success"
	errMsg := ""
	if !res.Valid {
		status = "failed"
		errMsg = fmt.Sprintf("Amazon VALIDATION_PREVIEW retornou HTTP %d com pendências/issues.", remote.StatusCode)
	}
	p.recordLog(ctx, accountKey, tpl.ID, "validate", status, sku, "", prepared.Payload, remote.JSON, errMsg)
	return res, nil
}

// PublishListing enforces compliance, runs VALIDATION_PREVIEW pre-flight (unless skipped),
// and publishes live via PUT /listings/2021-08-01/items/{sellerId}/{sku}.
func (p *Provider) PublishListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.PublishResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")
	prepared, err := p.PrepareListing(ctx, tpl, req)
	if err != nil {
		return domain.PublishResult{}, err
	}

	if !prepared.Compliance.Passed {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "blocked_compliance", "", "", prepared.Payload, prepared.Compliance, "Publicação bloqueada pelas diretrizes da Amazon.")
		return domain.PublishResult{}, domain.NewUnprocessable(
			"COMPLIANCE_VIOLATION",
			"Publicação bloqueada pelas regras de diretrizes da Amazon. Corrija os itens abaixo antes de publicar.",
			prepared.Compliance,
		)
	}

	sku := strings.TrimSpace(req.SKU)

	// Official dry-run pre-flight via mode=VALIDATION_PREVIEW.
	if !req.SkipRemoteValidate {
		valResp, err := p.PutListingsItem(ctx, accountKey, sku, prepared.Payload, true)
		if err != nil {
			p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", sku, "", prepared.Payload, nil, err.Error())
			return domain.PublishResult{}, err
		}
		if !isAmazonValidationSuccess(valResp) {
			p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", sku, "", prepared.Payload, valResp.JSON, "Amazon VALIDATION_PREVIEW rejeitou o payload.")
			return domain.PublishResult{}, domain.NewUpstreamError(
				domain.MarketplaceAmazon,
				valResp.StatusCode,
				"A pré-validação oficial da Amazon (mode=VALIDATION_PREVIEW) encontrou problemas no payload. Nenhum anúncio foi publicado.",
				valResp.JSON,
			)
		}
	}

	pubResp, err := p.PutListingsItem(ctx, accountKey, sku, prepared.Payload, false)
	if err != nil {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", sku, "", prepared.Payload, nil, err.Error())
		return domain.PublishResult{}, err
	}
	if pubResp.StatusCode < 200 || pubResp.StatusCode >= 300 {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", sku, "", prepared.Payload, pubResp.JSON, fmt.Sprintf("Amazon PUT listings falhou com HTTP %d", pubResp.StatusCode))
		return domain.PublishResult{}, domain.NewUpstreamError(
			domain.MarketplaceAmazon,
			pubResp.StatusCode,
			"A Amazon SP-API recusou a publicação do anúncio.",
			pubResp.JSON,
		)
	}

	respMap, _ := pubResp.JSON.(map[string]any)
	externalID := firstNonEmpty(asString(respMap["sku"]), sku)
	submissionID := asString(respMap["submissionId"])
	if submissionID != "" {
		externalID = fmt.Sprintf("%s (submission:%s)", externalID, submissionID)
	}

	logID := p.recordLog(ctx, accountKey, tpl.ID, "publish", "success", externalID, "", prepared.Payload, pubResp.JSON, "")
	return domain.PublishResult{
		LogID:              logID,
		Marketplace:        domain.MarketplaceAmazon,
		TemplateID:         tpl.ID,
		Published:          true,
		ExternalItemID:     externalID,
		DescriptionApplied: prepared.Description != "",
		Compliance:         prepared.Compliance,
		PayloadSent:        prepared.Payload,
		RawResponse:        pubResp.JSON,
	}, nil
}

func isAmazonValidationSuccess(res *APIResponse) bool {
	if res == nil || res.StatusCode < 200 || res.StatusCode >= 300 {
		return false
	}
	m, ok := res.JSON.(map[string]any)
	if !ok {
		return true
	}
	status := strings.ToUpper(strings.TrimSpace(asString(m["status"])))
	if status == "INVALID" {
		return false
	}
	if issues, ok := m["issues"].([]any); ok {
		for _, item := range issues {
			if im, ok := item.(map[string]any); ok {
				if strings.EqualFold(asString(im["severity"]), "ERROR") {
					return false
				}
			}
		}
	}
	return true
}

func (p *Provider) recordLog(ctx context.Context, accountKey, templateID, action, status, externalID, permalink string, reqObj, respObj any, errMsg string) string {
	id := "log_" + uuid.NewString()[:8]
	reqBytes, _ := json.Marshal(reqObj)
	respBytes, _ := json.Marshal(respObj)
	_ = p.store.SavePublishLog(ctx, domain.PublishLog{
		ID:             id,
		Marketplace:    domain.MarketplaceAmazon,
		AccountKey:     accountKey,
		TemplateID:     templateID,
		Action:         action,
		Status:         status,
		ExternalItemID: externalID,
		Permalink:      permalink,
		RequestJSON:    reqBytes,
		ResponseJSON:   respBytes,
		ErrorMessage:   errMsg,
	})
	return id
}
