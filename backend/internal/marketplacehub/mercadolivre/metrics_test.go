package mercadolivre

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"az3d-backend/internal/marketplacehub/config"
	"az3d-backend/internal/marketplacehub/domain"
)

type fakeHubStore struct {
	token *domain.OAuthToken
}

func (f *fakeHubStore) Backend() string { return "fake" }
func (f *fakeHubStore) Close() error    { return nil }
func (f *fakeHubStore) SaveOAuthState(context.Context, domain.OAuthState) error {
	return nil
}
func (f *fakeHubStore) ConsumeOAuthState(context.Context, string, domain.MarketplaceID) (*domain.OAuthState, error) {
	return nil, nil
}
func (f *fakeHubStore) UpsertOAuthToken(_ context.Context, tok domain.OAuthToken) error {
	cp := tok
	f.token = &cp
	return nil
}
func (f *fakeHubStore) GetOAuthToken(context.Context, domain.MarketplaceID, string) (*domain.OAuthToken, error) {
	return f.token, nil
}
func (f *fakeHubStore) SaveTemplate(context.Context, domain.ListingTemplate) error { return nil }
func (f *fakeHubStore) GetTemplate(context.Context, string) (*domain.ListingTemplate, error) {
	return nil, nil
}
func (f *fakeHubStore) ListTemplates(context.Context, domain.MarketplaceID) ([]domain.ListingTemplate, error) {
	return nil, nil
}
func (f *fakeHubStore) DeleteTemplate(context.Context, string) error { return nil }
func (f *fakeHubStore) SavePublishLog(context.Context, domain.PublishLog) error {
	return nil
}
func (f *fakeHubStore) ListPublishLogs(context.Context, domain.MarketplaceID, int) ([]domain.PublishLog, error) {
	return nil, nil
}

func newTestProvider(apiURL string) *Provider {
	store := &fakeHubStore{
		token: &domain.OAuthToken{
			Marketplace: domain.MarketplaceMercadoLivre,
			AccountKey:  "default",
			AccessToken: "test-token",
			SellerID:    "3624201494",
			ExpiresAt:   time.Now().Add(time.Hour),
		},
	}
	return NewProvider(config.MercadoLivreConfig{
		APIBaseURL: apiURL,
	}, store, &http.Client{Timeout: 5 * time.Second})
}

func TestDecodeItemVisitsPayload(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		itemID string
		want   int
	}{
		{
			name:   "array response",
			body:   `[{"item_id":"MLB5133590971","date_from":"2026-09-07T00:00:00Z","date_to":"2026-12-06T00:00:00Z","total_visits":142}]`,
			itemID: "MLB5133590971",
			want:   142,
		},
		{
			name:   "object response",
			body:   `{"item_id":"MLB5133590971","total_visits":88}`,
			itemID: "MLB5133590971",
			want:   88,
		},
		{
			name:   "map response",
			body:   `{"MLB5133590971":55}`,
			itemID: "MLB5133590971",
			want:   55,
		},
		{
			name:   "empty array",
			body:   `[]`,
			itemID: "MLB5133590971",
			want:   0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeItemVisitsPayload([]byte(tc.body), tc.itemID)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestGetItemVisitsRange_ArrayAndFallback(t *testing.T) {
	t.Run("parses array response from /items/visits", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/items/visits" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"item_id": "MLB123", "total_visits": 73},
			})
		}))
		defer srv.Close()

		p := newTestProvider(srv.URL)
		got, err := p.GetItemVisitsRange(context.Background(), "default", "MLB123", time.Now().AddDate(0, 0, -30), time.Now())
		if err != nil {
			t.Fatalf("GetItemVisitsRange failed: %v", err)
		}
		if got != 73 {
			t.Errorf("got %d, want 73", got)
		}
	})

	t.Run("falls back to /items/{id}/visits/time_window on error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/items/visits":
				http.Error(w, `{"error":"bad_request"}`, http.StatusBadRequest)
			case "/items/MLB123/visits/time_window":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"item_id":      "MLB123",
					"total_visits": 39,
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		p := newTestProvider(srv.URL)
		got, err := p.GetItemVisitsRange(context.Background(), "default", "MLB123", time.Now().AddDate(0, 0, -30), time.Now())
		if err != nil {
			t.Fatalf("GetItemVisitsRange fallback failed: %v", err)
		}
		if got != 39 {
			t.Errorf("got %d, want 39", got)
		}
	})
}

func TestSearchSellerOrders_FallbackAndPolicyAgentDetail(t *testing.T) {
	t.Run("falls back from 400 date_created to date_closed", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.URL.Query().Get("order.date_created.from") != "" {
				http.Error(w, `{"error":"bad_request","message":"invalid date_created"}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"paging": map[string]any{"total": 1, "limit": 50, "offset": 0},
				"results": []map[string]any{
					{
						"id":           9001,
						"status":       "paid",
						"total_amount": 64.90,
						"paid_amount":  64.90,
						"currency_id":  "BRL",
					},
				},
			})
		}))
		defer srv.Close()

		p := newTestProvider(srv.URL)
		orders, total, err := p.SearchSellerOrders(context.Background(), "default", "3624201494", time.Now().AddDate(0, 0, -30), time.Now(), 50)
		if err != nil {
			t.Fatalf("SearchSellerOrders fallback failed: %v", err)
		}
		if calls < 2 {
			t.Errorf("expected at least 2 calls (initial + fallback), got %d", calls)
		}
		if total != 1 || len(orders) != 1 || orders[0].ID != 9001 {
			t.Errorf("unexpected orders result: total=%d len=%d", total, len(orders))
		}
	})

	t.Run("falls back to local filter when date-filtered query returns 200 empty", func(t *testing.T) {
		now := time.Now().UTC()
		recentDate := now.AddDate(0, 0, -5).Format("2006-01-02T15:04:05.000-00:00")
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			q := r.URL.Query()
			if q.Get("order.date_created.from") != "" || q.Get("order.date_closed.from") != "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"paging":  map[string]any{"total": 0, "limit": 50, "offset": 0},
					"results": []any{},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"paging": map[string]any{"total": 1, "limit": 50, "offset": 0},
				"results": []map[string]any{
					{
						"id":           9002,
						"status":       "paid",
						"date_created": recentDate,
						"date_closed":  recentDate,
						"total_amount": 89.90,
						"paid_amount":  89.90,
						"currency_id":  "BRL",
					},
				},
			})
		}))
		defer srv.Close()

		p := newTestProvider(srv.URL)
		orders, total, err := p.SearchSellerOrders(context.Background(), "default", "3624201494", now.AddDate(0, 0, -30), now, 50)
		if err != nil {
			t.Fatalf("SearchSellerOrders empty fallback failed: %v", err)
		}
		if calls < 4 {
			t.Errorf("expected fallback through unfiltered local strategy, got %d calls", calls)
		}
		if total != 1 || len(orders) != 1 || orders[0].ID != 9002 {
			t.Errorf("expected order 9002 from local filter fallback, got total=%d len=%d", total, len(orders))
		}
	})

	t.Run("surfaces clear PolicyAgent detail on 403", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"code":"PA_UNAUTHORIZED_RESULT_FROM_POLICIES","blocked_by":"PolicyAgent","message":"At least one policy returned UNAUTHORIZED.","status":403}`, http.StatusForbidden)
		}))
		defer srv.Close()

		p := newTestProvider(srv.URL)
		_, _, err := p.SearchSellerOrders(context.Background(), "default", "3624201494", time.Now().AddDate(0, 0, -30), time.Now(), 50)
		if err == nil {
			t.Fatal("expected error on 403")
		}
		if !strings.Contains(err.Error(), "PolicyAgent") || !strings.Contains(err.Error(), "DevCenter") {
			t.Errorf("expected PolicyAgent + DevCenter guidance in error, got: %v", err)
		}
	})
}

func TestBuildRecommendations_YellowFromDelaysDoesNotBlameClaims(t *testing.T) {
	report := domain.StoreMetricsReport{
		Marketplace: domain.MarketplaceMercadoLivre,
		Seller: domain.SellerProfileMetrics{
			ReputationLevelID:    "3_yellow",
			ReputationLabel:      "Amarelo (3/5)",
			ClaimsRate:           0.0,
			ClaimsCount:          0,
			DelayedHandlingRate:  0.1351,
			DelayedHandlingCount: 5,
			CancellationsRate:    0.0,
			CancellationsCount:   0,
		},
	}

	recs := BuildRecommendations(report)
	hasDelays := false
	hasClaims := false
	for _, rec := range recs {
		if strings.Contains(strings.ToLower(rec.Title), "atrasos") {
			hasDelays = true
		}
		if strings.Contains(strings.ToLower(rec.Title), "reclama") {
			hasClaims = true
		}
	}
	if !hasDelays {
		t.Errorf("expected critical recommendation for delayed handling time")
	}
	if hasClaims {
		t.Errorf("should NOT emit claims recommendation when ClaimsRate is 0%%")
	}
}

func TestEnrichOrdersFinancialsAndBuildSalesMetrics(t *testing.T) {
	shipCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shipments/555001/costs":
			shipCalls++
			if r.Header.Get("x-format-new") != "true" {
				t.Errorf("expected x-format-new: true header on /shipments/costs")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"senders": []map[string]any{
					{"user_id": 3624201494, "cost": 20.0},
				},
			})
		case "/orders/1001/discounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"details": []map[string]any{
					{
						"items": []map[string]any{
							{"id": "MLB1", "amounts": map[string]any{"seller": 5.0}},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	// Two pack orders sharing the SAME shipment_id=555001 so shipping cost (20.0) must be fetched ONCE and split proportionally (100 vs 100 -> 10 each).
	orders := []OrderRecord{
		{
			ID:          1001,
			Status:      "paid",
			TotalAmount: 100,
			PaidAmount:  100,
			CurrencyID:  "BRL",
			Shipping: struct {
				ID int64 `json:"id"`
			}{ID: 555001},
		},
		{
			ID:          1002,
			Status:      "paid",
			TotalAmount: 100,
			PaidAmount:  100,
			CurrencyID:  "BRL",
			Shipping: struct {
				ID int64 `json:"id"`
			}{ID: 555001},
		},
	}
	if err := json.Unmarshal([]byte(`[{"item":{"id":"MLB1","title":"Vaso A"},"quantity":2,"unit_price":50,"sale_fee":8}]`), &orders[0].OrderItems); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`[{"item":{"id":"MLB2","title":"Vaso B"},"quantity":1,"unit_price":100,"sale_fee":16}]`), &orders[1].OrderItems); err != nil {
		t.Fatal(err)
	}

	p.EnrichOrdersFinancials(context.Background(), "default", "3624201494", orders)
	if shipCalls != 1 {
		t.Fatalf("expected deduplicated shipment cost call count=1, got %d", shipCalls)
	}

	sales, perItem := buildSalesMetrics(orders, 2, 100, true)
	if sales.GrossRevenue != 200 {
		t.Errorf("GrossRevenue = %.2f, want 200", sales.GrossRevenue)
	}
	if sales.TotalSaleFees != 32 {
		t.Errorf("TotalSaleFees = %.2f, want 32", sales.TotalSaleFees)
	}
	if sales.TotalShippingCost != 20 {
		t.Errorf("TotalShippingCost = %.2f, want 20", sales.TotalShippingCost)
	}
	if sales.TotalDiscounts != 5 {
		t.Errorf("TotalDiscounts = %.2f, want 5", sales.TotalDiscounts)
	}
	if sales.TotalMarketplaceCosts != 57 {
		t.Errorf("TotalMarketplaceCosts = %.2f, want 57", sales.TotalMarketplaceCosts)
	}
	if sales.NetRevenue != 143 {
		t.Errorf("NetRevenue = %.2f, want 143", sales.NetRevenue)
	}
	if sales.ConversionRatePct != 2.0 {
		t.Errorf("ConversionRatePct = %.2f, want 2.00", sales.ConversionRatePct)
	}
	if sales.RevenuePerVisit != 2.0 {
		t.Errorf("RevenuePerVisit = %.2f, want 2.00", sales.RevenuePerVisit)
	}
	agg1 := perItem["MLB1"]
	if agg1 == nil || agg1.Units != 2 || agg1.SaleFees != 16 || agg1.ShippingCost != 10 || agg1.Discounts != 5 {
		t.Errorf("unexpected MLB1 agg: %+v", agg1)
	}
}

func TestDiagnoseAppPermissions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/applications/1692779396153062":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       1692779396153062,
				"name":     "AZ3D Integracao",
				"origin":   "MP",
				"owner_id": 277527982,
				"active":   true,
			})
		case "/users/3624201494/applications":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"user_id":      "3624201494",
					"app_id":       "1692779396153062",
					"date_created": "2026-08-01T12:00:00Z",
					"scopes":       []string{"read", "offline_access", "urn:mp:payments"},
				},
			})
		case "/users/277527982":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       277527982,
				"nickname": "CONTA_PESSOAL_DONA",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	store := &fakeHubStore{
		token: &domain.OAuthToken{
			Marketplace: domain.MarketplaceMercadoLivre,
			AccountKey:  "default",
			AccessToken: "test-token",
			SellerID:    "3624201494",
			ExpiresAt:   time.Now().Add(time.Hour),
		},
	}
	p := NewProvider(config.MercadoLivreConfig{
		ClientID:   "1692779396153062",
		APIBaseURL: srv.URL,
	}, store, &http.Client{Timeout: 5 * time.Second})

	diag := p.DiagnoseAppPermissions(context.Background(), "default", "3624201494")
	for _, want := range []string{
		"1692779396153062",
		"AZ3D Integracao",
		"Origem: MP",
		"CONTA_PESSOAL_DONA",
		"277527982",
		"urn:mp:payments",
		"ALERTA: escopos urn:mp:*",
		"ALERTA: app registrado com origem MP",
	} {
		if !strings.Contains(diag, want) {
			t.Errorf("expected %q in diag %q", want, diag)
		}
	}
}

func TestSearchOrdersFromBillingPeriods(t *testing.T) {
	now := time.Now().UTC()
	recentSale := now.AddDate(0, 0, -4).Format("2006-01-02T15:04:05")
	periodKey := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/billing/integration/monthly/periods":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"key": periodKey,
						"period": map[string]any{
							"date_from": now.AddDate(0, 0, -25).Format("2006-01-02"),
							"date_to":   now.AddDate(0, 0, 5).Format("2006-01-02"),
						},
					},
				},
			})
		case "/billing/integration/periods/key/" + periodKey + "/group/ML/details":
			if r.URL.Query().Get("document_type") == "CREDIT_NOTE" {
				_ = json.NewEncoder(w).Encode(map[string]any{"last_id": 0, "results": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 5004,
				"results": []map[string]any{
					// Order 7001: sale fee CV (12.50)
					{
						"charge_info": map[string]any{
							"detail_id":              5001,
							"creation_date_time":     recentSale,
							"transaction_detail":     "Cobrança por vender",
							"debited_from_operation": "YES",
							"detail_amount":          12.50,
							"detail_type":            "CHARGE",
							"detail_sub_type":        "CV",
						},
						"sales_info": []map[string]any{
							{
								"order_id":           7001,
								"sale_date_time":     recentSale,
								"transaction_amount": 64.90,
							},
						},
						"items_info": []map[string]any{
							{
								"item_id":     "MLB7700551202",
								"item_title":  "Kit Vasos Decorativos",
								"item_type":   "gold_special",
								"item_amount": 1,
								"item_price":  64.90,
								"order_id":    7001,
							},
						},
						"marketplace_info": map[string]any{"marketplace": "CORE"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
					// Order 7001: seller shipping CXD (8.90) — must NOT duplicate item qty/revenue!
					{
						"charge_info": map[string]any{
							"detail_id":              5002,
							"creation_date_time":     recentSale,
							"transaction_detail":     "Cobrança por Mercado Envios",
							"debited_from_operation": "YES",
							"detail_amount":          8.90,
							"detail_type":            "CHARGE",
							"detail_sub_type":        "CXD",
						},
						"sales_info": []map[string]any{
							{
								"order_id":           7001,
								"sale_date_time":     recentSale,
								"transaction_amount": 64.90,
							},
						},
						"items_info": []map[string]any{
							{
								"item_id":     "MLB7700551202",
								"item_title":  "Kit Vasos Decorativos",
								"item_type":   "gold_special",
								"item_amount": 1,
								"item_price":  64.90,
								"order_id":    7001,
							},
						},
						"marketplace_info": map[string]any{"marketplace": "SHIPPING"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
					// Order 7001: buyer-paid financing CFONPN (debited_from_operation=NO) — MUST be ignored!
					{
						"charge_info": map[string]any{
							"detail_id":              5003,
							"creation_date_time":     recentSale,
							"transaction_detail":     "Taxa de parcelamento",
							"debited_from_operation": "NO",
							"detail_amount":          3.20,
							"detail_type":            "CHARGE",
							"detail_sub_type":        "CFONPN",
						},
						"sales_info": []map[string]any{
							{"order_id": 7001, "sale_date_time": recentSale, "transaction_amount": 64.90},
						},
						"marketplace_info": map[string]any{"marketplace": "MP"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
					// Order 7002: bonified/canceled order — must be marked cancelled!
					{
						"charge_info": map[string]any{
							"detail_id":              5004,
							"creation_date_time":     recentSale,
							"transaction_detail":     "Cobrança por vender",
							"debited_from_operation": "YES",
							"status":                 "BONUS_ON_BILL",
							"detail_amount":          6.10,
							"detail_type":            "CHARGE",
							"detail_sub_type":        "CV",
						},
						"sales_info": []map[string]any{
							{"order_id": 7002, "sale_date_time": recentSale, "transaction_amount": 30.90},
						},
						"items_info": []map[string]any{
							{"item_id": "5133590971", "item_title": "Vasinho Cafezinho", "item_amount": 1, "item_price": 30.90, "order_id": 7002},
						},
						"marketplace_info": map[string]any{"marketplace": "CORE"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	orders, total, err := p.SearchOrdersFromBillingPeriods(context.Background(), "default", "MLB", now.AddDate(0, 0, -30), now)
	if err != nil {
		t.Fatalf("SearchOrdersFromBillingPeriods failed: %v", err)
	}
	if total != 2 || len(orders) != 2 {
		t.Fatalf("expected 2 orders (1 paid + 1 cancelled), got total=%d len=%d", total, len(orders))
	}

	sales, perItem := buildSalesMetrics(orders, total, 100, true)
	if sales.PaidOrders != 1 || sales.CanceledOrders != 1 || sales.UnitsSold != 1 {
		t.Errorf("unexpected counts: paid=%d canc=%d units=%d", sales.PaidOrders, sales.CanceledOrders, sales.UnitsSold)
	}
	if sales.GrossRevenue != 64.90 {
		t.Errorf("GrossRevenue = %.2f, want 64.90", sales.GrossRevenue)
	}
	if sales.TotalSaleFees != 12.50 {
		t.Errorf("TotalSaleFees = %.2f, want 12.50 (CFONPN must be ignored)", sales.TotalSaleFees)
	}
	if sales.TotalShippingCost != 8.90 {
		t.Errorf("TotalShippingCost = %.2f, want 8.90", sales.TotalShippingCost)
	}
	if sales.NetRevenue != 43.50 {
		t.Errorf("NetRevenue = %.2f, want 43.50", sales.NetRevenue)
	}
	agg := perItem["MLB7700551202"]
	if agg == nil || agg.Units != 1 || agg.Orders != 1 || agg.SaleFees != 12.50 || agg.ShippingCost != 8.90 {
		t.Errorf("unexpected MLB7700551202 agg: %+v", agg)
	}
}

func TestSearchOrdersFromBillingPeriods_Retries429AndReconcilesDRE(t *testing.T) {
	now := time.Now().UTC()
	sale1 := now.AddDate(0, 0, -5).Format("2006-01-02T15:04:05")
	sale2 := now.AddDate(0, 0, -40).Format("2006-01-02T15:04:05")
	sale3 := now.AddDate(0, 0, -75).Format("2006-01-02T15:04:05")

	p1Key := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	p2Key := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0).Format("2006-01-02")
	p3Key := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0).Format("2006-01-02")

	attempts := make(map[string]int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		key := r.URL.Path + "?" + r.URL.RawQuery
		attempts[key]++

		switch r.URL.Path {
		case "/billing/integration/monthly/periods":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"key":           p1Key,
						"amount":        120.00,
						"unpaid_amount": 20.00,
						"period_status": "CLOSED",
						"period": map[string]any{
							"date_from": now.AddDate(0, 0, -30).Format("2006-01-02"),
							"date_to":   now.Format("2006-01-02"),
						},
					},
					{
						"key":           p2Key,
						"amount":        80.00,
						"unpaid_amount": 0.00,
						"period_status": "CLOSED",
						"period": map[string]any{
							"date_from": now.AddDate(0, 0, -60).Format("2006-01-02"),
							"date_to":   now.AddDate(0, 0, -31).Format("2006-01-02"),
						},
					},
					{
						"key":           p3Key,
						"amount":        50.00,
						"unpaid_amount": 0.00,
						"period_status": "CLOSED",
						"period": map[string]any{
							"date_from": now.AddDate(0, 0, -90).Format("2006-01-02"),
							"date_to":   now.AddDate(0, 0, -61).Format("2006-01-02"),
						},
					},
				},
			})
		case "/billing/integration/periods/key/" + p1Key + "/group/ML/details":
			if r.URL.Query().Get("document_type") == "CREDIT_NOTE" {
				_ = json.NewEncoder(w).Encode(map[string]any{"last_id": 0, "results": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 1002,
				"results": []map[string]any{
					{
						"charge_info":      map[string]any{"detail_id": 1001, "creation_date_time": sale1, "transaction_detail": "Cobrança por vender", "debited_from_operation": "YES", "detail_amount": 15.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
						"sales_info":       []map[string]any{{"order_id": 8001, "sale_date_time": sale1, "transaction_amount": 100.0}},
						"items_info":       []map[string]any{{"item_id": "MLB1", "item_title": "Item 1", "item_amount": 1, "item_price": 100.0, "order_id": 8001}},
						"document_info":    map[string]any{"document_id": 900101},
						"marketplace_info": map[string]any{"marketplace": "CORE"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
					{
						"charge_info":      map[string]any{"detail_id": 1002, "creation_date_time": sale1, "transaction_detail": "Campanhas Product Ads", "debited_from_operation": "YES", "detail_amount": 25.0, "detail_type": "CHARGE", "detail_sub_type": "PADS"},
						"document_info":    map[string]any{"document_id": 900102},
						"marketplace_info": map[string]any{"marketplace": "CORE"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
				},
			})
		case "/billing/integration/periods/key/" + p2Key + "/group/ML/details":
			if r.URL.Query().Get("document_type") == "CREDIT_NOTE" {
				_ = json.NewEncoder(w).Encode(map[string]any{"last_id": 0, "results": []any{}})
				return
			}
			// Simulate transient HTTP 429 on first attempt — retry MUST recover this period!
			if attempts[key] == 1 {
				http.Error(w, `{"message":"Too Many Requests"}`, http.StatusTooManyRequests)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 2001,
				"results": []map[string]any{
					{
						"charge_info":      map[string]any{"detail_id": 2001, "creation_date_time": sale2, "transaction_detail": "Cobrança por vender", "debited_from_operation": "YES", "detail_amount": 12.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
						"sales_info":       []map[string]any{{"order_id": 8002, "sale_date_time": sale2, "transaction_amount": 80.0}},
						"items_info":       []map[string]any{{"item_id": "MLB2", "item_title": "Item 2", "item_amount": 1, "item_price": 80.0, "order_id": 8002}},
						"document_info":    map[string]any{"document_id": 900201},
						"marketplace_info": map[string]any{"marketplace": "CORE"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
				},
			})
		case "/billing/integration/periods/key/" + p3Key + "/group/ML/details":
			if r.URL.Query().Get("document_type") == "CREDIT_NOTE" {
				_ = json.NewEncoder(w).Encode(map[string]any{"last_id": 0, "results": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 3001,
				"results": []map[string]any{
					{
						"charge_info":      map[string]any{"detail_id": 3001, "creation_date_time": sale3, "transaction_detail": "Cobrança por Mercado Envios", "debited_from_operation": "YES", "detail_amount": 18.0, "detail_type": "CHARGE", "detail_sub_type": "CXD"},
						"sales_info":       []map[string]any{{"order_id": 8003, "sale_date_time": sale3, "transaction_amount": 60.0}},
						"items_info":       []map[string]any{{"item_id": "MLB3", "item_title": "Item 3", "item_amount": 1, "item_price": 60.0, "order_id": 8003}},
						"document_info":    map[string]any{"document_id": 900301},
						"marketplace_info": map[string]any{"marketplace": "SHIPPING"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
				},
			})
		case "/billing/integration/periods/key/" + p1Key + "/summary/details",
			"/billing/integration/periods/key/" + p2Key + "/summary/details",
			"/billing/integration/periods/key/" + p3Key + "/summary/details":
			// Simulate /summary/details failing so DRE must reconcile from RowsByPeriod!
			http.Error(w, `{"message":"Forbidden"}`, http.StatusForbidden)
		case "/billing/integration/periods/key/" + p1Key + "/documents",
			"/billing/integration/periods/key/" + p2Key + "/documents",
			"/billing/integration/periods/key/" + p3Key + "/documents":
			_ = json.NewEncoder(w).Encode(map[string]any{"total": 2, "results": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	ctx := context.Background()
	from := now.AddDate(0, 0, -90)

	periods, err := p.fetchBillingMonthlyPeriods(ctx, "default")
	if err != nil || len(periods) != 3 {
		t.Fatalf("expected 3 periods, got len=%d err=%v", len(periods), err)
	}

	bRes, err := p.searchOrdersFromBillingPeriodsWithMeta(ctx, "default", "MLB", from, now, periods)
	if err != nil {
		t.Fatalf("searchOrdersFromBillingPeriodsWithMeta failed: %v", err)
	}
	if len(bRes.FailedPeriods) != 0 {
		t.Fatalf("expected 0 failed periods after 429 retry, got %v", bRes.FailedPeriods)
	}
	if len(bRes.Orders) != 3 {
		t.Fatalf("expected all 3 orders across 90 days after 429 retry, got %d", len(bRes.Orders))
	}

	summary, partialDRE, err := p.buildBillingSummaryFromPeriods(ctx, "default", "MLB", from, now, periods, bRes.RowsByPeriod)
	if err != nil {
		t.Fatalf("buildBillingSummaryFromPeriods failed: %v", err)
	}
	if len(partialDRE) != 0 {
		t.Errorf("expected DRE breakdown to reconcile from RowsByPeriod with 0 partial periods, got %v", partialDRE)
	}
	if summary.SaleFees != 27.0 || summary.ShippingCharges != 18.0 || summary.AdsCharges != 25.0 {
		t.Errorf("unexpected reconciled DRE breakdown: sale=%.2f ship=%.2f ads=%.2f", summary.SaleFees, summary.ShippingCharges, summary.AdsCharges)
	}
	if summary.TotalPaid != 230.0 || summary.TotalDebt != 20.0 {
		t.Errorf("expected CLOSED periods paid=230.00 debt=20.00, got paid=%.2f debt=%.2f", summary.TotalPaid, summary.TotalDebt)
	}
	if summary.DocumentsCount != 4 {
		t.Errorf("expected DocumentsCount=4 reconciled from document_info without extra /documents calls, got %d", summary.DocumentsCount)
	}
	for reqKey, count := range attempts {
		if strings.Contains(reqKey, "document_type=CREDIT_NOTE") && count > 0 {
			t.Errorf("should not make redundant CREDIT_NOTE call when BILL returned rows: %s (%d)", reqKey, count)
		}
		if strings.Contains(reqKey, "/summary/details") && count > 0 {
			t.Errorf("should not call /summary/details when RowsByPeriod is already populated: %s (%d)", reqKey, count)
		}
		if strings.Contains(reqKey, "/documents") && count > 0 {
			t.Errorf("should not call /documents when RowsByPeriod is already populated: %s (%d)", reqKey, count)
		}
	}
}

func TestFetchBillingPeriodDetails_Retries206PaginatesByTotalAndCachesClosed(t *testing.T) {
	now := time.Now().UTC()
	pKey := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	sale1 := now.AddDate(0, 0, -5).Format("2006-01-02T10:00:00")
	sale2 := now.AddDate(0, 0, -4).Format("2006-01-02T11:00:00")
	sale3 := now.AddDate(0, 0, -3).Format("2006-01-02T12:00:00")

	var page1Hits int
	var page2Hits int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/billing/integration/periods/key/"+pKey+"/group/ML/details" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("from_id") == "0" {
			page1Hits++
			// First attempt returns HTTP 206 Partial Content; retry must recover full page 1.
			if page1Hits == 1 {
				w.WriteHeader(http.StatusPartialContent)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"last_id": 101,
					"total":   3,
					"limit":   2,
					"results": []map[string]any{
						{
							"charge_info": map[string]any{"detail_id": 101, "creation_date_time": sale1, "detail_amount": 5.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
							"sales_info":  []map[string]any{{"order_id": 9101, "sale_date_time": sale1, "transaction_amount": 50.0}},
						},
					},
				})
				return
			}
			// Simulate ML capping response limit to 2 even though client asked for 1000, with total=3.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 102,
				"total":   3,
				"limit":   2,
				"results": []map[string]any{
					{
						"charge_info": map[string]any{"detail_id": 101, "creation_date_time": sale1, "detail_amount": 5.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
						"sales_info":  []map[string]any{{"order_id": 9101, "sale_date_time": sale1, "transaction_amount": 50.0}},
					},
					{
						"charge_info": map[string]any{"detail_id": 102, "creation_date_time": sale2, "detail_amount": 6.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
						"sales_info":  []map[string]any{{"order_id": 9102, "sale_date_time": sale2, "transaction_amount": 60.0}},
					},
				},
			})
			return
		}
		if r.URL.Query().Get("from_id") == "102" {
			page2Hits++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 103,
				"total":   3,
				"limit":   2,
				"results": []map[string]any{
					{
						"charge_info": map[string]any{"detail_id": 103, "creation_date_time": sale3, "detail_amount": 7.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
						"sales_info":  []map[string]any{{"order_id": 9103, "sale_date_time": sale3, "transaction_amount": 70.0}},
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	ctx := context.Background()

	rows, truncated, err := p.fetchBillingPeriodDetails(ctx, "default", pKey, "BILL", "CLOSED")
	if err != nil {
		t.Fatalf("fetchBillingPeriodDetails failed: %v", err)
	}
	if truncated {
		t.Fatalf("expected truncated=false")
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows across 2 paginated pages after 206 retry, got %d", len(rows))
	}
	if page1Hits != 2 || page2Hits != 1 {
		t.Fatalf("expected page1Hits=2 (206+200) and page2Hits=1, got page1=%d page2=%d", page1Hits, page2Hits)
	}

	// Second call for the same CLOSED cycle must hit cache with zero additional upstream HTTP calls.
	rows2, truncated2, err := p.fetchBillingPeriodDetails(ctx, "default", pKey, "BILL", "CLOSED")
	if err != nil || truncated2 || len(rows2) != 3 {
		t.Fatalf("cached fetch failed: len=%d truncated=%v err=%v", len(rows2), truncated2, err)
	}
	if page1Hits != 2 || page2Hits != 1 {
		t.Fatalf("expected cache hit with no extra upstream calls, got page1=%d page2=%d", page1Hits, page2Hits)
	}
}

func TestBillingCircuitBreaker_ShortCircuitsPersistent429AndEmptyBillFallback(t *testing.T) {
	now := time.Now().UTC()
	sale1 := now.AddDate(0, 0, -5).Format("2006-01-02T15:04:05")
	p1Key := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	p2Key := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0).Format("2006-01-02")
	p3Key := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2, 0).Format("2006-01-02")

	var p2Hits, p3Hits, summaryHits, docHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/billing/integration/monthly/periods":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"key":           p1Key,
						"amount":        90.0,
						"unpaid_amount": 0.0,
						"period_status": "CLOSED",
						"period":        map[string]any{"date_from": now.AddDate(0, 0, -25).Format("2006-01-02"), "date_to": now.Format("2006-01-02")},
					},
					{
						"key":           p2Key,
						"amount":        70.0,
						"unpaid_amount": 0.0,
						"period_status": "CLOSED",
						"period":        map[string]any{"date_from": now.AddDate(0, 0, -55).Format("2006-01-02"), "date_to": now.AddDate(0, 0, -26).Format("2006-01-02")},
					},
					{
						"key":           p3Key,
						"amount":        40.0,
						"unpaid_amount": 0.0,
						"period_status": "CLOSED",
						"period":        map[string]any{"date_from": now.AddDate(0, 0, -85).Format("2006-01-02"), "date_to": now.AddDate(0, 0, -56).Format("2006-01-02")},
					},
				},
			})
		case "/billing/integration/periods/key/" + p1Key + "/group/ML/details":
			// Simulate transient empty BILL on a period with amount > 0 -> must fall back to CREDIT_NOTE.
			if r.URL.Query().Get("document_type") == "BILL" {
				_ = json.NewEncoder(w).Encode(map[string]any{"last_id": 0, "total": 0, "results": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"last_id": 7001,
				"total":   1,
				"results": []map[string]any{
					{
						"charge_info":      map[string]any{"detail_id": 7001, "creation_date_time": sale1, "transaction_detail": "Cobrança por vender", "debited_from_operation": "YES", "detail_amount": 10.0, "detail_type": "CHARGE", "detail_sub_type": "CV"},
						"sales_info":       []map[string]any{{"order_id": 9901, "sale_date_time": sale1, "transaction_amount": 90.0}},
						"items_info":       []map[string]any{{"item_id": "MLB9", "item_title": "Item 9", "item_amount": 1, "item_price": 90.0, "order_id": 9901}},
						"marketplace_info": map[string]any{"marketplace": "CORE"},
						"currency_info":    map[string]any{"currency_id": "BRL"},
					},
				},
			})
		case "/billing/integration/periods/key/" + p2Key + "/group/ML/details":
			p2Hits++
			http.Error(w, `{"message":"Rate limit exceeded: 5 requests per minute. Available tokens: 0"}`, http.StatusTooManyRequests)
		case "/billing/integration/periods/key/" + p3Key + "/group/ML/details":
			p3Hits++
			http.Error(w, `{"message":"Rate limit exceeded: 5 requests per minute. Available tokens: 0"}`, http.StatusTooManyRequests)
		default:
			if strings.HasSuffix(r.URL.Path, "/summary/details") {
				summaryHits++
			} else if strings.HasSuffix(r.URL.Path, "/documents") {
				docHits++
			}
			http.Error(w, `{"message":"Rate limit exceeded"}`, http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	ctx := context.Background()
	from := now.AddDate(0, 0, -90)

	periods, err := p.fetchBillingMonthlyPeriods(ctx, "default")
	if err != nil {
		t.Fatalf("fetchBillingMonthlyPeriods failed: %v", err)
	}
	bRes, err := p.searchOrdersFromBillingPeriodsWithMeta(ctx, "default", "MLB", from, now, periods)
	if err != nil {
		t.Fatalf("searchOrdersFromBillingPeriodsWithMeta failed: %v", err)
	}
	if len(bRes.Orders) != 1 || bRes.Orders[0].ID != 9901 {
		t.Fatalf("expected CREDIT_NOTE fallback to recover order 9901, got %+v", bRes.Orders)
	}
	if p2Hits != 2 {
		t.Errorf("expected at most 2 upstream hits (initial + 1 retry) before tripping circuit breaker, got p2Hits=%d", p2Hits)
	}
	if p3Hits != 0 {
		t.Errorf("expected circuit breaker to short-circuit p3 without upstream HTTP call, got p3Hits=%d", p3Hits)
	}

	// Empty BILL for p1Key (amount > 0) must NOT have been cached.
	if _, cached := p.getCachedBillingDetails(ctx, "default", p1Key, "BILL"); cached {
		t.Errorf("expected empty BILL response for period with amount > 0 NOT to be cached")
	}

	summary, partialDRE, err := p.buildBillingSummaryFromPeriods(ctx, "default", "MLB", from, now, periods, bRes.RowsByPeriod)
	if err != nil {
		t.Fatalf("buildBillingSummaryFromPeriods failed: %v", err)
	}
	if summaryHits != 0 || docHits != 0 {
		t.Errorf("expected 0 /summary/details and /documents calls while circuit breaker is active, got summary=%d doc=%d", summaryHits, docHits)
	}
	if summary.SaleFees != 10.0 || len(partialDRE) != 2 {
		t.Errorf("expected p1 reconciled (SaleFees=10.0) and 2 partial periods, got saleFees=%.2f partial=%v", summary.SaleFees, partialDRE)
	}
}

func TestGetItemPerformanceWithUserProductFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/item/MLB5376845023/performance":
			http.Error(w, `{"message":"Not found item performance"}`, http.StatusNotFound)
		case "/user-product/MLBU395977691/performance":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entity_type": "USER_PRODUCT",
				"entity_id":   "MLBU395977691",
				"score":       84.5,
				"level":       "Profissional",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	perf, err := p.GetItemPerformanceWithUserProduct(context.Background(), "default", "MLB5376845023", "MLBU395977691")
	if err != nil {
		t.Fatalf("expected user-product fallback to succeed, got err=%v", err)
	}
	if perf == nil || perf.Score != 84.5 || perf.Level != "Profissional" {
		t.Fatalf("unexpected performance payload: %+v", perf)
	}
}

func TestEnrichOrdersFinancials_DoesNotDoubleDeductPricePromotions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/orders/2001/discounts":
			// Price promotion (type="discount", already subtracted from unit_price) + seller coupon (type="coupon", post-unit_price)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"details": []map[string]any{
					{
						"type":  "discount",
						"items": []map[string]any{{"id": "MLB1", "amounts": map[string]any{"seller": 10.0}}},
					},
					{
						"type":  "coupon",
						"items": []map[string]any{{"id": "MLB1", "amounts": map[string]any{"seller": 4.0}}},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	orders := []OrderRecord{
		{
			ID:          2001,
			Status:      "paid",
			TotalAmount: 90,
			PaidAmount:  86,
			CurrencyID:  "BRL",
		},
	}
	// Embedded discounts reflect the R$ 10 price promo already baked into unit_price=90 (full_unit_price=100).
	if err := json.Unmarshal([]byte(`[{"item":{"id":"MLB1","title":"Vaso"},"quantity":1,"unit_price":90,"full_unit_price":100,"sale_fee":15,"discounts":[{"amounts":{"full":10,"seller":10}}]}]`), &orders[0].OrderItems); err != nil {
		t.Fatal(err)
	}

	p.EnrichOrdersFinancials(context.Background(), "default", "3624201494", orders)
	sales, _ := buildSalesMetrics(orders, 1, 50, true)

	if sales.GrossRevenue != 90 {
		t.Errorf("GrossRevenue = %.2f, want 90.00", sales.GrossRevenue)
	}
	if sales.TotalDiscounts != 4 {
		t.Errorf("TotalDiscounts = %.2f, want 4.00 (price discount must NOT be double-deducted)", sales.TotalDiscounts)
	}
	if sales.NetRevenue != 71 {
		t.Errorf("NetRevenue = %.2f, want 71.00 (90 - 15 fee - 4 coupon)", sales.NetRevenue)
	}
}

func TestResolveBillingPeriodKeysFromMeta_ProbesOpenCycleEvenOn90dFourPeriods(t *testing.T) {
	fromUTC := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)
	toUTC := time.Date(2026, 12, 15, 23, 59, 59, 0, time.UTC)

	periods := []billingPeriodMeta{
		{Key: "2026-12-01", DateFrom: "2026-11-07", DateTo: "2026-12-06", Status: "CLOSED", Amount: 200},
		{Key: "2026-11-01", DateFrom: "2026-10-07", DateTo: "2026-11-06", Status: "CLOSED", Amount: 180},
		{Key: "2026-10-01", DateFrom: "2026-09-07", DateTo: "2026-10-06", Status: "CLOSED", Amount: 150},
		{Key: "2026-09-01", DateFrom: "2026-08-07", DateTo: "2026-09-06", Status: "CLOSED", Amount: 100},
	}
	keys, opt := resolveBillingPeriodKeysFromMeta(periods, fromUTC, toUTC)
	foundOpen := false
	for _, k := range keys {
		if k == "2027-01-01" && opt[k] {
			foundOpen = true
		}
	}
	if !foundOpen {
		t.Fatalf("expected next open cycle 2027-01-01 to be probed as optional when 90d crosses 4 cycles, got keys=%v opt=%v", keys, opt)
	}
}
