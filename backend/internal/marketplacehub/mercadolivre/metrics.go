package mercadolivre

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// CollectStoreMetrics orchestrates Mercado Livre seller reputation, traffic, orders, Q&A,
// catalog health, per-item performance/visits, and generates prioritized recommendations.
func (p *Provider) CollectStoreMetrics(ctx context.Context, opts domain.StoreMetricsOptions) (domain.StoreMetricsReport, error) {
	accountKey := strings.TrimSpace(opts.AccountKey)
	if accountKey == "" {
		accountKey = "default"
	}
	now := time.Now().UTC()
	rng, rngErr := domain.ResolveMetricsDateRange(now, opts.Days, opts.DateFrom, opts.DateTo, 150)
	if rngErr != nil {
		return domain.StoreMetricsReport{
			Marketplace: domain.MarketplaceMercadoLivre,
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
		Marketplace: domain.MarketplaceMercadoLivre,
		AccountKey:  accountKey,
		GeneratedAt: now,
		PeriodDays:  days,
		DateFrom:    rng.DateFrom,
		DateTo:      rng.DateTo,
	}

	// 1. Resolve seller profile + full seller_reputation via /users/{id} or /users/me.
	st, err := p.AuthStatus(ctx, accountKey)
	if err != nil {
		return report, err
	}
	if !st.Authenticated {
		return report, domain.NewUnauthorized(
			"NOT_AUTHENTICATED",
			"Conta do Mercado Livre não autenticada. Acesse GET /api/v1/auth/mercadolivre/login para conectar primeiro.",
		)
	}

	profile, err := p.GetUserProfile(ctx, accountKey, st.SellerID)
	if err != nil {
		return report, err
	}
	report.Seller = parseSellerProfile(profile, st.SellerID)
	userID := report.Seller.UserID
	if userID == "" {
		return report, domain.NewBadRequest("MISSING_SELLER_ID", "Não foi possível identificar o user_id da conta no Mercado Livre.", nil)
	}

	// 2. Gather store-level summaries concurrently.
	var (
		mu              sync.Mutex
		wg              sync.WaitGroup
		activeRes       SellerItemsSearchResult
		pausedRes       SellerItemsSearchResult
		reviewRes       SellerItemsSearchResult
		closedRes       SellerItemsSearchResult
		missingGTINRes  SellerItemsSearchResult
		unhealthyRes    SellerItemsSearchResult
		warningRes      SellerItemsSearchResult
		visitsRes       UserVisitsWindowResult
		orders          []OrderRecord
		ordersTotal     int
		ordersAvailable bool
		ordersSource    string
		unansweredQs    []QuestionRecord
		unansweredTot   int
		answeredQs      []QuestionRecord
		billingSummary  *domain.BillingSummaryMetrics
		adsMetrics      *domain.AdvertisingMetrics
		itemAdsMap      map[string]ItemAdsSnapshot
		promotions      *domain.PromotionsMetrics
		postSale        *domain.PostSaleMetrics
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
		q := url.Values{"status": {"active"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, maxItems)
		if e != nil {
			addWarn("Falha ao listar anúncios ativos: " + e.Error())
			return
		}
		activeRes = res
	})
	runAsync(func() {
		q := url.Values{"status": {"paused"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, 0)
		if e != nil {
			addWarn("Falha ao contar anúncios pausados: " + e.Error())
			return
		}
		pausedRes = res
	})
	runAsync(func() {
		q := url.Values{"status": {"under_review"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, 0)
		if e != nil {
			addWarn("Falha ao contar anúncios em revisão: " + e.Error())
			return
		}
		reviewRes = res
	})
	runAsync(func() {
		q := url.Values{"status": {"closed"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, 0)
		if e != nil {
			addWarn("Falha ao contar anúncios encerrados: " + e.Error())
			return
		}
		closedRes = res
	})
	runAsync(func() {
		q := url.Values{"status": {"active"}, "missing_product_identifiers": {"true"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, 50)
		if e != nil {
			addWarn("Falha ao consultar anúncios sem código universal (GTIN): " + e.Error())
			return
		}
		missingGTINRes = res
	})
	runAsync(func() {
		q := url.Values{"reputation_health_gauge": {"unhealthy"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, 50)
		if e != nil {
			addWarn("Falha ao consultar anúncios com perda de exposição (unhealthy): " + e.Error())
			return
		}
		unhealthyRes = res
	})
	runAsync(func() {
		q := url.Values{"reputation_health_gauge": {"warning"}}
		res, e := p.SearchSellerItems(ctx, accountKey, userID, q, 50)
		if e != nil {
			addWarn("Falha ao consultar anúncios em alerta de exposição (warning): " + e.Error())
			return
		}
		warningRes = res
	})
	runAsync(func() {
		res, e := p.GetUserVisitsRange(ctx, accountKey, userID, rng)
		if e != nil {
			addWarn("Falha ao consultar visitas da loja: " + e.Error())
			return
		}
		visitsRes = res
	})
	// Orders + official Billing DRE run in ONE single sequential goroutine so Mercado Livre's
	// /billing endpoints are NEVER hit in parallel (avoids preventive HTTP 429 rate-limit drops
	// and lets DRE reuse both /monthly/periods and /group/ML/details rows).
	runAsync(func() {
		const liveOrdersCap = 1000
		list, total, e := p.SearchSellerOrders(ctx, accountKey, userID, from, to, liveOrdersCap)
		needBillingOrders := false
		if e != nil {
			isForbidden := strings.Contains(e.Error(), "403") || strings.Contains(e.Error(), "PolicyAgent")
			if isForbidden {
				needBillingOrders = true
			} else {
				addWarn("Falha ao consultar pedidos do período: " + e.Error())
			}
		} else {
			orders = list
			ordersTotal = total
			ordersAvailable = true
			ordersSource = "live_api"
			if total > len(list) {
				addWarn(fmt.Sprintf("Atenção: o período possui %d pedidos no Mercado Livre, mas apenas os %d mais recentes foram detalhados.", total, len(list)))
			}
		}

		// Fetch monthly billing periods ONCE and share across orders fallback + DRE summary.
		periods, periodsErr := p.fetchBillingMonthlyPeriods(ctx, accountKey)
		var rowsByPeriod map[string][]billingDetailRow

		if needBillingOrders {
			bRes, bErr := p.searchOrdersFromBillingPeriodsWithMeta(ctx, accountKey, report.Seller.SiteID, from, to, periods)
			if bErr == nil {
				orders = bRes.Orders
				ordersTotal = len(bRes.Orders)
				ordersAvailable = true
				ordersSource = "ml_billing_api"
				rowsByPeriod = bRes.RowsByPeriod
				log.Printf("ml_metrics_billing_fallback: seller=%s days=%d orders=%d failed_periods=%v", userID, days, len(bRes.Orders), bRes.FailedPeriods)
				addWarn("Pedidos, tarifas e fretes coletados via API de Faturamento do Mercado Livre (/billing), pois /orders/search retornou HTTP 403 (habilite 'Vendas e envios' no DevCenter para dados em tempo real).")
				if len(bRes.FailedPeriods) > 0 {
					addWarn("Atenção: falha ao carregar detalhes de faturamento do(s) ciclo(s) " + strings.Join(bRes.FailedPeriods, ", ") + " — os totais de pedidos e receita podem estar incompletos.")
				}
				if len(bRes.TruncatedPeriods) > 0 {
					addWarn("Atenção: o(s) ciclo(s) de faturamento " + strings.Join(bRes.TruncatedPeriods, ", ") + " excederam o limite de paginação de detalhes.")
				}
			} else {
				log.Printf("ml_metrics_billing_fallback_err: seller=%s err=%v", userID, bErr)
				warnMsg := "Falha ao consultar pedidos do período: " + e.Error()
				if diag := p.DiagnoseAppPermissions(ctx, accountKey, userID); diag != "" {
					warnMsg += " — Diagnóstico do aplicativo: " + diag
					log.Printf("ml_metrics_app_diag: seller=%s %s", userID, diag)
				}
				addWarn(warnMsg)
			}
		}

		// Strictly AFTER billing order details finish, build the official DRE summary sequentially.
		if periodsErr != nil && len(periods) == 0 {
			addWarn("Falha ao consultar resumo oficial de faturamento (DRE /billing): " + periodsErr.Error())
			return
		}
		bs, partialDRE, bsErr := p.buildBillingSummaryFromPeriods(ctx, accountKey, report.Seller.SiteID, from, to, periods, rowsByPeriod)
		if bsErr != nil {
			addWarn("Falha ao consultar resumo oficial de faturamento (DRE /billing): " + bsErr.Error())
			return
		}
		if len(partialDRE) > 0 {
			addWarn("Detalhamento de encargos da DRE indisponível para o(s) ciclo(s) " + strings.Join(partialDRE, ", ") + " (exibindo totais consolidados da fatura).")
		}
		billingSummary = bs
	})
	runAsync(func() {
		list, total, e := p.SearchSellerQuestions(ctx, accountKey, userID, "UNANSWERED", 50)
		if e != nil {
			addWarn("Falha ao consultar perguntas pendentes: " + e.Error())
			return
		}
		unansweredQs = list
		unansweredTot = total
	})
	runAsync(func() {
		list, _, e := p.SearchSellerQuestions(ctx, accountKey, userID, "ANSWERED", 50)
		if e != nil {
			addWarn("Falha ao consultar histórico recente de perguntas respondidas: " + e.Error())
			return
		}
		answeredQs = list
	})
	runAsync(func() {
		am, im, e := p.GetProductAdsMetrics(ctx, accountKey, report.Seller.SiteID, from, to)
		if e != nil {
			addWarn("Falha ao consultar Product Ads (/advertising): " + e.Error())
			return
		}
		adsMetrics = am
		itemAdsMap = im
	})
	runAsync(func() {
		pr, e := p.GetSellerPromotions(ctx, accountKey, userID)
		if e != nil {
			addWarn("Falha ao consultar promoções da conta (/seller-promotions): " + e.Error())
			return
		}
		promotions = pr
	})
	runAsync(func() {
		ps, warns := p.getPostSaleSummaryInWindow(ctx, accountKey, userID, from, to)
		for _, w := range warns {
			addWarn(w)
		}
		postSale = ps
	})

	wg.Wait()

	// 2b. Enrich live /orders/search orders with real seller shipping costs (/shipments/{id}/costs)
	// and seller-funded discounts (/orders/{id}/discounts). Billing fallback already carries exact fees & shipping.
	if len(orders) > 0 && ordersSource != "ml_billing_api" {
		p.EnrichOrdersFinancials(ctx, accountKey, userID, orders)
	}

	// 3. Populate traffic, sales, and questions aggregates.
	report.Traffic = buildTrafficMetrics(visitsRes, days)
	salesMetrics, itemSalesMap := buildSalesMetrics(orders, ordersTotal, report.Traffic.TotalVisits, ordersAvailable)
	if ordersSource != "" {
		salesMetrics.DataSource = ordersSource
	}
	report.Sales = salesMetrics

	// 4. Prioritize which item IDs to fetch in detail (unhealthy + warning + sold in period + active up to maxItems).
	unhealthySet := toSet(unhealthyRes.Results)
	warningSet := toSet(warningRes.Results)
	missingGTINSet := toSet(missingGTINRes.Results)

	soldItemIDs := make([]string, 0, len(itemSalesMap))
	for id := range itemSalesMap {
		soldItemIDs = append(soldItemIDs, id)
	}
	sort.Slice(soldItemIDs, func(i, j int) bool {
		return itemSalesMap[soldItemIDs[i]].Revenue > itemSalesMap[soldItemIDs[j]].Revenue
	})

	targetIDs := mergeUniqueIDs(maxItems, unhealthyRes.Results, warningRes.Results, soldItemIDs, activeRes.Results)

	rawItems, bulkErr := p.GetItemsBulk(ctx, accountKey, targetIDs)
	if bulkErr != nil {
		addWarn("Falha parcial ao buscar detalhes em lote (/items/bulk): " + bulkErr.Error())
	}

	itemMetrics := make([]domain.ListingMetric, 0, len(rawItems))
	titleByID := make(map[string]string, len(rawItems))
	for _, raw := range rawItems {
		lm := parseListingMetric(raw, unhealthySet, warningSet, missingGTINSet, itemSalesMap)
		if lm.ID == "" {
			continue
		}
		if snap, ok := itemAdsMap[lm.ID]; ok {
			lm.AdSpend = snap.Spend
			lm.AdRevenue = snap.Revenue
			lm.AdClicks = snap.Clicks
			lm.AdImpressions = snap.Impressions
			lm.AdACOS = snap.ACOS
			lm.AdStatus = snap.Status
		}
		titleByID[lm.ID] = lm.Title
		itemMetrics = append(itemMetrics, lm)
	}

	report.Questions = buildQuestionsMetrics(unansweredQs, unansweredTot, answeredQs, titleByID, now)

	// 5. Enrich analyzed items concurrently (bounded to 8 workers) with visits, /performance,
	// /purchase_experience, /sale_price, /listing_prices (cached), and /reviews/item.
	recentReviews := enrichListings(ctx, p, accountKey, report.Seller.SiteID, itemMetrics, from, to, addWarn)

	// Recompute per-item conversion rate, estimated net, promo counters, review aggregates, and attention flags.
	discountedItemsCount := 0
	reviewedItemsCount := 0
	totalReviewsCount := 0
	weightedRatingSum := 0.0
	for i := range itemMetrics {
		it := &itemMetrics[i]
		if it.PeriodVisits > 0 && it.PeriodOrders > 0 {
			it.ConversionRatePct = round2(float64(it.PeriodOrders) * 100.0 / float64(it.PeriodVisits))
		}
		if it.PromoDiscountPct > 0 {
			discountedItemsCount++
		}
		if it.ReviewCount > 0 && it.ReviewAverage > 0 {
			reviewedItemsCount++
			totalReviewsCount += it.ReviewCount
			weightedRatingSum += it.ReviewAverage * float64(it.ReviewCount)
		}
		it.AttentionReasons = evaluateAttentionReasons(*it, ordersAvailable)
	}

	// Wire all 6 intelligence blocks onto the report.
	report.BillingSummary = billingSummary
	report.Advertising = adsMetrics
	if promotions == nil && discountedItemsCount > 0 {
		promotions = &domain.PromotionsMetrics{}
	}
	if promotions != nil {
		promotions.DiscountedItemsCount = discountedItemsCount
		report.Promotions = promotions
	}
	if postSale == nil && (reviewedItemsCount > 0 || len(recentReviews) > 0) {
		postSale = &domain.PostSaleMetrics{}
	}
	if postSale != nil {
		postSale.ReviewedItemsCount = reviewedItemsCount
		postSale.TotalReviewsCount = totalReviewsCount
		if totalReviewsCount > 0 {
			postSale.AvgStoreRating = round2(weightedRatingSum / float64(totalReviewsCount))
		}
		sort.Slice(recentReviews, func(i, j int) bool {
			return recentReviews[i].DateCreated > recentReviews[j].DateCreated
		})
		if len(recentReviews) > 40 {
			recentReviews = recentReviews[:40]
		}
		postSale.RecentReviews = recentReviews
		report.PostSale = postSale
	}

	// Reflect Product Ads spend on Sales summary & TACOS.
	if adsMetrics != nil && adsMetrics.TotalSpend > 0 {
		report.Sales.TotalAdsCost = round2(adsMetrics.TotalSpend)
		report.Sales.NetProfit = round2(report.Sales.NetRevenue - report.Sales.TotalAdsCost)
		if report.Sales.GrossRevenue > 0 {
			report.Sales.TACOS = round2(report.Sales.TotalAdsCost * 100.0 / report.Sales.GrossRevenue)
			report.Sales.NetMarginPct = round2(report.Sales.NetProfit * 100.0 / report.Sales.GrossRevenue)
		}
	}

	// 6. Build Catalog Summary.
	report.Catalog = buildCatalogSummary(activeRes.Total, pausedRes.Total, reviewRes.Total, closedRes.Total, missingGTINRes.Total, unhealthyRes.Total, warningRes.Total, itemMetrics)
	report.Items = itemMetrics
	report.TopPerformers = selectTopPerformers(itemMetrics, 10)
	report.NeedsAttention = selectNeedsAttention(itemMetrics, 15)

	// 7. Run Improvement Recommendations Engine.
	report.Recommendations = BuildRecommendations(report)
	sort.Strings(report.Warnings)

	log.Printf("ml_metrics: seller=%s days=%d active=%d analyzed=%d orders_ok=%t orders=%d paid=%d units=%d gross=%.2f fees=%.2f ship=%.2f net_rev=%.2f visits=%d warnings=%d",
		userID, days, activeRes.Total, len(itemMetrics), ordersAvailable, len(orders), report.Sales.PaidOrders, report.Sales.UnitsSold,
		report.Sales.GrossRevenue, report.Sales.TotalSaleFees, report.Sales.TotalShippingCost, report.Sales.NetRevenue,
		report.Traffic.TotalVisits, len(report.Warnings))

	return report, nil
}

func enrichListings(ctx context.Context, p *Provider, accountKey, siteID string, items []domain.ListingMetric, from, to time.Time, addWarn func(string)) []domain.ProductReviewHighlight {
	if len(items) == 0 {
		return nil
	}
	const maxWorkers = 8
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	var warnOncePerf, warnOnceVisits, warnOnceExp sync.Once

	// Deduplicated fee estimate cache: many listings share identical (category, listing_type, logistic_type, price).
	var feeMu sync.Mutex
	feeCache := make(map[string]*ListingFeeEstimate)
	getCachedFee := func(categoryID, listingTypeID, logisticType string, price float64) *ListingFeeEstimate {
		if price <= 0 {
			return nil
		}
		key := fmt.Sprintf("%s|%s|%s|%.2f", categoryID, listingTypeID, logisticType, price)
		feeMu.Lock()
		cached, exists := feeCache[key]
		feeMu.Unlock()
		if exists {
			return cached
		}
		est, err := p.GetListingFeeEstimate(ctx, accountKey, siteID, categoryID, listingTypeID, logisticType, price)
		if err != nil {
			est = nil
		}
		feeMu.Lock()
		feeCache[key] = est
		feeMu.Unlock()
		return est
	}

	var reviewsMu sync.Mutex
	var collectedReviews []domain.ProductReviewHighlight
	reviewsChecked := 0
	reviewsWithData := 0
	reviewsTotalCount := 0
	reviewsErrCount := 0
	firstReviewErr := ""

	// Only query /reviews/item on listings that have historical or period sales (buyers can only
	// review purchased items). This cuts ~80% of pointless requests and avoids ML 429 rate limits.
	soldReviewTargets := 0
	for i := range items {
		if items[i].SoldQuantity > 0 || items[i].PeriodUnits > 0 || items[i].PeriodOrders > 0 {
			soldReviewTargets++
		}
	}

	for i := range items {
		if ctx.Err() != nil {
			break
		}
		idx := i
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			it := &items[idx]

			// Item visits in the analyzed period.
			if v, err := p.GetItemVisitsRange(ctx, accountKey, it.ID, from, to); err == nil {
				it.PeriodVisits = v
			} else {
				warnOnceVisits.Do(func() {
					addWarn("Alguns anúncios não retornaram visitas no período (/items/visits): " + err.Error())
				})
			}

			// Official quality score & pending actions (/item/{id}/performance with /user-product/{id}/performance fallback).
			// Closed/paused listings sold in the window may not have an active performance score in ML.
			if it.Status == "" || strings.EqualFold(it.Status, "active") {
				if perf, err := p.GetItemPerformanceWithUserProduct(ctx, accountKey, it.ID, it.UserProductID); err == nil && perf != nil {
					score := round2(perf.Score)
					it.QualityScore = &score
					it.QualityLevel = firstNonEmpty(perf.LevelWording, perf.Level)
					it.PendingActions = extractPendingPerformanceActions(perf)
				} else if err != nil {
					warnOncePerf.Do(func() {
						addWarn("Alguns anúncios não retornaram score de qualidade (/item/{id}/performance): " + err.Error())
					})
				}
			}

			// Active promotional price (/items/{id}/sale_price?context=channel_marketplace).
			effectivePrice := it.Price
			if sp, err := p.GetItemSalePrice(ctx, accountKey, it.ID); err == nil && sp != nil && sp.Amount > 0 {
				effectivePrice = sp.Amount
				if sp.RegularAmount > sp.Amount {
					it.RegularPrice = sp.RegularAmount
					it.PromoPrice = sp.Amount
					it.PromoDiscountPct = round2((sp.RegularAmount - sp.Amount) * 100.0 / sp.RegularAmount)
					it.ActivePromotionType = sp.PromotionType
				}
			}

			// Official unit sale fee estimate (/sites/MLB/listing_prices, cached by category+type+price).
			if est := getCachedFee(it.CategoryID, it.ListingTypeID, it.LogisticType, effectivePrice); est != nil && est.SaleFeeAmount > 0 {
				it.EstimatedUnitFee = est.SaleFeeAmount
				if effectivePrice > 0 {
					it.EstimatedFeePct = round2(est.SaleFeeAmount * 100.0 / effectivePrice)
					it.EstimatedUnitNet = round2(effectivePrice - est.SaleFeeAmount)
				}
			}

			// Product buyer reviews (/reviews/item/{id} with limit & catalog fallbacks).
			shouldCheckReviews := it.SoldQuantity > 0 || it.PeriodUnits > 0 || it.PeriodOrders > 0 || (soldReviewTargets == 0 && idx < 10)
			if shouldCheckReviews {
				rev, revErr := p.GetItemReviewsSummaryWithCatalog(ctx, accountKey, it.ID, it.Title, it.CatalogProductID)
				reviewsMu.Lock()
				reviewsChecked++
				if revErr != nil {
					reviewsErrCount++
					if firstReviewErr == "" {
						firstReviewErr = revErr.Error()
					}
				} else if rev != nil && (rev.TotalReviews > 0 || len(rev.RecentReviews) > 0) {
					reviewsWithData++
					reviewsTotalCount += rev.TotalReviews
					it.ReviewAverage = rev.RatingAverage
					it.ReviewCount = rev.TotalReviews
					if len(rev.RecentReviews) > 0 {
						collectedReviews = append(collectedReviews, rev.RecentReviews...)
					}
				}
				reviewsMu.Unlock()
			}

			// Purchase Experience details for items losing exposure or in warning state.
			if it.HealthGauge == "unhealthy" || it.HealthGauge == "warning" {
				if exp, err := p.GetPurchaseExperience(ctx, accountKey, it.ID, it.UserProductID); err == nil && exp != nil {
					it.PurchaseExpColor = exp.Reputation.Color
					v := exp.Reputation.Value
					it.PurchaseExpScore = &v
					if len(exp.MetricsDetails.Problems) > 0 {
						pr := exp.MetricsDetails.Problems[0]
						it.PurchaseExpProblem = firstNonEmpty(pr.LevelThree.Title.Text, pr.LevelTwo.Title.Text, pr.Key)
						it.PurchaseExpRemedy = strings.TrimSpace(pr.LevelThree.Remedy.Text)
					}
				} else if err != nil {
					warnOnceExp.Do(func() {
						addWarn("Falha parcial ao consultar experiência de compra (/purchase_experience/integrators): " + err.Error())
					})
				}
			}
		}()
	}
	wg.Wait()
	if !isLocalTestBaseURL(p.cfg.APIBaseURL) && reviewsChecked > 0 {
		log.Printf("ml_reviews_summary: checked=%d with_reviews=%d total_reviews=%d comments=%d errors=%d first_err=%s",
			reviewsChecked, reviewsWithData, reviewsTotalCount, len(collectedReviews), reviewsErrCount, firstReviewErr)
	}
	if reviewsErrCount > 0 && reviewsWithData == 0 && firstReviewErr != "" {
		addWarn("Falha ao consultar avaliações/comentários no Mercado Livre (/reviews/item): " + firstReviewErr)
	}
	return collectedReviews
}

func parseSellerProfile(raw map[string]any, fallbackID string) domain.SellerProfileMetrics {
	out := domain.SellerProfileMetrics{
		UserID:    firstNonEmpty(idString(raw["id"]), fallbackID),
		Nickname:  asString(raw["nickname"]),
		SiteID:    firstNonEmpty(asString(raw["site_id"]), "MLB"),
		Permalink: asString(raw["permalink"]),
	}

	if tags, ok := raw["tags"].([]any); ok {
		for _, t := range tags {
			if strings.EqualFold(asString(t), "user_product_seller") {
				out.UserProductSeller = true
				break
			}
		}
	}

	rep, _ := raw["seller_reputation"].(map[string]any)
	if rep == nil {
		out.ReputationLabel = "Sem reputação calculada"
		return out
	}

	out.ReputationLevelID = asString(rep["level_id"])
	out.ReputationLabel = formatReputationLabel(out.ReputationLevelID)
	out.PowerSellerStatus = asString(rep["power_seller_status"])
	out.RealLevelID = asString(rep["real_level"])
	out.ProtectionEndDate = asString(rep["protection_end_date"])
	out.Protected = out.RealLevelID != "" || out.ProtectionEndDate != ""

	if tx, ok := rep["transactions"].(map[string]any); ok {
		out.HistoricCompleted = intVal(tx["completed"])
		out.HistoricCanceled = intVal(tx["canceled"])
		out.HistoricTotal = intVal(tx["total"])
		if ratings, ok := tx["ratings"].(map[string]any); ok {
			out.RatingPositive = floatVal(ratings["positive"])
			out.RatingNeutral = floatVal(ratings["neutral"])
			out.RatingNegative = floatVal(ratings["negative"])
		}
	}

	if metrics, ok := rep["metrics"].(map[string]any); ok {
		if sales, ok := metrics["sales"].(map[string]any); ok {
			out.SalesPeriod = asString(sales["period"])
			out.SalesCompleted = intVal(sales["completed"])
		}
		if claims, ok := metrics["claims"].(map[string]any); ok {
			out.ClaimsRate = floatVal(claims["rate"])
			out.ClaimsCount = intVal(claims["value"])
			if ex, ok := claims["excluded"].(map[string]any); ok {
				out.ClaimsRealRate = floatVal(ex["real_rate"])
				out.ClaimsRealCount = intVal(ex["real_value"])
				if out.ClaimsRealCount > 0 || out.ClaimsRealRate > 0 {
					out.Protected = true
				}
			}
		}
		if delayed, ok := metrics["delayed_handling_time"].(map[string]any); ok {
			out.DelayedHandlingRate = floatVal(delayed["rate"])
			out.DelayedHandlingCount = intVal(delayed["value"])
			if ex, ok := delayed["excluded"].(map[string]any); ok {
				out.DelayedRealRate = floatVal(ex["real_rate"])
				out.DelayedRealCount = intVal(ex["real_value"])
				if out.DelayedRealCount > 0 || out.DelayedRealRate > 0 {
					out.Protected = true
				}
			}
		}
		if canc, ok := metrics["cancellations"].(map[string]any); ok {
			out.CancellationsRate = floatVal(canc["rate"])
			out.CancellationsCount = intVal(canc["value"])
			if ex, ok := canc["excluded"].(map[string]any); ok {
				out.CancellationsRealRate = floatVal(ex["real_rate"])
				out.CancellationsRealCount = intVal(ex["real_value"])
				if out.CancellationsRealCount > 0 || out.CancellationsRealRate > 0 {
					out.Protected = true
				}
			}
		}
	}
	return out
}

func formatReputationLabel(levelID string) string {
	switch levelID {
	case "5_green":
		return "Verde Escuro (5/5)"
	case "4_light_green":
		return "Verde Claro (4/5)"
	case "3_yellow":
		return "Amarelo (3/5)"
	case "2_orange":
		return "Laranja (2/5)"
	case "1_red":
		return "Vermelho (1/5)"
	default:
		if levelID == "" {
			return "Sem cor (poucas vendas)"
		}
		return levelID
	}
}

func buildTrafficMetrics(res UserVisitsWindowResult, days int) domain.TrafficMetrics {
	out := domain.TrafficMetrics{
		TotalVisits: res.TotalVisits,
	}
	series := make([]domain.DailyVisitsPoint, 0, len(res.Results))
	sumSeries := 0
	for _, pt := range res.Results {
		d := pt.Date
		if len(d) >= 10 {
			d = d[:10]
		}
		series = append(series, domain.DailyVisitsPoint{Date: d, Visits: pt.Total})
		sumSeries += pt.Total
	}
	sort.Slice(series, func(i, j int) bool { return series[i].Date < series[j].Date })
	if out.TotalVisits == 0 && sumSeries > 0 {
		out.TotalVisits = sumSeries
	}
	out.DailySeries = series
	divisor := days
	if len(series) > 0 {
		divisor = len(series)
	}
	if divisor > 0 {
		out.AvgDailyVisits = round2(float64(out.TotalVisits) / float64(divisor))
	}
	return out
}

type itemSalesAgg struct {
	Orders       int
	Units        int
	Revenue      float64
	SaleFees     float64
	ShippingCost float64
	Discounts    float64
}

func buildSalesMetrics(orders []OrderRecord, totalOrders int, totalVisits int, ordersAvailable bool) (domain.SalesMetrics, map[string]*itemSalesAgg) {
	out := domain.SalesMetrics{
		PeriodOrders: max(totalOrders, len(orders)),
		CurrencyID:   "BRL",
	}
	if ordersAvailable {
		out.DataSource = "live_api"
	}
	perItem := make(map[string]*itemSalesAgg)

	for _, o := range orders {
		if o.CurrencyID != "" {
			out.CurrencyID = o.CurrencyID
		}
		status := strings.ToLower(strings.TrimSpace(o.Status))
		if status == "cancelled" || status == "invalid" {
			out.CanceledOrders++
			continue
		}
		out.PaidOrders++

		itemsGross := 0.0
		itemSaleFeesSum := 0.0
		itemLineGross := make([]float64, len(o.OrderItems))
		itemLineQty := make([]int, len(o.OrderItems))
		for idx, oi := range o.OrderItems {
			qty := oi.Quantity
			if qty <= 0 {
				qty = 1
			}
			up := oi.UnitPrice
			if up <= 0 {
				up = oi.FullUnitPrice
			}
			g := up * float64(qty)
			itemLineQty[idx] = qty
			itemLineGross[idx] = g
			itemsGross += g
			itemSaleFeesSum += oi.SaleFee * float64(qty)
		}

		orderRev := itemsGross
		if orderRev <= 0 {
			orderRev = o.PaidAmount
		}
		if orderRev <= 0 {
			orderRev = o.TotalAmount
		}
		out.GrossRevenue += orderRev

		paymentFeeTotal := 0.0
		for _, pay := range o.Payments {
			if pay.MarketplaceFee > 0 {
				paymentFeeTotal += pay.MarketplaceFee
			}
		}
		usePaymentFeeFallback := itemSaleFeesSum <= 0 && paymentFeeTotal > 0
		if usePaymentFeeFallback {
			out.TotalSaleFees += paymentFeeTotal
		} else {
			out.TotalSaleFees += itemSaleFeesSum
		}
		out.TotalShippingCost += o.SellerShippingCost
		out.TotalDiscounts += o.SellerDiscountTotal

		// Track per-item explicit seller discounts so multi-line orders with the same item_id aren't double-counted.
		remainingItemDisc := make(map[string]float64, len(o.SellerDiscountByItem))
		for k, v := range o.SellerDiscountByItem {
			remainingItemDisc[k] = v
		}

		seenItemsInOrder := make(map[string]bool)
		itemCount := len(o.OrderItems)
		for idx, oi := range o.OrderItems {
			qty := itemLineQty[idx]
			gross := itemLineGross[idx]
			out.UnitsSold += qty

			itemID := oi.Item.ID
			if itemID == "" {
				continue
			}

			share := 0.0
			if itemsGross > 0 {
				share = gross / itemsGross
			} else if itemCount > 0 {
				share = 1.0 / float64(itemCount)
			}

			fee := oi.SaleFee * float64(qty)
			if usePaymentFeeFallback {
				fee = paymentFeeTotal * share
			}
			ship := o.SellerShippingCost * share

			disc := 0.0
			if len(remainingItemDisc) > 0 {
				if v, ok := remainingItemDisc[itemID]; ok && v > 0 {
					disc = v
					delete(remainingItemDisc, itemID)
				}
			} else if o.SellerDiscountTotal > 0 {
				disc = o.SellerDiscountTotal * share
			}

			agg, ok := perItem[itemID]
			if !ok {
				agg = &itemSalesAgg{}
				perItem[itemID] = agg
			}
			if !seenItemsInOrder[itemID] {
				agg.Orders++
				seenItemsInOrder[itemID] = true
			}
			agg.Units += qty
			agg.Revenue += gross
			agg.SaleFees += fee
			agg.ShippingCost += ship
			agg.Discounts += disc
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
	if totalVisits > 0 {
		if out.PaidOrders > 0 {
			out.ConversionRatePct = round2(float64(out.PaidOrders) * 100.0 / float64(totalVisits))
		}
		if out.GrossRevenue > 0 {
			out.RevenuePerVisit = round2(out.GrossRevenue / float64(totalVisits))
		}
	}
	return out, perItem
}

func buildQuestionsMetrics(unanswered []QuestionRecord, unansweredTotal int, answered []QuestionRecord, titles map[string]string, now time.Time) domain.QuestionsMetrics {
	out := domain.QuestionsMetrics{
		UnansweredCount: max(unansweredTotal, len(unanswered)),
		TotalRecent:     max(unansweredTotal, len(unanswered)) + len(answered),
	}

	perItem := make(map[string]int)
	var oldestHours float64
	for _, q := range unanswered {
		if q.ItemID != "" {
			perItem[q.ItemID]++
		}
		if created, ok := parseMLTime(q.DateCreated); ok {
			hrs := now.Sub(created).Hours()
			if hrs > oldestHours {
				oldestHours = hrs
			}
		}
	}
	out.UnansweredOldestHours = round2(oldestHours)

	for itemID, cnt := range perItem {
		out.TopUnansweredItems = append(out.TopUnansweredItems, domain.ItemQuestionCount{
			ItemID: itemID,
			Title:  titles[itemID],
			Count:  cnt,
		})
	}
	sort.Slice(out.TopUnansweredItems, func(i, j int) bool {
		if out.TopUnansweredItems[i].Count != out.TopUnansweredItems[j].Count {
			return out.TopUnansweredItems[i].Count > out.TopUnansweredItems[j].Count
		}
		return out.TopUnansweredItems[i].ItemID < out.TopUnansweredItems[j].ItemID
	})
	if len(out.TopUnansweredItems) > 5 {
		out.TopUnansweredItems = out.TopUnansweredItems[:5]
	}

	durations := make([]float64, 0, len(answered))
	var totalMins float64
	for _, q := range answered {
		if q.Answer == nil || q.Answer.DateCreated == "" {
			continue
		}
		qTime, ok1 := parseMLTime(q.DateCreated)
		aTime, ok2 := parseMLTime(q.Answer.DateCreated)
		if !ok1 || !ok2 {
			continue
		}
		mins := aTime.Sub(qTime).Minutes()
		if mins < 0 {
			continue
		}
		durations = append(durations, mins)
		totalMins += mins
	}
	out.AnsweredSample = len(durations)
	if len(durations) > 0 {
		out.AvgResponseMinutes = round2(totalMins / float64(len(durations)))
		sort.Float64s(durations)
		mid := len(durations) / 2
		if len(durations)%2 == 0 {
			out.MedianResponseMinutes = round2((durations[mid-1] + durations[mid]) / 2.0)
		} else {
			out.MedianResponseMinutes = round2(durations[mid])
		}
	}
	return out
}

func parseListingMetric(raw map[string]any, unhealthySet, warningSet, missingGTINSet map[string]bool, sales map[string]*itemSalesAgg) domain.ListingMetric {
	id := asString(raw["id"])
	lm := domain.ListingMetric{
		ID:                id,
		UserProductID:     asString(raw["user_product_id"]),
		SellerSKU:         strings.TrimSpace(asString(raw["seller_custom_field"])),
		Title:             firstNonEmpty(asString(raw["title"]), asString(raw["family_name"]), id),
		Status:            asString(raw["status"]),
		CategoryID:        asString(raw["category_id"]),
		Permalink:         asString(raw["permalink"]),
		ListingTypeID:     asString(raw["listing_type_id"]),
		Price:             floatVal(raw["price"]),
		CurrencyID:        firstNonEmpty(asString(raw["currency_id"]), "BRL"),
		AvailableQuantity: intVal(raw["available_quantity"]),
		SoldQuantity:      intVal(raw["sold_quantity"]),
	}

	if cat, ok := raw["catalog_listing"].(bool); ok {
		lm.CatalogListing = cat
	}
	lm.CatalogProductID = asString(raw["catalog_product_id"])
	if ship, ok := raw["shipping"].(map[string]any); ok {
		if fs, ok := ship["free_shipping"].(bool); ok {
			lm.FreeShipping = fs
		}
		lm.LogisticType = asString(ship["logistic_type"])
	}
	if pics, ok := raw["pictures"].([]any); ok {
		lm.PictureCount = len(pics)
	}

	// Detect GTIN presence and SELLER_SKU from attributes and cross-check missing_product_identifiers filter.
	hasGTINAttr := false
	if attrs, ok := raw["attributes"].([]any); ok {
		for _, a := range attrs {
			am, ok := a.(map[string]any)
			if !ok {
				continue
			}
			aid := strings.ToUpper(asString(am["id"]))
			val := strings.TrimSpace(asString(am["value_name"]))
			if aid == "GTIN" || aid == "EAN" || aid == "UPC" {
				if val != "" {
					hasGTINAttr = true
				}
			} else if aid == "SELLER_SKU" && lm.SellerSKU == "" && val != "" {
				lm.SellerSKU = val
			}
		}
	}
	lm.HasGTIN = hasGTINAttr && !missingGTINSet[id]

	switch {
	case unhealthySet[id]:
		lm.HealthGauge = "unhealthy"
	case warningSet[id]:
		lm.HealthGauge = "warning"
	default:
		lm.HealthGauge = "healthy"
	}

	if agg, ok := sales[id]; ok {
		lm.PeriodOrders = agg.Orders
		lm.PeriodUnits = agg.Units
		lm.PeriodRevenue = round2(agg.Revenue)
		lm.PeriodSaleFees = round2(agg.SaleFees)
		lm.PeriodShippingCost = round2(agg.ShippingCost)
		lm.PeriodDiscounts = round2(agg.Discounts)
		lm.PeriodMarketplaceCosts = round2(lm.PeriodSaleFees + lm.PeriodShippingCost + lm.PeriodDiscounts)
		lm.PeriodNetRevenue = round2(lm.PeriodRevenue - lm.PeriodMarketplaceCosts)
		lm.PeriodNetProfit = lm.PeriodNetRevenue
		if lm.PeriodRevenue > 0 {
			lm.ProfitMarginPct = round2(lm.PeriodNetProfit * 100.0 / lm.PeriodRevenue)
		}
	}
	return lm
}

func extractPendingPerformanceActions(perf *ItemPerformanceResult) []string {
	if perf == nil {
		return nil
	}
	seen := make(map[string]bool)
	actions := make([]string, 0)
	for _, b := range perf.Buckets {
		for _, v := range b.Variables {
			if strings.EqualFold(v.Status, "COMPLETED") {
				continue
			}
			addedRule := false
			for _, r := range v.Rules {
				if strings.EqualFold(r.Status, "COMPLETED") {
					continue
				}
				label := firstNonEmpty(strings.TrimSpace(r.Wordings.Label), strings.TrimSpace(r.Wordings.Title), strings.TrimSpace(v.Title), r.Key)
				if label != "" && !seen[label] {
					seen[label] = true
					actions = append(actions, label)
					addedRule = true
				}
			}
			if !addedRule && strings.TrimSpace(v.Title) != "" && !seen[v.Title] {
				seen[v.Title] = true
				actions = append(actions, strings.TrimSpace(v.Title))
			}
		}
	}
	if len(actions) > 6 {
		actions = actions[:6]
	}
	return actions
}

func evaluateAttentionReasons(it domain.ListingMetric, ordersAvailable bool) []string {
	reasons := make([]string, 0)
	if it.HealthGauge == "unhealthy" {
		reasons = append(reasons, "Perdendo exposição (reclamações/cancelamentos)")
	} else if it.HealthGauge == "warning" {
		reasons = append(reasons, "Risco de perda de exposição")
	}
	if it.QualityScore != nil && *it.QualityScore < 70 {
		reasons = append(reasons, fmt.Sprintf("Qualidade baixa (%.0f/100)", *it.QualityScore))
	}
	if ordersAvailable {
		if it.PeriodVisits >= 40 && it.PeriodOrders == 0 {
			reasons = append(reasons, fmt.Sprintf("%d visitas sem venda no período", it.PeriodVisits))
		} else if it.PeriodVisits >= 80 && it.ConversionRatePct < 1.5 {
			reasons = append(reasons, fmt.Sprintf("Conversão baixa (%.2f%% em %d visitas)", it.ConversionRatePct, it.PeriodVisits))
		}
	}
	if !it.HasGTIN {
		reasons = append(reasons, "Sem GTIN/EAN")
	}
	if it.PictureCount < 4 {
		reasons = append(reasons, fmt.Sprintf("Poucas fotos (%d)", it.PictureCount))
	}
	if it.Status == "active" && it.AvailableQuantity <= 3 {
		reasons = append(reasons, fmt.Sprintf("Estoque crítico (%d un.)", it.AvailableQuantity))
	}
	return reasons
}

func buildCatalogSummary(active, paused, underReview, closed, missingGTIN, unhealthy, warning int, items []domain.ListingMetric) domain.CatalogSummary {
	out := domain.CatalogSummary{
		TotalItems:             active + paused + underReview + closed,
		ActiveItems:            active,
		PausedItems:            paused,
		UnderReviewItems:       underReview,
		ClosedItems:            closed,
		AnalyzedItems:          len(items),
		MissingGTINCount:       missingGTIN,
		UnhealthyExposureCount: unhealthy,
		WarningExposureCount:   warning,
	}

	var scoreSum float64
	localMissingGTIN := 0
	for _, it := range items {
		out.TotalStockUnits += it.AvailableQuantity
		out.InventoryRetailValue += it.Price * float64(it.AvailableQuantity)
		out.HistoricUnitsSold += it.SoldQuantity
		if it.FreeShipping {
			out.FreeShippingCount++
		}
		if strings.EqualFold(it.LogisticType, "fulfillment") {
			out.FulfillmentCount++
		}
		if strings.EqualFold(it.LogisticType, "self_service") {
			out.FlexCount++
		}
		if it.CatalogListing {
			out.CatalogListingCount++
		}
		switch it.ListingTypeID {
		case "gold_special":
			out.ClassicCount++
		case "gold_pro":
			out.PremiumCount++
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
		if !it.HasGTIN {
			localMissingGTIN++
		}
		if it.QualityScore != nil {
			out.QualityEvaluatedCount++
			scoreSum += *it.QualityScore
			lvl := strings.ToLower(it.QualityLevel)
			switch {
			case strings.Contains(lvl, "prof") || *it.QualityScore >= 80:
				out.QualityProfessionalCount++
			case strings.Contains(lvl, "satis") || strings.Contains(lvl, "est") || strings.Contains(lvl, "stand") || *it.QualityScore >= 60:
				out.QualitySatisfactoryCount++
			default:
				out.QualityBasicCount++
			}
		}
	}
	if out.MissingGTINCount == 0 && localMissingGTIN > 0 {
		out.MissingGTINCount = localMissingGTIN
	}
	if out.QualityEvaluatedCount > 0 {
		out.AvgQualityScore = round2(scoreSum / float64(out.QualityEvaluatedCount))
	}
	out.InventoryRetailValue = round2(out.InventoryRetailValue)
	return out
}

func selectTopPerformers(items []domain.ListingMetric, limit int) []domain.ListingMetric {
	cp := make([]domain.ListingMetric, len(items))
	copy(cp, items)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].PeriodRevenue != cp[j].PeriodRevenue {
			return cp[i].PeriodRevenue > cp[j].PeriodRevenue
		}
		if cp[i].PeriodOrders != cp[j].PeriodOrders {
			return cp[i].PeriodOrders > cp[j].PeriodOrders
		}
		if cp[i].PeriodVisits != cp[j].PeriodVisits {
			return cp[i].PeriodVisits > cp[j].PeriodVisits
		}
		return cp[i].SoldQuantity > cp[j].SoldQuantity
	})
	if len(cp) > limit {
		cp = cp[:limit]
	}
	return cp
}

func selectNeedsAttention(items []domain.ListingMetric, limit int) []domain.ListingMetric {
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
		if !it.HasGTIN {
			s += 20
		}
		if it.PictureCount < 4 {
			s += 15
		}
		if it.Status == "active" && it.AvailableQuantity <= 3 {
			s += 25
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

// BuildRecommendations analyzes store metrics against official MLB benchmarks and returns
// prioritized, concrete improvement recommendations.
func BuildRecommendations(r domain.StoreMetricsReport) []domain.ImprovementRecommendation {
	var recs []domain.ImprovementRecommendation

	// 1. Seller Reputation vs official MLB limits (Claims 1%/2%, Cancellations 0.5%/1.5%, Delayed 6%/10%).
	effClaims := r.Seller.ClaimsRate
	if r.Seller.ClaimsRealRate > effClaims {
		effClaims = r.Seller.ClaimsRealRate
	}
	effDelayed := r.Seller.DelayedHandlingRate
	if r.Seller.DelayedRealRate > effDelayed {
		effDelayed = r.Seller.DelayedRealRate
	}
	effCanc := r.Seller.CancellationsRate
	if r.Seller.CancellationsRealRate > effCanc {
		effCanc = r.Seller.CancellationsRealRate
	}

	if effClaims > 0.02 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "critica",
			Category: "Reputação",
			Title:    "Reduzir taxa de reclamações para proteger ou recuperar o termômetro Verde",
			Evidence: fmt.Sprintf("Reputação atual: %s | Reclamações: %.2f%% (%d) — limite MLB: <= 2,00%% (Verde) e <= 1,00%% (MercadoLíder).",
				r.Seller.ReputationLabel, effClaims*100, max(r.Seller.ClaimsCount, r.Seller.ClaimsRealCount)),
			Impact: "Sair do amarelo/laranja ou manter Verde Escuro eleva exposição orgânica, libera participação em campanhas e reduz custo de frete subsidiado.",
			ActionSteps: []string{
				"Auditar os motivos raiz das últimas reclamações (produto avariado, descrição divergente ou atraso) e corrigir os anúncios ofensores primeiro.",
				"Reforçar embalagem e checklist de conferência antes da expedição para eliminar envios incorretos ou danificados.",
				"Responder mensagens de pós-venda rapidamente oferecendo troca/solução direta antes que o comprador abra mediação.",
			},
		})
	} else if effClaims > 0.01 && r.Seller.PowerSellerStatus == "" {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "media",
			Category: "Reputação",
			Title:    "Baixar reclamações para <= 1% e destravar selo MercadoLíder",
			Evidence: fmt.Sprintf("Taxa de reclamações em %.2f%% (meta MercadoLíder MLB: <= 1,00%%).", effClaims*100),
			Impact:   "Conquistar medalha MercadoLíder aumenta confiança do comprador e taxa de conversão em toda a loja.",
			ActionSteps: []string{
				"Revisar dúvidas recorrentes nas perguntas e incluir medidas, voltagem e itens inclusos na ficha técnica.",
				"Acompanhar semanalmente o índice de experiência de compra por item.",
			},
		})
	} else if (r.Seller.ReputationLevelID == "1_red" || r.Seller.ReputationLevelID == "2_orange" || r.Seller.ReputationLevelID == "3_yellow") &&
		effDelayed <= 0.10 && effCanc <= 0.015 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Reputação",
			Title:    "Sustentar métricas limpas e acelerar volume para voltar ao termômetro Verde",
			Evidence: fmt.Sprintf("Reputação atual: %s | Reclamações: %.2f%% (%d) | Atrasos: %.2f%% (%d) | Cancelamentos: %.2f%% (%d).",
				r.Seller.ReputationLabel,
				effClaims*100, max(r.Seller.ClaimsCount, r.Seller.ClaimsRealCount),
				effDelayed*100, max(r.Seller.DelayedHandlingCount, r.Seller.DelayedRealCount),
				effCanc*100, max(r.Seller.CancellationsCount, r.Seller.CancellationsRealCount)),
			Impact: "Voltar ao Verde eleva exposição orgânica, libera participação em campanhas e reduz custo de frete subsidiado.",
			ActionSteps: []string{
				"Manter entregas no prazo, zero cancelamentos e resposta rápida no pós-venda para diluir incidentes da janela anterior.",
				"Acelerar giro nos anúncios com maior taxa de conversão para completar a janela de recuperação mais rápido.",
			},
		})
	}

	if effDelayed > 0.10 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "critica",
			Category: "Logística & Reputação",
			Title:    "Cortar atrasos no despacho (Handling Time acima do limite Verde de 10%)",
			Evidence: fmt.Sprintf("Atrasos no envio: %.2f%% (%d envios) — limite MLB: <= 10,00%% (Verde) e <= 6,00%% (MercadoLíder).",
				effDelayed*100, max(r.Seller.DelayedHandlingCount, r.Seller.DelayedRealCount)),
			Impact: "Atrasos recorrentes derrubam o termômetro e multiplicam a penalidade em carrinhos com múltiplos itens.",
			ActionSteps: []string{
				"Ajustar o horário de corte de despacho e configurar prazo de disponibilidade realista apenas nos itens sob encomenda.",
				"Priorizar a migração dos top vendedores para Mercado Envios Full ou Coleta/Places para zerar o risco de atraso.",
				"Monitorar etiquetas prontas (ready_to_ship) diariamente antes da janela limite de postagem.",
			},
		})
	} else if effDelayed > 0.06 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Logística & Reputação",
			Title:    "Reduzir atrasos de despacho para <= 6% (patamar MercadoLíder)",
			Evidence: fmt.Sprintf("Taxa atual de atraso: %.2f%% (meta MercadoLíder MLB: <= 6,00%%).", effDelayed*100),
			Impact:   "Aumenta margem de segurança da reputação e melhora a promessa de entrega exibida na busca.",
			ActionSteps: []string{
				"Separar pedidos por horário limite de coleta e imprimir etiquetas em dois turnos diários.",
				"Avaliar Mercado Envios Full para SKUs com maior giro.",
			},
		})
	}

	if effCanc > 0.015 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "critica",
			Category: "Estoque & Reputação",
			Title:    "Zerar cancelamentos pelo vendedor (acima do limite Verde de 1,5%)",
			Evidence: fmt.Sprintf("Cancelamentos pelo vendedor: %.2f%% (%d) — limite MLB: <= 1,50%% (Verde) e <= 0,50%% (MercadoLíder).",
				effCanc*100, max(r.Seller.CancellationsCount, r.Seller.CancellationsRealCount)),
			Impact: "Cancelamento por falta de estoque é uma das penalidades mais severas do algoritmo de reputação no MLB.",
			ActionSteps: []string{
				"Sincronizar estoque físico com o Mercado Livre e definir trava de segurança (pausar automaticamente quando restar 1 unidade em SKUs multicanal).",
				"Auditar imediatamente todos os anúncios ativos com estoque <= 3 unidades.",
			},
		})
	} else if effCanc > 0.005 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "media",
			Category: "Estoque & Reputação",
			Title:    "Reduzir cancelamentos para <= 0,5% (meta MercadoLíder)",
			Evidence: fmt.Sprintf("Cancelamentos em %.2f%% (meta MercadoLíder MLB: <= 0,50%%).", effCanc*100),
			Impact:   "Evita quedas bruscas no termômetro em meses de menor volume de pedidos.",
			ActionSteps: []string{
				"Manter margem de estoque de segurança em produtos compartilhados com Shopee/Amazon.",
			},
		})
	}

	if r.Seller.Protected {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Reputação",
			Title:    "Conta sob proteção temporária — regularizar métricas reais antes do vencimento",
			Evidence: fmt.Sprintf("Nível real oculto: %s | Fim da proteção: %s | Taxas reais — Reclamações: %.2f%%, Atrasos: %.2f%%, Cancelamentos: %.2f%%.",
				firstNonEmpty(formatReputationLabel(r.Seller.RealLevelID), "sob revisão"),
				firstNonEmpty(r.Seller.ProtectionEndDate, "verificar painel"),
				r.Seller.ClaimsRealRate*100, r.Seller.DelayedRealRate*100, r.Seller.CancellationsRealRate*100),
			Impact: "Quando a proteção expirar, o termômetro assumirá imediatamente as métricas reais acumuladas.",
			ActionSteps: []string{
				"Acompanhar as taxas reais (campo excluded) semanalmente até ficarem abaixo das metas Verde.",
				"Aumentar volume de vendas saudáveis com entrega rápida para diluir os incidentes anteriores.",
			},
		})
	}

	// 2. Unhealthy / Warning Exposure items (Experience / Item Reputation).
	if r.Catalog.UnhealthyExposureCount > 0 || r.Catalog.WarningExposureCount > 0 {
		var affected []string
		var remedies []string
		seenRemedy := make(map[string]bool)
		for _, it := range r.Items {
			if it.HealthGauge == "unhealthy" || it.HealthGauge == "warning" {
				affected = append(affected, it.ID)
				if it.PurchaseExpRemedy != "" && !seenRemedy[it.PurchaseExpRemedy] {
					seenRemedy[it.PurchaseExpRemedy] = true
					remedies = append(remedies, fmt.Sprintf("%s: %s", it.ID, it.PurchaseExpRemedy))
				}
			}
		}
		steps := []string{
			"Revisar a tela de Experiência de Compra de cada item listado abaixo e corrigir o problema principal apontado pelo ML.",
			"Validar descrição, fotos reais e compatibilidade técnica para reduzir devoluções por arrependimento ou divergência.",
		}
		for i := 0; i < len(remedies) && i < 3; i++ {
			steps = append(steps, "Remédio oficial ML — "+remedies[i])
		}
		prio := "alta"
		if r.Catalog.UnhealthyExposureCount > 0 {
			prio = "critica"
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority:      prio,
			Category:      "Experiência de Compra",
			Title:         "Recuperar anúncios com perda ou risco de perda de exposição",
			Evidence:      fmt.Sprintf("%d anúncio(s) já perdendo exposição (unhealthy) e %d em alerta (warning).", r.Catalog.UnhealthyExposureCount, r.Catalog.WarningExposureCount),
			Impact:        "Itens unhealthy perdem posições relevantes na busca e podem até ser pausados automaticamente pelo Mercado Livre.",
			ActionSteps:   steps,
			AffectedItems: capSlice(affected, 8),
		})
	}

	// 3. High Traffic x Low Conversion listings (only when period orders were actually collected).
	var lowConvItems []domain.ListingMetric
	if r.Sales.DataSource != "" || r.Sales.PaidOrders > 0 {
		for _, it := range r.Items {
			if (it.PeriodVisits >= 40 && it.PeriodOrders == 0) || (it.PeriodVisits >= 80 && it.ConversionRatePct < 1.5) {
				lowConvItems = append(lowConvItems, it)
			}
		}
	}
	if len(lowConvItems) > 0 {
		sort.Slice(lowConvItems, func(i, j int) bool { return lowConvItems[i].PeriodVisits > lowConvItems[j].PeriodVisits })
		var ids []string
		totalWastedVisits := 0
		for _, it := range lowConvItems {
			ids = append(ids, it.ID)
			totalWastedVisits += it.PeriodVisits
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Conversão",
			Title:    "Otimizar anúncios com alto tráfego e baixa conversão",
			Evidence: fmt.Sprintf("%d anúncio(s) somaram %d visitas nos últimos %d dias com conversão abaixo de 1,5%% (ou zero vendas). Conversão geral da loja: %.2f%%.",
				len(lowConvItems), totalWastedVisits, r.PeriodDays, r.Sales.ConversionRatePct),
			Impact: "Elevar a conversão desses itens já visitados gera receita imediata sem aumentar investimento em Ads.",
			ActionSteps: []string{
				"Comparar preço final (produto + frete) e condições de parcelamento com os 3 primeiros concorrentes da busca.",
				"Aprimorar a 1ª foto (fundo branco puro, produto ocupando >80% do quadro, sem marcas d'água) e incluir fotos de uso/dimensões.",
				"Enriquecer título e descrição com objeções frequentes das perguntas (medidas, material, compatibilidade, garantia).",
				"Avaliar teste de promoção (Central de Promoções) ou ativação de parcelamento sem juros / Premium nos itens com maior volume de visitas.",
			},
			AffectedItems: capSlice(ids, 8),
		})
	}

	// 4. Listing Quality Score (/item/{id}/performance) & Top Pending Actions.
	if r.Catalog.QualityEvaluatedCount > 0 && (r.Catalog.AvgQualityScore < 80 || r.Catalog.QualityBasicCount > 0) {
		actionFreq := make(map[string]int)
		var lowQualIDs []string
		for _, it := range r.Items {
			if it.QualityScore != nil && *it.QualityScore < 75 {
				lowQualIDs = append(lowQualIDs, it.ID)
			}
			for _, act := range it.PendingActions {
				actionFreq[act]++
			}
		}
		topActions := topKeysByCount(actionFreq, 4)
		steps := []string{
			"Priorizar os anúncios abaixo de 70 pontos no score /performance para atingir o nível Profissional (>= 80).",
		}
		for _, act := range topActions {
			steps = append(steps, fmt.Sprintf("Ação pendente recorrente (%d anúncios): %s.", actionFreq[act], act))
		}
		prio := "alta"
		if r.Catalog.AvgQualityScore >= 70 && r.Catalog.QualityBasicCount == 0 {
			prio = "media"
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: prio,
			Category: "Qualidade de Anúncios",
			Title:    "Elevar qualidade média dos anúncios para nível Profissional (>= 80)",
			Evidence: fmt.Sprintf("Score médio: %.1f/100 em %d anúncios avaliados (%d Básica, %d Satisfatória, %d Profissional).",
				r.Catalog.AvgQualityScore, r.Catalog.QualityEvaluatedCount,
				r.Catalog.QualityBasicCount, r.Catalog.QualitySatisfactoryCount, r.Catalog.QualityProfessionalCount),
			Impact:        "Publicações em nível Profissional recebem melhor ranqueamento na busca, elegibilidade para Catálogo e menos perguntas pré-venda.",
			ActionSteps:   steps,
			AffectedItems: capSlice(lowQualIDs, 8),
		})
	}

	// 5. Missing GTIN / Universal Product Identifiers.
	if r.Catalog.MissingGTINCount > 0 {
		var ids []string
		for _, it := range r.Items {
			if !it.HasGTIN {
				ids = append(ids, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "alta",
			Category: "Catálogo & SEO",
			Title:    "Preencher código universal (GTIN/EAN) nos anúncios sem identificador",
			Evidence: fmt.Sprintf("%d anúncio(s) ativos estão sem GTIN/EAN válido cadastrado.", r.Catalog.MissingGTINCount),
			Impact:   "Anúncios sem GTIN perdem relevância na busca orgânica, ficam de fora do Catálogo e podem perder elegibilidade em campanhas do Google Shopping/ML.",
			ActionSteps: []string{
				"Cadastrar códigos EAN-13/GTIN originais do fabricante na ficha técnica de cada anúncio.",
				"Para produtos artesanais ou marca própria sem código de barras, informar explicitamente o motivo de isenção (EMPTY_GTIN_REASON) conforme regra da categoria.",
			},
			AffectedItems: capSlice(ids, 8),
		})
	}

	// 6. Pre-sale Questions Backlog & Response Time SLA.
	if r.Questions.UnansweredCount > 0 || r.Questions.AvgResponseMinutes > 30 {
		prio := "media"
		if r.Questions.UnansweredCount >= 3 || r.Questions.UnansweredOldestHours >= 4 || r.Questions.AvgResponseMinutes > 120 {
			prio = "alta"
		}
		var qItems []string
		for _, iq := range r.Questions.TopUnansweredItems {
			qItems = append(qItems, iq.ItemID)
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: prio,
			Category: "Atendimento",
			Title:    "Acelerar resposta às perguntas pré-venda e zerar fila pendente",
			Evidence: fmt.Sprintf("%d pergunta(s) sem resposta (mais antiga há %.1fh) | Tempo médio de resposta: %.0f min (mediana: %.0f min em %d respostas).",
				r.Questions.UnansweredCount, r.Questions.UnansweredOldestHours,
				r.Questions.AvgResponseMinutes, r.Questions.MedianResponseMinutes, r.Questions.AnsweredSample),
			Impact: "Responder em até 15 minutos aumenta drasticamente a chance de fechamento enquanto o comprador ainda está na página do anúncio.",
			ActionSteps: []string{
				"Responder imediatamente as perguntas abertas, priorizando as mais antigas.",
				"Criar respostas rápidas para dúvidas frequentes (prazo de envio, nota fiscal, garantia, compatibilidade).",
				"Transformar as 5 dúvidas mais repetidas em itens explícitos na ficha técnica e no topo da descrição.",
			},
			AffectedItems: capSlice(qItems, 5),
		})
	}

	// 7. Critical Low Stock / Out of Stock Active Listings.
	if r.Catalog.LowStockCount > 0 || r.Catalog.OutOfStockActiveCount > 0 {
		var ids []string
		for _, it := range r.Items {
			if it.Status == "active" && it.AvailableQuantity <= 3 {
				ids = append(ids, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "media",
			Category: "Estoque",
			Title:    "Repor estoque crítico para evitar pausa automática e perda de ranqueamento",
			Evidence: fmt.Sprintf("%d anúncio(s) ativos com estoque <= 3 unidades e %d zerado(s).", r.Catalog.LowStockCount, r.Catalog.OutOfStockActiveCount),
			Impact:   "Zerar estoque pausa o anúncio e interrompe o histórico de relevância/velocidade de vendas acumulado na busca.",
			ActionSteps: []string{
				"Priorizar reposição dos anúncios com maior giro nos últimos 30 dias.",
				"Configurar alerta automático quando o estoque disponível cair abaixo de 5 dias de cobertura.",
			},
			AffectedItems: capSlice(ids, 8),
		})
	}

	// 8. Low Picture Count (< 4 photos).
	if r.Catalog.LowPictureCount > 0 {
		var ids []string
		for _, it := range r.Items {
			if it.PictureCount < 4 {
				ids = append(ids, it.ID)
			}
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Conteúdo Visual",
			Title:    "Expandir galeria de fotos para pelo menos 5-6 imagens por anúncio",
			Evidence: fmt.Sprintf("%d de %d anúncios analisados têm menos de 4 fotos.", r.Catalog.LowPictureCount, r.Catalog.AnalyzedItems),
			Impact:   "Galerias completas (ângulos, detalhes, medidas e embalagem) aumentam CTR, elevam score de qualidade e reduzem devoluções.",
			ActionSteps: []string{
				"Adicionar fotos em alta resolução (>= 1200x1200 px) com capa em fundo branco puro e imagens secundárias mostrando escala, uso e conteúdo da caixa.",
				"Usar o endpoint POST /api/v1/mercadolivre/pictures/upload da própria API para padronizar imagens nos templates.",
			},
			AffectedItems: capSlice(ids, 8),
		})
	}

	// 9. Logistics / Full / Flex / Free Shipping opportunity.
	if r.Catalog.AnalyzedItems > 0 {
		fullPct := float64(r.Catalog.FulfillmentCount) * 100.0 / float64(r.Catalog.AnalyzedItems)
		freePct := float64(r.Catalog.FreeShippingCount) * 100.0 / float64(r.Catalog.AnalyzedItems)
		if fullPct < 20 || freePct < 50 {
			recs = append(recs, domain.ImprovementRecommendation{
				Priority: "oportunidade",
				Category: "Logística & Oferta",
				Title:    "Ampliar adoção de Mercado Envios Full / Flex e Frete Grátis nos campeões de venda",
				Evidence: fmt.Sprintf("Nos %d anúncios analisados: %.0f%% estão no Full (%d), %.0f%% com Frete Grátis (%d) e %d no Flex.",
					r.Catalog.AnalyzedItems, fullPct, r.Catalog.FulfillmentCount, freePct, r.Catalog.FreeShippingCount, r.Catalog.FlexCount),
				Impact: "O selo Full e entrega no mesmo dia (Flex) geram forte ganho de visibilidade e conversão, além de reduzir atrasos no Handling Time.",
				ActionSteps: []string{
					"Enviar os 5-10 SKUs de maior giro (curva A) para o centro de distribuição Full.",
					"Avaliar ativação de Mercado Envios Flex para entregas rápidas na sua região metropolitana.",
					"Revisar precificação nos itens acima de R$ 79 para absorver o frete grátis sem corroer margem.",
				},
			})
		}
	}

	// 10. Commission / Pricing mix awareness.
	if r.Sales.FeeSharePct >= 18.0 && r.Sales.PaidOrders >= 5 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Margem & Precificação",
			Title:    "Revisar mix Clássico vs Premium e impacto das tarifas de venda",
			Evidence: fmt.Sprintf("Tarifas de venda (sale_fee) representaram %.1f%% da receita bruta (R$ %.2f em %d pedidos pagos).",
				r.Sales.FeeSharePct, r.Sales.TotalSaleFees, r.Sales.PaidOrders),
			Impact: "Equilibrar anúncios Clássico (menor tarifa) e Premium (parcelamento sem juros) protege a margem líquida por SKU.",
			ActionSteps: []string{
				"Para produtos de ticket mais baixo onde parcelamento pesa menos, testar anúncio Clássico (gold_special) com preço mais agressivo.",
				"Para ticket médio alto, manter Premium (gold_pro) já precificado com margem para a tarifa integral.",
			},
		})
	}

	// 11. Post-sale active claims or unread buyer messages.
	if r.PostSale != nil && (r.PostSale.OpenClaimsCount > 0 || r.PostSale.UnreadMessagesCount > 0) {
		prio := "alta"
		if r.PostSale.OpenClaimsCount > 0 {
			prio = "critica"
		}
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: prio,
			Category: "Pós-Venda",
			Title:    "Atuar imediatamente em reclamações abertas e mensagens pós-venda pendentes",
			Evidence: fmt.Sprintf("%d reclamação(ões) aberta(s) e %d mensagem(ns) pós-venda não lida(s) em %d conversa(s).",
				r.PostSale.OpenClaimsCount, r.PostSale.UnreadMessagesCount, r.PostSale.UnreadConversationsCount),
			Impact: "Resolver reclamações antes da mediação protege a cor do termômetro e evita cancelamentos com impacto negativo.",
			ActionSteps: []string{
				"Responder todas as mensagens pós-venda não lidas com orientação objetiva (rastreio, uso ou solução imediata).",
				"Tratar reclamações em aberto ainda na etapa 'claim' para evitar escalonamento para mediação ('dispute').",
			},
		})
	}

	// 12. Product Ads efficiency check.
	if r.Advertising != nil && r.Advertising.Enabled && r.Advertising.TotalSpend > 0 {
		if r.Advertising.TotalRevenue == 0 || r.Advertising.ACOS > 25.0 {
			recs = append(recs, domain.ImprovementRecommendation{
				Priority: "alta",
				Category: "Product Ads",
				Title:    "Otimizar ACOS das campanhas de Product Ads para proteger a margem",
				Evidence: fmt.Sprintf("Investimento em Ads: R$ %.2f | Receita atribuída: R$ %.2f | ACOS: %.1f%% | ROAS: %.2fx.",
					r.Advertising.TotalSpend, r.Advertising.TotalRevenue, r.Advertising.ACOS, r.Advertising.ROAS),
				Impact: "Pausar anúncios com muitos cliques e zero venda redireciona verba para itens de maior conversão e ROAS.",
				ActionSteps: []string{
					"Revisar na aba 'Publicidade (Ads) & Promoções' os itens com gasto sem retorno e pausá-los na campanha.",
					"Ajustar o ACOS objetivo da campanha para no máximo a margem líquida de contribuição dos produtos.",
				},
			})
		}
	}

	// 13. Eligible Promotions invitations.
	if r.Promotions != nil && r.Promotions.CandidateCount > 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Promoções",
			Title:    "Avaliar campanhas promocionais elegíveis na Central de Promoções",
			Evidence: fmt.Sprintf("Existem %d campanha(s) promocionais com convite/elegibilidade aberta e %d ativa(s).",
				r.Promotions.CandidateCount, r.Promotions.ActiveCount),
			Impact: "Participar de campanhas cofinanciadas pelo Mercado Livre eleva a visibilidade e acelera o giro sem sacrificar toda a margem.",
			ActionSteps: []string{
				"Priorizar campanhas cofinanciadas onde o Mercado Livre absorve parte do desconto (ver coluna '% ML').",
				"Confirmar a tarifa estimada e o custo 3D antes de ativar descontos para garantir margem positiva.",
			},
		})
	}

	// Fallback positive baseline if store is spotless!
	if len(recs) == 0 {
		recs = append(recs, domain.ImprovementRecommendation{
			Priority: "oportunidade",
			Category: "Crescimento",
			Title:    "Operação saudável — focar em escala com Product Ads, kits e expansão de catálogo",
			Evidence: fmt.Sprintf("Reputação %s, qualidade média %.1f/100 e conversão de %.2f%% sem alertas críticos no período.",
				r.Seller.ReputationLabel, r.Catalog.AvgQualityScore, r.Sales.ConversionRatePct),
			Impact: "Com a base operacional saudável, novos investimentos em tráfego pago e kits geram retorno mais alto.",
			ActionSteps: []string{
				"Criar kits virtuais combinando produtos complementares de maior saída para elevar o ticket médio.",
				"Escalar Product Ads nos anúncios com conversão acima da média da loja.",
				"Usar os templates da API para replicar rapidamente variações campeãs em Shopee e Amazon.",
			},
		})
	}

	// Sort recommendations by severity: critica -> alta -> media -> oportunidade.
	prioRank := map[string]int{"critica": 0, "alta": 1, "media": 2, "oportunidade": 3}
	sort.SliceStable(recs, func(i, j int) bool {
		return prioRank[recs[i].Priority] < prioRank[recs[j].Priority]
	})

	return recs
}

func parseMLTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.000-0700",
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05.000",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		if s != "" {
			m[s] = true
		}
	}
	return m
}

func mergeUniqueIDs(limit int, groups ...[]string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, limit)
	for _, g := range groups {
		for _, id := range g {
			if id == "" || seen[id] {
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

func topKeysByCount(freq map[string]int, limit int) []string {
	keys := make([]string, 0, len(freq))
	for k := range freq {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if freq[keys[i]] != freq[keys[j]] {
			return freq[keys[i]] > freq[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func intVal(v any) int {
	n, _ := asInt(v)
	return n
}

func floatVal(v any) float64 {
	n, _ := asFloat(v)
	return n
}

func idString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == 0 {
			return ""
		}
		return strconv.FormatInt(int64(t), 10)
	case int:
		if t == 0 {
			return ""
		}
		return strconv.Itoa(t)
	case int64:
		if t == 0 {
			return ""
		}
		return strconv.FormatInt(t, 10)
	default:
		return ""
	}
}

// ParseIntQuery parses an integer query parameter with bounds and default fallback.
func ParseIntQuery(raw string, def, minVal, maxVal int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
