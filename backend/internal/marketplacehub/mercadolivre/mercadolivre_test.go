package mercadolivre

import (
	"testing"

	"az3d-backend/internal/marketplacehub/domain"
)

func TestParseReference_RealSellerUserProductsURL(t *testing.T) {
	rawURL := "https://vendedores.mercadolivre.com.br/anuncios/MLBU4923385535/modificar/bomni/product/3624201494-update_omni-7f203d54631f/family_detail_form?item_id=MLB7513260754&callback_url=https%3A%2F%2Fvendedores.mercadolivre.com.br%2Fanuncios%23from%3Dseller-menu"

	got, err := ParseReference(rawURL)
	if err != nil {
		t.Fatalf("ParseReference failed: %v", err)
	}
	if got.ItemID != "MLB7513260754" {
		t.Errorf("ItemID = %q, want MLB7513260754", got.ItemID)
	}
	if got.UserProductID != "MLBU4923385535" {
		t.Errorf("UserProductID = %q, want MLBU4923385535", got.UserProductID)
	}
	if !got.HintUserProducts {
		t.Errorf("expected HintUserProducts=true for family_detail_form + MLBU URL")
	}
}

func TestParseReference_OtherFormats(t *testing.T) {
	tests := []struct {
		input      string
		wantItemID string
		wantUPID   string
		wantHintUP bool
	}{
		{
			input:      "https://produto.mercadolivre.com.br/MLB-7513260754-produto-teste-_JM",
			wantItemID: "MLB7513260754",
		},
		{
			input:      "MLB7513260754",
			wantItemID: "MLB7513260754",
		},
		{
			input:      "MLBU4923385535",
			wantUPID:   "MLBU4923385535",
			wantHintUP: true,
		},
	}
	for _, tc := range tests {
		got, err := ParseReference(tc.input)
		if err != nil {
			t.Errorf("ParseReference(%q) unexpected err: %v", tc.input, err)
			continue
		}
		if got.ItemID != tc.wantItemID || got.UserProductID != tc.wantUPID || got.HintUserProducts != tc.wantHintUP {
			t.Errorf("ParseReference(%q) = %+v, want item=%q up=%q hint=%v", tc.input, got, tc.wantItemID, tc.wantUPID, tc.wantHintUP)
		}
	}
}

func TestSanitizeAndMergeUserProductTemplate(t *testing.T) {
	rawItem := map[string]any{
		"id":                 "MLB7513260754",
		"seller_id":          123456,
		"permalink":          "https://produto.mercadolivre.com.br/MLB-7513260754",
		"health":             0.95,
		"sold_quantity":      42,
		"title":              "Produto Antigo Completo Preto",
		"user_product_id":    "MLBU4923385535",
		"family_name":        "Produto Base Familia",
		"category_id":        "MLB1055",
		"currency_id":        "BRL",
		"buying_mode":        "buy_it_now",
		"listing_type_id":    "gold_pro",
		"condition":          "new",
		"price":              199.9,
		"available_quantity": 20,
		"shipping": map[string]any{
			"mode":          "me2",
			"local_pick_up": false,
			"free_shipping": true,
			"logistic_type": "fulfillment", // read-only, must be stripped
			"tags":          []any{"mandatory_free_shipping"},
		},
		"attributes": []any{
			map[string]any{"id": "BRAND", "name": "Marca", "value_name": "MarcaBase"},
			map[string]any{"id": "MODEL", "name": "Modelo", "value_name": "M1"},
			map[string]any{"id": "GTIN", "value_name": "7891000315507"},
			map[string]any{"id": "EXCLUSIVE_CHANNEL", "value_name": "marketplace"}, // read-only, must be stripped
		},
		"pictures": []any{
			map[string]any{"id": "OLD-PIC-1", "secure_url": "https://http2.mlstatic.com/old.jpg"},
		},
	}

	sanitized, modelType, meta := SanitizeListing(rawItem, SanitizeOptions{
		SiteID:           "MLB",
		HintUserProducts: true,
	})

	if modelType != "user_products" {
		t.Fatalf("modelType = %q, want user_products", modelType)
	}
	if _, hasID := sanitized["id"]; hasID {
		t.Errorf("read-only field 'id' was not stripped")
	}
	if _, hasTitle := sanitized["title"]; hasTitle {
		t.Errorf("legacy field 'title' should not be set for user_products template")
	}
	if sanitized["family_name"] != "Produto Base Familia" {
		t.Errorf("family_name = %v, want Produto Base Familia", sanitized["family_name"])
	}
	if ship, ok := sanitized["shipping"].(map[string]any); ok {
		if _, hasLogistic := ship["logistic_type"]; hasLogistic {
			t.Errorf("read-only shipping.logistic_type was not stripped")
		}
	}
	if meta["template_gtin"] != "7891000315507" {
		t.Errorf("metadata template_gtin = %v, want 7891000315507", meta["template_gtin"])
	}

	tpl := domain.ListingTemplate{
		ID:               "tpl_ml_test",
		Marketplace:      domain.MarketplaceMercadoLivre,
		ModelType:        modelType,
		Description:      "Descrição padrão do molde",
		SanitizedPayload: sanitized,
		Metadata:         meta,
	}

	newPrice := 259.9
	newQty := 8
	merged, desc := MergeTemplateWithRequest(tpl, domain.PublishProductRequest{
		TemplateID:        tpl.ID,
		FamilyName:        "Produto Novo 2026",
		Price:             &newPrice,
		AvailableQuantity: &newQty,
		SKU:               "SKU-2026",
		GTIN:              "4006381333931",
		Pictures:          []domain.PictureInput{{ID: "NEW-PIC-999"}},
		Attributes: []domain.AttributeInput{
			{ID: "MODEL", ValueName: "M2-Pro"},
			{ID: "COLOR", ValueName: "Azul"},
		},
	})

	if merged["family_name"] != "Produto Novo 2026" {
		t.Errorf("merged family_name = %v", merged["family_name"])
	}
	if merged["price"] != 259.9 {
		t.Errorf("merged price = %v", merged["price"])
	}
	if merged["seller_custom_field"] != "SKU-2026" {
		t.Errorf("merged seller_custom_field = %v", merged["seller_custom_field"])
	}
	if desc != "Descrição padrão do molde" {
		t.Errorf("desc fallback = %q", desc)
	}
	// Ensure stored template was not mutated.
	if tpl.SanitizedPayload["family_name"] != "Produto Base Familia" {
		t.Errorf("original template was mutated!")
	}
}
