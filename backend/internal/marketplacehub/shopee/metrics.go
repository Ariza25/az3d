package shopee

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// CollectStoreMetrics gathers Shopee shop profile, Account Health performance, penalty points,
// listing catalog + extra engagement (30-day views, likes, sales, ratings), orders, and
// generates prioritized improvement recommendations for Shopee Brazil.
func (p *Provider) CollectStoreMetrics(ctx context.Context, opts domain.StoreMetricsOptions) (domain.StoreMetricsReport, error) {
	accountKey := strings.TrimSpace(opts.AccountKey)
	if accountKey == "" {
		accountKey = "default"
	}
	now := time.Now().UTC()
	rng, rngErr := domain.ResolveMetricsDateRange(now, opts.Days, opts.DateFrom, opts.DateTo, 150)
	if rngErr != nil {
		return domain.StoreMetricsReport{
			Marketplace: domain.MarketplaceShopee,
			AccountKey:  accountKey,
			GeneratedAt: now,
		}, rngErr
	}
	days := rng.Days
	from := rng.From
	to := rng.To
	maxItems := opts.MaxItems
	if maxItems <= 0 {
		maxItems = 100
	}
	if maxItems > 200 {
		maxItems = 200
	}

	report := domain.StoreMetricsReport{
		Marketplace: domain.MarketplaceShopee,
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
			"SHOPEE_NOT_AUTHENTICATED",
			"Loja da Shopee não autenticada. Acesse GET /api/v1/auth/shopee/login para conectar primeiro.",
		)
	}

	var (
		mu             sync.Mutex
		wg             sync.WaitGroup
		shopInfo       ShopInfo
		shopPerf       ShopPerformance
		penaltyPts     int
		penaltyErr     error
		normalIDs      []int64
		normalTotal    int
		unlistTotal    int
		reviewTotal    int
		bannedIDs      []int64
		bannedTotal    int
		orderSummaries []OrderSummary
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
		info, e := p.GetShopInfo(ctx, accountKey)
		if e != nil {
			addWarn("Falha ao consultar dados da loja (get_shop_info): " + e.Error())
			return
		}
		shopInfo = info
	})
	runAsync(func() {
		perf, e := p.GetShopPerformance(ctx, accountKey)
		if e != nil {
			addWarn("Falha ao consultar saúde da conta (get_shop_performance): " + e.Error())
			return
		}
		shopPerf = perf
	})
	runAsync(func() {
		pts, e := p.GetShopPenalty(ctx, accountKey)
		if e != nil {
			penaltyErr = e
			return
		}
		penaltyPts = pts
	})
	runAsync(func() {
		ids, tot, e := p.GetItemList(ctx, accountKey, "NORMAL", maxItems)
		if e != nil {
			addWarn("Falha ao listar anúncios ativos (get_item_list NORMAL): " + e.Error())
			return
		}
		normalIDs = ids
		normalTotal = tot
	})
	runAsync(func() {
		_, tot, e := p.GetItemList(ctx, accountKey, "UNLIST", 0)
		if e != nil {
			addWarn("Falha ao contar anúncios ocultos/pausados (UNLIST): " + e.Error())
			return
		}
		unlistTotal = tot
	})
	runAsync(func() {
		_, tot, e := p.GetItemList(ctx, accountKey, "REVIEWING", 0)
		if e != nil {
			addWarn("Falha ao contar anúncios em revisão (REVIEWING): " + e.Error())
			return
		}
		reviewTotal = tot
	})
	runAsync(func() {
		ids, tot, e := p.GetItemList(ctx, accountKey, "BANNED", 20)
		if e != nil {
			addWarn("Falha ao contar anúncios banidos (BANNED): " + e.Error())
			return
		}
		bannedIDs = ids
		bannedTotal = tot
	})
	runAsync(func() {
		list, e := p.GetOrderListRange(ctx, accountKey, from, to, 500)
		if e != nil {
			addWarn("Falha ao listar pedidos do período (get_order_list): " + e.Error())
			return
		}
		orderSummaries = list
	})

	wg.Wait()

	// Combine penalty points from both endpoints (take higher non-zero).
	if penaltyPts > shopPerf.PenaltyPoints {
		shopPerf.PenaltyPoints = penaltyPts
	}
	if penaltyErr != nil && !shopPerf.Loaded {
		addWarn("Falha ao consultar pontos de penalidade na Shopee (get_penalty_point_history): " + penaltyErr.Error())
	}

	// Fetch bulk item base info, extra info (views/likes/sales/ratings), and order details concurrently.
	allItemIDs := mergeUniqueInt64(maxItems, bannedIDs, normalIDs)
	orderSNs := make([]string, 0, len(orderSummaries))
	for _, osum := range orderSummaries {
		if osum.OrderSN != "" {
			orderSNs = append(orderSNs, osum.OrderSN)
		}
	}

	var (
		baseItems      []map[string]any
		extraByID      map[int64]ItemExtraInfo
		orderDetails   []OrderDetail
		shopeeComments []ItemComment
	)

	var wg2 sync.WaitGroup
	wg2.Add(4)
	go func() {
		defer wg2.Done()
		items, e := p.GetItemsBaseInfoBulk(ctx, accountKey, allItemIDs)
		if e != nil {
			addWarn("Falha parcial ao buscar detalhes dos produtos (get_item_base_info): " + e.Error())
		}
		baseItems = items
	}()
	go func() {
		defer wg2.Done()
		extra, e := p.GetItemsExtraInfoBulk(ctx, accountKey, allItemIDs)
		if e != nil {
			addWarn("Falha parcial ao buscar views/likes/avaliações (get_item_extra_info): " + e.Error())
		}
		extraByID = extra
	}()
	go func() {
		defer wg2.Done()
		details, e := p.GetOrdersDetailBulk(ctx, accountKey, orderSNs)
		if e != nil {
			addWarn("Falha parcial ao buscar detalhes dos pedidos (get_order_detail): " + e.Error())
		}
		orderDetails = details
	}()
	go func() {
		defer wg2.Done()
		comments, e := p.GetItemComments(ctx, accountKey, 60)
		if e != nil {
			addWarn("Falha parcial ao consultar comentários de avaliações na Shopee (get_comment): " + e.Error())
			return
		}
		shopeeComments = comments
	}()
	wg2.Wait()

	// Hydrate variation-based listings (has_model=true) with real summed stock & price via get_model_list.
	p.HydrateItemsWithModelInfo(ctx, accountKey, baseItems)

	// Enrich paid orders concurrently (max 5 workers) with real Shopee Escrow fees & net payout.
	enrichShopeeOrdersEscrow(ctx, p, accountKey, orderDetails)

	// Aggregate orders & daily order series (separating seller-fault vs buyer/unpaid cancellations).
	salesMetrics, itemSalesMap, dailyOrders, cancelStats := buildShopeeSales(orderDetails, orderSummaries, from, to)

	// Build listing metrics.
	bannedSet := make(map[int64]bool, len(bannedIDs))
	for _, id := range bannedIDs {
		bannedSet[id] = true
	}

	totalViews := 0
	items := make([]domain.ListingMetric, 0, len(baseItems))
	var ratingSum float64
	ratingCount := 0
	totalReviewComments := 0
	for _, raw := range baseItems {
		lm := parseShopeeListing(raw, extraByID, itemSalesMap, bannedSet, st.SellerID)
		if lm.ID == "" {
			continue
		}
		totalViews += lm.PeriodVisits
		if lm.RatingStar > 0 {
			ratingSum += lm.RatingStar
			ratingCount++
		}
		totalReviewComments += lm.CommentCount
		items = append(items, lm)
	}

	// Fill shop rating from item average if get_shop_performance didn't expose it.
	if shopPerf.ShopRating == 0 && ratingCount > 0 {
		shopPerf.ShopRating = round2(ratingSum / float64(ratingCount))
	}

	// Compute store conversion rate & revenue per visit using 30d views sum from items.
	if totalViews > 0 {
		if salesMetrics.PaidOrders > 0 {
			salesMetrics.ConversionRatePct = round2(float64(salesMetrics.PaidOrders) * 100.0 / float64(totalViews))
		}
		if salesMetrics.GrossRevenue > 0 {
			salesMetrics.RevenuePerVisit = round2(salesMetrics.GrossRevenue / float64(totalViews))
		}
	}

	report.Seller = buildShopeeSellerProfile(st.SellerID, st.SellerName, shopInfo, shopPerf, salesMetrics, cancelStats)
	report.Traffic = domain.TrafficMetrics{
		TotalVisits:    totalViews,
		AvgDailyVisits: round2(float64(totalViews) / float64(max(days, 1))),
		SeriesLabel:    "Pedidos Diários",
		DailySeries:    dailyOrders,
	}
	report.Sales = salesMetrics
	report.Questions = domain.QuestionsMetrics{
		AvgResponseMinutes:    round2(shopPerf.ChatResponseMins),
		MedianResponseMinutes: round2(shopPerf.ChatResponseMins),
	}
	// Map Shopee buyer comments (from v2.product.get_comment) to ProductReviewHighlight.
	itemTitleByID := make(map[int64]string, len(items)+len(orderDetails))
	for _, od := range orderDetails {
		for _, oi := range od.ItemList {
			if oi.ItemID > 0 && strings.TrimSpace(oi.ItemName) != "" {
				itemTitleByID[oi.ItemID] = strings.TrimSpace(oi.ItemName)
			}
		}
	}
	for _, lm := range items {
		if id64, err := strconv.ParseInt(lm.ID, 10, 64); err == nil && id64 > 0 && strings.TrimSpace(lm.Title) != "" {
			itemTitleByID[id64] = strings.TrimSpace(lm.Title)
		}
	}

	recentReviews := make([]domain.ProductReviewHighlight, 0, len(shopeeComments))
	commentedItemSet := make(map[int64]bool)
	var commentStarSum float64
	commentStarCount := 0
	for _, sc := range shopeeComments {
		if sc.Hidden {
			continue
		}
		if sc.RatingStar <= 0 && sc.Comment == "" {
			continue
		}
		if sc.ItemID > 0 {
			commentedItemSet[sc.ItemID] = true
		}
		if sc.RatingStar > 0 {
			commentStarSum += float64(sc.RatingStar)
			commentStarCount++
		}
		createdISO := ""
		if sc.CreateTime > 0 {
			createdISO = time.Unix(sc.CreateTime, 0).UTC().Format(time.RFC3339)
		}
		idStr := ""
		if sc.ItemID > 0 {
			idStr = strconv.FormatInt(sc.ItemID, 10)
		}
		recentReviews = append(recentReviews, domain.ProductReviewHighlight{
			ItemID:      idStr,
			ItemTitle:   itemTitleByID[sc.ItemID],
			Channel:     domain.MarketplaceShopee,
			Rate:        sc.RatingStar,
			Content:     sc.Comment,
			BuyerName:   sc.BuyerUsername,
			OrderID:     sc.OrderSN,
			SellerReply: sc.SellerReply,
			MediaURLs:   sc.MediaURLs,
			DateCreated: createdISO,
		})
	}
	sort.Slice(recentReviews, func(i, j int) bool {
		return recentReviews[i].DateCreated > recentReviews[j].DateCreated
	})
	if len(recentReviews) > 40 {
		recentReviews = recentReviews[:40]
	}

	if ratingCount > 0 || totalReviewComments > 0 || shopPerf.ShopRating > 0 || len(recentReviews) > 0 {
		avgR := shopPerf.ShopRating
		if avgR == 0 && ratingCount > 0 {
			avgR = round2(ratingSum / float64(ratingCount))
		}
		if avgR == 0 && commentStarCount > 0 {
			avgR = round2(commentStarSum / float64(commentStarCount))
		}
		reviewedItems := max(ratingCount, len(commentedItemSet))
		totalRevs := max(max(totalReviewComments, ratingCount), len(recentReviews))
		report.PostSale = &domain.PostSaleMetrics{
			ReviewedItemsCount: reviewedItems,
			TotalReviewsCount:  totalRevs,
			AvgStoreRating:     round2(avgR),
			RecentReviews:      recentReviews,
		}
	}
	report.Catalog = buildShopeeCatalogSummary(normalTotal, unlistTotal, reviewTotal, bannedTotal, items)
	report.Items = items
	report.TopPerformers = selectShopeeTopPerformers(items, 10)
	report.NeedsAttention = selectShopeeNeedsAttention(items, 15)
	report.Recommendations = BuildRecommendations(report)
	sort.Strings(report.Warnings)

	return report, nil
}

type shopeeCancelStats struct {
	TotalCanceled       int
	SellerFaultCanceled int
	BuyerOrUnpaidCancel int
}

// isShopeeSellerFaultCancel returns true only when a Shopee cancellation is attributable
// to the seller (e.g., seller canceled, out of stock, or system auto-canceled due to missed shipment).
// Buyer cancellations, remorse, and expired/unpaid Pix or boleto orders return false so they
// never inflate NFR / account-health risk alerts.
func isShopeeSellerFaultCancel(o OrderDetail) bool {
	st := strings.ToUpper(strings.TrimSpace(o.OrderStatus))
	if st == "UNPAID" {
		return false
	}
	by := strings.ToLower(strings.TrimSpace(o.CancelBy))
	reason := strings.ToLower(strings.TrimSpace(o.CancelReason))

	switch by {
	case "seller":
		return true
	case "buyer", "customer":
		return false
	case "system":
		for _, nonFault := range []string{"unpaid", "payment", "pix", "boleto", "not paid", "buyer", "expired", "fraud"} {
			if strings.Contains(reason, nonFault) {
				return false
			}
		}
		for _, fault := range []string{"ship", "arrange", "pickup", "out of stock", "out_of_stock", "seller", "fulfill", "not delivered", "logistics"} {
			if strings.Contains(reason, fault) {
				return true
			}
		}
		return false
	default:
		for _, fault := range []string{"out of stock", "out_of_stock", "seller", "failed to ship", "not shipped"} {
			if strings.Contains(reason, fault) {
				return true
			}
		}
		return false
	}
}

func buildShopeeSellerProfile(shopID, fallbackName string, info ShopInfo, perf ShopPerformance, sales domain.SalesMetrics, cancels shopeeCancelStats) domain.SellerProfileMetrics {
	levelID, levelLabel := mapShopeePerformanceLevel(perf.OverallRating, perf.OverallRatingText, perf.PenaltyPoints)
	nfr := perf.NonFulfillRate
	canc := perf.CancellationRate

	// Only estimate cancellation / NFR from order history when get_shop_performance did NOT return
	// official metrics — and even then, count ONLY seller-fault cancellations (never buyer remorse or unpaid Pix).
	if !perf.Loaded && !perf.HasCancellationRate && cancels.SellerFaultCanceled > 0 {
		denom := sales.PaidOrders + cancels.SellerFaultCanceled
		if denom > 0 {
			canc = float64(cancels.SellerFaultCanceled) / float64(denom)
		}
	}
	if !perf.Loaded && !perf.HasNonFulfillRate && nfr == 0 && canc > 0 {
		nfr = canc
	}

	return domain.SellerProfileMetrics{
		UserID:              shopID,
		Nickname:            firstNonEmpty(info.ShopName, fallbackName, "Shop #"+shopID),
		SiteID:              firstNonEmpty(info.Region, "BR"),
		Permalink:           fmt.Sprintf("https://shopee.com.br/shop/%s", shopID),
		ReputationLevelID:   levelID,
		ReputationLabel:     levelLabel,
		PowerSellerStatus:   info.ShopFulfillmentFlag,
		HistoricCompleted:   sales.PaidOrders,
		HistoricCanceled:    sales.CanceledOrders,
		HistoricTotal:       sales.PeriodOrders,
		RatingPositive:      round2(perf.ShopRating / 5.0),
		SalesPeriod:         "período",
		SalesCompleted:      sales.PaidOrders,
		ClaimsRate:          nfr,
		ClaimsCount:         cancels.SellerFaultCanceled,
		DelayedHandlingRate: perf.LateShipmentRate,
		CancellationsRate:   canc,
		CancellationsCount:  cancels.SellerFaultCanceled,
		PenaltyPoints:       perf.PenaltyPoints,
		ChatResponseRatePct: round2(perf.ChatResponseRate),
		ShopRating:          round2(perf.ShopRating),
	}
}

func mapShopeePerformanceLevel(rating int, text string, penaltyPoints int) (string, string) {
	if penaltyPoints >= 6 {
		return "1_red", fmt.Sprintf("Crítico (%d pts penal.)", penaltyPoints)
	}
	switch rating {
	case 4:
		return "5_green", "Excelente (4/4)"
	case 3:
		return "4_light_green", "Bom (3/4)"
	case 2:
		return "3_yellow", "Melhorar (2/4)"
	case 1:
		return "1_red", "Crítico (1/4)"
	default:
		if strings.TrimSpace(text) != "" {
			return "4_light_green", strings.TrimSpace(text)
		}
		if penaltyPoints == 0 {
			return "5_green", "Saudável (0 penal.)"
		}
		return "3_yellow", fmt.Sprintf("Atenção (%d pts penal.)", penaltyPoints)
	}
}

type shopeeItemSales struct {
	Orders       int
	Units        int
	Revenue      float64
	SaleFees     float64
	ShippingCost float64
	Discounts    float64
}

func enrichShopeeOrdersEscrow(ctx context.Context, p *Provider, accountKey string, details []OrderDetail) {
	const maxEscrowOrders = 250
	const maxWorkers = 5
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	enriched := 0
	for i := range details {
		st := strings.ToUpper(strings.TrimSpace(details[i].OrderStatus))
		if st == "CANCELLED" || st == "IN_CANCEL" || st == "UNPAID" || details[i].OrderSN == "" {
			continue
		}
		if enriched >= maxEscrowOrders {
			break
		}
		enriched++
		idx := i
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			summary := p.GetOrderEscrowSummary(ctx, accountKey, details[idx].OrderSN)
			if !summary.Loaded {
				return
			}
			details[idx].EscrowLoaded = true
			details[idx].EscrowAmount = summary.EscrowAmount
			details[idx].EscrowProductGross = summary.ProductGross
			details[idx].SellerSaleFees = summary.SaleFees
			details[idx].SellerShippingCost = summary.ShippingCost
			details[idx].SellerDiscountTotal = summary.SellerDiscounts
		}()
	}
	wg.Wait()
}

// reconcileShopeeOrderCosts ensures product gross revenue minus itemized marketplace costs
// (fees + shipping + seller discounts) reconciles cleanly with Shopee's official escrow_amount,
// avoiding double-deducted vouchers or buyer-paid shipping distortion.
func reconcileShopeeOrderCosts(orderGross, escrowAmount, fees, ship, disc float64, escrowLoaded bool) (float64, float64, float64, float64) {
	if !escrowLoaded || escrowAmount <= 0 {
		return orderGross, fees, ship, disc
	}
	if orderGross < escrowAmount {
		// Rare case where item list was empty and TotalAmount was already post-voucher/subsidized:
		// restore implied product gross so NetRevenue == escrowAmount.
		orderGross = round2(escrowAmount + fees + ship)
		disc = 0
		return orderGross, fees, ship, disc
	}

	targetCosts := round2(orderGross - escrowAmount)
	itemized := round2(fees + ship + disc)
	diff := round2(itemized - targetCosts)
	if math.Abs(diff) <= 0.01 {
		return orderGross, fees, ship, disc
	}
	if diff > 0 {
		// Trim double-counted discounts first (e.g. voucher_from_seller already reflected in TotalAmount),
		// then shipping rebates, then fee adjustments.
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
		// Additional Shopee-side deductions (e.g. escrow_tax, extra campaign/processing fees)
		// not broken out in the primary fee fields.
		fees = round2(fees + (-diff))
	}
	return orderGross, fees, ship, disc
}

func buildShopeeSales(details []OrderDetail, summaries []OrderSummary, from, to time.Time) (domain.SalesMetrics, map[int64]*shopeeItemSales, []domain.DailyVisitsPoint, shopeeCancelStats) {
	out := domain.SalesMetrics{
		PeriodOrders: max(len(summaries), len(details)),
		CurrencyID:   "BRL",
		DataSource:   "live_api",
	}
	var cancels shopeeCancelStats
	perItem := make(map[int64]*shopeeItemSales)
	byDay := make(map[string]int)

	brt := time.FixedZone("BRT", -3*3600)
	fromDay := time.Date(from.In(brt).Year(), from.In(brt).Month(), from.In(brt).Day(), 0, 0, 0, 0, brt)
	toDay := time.Date(to.In(brt).Year(), to.In(brt).Month(), to.In(brt).Day(), 0, 0, 0, 0, brt)
	// Pre-populate daily buckets for smooth chart rendering.
	for d := fromDay; !d.After(toDay); d = d.AddDate(0, 0, 1) {
		byDay[d.Format("2006-01-02")] = 0
	}

	for _, o := range details {
		if o.Currency != "" {
			out.CurrencyID = o.Currency
		}
		st := strings.ToUpper(strings.TrimSpace(o.OrderStatus))
		if st == "CANCELLED" || st == "IN_CANCEL" || st == "UNPAID" {
			out.CanceledOrders++
			cancels.TotalCanceled++
			if isShopeeSellerFaultCancel(o) {
				cancels.SellerFaultCanceled++
			} else {
				cancels.BuyerOrUnpaidCancel++
			}
			continue
		}
		out.PaidOrders++

		itemsGross := 0.0
		for _, it := range o.ItemList {
			qty := it.ModelQuantityPurchased
			if qty <= 0 {
				qty = 1
			}
			price := it.ModelDiscountedPrice
			if price <= 0 {
				price = it.ModelOriginalPrice
			}
			itemsGross += price * float64(qty)
		}

		// Prefer item selling subtotal (excludes buyer-paid shipping and pre-voucher) so
		// seller vouchers are never double-deducted and buyer shipping does not distort revenue.
		orderGross := itemsGross
		if orderGross <= 0 && o.EscrowLoaded && o.EscrowProductGross > 0 {
			orderGross = o.EscrowProductGross
		}
		if orderGross <= 0 {
			orderGross = o.TotalAmount
		}

		orderFees, orderShip, orderDisc := 0.0, 0.0, 0.0
		if o.EscrowLoaded {
			orderGross, orderFees, orderShip, orderDisc = reconcileShopeeOrderCosts(
				orderGross,
				o.EscrowAmount,
				o.SellerSaleFees,
				o.SellerShippingCost,
				o.SellerDiscountTotal,
				true,
			)
		}

		out.GrossRevenue += orderGross
		out.TotalSaleFees += orderFees
		out.TotalShippingCost += orderShip
		out.TotalDiscounts += orderDisc

		if o.CreateTime > 0 {
			day := time.Unix(o.CreateTime, 0).In(brt).Format("2006-01-02")
			byDay[day]++
		}

		seenInOrder := make(map[int64]bool)
		itemCount := len(o.ItemList)
		for _, it := range o.ItemList {
			qty := it.ModelQuantityPurchased
			if qty <= 0 {
				qty = 1
			}
			out.UnitsSold += qty
			if it.ItemID <= 0 {
				continue
			}
			agg, ok := perItem[it.ItemID]
			if !ok {
				agg = &shopeeItemSales{}
				perItem[it.ItemID] = agg
			}
			if !seenInOrder[it.ItemID] {
				agg.Orders++
				seenInOrder[it.ItemID] = true
			}
			price := it.ModelDiscountedPrice
			if price <= 0 {
				price = it.ModelOriginalPrice
			}
			lineGross := price * float64(qty)
			share := 0.0
			if itemsGross > 0 {
				share = lineGross / itemsGross
			} else if itemCount > 0 {
				share = 1.0 / float64(itemCount)
			}
			agg.Units += qty
			agg.Revenue += lineGross
			if o.EscrowLoaded {
				agg.SaleFees += orderFees * share
				agg.ShippingCost += orderShip * share
				agg.Discounts += orderDisc * share
			}
		}
	}

	// If details were unavailable, derive basic counts from summaries.
	if len(details) == 0 && len(summaries) > 0 {
		for _, s := range summaries {
			st := strings.ToUpper(strings.TrimSpace(s.OrderStatus))
			if st == "CANCELLED" || st == "IN_CANCEL" || st == "UNPAID" {
				out.CanceledOrders++
			} else {
				out.PaidOrders++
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

	return out, perItem, series, cancels
}

func parseShopeeListing(raw map[string]any, extraByID map[int64]ItemExtraInfo, salesByID map[int64]*shopeeItemSales, bannedSet map[int64]bool, shopID string) domain.ListingMetric {
	itemID, ok := asInt64(raw["item_id"])
	if !ok || itemID <= 0 {
		return domain.ListingMetric{}
	}
	idStr := strconv.FormatInt(itemID, 10)
	status := strings.ToLower(firstNonEmpty(asString(raw["item_status"]), "normal"))
	if status == "normal" {
		status = "active"
	}

	var catIDStr string
	if cid, ok := asInt64(raw["category_id"]); ok && cid > 0 {
		catIDStr = strconv.FormatInt(cid, 10)
	}

	price, origPrice := extractShopeePricePair(raw)
	stock := extractShopeeStock(raw)
	hasModel := boolOrDefault(raw["has_model"], false)
	modelsHydrated := boolOrDefault(raw["_models_hydrated"], false)
	stockUnknown := hasModel && !modelsHydrated && stock == 0
	picCount := 0
	if imgObj, ok := raw["image"].(map[string]any); ok {
		if arr, ok := imgObj["image_id_list"].([]any); ok {
			picCount = len(arr)
		}
	}
	gtin := strings.TrimSpace(asString(raw["gtin_code"]))
	desc := strings.TrimSpace(asString(raw["description"]))
	if desc == "" {
		if dInfo, ok := raw["description_info"].(map[string]any); ok {
			if ext, ok := dInfo["extended_description"].(map[string]any); ok {
				if fields, ok := ext["field_list"].([]any); ok {
					var parts []string
					for _, f := range fields {
						if fm, ok := f.(map[string]any); ok {
							if txt := strings.TrimSpace(asString(fm["text"])); txt != "" {
								parts = append(parts, txt)
							}
						}
					}
					desc = strings.Join(parts, " ")
				}
			}
		}
	}

	hasLogistics := false
	freeShip := false
	if logs, ok := raw["logistic_info"].([]any); ok {
		for _, l := range logs {
			if lm, ok := l.(map[string]any); ok {
				if boolOrDefault(lm["enabled"], false) {
					hasLogistics = true
					if boolOrDefault(lm["is_free"], false) {
						freeShip = true
					}
				}
			}
		}
	}

	lm := domain.ListingMetric{
		ID:                idStr,
		SellerSKU:         strings.TrimSpace(asString(raw["item_sku"])),
		Title:             firstNonEmpty(asString(raw["item_name"]), "Item #"+idStr),
		Status:            status,
		CategoryID:        catIDStr,
		Permalink:         fmt.Sprintf("https://shopee.com.br/product/%s/%s", shopID, idStr),
		ListingTypeID:     "shopee_v2",
		FreeShipping:      freeShip,
		Price:             round2(price),
		RegularPrice:      round2(origPrice),
		CurrencyID:        "BRL",
		AvailableQuantity: stock,
		PictureCount:      picCount,
		HasGTIN:           gtin != "" && gtin != "00",
		HealthGauge:       "healthy",
	}
	if origPrice > price && price > 0 {
		lm.PromoPrice = round2(price)
		lm.PromoDiscountPct = round2((origPrice - price) * 100.0 / origPrice)
	}

	if ex, ok := extraByID[itemID]; ok {
		lm.PeriodVisits = ex.Views
		lm.Likes = ex.Likes
		lm.SoldQuantity = ex.Sale
		lm.RatingStar = round2(ex.RatingStar)
		lm.CommentCount = ex.CommentCount
		lm.ReviewAverage = round2(ex.RatingStar)
		lm.ReviewCount = ex.CommentCount
	}
	if agg, ok := salesByID[itemID]; ok {
		lm.PeriodOrders = agg.Orders
		lm.PeriodUnits = agg.Units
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

	if bannedSet[itemID] || status == "banned" {
		lm.HealthGauge = "unhealthy"
	} else if lm.RatingStar > 0 && lm.RatingStar < 4.5 {
		lm.HealthGauge = "warning"
	}

	// Compute deterministic Shopee Listing Quality Score (0-100) + pending actions.
	score, level, actions := computeShopeeListingQuality(lm, len(desc), hasLogistics, stockUnknown)
	lm.QualityScore = &score
	lm.QualityLevel = level
	lm.PendingActions = actions
	lm.AttentionReasons = evaluateShopeeAttention(lm, len(desc), stockUnknown)

	return lm
}

func computeShopeeListingQuality(it domain.ListingMetric, descLen int, hasLogistics bool, stockUnknown bool) (float64, string, []string) {
	score := 0.0
	var pending []string

	// 1. Photos (25 pts)
	switch {
	case it.PictureCount >= 6:
		score += 25
	case it.PictureCount >= 4:
		score += 18
		pending = append(pending, "Adicionar 6+ fotos (ângulos, escala e embalagem)")
	case it.PictureCount >= 2:
		score += 10
		pending = append(pending, "Expandir galeria de fotos (mínimo 5 imagens)")
	default:
		pending = append(pending, "Anúncio com apenas 1 foto — adicionar galeria completa")
	}

	// 2. Description completeness (20 pts)
	switch {
	case descLen >= 200:
		score += 20
	case descLen >= 80:
		score += 12
		pending = append(pending, "Enriquecer descrição com medidas, uso e itens inclusos")
	default:
		pending = append(pending, "Descrição muito curta (< 80 caracteres)")
	}

	// 3. Title SEO & GTIN (20 pts)
	titleLen := len([]rune(it.Title))
	if titleLen >= 40 && titleLen <= 120 {
		score += 12
	} else {
		score += 5
		pending = append(pending, "Otimizar título com palavras-chave buscadas na Shopee (40-100 chars)")
	}
	if it.HasGTIN {
		score += 8
	} else {
		pending = append(pending, "Informar código GTIN/EAN")
	}

	// 4. Customer rating & social proof (20 pts)
	switch {
	case it.RatingStar >= 4.8:
		score += 20
	case it.RatingStar >= 4.5:
		score += 15
	case it.RatingStar > 0:
		score += 5
		pending = append(pending, fmt.Sprintf("Nota baixa (%.1f estrelas) — revisar reclamações nos comentários", it.RatingStar))
	default:
		score += 10 // New listing with no reviews yet
	}

	// 5. Stock & Logistics readiness (15 pts)
	if stockUnknown {
		score += 10 // Don't penalize variation items if get_model_list transiently failed
	} else if it.AvailableQuantity > 3 {
		score += 10
	} else if it.AvailableQuantity > 0 {
		score += 5
		pending = append(pending, "Repor estoque baixo (<= 3 un.)")
	} else {
		pending = append(pending, "Estoque zerado")
	}
	if hasLogistics {
		score += 5
	} else {
		pending = append(pending, "Habilitar canais logísticos da Shopee")
	}

	score = round2(score)
	level := "Básica"
	if score >= 80 {
		level = "Profissional"
	} else if score >= 60 {
		level = "Satisfatória"
	}
	return score, level, pending
}

func evaluateShopeeAttention(it domain.ListingMetric, descLen int, stockUnknown bool) []string {
	var reasons []string
	if it.HealthGauge == "unhealthy" {
		reasons = append(reasons, "Anúncio banido/suspenso (risco de penalidade)")
	}
	if it.RatingStar > 0 && it.RatingStar < 4.5 {
		reasons = append(reasons, fmt.Sprintf("Avaliação baixa (%.1f/5.0)", it.RatingStar))
	}
	if it.PeriodVisits >= 40 && it.PeriodOrders == 0 {
		reasons = append(reasons, fmt.Sprintf("%d views sem venda no período", it.PeriodVisits))
	} else if it.PeriodVisits >= 80 && it.ConversionRatePct < 1.5 {
		reasons = append(reasons, fmt.Sprintf("Conversão baixa (%.2f%% em %d views)", it.ConversionRatePct, it.PeriodVisits))
	}
	if it.QualityScore != nil && *it.QualityScore < 70 {
		reasons = append(reasons, fmt.Sprintf("Qualidade baixa (%.0f/100)", *it.QualityScore))
	}
	if it.PictureCount < 4 {
		reasons = append(reasons, fmt.Sprintf("Poucas fotos (%d)", it.PictureCount))
	}
	if descLen < 80 {
		reasons = append(reasons, "Descrição muito curta")
	}
	if it.Status == "active" && !stockUnknown && it.AvailableQuantity == 0 {
		reasons = append(reasons, "Estoque zerado em anúncio ativo")
	} else if it.Status == "active" && !stockUnknown && it.AvailableQuantity <= 3 {
		reasons = append(reasons, fmt.Sprintf("Estoque crítico (%d un.)", it.AvailableQuantity))
	}
	return reasons
}

func buildShopeeCatalogSummary(active, unlist, reviewing, banned int, items []domain.ListingMetric) domain.CatalogSummary {
	out := domain.CatalogSummary{
		TotalItems:             active + unlist + reviewing + banned,
		ActiveItems:            active,
		PausedItems:            unlist,
		UnderReviewItems:       reviewing,
		ClosedItems:            banned,
		AnalyzedItems:          len(items),
		UnhealthyExposureCount: banned,
	}

	var scoreSum float64
	for _, it := range items {
		if it.FreeShipping {
			out.FreeShippingCount++
		}
		if !it.HasGTIN {
			out.MissingGTINCount++
		}
		if it.HealthGauge == "warning" {
			out.WarningExposureCount++
		}
		if it.Status == "active" {
			if it.AvailableQuantity == 0 {
				out.OutOfStockActiveCount++
			} else if it.AvailableQuantity <= 3 {
				out.LowStockCount++
			}
		}
		if it.PictureCount < 4 {
			out.LowPictureCount++
		}
		if it.QualityScore != nil {
			out.QualityEvaluatedCount++
			scoreSum += *it.QualityScore
			switch {
			case *it.QualityScore >= 80:
				out.QualityProfessionalCount++
			case *it.QualityScore >= 60:
				out.QualitySatisfactoryCount++
			default:
				out.QualityBasicCount++
			}
		}
	}
	if out.QualityEvaluatedCount > 0 {
		out.AvgQualityScore = round2(scoreSum / float64(out.QualityEvaluatedCount))
	}
	return out
}

func selectShopeeTopPerformers(items []domain.ListingMetric, limit int) []domain.ListingMetric {
	cp := make([]domain.ListingMetric, len(items))
	copy(cp, items)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].PeriodRevenue != cp[j].PeriodRevenue {
			return cp[i].PeriodRevenue > cp[j].PeriodRevenue
		}
		if cp[i].PeriodOrders != cp[j].PeriodOrders {
			return cp[i].PeriodOrders > cp[j].PeriodOrders
		}
		if cp[i].SoldQuantity != cp[j].SoldQuantity {
			return cp[i].SoldQuantity > cp[j].SoldQuantity
		}
		return cp[i].PeriodVisits > cp[j].PeriodVisits
	})
	if len(cp) > limit {
		cp = cp[:limit]
	}
	return cp
}

func selectShopeeNeedsAttention(items []domain.ListingMetric, limit int) []domain.ListingMetric {
	type scored struct {
		item  domain.ListingMetric
		score int
	}
	var list []scored
	for _, it := range items {
		if len(it.AttentionReasons) == 0 {
			continue
		}
		s := 0
		if it.HealthGauge == "unhealthy" {
			s += 100
		} else if it.HealthGauge == "warning" {
			s += 60
		}
		if it.PeriodVisits >= 40 && it.PeriodOrders == 0 {
			s += 50 + min(it.PeriodVisits/10, 40)
		} else if it.PeriodVisits >= 80 && it.ConversionRatePct < 1.5 {
			s += 40
		}
		if it.QualityScore != nil && *it.QualityScore < 70 {
			s += int(70 - *it.QualityScore)
		}
		if it.Status == "active" && it.AvailableQuantity <= 3 {
			s += 25
		}
		if it.PictureCount < 4 {
			s += 15
		}
		list = append(list, scored{item: it, score: s})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].item.PeriodVisits > list[j].item.PeriodVisits
	})
	out := make([]domain.ListingMetric, 0, min(limit, len(list)))
	for i := 0; i < len(list) && i < limit; i++ {
		out = append(out, list[i].item)
	}
	return out
}

// BuildRecommendations analyzes Shopee store metrics against Shopee Brazil Account Health
// and Seller Indicado benchmarks, returning prioritized action items.
func BuildRecommendations(r domain.StoreMetricsReport) []domain.ImprovementRecommendation {
	var recs []domain.ImprovementRecommendation

	// 1. Penalty points (Shopee restricts promos & benefits starting at 3 points).
	if r.Seller.PenaltyPoints > 0 {
		prio := "alta"
		if r.Seller.PenaltyPoints >= 3 {
			prio = "critica"
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: prio,
			Category: "Saúde da Conta",
			Title:    "Zerar causas de pontos de penalidade na Shopee",
			Evidence: fmt.Sprintf("Loja acumula %d ponto(s) de penalidade ativos (a partir de 3 pts a Shopee restringe campanhas e benefícios).", r.Seller.PenaltyPoints),
			Impact:   "Evita restrição de exposição, perda do selo Vendedor Indicado e bloqueio de participação em ofertas relâmpago.",
			ActionSteps: []string{
				"Acessar Central do Vendedor -> Saúde da Conta -> Pontos de Penalidade e identificar a categoria infratora (envio, anúncios ou chat).",
				"Corrigir ou remover imediatamente anúncios banidos/suspensos para não acumular reincidência no trimestre.",
			},
		})
	}

	// 2. Late Shipment Rate (LSR) — Shopee BR target < 10% standard / < 5% Indicado.
	if r.Seller.DelayedHandlingRate > 0.05 {
		prio := "alta"
		if r.Seller.DelayedHandlingRate >= 0.10 {
			prio = "critica"
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: prio,
			Category: "Logística & Envio",
			Title:    "Reduzir Taxa de Envio Atrasado (LSR) abaixo de 5%",
			Evidence: fmt.Sprintf("LSR atual em %.2f%% (limite Shopee BR: < 10,0%% padrão e < 5,0%% para Vendedor Indicado).", r.Seller.DelayedHandlingRate*100),
			Impact:   "Atrasos no envio geram pontos de penalidade automáticos e derrubam o ranqueamento orgânico na Shopee.",
			ActionSteps: []string{
				"Emitir etiquetas e despachar pedidos no mesmo dia ou em até 24h úteis (respeitando o corte da Shopee Xpress / Correios).",
				"Usar pré-encomenda apenas nos SKUs realmente sob demanda (sem ultrapassar o limite de % de itens em pré-encomenda da loja).",
			},
		})
	}

	// 3. Non-Fulfillment Rate (NFR) / Cancellations — Shopee BR target < 10% standard / < 5% Indicado.
	if r.Seller.ClaimsRate > 0.05 || r.Seller.CancellationsRate > 0.05 {
		rate := math.Max(r.Seller.ClaimsRate, r.Seller.CancellationsRate)
		prio := "alta"
		if rate >= 0.10 {
			prio = "critica"
		}
		evidence := fmt.Sprintf("NFR/Cancelamentos operacionais em %.2f%% (%d atribuível(is) ao vendedor de %d pedidos no período — meta Indicado: < 5,0%%; cancelamentos por desistência/Pix expirado são desconsiderados).",
			rate*100, r.Seller.CancellationsCount, r.Sales.PeriodOrders)
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: prio,
			Category: "Cumprimento de Pedidos",
			Title:    "Reduzir Taxa de Não Cumprimento (NFR) e cancelamentos abaixo de 5%",
			Evidence: evidence,
			Impact:   "Reduz penalidades por falta de estoque/devoluções e preserva a margem líquida.",
			ActionSteps: []string{
				"Auditar motivos de cancelamento por responsabilidade da loja (falta de estoque ou atraso na postagem) e criar estoque de segurança para SKUs multicanal.",
				"Reforçar conferência de variação (cor/voltagem/tamanho) e embalagem antes da postagem.",
			},
		})
	}

	// 4. Banned / Under-review listings.
	if r.Catalog.ClosedItems > 0 || r.Catalog.UnderReviewItems > 0 {
		var bannedIDs []string
		for _, it := range r.Items {
			if it.HealthGauge == "unhealthy" {
				bannedIDs = append(bannedIDs, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority:      "critica",
			Category:      "Conformidade de Catálogo",
			Title:         "Regularizar anúncios banidos ou retidos em revisão",
			Evidence:      fmt.Sprintf("%d anúncio(s) banido(s) e %d em revisão na loja Shopee.", r.Catalog.ClosedItems, r.Catalog.UnderReviewItems),
			Impact:        "Violações de anúncio acumulam pontos de penalidade e podem levar à suspensão de publicações.",
			ActionSteps:   []string{"Verificar o motivo exato da moderação (marca, categoria, palavras proibidas ou preço) na Central do Vendedor.", "Corrigir ou excluir anúncios rejeitados para manter o histórico limpo."},
			AffectedItems: capSlice(bannedIDs, 8),
		})
	}

	// 5. Chat Response Rate & Response Time.
	if (r.Seller.ChatResponseRatePct > 0 && r.Seller.ChatResponseRatePct < 85) || r.Questions.AvgResponseMinutes > 60 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Atendimento (Chat)",
			Title:    "Elevar taxa de resposta no Chat para >= 85% e reduzir tempo de resposta",
			Evidence: fmt.Sprintf("Taxa de resposta: %.1f%% (meta Indicado: >= 85%%) | Tempo médio: %.0f min.",
				r.Seller.ChatResponseRatePct, r.Questions.AvgResponseMinutes),
			Impact: "O chat rápido na Shopee converte dúvidas em pedidos no mesmo minuto e é requisito obrigatório para Vendedor Indicado.",
			ActionSteps: []string{
				"Configurar FAQ automático e mensagens rápidas no Chat da Shopee para dúvidas de prazo, tamanho e voltagem.",
				"Garantir resposta em até 12h (ideal < 30 min) para todas as mensagens de compradores, inclusive no fim de semana.",
			},
		})
	}

	// 6. High Views x Low Conversion listings.
	var lowConv []domain.ListingMetric
	for _, it := range r.Items {
		if (it.PeriodVisits >= 40 && it.PeriodOrders == 0) || (it.PeriodVisits >= 80 && it.ConversionRatePct < 1.5) {
			lowConv = append(lowConv, it)
		}
	}
	if len(lowConv) > 0 {
		sort.Slice(lowConv, func(i, j int) bool { return lowConv[i].PeriodVisits > lowConv[j].PeriodVisits })
		var ids []string
		wastedViews := 0
		for _, it := range lowConv {
			ids = append(ids, it.ID)
			wastedViews += it.PeriodVisits
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Conversão",
			Title:    "Destravar vendas em anúncios com muitas visualizações e baixa conversão",
			Evidence: fmt.Sprintf("%d anúncio(s) acumularam %d views nos últimos 30 dias com conversão < 1,5%% (ou zero pedidos). Conversão geral: %.2f%%.",
				len(lowConv), wastedViews, r.Sales.ConversionRatePct),
			Impact: "Converter tráfego que já chega à página gera aumento imediato de faturamento sem aumentar gasto com Shopee Ads.",
			ActionSteps: []string{
				"Refazer imagem de capa com alto contraste, selos limpos de benefício e vídeo curto (15-30s) do produto em uso.",
				"Ativar Cupom de Seguidor, Leve Mais por Menos (Combo) ou Programa de Frete Grátis Extra nesses SKUs.",
				"Comparar preço final e prazo de envio com os 5 anúncios mais vendidos da mesma palavra-chave na Shopee.",
			},
			AffectedItems: capSlice(ids, 8),
		})
	}

	// 7. Low product / shop ratings (< 4.5 stars).
	var lowRatedIDs []string
	for _, it := range r.Items {
		if it.RatingStar > 0 && it.RatingStar < 4.5 {
			lowRatedIDs = append(lowRatedIDs, it.ID)
		}
	}
	if len(lowRatedIDs) > 0 || (r.Seller.ShopRating > 0 && r.Seller.ShopRating < 4.7) {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Avaliações & Qualidade",
			Title:    "Melhorar avaliação dos produtos abaixo de 4,5 estrelas",
			Evidence: fmt.Sprintf("Nota média da loja: %.2f/5,0 (meta Vendedor Indicado: >= 4,8) | %d anúncio(s) abaixo de 4,5 estrelas.",
				r.Seller.ShopRating, len(lowRatedIDs)),
			Impact:        "Na Shopee, a nota em estrelas aparece direto no card de busca e impacta fortemente o clique (CTR) e a conversão.",
			ActionSteps:   []string{"Ler as avaliações de 1 a 3 estrelas dos itens listados e corrigir na descrição/fotos qualquer expectativa desalinhada.", "Enviar cartão de agradecimento e suporte pós-venda no pacote para estimular avaliações 5 estrelas com foto."},
			AffectedItems: capSlice(lowRatedIDs, 8),
		})
	}

	// 8. Catalog Quality (Photos, Description, GTIN).
	if r.Catalog.AvgQualityScore > 0 && r.Catalog.AvgQualityScore < 80 {
		var lowQual []string
		for _, it := range r.Items {
			if it.QualityScore != nil && *it.QualityScore < 75 {
				lowQual = append(lowQual, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "media",
			Category: "Qualidade de Anúncios",
			Title:    "Elevar qualidade dos anúncios (fotos, descrição SEO e GTIN)",
			Evidence: fmt.Sprintf("Qualidade média: %.1f/100 (%d Profissional, %d Satisfatória, %d Básica) | %d com < 4 fotos | %d sem GTIN.",
				r.Catalog.AvgQualityScore, r.Catalog.QualityProfessionalCount, r.Catalog.QualitySatisfactoryCount,
				r.Catalog.QualityBasicCount, r.Catalog.LowPictureCount, r.Catalog.MissingGTINCount),
			Impact:        "Anúncios completos com 6+ fotos, vídeo e atributos preenchidos têm maior índice de busca orgânica na Shopee.",
			ActionSteps:   []string{"Completar galeria para 6-9 imagens (capa limpa + tabela de medidas + detalhes reais).", "Estruturar descrição com benefícios, ficha técnica e perguntas frequentes.", "Preencher GTIN/EAN e atributos obrigatórios da categoria."},
			AffectedItems: capSlice(lowQual, 8),
		})
	}

	// 9. Critical Low Stock / Out of stock.
	if r.Catalog.LowStockCount > 0 || r.Catalog.OutOfStockActiveCount > 0 {
		var stockIDs []string
		for _, it := range r.Items {
			if it.Status == "active" && it.AvailableQuantity <= 3 {
				stockIDs = append(stockIDs, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "media",
			Category: "Estoque",
			Title:    "Repor estoque crítico nos anúncios ativos",
			Evidence: fmt.Sprintf("%d anúncio(s) ativos com <= 3 unidades e %d zerado(s).", r.Catalog.LowStockCount, r.Catalog.OutOfStockActiveCount),
			Impact:   "Ruptura de estoque derruba relevância de anúncios com histórico de vendas e gera risco de cancelamento (NFR).",
			ActionSteps: []string{
				"Priorizar reposição dos anúncios com maior número de curtidas e vendas nos últimos 30 dias.",
				"Manter reserva de segurança sincronizada entre Shopee e demais marketplaces.",
			},
			AffectedItems: capSlice(stockIDs, 8),
		})
	}

	// Fallback growth recommendation if spotless.
	if len(recs) == 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Crescimento",
			Title:    "Loja Shopee saudável — escalar com Campanhas, Combos e Shopee Ads",
			Evidence: fmt.Sprintf("Saúde %s, nota %.2f/5,0, qualidade média %.1f/100 e 0 pontos de penalidade.",
				r.Seller.ReputationLabel, r.Seller.ShopRating, r.Catalog.AvgQualityScore),
			Impact: "Com operação redonda, campanhas de tráfego pago e combos aumentam ticket médio com ROI previsível.",
			ActionSteps: []string{
				"Ativar 'Leve Mais por Menos' e 'Oferta Relâmpago da Loja' nos top 5 produtos com maior conversão.",
				"Escalar Shopee Ads (Busca por palavra-chave exata) nos itens com nota >= 4,8 e estoque alto.",
			},
		})
	}

	prioRank := map[string]int{"critica": 0, "alta": 1, "media": 2, "oportunidade": 3}
	sort.SliceStable(recs, func(i, j int) bool {
		return prioRank[recs[i].Priority] < prioRank[recs[j].Priority]
	})
	return recs
}

func extractShopeePricePair(raw map[string]any) (currentPrice float64, originalPrice float64) {
	if arr, ok := raw["price_info"].([]any); ok && len(arr) > 0 {
		if m, ok := arr[0].(map[string]any); ok {
			cur := floatVal(m["current_price"])
			if cur <= 0 {
				cur = floatVal(m["inflated_price_of_current_price"])
			}
			orig := floatVal(m["original_price"])
			if orig <= 0 {
				orig = floatVal(m["inflated_price_of_original_price"])
			}
			if cur <= 0 {
				cur = orig
			}
			if orig <= 0 {
				orig = cur
			}
			if cur > 0 {
				return cur, orig
			}
		}
	}
	p := floatVal(raw["price"])
	return p, p
}

func extractShopeePrice(raw map[string]any) float64 {
	cur, _ := extractShopeePricePair(raw)
	return cur
}

func extractShopeeStock(raw map[string]any) int {
	if s2, ok := raw["stock_info_v2"].(map[string]any); ok {
		summaryTotal := 0
		if sum, ok := s2["summary_info"].(map[string]any); ok {
			if v, ok := asInt(sum["total_available_stock"]); ok && v > 0 {
				summaryTotal = v
			}
		}
		warehouseTotal := 0
		if ss, ok := s2["seller_stock"].([]any); ok {
			for _, entry := range ss {
				if m, ok := entry.(map[string]any); ok {
					warehouseTotal += intVal(m["stock"])
				}
			}
		}
		if sh, ok := s2["shopee_stock"].([]any); ok {
			for _, entry := range sh {
				if m, ok := entry.(map[string]any); ok {
					warehouseTotal += intVal(m["stock"])
				}
			}
		}
		if warehouseTotal > summaryTotal {
			return warehouseTotal
		}
		if summaryTotal > 0 {
			return summaryTotal
		}
		return warehouseTotal
	}
	if s1, ok := raw["stock_info"].([]any); ok && len(s1) > 0 {
		total := 0
		for _, entry := range s1 {
			if m, ok := entry.(map[string]any); ok {
				if v := intVal(m["current_stock"]); v > 0 {
					total += v
				} else if v := intVal(m["normal_stock"]); v > 0 {
					total += v
				}
			}
		}
		return total
	}
	return 0
}

func mergeUniqueInt64(limit int, groups ...[]int64) []int64 {
	seen := make(map[int64]bool)
	out := make([]int64, 0, limit)
	for _, g := range groups {
		for _, id := range g {
			if id <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, id)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func capSlice(in []string, maxLen int) []string {
	if len(in) <= maxLen {
		return in
	}
	return in[:maxLen]
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
