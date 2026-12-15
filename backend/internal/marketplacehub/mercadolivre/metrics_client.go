package mercadolivre

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// SellerItemsSearchResult represents a page from GET /users/{user_id}/items/search.
type SellerItemsSearchResult struct {
	SellerID string   `json:"seller_id"`
	Total    int      `json:"total"`
	Results  []string `json:"results"`
	ScrollID string   `json:"scroll_id,omitempty"`
}

// UserVisitsWindowResult represents GET /users/{user_id}/items_visits/time_window.
type UserVisitsWindowResult struct {
	TotalVisits int `json:"total_visits"`
	Results     []struct {
		Date  string `json:"date"`
		Total int    `json:"total"`
	} `json:"results"`
}

// ItemPerformanceResult represents GET /item/{item_id}/performance (successor to /health).
type ItemPerformanceResult struct {
	EntityType   string  `json:"entity_type"`
	EntityID     string  `json:"entity_id"`
	Score        float64 `json:"score"`
	Level        string  `json:"level"`
	LevelWording string  `json:"level_wording"`
	Buckets      []struct {
		Key       string  `json:"key"`
		Status    string  `json:"status"`
		Score     float64 `json:"score"`
		Title     string  `json:"title"`
		Variables []struct {
			Key    string  `json:"key"`
			Status string  `json:"status"`
			Score  float64 `json:"score"`
			Title  string  `json:"title"`
			Rules  []struct {
				Key      string  `json:"key"`
				Status   string  `json:"status"`
				Progress float64 `json:"progress"`
				Mode     string  `json:"mode"`
				Wordings struct {
					Title string `json:"title"`
					Label string `json:"label"`
					Link  string `json:"link"`
				} `json:"wordings"`
			} `json:"rules"`
		} `json:"variables"`
	} `json:"buckets"`
}

// PurchaseExperienceResult represents GET /reputation/items/{id}/purchase_experience/integrators.
type PurchaseExperienceResult struct {
	ItemID     string `json:"item_id"`
	Reputation struct {
		Color string `json:"color"`
		Text  string `json:"text"`
		Value int    `json:"value"`
	} `json:"reputation"`
	MetricsDetails struct {
		Problems []struct {
			Key           string `json:"key"`
			Quantity      string `json:"quantity"`
			Cancellations int    `json:"cancellations"`
			Claims        int    `json:"claims"`
			Tag           string `json:"tag"`
			LevelTwo      struct {
				Title struct {
					Text string `json:"text"`
				} `json:"title"`
			} `json:"level_two"`
			LevelThree struct {
				Title struct {
					Text string `json:"text"`
				} `json:"title"`
				Remedy struct {
					Text string `json:"text"`
				} `json:"remedy"`
			} `json:"level_three"`
		} `json:"problems"`
	} `json:"metrics_details"`
}

// OrderRecord captures the subset of fields from GET /orders/search needed for store analytics
// and financial breakdown (fees, seller shipping cost, and seller-funded discounts).
type OrderRecord struct {
	ID          int64   `json:"id"`
	Status      string  `json:"status"`
	DateCreated string  `json:"date_created"`
	DateClosed  string  `json:"date_closed"`
	TotalAmount float64 `json:"total_amount"`
	PaidAmount  float64 `json:"paid_amount"`
	CurrencyID  string  `json:"currency_id"`
	Coupon      struct {
		Amount float64 `json:"amount"`
	} `json:"coupon"`
	Shipping struct {
		ID int64 `json:"id"`
	} `json:"shipping"`
	Payments []struct {
		Status            string  `json:"status"`
		TransactionAmount float64 `json:"transaction_amount"`
		TotalPaidAmount   float64 `json:"total_paid_amount"`
		MarketplaceFee    float64 `json:"marketplace_fee"`
		ShippingCost      float64 `json:"shipping_cost"`
		CouponAmount      float64 `json:"coupon_amount"`
	} `json:"payments"`
	OrderItems []struct {
		Item struct {
			ID                string `json:"id"`
			Title             string `json:"title"`
			CategoryID        string `json:"category_id"`
			SellerCustomField string `json:"seller_custom_field"`
			SellerSKU         string `json:"seller_sku"`
		} `json:"item"`
		Quantity      int     `json:"quantity"`
		UnitPrice     float64 `json:"unit_price"`
		FullUnitPrice float64 `json:"full_unit_price"`
		GrossPrice    float64 `json:"gross_price"`
		SaleFee       float64 `json:"sale_fee"`
		ListingTypeID string  `json:"listing_type_id"`
		Discounts     []struct {
			Amounts struct {
				Full   float64 `json:"full"`
				Seller float64 `json:"seller"`
			} `json:"amounts"`
		} `json:"discounts"`
	} `json:"order_items"`

	// Enriched financial totals populated via /shipments/{id}/costs and /orders/{id}/discounts.
	SellerShippingCost   float64            `json:"-"`
	SellerDiscountTotal  float64            `json:"-"`
	SellerDiscountByItem map[string]float64 `json:"-"`
}

// QuestionRecord captures fields from GET /questions/search?api_version=4.
type QuestionRecord struct {
	ID          int64  `json:"id"`
	ItemID      string `json:"item_id"`
	Status      string `json:"status"`
	Text        string `json:"text"`
	DateCreated string `json:"date_created"`
	Answer      *struct {
		Text        string `json:"text"`
		Status      string `json:"status"`
		DateCreated string `json:"date_created"`
	} `json:"answer"`
}

// GetUserProfile calls GET /users/{user_id} (or /users/me when userID is empty) including seller_reputation.
func (p *Provider) GetUserProfile(ctx context.Context, accountKey, userID string) (map[string]any, error) {
	path := "/users/me"
	if strings.TrimSpace(userID) != "" {
		path = "/users/" + url.PathEscape(strings.TrimSpace(userID))
	}
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			"Falha ao consultar perfil e reputação do vendedor no Mercado Livre.",
			res.JSON,
		)
	}
	m, ok := res.JSON.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected ML user profile response format")
	}
	return m, nil
}

// SearchSellerItems lists item IDs belonging to userID with optional filters (status, reputation_health_gauge, etc.).
// When maxIDs == 0, it only fetches the total count (limit=1) without downloading item IDs.
func (p *Provider) SearchSellerItems(ctx context.Context, accountKey, userID string, filters url.Values, maxIDs int) (SellerItemsSearchResult, error) {
	var out SellerItemsSearchResult
	out.SellerID = userID

	limit := 100
	if maxIDs == 0 {
		limit = 1
	} else if maxIDs > 0 && maxIDs < limit {
		limit = maxIDs
	}

	offset := 0
	for {
		q := url.Values{}
		for k, vals := range filters {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
		q.Set("limit", strconv.Itoa(limit))
		q.Set("offset", strconv.Itoa(offset))

		path := fmt.Sprintf("/users/%s/items/search?%s", url.PathEscape(userID), q.Encode())
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
		if err != nil {
			return out, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return out, domain.NewUpstreamError(
				domain.MarketplaceMercadoLivre,
				res.StatusCode,
				"Falha ao listar anúncios da conta no Mercado Livre.",
				res.JSON,
			)
		}

		var page struct {
			Paging struct {
				Total  int `json:"total"`
				Limit  int `json:"limit"`
				Offset int `json:"offset"`
			} `json:"paging"`
			Results  []string `json:"results"`
			ScrollID string   `json:"scroll_id"`
		}
		if err := json.Unmarshal(res.RawBody, &page); err != nil {
			return out, fmt.Errorf("decode ML items search: %w", err)
		}
		out.Total = page.Paging.Total
		out.ScrollID = page.ScrollID

		if maxIDs == 0 {
			return out, nil
		}

		out.Results = append(out.Results, page.Results...)
		if len(page.Results) == 0 || len(out.Results) >= maxIDs || len(out.Results) >= page.Paging.Total {
			break
		}
		offset += len(page.Results)
		// Standard offset pagination is capped at 1000 by Mercado Livre.
		if offset >= 1000 {
			break
		}
		if remaining := maxIDs - len(out.Results); remaining < limit {
			limit = remaining
		}
	}

	if maxIDs > 0 && len(out.Results) > maxIDs {
		out.Results = out.Results[:maxIDs]
	}
	return out, nil
}

// GetItemsBulk fetches multiple items in batches of 20 using the current /items/bulk?ids=... endpoint
// (with automatic fallback to legacy /items?ids=... if /items/bulk returns 404).
func (p *Provider) GetItemsBulk(ctx context.Context, accountKey string, itemIDs []string) ([]map[string]any, error) {
	if len(itemIDs) == 0 {
		return nil, nil
	}
	const batchSize = 20
	result := make([]map[string]any, 0, len(itemIDs))

	for start := 0; start < len(itemIDs); start += batchSize {
		end := start + batchSize
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		batch := itemIDs[start:end]
		joined := url.QueryEscape(strings.Join(batch, ","))

		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/items/bulk?ids="+joined, nil)
		if err != nil {
			return result, err
		}
		if res.StatusCode == http.StatusNotFound {
			res, err = p.doJSON(ctx, accountKey, http.MethodGet, "/items?ids="+joined, nil)
			if err != nil {
				return result, err
			}
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return result, domain.NewUpstreamError(
				domain.MarketplaceMercadoLivre,
				res.StatusCode,
				"Falha ao buscar detalhes dos anúncios em lote (/items/bulk).",
				res.JSON,
			)
		}

		arr, ok := res.JSON.([]any)
		if !ok {
			continue
		}
		for _, entry := range arr {
			m, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			// /items/bulk uses "status_code"; legacy /items?ids= uses "code".
			statusCode := intVal(m["status_code"])
			if statusCode == 0 {
				statusCode = intVal(m["code"])
			}
			if statusCode != 200 {
				continue
			}
			if body, ok := m["body"].(map[string]any); ok {
				result = append(result, body)
			}
		}
	}
	return result, nil
}

// GetUserVisitsTimeWindow calls GET /users/{user_id}/items_visits/time_window?last={days}&unit=day.
func (p *Provider) GetUserVisitsTimeWindow(ctx context.Context, accountKey, userID string, lastDays int) (UserVisitsWindowResult, error) {
	return p.GetUserVisitsTimeWindowEnding(ctx, accountKey, userID, lastDays, "")
}

// GetUserVisitsTimeWindowEnding calls GET /users/{user_id}/items_visits/time_window with an optional
// ending=YYYY-MM-DD date (exclusive upper bound per Mercado Livre Visits API docs).
func (p *Provider) GetUserVisitsTimeWindowEnding(ctx context.Context, accountKey, userID string, lastDays int, endingDate string) (UserVisitsWindowResult, error) {
	var out UserVisitsWindowResult
	if lastDays < 1 {
		lastDays = 30
	}
	if lastDays > 150 {
		lastDays = 150
	}
	path := fmt.Sprintf("/users/%s/items_visits/time_window?last=%d&unit=day", url.PathEscape(userID), lastDays)
	if end := strings.TrimSpace(endingDate); end != "" {
		path += "&ending=" + url.QueryEscape(end)
	}
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
	if err != nil {
		return out, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return out, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			"Falha ao consultar visitas diárias da loja no Mercado Livre.",
			res.JSON,
		)
	}
	if err := json.Unmarshal(res.RawBody, &out); err != nil {
		return out, fmt.Errorf("decode ML user visits window: %w", err)
	}
	return out, nil
}

// GetUserVisitsRange queries store daily visits for either a rolling window or a custom calendar range.
func (p *Provider) GetUserVisitsRange(ctx context.Context, accountKey, userID string, rng domain.MetricsDateRange) (UserVisitsWindowResult, error) {
	if !rng.IsCustom || rng.DateTo == "" {
		return p.GetUserVisitsTimeWindow(ctx, accountKey, userID, rng.Days)
	}

	brt := time.FixedZone("BRT", -3*3600)
	todayStr := time.Now().UTC().In(brt).Format("2006-01-02")
	endingParam := ""
	if rng.DateTo < todayStr {
		if parsedEnd, err := time.Parse("2006-01-02", rng.DateTo); err == nil {
			endingParam = parsedEnd.AddDate(0, 0, 1).Format("2006-01-02")
		}
	}

	res, err := p.GetUserVisitsTimeWindowEnding(ctx, accountKey, userID, rng.Days, endingParam)
	if err != nil {
		return res, err
	}
	if len(res.Results) > 0 && rng.DateFrom != "" && rng.DateTo != "" {
		filtered := res.Results[:0]
		sum := 0
		for _, pt := range res.Results {
			d := pt.Date
			if len(d) >= 10 {
				d = d[:10]
			}
			if d >= rng.DateFrom && d <= rng.DateTo {
				filtered = append(filtered, pt)
				sum += pt.Total
			}
		}
		if len(filtered) != len(res.Results) {
			res.Results = filtered
			res.TotalVisits = sum
		}
	}
	return res, nil
}

// GetItemVisitsRange calls GET /items/visits?ids={item_id}&date_from=YYYY-MM-DD&date_to=YYYY-MM-DD (1 item per call per ML docs)
// with fallback to GET /items/{item_id}/visits/time_window?last={days}&unit=day.
// Handles both single JSON object and JSON array payloads returned by Mercado Livre.
func (p *Provider) GetItemVisitsRange(ctx context.Context, accountKey, itemID string, from, to time.Time) (int, error) {
	days := int(to.UTC().Sub(from.UTC()).Hours() / 24)
	if days < 1 {
		days = 1
	}
	if days > 150 {
		days = 150
		from = to.UTC().AddDate(0, 0, -150)
	}

	q := url.Values{}
	q.Set("ids", itemID)
	q.Set("date_from", from.UTC().Format("2006-01-02"))
	q.Set("date_to", to.UTC().Format("2006-01-02"))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/items/visits?"+q.Encode(), nil)
	if err == nil && res.StatusCode >= 200 && res.StatusCode < 300 {
		if total, decErr := decodeItemVisitsPayload(res.RawBody, itemID); decErr == nil {
			return total, nil
		}
	}

	// Fallback to /items/{item_id}/visits/time_window?last={days}&unit=day(&ending=YYYY-MM-DD)
	twPath := fmt.Sprintf("/items/%s/visits/time_window?last=%d&unit=day", url.PathEscape(itemID), days)
	if to.UTC().Before(time.Now().UTC().Add(-24 * time.Hour)) {
		twPath += "&ending=" + url.QueryEscape(to.UTC().AddDate(0, 0, 1).Format("2006-01-02"))
	}
	twRes, twErr := p.doJSON(ctx, accountKey, http.MethodGet, twPath, nil)
	if twErr == nil && twRes.StatusCode >= 200 && twRes.StatusCode < 300 {
		if total, decErr := decodeItemVisitsPayload(twRes.RawBody, itemID); decErr == nil {
			return total, nil
		}
	}

	if err != nil {
		return 0, err
	}
	if res != nil && (res.StatusCode < 200 || res.StatusCode >= 300) {
		return 0, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar visitas do anúncio '%s' (%s).", itemID, formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}
	if twErr != nil {
		return 0, twErr
	}
	if twRes != nil && (twRes.StatusCode < 200 || twRes.StatusCode >= 300) {
		return 0, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			twRes.StatusCode,
			fmt.Sprintf("Falha ao consultar visitas do anúncio '%s' (%s).", itemID, formatUpstreamDetail(twRes.StatusCode, twRes.RawBody, twRes.JSON)),
			twRes.JSON,
		)
	}
	return 0, fmt.Errorf("formato inesperado na resposta de visitas do anúncio '%s'", itemID)
}

func decodeItemVisitsPayload(raw []byte, itemID string) (int, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return 0, nil
	}

	type visitEntry struct {
		ItemID      string `json:"item_id"`
		TotalVisits int    `json:"total_visits"`
		Results     []struct {
			Total int `json:"total"`
		} `json:"results"`
	}

	extractEntryVisits := func(e visitEntry) int {
		if e.TotalVisits > 0 {
			return e.TotalVisits
		}
		sum := 0
		for _, r := range e.Results {
			sum += r.Total
		}
		return sum
	}

	// Case 1: JSON array (e.g. [{"item_id":"MLB...","total_visits":42}])
	if strings.HasPrefix(trimmed, "[") {
		var entries []visitEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return 0, err
		}
		if len(entries) == 0 {
			return 0, nil
		}
		total := 0
		matched := false
		for _, e := range entries {
			if itemID != "" && strings.EqualFold(e.ItemID, itemID) {
				total += extractEntryVisits(e)
				matched = true
			}
		}
		if matched {
			return total, nil
		}
		for _, e := range entries {
			total += extractEntryVisits(e)
		}
		return total, nil
	}

	// Case 2: JSON object (e.g. {"item_id":"MLB...","total_visits":42} or {"MLB...":42})
	var single visitEntry
	if err := json.Unmarshal(raw, &single); err == nil {
		if single.TotalVisits > 0 || len(single.Results) > 0 || single.ItemID != "" {
			return extractEntryVisits(single), nil
		}
	}

	var idMap map[string]int
	if err := json.Unmarshal(raw, &idMap); err == nil && len(idMap) > 0 {
		if v, ok := idMap[itemID]; ok {
			return v, nil
		}
		sum := 0
		for _, v := range idMap {
			sum += v
		}
		return sum, nil
	}

	return 0, fmt.Errorf("não foi possível decodificar resposta de visitas")
}

func formatUpstreamDetail(status int, rawBody []byte, parsed any) string {
	var code, msg, blockedBy string
	if m, ok := parsed.(map[string]any); ok {
		code = asString(m["code"])
		if code == "" {
			code = asString(m["error"])
		}
		msg = asString(m["message"])
		blockedBy = asString(m["blocked_by"])
	}
	rawStr := string(rawBody)
	isPolicyAgent := status == http.StatusForbidden && (strings.Contains(rawStr, "PA_UNAUTHORIZED_RESULT_FROM_POLICIES") ||
		strings.Contains(rawStr, "PolicyAgent") ||
		strings.EqualFold(blockedBy, "PolicyAgent"))
	if isPolicyAgent {
		return "HTTP 403 PolicyAgent — verifique no DevCenter do Mercado Livre se as permissões de leitura/escrita (Pedidos/Vendas) estão habilitadas e reconecte a conta OAuth"
	}
	parts := []string{fmt.Sprintf("HTTP %d", status)}
	if code != "" {
		parts = append(parts, code)
	}
	if msg != "" && msg != code {
		parts = append(parts, msg)
	}
	return strings.Join(parts, ": ")
}

// GetItemPerformance calls GET /item/{item_id}/performance (current quality API replacing discontinued /health).
func (p *Provider) GetItemPerformance(ctx context.Context, accountKey, itemID string) (*ItemPerformanceResult, error) {
	return p.GetItemPerformanceWithUserProduct(ctx, accountKey, itemID, "")
}

// GetItemPerformanceWithUserProduct queries GET /item/{item_id}/performance and, when the listing
// is migrated to User Products and the item endpoint returns 400/404, falls back to the official
// GET /user-product/{user_product_id}/performance endpoint.
func (p *Provider) GetItemPerformanceWithUserProduct(ctx context.Context, accountKey, itemID, userProductID string) (*ItemPerformanceResult, error) {
	paths := []string{"/item/" + url.PathEscape(itemID) + "/performance"}
	if upID := strings.TrimSpace(userProductID); upID != "" {
		paths = append(paths, "/user-product/"+url.PathEscape(upID)+"/performance")
	}

	var lastErr error
	for idx, path := range paths {
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		if res.StatusCode == http.StatusNotFound {
			lastErr = nil
			continue
		}
		if res.StatusCode == http.StatusBadRequest && idx < len(paths)-1 {
			continue
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			var out ItemPerformanceResult
			if err := json.Unmarshal(res.RawBody, &out); err != nil {
				return nil, err
			}
			return &out, nil
		}
		lastErr = domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar qualidade (/performance) do anúncio '%s' (%s).", itemID, formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}
	return nil, lastErr
}

// GetPurchaseExperience calls GET /reputation/items/{id}/purchase_experience/integrators?locale=pt_BR
// (or the User Product endpoint when userProductID is available / item is migrated).
func (p *Provider) GetPurchaseExperience(ctx context.Context, accountKey, itemID, userProductID string) (*PurchaseExperienceResult, error) {
	paths := []string{"/reputation/items/" + url.PathEscape(itemID) + "/purchase_experience/integrators?locale=pt_BR"}
	if strings.TrimSpace(userProductID) != "" {
		// For User Products, try the UP endpoint first if available, then fallback to item endpoint.
		paths = []string{
			"/reputation/user_products/" + url.PathEscape(userProductID) + "/purchase_experience/integrators?locale=pt_BR",
			paths[0],
		}
	}

	var lastErr error
	for _, path := range paths {
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		if res.StatusCode == http.StatusNotFound {
			continue
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			var out PurchaseExperienceResult
			if err := json.Unmarshal(res.RawBody, &out); err == nil {
				return &out, nil
			}
		} else {
			lastErr = domain.NewUpstreamError(domain.MarketplaceMercadoLivre, res.StatusCode, "Falha ao consultar experiência de compra.", res.JSON)
		}
	}
	return nil, lastErr
}

const mlOrderDateLayout = "2006-01-02T15:04:05.000-00:00"

// SearchSellerOrders calls GET /orders/search?seller={user_id} with progressive fallback across
// supported Mercado Livre date filter formats and clear upstream diagnostics on 403/4xx.
// If a date-filtered query succeeds with 0 orders, it falls through to the unfiltered recent
// query (filtered locally) so quirky ML date filters never silently hide real sales.
func (p *Provider) SearchSellerOrders(ctx context.Context, accountKey, userID string, from, to time.Time, maxOrders int) ([]OrderRecord, int, error) {
	if maxOrders <= 0 {
		maxOrders = 250
	}
	const pageLimit = 50
	fromUTC := from.UTC()
	toUTC := to.UTC()
	queryFromUTC := fromUTC.Truncate(time.Hour)
	queryToUTC := toUTC.Truncate(time.Hour).Add(time.Hour)

	type queryStrategy struct {
		name        string
		localFilter bool
		build       func(limit, offset int) url.Values
	}

	strategies := []queryStrategy{
		{
			name: "date_created_ml_format",
			build: func(limit, offset int) url.Values {
				q := url.Values{}
				q.Set("seller", userID)
				q.Set("order.date_created.from", queryFromUTC.Format(mlOrderDateLayout))
				q.Set("order.date_created.to", queryToUTC.Format(mlOrderDateLayout))
				q.Set("sort", "date_desc")
				q.Set("limit", strconv.Itoa(limit))
				q.Set("offset", strconv.Itoa(offset))
				return q
			},
		},
		{
			name: "date_closed_from_ml_format",
			build: func(limit, offset int) url.Values {
				q := url.Values{}
				q.Set("seller", userID)
				q.Set("order.date_closed.from", queryFromUTC.Format(mlOrderDateLayout))
				q.Set("order.date_closed.to", queryToUTC.Format(mlOrderDateLayout))
				q.Set("sort", "date_desc")
				q.Set("limit", strconv.Itoa(limit))
				q.Set("offset", strconv.Itoa(offset))
				return q
			},
		},
		{
			name: "paid_date_closed_rfc3339",
			build: func(limit, offset int) url.Values {
				q := url.Values{}
				q.Set("seller", userID)
				q.Set("order.status", "paid")
				q.Set("order.date_closed.from", queryFromUTC.Format(time.RFC3339))
				q.Set("order.date_closed.to", queryToUTC.Format(time.RFC3339))
				q.Set("sort", "date_desc")
				q.Set("limit", strconv.Itoa(limit))
				q.Set("offset", strconv.Itoa(offset))
				return q
			},
		},
		{
			name:        "seller_recent_local_filter",
			localFilter: true,
			build: func(limit, offset int) url.Values {
				q := url.Values{}
				q.Set("seller", userID)
				q.Set("sort", "date_desc")
				q.Set("limit", strconv.Itoa(limit))
				q.Set("offset", strconv.Itoa(offset))
				return q
			},
		},
	}

	var lastErr error
	var emptySuccess bool
	for _, strat := range strategies {
		orders, total, statusCode, err := p.fetchSellerOrdersWithStrategy(ctx, accountKey, maxOrders, pageLimit, fromUTC, toUTC, strat.localFilter, strat.build)
		if err == nil {
			if len(orders) > 0 || strat.localFilter {
				return orders, total, nil
			}
			// Date-filtered strategy returned 200 OK with 0 orders: continue to verify
			// against fallback strategies (including local date filtering) before concluding 0 sales.
			emptySuccess = true
			continue
		}
		lastErr = err
		// Retry next strategy only on 400 Bad Request (parameter/date format mismatch).
		// On 401/403/5xx, stop immediately and surface the exact upstream error.
		if statusCode != http.StatusBadRequest {
			return orders, total, err
		}
	}
	if emptySuccess {
		return []OrderRecord{}, 0, nil
	}
	return nil, 0, lastErr
}

// GetShipmentSellerCost calls GET /shipments/{id}/costs with header x-format-new: true
// and returns the shipping cost paid by the seller.
func (p *Provider) GetShipmentSellerCost(ctx context.Context, accountKey string, shipmentID int64, sellerID string) (float64, error) {
	if shipmentID <= 0 {
		return 0, nil
	}
	path := fmt.Sprintf("/shipments/%d/costs", shipmentID)
	res, err := p.doJSONWithHeaders(ctx, accountKey, http.MethodGet, path, nil, map[string]string{
		"x-format-new": "true",
	})
	if err != nil {
		return 0, err
	}
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden {
		return 0, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return 0, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar custo de frete do envio %d (%s).", shipmentID, formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}
	var payload struct {
		Senders []struct {
			UserID int64   `json:"user_id"`
			Cost   float64 `json:"cost"`
		} `json:"senders"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return 0, err
	}
	wanted, _ := strconv.ParseInt(strings.TrimSpace(sellerID), 10, 64)
	total := 0.0
	for _, s := range payload.Senders {
		if wanted == 0 || s.UserID == wanted {
			total += s.Cost
		}
	}
	return total, nil
}

// GetOrderSellerDiscounts calls GET /orders/{id}/discounts and returns total seller-funded
// discount plus per-item breakdown.
func (p *Provider) GetOrderSellerDiscounts(ctx context.Context, accountKey string, orderID int64) (float64, map[string]float64, error) {
	if orderID <= 0 {
		return 0, nil, nil
	}
	path := fmt.Sprintf("/orders/%d/discounts", orderID)
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
	if err != nil {
		return 0, nil, err
	}
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden {
		return 0, nil, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return 0, nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar descontos do pedido %d.", orderID),
			res.JSON,
		)
	}
	var payload struct {
		Details []struct {
			Type  string `json:"type"`
			Items []struct {
				ID      string `json:"id"`
				Amounts struct {
					Seller float64 `json:"seller"`
				} `json:"amounts"`
			} `json:"items"`
		} `json:"details"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return 0, nil, err
	}
	byItem := make(map[string]float64)
	total := 0.0
	for _, d := range payload.Details {
		// Per official ML Orders API docs, price promotions (type="discount") are already
		// subtracted from order_items[].unit_price (gross_price = (unit_price + discounts.full) * qty).
		// Only count post-unit_price seller reductions (e.g. seller-funded coupons/cashbacks)
		// to prevent double-deducting item price discounts from NetRevenue.
		if strings.EqualFold(strings.TrimSpace(d.Type), "discount") {
			continue
		}
		for _, it := range d.Items {
			if it.Amounts.Seller <= 0 {
				continue
			}
			total += it.Amounts.Seller
			if it.ID != "" {
				byItem[it.ID] += it.Amounts.Seller
			}
		}
	}
	return total, byItem, nil
}

// EnrichOrdersFinancials enriches paid orders concurrently with seller shipping costs
// (/shipments/{id}/costs, deduplicated across pack orders sharing one shipment_id) and
// post-unit_price seller-funded discounts (/orders/{id}/discounts, skipping price promos
// already baked into order_items[].unit_price).
func (p *Provider) EnrichOrdersFinancials(ctx context.Context, accountKey, sellerID string, orders []OrderRecord) {
	if len(orders) == 0 {
		return
	}

	// Group paid order indices by unique shipment ID so pack orders sharing one shipment
	// are fetched once and never double-count shipping costs.
	shipmentToOrders := make(map[int64][]int)
	var uniqueShipments []int64
	var ordersNeedingDiscounts []int

	for i := range orders {
		st := strings.ToLower(strings.TrimSpace(orders[i].Status))
		if st == "cancelled" || st == "invalid" {
			continue
		}
		// Embedded order_items[].discounts reflect item-level price discounts that Mercado Livre
		// already deducted from order_items[].unit_price. Query /orders/{id}/discounts instead
		// to capture only post-unit_price seller-funded coupons/cashbacks without double-counting.
		orders[i].SellerDiscountTotal = 0
		orders[i].SellerDiscountByItem = nil
		if orders[i].ID > 0 && len(ordersNeedingDiscounts) < 250 {
			ordersNeedingDiscounts = append(ordersNeedingDiscounts, i)
		}

		if sid := orders[i].Shipping.ID; sid > 0 {
			if _, exists := shipmentToOrders[sid]; !exists && len(uniqueShipments) < 300 {
				uniqueShipments = append(uniqueShipments, sid)
			}
			shipmentToOrders[sid] = append(shipmentToOrders[sid], i)
		}
	}

	const maxWorkers = 5
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	shipmentCosts := make(map[int64]float64, len(uniqueShipments))

	for _, sid := range uniqueShipments {
		shipID := sid
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if cost, err := p.GetShipmentSellerCost(ctx, accountKey, shipID, sellerID); err == nil && cost > 0 {
				mu.Lock()
				shipmentCosts[shipID] = cost
				mu.Unlock()
			}
		}()
	}

	for _, idx := range ordersNeedingDiscounts {
		orderIdx := idx
		orderID := orders[orderIdx].ID
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if total, byItem, err := p.GetOrderSellerDiscounts(ctx, accountKey, orderID); err == nil && total > 0 {
				mu.Lock()
				orders[orderIdx].SellerDiscountTotal = total
				orders[orderIdx].SellerDiscountByItem = byItem
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	// Allocate each unique shipment's seller cost across the order(s) sharing that shipment_id
	// proportionally to order gross amount.
	for sid, idxs := range shipmentToOrders {
		shipCost := shipmentCosts[sid]
		if shipCost <= 0 || len(idxs) == 0 {
			continue
		}
		if len(idxs) == 1 {
			orders[idxs[0]].SellerShippingCost = shipCost
			continue
		}
		sumGross := 0.0
		orderGross := make([]float64, len(idxs))
		for k, idx := range idxs {
			g := orderGrossValue(orders[idx])
			orderGross[k] = g
			sumGross += g
		}
		for k, idx := range idxs {
			if sumGross > 0 {
				orders[idx].SellerShippingCost = shipCost * (orderGross[k] / sumGross)
			} else {
				orders[idx].SellerShippingCost = shipCost / float64(len(idxs))
			}
		}
	}
}

func orderGrossValue(o OrderRecord) float64 {
	sum := 0.0
	for _, oi := range o.OrderItems {
		qty := oi.Quantity
		if qty <= 0 {
			qty = 1
		}
		up := oi.UnitPrice
		if up <= 0 {
			up = oi.FullUnitPrice
		}
		sum += up * float64(qty)
	}
	if sum > 0 {
		return sum
	}
	if o.PaidAmount > 0 {
		return o.PaidAmount
	}
	return o.TotalAmount
}

func (p *Provider) fetchSellerOrdersWithStrategy(
	ctx context.Context,
	accountKey string,
	maxOrders int,
	pageLimit int,
	fromUTC time.Time,
	toUTC time.Time,
	localFilter bool,
	buildQuery func(limit, offset int) url.Values,
) ([]OrderRecord, int, int, error) {
	offset := 0
	total := 0
	orders := make([]OrderRecord, 0, min(maxOrders, 100))

	for len(orders) < maxOrders {
		limit := pageLimit
		if rem := maxOrders - len(orders); rem < limit {
			limit = rem
		}
		q := buildQuery(limit, offset)

		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/orders/search?"+q.Encode(), nil)
		if err != nil {
			return orders, total, 0, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return orders, total, res.StatusCode, domain.NewUpstreamError(
				domain.MarketplaceMercadoLivre,
				res.StatusCode,
				fmt.Sprintf("Falha ao consultar pedidos da loja (/orders/search — %s).", formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
				res.JSON,
			)
		}

		var page struct {
			Paging struct {
				Total  int `json:"total"`
				Limit  int `json:"limit"`
				Offset int `json:"offset"`
			} `json:"paging"`
			Results []OrderRecord `json:"results"`
		}
		if err := json.Unmarshal(res.RawBody, &page); err != nil {
			return orders, total, res.StatusCode, fmt.Errorf("decode ML orders search: %w", err)
		}

		if localFilter {
			reachedOlder := false
			for _, ord := range page.Results {
				tsStr := firstNonEmpty(ord.DateCreated, ord.DateClosed)
				if ts, ok := parseMLTime(tsStr); ok {
					if ts.After(toUTC) {
						continue
					}
					if ts.Before(fromUTC) {
						reachedOlder = true
						continue
					}
				}
				orders = append(orders, ord)
			}
			total = len(orders)
			if reachedOlder || len(page.Results) < limit {
				break
			}
		} else {
			filteredOut := 0
			for _, ord := range page.Results {
				tsStr := firstNonEmpty(ord.DateCreated, ord.DateClosed)
				if ts, ok := parseMLTime(tsStr); ok {
					if ts.After(toUTC) || ts.Before(fromUTC) {
						filteredOut++
						continue
					}
				}
				orders = append(orders, ord)
			}
			if filteredOut == 0 {
				total = page.Paging.Total
			} else {
				total = len(orders)
			}
			if len(page.Results) < limit || offset+len(page.Results) >= page.Paging.Total {
				break
			}
		}
		offset += len(page.Results)
	}
	return orders, total, http.StatusOK, nil
}

// DiagnoseAppPermissions queries Mercado Livre's official /applications/{app_id},
// /users/{user_id}/applications, and (when owner_id is exposed) /users/{owner_id}
// to identify which account owns the OAuth app, its origin (ML vs MP), and exact
// granted scopes when /orders/search returns HTTP 403 PolicyAgent.
// It never exposes tokens, secrets, emails, or personal buyer/seller PII.
func (p *Provider) DiagnoseAppPermissions(ctx context.Context, accountKey, userID string) string {
	appID := strings.TrimSpace(p.cfg.ClientID)
	parts := make([]string, 0, 8)
	if appID != "" {
		parts = append(parts, "App ID: "+appID)
	}

	var ownerID string
	var appScopes []string
	var grantScopes []string
	var origin string

	if appID != "" {
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/applications/"+url.PathEscape(appID), nil)
		if err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
			if m, ok := res.JSON.(map[string]any); ok {
				name := firstNonEmpty(asString(m["name"]), asString(m["short_name"]))
				if name != "" {
					parts = append(parts, fmt.Sprintf("Nome: %q", name))
				}
				origin = strings.TrimSpace(asString(m["origin"]))
				if origin != "" {
					parts = append(parts, "Origem: "+origin)
				}
				if active, ok := m["active"].(bool); ok && !active {
					parts = append(parts, "Status: INATIVO")
				}
				if cert := strings.TrimSpace(asString(m["certification_status"])); cert != "" {
					parts = append(parts, "Certificação: "+cert)
				}
				ownerID = firstNonEmpty(idString(m["owner_id"]), idString(m["user_id"]))
				if rawScopes, ok := m["scopes"].([]any); ok {
					for _, s := range rawScopes {
						if sv := strings.TrimSpace(asString(s)); sv != "" {
							appScopes = append(appScopes, sv)
						}
					}
				}
			}
		} else if res != nil {
			parts = append(parts, fmt.Sprintf("/applications/%s retornou HTTP %d", appID, res.StatusCode))
		}
	}

	if strings.TrimSpace(userID) != "" {
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/users/"+url.PathEscape(strings.TrimSpace(userID))+"/applications", nil)
		if err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
			if arr, ok := res.JSON.([]any); ok {
				for _, entry := range arr {
					m, ok := entry.(map[string]any)
					if !ok {
						continue
					}
					entryAppID := idString(m["app_id"])
					if appID != "" && entryAppID != appID {
						continue
					}
					if rawScopes, ok := m["scopes"].([]any); ok {
						for _, s := range rawScopes {
							if sv := strings.TrimSpace(asString(s)); sv != "" {
								grantScopes = append(grantScopes, sv)
							}
						}
					}
					if created := strings.TrimSpace(asString(m["date_created"])); created != "" {
						parts = append(parts, "Autorizado em: "+created)
					}
				}
			}
		} else if res != nil {
			parts = append(parts, fmt.Sprintf("/users/%s/applications retornou HTTP %d", userID, res.StatusCode))
		}
	}

	if ownerID != "" {
		ownerDesc := "User ID " + ownerID
		if ownerID == strings.TrimSpace(userID) {
			ownerDesc += " (mesma conta conectada)"
		} else if uRes, uErr := p.doJSON(ctx, accountKey, http.MethodGet, "/users/"+url.PathEscape(ownerID), nil); uErr == nil && uRes != nil && uRes.StatusCode >= 200 && uRes.StatusCode < 300 {
			if um, ok := uRes.JSON.(map[string]any); ok {
				if nick := strings.TrimSpace(asString(um["nickname"])); nick != "" {
					ownerDesc = fmt.Sprintf("%s (User ID %s)", nick, ownerID)
				}
			}
		}
		parts = append(parts, "Conta dona do app: "+ownerDesc)
	}

	allScopes := grantScopes
	if len(allScopes) == 0 {
		allScopes = appScopes
	}
	if len(allScopes) > 0 {
		parts = append(parts, "Escopos: ["+strings.Join(allScopes, ", ")+"]")
	} else {
		parts = append(parts, "Escopos: não retornados pela API")
	}

	hasMPScope := false
	for _, sc := range append(append([]string{}, appScopes...), grantScopes...) {
		if strings.HasPrefix(strings.ToLower(sc), "urn:mp:") {
			hasMPScope = true
			break
		}
	}
	if hasMPScope {
		parts = append(parts, "ALERTA: escopos urn:mp:* (Mercado Pago) presentes no app MeLi")
	}
	if strings.EqualFold(origin, "MP") {
		parts = append(parts, "ALERTA: app registrado com origem MP (Mercado Pago) em vez de ML")
	}

	return strings.Join(parts, " | ")
}

type billingDetailRow struct {
	ChargeInfo struct {
		CreationDateTime     string  `json:"creation_date_time"`
		DetailID             int64   `json:"detail_id"`
		TransactionDetail    string  `json:"transaction_detail"`
		DebitedFromOperation string  `json:"debited_from_operation"`
		Status               string  `json:"status"`
		ChargeBonifiedID     any     `json:"charge_bonified_id"`
		DetailAmount         float64 `json:"detail_amount"`
		DetailType           string  `json:"detail_type"`
		DetailSubType        string  `json:"detail_sub_type"`
	} `json:"charge_info"`
	SalesInfo []struct {
		OrderID           int64   `json:"order_id"`
		SaleDateTime      string  `json:"sale_date_time"`
		TransactionAmount float64 `json:"transaction_amount"`
		SaleFee           *struct {
			Gross    float64 `json:"gross"`
			Net      float64 `json:"net"`
			Rebate   float64 `json:"rebate"`
			Discount float64 `json:"discount"`
		} `json:"sale_fee"`
	} `json:"sales_info"`
	ShippingInfo *struct {
		ShippingID any     `json:"shipping_id"`
		PackID     any     `json:"pack_id"`
		Cost       float64 `json:"receiver_shipping_cost"`
	} `json:"shipping_info"`
	ItemsInfo []struct {
		ItemID     any     `json:"item_id"`
		ItemTitle  string  `json:"item_title"`
		ItemType   string  `json:"item_type"`
		ItemAmount int     `json:"item_amount"`
		ItemPrice  float64 `json:"item_price"`
		OrderID    int64   `json:"order_id"`
	} `json:"items_info"`
	DocumentInfo *struct {
		DocumentID any `json:"document_id"`
	} `json:"document_info"`
	MarketplaceInfo *struct {
		Marketplace string `json:"marketplace"`
	} `json:"marketplace_info"`
	CurrencyInfo *struct {
		CurrencyID string `json:"currency_id"`
	} `json:"currency_info"`
}

type billingPeriodMeta struct {
	Key            string
	DateFrom       string
	DateTo         string
	ExpirationDate string
	Status         string
	Amount         float64
	UnpaidAmount   float64
}

type billingOrdersFetchResult struct {
	Orders           []OrderRecord
	RowsByPeriod     map[string][]billingDetailRow
	FailedPeriods    []string
	TruncatedPeriods []string
}

// Package-level mutex + timestamp ensures Mercado Livre /billing API calls never collide
// concurrently (ML applies strict preventive HTTP 429 IP rate limiting on /billing endpoints),
// and lightweight TTL caches follow ML's official recommendation to cache closed billing cycles.
var (
	billingRequestMu     sync.Mutex
	lastBillingReqAt     time.Time
	billingCooldownUntil = make(map[string]time.Time)

	billingCacheMu      sync.RWMutex
	billingPeriodsCache = make(map[string]cachedBillingPeriods)
	billingDetailsCache = make(map[string]cachedBillingDetails)
	billingSummaryCache = make(map[string]cachedBillingPeriodSummary)
)

type cachedBillingPeriods struct {
	periods   []billingPeriodMeta
	expiresAt time.Time
}

type cachedBillingDetails struct {
	rows      []billingDetailRow
	expiresAt time.Time
}

type cachedBillingPeriodSummary struct {
	summary   domain.BillingPeriodSummary
	expiresAt time.Time
}

func billingCacheTTL(periodStatus string) time.Duration {
	if strings.EqualFold(strings.TrimSpace(periodStatus), "CLOSED") {
		return 2 * time.Hour
	}
	return 3 * time.Minute
}

func billingDBCacheTTL(periodStatus string) time.Duration {
	if strings.EqualFold(strings.TrimSpace(periodStatus), "CLOSED") {
		return 30 * 24 * time.Hour
	}
	return 15 * time.Minute
}

func (p *Provider) billingCacheStore() (domain.BillingCacheStore, bool) {
	if p == nil || p.store == nil || isLocalTestBaseURL(p.cfg.APIBaseURL) {
		return nil, false
	}
	cs, ok := p.store.(domain.BillingCacheStore)
	return cs, ok
}

func (p *Provider) billingCachePrefix(accountKey string) string {
	return strings.TrimSpace(p.cfg.APIBaseURL) + "|" + strings.TrimSpace(accountKey)
}

func (p *Provider) getCachedBillingPeriods(ctx context.Context, accountKey string) ([]billingPeriodMeta, bool) {
	key := p.billingCachePrefix(accountKey)
	billingCacheMu.RLock()
	entry, ok := billingPeriodsCache[key]
	billingCacheMu.RUnlock()
	if ok && !time.Now().After(entry.expiresAt) {
		cp := make([]billingPeriodMeta, len(entry.periods))
		copy(cp, entry.periods)
		return cp, true
	}
	if cs, ok := p.billingCacheStore(); ok {
		if raw, hit := cs.GetBillingCache(ctx, domain.MarketplaceMercadoLivre, "periods:ML:BILL"); hit {
			var decoded []billingPeriodMeta
			if json.Unmarshal(raw, &decoded) == nil && len(decoded) > 0 {
				billingCacheMu.Lock()
				billingPeriodsCache[key] = cachedBillingPeriods{
					periods:   decoded,
					expiresAt: time.Now().Add(10 * time.Minute),
				}
				billingCacheMu.Unlock()
				cp := make([]billingPeriodMeta, len(decoded))
				copy(cp, decoded)
				return cp, true
			}
		}
	}
	return nil, false
}

func (p *Provider) setCachedBillingPeriods(ctx context.Context, accountKey string, periods []billingPeriodMeta) {
	if len(periods) == 0 {
		return
	}
	cp := make([]billingPeriodMeta, len(periods))
	copy(cp, periods)
	key := p.billingCachePrefix(accountKey)
	billingCacheMu.Lock()
	if len(billingPeriodsCache) > 200 {
		now := time.Now()
		for k, v := range billingPeriodsCache {
			if now.After(v.expiresAt) {
				delete(billingPeriodsCache, k)
			}
		}
	}
	billingPeriodsCache[key] = cachedBillingPeriods{
		periods:   cp,
		expiresAt: time.Now().Add(10 * time.Minute),
	}
	billingCacheMu.Unlock()
	if cs, ok := p.billingCacheStore(); ok {
		if raw, err := json.Marshal(cp); err == nil {
			cs.SetBillingCache(ctx, domain.MarketplaceMercadoLivre, "periods:ML:BILL", raw, 6*time.Hour)
		}
	}
}

func (p *Provider) getCachedBillingDetails(ctx context.Context, accountKey, periodKey, docType string) ([]billingDetailRow, bool) {
	key := p.billingCachePrefix(accountKey) + "|" + periodKey + "|" + docType
	billingCacheMu.RLock()
	entry, ok := billingDetailsCache[key]
	billingCacheMu.RUnlock()
	if ok && !time.Now().After(entry.expiresAt) {
		cp := make([]billingDetailRow, len(entry.rows))
		copy(cp, entry.rows)
		return cp, true
	}
	if cs, ok := p.billingCacheStore(); ok {
		dbKey := fmt.Sprintf("details:%s:%s", periodKey, docType)
		if raw, hit := cs.GetBillingCache(ctx, domain.MarketplaceMercadoLivre, dbKey); hit {
			var decoded []billingDetailRow
			if json.Unmarshal(raw, &decoded) == nil {
				billingCacheMu.Lock()
				billingDetailsCache[key] = cachedBillingDetails{
					rows:      decoded,
					expiresAt: time.Now().Add(30 * time.Minute),
				}
				billingCacheMu.Unlock()
				cp := make([]billingDetailRow, len(decoded))
				copy(cp, decoded)
				return cp, true
			}
		}
	}
	return nil, false
}

func (p *Provider) setCachedBillingDetails(ctx context.Context, accountKey, periodKey, docType, periodStatus string, rows []billingDetailRow) {
	cp := make([]billingDetailRow, len(rows))
	copy(cp, rows)
	key := p.billingCachePrefix(accountKey) + "|" + periodKey + "|" + docType
	billingCacheMu.Lock()
	if len(billingDetailsCache) > 400 {
		now := time.Now()
		for k, v := range billingDetailsCache {
			if now.After(v.expiresAt) {
				delete(billingDetailsCache, k)
			}
		}
	}
	billingDetailsCache[key] = cachedBillingDetails{
		rows:      cp,
		expiresAt: time.Now().Add(billingCacheTTL(periodStatus)),
	}
	billingCacheMu.Unlock()
	if cs, ok := p.billingCacheStore(); ok {
		if raw, err := json.Marshal(cp); err == nil {
			dbKey := fmt.Sprintf("details:%s:%s", periodKey, docType)
			cs.SetBillingCache(ctx, domain.MarketplaceMercadoLivre, dbKey, raw, billingDBCacheTTL(periodStatus))
		}
	}
}

func (p *Provider) getCachedBillingSummary(ctx context.Context, accountKey, periodKey string) (domain.BillingPeriodSummary, bool) {
	key := p.billingCachePrefix(accountKey) + "|" + periodKey
	billingCacheMu.RLock()
	entry, ok := billingSummaryCache[key]
	billingCacheMu.RUnlock()
	if ok && !time.Now().After(entry.expiresAt) {
		cp := entry.summary
		if len(entry.summary.ChargeBreakdown) > 0 {
			cp.ChargeBreakdown = make([]domain.BillingChargeGroup, len(entry.summary.ChargeBreakdown))
			copy(cp.ChargeBreakdown, entry.summary.ChargeBreakdown)
		}
		return cp, true
	}
	if cs, ok := p.billingCacheStore(); ok {
		dbKey := fmt.Sprintf("summary:%s", periodKey)
		if raw, hit := cs.GetBillingCache(ctx, domain.MarketplaceMercadoLivre, dbKey); hit {
			var decoded domain.BillingPeriodSummary
			if json.Unmarshal(raw, &decoded) == nil && decoded.Key != "" {
				billingCacheMu.Lock()
				billingSummaryCache[key] = cachedBillingPeriodSummary{
					summary:   decoded,
					expiresAt: time.Now().Add(30 * time.Minute),
				}
				billingCacheMu.Unlock()
				return decoded, true
			}
		}
	}
	return domain.BillingPeriodSummary{}, false
}

func (p *Provider) setCachedBillingSummary(ctx context.Context, accountKey, periodKey, periodStatus string, summary domain.BillingPeriodSummary) {
	cp := summary
	if len(summary.ChargeBreakdown) > 0 {
		cp.ChargeBreakdown = make([]domain.BillingChargeGroup, len(summary.ChargeBreakdown))
		copy(cp.ChargeBreakdown, summary.ChargeBreakdown)
	}
	key := p.billingCachePrefix(accountKey) + "|" + periodKey
	billingCacheMu.Lock()
	if len(billingSummaryCache) > 400 {
		now := time.Now()
		for k, v := range billingSummaryCache {
			if now.After(v.expiresAt) {
				delete(billingSummaryCache, k)
			}
		}
	}
	billingSummaryCache[key] = cachedBillingPeriodSummary{
		summary:   cp,
		expiresAt: time.Now().Add(billingCacheTTL(periodStatus)),
	}
	billingCacheMu.Unlock()
	if cs, ok := p.billingCacheStore(); ok {
		if raw, err := json.Marshal(cp); err == nil {
			dbKey := fmt.Sprintf("summary:%s", periodKey)
			cs.SetBillingCache(ctx, domain.MarketplaceMercadoLivre, dbKey, raw, billingDBCacheTTL(periodStatus))
		}
	}
}

func isLocalTestBaseURL(rawURL string) bool {
	u := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(u, "http://127.0.0.1") ||
		strings.HasPrefix(u, "http://localhost") ||
		strings.HasPrefix(u, "http://[::1]")
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func parseRetryAfterDelay(raw string, fallback time.Duration) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		d := time.Duration(secs) * time.Second
		if d > 16*time.Second {
			return 16 * time.Second
		}
		if d < 5*time.Second {
			return 5 * time.Second
		}
		return d
	}
	return fallback
}

func (p *Provider) isBillingRateLimited(accountKey string) bool {
	key := p.billingCachePrefix(accountKey)
	billingRequestMu.Lock()
	until, ok := billingCooldownUntil[key]
	if ok && !time.Now().Before(until) {
		delete(billingCooldownUntil, key)
		ok = false
	}
	billingRequestMu.Unlock()
	return ok
}

func (p *Provider) setBillingCooldown(accountKey string, d time.Duration) {
	if d <= 0 {
		return
	}
	key := p.billingCachePrefix(accountKey)
	billingRequestMu.Lock()
	if len(billingCooldownUntil) > 200 {
		now := time.Now()
		for k, v := range billingCooldownUntil {
			if !now.Before(v) {
				delete(billingCooldownUntil, k)
			}
		}
	}
	billingCooldownUntil[key] = time.Now().Add(d)
	billingRequestMu.Unlock()
}

// doBillingJSON executes a serialized Mercado Livre /billing request with gentle inter-request
// pacing, bounded retry on transient 429/206/5xx, and a fast-fail cooldown circuit breaker when
// ML's strict 5 req/min IP quota is exhausted.
func (p *Provider) doBillingJSON(ctx context.Context, accountKey, path string) (*APIResponse, error) {
	return p.doBillingJSONWithRetry(ctx, accountKey, path, true)
}

func (p *Provider) doBillingJSONWithRetry(ctx context.Context, accountKey, path string, allowRetry429 bool) (*APIResponse, error) {
	if p.isBillingRateLimited(accountKey) {
		raw := []byte(`{"message":"Rate limit cooldown active for /billing (5 requests per minute)"}`)
		var parsed any
		_ = json.Unmarshal(raw, &parsed)
		return &APIResponse{
			StatusCode: http.StatusTooManyRequests,
			RawBody:    raw,
			JSON:       parsed,
		}, nil
	}

	localTest := isLocalTestBaseURL(p.cfg.APIBaseURL)
	minSpacing := 300 * time.Millisecond
	backoffs := []time.Duration{650 * time.Millisecond, 1500 * time.Millisecond}
	retry429Delay := 13 * time.Second
	max429Retries := 2
	cooldownDur := 20 * time.Second
	if localTest {
		minSpacing = 0
		backoffs = []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
		retry429Delay = 10 * time.Millisecond
		max429Retries = 1
		cooldownDur = 150 * time.Millisecond
	}

	var lastRes *APIResponse
	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		billingRequestMu.Lock()
		if minSpacing > 0 && !lastBillingReqAt.IsZero() {
			if wait := minSpacing - time.Since(lastBillingReqAt); wait > 0 {
				billingRequestMu.Unlock()
				if err := sleepWithContext(ctx, wait); err != nil {
					return nil, err
				}
				billingRequestMu.Lock()
			}
		}
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
		lastBillingReqAt = time.Now()
		billingRequestMu.Unlock()

		if err != nil {
			lastErr = err
			if attempt < len(backoffs) {
				if sleepErr := sleepWithContext(ctx, backoffs[attempt]); sleepErr != nil {
					return nil, sleepErr
				}
				continue
			}
			return nil, lastErr
		}
		lastRes = res

		// ML /billing enforces a strict 5 requests/minute token bucket (~1 token every 12s).
		// When cold-loading closed cycles (which are persisted in PostgreSQL for 30 days once
		// fetched), wait ~13s for the next slot to replenish rather than retrying after 1s and
		// immediately tripping the circuit breaker.
		if res.StatusCode == http.StatusTooManyRequests {
			if !allowRetry429 || attempt >= max429Retries {
				p.setBillingCooldown(accountKey, cooldownDur)
				if !localTest {
					log.Printf("ml_billing_rate_limited: path=%s cooldown=%s", path, cooldownDur)
				}
				return res, nil
			}
			delay := retry429Delay
			if !localTest {
				delay = parseRetryAfterDelay(res.RetryAfter, delay)
			}
			if !localTest {
				log.Printf("ml_billing_retry: path=%s status=429 attempt=%d wait=%s", path, attempt+1, delay)
			}
			if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
				return nil, sleepErr
			}
			continue
		}

		isPartial206 := res.StatusCode == http.StatusPartialContent
		retryable := res.StatusCode == http.StatusBadGateway ||
			res.StatusCode == http.StatusServiceUnavailable ||
			res.StatusCode == http.StatusGatewayTimeout ||
			(isPartial206 && attempt < 2)
		if !retryable || attempt == len(backoffs) {
			return res, nil
		}
		if !localTest {
			log.Printf("ml_billing_retry: path=%s status=%d attempt=%d", path, res.StatusCode, attempt+1)
		}
		if sleepErr := sleepWithContext(ctx, backoffs[attempt]); sleepErr != nil {
			return nil, sleepErr
		}
	}
	return lastRes, lastErr
}

// fetchBillingMonthlyPeriods fetches official monthly billing periods once via
// GET /billing/integration/monthly/periods?group=ML&document_type=BILL&limit=12&offset=0.
func (p *Provider) fetchBillingMonthlyPeriods(ctx context.Context, accountKey string) ([]billingPeriodMeta, error) {
	if cached, ok := p.getCachedBillingPeriods(ctx, accountKey); ok {
		return cached, nil
	}
	res, err := p.doBillingJSON(ctx, accountKey, "/billing/integration/monthly/periods?group=ML&document_type=BILL&limit=12&offset=0")
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao listar períodos de faturamento ML (%s).", formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}

	var payload struct {
		Results []struct {
			Key            string  `json:"key"`
			Amount         float64 `json:"amount"`
			UnpaidAmount   float64 `json:"unpaid_amount"`
			ExpirationDate string  `json:"expiration_date"`
			PeriodStatus   string  `json:"period_status"`
			Period         struct {
				DateFrom string `json:"date_from"`
				DateTo   string `json:"date_to"`
			} `json:"period"`
		} `json:"results"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return nil, fmt.Errorf("decode ML billing monthly periods: %w", err)
	}

	out := make([]billingPeriodMeta, 0, len(payload.Results))
	for _, r := range payload.Results {
		key := strings.TrimSpace(r.Key)
		if key == "" {
			continue
		}
		out = append(out, billingPeriodMeta{
			Key:            key,
			DateFrom:       strings.TrimSpace(r.Period.DateFrom),
			DateTo:         strings.TrimSpace(r.Period.DateTo),
			ExpirationDate: strings.TrimSpace(r.ExpirationDate),
			Status:         strings.TrimSpace(r.PeriodStatus),
			Amount:         r.Amount,
			UnpaidAmount:   r.UnpaidAmount,
		})
	}
	if res.StatusCode == http.StatusOK && len(out) > 0 {
		p.setCachedBillingPeriods(ctx, accountKey, out)
	}
	return out, nil
}

func selectOverlappingBillingPeriods(all []billingPeriodMeta, fromUTC, toUTC time.Time, maxPeriods int) []billingPeriodMeta {
	selected := make([]billingPeriodMeta, 0, len(all))
	for _, per := range all {
		if strings.TrimSpace(per.Key) == "" {
			continue
		}
		pFrom, ok1 := parseMLTime(per.DateFrom)
		pTo, ok2 := parseMLTime(per.DateTo)
		if ok1 && ok2 {
			// Add 24h buffer on DateTo because DateTo is YYYY-MM-DD (inclusive day).
			if pTo.Add(24*time.Hour).Before(fromUTC) || pFrom.After(toUTC.Add(24*time.Hour)) {
				continue
			}
		}
		selected = append(selected, per)
		if maxPeriods > 0 && len(selected) >= maxPeriods {
			break
		}
	}
	return selected
}

// SearchOrdersFromBillingPeriods reconstructs period orders, per-item quantities/revenues,
// ML sale fees (CV), and seller shipping costs (CXD/SHIPPING) from Mercado Livre's official
// Billing Integration API (/billing/integration/periods/key/{key}/group/ML/details).
// Used automatically as a fallback when /orders/search returns HTTP 403 PolicyAgent while
// the app has "Faturamento de uma venda" (urn:ml:mktp:invoices:/read-only) enabled.
func (p *Provider) SearchOrdersFromBillingPeriods(ctx context.Context, accountKey, siteID string, from, to time.Time) ([]OrderRecord, int, error) {
	res, err := p.searchOrdersFromBillingPeriodsWithMeta(ctx, accountKey, siteID, from, to, nil)
	if err != nil {
		return nil, 0, err
	}
	return res.Orders, len(res.Orders), nil
}

func (p *Provider) searchOrdersFromBillingPeriodsWithMeta(
	ctx context.Context,
	accountKey, siteID string,
	from, to time.Time,
	prefetched []billingPeriodMeta,
) (billingOrdersFetchResult, error) {
	out := billingOrdersFetchResult{
		RowsByPeriod: make(map[string][]billingDetailRow),
	}
	if strings.TrimSpace(siteID) == "" {
		siteID = "MLB"
	}
	fromUTC := from.UTC()
	toUTC := to.UTC()

	// 1. Discover official billing period keys overlapping [fromUTC, toUTC].
	periods := prefetched
	if len(periods) == 0 {
		if fetched, err := p.fetchBillingMonthlyPeriods(ctx, accountKey); err == nil {
			periods = fetched
		}
	}
	periodKeys, optionalKeys := resolveBillingPeriodKeysFromMeta(periods, fromUTC, toUTC)
	if len(periodKeys) == 0 {
		return out, fmt.Errorf("nenhum período de faturamento disponível no Mercado Livre")
	}

	periodStatusByKey := make(map[string]string, len(periods))
	periodAmountByKey := make(map[string]float64, len(periods))
	for _, pm := range periods {
		periodStatusByKey[pm.Key] = pm.Status
		periodAmountByKey[pm.Key] = pm.Amount
	}

	// 2. Fetch BILL details strictly sequentially per period using ML's recommended from_id
	// pagination + bounded retry + CLOSED cache. Because ML enforces a hard 5 requests/minute
	// quota on /billing and BILL details already include BONUS_ON_BILL / BONUS cancellation
	// markers (and for MLB mirror CREDIT_NOTE rows), only fall back to CREDIT_NOTE when BILL
	// transiently returns 0 rows on a period known to have billed charges.
	var allRows []billingDetailRow
	bonifiedDetailIDs := make(map[int64]bool)
	seenDetailIDs := make(map[int64]bool)
	periodSeenByKey := make(map[string]map[int64]bool, len(periodKeys))
	var creditNoteCandidates []string
	var firstErr error
	succeededPeriods := 0

	appendPeriodRows := func(key string, rows []billingDetailRow) {
		pSeen, ok := periodSeenByKey[key]
		if !ok {
			pSeen = make(map[int64]bool, len(rows))
			periodSeenByKey[key] = pSeen
		}
		for _, r := range rows {
			if r.ChargeInfo.DetailID > 0 {
				if !pSeen[r.ChargeInfo.DetailID] {
					pSeen[r.ChargeInfo.DetailID] = true
					out.RowsByPeriod[key] = append(out.RowsByPeriod[key], r)
				}
				if seenDetailIDs[r.ChargeInfo.DetailID] {
					continue
				}
				seenDetailIDs[r.ChargeInfo.DetailID] = true
			} else {
				out.RowsByPeriod[key] = append(out.RowsByPeriod[key], r)
			}
			allRows = append(allRows, r)
		}
	}

	// Pass 1: Fetch BILL for every overlapping period FIRST so optional CREDIT_NOTE calls
	// never exhaust ML's 5 req/min quota before closed months (e.g. Oct/Nov) finish loading.
	for _, key := range periodKeys {
		isOptional := optionalKeys[key]
		if isOptional && p.isBillingRateLimited(accountKey) {
			continue
		}
		periodStatus := periodStatusByKey[key]
		periodAmt, hasMeta := periodAmountByKey[key]
		// Skip CLOSED periods that ML's monthly summary already reports with 0 charges.
		if hasMeta && strings.EqualFold(periodStatus, "CLOSED") && periodAmt <= 0 {
			succeededPeriods++
			continue
		}
		expectRows := !isOptional && periodAmt > 0
		rows, truncated, err := p.fetchBillingPeriodDetailsWithOpts(ctx, accountKey, key, "BILL", periodStatus, expectRows, !isOptional)
		if len(rows) > 0 {
			appendPeriodRows(key, rows)
		}
		if err != nil {
			if isOptional {
				continue
			}
			if firstErr == nil {
				firstErr = err
			}
			out.FailedPeriods = append(out.FailedPeriods, key)
			continue
		}
		if truncated {
			out.TruncatedPeriods = append(out.TruncatedPeriods, key)
		}
		if !isOptional || len(rows) > 0 {
			succeededPeriods++
		}
		if !isOptional && len(rows) == 0 && expectRows {
			if strings.EqualFold(periodStatus, "CLOSED") && !p.isBillingRateLimited(accountKey) {
				if cnRows, _, cnErr := p.fetchBillingPeriodDetailsWithOpts(ctx, accountKey, key, "CREDIT_NOTE", periodStatus, false, false); cnErr == nil {
					for _, r := range cnRows {
						if bonID := int64Val(r.ChargeInfo.ChargeBonifiedID); bonID > 0 {
							bonifiedDetailIDs[bonID] = true
						}
					}
					appendPeriodRows(key, cnRows)
				}
			} else {
				creditNoteCandidates = append(creditNoteCandidates, key)
			}
		}
	}

	// Pass 2: Only after every BILL period has been fetched, probe CREDIT_NOTE for any billed
	// period whose BILL unexpectedly returned 0 rows (when rate-limit budget allows).
	for _, key := range creditNoteCandidates {
		if p.isBillingRateLimited(accountKey) {
			break
		}
		periodStatus := periodStatusByKey[key]
		if cnRows, _, cnErr := p.fetchBillingPeriodDetailsWithOpts(ctx, accountKey, key, "CREDIT_NOTE", periodStatus, false, false); cnErr == nil {
			for _, r := range cnRows {
				if bonID := int64Val(r.ChargeInfo.ChargeBonifiedID); bonID > 0 {
					bonifiedDetailIDs[bonID] = true
				}
			}
			appendPeriodRows(key, cnRows)
		}
	}

	if succeededPeriods == 0 && firstErr != nil {
		return out, firstErr
	}

	out.Orders = aggregateBillingDetailsToOrders(allRows, bonifiedDetailIDs, siteID, fromUTC, toUTC)
	return out, nil
}

func resolveBillingPeriodKeysFromMeta(periods []billingPeriodMeta, fromUTC, toUTC time.Time) ([]string, map[string]bool) {
	var keys []string
	seen := make(map[string]bool)
	optionalKeys := make(map[string]bool)
	addKey := func(k string, optional bool) {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		if optional {
			optionalKeys[k] = true
		}
		keys = append(keys, k)
	}

	overlapping := selectOverlappingBillingPeriods(periods, fromUTC, toUTC, 0)
	var latestEnd time.Time
	var latestKeyTime time.Time
	for _, per := range overlapping {
		addKey(per.Key, false)
		if pTo, ok := parseMLTime(per.DateTo); ok && pTo.After(latestEnd) {
			latestEnd = pTo
		}
		if kTime, ok := parseMLTime(per.Key); ok && kTime.After(latestKeyTime) {
			latestKeyTime = kTime
		}
	}

	// If the latest official billing cycle already closed before the requested end date
	// (e.g., closed on the 6th and the report reaches today, even on 90d/150d windows crossing 4+ cycles),
	// optionally probe the next monthly cycle key so recent sales are never silently dropped.
	// Because it is marked optional, the caller automatically skips it if ML's 5 req/min cooldown trips.
	if len(overlapping) > 0 && !latestEnd.IsZero() && !latestKeyTime.IsZero() {
		toFloor := time.Date(toUTC.Year(), toUTC.Month(), toUTC.Day(), 0, 0, 0, 0, time.UTC)
		if latestEnd.Before(toFloor) {
			nextKey := time.Date(latestKeyTime.Year(), latestKeyTime.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0).Format("2006-01-02")
			addKey(nextKey, true)
		}
	}

	// Fallback when /monthly/periods returned nothing: construct YYYY-MM-01 keys from fromUTC through toUTC + 1 month.
	if len(keys) == 0 {
		cur := time.Date(fromUTC.Year(), fromUTC.Month(), 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(toUTC.Year(), toUTC.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
		for !cur.After(end) && len(keys) < 7 {
			addKey(cur.Format("2006-01-02"), false)
			cur = cur.AddDate(0, 1, 0)
		}
	}
	return keys, optionalKeys
}

func (p *Provider) fetchBillingPeriodDetails(ctx context.Context, accountKey, periodKey, docType, periodStatus string) ([]billingDetailRow, bool, error) {
	return p.fetchBillingPeriodDetailsWithOpts(ctx, accountKey, periodKey, docType, periodStatus, false, true)
}

func (p *Provider) fetchBillingPeriodDetailsWithOpts(ctx context.Context, accountKey, periodKey, docType, periodStatus string, expectRows, allowRetry429 bool) ([]billingDetailRow, bool, error) {
	if cached, ok := p.getCachedBillingDetails(ctx, accountKey, periodKey, docType); ok {
		return cached, false, nil
	}

	const pageLimit = 1000
	const maxPages = 10
	var out []billingDetailRow
	var fromID int64
	useOffset := false
	offset := 0
	truncated := false
	partial206 := false
	lastTotal := 0
	pagesFetched := 0

	for pageNum := 0; pageNum < maxPages; pageNum++ {
		q := url.Values{}
		q.Set("document_type", docType)
		q.Set("limit", strconv.Itoa(pageLimit))
		if useOffset {
			q.Set("offset", strconv.Itoa(offset))
		} else {
			q.Set("from_id", strconv.FormatInt(fromID, 10))
		}
		q.Set("sort_by", "ID")
		q.Set("order_by", "ASC")

		path := fmt.Sprintf("/billing/integration/periods/key/%s/group/ML/details?%s", url.PathEscape(periodKey), q.Encode())
		res, err := p.doBillingJSONWithRetry(ctx, accountKey, path, allowRetry429)
		if err != nil {
			return out, truncated, err
		}
		if res.StatusCode == http.StatusNotFound {
			if !expectRows {
				p.setCachedBillingDetails(ctx, accountKey, periodKey, docType, periodStatus, nil)
			}
			return out, false, nil
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return out, truncated, domain.NewUpstreamError(
				domain.MarketplaceMercadoLivre,
				res.StatusCode,
				fmt.Sprintf("Falha ao consultar detalhes de faturamento (%s / %s — %s).", periodKey, docType, formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
				res.JSON,
			)
		}
		if res.StatusCode == http.StatusPartialContent {
			partial206 = true
		}

		var payload struct {
			LastID  int64              `json:"last_id"`
			Total   int                `json:"total"`
			Limit   int                `json:"limit"`
			Results []billingDetailRow `json:"results"`
		}
		if err := json.Unmarshal(res.RawBody, &payload); err != nil {
			return out, truncated, fmt.Errorf("decode ML billing details (%s): %w", periodKey, err)
		}
		pagesFetched++
		if payload.Total > lastTotal {
			lastTotal = payload.Total
		}
		if len(payload.Results) == 0 {
			break
		}
		out = append(out, payload.Results...)

		// Stop immediately when ML tells us total count and we already collected every row.
		if payload.Total > 0 && len(out) >= payload.Total {
			break
		}
		effectiveLimit := pageLimit
		if payload.Limit > 0 && payload.Limit < effectiveLimit {
			effectiveLimit = payload.Limit
		}
		moreByTotal := payload.Total > 0 && len(out) < payload.Total
		moreByFullPage := payload.Total == 0 && len(payload.Results) >= effectiveLimit
		if !moreByTotal && !moreByFullPage {
			break
		}
		if pageNum == maxPages-1 {
			truncated = true
			break
		}
		if !useOffset && payload.LastID > 0 && payload.LastID != fromID {
			fromID = payload.LastID
		} else if moreByTotal && len(out) < 10000 {
			useOffset = true
			offset = len(out)
		} else {
			break
		}
	}
	if !isLocalTestBaseURL(p.cfg.APIBaseURL) {
		log.Printf("ml_billing_details: period=%s doc=%s status=%s rows=%d total=%d pages=%d truncated=%v partial206=%v",
			periodKey, docType, periodStatus, len(out), lastTotal, pagesFetched, truncated, partial206)
	}
	if !truncated && !partial206 && (len(out) > 0 || !expectRows) {
		p.setCachedBillingDetails(ctx, accountKey, periodKey, docType, periodStatus, out)
	}
	return out, truncated, nil
}

func int64Val(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	default:
		return 0
	}
}

func normalizeBillingItemID(raw any, siteID string) string {
	s := strings.TrimSpace(idString(raw))
	if s == "" {
		return ""
	}
	upper := strings.ToUpper(s)
	allDigits := true
	for _, r := range upper {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	if allDigits && siteID != "" {
		return strings.ToUpper(strings.TrimSpace(siteID)) + upper
	}
	return upper
}

func aggregateBillingDetailsToOrders(rows []billingDetailRow, bonifiedDetailIDs map[int64]bool, siteID string, fromUTC, toUTC time.Time) []OrderRecord {
	type itemEntry struct {
		itemID        string
		title         string
		listingTypeID string
		qty           int
		unitPrice     float64
	}
	type orderAgg struct {
		orderID        int64
		saleDateStr    string
		saleTime       time.Time
		currencyID     string
		txAmount       float64
		saleFeeNetHint float64
		saleFeeTotal   float64
		shippingTotal  float64
		hasActiveCV    bool
		hasBonifiedCV  bool
		items          map[string]*itemEntry
		itemOrder      []string
	}

	byOrder := make(map[int64]*orderAgg)
	getOrder := func(oid int64) *orderAgg {
		agg, ok := byOrder[oid]
		if !ok {
			agg = &orderAgg{
				orderID:    oid,
				currencyID: "BRL",
				items:      make(map[string]*itemEntry),
			}
			byOrder[oid] = agg
		}
		return agg
	}

	for _, r := range rows {
		// Determine associated order IDs (a billing row may link to 1 order or multiple orders in sales_info).
		var orderIDs []int64
		seenOID := make(map[int64]bool)
		for _, si := range r.SalesInfo {
			if si.OrderID > 0 && !seenOID[si.OrderID] {
				seenOID[si.OrderID] = true
				orderIDs = append(orderIDs, si.OrderID)
			}
		}
		for _, ii := range r.ItemsInfo {
			if ii.OrderID > 0 && !seenOID[ii.OrderID] {
				seenOID[ii.OrderID] = true
				orderIDs = append(orderIDs, ii.OrderID)
			}
		}
		if len(orderIDs) == 0 {
			// Account-level charge not tied to an order (e.g. Product Ads / subscription)
			continue
		}

		// Populate order metadata (sale date, transaction amount, currency, items) once per order.
		for _, si := range r.SalesInfo {
			if si.OrderID <= 0 {
				continue
			}
			agg := getOrder(si.OrderID)
			if r.CurrencyInfo != nil && strings.TrimSpace(r.CurrencyInfo.CurrencyID) != "" {
				agg.currencyID = strings.TrimSpace(r.CurrencyInfo.CurrencyID)
			}
			if agg.saleDateStr == "" && strings.TrimSpace(si.SaleDateTime) != "" {
				agg.saleDateStr = strings.TrimSpace(si.SaleDateTime)
				if ts, ok := parseMLTime(agg.saleDateStr); ok {
					agg.saleTime = ts
				}
			}
			if si.TransactionAmount > agg.txAmount {
				agg.txAmount = si.TransactionAmount
			}
			if si.SaleFee != nil && si.SaleFee.Net > agg.saleFeeNetHint {
				agg.saleFeeNetHint = si.SaleFee.Net
			}
		}

		for _, ii := range r.ItemsInfo {
			oid := ii.OrderID
			if oid <= 0 && len(orderIDs) == 1 {
				oid = orderIDs[0]
			}
			if oid <= 0 {
				continue
			}
			agg := getOrder(oid)
			if agg.saleDateStr == "" && strings.TrimSpace(r.ChargeInfo.CreationDateTime) != "" {
				agg.saleDateStr = strings.TrimSpace(r.ChargeInfo.CreationDateTime)
				if ts, ok := parseMLTime(agg.saleDateStr); ok {
					agg.saleTime = ts
				}
			}
			itemID := normalizeBillingItemID(ii.ItemID, siteID)
			if itemID == "" {
				continue
			}
			if _, exists := agg.items[itemID]; !exists {
				qty := ii.ItemAmount
				if qty <= 0 {
					qty = 1
				}
				agg.items[itemID] = &itemEntry{
					itemID:        itemID,
					title:         strings.TrimSpace(ii.ItemTitle),
					listingTypeID: strings.TrimSpace(ii.ItemType),
					qty:           qty,
					unitPrice:     ii.ItemPrice,
				}
				agg.itemOrder = append(agg.itemOrder, itemID)
			}
		}

		// Skip buyer-paid financing surcharges not deducted from the seller.
		if strings.EqualFold(strings.TrimSpace(r.ChargeInfo.DebitedFromOperation), "NO") {
			continue
		}

		subType := strings.ToUpper(strings.TrimSpace(r.ChargeInfo.DetailSubType))
		detailType := strings.ToUpper(strings.TrimSpace(r.ChargeInfo.DetailType))
		status := strings.ToUpper(strings.TrimSpace(r.ChargeInfo.Status))
		txDetail := strings.ToLower(strings.TrimSpace(r.ChargeInfo.TransactionDetail))
		mp := ""
		if r.MarketplaceInfo != nil {
			mp = strings.ToUpper(strings.TrimSpace(r.MarketplaceInfo.Marketplace))
		}

		// Skip buyer-paid installment fee code explicitly.
		if subType == "CFONPN" || subType == "PADS" {
			continue
		}

		isShipping := mp == "SHIPPING" ||
			subType == "CXD" || subType == "CFLX" || subType == "CFL" || subType == "BXD" || subType == "BFLX" || subType == "CENV" ||
			strings.Contains(txDetail, "envio") || strings.Contains(txDetail, "envío") || strings.Contains(txDetail, "frete")

		isSaleFee := !isShipping && (subType == "CV" || subType == "BV" || subType == "CVG" || subType == "CVF" || subType == "CVC" || subType == "CF" || subType == "CCMP" ||
			mp == "CORE" || mp == "ML" || mp == "MP" ||
			strings.Contains(txDetail, "venda") || strings.Contains(txDetail, "vender") || strings.Contains(txDetail, "venta") ||
			strings.Contains(txDetail, "tarifa") || strings.Contains(txDetail, "comiss") || strings.Contains(txDetail, "custo fixo") || strings.Contains(txDetail, "taxa"))

		isBonifiedCharge := strings.HasPrefix(status, "BONUS_ON") || bonifiedDetailIDs[r.ChargeInfo.DetailID]
		amt := r.ChargeInfo.DetailAmount
		if amt < 0 {
			amt = -amt
		}

		// Prorate charge across associated orderIDs (almost always 1 order).
		share := 1.0 / float64(len(orderIDs))
		for _, oid := range orderIDs {
			agg := getOrder(oid)
			if agg.saleDateStr == "" && strings.TrimSpace(r.ChargeInfo.CreationDateTime) != "" {
				agg.saleDateStr = strings.TrimSpace(r.ChargeInfo.CreationDateTime)
				if ts, ok := parseMLTime(agg.saleDateStr); ok {
					agg.saleTime = ts
				}
			}

			if detailType == "BONUS" {
				if isShipping {
					agg.shippingTotal -= amt * share
				} else if isSaleFee {
					agg.saleFeeTotal -= amt * share
					agg.hasBonifiedCV = true
				}
				continue
			}

			if isBonifiedCharge {
				if isSaleFee {
					agg.hasBonifiedCV = true
				}
				continue
			}

			if isShipping {
				agg.shippingTotal += amt * share
			} else if isSaleFee {
				agg.saleFeeTotal += amt * share
				agg.hasActiveCV = true
			}
		}
	}

	out := make([]OrderRecord, 0, len(byOrder))
	for _, agg := range byOrder {
		// Filter strictly to the requested period window when timestamp is known.
		if !agg.saleTime.IsZero() {
			if agg.saleTime.Before(fromUTC) || agg.saleTime.After(toUTC) {
				continue
			}
		}

		if agg.saleFeeTotal < 0 {
			agg.saleFeeTotal = 0
		}
		if agg.shippingTotal < 0 {
			agg.shippingTotal = 0
		}
		if agg.saleFeeTotal == 0 && agg.saleFeeNetHint > 0 && !agg.hasBonifiedCV {
			agg.saleFeeTotal = agg.saleFeeNetHint
		}

		status := "paid"
		if agg.hasBonifiedCV && !agg.hasActiveCV && agg.saleFeeTotal == 0 {
			status = "cancelled"
		}

		// Compute total item gross to prorate order sale fee per item unit cleanly.
		itemsGross := 0.0
		for _, itemID := range agg.itemOrder {
			ie := agg.items[itemID]
			itemsGross += ie.unitPrice * float64(ie.qty)
		}
		orderTotal := agg.txAmount
		if orderTotal <= 0 {
			orderTotal = itemsGross
		}

		rec := OrderRecord{
			ID:                 agg.orderID,
			Status:             status,
			DateCreated:        agg.saleDateStr,
			DateClosed:         agg.saleDateStr,
			TotalAmount:        orderTotal,
			PaidAmount:         orderTotal,
			CurrencyID:         agg.currencyID,
			SellerShippingCost: agg.shippingTotal,
		}

		for _, itemID := range agg.itemOrder {
			ie := agg.items[itemID]
			up := ie.unitPrice
			if up <= 0 && len(agg.itemOrder) == 1 && orderTotal > 0 && ie.qty > 0 {
				up = orderTotal / float64(ie.qty)
			}
			lineGross := up * float64(ie.qty)
			share := 0.0
			if itemsGross > 0 {
				share = lineGross / itemsGross
			} else if len(agg.itemOrder) > 0 {
				share = 1.0 / float64(len(agg.itemOrder))
			}
			unitSaleFee := 0.0
			if ie.qty > 0 && agg.saleFeeTotal > 0 {
				unitSaleFee = (agg.saleFeeTotal * share) / float64(ie.qty)
			}

			var oi struct {
				Item struct {
					ID                string `json:"id"`
					Title             string `json:"title"`
					CategoryID        string `json:"category_id"`
					SellerCustomField string `json:"seller_custom_field"`
					SellerSKU         string `json:"seller_sku"`
				} `json:"item"`
				Quantity      int     `json:"quantity"`
				UnitPrice     float64 `json:"unit_price"`
				FullUnitPrice float64 `json:"full_unit_price"`
				GrossPrice    float64 `json:"gross_price"`
				SaleFee       float64 `json:"sale_fee"`
				ListingTypeID string  `json:"listing_type_id"`
				Discounts     []struct {
					Amounts struct {
						Full   float64 `json:"full"`
						Seller float64 `json:"seller"`
					} `json:"amounts"`
				} `json:"discounts"`
			}
			oi.Item.ID = ie.itemID
			oi.Item.Title = ie.title
			oi.Quantity = ie.qty
			oi.UnitPrice = up
			oi.SaleFee = unitSaleFee
			oi.ListingTypeID = ie.listingTypeID
			rec.OrderItems = append(rec.OrderItems, oi)
		}

		// If billing had a sale_fee on an order without items_info, still preserve total fee via Payments.
		if len(rec.OrderItems) == 0 && agg.saleFeeTotal > 0 {
			rec.Payments = append(rec.Payments, struct {
				Status            string  `json:"status"`
				TransactionAmount float64 `json:"transaction_amount"`
				TotalPaidAmount   float64 `json:"total_paid_amount"`
				MarketplaceFee    float64 `json:"marketplace_fee"`
				ShippingCost      float64 `json:"shipping_cost"`
				CouponAmount      float64 `json:"coupon_amount"`
			}{
				Status:            "approved",
				TransactionAmount: orderTotal,
				TotalPaidAmount:   orderTotal,
				MarketplaceFee:    agg.saleFeeTotal,
			})
		}

		out = append(out, rec)
	}
	return out
}

// SearchSellerQuestions calls GET /questions/search?seller_id={user_id}&api_version=4.
func (p *Provider) SearchSellerQuestions(ctx context.Context, accountKey, userID, status string, limit int) ([]QuestionRecord, int, error) {
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	q := url.Values{}
	q.Set("seller_id", userID)
	q.Set("api_version", "4")
	q.Set("sort_fields", "date_created")
	q.Set("sort_types", "DESC")
	q.Set("limit", strconv.Itoa(limit))
	if strings.TrimSpace(status) != "" {
		q.Set("status", strings.TrimSpace(status))
	}

	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/questions/search?"+q.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, 0, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			"Falha ao consultar perguntas dos compradores (/questions/search).",
			res.JSON,
		)
	}
	var payload struct {
		Total     int              `json:"total"`
		Questions []QuestionRecord `json:"questions"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return nil, 0, fmt.Errorf("decode ML questions search: %w", err)
	}
	return payload.Questions, payload.Total, nil
}
