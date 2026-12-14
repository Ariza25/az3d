package amazon

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	mp "az3d-backend/internal/marketplaces"
)

type Connector struct {
	client *http.Client
}

type APIError struct {
	Operation  string
	StatusCode int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("amazon SP-API %s retornou HTTP %d", e.Operation, e.StatusCode)
}

func IsUnauthorized(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized
}

func (c *Connector) IsUnauthorized(err error) bool {
	return IsUnauthorized(err)
}

func New() *Connector {
	return &Connector{client: mp.HTTPClient()}
}

func (c *Connector) Provider() string {
	return "amazon"
}

func amazonClientCredentialsFromEnv() (string, string) {
	clientID := firstAmazonEnv("AMAZON_CLIENT_ID", "AMAZON_LWA_CLIENT_ID", "AMAZON_APP_ID")
	clientSecret := firstAmazonEnv("AMAZON_CLIENT_SECRET", "AMAZON_LWA_CLIENT_SECRET")
	return clientID, clientSecret
}

func amazonAPIBaseURL() string {
	baseURL := strings.TrimRight(firstAmazonEnv("AMAZON_API_BASE_URL", "AMAZON_SP_API_BASE_URL"), "/")
	if baseURL == "" {
		baseURL = "https://sellingpartnerapi-na.amazon.com"
	}
	return baseURL
}

func normalizeAmazonMarketplace(marketplace string) string {
	m := strings.TrimSpace(marketplace)
	if m == "" || strings.EqualFold(m, "BR") {
		if envM := strings.TrimSpace(os.Getenv("AMAZON_MARKETPLACE_ID")); envM != "" && !strings.EqualFold(envM, "BR") {
			return envM
		}
		return "A2Q3Y263D00KWC"
	}
	return m
}

func firstAmazonEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func (c *Connector) ExchangeAuthCode(ctx context.Context, account mp.Account, request mp.TokenRequest) (mp.TokenResult, error) {
	clientID, clientSecret := amazonClientCredentialsFromEnv()
	if clientID == "" || clientSecret == "" || strings.TrimSpace(request.Code) == "" {
		return mp.TokenResult{}, mp.ErrNotConfigured
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", strings.TrimSpace(request.Code))
	if strings.TrimSpace(request.RedirectURI) != "" {
		form.Set("redirect_uri", strings.TrimSpace(request.RedirectURI))
	}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	return c.postLWA(ctx, form, account)
}

func (c *Connector) RefreshAccessToken(ctx context.Context, account mp.Account) (mp.TokenResult, error) {
	clientID, clientSecret := amazonClientCredentialsFromEnv()
	if clientID == "" || clientSecret == "" || strings.TrimSpace(account.RefreshToken) == "" {
		return mp.TokenResult{}, mp.ErrMissingCredentials
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", strings.TrimSpace(account.RefreshToken))
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	return c.postLWA(ctx, form, account)
}

func (c *Connector) TestConnection(ctx context.Context, account mp.Account) error {
	if strings.TrimSpace(account.AccessToken) == "" {
		return mp.ErrMissingCredentials
	}
	var response map[string]any
	return c.getSignedJSON(ctx, amazonAPIBaseURL()+"/sellers/v1/marketplaceParticipations", account.AccessToken, &response)
}

func (c *Connector) postLWA(ctx context.Context, form url.Values, account mp.Account) (mp.TokenResult, error) {
	endpoint := strings.TrimSpace(os.Getenv("AMAZON_LWA_TOKEN_URL"))
	if endpoint == "" {
		endpoint = "https://api.amazon.com/auth/o2/token"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return mp.TokenResult{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	res, err := c.client.Do(req)
	if err != nil {
		return mp.TokenResult{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return mp.TokenResult{}, fmt.Errorf("amazon LWA token HTTP %d", res.StatusCode)
	}
	var response amazonTokenResponse
	if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
		return mp.TokenResult{}, err
	}
	refreshToken := response.RefreshToken
	if refreshToken == "" {
		refreshToken = account.RefreshToken
	}
	return mp.TokenResult{
		AccessToken:  response.AccessToken,
		RefreshToken: refreshToken,
		SellerID:     account.SellerID,
		Marketplace:  account.Marketplace,
		ExpiresIn:    response.ExpiresIn,
		ExpiresAt:    time.Now().Add(time.Duration(response.ExpiresIn) * time.Second),
	}, nil
}

func (c *Connector) FetchCatalog(ctx context.Context, account mp.Account) (mp.CatalogSyncResult, error) {
	if strings.TrimSpace(account.AccessToken) == "" || strings.TrimSpace(account.SellerID) == "" {
		return mp.CatalogSyncResult{Provider: c.Provider()}, mp.ErrMissingCredentials
	}

	marketplaceID := normalizeAmazonMarketplace(account.Marketplace)
	baseURL := amazonAPIBaseURL()
	const maxPages = 10
	items := make([]mp.CatalogItem, 0, 20)
	pageToken := ""

	for page := 0; page < maxPages; page++ {
		endpoint, _ := url.Parse(baseURL + "/listings/2021-08-01/items/" + url.PathEscape(account.SellerID))
		query := endpoint.Query()
		query.Set("marketplaceIds", marketplaceID)
		query.Set("includedData", "summaries,attributes,offers,fulfillmentAvailability")
		query.Set("pageSize", "20")
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		endpoint.RawQuery = query.Encode()

		var response amazonListingsResponse
		if err := c.getSignedJSON(ctx, endpoint.String(), account.AccessToken, &response); err != nil {
			if len(items) > 0 {
				break
			}
			return mp.CatalogSyncResult{Provider: c.Provider()}, err
		}
		for _, item := range response.Items {
			if isAmazonParentListing(item) {
				continue
			}
			items = append(items, normalizeItem(item))
		}
		nextToken := strings.TrimSpace(response.Pagination.NextToken)
		if nextToken == "" || len(response.Items) == 0 {
			break
		}
		pageToken = nextToken
	}

	return mp.CatalogSyncResult{
		Provider: c.Provider(),
		Items:    items,
		Message:  fmt.Sprintf("%d listing(s) encontrados na Amazon", len(items)),
	}, nil
}

func (c *Connector) FetchOrders(ctx context.Context, account mp.Account, input mp.OrderSyncInput) (mp.OrderSyncResult, error) {
	if strings.TrimSpace(account.AccessToken) == "" {
		return mp.OrderSyncResult{Provider: c.Provider()}, mp.ErrMissingCredentials
	}
	if input.Days <= 0 {
		input.Days = 7
	}

	marketplaceID := normalizeAmazonMarketplace(account.Marketplace)
	baseURL := amazonAPIBaseURL()
	createdAfter := time.Now().UTC().AddDate(0, 0, -input.Days).Format(time.RFC3339)

	const maxPages = 10
	rawOrders := make([]amazonOrder, 0, 50)
	nextToken := ""

	for page := 0; page < maxPages; page++ {
		endpoint, _ := url.Parse(baseURL + "/orders/v0/orders")
		query := endpoint.Query()
		if nextToken != "" {
			query.Set("NextToken", nextToken)
		} else {
			query.Set("MarketplaceIds", marketplaceID)
			query.Set("CreatedAfter", createdAfter)
			query.Set("MaxResultsPerPage", "50")
		}
		endpoint.RawQuery = query.Encode()

		var response amazonOrdersResponse
		if err := c.getSignedJSON(ctx, endpoint.String(), account.AccessToken, &response); err != nil {
			if len(rawOrders) > 0 {
				break
			}
			return mp.OrderSyncResult{Provider: c.Provider()}, err
		}
		rawOrders = append(rawOrders, response.Payload.Orders...)
		nextToken = strings.TrimSpace(response.Payload.NextToken)
		if nextToken == "" || len(response.Payload.Orders) == 0 {
			break
		}
	}

	// Preload modern Finances 2024-06-19 transactions (includes DEFERRED DD7 commissions + RELEASED Easy Ship postage fees)
	txFinancials := c.fetchFinancialTransactionsRange(ctx, baseURL, account.AccessToken, marketplaceID, createdAfter)

	orders := make([]mp.Order, 0, len(rawOrders))
	for _, order := range rawOrders {
		items, err := c.fetchOrderItems(ctx, baseURL, account.AccessToken, order.AmazonOrderID)
		if err != nil {
			return mp.OrderSyncResult{Provider: c.Provider()}, err
		}
		normalized := normalizeOrder(order, items)
		if normalized.Status != "cancelled" {
			fin, ok := txFinancials[order.AmazonOrderID]
			if !ok {
				fin, ok = c.fetchOrderFinancials(ctx, baseURL, account.AccessToken, order.AmazonOrderID)
			}
			if ok {
				normalized.MarketplaceFees = fin.SaleFees
				if fin.ShippingCost > 0 {
					normalized.ShippingCost = fin.ShippingCost
				}
				if fin.Discounts > 0 {
					normalized.DiscountAmount = fin.Discounts
				}
				normalized.NetAmount = normalized.GrossAmount - normalized.MarketplaceFees - normalized.ShippingCost - normalized.DiscountAmount
			}
		}
		orders = append(orders, normalized)
	}
	return mp.OrderSyncResult{
		Provider: c.Provider(),
		Orders:   orders,
		Message:  fmt.Sprintf("%d pedido(s) encontrados na Amazon", len(orders)),
	}, nil
}

type amazonOrderFinancials struct {
	SaleFees     float64
	ShippingCost float64
	Discounts    float64
}

func isAmazonShippingFeeType(feeType string) bool {
	ft := strings.ToLower(strings.TrimSpace(feeType))
	return strings.Contains(ft, "postage") ||
		strings.Contains(ft, "shipping") ||
		strings.Contains(ft, "easyship") ||
		strings.Contains(ft, "easy ship") ||
		strings.Contains(ft, "fba") ||
		strings.Contains(ft, "fulfillment") ||
		strings.Contains(ft, "transportation") ||
		strings.Contains(ft, "freight")
}

func isAmazonPromoType(name string) bool {
	ft := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(ft, "promo") || strings.Contains(ft, "discount") || strings.Contains(ft, "coupon") || strings.Contains(ft, "rebate")
}

func (c *Connector) fetchFinancialTransactionsRange(ctx context.Context, baseURL, token, marketplaceID, postedAfter string) map[string]amazonOrderFinancials {
	out := make(map[string]amazonOrderFinancials)
	nextToken := ""
	const maxPages = 10

	for page := 0; page < maxPages; page++ {
		endpoint, _ := url.Parse(baseURL + "/finances/2024-06-19/transactions")
		q := endpoint.Query()
		if nextToken != "" {
			q.Set("nextToken", nextToken)
		} else {
			q.Set("postedAfter", postedAfter)
			if marketplaceID != "" {
				q.Set("marketplaceId", marketplaceID)
			}
		}
		endpoint.RawQuery = q.Encode()

		var resp amazonTransactionsResponse
		if err := c.getSignedJSON(ctx, endpoint.String(), token, &resp); err != nil {
			break
		}
		for _, tx := range resp.Payload.Transactions {
			orderID := ""
			for _, id := range tx.RelatedIdentifiers {
				if strings.EqualFold(id.RelatedIdentifierName, "ORDER_ID") && strings.TrimSpace(id.RelatedIdentifierValue) != "" {
					orderID = strings.TrimSpace(id.RelatedIdentifierValue)
					break
				}
			}
			if orderID == "" {
				continue
			}
			// Skip refund transactions from fee accumulation on paid orders.
			if strings.EqualFold(tx.TransactionType, "Refund") {
				continue
			}

			cur := out[orderID]
			found := false
			// Prefer item-level breakdowns because ServiceFee items expose MFNPostageFee / Commission explicitly.
			itemFound := false
			for _, item := range tx.Items {
				if applyTxBreakdowns(&cur, item.Breakdowns, item.Description+" "+tx.Description) {
					itemFound = true
					found = true
				}
			}
			if !itemFound {
				if applyTxBreakdowns(&cur, tx.Breakdowns, tx.Description) {
					found = true
				}
			}
			if found {
				out[orderID] = cur
			}
		}
		nextToken = strings.TrimSpace(resp.Payload.NextToken)
		if nextToken == "" || len(resp.Payload.Transactions) == 0 {
			break
		}
	}
	return out
}

func applyTxBreakdowns(dst *amazonOrderFinancials, nodes []amazonTxBreakdown, fallbackLabel string) bool {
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
					label := child.BreakdownType + " " + fallbackLabel
					if isAmazonShippingFeeType(label) {
						dst.ShippingCost += cost
					} else if isAmazonPromoType(child.BreakdownType) {
						dst.Discounts += cost
					} else {
						dst.SaleFees += cost
					}
				}
			} else {
				cost := -n.BreakdownAmount.CurrencyAmount
				if cost > 0 {
					found = true
					if isAmazonShippingFeeType(fallbackLabel) {
						dst.ShippingCost += cost
					} else {
						dst.SaleFees += cost
					}
				}
			}
		case "expenses", "sales":
			if applyTxBreakdowns(dst, n.Breakdowns, fallbackLabel) {
				found = true
			}
		default:
			if isAmazonPromoType(bt) {
				cost := -n.BreakdownAmount.CurrencyAmount
				if cost > 0 {
					found = true
					dst.Discounts += cost
				}
			} else if len(n.Breakdowns) > 0 {
				if applyTxBreakdowns(dst, n.Breakdowns, fallbackLabel) {
					found = true
				}
			}
		}
	}
	return found
}

func (c *Connector) fetchOrderFinancials(ctx context.Context, baseURL, token, orderID string) (amazonOrderFinancials, bool) {
	if strings.TrimSpace(orderID) == "" {
		return amazonOrderFinancials{}, false
	}
	endpoint := baseURL + "/finances/v0/orders/" + url.PathEscape(orderID) + "/financialEvents"
	var resp amazonFinancialEventsResponse
	if err := c.getSignedJSON(ctx, endpoint, token, &resp); err != nil {
		return amazonOrderFinancials{}, false
	}
	var out amazonOrderFinancials
	found := false
	for _, ev := range resp.Payload.FinancialEvents.ShipmentEventList {
		for _, item := range ev.ShipmentItemList {
			for _, fee := range item.ItemFeeList {
				cost := -fee.FeeAmount.CurrencyAmount
				if cost <= 0 {
					continue
				}
				found = true
				if isAmazonShippingFeeType(fee.FeeType) {
					out.ShippingCost += cost
				} else {
					out.SaleFees += cost
				}
			}
			for _, promo := range item.PromotionList {
				cost := -promo.PromotionAmount.CurrencyAmount
				if cost > 0 {
					found = true
					out.Discounts += cost
				}
			}
		}
	}
	for _, sev := range resp.Payload.FinancialEvents.ServiceFeeEventList {
		for _, fee := range sev.FeeList {
			cost := -fee.FeeAmount.CurrencyAmount
			if cost <= 0 {
				continue
			}
			found = true
			if isAmazonShippingFeeType(fee.FeeType + " " + sev.FeeDescription) {
				out.ShippingCost += cost
			} else {
				out.SaleFees += cost
			}
		}
	}
	return out, found
}

func (c *Connector) fetchOrderItems(ctx context.Context, baseURL string, token string, orderID string) ([]amazonOrderItem, error) {
	endpoint := baseURL + "/orders/v0/orders/" + url.PathEscape(orderID) + "/orderItems"
	var response amazonOrderItemsResponse
	if err := c.getSignedJSON(ctx, endpoint, token, &response); err != nil {
		return nil, err
	}
	return response.Payload.OrderItems, nil
}

func (c *Connector) getSignedJSON(ctx context.Context, endpoint string, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-amz-access-token", token)
	applyAmazonSigV4(req)
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return &APIError{Operation: req.URL.Path, StatusCode: res.StatusCode}
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type amazonListingsResponse struct {
	Items      []amazonListingItem `json:"items"`
	Pagination struct {
		NextToken string `json:"nextToken"`
	} `json:"pagination"`
}

type amazonTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

type amazonListingItem struct {
	SKU                     string                    `json:"sku"`
	Summaries               []amazonSummary           `json:"summaries"`
	Attributes              map[string]any            `json:"attributes"`
	Offers                  []amazonOffer             `json:"offers"`
	FulfillmentAvailability []amazonFulfillmentStatus `json:"fulfillmentAvailability"`
}

type amazonSummary struct {
	ASIN        string   `json:"asin"`
	ProductType string   `json:"productType"`
	ItemName    string   `json:"itemName"`
	Status      []string `json:"status"`
	MainImage   struct {
		Link string `json:"link"`
	} `json:"mainImage"`
}

// flexFloat unmarshals both JSON numbers (32.9) and JSON strings ("32.90") returned by Amazon SP-API.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	s = strings.Trim(s, `"`)
	if s == "" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

type amazonOffer struct {
	Price struct {
		Amount flexFloat `json:"amount"`
	} `json:"price"`
}

type amazonTransactionsResponse struct {
	Payload struct {
		NextToken    string `json:"nextToken"`
		Transactions []struct {
			TransactionType    string `json:"transactionType"`
			TransactionStatus  string `json:"transactionStatus"`
			Description        string `json:"description"`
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

type amazonTxBreakdown struct {
	BreakdownType   string `json:"breakdownType"`
	BreakdownAmount struct {
		CurrencyCode   string  `json:"currencyCode"`
		CurrencyAmount float64 `json:"currencyAmount"`
	} `json:"breakdownAmount"`
	Breakdowns []amazonTxBreakdown `json:"breakdowns"`
}

type amazonFulfillmentStatus struct {
	Quantity int `json:"quantity"`
}

type amazonOrdersResponse struct {
	Payload struct {
		NextToken string        `json:"NextToken"`
		Orders    []amazonOrder `json:"Orders"`
	} `json:"payload"`
}

type amazonFinancialEventsResponse struct {
	Payload struct {
		FinancialEvents struct {
			ShipmentEventList []struct {
				AmazonOrderID    string `json:"AmazonOrderId"`
				ShipmentItemList []struct {
					SellerSKU   string `json:"SellerSKU"`
					ItemFeeList []struct {
						FeeType   string `json:"FeeType"`
						FeeAmount struct {
							CurrencyCode   string  `json:"CurrencyCode"`
							CurrencyAmount float64 `json:"CurrencyAmount"`
						} `json:"FeeAmount"`
					} `json:"ItemFeeList"`
					PromotionList []struct {
						PromotionType   string `json:"PromotionType"`
						PromotionAmount struct {
							CurrencyCode   string  `json:"CurrencyCode"`
							CurrencyAmount float64 `json:"CurrencyAmount"`
						} `json:"PromotionAmount"`
					} `json:"PromotionList"`
				} `json:"ShipmentItemList"`
			} `json:"ShipmentEventList"`
			ServiceFeeEventList []struct {
				AmazonOrderID  string `json:"AmazonOrderId"`
				FeeDescription string `json:"FeeDescription"`
				FeeList        []struct {
					FeeType   string `json:"FeeType"`
					FeeAmount struct {
						CurrencyCode   string  `json:"CurrencyCode"`
						CurrencyAmount float64 `json:"CurrencyAmount"`
					} `json:"FeeAmount"`
				} `json:"FeeList"`
			} `json:"ServiceFeeEventList"`
		} `json:"FinancialEvents"`
	} `json:"payload"`
}

type amazonOrder struct {
	AmazonOrderID string      `json:"AmazonOrderId"`
	OrderStatus   string      `json:"OrderStatus"`
	PurchaseDate  string      `json:"PurchaseDate"`
	OrderTotal    amazonMoney `json:"OrderTotal"`
	BuyerInfo     struct {
		BuyerEmail string `json:"BuyerEmail"`
	} `json:"BuyerInfo"`
	ShippingAddress struct {
		Name string `json:"Name"`
	} `json:"ShippingAddress"`
}

type amazonOrderItemsResponse struct {
	Payload struct {
		OrderItems []amazonOrderItem `json:"OrderItems"`
	} `json:"payload"`
}

type amazonOrderItem struct {
	ASIN              string      `json:"ASIN"`
	SellerSKU         string      `json:"SellerSKU"`
	Title             string      `json:"Title"`
	QuantityOrdered   int         `json:"QuantityOrdered"`
	ItemPrice         amazonMoney `json:"ItemPrice"`
	ShippingPrice     amazonMoney `json:"ShippingPrice"`
	PromotionDiscount amazonMoney `json:"PromotionDiscount"`
}

type amazonMoney struct {
	CurrencyCode string  `json:"CurrencyCode"`
	Amount       float64 `json:"Amount,string"`
}

func isAmazonParentListing(item amazonListingItem) bool {
	if len(item.Offers) > 0 || len(item.FulfillmentAvailability) > 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(stringAttribute(item.Attributes, "parentage_level")), "parent")
}

func normalizeItem(item amazonListingItem) mp.CatalogItem {
	title := item.SKU
	imageURL := ""
	asin := ""
	status := "active"
	if len(item.Summaries) > 0 {
		if item.Summaries[0].ItemName != "" {
			title = item.Summaries[0].ItemName
		}
		asin = strings.TrimSpace(item.Summaries[0].ASIN)
		imageURL = item.Summaries[0].MainImage.Link
		if len(item.Summaries[0].Status) > 0 {
			isBuyable := false
			for _, st := range item.Summaries[0].Status {
				up := strings.ToUpper(strings.TrimSpace(st))
				if up == "BUYABLE" || up == "DISCOVERABLE" {
					isBuyable = true
					break
				}
			}
			if !isBuyable {
				status = "paused"
			}
		}
	}

	price := 0.0
	if len(item.Offers) > 0 {
		price = float64(item.Offers[0].Price.Amount)
	}
	stock := 0
	for _, fa := range item.FulfillmentAvailability {
		stock += fa.Quantity
	}
	material := stringAttribute(item.Attributes, "material")
	description := stringAttribute(item.Attributes, "product_description")
	if description == "" {
		description = title
	}
	externalID := item.SKU
	externalURL := ""
	if asin != "" {
		externalID = asin
		externalURL = "https://www.amazon.com.br/dp/" + asin
	}

	return mp.CatalogItem{
		ExternalItemID: externalID,
		ExternalSKU:    item.SKU,
		ExternalTitle:  title,
		ExternalURL:    externalURL,
		Title:          title,
		Description:    description,
		Price:          price,
		ImageURL:       imageURL,
		Material:       material,
		StockQty:       stock,
		Status:         status,
		ColorImages:    []mp.CatalogColorImage{{ColorName: "Padrao", ImageURL: imageURL, SortOrder: 0}},
		ColorStocks:    []mp.CatalogColorStock{{ColorName: "Padrao", StockQty: stock}},
		Raw: map[string]any{
			"sku":   item.SKU,
			"asin":  asin,
			"stock": strconv.Itoa(stock),
		},
	}
}

func normalizeOrder(order amazonOrder, orderItems []amazonOrderItem) mp.Order {
	orderedAt, err := time.Parse(time.RFC3339, order.PurchaseDate)
	if err != nil {
		orderedAt = time.Now()
	}

	items := make([]mp.OrderItem, 0, len(orderItems))
	itemsAmount := 0.0
	shippingCost := 0.0
	discount := 0.0
	currency := order.OrderTotal.CurrencyCode
	for _, item := range orderItems {
		quantity := item.QuantityOrdered
		if quantity <= 0 {
			quantity = 1
		}
		unitPrice := item.ItemPrice.Amount
		gross := unitPrice
		if quantity > 0 && unitPrice > 0 {
			gross = unitPrice
		}
		itemsAmount += gross
		shippingCost += item.ShippingPrice.Amount
		discount += item.PromotionDiscount.Amount
		if currency == "" {
			currency = item.ItemPrice.CurrencyCode
		}
		items = append(items, mp.OrderItem{
			ExternalItemID: item.ASIN,
			ExternalSKU:    item.SellerSKU,
			Title:          item.Title,
			Quantity:       quantity,
			UnitPrice:      unitPrice / float64(quantity),
			GrossAmount:    gross,
			DiscountAmount: item.PromotionDiscount.Amount,
		})
	}

	grossAmount := order.OrderTotal.Amount
	if grossAmount <= 0 {
		grossAmount = itemsAmount + shippingCost - discount
	}
	buyer := order.BuyerInfo.BuyerEmail
	if buyer == "" {
		buyer = order.ShippingAddress.Name
	}

	return mp.Order{
		ExternalOrderID: order.AmazonOrderID,
		Status:          normalizeOrderStatus(order.OrderStatus),
		Currency:        defaultCurrency(currency),
		GrossAmount:     grossAmount,
		ItemsAmount:     itemsAmount,
		ShippingCost:    shippingCost,
		DiscountAmount:  discount,
		NetAmount:       grossAmount - shippingCost - discount,
		BuyerNickname:   buyer,
		OrderedAt:       orderedAt,
		Items:           items,
	}
}

func normalizeOrderStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "SHIPPED", "UNSHIPPED", "PARTIALLYSHIPPED":
		return "paid"
	case "CANCELED", "CANCELLED":
		return "cancelled"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func defaultCurrency(currency string) string {
	if strings.TrimSpace(currency) == "" {
		return "BRL"
	}
	return currency
}

func applyAmazonSigV4(req *http.Request) {
	now := time.Now().UTC()
	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("x-amz-date", now.Format("20060102T150405Z"))
	req.Header.Set("User-Agent", "AZ3D/0.1.0 (Language=Go)")

	accessKey := strings.TrimSpace(os.Getenv("AMAZON_AWS_ACCESS_KEY_ID"))
	secretKey := strings.TrimSpace(os.Getenv("AMAZON_AWS_SECRET_ACCESS_KEY"))
	sessionToken := strings.TrimSpace(os.Getenv("AMAZON_AWS_SESSION_TOKEN"))
	if accessKey == "" {
		accessKey = strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID"))
	}
	if secretKey == "" {
		secretKey = strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY"))
	}
	if sessionToken == "" {
		sessionToken = strings.TrimSpace(os.Getenv("AWS_SESSION_TOKEN"))
	}
	if accessKey == "" || secretKey == "" {
		if auth := strings.TrimSpace(os.Getenv("AMAZON_SP_API_AUTHORIZATION")); auth != "" {
			req.Header.Set("Authorization", auth)
		}
		return
	}

	region := strings.TrimSpace(os.Getenv("AMAZON_SP_API_REGION"))
	if region == "" {
		region = "us-east-1"
	}
	service := "execute-api"
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	if sessionToken != "" {
		req.Header.Set("x-amz-security-token", sessionToken)
	}

	payloadHash := hashHex("")
	canonicalHeaders, signedHeaders := canonicalAmazonHeaders(req)
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalPath(req.URL),
		canonicalQuery(req.URL),
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	credentialScope := dateStamp + "/" + region + "/" + service + "/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		hashHex(canonicalRequest),
	}, "\n")
	signingKey := amazonSigningKey(secretKey, dateStamp, region, service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", accessKey, credentialScope, signedHeaders, signature))
}

func canonicalAmazonHeaders(req *http.Request) (string, string) {
	keys := []string{"host", "x-amz-access-token", "x-amz-date"}
	if req.Header.Get("x-amz-security-token") != "" {
		keys = append(keys, "x-amz-security-token")
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		value := req.Header.Get(key)
		if key == "host" {
			value = req.URL.Host
		}
		lines = append(lines, key+":"+strings.Join(strings.Fields(value), " "))
	}
	return strings.Join(lines, "\n") + "\n", strings.Join(keys, ";")
}

func canonicalPath(rawURL *url.URL) string {
	path := rawURL.EscapedPath()
	if path == "" {
		return "/"
	}
	return path
}

func canonicalQuery(rawURL *url.URL) string {
	values, _ := url.ParseQuery(rawURL.RawQuery)
	return values.Encode()
}

func hashHex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func amazonSigningKey(secret string, date string, region string, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), date)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

func hmacSHA256(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(value))
	return mac.Sum(nil)
}

func stringAttribute(attributes map[string]any, key string) string {
	value, ok := attributes[key]
	if !ok {
		return ""
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return ""
	}
	first, ok := items[0].(map[string]any)
	if !ok {
		return ""
	}
	if typed, ok := first["value"].(string); ok {
		return typed
	}
	return ""
}
