package mercadolivre

import (
	"net/url"
	"regexp"
	"strings"

	"az3d-backend/internal/marketplacehub/domain"
)

var (
	// Matches User Product IDs such as MLBU4923385535, MLAU123456789, MLMU...
	userProductIDRe = regexp.MustCompile(`(?i)\b(ML[A-Z]U|MCO?U|MPEU)-?(\d{6,})\b`)
	// Matches Item IDs such as MLB7513260754 or MLB-7513260754 (not followed by U).
	itemIDRe = regexp.MustCompile(`(?i)\b(ML[A-Z]|MCO|MPE)-?(\d{6,})\b`)
)

// ParsedReference contains IDs extracted from a Mercado Livre URL or raw identifier.
type ParsedReference struct {
	Raw              string `json:"raw"`
	ItemID           string `json:"item_id,omitempty"`
	UserProductID    string `json:"user_product_id,omitempty"`
	HintUserProducts bool   `json:"hint_user_products"`
}

// ParseReference extracts item_id and/or user_product_id from seller panel URLs,
// public listing URLs, or direct IDs (e.g., MLB7513260754, MLBU4923385535).
func ParseReference(raw string) (ParsedReference, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedReference{}, domain.NewBadRequest("EMPTY_REFERENCE", "Informe uma URL ou ID de anúncio do Mercado Livre (ex: MLB7513260754 ou link do painel).", nil)
	}

	out := ParsedReference{Raw: trimmed}

	// If it's a URL, inspect query parameters first (e.g. ?item_id=MLB7513260754).
	if u, err := url.Parse(trimmed); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		q := u.Query()
		if qItem := normalizeMLID(q.Get("item_id")); qItem != "" {
			out.ItemID = qItem
		}
		if qUP := normalizeMLID(q.Get("user_product_id")); qUP != "" {
			out.UserProductID = qUP
			out.HintUserProducts = true
		}
		lowerPath := strings.ToLower(u.Path)
		if strings.Contains(lowerPath, "family_detail_form") || strings.Contains(lowerPath, "user-products") {
			out.HintUserProducts = true
		}
		if m := userProductIDRe.FindStringSubmatch(u.Path); len(m) == 3 {
			out.UserProductID = strings.ToUpper(m[1]) + m[2]
			out.HintUserProducts = true
		}
		if out.ItemID == "" {
			if m := itemIDRe.FindStringSubmatch(u.Path); len(m) == 3 {
				out.ItemID = strings.ToUpper(m[1]) + m[2]
			}
		}
	} else {
		if m := userProductIDRe.FindStringSubmatch(trimmed); len(m) == 3 {
			out.UserProductID = strings.ToUpper(m[1]) + m[2]
			out.HintUserProducts = true
		}
		if m := itemIDRe.FindStringSubmatch(trimmed); len(m) == 3 {
			out.ItemID = strings.ToUpper(m[1]) + m[2]
		}
	}

	if out.ItemID == "" && out.UserProductID == "" {
		return ParsedReference{}, domain.NewBadRequest(
			"INVALID_ML_REFERENCE",
			"Não foi possível extrair um item_id (ex: MLB7513260754) ou user_product_id (ex: MLBU4923385535) da referência informada.",
			map[string]any{"reference": trimmed},
		)
	}

	return out, nil
}

func normalizeMLID(v string) string {
	v = strings.TrimSpace(strings.ToUpper(v))
	v = strings.ReplaceAll(v, "-", "")
	return v
}
