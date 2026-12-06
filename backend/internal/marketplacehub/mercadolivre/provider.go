package mercadolivre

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

// Provider implements domain.MarketplaceProvider for Mercado Livre (including User Products / Families).
type Provider struct {
	cfg        config.MercadoLivreConfig
	store      domain.Store
	httpClient *http.Client
	refreshMu  sync.Mutex
}

func NewProvider(cfg config.MercadoLivreConfig, store domain.Store, httpClient *http.Client) *Provider {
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
	return domain.MarketplaceMercadoLivre
}

func (p *Provider) Info(ctx context.Context, accountKey string) (domain.MarketplaceInfo, error) {
	st, err := p.AuthStatus(ctx, accountKey)
	if err != nil {
		return domain.MarketplaceInfo{}, err
	}
	return domain.MarketplaceInfo{
		ID:            domain.MarketplaceMercadoLivre,
		Name:          "Mercado Livre",
		Status:        "active",
		Configured:    st.Configured,
		Authenticated: st.Authenticated,
		SellerID:      st.SellerID,
		SellerName:    st.SellerName,
		Capabilities: []string{
			"oauth2_pkce",
			"auto_refresh_token",
			"import_template_from_url",
			"import_template_from_json",
			"user_products_families",
			"picture_upload",
			"category_attributes",
			"compliance_guard",
			"remote_validate",
			"publish_with_description",
			"store_metrics_overview",
			"store_metrics_pdf_report",
		},
	}, nil
}

// ImportTemplateFromReference fetches an existing listing from Mercado Livre (by URL, MLB ID, or MLBU ID),
// combines item + user-product + description + category required attributes, sanitizes it, and stores it.
func (p *Provider) ImportTemplateFromReference(ctx context.Context, req domain.ImportFromReferenceRequest) (domain.ListingTemplate, error) {
	accountKey := req.AccountKey
	if accountKey == "" {
		accountKey = "default"
	}

	parsed, err := ParseReference(req.Reference)
	if err != nil {
		return domain.ListingTemplate{}, err
	}

	var rawItem map[string]any
	var rawItemBytes []byte
	var rawUP map[string]any
	var description string

	if parsed.ItemID != "" {
		rawItem, rawItemBytes, err = p.GetItem(ctx, accountKey, parsed.ItemID)
		if err != nil {
			return domain.ListingTemplate{}, err
		}
		description, _ = p.GetItemDescription(ctx, accountKey, parsed.ItemID)
		if parsed.UserProductID == "" {
			parsed.UserProductID = asString(rawItem["user_product_id"])
		}
	}

	if parsed.UserProductID != "" {
		if up, upBytes, upErr := p.GetUserProduct(ctx, accountKey, parsed.UserProductID); upErr == nil {
			rawUP = up
			if rawItem == nil {
				rawItem = up
				rawItemBytes = upBytes
			}
		} else if rawItem == nil {
			return domain.ListingTemplate{}, upErr
		}
	}

	// Check if seller account is tagged with user_product_seller.
	sellerIsUP := false
	if st, err := p.AuthStatus(ctx, accountKey); err == nil && st.Metadata != nil {
		if v, ok := st.Metadata["user_product_seller"].(bool); ok {
			sellerIsUP = v
		}
	}

	categoryID := asString(rawItem["category_id"])
	var reqAttrs []map[string]any
	if categoryID != "" {
		if catAttrs, err := p.GetCategoryAttributes(ctx, accountKey, categoryID); err == nil {
			reqAttrs = extractRequiredAttributes(catAttrs)
		}
	}

	sanitized, modelType, meta := SanitizeListing(rawItem, SanitizeOptions{
		SiteID:               p.cfg.SiteID,
		SellerIsUserProducts: sellerIsUP,
		HintUserProducts:     parsed.HintUserProducts,
		UserProductJSON:      rawUP,
		RequiredAttributes:   reqAttrs,
	})

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = firstNonEmpty(asString(sanitized["family_name"]), asString(sanitized["title"]), parsed.ItemID, parsed.UserProductID)
	}

	tpl := domain.ListingTemplate{
		ID:                  "tpl_ml_" + uuid.NewString()[:8],
		Marketplace:         domain.MarketplaceMercadoLivre,
		AccountKey:          accountKey,
		Name:                name,
		SourceURL:           parsed.Raw,
		SourceItemID:        parsed.ItemID,
		SourceUserProductID: parsed.UserProductID,
		CategoryID:          categoryID,
		ModelType:           modelType,
		Description:         description,
		SanitizedPayload:    sanitized,
		RawSourceJSON:       json.RawMessage(rawItemBytes),
		Metadata:            meta,
	}

	if err := p.store.SaveTemplate(ctx, tpl); err != nil {
		return domain.ListingTemplate{}, fmt.Errorf("save template: %w", err)
	}
	return tpl, nil
}

// ImportTemplateFromRawJSON creates a sanitized template directly from a posted listing JSON (works offline too).
func (p *Provider) ImportTemplateFromRawJSON(ctx context.Context, req domain.ImportFromRawJSONRequest) (domain.ListingTemplate, error) {
	if len(req.RawListingJSON) == 0 {
		return domain.ListingTemplate{}, domain.NewBadRequest("EMPTY_RAW_JSON", "Informe 'raw_listing_json' com o JSON do anúncio modelo.", nil)
	}

	var rawItem map[string]any
	if err := json.Unmarshal(req.RawListingJSON, &rawItem); err != nil {
		return domain.ListingTemplate{}, domain.NewBadRequest("INVALID_JSON", "raw_listing_json não é um objeto JSON válido.", err.Error())
	}

	var rawUP map[string]any
	if len(req.RawUserProductJSON) > 0 {
		_ = json.Unmarshal(req.RawUserProductJSON, &rawUP)
	}

	hintUP := false
	sourceItemID := asString(rawItem["id"])
	sourceUPID := firstNonEmpty(asString(rawItem["user_product_id"]), asString(mapGet(rawUP, "id")))
	if req.SourceURL != "" {
		if parsed, err := ParseReference(req.SourceURL); err == nil {
			if sourceItemID == "" {
				sourceItemID = parsed.ItemID
			}
			if sourceUPID == "" {
				sourceUPID = parsed.UserProductID
			}
			hintUP = parsed.HintUserProducts
		}
	}

	accountKey := req.AccountKey
	if accountKey == "" {
		accountKey = "default"
	}

	sanitized, modelType, meta := SanitizeListing(rawItem, SanitizeOptions{
		SiteID:            p.cfg.SiteID,
		ForceUserProducts: req.ForceUserProducts,
		HintUserProducts:  hintUP,
		UserProductJSON:   rawUP,
	})

	categoryID := asString(sanitized["category_id"])
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = firstNonEmpty(asString(sanitized["family_name"]), asString(sanitized["title"]), sourceItemID, "Template Mercado Livre")
	}

	description := strings.TrimSpace(req.Description)
	if description == "" {
		if descObj, ok := rawItem["description"].(map[string]any); ok {
			description = strings.TrimSpace(asString(descObj["plain_text"]))
		} else if descStr, ok := rawItem["description"].(string); ok {
			description = strings.TrimSpace(descStr)
		}
	}

	tpl := domain.ListingTemplate{
		ID:                  "tpl_ml_" + uuid.NewString()[:8],
		Marketplace:         domain.MarketplaceMercadoLivre,
		AccountKey:          accountKey,
		Name:                name,
		SourceURL:           req.SourceURL,
		SourceItemID:        sourceItemID,
		SourceUserProductID: sourceUPID,
		CategoryID:          categoryID,
		ModelType:           modelType,
		Description:         description,
		SanitizedPayload:    sanitized,
		RawSourceJSON:       req.RawListingJSON,
		Metadata:            meta,
	}

	if err := p.store.SaveTemplate(ctx, tpl); err != nil {
		return domain.ListingTemplate{}, fmt.Errorf("save template: %w", err)
	}
	return tpl, nil
}

// PrepareListing merges template + new product overrides and evaluates local compliance rules.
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
		Marketplace:                domain.MarketplaceMercadoLivre,
		ModelType:                  tpl.ModelType,
		TemplatePictureKeys:        tplPics,
		TemplateGTIN:               tplGTIN,
		AllowReuseTemplatePictures: req.AllowReuseTemplatePictures,
		AllowReuseTemplateGTIN:     req.AllowReuseTemplateGTIN,
	})

	return domain.PreparedListing{
		Marketplace: domain.MarketplaceMercadoLivre,
		TemplateID:  tpl.ID,
		ModelType:   tpl.ModelType,
		Payload:     payload,
		Description: description,
		Compliance:  report,
	}, nil
}

// ValidateListing executes local compliance checks followed by Mercado Livre's official POST /items/validate.
func (p *Provider) ValidateListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.ValidationResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")
	prepared, err := p.PrepareListing(ctx, tpl, req)
	if err != nil {
		return domain.ValidationResult{}, err
	}

	res := domain.ValidationResult{
		Valid:       false,
		Marketplace: domain.MarketplaceMercadoLivre,
		TemplateID:  tpl.ID,
		Payload:     prepared.Payload,
		Description: prepared.Description,
		Compliance:  prepared.Compliance,
	}

	if !prepared.Compliance.Passed {
		p.recordLog(ctx, accountKey, tpl.ID, "validate", "blocked_compliance", "", "", prepared.Payload, prepared.Compliance, "Bloqueado pelas diretrizes locais de conformidade.")
		return res, nil
	}

	remote, err := p.ValidateItemRemote(ctx, accountKey, prepared.Payload)
	if err != nil {
		p.recordLog(ctx, accountKey, tpl.ID, "validate", "failed", "", "", prepared.Payload, nil, err.Error())
		return res, err
	}

	res.RemoteChecked = true
	res.RemoteStatusCode = remote.StatusCode
	res.RemoteResponse = remote.JSON
	res.RemoteValid = remote.StatusCode >= 200 && remote.StatusCode < 300
	res.Valid = prepared.Compliance.Passed && res.RemoteValid

	status := "success"
	errMsg := ""
	if !res.Valid {
		status = "failed"
		errMsg = fmt.Sprintf("POST /items/validate retornou HTTP %d", remote.StatusCode)
	}
	p.recordLog(ctx, accountKey, tpl.ID, "validate", status, "", "", prepared.Payload, remote.JSON, errMsg)
	return res, nil
}

// PublishListing enforces compliance, runs remote validation (unless skipped), publishes via POST /items,
// and attaches plain_text description via POST /items/{id}/description.
func (p *Provider) PublishListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.PublishResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")
	prepared, err := p.PrepareListing(ctx, tpl, req)
	if err != nil {
		return domain.PublishResult{}, err
	}

	if !prepared.Compliance.Passed {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "blocked_compliance", "", "", prepared.Payload, prepared.Compliance, "Publicação bloqueada pelas diretrizes locais.")
		return domain.PublishResult{}, domain.NewUnprocessable(
			"COMPLIANCE_VIOLATION",
			"Publicação bloqueada pelas regras de diretrizes do Mercado Livre. Corrija os itens abaixo antes de publicar.",
			prepared.Compliance,
		)
	}

	// Pre-flight remote validation via POST /items/validate by default.
	if !req.SkipRemoteValidate {
		valResp, err := p.ValidateItemRemote(ctx, accountKey, prepared.Payload)
		if err != nil {
			p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", prepared.Payload, nil, err.Error())
			return domain.PublishResult{}, err
		}
		if valResp.StatusCode < 200 || valResp.StatusCode >= 300 {
			p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", prepared.Payload, valResp.JSON, fmt.Sprintf("Validação prévia (/items/validate) falhou com HTTP %d", valResp.StatusCode))
			return domain.PublishResult{}, domain.NewUpstreamError(
				domain.MarketplaceMercadoLivre,
				valResp.StatusCode,
				"A pré-validação oficial do Mercado Livre (/items/validate) rejeitou o payload. Nenhum anúncio foi criado.",
				valResp.JSON,
			)
		}
	}

	// Create listing via POST /items.
	createResp, err := p.CreateItem(ctx, accountKey, prepared.Payload)
	if err != nil {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", prepared.Payload, nil, err.Error())
		return domain.PublishResult{}, err
	}
	if createResp.StatusCode < 200 || createResp.StatusCode >= 300 {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", prepared.Payload, createResp.JSON, fmt.Sprintf("POST /items falhou com HTTP %d", createResp.StatusCode))
		return domain.PublishResult{}, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			createResp.StatusCode,
			"O Mercado Livre recusou a criação do anúncio (POST /items).",
			createResp.JSON,
		)
	}

	createdMap, _ := createResp.JSON.(map[string]any)
	itemID := asString(createdMap["id"])
	upID := asString(createdMap["user_product_id"])
	permalink := asString(createdMap["permalink"])

	// Apply description via POST /items/{id}/description.
	descApplied := false
	descErr := ""
	if itemID != "" && strings.TrimSpace(prepared.Description) != "" {
		descResp, err := p.SetItemDescription(ctx, accountKey, itemID, prepared.Description)
		if err != nil {
			descErr = err.Error()
		} else if descResp.StatusCode >= 200 && descResp.StatusCode < 300 {
			descApplied = true
		} else {
			descErr = fmt.Sprintf("POST /items/%s/description retornou HTTP %d: %s", itemID, descResp.StatusCode, string(descResp.RawBody))
		}
	}

	logID := p.recordLog(ctx, accountKey, tpl.ID, "publish", "success", itemID, permalink, prepared.Payload, createResp.JSON, descErr)

	return domain.PublishResult{
		LogID:              logID,
		Marketplace:        domain.MarketplaceMercadoLivre,
		TemplateID:         tpl.ID,
		Published:          true,
		ExternalItemID:     itemID,
		UserProductID:      upID,
		Permalink:          permalink,
		DescriptionApplied: descApplied,
		DescriptionError:   descErr,
		Compliance:         prepared.Compliance,
		PayloadSent:        prepared.Payload,
		RawResponse:        createResp.JSON,
	}, nil
}

func (p *Provider) recordLog(ctx context.Context, accountKey, templateID, action, status, externalID, permalink string, reqObj, respObj any, errMsg string) string {
	id := "log_" + uuid.NewString()[:8]
	reqBytes, _ := json.Marshal(reqObj)
	respBytes, _ := json.Marshal(respObj)
	_ = p.store.SavePublishLog(ctx, domain.PublishLog{
		ID:             id,
		Marketplace:    domain.MarketplaceMercadoLivre,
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
