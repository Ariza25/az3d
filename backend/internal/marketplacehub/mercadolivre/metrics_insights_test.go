package mercadolivre

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

func TestGetBillingSummary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/billing/integration/monthly/periods"):
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"key": "2026-12-01",
						"amount": 180.50,
						"unpaid_amount": 0,
						"expiration_date": "2026-12-24",
						"period_status": "OPEN",
						"period": {"date_from": "2026-11-19", "date_to": "2026-12-18"}
					}
				]
			}`))
		case r.URL.Path == "/billing/integration/periods/key/2026-12-01/summary/details":
			_, _ = w.Write([]byte(`{
				"period": {"key": "2026-12-01", "date_from": "2026-11-19", "date_to": "2026-12-18", "expiration_date": "2026-12-24"},
				"bill_includes": {
					"total_amount": 180.50,
					"charges": [
						{"label": "Cargo por venda", "amount": 95.20, "type": "CV"},
						{"label": "Cargo por Mercado Envios", "amount": 60.30, "type": "CXD"},
						{"label": "Campanhas de publicidade - Product Ads", "amount": 25.00, "type": "PADS"}
					],
					"bonuses": [
						{"label": "Bonificação do cargo por venda", "amount": 12.00, "type": "BXD"}
					]
				},
				"payment_collected": {
					"total_collected": 168.50,
					"total_debt": 0.00
				}
			}`))
		case r.URL.Path == "/billing/integration/periods/key/2026-12-01/documents":
			_, _ = w.Write([]byte(`{"total": 3, "results": []}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	from := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)

	summary, err := p.GetBillingSummary(context.Background(), "default", "MLB", from, to)
	if err != nil {
		t.Fatalf("GetBillingSummary returned error: %v", err)
	}
	if summary == nil || len(summary.Periods) != 1 {
		t.Fatalf("expected 1 period, got %+v", summary)
	}
	if summary.SaleFees != 95.20 || summary.ShippingCharges != 60.30 || summary.AdsCharges != 25.00 {
		t.Fatalf("unexpected breakdown: sale=%.2f ship=%.2f ads=%.2f", summary.SaleFees, summary.ShippingCharges, summary.AdsCharges)
	}
	if summary.Bonuses != 12.00 || summary.TotalPaid != 168.50 || summary.DocumentsCount != 3 {
		t.Fatalf("unexpected totals: bonus=%.2f paid=%.2f docs=%d", summary.Bonuses, summary.TotalPaid, summary.DocumentsCount)
	}
}

func TestGetProductAdsMetrics_EnabledAndItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/advertising/advertisers":
			if r.Header.Get("Api-Version") != "1" {
				t.Errorf("expected Api-Version: 1 header, got %q", r.Header.Get("Api-Version"))
			}
			_, _ = w.Write([]byte(`{
				"advertisers": [
					{"advertiser_id": 7788, "site_id": "MLB", "advertiser_name": "AZ3D Studio"}
				]
			}`))
		case r.URL.Path == "/advertising/advertisers/7788/product_ads/campaigns":
			if r.Header.Get("api-version") != "2" {
				t.Errorf("expected api-version: 2 header, got %q", r.Header.Get("api-version"))
			}
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"id": 901,
						"name": "Campanha Campeões 3D",
						"status": "active",
						"strategy": "profitability",
						"budget": 30.00,
						"currency_id": "BRL",
						"acos_target": 15.0,
						"metrics": {
							"clicks": 120,
							"prints": 4000,
							"ctr": 3.0,
							"cost": 60.00,
							"cpc": 0.50,
							"acos": 12.0,
							"cvr": 4.17,
							"roas": 8.33,
							"units_quantity": 5,
							"direct_amount": 400.00,
							"indirect_amount": 100.00,
							"total_amount": 500.00
						}
					}
				],
				"metrics_summary": {
					"clicks": 120,
					"prints": 4000,
					"ctr": 3.0,
					"cost": 60.00,
					"cpc": 0.50,
					"acos": 12.0,
					"cvr": 4.17,
					"roas": 8.33,
					"units_quantity": 5,
					"direct_amount": 400.00,
					"indirect_amount": 100.00,
					"total_amount": 500.00
				}
			}`))
		case r.URL.Path == "/advertising/advertisers/7788/product_ads/items":
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"item_id": "MLB5133590971",
						"status": "active",
						"metrics": {"clicks": 45, "prints": 1500, "cost": 22.50, "acos": 11.25, "total_amount": 200.00}
					}
				]
			}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	ads, itemAds, err := p.GetProductAdsMetrics(context.Background(), "default", "MLB", time.Now().AddDate(0, 0, -30), time.Now())
	if err != nil {
		t.Fatalf("GetProductAdsMetrics returned error: %v", err)
	}
	if !ads.Enabled || ads.AdvertiserID != 7788 || ads.TotalSpend != 60.00 || ads.TotalRevenue != 500.00 || ads.ROAS != 8.33 {
		t.Fatalf("unexpected ads summary: %+v", ads)
	}
	if len(ads.Campaigns) != 1 || ads.ActiveCampaigns != 1 {
		t.Fatalf("unexpected campaigns: %+v", ads.Campaigns)
	}
	snap, ok := itemAds["MLB5133590971"]
	if !ok || snap.Spend != 22.50 || snap.Clicks != 45 {
		t.Fatalf("unexpected per-item ads snapshot: %+v", snap)
	}
}

func TestGetProductAdsMetrics_NotEnabled404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"No permissions found for user_id"}`))
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	ads, _, err := p.GetProductAdsMetrics(context.Background(), "default", "MLB", time.Now().AddDate(0, 0, -30), time.Now())
	if err != nil {
		t.Fatalf("expected nil error on 404 disabled ads, got %v", err)
	}
	if ads == nil || ads.Enabled || ads.Note == "" {
		t.Fatalf("expected graceful disabled ads note, got %+v", ads)
	}
}

func TestGetPromotionsSalePriceFeeReviewsPostSaleMarketIntel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/seller-promotions/users/3624201494":
			_, _ = w.Write([]byte(`{
				"results": [
					{
						"id": "P-MLB1",
						"name": "Oferta Cofinanciada",
						"type": "MARKETPLACE_CAMPAIGN",
						"status": "started",
						"benefits": {"meli_percent": 5, "seller_percent": 10}
					},
					{
						"id": "P-MLB2",
						"name": "Campanha Relâmpago",
						"type": "LIGHTNING",
						"status": "candidate"
					}
				]
			}`))
		case r.URL.Path == "/items/MLB5133590971/sale_price":
			_, _ = w.Write([]byte(`{
				"amount": 27.90,
				"regular_amount": 34.90,
				"currency_id": "BRL",
				"metadata": {"promotion_id": "OFFER-1", "promotion_type": "custom"}
			}`))
		case r.URL.Path == "/sites/MLB/listing_prices":
			_, _ = w.Write([]byte(`{
				"listing_type_id": "gold_special",
				"sale_fee_amount": 10.22,
				"sale_fee_details": {"percentage_fee": 14.0, "fixed_fee": 6.00}
			}`))
		case r.URL.Path == "/reviews/item/MLB5133590971":
			_, _ = w.Write([]byte(`{
				"paging": {"total": 14},
				"rating_average": 4.86,
				"reviews": [
					{
						"rate": 5,
						"title": "Acabamento top",
						"content": "Impressão 3D impecável!",
						"date_created": "2026-12-01T10:00:00Z",
						"attributes_variation": [{"attribute_name": "Cor", "value_name": "Preto"}],
						"media": [{"type": "photo", "variations": [{"size": "800x800", "url": "https://http2.mlstatic.com/review-1.jpg"}]}]
					}
				]
			}`))
		case r.URL.Path == "/post-purchase/v1/claims/search":
			if r.URL.Query().Get("players.user_id") != "3624201494" || r.URL.Query().Get("players.role") != "respondent" {
				t.Errorf("claims/search missing mandatory players filters: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{
				"paging": {"total": 1},
				"data": [
					{"id": 551122, "resource_id": 200000112233, "status": "opened", "stage": "claim", "type": "mediations", "reason_id": "PDD9939", "date_created": "2026-12-05T10:00:00Z"}
				]
			}`))
		case r.URL.Path == "/post-purchase/v1/claims/reasons/PDD9939":
			_, _ = w.Write([]byte(`{"id": "PDD9939", "name": "repentant_buyer", "detail": "Chegou em boas condições mas o comprador se arrependeu"}`))
		case r.URL.Path == "/messages/unread":
			_, _ = w.Write([]byte(`{"user_id": 3624201494, "results": [{"resource": "/packs/200000999888/sellers/3624201494", "count": 2}]}`))
		case r.URL.Path == "/categories/MLB1574":
			_, _ = w.Write([]byte(`{"id": "MLB1574", "name": "Organização para Casa"}`))
		case r.URL.Path == "/trends/MLB/MLB1574":
			_, _ = w.Write([]byte(`[{"keyword": "organizador controle", "url": "https://lista.mercadolivre.com.br/organizador-controle#trend"}]`))
		case r.URL.Path == "/highlights/MLB/category/MLB1574":
			_, _ = w.Write([]byte(`{"content": [{"id": "MLB999", "position": 1, "type": "ITEM"}]}`))
		case r.URL.Path == "/items/bulk":
			_, _ = w.Write([]byte(`[{"status_code": 200, "body": {"id": "MLB999", "title": "Suporte Campeão", "price": 39.90, "permalink": "https://produto.mercadolivre.com.br/MLB-999"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	ctx := context.Background()

	promos, err := p.GetSellerPromotions(ctx, "default", "3624201494")
	if err != nil || promos.ActiveCount != 1 || promos.CandidateCount != 1 {
		t.Fatalf("unexpected promos: %+v err=%v", promos, err)
	}

	sp, err := p.GetItemSalePrice(ctx, "default", "MLB5133590971")
	if err != nil || sp == nil || sp.Amount != 27.90 || sp.RegularAmount != 34.90 {
		t.Fatalf("unexpected sale price: %+v err=%v", sp, err)
	}

	fee, err := p.GetListingFeeEstimate(ctx, "default", "MLB", "MLB1574", "gold_special", "drop_off", 30.90)
	if err != nil || fee == nil || fee.SaleFeeAmount != 10.22 {
		t.Fatalf("unexpected fee estimate: %+v err=%v", fee, err)
	}

	rev, err := p.GetItemReviewsSummaryWithCatalog(ctx, "default", "MLB5133590971", "Suporte", "MLB998877")
	if err != nil || rev == nil || rev.TotalReviews != 14 || rev.RatingAverage != 4.86 || len(rev.RecentReviews) != 1 {
		t.Fatalf("unexpected reviews: %+v err=%v", rev, err)
	}
	if rev.RecentReviews[0].Variation != "Cor: Preto" || len(rev.RecentReviews[0].MediaURLs) != 1 || rev.RecentReviews[0].Channel != domain.MarketplaceMercadoLivre {
		t.Fatalf("unexpected enriched review: %+v", rev.RecentReviews[0])
	}

	ps, warns := p.GetPostSaleSummary(ctx, "default", "3624201494")
	if len(warns) > 0 || ps.OpenClaimsCount != 1 || ps.UnreadMessagesCount != 2 || len(ps.UnreadPacks) != 1 || ps.UnreadPacks[0].PackID != "200000999888" {
		t.Fatalf("unexpected post-sale: %+v warns=%v", ps, warns)
	}
	if len(ps.Claims) != 1 || !strings.Contains(ps.Claims[0].ReasonDetail, "arrependeu") {
		t.Fatalf("expected resolved claim reason detail, got %+v", ps.Claims)
	}

	mi, err := p.GetCategoryMarketIntel(ctx, "default", "MLB", "MLB1574", 12)
	if err != nil || mi == nil || mi.PrimaryCategoryName != "Organização para Casa" || len(mi.Trends) != 1 || len(mi.BestSellers) != 1 || mi.BestSellers[0].Title != "Suporte Campeão" {
		t.Fatalf("unexpected market intel: %+v err=%v", mi, err)
	}
}

func TestGetPostSaleSummaryInWindow_FallsBackOnBadRequest(t *testing.T) {
	claimsCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/post-purchase/v1/claims/search":
			claimsCalls++
			if r.URL.Query().Get("range") != "" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":"bad_request_error","message":"atLeastOneFilterProvided: at least one filter parameter must be provided"}`))
				return
			}
			if r.URL.Query().Get("status") != "opened" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"code":"bad_request_error","message":"status required"}`))
				return
			}
			_, _ = w.Write([]byte(`{"paging":{"total":0},"data":[]}`))
		case "/messages/unread":
			_, _ = w.Write([]byte(`{"user_id": 3624201494, "results": []}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	now := time.Now().UTC()
	ps, warns := p.getPostSaleSummaryInWindow(context.Background(), "default", "3624201494", now.AddDate(0, 0, -90), now)
	if len(warns) != 0 {
		t.Fatalf("expected 0 warnings after claims fallback, got %v", warns)
	}
	if claimsCalls != 2 || ps == nil || ps.OpenClaimsCount != 0 {
		t.Fatalf("expected 2 claims calls (range -> status=opened), got calls=%d ps=%+v", claimsCalls, ps)
	}
}
