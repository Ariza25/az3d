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
