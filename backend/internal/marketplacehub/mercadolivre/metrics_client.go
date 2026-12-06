package mercadolivre

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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

// OrderRecord captures the subset of fields from GET /orders/search needed for store analytics.
type OrderRecord struct {
	ID          int64   `json:"id"`
	Status      string  `json:"status"`
	DateCreated string  `json:"date_created"`
	DateClosed  string  `json:"date_closed"`
	TotalAmount float64 `json:"total_amount"`
	PaidAmount  float64 `json:"paid_amount"`
	CurrencyID  string  `json:"currency_id"`
	OrderItems  []struct {
		Item struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			CategoryID string `json:"category_id"`
		} `json:"item"`
		Quantity      int     `json:"quantity"`
		UnitPrice     float64 `json:"unit_price"`
		SaleFee       float64 `json:"sale_fee"`
		ListingTypeID string  `json:"listing_type_id"`
	} `json:"order_items"`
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
	var out UserVisitsWindowResult
	if lastDays < 1 {
		lastDays = 30
	}
	if lastDays > 150 {
		lastDays = 150
	}
	path := fmt.Sprintf("/users/%s/items_visits/time_window?last=%d&unit=day", url.PathEscape(userID), lastDays)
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

// GetItemVisitsRange calls GET /items/visits?ids={item_id}&date_from=YYYY-MM-DD&date_to=YYYY-MM-DD (1 item per call per ML docs).
func (p *Provider) GetItemVisitsRange(ctx context.Context, accountKey, itemID string, from, to time.Time) (int, error) {
	q := url.Values{}
	q.Set("ids", itemID)
	q.Set("date_from", from.UTC().Format("2006-01-02"))
	q.Set("date_to", to.UTC().Format("2006-01-02"))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/items/visits?"+q.Encode(), nil)
	if err != nil {
		return 0, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return 0, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar visitas do anúncio '%s'.", itemID),
			res.JSON,
		)
	}
	var payload struct {
		TotalVisits int `json:"total_visits"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return 0, err
	}
	return payload.TotalVisits, nil
}

// GetItemPerformance calls GET /item/{item_id}/performance (current quality API replacing discontinued /health).
func (p *Provider) GetItemPerformance(ctx context.Context, accountKey, itemID string) (*ItemPerformanceResult, error) {
	path := "/item/" + url.PathEscape(itemID) + "/performance"
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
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
			fmt.Sprintf("Falha ao consultar qualidade (/performance) do anúncio '%s'.", itemID),
			res.JSON,
		)
	}
	var out ItemPerformanceResult
	if err := json.Unmarshal(res.RawBody, &out); err != nil {
		return nil, err
	}
	return &out, nil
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

// SearchSellerOrders calls GET /orders/search?seller={user_id}&order.date_created.from=...&order.date_created.to=...
func (p *Provider) SearchSellerOrders(ctx context.Context, accountKey, userID string, from, to time.Time, maxOrders int) ([]OrderRecord, int, error) {
	if maxOrders <= 0 {
		maxOrders = 250
	}
	const pageLimit = 50
	offset := 0
	total := 0
	orders := make([]OrderRecord, 0, min(maxOrders, 100))

	for len(orders) < maxOrders {
		limit := pageLimit
		if rem := maxOrders - len(orders); rem < limit {
			limit = rem
		}
		q := url.Values{}
		q.Set("seller", userID)
		q.Set("order.date_created.from", from.UTC().Format("2006-01-02T15:04:05.000-00:00"))
		q.Set("order.date_created.to", to.UTC().Format("2006-01-02T15:04:05.000-00:00"))
		q.Set("sort", "date_desc")
		q.Set("limit", strconv.Itoa(limit))
		q.Set("offset", strconv.Itoa(offset))

		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/orders/search?"+q.Encode(), nil)
		if err != nil {
			return orders, total, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return orders, total, domain.NewUpstreamError(
				domain.MarketplaceMercadoLivre,
				res.StatusCode,
				"Falha ao consultar pedidos da loja (/orders/search).",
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
			return orders, total, fmt.Errorf("decode ML orders search: %w", err)
		}
		total = page.Paging.Total
		orders = append(orders, page.Results...)
		if len(page.Results) < limit || len(orders) >= total {
			break
		}
		offset += len(page.Results)
	}
	return orders, total, nil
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
