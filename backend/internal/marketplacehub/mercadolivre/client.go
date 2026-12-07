package mercadolivre

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"

	"az3d-backend/internal/marketplacehub/domain"
)

// APIResponse captures raw status + decoded JSON from an upstream Mercado Livre request.
type APIResponse struct {
	StatusCode int
	RawBody    []byte
	JSON       any
	RetryAfter string
}

// doJSON performs an authenticated Mercado Livre REST API call with automatic retry on 401 refresh.
func (p *Provider) doJSON(ctx context.Context, accountKey, method, path string, body any) (*APIResponse, error) {
	return p.doJSONWithHeaders(ctx, accountKey, method, path, body, nil)
}

// doJSONWithHeaders performs an authenticated Mercado Livre REST API call with optional custom headers
// (such as x-format-new: true for shipments costs) and automatic retry on 401 refresh.
func (p *Provider) doJSONWithHeaders(ctx context.Context, accountKey, method, path string, body any, headers map[string]string) (*APIResponse, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal ml request body: %w", err)
		}
	}

	attempt := func(forceRefresh bool) (*APIResponse, error) {
		token, err := p.ensureAccessToken(ctx, accountKey, forceRefresh)
		if err != nil {
			return nil, err
		}

		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, p.cfg.APIBaseURL+path, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "AZ3D/1.0 (https://az3dstudio.com.br)")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		resp, err := p.httpClient.Do(req)
		if err != nil {
			return nil, domain.NewUpstreamError(domain.MarketplaceMercadoLivre, http.StatusBadGateway, "Erro de rede ao comunicar com a API do Mercado Livre.", err.Error())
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
			RetryAfter: resp.Header.Get("Retry-After"),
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
	return res, nil
}

// GetItem retrieves an item JSON from GET /items/{item_id}.
func (p *Provider) GetItem(ctx context.Context, accountKey, itemID string) (map[string]any, []byte, error) {
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/items/"+url.PathEscape(itemID), nil)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar o anúncio '%s' no Mercado Livre.", itemID),
			res.JSON,
		)
	}
	m, ok := res.JSON.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("unexpected ML item response format")
	}
	return m, res.RawBody, nil
}

// GetItemDescription retrieves plain_text description from GET /items/{item_id}/description.
func (p *Provider) GetItemDescription(ctx context.Context, accountKey, itemID string) (string, error) {
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/items/"+url.PathEscape(itemID)+"/description", nil)
	if err != nil {
		return "", err
	}
	if res.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar descrição do anúncio '%s'.", itemID),
			res.JSON,
		)
	}
	if m, ok := res.JSON.(map[string]any); ok {
		if pt, ok := m["plain_text"].(string); ok {
			return pt, nil
		}
	}
	return "", nil
}

// GetUserProduct retrieves a User Product JSON from GET /user-products/{user_product_id}.
func (p *Provider) GetUserProduct(ctx context.Context, accountKey, userProductID string) (map[string]any, []byte, error) {
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/user-products/"+url.PathEscape(userProductID), nil)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar User Product '%s' no Mercado Livre.", userProductID),
			res.JSON,
		)
	}
	m, ok := res.JSON.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("unexpected ML user-product response format")
	}
	return m, res.RawBody, nil
}

// GetCategoryAttributes retrieves schema attributes for a category via GET /categories/{id}/attributes.
func (p *Provider) GetCategoryAttributes(ctx context.Context, accountKey, categoryID string) ([]map[string]any, error) {
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/categories/"+url.PathEscape(categoryID)+"/attributes", nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar atributos da categoria '%s'.", categoryID),
			res.JSON,
		)
	}
	arr, ok := res.JSON.([]any)
	if !ok {
		return nil, nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, entry := range arr {
		if m, ok := entry.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// UploadPicture uploads an image binary to POST /pictures/items/upload and returns ML picture metadata.
func (p *Provider) UploadPicture(ctx context.Context, accountKey, filename string, data []byte) (map[string]any, error) {
	attempt := func(forceRefresh bool) (*APIResponse, error) {
		token, err := p.ensureAccessToken(ctx, accountKey, forceRefresh)
		if err != nil {
			return nil, err
		}

		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.APIBaseURL+"/pictures/items/upload", &buf)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Accept", "application/json")

		resp, err := p.httpClient.Do(req)
		if err != nil {
			return nil, domain.NewUpstreamError(domain.MarketplaceMercadoLivre, http.StatusBadGateway, "Erro de rede ao enviar imagem para o Mercado Livre.", err.Error())
		}
		defer resp.Body.Close()

		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		var parsed any
		_ = json.Unmarshal(raw, &parsed)
		return &APIResponse{StatusCode: resp.StatusCode, RawBody: raw, JSON: parsed}, nil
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
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(domain.MarketplaceMercadoLivre, res.StatusCode, "Falha ao fazer upload da imagem no Mercado Livre.", res.JSON)
	}
	m, _ := res.JSON.(map[string]any)
	return m, nil
}

// ValidateItemRemote calls Mercado Livre's official dry-run validator POST /items/validate.
func (p *Provider) ValidateItemRemote(ctx context.Context, accountKey string, payload map[string]any) (*APIResponse, error) {
	return p.doJSON(ctx, accountKey, http.MethodPost, "/items/validate", payload)
}

// CreateItem calls POST /items to publish the listing live.
func (p *Provider) CreateItem(ctx context.Context, accountKey string, payload map[string]any) (*APIResponse, error) {
	return p.doJSON(ctx, accountKey, http.MethodPost, "/items", payload)
}

// SetItemDescription calls POST /items/{item_id}/description with plain_text.
func (p *Provider) SetItemDescription(ctx context.Context, accountKey, itemID, plainText string) (*APIResponse, error) {
	body := map[string]string{"plain_text": plainText}
	return p.doJSON(ctx, accountKey, http.MethodPost, "/items/"+url.PathEscape(itemID)+"/description", body)
}
