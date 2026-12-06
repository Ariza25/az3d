package shopee

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"az3d-backend/internal/marketplacehub/domain"
)

var (
	// Matches https://shopee.com.br/Some-Product-Name-i.123456789.9876543210
	shopeeSlugRe = regexp.MustCompile(`(?i)-i\.(\d+)\.(\d+)`)
	// Matches https://shopee.com.br/product/123456789/9876543210
	shopeeProductPathRe = regexp.MustCompile(`(?i)/product/(\d+)/(\d+)`)
	// Matches https://seller.shopee.com.br/portal/product/9876543210
	shopeeSellerPathRe = regexp.MustCompile(`(?i)/portal/product/(\d+)`)
	// Matches a raw numeric item_id
	shopeeNumericIDRe = regexp.MustCompile(`^\d{5,}$`)
)

// ParsedReference contains IDs extracted from a Shopee URL or raw item ID.
type ParsedReference struct {
	Raw    string `json:"raw"`
	ShopID int64  `json:"shop_id,omitempty"`
	ItemID int64  `json:"item_id"`
}

// ParseReference extracts item_id (and shop_id when available) from Shopee public URLs,
// Seller Center URLs, or numeric item IDs.
func ParseReference(raw string) (ParsedReference, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedReference{}, domain.NewBadRequest("EMPTY_REFERENCE", "Informe uma URL ou item_id numérico da Shopee.", nil)
	}

	out := ParsedReference{Raw: trimmed}

	if u, err := url.Parse(trimmed); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		full := u.Path
		if m := shopeeSlugRe.FindStringSubmatch(full); len(m) == 3 {
			out.ShopID, _ = strconv.ParseInt(m[1], 10, 64)
			out.ItemID, _ = strconv.ParseInt(m[2], 10, 64)
		} else if m := shopeeProductPathRe.FindStringSubmatch(full); len(m) == 3 {
			out.ShopID, _ = strconv.ParseInt(m[1], 10, 64)
			out.ItemID, _ = strconv.ParseInt(m[2], 10, 64)
		} else if m := shopeeSellerPathRe.FindStringSubmatch(full); len(m) == 2 {
			out.ItemID, _ = strconv.ParseInt(m[1], 10, 64)
		} else if qItem := strings.TrimSpace(u.Query().Get("item_id")); qItem != "" {
			out.ItemID, _ = strconv.ParseInt(qItem, 10, 64)
		}
	} else if shopeeNumericIDRe.MatchString(trimmed) {
		out.ItemID, _ = strconv.ParseInt(trimmed, 10, 64)
	}

	if out.ItemID <= 0 {
		return ParsedReference{}, domain.NewBadRequest(
			"INVALID_SHOPEE_REFERENCE",
			"Não foi possível extrair o item_id da Shopee. Use um link de produto (ex: https://shopee.com.br/...-i.SHOP.ITEM), link do Seller Center ou o ID numérico do produto.",
			map[string]any{"reference": trimmed},
		)
	}
	return out, nil
}
