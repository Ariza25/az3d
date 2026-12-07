package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"az3d-backend/config"
	hubdomain "az3d-backend/internal/marketplacehub/domain"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
)

type memTenantHubStore struct {
	templates map[uint]map[string]hubdomain.ListingTemplate
	logs      map[uint][]hubdomain.PublishLog
	tokens    map[uint]map[hubdomain.MarketplaceID]hubdomain.OAuthToken
}

func newMemTenantHubStore() *memTenantHubStore {
	return &memTenantHubStore{
		templates: make(map[uint]map[string]hubdomain.ListingTemplate),
		logs:      make(map[uint][]hubdomain.PublishLog),
		tokens:    make(map[uint]map[hubdomain.MarketplaceID]hubdomain.OAuthToken),
	}
}

func (m *memTenantHubStore) Backend() string { return "memory" }
func (m *memTenantHubStore) Close() error    { return nil }
func (m *memTenantHubStore) SaveOAuthState(_ context.Context, _ hubdomain.OAuthState) error {
	return nil
}
func (m *memTenantHubStore) ConsumeOAuthState(_ context.Context, _ string, _ hubdomain.MarketplaceID) (*hubdomain.OAuthState, error) {
	return nil, nil
}
func (m *memTenantHubStore) UpsertOAuthToken(ctx context.Context, tok hubdomain.OAuthToken) error {
	tid := hubdomain.TenantIDFromContext(ctx)
	if m.tokens[tid] == nil {
		m.tokens[tid] = make(map[hubdomain.MarketplaceID]hubdomain.OAuthToken)
	}
	m.tokens[tid][tok.Marketplace] = tok
	return nil
}
func (m *memTenantHubStore) GetOAuthToken(ctx context.Context, mp hubdomain.MarketplaceID, _ string) (*hubdomain.OAuthToken, error) {
	tid := hubdomain.TenantIDFromContext(ctx)
	if byMP, ok := m.tokens[tid]; ok {
		if tok, exists := byMP[mp]; exists {
			cp := tok
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *memTenantHubStore) SaveTemplate(ctx context.Context, tpl hubdomain.ListingTemplate) error {
	tid := hubdomain.TenantIDFromContext(ctx)
	if m.templates[tid] == nil {
		m.templates[tid] = make(map[string]hubdomain.ListingTemplate)
	}
	now := time.Now().UTC()
	tpl.CreatedAt = now
	tpl.UpdatedAt = now
	m.templates[tid][tpl.ID] = tpl
	return nil
}
func (m *memTenantHubStore) GetTemplate(ctx context.Context, id string) (*hubdomain.ListingTemplate, error) {
	tid := hubdomain.TenantIDFromContext(ctx)
	if byID, ok := m.templates[tid]; ok {
		if tpl, exists := byID[id]; exists {
			cp := tpl
			return &cp, nil
		}
	}
	return nil, hubdomain.NewNotFound("TEMPLATE_NOT_FOUND", "Template nao encontrado.")
}
func (m *memTenantHubStore) ListTemplates(ctx context.Context, mp hubdomain.MarketplaceID) ([]hubdomain.ListingTemplate, error) {
	tid := hubdomain.TenantIDFromContext(ctx)
	var out []hubdomain.ListingTemplate
	for _, tpl := range m.templates[tid] {
		if mp != "" && tpl.Marketplace != mp {
			continue
		}
		out = append(out, tpl)
	}
	return out, nil
}
func (m *memTenantHubStore) DeleteTemplate(ctx context.Context, id string) error {
	tid := hubdomain.TenantIDFromContext(ctx)
	if byID, ok := m.templates[tid]; ok {
		if _, exists := byID[id]; exists {
			delete(byID, id)
			return nil
		}
	}
	return hubdomain.NewNotFound("TEMPLATE_NOT_FOUND", "Template nao encontrado.")
}
func (m *memTenantHubStore) SavePublishLog(ctx context.Context, entry hubdomain.PublishLog) error {
	tid := hubdomain.TenantIDFromContext(ctx)
	entry.CreatedAt = time.Now().UTC()
	m.logs[tid] = append(m.logs[tid], entry)
	return nil
}
func (m *memTenantHubStore) ListPublishLogs(ctx context.Context, mp hubdomain.MarketplaceID, limit int) ([]hubdomain.PublishLog, error) {
	tid := hubdomain.TenantIDFromContext(ctx)
	var out []hubdomain.PublishLog
	for _, entry := range m.logs[tid] {
		if mp != "" && entry.Marketplace != mp {
			continue
		}
		out = append(out, entry)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func newTestHubRouter(handler *MarketplaceHubHandler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		tid := uint(1)
		if c.GetHeader("X-Test-Tenant") == "2" {
			tid = 2
		}
		c.Set("tenantID", tid)
		c.Next()
	})
	hub := r.Group("/api/admin/marketplace-hub")
	hub.GET("/status", handler.GetHubStatus)
	hub.POST("/templates/import/json", handler.ImportTemplateRawJSON)
	hub.GET("/templates", handler.ListTemplates)
	hub.GET("/templates/:id", handler.GetTemplate)
	hub.DELETE("/templates/:id", handler.DeleteTemplate)
	hub.POST("/listings/preview", handler.PreviewListing)
	hub.POST("/mercadolivre/parse-url", handler.MLParseURL)
	hub.POST("/shopee/parse-url", handler.ShopeeParseURL)
	hub.POST("/amazon/parse-url", handler.AmazonParseURL)
	hub.POST("/mercadolivre/metrics/report.pdf", handler.MLRenderMetricsPDF)
	hub.POST("/shopee/metrics/report.pdf", handler.ShopeeRenderMetricsPDF)
	return r
}

func TestMarketplaceHubTenantTemplateIsolationAndCompliancePreview(t *testing.T) {
	store := newMemTenantHubStore()
	h := NewMarketplaceHubHandler(&config.Config{}, store)
	router := newTestHubRouter(h)

	// 1. Import raw ML User Products JSON under Tenant 1
	importBody := `{
		"marketplace": "mercadolivre",
		"name": "Molde Suporte 3D",
		"description": "Suporte impresso em 3D PLA de alta resistencia.",
		"raw_listing_json": {
			"id": "MLB7513260754",
			"user_product_id": "MLBU4923385535",
			"family_name": "Suporte Headset 3D",
			"category_id": "MLB12345",
			"price": 79.90,
			"available_quantity": 5,
			"currency_id": "BRL",
			"listing_type_id": "gold_special",
			"condition": "new",
			"pictures": [{"secure_url": "https://cdn.example.com/template-photo.jpg"}]
		}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/admin/marketplace-hub/templates/import/json", strings.NewReader(importBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on import, got %d: %s", rec.Code, rec.Body.String())
	}

	var tpl hubdomain.ListingTemplate
	if err := json.Unmarshal(rec.Body.Bytes(), &tpl); err != nil {
		t.Fatalf("unmarshal imported template: %v", err)
	}
	if tpl.ID == "" || tpl.ModelType != "user_products" {
		t.Fatalf("expected user_products template with ID, got id=%q model=%q", tpl.ID, tpl.ModelType)
	}

	// 2. Tenant 2 MUST NOT see Tenant 1's template
	reqT2 := httptest.NewRequest(http.MethodGet, "/api/admin/marketplace-hub/templates/"+tpl.ID, nil)
	reqT2.Header.Set("X-Test-Tenant", "2")
	recT2 := httptest.NewRecorder()
	router.ServeHTTP(recT2, reqT2)
	if recT2.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-tenant template access, got %d", recT2.Code)
	}

	// 3. Preview with policy violation (reused picture + whatsapp in description)
	badPreview := map[string]any{
		"template_id": tpl.ID,
		"family_name": "Suporte Controle PS5 3D",
		"price":       89.90,
		"description": "Chame no WhatsApp 11999998888",
	}
	badBytes, _ := json.Marshal(badPreview)
	reqBad := httptest.NewRequest(http.MethodPost, "/api/admin/marketplace-hub/listings/preview", bytes.NewReader(badBytes))
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	router.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusOK {
		t.Fatalf("expected 200 on preview, got %d: %s", recBad.Code, recBad.Body.String())
	}
	var badPrepared hubdomain.PreparedListing
	if err := json.Unmarshal(recBad.Body.Bytes(), &badPrepared); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if badPrepared.Compliance.Passed {
		t.Fatal("expected compliance to fail on reused pictures and WhatsApp contact")
	}

	// 4. Clean preview with fresh picture and clean description passes compliance
	goodPreview := map[string]any{
		"template_id":        tpl.ID,
		"family_name":        "Suporte Controle PS5 3D",
		"price":              89.90,
		"available_quantity": 10,
		"description":        "Suporte ergonomico fabricado em PLA Premium com base antiderrapante.",
		"pictures":           []map[string]string{{"source": "https://cdn.example.com/new-ps5-stand.jpg"}},
	}
	goodBytes, _ := json.Marshal(goodPreview)
	reqGood := httptest.NewRequest(http.MethodPost, "/api/admin/marketplace-hub/listings/preview", bytes.NewReader(goodBytes))
	reqGood.Header.Set("Content-Type", "application/json")
	recGood := httptest.NewRecorder()
	router.ServeHTTP(recGood, reqGood)
	if recGood.Code != http.StatusOK {
		t.Fatalf("expected 200 on clean preview, got %d: %s", recGood.Code, recGood.Body.String())
	}
	var goodPrepared hubdomain.PreparedListing
	if err := json.Unmarshal(recGood.Body.Bytes(), &goodPrepared); err != nil {
		t.Fatalf("decode clean preview: %v", err)
	}
	if !goodPrepared.Compliance.Passed {
		t.Fatalf("expected clean preview to pass compliance, got errors: %+v", goodPrepared.Compliance.Errors)
	}
}

func TestMarketplaceHubRenderPDFAndParseURLs(t *testing.T) {
	store := newMemTenantHubStore()
	h := NewMarketplaceHubHandler(&config.Config{}, store)
	router := newTestHubRouter(h)

	// Parse URL check
	reqParse := httptest.NewRequest(
		http.MethodPost,
		"/api/admin/marketplace-hub/mercadolivre/parse-url",
		strings.NewReader(`{"reference":"https://www.mercadolivre.com.br/publicacoes/MLBU4923385535/modificar/family_detail_form?item_id=MLB7513260754"}`),
	)
	reqParse.Header.Set("Content-Type", "application/json")
	recParse := httptest.NewRecorder()
	router.ServeHTTP(recParse, reqParse)
	if recParse.Code != http.StatusOK {
		t.Fatalf("expected 200 on parse-url, got %d: %s", recParse.Code, recParse.Body.String())
	}
	if !strings.Contains(recParse.Body.String(), "MLB7513260754") || !strings.Contains(recParse.Body.String(), "MLBU4923385535") {
		t.Fatalf("unexpected parse-url body: %s", recParse.Body.String())
	}

	// Render PDF from JSON snapshot
	snapshot := hubdomain.StoreMetricsReport{
		Marketplace: hubdomain.MarketplaceMercadoLivre,
		PeriodDays:  30,
		Seller: hubdomain.SellerProfileMetrics{
			UserID:          "123456",
			Nickname:        "AZ3D_STUDIO",
			ReputationLabel: "Verde",
		},
		Sales: hubdomain.SalesMetrics{
			PeriodOrders: 18,
			PaidOrders:   17,
			GrossRevenue: 2450.50,
			CurrencyID:   "BRL",
		},
	}
	body, _ := json.Marshal(snapshot)
	reqPDF := httptest.NewRequest(http.MethodPost, "/api/admin/marketplace-hub/mercadolivre/metrics/report.pdf", bytes.NewReader(body))
	reqPDF.Header.Set("Content-Type", "application/json")
	recPDF := httptest.NewRecorder()
	router.ServeHTTP(recPDF, reqPDF)
	if recPDF.Code != http.StatusOK {
		t.Fatalf("expected 200 on PDF render, got %d: %s", recPDF.Code, recPDF.Body.String())
	}
	if ct := recPDF.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("expected application/pdf, got %q", ct)
	}
	if !bytes.HasPrefix(recPDF.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("expected PDF magic header, got %q", recPDF.Body.Bytes()[:min(12, recPDF.Body.Len())])
	}
	if disp := recPDF.Header().Get("Content-Disposition"); !strings.Contains(disp, "relatorio-mercadolivre-az3d_studio") {
		t.Fatalf("unexpected Content-Disposition: %q", disp)
	}
}

func TestAZ3DFinancialEnrichmentAndSyncedOrdersFallback(t *testing.T) {
	report := hubdomain.StoreMetricsReport{
		Marketplace: hubdomain.MarketplaceMercadoLivre,
		PeriodDays:  30,
		Traffic: hubdomain.TrafficMetrics{
			TotalVisits: 200,
		},
		Items: []hubdomain.ListingMetric{
			{
				ID:                "MLB100",
				Title:             "Kit Vasos Decorativos",
				Price:             64.90,
				AvailableQuantity: 10,
				SoldQuantity:      25,
				PeriodVisits:      100,
			},
			{
				ID:                "MLB200",
				SellerSKU:         "VASO-BEGE",
				Title:             "Vasinho Cafezinho",
				Price:             30.90,
				AvailableQuantity: 5,
				SoldQuantity:      12,
				PeriodVisits:      50,
			},
		},
	}

	extOrders := []models.ExternalMarketplaceOrder{
		{
			ExternalOrderID: "9001",
			ExternalStatus:  "paid",
			Currency:        "BRL",
			GrossAmount:     129.80,
			MarketplaceFees: 23.36,
			ShippingCost:    18.00,
			DiscountAmount:  5.00,
			Items: []models.ExternalMarketplaceOrderItem{
				{
					ExternalItemID: "MLB100",
					Quantity:       2,
					UnitPrice:      64.90,
					GrossAmount:    129.80,
					FeeAmount:      23.36,
					DiscountAmount: 5.00,
				},
			},
		},
		{
			ExternalOrderID: "9002",
			ExternalStatus:  "paid",
			Currency:        "BRL",
			GrossAmount:     30.90,
			MarketplaceFees: 6.18,
			Items: []models.ExternalMarketplaceOrderItem{
				{
					ExternalItemID: "MLB200",
					Quantity:       1,
					UnitPrice:      30.90,
					GrossAmount:    30.90,
					FeeAmount:      6.18,
				},
			},
		},
	}

	applySyncedOrdersToReport(&report, extOrders)
	applyAZ3DFinancialEnrichment(
		&report,
		map[string]uint{"MLB100": 10},
		map[string]uint{"vaso-bege": 20},
		map[uint]float64{10: 14.50, 20: 7.00},
		15.00, // fixed monthly cost (30d -> 15.00)
	)

	if report.Sales.DataSource != "az3d_synced_orders" {
		t.Errorf("DataSource = %q, want az3d_synced_orders", report.Sales.DataSource)
	}
	if report.Sales.PaidOrders != 2 || report.Sales.UnitsSold != 3 {
		t.Errorf("PaidOrders=%d UnitsSold=%d, want 2 and 3", report.Sales.PaidOrders, report.Sales.UnitsSold)
	}
	if report.Sales.GrossRevenue != 160.70 {
		t.Errorf("GrossRevenue = %.2f, want 160.70", report.Sales.GrossRevenue)
	}
	if report.Sales.TotalMarketplaceCosts != 52.54 {
		t.Errorf("TotalMarketplaceCosts = %.2f, want 52.54", report.Sales.TotalMarketplaceCosts)
	}
	if report.Sales.NetRevenue != 108.16 {
		t.Errorf("NetRevenue = %.2f, want 108.16", report.Sales.NetRevenue)
	}
	// Product cost: 2 * 14.50 + 1 * 7.00 = 36.00; Fixed period = 15.00 -> NetProfit = 108.16 - 36.00 - 15.00 = 57.16
	if report.Sales.TotalProductCost != 36.00 {
		t.Errorf("TotalProductCost = %.2f, want 36.00", report.Sales.TotalProductCost)
	}
	if report.Sales.NetProfit != 57.16 {
		t.Errorf("NetProfit = %.2f, want 57.16", report.Sales.NetProfit)
	}
	if report.Sales.CostCoveragePct != 100 {
		t.Errorf("CostCoveragePct = %.2f, want 100", report.Sales.CostCoveragePct)
	}
	if report.Catalog.TotalStockUnits != 15 || report.Catalog.InventoryRetailValue != 803.50 {
		t.Errorf("Catalog inventory = %d / %.2f, want 15 / 803.50", report.Catalog.TotalStockUnits, report.Catalog.InventoryRetailValue)
	}
	if !report.Items[0].HasProductCost || report.Items[0].PeriodNetProfit != 54.44 {
		t.Errorf("MLB100 financials unexpected: %+v", report.Items[0])
	}
	if !report.Items[1].HasProductCost || report.Items[1].PeriodNetProfit != 17.72 {
		t.Errorf("MLB200 financials unexpected: %+v", report.Items[1])
	}
}
