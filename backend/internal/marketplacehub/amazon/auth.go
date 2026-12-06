package amazon

import (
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

type lwaTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

// BuildAuthURL explains Self-Authorized LWA mode (for single-seller usage, AMAZON_REFRESH_TOKEN
// is generated directly in Seller Central and exchanged automatically without browser redirect).
func (p *Provider) BuildAuthURL(_ context.Context, accountKey string) (domain.AuthURLResult, error) {
	if !p.cfg.IsConfigured() {
		return domain.AuthURLResult{}, domain.NewBadRequest(
			"AMAZON_NOT_CONFIGURED",
			"Configure AMAZON_CLIENT_ID, AMAZON_CLIENT_SECRET, AMAZON_REFRESH_TOKEN e AMAZON_SELLER_ID nas variáveis de ambiente. Para app próprio (Self-Authorized), chame POST /api/v1/auth/amazon/refresh.",
			nil,
		)
	}
	if accountKey == "" {
		accountKey = "default"
	}
	return domain.AuthURLResult{
		Marketplace: domain.MarketplaceAmazon,
		AccountKey:  accountKey,
		AuthURL:     "https://sellercentral.amazon.com.br/apps/manage",
		State:       "self_authorized_lwa",
		ExpiresAt:   time.Now().UTC().Add(15 * time.Minute),
	}, nil
}

// HandleOAuthCallback exchanges a spapi_oauth_code at LWA /auth/o2/token (for OAuth-authorized SP-API apps).
func (p *Provider) HandleOAuthCallback(ctx context.Context, code, _ string) (domain.AuthStatus, error) {
	if !p.cfg.IsConfigured() {
		return domain.AuthStatus{}, domain.NewBadRequest("AMAZON_NOT_CONFIGURED", "Configure AMAZON_CLIENT_ID, AMAZON_CLIENT_SECRET e AMAZON_SELLER_ID.", nil)
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return domain.AuthStatus{}, domain.NewBadRequest("MISSING_OAUTH_PARAMS", "Parâmetro 'spapi_oauth_code' (ou 'code') é obrigatório no callback da Amazon.", nil)
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", p.cfg.ClientID)
	form.Set("client_secret", p.cfg.ClientSecret)

	tr, err := p.exchangeLWAToken(ctx, form)
	if err != nil {
		return domain.AuthStatus{}, err
	}
	return p.persistLWAToken(ctx, "default", tr, p.cfg.RefreshToken)
}

// RefreshAuth exchanges the stored refresh token (or AMAZON_REFRESH_TOKEN from env) via Login with Amazon (LWA).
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
	tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceAmazon, accountKey)
	if err != nil {
		return domain.AuthStatus{}, err
	}
	return p.tokenToStatus(accountKey, tok), nil
}

// ensureAccessToken returns a valid LWA x-amz-access-token, auto-refreshing via AMAZON_REFRESH_TOKEN when needed.
func (p *Provider) ensureAccessToken(ctx context.Context, accountKey string, forceRefresh bool) (string, error) {
	if !p.cfg.IsConfigured() {
		return "", domain.NewUnauthorized(
			"AMAZON_NOT_CONFIGURED",
			"Configure AMAZON_CLIENT_ID, AMAZON_CLIENT_SECRET, AMAZON_REFRESH_TOKEN e AMAZON_SELLER_ID nas variáveis de ambiente.",
		)
	}
	if accountKey == "" {
		accountKey = "default"
	}

	if !forceRefresh {
		tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceAmazon, accountKey)
		if err != nil {
			return "", err
		}
		if tok != nil && !tok.IsExpiredOrExpiring(5*time.Minute) {
			return tok.AccessToken, nil
		}
	}

	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	if !forceRefresh {
		tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceAmazon, accountKey)
		if err == nil && tok != nil && !tok.IsExpiredOrExpiring(5*time.Minute) {
			return tok.AccessToken, nil
		}
	}

	tok, err := p.refreshLocked(ctx, accountKey)
	if err != nil {
		return "", err
	}
	return tok.AccessToken, nil
}

func (p *Provider) refreshLocked(ctx context.Context, accountKey string) (*domain.OAuthToken, error) {
	if !p.cfg.IsConfigured() {
		return nil, domain.NewBadRequest(
			"AMAZON_NOT_CONFIGURED",
			"Configure AMAZON_CLIENT_ID, AMAZON_CLIENT_SECRET, AMAZON_REFRESH_TOKEN e AMAZON_SELLER_ID nas variáveis de ambiente.",
			nil,
		)
	}

	refreshToken := p.cfg.RefreshToken
	if stored, err := p.store.GetOAuthToken(ctx, domain.MarketplaceAmazon, accountKey); err == nil && stored != nil && stored.RefreshToken != "" {
		refreshToken = stored.RefreshToken
	}
	if refreshToken == "" {
		return nil, domain.NewUnauthorized(
			"AMAZON_NO_REFRESH_TOKEN",
			"Informe AMAZON_REFRESH_TOKEN (gerado no Seller Central → Apps & Services → Develop Apps) nas variáveis de ambiente.",
		)
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", p.cfg.ClientID)
	form.Set("client_secret", p.cfg.ClientSecret)

	tr, err := p.exchangeLWAToken(ctx, form)
	if err != nil {
		return nil, err
	}
	if _, err := p.persistLWAToken(ctx, accountKey, tr, refreshToken); err != nil {
		return nil, err
	}
	return p.store.GetOAuthToken(ctx, domain.MarketplaceAmazon, accountKey)
}

func (p *Provider) exchangeLWAToken(ctx context.Context, form url.Values) (*lwaTokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.LWATokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, domain.NewUpstreamError(domain.MarketplaceAmazon, http.StatusBadGateway, "Erro de rede ao conectar no Login with Amazon (LWA).", err.Error())
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var details any
		_ = json.Unmarshal(raw, &details)
		if details == nil {
			details = string(raw)
		}
		return nil, domain.NewUpstreamError(domain.MarketplaceAmazon, resp.StatusCode, "Falha ao obter/renovar token LWA da Amazon.", details)
	}

	var parsed lwaTokenResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode amazon LWA token: %w", err)
	}
	return &parsed, nil
}

func (p *Provider) persistLWAToken(ctx context.Context, accountKey string, tr *lwaTokenResponse, fallbackRefresh string) (domain.AuthStatus, error) {
	refresh := tr.RefreshToken
	if refresh == "" {
		refresh = fallbackRefresh
	}
	expiresIn := tr.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600 // LWA default: 1 hour
	}
	metaBytes, _ := json.Marshal(map[string]any{
		"marketplace_id": p.cfg.MarketplaceID,
		"seller_id":      p.cfg.SellerID,
	})
	tok := domain.OAuthToken{
		Marketplace:  domain.MarketplaceAmazon,
		AccountKey:   accountKey,
		AccessToken:  tr.AccessToken,
		RefreshToken: refresh,
		TokenType:    tr.TokenType,
		ExpiresAt:    time.Now().UTC().Add(time.Duration(expiresIn) * time.Second),
		SellerID:     p.cfg.SellerID,
		SellerName:   "Amazon Seller " + p.cfg.SellerID,
		MetadataJSON: string(metaBytes),
	}
	if err := p.store.UpsertOAuthToken(ctx, tok); err != nil {
		return domain.AuthStatus{}, err
	}
	return p.tokenToStatus(accountKey, &tok), nil
}

func (p *Provider) tokenToStatus(accountKey string, tok *domain.OAuthToken) domain.AuthStatus {
	st := domain.AuthStatus{
		Marketplace: domain.MarketplaceAmazon,
		AccountKey:  accountKey,
		Configured:  p.cfg.IsConfigured(),
		SellerID:    p.cfg.SellerID,
		Metadata: map[string]any{
			"marketplace_id":      p.cfg.MarketplaceID,
			"has_env_refresh_tok": p.cfg.RefreshToken != "",
		},
	}
	if tok != nil && tok.AccessToken != "" {
		st.Authenticated = true
		if tok.SellerID != "" {
			st.SellerID = tok.SellerID
		}
		st.SellerName = tok.SellerName
		exp := tok.ExpiresAt
		st.ExpiresAt = &exp
	}
	return st
}
