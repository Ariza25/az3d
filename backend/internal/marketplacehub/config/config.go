package config

import (
	"os"
	"strings"
)

type MercadoLivreConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
	SiteID       string
	AuthBaseURL  string
	APIBaseURL   string
}

func (c MercadoLivreConfig) IsConfigured() bool {
	return strings.TrimSpace(c.ClientID) != "" && strings.TrimSpace(c.ClientSecret) != ""
}

type ShopeeConfig struct {
	PartnerID   string
	PartnerKey  string
	RedirectURI string
	APIBaseURL  string
}

func (c ShopeeConfig) IsConfigured() bool {
	return strings.TrimSpace(c.PartnerID) != "" && strings.TrimSpace(c.PartnerKey) != ""
}

type AmazonConfig struct {
	ClientID      string
	ClientSecret  string
	RefreshToken  string
	SellerID      string
	MarketplaceID string
	APIBaseURL    string
	LWATokenURL   string
}

func (c AmazonConfig) IsConfigured() bool {
	return strings.TrimSpace(c.ClientID) != "" && strings.TrimSpace(c.ClientSecret) != ""
}

// LoadFromEnv loads marketplace hub credentials from standard AZ3D / marketplace env vars.
func LoadFromEnv() (MercadoLivreConfig, ShopeeConfig, AmazonConfig) {
	ml := MercadoLivreConfig{
		ClientID:     firstEnv("MELI_CLIENT_ID", "ML_CLIENT_ID"),
		ClientSecret: firstEnv("MELI_CLIENT_SECRET", "ML_CLIENT_SECRET"),
		RedirectURI:  firstEnv("MELI_REDIRECT_URI", "ML_REDIRECT_URI"),
		SiteID:       firstEnvOrDefault("MLB", "MELI_SITE_ID", "ML_SITE_ID"),
		AuthBaseURL:  strings.TrimRight(firstEnvOrDefault("https://auth.mercadolivre.com.br", "MELI_AUTH_BASE_URL", "ML_AUTH_BASE_URL"), "/"),
		APIBaseURL:   strings.TrimRight(firstEnvOrDefault("https://api.mercadolibre.com", "MELI_API_BASE_URL", "ML_API_BASE_URL"), "/"),
	}
	sh := ShopeeConfig{
		PartnerID:   firstEnv("SHOPEE_PARTNER_ID"),
		PartnerKey:  firstEnv("SHOPEE_PARTNER_KEY"),
		RedirectURI: firstEnv("SHOPEE_REDIRECT_URI"),
		APIBaseURL:  strings.TrimRight(firstEnvOrDefault("https://partner.shopeemobile.com", "SHOPEE_API_BASE_URL"), "/"),
	}
	amzMarketplace := firstEnvOrDefault("A2Q3Y263D00KWC", "AMAZON_MARKETPLACE_ID")
	if strings.EqualFold(amzMarketplace, "BR") {
		amzMarketplace = "A2Q3Y263D00KWC"
	}
	amz := AmazonConfig{
		ClientID:      firstEnv("AMAZON_CLIENT_ID", "AMAZON_LWA_CLIENT_ID", "AMAZON_APP_ID"),
		ClientSecret:  firstEnv("AMAZON_CLIENT_SECRET", "AMAZON_LWA_CLIENT_SECRET"),
		RefreshToken:  firstEnv("AMAZON_REFRESH_TOKEN"),
		SellerID:      firstEnv("AMAZON_SELLER_ID"),
		MarketplaceID: amzMarketplace,
		APIBaseURL:    strings.TrimRight(firstEnvOrDefault("https://sellingpartnerapi-na.amazon.com", "AMAZON_API_BASE_URL", "AMAZON_SP_API_BASE_URL"), "/"),
		LWATokenURL:   strings.TrimRight(firstEnvOrDefault("https://api.amazon.com/auth/o2/token", "AMAZON_LWA_TOKEN_URL"), "/"),
	}
	return ml, sh, amz
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func firstEnvOrDefault(fallback string, keys ...string) string {
	if v := firstEnv(keys...); v != "" {
		return v
	}
	return fallback
}
