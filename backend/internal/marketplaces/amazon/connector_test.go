package amazon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mp "az3d-backend/internal/marketplaces"
)

func TestConnectionClassifiesUnauthorizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-amz-date") == "" || r.Header.Get("User-Agent") == "" {
			t.Errorf("required Amazon headers missing: %#v", r.Header)
		}
		http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	t.Setenv("AMAZON_SP_API_BASE_URL", server.URL)
	t.Setenv("AMAZON_SP_API_AUTHORIZATION", "test-signature")

	err := New().TestConnection(context.Background(), mp.Account{AccessToken: "expired-token"})
	if !IsUnauthorized(err) {
		t.Fatalf("error should be classified as unauthorized: %v", err)
	}
}

func TestFetchCatalogAndOrders_WithPaginationAndFinances(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/listings/2021-08-01/items/A1SELLERBR":
			if r.URL.Query().Get("marketplaceIds") != "A2Q3Y263D00KWC" {
				t.Errorf("expected normalized BR marketplace ID, got %q", r.URL.Query().Get("marketplaceIds"))
			}
			if r.URL.Query().Get("pageToken") == "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"items": []map[string]any{
						{
							"sku": "SKU-1",
							"summaries": []map[string]any{
								{"asin": "B0TEST0001", "itemName": "Item 1", "status": []string{"BUYABLE"}},
							},
							"offers":                  []map[string]any{{"price": map[string]any{"amount": 49.90}}},
							"fulfillmentAvailability": []map[string]any{{"quantity": 5}},
						},
					},
					"pagination": map[string]any{"nextToken": "page2"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"sku": "SKU-2",
						"summaries": []map[string]any{
							{"asin": "B0TEST0002", "itemName": "Item 2", "status": []string{"BUYABLE"}},
						},
						"offers":                  []map[string]any{{"price": map[string]any{"amount": 79.90}}},
						"fulfillmentAvailability": []map[string]any{{"quantity": 3}},
					},
				},
			})
		case "/orders/v0/orders":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"Orders": []map[string]any{
						{
							"AmazonOrderId": "701-0000001-0000001",
							"OrderStatus":   "Shipped",
							"PurchaseDate":  now,
							"OrderTotal":    map[string]any{"CurrencyCode": "BRL", "Amount": "49.90"},
						},
					},
				},
			})
		case "/orders/v0/orders/701-0000001-0000001/orderItems":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"OrderItems": []map[string]any{
						{
							"ASIN":            "B0TEST0001",
							"SellerSKU":       "SKU-1",
							"Title":           "Item 1",
							"QuantityOrdered": 1,
							"ItemPrice":       map[string]any{"CurrencyCode": "BRL", "Amount": "49.90"},
						},
					},
				},
			})
		case "/finances/v0/orders/701-0000001-0000001/financialEvents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"FinancialEvents": map[string]any{
						"ShipmentEventList": []map[string]any{
							{
								"ShipmentItemList": []map[string]any{
									{
										"ItemFeeList": []map[string]any{
											{"FeeType": "Commission", "FeeAmount": map[string]any{"CurrencyAmount": -7.49}},
										},
									},
								},
							},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("AMAZON_SP_API_BASE_URL", server.URL)

	conn := New()
	acc := mp.Account{AccessToken: "live-tok", SellerID: "A1SELLERBR", Marketplace: "BR"}

	cat, err := conn.FetchCatalog(context.Background(), acc)
	if err != nil {
		t.Fatalf("FetchCatalog failed: %v", err)
	}
	if len(cat.Items) != 2 {
		t.Fatalf("expected 2 paginated catalog items, got %d", len(cat.Items))
	}
	if cat.Items[0].ExternalURL != "https://www.amazon.com.br/dp/B0TEST0001" {
		t.Errorf("unexpected external URL: %q", cat.Items[0].ExternalURL)
	}

	orders, err := conn.FetchOrders(context.Background(), acc, mp.OrderSyncInput{Days: 30})
	if err != nil {
		t.Fatalf("FetchOrders failed: %v", err)
	}
	if len(orders.Orders) != 1 {
		t.Fatalf("expected 1 order, got %d", len(orders.Orders))
	}
	if orders.Orders[0].MarketplaceFees != 7.49 {
		t.Errorf("expected MarketplaceFees=7.49 from Finances API, got %.2f", orders.Orders[0].MarketplaceFees)
	}
}

func TestFetchCatalogAndOrders_StringPriceParentSkipAndDeferredTransactions(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/listings/2021-08-01/items/A1SELLERBR":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"sku": "PARENT-01",
						"summaries": []map[string]any{
							{"asin": "B0PARENT01", "itemName": "Parent Container", "status": []string{"DISCOVERABLE"}},
						},
						"attributes": map[string]any{
							"parentage_level": []map[string]any{{"value": "parent"}},
						},
					},
					{
						"sku": "CHILD-BEG",
						"summaries": []map[string]any{
							{"asin": "B0CHILD001", "itemName": "Vasinho Bege", "status": []string{"DISCOVERABLE", "BUYABLE"}},
						},
						"offers":                  []map[string]any{{"price": map[string]any{"amount": "32.90"}}},
						"fulfillmentAvailability": []map[string]any{{"quantity": 9}},
					},
				},
			})
		case "/orders/v0/orders":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"Orders": []map[string]any{
						{
							"AmazonOrderId": "702-9379672-8130655",
							"OrderStatus":   "Shipped",
							"PurchaseDate":  now,
							"OrderTotal":    map[string]any{"CurrencyCode": "BRL", "Amount": "32.90"},
						},
					},
				},
			})
		case "/orders/v0/orders/702-9379672-8130655/orderItems":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"OrderItems": []map[string]any{
						{
							"ASIN":            "B0CHILD001",
							"SellerSKU":       "CHILD-BEG",
							"Title":           "Vasinho Bege",
							"QuantityOrdered": 1,
							"ItemPrice":       map[string]any{"CurrencyCode": "BRL", "Amount": "32.90"},
						},
					},
				},
			})
		case "/finances/2024-06-19/transactions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"payload": map[string]any{
					"transactions": []map[string]any{
						{
							"transactionType":   "Shipment",
							"transactionStatus": "DEFERRED",
							"description":       "Order Payment",
							"relatedIdentifiers": []map[string]any{
								{"relatedIdentifierName": "ORDER_ID", "relatedIdentifierValue": "702-9379672-8130655"},
							},
							"items": []map[string]any{
								{
									"description": "Vasinho Bege",
									"breakdowns": []map[string]any{
										{
											"breakdownType":   "AmazonFees",
											"breakdownAmount": map[string]any{"currencyAmount": -3.95},
											"breakdowns": []map[string]any{
												{"breakdownType": "Commission", "breakdownAmount": map[string]any{"currencyAmount": -3.95}},
											},
										},
									},
								},
							},
						},
						{
							"transactionType":   "ServiceFee",
							"transactionStatus": "RELEASED",
							"description":       "MfnPostageFee",
							"relatedIdentifiers": []map[string]any{
								{"relatedIdentifierName": "ORDER_ID", "relatedIdentifierValue": "702-9379672-8130655"},
							},
							"items": []map[string]any{
								{
									"description": "Amazon Easy Ship Charges",
									"breakdowns": []map[string]any{
										{
											"breakdownType":   "AmazonFees",
											"breakdownAmount": map[string]any{"currencyAmount": -6.50},
											"breakdowns": []map[string]any{
												{"breakdownType": "MFNPostageFee", "breakdownAmount": map[string]any{"currencyAmount": -6.50}},
											},
										},
									},
								},
							},
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("AMAZON_SP_API_BASE_URL", server.URL)

	conn := New()
	acc := mp.Account{AccessToken: "live-tok", SellerID: "A1SELLERBR", Marketplace: "A2Q3Y263D00KWC"}

	cat, err := conn.FetchCatalog(context.Background(), acc)
	if err != nil {
		t.Fatalf("FetchCatalog failed: %v", err)
	}
	if len(cat.Items) != 1 {
		t.Fatalf("expected parent container to be skipped leaving 1 item, got %d", len(cat.Items))
	}
	if cat.Items[0].Price != 32.90 || cat.Items[0].Status != "active" {
		t.Errorf("expected price=32.90 active, got price=%.2f status=%q", cat.Items[0].Price, cat.Items[0].Status)
	}

	orders, err := conn.FetchOrders(context.Background(), acc, mp.OrderSyncInput{Days: 30})
	if err != nil {
		t.Fatalf("FetchOrders failed: %v", err)
	}
	if len(orders.Orders) != 1 {
		t.Fatalf("expected 1 order, got %d", len(orders.Orders))
	}
	o := orders.Orders[0]
	if o.MarketplaceFees != 3.95 || o.ShippingCost != 6.50 || int(o.NetAmount*100+0.5) != 2245 {
		t.Errorf("unexpected deferred+postage financials: fee=%.2f ship=%.2f net=%.2f", o.MarketplaceFees, o.ShippingCost, o.NetAmount)
	}
}
