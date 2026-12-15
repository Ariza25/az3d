import {
  HubAdCampaignMetric,
  HubAdvertisingMetrics,
  HubBillingChargeGroup,
  HubBillingPeriodSummary,
  HubBillingSummaryMetrics,
  HubClaimMetric,
  HubImprovementRecommendation,
  HubListingMetric,
  HubMarketplaceID,
  HubPostSaleMetrics,
  HubProductReviewHighlight,
  HubPromotionCampaignMetric,
  HubPromotionsMetrics,
  HubStoreMetricsReport,
  HubUnreadMessagePack,
} from '../../../../../types';

export interface ChannelBreakdownRow {
  marketplace: HubMarketplaceID;
  label: string;
  nickname: string;
  reputationLabel: string;
  visits: number;
  paidOrders: number;
  canceledOrders: number;
  unitsSold: number;
  grossRevenue: number;
  saleFees: number;
  shippingCost: number;
  discounts: number;
  marketplaceCosts: number;
  netRevenue: number;
  productCost: number;
  adsCost: number;
  contributionProfit: number;
  activeItems: number;
  analyzedItems: number;
  revenueSharePct: number;
  conversionRatePct: number;
}

export interface ConsolidatedReportResult {
  report: HubStoreMetricsReport;
  channels: ChannelBreakdownRow[];
}

const round2 = (v: number): number => Math.round((v || 0) * 100) / 100;

const CHANNEL_LABELS: Record<string, string> = {
  mercadolivre: 'Mercado Livre',
  shopee: 'Shopee',
  amazon: 'Amazon',
};

const CHANNEL_SHORT: Record<string, string> = {
  mercadolivre: 'ML',
  shopee: 'Shopee',
  amazon: 'Amazon',
};

const PRIORITY_RANK: Record<string, number> = {
  critica: 0,
  alta: 1,
  media: 2,
  oportunidade: 3,
};

export const channelLabel = (mp?: string): string => CHANNEL_LABELS[mp || ''] || mp || 'Canal';
export const channelShortLabel = (mp?: string): string => CHANNEL_SHORT[mp || ''] || mp || 'Canal';

export function formatReputationSalesPeriod(raw?: string): string {
  const s = (raw || '').trim();
  if (!s) return '';
  const match = s.match(/^(\d+)\s*(days?|dias?|d)$/i);
  if (match) return `${match[1]}d`;
  return s;
}

function mergeBillingSummaries(reports: HubStoreMetricsReport[]): HubBillingSummaryMetrics | undefined {
  const summaries = reports
    .map((r) => r.billing_summary)
    .filter((b): b is HubBillingSummaryMetrics => Boolean(b));
  if (summaries.length === 0) return undefined;
  if (summaries.length === 1) return summaries[0];

  const byPeriod = new Map<string, HubBillingPeriodSummary>();
  let totalCharges = 0;
  let saleFees = 0;
  let shippingCharges = 0;
  let adsCharges = 0;
  let otherCharges = 0;
  let bonuses = 0;
  let totalPaid = 0;
  let totalDebt = 0;
  let documentsCount = 0;

  for (const s of summaries) {
    totalCharges += s.total_charges || 0;
    saleFees += s.sale_fees || 0;
    shippingCharges += s.shipping_charges || 0;
    adsCharges += s.ads_charges || 0;
    otherCharges += s.other_charges || 0;
    bonuses += s.bonuses || 0;
    totalPaid += s.total_paid || 0;
    totalDebt += s.total_debt || 0;
    documentsCount += s.documents_count || 0;

    for (const p of s.periods || []) {
      const existing = byPeriod.get(p.key);
      if (!existing) {
        byPeriod.set(p.key, {
          ...p,
          charge_breakdown: p.charge_breakdown ? [...p.charge_breakdown] : undefined,
        });
      } else {
        existing.total_charges = round2(existing.total_charges + (p.total_charges || 0));
        existing.sale_fees = round2(existing.sale_fees + (p.sale_fees || 0));
        existing.shipping_charges = round2(existing.shipping_charges + (p.shipping_charges || 0));
        existing.ads_charges = round2(existing.ads_charges + (p.ads_charges || 0));
        existing.other_charges = round2(existing.other_charges + (p.other_charges || 0));
        existing.bonuses = round2(existing.bonuses + (p.bonuses || 0));
        existing.total_paid = round2(existing.total_paid + (p.total_paid || 0));
        existing.total_debt = round2(existing.total_debt + (p.total_debt || 0));
        existing.documents_count += p.documents_count || 0;
        const mergedBreakdown: HubBillingChargeGroup[] = [
          ...(existing.charge_breakdown || []),
          ...(p.charge_breakdown || []),
        ];
        existing.charge_breakdown = mergedBreakdown.length > 0 ? mergedBreakdown : undefined;
      }
    }
  }

  return {
    currency_id: summaries[0].currency_id || 'BRL',
    total_charges: round2(totalCharges),
    sale_fees: round2(saleFees),
    shipping_charges: round2(shippingCharges),
    ads_charges: round2(adsCharges),
    other_charges: round2(otherCharges),
    bonuses: round2(bonuses),
    total_paid: round2(totalPaid),
    total_debt: round2(totalDebt),
    documents_count: documentsCount,
    periods: Array.from(byPeriod.values()).sort((a, b) => b.key.localeCompare(a.key)),
  };
}

function mergeAdvertising(reports: HubStoreMetricsReport[]): HubAdvertisingMetrics | undefined {
  const adsList = reports
    .map((r) => ({ mp: r.marketplace, ads: r.advertising }))
    .filter((entry): entry is { mp: HubMarketplaceID; ads: HubAdvertisingMetrics } => Boolean(entry.ads));
  if (adsList.length === 0) return undefined;

  const enabledEntries = adsList.filter((e) => e.ads.enabled);
  if (enabledEntries.length === 0) {
    return adsList[0].ads;
  }

  let totalSpend = 0;
  let totalRevenue = 0;
  let directRevenue = 0;
  let indirectRevenue = 0;
  let impressions = 0;
  let clicks = 0;
  let attributedUnits = 0;
  let activeCampaigns = 0;
  const campaigns: HubAdCampaignMetric[] = [];
  const names: string[] = [];
  const notes: string[] = [];

  for (const { mp, ads } of enabledEntries) {
    totalSpend += ads.total_spend || 0;
    totalRevenue += ads.total_revenue || 0;
    directRevenue += ads.direct_revenue || 0;
    indirectRevenue += ads.indirect_revenue || 0;
    impressions += ads.impressions || 0;
    clicks += ads.clicks || 0;
    attributedUnits += ads.attributed_units || 0;
    activeCampaigns += ads.active_campaigns || 0;
    if (ads.advertiser_name) names.push(ads.advertiser_name);
    if (ads.note) notes.push(`[${channelShortLabel(mp)}] ${ads.note}`);
    for (const c of ads.campaigns || []) {
      campaigns.push({
        ...c,
        name: enabledEntries.length > 1 ? `[${channelShortLabel(mp)}] ${c.name}` : c.name,
      });
    }
  }

  campaigns.sort((a, b) => b.spend - a.spend || b.revenue - a.revenue);

  return {
    enabled: true,
    advertiser_name: names.join(' + ') || 'Consolidado',
    currency_id: enabledEntries[0].ads.currency_id || 'BRL',
    note: notes.join(' · ') || undefined,
    total_spend: round2(totalSpend),
    total_revenue: round2(totalRevenue),
    direct_revenue: round2(directRevenue),
    indirect_revenue: round2(indirectRevenue),
    impressions,
    clicks,
    ctr_pct: impressions > 0 ? round2((clicks * 100) / impressions) : 0,
    cpc: clicks > 0 ? round2(totalSpend / clicks) : 0,
    acos_pct: totalRevenue > 0 ? round2((totalSpend * 100) / totalRevenue) : 0,
    roas: totalSpend > 0 ? round2(totalRevenue / totalSpend) : 0,
    cvr_pct: clicks > 0 ? round2((attributedUnits * 100) / clicks) : 0,
    attributed_units: attributedUnits,
    active_campaigns: activeCampaigns,
    campaigns,
  };
}

function mergePromotions(reports: HubStoreMetricsReport[]): HubPromotionsMetrics | undefined {
  const list = reports
    .map((r) => ({ mp: r.marketplace, promos: r.promotions }))
    .filter((entry): entry is { mp: HubMarketplaceID; promos: HubPromotionsMetrics } => Boolean(entry.promos));
  if (list.length === 0) return undefined;

  let activeCount = 0;
  let candidateCount = 0;
  let discountedItemsCount = 0;
  const campaigns: HubPromotionCampaignMetric[] = [];

  for (const { mp, promos } of list) {
    activeCount += promos.active_count || 0;
    candidateCount += promos.candidate_count || 0;
    discountedItemsCount += promos.discounted_items_count || 0;
    for (const c of promos.campaigns || []) {
      campaigns.push({
        ...c,
        id: `${mp}:${c.id}`,
        name: list.length > 1 ? `[${channelShortLabel(mp)}] ${c.name}` : c.name,
      });
    }
  }

  return {
    active_count: activeCount,
    candidate_count: candidateCount,
    discounted_items_count: discountedItemsCount,
    campaigns,
  };
}

function mergePostSale(reports: HubStoreMetricsReport[]): HubPostSaleMetrics | undefined {
  const list = reports
    .map((r) => ({ mp: r.marketplace, ps: r.post_sale }))
    .filter((entry): entry is { mp: HubMarketplaceID; ps: HubPostSaleMetrics } => Boolean(entry.ps));
  if (list.length === 0) return undefined;

  let openClaims = 0;
  let recentClaims = 0;
  let unreadMessages = 0;
  let unreadConversations = 0;
  let reviewedItems = 0;
  let totalReviews = 0;
  let weightedRatingSum = 0;
  const claims: HubClaimMetric[] = [];
  const unreadPacks: HubUnreadMessagePack[] = [];
  const recentReviews: HubProductReviewHighlight[] = [];

  for (const { mp, ps } of list) {
    openClaims += ps.open_claims_count || 0;
    recentClaims += ps.recent_claims_count || 0;
    unreadMessages += ps.unread_messages_count || 0;
    unreadConversations += ps.unread_conversations_count || 0;
    reviewedItems += ps.reviewed_items_count || 0;
    totalReviews += ps.total_reviews_count || 0;
    if ((ps.total_reviews_count || 0) > 0 && (ps.avg_store_rating || 0) > 0) {
      weightedRatingSum += ps.avg_store_rating * ps.total_reviews_count;
    }
    if (ps.claims) claims.push(...ps.claims);
    if (ps.unread_packs) unreadPacks.push(...ps.unread_packs);
    if (ps.recent_reviews) {
      // Keep up to 25 most recent reviews per channel so one busy channel never pushes another out in "Todos".
      const channelRevs = [...ps.recent_reviews]
        .sort((a, b) => (b.date_created || '').localeCompare(a.date_created || ''))
        .slice(0, 25);
      for (const rev of channelRevs) {
        recentReviews.push({
          ...rev,
          channel: rev.channel || mp,
        });
      }
    }
  }

  recentReviews.sort((a, b) => (b.date_created || '').localeCompare(a.date_created || ''));

  return {
    open_claims_count: openClaims,
    recent_claims_count: recentClaims,
    unread_messages_count: unreadMessages,
    unread_conversations_count: unreadConversations,
    reviewed_items_count: reviewedItems,
    total_reviews_count: totalReviews,
    avg_store_rating: totalReviews > 0 ? round2(weightedRatingSum / totalReviews) : 0,
    claims,
    unread_packs: unreadPacks,
    recent_reviews: recentReviews.slice(0, 50),
  };
}

/**
 * Consolidates multiple live marketplace reports (e.g. Mercado Livre + Shopee) for the same
 * filtered period into a unified multi-channel StoreMetricsReport without double-counting
 * tenant-level fixed costs.
 */
export function consolidateStoreReports(
  reports: HubStoreMetricsReport[],
  periodDays: number,
  extraWarnings: string[] = [],
  dateRange?: { dateFrom?: string; dateTo?: string },
): ConsolidatedReportResult {
  const validReports = reports.filter(Boolean);
  const effectiveDays = Math.max(periodDays || validReports[0]?.period_days || 30, 1);
  const resolvedDateFrom = dateRange?.dateFrom || validReports.find((r) => r.date_from)?.date_from;
  const resolvedDateTo = dateRange?.dateTo || validReports.find((r) => r.date_to)?.date_to;

  // 1. Sales & Financials (sum revenue/fees/costs; take max for tenant-level fixed costs).
  let periodOrders = 0;
  let paidOrders = 0;
  let canceledOrders = 0;
  let unitsSold = 0;
  let grossRevenue = 0;
  let totalSaleFees = 0;
  let totalShippingCost = 0;
  let totalDiscounts = 0;
  let totalProductCost = 0;
  let totalAdsCost = 0;
  let costedUnits = 0;
  let fixedCostsMonthly = 0;
  let fixedCostsPeriod = 0;

  // 2. Traffic
  let totalVisits = 0;

  // 3. Seller / Reputation
  let historicCompleted = 0;
  let historicCanceled = 0;
  let historicTotal = 0;
  let salesCompleted = 0;
  let claimsCount = 0;
  let delayedCount = 0;
  let cancellationsCount = 0;
  let claimsWeightSum = 0;
  let delayedWeightSum = 0;
  let cancWeightSum = 0;
  let ratingPosWeightSum = 0;
  let rateWeightTotal = 0;
  let penaltyPoints = 0;
  let shopRatingSum = 0;
  let shopRatingCount = 0;

  // 4. Catalog
  let totalItems = 0;
  let activeItems = 0;
  let pausedItems = 0;
  let underReviewItems = 0;
  let closedItems = 0;
  let analyzedItems = 0;
  let missingGtin = 0;
  let unhealthyExposure = 0;
  let warningExposure = 0;
  let freeShipping = 0;
  let fulfillment = 0;
  let flex = 0;
  let catalogListings = 0;
  let classic = 0;
  let premium = 0;
  let lowStock = 0;
  let outOfStockActive = 0;
  let lowPicture = 0;
  let qualityEvaluated = 0;
  let qualityScoreWeightedSum = 0;
  let qualityBasic = 0;
  let qualitySatisfactory = 0;
  let qualityProfessional = 0;
  let totalStockUnits = 0;
  let inventoryRetailValue = 0;
  let costedListings = 0;
  let historicUnitsSold = 0;

  // 5. Questions
  let totalRecentQ = 0;
  let unansweredQ = 0;
  let answeredSampleQ = 0;
  let avgRespWeightedSum = 0;
  let medRespWeightedSum = 0;
  let oldestUnansweredHours = 0;
  const topUnansweredItems: Array<{ item_id: string; title?: string; count: number }> = [];

  // 6. Lists
  const mergedItems: HubListingMetric[] = [];
  const mergedRecommendations: HubImprovementRecommendation[] = [];
  const mergedWarnings: string[] = [...extraWarnings];
  const sellerNames: string[] = [];
  const channelNames: string[] = [];

  const rawChannels: ChannelBreakdownRow[] = [];

  for (const r of validReports) {
    const mp = r.marketplace as HubMarketplaceID;
    const lbl = channelLabel(mp);
    const shortLbl = channelShortLabel(mp);
    channelNames.push(lbl);
    sellerNames.push(r.seller.nickname ? `${r.seller.nickname} (${shortLbl})` : lbl);

    const s = r.sales;
    const chFees = s.total_sale_fees || 0;
    const chShip = s.total_shipping_cost || 0;
    const chDisc = s.total_discounts || 0;
    const chMpCosts = s.total_marketplace_costs ?? chFees + chShip + chDisc;
    const chNetRev = s.net_revenue ?? (s.gross_revenue || 0) - chMpCosts;
    const chProdCost = s.total_product_cost || 0;
    const chAdsCost = s.total_ads_cost || 0;

    periodOrders += s.period_orders || 0;
    paidOrders += s.paid_orders || 0;
    canceledOrders += s.canceled_orders || 0;
    unitsSold += s.units_sold || 0;
    grossRevenue += s.gross_revenue || 0;
    totalSaleFees += chFees;
    totalShippingCost += chShip;
    totalDiscounts += chDisc;
    totalProductCost += chProdCost;
    totalAdsCost += chAdsCost;
    costedUnits += s.costed_units || 0;
    fixedCostsMonthly = Math.max(fixedCostsMonthly, s.fixed_costs_monthly || 0);
    fixedCostsPeriod = Math.max(fixedCostsPeriod, s.fixed_costs_period || 0);

    totalVisits += r.traffic.total_visits || 0;

    const sel = r.seller;
    historicCompleted += sel.historic_completed || 0;
    historicCanceled += sel.historic_canceled || 0;
    historicTotal += sel.historic_total || 0;
    salesCompleted += sel.sales_completed || 0;
    claimsCount += sel.claims_count || 0;
    delayedCount += sel.delayed_handling_count || 0;
    cancellationsCount += sel.cancellations_count || 0;
    const weight = Math.max(sel.sales_completed || 0, s.paid_orders || 0, 1);
    claimsWeightSum += (sel.claims_rate || 0) * weight;
    delayedWeightSum += (sel.delayed_handling_rate || 0) * weight;
    cancWeightSum += (sel.cancellations_rate || 0) * weight;
    ratingPosWeightSum += (sel.rating_positive || 0) * weight;
    rateWeightTotal += weight;
    penaltyPoints += sel.penalty_points || 0;
    if ((sel.shop_rating || 0) > 0) {
      shopRatingSum += sel.shop_rating || 0;
      shopRatingCount++;
    }

    const cat = r.catalog;
    totalItems += cat.total_items || 0;
    activeItems += cat.active_items || 0;
    pausedItems += cat.paused_items || 0;
    underReviewItems += cat.under_review_items || 0;
    closedItems += cat.closed_items || 0;
    analyzedItems += cat.analyzed_items || 0;
    missingGtin += cat.missing_gtin_count || 0;
    unhealthyExposure += cat.unhealthy_exposure_count || 0;
    warningExposure += cat.warning_exposure_count || 0;
    freeShipping += cat.free_shipping_count || 0;
    fulfillment += cat.fulfillment_count || 0;
    flex += cat.flex_count || 0;
    catalogListings += cat.catalog_listing_count || 0;
    classic += cat.classic_count || 0;
    premium += cat.premium_count || 0;
    lowStock += cat.low_stock_count || 0;
    outOfStockActive += cat.out_of_stock_active_count || 0;
    lowPicture += cat.low_picture_count || 0;
    qualityEvaluated += cat.quality_evaluated_count || 0;
    qualityScoreWeightedSum += (cat.avg_quality_score || 0) * (cat.quality_evaluated_count || 0);
    qualityBasic += cat.quality_basic_count || 0;
    qualitySatisfactory += cat.quality_satisfactory_count || 0;
    qualityProfessional += cat.quality_professional_count || 0;
    totalStockUnits +=
      cat.total_stock_units ?? (r.items || []).reduce((acc, it) => acc + (it.available_quantity || 0), 0);
    inventoryRetailValue +=
      cat.inventory_retail_value ??
      (r.items || []).reduce((acc, it) => acc + (it.price || 0) * (it.available_quantity || 0), 0);
    costedListings += cat.costed_listings_count || 0;
    historicUnitsSold += cat.historic_units_sold || 0;

    const q = r.questions;
    totalRecentQ += q.total_recent || 0;
    unansweredQ += q.unanswered_count || 0;
    const ansSample = q.answered_sample || 0;
    answeredSampleQ += ansSample;
    avgRespWeightedSum += (q.avg_response_minutes || 0) * ansSample;
    medRespWeightedSum += (q.median_response_minutes || 0) * ansSample;
    oldestUnansweredHours = Math.max(oldestUnansweredHours, q.unanswered_oldest_hours || 0);
    for (const tui of q.top_unanswered_items || []) {
      topUnansweredItems.push({
        ...tui,
        title: tui.title ? `[${shortLbl}] ${tui.title}` : tui.item_id,
      });
    }

    const sourceItems = r.items && r.items.length > 0 ? r.items : r.top_performers || [];
    for (const it of sourceItems) {
      mergedItems.push({ ...it, marketplace: mp });
    }

    for (const rec of r.recommendations || []) {
      mergedRecommendations.push({
        ...rec,
        category: `${shortLbl} · ${rec.category}`,
      });
    }

    for (const warn of r.warnings || []) {
      mergedWarnings.push(`[${lbl}] ${warn}`);
    }

    rawChannels.push({
      marketplace: mp,
      label: lbl,
      nickname: sel.nickname || lbl,
      reputationLabel: sel.reputation_label || 'Não informada',
      visits: r.traffic.total_visits || 0,
      paidOrders: s.paid_orders || 0,
      canceledOrders: s.canceled_orders || 0,
      unitsSold: s.units_sold || 0,
      grossRevenue: round2(s.gross_revenue || 0),
      saleFees: round2(chFees),
      shippingCost: round2(chShip),
      discounts: round2(chDisc),
      marketplaceCosts: round2(chMpCosts),
      netRevenue: round2(chNetRev),
      productCost: round2(chProdCost),
      adsCost: round2(chAdsCost),
      contributionProfit: round2(chNetRev - chProdCost - chAdsCost),
      activeItems: cat.active_items || 0,
      analyzedItems: cat.analyzed_items || 0,
      revenueSharePct: 0,
      conversionRatePct: s.conversion_rate_pct || 0,
    });
  }

  const totalMarketplaceCosts = round2(totalSaleFees + totalShippingCost + totalDiscounts);
  const netRevenue = round2(grossRevenue - totalMarketplaceCosts);
  const contributionProfit = round2(netRevenue - totalProductCost);
  const netProfit = round2(netRevenue - totalProductCost - totalAdsCost - fixedCostsPeriod);

  const channels = rawChannels.map((ch) => ({
    ...ch,
    revenueSharePct: grossRevenue > 0 ? round2((ch.grossRevenue * 100) / grossRevenue) : 0,
  }));

  // Pick a homogeneous daily series for the bar chart (avoid mixing ML visits with Shopee daily orders).
  const mlReport = validReports.find((r) => r.marketplace === 'mercadolivre' && (r.traffic.daily_series?.length || 0) > 0);
  const fallbackSeriesReport = validReports.find((r) => (r.traffic.daily_series?.length || 0) > 0);
  const chartSource = mlReport || fallbackSeriesReport;
  const chartSeries = chartSource?.traffic.daily_series ? [...chartSource.traffic.daily_series] : undefined;
  const chartLabel = chartSource
    ? `${chartSource.traffic.series_label || 'Visitas Diárias'} (${channelLabel(chartSource.marketplace)})`
    : 'Visitas Diárias';

  const topPerformers = [...mergedItems]
    .sort((a, b) => {
      if (b.period_revenue !== a.period_revenue) return b.period_revenue - a.period_revenue;
      if (b.period_orders !== a.period_orders) return b.period_orders - a.period_orders;
      if (b.period_visits !== a.period_visits) return b.period_visits - a.period_visits;
      return b.sold_quantity - a.sold_quantity;
    })
    .slice(0, 10);

  const needsAttention = mergedItems
    .filter((it) => (it.attention_reasons?.length || 0) > 0)
    .sort((a, b) => (b.attention_reasons?.length || 0) - (a.attention_reasons?.length || 0))
    .slice(0, 25);

  mergedRecommendations.sort(
    (a, b) => (PRIORITY_RANK[a.priority] ?? 9) - (PRIORITY_RANK[b.priority] ?? 9),
  );
  topUnansweredItems.sort((a, b) => b.count - a.count);

  const currencyId = validReports[0]?.sales.currency_id || 'BRL';

  // Preserve Mercado Livre's real reputation window (e.g. 60d or 365d) instead of falsely
  // overwriting it with the user's selected financial period (e.g. 90d).
  const mlSource = validReports.find((r) => r.marketplace === 'mercadolivre');
  const mlRepPeriod = formatReputationSalesPeriod(mlSource?.seller.sales_period);
  const consolidatedSalesPeriod =
    mlRepPeriod && validReports.length > 1
      ? `ML ${mlRepPeriod} + canais ${effectiveDays}d`
      : mlRepPeriod || `${effectiveDays}d`;

  const report: HubStoreMetricsReport = {
    marketplace: 'all',
    account_key: validReports[0]?.account_key || 'consolidated',
    generated_at: new Date().toISOString(),
    period_days: effectiveDays,
    date_from: resolvedDateFrom,
    date_to: resolvedDateTo,
    seller: {
      user_id: channelNames.join(' + '),
      nickname: sellerNames.join(' + ') || 'Todos os Marketplaces',
      site_id: 'BR',
      user_product_seller: validReports.some((r) => r.seller.user_product_seller),
      reputation_level_id: '5_green',
      reputation_label: `Consolidado (${validReports.length} ${validReports.length === 1 ? 'canal' : 'canais'})`,
      historic_completed: historicCompleted,
      historic_canceled: historicCanceled,
      historic_total: historicTotal,
      rating_positive: rateWeightTotal > 0 ? ratingPosWeightSum / rateWeightTotal : 0,
      rating_neutral: 0,
      rating_negative: 0,
      sales_period: consolidatedSalesPeriod,
      sales_completed: salesCompleted,
      claims_rate: rateWeightTotal > 0 ? claimsWeightSum / rateWeightTotal : 0,
      claims_count: claimsCount,
      delayed_handling_rate: rateWeightTotal > 0 ? delayedWeightSum / rateWeightTotal : 0,
      delayed_handling_count: delayedCount,
      cancellations_rate: rateWeightTotal > 0 ? cancWeightSum / rateWeightTotal : 0,
      cancellations_count: cancellationsCount,
      penalty_points: penaltyPoints || undefined,
      shop_rating: shopRatingCount > 0 ? round2(shopRatingSum / shopRatingCount) : undefined,
    },
    traffic: {
      total_visits: totalVisits,
      avg_daily_visits: round2(totalVisits / effectiveDays),
      series_label: chartLabel,
      daily_series: chartSeries,
    },
    sales: {
      period_orders: periodOrders,
      paid_orders: paidOrders,
      canceled_orders: canceledOrders,
      units_sold: unitsSold,
      gross_revenue: round2(grossRevenue),
      total_sale_fees: round2(totalSaleFees),
      total_shipping_cost: round2(totalShippingCost),
      total_discounts: round2(totalDiscounts),
      total_marketplace_costs: totalMarketplaceCosts,
      fee_share_pct: grossRevenue > 0 ? round2((totalSaleFees * 100) / grossRevenue) : 0,
      marketplace_cost_pct: grossRevenue > 0 ? round2((totalMarketplaceCosts * 100) / grossRevenue) : 0,
      net_revenue: netRevenue,
      net_revenue_pct: grossRevenue > 0 ? round2((netRevenue * 100) / grossRevenue) : 0,
      total_product_cost: round2(totalProductCost),
      total_ads_cost: round2(totalAdsCost),
      tacos_pct: grossRevenue > 0 && totalAdsCost > 0 ? round2((totalAdsCost * 100) / grossRevenue) : 0,
      fixed_costs_monthly: round2(fixedCostsMonthly),
      fixed_costs_period: round2(fixedCostsPeriod),
      contribution_profit: contributionProfit,
      net_profit: netProfit,
      net_margin_pct: grossRevenue > 0 ? round2((netProfit * 100) / grossRevenue) : 0,
      costed_units: costedUnits,
      cost_coverage_pct: unitsSold > 0 ? round2((costedUnits * 100) / unitsSold) : 0,
      avg_ticket: paidOrders > 0 ? round2(grossRevenue / paidOrders) : 0,
      revenue_per_visit: totalVisits > 0 ? round2(grossRevenue / totalVisits) : 0,
      currency_id: currencyId,
      conversion_rate_pct: totalVisits > 0 && paidOrders > 0 ? round2((paidOrders * 100) / totalVisits) : 0,
      data_source: 'consolidated',
    },
    questions: {
      total_recent: totalRecentQ,
      unanswered_count: unansweredQ,
      answered_sample: answeredSampleQ,
      avg_response_minutes: answeredSampleQ > 0 ? round2(avgRespWeightedSum / answeredSampleQ) : 0,
      median_response_minutes: answeredSampleQ > 0 ? round2(medRespWeightedSum / answeredSampleQ) : 0,
      unanswered_oldest_hours: round2(oldestUnansweredHours),
      top_unanswered_items: topUnansweredItems.slice(0, 8),
    },
    catalog: {
      total_items: totalItems,
      active_items: activeItems,
      paused_items: pausedItems,
      under_review_items: underReviewItems,
      closed_items: closedItems,
      analyzed_items: analyzedItems,
      missing_gtin_count: missingGtin,
      unhealthy_exposure_count: unhealthyExposure,
      warning_exposure_count: warningExposure,
      free_shipping_count: freeShipping,
      fulfillment_count: fulfillment,
      flex_count: flex,
      catalog_listing_count: catalogListings,
      classic_count: classic,
      premium_count: premium,
      low_stock_count: lowStock,
      out_of_stock_active_count: outOfStockActive,
      low_picture_count: lowPicture,
      quality_evaluated_count: qualityEvaluated,
      avg_quality_score: qualityEvaluated > 0 ? round2(qualityScoreWeightedSum / qualityEvaluated) : 0,
      quality_basic_count: qualityBasic,
      quality_satisfactory_count: qualitySatisfactory,
      quality_professional_count: qualityProfessional,
      total_stock_units: totalStockUnits,
      inventory_retail_value: round2(inventoryRetailValue),
      costed_listings_count: costedListings,
      historic_units_sold: historicUnitsSold,
    },
    top_performers: topPerformers,
    needs_attention: needsAttention,
    items: mergedItems,
    recommendations: mergedRecommendations,
    billing_summary: mergeBillingSummaries(validReports),
    advertising: mergeAdvertising(validReports),
    promotions: mergePromotions(validReports),
    post_sale: mergePostSale(validReports),
    warnings: mergedWarnings,
  };

  return { report, channels };
}

/**
 * Reapplies a freshly saved unit production cost onto an in-memory single-channel
 * StoreMetricsReport so macro KPIs, per-listing net profit, and PDF exports reflect
 * the change immediately without re-querying the marketplace APIs.
 */
export function applyListingUnitCostToReport(
  source: HubStoreMetricsReport,
  itemId: string,
  unitCost: number,
): HubStoreMetricsReport {
  const cleanUnit = round2(Math.max(0, unitCost));
  let totalProductCost = 0;
  let costedUnits = 0;
  let costedListings = 0;

  const updatedById = new Map<string, HubListingMetric>();
  const nextItems = (source.items || []).map((it) => {
    const mpCosts =
      it.period_marketplace_costs ??
      round2((it.period_sale_fees || 0) + (it.period_shipping_cost || 0) + (it.period_discounts || 0));
    const netRev = it.period_net_revenue ?? round2((it.period_revenue || 0) - mpCosts);

    let nextUnitCost = it.unit_cost || 0;
    let nextHasCost = Boolean(it.has_product_cost);
    if (it.id === itemId && cleanUnit > 0) {
      nextUnitCost = cleanUnit;
      nextHasCost = true;
    }

    const periodProdCost = nextHasCost && (it.period_units || 0) > 0 ? round2(nextUnitCost * it.period_units) : 0;
    const periodNetProfit = round2(netRev - periodProdCost);
    const profitMarginPct = (it.period_revenue || 0) > 0 ? round2((periodNetProfit * 100) / it.period_revenue) : 0;

    if (nextHasCost) {
      costedListings++;
      if ((it.period_units || 0) > 0) {
        costedUnits += it.period_units;
        totalProductCost += periodProdCost;
      }
    }

    const updated: HubListingMetric = {
      ...it,
      unit_cost: nextUnitCost,
      has_product_cost: nextHasCost,
      period_marketplace_costs: mpCosts,
      period_net_revenue: netRev,
      period_product_cost: periodProdCost,
      period_net_profit: periodNetProfit,
      profit_margin_pct: profitMarginPct,
    };
    updatedById.set(updated.id, updated);
    return updated;
  });

  const nextTop = (source.top_performers || []).map((it) => updatedById.get(it.id) || it);
  const nextAttn = (source.needs_attention || []).map((it) => updatedById.get(it.id) || it);

  const s = source.sales;
  const gross = s.gross_revenue || 0;
  const mpCosts =
    s.total_marketplace_costs ?? round2((s.total_sale_fees || 0) + (s.total_shipping_cost || 0) + (s.total_discounts || 0));
  const netRev = s.net_revenue ?? round2(gross - mpCosts);
  const prodCost = round2(totalProductCost);
  const adsCost = s.total_ads_cost || 0;
  const fixedPeriod = s.fixed_costs_period || 0;
  const contributionProfit = round2(netRev - prodCost);
  const netProfit = round2(netRev - prodCost - adsCost - fixedPeriod);
  const netMarginPct = gross > 0 ? round2((netProfit * 100) / gross) : 0;
  const costCoveragePct = (s.units_sold || 0) > 0 ? round2((costedUnits * 100) / s.units_sold) : 0;

  return {
    ...source,
    items: nextItems,
    top_performers: nextTop,
    needs_attention: nextAttn,
    catalog: {
      ...source.catalog,
      costed_listings_count: costedListings,
    },
    sales: {
      ...s,
      total_product_cost: prodCost,
      contribution_profit: contributionProfit,
      net_profit: netProfit,
      net_margin_pct: netMarginPct,
      costed_units: costedUnits,
      cost_coverage_pct: costCoveragePct,
    },
  };
}
