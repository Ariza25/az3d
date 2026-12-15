package amazon

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// CollectStoreMetrics gathers Amazon Brasil SP-API seller participation, listings catalog,
// orders + order items, real Finances API fees/shipping/discounts, optional Sales & Traffic
// report sessions, and generates prioritized improvement recommendations.
func (p *Provider) CollectStoreMetrics(ctx context.Context, opts domain.StoreMetricsOptions) (domain.StoreMetricsReport, error) {
	accountKey := strings.TrimSpace(opts.AccountKey)
	if accountKey == "" {
		accountKey = "default"
	}
	now := time.Now().UTC()
	rng, rngErr := domain.ResolveMetricsDateRange(now, opts.Days, opts.DateFrom, opts.DateTo, 150)
	if rngErr != nil {
		return domain.StoreMetricsReport{
			Marketplace: domain.MarketplaceAmazon,
			AccountKey:  accountKey,
			GeneratedAt: now,
		}, rngErr
	}
	days := rng.Days
	from := rng.From
	to := rng.To
	maxItems := opts.MaxItems
	if maxItems <= 0 {
		maxItems = 50
	}
	if maxItems > 200 {
		maxItems = 200
	}

	report := domain.StoreMetricsReport{
		Marketplace: domain.MarketplaceAmazon,
		AccountKey:  accountKey,
		GeneratedAt: now,
		PeriodDays:  days,
		DateFrom:    rng.DateFrom,
		DateTo:      rng.DateTo,
	}

	st, err := p.AuthStatus(ctx, accountKey)
	if err != nil {
		return report, err
	}
	if !st.Authenticated {
		return report, domain.NewUnauthorized(
			"AMAZON_NOT_AUTHENTICATED",
			"Conta Amazon Seller não conectada. Informe Seller ID e LWA Refresh Token na aba Conexões & Sync.",
		)
	}

	var (
		mu            sync.Mutex
		wg            sync.WaitGroup
		participation SellerParticipationInfo
		rawListings   []map[string]any
		listingsTotal int
		orders        []AmazonOrder
		txFinancials  map[string]OrderFinancials
		trafficReport SalesTrafficSummary
	)

	addWarn := func(msg string) {
		mu.Lock()
		report.Warnings = append(report.Warnings, msg)
		mu.Unlock()
	}

	runAsync := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}

	runAsync(func() {
		info, e := p.GetMarketplaceParticipations(ctx, accountKey)
		if e != nil {
			addWarn("Falha ao consultar dados da loja na Amazon (marketplaceParticipations): " + e.Error())
			return
		}
		participation = info
	})

	runAsync(func() {
		items, tot, e := p.SearchListingsItems(ctx, accountKey, maxItems)
		if e != nil {
			addWarn("Falha ao listar anúncios na Amazon (listings/2021-08-01): " + e.Error())
			return
		}
		rawListings = items
		listingsTotal = tot
	})

	runAsync(func() {
		list, e := p.GetOrdersRange(ctx, accountKey, from, to, 200)
		if e != nil {
			addWarn("Falha ao listar pedidos do período na Amazon (/orders/v0/orders): " + e.Error())
			return
		}
		orders = list
	})

	runAsync(func() {
		txFinancials = p.GetFinancialTransactionsRange(ctx, accountKey, from, to)
	})

	runAsync(func() {
		trafficReport = p.TryGetSalesAndTrafficReport(ctx, accountKey, rng)
	})

	wg.Wait()

	// Enrich orders concurrently (bounded worker pool to respect SP-API rate limits)
	// with order items + real Finances API fees/shipping/promotions (2024-06-19 bulk + v0 fallback).
	enrichAmazonOrders(ctx, p, accountKey, orders, txFinancials, addWarn)

	salesMetrics, salesBySKU, salesByASIN, dailyOrders := buildAmazonSales(orders, from, to)

	// Build ListingMetrics from seller listings + synthesize missing SKUs/ASINs that had sales in period.
	items := make([]domain.ListingMetric, 0, len(rawListings))
	matchedSKUs := make(map[string]bool)
	matchedASINs := make(map[string]bool)
	skippedParents := 0

	for _, raw := range rawListings {
		if isAmazonParentListingRaw(raw) {
			skippedParents++
			continue
		}
		lm := parseAmazonListing(raw, salesBySKU, salesByASIN, trafficReport.ByASINVisits)
		if lm.ID == "" {
			continue
		}
		if lm.SellerSKU != "" {
			matchedSKUs[strings.ToLower(lm.SellerSKU)] = true
		}
		if lm.ID != "" {
			matchedASINs[strings.ToUpper(lm.ID)] = true
		}
		items = append(items, lm)
	}
	if listingsTotal > skippedParents {
		listingsTotal -= skippedParents
	}

	// Ensure any SKU/ASIN sold in the period that wasn't returned by SearchListingsItems is still represented.
	for skuKey, agg := range salesBySKU {
		if matchedSKUs[skuKey] || (agg.ASIN != "" && matchedASINs[strings.ToUpper(agg.ASIN)]) {
			continue
		}
		id := firstNonEmpty(agg.ASIN, agg.SKU)
		permalink := ""
		if agg.ASIN != "" {
			permalink = "https://www.amazon.com.br/dp/" + agg.ASIN
		}
		unitPrice := 0.0
		if agg.Units > 0 {
			unitPrice = round2(agg.Revenue / float64(agg.Units))
		}
		lm := domain.ListingMetric{
			ID:                     id,
			Marketplace:            domain.MarketplaceAmazon,
			SellerSKU:              agg.SKU,
			Title:                  firstNonEmpty(agg.Title, id),
			Status:                 "active",
			Permalink:              permalink,
			ListingTypeID:          "amazon_sp_api",
			LogisticType:           agg.FulfillmentChannel,
			Price:                  unitPrice,
			CurrencyID:             "BRL",
			PeriodVisits:           trafficReport.ByASINVisits[agg.ASIN],
			PeriodOrders:           agg.Orders,
			PeriodUnits:            agg.Units,
			PeriodRevenue:          round2(agg.Revenue),
			PeriodSaleFees:         round2(agg.SaleFees),
			PeriodShippingCost:     round2(agg.ShippingCost),
			PeriodDiscounts:        round2(agg.Discounts),
			PeriodMarketplaceCosts: round2(agg.SaleFees + agg.ShippingCost + agg.Discounts),
		}
		lm.PeriodNetRevenue = round2(lm.PeriodRevenue - lm.PeriodMarketplaceCosts)
		lm.PeriodNetProfit = lm.PeriodNetRevenue
		if lm.PeriodRevenue > 0 {
			lm.ProfitMarginPct = round2(lm.PeriodNetProfit * 100.0 / lm.PeriodRevenue)
		}
		if lm.PeriodVisits > 0 && lm.PeriodOrders > 0 {
			lm.ConversionRatePct = round2(float64(lm.PeriodOrders) * 100.0 / float64(lm.PeriodVisits))
		}
		items = append(items, lm)
	}

	// Traffic block: use real Sales & Traffic sessions when Brand Analytics report is available,
	// otherwise display daily paid orders (same clean behavior as Shopee).
	traffic := domain.TrafficMetrics{
		SeriesLabel: "Pedidos Diários",
		DailySeries: dailyOrders,
	}
	if trafficReport.Loaded && trafficReport.TotalVisits > 0 {
		traffic.TotalVisits = trafficReport.TotalVisits
		traffic.AvgDailyVisits = round2(float64(trafficReport.TotalVisits) / float64(max(days, 1)))
		if len(trafficReport.DailyVisits) > 0 {
			traffic.SeriesLabel = "Sessões Diárias"
			traffic.DailySeries = trafficReport.DailyVisits
		}
		if salesMetrics.PaidOrders > 0 {
			salesMetrics.ConversionRatePct = round2(float64(salesMetrics.PaidOrders) * 100.0 / float64(traffic.TotalVisits))
		}
		if salesMetrics.GrossRevenue > 0 {
			salesMetrics.RevenuePerVisit = round2(salesMetrics.GrossRevenue / float64(traffic.TotalVisits))
		}
	}

	report.Seller = buildAmazonSellerProfile(st.SellerID, st.SellerName, participation, salesMetrics)
	report.Traffic = traffic
	report.Sales = salesMetrics
	report.Catalog = buildAmazonCatalogSummary(max(listingsTotal, len(items)), items)
	report.Items = items
	report.TopPerformers = selectAmazonTopPerformers(items, 10)
	report.NeedsAttention = selectAmazonNeedsAttention(items, 15)
	report.Recommendations = BuildRecommendations(report)
	sort.Strings(report.Warnings)

	return report, nil
}

func enrichAmazonOrders(ctx context.Context, p *Provider, accountKey string, orders []AmazonOrder, txFinancials map[string]OrderFinancials, addWarn func(string)) {
	if len(orders) == 0 {
		return
	}
	const maxEnrichedOrders = 150
	const maxWorkers = 3
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	var warnOnce sync.Once

	limit := min(len(orders), maxEnrichedOrders)
	for i := 0; i < limit; i++ {
		idx := i
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			items, err := p.GetOrderItems(ctx, accountKey, orders[idx].AmazonOrderID)
			if err != nil {
				warnOnce.Do(func() {
					addWarn("Falha parcial ao buscar itens de pedidos na Amazon (/orderItems): " + err.Error())
				})
			} else {
				orders[idx].Items = items
			}

			st := strings.ToUpper(strings.TrimSpace(orders[idx].OrderStatus))
			if st == "CANCELED" || st == "CANCELLED" || st == "PENDING" {
				return
			}
			fin, ok := txFinancials[orders[idx].AmazonOrderID]
			if !ok || !fin.Loaded {
				fin = p.GetOrderFinancialEvents(ctx, accountKey, orders[idx].AmazonOrderID)
			}
			if fin.Loaded {
				orders[idx].FinancialsLoaded = true
				orders[idx].SellerSaleFees = fin.SaleFees
				orders[idx].SellerShippingCost = fin.ShippingCost
				orders[idx].SellerDiscountTotal = fin.Discounts
				orders[idx].SellerNetProceeds = fin.NetProceeds
			}
		}()
	}
	wg.Wait()
}

type amazonItemSales struct {
	SKU                string
	ASIN               string
	Title              string
	FulfillmentChannel string
	Orders             int
	Units              int
	Revenue            float64
	SaleFees           float64
	ShippingCost       float64
	Discounts          float64
}

// reconcileAmazonOrderCosts ensures product gross minus itemized marketplace costs matches
// Amazon Finances SellerNetProceeds without double-deducting PromotionDiscount or distorting
// seller shipping when the buyer paid shipping at checkout.
func reconcileAmazonOrderCosts(orderGross, netProceeds, fees, ship, disc, buyerShipping float64, financialsLoaded bool) (float64, float64, float64, float64) {
	if !financialsLoaded {
		return orderGross, fees, ship, disc
	}
	if buyerShipping > 0 && ship > 0 {
		netShip := ship - buyerShipping
		if netShip < 0 {
			netShip = 0
		}
		ship = round2(netShip)
	}
	if netProceeds <= 0 {
		return orderGross, fees, ship, disc
	}
	if orderGross < netProceeds {
		orderGross = round2(netProceeds + fees + ship)
		disc = 0
		return orderGross, fees, ship, disc
	}
	targetCosts := round2(orderGross - netProceeds)
	itemized := round2(fees + ship + disc)
	diff := round2(itemized - targetCosts)
	if math.Abs(diff) <= 0.01 {
		return orderGross, fees, ship, disc
	}
	if diff > 0 {
		if disc > 0 {
			trim := math.Min(disc, diff)
			disc = round2(disc - trim)
			diff = round2(diff - trim)
		}
		if diff > 0 && ship > 0 {
			trim := math.Min(ship, diff)
			ship = round2(ship - trim)
			diff = round2(diff - trim)
		}
		if diff > 0 && fees > 0 {
			trim := math.Min(fees, diff)
			fees = round2(fees - trim)
		}
	} else {
		fees = round2(fees + (-diff))
	}
	return orderGross, fees, ship, disc
}

func buildAmazonSales(orders []AmazonOrder, from, to time.Time) (
	domain.SalesMetrics,
	map[string]*amazonItemSales,
	map[string]*amazonItemSales,
	[]domain.DailyVisitsPoint,
) {
	out := domain.SalesMetrics{
		PeriodOrders: len(orders),
		CurrencyID:   "BRL",
		DataSource:   "live_api",
	}
	bySKU := make(map[string]*amazonItemSales)
	byASIN := make(map[string]*amazonItemSales)
	byDay := make(map[string]int)

	brt := time.FixedZone("BRT", -3*3600)
	fromDay := time.Date(from.In(brt).Year(), from.In(brt).Month(), from.In(brt).Day(), 0, 0, 0, 0, brt)
	toDay := time.Date(to.In(brt).Year(), to.In(brt).Month(), to.In(brt).Day(), 0, 0, 0, 0, brt)
	for d := fromDay; !d.After(toDay); d = d.AddDate(0, 0, 1) {
		byDay[d.Format("2006-01-02")] = 0
	}

	for _, o := range orders {
		if o.OrderTotalCurrency != "" {
			out.CurrencyID = o.OrderTotalCurrency
		}
		st := strings.ToUpper(strings.TrimSpace(o.OrderStatus))
		if st == "CANCELED" || st == "CANCELLED" {
			out.CanceledOrders++
			continue
		}
		if st == "PENDING" || st == "PENDINGAVAILABILITY" {
			// Pending orders haven't finalized payment yet.
			continue
		}

		out.PaidOrders++

		itemsGross := 0.0
		itemsShipping := 0.0
		itemDiscounts := 0.0
		for _, it := range o.Items {
			itemsGross += it.ItemPrice
			itemsShipping += it.ShippingPrice
			itemDiscounts += it.PromotionDiscount
		}
		// Per Amazon SP-API, ItemPrice is gross (pre-PromotionDiscount, excluding buyer shipping),
		// whereas OrderTotalAmount already subtracts PromotionDiscount and includes buyer shipping.
		// Prefer itemsGross when available so discounts are never deducted twice.
		usedOrderTotalFallback := false
		orderGross := itemsGross
		if orderGross <= 0 {
			orderGross = o.OrderTotalAmount
			usedOrderTotalFallback = true
		}

		orderFees, orderShip, orderDisc := 0.0, 0.0, 0.0
		if o.FinancialsLoaded {
			orderGross, orderFees, orderShip, orderDisc = reconcileAmazonOrderCosts(
				orderGross,
				o.SellerNetProceeds,
				o.SellerSaleFees,
				o.SellerShippingCost,
				o.SellerDiscountTotal,
				itemsShipping,
				true,
			)
		} else if !usedOrderTotalFallback && itemDiscounts > 0 {
			orderDisc = itemDiscounts
		}

		out.GrossRevenue += orderGross
		out.TotalSaleFees += orderFees
		out.TotalShippingCost += orderShip
		out.TotalDiscounts += orderDisc

		if !o.PurchaseDate.IsZero() {
			day := o.PurchaseDate.In(brt).Format("2006-01-02")
			byDay[day]++
		}

		if len(o.Items) == 0 {
			qty := o.NumberOfItemsShipped + o.NumberOfItemsUnshipped
			if qty <= 0 {
				qty = 1
			}
			out.UnitsSold += qty
			continue
		}

		seenSKU := make(map[string]bool)
		seenASIN := make(map[string]bool)
		for _, it := range o.Items {
			qty := it.QuantityOrdered
			if qty <= 0 {
				qty = 1
			}
			out.UnitsSold += qty

			lineGross := it.ItemPrice
			if lineGross <= 0 && len(o.Items) == 1 {
				lineGross = orderGross
			}
			share := 0.0
			if itemsGross > 0 {
				share = lineGross / itemsGross
			} else if len(o.Items) > 0 {
				share = 1.0 / float64(len(o.Items))
			}

			var lineFees, lineShip, lineDisc float64
			if o.FinancialsLoaded {
				lineFees = orderFees * share
				lineShip = orderShip * share
				lineDisc = orderDisc * share
			} else if !usedOrderTotalFallback {
				lineDisc = it.PromotionDiscount
			}

			skuKey := strings.ToLower(strings.TrimSpace(it.SellerSKU))
			asinKey := strings.ToUpper(strings.TrimSpace(it.ASIN))
			chLabel := mapFulfillmentChannel(o.FulfillmentChannel)

			if skuKey != "" {
				agg, ok := bySKU[skuKey]
				if !ok {
					agg = &amazonItemSales{
						SKU:                it.SellerSKU,
						ASIN:               it.ASIN,
						Title:              it.Title,
						FulfillmentChannel: chLabel,
					}
					bySKU[skuKey] = agg
				}
				if !seenSKU[skuKey] {
					agg.Orders++
					seenSKU[skuKey] = true
				}
				agg.Units += qty
				agg.Revenue += lineGross
				agg.SaleFees += lineFees
				agg.ShippingCost += lineShip
				agg.Discounts += lineDisc
			}
			if asinKey != "" {
				agg, ok := byASIN[asinKey]
				if !ok {
					agg = &amazonItemSales{
						SKU:                it.SellerSKU,
						ASIN:               it.ASIN,
						Title:              it.Title,
						FulfillmentChannel: chLabel,
					}
					byASIN[asinKey] = agg
				}
				if !seenASIN[asinKey] {
					agg.Orders++
					seenASIN[asinKey] = true
				}
				agg.Units += qty
				agg.Revenue += lineGross
				agg.SaleFees += lineFees
				agg.ShippingCost += lineShip
				agg.Discounts += lineDisc
			}
		}
	}

	out.GrossRevenue = round2(out.GrossRevenue)
	out.TotalSaleFees = round2(out.TotalSaleFees)
	out.TotalShippingCost = round2(out.TotalShippingCost)
	out.TotalDiscounts = round2(out.TotalDiscounts)
	out.TotalMarketplaceCosts = round2(out.TotalSaleFees + out.TotalShippingCost + out.TotalDiscounts)
	out.NetRevenue = round2(out.GrossRevenue - out.TotalMarketplaceCosts)
	out.ContributionProfit = out.NetRevenue
	out.NetProfit = out.NetRevenue
	if out.PaidOrders > 0 {
		out.AvgTicket = round2(out.GrossRevenue / float64(out.PaidOrders))
	}
	if out.GrossRevenue > 0 {
		out.FeeSharePct = round2(out.TotalSaleFees * 100.0 / out.GrossRevenue)
		out.MarketplaceCostPct = round2(out.TotalMarketplaceCosts * 100.0 / out.GrossRevenue)
		out.NetRevenuePct = round2(out.NetRevenue * 100.0 / out.GrossRevenue)
		out.NetMarginPct = round2(out.NetProfit * 100.0 / out.GrossRevenue)
	}

	series := make([]domain.DailyVisitsPoint, 0, len(byDay))
	for day, cnt := range byDay {
		series = append(series, domain.DailyVisitsPoint{Date: day, Visits: cnt})
	}
	sort.Slice(series, func(i, j int) bool { return series[i].Date < series[j].Date })

	return out, bySKU, byASIN, series
}

func buildAmazonSellerProfile(sellerID, fallbackName string, part SellerParticipationInfo, sales domain.SalesMetrics) domain.SellerProfileMetrics {
	cancRate := 0.0
	denom := sales.PaidOrders + sales.CanceledOrders
	if denom > 0 {
		cancRate = float64(sales.CanceledOrders) / float64(denom)
	}

	levelID := "5_green"
	levelLabel := "Ideal (Saudável)"
	if part.HasSuspended {
		levelID = "3_yellow"
		levelLabel = "Atenção (Anúncios Suspensos)"
	}
	if cancRate > 0.025 {
		levelID = "1_red"
		levelLabel = fmt.Sprintf("Risco Cancelamento (%.1f%%)", cancRate*100)
	} else if cancRate > 0.015 && levelID == "5_green" {
		levelID = "3_yellow"
		levelLabel = fmt.Sprintf("Atenção (%.1f%% cancel.)", cancRate*100)
	}

	site := firstNonEmpty(part.CountryCode, "BR")
	return domain.SellerProfileMetrics{
		UserID:             sellerID,
		Nickname:           firstNonEmpty(part.StoreName, fallbackName, "Amazon Seller "+sellerID),
		SiteID:             site,
		Permalink:          "https://sellercentral.amazon.com.br",
		ReputationLevelID:  levelID,
		ReputationLabel:    levelLabel,
		HistoricCompleted:  sales.PaidOrders,
		HistoricCanceled:   sales.CanceledOrders,
		HistoricTotal:      sales.PeriodOrders,
		RatingPositive:     1.0,
		SalesPeriod:        "período",
		SalesCompleted:     sales.PaidOrders,
		CancellationsRate:  cancRate,
		CancellationsCount: sales.CanceledOrders,
	}
}

func isAmazonParentListingRaw(raw map[string]any) bool {
	if offers, ok := raw["offers"].([]any); ok && len(offers) > 0 {
		return false
	}
	if avail, ok := raw["fulfillmentAvailability"].([]any); ok && len(avail) > 0 {
		return false
	}
	attrs, ok := raw["attributes"].(map[string]any)
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(extractFirstAttrString(attrs, "parentage_level")), "parent")
}

func parseAmazonListing(
	raw map[string]any,
	salesBySKU map[string]*amazonItemSales,
	salesByASIN map[string]*amazonItemSales,
	visitsByASIN map[string]int,
) domain.ListingMetric {
	sku := strings.TrimSpace(asString(raw["sku"]))
	asin := ""
	title := ""
	productType := strings.TrimSpace(asString(raw["productType"]))
	status := "active"
	hasMainImage := false

	if sums, ok := raw["summaries"].([]any); ok && len(sums) > 0 {
		if s0, ok := sums[0].(map[string]any); ok {
			asin = strings.TrimSpace(asString(s0["asin"]))
			title = strings.TrimSpace(asString(s0["itemName"]))
			if pt := strings.TrimSpace(asString(s0["productType"])); pt != "" {
				productType = pt
			}
			if mi, ok := s0["mainImage"].(map[string]any); ok && strings.TrimSpace(asString(mi["link"])) != "" {
				hasMainImage = true
			}
			if statuses, ok := s0["status"].([]any); ok && len(statuses) > 0 {
				isBuyable := false
				for _, stVal := range statuses {
					up := strings.ToUpper(strings.TrimSpace(asString(stVal)))
					if up == "BUYABLE" || up == "DISCOVERABLE" {
						isBuyable = true
					}
				}
				if !isBuyable {
					status = "paused"
				}
			}
		}
	}

	attrs, _ := raw["attributes"].(map[string]any)
	if title == "" {
		title = extractFirstAttrString(attrs, "item_name")
	}
	desc := extractFirstAttrString(attrs, "product_description")
	bulletCount := countAttrEntries(attrs, "bullet_point")
	gtin := ExtractExternalID(attrs)
	hasGTINExemption := hasBoolAttr(attrs, "supplier_declared_has_product_identifier_exemption")
	pics := ExtractImageLocations(attrs)
	picCount := len(pics)
	if picCount == 0 && hasMainImage {
		picCount = 1
	}

	// Price from offers or purchasable_offer attribute
	price := 0.0
	if offers, ok := raw["offers"].([]any); ok {
		for _, entry := range offers {
			if om, ok := entry.(map[string]any); ok {
				if pm, ok := om["price"].(map[string]any); ok {
					if amt, okF := asFloat(pm["amount"]); okF && amt > 0 {
						price = amt
						break
					}
				}
			}
		}
	}
	if price <= 0 && attrs != nil {
		price = extractOfferAttrPrice(attrs)
	}

	// Stock & fulfillment channel
	stock := 0
	logisticType := "FBM"
	if avail, ok := raw["fulfillmentAvailability"].([]any); ok {
		for _, entry := range avail {
			if fm, ok := entry.(map[string]any); ok {
				stock += intVal(fm["quantity"])
				code := strings.ToUpper(strings.TrimSpace(asString(fm["fulfillmentChannelCode"])))
				if strings.HasPrefix(code, "AMAZON") {
					logisticType = "FBA"
				}
			}
		}
	}

	// SP-API issues (ERROR / WARNING)
	errorIssues := 0
	warnIssues := 0
	var issueMessages []string
	if issues, ok := raw["issues"].([]any); ok {
		for _, entry := range issues {
			im, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			sev := strings.ToUpper(strings.TrimSpace(asString(im["severity"])))
			msg := strings.TrimSpace(asString(im["message"]))
			if sev == "ERROR" {
				errorIssues++
				if msg != "" && len(issueMessages) < 3 {
					issueMessages = append(issueMessages, msg)
				}
			} else if sev == "WARNING" {
				warnIssues++
			}
		}
	}

	id := firstNonEmpty(asin, sku)
	if id == "" {
		return domain.ListingMetric{}
	}
	permalink := ""
	if asin != "" {
		permalink = "https://www.amazon.com.br/dp/" + asin
	}
	if errorIssues > 0 && status == "paused" {
		status = "under_review"
	}

	lm := domain.ListingMetric{
		ID:                id,
		Marketplace:       domain.MarketplaceAmazon,
		SellerSKU:         sku,
		Title:             firstNonEmpty(title, sku, asin),
		Status:            status,
		CategoryID:        productType,
		Permalink:         permalink,
		ListingTypeID:     "amazon_sp_api",
		LogisticType:      logisticType,
		FreeShipping:      logisticType == "FBA",
		CatalogListing:    asin != "",
		Price:             round2(price),
		CurrencyID:        "BRL",
		AvailableQuantity: stock,
		PictureCount:      picCount,
		HasGTIN:           gtin != "" || hasGTINExemption,
		HealthGauge:       "healthy",
	}

	if visitsByASIN != nil && asin != "" {
		lm.PeriodVisits = visitsByASIN[asin]
	}

	var agg *amazonItemSales
	if sku != "" {
		agg = salesBySKU[strings.ToLower(sku)]
	}
	if agg == nil && asin != "" {
		agg = salesByASIN[strings.ToUpper(asin)]
	}
	if agg != nil {
		lm.PeriodOrders = agg.Orders
		lm.PeriodUnits = agg.Units
		lm.SoldQuantity = agg.Units
		lm.PeriodRevenue = round2(agg.Revenue)
		lm.PeriodSaleFees = round2(agg.SaleFees)
		lm.PeriodShippingCost = round2(agg.ShippingCost)
		lm.PeriodDiscounts = round2(agg.Discounts)
		lm.PeriodMarketplaceCosts = round2(agg.SaleFees + agg.ShippingCost + agg.Discounts)
		lm.PeriodNetRevenue = round2(lm.PeriodRevenue - lm.PeriodMarketplaceCosts)
		lm.PeriodNetProfit = lm.PeriodNetRevenue
		if lm.PeriodRevenue > 0 {
			lm.ProfitMarginPct = round2(lm.PeriodNetProfit * 100.0 / lm.PeriodRevenue)
		}
	}
	if lm.PeriodVisits > 0 && lm.PeriodOrders > 0 {
		lm.ConversionRatePct = round2(float64(lm.PeriodOrders) * 100.0 / float64(lm.PeriodVisits))
	}

	if errorIssues > 0 {
		lm.HealthGauge = "unhealthy"
	} else if warnIssues > 0 || (status == "active" && stock <= 2) {
		lm.HealthGauge = "warning"
	}

	score, level, actions := computeAmazonListingQuality(lm, len(desc), bulletCount, errorIssues)
	lm.QualityScore = &score
	lm.QualityLevel = level
	lm.PendingActions = append(actions, issueMessages...)
	lm.AttentionReasons = evaluateAmazonAttention(lm, bulletCount, errorIssues)

	return lm
}

func computeAmazonListingQuality(it domain.ListingMetric, descLen, bulletCount, errorIssues int) (float64, string, []string) {
	score := 0.0
	var pending []string

	// 1. Photos (25 pts)
	switch {
	case it.PictureCount >= 6:
		score += 25
	case it.PictureCount >= 4:
		score += 18
		pending = append(pending, "Adicionar 6+ imagens (fundo branco + ângulos de uso)")
	case it.PictureCount >= 2:
		score += 10
		pending = append(pending, "Expandir galeria de fotos (mínimo 5 imagens)")
	case it.PictureCount == 1:
		score += 5
		pending = append(pending, "Anúncio com apenas 1 foto — adicionar fotos de detalhe e escala")
	default:
		pending = append(pending, "Sem imagem principal cadastrada")
	}

	// 2. Title SEO (20 pts)
	tLen := len([]rune(strings.TrimSpace(it.Title)))
	switch {
	case tLen >= 60 && tLen <= 180:
		score += 20
	case tLen >= 35:
		score += 14
		pending = append(pending, "Enriquecer título com palavras-chave, material e uso (60-150 chars)")
	default:
		score += 6
		pending = append(pending, "Título muito curto — expandir para melhorar ranqueamento na busca Amazon")
	}

	// 3. Bullet points & description (25 pts)
	if bulletCount >= 5 {
		score += 15
	} else if bulletCount >= 3 {
		score += 10
		pending = append(pending, "Completar os 5 tópicos (bullet points) do anúncio")
	} else {
		pending = append(pending, "Adicionar tópicos (bullet points) com benefícios e dimensões")
	}
	if descLen >= 150 {
		score += 10
	} else if descLen >= 40 {
		score += 5
		pending = append(pending, "Detalhar descrição do produto (material, medidas, cuidados)")
	} else {
		pending = append(pending, "Descrição curta ou ausente")
	}

	// 4. Stock & availability (15 pts)
	if it.AvailableQuantity >= 5 {
		score += 15
	} else if it.AvailableQuantity > 0 {
		score += 9
		pending = append(pending, "Estoque baixo — repor para não perder a Oferta em Destaque")
	} else if it.Status == "active" {
		pending = append(pending, "Estoque zerado — repor imediatamente")
	}

	// 5. Compliance & SP-API health (15 pts)
	if errorIssues == 0 {
		score += 10
	} else {
		pending = append(pending, fmt.Sprintf("Corrigir %d erro(s) reportados pela Amazon SP-API", errorIssues))
	}
	if it.HasGTIN {
		score += 5
	}

	level := "Básico"
	if score >= 80 {
		level = "Profissional"
	} else if score >= 60 {
		level = "Satisfatório"
	}
	return round2(score), level, pending
}

func evaluateAmazonAttention(it domain.ListingMetric, bulletCount, errorIssues int) []string {
	var reasons []string
	if errorIssues > 0 {
		reasons = append(reasons, fmt.Sprintf("%d pendência(s) SP-API", errorIssues))
	}
	if it.Status == "active" && it.AvailableQuantity == 0 {
		reasons = append(reasons, "Estoque zerado")
	} else if it.Status == "active" && it.AvailableQuantity <= 3 {
		reasons = append(reasons, fmt.Sprintf("Estoque baixo (%d un.)", it.AvailableQuantity))
	}
	if it.PictureCount < 4 {
		reasons = append(reasons, fmt.Sprintf("Poucas fotos (%d)", it.PictureCount))
	}
	if bulletCount < 3 {
		reasons = append(reasons, "Sem tópicos (bullet points)")
	}
	if !it.HasGTIN {
		reasons = append(reasons, "Sem GTIN/isenção")
	}
	if it.PeriodVisits >= 30 && it.PeriodOrders == 0 {
		reasons = append(reasons, fmt.Sprintf("%d sessões sem venda", it.PeriodVisits))
	}
	return reasons
}

func buildAmazonCatalogSummary(totalItems int, items []domain.ListingMetric) domain.CatalogSummary {
	cat := domain.CatalogSummary{
		TotalItems:    totalItems,
		AnalyzedItems: len(items),
	}
	var scoreSum float64
	for _, it := range items {
		switch it.Status {
		case "active":
			cat.ActiveItems++
		case "under_review":
			cat.UnderReviewItems++
		default:
			cat.PausedItems++
		}
		if !it.HasGTIN {
			cat.MissingGTINCount++
		}
		if it.HealthGauge == "unhealthy" {
			cat.UnhealthyExposureCount++
		} else if it.HealthGauge == "warning" {
			cat.WarningExposureCount++
		}
		if it.LogisticType == "FBA" {
			cat.FulfillmentCount++
			cat.FreeShippingCount++
		}
		if it.CatalogListing {
			cat.CatalogListingCount++
		}
		if it.Status == "active" && it.AvailableQuantity == 0 {
			cat.OutOfStockActiveCount++
		} else if it.Status == "active" && it.AvailableQuantity <= 3 {
			cat.LowStockCount++
		}
		if it.PictureCount < 4 {
			cat.LowPictureCount++
		}
		if it.AvailableQuantity > 0 {
			cat.TotalStockUnits += it.AvailableQuantity
			if it.Price > 0 {
				cat.InventoryRetailValue += float64(it.AvailableQuantity) * it.Price
			}
		}
		if it.SoldQuantity > 0 {
			cat.HistoricUnitsSold += it.SoldQuantity
		}
		if it.QualityScore != nil {
			cat.QualityEvaluatedCount++
			scoreSum += *it.QualityScore
			switch {
			case *it.QualityScore >= 80:
				cat.QualityProfessionalCount++
			case *it.QualityScore >= 60:
				cat.QualitySatisfactoryCount++
			default:
				cat.QualityBasicCount++
			}
		}
	}
	cat.InventoryRetailValue = round2(cat.InventoryRetailValue)
	if cat.QualityEvaluatedCount > 0 {
		cat.AvgQualityScore = round2(scoreSum / float64(cat.QualityEvaluatedCount))
	}
	return cat
}

func selectAmazonTopPerformers(items []domain.ListingMetric, limit int) []domain.ListingMetric {
	cp := make([]domain.ListingMetric, len(items))
	copy(cp, items)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].PeriodRevenue != cp[j].PeriodRevenue {
			return cp[i].PeriodRevenue > cp[j].PeriodRevenue
		}
		if cp[i].PeriodOrders != cp[j].PeriodOrders {
			return cp[i].PeriodOrders > cp[j].PeriodOrders
		}
		return cp[i].PeriodVisits > cp[j].PeriodVisits
	})
	if len(cp) > limit {
		cp = cp[:limit]
	}
	return cp
}

func selectAmazonNeedsAttention(items []domain.ListingMetric, limit int) []domain.ListingMetric {
	var out []domain.ListingMetric
	for _, it := range items {
		if len(it.AttentionReasons) > 0 {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].AttentionReasons) != len(out[j].AttentionReasons) {
			return len(out[i].AttentionReasons) > len(out[j].AttentionReasons)
		}
		return out[i].PeriodRevenue > out[j].PeriodRevenue
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// BuildRecommendations produces prioritized action items tailored to Amazon Brasil.
func BuildRecommendations(r domain.StoreMetricsReport) []domain.ImprovementRecommendation {
	var recs []domain.ImprovementRecommendation

	if r.Catalog.UnhealthyExposureCount > 0 {
		var affected []string
		for _, it := range r.Items {
			if it.HealthGauge == "unhealthy" {
				affected = append(affected, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "critica",
			Category: "Catálogo SP-API",
			Title:    "Corrigir anúncios com pendências/erros na Amazon",
			Evidence: fmt.Sprintf("%d anúncio(s) apresentam erros reportados pela Listings Items API (podem ficar suprimidos na busca).", r.Catalog.UnhealthyExposureCount),
			Impact:   "Recuperação imediata de visibilidade e elegibilidade para compra na Amazon Brasil.",
			ActionSteps: []string{
				"Revisar os campos obrigatórios (imagem principal fundo branco, marca/Genérico e categoria) nos anúncios listados.",
				"Usar a validação oficial (VALIDATION_PREVIEW) no Publicador AZ3D antes de reenviar.",
			},
			AffectedItems: affected,
		})
	}

	if r.Seller.CancellationsRate > 0.02 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "critica",
			Category: "Saúde da Conta",
			Title:    "Reduzir taxa de cancelamento pré-envio na Amazon",
			Evidence: fmt.Sprintf("Taxa de cancelamento atual em %.2f%% (limite oficial Amazon BR: <= 2,5%%).", r.Seller.CancellationsRate*100),
			Impact:   "Protege a conta contra suspensão e preserva a Oferta em Destaque (Buy Box).",
			ActionSteps: []string{
				"Manter estoque real sincronizado entre AZ3D e Amazon.",
				"Despachar pedidos dentro do prazo configurado de manuseio (handling time).",
			},
		})
	}

	if r.Catalog.OutOfStockActiveCount > 0 || r.Catalog.LowStockCount > 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Estoque",
			Title:    "Repor itens com estoque crítico ou zerado",
			Evidence: fmt.Sprintf("%d item(ns) ativos com estoque zerado e %d com estoque <= 3 unidades.", r.Catalog.OutOfStockActiveCount, r.Catalog.LowStockCount),
			Impact:   "Evita perda da Buy Box e queda no ranking orgânico da Amazon.",
			ActionSteps: []string{
				"Priorizar produção 3D dos SKUs com maior giro e atualizar o estoque disponível.",
			},
		})
	}

	if r.Catalog.LowPictureCount > 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "media",
			Category: "Conteúdo & Conversão",
			Title:    "Fortalecer galeria de fotos e tópicos (bullet points)",
			Evidence: fmt.Sprintf("%d de %d anúncios analisados possuem menos de 4 imagens.", r.Catalog.LowPictureCount, r.Catalog.AnalyzedItems),
			Impact:   "Listagens na Amazon com 5+ imagens (capa fundo branco + fotos ambientadas + escala) convertem significativamente mais.",
			ActionSteps: []string{
				"Garantir foto principal em fundo branco puro (1000x1000px+) e 4-6 fotos adicionais mostrando uso e dimensões.",
				"Preencher os 5 bullet points destacando material (PLA/PETG), medidas exatas e acabamento.",
			},
		})
	}

	if r.Catalog.FulfillmentCount == 0 && r.Sales.PaidOrders > 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Logística Amazon",
			Title:    "Avaliar DBA (Delivery by Amazon) ou FBA para os campeões de venda",
			Evidence: fmt.Sprintf("100%% dos %d anúncios analisados operam em envio próprio (FBM).", r.Catalog.AnalyzedItems),
			Impact:   "Frete mais competitivo e selo Prime aumentam a conversão e a taxa de Oferta em Destaque.",
			ActionSteps: []string{
				"Testar DBA ou enviar pequeno lote dos 2-3 produtos mais vendidos para o FBA.",
			},
		})
	}

	if len(recs) == 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Expansão de Catálogo",
			Title:    "Expandir catálogo da loja na Amazon Brasil",
			Evidence: fmt.Sprintf("%d anúncio(s) ativos analisados com saúde operacional estável.", r.Catalog.ActiveItems),
			Impact:   "Trazer os produtos já validados no Mercado Livre e Shopee amplia a receita com baixo custo marginal.",
			ActionSteps: []string{
				"Importar um molde de anúncio Amazon no Publicador AZ3D e replicar os best-sellers com isenção de GTIN ou EAN próprio.",
			},
		})
	}

	return recs
}

func mapFulfillmentChannel(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "AFN":
		return "FBA"
	case "MFN":
		return "FBM"
	default:
		return strings.TrimSpace(raw)
	}
}

func countAttrEntries(attrs map[string]any, key string) int {
	if attrs == nil {
		return 0
	}
	switch list := attrs[key].(type) {
	case []any:
		return len(list)
	case []map[string]any:
		return len(list)
	default:
		return 0
	}
}

func hasBoolAttr(attrs map[string]any, key string) bool {
	if attrs == nil {
		return false
	}
	switch list := attrs[key].(type) {
	case []any:
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if b, okB := m["value"].(bool); okB && b {
					return true
				}
			}
		}
	case []map[string]any:
		for _, m := range list {
			if b, okB := m["value"].(bool); okB && b {
				return true
			}
		}
	}
	return false
}

func extractOfferAttrPrice(attrs map[string]any) float64 {
	offers, ok := attrs["purchasable_offer"].([]any)
	if !ok {
		return 0
	}
	for _, entry := range offers {
		om, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		ourPrices, ok := om["our_price"].([]any)
		if !ok {
			continue
		}
		for _, op := range ourPrices {
			opm, ok := op.(map[string]any)
			if !ok {
				continue
			}
			scheds, ok := opm["schedule"].([]any)
			if !ok {
				continue
			}
			for _, sc := range scheds {
				scm, ok := sc.(map[string]any)
				if !ok {
					continue
				}
				if v, okF := asFloat(scm["value_with_tax"]); okF && v > 0 {
					return v
				}
			}
		}
	}
	return 0
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
