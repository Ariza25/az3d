package compliance

import (
	"testing"

	"az3d-backend/internal/marketplacehub/domain"
)

func TestIsValidGTIN(t *testing.T) {
	valid := []string{
		"7891000315507", // EAN-13 valid
		"4006381333931", // EAN-13 valid
		"012345678905",  // UPC-A valid
		"96385074",      // EAN-8 valid
	}
	for _, code := range valid {
		if !IsValidGTIN(code) {
			t.Errorf("expected GTIN %q to be valid", code)
		}
	}

	invalid := []string{
		"",
		"12345",
		"7891000315508", // wrong check digit
		"789100031550A", // non-digit
	}
	for _, code := range invalid {
		if IsValidGTIN(code) {
			t.Errorf("expected GTIN %q to be invalid", code)
		}
	}
}

func TestValidatePayload_BlocksPolicyViolations(t *testing.T) {
	payload := map[string]any{
		"category_id":        "MLB1055",
		"title":              "Produto com titulo legado proibido em UP",
		"family_name":        "Meu Produto https://minhaloja.com.br",
		"price":              150.0,
		"available_quantity": 5,
		"pictures":           []map[string]any{{"source": "https://cdn.example.com/same.jpg"}},
		"attributes": []map[string]any{
			{"id": "GTIN", "value_name": "7891000315507"},
		},
	}
	desc := "<p>Fale no WhatsApp 11 99999-8888 ou teste@loja.com.br</p>"

	report := ValidatePayload(payload, desc, Context{
		Marketplace:         domain.MarketplaceMercadoLivre,
		ModelType:           "user_products",
		TemplatePictureKeys: []string{"https://cdn.example.com/same.jpg"},
		TemplateGTIN:        "7891000315507",
	})

	if report.Passed {
		t.Fatalf("expected compliance report to fail, got passed=true")
	}

	wantRules := map[string]bool{
		"UP_TITLE_CONFLICT":           false,
		"NO_EXTERNAL_LINKS":           false,
		"NO_CONTACT_EMAIL":            false,
		"NO_CONTACT_PHONE":            false,
		"NO_SOCIAL_CONTACT":           false,
		"NO_HTML_IN_DESCRIPTION":      false,
		"DUPLICATE_TEMPLATE_PICTURES": false,
		"DUPLICATE_TEMPLATE_GTIN":     false,
	}
	for _, issue := range report.Errors {
		if _, ok := wantRules[issue.Rule]; ok {
			wantRules[issue.Rule] = true
		}
	}
	for rule, found := range wantRules {
		if !found {
			t.Errorf("expected compliance rule %q to be triggered; errors=%+v", rule, report.Errors)
		}
	}
}

func TestValidatePayload_PassesCleanUserProduct(t *testing.T) {
	payload := map[string]any{
		"category_id":        "MLB1055",
		"family_name":        "Fone Bluetooth Studio Pro",
		"price":              249.90,
		"available_quantity": 10,
		"pictures":           []map[string]any{{"source": "https://cdn.example.com/novo-produto.jpg"}},
		"attributes": []map[string]any{
			{"id": "GTIN", "value_name": "4006381333931"},
		},
	}
	desc := "Fone sem fio com cancelamento ativo de ruído e bateria de 30 horas.\nGarantia de 12 meses."

	report := ValidatePayload(payload, desc, Context{
		Marketplace:         domain.MarketplaceMercadoLivre,
		ModelType:           "user_products",
		TemplatePictureKeys: []string{"https://cdn.example.com/foto-antiga.jpg"},
		TemplateGTIN:        "7891000315507",
	})

	if !report.Passed {
		t.Fatalf("expected clean payload to pass compliance, got errors=%+v", report.Errors)
	}
}

func TestValidatePayload_ShopeeRules(t *testing.T) {
	// 1. Fails when all logistics are disabled and > 9 pictures are provided
	tooManyPics := make([]any, 10)
	for i := range tooManyPics {
		tooManyPics[i] = "sg-img-" + string(rune('a'+i))
	}
	badPayload := map[string]any{
		"category_id":    int64(101161),
		"item_name":      "Vaso Gamer 3D Decorativo",
		"original_price": 30.90,
		"weight":         0.2,
		"seller_stock":   []map[string]any{{"stock": 10}},
		"logistic_info":  []map[string]any{{"logistic_id": int64(91003), "enabled": false}},
		"image":          map[string]any{"image_id_list": tooManyPics},
	}
	badReport := ValidatePayload(badPayload, "Descrição completa do produto em PLA com mais de vinte caracteres.", Context{
		Marketplace: domain.MarketplaceShopee,
		ModelType:   "shopee_v2",
	})
	if badReport.Passed {
		t.Fatalf("expected Shopee payload with disabled logistics and 10 pictures to fail")
	}
	wantErrs := map[string]bool{
		"NO_ENABLED_LOGISTICS": false,
		"TOO_MANY_PICTURES":    false,
	}
	for _, err := range badReport.Errors {
		if _, ok := wantErrs[err.Rule]; ok {
			wantErrs[err.Rule] = true
		}
	}
	for rule, found := range wantErrs {
		if !found {
			t.Errorf("expected Shopee error rule %q; got errors=%+v", rule, badReport.Errors)
		}
	}

	// 2. Clean Shopee payload with HTTP picture URL & missing tax_info passes with warnings
	cleanPayload := map[string]any{
		"category_id":    int64(101161),
		"item_name":      "Vaso Gamer 3D Decorativo",
		"original_price": 30.90,
		"weight":         0.2,
		"seller_stock":   []map[string]any{{"stock": 10}},
		"logistic_info":  []map[string]any{{"logistic_id": int64(91003), "enabled": true}},
		"image":          map[string]any{"image_id_list": []any{"https://cdn.example.com/foto.jpg"}},
	}
	cleanReport := ValidatePayload(cleanPayload, "Descrição completa do produto em PLA com mais de vinte caracteres.", Context{
		Marketplace: domain.MarketplaceShopee,
		ModelType:   "shopee_v2",
	})
	if !cleanReport.Passed {
		t.Fatalf("expected clean Shopee payload to pass, got errors=%+v", cleanReport.Errors)
	}
	wantWarns := map[string]bool{
		"SHOPEE_URL_AUTO_UPLOAD": false,
		"MISSING_DIMENSIONS":     false,
		"MISSING_TAX_INFO":       false,
	}
	for _, w := range cleanReport.Warnings {
		if _, ok := wantWarns[w.Rule]; ok {
			wantWarns[w.Rule] = true
		}
	}
	for rule, found := range wantWarns {
		if !found {
			t.Errorf("expected Shopee warning rule %q; got warnings=%+v", rule, cleanReport.Warnings)
		}
	}
}
