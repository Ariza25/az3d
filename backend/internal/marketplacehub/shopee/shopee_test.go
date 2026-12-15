package shopee

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"az3d-backend/internal/marketplacehub/config"
	"az3d-backend/internal/marketplacehub/domain"
)

type mockShopeeStore struct {
	tok *domain.OAuthToken
}

func (m *mockShopeeStore) Backend() string { return "memory" }
func (m *mockShopeeStore) Close() error    { return nil }
func (m *mockShopeeStore) SaveOAuthState(context.Context, domain.OAuthState) error {
	return nil
}
func (m *mockShopeeStore) ConsumeOAuthState(context.Context, string, domain.MarketplaceID) (*domain.OAuthState, error) {
	return nil, nil
}
func (m *mockShopeeStore) UpsertOAuthToken(_ context.Context, tok domain.OAuthToken) error {
	cp := tok
	m.tok = &cp
	return nil
}
func (m *mockShopeeStore) GetOAuthToken(context.Context, domain.MarketplaceID, string) (*domain.OAuthToken, error) {
	return m.tok, nil
}
func (m *mockShopeeStore) SaveTemplate(context.Context, domain.ListingTemplate) error { return nil }
func (m *mockShopeeStore) GetTemplate(context.Context, string) (*domain.ListingTemplate, error) {
	return nil, nil
}
func (m *mockShopeeStore) ListTemplates(context.Context, domain.MarketplaceID) ([]domain.ListingTemplate, error) {
	return nil, nil
}
func (m *mockShopeeStore) DeleteTemplate(context.Context, string) error            { return nil }
func (m *mockShopeeStore) SavePublishLog(context.Context, domain.PublishLog) error { return nil }
func (m *mockShopeeStore) ListPublishLogs(context.Context, domain.MarketplaceID, int) ([]domain.PublishLog, error) {
	return nil, nil
}

func TestParseReference_ShopeeFormats(t *testing.T) {
	tests := []struct {
		raw      string
		wantShop int64
		wantItem int64
	}{
		{
			raw:      "https://shopee.com.br/Cafeteira-Expressa-Inox-i.123456789.9876543210",
			wantShop: 123456789,
			wantItem: 9876543210,
		},
		{
			raw:      "https://shopee.com.br/product/123456789/9876543210",
			wantShop: 123456789,
			wantItem: 9876543210,
		},
		{
			raw:      "https://seller.shopee.com.br/portal/product/9876543210",
			wantShop: 0,
			wantItem: 9876543210,
		},
		{
			raw:      "9876543210",
			wantShop: 0,
			wantItem: 9876543210,
		},
	}

	for _, tc := range tests {
		got, err := ParseReference(tc.raw)
		if err != nil {
			t.Errorf("ParseReference(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got.ShopID != tc.wantShop || got.ItemID != tc.wantItem {
			t.Errorf("ParseReference(%q) = shop:%d item:%d, want shop:%d item:%d", tc.raw, got.ShopID, got.ItemID, tc.wantShop, tc.wantItem)
		}
	}
}

func TestSign_HMACSHA256(t *testing.T) {
	p := NewProvider(config.ShopeeConfig{PartnerID: "123456", PartnerKey: "testkey"}, nil, nil)
	sPublic := p.Sign("/api/v2/auth/token/get", 1700000000, "", "")
	sShop := p.Sign("/api/v2/product/add_item", 1700000000, "tok123", "999")
	if len(sPublic) != 64 || len(sShop) != 64 || sPublic == sShop {
		t.Fatalf("unexpected signatures: public=%q shop=%q", sPublic, sShop)
	}
}

func TestSanitizeAndMergeShopeeTemplate(t *testing.T) {
	rawEnvelope := map[string]any{
		"response": map[string]any{
			"item_list": []any{
				map[string]any{
					"item_id":     float64(9876543210),
					"create_time": float64(1700000000),
					"item_name":   "Cafeteira Molde Shopee",
					"description": "Descrição completa do produto modelo na Shopee com mais de vinte caracteres.",
					"category_id": float64(100012),
					"weight":      1.8,
					"price_info":  []any{map[string]any{"original_price": 299.90}},
					"stock_info_v2": map[string]any{
						"seller_stock": []any{map[string]any{"stock": float64(15)}},
					},
					"logistic_info": []any{
						map[string]any{"logistic_id": float64(80001), "enabled": true},
					},
					"image": map[string]any{
						"image_id_list":  []any{"OLD_IMG_1"},
						"image_url_list": []any{"https://cf.shopee.com.br/file/OLD_IMG_1"},
					},
					"gtin_code": "7891000315507",
				},
			},
		},
	}

	sanitized, meta := SanitizeListing(rawEnvelope)
	if _, hasID := sanitized["item_id"]; hasID {
		t.Errorf("read-only item_id must be stripped")
	}
	if sanitized["original_price"] != 299.90 {
		t.Errorf("original_price = %v, want 299.90", sanitized["original_price"])
	}
	if meta["template_gtin"] != "7891000315507" {
		t.Errorf("meta.template_gtin = %v", meta["template_gtin"])
	}

	tpl := domain.ListingTemplate{
		ID:               "tpl_sh_test",
		Marketplace:      domain.MarketplaceShopee,
		ModelType:        "shopee_v2",
		Description:      asString(sanitized["description"]),
		SanitizedPayload: sanitized,
		Metadata:         meta,
	}

	newPrice := 349.90
	newQty := 25
	merged, _ := MergeTemplateWithRequest(tpl, domain.PublishProductRequest{
		TemplateID:        tpl.ID,
		Title:             "Cafeteira Nova Digital 110V",
		Price:             &newPrice,
		AvailableQuantity: &newQty,
		SKU:               "SH-NEW-01",
		GTIN:              "4006381333931",
		Pictures:          []domain.PictureInput{{ID: "NEW_IMG_999"}},
	})

	if merged["item_name"] != "Cafeteira Nova Digital 110V" {
		t.Errorf("item_name = %v", merged["item_name"])
	}
	if merged["item_sku"] != "SH-NEW-01" {
		t.Errorf("item_sku = %v", merged["item_sku"])
	}
	if merged["gtin_code"] != "4006381333931" {
		t.Errorf("gtin_code = %v", merged["gtin_code"])
	}
}

func TestShopeeCancellationClassification_NoFalsePositive(t *testing.T) {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -30)

	// 18 paid orders + 4 buyer/Pix-expired canceled orders = 22 total (18.18% raw, 0% seller-fault!)
	details := make([]OrderDetail, 0, 22)
	for i := 0; i < 18; i++ {
		details = append(details, OrderDetail{
			OrderSN:     "PAID_" + string(rune('A'+i)),
			OrderStatus: "COMPLETED",
			Currency:    "BRL",
			CreateTime:  now.Unix(),
			TotalAmount: 35.0,
		})
	}
	details = append(details,
		OrderDetail{OrderSN: "C1", OrderStatus: "CANCELLED", CancelBy: "system", CancelReason: "Unpaid"},
		OrderDetail{OrderSN: "C2", OrderStatus: "CANCELLED", CancelBy: "buyer", CancelReason: "Need to change delivery address"},
		OrderDetail{OrderSN: "C3", OrderStatus: "UNPAID"},
		OrderDetail{OrderSN: "C4", OrderStatus: "CANCELLED", CancelBy: "system", CancelReason: "Payment failed (Pix expired)"},
	)

	sales, _, _, cancels := buildShopeeSales(details, nil, from, now)
	if cancels.TotalCanceled != 4 {
		t.Fatalf("TotalCanceled = %d, want 4", cancels.TotalCanceled)
	}
	if cancels.SellerFaultCanceled != 0 {
		t.Fatalf("SellerFaultCanceled = %d, want 0", cancels.SellerFaultCanceled)
	}

	// Case A: get_shop_performance loaded with 0% official rates -> MUST stay 0% (no 18.2% overwrite!)
	perfLoaded := ShopPerformance{Loaded: true, HasNonFulfillRate: true, HasCancellationRate: true, NonFulfillRate: 0, CancellationRate: 0}
	sellerA := buildShopeeSellerProfile("12345", "AZ3D", ShopInfo{ShopName: "AZ3D"}, perfLoaded, sales, cancels)
	if sellerA.CancellationsRate != 0 || sellerA.ClaimsRate != 0 {
		t.Fatalf("expected 0%% cancellation/NFR when official perf=0%%, got canc=%.4f nfr=%.4f", sellerA.CancellationsRate, sellerA.ClaimsRate)
	}

	// Case B: get_shop_performance failed -> fallback must ONLY count seller-fault cancellations (0%)
	sellerB := buildShopeeSellerProfile("12345", "AZ3D", ShopInfo{ShopName: "AZ3D"}, ShopPerformance{}, sales, cancels)
	if sellerB.CancellationsRate != 0 || sellerB.ClaimsRate != 0 {
		t.Fatalf("expected 0%% fallback rate for buyer/Pix cancellations, got canc=%.4f nfr=%.4f", sellerB.CancellationsRate, sellerB.ClaimsRate)
	}
	recs := BuildRecommendations(domain.StoreMetricsReport{Seller: sellerB, Sales: sales})
	for _, rec := range recs {
		if rec.Category == "Cumprimento de Pedidos" {
			t.Fatalf("unexpected false-positive NFR alert for Pix/buyer cancellations: %+v", rec)
		}
	}

	// Case C: Real seller-fault cancellation (out of stock) IS counted
	detailsWithFault := append(details, OrderDetail{OrderSN: "S1", OrderStatus: "CANCELLED", CancelBy: "seller", CancelReason: "Out of stock"})
	salesC, _, _, cancelsC := buildShopeeSales(detailsWithFault, nil, from, now)
	if cancelsC.SellerFaultCanceled != 1 {
		t.Fatalf("SellerFaultCanceled = %d, want 1", cancelsC.SellerFaultCanceled)
	}
	sellerC := buildShopeeSellerProfile("12345", "AZ3D", ShopInfo{ShopName: "AZ3D"}, ShopPerformance{}, salesC, cancelsC)
	if sellerC.CancellationsCount != 1 || sellerC.CancellationsRate <= 0 {
		t.Fatalf("expected seller-fault cancellation to be tracked, got count=%d rate=%.4f", sellerC.CancellationsCount, sellerC.CancellationsRate)
	}
}

func TestShopeeAutoBoost_Top5AndCooldown(t *testing.T) {
	var boostedSent []int64
	boostCalls := 0
	mockBoostedSlots := []map[string]any{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/product/get_boosted_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"item_list": mockBoostedSlots},
			})
		case "/api/v2/product/get_item_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item": []map[string]any{
						{"item_id": 101}, {"item_id": 102}, {"item_id": 103},
						{"item_id": 104}, {"item_id": 105}, {"item_id": 106}, {"item_id": 107},
					},
					"total_count":   7,
					"has_next_page": false,
				},
			})
		case "/api/v2/product/get_item_base_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item_list": []map[string]any{
						{"item_id": 101, "item_name": "Vaso 1 (sem estoque)", "stock_info_v2": map[string]any{"seller_stock": []any{map[string]any{"stock": 0}}}},
						{"item_id": 102, "item_name": "Kit 3 Vasos", "stock_info_v2": map[string]any{"seller_stock": []any{map[string]any{"stock": 12}}}},
						{"item_id": 103, "item_name": "Vaso Meditando", "has_model": true},
						{"item_id": 104, "item_name": "Vaso Cafezinho", "stock_info_v2": map[string]any{"seller_stock": []any{map[string]any{"stock": 10}}}},
						{"item_id": 105, "item_name": "Vaso Coração", "stock_info_v2": map[string]any{"seller_stock": []any{map[string]any{"stock": 8}}}},
						{"item_id": 106, "item_name": "Vaso Livro", "stock_info_v2": map[string]any{"seller_stock": []any{map[string]any{"stock": 5}}}},
						{"item_id": 107, "item_name": "Item Menos Vendido", "stock_info_v2": map[string]any{"seller_stock": []any{map[string]any{"stock": 20}}}},
					},
				},
			})
		case "/api/v2/product/get_model_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"model": []map[string]any{
						{"model_id": 9001, "status": "MODEL_NORMAL", "price_info": []any{map[string]any{"current_price": 25.90}}, "stock_info_v2": map[string]any{"summary_info": map[string]any{"total_available_stock": 20}}},
						{"model_id": 9002, "status": "MODEL_NORMAL", "price_info": []any{map[string]any{"current_price": 25.90}}, "stock_info_v2": map[string]any{"summary_info": map[string]any{"total_available_stock": 23}}},
					},
				},
			})
		case "/api/v2/product/get_item_extra_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item_list": []map[string]any{
						{"item_id": 101, "sale": 99, "views": 5000}, // out of stock -> MUST be skipped
						{"item_id": 102, "sale": 40, "views": 1200},
						{"item_id": 103, "sale": 35, "views": 2000},
						{"item_id": 104, "sale": 28, "views": 900},
						{"item_id": 105, "sale": 21, "views": 800},
						{"item_id": 106, "sale": 14, "views": 600},
						{"item_id": 107, "sale": 2, "views": 100},
					},
				},
			})
		case "/api/v2/product/boost_item":
			boostCalls++
			var body struct {
				ItemIDList []int64 `json:"item_id_list"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			boostedSent = body.ItemIDList
			succ := make([]map[string]any, 0, len(body.ItemIDList))
			for _, id := range body.ItemIDList {
				succ = append(succ, map[string]any{"item_id": id, "cooldown_second": 14400})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"success_list": succ, "failure_list": []any{}},
			})
		default:
			t.Fatalf("unexpected Shopee path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	st := &mockShopeeStore{
		tok: &domain.OAuthToken{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  "tenant_1",
			AccessToken: "tok_test",
			SellerID:    "555666",
			ExpiresAt:   time.Now().Add(2 * time.Hour),
		},
	}

	p := NewProvider(config.ShopeeConfig{
		PartnerID:  "123456",
		PartnerKey: "secretkey",
		APIBaseURL: srv.URL,
	}, st, srv.Client())

	// Run 1: 5 free slots -> should boost items 102, 103, 104, 105, 106 (skipping out-of-stock 101 and low-sales 107)
	res, err := p.RunAutoBoost(context.Background(), AutoBoostOptions{
		AccountKey: "tenant_1",
		Mode:       "top_sales",
		MaxItems:   5,
	})
	if err != nil {
		t.Fatalf("RunAutoBoost failed: %v", err)
	}
	if res.Status != "boosted" || len(res.BoostedNow) != 5 || boostCalls != 1 {
		t.Fatalf("unexpected Run 1 result: status=%s boosted=%d calls=%d", res.Status, len(res.BoostedNow), boostCalls)
	}
	wantIDs := []int64{102, 103, 104, 105, 106}
	for i, want := range wantIDs {
		if boostedSent[i] != want {
			t.Fatalf("boostedSent[%d] = %d, want %d (full=%v)", i, boostedSent[i], want, boostedSent)
		}
	}

	// Run 2: all 5 slots already in cooldown -> MUST NOT call boost_item again
	for _, id := range wantIDs {
		mockBoostedSlots = append(mockBoostedSlots, map[string]any{"item_id": id, "cooldown_second": 14200})
	}
	res2, err := p.RunAutoBoost(context.Background(), AutoBoostOptions{
		AccountKey: "tenant_1",
		Mode:       "top_sales",
		MaxItems:   5,
	})
	if err != nil {
		t.Fatalf("RunAutoBoost cooldown failed: %v", err)
	}
	if res2.Status != "cooldown" || boostCalls != 1 || res2.NextAvailableInSec != 14200 {
		t.Fatalf("expected cooldown skip without calling boost_item, got status=%s calls=%d next=%d", res2.Status, boostCalls, res2.NextAvailableInSec)
	}
}

func TestShopeeVariationHydration_ModelListStockAndPrice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/product/get_model_list":
			if r.URL.Query().Get("item_id") != "58271552758" {
				t.Fatalf("unexpected item_id: %s", r.URL.Query().Get("item_id"))
			}
			// Exact structure from Shopee v2 get_model_list for a 5-color variation listing (6+9+10+8+10 = 43 un., R$ 25,90)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"model": []map[string]any{
						{
							"model_id":   209196278287,
							"model_sku":  "VASO-REZ-BEG",
							"status":     "MODEL_NORMAL",
							"price_info": []any{map[string]any{"original_price": 29.90, "current_price": 25.90}},
							"stock_info_v2": map[string]any{
								"summary_info": map[string]any{"total_available_stock": 6},
								"seller_stock": []any{map[string]any{"stock": 6}},
							},
						},
						{
							"model_id":   209196278288,
							"model_sku":  "VASO-REZ-BRA",
							"status":     "MODEL_NORMAL",
							"price_info": []any{map[string]any{"original_price": 29.90, "current_price": 25.90}},
							"stock_info_v2": map[string]any{
								"summary_info": map[string]any{"total_available_stock": 9},
								"seller_stock": []any{map[string]any{"stock": 9}},
							},
						},
						{
							"model_id":   209196278289,
							"model_sku":  "VASO-REZ-PRE",
							"status":     "MODEL_NORMAL",
							"price_info": []any{map[string]any{"original_price": 29.90, "current_price": 25.90}},
							"stock_info_v2": map[string]any{
								"summary_info": map[string]any{"total_available_stock": 10},
								"seller_stock": []any{map[string]any{"stock": 10}},
							},
						},
						{
							"model_id":   209196278290,
							"model_sku":  "VASO-REZ-VER",
							"status":     "MODEL_NORMAL",
							"price_info": []any{map[string]any{"original_price": 29.90, "current_price": 25.90}},
							"stock_info_v2": map[string]any{
								"summary_info": map[string]any{"total_available_stock": 8},
								"seller_stock": []any{map[string]any{"stock": 8}},
							},
						},
						{
							"model_id":   209196278291,
							"model_sku":  "VASO-REZ-CIN",
							"status":     "MODEL_NORMAL",
							"price_info": []any{map[string]any{"original_price": 29.90, "current_price": 25.90}},
							"stock_info_v2": map[string]any{
								"summary_info": map[string]any{"total_available_stock": 10},
								"seller_stock": []any{map[string]any{"stock": 10}},
							},
						},
					},
				},
			})
		default:
			t.Fatalf("unexpected Shopee path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	st := &mockShopeeStore{
		tok: &domain.OAuthToken{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  "tenant_1",
			AccessToken: "tok_test",
			SellerID:    "555666",
			ExpiresAt:   time.Now().Add(2 * time.Hour),
		},
	}
	p := NewProvider(config.ShopeeConfig{
		PartnerID:  "123456",
		PartnerKey: "secretkey",
		APIBaseURL: srv.URL,
	}, st, srv.Client())

	// Shopee get_item_base_info omits price_info and stock_info_v2 on items with has_model=true
	baseItems := []map[string]any{
		{
			"item_id":     float64(58271552758),
			"item_name":   "Vaso Cachepot Fofinho Meditando Para Suculentas e Cactos Decorativo",
			"item_status": "NORMAL",
			"has_model":   true,
			"image":       map[string]any{"image_id_list": []any{"i1", "i2", "i3", "i4", "i5", "i6"}},
			"description": "Vaso decorativo em impressão 3D com acabamento premium em PLA, ideal para suculentas e cactos pequenos.",
			"logistic_info": []any{
				map[string]any{"enabled": true, "is_free": false},
			},
		},
	}

	hydrated := p.HydrateItemsWithModelInfo(context.Background(), "tenant_1", baseItems)
	if hydrated != 1 {
		t.Fatalf("HydrateItemsWithModelInfo hydrated = %d, want 1", hydrated)
	}

	lm := parseShopeeListing(baseItems[0], map[int64]ItemExtraInfo{58271552758: {ItemID: 58271552758, Sale: 7, Views: 12900}}, nil, nil, "555666")
	if lm.AvailableQuantity != 43 {
		t.Fatalf("AvailableQuantity = %d, want 43", lm.AvailableQuantity)
	}
	if lm.Price != 25.90 {
		t.Fatalf("Price = %.2f, want 25.90", lm.Price)
	}
	if lm.RegularPrice != 29.90 || lm.PromoPrice != 25.90 {
		t.Fatalf("RegularPrice/PromoPrice = %.2f/%.2f, want 29.90/25.90", lm.RegularPrice, lm.PromoPrice)
	}
	if lm.SellerSKU != "VASO-REZ-BEG" {
		t.Fatalf("SellerSKU = %q, want VASO-REZ-BEG", lm.SellerSKU)
	}
	for _, reason := range lm.AttentionReasons {
		if reason == "Estoque zerado em anúncio ativo" || reason == "Estoque crítico (0 un.)" {
			t.Fatalf("unexpected false-positive stock alert: %v", lm.AttentionReasons)
		}
	}
}

func TestGetItemComments_ParsesTextPhotosAndReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/product/get_comment" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": "",
			"response": map[string]any{
				"item_comment_list": []map[string]any{
					{
						"comment_id":     9001,
						"item_id":        58271552758,
						"order_sn":       "261201ABC",
						"buyer_username": "m***a",
						"rating_star":    5,
						"comment":        "Vaso lindo demais, acabamento perfeito e chegou super bem embalado!",
						"create_time":    1764900000,
						"hidden":         false,
						"media": map[string]any{
							"image_url_list": []string{"https://cf.shopee.com.br/file/photo1.jpg"},
						},
						"comment_reply": map[string]any{
							"comment": "Muito obrigado pela avaliação! Ficamos felizes que gostou.",
						},
					},
					{
						"comment_id":     9002,
						"item_id":        23495384235,
						"order_sn":       "261202XYZ",
						"buyer_username": "c***o",
						"rating_star":    5,
						"comment":        "",
						"create_time":    1764800000,
						"hidden":         false,
					},
				},
				"more":        false,
				"next_cursor": "",
			},
		})
	}))
	defer srv.Close()

	st := &mockShopeeStore{
		tok: &domain.OAuthToken{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  "tenant_1",
			AccessToken: "tok_test",
			SellerID:    "555666",
			ExpiresAt:   time.Now().Add(2 * time.Hour),
		},
	}
	p := NewProvider(config.ShopeeConfig{
		PartnerID:  "123456",
		PartnerKey: "secretkey",
		APIBaseURL: srv.URL,
	}, st, srv.Client())

	comments, err := p.GetItemComments(context.Background(), "tenant_1", 50)
	if err != nil {
		t.Fatalf("GetItemComments failed: %v", err)
	}
	if len(comments) != 2 {
		t.Fatalf("len(comments) = %d, want 2", len(comments))
	}
	if comments[0].Comment != "Vaso lindo demais, acabamento perfeito e chegou super bem embalado!" {
		t.Fatalf("unexpected comment[0]: %q", comments[0].Comment)
	}
	if comments[0].BuyerUsername != "m***a" || comments[0].OrderSN != "261201ABC" {
		t.Fatalf("unexpected buyer/order: %+v", comments[0])
	}
	if comments[0].SellerReply == "" {
		t.Fatalf("expected SellerReply to be populated")
	}
	if len(comments[0].MediaURLs) != 1 || comments[0].MediaURLs[0] != "https://cf.shopee.com.br/file/photo1.jpg" {
		t.Fatalf("unexpected MediaURLs: %v", comments[0].MediaURLs)
	}
	if comments[1].RatingStar != 5 || comments[1].Comment != "" {
		t.Fatalf("unexpected star-only review: %+v", comments[1])
	}
}

func TestRunAutoBoost_WaitsShortCooldownAndBoosts(t *testing.T) {
	origSleep := boostSleepWithContext
	defer func() { boostSleepWithContext = origSleep }()

	var slept time.Duration
	boostSleepWithContext = func(_ context.Context, d time.Duration) error {
		slept = d
		return nil
	}

	boostedCalls := 0
	boostItemsCalled := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/product/get_boosted_list":
			boostedCalls++
			if boostedCalls == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": "",
					"response": map[string]any{
						"item_list": []map[string]any{
							{"item_id": 101, "cooldown_second": 12},
							{"item_id": 102, "cooldown_second": 12},
							{"item_id": 103, "cooldown_second": 12},
							{"item_id": 104, "cooldown_second": 12},
							{"item_id": 105, "cooldown_second": 12},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"item_list": []map[string]any{}},
			})
		case "/api/v2/product/get_item_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item": []map[string]any{
						{"item_id": 101},
						{"item_id": 102},
						{"item_id": 103},
						{"item_id": 104},
						{"item_id": 105},
					},
					"has_next_page": false,
				},
			})
		case "/api/v2/product/get_item_base_info":
			items := make([]map[string]any, 0, 5)
			for _, id := range []int64{101, 102, 103, 104, 105} {
				items = append(items, map[string]any{
					"item_id":     id,
					"item_name":   "Produto Teste",
					"item_status": "NORMAL",
					"stock_info_v2": map[string]any{
						"seller_stock": []map[string]any{{"stock": 10}},
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"item_list": items},
			})
		case "/api/v2/product/get_item_extra_info":
			items := make([]map[string]any, 0, 5)
			for _, id := range []int64{101, 102, 103, 104, 105} {
				items = append(items, map[string]any{
					"item_id": id,
					"sale":    20,
					"views":   100,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"item_list": items},
			})
		case "/api/v2/product/boost_item":
			boostItemsCalled++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"success_list": map[string]any{
						"item_id_list": []int64{101, 102, 103, 104, 105},
					},
					"failure_list": []any{},
				},
			})
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	st := &mockShopeeStore{
		tok: &domain.OAuthToken{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  "tenant_1",
			AccessToken: "tok_test",
			SellerID:    "555666",
			ExpiresAt:   time.Now().Add(2 * time.Hour),
		},
	}
	p := NewProvider(config.ShopeeConfig{
		PartnerID:  "123456",
		PartnerKey: "secretkey",
		APIBaseURL: srv.URL,
	}, st, srv.Client())

	res, err := p.RunAutoBoost(context.Background(), AutoBoostOptions{
		AccountKey: "tenant_1",
		Mode:       "top_sales",
		MaxItems:   5,
	})
	if err != nil {
		t.Fatalf("RunAutoBoost failed: %v", err)
	}
	if slept != 14*time.Second {
		t.Fatalf("slept = %v, want 14s (12s cooldown + 2s buffer)", slept)
	}
	if boostedCalls != 2 {
		t.Fatalf("get_boosted_list calls = %d, want 2", boostedCalls)
	}
	if boostItemsCalled != 1 {
		t.Fatalf("boost_item calls = %d, want 1", boostItemsCalled)
	}
	if res.Status != "boosted" || len(res.BoostedNow) != 5 {
		t.Fatalf("unexpected result: status=%q boosted=%d msg=%q", res.Status, len(res.BoostedNow), res.Message)
	}
}

func TestRunAutoBoost_SkipsWaitWhenCooldownAboveThreshold(t *testing.T) {
	origSleep := boostSleepWithContext
	defer func() { boostSleepWithContext = origSleep }()

	sleepCalled := false
	boostSleepWithContext = func(_ context.Context, _ time.Duration) error {
		sleepCalled = true
		return nil
	}

	boostItemsCalled := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v2/product/get_boosted_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item_list": []map[string]any{
						{"item_id": 101, "cooldown_second": 120},
						{"item_id": 102, "cooldown_second": 120},
						{"item_id": 103, "cooldown_second": 120},
						{"item_id": 104, "cooldown_second": 120},
						{"item_id": 105, "cooldown_second": 120},
					},
				},
			})
		case "/api/v2/product/get_item_list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item":          []map[string]any{{"item_id": 101}},
					"has_next_page": false,
				},
			})
		case "/api/v2/product/get_item_base_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item_list": []map[string]any{{
						"item_id":     101,
						"item_name":   "Produto Teste",
						"item_status": "NORMAL",
						"stock_info_v2": map[string]any{
							"seller_stock": []map[string]any{{"stock": 10}},
						},
					}},
				},
			})
		case "/api/v2/product/get_item_extra_info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"item_list": []map[string]any{{"item_id": 101, "sale": 20}}},
			})
		case "/api/v2/product/boost_item":
			boostItemsCalled++
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "", "response": map[string]any{}})
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	st := &mockShopeeStore{
		tok: &domain.OAuthToken{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  "tenant_1",
			AccessToken: "tok_test",
			SellerID:    "555666",
			ExpiresAt:   time.Now().Add(2 * time.Hour),
		},
	}
	p := NewProvider(config.ShopeeConfig{
		PartnerID:  "123456",
		PartnerKey: "secretkey",
		APIBaseURL: srv.URL,
	}, st, srv.Client())

	res, err := p.RunAutoBoost(context.Background(), AutoBoostOptions{
		AccountKey: "tenant_1",
		Mode:       "top_sales",
		MaxItems:   5,
	})
	if err != nil {
		t.Fatalf("RunAutoBoost failed: %v", err)
	}
	if sleepCalled {
		t.Fatalf("expected no wait when cooldown (120s) exceeds threshold (%ds)", ShopeeMaxShortCooldownWaitSec)
	}
	if boostItemsCalled != 0 {
		t.Fatalf("expected boost_item not to be called")
	}
	if res.Status != "cooldown" {
		t.Fatalf("status = %q, want cooldown", res.Status)
	}
}

func TestSanitizeShopeeListing_PreservesBRTaxPreOrderExtendedDescAndSummaryStock(t *testing.T) {
	rawEnvelope := map[string]any{
		"response": map[string]any{
			"item_list": []any{
				map[string]any{
					"item_id":          float64(58271552758),
					"item_name":        "Vaso Cachepot Fofinho Meditando",
					"description_type": "extended",
					"description_info": map[string]any{
						"extended_description": map[string]any{
							"field_list": []any{
								map[string]any{"field_type": "text", "text": "Linha 1 do vaso decorativo."},
								map[string]any{"field_type": "text", "text": "Dimensões: 6,7 x 8,2 x 8,2 cm."},
							},
						},
					},
					"category_id": float64(101161),
					"weight":      "0.2",
					"dimension": map[string]any{
						"package_height": float64(20),
						"package_length": float64(20),
						"package_width":  float64(20),
					},
					"brand": map[string]any{
						"brand_id":            float64(0),
						"original_brand_name": "NoBrand",
					},
					"pre_order": map[string]any{
						"is_pre_order": false,
						"days_to_ship": float64(2),
					},
					"tax_info": map[string]any{
						"ncm":             "39269090",
						"csosn":           "400",
						"same_state_cfop": "5102",
						"diff_state_cfop": "6102",
						"measure_unit":    "UN",
						"origin":          "0",
						"operation_type":  "2",
						"pis_cofins_cst":  "49",
						"cest":            "", // empty string must be stripped
					},
					"price_info": []any{
						map[string]any{"original_price": 29.90, "current_price": 25.90},
					},
					"stock_info_v2": map[string]any{
						"summary_info": map[string]any{"total_available_stock": float64(43)},
					},
					"logistic_info": []any{
						map[string]any{"logistic_id": float64(91003), "enabled": true, "is_free": false},
						map[string]any{"logistic_id": float64(90024), "enabled": true, "is_free": false},
					},
					"attribute_list": []any{
						map[string]any{
							"attribute_id": float64(100942),
							"attribute_value_list": []any{
								map[string]any{"value_id": float64(0), "original_value_name": "6,7 x 8,2 x 8,2"},
							},
						},
						map[string]any{
							"attribute_id": float64(101029),
							"attribute_value_list": []any{
								map[string]any{"value_id": float64(0), "original_value_name": "200", "value_unit": "ML"},
							},
						},
					},
					"image": map[string]any{
						"image_id_list": []any{"img_old_1"},
						"image_ratio":   "1:1",
					},
				},
			},
		},
	}

	sanitized, _ := SanitizeListing(rawEnvelope)
	if sanitized["description_type"] != "normal" {
		t.Fatalf("description_type = %v, want normal", sanitized["description_type"])
	}
	if desc := asString(sanitized["description"]); desc != "Linha 1 do vaso decorativo.\nDimensões: 6,7 x 8,2 x 8,2 cm." {
		t.Fatalf("unexpected extracted extended description: %q", desc)
	}
	tax, ok := sanitized["tax_info"].(map[string]any)
	if !ok || tax["ncm"] != "39269090" || tax["csosn"] != "400" {
		t.Fatalf("expected BR tax_info preserved, got: %#v", sanitized["tax_info"])
	}
	if tax["cest"] != "00" {
		t.Fatalf("expected empty cest to default to '00' when NCM is set, got: %#v", tax)
	}
	if preOrder, ok := sanitized["pre_order"].(map[string]any); !ok || preOrder["days_to_ship"] != 2 {
		t.Fatalf("expected pre_order preserved, got: %#v", sanitized["pre_order"])
	}
	if ss, ok := sanitized["seller_stock"].([]map[string]any); !ok || len(ss) != 1 || ss[0]["stock"] != 43 {
		t.Fatalf("expected seller_stock=43 from summary_info, got: %#v", sanitized["seller_stock"])
	}

	// Merge request with ItemStatus=UNLIST, custom attribute override preserving value_unit, and variation fallback price.
	tpl := domain.ListingTemplate{
		ID:               "tpl_sh_vaso",
		Marketplace:      domain.MarketplaceShopee,
		ModelType:        "shopee_v2",
		Description:      asString(sanitized["description"]),
		SanitizedPayload: sanitized,
	}
	vPrice := 30.90
	vStock := 10
	merged, _ := MergeTemplateWithRequest(tpl, domain.PublishProductRequest{
		TemplateID: tpl.ID,
		Title:      "Vaso Cachepot Fofinho Gamer 3D",
		ItemStatus: "UNLIST",
		Pictures:   []domain.PictureInput{{ID: "img_new_1"}},
		Attributes: []domain.AttributeInput{
			{ID: "100942", ValueName: "6,0 x 8,8 x 8,8"},
			{ID: "101029", ValueName: "250"},
		},
		Variations: []domain.VariationInput{
			{Name: "Preto", SKU: "VASO-GAM-PRE", Price: &vPrice, Stock: &vStock, ImageID: "img_new_1"},
		},
	})
	if merged["item_status"] != "UNLIST" {
		t.Fatalf("item_status = %v, want UNLIST", merged["item_status"])
	}
	if imgMap, ok := merged["image"].(map[string]any); !ok || imgMap["image_ratio"] != "1:1" {
		t.Fatalf("expected image_ratio preserved on picture replacement, got: %#v", merged["image"])
	}
	attrList := toMapSlice(merged["attribute_list"])
	foundDim := false
	foundUnit := false
	for _, a := range attrList {
		id, _ := asInt64(a["attribute_id"])
		vals := toMapSlice(a["attribute_value_list"])
		if id == 100942 && len(vals) == 1 && vals[0]["original_value_name"] == "6,0 x 8,8 x 8,8" && vals[0]["value_id"] == int64(0) {
			foundDim = true
		}
		if id == 101029 && len(vals) == 1 && vals[0]["original_value_name"] == "250" && vals[0]["value_unit"] == "ML" {
			foundUnit = true
		}
	}
	if !foundDim || !foundUnit {
		t.Fatalf("attribute merge did not default value_id=0 or preserve value_unit: %#v", attrList)
	}
}

func TestShopeePublishListing_AutoUploadAndVariationsWithFallback(t *testing.T) {
	var addItemBody map[string]any
	var initBodies []map[string]any
	uploadCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cdn/preto.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("fake-jpeg-bytes"))
		case "/api/v2/media_space/upload_image":
			uploadCount++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"image_info": map[string]any{
						"image_id": "sg-uploaded-1",
					},
				},
			})
		case "/api/v2/product/add_item":
			_ = json.NewDecoder(r.Body).Decode(&addItemBody)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": "",
				"response": map[string]any{
					"item_id": int64(9900112233),
				},
			})
		case "/api/v2/product/init_tier_variation":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			initBodies = append(initBodies, body)
			w.Header().Set("Content-Type", "application/json")
			if len(initBodies) == 1 {
				// Simulate category enforcing standardise_tier_variation
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "product.error_param",
					"message": "Please use standardise_tier_variation for this category",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":    "",
				"response": map[string]any{"item_id": int64(9900112233)},
			})
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	st := &mockShopeeStore{
		tok: &domain.OAuthToken{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  "tenant_2",
			AccessToken: "tok_test",
			SellerID:    "1920792583",
			ExpiresAt:   time.Now().Add(2 * time.Hour),
		},
	}
	p := NewProvider(config.ShopeeConfig{
		PartnerID:  "123456",
		PartnerKey: "secretkey",
		APIBaseURL: srv.URL,
	}, st, srv.Client())

	tpl := domain.ListingTemplate{
		ID:          "tpl_sh_base",
		Marketplace: domain.MarketplaceShopee,
		AccountKey:  "tenant_2",
		ModelType:   "shopee_v2",
		SanitizedPayload: map[string]any{
			"category_id":    int64(101161),
			"weight":         0.2,
			"dimension":      map[string]any{"package_height": 20, "package_length": 20, "package_width": 20},
			"logistic_info":  []map[string]any{{"logistic_id": int64(91003), "enabled": true, "is_free": false}},
			"brand":          map[string]any{"brand_id": int64(0), "original_brand_name": "NoBrand"},
			"condition":      "NEW",
			"original_price": 29.90,
			"seller_stock":   []map[string]any{{"stock": 10}},
			"tax_info":       map[string]any{"ncm": "39269090", "csosn": "400"},
		},
	}

	price := 30.90
	stock := 10
	res, err := p.PublishListing(context.Background(), tpl, domain.PublishProductRequest{
		AccountKey:        "tenant_2",
		TemplateID:        tpl.ID,
		Title:             "Vaso Cachepot Fofinho Gamer Para Suculentas",
		Description:       "Vaso decorativo gamer impresso em 3D em PLA de alta qualidade.",
		Price:             &price,
		AvailableQuantity: &stock,
		ItemStatus:        "UNLIST",
		Pictures:          []domain.PictureInput{{Source: srv.URL + "/cdn/preto.jpg"}},
		VariationTierName: "Cor",
		Variations: []domain.VariationInput{
			{Name: "Preto", SKU: "VASO-GAM-PRE", Price: &price, Stock: &stock, ImageID: "sg-uploaded-1"},
			{Name: "Branco", SKU: "VASO-GAM-BRA", Price: &price, Stock: &stock, ImageID: "sg-branco-2"},
		},
	})
	if err != nil {
		t.Fatalf("PublishListing failed: %v", err)
	}
	if uploadCount != 1 {
		t.Fatalf("uploadCount = %d, want 1", uploadCount)
	}
	if !res.Published || res.ExternalItemID != "9900112233" {
		t.Fatalf("unexpected publish result: %+v", res)
	}
	if addItemBody["item_status"] != "UNLIST" {
		t.Fatalf("add_item item_status = %v, want UNLIST", addItemBody["item_status"])
	}
	if !res.VariationsApplied || res.VariationsCount != 2 || res.VariationsError != "" {
		t.Fatalf("expected variations applied via fallback, got applied=%v count=%d err=%q", res.VariationsApplied, res.VariationsCount, res.VariationsError)
	}
	if len(initBodies) != 2 {
		t.Fatalf("expected 2 init_tier_variation attempts (classic + standardise), got %d", len(initBodies))
	}
	if _, hasStd := initBodies[1]["standardise_tier_variation"]; !hasStd {
		t.Fatalf("expected standardise_tier_variation on retry payload: %#v", initBodies[1])
	}
	if _, hasModel := initBodies[1]["model"]; !hasModel {
		t.Fatalf("expected model array on retry payload: %#v", initBodies[1])
	}
}

func TestBuildShopeeSales_ReconcilesExactEscrowWithoutDoubleDiscount(t *testing.T) {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -30)

	// Product price R$ 50.00, seller voucher R$ 5.00, buyer paid R$ 10.00 shipping -> TotalAmount = R$ 55.00.
	// Commission+Service = R$ 12.00, actual shipping = R$ 10.00 (seller ship = 0), official EscrowAmount = 50 - 5 - 12 = R$ 33.00.
	order := OrderDetail{
		OrderSN:             "261015ABC123",
		OrderStatus:         "COMPLETED",
		Currency:            "BRL",
		CreateTime:          now.Unix(),
		TotalAmount:         55.00,
		EscrowLoaded:        true,
		EscrowAmount:        33.00,
		EscrowProductGross:  50.00,
		SellerSaleFees:      12.00,
		SellerShippingCost:  0.00,
		SellerDiscountTotal: 5.00,
	}
	order.ItemList = append(order.ItemList, struct {
		ItemID                 int64   `json:"item_id"`
		ItemName               string  `json:"item_name"`
		ItemSKU                string  `json:"item_sku"`
		ModelQuantityPurchased int     `json:"model_quantity_purchased"`
		ModelDiscountedPrice   float64 `json:"model_discounted_price"`
		ModelOriginalPrice     float64 `json:"model_original_price"`
	}{
		ItemID:                 777,
		ItemName:               "Vaso 3D",
		ModelQuantityPurchased: 2,
		ModelDiscountedPrice:   25.00,
		ModelOriginalPrice:     30.00,
	})

	sales, perItem, _, _ := buildShopeeSales([]OrderDetail{order}, nil, from, now)
	if sales.GrossRevenue != 50.00 {
		t.Errorf("GrossRevenue = %.2f, want 50.00 (product subtotal without buyer shipping)", sales.GrossRevenue)
	}
	if sales.TotalSaleFees != 12.00 || sales.TotalDiscounts != 5.00 || sales.TotalShippingCost != 0 {
		t.Errorf("unexpected costs: fees=%.2f ship=%.2f disc=%.2f", sales.TotalSaleFees, sales.TotalShippingCost, sales.TotalDiscounts)
	}
	if sales.NetRevenue != 33.00 {
		t.Errorf("NetRevenue = %.2f, want 33.00 (exact official EscrowAmount)", sales.NetRevenue)
	}
	if agg := perItem[777]; agg == nil || agg.Revenue != 50.00 || agg.SaleFees != 12.00 || agg.Discounts != 5.00 {
		t.Errorf("unexpected item agg: %+v", agg)
	}

	// Fallback case: empty ItemList so GrossRevenue uses TotalAmount (45.00, ALREADY post-voucher),
	// EscrowAmount = 33.00 -> voucher must NOT be deducted a second time!
	orderNoItems := OrderDetail{
		OrderSN:             "261015NOITEM",
		OrderStatus:         "COMPLETED",
		Currency:            "BRL",
		CreateTime:          now.Unix(),
		TotalAmount:         45.00,
		EscrowLoaded:        true,
		EscrowAmount:        33.00,
		SellerSaleFees:      12.00,
		SellerShippingCost:  0.00,
		SellerDiscountTotal: 5.00,
	}
	sales2, _, _, _ := buildShopeeSales([]OrderDetail{orderNoItems}, nil, from, now)
	if sales2.NetRevenue != 33.00 {
		t.Errorf("fallback NetRevenue = %.2f, want 33.00 (must not double-deduct voucher)", sales2.NetRevenue)
	}
	if sales2.TotalDiscounts != 0 {
		t.Errorf("fallback TotalDiscounts = %.2f, want 0.00 (already reflected in TotalAmount)", sales2.TotalDiscounts)
	}
}
