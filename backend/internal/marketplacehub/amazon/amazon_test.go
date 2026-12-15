package amazon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"az3d-backend/internal/marketplacehub/compliance"
	"az3d-backend/internal/marketplacehub/config"
	"az3d-backend/internal/marketplacehub/domain"
)

func TestParseReference_AmazonFormats(t *testing.T) {
	tests := []struct {
		raw      string
		wantSKU  string
		wantASIN string
	}{
		{
			raw:      "https://www.amazon.com.br/Cafeteira-Expressa/dp/B09V3KXJPB/ref=sr_1_1",
			wantASIN: "B09V3KXJPB",
		},
		{
			raw:      "B09V3KXJPB",
			wantASIN: "B09V3KXJPB",
		},
		{
			raw:     "sku:CAF-001",
			wantSKU: "CAF-001",
		},
		{
			raw:     "MEU-SKU-LOJA-01",
			wantSKU: "MEU-SKU-LOJA-01",
		},
	}

	for _, tc := range tests {
		got, err := ParseReference(tc.raw)
		if err != nil {
			t.Errorf("ParseReference(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got.SKU != tc.wantSKU || got.ASIN != tc.wantASIN {
			t.Errorf("ParseReference(%q) = sku:%q asin:%q, want sku:%q asin:%q", tc.raw, got.SKU, got.ASIN, tc.wantSKU, tc.wantASIN)
		}
	}
}

func TestSanitizeAndMergeAmazonTemplate(t *testing.T) {
	rawListing := map[string]any{
		"sku": "OLD-SKU-01",
		"summaries": []any{
			map[string]any{
				"marketplaceId": "A2Q3Y263D00KWC",
				"asin":          "B09V3KXJPB",
				"productType":   "COFFEE_MAKER",
			},
		},
		"attributes": map[string]any{
			"item_name": []any{
				map[string]any{"value": "Cafeteira Molde Amazon", "language_tag": "pt_BR", "marketplace_id": "A2Q3Y263D00KWC"},
			},
			"brand": []any{
				map[string]any{"value": "Oster", "language_tag": "pt_BR", "marketplace_id": "A2Q3Y263D00KWC"},
			},
			"main_product_image_locator": []any{
				map[string]any{"media_location": "https://cdn.example.com/old.jpg", "marketplace_id": "A2Q3Y263D00KWC"},
			},
			"externally_assigned_product_identifier": []any{
				map[string]any{"type": "ean", "value": "7891000315507", "marketplace_id": "A2Q3Y263D00KWC"},
			},
		},
	}

	sanitized, meta := SanitizeListing(rawListing, "A2Q3Y263D00KWC")
	if sanitized["productType"] != "COFFEE_MAKER" {
		t.Fatalf("productType = %v, want COFFEE_MAKER", sanitized["productType"])
	}
	if _, hasSKU := sanitized["sku"]; hasSKU {
		t.Errorf("read-only sku must not be kept inside sanitized payload")
	}
	if meta["template_gtin"] != "7891000315507" {
		t.Errorf("template_gtin = %v", meta["template_gtin"])
	}

	tpl := domain.ListingTemplate{
		ID:               "tpl_amz_test",
		Marketplace:      domain.MarketplaceAmazon,
		ModelType:        "amazon_sp_api_2021_08_01",
		SanitizedPayload: sanitized,
		Metadata:         meta,
	}

	newPrice := 429.90
	newQty := 12
	merged, sku, _ := MergeTemplateWithRequest(tpl, domain.PublishProductRequest{
		TemplateID:        tpl.ID,
		SKU:               "NEW-AMZ-SKU-01",
		Title:             "Cafeteira Nova Inox 2026",
		Price:             &newPrice,
		AvailableQuantity: &newQty,
		GTIN:              "4006381333931",
		Description:       "Cafeteira em aço inox com vaporizador profissional e garantia de 12 meses.",
		Pictures:          []domain.PictureInput{{Source: "https://cdn.example.com/new.jpg"}},
	}, "A2Q3Y263D00KWC")

	if sku != "NEW-AMZ-SKU-01" {
		t.Errorf("sku = %q", sku)
	}
	attrs := merged["attributes"].(map[string]any)
	if extractFirstAttrString(attrs, "item_name") != "Cafeteira Nova Inox 2026" {
		t.Errorf("item_name = %q", extractFirstAttrString(attrs, "item_name"))
	}
	if ExtractExternalID(attrs) != "4006381333931" {
		t.Errorf("gtin = %q", ExtractExternalID(attrs))
	}
	if pics := ExtractImageLocations(attrs); len(pics) != 1 || pics[0] != "https://cdn.example.com/new.jpg" {
		t.Errorf("pictures = %v", pics)
	}
}

func TestMergeAmazonTemplate_BRFieldsAndGTINExemption(t *testing.T) {
	tpl := domain.ListingTemplate{
		ID:          "tpl_amz_br",
		Marketplace: domain.MarketplaceAmazon,
		ModelType:   "amazon_sp_api_2021_08_01",
		SanitizedPayload: map[string]any{
			"productType":  "HOME",
			"requirements": "LISTING",
			"attributes":   map[string]any{},
		},
	}
	price := 49.90
	qty := 10
	payload, sku, desc := MergeTemplateWithRequest(tpl, domain.PublishProductRequest{
		TemplateID:        tpl.ID,
		SKU:               "AZ3D-VASO-01",
		Title:             "Vaso Decorativo Impressão 3D PLA Moderno 15cm",
		Price:             &price,
		AvailableQuantity: &qty,
		Description:       "Vaso minimalista produzido em impressão 3D com PLA biodegradável de alta qualidade.",
		Pictures:          []domain.PictureInput{{Source: "https://cdn.az3d.test/vaso.jpg"}},
		ExtraFields: map[string]any{
			"brand":                "Genérico",
			"gtin_exemption":       true,
			"bullet_points":        []string{"Material PLA biodegradável", "Altura 15 cm"},
			"package_weight_grams": 220.0,
			"package_dimensions_cm": map[string]any{
				"length": 18.0,
				"width":  14.0,
				"height": 16.0,
			},
		},
	}, "A2Q3Y263D00KWC")

	if sku != "AZ3D-VASO-01" {
		t.Fatalf("sku = %q", sku)
	}
	attrs := payload["attributes"].(map[string]any)
	if extractFirstAttrString(attrs, "brand") != "Genérico" {
		t.Errorf("brand = %q, want Genérico", extractFirstAttrString(attrs, "brand"))
	}
	if !hasBoolAttr(attrs, "supplier_declared_has_product_identifier_exemption") {
		t.Errorf("expected supplier_declared_has_product_identifier_exemption=true")
	}
	if countAttrEntries(attrs, "bullet_point") != 2 {
		t.Errorf("bullet_point count = %d, want 2", countAttrEntries(attrs, "bullet_point"))
	}

	report := compliance.ValidatePayload(payload, desc, compliance.Context{
		Marketplace: domain.MarketplaceAmazon,
		ModelType:   "amazon_sp_api_2021_08_01",
		SKU:         sku,
	})
	if !report.Passed {
		t.Fatalf("expected compliance to pass with GTIN exemption, errors=%+v", report.Errors)
	}
	for _, w := range report.Warnings {
		if w.Rule == "MISSING_GTIN" {
			t.Errorf("unexpected MISSING_GTIN warning when gtin_exemption=true")
		}
	}
}

func TestMergeAmazonTemplate_ParentVariationContainer(t *testing.T) {
	tpl := domain.ListingTemplate{
		ID:          "tpl_amz_br",
		Marketplace: domain.MarketplaceAmazon,
		ModelType:   "amazon_sp_api_2021_08_01",
		SanitizedPayload: map[string]any{
			"productType":  "VASE",
			"requirements": "LISTING",
			"attributes": map[string]any{
				"condition_type":          []map[string]any{{"value": "new_new", "marketplace_id": "A2Q3Y263D00KWC"}},
				"merchant_shipping_group": []map[string]any{{"value": "legacy-template-id", "marketplace_id": "A2Q3Y263D00KWC"}},
			},
		},
	}

	payload, sku, desc := MergeTemplateWithRequest(tpl, domain.PublishProductRequest{
		TemplateID:  tpl.ID,
		SKU:         "SKU-VAS-COR",
		CategoryID:  "VASE",
		Title:       "Vasinho Cachepô Coração Impressão 3D Decorativo",
		Description: "Vasinho decorativo produzido em impressão 3D com filamento PLA.",
		Pictures:    []domain.PictureInput{{Source: "https://cdn.az3d.test/vaso-parent.jpg"}},
		ExtraFields: map[string]any{
			"brand": "Genérico",
			"attributes": map[string]any{
				"parentage_level": []map[string]any{{"value": "parent", "marketplace_id": "A2Q3Y263D00KWC"}},
				"variation_theme": []map[string]any{{"name": "COLOR"}},
			},
		},
	}, "A2Q3Y263D00KWC")

	if payload["requirements"] != "LISTING_PRODUCT_ONLY" {
		t.Fatalf("requirements = %v, want LISTING_PRODUCT_ONLY", payload["requirements"])
	}
	attrs := payload["attributes"].(map[string]any)
	for _, forbidden := range []string{"purchasable_offer", "fulfillment_availability", "condition_type", "merchant_shipping_group", "list_price", "color"} {
		if _, exists := attrs[forbidden]; exists {
			t.Errorf("parent listing should strip offer/child attribute %q", forbidden)
		}
	}

	report := compliance.ValidatePayload(payload, desc, compliance.Context{
		Marketplace: domain.MarketplaceAmazon,
		ModelType:   "amazon_sp_api_2021_08_01",
		SKU:         sku,
	})
	if !report.Passed {
		t.Fatalf("expected parent listing to pass compliance without price/quantity, errors=%+v", report.Errors)
	}
}

type fakeAmazonStore struct {
	tok *domain.OAuthToken
}

func (f *fakeAmazonStore) Backend() string                                             { return "memory" }
func (f *fakeAmazonStore) Close() error                                                { return nil }
func (f *fakeAmazonStore) SaveOAuthState(_ context.Context, _ domain.OAuthState) error { return nil }
func (f *fakeAmazonStore) ConsumeOAuthState(_ context.Context, _ string, _ domain.MarketplaceID) (*domain.OAuthState, error) {
	return nil, nil
}
func (f *fakeAmazonStore) GetOAuthToken(_ context.Context, _ domain.MarketplaceID, _ string) (*domain.OAuthToken, error) {
	return f.tok, nil
}
func (f *fakeAmazonStore) UpsertOAuthToken(_ context.Context, tok domain.OAuthToken) error {
	cp := tok
	f.tok = &cp
	return nil
}
func (f *fakeAmazonStore) SaveTemplate(_ context.Context, _ domain.ListingTemplate) error { return nil }
func (f *fakeAmazonStore) GetTemplate(_ context.Context, _ string) (*domain.ListingTemplate, error) {
	return nil, nil
}
func (f *fakeAmazonStore) ListTemplates(_ context.Context, _ domain.MarketplaceID) ([]domain.ListingTemplate, error) {
	return nil, nil
}
func (f *fakeAmazonStore) DeleteTemplate(_ context.Context, _ string) error            { return nil }
func (f *fakeAmazonStore) SavePublishLog(_ context.Context, _ domain.PublishLog) error { return nil }
func (f *fakeAmazonStore) ListPublishLogs(_ context.Context, _ domain.MarketplaceID, _ int) ([]domain.PublishLog, error) {
	return nil, nil
}

func TestCollectStoreMetrics_AmazonLiveWithFinancesAndListings(t *testing.T) {
	now := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-amz-access-token") != "amz-live-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/sellers/v1/marketplaceParticipations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": []map[string]any{
					{
						"storeName": "AZ 3D Studio",
						"marketplace": map[string]any{
							"id":                  "A2Q3Y263D00KWC",
							"countryCode":         "BR",
							"defaultCurrencyCode": "BRL",
						},
						"participation": map[string]any{
							"isParticipating":      true,
							"hasSuspendedListings": false,
						},
					},
				},
			})
		case "/listings/2021-08-01/items/A1SELLERBR":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"numberOfResults": 1,
				"items": []map[string]any{
					{
						"sku": "AZ3D-01",
						"summaries": []map[string]any{
							{
								"asin":        "B0AZ3D0001",
								"productType": "HOME",
								"itemName":    "Suporte Controle PS5 Impressão 3D PLA Preto",
								"status":      []string{"BUYABLE"},
								"mainImage":   map[string]any{"link": "https://cdn.example.com/1.jpg"},
							},
						},
						"offers": []map[string]any{
							{"price": map[string]any{"amount": 59.90}},
						},
						"fulfillmentAvailability": []map[string]any{
							{"fulfillmentChannelCode": "DEFAULT", "quantity": 8},
						},
						"attributes": map[string]any{
							"main_product_image_locator": []map[string]any{{"media_location": "https://cdn.example.com/1.jpg"}},
							"bullet_point": []map[string]any{
								{"value": "Tópico 1"},
								{"value": "Tópico 2"},
								{"value": "Tópico 3"},
							},
							"product_description": []map[string]any{{"value": "Descrição detalhada com mais de quarenta caracteres para o anúncio."}},
						},
					},
				},
			})
		case "/orders/v0/orders":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"Orders": []map[string]any{
						{
							"AmazonOrderId":          "701-1234567-0000001",
							"OrderStatus":            "Shipped",
							"PurchaseDate":           now,
							"FulfillmentChannel":     "MFN",
							"NumberOfItemsShipped":   2,
							"NumberOfItemsUnshipped": 0,
							"OrderTotal":             map[string]any{"CurrencyCode": "BRL", "Amount": "119.80"},
						},
					},
				},
			})
		case "/orders/v0/orders/701-1234567-0000001/orderItems":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"OrderItems": []map[string]any{
						{
							"ASIN":            "B0AZ3D0001",
							"SellerSKU":       "AZ3D-01",
							"Title":           "Suporte Controle PS5 Impressão 3D PLA Preto",
							"QuantityOrdered": 2,
							"ItemPrice":       map[string]any{"CurrencyCode": "BRL", "Amount": "119.80"},
						},
					},
				},
			})
		case "/finances/v0/orders/701-1234567-0000001/financialEvents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"FinancialEvents": map[string]any{
						"ShipmentEventList": []map[string]any{
							{
								"ShipmentItemList": []map[string]any{
									{
										"ItemChargeList": []map[string]any{
											{"ChargeType": "Principal", "ChargeAmount": map[string]any{"CurrencyAmount": 119.80}},
										},
										"ItemFeeList": []map[string]any{
											{"FeeType": "Commission", "FeeAmount": map[string]any{"CurrencyAmount": -17.97}},
											{"FeeType": "ShippingHB", "FeeAmount": map[string]any{"CurrencyAmount": -12.00}},
										},
									},
								},
							},
						},
					},
				},
			})
		case "/reports/2021-06-30/reports":
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := &fakeAmazonStore{
		tok: &domain.OAuthToken{
			Marketplace:  domain.MarketplaceAmazon,
			AccountKey:   "tenant_1",
			AccessToken:  "amz-live-token",
			RefreshToken: "Atzr|test",
			ExpiresAt:    time.Now().UTC().Add(time.Hour),
			SellerID:     "A1SELLERBR",
			SellerName:   "AZ 3D Studio",
		},
	}
	prov := NewProvider(config.AmazonConfig{
		ClientID:      "amzn1.application-oa2-client.test",
		ClientSecret:  "secret",
		MarketplaceID: "A2Q3Y263D00KWC",
		APIBaseURL:    server.URL,
	}, store, server.Client())

	report, err := prov.CollectStoreMetrics(context.Background(), domain.StoreMetricsOptions{
		AccountKey: "tenant_1",
		Days:       30,
		MaxItems:   50,
	})
	if err != nil {
		t.Fatalf("CollectStoreMetrics failed: %v", err)
	}
	if report.Marketplace != domain.MarketplaceAmazon {
		t.Errorf("marketplace = %q", report.Marketplace)
	}
	if report.Seller.Nickname != "AZ 3D Studio" {
		t.Errorf("seller nickname = %q", report.Seller.Nickname)
	}
	if report.Sales.PaidOrders != 1 || report.Sales.UnitsSold != 2 {
		t.Errorf("sales orders/units = %d/%d", report.Sales.PaidOrders, report.Sales.UnitsSold)
	}
	if report.Sales.GrossRevenue != 119.80 || report.Sales.TotalSaleFees != 17.97 || report.Sales.TotalShippingCost != 12.00 {
		t.Errorf("unexpected financials: gross=%.2f fees=%.2f ship=%.2f", report.Sales.GrossRevenue, report.Sales.TotalSaleFees, report.Sales.TotalShippingCost)
	}
	if report.Sales.NetRevenue != 89.83 {
		t.Errorf("net revenue = %.2f, want 89.83", report.Sales.NetRevenue)
	}
	if len(report.Items) != 1 || report.Items[0].PeriodRevenue != 119.80 || report.Items[0].PeriodSaleFees != 17.97 {
		t.Errorf("unexpected items: %+v", report.Items)
	}
	if report.Catalog.TotalStockUnits != 8 || report.Catalog.InventoryRetailValue != 479.20 {
		t.Errorf("unexpected catalog inventory totals: stock=%d retail=%.2f", report.Catalog.TotalStockUnits, report.Catalog.InventoryRetailValue)
	}
	if len(report.Recommendations) == 0 {
		t.Errorf("expected recommendations to be populated")
	}
}

func TestBuildAmazonSales_DoesNotDoubleDeductPromotionAndReconcilesNetProceeds(t *testing.T) {
	now := time.Now().UTC()
	from := now.AddDate(0, 0, -30)

	// ItemPrice = 100.00 (gross pre-promo), PromotionDiscount = 10.00, buyer ShippingPrice = 12.00
	// -> OrderTotalAmount = 102.00. Finances: Commission = 15.00, ShippingHB = 12.00 (offset by buyer shipping),
	// Promo = 10.00 -> SellerNetProceeds = 100 + 12 - 15 - 12 - 10 = 75.00.
	order := AmazonOrder{
		AmazonOrderID:       "701-9999999-0000001",
		OrderStatus:         "Shipped",
		PurchaseDate:        now,
		FulfillmentChannel:  "MFN",
		OrderTotalAmount:    102.00,
		OrderTotalCurrency:  "BRL",
		FinancialsLoaded:    true,
		SellerSaleFees:      15.00,
		SellerShippingCost:  12.00,
		SellerDiscountTotal: 10.00,
		SellerNetProceeds:   75.00,
		Items: []AmazonOrderItem{
			{
				ASIN:              "B0TEST01",
				SellerSKU:         "SKU-01",
				Title:             "Vaso 3D",
				QuantityOrdered:   1,
				ItemPrice:         100.00,
				ShippingPrice:     12.00,
				PromotionDiscount: 10.00,
			},
		},
	}

	sales, _, _, _ := buildAmazonSales([]AmazonOrder{order}, from, now)
	if sales.GrossRevenue != 100.00 {
		t.Errorf("GrossRevenue = %.2f, want 100.00 (ItemPrice pre-promo, excluding buyer shipping)", sales.GrossRevenue)
	}
	if sales.TotalShippingCost != 0.00 {
		t.Errorf("TotalShippingCost = %.2f, want 0.00 (buyer paid 12.00 shipping offsetting 12.00 postage)", sales.TotalShippingCost)
	}
	if sales.TotalDiscounts != 10.00 || sales.TotalSaleFees != 15.00 {
		t.Errorf("unexpected fees/disc: fees=%.2f disc=%.2f", sales.TotalSaleFees, sales.TotalDiscounts)
	}
	if sales.NetRevenue != 75.00 {
		t.Errorf("NetRevenue = %.2f, want 75.00 (exact SellerNetProceeds)", sales.NetRevenue)
	}
}
