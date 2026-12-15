package shopee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// ShopInfo represents GET /api/v2/shop/get_shop_info.
type ShopInfo struct {
	ShopName            string `json:"shop_name"`
	Region              string `json:"region"`
	Status              string `json:"status"`
	IsCB                bool   `json:"is_cb"`
	IsSIP               bool   `json:"is_sip"`
	ShopFulfillmentFlag string `json:"shop_fulfillment_flag"`
}

// ShopPerformance represents parsed operational indicators from GET /api/v2/account_health/get_shop_performance.
type ShopPerformance struct {
	Loaded              bool    `json:"-"`
	HasNonFulfillRate   bool    `json:"-"`
	HasCancellationRate bool    `json:"-"`
	OverallRating       int     `json:"overall_rating"` // 1=Poor, 2=Improvement Needed, 3=Good, 4=Excellent
	OverallRatingText   string  `json:"overall_rating_text"`
	LateShipmentRate    float64 `json:"late_shipment_rate"`   // 0..1 fraction (e.g. 0.05 = 5%)
	NonFulfillRate      float64 `json:"non_fulfillment_rate"` // 0..1 fraction
	CancellationRate    float64 `json:"cancellation_rate"`    // 0..1 fraction
	ReturnRefundRate    float64 `json:"return_refund_rate"`   // 0..1 fraction
	ChatResponseRate    float64 `json:"chat_response_rate"`   // 0..100 percentage
	ChatResponseMins    float64 `json:"chat_response_mins"`
	ShopRating          float64 `json:"shop_rating"` // 0..5.0
	PenaltyPoints       int     `json:"penalty_points"`
}

// ItemExtraInfo represents one item from GET /api/v2/product/get_item_extra_info.
type ItemExtraInfo struct {
	ItemID       int64   `json:"item_id"`
	Sale         int     `json:"sale"`
	Views        int     `json:"views"`
	Likes        int     `json:"likes"`
	RatingStar   float64 `json:"rating_star"`
	CommentCount int     `json:"comment_count"`
}

// OrderSummary represents an item from GET /api/v2/order/get_order_list.
type OrderSummary struct {
	OrderSN     string `json:"order_sn"`
	OrderStatus string `json:"order_status"`
}

// OrderDetail represents one order from GET /api/v2/order/get_order_detail.
type OrderDetail struct {
	OrderSN      string  `json:"order_sn"`
	OrderStatus  string  `json:"order_status"`
	Currency     string  `json:"currency"`
	CreateTime   int64   `json:"create_time"`
	TotalAmount  float64 `json:"total_amount"`
	CancelBy     string  `json:"cancel_by"`
	CancelReason string  `json:"cancel_reason"`
	ItemList     []struct {
		ItemID                 int64   `json:"item_id"`
		ItemName               string  `json:"item_name"`
		ItemSKU                string  `json:"item_sku"`
		ModelQuantityPurchased int     `json:"model_quantity_purchased"`
		ModelDiscountedPrice   float64 `json:"model_discounted_price"`
		ModelOriginalPrice     float64 `json:"model_original_price"`
	} `json:"item_list"`

	// Enriched real financial breakdown from GET /api/v2/payment/get_escrow_detail.
	EscrowLoaded        bool    `json:"-"`
	EscrowAmount        float64 `json:"-"`
	EscrowProductGross  float64 `json:"-"`
	SellerSaleFees      float64 `json:"-"` // commission_fee + service_fee + seller_transaction_fee + campaign/ams/processing
	SellerShippingCost  float64 `json:"-"`
	SellerDiscountTotal float64 `json:"-"` // voucher_from_seller + seller_coin_cash_back
}

// OrderEscrowSummary captures official seller settlement fields from GET /api/v2/payment/get_escrow_detail.
type OrderEscrowSummary struct {
	Loaded          bool
	EscrowAmount    float64
	ProductGross    float64
	SaleFees        float64
	ShippingCost    float64
	SellerDiscounts float64
}

// GetShopInfo calls GET /api/v2/shop/get_shop_info.
func (p *Provider) GetShopInfo(ctx context.Context, accountKey string) (ShopInfo, error) {
	var out ShopInfo
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/shop/get_shop_info", nil, nil)
	if err != nil {
		return out, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return out, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar dados da loja na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}
	// Shopee get_shop_info returns fields at root level (or under response in some wrappers).
	root, _ := res.JSON.(map[string]any)
	src := root
	if respObj, ok := root["response"].(map[string]any); ok && len(respObj) > 0 {
		src = respObj
	}
	b, _ := json.Marshal(src)
	_ = json.Unmarshal(b, &out)
	return out, nil
}

// GetShopPerformance calls GET /api/v2/account_health/get_shop_performance and parses both
// flat (current_val) and nested (current_period) Shopee v2 response formats defensively.
func (p *Provider) GetShopPerformance(ctx context.Context, accountKey string) (ShopPerformance, error) {
	var out ShopPerformance
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/account_health/get_shop_performance", nil, nil)
	if err != nil {
		return out, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return out, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar saúde da conta Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}

	root, _ := res.JSON.(map[string]any)
	respObj, _ := root["response"].(map[string]any)
	if respObj == nil {
		return out, nil
	}
	out.Loaded = true

	if overall, ok := respObj["overall_performance"].(map[string]any); ok {
		out.OverallRating = intVal(overall["rating"])
		out.OverallRatingText = asString(overall["rating_text"])
	}

	if list, ok := respObj["metric_list"].([]any); ok {
		for _, entry := range list {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			name := strings.ToLower(strings.TrimSpace(asString(m["metric_name"])))
			val, hasVal := extractShopeeMetricValue(m)
			unit := strings.ToLower(strings.TrimSpace(asString(m["unit"])))
			if pts := intVal(m["penalty_points"]); pts > 0 {
				out.PenaltyPoints += pts
			}
			if !hasVal {
				continue
			}

			// Normalize percentage values (e.g., 5.2% -> 0.052 fraction for rate fields).
			frac := val
			if strings.Contains(unit, "%") || unit == "percentage" || val > 1.0 {
				frac = val / 100.0
			}

			switch {
			case strings.Contains(name, "late_shipment"):
				if frac > out.LateShipmentRate {
					out.LateShipmentRate = frac
				}
			case strings.Contains(name, "non_fulfillment"):
				out.HasNonFulfillRate = true
				if frac > out.NonFulfillRate {
					out.NonFulfillRate = frac
				}
			case strings.Contains(name, "cancellation"):
				out.HasCancellationRate = true
				if frac > out.CancellationRate {
					out.CancellationRate = frac
				}
			case strings.Contains(name, "return_refund") || strings.Contains(name, "return_and_refund"):
				if frac > out.ReturnRefundRate {
					out.ReturnRefundRate = frac
				}
			case strings.Contains(name, "response_rate") || strings.Contains(name, "chat_response_rate"):
				pct := val
				if pct <= 1.0 && pct > 0 && !strings.Contains(unit, "%") {
					pct = pct * 100.0
				}
				out.ChatResponseRate = pct
			case strings.Contains(name, "response_time"):
				mins := val
				if strings.Contains(unit, "hour") || strings.Contains(unit, "hr") {
					mins = val * 60.0
				}
				out.ChatResponseMins = mins
			case strings.Contains(name, "shop_rating") || name == "rating" || strings.Contains(name, "customer_satisfaction"):
				if val > 0 && val <= 5.0 {
					out.ShopRating = val
				}
			}
		}
	}
	return out, nil
}

// GetShopPenalty fetches active penalty points using the current Shopee Open Platform v2 endpoint
// GET /api/v2/account_health/get_penalty_point_history (replacing the sunsetted shop_penalty endpoint).
func (p *Provider) GetShopPenalty(ctx context.Context, accountKey string) (int, error) {
	q := url.Values{}
	q.Set("page_no", "1")
	q.Set("page_size", "50")
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/account_health/get_penalty_point_history", q, nil)
	if err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 && res.ShopeeErr == "" {
		root, _ := res.JSON.(map[string]any)
		respObj, _ := root["response"].(map[string]any)
		if respObj == nil {
			return 0, nil
		}
		if list, ok := respObj["penalty_point_list"].([]any); ok {
			total := 0
			for _, raw := range list {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				// Ignore removed/reverted penalty entries when status is explicitly inactive/removed (e.g. 2/3 or "removed").
				stStr := strings.ToLower(strings.TrimSpace(asString(item["status"])))
				if stStr == "removed" || stStr == "revoked" || stStr == "cancelled" {
					continue
				}
				if pts := intVal(item["penalty_points"]); pts > 0 {
					total += pts
				}
			}
			return total, nil
		}
		if pts, ok := respObj["penalty_points"].(map[string]any); ok {
			return intVal(pts["overall_penalty_points"]), nil
		}
		return intVal(respObj["overall_penalty_points"]), nil
	}

	// Fallback to legacy endpoint if partner app still uses v2.account_health.shop_penalty
	legacyRes, legacyErr := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/account_health/shop_penalty", nil, nil)
	if legacyErr == nil && legacyRes != nil && legacyRes.StatusCode >= 200 && legacyRes.StatusCode < 300 && legacyRes.ShopeeErr == "" {
		root, _ := legacyRes.JSON.(map[string]any)
		respObj, _ := root["response"].(map[string]any)
		if respObj == nil {
			return 0, nil
		}
		if pts, ok := respObj["penalty_points"].(map[string]any); ok {
			return intVal(pts["overall_penalty_points"]), nil
		}
		return intVal(respObj["overall_penalty_points"]), nil
	}

	if err != nil {
		return 0, err
	}
	return 0, domain.NewUpstreamError(
		domain.MarketplaceShopee,
		res.StatusCode,
		fmt.Sprintf("Falha ao consultar histórico de penalidades na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
		res.JSON,
	)
}

// GetItemList calls GET /api/v2/product/get_item_list with pagination up to maxIDs.
// When maxIDs == 0, fetches only total_count with page_size=1.
func (p *Provider) GetItemList(ctx context.Context, accountKey, itemStatus string, maxIDs int) ([]int64, int, error) {
	pageSize := 100
	if maxIDs == 0 {
		pageSize = 1
	} else if maxIDs > 0 && maxIDs < pageSize {
		pageSize = maxIDs
	}

	offset := 0
	total := 0
	var ids []int64

	for {
		q := url.Values{}
		q.Set("offset", strconv.Itoa(offset))
		q.Set("page_size", strconv.Itoa(pageSize))
		if strings.TrimSpace(itemStatus) != "" {
			q.Set("item_status", strings.TrimSpace(itemStatus))
		}

		res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_item_list", q, nil)
		if err != nil {
			return ids, total, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
			return ids, total, domain.NewUpstreamError(
				domain.MarketplaceShopee,
				res.StatusCode,
				fmt.Sprintf("Falha ao listar anúncios da Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
				res.JSON,
			)
		}

		var page struct {
			Response struct {
				Item []struct {
					ItemID     int64  `json:"item_id"`
					ItemStatus string `json:"item_status"`
				} `json:"item"`
				TotalCount  int  `json:"total_count"`
				HasNextPage bool `json:"has_next_page"`
				NextOffset  int  `json:"next_offset"`
			} `json:"response"`
		}
		if err := json.Unmarshal(res.RawBody, &page); err != nil {
			return ids, total, fmt.Errorf("decode shopee get_item_list: %w", err)
		}
		total = page.Response.TotalCount
		if maxIDs == 0 {
			return nil, total, nil
		}
		for _, it := range page.Response.Item {
			if it.ItemID > 0 {
				ids = append(ids, it.ItemID)
			}
		}
		if !page.Response.HasNextPage || len(page.Response.Item) == 0 || len(ids) >= maxIDs {
			break
		}
		if page.Response.NextOffset > offset {
			offset = page.Response.NextOffset
		} else {
			offset += len(page.Response.Item)
		}
	}

	if maxIDs > 0 && len(ids) > maxIDs {
		ids = ids[:maxIDs]
	}
	return ids, total, nil
}

// GetItemsBaseInfoBulk calls GET /api/v2/product/get_item_base_info in batches of 50 item IDs.
func (p *Provider) GetItemsBaseInfoBulk(ctx context.Context, accountKey string, itemIDs []int64) ([]map[string]any, error) {
	if len(itemIDs) == 0 {
		return nil, nil
	}
	const batchSize = 50
	out := make([]map[string]any, 0, len(itemIDs))

	for start := 0; start < len(itemIDs); start += batchSize {
		end := start + batchSize
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		strIDs := make([]string, 0, end-start)
		for _, id := range itemIDs[start:end] {
			strIDs = append(strIDs, strconv.FormatInt(id, 10))
		}
		q := url.Values{}
		q.Set("item_id_list", strings.Join(strIDs, ","))

		res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_item_base_info", q, nil)
		if err != nil {
			return out, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
			return out, domain.NewUpstreamError(
				domain.MarketplaceShopee,
				res.StatusCode,
				fmt.Sprintf("Falha ao buscar detalhes dos anúncios Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
				res.JSON,
			)
		}
		root, _ := res.JSON.(map[string]any)
		respObj, _ := root["response"].(map[string]any)
		items, _ := respObj["item_list"].([]any)
		for _, entry := range items {
			if m, ok := entry.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// ItemModelSummary aggregates stock and pricing across all active variations (models)
// returned by GET /api/v2/product/get_model_list for items with has_model=true.
type ItemModelSummary struct {
	ItemID        int64
	TotalStock    int
	CurrentPrice  float64
	OriginalPrice float64
	ModelCount    int
	FirstSKU      string
}

// GetItemModelSummary calls GET /api/v2/product/get_model_list?item_id=<id> and aggregates
// available stock and representative selling price across all active variations.
func (p *Provider) GetItemModelSummary(ctx context.Context, accountKey string, itemID int64) (ItemModelSummary, error) {
	out := ItemModelSummary{ItemID: itemID}
	if itemID <= 0 {
		return out, nil
	}
	q := url.Values{}
	q.Set("item_id", strconv.FormatInt(itemID, 10))
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_model_list", q, nil)
	if err != nil {
		return out, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return out, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar variações do anúncio %d na Shopee (%s: %s).", itemID, res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}

	root, _ := res.JSON.(map[string]any)
	respObj, _ := root["response"].(map[string]any)
	if respObj == nil {
		return out, nil
	}
	models, _ := respObj["model"].([]any)
	out.ModelCount = len(models)

	var bestInStockPrice, bestInStockOrig float64
	var bestAnyPrice, bestAnyOrig float64

	for _, entry := range models {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		st := strings.ToUpper(strings.TrimSpace(asString(m["status"])))
		if st == "MODEL_DELETED" || st == "DELETED" {
			continue
		}
		if out.FirstSKU == "" {
			if sku := strings.TrimSpace(asString(m["model_sku"])); sku != "" {
				out.FirstSKU = sku
			}
		}

		varStock := extractShopeeStock(m)
		if st != "MODEL_UNAVAILABLE" && varStock > 0 {
			out.TotalStock += varStock
		}

		curPrice, origPrice := extractShopeePricePair(m)
		if curPrice > 0 {
			if bestAnyPrice == 0 || curPrice < bestAnyPrice {
				bestAnyPrice = curPrice
				bestAnyOrig = origPrice
			}
			if varStock > 0 && (bestInStockPrice == 0 || curPrice < bestInStockPrice) {
				bestInStockPrice = curPrice
				bestInStockOrig = origPrice
			}
		}
	}

	if bestInStockPrice > 0 {
		out.CurrentPrice = bestInStockPrice
		out.OriginalPrice = bestInStockOrig
	} else {
		out.CurrentPrice = bestAnyPrice
		out.OriginalPrice = bestAnyOrig
	}
	return out, nil
}

// HydrateItemsWithModelInfo concurrently fetches GET /api/v2/product/get_model_list for every
// item in baseItems that uses variations (has_model=true) or is missing parent-level price/stock,
// populating aggregated price_info and stock_info_v2 directly onto each item map.
func (p *Provider) HydrateItemsWithModelInfo(ctx context.Context, accountKey string, baseItems []map[string]any) int {
	if len(baseItems) == 0 {
		return 0
	}
	const maxWorkers = 8
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	hydrated := 0

	for i := range baseItems {
		raw := baseItems[i]
		itemID, ok := asInt64(raw["item_id"])
		if !ok || itemID <= 0 {
			continue
		}
		hasModel := boolOrDefault(raw["has_model"], false)
		curPrice := extractShopeePrice(raw)
		curStock := extractShopeeStock(raw)
		_, hasStockV2 := raw["stock_info_v2"]
		_, hasPriceInfo := raw["price_info"]

		// Shopee omits parent price_info and stock_info_v2 whenever has_model=true (variations).
		needsModelList := hasModel || (!hasStockV2 && !hasPriceInfo && curPrice <= 0 && curStock == 0)
		if !needsModelList {
			continue
		}

		idx := i
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			summary, err := p.GetItemModelSummary(ctx, accountKey, itemID)
			if err != nil || summary.ModelCount == 0 {
				return
			}

			mu.Lock()
			target := baseItems[idx]
			target["_models_hydrated"] = true
			target["_model_count"] = summary.ModelCount
			if summary.TotalStock > 0 || !hasStockV2 {
				target["stock_info_v2"] = map[string]any{
					"summary_info": map[string]any{
						"total_available_stock": summary.TotalStock,
					},
				}
			}
			if summary.CurrentPrice > 0 {
				orig := summary.OriginalPrice
				if orig <= 0 {
					orig = summary.CurrentPrice
				}
				target["price_info"] = []any{
					map[string]any{
						"current_price":  summary.CurrentPrice,
						"original_price": orig,
					},
				}
			}
			if strings.TrimSpace(asString(target["item_sku"])) == "" && summary.FirstSKU != "" {
				target["item_sku"] = summary.FirstSKU
			}
			hydrated++
			mu.Unlock()
		}()
	}

	wg.Wait()
	return hydrated
}

// GetItemsExtraInfoBulk calls GET /api/v2/product/get_item_extra_info in batches of 50 item IDs
// to retrieve 30-day views, likes, cumulative sales, rating_star, and comment_count.
func (p *Provider) GetItemsExtraInfoBulk(ctx context.Context, accountKey string, itemIDs []int64) (map[int64]ItemExtraInfo, error) {
	out := make(map[int64]ItemExtraInfo, len(itemIDs))
	if len(itemIDs) == 0 {
		return out, nil
	}
	const batchSize = 50

	for start := 0; start < len(itemIDs); start += batchSize {
		end := start + batchSize
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		strIDs := make([]string, 0, end-start)
		for _, id := range itemIDs[start:end] {
			strIDs = append(strIDs, strconv.FormatInt(id, 10))
		}
		q := url.Values{}
		q.Set("item_id_list", strings.Join(strIDs, ","))

		res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_item_extra_info", q, nil)
		if err != nil {
			return out, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
			return out, domain.NewUpstreamError(
				domain.MarketplaceShopee,
				res.StatusCode,
				fmt.Sprintf("Falha ao buscar métricas extras dos produtos Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
				res.JSON,
			)
		}
		var payload struct {
			Response struct {
				ItemList []ItemExtraInfo `json:"item_list"`
			} `json:"response"`
		}
		if err := json.Unmarshal(res.RawBody, &payload); err != nil {
			return out, fmt.Errorf("decode shopee get_item_extra_info: %w", err)
		}
		for _, it := range payload.Response.ItemList {
			out[it.ItemID] = it
		}
	}
	return out, nil
}

// GetOrderListRange calls GET /api/v2/order/get_order_list across arbitrary windows by automatically
// slicing into <= 14-day chunks (respecting Shopee's strict 15-day maximum time range per call).
func (p *Provider) GetOrderListRange(ctx context.Context, accountKey string, from, to time.Time, maxOrders int) ([]OrderSummary, error) {
	if maxOrders <= 0 {
		maxOrders = 300
	}
	const maxChunk = 14 * 24 * time.Hour

	seen := make(map[string]bool)
	orders := make([]OrderSummary, 0, min(maxOrders, 100))

	// Walk newest-first so if maxOrders is reached, we keep the most recent orders.
	chunkEnd := to.UTC()
	fromUTC := from.UTC()

	for chunkEnd.After(fromUTC) && len(orders) < maxOrders {
		chunkStart := chunkEnd.Add(-maxChunk)
		if chunkStart.Before(fromUTC) {
			chunkStart = fromUTC
		}

		cursor := ""
		for len(orders) < maxOrders {
			pageSize := 100
			if rem := maxOrders - len(orders); rem < pageSize {
				pageSize = rem
			}
			q := url.Values{}
			q.Set("time_range_field", "create_time")
			q.Set("time_from", strconv.FormatInt(chunkStart.Unix(), 10))
			q.Set("time_to", strconv.FormatInt(chunkEnd.Unix(), 10))
			q.Set("page_size", strconv.Itoa(pageSize))
			q.Set("response_optional_fields", "order_status")
			if cursor != "" {
				q.Set("cursor", cursor)
			}

			res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/order/get_order_list", q, nil)
			if err != nil {
				return orders, err
			}
			if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
				return orders, domain.NewUpstreamError(
					domain.MarketplaceShopee,
					res.StatusCode,
					fmt.Sprintf("Falha ao listar pedidos na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
					res.JSON,
				)
			}

			var page struct {
				Response struct {
					More       bool           `json:"more"`
					NextCursor string         `json:"next_cursor"`
					OrderList  []OrderSummary `json:"order_list"`
				} `json:"response"`
			}
			if err := json.Unmarshal(res.RawBody, &page); err != nil {
				return orders, fmt.Errorf("decode shopee get_order_list: %w", err)
			}
			for _, o := range page.Response.OrderList {
				if o.OrderSN != "" && !seen[o.OrderSN] {
					seen[o.OrderSN] = true
					orders = append(orders, o)
				}
			}
			if !page.Response.More || page.Response.NextCursor == "" || len(page.Response.OrderList) == 0 {
				break
			}
			cursor = page.Response.NextCursor
		}

		chunkEnd = chunkStart
	}
	return orders, nil
}

// GetOrdersDetailBulk calls GET /api/v2/order/get_order_detail in batches of 50 order_sns.
func (p *Provider) GetOrdersDetailBulk(ctx context.Context, accountKey string, orderSNs []string) ([]OrderDetail, error) {
	if len(orderSNs) == 0 {
		return nil, nil
	}
	const batchSize = 50
	out := make([]OrderDetail, 0, len(orderSNs))

	for start := 0; start < len(orderSNs); start += batchSize {
		end := start + batchSize
		if end > len(orderSNs) {
			end = len(orderSNs)
		}
		q := url.Values{}
		q.Set("order_sn_list", strings.Join(orderSNs[start:end], ","))
		q.Set("response_optional_fields", "item_list,total_amount,cancel_by,cancel_reason")

		res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/order/get_order_detail", q, nil)
		if err != nil {
			return out, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
			return out, domain.NewUpstreamError(
				domain.MarketplaceShopee,
				res.StatusCode,
				fmt.Sprintf("Falha ao buscar detalhes dos pedidos na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
				res.JSON,
			)
		}

		var payload struct {
			Response struct {
				OrderList []OrderDetail `json:"order_list"`
			} `json:"response"`
		}
		if err := json.Unmarshal(res.RawBody, &payload); err != nil {
			return out, fmt.Errorf("decode shopee get_order_detail: %w", err)
		}
		out = append(out, payload.Response.OrderList...)
	}
	return out, nil
}

// GetOrderEscrowSummary calls GET /api/v2/payment/get_escrow_detail for one order to retrieve
// real Shopee commission, service fee, transaction/campaign fees, seller vouchers, shipping cost,
// product gross subtotal, and official net escrow payout.
func (p *Provider) GetOrderEscrowSummary(ctx context.Context, accountKey, orderSN string) OrderEscrowSummary {
	if strings.TrimSpace(orderSN) == "" {
		return OrderEscrowSummary{}
	}
	q := url.Values{}
	q.Set("order_sn", strings.TrimSpace(orderSN))
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/payment/get_escrow_detail", q, nil)
	if err != nil || res == nil || res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return OrderEscrowSummary{}
	}

	var payload struct {
		Response struct {
			OrderIncome struct {
				EscrowAmount               float64 `json:"escrow_amount"`
				OrderDiscountedPrice       float64 `json:"order_discounted_price"`
				OrderSellingPrice          float64 `json:"order_selling_price"`
				CostOfGoodsSold            float64 `json:"cost_of_goods_sold"`
				OriginalCostOfGoodsSold    float64 `json:"original_cost_of_goods_sold"`
				CommissionFee              float64 `json:"commission_fee"`
				ServiceFee                 float64 `json:"service_fee"`
				SellerTransactionFee       float64 `json:"seller_transaction_fee"`
				CampaignFee                float64 `json:"campaign_fee"`
				OrderAMSCommissionFee      float64 `json:"order_ams_commission_fee"`
				SellerOrderProcessingFee   float64 `json:"seller_order_processing_fee"`
				VoucherFromSeller          float64 `json:"voucher_from_seller"`
				SellerCoinCashBack         float64 `json:"seller_coin_cash_back"`
				SellerShippingDiscount     float64 `json:"seller_shipping_discount"`
				ReverseShippingFee         float64 `json:"reverse_shipping_fee"`
				ActualShippingFee          float64 `json:"actual_shipping_fee"`
				BuyerPaidShippingFee       float64 `json:"buyer_paid_shipping_fee"`
				ShopeeShippingRebate       float64 `json:"shopee_shipping_rebate"`
				ShippingFeeDiscountFrom3PL float64 `json:"shipping_fee_discount_from_3pl"`
				FinalShippingFee           float64 `json:"final_shipping_fee"`
			} `json:"order_income"`
		} `json:"response"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return OrderEscrowSummary{}
	}
	inc := payload.Response.OrderIncome
	abs := func(v float64) float64 {
		if v < 0 {
			return -v
		}
		return v
	}
	fees := abs(inc.CommissionFee) + abs(inc.ServiceFee) + abs(inc.SellerTransactionFee) +
		abs(inc.CampaignFee) + abs(inc.OrderAMSCommissionFee) + abs(inc.SellerOrderProcessingFee)
	disc := abs(inc.VoucherFromSeller) + abs(inc.SellerCoinCashBack)
	ship := abs(inc.ReverseShippingFee) + abs(inc.SellerShippingDiscount)
	if inc.FinalShippingFee < -0.01 {
		ship += -inc.FinalShippingFee
	} else if netShipGap := inc.ActualShippingFee - inc.BuyerPaidShippingFee - inc.ShopeeShippingRebate - inc.ShippingFeeDiscountFrom3PL; netShipGap > 0.01 {
		ship += netShipGap
	}
	productGross := inc.OrderDiscountedPrice
	if productGross <= 0 {
		productGross = inc.CostOfGoodsSold
	}
	if productGross <= 0 {
		productGross = inc.OrderSellingPrice
	}
	if productGross <= 0 {
		productGross = inc.OriginalCostOfGoodsSold
	}
	return OrderEscrowSummary{
		Loaded:          true,
		EscrowAmount:    inc.EscrowAmount,
		ProductGross:    productGross,
		SaleFees:        fees,
		ShippingCost:    ship,
		SellerDiscounts: disc,
	}
}

// GetOrderEscrowDetail calls GET /api/v2/payment/get_escrow_detail for one order to retrieve
// real Shopee commission, service fee, transaction fee, seller vouchers, shipping cost, and net escrow payout.
func (p *Provider) GetOrderEscrowDetail(ctx context.Context, accountKey, orderSN string) (escrowAmount, saleFees, shippingCost, sellerDiscounts float64, ok bool) {
	summary := p.GetOrderEscrowSummary(ctx, accountKey, orderSN)
	return summary.EscrowAmount, summary.SaleFees, summary.ShippingCost, summary.SellerDiscounts, summary.Loaded
}

// ItemComment represents one buyer review/comment returned by GET /api/v2/product/get_comment.
type ItemComment struct {
	CommentID     int64
	ItemID        int64
	OrderSN       string
	BuyerUsername string
	RatingStar    int
	Comment       string
	CreateTime    int64
	Hidden        bool
	SellerReply   string
	MediaURLs     []string
}

// GetItemComments calls GET /api/v2/product/get_comment (paginated with cursor) to fetch
// buyer ratings, text comments, review photos, and seller replies across the shop.
func (p *Provider) GetItemComments(ctx context.Context, accountKey string, maxComments int) ([]ItemComment, error) {
	if maxComments <= 0 {
		maxComments = 60
	}
	const maxPages = 3
	out := make([]ItemComment, 0, min(maxComments, 50))
	cursor := ""

	for page := 0; page < maxPages && len(out) < maxComments; page++ {
		pageSize := min(50, maxComments-len(out))
		if pageSize <= 0 {
			break
		}
		q := url.Values{}
		q.Set("cursor", cursor)
		q.Set("page_size", strconv.Itoa(pageSize))

		res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_comment", q, nil)
		if err != nil {
			if len(out) > 0 {
				return out, nil
			}
			return nil, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
			if len(out) > 0 {
				return out, nil
			}
			return nil, domain.NewUpstreamError(
				domain.MarketplaceShopee,
				res.StatusCode,
				fmt.Sprintf("Falha ao consultar comentários de avaliações na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
				res.JSON,
			)
		}

		var payload struct {
			Response struct {
				ItemCommentList []rawShopeeComment `json:"item_comment_list"`
				CommentList     []rawShopeeComment `json:"comment_list"`
				More            bool               `json:"more"`
				HasNextPage     bool               `json:"has_next_page"`
				NextCursor      any                `json:"next_cursor"`
				Cursor          any                `json:"cursor"`
			} `json:"response"`
		}
		if err := json.Unmarshal(res.RawBody, &payload); err != nil {
			if len(out) > 0 {
				return out, nil
			}
			return nil, fmt.Errorf("decode shopee get_comment: %w", err)
		}

		rawList := payload.Response.ItemCommentList
		if len(rawList) == 0 {
			rawList = payload.Response.CommentList
		}
		if len(rawList) == 0 {
			break
		}

		for _, rc := range rawList {
			c := ItemComment{
				CommentID:     rc.CommentID,
				ItemID:        rc.ItemID,
				OrderSN:       strings.TrimSpace(rc.OrderSN),
				BuyerUsername: strings.TrimSpace(rc.BuyerUsername),
				RatingStar:    rc.RatingStar,
				Comment:       strings.TrimSpace(rc.Comment),
				CreateTime:    rc.CreateTime,
				Hidden:        rc.Hidden,
				MediaURLs:     parseShopeeCommentMedia(rc.Media),
			}
			if rc.CommentReply != nil {
				c.SellerReply = strings.TrimSpace(firstNonEmpty(rc.CommentReply.Comment, rc.CommentReply.Reply))
			} else if rc.Reply != nil {
				c.SellerReply = strings.TrimSpace(firstNonEmpty(rc.Reply.Comment, rc.Reply.Reply))
			}
			if c.OrderSN == "" && rc.OrderID != "" {
				c.OrderSN = strings.TrimSpace(rc.OrderID)
			}
			out = append(out, c)
			if len(out) >= maxComments {
				break
			}
		}

		nextCursor := shopeeCursorString(payload.Response.NextCursor)
		if nextCursor == "" {
			nextCursor = shopeeCursorString(payload.Response.Cursor)
		}
		hasMore := payload.Response.More || payload.Response.HasNextPage
		if !hasMore || nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}

	return out, nil
}

type rawShopeeCommentReply struct {
	Comment string `json:"comment"`
	Reply   string `json:"reply"`
}

type rawShopeeComment struct {
	CommentID     int64                  `json:"comment_id"`
	ItemID        int64                  `json:"item_id"`
	OrderSN       string                 `json:"order_sn"`
	OrderID       string                 `json:"order_id"`
	BuyerUsername string                 `json:"buyer_username"`
	RatingStar    int                    `json:"rating_star"`
	Comment       string                 `json:"comment"`
	CreateTime    int64                  `json:"create_time"`
	Hidden        bool                   `json:"hidden"`
	CommentReply  *rawShopeeCommentReply `json:"comment_reply"`
	Reply         *rawShopeeCommentReply `json:"reply"`
	Media         json.RawMessage        `json:"media"`
}

func shopeeCursorString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == 0 {
			return ""
		}
		return strconv.FormatInt(int64(t), 10)
	case int64:
		if t == 0 {
			return ""
		}
		return strconv.FormatInt(t, 10)
	default:
		return ""
	}
}

func parseShopeeCommentMedia(raw json.RawMessage) []string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == "[]" || trimmed == "{}" {
		return nil
	}
	var urls []string
	appendURL := func(u string) {
		u = strings.TrimSpace(u)
		if (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) && len(urls) < 4 {
			urls = append(urls, u)
		}
	}

	// Format A: array of {type, url} objects
	var arr []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(raw, &arr); err == nil && len(arr) > 0 {
		for _, m := range arr {
			appendURL(m.URL)
		}
		return urls
	}

	// Format B: object with {image_url_list: [...], video_url_list: [...]}
	var obj struct {
		ImageURLList []string `json:"image_url_list"`
		VideoURLList []string `json:"video_url_list"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, u := range obj.ImageURLList {
			appendURL(u)
		}
	}
	return urls
}

func extractShopeeMetricValue(m map[string]any) (float64, bool) {
	for _, key := range []string{"current_period", "my_shop_performance", "current_val", "value"} {
		if raw, exists := m[key]; exists && raw != nil {
			if f, ok := asFloat(raw); ok {
				return f, true
			}
			if s, ok := raw.(string); ok {
				s = strings.TrimSuffix(strings.TrimSpace(s), "%")
				if f, err := strconv.ParseFloat(s, 64); err == nil {
					return f, true
				}
			}
			if nested, ok := raw.(map[string]any); ok {
				for _, nk := range []string{"value", "current_val", "rate"} {
					if nv, ok := nested[nk]; ok && nv != nil {
						if f, ok := asFloat(nv); ok {
							return f, true
						}
						if s, ok := nv.(string); ok {
							s = strings.TrimSuffix(strings.TrimSpace(s), "%")
							if f, err := strconv.ParseFloat(s, 64); err == nil {
								return f, true
							}
						}
					}
				}
			}
		}
	}
	return 0, false
}

func intVal(v any) int {
	n, _ := asInt(v)
	return n
}

func floatVal(v any) float64 {
	f, _ := asFloat(v)
	return f
}
