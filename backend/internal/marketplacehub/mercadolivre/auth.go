package mercadolivre

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

type oauthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	UserID       int64  `json:"user_id"`
	RefreshToken string `json:"refresh_token"`
}

type mlUserMe struct {
	ID       int64    `json:"id"`
	Nickname string   `json:"nickname"`
	SiteID   string   `json:"site_id"`
	Email    string   `json:"email"`
	Tags     []string `json:"tags"`
}

// BuildAuthURL generates a PKCE S256 OAuth 2.0 authorization URL and stores the state in SQLite.
func (p *Provider) BuildAuthURL(ctx context.Context, accountKey string) (domain.AuthURLResult, error) {
	if !p.cfg.IsConfigured() {
		return domain.AuthURLResult{}, domain.NewBadRequest(
			"ML_NOT_CONFIGURED",
			"Configure ML_CLIENT_ID, ML_CLIENT_SECRET e ML_REDIRECT_URI no arquivo .env antes de iniciar o OAuth.",
			nil,
		)
	}
	if accountKey == "" {
		accountKey = "default"
	}

	state, err := randomURLSafe(24)
	if err != nil {
		return domain.AuthURLResult{}, err
	}
	codeVerifier, err := randomURLSafe(48)
	if err != nil {
		return domain.AuthURLResult{}, err
	}
	challengeSum := sha256.Sum256([]byte(codeVerifier))
	codeChallenge := base64.RawURLEncoding.EncodeToString(challengeSum[:])

	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	if err := p.store.SaveOAuthState(ctx, domain.OAuthState{
		State:        state,
		Marketplace:  domain.MarketplaceMercadoLivre,
		AccountKey:   accountKey,
		CodeVerifier: codeVerifier,
		ExpiresAt:    expiresAt,
	}); err != nil {
		return domain.AuthURLResult{}, fmt.Errorf("save oauth state: %w", err)
	}

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", p.cfg.ClientID)
	q.Set("redirect_uri", p.cfg.RedirectURI)
	q.Set("state", state)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")

	authURL := fmt.Sprintf("%s/authorization?%s", p.cfg.AuthBaseURL, q.Encode())
	return domain.AuthURLResult{
		Marketplace: domain.MarketplaceMercadoLivre,
		AccountKey:  accountKey,
		AuthURL:     authURL,
		State:       state,
		ExpiresAt:   expiresAt,
	}, nil
}

// HandleOAuthCallback validates the state, exchanges the authorization code for tokens,
// fetches /users/me (including user_product_seller tag detection), and saves to SQLite.
func (p *Provider) HandleOAuthCallback(ctx context.Context, code, state string) (domain.AuthStatus, error) {
	if strings.TrimSpace(code) == "" || strings.TrimSpace(state) == "" {
		return domain.AuthStatus{}, domain.NewBadRequest("MISSING_OAUTH_PARAMS", "Parâmetros 'code' e 'state' são obrigatórios no callback OAuth.", nil)
	}

	st, err := p.store.ConsumeOAuthState(ctx, state, domain.MarketplaceMercadoLivre)
	if err != nil {
		return domain.AuthStatus{}, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", p.cfg.ClientID)
	form.Set("client_secret", p.cfg.ClientSecret)
	form.Set("code", code)
	form.Set("redirect_uri", p.cfg.RedirectURI)
	form.Set("code_verifier", st.CodeVerifier)

	tokenResp, err := p.exchangeOAuthToken(ctx, form)
	if err != nil {
		return domain.AuthStatus{}, err
	}

	return p.persistTokenAndProfile(ctx, st.AccountKey, tokenResp, "")
}

// RefreshAuth forces a refresh_token grant against Mercado Livre OAuth.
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

// AuthStatus returns whether the Mercado Livre account is configured and connected.
func (p *Provider) AuthStatus(ctx context.Context, accountKey string) (domain.AuthStatus, error) {
	if accountKey == "" {
		accountKey = "default"
	}
	tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceMercadoLivre, accountKey)
	if err != nil {
		return domain.AuthStatus{}, err
	}
	return p.tokenToStatus(accountKey, tok), nil
}

// ensureAccessToken returns a valid access token, refreshing automatically if expiring within 5 minutes.
func (p *Provider) ensureAccessToken(ctx context.Context, accountKey string, forceRefresh bool) (string, error) {
	if accountKey == "" {
		accountKey = "default"
	}

	if !forceRefresh {
		tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceMercadoLivre, accountKey)
		if err != nil {
			return "", err
		}
		if tok == nil {
			return "", domain.NewUnauthorized(
				"ML_NOT_AUTHENTICATED",
				"Conta do Mercado Livre ainda não conectada neste tenant. Conecte sua loja na aba Marketplaces primeiro.",
			)
		}
		if !tok.IsExpiredOrExpiring(5 * time.Minute) {
			return tok.AccessToken, nil
		}
	}

	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()

	// Double-check after acquiring lock in case another goroutine already refreshed.
	if !forceRefresh {
		tok, err := p.store.GetOAuthToken(ctx, domain.MarketplaceMercadoLivre, accountKey)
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
	current, err := p.store.GetOAuthToken(ctx, domain.MarketplaceMercadoLivre, accountKey)
	if err != nil {
		return nil, err
	}
	if current == nil || current.RefreshToken == "" {
		return nil, domain.NewUnauthorized(
			"ML_NO_REFRESH_TOKEN",
			"Não há refresh_token salvo para o Mercado Livre. Reconecte a conta na aba Marketplaces.",
		)
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", p.cfg.ClientID)
	form.Set("client_secret", p.cfg.ClientSecret)
	form.Set("refresh_token", current.RefreshToken)

	tokenResp, err := p.exchangeOAuthToken(ctx, form)
	if err != nil {
		return nil, err
	}

	if _, err := p.persistTokenAndProfile(ctx, accountKey, tokenResp, current.RefreshToken); err != nil {
		return nil, err
	}
	return p.store.GetOAuthToken(ctx, domain.MarketplaceMercadoLivre, accountKey)
}

func (p *Provider) exchangeOAuthToken(ctx context.Context, form url.Values) (*oauthTokenResponse, error) {
	endpoint := p.cfg.APIBaseURL + "/oauth/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, domain.NewUpstreamError(domain.MarketplaceMercadoLivre, http.StatusBadGateway, "Falha de conexão com o OAuth do Mercado Livre.", err.Error())
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var details any
		_ = json.Unmarshal(body, &details)
		if details == nil {
			details = string(body)
		}
		return nil, domain.NewUpstreamError(domain.MarketplaceMercadoLivre, resp.StatusCode, "Erro ao obter/renovar token OAuth no Mercado Livre.", details)
	}

	var parsed oauthTokenResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode ml oauth token: %w", err)
	}
	return &parsed, nil
}

func (p *Provider) persistTokenAndProfile(ctx context.Context, accountKey string, tr *oauthTokenResponse, fallbackRefresh string) (domain.AuthStatus, error) {
	refreshTok := tr.RefreshToken
	if refreshTok == "" {
		refreshTok = fallbackRefresh
	}
	expiresIn := tr.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 21600 // ML default: 6 hours
	}

	sellerID := ""
	if tr.UserID > 0 {
		sellerID = fmt.Sprintf("%d", tr.UserID)
	}
	sellerName := ""
	meta := map[string]any{}

	// Fetch /users/me to populate seller nickname, site_id, and detect user_product_seller.
	if me, err := p.fetchUserMe(ctx, tr.AccessToken); err == nil && me != nil {
		if me.ID > 0 {
			sellerID = fmt.Sprintf("%d", me.ID)
		}
		sellerName = me.Nickname
		isUP := hasTag(me.Tags, "user_product_seller")
		meta["site_id"] = me.SiteID
		meta["tags"] = me.Tags
		meta["user_product_seller"] = isUP
	}

	metaBytes, _ := json.Marshal(meta)
	tok := domain.OAuthToken{
		Marketplace:  domain.MarketplaceMercadoLivre,
		AccountKey:   accountKey,
		AccessToken:  tr.AccessToken,
		RefreshToken: refreshTok,
		TokenType:    tr.TokenType,
		Scope:        tr.Scope,
		ExpiresAt:    time.Now().UTC().Add(time.Duration(expiresIn) * time.Second),
		SellerID:     sellerID,
		SellerName:   sellerName,
		MetadataJSON: string(metaBytes),
	}
	if err := p.store.UpsertOAuthToken(ctx, tok); err != nil {
		return domain.AuthStatus{}, fmt.Errorf("persist ml oauth token: %w", err)
	}
	return p.tokenToStatus(accountKey, &tok), nil
}

func (p *Provider) fetchUserMe(ctx context.Context, accessToken string) (*mlUserMe, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.APIBaseURL+"/users/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("users/me returned %d", resp.StatusCode)
	}
	var me mlUserMe
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		return nil, err
	}
	return &me, nil
}

func (p *Provider) tokenToStatus(accountKey string, tok *domain.OAuthToken) domain.AuthStatus {
	st := domain.AuthStatus{
		Marketplace: domain.MarketplaceMercadoLivre,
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

func hasTag(tags []string, target string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), target) {
			return true
		}
	}
	return false
}

func randomURLSafe(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
