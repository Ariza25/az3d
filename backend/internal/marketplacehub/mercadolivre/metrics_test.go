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
