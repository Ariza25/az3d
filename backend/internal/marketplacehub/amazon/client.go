package amazon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// APIResponse captures HTTP status, raw bytes, and decoded JSON from Amazon SP-API.
type APIResponse struct {
	StatusCode int
	RawBody    []byte
	JSON       any
}

// doJSON performs an authenticated Amazon SP-API call using the LWA x-amz-access-token header
// (AWS SigV4 is no longer required for standard SP-API endpoints) with automatic retry on 401/403 refresh.
func (p *Provider) doJSON(ctx context.Context, accountKey, method, apiPath string, query url.Values, body any) (*APIResponse, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal amazon request: %w", err)
		}
	}

	attempt := func(forceRefresh bool) (*APIResponse, error) {
		token, err := p.ensureAccessToken(ctx, accountKey, forceRefresh)
		if err != nil {
			return nil, err
		}

		endpoint := p.cfg.APIBaseURL + apiPath
		if len(query) > 0 {
			endpoint += "?" + query.Encode()
		}

		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-amz-access-token", token)
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := p.httpClient.Do(req)
		if err != nil {
			return nil, domain.NewUpstreamError(domain.MarketplaceAmazon, http.StatusBadGateway, "Erro de rede ao comunicar com a Amazon SP-API.", err.Error())
		}
		defer resp.Body.Close()

		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, err
		}
		var parsed any
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &parsed)
		}
		return &APIResponse{
			StatusCode: resp.StatusCode,
			RawBody:    raw,
			JSON:       parsed,
		}, nil
	}

	res, err := attempt(false)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		res, err = attempt(true)
		if err != nil {
			return nil, err
		}
	}
	// Light retry on SP-API 429 Too Many Requests respecting context cancellation.
	for retry := 0; retry < 2 && res.StatusCode == http.StatusTooManyRequests; retry++ {
		wait := time.Duration(retry+1) * 1200 * time.Millisecond
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		res, err = attempt(false)
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (p *Provider) resolveMarketplaceID() string {
	m := strings.TrimSpace(p.cfg.MarketplaceID)
	if m == "" || strings.EqualFold(m, "BR") {
		return "A2Q3Y263D00KWC"
	}
	return m
}

// resolveSellerID returns the tenant's stored Amazon SellerID when available, falling back to config.
func (p *Provider) resolveSellerID(ctx context.Context, accountKey string) string {
	if p.store != nil {
		if tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceAmazon, accountKey); err == nil && tok != nil && tok.SellerID != "" {
			return tok.SellerID
		}
	}
	return p.cfg.SellerID
}

// GetListingsItem calls GET /listings/2021-08-01/items/{sellerId}/{sku}.
func (p *Provider) GetListingsItem(ctx context.Context, accountKey, sku string) (map[string]any, []byte, error) {
	sellerID := p.resolveSellerID(ctx, accountKey)
	if sellerID == "" {
		return nil, nil, domain.NewBadRequest("AMAZON_NO_SELLER_ID", "Seller ID da Amazon não configurado para este tenant.", nil)
	}
	q := url.Values{}
	q.Set("marketplaceIds", p.resolveMarketplaceID())
	q.Set("includedData", "summaries,attributes,issues,offers,fulfillmentAvailability")

	apiPath := fmt.Sprintf("/listings/2021-08-01/items/%s/%s", url.PathEscape(sellerID), url.PathEscape(sku))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, apiPath, q, nil)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, domain.NewUpstreamError(
			domain.MarketplaceAmazon,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar listing SKU '%s' na Amazon SP-API.", sku),
			res.JSON,
		)
	}
	m, ok := res.JSON.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("unexpected amazon listings item format")
	}
	return m, res.RawBody, nil
}

// GetCatalogItem calls GET /catalog/2022-04-01/items/{asin} to extract productType and attributes from a catalog ASIN.
func (p *Provider) GetCatalogItem(ctx context.Context, accountKey, asin string) (map[string]any, []byte, error) {
	q := url.Values{}
	q.Set("marketplaceIds", p.resolveMarketplaceID())
	q.Set("includedData", "attributes,identifiers,images,productTypes,summaries")

	apiPath := fmt.Sprintf("/catalog/2022-04-01/items/%s", url.PathEscape(asin))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, apiPath, q, nil)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, domain.NewUpstreamError(
			domain.MarketplaceAmazon,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar ASIN '%s' no Catálogo da Amazon SP-API.", asin),
			res.JSON,
		)
	}
	m, ok := res.JSON.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("unexpected amazon catalog item format")
	}
	return m, res.RawBody, nil
}

// GetProductTypeDefinition calls GET /definitions/2020-09-01/productTypes/{productType} to retrieve JSON Schema rules.
func (p *Provider) GetProductTypeDefinition(ctx context.Context, accountKey, productType string) (map[string]any, error) {
	q := url.Values{}
	q.Set("marketplaceIds", p.resolveMarketplaceID())
	q.Set("requirements", "LISTING")
	q.Set("locale", "pt_BR")

	apiPath := fmt.Sprintf("/definitions/2020-09-01/productTypes/%s", url.PathEscape(productType))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, apiPath, q, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceAmazon,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar definição do productType '%s' na Amazon SP-API.", productType),
			res.JSON,
		)
	}
	m, _ := res.JSON.(map[string]any)
	return m, nil
}

// PutListingsItem calls PUT /listings/2021-08-01/items/{sellerId}/{sku} with optional mode=VALIDATION_PREVIEW.
func (p *Provider) PutListingsItem(ctx context.Context, accountKey, sku string, payload map[string]any, validationPreview bool) (*APIResponse, error) {
	sellerID := p.resolveSellerID(ctx, accountKey)
	if sellerID == "" {
		return nil, domain.NewBadRequest("AMAZON_NO_SELLER_ID", "Seller ID da Amazon não configurado para este tenant.", nil)
	}
	q := url.Values{}
	q.Set("marketplaceIds", p.resolveMarketplaceID())
	q.Set("issueLocale", "pt_BR")
	if validationPreview {
		q.Set("mode", "VALIDATION_PREVIEW")
	}

	apiPath := fmt.Sprintf("/listings/2021-08-01/items/%s/%s", url.PathEscape(sellerID), url.PathEscape(sku))
	return p.doJSON(ctx, accountKey, http.MethodPut, apiPath, q, payload)
}
