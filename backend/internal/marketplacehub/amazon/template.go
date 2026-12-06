package amazon

import (
	"encoding/json"
	"fmt"
	"strings"

	"az3d-backend/internal/marketplacehub/domain"
)

// SanitizeListing converts a raw Amazon SP-API GetListingsItem, GetCatalogItem, or PUT listings payload
// into a clean reusable PUT /listings/2021-08-01/items/{sellerId}/{sku} template.
func SanitizeListing(raw map[string]any, marketplaceID string) (sanitized map[string]any, meta map[string]any) {
	if marketplaceID == "" {
		marketplaceID = "A2Q3Y263D00KWC"
	}
	sanitized = make(map[string]any)
	meta = make(map[string]any)

	// 1. Resolve productType (direct, summaries[0].productType, or catalog productTypes[0].productType).
	productType := strings.TrimSpace(asString(raw["productType"]))
	if productType == "" {
		if sums, ok := raw["summaries"].([]any); ok && len(sums) > 0 {
			if s0, ok := sums[0].(map[string]any); ok {
				productType = strings.TrimSpace(asString(s0["productType"]))
				if asin := strings.TrimSpace(asString(s0["asin"])); asin != "" {
					meta["source_asin"] = asin
				}
			}
		}
	}
	if productType == "" {
		if pts, ok := raw["productTypes"].([]any); ok && len(pts) > 0 {
			if p0, ok := pts[0].(map[string]any); ok {
				productType = strings.TrimSpace(asString(p0["productType"]))
			}
		}
	}
	if productType != "" {
		sanitized["productType"] = productType
	}

	reqMode := strings.TrimSpace(asString(raw["requirements"]))
	if reqMode == "" {
		reqMode = "LISTING"
	}
	sanitized["requirements"] = reqMode

	// 2. Copy writable attributes map, stripping SKU-bound read-only attributes if any.
	attrs := map[string]any{}
	if rawAttrs, ok := raw["attributes"].(map[string]any); ok {
		attrs = deepCopyMap(rawAttrs)
	}
	delete(attrs, "merchant_suggested_asin")
	sanitized["attributes"] = attrs

	// 3. Extract baseline images and GTIN/EAN for anti-duplication compliance checks.
	if pics := ExtractImageLocations(attrs); len(pics) > 0 {
		meta["template_picture_keys"] = pics
	}
	if gtin := ExtractExternalID(attrs); gtin != "" {
		meta["template_gtin"] = gtin
	}
	if sku := strings.TrimSpace(asString(raw["sku"])); sku != "" {
		meta["source_sku"] = sku
	}
	if asin := strings.TrimSpace(asString(raw["asin"])); asin != "" {
		meta["source_asin"] = asin
	}

	return sanitized, meta
}

// MergeTemplateWithRequest builds a fresh Amazon SP-API PUT /listings/2021-08-01/items/{sellerId}/{sku} payload.
func MergeTemplateWithRequest(tpl domain.ListingTemplate, req domain.PublishProductRequest, marketplaceID string) (payload map[string]any, sku string, description string) {
	if marketplaceID == "" {
		marketplaceID = "A2Q3Y263D00KWC"
	}
	payload = deepCopyMap(tpl.SanitizedPayload)

	if strings.TrimSpace(req.CategoryID) != "" {
		payload["productType"] = strings.ToUpper(strings.TrimSpace(req.CategoryID))
	}
	if asString(payload["requirements"]) == "" {
		payload["requirements"] = "LISTING"
	}

	attrs, _ := payload["attributes"].(map[string]any)
	if attrs == nil {
		attrs = map[string]any{}
	}

	// Title -> item_name
	title := firstNonEmpty(req.Title, req.FamilyName)
	if title != "" {
		attrs["item_name"] = []map[string]any{{
			"value":          title,
			"language_tag":   "pt_BR",
			"marketplace_id": marketplaceID,
		}}
	}

	// Description -> product_description
	description = tpl.Description
	if strings.TrimSpace(req.Description) != "" {
		description = strings.TrimSpace(req.Description)
	}
	if description != "" {
		attrs["product_description"] = []map[string]any{{
			"value":          description,
			"language_tag":   "pt_BR",
			"marketplace_id": marketplaceID,
		}}
	}

	// Price -> purchasable_offer (BRL)
	if req.Price != nil {
		attrs["purchasable_offer"] = []map[string]any{{
			"currency": "BRL",
			"audience": "ALL",
			"our_price": []map[string]any{{
				"schedule": []map[string]any{{
					"value_with_tax": *req.Price,
				}},
			}},
			"marketplace_id": marketplaceID,
		}}
	}

	// Quantity -> fulfillment_availability (FBM DEFAULT)
	if req.AvailableQuantity != nil {
		attrs["fulfillment_availability"] = []map[string]any{{
			"fulfillment_channel_code": "DEFAULT",
			"quantity":                 *req.AvailableQuantity,
			"marketplace_id":           marketplaceID,
		}}
	}

	// Condition -> condition_type
	if strings.TrimSpace(req.Condition) != "" {
		c := strings.ToLower(strings.TrimSpace(req.Condition))
		val := "new_new"
		if strings.Contains(c, "used") {
			val = "used_good"
		}
		attrs["condition_type"] = []map[string]any{{
			"value":          val,
			"marketplace_id": marketplaceID,
		}}
	}

	// GTIN / EAN -> externally_assigned_product_identifier
	if strings.TrimSpace(req.GTIN) != "" {
		gtin := strings.TrimSpace(req.GTIN)
		idType := "ean"
		if len(gtin) == 12 {
			idType = "upc"
		} else if len(gtin) == 14 {
			idType = "gtin"
		}
		attrs["externally_assigned_product_identifier"] = []map[string]any{{
			"type":           idType,
			"value":          gtin,
			"marketplace_id": marketplaceID,
		}}
	}

	// Pictures -> main_product_image_locator + other_product_image_locator_1..8
	if len(req.Pictures) > 0 {
		// Clear old other_product_image_locator_* so template images don't leak into the new listing.
		delete(attrs, "main_product_image_locator")
		for i := 1; i <= 8; i++ {
			delete(attrs, fmt.Sprintf("other_product_image_locator_%d", i))
		}
		idx := 0
		for _, pic := range req.Pictures {
			loc := firstNonEmpty(pic.Source, pic.ID)
			if loc == "" {
				continue
			}
			entry := []map[string]any{{
				"media_location": loc,
				"marketplace_id": marketplaceID,
			}}
			if idx == 0 {
				attrs["main_product_image_locator"] = entry
			} else if idx <= 8 {
				attrs[fmt.Sprintf("other_product_image_locator_%d", idx)] = entry
			}
			idx++
		}
	}

	// Generic attribute overrides (e.g. brand, manufacturer, model_number, color, bullet_point).
	for _, a := range req.Attributes {
		key := strings.TrimSpace(a.ID)
		val := firstNonEmpty(a.ValueName, a.ValueID)
		if key == "" || val == "" {
			continue
		}
		entry := map[string]any{
			"value":          val,
			"marketplace_id": marketplaceID,
		}
		if key == "brand" || key == "bullet_point" || key == "color" || key == "item_name" || key == "product_description" {
			entry["language_tag"] = "pt_BR"
		}
		attrs[key] = []map[string]any{entry}
	}

	// Merge ExtraFields (if extra_fields.attributes is a map, merge keys into attrs; others merge top-level).
	for k, v := range req.ExtraFields {
		if k == "attributes" {
			if extraAttrs, ok := v.(map[string]any); ok {
				for ak, av := range extraAttrs {
					attrs[ak] = av
				}
				continue
			}
		}
		payload[k] = v
	}

	payload["attributes"] = attrs
	sku = strings.TrimSpace(req.SKU)
	return payload, sku, description
}

// ExtractImageLocations extracts all main/other product image media_location URLs from an Amazon attributes map.
func ExtractImageLocations(attrs map[string]any) []string {
	if attrs == nil {
		return nil
	}
	keys := []string{"main_product_image_locator"}
	for i := 1; i <= 8; i++ {
		keys = append(keys, fmt.Sprintf("other_product_image_locator_%d", i))
	}
	var out []string
	for _, k := range keys {
		list, ok := attrs[k].([]any)
		if !ok {
			if mlist, ok2 := attrs[k].([]map[string]any); ok2 {
				for _, m := range mlist {
					if loc := strings.TrimSpace(asString(m["media_location"])); loc != "" {
						out = append(out, loc)
					}
				}
			}
			continue
		}
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if loc := strings.TrimSpace(asString(m["media_location"])); loc != "" {
					out = append(out, loc)
				}
			}
		}
	}
	return out
}

// ExtractExternalID returns the EAN/UPC/GTIN from Amazon's externally_assigned_product_identifier attribute.
func ExtractExternalID(attrs map[string]any) string {
	if attrs == nil {
		return ""
	}
	switch list := attrs["externally_assigned_product_identifier"].(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if v := strings.TrimSpace(asString(m["value"])); v != "" {
					return v
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			if v := strings.TrimSpace(asString(m["value"])); v != "" {
				return v
			}
		}
	}
	return ""
}

func extractFirstAttrString(attrs map[string]any, key string) string {
	if attrs == nil {
		return ""
	}
	switch list := attrs[key].(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if v := strings.TrimSpace(asString(m["value"])); v != "" {
					return v
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			if v := strings.TrimSpace(asString(m["value"])); v != "" {
				return v
			}
		}
	}
	return ""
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
