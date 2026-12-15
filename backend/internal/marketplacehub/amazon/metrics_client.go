package amazon

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// SellerParticipationInfo captures the seller's active marketplace participation from /sellers/v1/marketplaceParticipations.
type SellerParticipationInfo struct {
	MarketplaceID   string
	CountryCode     string
	CurrencyCode    string
	DomainName      string
	StoreName       string
	IsParticipating bool
	HasSuspended    bool
}

// AmazonOrder represents one order returned by GET /orders/v0/orders.
type AmazonOrder struct {
	AmazonOrderID          string
	OrderStatus            string
	PurchaseDate           time.Time
	FulfillmentChannel     string // MFN (FBM) or AFN (FBA)
	OrderTotalAmount       float64
	OrderTotalCurrency     string
	NumberOfItemsShipped   int
	NumberOfItemsUnshipped int
	Items                  []AmazonOrderItem
	FinancialsLoaded       bool
	SellerSaleFees         float64
	SellerShippingCost     float64
	SellerDiscountTotal    float64
	SellerNetProceeds      float64
}

// AmazonOrderItem represents one item line from GET /orders/v0/orders/{orderId}/orderItems.
type AmazonOrderItem struct {
	ASIN              string
	SellerSKU         string
	Title             string
	QuantityOrdered   int
	ItemPrice         float64
	Currency          string
	ShippingPrice     float64
	PromotionDiscount float64
}

// OrderFinancials aggregates Amazon Finances API costs for a single order.
type OrderFinancials struct {
	Loaded       bool
	SaleFees     float64
	ShippingCost float64
	Discounts    float64
	NetProceeds  float64
}

// SalesTrafficSummary holds optional Sales & Traffic report data (sessions, page views, buy box)
// when the tenant's SP-API app has the Brand Analytics role approved.
type SalesTrafficSummary struct {
	Loaded       bool
	TotalVisits  int
	DailyVisits  []domain.DailyVisitsPoint
	ByASINVisits map[string]int
}

// GetMarketplaceParticipations calls GET /sellers/v1/marketplaceParticipations.
func (p *Provider) GetMarketplaceParticipations(ctx context.Context, accountKey string) (SellerParticipationInfo, error) {
	var out SellerParticipationInfo
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/sellers/v1/marketplaceParticipations", nil, nil)
	if err != nil {
		return out, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return out, domain.NewUpstreamError(
			domain.MarketplaceAmazon,
			res.StatusCode,
			"Falha ao consultar dados da loja na Amazon (/sellers/v1/marketplaceParticipations).",
			res.JSON,
		)
	}

	var parsed struct {
		Payload []struct {
			Marketplace struct {
				ID                  string `json:"id"`
				CountryCode         string `json:"countryCode"`
				Name                string `json:"name"`
				DefaultCurrencyCode string `json:"defaultCurrencyCode"`
				DomainName          string `json:"domainName"`
			} `json:"marketplace"`
			StoreName     string `json:"storeName"`
			Participation struct {
				IsParticipating      bool `json:"isParticipating"`
				HasSuspendedListings bool `json:"hasSuspendedListings"`
			} `json:"participation"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
		return out, fmt.Errorf("decode amazon marketplaceParticipations: %w", err)
	}

	targetMP := p.resolveMarketplaceID()
	for _, entry := range parsed.Payload {
		if entry.Marketplace.ID == targetMP || out.MarketplaceID == "" {
			out = SellerParticipationInfo{
				MarketplaceID:   entry.Marketplace.ID,
				CountryCode:     entry.Marketplace.CountryCode,
				CurrencyCode:    entry.Marketplace.DefaultCurrencyCode,
				DomainName:      entry.Marketplace.DomainName,
				StoreName:       strings.TrimSpace(entry.StoreName),
				IsParticipating: entry.Participation.IsParticipating,
				HasSuspended:    entry.Participation.HasSuspendedListings,
			}
			if entry.Marketplace.ID == targetMP {
				break
			}
		}
	}
	return out, nil
}

// SearchListingsItems calls GET /listings/2021-08-01/items/{sellerId} with pageToken pagination.
func (p *Provider) SearchListingsItems(ctx context.Context, accountKey string, maxItems int) ([]map[string]any, int, error) {
	sellerID := p.resolveSellerID(ctx, accountKey)
	if sellerID == "" {
		return nil, 0, domain.NewBadRequest("AMAZON_NO_SELLER_ID", "Seller ID da Amazon não configurado para este tenant.", nil)
	}
	if maxItems <= 0 {
		maxItems = 50
	}
	if maxItems > 200 {
		maxItems = 200
	}

	marketplaceID := p.resolveMarketplaceID()
	apiPath := fmt.Sprintf("/listings/2021-08-01/items/%s", url.PathEscape(sellerID))

	out := make([]map[string]any, 0, min(maxItems, 40))
	totalCount := 0
	pageToken := ""
	const maxPages = 12

	for page := 0; page < maxPages && len(out) < maxItems; page++ {
		pageSize := 20
		if rem := maxItems - len(out); rem < pageSize {
			pageSize = rem
		}
		q := url.Values{}
		q.Set("marketplaceIds", marketplaceID)
		q.Set("includedData", "summaries,attributes,issues,offers,fulfillmentAvailability")
		q.Set("pageSize", strconv.Itoa(pageSize))
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}

		res, err := p.doJSON(ctx, accountKey, http.MethodGet, apiPath, q, nil)
		if err != nil {
			return out, totalCount, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return out, totalCount, domain.NewUpstreamError(
				domain.MarketplaceAmazon,
				res.StatusCode,
				"Falha ao listar anúncios da Amazon (/listings/2021-08-01/items).",
				res.JSON,
			)
		}

		root, _ := res.JSON.(map[string]any)
		if num := intVal(root["numberOfResults"]); num > totalCount {
			totalCount = num
		}
		itemsRaw, _ := root["items"].([]any)
		for _, entry := range itemsRaw {
			if m, ok := entry.(map[string]any); ok {
				out = append(out, m)
			}
		}

		nextToken := ""
		if pag, ok := root["pagination"].(map[string]any); ok {
			nextToken = strings.TrimSpace(asString(pag["nextToken"]))
		}
		if nextToken == "" || len(itemsRaw) == 0 {
			break
		}
		pageToken = nextToken
	}

	if totalCount < len(out) {
		totalCount = len(out)
	}
	if len(out) > maxItems {
		out = out[:maxItems]
	}
	return out, totalCount, nil
}

// GetOrdersRange calls GET /orders/v0/orders with NextToken pagination across the requested period.
func (p *Provider) GetOrdersRange(ctx context.Context, accountKey string, from, to time.Time, maxOrders int) ([]AmazonOrder, error) {
	if maxOrders <= 0 {
		maxOrders = 200
	}
	marketplaceID := p.resolveMarketplaceID()
	fromUTC := from.UTC()
	toUTC := to.UTC()
	createdAfter := fromUTC.Format(time.RFC3339)
	safeNow := time.Now().UTC().Add(-2 * time.Minute)
	createdBefore := ""
	if !toUTC.IsZero() && toUTC.Before(safeNow) {
		createdBefore = toUTC.Format(time.RFC3339)
	}

	out := make([]AmazonOrder, 0, min(maxOrders, 50))
	nextToken := ""
	const maxPages = 10

	for page := 0; page < maxPages && len(out) < maxOrders; page++ {
		q := url.Values{}
		if nextToken != "" {
			q.Set("NextToken", nextToken)
		} else {
			q.Set("MarketplaceIds", marketplaceID)
			q.Set("CreatedAfter", createdAfter)
			if createdBefore != "" {
				q.Set("CreatedBefore", createdBefore)
			}
			q.Set("MaxResultsPerPage", "100")
		}

		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/orders/v0/orders", q, nil)
		if err != nil {
			return out, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return out, domain.NewUpstreamError(
				domain.MarketplaceAmazon,
				res.StatusCode,
				"Falha ao listar pedidos na Amazon (/orders/v0/orders).",
				res.JSON,
			)
		}

		var parsed struct {
			Payload struct {
				NextToken string `json:"NextToken"`
				Orders    []struct {
					AmazonOrderID          string `json:"AmazonOrderId"`
					OrderStatus            string `json:"OrderStatus"`
					PurchaseDate           string `json:"PurchaseDate"`
					FulfillmentChannel     string `json:"FulfillmentChannel"`
					NumberOfItemsShipped   int    `json:"NumberOfItemsShipped"`
					NumberOfItemsUnshipped int    `json:"NumberOfItemsUnshipped"`
					OrderTotal             struct {
						CurrencyCode string `json:"CurrencyCode"`
						Amount       string `json:"Amount"`
					} `json:"OrderTotal"`
				} `json:"Orders"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
			return out, fmt.Errorf("decode amazon orders: %w", err)
		}

		for _, raw := range parsed.Payload.Orders {
			if strings.TrimSpace(raw.AmazonOrderID) == "" {
				continue
			}
			purchasedAt, _ := time.Parse(time.RFC3339, raw.PurchaseDate)
			if !purchasedAt.IsZero() {
				if purchasedAt.Before(fromUTC) || (!toUTC.IsZero() && purchasedAt.After(toUTC)) {
					continue
				}
			}
			amt, _ := strconv.ParseFloat(strings.TrimSpace(raw.OrderTotal.Amount), 64)
			out = append(out, AmazonOrder{
				AmazonOrderID:          strings.TrimSpace(raw.AmazonOrderID),
				OrderStatus:            strings.TrimSpace(raw.OrderStatus),
				PurchaseDate:           purchasedAt,
				FulfillmentChannel:     strings.TrimSpace(raw.FulfillmentChannel),
				OrderTotalAmount:       amt,
				OrderTotalCurrency:     firstNonEmpty(raw.OrderTotal.CurrencyCode, "BRL"),
				NumberOfItemsShipped:   raw.NumberOfItemsShipped,
				NumberOfItemsUnshipped: raw.NumberOfItemsUnshipped,
			})
			if len(out) >= maxOrders {
				break
			}
		}

		nextToken = strings.TrimSpace(parsed.Payload.NextToken)
		if nextToken == "" || len(parsed.Payload.Orders) == 0 {
			break
		}
	}

	return out, nil
}

// GetOrderItems calls GET /orders/v0/orders/{orderId}/orderItems.
func (p *Provider) GetOrderItems(ctx context.Context, accountKey, orderID string) ([]AmazonOrderItem, error) {
	if strings.TrimSpace(orderID) == "" {
		return nil, nil
	}
	apiPath := fmt.Sprintf("/orders/v0/orders/%s/orderItems", url.PathEscape(strings.TrimSpace(orderID)))
	out := make([]AmazonOrderItem, 0, 4)
	nextToken := ""

	for page := 0; page < 5; page++ {
		q := url.Values{}
		if nextToken != "" {
			q.Set("NextToken", nextToken)
		}
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, apiPath, q, nil)
		if err != nil {
			return out, err
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return out, domain.NewUpstreamError(
				domain.MarketplaceAmazon,
				res.StatusCode,
				fmt.Sprintf("Falha ao buscar itens do pedido Amazon %s.", orderID),
				res.JSON,
			)
		}

		var parsed struct {
			Payload struct {
				NextToken  string `json:"NextToken"`
				OrderItems []struct {
					ASIN            string `json:"ASIN"`
					SellerSKU       string `json:"SellerSKU"`
					Title           string `json:"Title"`
					QuantityOrdered int    `json:"QuantityOrdered"`
					ItemPrice       struct {
						CurrencyCode string `json:"CurrencyCode"`
						Amount       string `json:"Amount"`
					} `json:"ItemPrice"`
					ShippingPrice struct {
						Amount string `json:"Amount"`
					} `json:"ShippingPrice"`
					PromotionDiscount struct {
						Amount string `json:"Amount"`
					} `json:"PromotionDiscount"`
				} `json:"OrderItems"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
			return out, fmt.Errorf("decode amazon orderItems: %w", err)
		}

		for _, it := range parsed.Payload.OrderItems {
			priceAmt, _ := strconv.ParseFloat(strings.TrimSpace(it.ItemPrice.Amount), 64)
			shipAmt, _ := strconv.ParseFloat(strings.TrimSpace(it.ShippingPrice.Amount), 64)
			discAmt, _ := strconv.ParseFloat(strings.TrimSpace(it.PromotionDiscount.Amount), 64)
			out = append(out, AmazonOrderItem{
				ASIN:              strings.TrimSpace(it.ASIN),
				SellerSKU:         strings.TrimSpace(it.SellerSKU),
				Title:             strings.TrimSpace(it.Title),
				QuantityOrdered:   it.QuantityOrdered,
				ItemPrice:         priceAmt,
				Currency:          firstNonEmpty(it.ItemPrice.CurrencyCode, "BRL"),
				ShippingPrice:     shipAmt,
				PromotionDiscount: discAmt,
			})
		}

		nextToken = strings.TrimSpace(parsed.Payload.NextToken)
		if nextToken == "" || len(parsed.Payload.OrderItems) == 0 {
			break
		}
	}

	return out, nil
}

type amazonTxBreakdown struct {
	BreakdownType   string `json:"breakdownType"`
	BreakdownAmount struct {
		CurrencyCode   string  `json:"currencyCode"`
		CurrencyAmount float64 `json:"currencyAmount"`
	} `json:"breakdownAmount"`
	Breakdowns []amazonTxBreakdown `json:"breakdowns"`
}

func isAmazonShippingFee(name string) bool {
	ft := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(ft, "postage") ||
		strings.Contains(ft, "shipping") ||
		strings.Contains(ft, "easyship") ||
		strings.Contains(ft, "easy ship") ||
		strings.Contains(ft, "fba") ||
		strings.Contains(ft, "fulfillment") ||
		strings.Contains(ft, "transportation") ||
		strings.Contains(ft, "freight")
}

func isAmazonPromoFee(name string) bool {
	ft := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(ft, "promo") || strings.Contains(ft, "discount") || strings.Contains(ft, "coupon") || strings.Contains(ft, "rebate")
}

func applyHubTxBreakdowns(dst *OrderFinancials, nodes []amazonTxBreakdown, fallbackLabel string) bool {
	found := false
	for _, n := range nodes {
		bt := strings.ToLower(strings.TrimSpace(n.BreakdownType))
		switch bt {
		case "amazonfees":
			if len(n.Breakdowns) > 0 {
				for _, child := range n.Breakdowns {
					cost := -child.BreakdownAmount.CurrencyAmount
					if cost <= 0 {
						continue
					}
					found = true
					dst.Loaded = true
					if isAmazonShippingFee(child.BreakdownType + " " + fallbackLabel) {
						dst.ShippingCost += cost
					} else if isAmazonPromoFee(child.BreakdownType) {
						dst.Discounts += cost
					} else {
						dst.SaleFees += cost
					}
				}
			} else {
				cost := -n.BreakdownAmount.CurrencyAmount
				if cost > 0 {
					found = true
					dst.Loaded = true
					if isAmazonShippingFee(fallbackLabel) {
						dst.ShippingCost += cost
					} else {
						dst.SaleFees += cost
					}
				}
			}
		case "expenses", "sales":
			if applyHubTxBreakdowns(dst, n.Breakdowns, fallbackLabel) {
				found = true
			}
		default:
			if isAmazonPromoFee(bt) {
				cost := -n.BreakdownAmount.CurrencyAmount
				if cost > 0 {
					found = true
					dst.Loaded = true
					dst.Discounts += cost
				}
			} else if len(n.Breakdowns) > 0 {
				if applyHubTxBreakdowns(dst, n.Breakdowns, fallbackLabel) {
					found = true
				}
			}
		}
	}
	return found
}

// GetFinancialTransactionsRange calls GET /finances/2024-06-19/transactions for the period,
// returning both RELEASED (e.g. MFNPostageFee / Easy Ship) and DEFERRED (e.g. DD7 Commission)
// financial events aggregated per AmazonOrderId.
func (p *Provider) GetFinancialTransactionsRange(ctx context.Context, accountKey string, from, to time.Time) map[string]OrderFinancials {
	out := make(map[string]OrderFinancials)
	marketplaceID := p.resolveMarketplaceID()
	postedAfter := from.UTC().Format(time.RFC3339)
	postedBefore := ""
	safeNow := time.Now().UTC().Add(-2 * time.Minute)
	if !to.IsZero() {
		// Allow +14 days after the order end date so delayed settlement postings (DD7) are included.
		bufferedEnd := to.UTC().AddDate(0, 0, 14)
		if bufferedEnd.Before(safeNow) {
			postedBefore = bufferedEnd.Format(time.RFC3339)
		}
	}
	nextToken := ""
	const maxPages = 10

	for page := 0; page < maxPages; page++ {
		q := url.Values{}
		if nextToken != "" {
			q.Set("nextToken", nextToken)
		} else {
			q.Set("postedAfter", postedAfter)
			if postedBefore != "" {
				q.Set("postedBefore", postedBefore)
			}
			q.Set("marketplaceId", marketplaceID)
		}
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/finances/2024-06-19/transactions", q, nil)
		if err != nil || res == nil || res.StatusCode < 200 || res.StatusCode >= 300 {
			break
		}

		var parsed struct {
			Payload struct {
				NextToken    string `json:"nextToken"`
				Transactions []struct {
					TransactionType   string `json:"transactionType"`
					TransactionStatus string `json:"transactionStatus"`
					Description       string `json:"description"`
					TotalAmount       struct {
						CurrencyAmount float64 `json:"currencyAmount"`
					} `json:"totalAmount"`
					RelatedIdentifiers []struct {
						RelatedIdentifierName  string `json:"relatedIdentifierName"`
						RelatedIdentifierValue string `json:"relatedIdentifierValue"`
					} `json:"relatedIdentifiers"`
					Items []struct {
						Description string              `json:"description"`
						Breakdowns  []amazonTxBreakdown `json:"breakdowns"`
					} `json:"items"`
					Breakdowns []amazonTxBreakdown `json:"breakdowns"`
				} `json:"transactions"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
			break
		}

		for _, tx := range parsed.Payload.Transactions {
			orderID := ""
			for _, id := range tx.RelatedIdentifiers {
				if strings.EqualFold(id.RelatedIdentifierName, "ORDER_ID") && strings.TrimSpace(id.RelatedIdentifierValue) != "" {
					orderID = strings.TrimSpace(id.RelatedIdentifierValue)
					break
				}
			}
			if orderID == "" || strings.EqualFold(tx.TransactionType, "Refund") {
				continue
			}

			cur := out[orderID]
			itemFound := false
			for _, item := range tx.Items {
				if applyHubTxBreakdowns(&cur, item.Breakdowns, item.Description+" "+tx.Description) {
					itemFound = true
				}
			}
			if !itemFound {
				applyHubTxBreakdowns(&cur, tx.Breakdowns, tx.Description)
			}
			if cur.Loaded {
				cur.NetProceeds += tx.TotalAmount.CurrencyAmount
				out[orderID] = cur
			}
		}

		nextToken = strings.TrimSpace(parsed.Payload.NextToken)
		if nextToken == "" || len(parsed.Payload.Transactions) == 0 {
			break
		}
	}
	return out
}

// GetOrderFinancialEvents calls GET /finances/v0/orders/{orderId}/financialEvents to retrieve
// real Amazon referral/commission fees, fulfillment/shipping charges, and seller promotions.
func (p *Provider) GetOrderFinancialEvents(ctx context.Context, accountKey, orderID string) OrderFinancials {
	if strings.TrimSpace(orderID) == "" {
		return OrderFinancials{}
	}
	apiPath := fmt.Sprintf("/finances/v0/orders/%s/financialEvents", url.PathEscape(strings.TrimSpace(orderID)))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, apiPath, nil, nil)
	if err != nil || res == nil || res.StatusCode < 200 || res.StatusCode >= 300 {
		return OrderFinancials{}
	}

	var parsed struct {
		Payload struct {
			FinancialEvents struct {
				ShipmentEventList []struct {
					ShipmentItemList []struct {
						ItemChargeList []struct {
							ChargeType   string `json:"ChargeType"`
							ChargeAmount struct {
								CurrencyAmount float64 `json:"CurrencyAmount"`
							} `json:"ChargeAmount"`
						} `json:"ItemChargeList"`
						ItemFeeList []struct {
							FeeType   string `json:"FeeType"`
							FeeAmount struct {
								CurrencyAmount float64 `json:"CurrencyAmount"`
							} `json:"FeeAmount"`
						} `json:"ItemFeeList"`
						PromotionList []struct {
							PromotionType   string `json:"PromotionType"`
							PromotionAmount struct {
								CurrencyAmount float64 `json:"CurrencyAmount"`
							} `json:"PromotionAmount"`
						} `json:"PromotionList"`
					} `json:"ShipmentItemList"`
				} `json:"ShipmentEventList"`
				ServiceFeeEventList []struct {
					FeeDescription string `json:"FeeDescription"`
					FeeList        []struct {
						FeeType   string `json:"FeeType"`
						FeeAmount struct {
							CurrencyAmount float64 `json:"CurrencyAmount"`
						} `json:"FeeAmount"`
					} `json:"FeeList"`
				} `json:"ServiceFeeEventList"`
			} `json:"FinancialEvents"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
		return OrderFinancials{}
	}

	var out OrderFinancials
	grossCharges := 0.0
	for _, ev := range parsed.Payload.FinancialEvents.ShipmentEventList {
		for _, item := range ev.ShipmentItemList {
			for _, ch := range item.ItemChargeList {
				if ch.ChargeAmount.CurrencyAmount > 0 {
					grossCharges += ch.ChargeAmount.CurrencyAmount
					out.Loaded = true
				}
			}
			for _, fee := range item.ItemFeeList {
				cost := -fee.FeeAmount.CurrencyAmount
				if cost == 0 {
					continue
				}
				out.Loaded = true
				if isAmazonShippingFee(fee.FeeType) {
					out.ShippingCost += cost
				} else {
					out.SaleFees += cost
				}
			}
			for _, promo := range item.PromotionList {
				cost := -promo.PromotionAmount.CurrencyAmount
				if cost > 0 {
					out.Loaded = true
					out.Discounts += cost
				}
			}
		}
	}
	for _, sev := range parsed.Payload.FinancialEvents.ServiceFeeEventList {
		for _, fee := range sev.FeeList {
			cost := -fee.FeeAmount.CurrencyAmount
			if cost <= 0 {
				continue
			}
			out.Loaded = true
			if isAmazonShippingFee(fee.FeeType + " " + sev.FeeDescription) {
				out.ShippingCost += cost
			} else {
				out.SaleFees += cost
			}
		}
	}
	if out.SaleFees < 0 {
		out.SaleFees = 0
	}
	if out.ShippingCost < 0 {
		out.ShippingCost = 0
	}
	if out.Discounts < 0 {
		out.Discounts = 0
	}
	if out.Loaded {
		out.NetProceeds = grossCharges - out.SaleFees - out.ShippingCost - out.Discounts
	}
	return out
}

// TryGetSalesAndTrafficReport checks for a recent completed GET_SALES_AND_TRAFFIC_REPORT document
// (cached in BillingCacheStore when available) so sessions/page views enrich the report when the
// Brand Analytics role is enabled, while remaining completely non-blocking and optional otherwise.
func (p *Provider) TryGetSalesAndTrafficReport(ctx context.Context, accountKey string, rng domain.MetricsDateRange) SalesTrafficSummary {
	cacheKey := fmt.Sprintf("sales_traffic:%dd", rng.Days)
	if rng.IsCustom && rng.DateFrom != "" && rng.DateTo != "" {
		cacheKey = fmt.Sprintf("sales_traffic:%s:%s", rng.DateFrom, rng.DateTo)
	}
	if cs, ok := p.store.(domain.BillingCacheStore); ok && !isLocalURL(p.cfg.APIBaseURL) {
		if raw, hit := cs.GetBillingCache(ctx, domain.MarketplaceAmazon, cacheKey); hit {
			var cached SalesTrafficSummary
			if json.Unmarshal(raw, &cached) == nil && cached.Loaded {
				return cached
			}
		}
	}

	q := url.Values{}
	q.Set("reportTypes", "GET_SALES_AND_TRAFFIC_REPORT")
	q.Set("processingStatuses", "DONE")
	q.Set("marketplaceIds", p.resolveMarketplaceID())
	q.Set("createdSince", time.Now().UTC().Add(-12*time.Hour).Format(time.RFC3339))
	q.Set("pageSize", "5")

	docID := ""
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/reports/2021-06-30/reports", q, nil)
	if err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
		var listResp struct {
			Reports []struct {
				ReportDocumentID string `json:"reportDocumentId"`
				DataStartTime    string `json:"dataStartTime"`
				DataEndTime      string `json:"dataEndTime"`
			} `json:"reports"`
		}
		if json.Unmarshal(res.RawBody, &listResp) == nil && len(listResp.Reports) > 0 {
			for _, rep := range listResp.Reports {
				id := strings.TrimSpace(rep.ReportDocumentID)
				if id == "" {
					continue
				}
				if rng.IsCustom && rng.DateFrom != "" && rng.DateTo != "" {
					if !strings.HasPrefix(strings.TrimSpace(rep.DataStartTime), rng.DateFrom) ||
						!strings.HasPrefix(strings.TrimSpace(rep.DataEndTime), rng.DateTo) {
						continue
					}
				}
				docID = id
				break
			}
		}
	}

	// If no fresh DONE report exists yet, request one on-demand (when Brand Analytics is authorized)
	// and poll briefly (up to ~24s) so first load populates real sessions & page views and caches them.
	if docID == "" && !isLocalURL(p.cfg.APIBaseURL) {
		startDate := rng.DateFrom
		endDate := rng.DateTo
		if startDate == "" || endDate == "" {
			now := time.Now().UTC()
			startDate = now.AddDate(0, 0, -rng.Days).Format("2006-01-02")
			endDate = now.Format("2006-01-02")
		}
		createBody := map[string]any{
			"reportType":     "GET_SALES_AND_TRAFFIC_REPORT",
			"marketplaceIds": []string{p.resolveMarketplaceID()},
			"dataStartTime":  startDate,
			"dataEndTime":    endDate,
			"reportOptions": map[string]string{
				"dateGranularity": "DAY",
				"asinGranularity": "CHILD",
			},
		}
		cr, crErr := p.doJSON(ctx, accountKey, http.MethodPost, "/reports/2021-06-30/reports", nil, createBody)
		if crErr == nil && cr != nil && cr.StatusCode >= 200 && cr.StatusCode < 300 {
			var created struct {
				ReportID string `json:"reportId"`
			}
			if json.Unmarshal(cr.RawBody, &created) == nil && strings.TrimSpace(created.ReportID) != "" {
				pollPath := "/reports/2021-06-30/reports/" + url.PathEscape(strings.TrimSpace(created.ReportID))
				for attempt := 0; attempt < 8; attempt++ {
					select {
					case <-ctx.Done():
						return SalesTrafficSummary{}
					case <-time.After(3 * time.Second):
					}
					pr, pErr := p.doJSON(ctx, accountKey, http.MethodGet, pollPath, nil, nil)
					if pErr != nil || pr == nil || pr.StatusCode < 200 || pr.StatusCode >= 300 {
						break
					}
					var statusResp struct {
						ProcessingStatus string `json:"processingStatus"`
						ReportDocumentID string `json:"reportDocumentId"`
					}
					if json.Unmarshal(pr.RawBody, &statusResp) != nil {
						break
					}
					st := strings.ToUpper(strings.TrimSpace(statusResp.ProcessingStatus))
					if st == "DONE" && strings.TrimSpace(statusResp.ReportDocumentID) != "" {
						docID = strings.TrimSpace(statusResp.ReportDocumentID)
						break
					}
					if st == "FATAL" || st == "CANCELLED" {
						break
					}
				}
			}
		}
	}
	if docID == "" {
		return SalesTrafficSummary{}
	}

	docRes, err := p.doJSON(ctx, accountKey, http.MethodGet, "/reports/2021-06-30/documents/"+url.PathEscape(docID), nil, nil)
	if err != nil || docRes == nil || docRes.StatusCode < 200 || docRes.StatusCode >= 300 {
		return SalesTrafficSummary{}
	}

	var docMeta struct {
		URL                  string `json:"url"`
		CompressionAlgorithm string `json:"compressionAlgorithm"`
	}
	if err := json.Unmarshal(docRes.RawBody, &docMeta); err != nil || strings.TrimSpace(docMeta.URL) == "" {
		return SalesTrafficSummary{}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, docMeta.URL, nil)
	if err != nil {
		return SalesTrafficSummary{}
	}
	resp, err := p.httpClient.Do(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			resp.Body.Close()
		}
		return SalesTrafficSummary{}
	}
	defer resp.Body.Close()

	var reader io.Reader = io.LimitReader(resp.Body, 8<<20)
	if strings.EqualFold(docMeta.CompressionAlgorithm, "GZIP") {
		gz, err := gzip.NewReader(reader)
		if err != nil {
			return SalesTrafficSummary{}
		}
		defer gz.Close()
		reader = io.LimitReader(gz, 16<<20)
	}

	rawDoc, err := io.ReadAll(reader)
	if err != nil {
		return SalesTrafficSummary{}
	}

	var doc struct {
		SalesAndTrafficByDate []struct {
			Date          string `json:"date"`
			TrafficByDate struct {
				Sessions  int `json:"sessions"`
				PageViews int `json:"pageViews"`
			} `json:"trafficByDate"`
		} `json:"salesAndTrafficByDate"`
		SalesAndTrafficByAsin []struct {
			ChildAsin     string `json:"childAsin"`
			ParentAsin    string `json:"parentAsin"`
			TrafficByAsin struct {
				Sessions  int `json:"sessions"`
				PageViews int `json:"pageViews"`
			} `json:"trafficByAsin"`
		} `json:"salesAndTrafficByAsin"`
	}
	if err := json.Unmarshal(rawDoc, &doc); err != nil {
		return SalesTrafficSummary{}
	}

	summary := SalesTrafficSummary{
		ByASINVisits: make(map[string]int),
	}
	for _, row := range doc.SalesAndTrafficByDate {
		v := row.TrafficByDate.Sessions
		if v == 0 {
			v = row.TrafficByDate.PageViews
		}
		summary.TotalVisits += v
		if strings.TrimSpace(row.Date) != "" {
			summary.DailyVisits = append(summary.DailyVisits, domain.DailyVisitsPoint{
				Date:   strings.TrimSpace(row.Date),
				Visits: v,
			})
		}
		summary.Loaded = true
	}
	for _, row := range doc.SalesAndTrafficByAsin {
		v := row.TrafficByAsin.Sessions
		if v == 0 {
			v = row.TrafficByAsin.PageViews
		}
		if asin := strings.TrimSpace(row.ChildAsin); asin != "" {
			summary.ByASINVisits[asin] += v
		} else if asin := strings.TrimSpace(row.ParentAsin); asin != "" {
			summary.ByASINVisits[asin] += v
		}
	}

	if summary.Loaded {
		if cs, ok := p.store.(domain.BillingCacheStore); ok && !isLocalURL(p.cfg.APIBaseURL) {
			if b, err := json.Marshal(summary); err == nil {
				cs.SetBillingCache(ctx, domain.MarketplaceAmazon, cacheKey, b, 30*time.Minute)
			}
		}
	}
	return summary
}

func isLocalURL(raw string) bool {
	l := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(l, "http://127.0.0.1") || strings.HasPrefix(l, "http://localhost")
}

func intVal(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i
		}
	}
	return 0
}
