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
