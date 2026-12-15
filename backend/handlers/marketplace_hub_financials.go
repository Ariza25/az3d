package handlers

import (
	"math"
	"sort"
	"strings"
	"time"

	hubdomain "az3d-backend/internal/marketplacehub/domain"
	"az3d-backend/models"

	"gorm.io/gorm"
)

func roundHubMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

// enrichStoreMetricsWithAZ3DFinancials enriches a live marketplace report with AZ3D tenant
// financial data:
//  1. Optional fallback to already-synced ExternalMarketplaceOrder records when live orders
//     returned 0 (e.g. if ML /orders/search is blocked by PolicyAgent 403).
//  2. Product unit production cost from ProductPricingSnapshot (OperationalCost) or
//     ProductActualCost matched via MarketplaceProductMapping, Product.SourceExternalID, or SKU.
//  3. Active TenantFixedCost prorated to the analyzed period, producing macro NetRevenue,
//     ContributionProfit, NetProfit, NetMarginPct, and inventory valuation.
func enrichStoreMetricsWithAZ3DFinancials(db *gorm.DB, tenantID uint, report *hubdomain.StoreMetricsReport) {
	if db == nil || tenantID == 0 || report == nil {
		return
	}

	provider := normalizeProvider(string(report.Marketplace))
	if provider == "" {
		provider = "mercadolivre"
	}

	// 1. Local fallback to synced marketplace orders when live API returned 0 paid orders.
	if report.Sales.PaidOrders == 0 {
		now := report.GeneratedAt
		if now.IsZero() {
			now = time.Now().UTC()
		}
		rng, rngErr := hubdomain.ResolveMetricsDateRange(now, report.PeriodDays, report.DateFrom, report.DateTo, 150)
		var fromCutoff, toCutoff time.Time
		if rngErr == nil {
			fromCutoff = rng.From
			toCutoff = rng.To
		} else {
			days := report.PeriodDays
			if days <= 0 {
				days = 30
			}
			fromCutoff = now.AddDate(0, 0, -days)
			toCutoff = now
		}
		var extOrders []models.ExternalMarketplaceOrder
		if err := db.Preload("Items").
			Where("tenant_id = ? AND provider = ? AND ordered_at >= ? AND ordered_at <= ?", tenantID, provider, fromCutoff, toCutoff).
			Find(&extOrders).Error; err == nil && len(extOrders) > 0 {
			applySyncedOrdersToReport(report, extOrders)
		}
	}

	// 2. Resolve AZ3D ProductID -> unit production cost for analyzed listings.
	var mappings []models.MarketplaceProductMapping
	_ = db.Where("tenant_id = ? AND provider = ?", tenantID, provider).Find(&mappings).Error

	var products []models.Product
	_ = db.Where("tenant_id = ? AND deleted_at IS NULL", tenantID).Find(&products).Error

	itemIDToProduct := make(map[string]uint, len(mappings)+len(products))
	skuToProduct := make(map[string]uint, len(mappings)+len(products))

	for _, p := range products {
		if normalizeProvider(p.SourceProvider) == provider && strings.TrimSpace(p.SourceExternalID) != "" {
			itemIDToProduct[strings.TrimSpace(p.SourceExternalID)] = p.ID
		}
		if sku := strings.ToLower(strings.TrimSpace(p.SKU)); sku != "" {
			skuToProduct[sku] = p.ID
		}
	}
	// Explicit mappings take precedence over SourceExternalID / SKU matches.
	for _, m := range mappings {
		if id := strings.TrimSpace(m.ExternalItemID); id != "" && m.ProductID > 0 {
			itemIDToProduct[id] = m.ProductID
		}
		if sku := strings.ToLower(strings.TrimSpace(m.ExternalSKU)); sku != "" && m.ProductID > 0 {
			skuToProduct[sku] = m.ProductID
		}
		if sku := strings.ToLower(strings.TrimSpace(m.InternalSKU)); sku != "" && m.ProductID > 0 {
			skuToProduct[sku] = m.ProductID
		}
	}

	matchedProductIDsSet := make(map[uint]struct{})
	for _, it := range report.Items {
		pid := itemIDToProduct[strings.TrimSpace(it.ID)]
		if pid == 0 && strings.TrimSpace(it.SellerSKU) != "" {
			pid = skuToProduct[strings.ToLower(strings.TrimSpace(it.SellerSKU))]
		}
		if pid > 0 {
			matchedProductIDsSet[pid] = struct{}{}
		}
	}

	unitCostByProduct := make(map[uint]float64, len(matchedProductIDsSet))
	if len(matchedProductIDsSet) > 0 {
		productIDs := make([]uint, 0, len(matchedProductIDsSet))
		for pid := range matchedProductIDsSet {
			productIDs = append(productIDs, pid)
		}

		// Primary source: latest ProductPricingSnapshot.OperationalCost per product.
		var snapshots []models.ProductPricingSnapshot
		_ = db.Where("tenant_id = ? AND product_id IN ?", tenantID, productIDs).
			Order("created_at desc, id desc").
			Find(&snapshots).Error
		for _, snap := range snapshots {
			if _, exists := unitCostByProduct[snap.ProductID]; !exists && snap.OperationalCost > 0 {
				unitCostByProduct[snap.ProductID] = snap.OperationalCost
			}
		}

		// Secondary fallback: average production cost from ProductActualCost (excluding ML fees/shipping).
		var actuals []models.ProductActualCost
		_ = db.Where("tenant_id = ? AND product_id IN ?", tenantID, productIDs).Find(&actuals).Error
		actualSum := make(map[uint]float64)
		actualCount := make(map[uint]int)
		for _, ac := range actuals {
			if _, hasSnap := unitCostByProduct[ac.ProductID]; hasSnap {
				continue
			}
			prodCost := ac.MaterialCost + ac.EnergyCost + ac.PackagingCost + ac.LaborCost + ac.ExtraCost
			if prodCost > 0 {
				actualSum[ac.ProductID] += prodCost
				actualCount[ac.ProductID]++
			}
		}
		for pid, sum := range actualSum {
			if cnt := actualCount[pid]; cnt > 0 {
				unitCostByProduct[pid] = sum / float64(cnt)
			}
		}
	}

	// 3. Load active monthly fixed costs for the tenant.
	var fixedCosts []models.TenantFixedCost
	_ = db.Where("tenant_id = ? AND is_active = ?", tenantID, true).Find(&fixedCosts).Error
	fixedMonthly := 0.0
	for _, fc := range fixedCosts {
		if fc.MonthlyAmount > 0 {
			fixedMonthly += fc.MonthlyAmount
		}
	}

	applyAZ3DFinancialEnrichment(report, itemIDToProduct, skuToProduct, unitCostByProduct, fixedMonthly)
}

func applyAZ3DFinancialEnrichment(
	report *hubdomain.StoreMetricsReport,
	itemIDToProduct map[string]uint,
	skuToProduct map[string]uint,
	unitCostByProduct map[uint]float64,
	fixedMonthly float64,
) {
	if report == nil {
		return
	}

	totalProductCost := 0.0
	costedUnits := 0
	costedListings := 0
	totalStockUnits := 0
	inventoryRetailValue := 0.0
	historicUnitsSold := 0

	itemByID := make(map[string]hubdomain.ListingMetric, len(report.Items))
	for i := range report.Items {
		it := &report.Items[i]
		totalStockUnits += it.AvailableQuantity
		inventoryRetailValue += it.Price * float64(it.AvailableQuantity)
		historicUnitsSold += it.SoldQuantity

		pid := itemIDToProduct[strings.TrimSpace(it.ID)]
		if pid == 0 && strings.TrimSpace(it.SellerSKU) != "" {
			pid = skuToProduct[strings.ToLower(strings.TrimSpace(it.SellerSKU))]
		}
		if pid > 0 {
			if uc := unitCostByProduct[pid]; uc > 0 {
				it.UnitCost = roundHubMoney(uc)
				it.HasProductCost = true
				costedListings++
			}
		}

		it.PeriodMarketplaceCosts = roundHubMoney(it.PeriodSaleFees + it.PeriodShippingCost + it.PeriodDiscounts)
		it.PeriodNetRevenue = roundHubMoney(it.PeriodRevenue - it.PeriodMarketplaceCosts)
		if it.HasProductCost && it.PeriodUnits > 0 {
			it.PeriodProductCost = roundHubMoney(it.UnitCost * float64(it.PeriodUnits))
			totalProductCost += it.PeriodProductCost
			costedUnits += it.PeriodUnits
		} else {
			it.PeriodProductCost = 0
		}
		it.PeriodNetProfit = roundHubMoney(it.PeriodNetRevenue - it.PeriodProductCost)
		if it.PeriodRevenue > 0 {
			it.ProfitMarginPct = roundHubMoney(it.PeriodNetProfit * 100.0 / it.PeriodRevenue)
		} else {
			it.ProfitMarginPct = 0
		}
		if it.PeriodVisits > 0 && it.PeriodOrders > 0 {
			it.ConversionRatePct = roundHubMoney(float64(it.PeriodOrders) * 100.0 / float64(it.PeriodVisits))
		}
		itemByID[it.ID] = *it
	}

	// Sync enriched per-item metrics into TopPerformers and NeedsAttention snapshots (used by PDF).
	for i := range report.TopPerformers {
		if updated, ok := itemByID[report.TopPerformers[i].ID]; ok {
			report.TopPerformers[i] = updated
		}
	}
	for i := range report.NeedsAttention {
		if updated, ok := itemByID[report.NeedsAttention[i].ID]; ok {
			report.NeedsAttention[i] = updated
		}
	}

	report.Catalog.CostedListingsCount = costedListings
	if len(report.Items) > 0 {
		report.Catalog.TotalStockUnits = totalStockUnits
		report.Catalog.InventoryRetailValue = roundHubMoney(inventoryRetailValue)
		report.Catalog.HistoricUnitsSold = historicUnitsSold
	}

	periodDays := report.PeriodDays
	if periodDays <= 0 {
		periodDays = 30
	}

	s := &report.Sales
	s.TotalMarketplaceCosts = roundHubMoney(s.TotalSaleFees + s.TotalShippingCost + s.TotalDiscounts)
	s.NetRevenue = roundHubMoney(s.GrossRevenue - s.TotalMarketplaceCosts)
	s.TotalProductCost = roundHubMoney(totalProductCost)
	s.TotalAdsCost = roundHubMoney(s.TotalAdsCost)
	s.FixedCostsMonthly = roundHubMoney(fixedMonthly)
	s.FixedCostsPeriod = roundHubMoney(fixedMonthly * float64(periodDays) / 30.0)
	s.ContributionProfit = roundHubMoney(s.NetRevenue - s.TotalProductCost)
	s.NetProfit = roundHubMoney(s.NetRevenue - s.TotalProductCost - s.TotalAdsCost - s.FixedCostsPeriod)
	s.CostedUnits = costedUnits
	if s.UnitsSold > 0 {
		s.CostCoveragePct = roundHubMoney(float64(costedUnits) * 100.0 / float64(s.UnitsSold))
	} else {
		s.CostCoveragePct = 0
	}
	if s.PaidOrders > 0 {
		s.AvgTicket = roundHubMoney(s.GrossRevenue / float64(s.PaidOrders))
	}
	if s.GrossRevenue > 0 {
		s.FeeSharePct = roundHubMoney(s.TotalSaleFees * 100.0 / s.GrossRevenue)
		s.MarketplaceCostPct = roundHubMoney(s.TotalMarketplaceCosts * 100.0 / s.GrossRevenue)
		s.NetRevenuePct = roundHubMoney(s.NetRevenue * 100.0 / s.GrossRevenue)
		s.NetMarginPct = roundHubMoney(s.NetProfit * 100.0 / s.GrossRevenue)
		if s.TotalAdsCost > 0 {
			s.TACOS = roundHubMoney(s.TotalAdsCost * 100.0 / s.GrossRevenue)
		}
	} else {
		s.FeeSharePct = 0
		s.MarketplaceCostPct = 0
		s.NetRevenuePct = 0
		s.NetMarginPct = 0
		s.TACOS = 0
	}
	if report.Traffic.TotalVisits > 0 {
		if s.PaidOrders > 0 {
			s.ConversionRatePct = roundHubMoney(float64(s.PaidOrders) * 100.0 / float64(report.Traffic.TotalVisits))
		}
		if s.GrossRevenue > 0 {
			s.RevenuePerVisit = roundHubMoney(s.GrossRevenue / float64(report.Traffic.TotalVisits))
		}
	}
}

func applySyncedOrdersToReport(report *hubdomain.StoreMetricsReport, extOrders []models.ExternalMarketplaceOrder) {
	if report == nil || len(extOrders) == 0 {
		return
	}

	type itemAgg struct {
		orders   int
		units    int
		revenue  float64
		fees     float64
		shipping float64
		discount float64
	}
	perItem := make(map[string]*itemAgg)
	perSKU := make(map[string]*itemAgg)

	s := &report.Sales
	s.PeriodOrders = len(extOrders)
	s.PaidOrders = 0
	s.CanceledOrders = 0
	s.UnitsSold = 0
	s.GrossRevenue = 0
	s.TotalSaleFees = 0
	s.TotalShippingCost = 0
	s.TotalDiscounts = 0
	s.DataSource = "az3d_synced_orders"

	for _, o := range extOrders {
		if o.Currency != "" {
			s.CurrencyID = o.Currency
		}
		st := strings.ToLower(strings.TrimSpace(o.ExternalStatus))
		if st == "cancelled" || st == "canceled" || st == "invalid" {
			s.CanceledOrders++
			continue
		}
		s.PaidOrders++

		itemsGross := 0.0
		itemsFeeSum := 0.0
		itemsDiscSum := 0.0
		for _, it := range o.Items {
			qty := it.Quantity
			if qty <= 0 {
				qty = 1
			}
			g := it.GrossAmount
			if g <= 0 {
				g = it.UnitPrice * float64(qty)
			}
			itemsGross += g
			itemsFeeSum += it.FeeAmount
			itemsDiscSum += it.DiscountAmount
		}
		orderGross := o.GrossAmount
		if orderGross <= 0 {
			orderGross = itemsGross
		}
		orderFees := itemsFeeSum
		if o.MarketplaceFees > 0 {
			orderFees = o.MarketplaceFees
		}
		orderShip := o.ShippingCost
		orderDisc := itemsDiscSum
		if o.DiscountAmount > 0 {
			orderDisc = o.DiscountAmount
		}
		// Prevent double-deducting seller discounts that are already reflected in GrossAmount
		// (e.g. ML synced orders store NetAmount = GrossAmount - MarketplaceFees - ShippingCost,
		// and Shopee synced orders store NetAmount = EscrowAmount).
		if o.NetAmount > 0 && orderGross >= o.NetAmount {
			impliedTotalCosts := orderGross - o.NetAmount
			if orderFees+orderShip+orderDisc > impliedTotalCosts+0.02 {
				remainingForDisc := impliedTotalCosts - orderFees - orderShip
				if remainingForDisc < 0 {
					remainingForDisc = 0
				}
				if orderDisc > remainingForDisc {
					orderDisc = remainingForDisc
				}
			}
		}

		s.GrossRevenue += orderGross
		s.TotalSaleFees += orderFees
		s.TotalShippingCost += orderShip
		s.TotalDiscounts += orderDisc

		seenInOrder := make(map[string]bool)
		seenSKUInOrder := make(map[string]bool)
		for _, it := range o.Items {
			qty := it.Quantity
			if qty <= 0 {
				qty = 1
			}
			s.UnitsSold += qty
			extID := strings.TrimSpace(it.ExternalItemID)
			extSKU := strings.ToLower(strings.TrimSpace(it.ExternalSKU))
			if extID == "" && extSKU == "" {
				continue
			}
			g := it.GrossAmount
			if g <= 0 {
				g = it.UnitPrice * float64(qty)
			}
			share := 0.0
			if itemsGross > 0 {
				share = g / itemsGross
			} else if len(o.Items) > 0 {
				share = 1.0 / float64(len(o.Items))
			}
			fee := it.FeeAmount
			if itemsFeeSum <= 0 && orderFees > 0 {
				fee = orderFees * share
			}
			disc := it.DiscountAmount
			if orderDisc <= 0 {
				disc = 0
			} else if itemsDiscSum > 0 && orderDisc < itemsDiscSum {
				disc = it.DiscountAmount * (orderDisc / itemsDiscSum)
			} else if itemsDiscSum <= 0 && orderDisc > 0 {
				disc = orderDisc * share
			}
			ship := orderShip * share

			if extID != "" {
				agg, ok := perItem[extID]
				if !ok {
					agg = &itemAgg{}
					perItem[extID] = agg
				}
				if !seenInOrder[extID] {
					agg.orders++
					seenInOrder[extID] = true
				}
				agg.units += qty
				agg.revenue += g
				agg.fees += fee
				agg.shipping += ship
				agg.discount += disc
			}
			if extSKU != "" {
				agg, ok := perSKU[extSKU]
				if !ok {
					agg = &itemAgg{}
					perSKU[extSKU] = agg
				}
				if !seenSKUInOrder[extSKU] {
					agg.orders++
					seenSKUInOrder[extSKU] = true
				}
				agg.units += qty
				agg.revenue += g
				agg.fees += fee
				agg.shipping += ship
				agg.discount += disc
			}
		}
	}

	s.GrossRevenue = roundHubMoney(s.GrossRevenue)
	s.TotalSaleFees = roundHubMoney(s.TotalSaleFees)
	s.TotalShippingCost = roundHubMoney(s.TotalShippingCost)
	s.TotalDiscounts = roundHubMoney(s.TotalDiscounts)

	for i := range report.Items {
		it := &report.Items[i]
		agg, ok := perItem[it.ID]
		if !ok && strings.TrimSpace(it.SellerSKU) != "" {
			agg, ok = perSKU[strings.ToLower(strings.TrimSpace(it.SellerSKU))]
		}
		if ok {
			it.PeriodOrders = agg.orders
			it.PeriodUnits = agg.units
			it.PeriodRevenue = roundHubMoney(agg.revenue)
			it.PeriodSaleFees = roundHubMoney(agg.fees)
			it.PeriodShippingCost = roundHubMoney(agg.shipping)
			it.PeriodDiscounts = roundHubMoney(agg.discount)
		}
	}

	if len(report.Items) > 0 {
		cp := make([]hubdomain.ListingMetric, len(report.Items))
		copy(cp, report.Items)
		sort.Slice(cp, func(i, j int) bool {
			if cp[i].PeriodRevenue != cp[j].PeriodRevenue {
				return cp[i].PeriodRevenue > cp[j].PeriodRevenue
			}
			if cp[i].PeriodOrders != cp[j].PeriodOrders {
				return cp[i].PeriodOrders > cp[j].PeriodOrders
			}
			return cp[i].PeriodVisits > cp[j].PeriodVisits
		})
		if len(cp) > 10 {
			cp = cp[:10]
		}
		report.TopPerformers = cp
	}

	report.Warnings = append(report.Warnings, "Pedidos do período carregados a partir dos pedidos já sincronizados no AZ3D (fallback local).")
}
