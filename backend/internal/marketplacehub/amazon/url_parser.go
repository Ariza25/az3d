package amazon

import (
	"net/url"
	"regexp"
	"strings"

	"az3d-backend/internal/marketplacehub/domain"
)

var (
	// Matches Amazon product URLs: /dp/B09V3KXJPB or /gp/product/B09V3KXJPB
	amazonASINURLRe = regexp.MustCompile(`(?i)/(?:dp|gp/product)/([A-Z0-9]{10})(?:[/?#]|$)`)
	// Matches a standalone ASIN (10 uppercase alphanumeric starting with B0 or 10 digits ISBN-10)
	amazonStandaloneASINRe = regexp.MustCompile(`(?i)^B0[A-Z0-9]{8}$`)
)

// ParsedReference contains a Seller SKU or Catalog ASIN extracted from a URL or direct reference.
type ParsedReference struct {
	Raw  string `json:"raw"`
	SKU  string `json:"sku,omitempty"`
	ASIN string `json:"asin,omitempty"`
}

// ParseReference extracts an ASIN (from Amazon URLs or B0... codes) or a Seller SKU
// (from "sku:MY-SKU", query params, or plain SKU strings).
func ParseReference(raw string) (ParsedReference, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedReference{}, domain.NewBadRequest("EMPTY_REFERENCE", "Informe um SKU do Seller Central, um ASIN (ex: B09V3KXJPB) ou uma URL de produto da Amazon.", nil)
	}

	out := ParsedReference{Raw: trimmed}

	// Explicit prefix: sku:MEU-SKU-01 or asin:B09V3KXJPB
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "sku:") {
		out.SKU = strings.TrimSpace(trimmed[4:])
	} else if strings.HasPrefix(lower, "asin:") {
		out.ASIN = strings.ToUpper(strings.TrimSpace(trimmed[5:]))
	} else if u, err := url.Parse(trimmed); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if qSKU := strings.TrimSpace(u.Query().Get("sku")); qSKU != "" {
			out.SKU = qSKU
		}
		if m := amazonASINURLRe.FindStringSubmatch(u.Path); len(m) == 2 {
			out.ASIN = strings.ToUpper(m[1])
		}
	} else if amazonStandaloneASINRe.MatchString(trimmed) {
		out.ASIN = strings.ToUpper(trimmed)
	} else {
		// Treat any other non-URL identifier as a Seller SKU.
		out.SKU = trimmed
	}

	if out.SKU == "" && out.ASIN == "" {
		return ParsedReference{}, domain.NewBadRequest(
			"INVALID_AMAZON_REFERENCE",
			"Não foi possível extrair SKU ou ASIN da referência informada. Use o SKU da sua loja, um ASIN (B0...) ou um link /dp/ASIN da Amazon.",
			map[string]any{"reference": trimmed},
		)
	}
	return out, nil
}
