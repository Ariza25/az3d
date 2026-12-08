package shopee

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

const (
	// ShopeeMaxBoostSlots is the official Shopee Open Platform limit of concurrent boosted listings (5 every 4 hours).
	ShopeeMaxBoostSlots = 5
	// ShopeeDefaultBoostCooldownSec is Shopee's standard 4-hour (14,400s) cooldown per boosted listing.
	ShopeeDefaultBoostCooldownSec = 14400
	// ShopeeMaxShortCooldownWaitSec is the max remaining cooldown (in seconds) RunAutoBoost waits inline
	// so a 4-hour cron never skips a full cycle due to cold-start or clock drift.
	ShopeeMaxShortCooldownWaitSec = 45
	// shopeeCooldownWaitBufferSec adds a small safety margin after cooldown expiry before re-querying Shopee.
	shopeeCooldownWaitBufferSec = 2
)

var boostSleepWithContext = func(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// BoostedItem represents a listing currently in Shopee's 4-hour boost slot.
type BoostedItem struct {
	ItemID         int64  `json:"item_id"`
	Title          string `json:"title,omitempty"`
	CooldownSecond int    `json:"cooldown_second"`
	Sales          int    `json:"sales,omitempty"`
	Views          int    `json:"views,omitempty"`
}

// BoostFailure represents an item that Shopee declined to boost in v2.product.boost_item.
type BoostFailure struct {
	ItemID    int64  `json:"item_id"`
	Title     string `json:"title,omitempty"`
	Reason    string `json:"failed_reason"`
	ErrorCode string `json:"error_code,omitempty"`
}

// BoostCandidate represents an active Shopee listing eligible for auto-boost, ranked by sales.
type BoostCandidate struct {
	ItemID         int64  `json:"item_id"`
	Title          string `json:"title"`
	SKU            string `json:"sku,omitempty"`
	Sales          int    `json:"sales"`
	Views          int    `json:"views"`
	Likes          int    `json:"likes"`
	Stock          int    `json:"stock"`
	Boosted        bool   `json:"boosted"`
	CooldownSecond int    `json:"cooldown_second"`
}

// AutoBoostOptions controls how RunAutoBoost selects up to 5 items to boost.
type AutoBoostOptions struct {
	AccountKey    string
	Mode          string // "top_sales" (default) or "manual"
	MaxItems      int    // 1..5 (default 5)
	PinnedItemIDs []int64
}

// AutoBoostResult captures the full outcome of a boost run.
type AutoBoostResult struct {
	ExecutedAt         time.Time        `json:"executed_at"`
	Status             string           `json:"status"` // "boosted", "partial", "cooldown", "no_eligible_items"
	Message            string           `json:"message"`
	ActiveSlots        int              `json:"active_slots"`
	MaxSlots           int              `json:"max_slots"`
	NextAvailableInSec int              `json:"next_available_in_sec"`
	BoostedNow         []BoostedItem    `json:"boosted_now"`
	CurrentlyBoosted   []BoostedItem    `json:"currently_boosted"`
	Failures           []BoostFailure   `json:"failures,omitempty"`
	Candidates         []BoostCandidate `json:"candidates,omitempty"`
}

// GetBoostedList calls GET /api/v2/product/get_boosted_list to inspect the shop's active 4h boost slots.
func (p *Provider) GetBoostedList(ctx context.Context, accountKey string) ([]BoostedItem, error) {
	res, err := p.doShopRequest(ctx, accountKey, http.MethodGet, "/api/v2/product/get_boosted_list", nil, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar anúncios impulsionados na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}

	root, _ := res.JSON.(map[string]any)
	respObj, _ := root["response"].(map[string]any)
	if respObj == nil {
		return nil, nil
	}

	var rawList []any
	if list, ok := respObj["item_list"].([]any); ok {
		rawList = list
	} else if list, ok := respObj["items"].([]any); ok {
		rawList = list
	}

	out := make([]BoostedItem, 0, len(rawList))
	for _, entry := range rawList {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		itemID, ok := asInt64(m["item_id"])
		if !ok || itemID <= 0 {
			continue
		}
		cooldown := intVal(m["cooldown_second"])
		if cooldown == 0 {
			cooldown = intVal(m["cooldown_time"])
		}
		out = append(out, BoostedItem{
			ItemID:         itemID,
			CooldownSecond: cooldown,
		})
	}
	return out, nil
}

// BoostItems calls POST /api/v2/product/boost_item for up to 5 item IDs using the official Shopee Open Platform v2 API.
func (p *Provider) BoostItems(ctx context.Context, accountKey string, itemIDs []int64) ([]BoostedItem, []BoostFailure, error) {
	if len(itemIDs) == 0 {
		return nil, nil, nil
	}
	if len(itemIDs) > ShopeeMaxBoostSlots {
		itemIDs = itemIDs[:ShopeeMaxBoostSlots]
	}

	body := map[string]any{
		"item_id_list": itemIDs,
	}
	res, err := p.doShopRequest(ctx, accountKey, http.MethodPost, "/api/v2/product/boost_item", nil, body)
	if err != nil {
		return nil, nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ShopeeErr != "" {
		return nil, nil, domain.NewUpstreamError(
			domain.MarketplaceShopee,
			res.StatusCode,
			fmt.Sprintf("Falha ao impulsionar anúncios na Shopee (%s: %s).", res.ShopeeErr, res.ShopeeMsg),
			res.JSON,
		)
	}

	root, _ := res.JSON.(map[string]any)
	respObj, _ := root["response"].(map[string]any)
	if respObj == nil {
		return nil, nil, nil
	}

	var boosted []BoostedItem
	// Format A: response.success_list = { "item_id_list": [123, 456] }
	if succMap, ok := respObj["success_list"].(map[string]any); ok {
		if idList, ok := succMap["item_id_list"].([]any); ok {
			for _, rawID := range idList {
				if id, ok := asInt64(rawID); ok && id > 0 {
					boosted = append(boosted, BoostedItem{ItemID: id, CooldownSecond: ShopeeDefaultBoostCooldownSec})
				}
			}
		}
	}
	// Format B: response.success_list = [ { "item_id": 123, "cooldown_second": 14400 } ]
	if succArr, ok := respObj["success_list"].([]any); ok {
		for _, entry := range succArr {
			if m, ok := entry.(map[string]any); ok {
				if id, ok := asInt64(m["item_id"]); ok && id > 0 {
					cd := intVal(m["cooldown_second"])
					if cd <= 0 {
						cd = ShopeeDefaultBoostCooldownSec
					}
					boosted = append(boosted, BoostedItem{ItemID: id, CooldownSecond: cd})
				}
			} else if id, ok := asInt64(entry); ok && id > 0 {
				boosted = append(boosted, BoostedItem{ItemID: id, CooldownSecond: ShopeeDefaultBoostCooldownSec})
			}
		}
	}
	// Format C: response.success = [123, 456]
	if len(boosted) == 0 {
		if succIDs, ok := respObj["success"].([]any); ok {
			for _, rawID := range succIDs {
				if id, ok := asInt64(rawID); ok && id > 0 {
					boosted = append(boosted, BoostedItem{ItemID: id, CooldownSecond: ShopeeDefaultBoostCooldownSec})
				}
			}
		}
	}

	var failures []BoostFailure
	var rawFailures []any
	if list, ok := respObj["failure_list"].([]any); ok {
		rawFailures = list
	} else if list, ok := respObj["failures"].([]any); ok {
		rawFailures = list
	}
	for _, entry := range rawFailures {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		id, _ := asInt64(m["item_id"])
		failures = append(failures, BoostFailure{
			ItemID:    id,
			Reason:    firstNonEmpty(asString(m["failed_reason"]), asString(m["reason"]), "Erro desconhecido"),
			ErrorCode: asString(m["error_code"]),
		})
	}

	return boosted, failures, nil
}

// ListBoostCandidates lists active Shopee items ranked by sales (highest-selling items/kits first)
// alongside the current live boost slots from get_boosted_list.
func (p *Provider) ListBoostCandidates(ctx context.Context, accountKey string, maxFetch int) ([]BoostCandidate, []BoostedItem, error) {
	accountKey = firstNonEmpty(accountKey, "default")
	if maxFetch <= 0 {
		maxFetch = 100
	}

	st, err := p.AuthStatus(ctx, accountKey)
	if err != nil {
		return nil, nil, err
	}
	if !st.Authenticated {
		return nil, nil, domain.NewUnauthorized(
			"SHOPEE_NOT_AUTHENTICATED",
			"Loja da Shopee não autenticada. Conecte a conta primeiro.",
		)
	}

	boosted, err := p.GetBoostedList(ctx, accountKey)
	if err != nil {
		return nil, nil, err
	}
	boostedByID := make(map[int64]BoostedItem, len(boosted))
	for _, b := range boosted {
		boostedByID[b.ItemID] = b
	}

	ids, _, err := p.GetItemList(ctx, accountKey, "NORMAL", maxFetch)
	if err != nil {
		return nil, boosted, err
	}
	if len(ids) == 0 {
		return nil, boosted, nil
	}

	baseItems, err := p.GetItemsBaseInfoBulk(ctx, accountKey, ids)
	if err != nil {
		return nil, boosted, err
	}
	// Hydrate variation-based listings (has_model=true) so their summed stock is available for eligibility checks.
	p.HydrateItemsWithModelInfo(ctx, accountKey, baseItems)
	extraByID, _ := p.GetItemsExtraInfoBulk(ctx, accountKey, ids)

	candidates := make([]BoostCandidate, 0, len(baseItems))
	titleByID := make(map[int64]string, len(baseItems))
	for _, raw := range baseItems {
		itemID, ok := asInt64(raw["item_id"])
		if !ok || itemID <= 0 {
			continue
		}
		title := firstNonEmpty(asString(raw["item_name"]), fmt.Sprintf("Item #%d", itemID))
		titleByID[itemID] = title
		stock := extractShopeeStock(raw)
		extra := extraByID[itemID]
		b, isBoosted := boostedByID[itemID]
		activeBoost := isBoosted && b.CooldownSecond > 0

		candidates = append(candidates, BoostCandidate{
			ItemID:         itemID,
			Title:          title,
			SKU:            strings.TrimSpace(asString(raw["item_sku"])),
			Sales:          extra.Sale,
			Views:          extra.Views,
			Likes:          extra.Likes,
			Stock:          stock,
			Boosted:        activeBoost,
			CooldownSecond: b.CooldownSecond,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Sales != candidates[j].Sales {
			return candidates[i].Sales > candidates[j].Sales
		}
		if candidates[i].Views != candidates[j].Views {
			return candidates[i].Views > candidates[j].Views
		}
		if candidates[i].Likes != candidates[j].Likes {
			return candidates[i].Likes > candidates[j].Likes
		}
		return candidates[i].ItemID < candidates[j].ItemID
	})

	// Enrich boosted list with titles & sales for UI display
	enrichedBoosted := make([]BoostedItem, 0, len(boosted))
	for _, b := range boosted {
		extra := extraByID[b.ItemID]
		b.Title = firstNonEmpty(titleByID[b.ItemID], fmt.Sprintf("Item #%d", b.ItemID))
		b.Sales = extra.Sale
		b.Views = extra.Views
		enrichedBoosted = append(enrichedBoosted, b)
	}

	return candidates, enrichedBoosted, nil
}

// RunAutoBoost checks current Shopee boost slots and automatically boosts up to 5 top-selling
// (or pinned) in-stock listings when slots are available.
func (p *Provider) RunAutoBoost(ctx context.Context, opts AutoBoostOptions) (AutoBoostResult, error) {
	now := time.Now().UTC()
	maxSlots := opts.MaxItems
	if maxSlots <= 0 || maxSlots > ShopeeMaxBoostSlots {
		maxSlots = ShopeeMaxBoostSlots
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "manual" {
		mode = "top_sales"
	}

	candidates, currentlyBoosted, err := p.ListBoostCandidates(ctx, opts.AccountKey, 100)
	if err != nil {
		return AutoBoostResult{ExecutedAt: now}, err
	}

	summarizeBoosted := func(items []BoostedItem) ([]BoostedItem, int) {
		active := make([]BoostedItem, 0, len(items))
		minCD := 0
		for _, b := range items {
			if b.CooldownSecond > 0 {
				active = append(active, b)
				if minCD == 0 || b.CooldownSecond < minCD {
					minCD = b.CooldownSecond
				}
			}
		}
		return active, minCD
	}

	activeBoosted, minCooldown := summarizeBoosted(currentlyBoosted)
	freeSlots := maxSlots - len(activeBoosted)

	// If all slots are busy only by a few seconds (typical cold-start / clock drift on a 4h cron),
	// wait inline and refresh active slots once so the cycle is not skipped for another 4 hours.
	if freeSlots <= 0 && minCooldown > 0 && minCooldown <= ShopeeMaxShortCooldownWaitSec {
		waitDur := time.Duration(minCooldown+shopeeCooldownWaitBufferSec) * time.Second
		canWait := true
		if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
			if time.Until(deadline) <= waitDur+10*time.Second {
				canWait = false
			}
		}
		if canWait {
			if err := boostSleepWithContext(ctx, waitDur); err != nil {
				return AutoBoostResult{ExecutedAt: time.Now().UTC()}, err
			}
			if refreshed, refreshErr := p.GetBoostedList(ctx, opts.AccountKey); refreshErr == nil {
				now = time.Now().UTC()
				candInfo := make(map[int64]BoostCandidate, len(candidates))
				for _, c := range candidates {
					candInfo[c.ItemID] = c
				}
				refreshedByID := make(map[int64]BoostedItem, len(refreshed))
				enriched := make([]BoostedItem, 0, len(refreshed))
				for _, b := range refreshed {
					if c, ok := candInfo[b.ItemID]; ok {
						b.Title = c.Title
						b.Sales = c.Sales
						b.Views = c.Views
					} else {
						b.Title = fmt.Sprintf("Item #%d", b.ItemID)
					}
					refreshedByID[b.ItemID] = b
					enriched = append(enriched, b)
				}
				for i := range candidates {
					b, stillListed := refreshedByID[candidates[i].ItemID]
					candidates[i].Boosted = stillListed && b.CooldownSecond > 0
					candidates[i].CooldownSecond = b.CooldownSecond
				}
				currentlyBoosted = enriched
				activeBoosted, minCooldown = summarizeBoosted(currentlyBoosted)
				freeSlots = maxSlots - len(activeBoosted)
			}
		}
	}

	res := AutoBoostResult{
		ExecutedAt:         now,
		ActiveSlots:        len(activeBoosted),
		MaxSlots:           maxSlots,
		NextAvailableInSec: minCooldown,
		CurrentlyBoosted:   activeBoosted,
		Candidates:         candidates,
	}

	if freeSlots <= 0 {
		res.Status = "cooldown"
		res.Message = fmt.Sprintf("Todos os %d slots de boost já estão ativos. Próxima vaga em %s.", maxSlots, formatBoostDuration(minCooldown))
		return res, nil
	}

	// Build candidate map for quick lookup & title enrichment
	candByID := make(map[int64]BoostCandidate, len(candidates))
	for _, c := range candidates {
		candByID[c.ItemID] = c
	}

	selectedIDs := make([]int64, 0, freeSlots)
	selectedSet := make(map[int64]bool, freeSlots)

	trySelect := func(id int64) bool {
		if len(selectedIDs) >= freeSlots || selectedSet[id] {
			return false
		}
		c, ok := candByID[id]
		if !ok || c.Boosted || c.CooldownSecond > 0 || c.Stock <= 0 {
			return false
		}
		selectedSet[id] = true
		selectedIDs = append(selectedIDs, id)
		return true
	}

	// Priority 1: pinned items (when manual mode or explicit pins are provided)
	for _, pid := range opts.PinnedItemIDs {
		trySelect(pid)
	}

	// Priority 2: auto-fill with top-selling in-stock items (always in top_sales mode, or if manual had no pins)
	if mode == "top_sales" || len(opts.PinnedItemIDs) == 0 {
		for _, c := range candidates {
			if len(selectedIDs) >= freeSlots {
				break
			}
			trySelect(c.ItemID)
		}
	}

	if len(selectedIDs) == 0 {
		res.Status = "no_eligible_items"
		res.Message = "Nenhum anúncio elegível disponível para impulsionar agora (verifique se há estoque ou se os itens selecionados já estão em cooldown)."
		return res, nil
	}

	boostedNow, failures, err := p.BoostItems(ctx, opts.AccountKey, selectedIDs)
	if err != nil {
		return res, err
	}

	for i := range boostedNow {
		if c, ok := candByID[boostedNow[i].ItemID]; ok {
			boostedNow[i].Title = c.Title
			boostedNow[i].Sales = c.Sales
			boostedNow[i].Views = c.Views
		}
		if boostedNow[i].CooldownSecond <= 0 {
			boostedNow[i].CooldownSecond = ShopeeDefaultBoostCooldownSec
		}
		if res.NextAvailableInSec == 0 || boostedNow[i].CooldownSecond < res.NextAvailableInSec {
			res.NextAvailableInSec = boostedNow[i].CooldownSecond
		}
	}
	for i := range failures {
		if c, ok := candByID[failures[i].ItemID]; ok {
			failures[i].Title = c.Title
		}
	}

	res.BoostedNow = boostedNow
	res.Failures = failures
	res.CurrentlyBoosted = append(activeBoosted, boostedNow...)
	res.ActiveSlots = len(res.CurrentlyBoosted)

	if len(boostedNow) > 0 && len(failures) == 0 {
		res.Status = "boosted"
		res.Message = fmt.Sprintf("%d anúncio(s) impulsionado(s) com sucesso na Shopee (próximo ciclo em ~%s).", len(boostedNow), formatBoostDuration(res.NextAvailableInSec))
	} else if len(boostedNow) > 0 {
		res.Status = "partial"
		res.Message = fmt.Sprintf("%d anúncio(s) impulsionado(s) e %d recusado(s) pela Shopee.", len(boostedNow), len(failures))
	} else {
		res.Status = "cooldown"
		res.Message = "A Shopee não aceitou novos boosts neste momento (itens podem estar em cooldown ou inelegíveis)."
	}

	return res, nil
}

func formatBoostDuration(sec int) string {
	if sec <= 0 {
		return "agora"
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dmin", h, m)
	}
	return fmt.Sprintf("%d min", max(m, 1))
}
