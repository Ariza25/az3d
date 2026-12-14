package handlers

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"az3d-backend/database"
	"az3d-backend/internal/marketplaces"
	"az3d-backend/internal/marketplaces/amazon"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	amazonProvider             = "amazon"
	amazonDefaultMarketplaceID = "A2Q3Y263D00KWC"
)

func amazonAppIDFromEnv() string {
	for _, key := range []string{"AMAZON_APP_ID", "AMAZON_CLIENT_ID", "AMAZON_LWA_CLIENT_ID"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func amazonClientSecretFromEnv() string {
	for _, key := range []string{"AMAZON_CLIENT_SECRET", "AMAZON_LWA_CLIENT_SECRET"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

func normalizeAmazonMarketplaceID(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" || strings.EqualFold(clean, "BR") {
		return amazonDefaultMarketplaceID
	}
	return clean
}

func (h *MarketplaceHandler) startAmazonOAuth(c *gin.Context, tenantID uint, fallbackRedirectURI string) {
	if !tenantExists(tenantID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Tenant nao encontrado"})
		return
	}

	appID := amazonAppIDFromEnv()
	clientSecret := amazonClientSecretFromEnv()
	redirectURI := strings.TrimSpace(os.Getenv("AMAZON_REDIRECT_URI"))
	if redirectURI == "" {
		redirectURI = strings.TrimSpace(fallbackRedirectURI)
	}

	missing := missingEnv(map[string]string{
		"AMAZON_CLIENT_ID":     appID,
		"AMAZON_CLIENT_SECRET": clientSecret,
	})
	if len(missing) > 0 {
		c.JSON(http.StatusOK, gin.H{
			"provider":       amazonProvider,
			"state":          "",
			"auth_url":       "",
			"missing_config": missing,
			"mode":           "missing_credentials",
		})
		return
	}

	state, err := randomPaymentOAuthValue(32)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nao foi possivel iniciar a autorizacao da Amazon"})
		return
	}

	_ = database.DB.Where("expires_at < ? OR used_at IS NOT NULL", time.Now().UTC()).Delete(&models.MarketplaceOAuthSession{}).Error
	session := models.MarketplaceOAuthSession{
		StateHash:             hashMarketplaceOAuthState(state),
		TenantID:              tenantID,
		Provider:              amazonProvider,
		EncryptedCodeVerifier: "amazon_lwa_v2",
		ExpiresAt:             time.Now().UTC().Add(marketplaceOAuthSessionTTL),
	}
	if err := database.DB.Create(&session).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nao foi possivel salvar a sessao OAuth da Amazon"})
		return
	}

	sellerCentralURL := strings.TrimRight(strings.TrimSpace(os.Getenv("AMAZON_SELLER_CENTRAL_URL")), "/")
	if sellerCentralURL == "" {
		sellerCentralURL = "https://sellercentral.amazon.com.br"
	}

	params := url.Values{}
	params.Set("application_id", appID)
	params.Set("state", state)
	params.Set("version", "beta")
	if redirectURI != "" {
		params.Set("redirect_uri", redirectURI)
	}

	authURL := sellerCentralURL + "/apps/authorize/consent?" + params.Encode()
	c.JSON(http.StatusOK, gin.H{
		"provider":          amazonProvider,
		"state":             state,
		"auth_url":          authURL,
		"authorization_url": authURL,
		"missing_config":    []string{},
		"mode":              "oauth_url",
	})
}

// GET /api/marketplaces/amazon/oauth/callback
func (h *MarketplaceHandler) AmazonOAuthCallback(c *gin.Context) {
	state := strings.TrimSpace(c.Query("state"))
	code := strings.TrimSpace(c.Query("spapi_oauth_code"))
	if code == "" {
		code = strings.TrimSpace(c.Query("code"))
	}
	sellerID := strings.TrimSpace(c.Query("selling_partner_id"))
	if sellerID == "" {
		sellerID = strings.TrimSpace(c.Query("seller_id"))
	}

	if oauthErr := strings.TrimSpace(c.Query("error")); oauthErr != "" {
		session, _ := consumeMarketplaceOAuthSession(state, amazonProvider)
		h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "denied", session.TenantID)
		return
	}
	if state == "" || code == "" {
		h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "error", 0)
		return
	}

	session, err := consumeMarketplaceOAuthSession(state, amazonProvider)
	if err != nil {
		h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "error", 0)
		return
	}

	account, err := getOrCreateAmazonAccount(session.TenantID)
	if err != nil {
		h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "error", session.TenantID)
		return
	}

	account.AuthCode = code
	if sellerID != "" {
		account.SellerID = sellerID
	}
	account.Marketplace = normalizeAmazonMarketplaceID(account.Marketplace)

	redirectURI := strings.TrimSpace(os.Getenv("AMAZON_REDIRECT_URI"))
	token, err := amazon.New().ExchangeAuthCode(c.Request.Context(), marketplaceAccountFromModel(account), marketplaces.TokenRequest{
		Code:        code,
		RedirectURI: redirectURI,
	})
	if err != nil {
		h.recordAmazonOAuthError(session.TenantID, marketplaceConnectorErrorMessage(err))
		h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "error", session.TenantID)
		return
	}

	applyMarketplaceTokenResult(&account, token)
	if sellerID != "" {
		account.SellerID = sellerID
	}
	account.Marketplace = normalizeAmazonMarketplaceID(account.Marketplace)
	account.IsActive = true
	account.IsConnected = strings.TrimSpace(account.AccessToken) != ""
	account.SyncStatus = "connected"
	account.LastError = ""
	if err := database.DB.Save(&account).Error; err != nil {
		h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "error", session.TenantID)
		return
	}

	h.redirectMarketplaceProviderOAuthResult(c, amazonProvider, "connected", session.TenantID)
}

func getOrCreateAmazonAccount(tenantID uint) (models.MarketplaceAccount, error) {
	var account models.MarketplaceAccount
	err := database.DB.Where("tenant_id = ? AND provider = ?", tenantID, amazonProvider).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		account = models.MarketplaceAccount{
			TenantID:    tenantID,
			Provider:    amazonProvider,
			AccountName: "Amazon Seller",
			Marketplace: amazonDefaultMarketplaceID,
			IsActive:    true,
			SyncCatalog: true,
			SyncOrders:  true,
			SyncStock:   true,
		}
		return account, nil
	}
	return account, err
}

func (h *MarketplaceHandler) recordAmazonOAuthError(tenantID uint, message string) {
	account, err := getOrCreateAmazonAccount(tenantID)
	if err != nil {
		return
	}
	account.IsConnected = false
	account.SyncStatus = "oauth_error"
	account.LastError = message
	_ = database.DB.Save(&account).Error
}
