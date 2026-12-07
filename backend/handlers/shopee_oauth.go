package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"az3d-backend/database"
	"az3d-backend/internal/marketplaces"
	"az3d-backend/internal/marketplaces/shopee"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const shopeeProvider = "shopee"

func (h *MarketplaceHandler) startShopeeOAuth(c *gin.Context, tenantID uint, fallbackRedirectURI string) {
	if !tenantExists(tenantID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Tenant nao encontrado"})
		return
	}
	partnerID := strings.TrimSpace(os.Getenv("SHOPEE_PARTNER_ID"))
	partnerKey := strings.TrimSpace(os.Getenv("SHOPEE_PARTNER_KEY"))
	redirectURI := strings.TrimSpace(os.Getenv("SHOPEE_REDIRECT_URI"))
	if redirectURI == "" {
		redirectURI = strings.TrimSpace(fallbackRedirectURI)
	}
	missing := missingEnv(map[string]string{
		"SHOPEE_PARTNER_ID":   partnerID,
		"SHOPEE_PARTNER_KEY":  partnerKey,
		"SHOPEE_REDIRECT_URI": redirectURI,
	})
	if len(missing) > 0 {
		c.JSON(http.StatusOK, gin.H{
			"provider":       shopeeProvider,
			"state":          "",
			"auth_url":       "",
			"missing_config": missing,
			"mode":           "missing_credentials",
		})
		return
	}

	state, err := randomPaymentOAuthValue(32)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nao foi possivel iniciar a autorizacao da Shopee"})
		return
	}

	_ = database.DB.Where("expires_at < ? OR used_at IS NOT NULL", time.Now().UTC()).Delete(&models.MarketplaceOAuthSession{}).Error
	session := models.MarketplaceOAuthSession{
		StateHash:             hashMarketplaceOAuthState(state),
		TenantID:              tenantID,
		Provider:              shopeeProvider,
		EncryptedCodeVerifier: "shopee_hmac_v2",
		ExpiresAt:             time.Now().UTC().Add(marketplaceOAuthSessionTTL),
	}
	if err := database.DB.Create(&session).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Nao foi possivel salvar a sessao OAuth da Shopee"})
		return
	}

	redirectParsed, err := url.Parse(redirectURI)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "SHOPEE_REDIRECT_URI invalida"})
		return
	}
	rq := redirectParsed.Query()
	rq.Set("state", state)
	redirectParsed.RawQuery = rq.Encode()

	host := strings.TrimRight(strings.TrimSpace(os.Getenv("SHOPEE_API_BASE_URL")), "/")
	if host == "" {
		host = "https://partner.shopeemobile.com"
	}
	const authPath = "/api/v2/shop/auth_partner"
	timestamp := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	base := partnerID + authPath + timestamp
	mac := hmac.New(sha256.New, []byte(partnerKey))
	_, _ = mac.Write([]byte(base))

	params := url.Values{}
	params.Set("partner_id", partnerID)
	params.Set("timestamp", timestamp)
	params.Set("sign", hex.EncodeToString(mac.Sum(nil)))
	params.Set("redirect", redirectParsed.String())

	authURL := host + authPath + "?" + params.Encode()
	c.JSON(http.StatusOK, gin.H{
		"provider":          shopeeProvider,
		"state":             state,
		"auth_url":          authURL,
		"authorization_url": authURL,
		"missing_config":    []string{},
		"mode":              "oauth_url",
	})
}

// GET /api/marketplaces/shopee/oauth/callback
func (h *MarketplaceHandler) ShopeeOAuthCallback(c *gin.Context) {
	state := strings.TrimSpace(c.Query("state"))
	code := strings.TrimSpace(c.Query("code"))
	shopID := strings.TrimSpace(c.Query("shop_id"))
	if shopID == "" {
		shopID = strings.TrimSpace(c.Query("main_account_id"))
	}

	if oauthErr := strings.TrimSpace(c.Query("error")); oauthErr != "" {
		session, _ := consumeMarketplaceOAuthSession(state, shopeeProvider)
		h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "denied", session.TenantID)
		return
	}
	if state == "" || code == "" || shopID == "" {
		h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "error", 0)
		return
	}

	session, err := consumeMarketplaceOAuthSession(state, shopeeProvider)
	if err != nil {
		h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "error", 0)
		return
	}

	account, err := getOrCreateShopeeAccount(session.TenantID)
	if err != nil {
		h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "error", session.TenantID)
		return
	}

	account.AuthCode = code
	account.ShopID = shopID
	account.SellerID = shopID

	token, err := shopee.New().ExchangeAuthCode(c.Request.Context(), marketplaceAccountFromModel(account), marketplaces.TokenRequest{
		Code: code,
	})
	if err != nil {
		h.recordShopeeOAuthError(session.TenantID, marketplaceConnectorErrorMessage(err))
		h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "error", session.TenantID)
		return
	}

	applyMarketplaceTokenResult(&account, token)
	account.ShopID = shopID
	account.SellerID = shopID
	account.IsActive = true
	account.IsConnected = strings.TrimSpace(account.AccessToken) != ""
	account.SyncStatus = "connected"
	account.LastError = ""
	if err := database.DB.Save(&account).Error; err != nil {
		h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "error", session.TenantID)
		return
	}

	h.redirectMarketplaceProviderOAuthResult(c, shopeeProvider, "connected", session.TenantID)
}

func getOrCreateShopeeAccount(tenantID uint) (models.MarketplaceAccount, error) {
	var account models.MarketplaceAccount
	err := database.DB.Where("tenant_id = ? AND provider = ?", tenantID, shopeeProvider).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		account = models.MarketplaceAccount{
			TenantID:    tenantID,
			Provider:    shopeeProvider,
			AccountName: "Shopee",
			Marketplace: "BR",
			IsActive:    true,
			SyncCatalog: true,
			SyncOrders:  true,
			SyncStock:   true,
		}
		return account, nil
	}
	return account, err
}

func (h *MarketplaceHandler) recordShopeeOAuthError(tenantID uint, message string) {
	account, err := getOrCreateShopeeAccount(tenantID)
	if err != nil {
		return
	}
	account.IsConnected = false
	account.SyncStatus = "oauth_error"
	account.LastError = message
	_ = database.DB.Save(&account).Error
}

func (h *MarketplaceHandler) redirectMarketplaceProviderOAuthResult(c *gin.Context, provider, result string, tenantID uint) {
	baseURL := "http://localhost:5173"
	if h != nil && h.cfg != nil && strings.TrimSpace(h.cfg.FrontendBaseURL) != "" {
		baseURL = strings.TrimRight(h.cfg.FrontendBaseURL, "/")
	}
	params := url.Values{
		"section":           {"marketplaces"},
		"marketplace_oauth": {result},
		"provider":          {provider},
	}
	if tenantID > 0 {
		params.Set("tenant_id", strconv.FormatUint(uint64(tenantID), 10))
	}
	http.Redirect(c.Writer, c.Request, baseURL+"/admin?"+params.Encode(), http.StatusSeeOther)
}
