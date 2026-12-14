package shopee

import (
	"encoding/json"
	"strconv"
	"strings"

	"az3d-backend/internal/marketplacehub/domain"
)

// SanitizeListing converts a raw Shopee get_item_base_info item (or an add_item JSON)
// into a clean reusable POST /api/v2/product/add_item template.
func SanitizeListing(raw map[string]any) (sanitized map[string]any, meta map[string]any) {
	// Unwrap response.item_list[0] if caller pasted the entire get_item_base_info envelope.
	if respObj, ok := raw["response"].(map[string]any); ok {
		if list, ok := respObj["item_list"].([]any); ok && len(list) > 0 {
			if first, ok := list[0].(map[string]any); ok {
				raw = first
			}
		}
	}

	sanitized = make(map[string]any)
	meta = make(map[string]any)

	if name := strings.TrimSpace(asString(raw["item_name"])); name != "" {
		sanitized["item_name"] = name
	}
	if desc := extractRawShopeeDescription(raw); desc != "" {
		sanitized["description"] = desc
		sanitized["description_type"] = "normal"
	}
	if catID, ok := asInt64(raw["category_id"]); ok && catID > 0 {
		sanitized["category_id"] = catID
	}

	// Price: direct original_price OR price_info[0].original_price.
	if price, ok := asFloat(raw["original_price"]); ok && price > 0 {
		sanitized["original_price"] = price
	} else if priceInfo, ok := raw["price_info"].([]any); ok && len(priceInfo) > 0 {
		if first, ok := priceInfo[0].(map[string]any); ok {
			if p, ok := asFloat(first["original_price"]); ok && p > 0 {
				sanitized["original_price"] = p
			}
		}
	}

	// Stock: direct seller_stock OR stock_info_v2.seller_stock OR normal_stock.
	stock := 1
	if ss, ok := raw["seller_stock"].([]any); ok && len(ss) > 0 {
		if first, ok := ss[0].(map[string]any); ok {
			if n, ok := asInt(first["stock"]); ok && n > 0 {
				stock = n
			}
		}
	} else if siv2, ok := raw["stock_info_v2"].(map[string]any); ok {
		if ss, ok := siv2["seller_stock"].([]any); ok && len(ss) > 0 {
			if first, ok := ss[0].(map[string]any); ok {
				if n, ok := asInt(first["stock"]); ok && n > 0 {
					stock = n
				}
			}
		} else if sumInfo, ok := siv2["summary_info"].(map[string]any); ok {
			if n, ok := asInt(sumInfo["total_available_stock"]); ok && n > 0 {
				stock = n
			}
		}
	} else if n, ok := asInt(raw["normal_stock"]); ok && n > 0 {
		stock = n
	}
	sanitized["seller_stock"] = []map[string]any{{"stock": stock}}

	// Weight (kg) & Dimension (cm).
	if w, ok := asFloat(raw["weight"]); ok && w > 0 {
		sanitized["weight"] = w
	} else if wStr := strings.TrimSpace(asString(raw["weight"])); wStr != "" {
		if wParsed, err := strconv.ParseFloat(wStr, 64); err == nil && wParsed > 0 {
			sanitized["weight"] = wParsed
		}
	}
	if dim, ok := raw["dimension"].(map[string]any); ok && len(dim) > 0 {
		sanitized["dimension"] = deepCopyMap(dim)
	}

	// Logistics channels (preserve enabled channels).
	if logs, ok := raw["logistic_info"].([]any); ok && len(logs) > 0 {
		cleanLogs := make([]map[string]any, 0, len(logs))
		for _, entry := range logs {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			logID, ok := asInt64(m["logistic_id"])
			if !ok || logID <= 0 {
				continue
			}
			clean := map[string]any{
				"logistic_id": logID,
				"enabled":     boolOrDefault(m["enabled"], true),
			}
			if fee, ok := asFloat(m["shipping_fee"]); ok && fee > 0 {
				clean["shipping_fee"] = fee
			}
			if isFree, ok := m["is_free"].(bool); ok {
				clean["is_free"] = isFree
			}
			cleanLogs = append(cleanLogs, clean)
		}
		if len(cleanLogs) > 0 {
			sanitized["logistic_info"] = cleanLogs
		}
	}

	// Brand.
	if brand, ok := raw["brand"].(map[string]any); ok && len(brand) > 0 {
		cleanBrand := map[string]any{}
		if bid, ok := asInt64(brand["brand_id"]); ok {
			cleanBrand["brand_id"] = bid
		}
		if bname := strings.TrimSpace(asString(brand["original_brand_name"])); bname != "" {
			cleanBrand["original_brand_name"] = bname
		}
		if len(cleanBrand) > 0 {
			sanitized["brand"] = cleanBrand
		}
	}

	// Attributes list.
	if attrs, ok := raw["attribute_list"].([]any); ok && len(attrs) > 0 {
		cleanAttrs := make([]map[string]any, 0, len(attrs))
		for _, entry := range attrs {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			attrID, ok := asInt64(m["attribute_id"])
			if !ok || attrID <= 0 {
				continue
			}
			valList, _ := m["attribute_value_list"].([]any)
			cleanVals := make([]map[string]any, 0, len(valList))
			for _, ve := range valList {
				vm, ok := ve.(map[string]any)
				if !ok {
					continue
				}
				cv := map[string]any{}
				if vid, ok := asInt64(vm["value_id"]); ok {
					cv["value_id"] = vid
				}
				if vname := strings.TrimSpace(asString(vm["original_value_name"])); vname != "" {
					cv["original_value_name"] = vname
				}
				if vunit := strings.TrimSpace(asString(vm["value_unit"])); vunit != "" {
					cv["value_unit"] = vunit
				}
				if len(cv) > 0 {
					cleanVals = append(cleanVals, cv)
				}
			}
			if len(cleanVals) > 0 {
				cleanAttrs = append(cleanAttrs, map[string]any{
					"attribute_id":         attrID,
					"attribute_value_list": cleanVals,
				})
			}
		}
		if len(cleanAttrs) > 0 {
			sanitized["attribute_list"] = cleanAttrs
		}
	}

	// Condition & status.
	cond := strings.ToUpper(strings.TrimSpace(asString(raw["condition"])))
	if cond != "NEW" && cond != "USED" {
		cond = "NEW"
	}
	sanitized["condition"] = cond
	sanitized["item_status"] = "NORMAL"

	// Pre-order settings (preserve days_to_ship and is_pre_order).
	if po, ok := raw["pre_order"].(map[string]any); ok && len(po) > 0 {
		cleanPO := map[string]any{
			"is_pre_order": boolOrDefault(po["is_pre_order"], false),
		}
		if dts, ok := asInt(po["days_to_ship"]); ok && dts >= 2 {
			cleanPO["days_to_ship"] = dts
		}
		sanitized["pre_order"] = cleanPO
	}

	// Brazilian fiscal / tax_info (preserve non-empty fields such as ncm, csosn, cfop, origin, etc.).
	if taxRaw, ok := raw["tax_info"].(map[string]any); ok && len(taxRaw) > 0 {
		cleanTax := map[string]any{}
		for k, v := range taxRaw {
			switch tv := v.(type) {
			case string:
				if trimmed := strings.TrimSpace(tv); trimmed != "" {
					cleanTax[k] = trimmed
				}
			case float64, int, int64, bool:
				cleanTax[k] = tv
			}
		}
		if len(cleanTax) > 0 {
			// Shopee BR add_item rejects tax_info with NCM when cest is omitted (tax.br.cest.mandatory);
			// "00" is the standard Shopee BR sentinel when CEST does not apply.
			if strings.TrimSpace(asString(cleanTax["ncm"])) != "" && strings.TrimSpace(asString(cleanTax["cest"])) == "" {
				cleanTax["cest"] = "00"
			}
			sanitized["tax_info"] = cleanTax
		}
	}

	if gtin := strings.TrimSpace(asString(raw["gtin_code"])); gtin != "" {
		sanitized["gtin_code"] = gtin
		meta["template_gtin"] = gtin
	}

	// Images (keep image_id_list and image_ratio only; strip read-only image_url_list).
	var imageIDs []string
	var imageRatio string
	if imgObj, ok := raw["image"].(map[string]any); ok {
		if ids, ok := imgObj["image_id_list"].([]any); ok {
			for _, id := range ids {
				if s := strings.TrimSpace(asString(id)); s != "" {
					imageIDs = append(imageIDs, s)
				}
			}
		}
		imageRatio = strings.TrimSpace(asString(imgObj["image_ratio"]))
	}
	if len(imageIDs) > 0 {
		imgMap := map[string]any{"image_id_list": imageIDs}
		if imageRatio != "" {
			imgMap["image_ratio"] = imageRatio
		}
		sanitized["image"] = imgMap
		meta["template_picture_keys"] = imageIDs
	}

	if itemID, ok := asInt64(raw["item_id"]); ok && itemID > 0 {
		meta["source_item_id"] = strconv.FormatInt(itemID, 10)
	}
	return sanitized, meta
}

// MergeTemplateWithRequest builds a fresh Shopee POST /api/v2/product/add_item payload from a template + overrides.
func MergeTemplateWithRequest(tpl domain.ListingTemplate, req domain.PublishProductRequest) (map[string]any, string) {
	payload := deepCopyMap(tpl.SanitizedPayload)

	itemName := firstNonEmpty(req.Title, req.FamilyName)
	if itemName != "" {
		payload["item_name"] = itemName
	}

	if strings.TrimSpace(req.CategoryID) != "" {
		if catID, err := strconv.ParseInt(strings.TrimSpace(req.CategoryID), 10, 64); err == nil && catID > 0 {
			payload["category_id"] = catID
		}
	}
	if req.Price != nil {
		payload["original_price"] = *req.Price
	} else if curPrice, ok := asFloat(payload["original_price"]); !ok || curPrice <= 0 {
		for _, v := range req.Variations {
			if v.Price != nil && *v.Price > 0 {
				payload["original_price"] = *v.Price
				break
			}
		}
	}
	if req.AvailableQuantity != nil {
		payload["seller_stock"] = []map[string]any{{"stock": *req.AvailableQuantity}}
	} else if len(req.Variations) > 0 {
		totalVarStock := 0
		for _, v := range req.Variations {
			if v.Stock != nil && *v.Stock > 0 {
				totalVarStock += *v.Stock
			}
		}
		if totalVarStock > 0 {
			payload["seller_stock"] = []map[string]any{{"stock": totalVarStock}}
		}
	}
	if strings.TrimSpace(req.ItemStatus) != "" {
		st := strings.ToUpper(strings.TrimSpace(req.ItemStatus))
		if st == "UNLIST" || st == "NORMAL" {
			payload["item_status"] = st
		}
	}
	if strings.TrimSpace(req.SKU) != "" {
		payload["item_sku"] = strings.TrimSpace(req.SKU)
	}
	if strings.TrimSpace(req.GTIN) != "" {
		payload["gtin_code"] = strings.TrimSpace(req.GTIN)
	}
	if strings.TrimSpace(req.Condition) != "" {
		c := strings.ToUpper(strings.TrimSpace(req.Condition))
		if c == "USED" {
			payload["condition"] = "USED"
		} else {
			payload["condition"] = "NEW"
		}
	}

	description := tpl.Description
	if strings.TrimSpace(req.Description) != "" {
		description = strings.TrimSpace(req.Description)
	}
	if description != "" {
		payload["description"] = description
		if _, hasDescType := payload["description_type"]; !hasDescType {
			payload["description_type"] = "normal"
		}
	}

	// Replace image_id_list when new pictures are provided (preserving image_ratio if present).
	if len(req.Pictures) > 0 {
		ids := make([]string, 0, len(req.Pictures))
		for _, pic := range req.Pictures {
			if id := strings.TrimSpace(pic.ID); id != "" {
				ids = append(ids, id)
			} else if src := strings.TrimSpace(pic.Source); src != "" {
				ids = append(ids, src)
			}
		}
		imgMap := map[string]any{"image_id_list": ids}
		if existingImg, ok := payload["image"].(map[string]any); ok {
			if ratio := strings.TrimSpace(asString(existingImg["image_ratio"])); ratio != "" {
				imgMap["image_ratio"] = ratio
			}
		}
		payload["image"] = imgMap
	}

	// Merge numeric Shopee attributes by attribute_id.
	if len(req.Attributes) > 0 {
		existing := toMapSlice(payload["attribute_list"])
		for _, a := range req.Attributes {
			attrID, err := strconv.ParseInt(strings.TrimSpace(a.ID), 10, 64)
			if err != nil || attrID <= 0 {
				continue
			}
			valEntry := map[string]any{}
			trimmedVID := strings.TrimSpace(a.ValueID)
			vname := strings.TrimSpace(a.ValueName)
			if trimmedVID != "" {
				if vid, err := strconv.ParseInt(trimmedVID, 10, 64); err == nil && vid >= 0 {
					valEntry["value_id"] = vid
				}
			} else if vname != "" {
				valEntry["value_id"] = int64(0)
			}
			if vname != "" {
				valEntry["original_value_name"] = vname
			}
			if len(valEntry) == 0 {
				continue
			}
			replaced := false
			for i, ex := range existing {
				if exID, ok := asInt64(ex["attribute_id"]); ok && exID == attrID {
					// Preserve value_unit from existing attribute value when updating free-text/numeric values.
					if exVals := toMapSlice(ex["attribute_value_list"]); len(exVals) > 0 {
						if unit := strings.TrimSpace(asString(exVals[0]["value_unit"])); unit != "" {
							valEntry["value_unit"] = unit
						}
					}
					existing[i] = map[string]any{
						"attribute_id":         attrID,
						"attribute_value_list": []map[string]any{valEntry},
					}
					replaced = true
					break
				}
			}
			if !replaced {
				existing = append(existing, map[string]any{
					"attribute_id":         attrID,
					"attribute_value_list": []map[string]any{valEntry},
				})
			}
		}
		payload["attribute_list"] = existing
	}

	// Merge extra Shopee fields (weight, dimension, logistic_info, brand, item_status, pre_order, tax_info, etc.).
	// Passing nil for a key explicitly removes it from the payload.
	for k, v := range req.ExtraFields {
		if v == nil {
			delete(payload, k)
			continue
		}
		payload[k] = v
	}

	// Ensure Shopee BR tax_info always includes cest ("00" fallback) when NCM is present.
	if taxMap, ok := payload["tax_info"].(map[string]any); ok && len(taxMap) > 0 {
		if strings.TrimSpace(asString(taxMap["ncm"])) != "" && strings.TrimSpace(asString(taxMap["cest"])) == "" {
			taxMap["cest"] = "00"
		}
	}

	return payload, description
}

func extractRawShopeeDescription(raw map[string]any) string {
	if desc := strings.TrimSpace(asString(raw["description"])); desc != "" {
		return desc
	}
	if dInfo, ok := raw["description_info"].(map[string]any); ok {
		if ext, ok := dInfo["extended_description"].(map[string]any); ok {
			if fields, ok := ext["field_list"].([]any); ok {
				var parts []string
				for _, f := range fields {
					if fm, ok := f.(map[string]any); ok {
						if txt := strings.TrimSpace(asString(fm["text"])); txt != "" {
							parts = append(parts, txt)
						}
					}
				}
				return strings.Join(parts, "\n")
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

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	case json.Number:
		parsed, err := n.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func boolOrDefault(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}
