package shopee

import (
	"testing"

	"az3d-backend/internal/marketplacehub/config"
	"az3d-backend/internal/marketplacehub/domain"
)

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
