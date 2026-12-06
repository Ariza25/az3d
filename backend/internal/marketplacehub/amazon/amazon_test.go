package amazon

import (
	"testing"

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
