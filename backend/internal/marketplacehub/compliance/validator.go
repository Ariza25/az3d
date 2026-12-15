package compliance

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"az3d-backend/internal/marketplacehub/domain"
)

var (
	urlPattern    = regexp.MustCompile(`(?i)\b(https?://|www\.|[a-z0-9-]+\.(com\.br|com|net|org|io|shop|store|me|ly))\b`)
	emailPattern  = regexp.MustCompile(`(?i)\b[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}\b`)
	phonePattern  = regexp.MustCompile(`(?i)(\+55\s?)?(\(?\d{2}\)?\s?)?(9?\d{4}[-.\s]?\d{4})\b`)
	htmlPattern   = regexp.MustCompile(`(?i)<\s*/?\s*(html|head|body|div|span|p|br|h[1-6]|ul|ol|li|table|tr|td|a|img|script|style|strong|b|i)\b[^>]*>`)
	socialPattern = regexp.MustCompile(`(?i)\b(whatsapp|whats\s?app|zapzap|instagram|insta\b|facebook|telegram|tiktok|mercado\s?shops)\b`)
	promoWords    = regexp.MustCompile(`(?i)\b(frete\s+gr[aá]tis|promo[cç][aã]o|imperd[ií]vel|mais\s+barato|queima\s+de\s+estoque|envio\s+imediato)\b`)
)

// Context provides optional template baselines so the validator can prevent accidental duplicate listings.
type Context struct {
	Marketplace                domain.MarketplaceID
	ModelType                  string // "user_products" | "legacy" | "shopee_v2" | "amazon_sp_api_2021_08_01"
	SKU                        string
	TemplatePictureKeys        []string
	TemplateGTIN               string
	AllowReuseTemplatePictures bool
	AllowReuseTemplateGTIN     bool
}

// ValidatePayload checks marketplace-specific guidelines before any upstream validate/publish call.
func ValidatePayload(payload map[string]any, description string, ctx Context) domain.ComplianceReport {
	switch ctx.Marketplace {
	case domain.MarketplaceShopee:
		return validateShopee(payload, description, ctx)
	case domain.MarketplaceAmazon:
		return validateAmazon(payload, description, ctx)
	default:
		return validateMercadoLivre(payload, description, ctx)
	}
}

func validateMercadoLivre(payload map[string]any, description string, ctx Context) domain.ComplianceReport {
	var errs []domain.ComplianceIssue
	var warns []domain.ComplianceIssue

	addErr := func(rule, field, msg string) {
		errs = append(errs, domain.ComplianceIssue{Severity: "error", Rule: rule, Field: field, Message: msg})
	}
	addWarn := func(rule, field, msg string) {
		warns = append(warns, domain.ComplianceIssue{Severity: "warning", Rule: rule, Field: field, Message: msg})
	}

	// 1. Category, Price, Quantity
	categoryID := asString(payload["category_id"])
	if categoryID == "" {
		addErr("REQUIRED_CATEGORY", "category_id", "category_id é obrigatório para publicar o anúncio.")
	}

	price, hasPrice := asFloat(payload["price"])
	if !hasPrice || price <= 0 {
		addErr("INVALID_PRICE", "price", "price deve ser maior que zero.")
	}

	qty, hasQty := asInt(payload["available_quantity"])
	if !hasQty || qty < 1 {
		addErr("INVALID_QUANTITY", "available_quantity", "available_quantity deve ser no mínimo 1.")
	}

	// 2. Title vs FamilyName (Mercado Livre User Products rules)
	title := strings.TrimSpace(asString(payload["title"]))
	familyName := strings.TrimSpace(asString(payload["family_name"]))

	if ctx.ModelType == "user_products" {
		if familyName == "" {
			addErr("UP_FAMILY_NAME_REQUIRED", "family_name", "Sua conta/anúncio usa o modelo User Products: informe family_name (sem enviar title livre).")
		}
		if title != "" {
			addErr("UP_TITLE_CONFLICT", "title", "No modelo User Products do Mercado Livre, não envie 'title' junto com 'family_name'; o ML compõe o título automaticamente.")
		}
	} else if title == "" && familyName == "" {
		addErr("REQUIRED_TITLE", "title", "Informe 'title' (modelo legado) ou 'family_name' (modelo User Products).")
	}

	if len([]rune(title)) > 60 {
		addErr("TITLE_TOO_LONG", "title", fmt.Sprintf("O título tem %d caracteres; o limite do Mercado Livre é 60 caracteres.", len([]rune(title))))
	}
	if len([]rune(familyName)) > 60 {
		addWarn("FAMILY_NAME_LENGTH", "family_name", fmt.Sprintf("family_name tem %d caracteres; recomenda-se até 60 caracteres para evitar truncamento.", len([]rune(familyName))))
	}

	checkTextPolicy("title", title, addErr, addWarn)
	checkTextPolicy("family_name", familyName, addErr, addWarn)
	checkTextPolicy("description", description, addErr, addWarn)

	// 4. Pictures presence & anti-duplication
	pictureKeys := ExtractPictureKeys(payload["pictures"])
	if len(pictureKeys) == 0 {
		addErr("PICTURES_REQUIRED", "pictures", "Envie ao menos 1 imagem própria para o novo produto.")
	} else if !ctx.AllowReuseTemplatePictures && len(ctx.TemplatePictureKeys) > 0 && sameStringSet(pictureKeys, ctx.TemplatePictureKeys) {
		addErr("DUPLICATE_TEMPLATE_PICTURES", "pictures", "As fotos são idênticas às do anúncio molde. Envie fotos novas do produto (ou marque allow_reuse_template_pictures=true se for intencional) para evitar bloqueio por anúncio duplicado.")
	}

	// 5. GTIN/EAN format & anti-duplication
	gtin := ExtractAttributeValue(payload["attributes"], "GTIN")
	checkGTIN(gtin, "attributes.GTIN", ctx, addErr, addWarn)

	return domain.ComplianceReport{
		Passed:   len(errs) == 0,
		Errors:   errs,
		Warnings: warns,
	}
}

func validateShopee(payload map[string]any, description string, ctx Context) domain.ComplianceReport {
	var errs []domain.ComplianceIssue
	var warns []domain.ComplianceIssue

	addErr := func(rule, field, msg string) {
		errs = append(errs, domain.ComplianceIssue{Severity: "error", Rule: rule, Field: field, Message: msg})
	}
	addWarn := func(rule, field, msg string) {
		warns = append(warns, domain.ComplianceIssue{Severity: "warning", Rule: rule, Field: field, Message: msg})
	}

	if catID, ok := asInt64(payload["category_id"]); !ok || catID <= 0 {
		addErr("REQUIRED_CATEGORY", "category_id", "category_id numérico da Shopee é obrigatório.")
	}

	itemName := strings.TrimSpace(asString(payload["item_name"]))
	if itemName == "" {
		addErr("REQUIRED_TITLE", "item_name", "Informe 'title' (item_name) para o produto na Shopee.")
	} else if len([]rune(itemName)) > 120 {
		addErr("TITLE_TOO_LONG", "item_name", fmt.Sprintf("item_name tem %d caracteres; o limite da Shopee é 120 caracteres.", len([]rune(itemName))))
	}

	desc := strings.TrimSpace(description)
	if desc == "" {
		desc = strings.TrimSpace(asString(payload["description"]))
	}
	if len([]rune(desc)) < 20 {
		addErr("DESCRIPTION_TOO_SHORT", "description", "A descrição na Shopee deve ter no mínimo 20 caracteres.")
	} else if len([]rune(desc)) > 3000 {
		addErr("DESCRIPTION_TOO_LONG", "description", fmt.Sprintf("A descrição tem %d caracteres; o limite padrão da Shopee é 3000 caracteres.", len([]rune(desc))))
	}

	checkTextPolicy("item_name", itemName, addErr, addWarn)
	checkTextPolicy("description", desc, addErr, addWarn)

	if price, ok := asFloat(payload["original_price"]); !ok || price <= 0 {
		addErr("INVALID_PRICE", "original_price", "original_price (price) deve ser maior que zero.")
	}

	stock := extractShopeeStock(payload["seller_stock"])
	if stock < 1 {
		addErr("INVALID_QUANTITY", "seller_stock", "seller_stock (available_quantity) deve ser no mínimo 1.")
	}

	if weight, ok := asFloat(payload["weight"]); !ok || weight <= 0 {
		addErr("REQUIRED_WEIGHT", "weight", "weight (peso em kg, ex: 0.5) é obrigatório na Shopee. Informe no template ou via extra_fields.weight.")
	}

	if !hasNonEmptySlice(payload["logistic_info"]) {
		addErr("REQUIRED_LOGISTICS", "logistic_info", "logistic_info é obrigatório na Shopee (obtenha os IDs em Logística Shopee e informe no template ou extra_fields.logistic_info).")
	} else if !hasEnabledShopeeLogistic(payload["logistic_info"]) {
		addErr("NO_ENABLED_LOGISTICS", "logistic_info", "Ative ao menos 1 canal logístico com enabled=true na Shopee.")
	}

	if dim, ok := payload["dimension"].(map[string]any); !ok || len(dim) == 0 {
		addWarn("MISSING_DIMENSIONS", "dimension", "Dimensões da embalagem (package_length, package_width, package_height) não informadas — recomendadas para cálculo de frete na Shopee BR.")
	}
	if tax, ok := payload["tax_info"].(map[string]any); !ok || strings.TrimSpace(asString(tax["ncm"])) == "" {
		addWarn("MISSING_TAX_INFO", "tax_info.ncm", "Dados fiscais (tax_info.ncm) não informados; importe um molde da Shopee ou configure no template para conformidade BR.")
	}

	picKeys := extractShopeeImageIDs(payload["image"])
	if len(picKeys) == 0 {
		addErr("PICTURES_REQUIRED", "image.image_id_list", "Envie ao menos 1 image_id obtido via upload de imagens da Shopee.")
	} else {
		if len(picKeys) > 9 {
			addErr("TOO_MANY_PICTURES", "image.image_id_list", fmt.Sprintf("A Shopee permite no máximo 9 imagens na galeria (foram enviadas %d).", len(picKeys)))
		}
		for _, k := range picKeys {
			lk := strings.ToLower(strings.TrimSpace(k))
			if strings.HasPrefix(lk, "http://") || strings.HasPrefix(lk, "https://") {
				addWarn("SHOPEE_URL_AUTO_UPLOAD", "image.image_id_list", "URL externa detectada nas fotos: na publicação a imagem será enviada automaticamente ao Media Space da Shopee (ou use 'Subir arquivo' para gerar o image_id agora).")
				break
			}
		}
		if !ctx.AllowReuseTemplatePictures && len(ctx.TemplatePictureKeys) > 0 && sameStringSet(picKeys, ctx.TemplatePictureKeys) {
			addErr("DUPLICATE_TEMPLATE_PICTURES", "image.image_id_list", "As imagens são idênticas às do anúncio molde. Envie novas imagens (ou marque allow_reuse_template_pictures=true) para evitar punição por anúncio duplicado.")
		}
	}

	gtin := strings.TrimSpace(asString(payload["gtin_code"]))
	checkGTIN(gtin, "gtin_code", ctx, addErr, addWarn)

	return domain.ComplianceReport{
		Passed:   len(errs) == 0,
		Errors:   errs,
		Warnings: warns,
	}
}

func validateAmazon(payload map[string]any, description string, ctx Context) domain.ComplianceReport {
	var errs []domain.ComplianceIssue
	var warns []domain.ComplianceIssue

	addErr := func(rule, field, msg string) {
		errs = append(errs, domain.ComplianceIssue{Severity: "error", Rule: rule, Field: field, Message: msg})
	}
	addWarn := func(rule, field, msg string) {
		warns = append(warns, domain.ComplianceIssue{Severity: "warning", Rule: rule, Field: field, Message: msg})
	}

	if strings.TrimSpace(ctx.SKU) == "" {
		addErr("REQUIRED_SKU", "sku", "Na Amazon SP-API, o campo 'sku' é obrigatório (define o identificador PUT /listings/2021-08-01/items/{sellerId}/{sku}).")
	}

	if strings.TrimSpace(asString(payload["productType"])) == "" {
		addErr("REQUIRED_PRODUCT_TYPE", "productType", "productType (category_id, ex: HEADPHONES, COFFEE_MAKER) é obrigatório na Amazon SP-API.")
	}

	attrs, _ := payload["attributes"].(map[string]any)
	title := extractAmazonAttrValue(attrs, "item_name")
	if title == "" {
		addErr("REQUIRED_TITLE", "attributes.item_name", "Informe 'title' (attributes.item_name) para o produto na Amazon.")
	} else if len([]rune(title)) > 200 {
		addErr("TITLE_TOO_LONG", "attributes.item_name", fmt.Sprintf("item_name tem %d caracteres; o limite da Amazon é 200 caracteres.", len([]rune(title))))
	}

	desc := strings.TrimSpace(description)
	if desc == "" {
		desc = extractAmazonAttrValue(attrs, "product_description")
	}
	checkTextPolicy("attributes.item_name", title, addErr, addWarn)
	checkTextPolicy("attributes.product_description", desc, addErr, addWarn)

	isParent := strings.EqualFold(extractAmazonAttrValue(attrs, "parentage_level"), "parent") ||
		strings.EqualFold(strings.TrimSpace(asString(payload["requirements"])), "LISTING_PRODUCT_ONLY")

	if !isParent {
		price := extractAmazonPrice(attrs)
		if price <= 0 {
			addErr("INVALID_PRICE", "attributes.purchasable_offer", "price (attributes.purchasable_offer) deve ser maior que zero.")
		}

		qty := extractAmazonQuantity(attrs)
		if qty < 1 {
			addErr("INVALID_QUANTITY", "attributes.fulfillment_availability", "available_quantity (attributes.fulfillment_availability) deve ser no mínimo 1.")
		}
	}

	picKeys := extractAmazonImageURLs(attrs)
	if len(picKeys) == 0 {
		addErr("PICTURES_REQUIRED", "attributes.main_product_image_locator", "Envie ao menos 1 URL HTTPS pública em 'pictures' (main_product_image_locator) com fundo branco.")
	} else if !ctx.AllowReuseTemplatePictures && len(ctx.TemplatePictureKeys) > 0 && sameStringSet(picKeys, ctx.TemplatePictureKeys) {
		addErr("DUPLICATE_TEMPLATE_PICTURES", "attributes.main_product_image_locator", "As imagens são idênticas às do anúncio molde. Envie imagens próprias do novo produto (ou marque allow_reuse_template_pictures=true).")
	}

	if !isParent {
		gtin := extractAmazonAttrValue(attrs, "externally_assigned_product_identifier")
		if gtin != "" || !extractAmazonBoolAttr(attrs, "supplier_declared_has_product_identifier_exemption") {
			checkGTIN(gtin, "attributes.externally_assigned_product_identifier", ctx, addErr, addWarn)
		}
	}

	return domain.ComplianceReport{
		Passed:   len(errs) == 0,
		Errors:   errs,
		Warnings: warns,
	}
}

func extractAmazonBoolAttr(attrs map[string]any, key string) bool {
	if attrs == nil {
		return false
	}
	switch list := attrs[key].(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if b, okB := m["value"].(bool); okB && b {
					return true
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			if b, okB := m["value"].(bool); okB && b {
				return true
			}
		}
	}
	return false
}

func checkTextPolicy(field, text string, addErr, addWarn func(rule, field, msg string)) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if urlPattern.MatchString(text) {
		addErr("NO_EXTERNAL_LINKS", field, "Não inclua URLs ou links externos — marketplaces pausam anúncios com direcionamento externo.")
	}
	if emailPattern.MatchString(text) {
		addErr("NO_CONTACT_EMAIL", field, "Não inclua endereços de e-mail no título ou descrição.")
	}
	if phonePattern.MatchString(text) {
		addErr("NO_CONTACT_PHONE", field, "Não inclua números de telefone no título ou descrição.")
	}
	if socialPattern.MatchString(text) {
		addErr("NO_SOCIAL_CONTACT", field, "Evite menções a WhatsApp, Instagram, Telegram ou canais externos.")
	}
	if htmlPattern.MatchString(text) {
		addErr("NO_HTML_IN_DESCRIPTION", field, "Remova tags HTML; envie texto puro (plain_text).")
	}
	if promoWords.MatchString(text) {
		addWarn("PROMO_TEXT_DISCOURAGED", field, "Evite termos promocionais como 'frete grátis' ou 'promoção' no título/descrição para manter boa qualidade do anúncio.")
	}
}

func checkGTIN(gtin, field string, ctx Context, addErr, addWarn func(rule, field, msg string)) {
	if gtin != "" {
		if !IsValidGTIN(gtin) {
			addErr("INVALID_GTIN", field, fmt.Sprintf("O código GTIN/EAN '%s' é inválido (deve ter 8, 12, 13 ou 14 dígitos com dígito verificador GS1 válido).", gtin))
		}
		if !ctx.AllowReuseTemplateGTIN && ctx.TemplateGTIN != "" && strings.EqualFold(strings.TrimSpace(gtin), strings.TrimSpace(ctx.TemplateGTIN)) {
			addErr("DUPLICATE_TEMPLATE_GTIN", field, "O GTIN/EAN informado é idêntico ao do anúncio molde. Publicar outro anúncio com o mesmo GTIN pode causar bloqueio por duplicidade (ou marque allow_reuse_template_gtin=true se aplicável).")
		}
	} else {
		addWarn("MISSING_GTIN", field, "GTIN/EAN não informado. Diversas categorias exigem GTIN válido para catálogo e exposição.")
	}
}

// IsValidGTIN validates GTIN-8, GTIN-12 (UPC), GTIN-13 (EAN), and GTIN-14 checksums.
func IsValidGTIN(code string) bool {
	clean := strings.TrimSpace(code)
	n := len(clean)
	if n != 8 && n != 12 && n != 13 && n != 14 {
		return false
	}
	for _, r := range clean {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	sum := 0
	for i := n - 2; i >= 0; i-- {
		digit := int(clean[i] - '0')
		posFromRight := (n - 2) - i
		if posFromRight%2 == 0 {
			sum += digit * 3
		} else {
			sum += digit
		}
	}
	checkDigit := (10 - (sum % 10)) % 10
	return checkDigit == int(clean[n-1]-'0')
}

// ExtractPictureKeys extracts normalized IDs/URLs from a Mercado Livre payload's pictures slice.
func ExtractPictureKeys(raw any) []string {
	if raw == nil {
		return nil
	}
	var out []string
	switch list := raw.(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if id := strings.TrimSpace(asString(m["id"])); id != "" {
					out = append(out, id)
				} else if src := strings.TrimSpace(asString(m["source"])); src != "" {
					out = append(out, src)
				} else if sec := strings.TrimSpace(asString(m["secure_url"])); sec != "" {
					out = append(out, sec)
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			if id := strings.TrimSpace(asString(m["id"])); id != "" {
				out = append(out, id)
			} else if src := strings.TrimSpace(asString(m["source"])); src != "" {
				out = append(out, src)
			}
		}
	}
	return out
}

// ExtractAttributeValue looks up a Mercado Livre attribute's value_name by attribute ID.
func ExtractAttributeValue(raw any, attrID string) string {
	if raw == nil {
		return ""
	}
	lookup := func(m map[string]any) (string, bool) {
		if strings.EqualFold(asString(m["id"]), attrID) {
			if v := strings.TrimSpace(asString(m["value_name"])); v != "" {
				return v, true
			}
			if v := strings.TrimSpace(asString(m["value_id"])); v != "" {
				return v, true
			}
		}
		return "", false
	}

	switch list := raw.(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if v, ok := lookup(m); ok {
					return v
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			if v, ok := lookup(m); ok {
				return v
			}
		}
	}
	return ""
}

func extractShopeeStock(raw any) int {
	switch list := raw.(type) {
	case []map[string]any:
		if len(list) > 0 {
			if n, ok := asInt(list[0]["stock"]); ok {
				return n
			}
		}
	case []any:
		if len(list) > 0 {
			if m, ok := list[0].(map[string]any); ok {
				if n, ok := asInt(m["stock"]); ok {
					return n
				}
			}
		}
	}
	return 0
}

func extractShopeeImageIDs(raw any) []string {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	var out []string
	switch list := m["image_id_list"].(type) {
	case []string:
		for _, s := range list {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
	case []any:
		for _, item := range list {
			if t := strings.TrimSpace(asString(item)); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func extractAmazonAttrValue(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	switch list := attrs[key].(type) {
	case []map[string]any:
		if len(list) > 0 {
			return strings.TrimSpace(asString(list[0]["value"]))
		}
	case []any:
		if len(list) > 0 {
			if m, ok := list[0].(map[string]any); ok {
				return strings.TrimSpace(asString(m["value"]))
			}
		}
	}
	return ""
}

func extractAmazonPrice(attrs map[string]any) float64 {
	if attrs == nil {
		return 0
	}
	extractFromOffer := func(offer map[string]any) float64 {
		var ourPrices []any
		switch op := offer["our_price"].(type) {
		case []map[string]any:
			for _, m := range op {
				ourPrices = append(ourPrices, m)
			}
		case []any:
			ourPrices = op
		}
		for _, p := range ourPrices {
			pm, _ := p.(map[string]any)
			var schedules []any
			switch sc := pm["schedule"].(type) {
			case []map[string]any:
				for _, m := range sc {
					schedules = append(schedules, m)
				}
			case []any:
				schedules = sc
			}
			for _, s := range schedules {
				sm, _ := s.(map[string]any)
				if v, ok := asFloat(sm["value_with_tax"]); ok && v > 0 {
					return v
				}
			}
		}
		return 0
	}

	switch offers := attrs["purchasable_offer"].(type) {
	case []map[string]any:
		for _, o := range offers {
			if v := extractFromOffer(o); v > 0 {
				return v
			}
		}
	case []any:
		for _, item := range offers {
			if o, ok := item.(map[string]any); ok {
				if v := extractFromOffer(o); v > 0 {
					return v
				}
			}
		}
	}
	return 0
}

func extractAmazonQuantity(attrs map[string]any) int {
	if attrs == nil {
		return 0
	}
	switch list := attrs["fulfillment_availability"].(type) {
	case []map[string]any:
		if len(list) > 0 {
			if n, ok := asInt(list[0]["quantity"]); ok {
				return n
			}
		}
	case []any:
		if len(list) > 0 {
			if m, ok := list[0].(map[string]any); ok {
				if n, ok := asInt(m["quantity"]); ok {
					return n
				}
			}
		}
	}
	return 0
}

func extractAmazonImageURLs(attrs map[string]any) []string {
	if attrs == nil {
		return nil
	}
	keys := []string{"main_product_image_locator"}
	for i := 1; i <= 8; i++ {
		keys = append(keys, fmt.Sprintf("other_product_image_locator_%d", i))
	}
	var out []string
	for _, k := range keys {
		switch list := attrs[k].(type) {
		case []map[string]any:
			for _, m := range list {
				if loc := strings.TrimSpace(asString(m["media_location"])); loc != "" {
					out = append(out, loc)
				}
			}
		case []any:
			for _, item := range list {
				if m, ok := item.(map[string]any); ok {
					if loc := strings.TrimSpace(asString(m["media_location"])); loc != "" {
						out = append(out, loc)
					}
				}
			}
		}
	}
	return out
}

func hasEnabledShopeeLogistic(raw any) bool {
	switch list := raw.(type) {
	case []map[string]any:
		for _, m := range list {
			if en, ok := m["enabled"].(bool); ok && en {
				return true
			}
		}
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if en, ok := m["enabled"].(bool); ok && en {
					return true
				}
			}
		}
	}
	return false
}

func hasNonEmptySlice(raw any) bool {
	switch v := raw.(type) {
	case []any:
		return len(v) > 0
	case []map[string]any:
		return len(v) > 0
	default:
		return false
	}
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	set := make(map[string]int, len(a))
	for _, v := range a {
		set[strings.ToLower(strings.TrimSpace(v))]++
	}
	for _, v := range b {
		k := strings.ToLower(strings.TrimSpace(v))
		if set[k] == 0 {
			return false
		}
		set[k]--
	}
	return true
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}
