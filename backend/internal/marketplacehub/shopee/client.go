package shopee

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// APIResponse captures HTTP status, raw bytes, and parsed JSON from Shopee Open Platform v2.
type APIResponse struct {
	StatusCode int
	RawBody    []byte
	JSON       any
	ShopeeErr  string
	ShopeeMsg  string
}

func (p *Provider) doPublicPOST(ctx context.Context, apiPath string, body any) (*APIResponse, error) {
	ts := time.Now().UTC().Unix()
	sign := p.Sign(apiPath, ts, "", "")

	q := url.Values{}
	q.Set("partner_id", p.cfg.PartnerID)
	q.Set("timestamp", strconv.FormatInt(ts, 10))
	q.Set("sign", sign)

	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s%s?%s", p.cfg.APIBaseURL, apiPath, q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	return p.execRequest(req)
}

func (p *Provider) doShopRequest(ctx context.Context, accountKey, method, apiPath string, extraQuery url.Values, body any) (*APIResponse, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal shopee request: %w", err)
		}
	}

	attempt := func(forceRefresh bool) (*APIResponse, error) {
		accessToken, shopID, err := p.ensureShopToken(ctx, accountKey, forceRefresh)
		if err != nil {
			return nil, err
		}

		ts := time.Now().UTC().Unix()
		sign := p.Sign(apiPath, ts, accessToken, shopID)

		q := url.Values{}
		for k, vals := range extraQuery {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
		q.Set("partner_id", p.cfg.PartnerID)
		q.Set("timestamp", strconv.FormatInt(ts, 10))
		q.Set("access_token", accessToken)
		q.Set("shop_id", shopID)
		q.Set("sign", sign)

		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		endpoint := fmt.Sprintf("%s%s?%s", p.cfg.APIBaseURL, apiPath, q.Encode())
		req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return p.execRequest(req)
	}

	res, err := attempt(false)
	if err != nil {
		return nil, err
	}
	if isShopeeAuthError(res) {
		res, err = attempt(true)
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (p *Provider) execRequest(req *http.Request) (*APIResponse, error) {
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, domain.NewUpstreamError(domain.MarketplaceShopee, http.StatusBadGateway, "Erro de rede ao comunicar com a API da Shopee.", err.Error())
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var parsed any
	_ = json.Unmarshal(raw, &parsed)

	out := &APIResponse{
		StatusCode: resp.StatusCode,
		RawBody:    raw,
		JSON:       parsed,
	}
	if m, ok := parsed.(map[string]any); ok {
		out.ShopeeErr = asString(m["error"])
		out.ShopeeMsg = asString(m["message"])
	}
	return out, nil
}

func isShopeeAuthError(res *APIResponse) bool {
	if res == nil {
		return false
	}
	if res.StatusCode == http.StatusUnauthorized {
		return true
	}
	errCode := strings.ToLower(res.ShopeeErr)
	return errCode == "error_auth" || errCode == "invalid_access_token" || strings.Contains(errCode, "token_expired")
}

// GetItemBaseInfo calls GET /api/v2/product/get_item_base_info for a single item_id.
func (p *Provider) GetItemBaseInfo(ctx context.Context, accountKey string, itemID int64) (map[string]any, []byte, error) {
	q := url.Values{}
	q.Set("item_id_list", strconv.FormatInt(itemID, 10))
	q.Set("need_tax_info", "true")
	q.Set("need_complaint_policy", "true")

	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_item_base_info", q, nil)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar anúncio '%d' na Shopee (%s: %s).", itemID, res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}

	root, _ := res.JSON.(map[string]any)
	respObj, _ := root["response"].(map[string]any)
	items, _ := respObj["item_list"].([]any)
	if len(items) == 0 {
		return nil, nil, domain.NewNotFound("SHOPEE_ITEM_NOT_FOUND", fmt.Sprintf("Anúncio '%d' não encontrado na loja Shopee conectada.", itemID))
	}
	itemMap, ok := items[0].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("unexpected shopee item_list format")
	}
	itemBytes, _ := json.Marshal(itemMap)
	return itemMap, itemBytes, nil
}

// GetCategoryAttributes calls GET /api/v2/product/get_attribute_tree for a category.
func (p *Provider) GetCategoryAttributes(ctx context.Context, accountKey string, categoryID int64, language string) (any, error) {
	if language == "" {
		language = "pt-BR"
	}
	q := url.Values{}
	q.Set("category_id_list", strconv.FormatInt(categoryID, 10))
	q.Set("language", language)

	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_attribute_tree", q, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar atributos da categoria %d na Shopee (%s: %s).", categoryID, res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}
	return res.JSON, nil
}

// GetLogisticsChannels calls GET /api/v2/logistics/get_channel_list for the connected shop.
func (p *Provider) GetLogisticsChannels(ctx context.Context, accountKey string) (any, error) {
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/logistics/get_channel_list", nil, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao listar canais logísticos na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}
	return res.JSON, nil
}

// UploadImage uploads a local image binary to POST /api/v2/media_space/upload_image and returns image_info.
func (p *Provider) UploadImage(ctx context.Context, accountKey, filename string, data []byte) (map[string]any, error) {
	const apiPath = "/api/v2/media_space/upload_image"

	attempt := func(forceRefresh bool) (*APIResponse, error) {
		accessToken, shopID, err := p.ensureShopToken(ctx, accountKey, forceRefresh)
		if err != nil {
			return nil, err
		}

		ts := time.Now().UTC().Unix()
		sign := p.Sign(apiPath, ts, accessToken, shopID)

		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, err := writer.CreateFormFile("image", filename)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}

		q := url.Values{}
		q.Set("partner_id", p.cfg.PartnerID)
		q.Set("timestamp", strconv.FormatInt(ts, 10))
		q.Set("access_token", accessToken)
		q.Set("shop_id", shopID)
		q.Set("sign", sign)

		endpoint := fmt.Sprintf("%s%s?%s", p.cfg.APIBaseURL, apiPath, q.Encode())
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Accept", "application/json")
		return p.execRequest(req)
	}

	res, err := attempt(false)
	if err != nil {
		return nil, err
	}
	if isShopeeAuthError(res) {
		res, err = attempt(true)
		if err != nil {
			return nil, err
		}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao enviar imagem para o Media Space da Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}
	m, _ := res.JSON.(map[string]any)
	return m, nil
}

// AddItem calls POST /api/v2/product/add_item to publish a new Shopee listing.
func (p *Provider) AddItem(ctx context.Context, accountKey string, payload map[string]any) (*APIResponse, error) {
	return p.doShopRequest(ctx, accountKey, http.MethodPost, "/api/v2/product/add_item", nil, payload)
}

// GetModelListRaw calls GET /api/v2/product/get_model_list for a single item_id and returns the raw response envelope.
func (p *Provider) GetModelListRaw(ctx context.Context, accountKey string, itemID int64) (map[string]any, error) {
	q := url.Values{}
	q.Set("item_id", strconv.FormatInt(itemID, 10))
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_model_list", q, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao buscar variações do anúncio '%d' na Shopee (%s: %s).", itemID, res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}
	m, _ := res.JSON.(map[string]any)
	return m, nil
}

// InitTierVariation calls POST /api/v2/product/init_tier_variation to attach variations/models to an existing Shopee item.
func (p *Provider) InitTierVariation(ctx context.Context, accountKey string, payload map[string]any) (*APIResponse, error) {
	return p.doShopRequest(ctx, accountKey, http.MethodPost, "/api/v2/product/init_tier_variation", nil, payload)
}

// UploadImageFromURL downloads a public HTTPS/HTTP image (up to 10 MB) and uploads it to Shopee Media Space,
// returning the resulting image_id.
func (p *Provider) UploadImageFromURL(ctx context.Context, accountKey, imageURL string) (string, error) {
	parsedURL, err := url.Parse(strings.TrimSpace(imageURL))
	if err != nil || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") || parsedURL.Host == "" {
		return "", domain.NewBadRequest("INVALID_IMAGE_URL", "URL de imagem inválida para envio à Shopee.", imageURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "AZ3D/1.0 (https://az3dstudio.com.br)")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", domain.NewUpstreamError(domain.MarketplaceShopee, http.StatusBadGateway, "Não foi possível baixar a imagem pública para enviar à Shopee.", err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", domain.NewUpstreamError(domain.MarketplaceShopee, resp.StatusCode, fmt.Sprintf("Falha ao baixar imagem (%s): HTTP %d.", parsedURL.String(), resp.StatusCode), nil)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", domain.NewBadRequest("EMPTY_IMAGE", "A imagem baixada está vazia.", parsedURL.String())
	}

	filename := "product.jpg"
	if segs := strings.Split(strings.TrimRight(parsedURL.Path, "/"), "/"); len(segs) > 0 {
		if last := strings.TrimSpace(segs[len(segs)-1]); last != "" && strings.Contains(last, ".") {
			filename = last
		}
	}

	upRes, err := p.UploadImage(ctx, accountKey, filename, data)
	if err != nil {
		return "", err
	}
	imgID := extractUploadedShopeeImageID(upRes)
	if imgID == "" {
		return "", domain.NewUpstreamError(domain.MarketplaceShopee, http.StatusBadGateway, "A Shopee não retornou image_id no upload da imagem.", upRes)
	}
	return imgID, nil
}

func extractUploadedShopeeImageID(res map[string]any) string {
	if res == nil {
		return ""
	}
	if direct := strings.TrimSpace(asString(res["image_id"])); direct != "" {
		return direct
	}
	respObj, _ := res["response"].(map[string]any)
	if respObj == nil {
		return ""
	}
	if info, ok := respObj["image_info"].(map[string]any); ok {
		if id := strings.TrimSpace(asString(info["image_id"])); id != "" {
			return id
		}
	}
	if list, ok := respObj["image_info_list"].([]any); ok && len(list) > 0 {
		if first, ok := list[0].(map[string]any); ok {
			if info, ok := first["image_info"].(map[string]any); ok {
				if id := strings.TrimSpace(asString(info["image_id"])); id != "" {
					return id
				}
			}
		}
	}
	return ""
}
