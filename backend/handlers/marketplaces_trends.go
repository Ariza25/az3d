package handlers

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"az3d-backend/internal/marketplaces/amazon"
	"az3d-backend/internal/marketplaces/mercadolivre"
	"az3d-backend/internal/marketplaces/shopee"

	"github.com/gin-gonic/gin"
)

type trendingKeywordResponse struct {
	Keyword     string `json:"keyword"`
	URL         string `json:"url,omitempty"`
	Category    string `json:"category,omitempty"`
	Rank        int    `json:"rank"`
	Status      string `json:"status"`
	SearchVol   int    `json:"search_vol"`
	VolumeTrend []int  `json:"volume_trend"`
	Source      string `json:"source,omitempty"`
}

func (h *MarketplaceHandler) fetchOfficialOrReferenceTrends(c *gin.Context, provider, categoryID string) ([]trendingKeywordResponse, error) {
	ctx := c.Request.Context()
	switch provider {
	case "shopee":
		conn := shopee.New()
		shTrends, err := conn.FetchTrends(ctx, categoryID)
		if err != nil {
			return nil, err
		}
		out := make([]trendingKeywordResponse, 0, len(shTrends))
		for _, t := range shTrends {
			out = append(out, trendingKeywordResponse{
				Keyword:     t.Keyword,
				URL:         "https://shopee.com.br/search?keyword=" + url.QueryEscape(t.Keyword),
				Category:    t.Category,
				Rank:        t.Rank,
				Status:      t.Status,
				SearchVol:   t.SearchVol,
				VolumeTrend: t.VolumeTrend,
				Source:      t.Source,
			})
		}
		return out, nil
	case "amazon":
		conn := amazon.New()
		amzTrends, err := conn.FetchTrends(ctx, categoryID)
		if err != nil {
			return nil, err
		}
		out := make([]trendingKeywordResponse, 0, len(amzTrends))
		for _, t := range amzTrends {
			out = append(out, trendingKeywordResponse{
				Keyword:     t.Keyword,
				URL:         "https://www.amazon.com.br/s?k=" + url.QueryEscape(t.Keyword),
				Category:    t.Category,
				Rank:        t.Rank,
				Status:      t.Status,
				SearchVol:   t.SearchVol,
				VolumeTrend: t.VolumeTrend,
				Source:      "reference_catalog",
			})
		}
		return out, nil
	default:
		tenantID := getTenantID(c)
		var meliToken string
		if tenantID > 0 {
			if account, err := getOrCreateMercadoLivreAccount(tenantID); err == nil && account.IsConnected {
				_ = h.ensureFreshMarketplaceToken(ctx, &account)
				meliToken = account.AccessToken
			}
		}
		conn := mercadolivre.New()
		mlTrends, err := conn.FetchTrendsWithToken(ctx, categoryID, meliToken)
		if err != nil {
			return nil, err
		}
		out := make([]trendingKeywordResponse, 0, len(mlTrends))
		for _, t := range mlTrends {
			out = append(out, trendingKeywordResponse{
				Keyword:     t.Keyword,
				URL:         t.URL,
				Category:    t.Category,
				Rank:        t.Rank,
				Status:      t.Status,
				SearchVol:   t.SearchVol,
				VolumeTrend: t.VolumeTrend,
				Source:      t.Source,
			})
		}
		return out, nil
	}
}

// GetMLTrends returns current search trends via official API (when authenticated) or local reference catalog.
func (h *MarketplaceHandler) GetMLTrends(c *gin.Context) {
	provider := strings.ToLower(c.Query("provider"))
	if provider == "" {
		provider = "mercadolivre"
	}
	categoryID := c.Query("category")

	trends, err := h.fetchOfficialOrReferenceTrends(c, provider, categoryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Falha ao buscar tendências: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"provider": provider,
		"category": categoryID,
		"trends":   trends,
	})
}

// RefreshMarketplaceTrends refreshes marketplace trends using official API endpoints only (no web scraping/crawler).
func (h *MarketplaceHandler) RefreshMarketplaceTrends(c *gin.Context) {
	provider := strings.ToLower(c.Query("provider"))
	if provider == "" {
		provider = "mercadolivre"
	}
	categoryID := c.Query("category")

	trends, err := h.fetchOfficialOrReferenceTrends(c, provider, categoryID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Falha ao atualizar tendências: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":  "Tendências atualizadas via API oficial",
		"provider": provider,
		"category": categoryID,
		"trends":   trends,
	})
}

// GetMLSearchInsights returns detailed competitor and price analysis for a keyword
func (h *MarketplaceHandler) GetMLSearchInsights(c *gin.Context) {
	provider := strings.ToLower(c.Query("provider"))
	if provider == "" {
		provider = "mercadolivre"
	}
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		query = "impressao 3d"
	}

	if provider == "shopee" {
		conn := shopee.New()
		insights, err := conn.FetchSearchInsights(c.Request.Context(), query)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Falha ao analisar concorrência da Shopee: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, insights)
		return
	}

	if provider == "amazon" {
		conn := amazon.New()
		insights, err := conn.FetchSearchInsights(c.Request.Context(), query)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Falha ao analisar concorrência da Amazon: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, insights)
		return
	}

	tenantID := getTenantID(c)
	var meliToken string
	if tenantID > 0 {
		if account, err := getOrCreateMercadoLivreAccount(tenantID); err == nil && account.IsConnected {
			_ = h.ensureFreshMarketplaceToken(c.Request.Context(), &account)
			meliToken = account.AccessToken
		}
	}

	conn := mercadolivre.New()
	insights, err := conn.FetchSearchInsightsWithToken(c.Request.Context(), query, meliToken)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Falha ao analisar concorrência do Mercado Livre: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, insights)
}

// AuditMLListing performs SEO & health score audit on a product listing
func (h *MarketplaceHandler) AuditMLListing(c *gin.Context) {
	provider := strings.ToLower(c.Query("provider"))
	title := c.Query("title")
	if title == "" {
		title = "Suporte de Headset Gamer 3D Universal PLA"
	}

	priceStr := c.Query("price")
	price, _ := strconv.ParseFloat(priceStr, 64)
	if price <= 0 {
		price = 69.90
	}

	imagesStr := c.Query("images")
	images, _ := strconv.Atoi(imagesStr)
	if images <= 0 {
		images = 4
	}

	freeShipping := c.Query("free_shipping") == "true"
	fullShipping := c.Query("full_shipping") == "true"
	material := c.Query("material")

	if provider == "shopee" {
		audit := shopee.AuditShopeeListing(title, price, images, freeShipping, fullShipping, material)
		c.JSON(http.StatusOK, audit)
		return
	}

	if provider == "amazon" {
		audit := amazon.AuditAmazonListing(title, price, images, freeShipping, fullShipping, material)
		c.JSON(http.StatusOK, audit)
		return
	}

	audit := mercadolivre.AuditListing(title, price, images, freeShipping, fullShipping, material)
	c.JSON(http.StatusOK, audit)
}

// GetMLProductOpportunities returns high-demand 3D printing product opportunities
func (h *MarketplaceHandler) GetMLProductOpportunities(c *gin.Context) {
	provider := strings.ToLower(c.Query("provider"))
	category := c.Query("category")

	if provider == "shopee" {
		opps := shopee.GetShopeeProductOpportunities(category)
		c.JSON(http.StatusOK, gin.H{
			"provider":      "shopee",
			"category":      category,
			"opportunities": opps,
		})
		return
	}

	if provider == "amazon" {
		opps := amazon.GetAmazonProductOpportunities(category)
		c.JSON(http.StatusOK, gin.H{
			"provider":      "amazon",
			"category":      category,
			"opportunities": opps,
		})
		return
	}

	opps := mercadolivre.GetProductOpportunities(category)
	c.JSON(http.StatusOK, gin.H{
		"provider":      "mercadolivre",
		"category":      category,
		"opportunities": opps,
	})
}
