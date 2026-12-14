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

	var modelListRaw map[string]any
	if boolOrDefault(rawItem["has_model"], false) {
		p.HydrateItemsWithModelInfo(ctx, accountKey, []map[string]any{rawItem})
		if ml, mlErr := p.GetModelListRaw(ctx, accountKey, parsed.ItemID); mlErr == nil && ml != nil {
			modelListRaw = ml
		}
	}

	sanitized, meta := SanitizeListing(rawItem)
	if modelListRaw != nil {
		meta["template_models"] = modelListRaw
	}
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

// PublishListing enforces Shopee guidelines, auto-uploads any external picture URLs to Shopee Media Space,
// creates the listing via POST /api/v2/product/add_item, and optionally attaches variations via init_tier_variation.
func (p *Provider) PublishListing(ctx context.Context, tpl domain.ListingTemplate, req domain.PublishProductRequest) (domain.PublishResult, error) {
	accountKey := firstNonEmpty(req.AccountKey, tpl.AccountKey, "default")

	// Resolve any external HTTP(S) picture URLs into Shopee Media Space image_ids before compliance & add_item.
	resolvedReq, err := p.resolveExternalImages(ctx, accountKey, req)
	if err != nil {
		p.recordLog(ctx, accountKey, tpl.ID, "publish", "failed", "", "", req, nil, err.Error())
		return domain.PublishResult{}, err
	}

	prepared, err := p.PrepareListing(ctx, tpl, resolvedReq)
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
	var itemID int64
	var itemIDStr string
	if id, ok := asInt64(respObj["item_id"]); ok && id > 0 {
		itemID = id
		itemIDStr = strconv.FormatInt(id, 10)
	}
	var permalink string
	if st, err := p.AuthStatus(ctx, accountKey); err == nil && st.SellerID != "" && itemIDStr != "" {
		permalink = fmt.Sprintf("https://shopee.com.br/product/%s/%s", st.SellerID, itemIDStr)
	}

	rawResult := addResp.JSON
	variationsApplied := false
	variationsCount := 0
	variationsErr := ""

	if itemID > 0 && len(resolvedReq.Variations) > 0 {
		fallbackPrice, _ := asFloat(prepared.Payload["original_price"])
		fallbackStock := 1
		if ss, ok := prepared.Payload["seller_stock"].([]map[string]any); ok && len(ss) > 0 {
			if stVal, ok := asInt(ss[0]["stock"]); ok && stVal > 0 {
				fallbackStock = stVal
			}
		} else if ssAny, ok := prepared.Payload["seller_stock"].([]any); ok && len(ssAny) > 0 {
			if fm, ok := ssAny[0].(map[string]any); ok {
				if stVal, ok := asInt(fm["stock"]); ok && stVal > 0 {
					fallbackStock = stVal
				}
			}
		}

		varResp, vErr := p.ApplyItemVariations(ctx, accountKey, itemID, resolvedReq.VariationTierName, fallbackPrice, fallbackStock, resolvedReq.Variations)
		if vErr != nil {
			variationsErr = vErr.Error()
		} else {
			variationsApplied = true
			variationsCount = len(resolvedReq.Variations)
		}
		rawResult = map[string]any{
			"add_item":            addResp.JSON,
			"init_tier_variation": varResp,
		}
	}

	logID := p.recordLog(ctx, accountKey, tpl.ID, "publish", "success", itemIDStr, permalink, prepared.Payload, rawResult, variationsErr)
	return domain.PublishResult{
		LogID:              logID,
		Marketplace:        domain.MarketplaceShopee,
		TemplateID:         tpl.ID,
		Published:          true,
		ExternalItemID:     itemIDStr,
		Permalink:          permalink,
		DescriptionApplied: prepared.Description != "",
		VariationsApplied:  variationsApplied,
		VariationsCount:    variationsCount,
		VariationsError:    variationsErr,
		Compliance:         prepared.Compliance,
		PayloadSent:        prepared.Payload,
		RawResponse:        rawResult,
	}, nil
}

func (p *Provider) resolveExternalImages(ctx context.Context, accountKey string, req domain.PublishProductRequest) (domain.PublishProductRequest, error) {
	out := req
	if len(req.Pictures) > 0 {
		pics := make([]domain.PictureInput, len(req.Pictures))
		copy(pics, req.Pictures)
		for i, pic := range pics {
			if strings.TrimSpace(pic.ID) == "" && isHTTPURL(pic.Source) {
				imgID, err := p.UploadImageFromURL(ctx, accountKey, pic.Source)
				if err != nil {
					return out, err
				}
				pics[i] = domain.PictureInput{ID: imgID}
			}
		}
		out.Pictures = pics
	}
	if len(req.Variations) > 0 {
		vars := make([]domain.VariationInput, len(req.Variations))
		copy(vars, req.Variations)
		for i, v := range vars {
			if strings.TrimSpace(v.ImageID) == "" && isHTTPURL(v.ImageSource) {
				imgID, err := p.UploadImageFromURL(ctx, accountKey, v.ImageSource)
				if err != nil {
					return out, err
				}
				vars[i].ImageID = imgID
				vars[i].ImageSource = ""
			}
		}
		out.Variations = vars
	}
	return out, nil
}

// ApplyItemVariations initializes single-tier variations (e.g., colors) on an existing Shopee item
// via POST /api/v2/product/init_tier_variation, falling back to standardise_tier_variation if required.
func (p *Provider) ApplyItemVariations(ctx context.Context, accountKey string, itemID int64, tierName string, fallbackPrice float64, fallbackStock int, variations []domain.VariationInput) (any, error) {
	if itemID <= 0 {
		return nil, domain.NewBadRequest("INVALID_ITEM_ID", "item_id da Shopee inválido para aplicar variações.", nil)
	}
	cleaned := make([]domain.VariationInput, 0, len(variations))
	for _, v := range variations {
		name := strings.TrimSpace(v.Name)
		if name == "" {
			continue
		}
		v.Name = name
		if strings.TrimSpace(v.ImageID) == "" && isHTTPURL(v.ImageSource) {
			imgID, err := p.UploadImageFromURL(ctx, accountKey, v.ImageSource)
			if err != nil {
				return nil, err
			}
			v.ImageID = imgID
		}
		cleaned = append(cleaned, v)
	}
	if len(cleaned) == 0 {
		return nil, domain.NewBadRequest("EMPTY_VARIATIONS", "Informe ao menos uma opção de variação válida.", nil)
	}

	tierName = firstNonEmpty(tierName, "Cor")
	if fallbackStock < 1 {
		fallbackStock = 1
	}

	// Shopee requires either ALL options in tier 0 to have an image or NONE of them.
	allHaveImages := true
	for _, v := range cleaned {
		if strings.TrimSpace(v.ImageID) == "" {
			allHaveImages = false
			break
		}
	}

	optionList := make([]map[string]any, 0, len(cleaned))
	stdOptionList := make([]map[string]any, 0, len(cleaned))
	models := make([]map[string]any, 0, len(cleaned))

	for i, v := range cleaned {
		opt := map[string]any{"option": v.Name}
		stdOpt := map[string]any{
			"variation_option_id":   0,
			"variation_option_name": v.Name,
		}
		if allHaveImages {
			opt["image"] = map[string]any{"image_id": strings.TrimSpace(v.ImageID)}
			stdOpt["image_id"] = strings.TrimSpace(v.ImageID)
		}
		optionList = append(optionList, opt)
		stdOptionList = append(stdOptionList, stdOpt)

		price := fallbackPrice
		if v.Price != nil && *v.Price > 0 {
			price = *v.Price
		}
		stock := fallbackStock
		if v.Stock != nil && *v.Stock >= 0 {
			stock = *v.Stock
		}
		m := map[string]any{
			"tier_index":     []int{i},
			"original_price": price,
			"seller_stock":   []map[string]any{{"stock": stock}},
		}
		if sku := strings.TrimSpace(v.SKU); sku != "" {
			m["model_sku"] = sku
		}
		models = append(models, m)
	}

	classicPayload := map[string]any{
		"item_id": itemID,
		"tier_variation": []map[string]any{
			{
				"name":        tierName,
				"option_list": optionList,
			},
		},
		"model": models,
	}

	res, err := p.InitTierVariation(ctx, accountKey, classicPayload)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 && res.ShopeeErr == "" {
		return res.JSON, nil
	}

	// Retry once with standardise_tier_variation if the category enforces Shopee's standardized schema.
	errLower := strings.ToLower(res.ShopeeErr + " " + res.ShopeeMsg)
	if strings.Contains(errLower, "standardise") || strings.Contains(errLower, "standard") {
		stdPayload := map[string]any{
			"item_id": itemID,
			"standardise_tier_variation": []map[string]any{
				{
					"variation_id":          0,
					"variation_name":        tierName,
					"variation_option_list": stdOptionList,
				},
			},
			"model": models,
		}
		res2, err2 := p.InitTierVariation(ctx, accountKey, stdPayload)
		if err2 == nil && res2.StatusCode >= 200 && res2.StatusCode < 300 && res2.ShopeeErr == "" {
			return res2.JSON, nil
		}
		if res2 != nil {
			res = res2
		}
	}

	return res.JSON, domain.NewUpstreamError(
		domain.MarketplaceShopee,
		res.StatusCode,
		fmt.Sprintf("A Shopee recusou a inicialização das variações (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
		res.JSON,
	)
}

func isHTTPURL(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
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
