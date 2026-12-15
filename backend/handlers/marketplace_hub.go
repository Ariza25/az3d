package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"az3d-backend/config"
	"az3d-backend/database"
	"az3d-backend/internal/marketplacehub"
	hubamazon "az3d-backend/internal/marketplacehub/amazon"
	hubconfig "az3d-backend/internal/marketplacehub/config"
	hubdomain "az3d-backend/internal/marketplacehub/domain"
	hubml "az3d-backend/internal/marketplacehub/mercadolivre"
	hubreport "az3d-backend/internal/marketplacehub/report"
	hubshopee "az3d-backend/internal/marketplacehub/shopee"
	"az3d-backend/models"
	"az3d-backend/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var hubSafeFilenameRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// MarketplaceHubHandler exposes the unified template publisher, compliance engine,
// and store diagnostics + executive PDF reporting endpoints scoped per AZ3D tenant.
type MarketplaceHubHandler struct {
	cfg        *config.Config
	store      hubdomain.Store
	httpClient *http.Client
}

func NewMarketplaceHubHandler(cfg *config.Config, store ...hubdomain.Store) *MarketplaceHubHandler {
	var st hubdomain.Store
	if len(store) > 0 && store[0] != nil {
		st = store[0]
	} else {
		st = marketplacehub.NewGormTenantStore(func() *gorm.DB { return database.DB })
	}
	return &MarketplaceHubHandler{
		cfg:        cfg,
		store:      st,
		httpClient: &http.Client{Timeout: 45 * time.Second},
	}
}

func (h *MarketplaceHubHandler) tenantCtx(c *gin.Context) (context.Context, string) {
	tenantID := getTenantID(c)
	accountKey := strings.TrimSpace(c.Query("account_key"))
	if accountKey == "" {
		accountKey = fmt.Sprintf("tenant_%d", tenantID)
	}
	return hubdomain.WithTenantID(c.Request.Context(), tenantID), accountKey
}

func (h *MarketplaceHubHandler) buildProviders() (*marketplacehub.Registry, *hubml.Provider, *hubshopee.Provider, *hubamazon.Provider) {
	mlCfg, shCfg, amzCfg := hubconfig.LoadFromEnv()

	if h != nil && h.cfg != nil {
		if strings.TrimSpace(h.cfg.MercadoLivreClientID) != "" {
			mlCfg.ClientID = strings.TrimSpace(h.cfg.MercadoLivreClientID)
		}
		if strings.TrimSpace(h.cfg.MercadoLivreClientSecret) != "" {
			mlCfg.ClientSecret = strings.TrimSpace(h.cfg.MercadoLivreClientSecret)
		}
		if strings.TrimSpace(h.cfg.MercadoLivreRedirectURI) != "" {
			mlCfg.RedirectURI = strings.TrimSpace(h.cfg.MercadoLivreRedirectURI)
		}
	}

	// Fallback to platform DB config for Mercado Livre when env vars are omitted.
	if (mlCfg.ClientID == "" || mlCfg.ClientSecret == "") && database.DB != nil {
		var dbCfg models.MercadoLivrePlatformConfig
		if err := database.DB.Order("id desc").First(&dbCfg).Error; err == nil {
			if mlCfg.ClientID == "" {
				mlCfg.ClientID = strings.TrimSpace(dbCfg.ClientID)
			}
			if mlCfg.RedirectURI == "" {
				mlCfg.RedirectURI = strings.TrimSpace(dbCfg.RedirectURI)
			}
			if mlCfg.ClientSecret == "" && strings.TrimSpace(dbCfg.EncryptedClientSecret) != "" {
				key := strings.TrimSpace(os.Getenv("CREDENTIAL_ENCRYPTION_KEY"))
				if h != nil && h.cfg != nil && strings.TrimSpace(h.cfg.CredentialEncryptionKey) != "" {
					key = strings.TrimSpace(h.cfg.CredentialEncryptionKey)
				}
				if key != "" {
					if dec, errDec := utils.DecryptString(dbCfg.EncryptedClientSecret, key); errDec == nil {
						mlCfg.ClientSecret = strings.TrimSpace(dec)
					}
				}
			}
		}
	}

	mlProv := hubml.NewProvider(mlCfg, h.store, h.httpClient)
	shProv := hubshopee.NewProvider(shCfg, h.store, h.httpClient)
	amzProv := hubamazon.NewProvider(amzCfg, h.store, h.httpClient)
	reg := marketplacehub.NewRegistry(mlProv, shProv, amzProv)
	return reg, mlProv, shProv, amzProv
}

func writeHubError(c *gin.Context, err error) {
	if appErr, ok := hubdomain.AsAppError(err); ok {
		c.JSON(appErr.HTTPStatus, gin.H{
			"error":   appErr.Message,
			"code":    appErr.Code,
			"details": appErr.Details,
		})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{
		"error": err.Error(),
		"code":  "INTERNAL_ERROR",
	})
}

func decodeHubJSON(c *gin.Context, dst any) error {
	dec := json.NewDecoder(io.LimitReader(c.Request.Body, 4<<20))
	if err := dec.Decode(dst); err != nil {
		return hubdomain.NewBadRequest("INVALID_JSON_BODY", "Corpo JSON inválido ou malformado.", err.Error())
	}
	return nil
}

// GET /api/admin/marketplace-hub/status
func (h *MarketplaceHubHandler) GetHubStatus(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	reg, _, _, _ := h.buildProviders()
	infos, err := reg.ListInfo(ctx, accountKey)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"marketplaces": infos})
}

// =============================================================================
// Templates (Import Reference / Raw JSON / List / Get / Delete)
// =============================================================================

// POST /api/admin/marketplace-hub/templates/import/reference
func (h *MarketplaceHubHandler) ImportTemplateReference(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	var req hubdomain.ImportFromReferenceRequest
	if err := decodeHubJSON(c, &req); err != nil {
		writeHubError(c, err)
		return
	}
	if req.Marketplace == "" {
		req.Marketplace = hubdomain.MarketplaceMercadoLivre
	}
	if strings.TrimSpace(req.AccountKey) == "" {
		req.AccountKey = accountKey
	}

	reg, _, _, _ := h.buildProviders()
	provider, err := reg.Get(req.Marketplace)
	if err != nil {
		writeHubError(c, err)
		return
	}

	tpl, err := provider.ImportTemplateFromReference(ctx, req)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tpl)
}

// POST /api/admin/marketplace-hub/templates/import/json
func (h *MarketplaceHubHandler) ImportTemplateRawJSON(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	var req hubdomain.ImportFromRawJSONRequest
	if err := decodeHubJSON(c, &req); err != nil {
		writeHubError(c, err)
		return
	}
	if req.Marketplace == "" {
		req.Marketplace = hubdomain.MarketplaceMercadoLivre
	}
	if strings.TrimSpace(req.AccountKey) == "" {
		req.AccountKey = accountKey
	}

	reg, _, _, _ := h.buildProviders()
	provider, err := reg.Get(req.Marketplace)
	if err != nil {
		writeHubError(c, err)
		return
	}

	tpl, err := provider.ImportTemplateFromRawJSON(ctx, req)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tpl)
}

// GET /api/admin/marketplace-hub/templates
func (h *MarketplaceHubHandler) ListTemplates(c *gin.Context) {
	ctx, _ := h.tenantCtx(c)
	mp := hubdomain.MarketplaceID(strings.TrimSpace(c.Query("marketplace")))
	list, err := h.store.ListTemplates(ctx, mp)
	if err != nil {
		writeHubError(c, err)
		return
	}
	if list == nil {
		list = []hubdomain.ListingTemplate{}
	}
	c.JSON(http.StatusOK, gin.H{
		"count":     len(list),
		"templates": list,
	})
}

// GET /api/admin/marketplace-hub/templates/:id
func (h *MarketplaceHubHandler) GetTemplate(c *gin.Context) {
	ctx, _ := h.tenantCtx(c)
	tpl, err := h.store.GetTemplate(ctx, c.Param("id"))
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, tpl)
}

// DELETE /api/admin/marketplace-hub/templates/:id
func (h *MarketplaceHubHandler) DeleteTemplate(c *gin.Context) {
	ctx, _ := h.tenantCtx(c)
	id := c.Param("id")
	if err := h.store.DeleteTemplate(ctx, id); err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true, "id": id})
}

// =============================================================================
// Listings (Preview / Validate / Publish / History)
// =============================================================================

func (h *MarketplaceHubHandler) resolvePublishContext(c *gin.Context) (context.Context, hubdomain.PublishProductRequest, *hubdomain.ListingTemplate, hubdomain.MarketplaceProvider, error) {
	ctx, accountKey := h.tenantCtx(c)
	var req hubdomain.PublishProductRequest
	if err := decodeHubJSON(c, &req); err != nil {
		return ctx, req, nil, nil, err
	}
	if strings.TrimSpace(req.TemplateID) == "" {
		return ctx, req, nil, nil, hubdomain.NewBadRequest("MISSING_TEMPLATE_ID", "Informe 'template_id' para montar o anúncio a partir do molde.", nil)
	}
	if strings.TrimSpace(req.AccountKey) == "" {
		req.AccountKey = accountKey
	}

	tpl, err := h.store.GetTemplate(ctx, req.TemplateID)
	if err != nil {
		return ctx, req, nil, nil, err
	}
	if req.Marketplace == "" {
		req.Marketplace = tpl.Marketplace
	} else if req.Marketplace != tpl.Marketplace {
		return ctx, req, nil, nil, hubdomain.NewBadRequest("MARKETPLACE_MISMATCH", "O template informado pertence a outro marketplace.", map[string]any{
			"template_marketplace": tpl.Marketplace,
			"request_marketplace":  req.Marketplace,
		})
	}

	reg, _, _, _ := h.buildProviders()
	provider, err := reg.Get(req.Marketplace)
	if err != nil {
		return ctx, req, nil, nil, err
	}
	return ctx, req, tpl, provider, nil
}

// POST /api/admin/marketplace-hub/listings/preview
func (h *MarketplaceHubHandler) PreviewListing(c *gin.Context) {
	ctx, req, tpl, provider, err := h.resolvePublishContext(c)
	if err != nil {
		writeHubError(c, err)
		return
	}
	prepared, err := provider.PrepareListing(ctx, *tpl, req)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, prepared)
}

// POST /api/admin/marketplace-hub/listings/validate
func (h *MarketplaceHubHandler) ValidateListing(c *gin.Context) {
	ctx, req, tpl, provider, err := h.resolvePublishContext(c)
	if err != nil {
		writeHubError(c, err)
		return
	}
	res, err := provider.ValidateListing(ctx, *tpl, req)
	if err != nil {
		writeHubError(c, err)
		return
	}
	status := http.StatusOK
	if !res.Valid {
		status = http.StatusUnprocessableEntity
	}
	c.JSON(status, res)
}

// POST /api/admin/marketplace-hub/listings/publish
func (h *MarketplaceHubHandler) PublishListing(c *gin.Context) {
	ctx, req, tpl, provider, err := h.resolvePublishContext(c)
	if err != nil {
		writeHubError(c, err)
		return
	}
	res, err := provider.PublishListing(ctx, *tpl, req)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// GET /api/admin/marketplace-hub/listings/history
func (h *MarketplaceHubHandler) ListPublishHistory(c *gin.Context) {
	ctx, _ := h.tenantCtx(c)
	mp := hubdomain.MarketplaceID(strings.TrimSpace(c.Query("marketplace")))
	limit, _ := strconv.Atoi(c.Query("limit"))
	logs, err := h.store.ListPublishLogs(ctx, mp, limit)
	if err != nil {
		writeHubError(c, err)
		return
	}
	if logs == nil {
		logs = []hubdomain.PublishLog{}
	}
	c.JSON(http.StatusOK, gin.H{
		"count": len(logs),
		"logs":  logs,
	})
}

// =============================================================================
// Mercado Livre Helpers + Store Metrics + Executive PDF Report
// =============================================================================

// POST /api/admin/marketplace-hub/mercadolivre/parse-url
func (h *MarketplaceHubHandler) MLParseURL(c *gin.Context) {
	var body struct {
		Reference string `json:"reference"`
	}
	if err := decodeHubJSON(c, &body); err != nil {
		writeHubError(c, err)
		return
	}
	parsed, err := hubml.ParseReference(body.Reference)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, parsed)
}

// GET /api/admin/marketplace-hub/mercadolivre/items/:id
func (h *MarketplaceHubHandler) MLGetItem(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, mlProv, _, _ := h.buildProviders()
	itemID := c.Param("id")
	item, _, err := mlProv.GetItem(ctx, accountKey, itemID)
	if err != nil {
		writeHubError(c, err)
		return
	}
	desc, _ := mlProv.GetItemDescription(ctx, accountKey, itemID)
	c.JSON(http.StatusOK, gin.H{
		"item":        item,
		"description": desc,
	})
}

// GET /api/admin/marketplace-hub/mercadolivre/user-products/:id
func (h *MarketplaceHubHandler) MLGetUserProduct(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, mlProv, _, _ := h.buildProviders()
	up, _, err := mlProv.GetUserProduct(ctx, accountKey, c.Param("id"))
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, up)
}

// GET /api/admin/marketplace-hub/mercadolivre/categories/:id/attributes
func (h *MarketplaceHubHandler) MLCategoryAttributes(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, mlProv, _, _ := h.buildProviders()
	categoryID := c.Param("id")
	requiredOnly := strings.EqualFold(c.Query("required_only"), "true")

	attrs, err := mlProv.GetCategoryAttributes(ctx, accountKey, categoryID)
	if err != nil {
		writeHubError(c, err)
		return
	}
	if requiredOnly {
		filtered := make([]map[string]any, 0)
		for _, a := range attrs {
			tags, _ := a["tags"].(map[string]any)
			req, _ := tags["required"].(bool)
			catReq, _ := tags["catalog_required"].(bool)
			if req || catReq {
				filtered = append(filtered, a)
			}
		}
		attrs = filtered
	}
	c.JSON(http.StatusOK, gin.H{
		"category_id": categoryID,
		"count":       len(attrs),
		"attributes":  attrs,
	})
}

// POST /api/admin/marketplace-hub/mercadolivre/pictures/upload
func (h *MarketplaceHubHandler) MLUploadPicture(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		writeHubError(c, hubdomain.NewBadRequest("MISSING_FILE", "Envie a imagem como multipart/form-data no campo 'file'.", err.Error()))
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 12<<20))
	if err != nil {
		writeHubError(c, err)
		return
	}

	_, mlProv, _, _ := h.buildProviders()
	pic, err := mlProv.UploadPicture(ctx, accountKey, header.Filename, data)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusCreated, pic)
}

func parseStoreMetricsOptions(c *gin.Context, accountKey string, defaultDays, defaultMaxItems, maxDays int) (hubdomain.StoreMetricsOptions, error) {
	opts := hubdomain.StoreMetricsOptions{
		AccountKey: accountKey,
		Days:       hubml.ParseIntQuery(c.Query("days"), defaultDays, 1, maxDays),
		DateFrom:   strings.TrimSpace(c.Query("date_from")),
		DateTo:     strings.TrimSpace(c.Query("date_to")),
		MaxItems:   hubml.ParseIntQuery(c.Query("max_items"), defaultMaxItems, 1, 200),
	}
	if opts.DateFrom != "" || opts.DateTo != "" {
		resolved, err := hubdomain.ResolveMetricsDateRange(time.Now().UTC(), opts.Days, opts.DateFrom, opts.DateTo, maxDays)
		if err != nil {
			return opts, err
		}
		opts.Days = resolved.Days
		opts.DateFrom = resolved.DateFrom
		opts.DateTo = resolved.DateTo
	}
	return opts, nil
}

// GET /api/admin/marketplace-hub/mercadolivre/metrics/overview
func (h *MarketplaceHubHandler) MLMetricsOverview(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	opts, err := parseStoreMetricsOptions(c, accountKey, 30, 50, 150)
	if err != nil {
		writeHubError(c, err)
		return
	}
	_, mlProv, _, _ := h.buildProviders()
	metrics, err := mlProv.CollectStoreMetrics(ctx, opts)
	if err != nil {
		writeHubError(c, err)
		return
	}
	enrichStoreMetricsWithAZ3DFinancials(database.DB, getTenantID(c), &metrics)
	c.JSON(http.StatusOK, metrics)
}

// GET /api/admin/marketplace-hub/mercadolivre/metrics/report.pdf
func (h *MarketplaceHubHandler) MLMetricsReportPDF(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	opts, err := parseStoreMetricsOptions(c, accountKey, 30, 50, 150)
	if err != nil {
		writeHubError(c, err)
		return
	}
	_, mlProv, _, _ := h.buildProviders()
	metrics, err := mlProv.CollectStoreMetrics(ctx, opts)
	if err != nil {
		writeHubError(c, err)
		return
	}
	enrichStoreMetricsWithAZ3DFinancials(database.DB, getTenantID(c), &metrics)
	writeHubMetricsPDF(c, metrics)
}

// POST /api/admin/marketplace-hub/mercadolivre/metrics/report.pdf
func (h *MarketplaceHubHandler) MLRenderMetricsPDF(c *gin.Context) {
	var metrics hubdomain.StoreMetricsReport
	if err := decodeHubJSON(c, &metrics); err != nil {
		writeHubError(c, err)
		return
	}
	if metrics.Marketplace == "" {
		metrics.Marketplace = hubdomain.MarketplaceMercadoLivre
	}
	if metrics.GeneratedAt.IsZero() {
		metrics.GeneratedAt = time.Now().UTC()
	}
	if len(metrics.Recommendations) == 0 {
		metrics.Recommendations = hubml.BuildRecommendations(metrics)
	}
	writeHubMetricsPDF(c, metrics)
}

// =============================================================================
// Shopee Helpers + Store Metrics + Executive PDF Report
// =============================================================================

// POST /api/admin/marketplace-hub/shopee/parse-url
func (h *MarketplaceHubHandler) ShopeeParseURL(c *gin.Context) {
	var body struct {
		Reference string `json:"reference"`
	}
	if err := decodeHubJSON(c, &body); err != nil {
		writeHubError(c, err)
		return
	}
	parsed, err := hubshopee.ParseReference(body.Reference)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, parsed)
}

// GET /api/admin/marketplace-hub/shopee/items/:id
func (h *MarketplaceHubHandler) ShopeeGetItem(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	itemID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || itemID <= 0 {
		writeHubError(c, hubdomain.NewBadRequest("INVALID_ITEM_ID", "item_id da Shopee deve ser numérico.", nil))
		return
	}
	_, _, shProv, _ := h.buildProviders()
	item, _, err := shProv.GetItemBaseInfo(ctx, accountKey, itemID)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

// GET /api/admin/marketplace-hub/shopee/items/:id/models
func (h *MarketplaceHubHandler) ShopeeGetItemModels(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	itemID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || itemID <= 0 {
		writeHubError(c, hubdomain.NewBadRequest("INVALID_ITEM_ID", "item_id da Shopee deve ser numérico.", nil))
		return
	}
	_, _, shProv, _ := h.buildProviders()
	modelsRes, err := shProv.GetModelListRaw(ctx, accountKey, itemID)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, modelsRes)
}

// POST /api/admin/marketplace-hub/shopee/items/:id/variations
func (h *MarketplaceHubHandler) ShopeeInitVariations(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	itemID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || itemID <= 0 {
		writeHubError(c, hubdomain.NewBadRequest("INVALID_ITEM_ID", "item_id da Shopee deve ser numérico.", nil))
		return
	}
	var req struct {
		VariationTierName string                     `json:"variation_tier_name"`
		FallbackPrice     float64                    `json:"fallback_price"`
		FallbackStock     int                        `json:"fallback_stock"`
		Variations        []hubdomain.VariationInput `json:"variations"`
	}
	if err := decodeHubJSON(c, &req); err != nil {
		writeHubError(c, err)
		return
	}
	_, _, shProv, _ := h.buildProviders()
	res, err := shProv.ApplyItemVariations(ctx, accountKey, itemID, req.VariationTierName, req.FallbackPrice, req.FallbackStock, req.Variations)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"item_id":    itemID,
		"variations": len(req.Variations),
		"response":   res,
	})
}

// GET /api/admin/marketplace-hub/shopee/categories/:id/attributes
func (h *MarketplaceHubHandler) ShopeeCategoryAttributes(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	catID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || catID <= 0 {
		writeHubError(c, hubdomain.NewBadRequest("INVALID_CATEGORY_ID", "category_id da Shopee deve ser numérico.", nil))
		return
	}
	_, _, shProv, _ := h.buildProviders()
	attrs, err := shProv.GetCategoryAttributes(ctx, accountKey, catID, c.Query("language"))
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, attrs)
}

// GET /api/admin/marketplace-hub/shopee/logistics
func (h *MarketplaceHubHandler) ShopeeLogistics(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, _, shProv, _ := h.buildProviders()
	channels, err := shProv.GetLogisticsChannels(ctx, accountKey)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, channels)
}

// POST /api/admin/marketplace-hub/shopee/pictures/upload
func (h *MarketplaceHubHandler) ShopeeUploadPicture(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		writeHubError(c, hubdomain.NewBadRequest("MISSING_FILE", "Envie a imagem como multipart/form-data no campo 'file'.", err.Error()))
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 12<<20))
	if err != nil {
		writeHubError(c, err)
		return
	}

	_, _, shProv, _ := h.buildProviders()
	res, err := shProv.UploadImage(ctx, accountKey, header.Filename, data)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// GET /api/admin/marketplace-hub/shopee/metrics/overview
func (h *MarketplaceHubHandler) ShopeeMetricsOverview(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	opts, err := parseStoreMetricsOptions(c, accountKey, 30, 100, 150)
	if err != nil {
		writeHubError(c, err)
		return
	}
	_, _, shProv, _ := h.buildProviders()
	metrics, err := shProv.CollectStoreMetrics(ctx, opts)
	if err != nil {
		writeHubError(c, err)
		return
	}
	enrichStoreMetricsWithAZ3DFinancials(database.DB, getTenantID(c), &metrics)
	c.JSON(http.StatusOK, metrics)
}

// GET /api/admin/marketplace-hub/shopee/metrics/report.pdf
func (h *MarketplaceHubHandler) ShopeeMetricsReportPDF(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	opts, err := parseStoreMetricsOptions(c, accountKey, 30, 100, 150)
	if err != nil {
		writeHubError(c, err)
		return
	}
	_, _, shProv, _ := h.buildProviders()
	metrics, err := shProv.CollectStoreMetrics(ctx, opts)
	if err != nil {
		writeHubError(c, err)
		return
	}
	enrichStoreMetricsWithAZ3DFinancials(database.DB, getTenantID(c), &metrics)
	writeHubMetricsPDF(c, metrics)
}

// POST /api/admin/marketplace-hub/shopee/metrics/report.pdf
func (h *MarketplaceHubHandler) ShopeeRenderMetricsPDF(c *gin.Context) {
	var metrics hubdomain.StoreMetricsReport
	if err := decodeHubJSON(c, &metrics); err != nil {
		writeHubError(c, err)
		return
	}
	if metrics.Marketplace == "" {
		metrics.Marketplace = hubdomain.MarketplaceShopee
	}
	if metrics.GeneratedAt.IsZero() {
		metrics.GeneratedAt = time.Now().UTC()
	}
	if len(metrics.Recommendations) == 0 {
		metrics.Recommendations = hubshopee.BuildRecommendations(metrics)
	}
	writeHubMetricsPDF(c, metrics)
}

// POST /api/admin/marketplace-hub/all/metrics/report.pdf
func (h *MarketplaceHubHandler) AllRenderMetricsPDF(c *gin.Context) {
	var metrics hubdomain.StoreMetricsReport
	if err := decodeHubJSON(c, &metrics); err != nil {
		writeHubError(c, err)
		return
	}
	metrics.Marketplace = hubdomain.MarketplaceAll
	if metrics.GeneratedAt.IsZero() {
		metrics.GeneratedAt = time.Now().UTC()
	}
	writeHubMetricsPDF(c, metrics)
}

// =============================================================================
// Amazon SP-API Helpers
// =============================================================================

// POST /api/admin/marketplace-hub/amazon/parse-url
func (h *MarketplaceHubHandler) AmazonParseURL(c *gin.Context) {
	var body struct {
		Reference string `json:"reference"`
	}
	if err := decodeHubJSON(c, &body); err != nil {
		writeHubError(c, err)
		return
	}
	parsed, err := hubamazon.ParseReference(body.Reference)
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, parsed)
}

// GET /api/admin/marketplace-hub/amazon/listings/:sku
func (h *MarketplaceHubHandler) AmazonGetListing(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, _, _, amzProv := h.buildProviders()
	item, _, err := amzProv.GetListingsItem(ctx, accountKey, c.Param("sku"))
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

// GET /api/admin/marketplace-hub/amazon/catalog/:asin
func (h *MarketplaceHubHandler) AmazonGetCatalog(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, _, _, amzProv := h.buildProviders()
	item, _, err := amzProv.GetCatalogItem(ctx, accountKey, c.Param("asin"))
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

// GET /api/admin/marketplace-hub/amazon/product-types/:type
func (h *MarketplaceHubHandler) AmazonProductTypeDefinition(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	_, _, _, amzProv := h.buildProviders()
	def, err := amzProv.GetProductTypeDefinition(ctx, accountKey, c.Param("type"))
	if err != nil {
		writeHubError(c, err)
		return
	}
	c.JSON(http.StatusOK, def)
}

// POST /api/admin/marketplace-hub/amazon/pictures/upload
// Saves a validated product image and returns a public HTTPS URL suitable for Amazon SP-API media_location.
func (h *MarketplaceHubHandler) AmazonUploadPicture(c *gin.Context) {
	tenantID := getTenantID(c)
	file, err := c.FormFile("file")
	if err != nil {
		writeHubError(c, hubdomain.NewBadRequest("MISSING_FILE", "Envie a imagem como multipart/form-data no campo 'file'.", err.Error()))
		return
	}
	if h.cfg != nil && h.cfg.MaxUploadBytes > 0 && file.Size > h.cfg.MaxUploadBytes {
		writeHubError(c, hubdomain.NewBadRequest("FILE_TOO_LARGE", "Imagem acima do tamanho máximo permitido.", nil))
		return
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowed := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}
	if !allowed[ext] {
		writeHubError(c, hubdomain.NewBadRequest("INVALID_IMAGE_FORMAT", "Formato inválido. Use JPG, PNG ou WEBP.", nil))
		return
	}

	dir := filepath.Join("uploads", "products", strconv.Itoa(int(tenantID)))
	if err := os.MkdirAll(dir, 0755); err != nil {
		writeHubError(c, err)
		return
	}
	filename := fmt.Sprintf("amz-%d%s", time.Now().UnixNano(), ext)
	destination := filepath.Join(dir, filename)
	if err := c.SaveUploadedFile(file, destination); err != nil {
		writeHubError(c, err)
		return
	}

	relPath := "/" + filepath.ToSlash(destination)
	publicBase := strings.TrimRight(strings.TrimSpace(os.Getenv("API_PUBLIC_BASE_URL")), "/")
	if publicBase == "" && c.Request != nil && c.Request.Host != "" {
		scheme := "https"
		if c.Request.TLS == nil && strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "") {
			scheme = "http"
		} else if proto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); proto != "" {
			scheme = proto
		}
		publicBase = scheme + "://" + c.Request.Host
	}
	fullURL := publicBase + relPath
	c.JSON(http.StatusCreated, gin.H{
		"url":        fullURL,
		"secure_url": fullURL,
		"path":       relPath,
	})
}

// GET /api/admin/marketplace-hub/amazon/metrics/overview
func (h *MarketplaceHubHandler) AmazonMetricsOverview(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	opts, err := parseStoreMetricsOptions(c, accountKey, 30, 50, 150)
	if err != nil {
		writeHubError(c, err)
		return
	}
	_, _, _, amzProv := h.buildProviders()
	metrics, err := amzProv.CollectStoreMetrics(ctx, opts)
	if err != nil {
		writeHubError(c, err)
		return
	}
	enrichStoreMetricsWithAZ3DFinancials(database.DB, getTenantID(c), &metrics)
	c.JSON(http.StatusOK, metrics)
}

// GET /api/admin/marketplace-hub/amazon/metrics/report.pdf
func (h *MarketplaceHubHandler) AmazonMetricsReportPDF(c *gin.Context) {
	ctx, accountKey := h.tenantCtx(c)
	opts, err := parseStoreMetricsOptions(c, accountKey, 30, 50, 150)
	if err != nil {
		writeHubError(c, err)
		return
	}
	_, _, _, amzProv := h.buildProviders()
	metrics, err := amzProv.CollectStoreMetrics(ctx, opts)
	if err != nil {
		writeHubError(c, err)
		return
	}
	enrichStoreMetricsWithAZ3DFinancials(database.DB, getTenantID(c), &metrics)
	writeHubMetricsPDF(c, metrics)
}

// POST /api/admin/marketplace-hub/amazon/metrics/report.pdf
func (h *MarketplaceHubHandler) AmazonRenderMetricsPDF(c *gin.Context) {
	var metrics hubdomain.StoreMetricsReport
	if err := decodeHubJSON(c, &metrics); err != nil {
		writeHubError(c, err)
		return
	}
	if metrics.Marketplace == "" {
		metrics.Marketplace = hubdomain.MarketplaceAmazon
	}
	if metrics.GeneratedAt.IsZero() {
		metrics.GeneratedAt = time.Now().UTC()
	}
	if len(metrics.Recommendations) == 0 {
		metrics.Recommendations = hubamazon.BuildRecommendations(metrics)
	}
	writeHubMetricsPDF(c, metrics)
}

func writeHubMetricsPDF(c *gin.Context, metrics hubdomain.StoreMetricsReport) {
	pdfBytes, err := hubreport.GenerateStoreMetricsPDF(metrics)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Falha ao gerar o relatório PDF.",
			"code":    "PDF_GENERATION_FAILED",
			"details": err.Error(),
		})
		return
	}

	slug := strings.ToLower(strings.TrimSpace(metrics.Seller.Nickname))
	if slug == "" {
		slug = strings.ToLower(strings.TrimSpace(metrics.Seller.UserID))
	}
	slug = hubSafeFilenameRe.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "loja"
	}

	mpSlug := string(metrics.Marketplace)
	if mpSlug == "" {
		mpSlug = "mercadolivre"
	} else if mpSlug == string(hubdomain.MarketplaceAll) {
		mpSlug = "consolidado"
	}
	dateTag := metrics.GeneratedAt.UTC().Format("2006-01-02")
	filename := fmt.Sprintf("relatorio-%s-%s-%s.pdf", mpSlug, slug, dateTag)

	disposition := "attachment"
	if strings.EqualFold(c.Query("inline"), "true") {
		disposition = "inline"
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, filename))
	c.Header("Content-Length", strconv.Itoa(len(pdfBytes)))
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}
