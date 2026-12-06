package mercadolivre

import (
	"encoding/json"
	"strings"

	"az3d-backend/internal/marketplacehub/compliance"
	"az3d-backend/internal/marketplacehub/domain"
)

// readOnlyAttributes contains Mercado Livre system-managed attribute IDs that must not be echoed on POST /items.
var readOnlyAttributes = map[string]bool{
	"EXCLUSIVE_CHANNEL":          true,
	"INCOMPLETE_TECHNICAL_SPECS": true,
	"SYNDICATION":                true,
	"ITEM_STATUS":                true,
	"CATALOG_LISTING":            true,
	"IS_HIGHLIGHT_BRAND":         true,
	"OFFICIAL_STORE_ID":          true,
	"WITH_POSITIVE_IMPACT":       true,
}

// SanitizeOptions customizes how a raw Mercado Livre listing is converted into a clean template.
type SanitizeOptions struct {
	SiteID               string
	ForceUserProducts    *bool
	SellerIsUserProducts bool
	HintUserProducts     bool
	UserProductJSON      map[string]any
	RequiredAttributes   []map[string]any
}

// SanitizeListing strips all read-only Mercado Livre response fields and produces a clean,
// reusable payload ready to clone for new products (supporting both User Products & legacy models).
func SanitizeListing(rawItem map[string]any, opts SanitizeOptions) (sanitized map[string]any, modelType string, meta map[string]any) {
	sanitized = make(map[string]any)
	meta = make(map[string]any)

	// 1. Detect User Products (family_name / user_product_id) vs Legacy (title) model.
	familyName := firstNonEmpty(
		asString(rawItem["family_name"]),
		asString(mapGet(opts.UserProductJSON, "family_name")),
		asString(mapGet(opts.UserProductJSON, "name")),
	)
	userProductID := firstNonEmpty(
		asString(rawItem["user_product_id"]),
		asString(mapGet(opts.UserProductJSON, "id")),
	)
	familyID := rawItem["family_id"]
	if familyID == nil && opts.UserProductJSON != nil {
		familyID = opts.UserProductJSON["family_id"]
	}

	isUserProducts := opts.SellerIsUserProducts || opts.HintUserProducts || familyName != "" || userProductID != "" || familyID != nil
	if opts.ForceUserProducts != nil {
		isUserProducts = *opts.ForceUserProducts
	}

	if isUserProducts {
		modelType = "user_products"
		if familyName != "" {
			sanitized["family_name"] = familyName
		} else if t := asString(rawItem["title"]); t != "" {
			// Fallback: use original title as base family_name draft so user can edit it cleanly.
			sanitized["family_name"] = t
		}
	} else {
		modelType = "legacy"
		if t := asString(rawItem["title"]); t != "" {
			sanitized["title"] = t
		}
	}

	// 2. Copy writable scalar fields.
	copyStringIfSet := func(key, fallback string) {
		if v := strings.TrimSpace(asString(rawItem[key])); v != "" {
			sanitized[key] = v
		} else if fallback != "" {
			sanitized[key] = fallback
		}
	}

	defaultCurrency := "BRL"
	if opts.SiteID != "" && opts.SiteID != "MLB" {
		defaultCurrency = ""
	}

	copyStringIfSet("category_id", "")
	copyStringIfSet("currency_id", defaultCurrency)
	copyStringIfSet("buying_mode", "buy_it_now")
	copyStringIfSet("listing_type_id", "gold_special")
	copyStringIfSet("condition", "new")

	if price, ok := asFloat(rawItem["price"]); ok && price > 0 {
		sanitized["price"] = price
	}
	if qty, ok := asInt(rawItem["available_quantity"]); ok && qty > 0 {
		sanitized["available_quantity"] = qty
	} else {
		sanitized["available_quantity"] = 1
	}

	if channels, ok := rawItem["channels"].([]any); ok && len(channels) > 0 {
		cleanChannels := make([]string, 0, len(channels))
		for _, c := range channels {
			if s := strings.TrimSpace(asString(c)); s != "" {
				cleanChannels = append(cleanChannels, s)
			}
		}
		if len(cleanChannels) > 0 {
			sanitized["channels"] = cleanChannels
		}
	}

	// 3. Sanitize shipping (strip read-only fields like logistic_type, tags, store_pick_up).
	if ship, ok := rawItem["shipping"].(map[string]any); ok {
		cleanShip := make(map[string]any)
		if mode := strings.TrimSpace(asString(ship["mode"])); mode != "" {
			cleanShip["mode"] = mode
		}
		if v, ok := ship["local_pick_up"].(bool); ok {
			cleanShip["local_pick_up"] = v
		}
		if v, ok := ship["free_shipping"].(bool); ok {
			cleanShip["free_shipping"] = v
		}
		if dims := strings.TrimSpace(asString(ship["dimensions"])); dims != "" {
			cleanShip["dimensions"] = dims
		}
		if len(cleanShip) > 0 {
			sanitized["shipping"] = cleanShip
		}
	}

	// 4. Sanitize sale_terms (keep only id + value_id/value_name).
	if terms := cleanNameValueArray(rawItem["sale_terms"], nil); len(terms) > 0 {
		sanitized["sale_terms"] = terms
	}

	// 5. Sanitize attributes (prefer merged item + user_product attributes, drop system read-only ones).
	rawAttrs := rawItem["attributes"]
	if rawAttrs == nil && opts.UserProductJSON != nil {
		rawAttrs = opts.UserProductJSON["attributes"]
	}
	if attrs := cleanNameValueArray(rawAttrs, readOnlyAttributes); len(attrs) > 0 {
		sanitized["attributes"] = attrs
	}

	// 6. Sanitize pictures (keep references for template inspection & anti-duplication checks).
	rawPics := rawItem["pictures"]
	if rawPics == nil && opts.UserProductJSON != nil {
		rawPics = opts.UserProductJSON["pictures"]
	}
	var cleanPics []map[string]any
	if picList, ok := rawPics.([]any); ok {
		for _, entry := range picList {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if src := strings.TrimSpace(asString(m["secure_url"])); src != "" {
				cleanPics = append(cleanPics, map[string]any{"source": src})
			} else if src := strings.TrimSpace(asString(m["source"])); src != "" {
				cleanPics = append(cleanPics, map[string]any{"source": src})
			} else if id := strings.TrimSpace(asString(m["id"])); id != "" {
				cleanPics = append(cleanPics, map[string]any{"id": id})
			}
		}
	}
	if len(cleanPics) > 0 {
		sanitized["pictures"] = cleanPics
	}

	// 7. Capture metadata for anti-duplication & guidance.
	meta["template_picture_keys"] = compliance.ExtractPictureKeys(sanitized["pictures"])
	meta["template_gtin"] = compliance.ExtractAttributeValue(sanitized["attributes"], "GTIN")
	if familyID != nil {
		meta["source_family_id"] = familyID
	}
	if familyName != "" {
		meta["source_family_name"] = familyName
	}
	if userProductID != "" {
		meta["source_user_product_id"] = userProductID
	}
	if len(opts.RequiredAttributes) > 0 {
		meta["required_attributes"] = opts.RequiredAttributes
	}

	return sanitized, modelType, meta
}

// MergeTemplateWithRequest builds a fresh Mercado Livre POST /items payload from a saved template
// plus the new product's overrides, without mutating the stored template.
func MergeTemplateWithRequest(tpl domain.ListingTemplate, req domain.PublishProductRequest) (map[string]any, string) {
	payload := deepCopyMap(tpl.SanitizedPayload)

	// Handle User Products vs Legacy title/family_name safely.
	if tpl.ModelType == "user_products" {
		delete(payload, "title")
		if strings.TrimSpace(req.FamilyName) != "" {
			payload["family_name"] = strings.TrimSpace(req.FamilyName)
		}
		if req.FamilyID != nil {
			payload["family_id"] = req.FamilyID
		}
		if strings.TrimSpace(req.Title) != "" {
			// Preserve explicit title if caller intentionally passed it so compliance surfaces conflict clearly.
			payload["title"] = strings.TrimSpace(req.Title)
		}
	} else {
		if strings.TrimSpace(req.Title) != "" {
			payload["title"] = strings.TrimSpace(req.Title)
		}
		if strings.TrimSpace(req.FamilyName) != "" {
			payload["family_name"] = strings.TrimSpace(req.FamilyName)
		}
	}

	if strings.TrimSpace(req.CategoryID) != "" {
		payload["category_id"] = strings.TrimSpace(req.CategoryID)
	}
	if req.Price != nil {
		payload["price"] = *req.Price
	}
	if req.AvailableQuantity != nil {
		payload["available_quantity"] = *req.AvailableQuantity
	}
	if strings.TrimSpace(req.ListingTypeID) != "" {
		payload["listing_type_id"] = strings.TrimSpace(req.ListingTypeID)
	}
	if strings.TrimSpace(req.Condition) != "" {
		payload["condition"] = strings.TrimSpace(req.Condition)
	}

	// Merge attributes cleanly by ID.
	attrs := toMapSlice(payload["attributes"])
	if strings.TrimSpace(req.SKU) != "" {
		sku := strings.TrimSpace(req.SKU)
		payload["seller_custom_field"] = sku
		attrs = upsertAttribute(attrs, domain.AttributeInput{ID: "SELLER_SKU", ValueName: sku})
	}
	if strings.TrimSpace(req.GTIN) != "" {
		attrs = upsertAttribute(attrs, domain.AttributeInput{ID: "GTIN", ValueName: strings.TrimSpace(req.GTIN)})
	}
	for _, a := range req.Attributes {
		if strings.TrimSpace(a.ID) == "" {
			continue
		}
		attrs = upsertAttribute(attrs, a)
	}
	if len(attrs) > 0 {
		payload["attributes"] = attrs
	}

	// Merge sale_terms by ID.
	if len(req.SaleTerms) > 0 {
		terms := toMapSlice(payload["sale_terms"])
		for _, st := range req.SaleTerms {
			if strings.TrimSpace(st.ID) == "" {
				continue
			}
			terms = upsertSaleTerm(terms, st)
		}
		payload["sale_terms"] = terms
	}

	// Replace pictures when new product images are supplied.
	if len(req.Pictures) > 0 {
		pics := make([]map[string]any, 0, len(req.Pictures))
		for _, pic := range req.Pictures {
			if id := strings.TrimSpace(pic.ID); id != "" {
				pics = append(pics, map[string]any{"id": id})
			} else if src := strings.TrimSpace(pic.Source); src != "" {
				pics = append(pics, map[string]any{"source": src})
			}
		}
		payload["pictures"] = pics
	}

	// Merge shipping overrides.
	if len(req.Shipping) > 0 {
		ship, _ := payload["shipping"].(map[string]any)
		if ship == nil {
			ship = make(map[string]any)
		}
		for k, v := range req.Shipping {
			ship[k] = v
		}
		payload["shipping"] = ship
	}

	// Merge optional power-user extra fields (e.g., variations, catalog_product_id, video_id).
	for k, v := range req.ExtraFields {
		payload[k] = v
	}

	description := tpl.Description
	if strings.TrimSpace(req.Description) != "" {
		description = strings.TrimSpace(req.Description)
	}

	return payload, description
}

func cleanNameValueArray(raw any, skip map[string]bool) []map[string]any {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []map[string]any
	seen := make(map[string]bool)
	for _, entry := range list {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(asString(m["id"]))
		if id == "" || skip[id] || seen[id] {
			continue
		}
		valID := strings.TrimSpace(asString(m["value_id"]))
		valName := strings.TrimSpace(asString(m["value_name"]))
		if valID == "" && valName == "" {
			continue
		}
		clean := map[string]any{"id": id}
		if valID != "" {
			clean["value_id"] = valID
		}
		if valName != "" {
			clean["value_name"] = valName
		}
		out = append(out, clean)
		seen[id] = true
	}
	return out
}

func upsertAttribute(attrs []map[string]any, in domain.AttributeInput) []map[string]any {
	entry := map[string]any{"id": strings.TrimSpace(in.ID)}
	if strings.TrimSpace(in.ValueID) != "" {
		entry["value_id"] = strings.TrimSpace(in.ValueID)
	}
	if strings.TrimSpace(in.ValueName) != "" {
		entry["value_name"] = strings.TrimSpace(in.ValueName)
	}
	for i, existing := range attrs {
		if strings.EqualFold(asString(existing["id"]), in.ID) {
			attrs[i] = entry
			return attrs
		}
	}
	return append(attrs, entry)
}

func upsertSaleTerm(terms []map[string]any, in domain.SaleTermInput) []map[string]any {
	entry := map[string]any{"id": strings.TrimSpace(in.ID)}
	if strings.TrimSpace(in.ValueID) != "" {
		entry["value_id"] = strings.TrimSpace(in.ValueID)
	}
	if strings.TrimSpace(in.ValueName) != "" {
		entry["value_name"] = strings.TrimSpace(in.ValueName)
	}
	for i, existing := range terms {
		if strings.EqualFold(asString(existing["id"]), in.ID) {
			terms[i] = entry
			return terms
		}
	}
	return append(terms, entry)
}

func extractRequiredAttributes(catAttrs []map[string]any) []map[string]any {
	var required []map[string]any
	for _, attr := range catAttrs {
		tags, _ := attr["tags"].(map[string]any)
		isReq, _ := tags["required"].(bool)
		isCatalogReq, _ := tags["catalog_required"].(bool)
		if !isReq && !isCatalogReq {
			continue
		}
		required = append(required, map[string]any{
			"id":               asString(attr["id"]),
			"name":             asString(attr["name"]),
			"value_type":       asString(attr["value_type"]),
			"required":         isReq,
			"catalog_required": isCatalogReq,
		})
	}
	return required
}

func deepCopyMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	b, err := json.Marshal(src)
	if err != nil {
		return map[string]any{}
	}
	var dst map[string]any
	_ = json.Unmarshal(b, &dst)
	if dst == nil {
		return map[string]any{}
	}
	return dst
}

func toMapSlice(raw any) []map[string]any {
	switch v := raw.(type) {
	case []map[string]any:
		out := make([]map[string]any, len(v))
		copy(out, v)
		return out
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func mapGet(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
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
