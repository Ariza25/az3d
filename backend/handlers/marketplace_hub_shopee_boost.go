package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"az3d-backend/config"
	"az3d-backend/database"
	hubdomain "az3d-backend/internal/marketplacehub/domain"
	hubshopee "az3d-backend/internal/marketplacehub/shopee"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type shopeeAutoBoostConfigDTO struct {
	Enabled        bool                       `json:"enabled"`
	Mode           string                     `json:"mode"`
	MaxItems       int                        `json:"max_items"`
	PinnedItemIDs  []int64                    `json:"pinned_item_ids"`
	LastRunAt      *time.Time                 `json:"last_run_at,omitempty"`
	LastStatus     string                     `json:"last_status"`
	LastMessage    string                     `json:"last_message"`
	NextEligibleAt *time.Time                 `json:"next_eligible_at,omitempty"`
	LastResult     *hubshopee.AutoBoostResult `json:"last_result,omitempty"`
}

type shopeeAutoBoostConfigInput struct {
	Enabled       *bool   `json:"enabled"`
	Mode          string  `json:"mode"`
	MaxItems      int     `json:"max_items"`
	PinnedItemIDs []int64 `json:"pinned_item_ids"`
}

func getOrCreateShopeeAutoBoostConfig(tenantID uint) (models.ShopeeAutoBoostConfig, error) {
	var cfg models.ShopeeAutoBoostConfig
	if database.DB == nil {
		return models.ShopeeAutoBoostConfig{TenantID: tenantID, Mode: "top_sales", MaxItems: hubshopee.ShopeeMaxBoostSlots, LastStatus: "idle"}, nil
	}
	err := database.DB.Where("tenant_id = ?", tenantID).First(&cfg).Error
	if err == nil {
		if cfg.Mode == "" {
			cfg.Mode = "top_sales"
		}
		if cfg.MaxItems <= 0 || cfg.MaxItems > hubshopee.ShopeeMaxBoostSlots {
			cfg.MaxItems = hubshopee.ShopeeMaxBoostSlots
		}
		return cfg, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, err
	}
	cfg = models.ShopeeAutoBoostConfig{
		TenantID:   tenantID,
		Enabled:    false,
		Mode:       "top_sales",
		MaxItems:   hubshopee.ShopeeMaxBoostSlots,
		LastStatus: "idle",
	}
	if createErr := database.DB.Create(&cfg).Error; createErr != nil {
		return cfg, createErr
	}
	return cfg, nil
}

func parsePinnedItemIDs(raw string) []int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []int64{}
	}
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil || ids == nil {
		return []int64{}
	}
	return ids
}

func toShopeeAutoBoostDTO(cfg models.ShopeeAutoBoostConfig) shopeeAutoBoostConfigDTO {
	dto := shopeeAutoBoostConfigDTO{
		Enabled:        cfg.Enabled,
		Mode:           cfg.Mode,
		MaxItems:       cfg.MaxItems,
		PinnedItemIDs:  parsePinnedItemIDs(cfg.PinnedItemIDs),
		LastRunAt:      cfg.LastRunAt,
		LastStatus:     cfg.LastStatus,
		LastMessage:    cfg.LastMessage,
		NextEligibleAt: cfg.NextEligibleAt,
	}
	if dto.Mode == "" {
		dto.Mode = "top_sales"
	}
	if dto.MaxItems <= 0 || dto.MaxItems > hubshopee.ShopeeMaxBoostSlots {
		dto.MaxItems = hubshopee.ShopeeMaxBoostSlots
	}
	if strings.TrimSpace(cfg.LastResultJSON) != "" {
		var last hubshopee.AutoBoostResult
		if err := json.Unmarshal([]byte(cfg.LastResultJSON), &last); err == nil {
			dto.LastResult = &last
		}
	}
	return dto
}

func (h *MarketplaceHubHandler) executeShopeeAutoBoostForTenant(ctx context.Context, tenantID uint, cfg *models.ShopeeAutoBoostConfig) (hubshopee.AutoBoostResult, error) {
	_, _, shProv, _ := h.buildProviders()
	accountKey := fmt.Sprintf("tenant_%d", tenantID)
	tCtx := hubdomain.WithTenantID(ctx, tenantID)

	opts := hubshopee.AutoBoostOptions{
		AccountKey:    accountKey,
		Mode:          cfg.Mode,
		MaxItems:      cfg.MaxItems,
		PinnedItemIDs: parsePinnedItemIDs(cfg.PinnedItemIDs),
	}

	res, err := shProv.RunAutoBoost(tCtx, opts)
	now := time.Now().UTC()
	cfg.LastRunAt = &now

	if err != nil {
		cfg.LastStatus = "error"
		cfg.LastMessage = err.Error()
		if database.DB != nil && cfg.ID > 0 {
			_ = database.DB.Save(cfg).Error
		}
		return res, err
	}

	cfg.LastStatus = res.Status
	cfg.LastMessage = res.Message
	if res.NextAvailableInSec > 0 {
		next := now.Add(time.Duration(res.NextAvailableInSec) * time.Second)
		cfg.NextEligibleAt = &next
	} else {
		cfg.NextEligibleAt = nil
	}

	// Store compact summary (strip full candidate catalog to keep DB row lightweight).
	compact := res
	compact.Candidates = nil
	if raw, mErr := json.Marshal(compact); mErr == nil {
		cfg.LastResultJSON = string(raw)
	}

	if database.DB != nil && cfg.ID > 0 {
		_ = database.DB.Save(cfg).Error
	}
	return res, nil
}

// GET /api/admin/marketplace-hub/shopee/boost
// Returns tenant auto-boost config, live currently-boosted slots, and top active items ranked by sales.
func (h *MarketplaceHubHandler) ShopeeGetAutoBoostStatus(c *gin.Context) {
	tenantID := getTenantID(c)
	cfg, err := getOrCreateShopeeAutoBoostConfig(tenantID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuração de Auto-Boost da Shopee"})
		return
	}

	ctx, accountKey := h.tenantCtx(c)
	_, _, shProv, _ := h.buildProviders()

	candidates, currentlyBoosted, liveErr := shProv.ListBoostCandidates(ctx, accountKey, 100)
	liveWarning := ""
	if liveErr != nil {
		liveWarning = liveErr.Error()
	}

	if len(candidates) > 25 {
		candidates = candidates[:25]
	}

	cronConfigured := h != nil && h.cfg != nil && (strings.TrimSpace(h.cfg.CronSecret) != "" || h.cfg.ShopeeAutoBoostIntervalMin > 0)

	c.JSON(http.StatusOK, gin.H{
		"config":            toShopeeAutoBoostDTO(cfg),
		"currently_boosted": currentlyBoosted,
		"candidates":        candidates,
		"live_warning":      liveWarning,
		"cron_configured":   cronConfigured,
		"max_slots":         hubshopee.ShopeeMaxBoostSlots,
	})
}

// PATCH /api/admin/marketplace-hub/shopee/boost/config
func (h *MarketplaceHubHandler) ShopeeUpdateAutoBoostConfig(c *gin.Context) {
	tenantID := getTenantID(c)
	cfg, err := getOrCreateShopeeAutoBoostConfig(tenantID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuração de Auto-Boost da Shopee"})
		return
	}

	var req shopeeAutoBoostConfigInput
	if err := decodeHubJSON(c, &req); err != nil {
		writeHubError(c, err)
		return
	}

	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if mode := strings.ToLower(strings.TrimSpace(req.Mode)); mode == "top_sales" || mode == "manual" {
		cfg.Mode = mode
	}
	if req.MaxItems > 0 {
		if req.MaxItems > hubshopee.ShopeeMaxBoostSlots {
			req.MaxItems = hubshopee.ShopeeMaxBoostSlots
		}
		cfg.MaxItems = req.MaxItems
	}
	if req.PinnedItemIDs != nil {
		unique := make([]int64, 0, hubshopee.ShopeeMaxBoostSlots)
		seen := make(map[int64]bool)
		for _, id := range req.PinnedItemIDs {
			if id > 0 && !seen[id] {
				seen[id] = true
				unique = append(unique, id)
				if len(unique) >= hubshopee.ShopeeMaxBoostSlots {
					break
				}
			}
		}
		if raw, err := json.Marshal(unique); err == nil {
			cfg.PinnedItemIDs = string(raw)
		}
	}

	if database.DB != nil {
		if err := database.DB.Save(&cfg).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar configuração de Auto-Boost da Shopee"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"config":  toShopeeAutoBoostDTO(cfg),
		"message": "Configuração de Auto-Boost da Shopee salva com sucesso.",
	})
}

// POST /api/admin/marketplace-hub/shopee/boost/run
// Triggers an immediate official v2.product.boost_item run for the tenant.
func (h *MarketplaceHubHandler) ShopeeRunAutoBoostNow(c *gin.Context) {
	tenantID := getTenantID(c)
	cfg, err := getOrCreateShopeeAutoBoostConfig(tenantID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuração de Auto-Boost da Shopee"})
		return
	}

	res, err := h.executeShopeeAutoBoostForTenant(c.Request.Context(), tenantID, &cfg)
	if err != nil {
		writeHubError(c, err)
		return
	}

	if len(res.Candidates) > 25 {
		res.Candidates = res.Candidates[:25]
	}

	c.JSON(http.StatusOK, gin.H{
		"config": toShopeeAutoBoostDTO(cfg),
		"result": res,
	})
}

// CronRunShopeeAutoBoost handles POST /api/cron/shopee/auto-boost triggered by Google Cloud Scheduler
// (or any external cron) every 30-240 minutes to keep the top 5 Shopee listings boosted 24/7.
func (h *MarketplaceHubHandler) CronRunShopeeAutoBoost(c *gin.Context) {
	expected := ""
	if h != nil && h.cfg != nil {
		expected = strings.TrimSpace(h.cfg.CronSecret)
	}
	if expected == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "CRON_SECRET não configurado no servidor"})
		return
	}

	provided := strings.TrimSpace(c.GetHeader("X-Cron-Secret"))
	if provided == "" {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			provided = strings.TrimSpace(authHeader[7:])
		}
	}
	if len(provided) != len(expected) || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Credencial de cron inválida"})
		return
	}

	summary := h.RunShopeeAutoBoostForAllTenants(c.Request.Context())
	c.JSON(http.StatusOK, summary)
}

type shopeeAutoBoostBatchSummary struct {
	ExecutedAt      time.Time        `json:"executed_at"`
	TenantsChecked  int              `json:"tenants_checked"`
	BoostedTenants  int              `json:"boosted_tenants"`
	CooldownTenants int              `json:"cooldown_tenants"`
	ErrorTenants    int              `json:"error_tenants"`
	Results         []map[string]any `json:"results"`
}

// RunShopeeAutoBoostForAllTenants iterates over all tenants with Auto-Boost enabled and connected Shopee accounts.
func (h *MarketplaceHubHandler) RunShopeeAutoBoostForAllTenants(ctx context.Context) shopeeAutoBoostBatchSummary {
	summary := shopeeAutoBoostBatchSummary{
		ExecutedAt: time.Now().UTC(),
		Results:    make([]map[string]any, 0),
	}
	if database.DB == nil {
		return summary
	}

	var configs []models.ShopeeAutoBoostConfig
	if err := database.DB.Where("enabled = ?", true).Find(&configs).Error; err != nil {
		log.Printf("[shopee-auto-boost] erro ao listar configuracoes ativas: %v", err)
		return summary
	}

	for i := range configs {
		cfg := &configs[i]
		// Verify tenant has a connected Shopee account before calling API.
		var acc models.MarketplaceAccount
		if err := database.DB.Where("tenant_id = ? AND provider = ? AND is_connected = ?", cfg.TenantID, "shopee", true).First(&acc).Error; err != nil {
			continue
		}
		summary.TenantsChecked++

		runCtx, cancel := context.WithTimeout(ctx, 105*time.Second)
		res, err := h.executeShopeeAutoBoostForTenant(runCtx, cfg.TenantID, cfg)
		cancel()

		if err != nil {
			summary.ErrorTenants++
			log.Printf("[shopee-auto-boost] tenant=%d erro: %v", cfg.TenantID, err)
			summary.Results = append(summary.Results, map[string]any{
				"tenant_id": cfg.TenantID,
				"status":    "error",
				"error":     err.Error(),
			})
			continue
		}

		if res.Status == "boosted" || res.Status == "partial" {
			summary.BoostedTenants++
		} else {
			summary.CooldownTenants++
		}
		summary.Results = append(summary.Results, map[string]any{
			"tenant_id":             cfg.TenantID,
			"status":                res.Status,
			"message":               res.Message,
			"boosted_count":         len(res.BoostedNow),
			"active_slots":          res.ActiveSlots,
			"next_available_in_sec": res.NextAvailableInSec,
		})
	}

	return summary
}

// StartShopeeAutoBoostJob runs an optional in-process ticker when SHOPEE_AUTO_BOOST_INTERVAL_MINUTES > 0
// (useful on always-on servers; on Cloud Run scale-to-zero use Cloud Scheduler -> POST /api/cron/shopee/auto-boost).
func StartShopeeAutoBoostJob(ctx context.Context, cfg *config.Config, hub *MarketplaceHubHandler) {
	if cfg == nil || hub == nil || cfg.ShopeeAutoBoostIntervalMin <= 0 {
		return
	}
	interval := time.Duration(cfg.ShopeeAutoBoostIntervalMin) * time.Minute
	log.Printf("[shopee-auto-boost] agendador interno ativo a cada %v", interval)

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				hub.RunShopeeAutoBoostForAllTenants(ctx)
			}
		}
	}()
}
