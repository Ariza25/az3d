package shopee

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

type tokenResponse struct {
	Error        string `json:"error"`
	Message      string `json:"message"`
	RequestID    string `json:"request_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpireIn     int    `json:"expire_in"`
	ShopID       int64  `json:"shop_id"`
}

// Sign computes the Shopee Open Platform v2 HMAC-SHA256 request signature.
// Public APIs: partner_id + path + timestamp
// Shop APIs:   partner_id + path + timestamp + access_token + shop_id
func (p *Provider) Sign(apiPath string, timestamp int64, accessToken, shopID string) string {
	base := fmt.Sprintf("%s%s%d%s%s", p.cfg.PartnerID, apiPath, timestamp, accessToken, shopID)
	mac := hmac.New(sha256.New, []byte(p.cfg.PartnerKey))
	_, _ = mac.Write([]byte(base))
	return hex.EncodeToString(mac.Sum(nil))
}

func (p *Provider) partnerIDInt() (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(p.cfg.PartnerID), 10, 64)
	if err != nil || id <= 0 {
		return 0, domain.NewBadRequest("INVALID_SHOPEE_PARTNER_ID", "SHOPEE_PARTNER_ID deve ser um número inteiro válido.", nil)
	}
	return id, nil
}

// BuildAuthURL generates a signed Shopee Open Platform v2 Shop Authorization URL.
func (p *Provider) BuildAuthURL(_ context.Context, accountKey string) (domain.AuthURLResult, error) {
	if !p.cfg.IsConfigured() {
		return domain.AuthURLResult{}, domain.NewBadRequest(
			"SHOPEE_NOT_CONFIGURED",
			"Configure SHOPEE_PARTNER_ID, SHOPEE_PARTNER_KEY e SHOPEE_REDIRECT_URI nas variáveis de ambiente.",
			nil,
		)
	}
	if accountKey == "" {
		accountKey = "default"
	}

	const authPath = "/api/v2/shop/auth_partner"
	ts := time.Now().UTC().Unix()
	sign := p.Sign(authPath, ts, "", "")

	q := url.Values{}
	q.Set("partner_id", p.cfg.PartnerID)
	q.Set("timestamp", strconv.FormatInt(ts, 10))
	q.Set("sign", sign)
	q.Set("redirect", p.cfg.RedirectURI)

	return domain.AuthURLResult{
		Marketplace: domain.MarketplaceShopee,
		AccountKey:  accountKey,
		AuthURL:     fmt.Sprintf("%s%s?%s", p.cfg.APIBaseURL, authPath, q.Encode()),
		State:       fmt.Sprintf("ts_%d", ts),
		ExpiresAt:   time.Now().UTC().Add(5 * time.Minute),
	}, nil
}

// HandleOAuthCallback exchanges Shopee's authorization code + shop_id via POST /api/v2/auth/token/get.
// Note: Shopee returns ?code=...&shop_id=... in the callback query string; shopIDStr is passed as the second parameter.
func (p *Provider) HandleOAuthCallback(ctx context.Context, code, shopIDStr string) (domain.AuthStatus, error) {
	if !p.cfg.IsConfigured() {
		return domain.AuthStatus{}, domain.NewBadRequest("SHOPEE_NOT_CONFIGURED", "Configure SHOPEE_PARTNER_ID e SHOPEE_PARTNER_KEY.", nil)
	}
	code = strings.TrimSpace(code)
	shopIDStr = strings.TrimSpace(shopIDStr)
	if code == "" || shopIDStr == "" {
		return domain.AuthStatus{}, domain.NewBadRequest("MISSING_OAUTH_PARAMS", "Parâmetros 'code' e 'shop_id' são obrigatórios no callback da Shopee.", nil)
	}

	partnerID, err := p.partnerIDInt()
	if err != nil {
		return domain.AuthStatus{}, err
	}
	shopID, err := strconv.ParseInt(shopIDStr, 10, 64)
	if err != nil || shopID <= 0 {
		return domain.AuthStatus{}, domain.NewBadRequest("INVALID_SHOP_ID", "Parâmetro 'shop_id' da Shopee deve ser numérico.", nil)
	}

	res, err := p.doPublicPOST(ctx, "/api/v2/auth/token/get", map[string]any{
		"code":       code,
		"shop_id":    shopID,
		"partner_id": partnerID,
	})
	if err != nil {
		return domain.AuthStatus{}, err
	}

	var parsed tokenResponse
	if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
		return domain.AuthStatus{}, fmt.Errorf("decode shopee token response: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || parsed.Error != "" || parsed.AccessToken == "" {
		return domain.AuthStatus{}, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Erro ao obter token na Shopee (%s: %s).", parsed.Error, parsed.Message),
			res.JSON,
		)
	}

	if parsed.ShopID == 0 {
		parsed.ShopID = shopID
	}
	return p.persistToken(ctx, "default", &parsed, "")
}

// RefreshAuth forces a refresh via POST /api/v2/auth/access_token/get.
func (p *Provider) RefreshAuth(ctx context.Context, accountKey string) (domain.AuthStatus, error) {
	if accountKey == "" {
		accountKey = "default"
	}
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	tok, err := p.refreshLocked(ctx, accountKey)
	if err != nil {
		return domain.AuthStatus{}, err
	}
	return p.tokenToStatus(accountKey, tok), nil
}

func (p *Provider) AuthStatus(ctx context.Context, accountKey string) (domain.AuthStatus, error) {
	if accountKey == "" {
		accountKey = "default"
	}
	tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceShopee, accountKey)
	if err != nil {
		return domain.AuthStatus{}, err
	}
	return p.tokenToStatus(accountKey, tok), nil
}

func (p *Provider) ensureShopToken(ctx context.Context, accountKey string, forceRefresh bool) (accessToken string, shopID string, err error) {
	if accountKey == "" {
		accountKey = "default"
	}
	if !forceRefresh {
		tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceShopee, accountKey)
		if err != nil {
			return "", "", err
		}
		if tok == nil || tok.AccessToken == "" || tok.SellerID == "" {
			return "", "", domain.NewUnauthorized(
				"SHOPEE_NOT_AUTHENTICATED",
				"Loja da Shopee ainda não conectada neste tenant. Conecte a Shopee na aba Marketplaces primeiro.",
			)
		}
		if !tok.IsExpiredOrExpiring(5 * time.Minute) {
			return tok.AccessToken, tok.SellerID, nil
		}
	}

	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	if !forceRefresh {
		tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceShopee, accountKey)
		if err == nil && tok != nil && !tok.IsExpiredOrExpiring(5*time.Minute) {
			return tok.AccessToken, tok.SellerID, nil
		}
	}

	tok, err := p.refreshLocked(ctx, accountKey)
	if err != nil {
		return "", "", err
	}
	return tok.AccessToken, tok.SellerID, nil
}

func (p *Provider) refreshLocked(ctx context.Context, accountKey string) (*domain.OAuthToken, error) {
	current, err := p.store.GetOAuthToken(ctx, domain.MarketplaceShopee, accountKey)
	if err != nil {
		return nil, err
	}
	if current == nil || current.RefreshToken == "" || current.SellerID == "" {
		return nil, domain.NewUnauthorized(
			"SHOPEE_NO_REFRESH_TOKEN",
			"Não há refresh_token salvo para a Shopee. Reconecte sua conta na aba Marketplaces.",
		)
	}

	partnerID, err := p.partnerIDInt()
	if err != nil {
		return nil, err
	}
	shopID, err := strconv.ParseInt(current.SellerID, 10, 64)
	if err != nil || shopID <= 0 {
		return nil, domain.NewBadRequest("INVALID_STORED_SHOP_ID", "shop_id salvo inválido.", nil)
	}

	res, err := p.doPublicPOST(ctx, "/api/v2/auth/access_token/get", map[string]any{
		"refresh_token": current.RefreshToken,
		"shop_id":       shopID,
		"partner_id":    partnerID,
	})
	if err != nil {
		return nil, err
	}

	var parsed tokenResponse
	if err := json.Unmarshal(res.RawBody, &parsed); err != nil {
		return nil, fmt.Errorf("decode shopee refresh response: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || parsed.Error != "" || parsed.AccessToken == "" {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao renovar token na Shopee (%s: %s).", parsed.Error, parsed.Message),
			res.JSON,
		)
	}
	if parsed.ShopID == 0 {
		parsed.ShopID = shopID
	}

	if _, err := p.persistToken(ctx, accountKey, &parsed, current.RefreshToken); err != nil {
		return nil, err
	}
	return p.store.GetOAuthToken(ctx, domain.MarketplaceShopee, accountKey)
}

func (p *Provider) persistToken(ctx context.Context, accountKey string, tr *tokenResponse, fallbackRefresh string) (domain.AuthStatus, error) {
	refresh := tr.RefreshToken
	if refresh == "" {
		refresh = fallbackRefresh
	}
	expireIn := tr.ExpireIn
	if expireIn <= 0 {
		expireIn = 14400 // Shopee default: 4 hours
	}
	shopIDStr := strconv.FormatInt(tr.ShopID, 10)
	metaBytes, _ := json.Marshal(map[string]any{"shop_id": tr.ShopID})

	tok := domain.OAuthToken{
		Marketplace:  domain.MarketplaceShopee,
		AccountKey:   accountKey,
		AccessToken:  tr.AccessToken,
		RefreshToken: refresh,
		TokenType:    "bearer",
		ExpiresAt:    time.Now().UTC().Add(time.Duration(expireIn) * time.Second),
		SellerID:     shopIDStr,
		SellerName:   "Shop #" + shopIDStr,
		MetadataJSON: string(metaBytes),
	}
	if err := p.store.UpsertOAuthToken(ctx, tok); err != nil {
		return domain.AuthStatus{}, fmt.Errorf("persist shopee token: %w", err)
	}
	return p.tokenToStatus(accountKey, &tok), nil
}

func (p *Provider) tokenToStatus(accountKey string, tok *domain.OAuthToken) domain.AuthStatus {
	st := domain.AuthStatus{
		Marketplace: domain.MarketplaceShopee,
		AccountKey:  accountKey,
		Configured:  p.cfg.IsConfigured(),
	}
	if tok != nil && tok.AccessToken != "" {
		st.Authenticated = true
		st.SellerID = tok.SellerID
		st.SellerName = tok.SellerName
		exp := tok.ExpiresAt
		st.ExpiresAt = &exp
		if tok.MetadataJSON != "" {
			var meta map[string]any
			if err := json.Unmarshal([]byte(tok.MetadataJSON), &meta); err == nil {
				st.Metadata = meta
			}
		}
	}
	return st
}
