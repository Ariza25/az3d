package shopee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/compliance"
	"az3d-backend/internal/marketplacehub/config"
	"az3d-backend/internal/marketplacehub/domain"
	"github.com/google/uuid"
)

// Provider is the isolated Shopee Open Platform v2 adapter.
type Provider struct {
	cfg        config.ShopeeConfig
	store      domain.Store
	httpClient *http.Client
	refreshMu  sync.Mutex
}

func NewProvider(cfg config.ShopeeConfig, store domain.Store, httpClient *http.Client) *Provider {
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
	return domain.MarketplaceShopee
}

func (p *Provider) Info(ctx context.Context, accountKey string) (domain.MarketplaceInfo, error) {
	st, err := p.AuthStatus(ctx, accountKey)
	if err != nil {
		return domain.MarketplaceInfo{}, err
	}
	return domain.MarketplaceInfo{
		ID:            domain.MarketplaceShopee,
		Name:          "Shopee (Open Platform v2)",
		Status:        "active",
		Configured:    st.Configured,
		Authenticated: st.Authenticated,
		SellerID:      st.SellerID,
		SellerName:    st.SellerName,
		Capabilities: []string{
			"hmac_sha256_signing",
			"oauth_shop_auth",
			"auto_refresh_token",
			"import_template_from_url",
			"import_template_from_json",
			"media_space_upload",
			"category_attributes",
			"logistics_channels",
			"compliance_guard",
			"publish_add_item",
			"store_metrics_overview",
			"store_metrics_pdf_report",
		},
	}, nil
}

// ImportTemplateFromReference fetches a live Shopee listing by URL or item_id and saves a clean template.
func (p *Provider) ImportTemplateFromReference(ctx context.Context, req domain.ImportFromReferenceRequest) (domain.ListingTemplate, error) {
	accountKey := firstNonEmpty(req.AccountKey, "default")
	parsed, err := ParseReference(req.Reference)
	if err != nil {
		return domain.ListingTemplate{}, err
	}

	rawItem, rawBytes, err := p.GetItemBaseInfo(ctx, accountKey, parsed.ItemID)
	if err != nil {
		return domain.ListingTemplate{}, err
	}

	sanitized, meta := SanitizeListing(rawItem)
	var catIDStr string
	if catID, ok := asInt64(sanitized["category_id"]); ok && catID > 0 {
		catIDStr = strconv.FormatInt(catID, 10)
		if attrTree, err := p.GetCategoryAttributes(ctx, accountKey, catID, "pt-BR"); err == nil && attrTree != nil {
			meta["category_attribute_tree"] = attrTree
		}
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = firstNonEmpty(asString(sanitized["item_name"]), fmt.Sprintf("Shopee Item %d", parsed.ItemID))
	}

	tpl := domain.ListingTemplate{
		ID:               "tpl_sh_" + uuid.NewString()[:8],
		Marketplace:      domain.MarketplaceShopee,
		AccountKey:       accountKey,
		Name:             name,
		SourceURL:        parsed.Raw,
		SourceItemID:     strconv.FormatInt(parsed.ItemID, 10),
		CategoryID:       catIDStr,
		ModelType:        "shopee_v2",
		Description:      asString(sanitized["description"]),
		SanitizedPayload: sanitized,
		RawSourceJSON:    json.RawMessage(rawBytes),
		Metadata:         meta,
	}
	if err := p.store.SaveTemplate(ctx, tpl); err != nil {
		return domain.ListingTemplate{}, fmt.Errorf("save shopee template: %w", err)
	}
	return tpl, nil
}

// ImportTemplateFromRawJSON sanitizes an offline Shopee listing JSON and stores a reusable template.
func (p *Provider) ImportTemplateFromRawJSON(ctx context.Context, req domain.ImportFromRawJSONRequest) (domain.ListingTemplate, error) {
	if len(req.RawListingJSON) == 0 {
		return domain.ListingTemplate{}, domain.NewBadRequest("EMPTY_RAW_JSON", "Informe 'raw_listing_json' com o JSON do anúncio Shopee.", nil)
	}
	var raw map[string]any
	if err := json.Unmarshal(req.RawListingJSON, &raw); err != nil {
		return domain.ListingTemplate{}, domain.NewBadRequest("INVALID_JSON", "raw_listing_json inválido.", err.Error())
	}

	sanitized, meta := SanitizeListing(raw)
	accountKey := firstNonEmpty(req.AccountKey, "default")

	var catIDStr string
	if catID, ok := asInt64(sanitized["category_id"]); ok && catID > 0 {
		catIDStr = strconv.FormatInt(catID, 10)
	}

	sourceItemID := asString(meta["source_item_id"])
	if sourceItemID == "" && req.SourceURL != "" {
		if parsed, err := ParseReference(req.SourceURL); err == nil {
			sourceItemID = strconv.FormatInt(parsed.ItemID, 10)
		}
	}

	desc := firstNonEmpty(req.Description, asString(sanitized["description"]))
	if desc != "" {
		sanitized["description"] = desc
	}

	name := firstNonEmpty(req.Name, asString(sanitized["item_name"]), "Template Shopee")
	tpl := domain.ListingTemplate{
		ID:               "tpl_sh_" + uuid.NewString()[:8],
		Marketplace:      domain.MarketplaceShopee,
		AccountKey:       accountKey,
		Name:             name,
		SourceURL:        req.SourceURL,
		SourceItemID:     sourceItemID,
		CategoryID:       catIDStr,
		ModelType:        "shopee_v2",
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

// PrepareListing merges template + new product overrides and evaluates Shopee compliance rules.
func (p *Provider) PrepareListing(_ context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.PreparedListing, error) {
	payload, description := MergeTemplateWithRequest(tpl, req)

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
		Marketplace:                domain.MarketplaceShopee,
		ModelType:                  "shopee_v2",
		TemplatePictureKeys:        tplPics,
		TemplateGTIN:               tplGTIN,
		AllowReuseTemplatePictures: req.AllowReuseTemplatePictures,
		AllowReuseTemplateGTIN:     req.AllowReuseTemplateGTIN,
	})

	return domain.PreparedListing{
		Marketplace: domain.MarketplaceShopee,
		TemplateID:  tpl.ID,
		ModelType:   "shopee_v2",
		Payload:     payload,
		Description: description,
		Compliance:  report,
	}, nil
}

// ValidateListing executes full Shopee compliance & structural pre-flight validation.
// (Shopee v2 does not expose a separate dry-run /validate endpoint; for live draft testing, set extra_fields.item_status = "UNLIST".)
func (p *Provider) ValidateListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.ValidationResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")
	prepared, err := p.PrepareListing(ctx, tpl, req)
	if err != nil {
		return domain.ValidationResult{}, err
	}

	res := domain.ValidationResult{
		Valid:         prepared.Compliance.Passed,
		Marketplace:   domain.MarketplaceShopee,
		TemplateID:    tpl.ID,
		Payload:       prepared.Payload,
		Description:   prepared.Description,
		Compliance:    prepared.Compliance,
		RemoteChecked: false,
		RemoteValid:   prepared.Compliance.Passed,
		RemoteResponse: map[string]any{
			"note": "A Shopee Open Platform v2 não possui endpoint dry-run dedicado; todas as regras estruturais e de diretrizes foram validadas localmente. Para criar em rascunho/oculto na loja, envie extra_fields.item_status = 'UNLIST'.",
		},
	}

	status := "success"
	errMsg := ""
	if !res.Valid {
		status = "blocked_compliance"
		errMsg = "Validação Shopee bloqueada pelas diretrizes locais."
	}
	p.recordLog(ctx, accountKey, tpl.ID, "validate", status, "", "", prepared.Payload, prepared.Compliance, errMsg)
	return res, nil
}

// PublishListing enforces Shopee guidelines and creates the listing via POST /api/v2/product/add_item.
func (p *Provider) PublishListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.PublishResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")
	prepared, err := p.PrepareListing(ctx, tpl, req)
	if err != nil {
		return domain.PublishResult{}, err
	}

	if !prepared.Compliance.Passed {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "blocked_compliance", "", "", prepared.Payload, prepared.Compliance, "Publicação bloqueada pelas diretrizes da Shopee.")
		return domain.PublishResult{}, domain.NewUnprocessable(
			"COMPLIANCE_VIOLATION",
			"Publicação bloqueada pelas regras de diretrizes da Shopee. Corrija os itens abaixo antes de publicar.",
			prepared.Compliance,
		)
	}

	addResp, err := p.AddItem(ctx, accountKey, prepared.Payload)
	if err != nil {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", prepared.Payload, nil, err.Error())
		return domain.PublishResult{}, err
	}
	if addResp.StatusCode < 200 || addResp.StatusCode >= 300 || addResp.ShopeeErr != "" {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", prepared.Payload, addResp.JSON, fmt.Sprintf("Shopee add_item falhou: %s (%s)", addResp.ShopeeErr, addResp.ShopeeMsg))
		return domain.PublishResult{}, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			addResp.StatusCode,
			fmt.Sprintf("A Shopee recusou a criação do anúncio (%s: %s).", addResp.ShopeeErr, addResp.ShopeeMsg),
			addResp.JSON,
		)
	}

	root, _ := addResp.JSON.(map[string]any)
	respObj, _ := root["response"].(map[string]any)
	var itemIDStr string
	if id, ok := asInt64(respObj["item_id"]); ok && id > 0 {
		itemIDStr = strconv.FormatInt(id, 10)
	}
	var permalink string
	if st, err := p.AuthStatus(ctx, accountKey); err == nil && st.SellerID != "" && itemIDStr != "" {
		permalink = fmt.Sprintf("https://shopee.com.br/product/%s/%s", st.SellerID, itemIDStr)
	}

	logID := p.recordLog(ctx, accountKey, tpl.ID, "publish", "success", itemIDStr, permalink, prepared.Payload, addResp.JSON, "")
	return domain.PublishResult{
		LogID:              logID,
		Marketplace:        domain.MarketplaceShopee,
		TemplateID:         tpl.ID,
		Published:          true,
		ExternalItemID:     itemIDStr,
		Permalink:          permalink,
		DescriptionApplied: prepared.Description != "",
		Compliance:         prepared.Compliance,
		PayloadSent:        prepared.Payload,
		RawResponse:        addResp.JSON,
	}, nil
}

func (p *Provider) recordLog(ctx context.Context, accountKey, templateID, action, status, externalID, permalink string, reqObj, respObj any, errMsg string) string {
	id := "log_" + uuid.NewString()[:8]
	reqBytes, _ := json.Marshal(reqObj)
	respBytes, _ := json.Marshal(respObj)
	_ = p.store.SavePublishLog(ctx, domain.PublishLog{
		ID:             id,
		Marketplace:    domain.MarketplaceShopee,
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
