package domain

import (
	"fmt"
	"strings"
	"time"
)

// StoreMetricsOptions configures how store-level metrics are gathered for a marketplace account.
type StoreMetricsOptions struct {
	AccountKey string `json:"account_key,omitempty"`
	Days       int    `json:"days,omitempty"`      // Analysis window in days (1..150, default 30)
	DateFrom   string `json:"date_from,omitempty"` // Optional inclusive start date YYYY-MM-DD (BRT)
	DateTo     string `json:"date_to,omitempty"`   // Optional inclusive end date YYYY-MM-DD (BRT)
	MaxItems   int    `json:"max_items,omitempty"` // Max active listings to enrich in detail (1..200, default 50)
}

// MetricsDateRange represents the resolved UTC time boundaries and inclusive BRT calendar dates
// for a store metrics query.
type MetricsDateRange struct {
	From     time.Time
	To       time.Time
	Days     int
	DateFrom string
	DateTo   string
	IsCustom bool
}

var metricsBRTLoc = time.FixedZone("BRT", -3*3600)

// ResolveMetricsDateRange resolves either a custom inclusive calendar date window (date_from..date_to
// in America/Sao_Paulo BRT) or a rolling last-N-days window, clamping to 1..maxDays.
func ResolveMetricsDateRange(now time.Time, days int, dateFromRaw, dateToRaw string, maxDays int) (MetricsDateRange, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nowUTC := now.UTC()
	nowBRT := nowUTC.In(metricsBRTLoc)
	todayBRT := time.Date(nowBRT.Year(), nowBRT.Month(), nowBRT.Day(), 0, 0, 0, 0, metricsBRTLoc)

	if maxDays <= 0 {
		maxDays = 150
	}
	if days <= 0 {
		days = 30
	}
	if days > maxDays {
		days = maxDays
	}

	rawFrom := strings.TrimSpace(dateFromRaw)
	rawTo := strings.TrimSpace(dateToRaw)
	if rawFrom == "" && rawTo == "" {
		from := nowUTC.AddDate(0, 0, -days)
		return MetricsDateRange{
			From:     from,
			To:       nowUTC,
			Days:     days,
			DateFrom: from.In(metricsBRTLoc).Format("2006-01-02"),
			DateTo:   nowBRT.Format("2006-01-02"),
			IsCustom: false,
		}, nil
	}

	var toDay time.Time
	if rawTo != "" {
		parsed, err := time.ParseInLocation("2006-01-02", rawTo, metricsBRTLoc)
		if err != nil {
			return MetricsDateRange{}, NewBadRequest("INVALID_DATE_TO", "Data final inválida. Use o formato YYYY-MM-DD.", nil)
		}
		toDay = parsed
	} else {
		toDay = todayBRT
	}

	var fromDay time.Time
	if rawFrom != "" {
		parsed, err := time.ParseInLocation("2006-01-02", rawFrom, metricsBRTLoc)
		if err != nil {
			return MetricsDateRange{}, NewBadRequest("INVALID_DATE_FROM", "Data inicial inválida. Use o formato YYYY-MM-DD.", nil)
		}
		fromDay = parsed
	} else {
		fromDay = toDay.AddDate(0, 0, -(days - 1))
	}

	if fromDay.After(toDay) {
		return MetricsDateRange{}, NewBadRequest("INVALID_DATE_RANGE", "A data inicial não pode ser posterior à data final.", nil)
	}
	if fromDay.After(todayBRT) {
		return MetricsDateRange{}, NewBadRequest("INVALID_DATE_RANGE", "A data inicial não pode estar no futuro.", nil)
	}
	if toDay.After(todayBRT) {
		toDay = todayBRT
	}

	spanDays := int(toDay.Sub(fromDay).Hours()/24) + 1
	if spanDays < 1 {
		spanDays = 1
	}
	if spanDays > maxDays {
		return MetricsDateRange{}, NewBadRequest(
			"DATE_RANGE_TOO_LARGE",
			fmt.Sprintf("O intervalo personalizado suporta até %d dias (período solicitado: %d dias).", maxDays, spanDays),
			nil,
		)
	}

	fromUTC := time.Date(fromDay.Year(), fromDay.Month(), fromDay.Day(), 0, 0, 0, 0, metricsBRTLoc).UTC()
	toEndUTC := time.Date(toDay.Year(), toDay.Month(), toDay.Day(), 23, 59, 59, 999000000, metricsBRTLoc).UTC()
	if toEndUTC.After(nowUTC) {
		toEndUTC = nowUTC
	}

	return MetricsDateRange{
		From:     fromUTC,
		To:       toEndUTC,
		Days:     spanDays,
		DateFrom: fromDay.Format("2006-01-02"),
		DateTo:   toDay.Format("2006-01-02"),
		IsCustom: true,
	}, nil
}

// StoreMetricsReport aggregates store reputation, traffic, sales, questions, catalog health,
// per-listing metrics, and prioritized improvement recommendations.
type StoreMetricsReport struct {
	Marketplace     MarketplaceID               `json:"marketplace"`
	AccountKey      string                      `json:"account_key"`
	GeneratedAt     time.Time                   `json:"generated_at"`
	PeriodDays      int                         `json:"period_days"`
	DateFrom        string                      `json:"date_from,omitempty"`
	DateTo          string                      `json:"date_to,omitempty"`
	Seller          SellerProfileMetrics        `json:"seller"`
	Traffic         TrafficMetrics              `json:"traffic"`
	Sales           SalesMetrics                `json:"sales"`
	Questions       QuestionsMetrics            `json:"questions"`
	Catalog         CatalogSummary              `json:"catalog"`
	TopPerformers   []ListingMetric             `json:"top_performers,omitempty"`
	NeedsAttention  []ListingMetric             `json:"needs_attention,omitempty"`
	Items           []ListingMetric             `json:"items,omitempty"`
	Recommendations []ImprovementRecommendation `json:"recommendations,omitempty"`
	BillingSummary  *BillingSummaryMetrics      `json:"billing_summary,omitempty"`
	Advertising     *AdvertisingMetrics         `json:"advertising,omitempty"`
	Promotions      *PromotionsMetrics          `json:"promotions,omitempty"`
	PostSale        *PostSaleMetrics            `json:"post_sale,omitempty"`
	MarketIntel     *MarketIntelligenceMetrics  `json:"market_intel,omitempty"`
	Warnings        []string                    `json:"warnings,omitempty"`
}

// SellerProfileMetrics captures account identity and Mercado Livre seller reputation metrics.
type SellerProfileMetrics struct {
	UserID            string `json:"user_id"`
	Nickname          string `json:"nickname"`
	SiteID            string `json:"site_id"`
	Permalink         string `json:"permalink,omitempty"`
	UserProductSeller bool   `json:"user_product_seller"`

	ReputationLevelID string `json:"reputation_level_id,omitempty"`
	ReputationLabel   string `json:"reputation_label"`
	PowerSellerStatus string `json:"power_seller_status,omitempty"`
	Protected         bool   `json:"protected,omitempty"`
	RealLevelID       string `json:"real_level_id,omitempty"`
	ProtectionEndDate string `json:"protection_end_date,omitempty"`

	HistoricCompleted int     `json:"historic_completed"`
	HistoricCanceled  int     `json:"historic_canceled"`
	HistoricTotal     int     `json:"historic_total"`
	RatingPositive    float64 `json:"rating_positive"`
	RatingNeutral     float64 `json:"rating_neutral"`
	RatingNegative    float64 `json:"rating_negative"`

	SalesPeriod            string  `json:"sales_period,omitempty"`
	SalesCompleted         int     `json:"sales_completed"`
	ClaimsRate             float64 `json:"claims_rate"`
	ClaimsCount            int     `json:"claims_count"`
	ClaimsRealRate         float64 `json:"claims_real_rate,omitempty"`
	ClaimsRealCount        int     `json:"claims_real_count,omitempty"`
	DelayedHandlingRate    float64 `json:"delayed_handling_rate"`
	DelayedHandlingCount   int     `json:"delayed_handling_count"`
	DelayedRealRate        float64 `json:"delayed_real_rate,omitempty"`
	DelayedRealCount       int     `json:"delayed_real_count,omitempty"`
	CancellationsRate      float64 `json:"cancellations_rate"`
	CancellationsCount     int     `json:"cancellations_count"`
	CancellationsRealRate  float64 `json:"cancellations_real_rate,omitempty"`
	CancellationsRealCount int     `json:"cancellations_real_count,omitempty"`

	// Shopee-specific Account Health fields (optional, omitempty)
	PenaltyPoints       int     `json:"penalty_points,omitempty"`
	ChatResponseRatePct float64 `json:"chat_response_rate_pct,omitempty"`
	ShopRating          float64 `json:"shop_rating,omitempty"`
}

// TrafficMetrics summarizes store-wide listing visits and daily evolution.
type TrafficMetrics struct {
	TotalVisits    int                `json:"total_visits"`
	AvgDailyVisits float64            `json:"avg_daily_visits"`
	SeriesLabel    string             `json:"series_label,omitempty"` // e.g., "Visitas Diárias" or "Pedidos Diários"
	DailySeries    []DailyVisitsPoint `json:"daily_series,omitempty"`
}

// DailyVisitsPoint is one day in the visits time window.
type DailyVisitsPoint struct {
	Date   string `json:"date"`
	Visits int    `json:"visits"`
}

// SalesMetrics aggregates orders, revenue, marketplace fees/shipping, production costs,
// net revenue/profit, and conversion rate for the analyzed window.
type SalesMetrics struct {
	PeriodOrders          int     `json:"period_orders"`
	PaidOrders            int     `json:"paid_orders"`
	CanceledOrders        int     `json:"canceled_orders"`
	UnitsSold             int     `json:"units_sold"`
	GrossRevenue          float64 `json:"gross_revenue"`
	TotalSaleFees         float64 `json:"total_sale_fees"`
	TotalShippingCost     float64 `json:"total_shipping_cost"`
	TotalDiscounts        float64 `json:"total_discounts"`
	TotalMarketplaceCosts float64 `json:"total_marketplace_costs"`
	FeeSharePct           float64 `json:"fee_share_pct"`
	MarketplaceCostPct    float64 `json:"marketplace_cost_pct"`
	NetRevenue            float64 `json:"net_revenue"`
	NetRevenuePct         float64 `json:"net_revenue_pct"`
	TotalProductCost      float64 `json:"total_product_cost"`
	TotalAdsCost          float64 `json:"total_ads_cost,omitempty"`
	TACOS                 float64 `json:"tacos_pct,omitempty"`
	FixedCostsMonthly     float64 `json:"fixed_costs_monthly"`
	FixedCostsPeriod      float64 `json:"fixed_costs_period"`
	ContributionProfit    float64 `json:"contribution_profit"`
	NetProfit             float64 `json:"net_profit"`
	NetMarginPct          float64 `json:"net_margin_pct"`
	CostedUnits           int     `json:"costed_units"`
	CostCoveragePct       float64 `json:"cost_coverage_pct"`
	AvgTicket             float64 `json:"avg_ticket"`
	RevenuePerVisit       float64 `json:"revenue_per_visit"`
	CurrencyID            string  `json:"currency_id"`
	ConversionRatePct     float64 `json:"conversion_rate_pct"`
	DataSource            string  `json:"data_source,omitempty"`
}

// QuestionsMetrics tracks pre-sale Q&A responsiveness and backlog.
type QuestionsMetrics struct {
	TotalRecent           int                 `json:"total_recent"`
	UnansweredCount       int                 `json:"unanswered_count"`
	AnsweredSample        int                 `json:"answered_sample"`
	AvgResponseMinutes    float64             `json:"avg_response_minutes"`
	MedianResponseMinutes float64             `json:"median_response_minutes"`
	UnansweredOldestHours float64             `json:"unanswered_oldest_hours"`
	TopUnansweredItems    []ItemQuestionCount `json:"top_unanswered_items,omitempty"`
}

// ItemQuestionCount groups unanswered questions by listing.
type ItemQuestionCount struct {
	ItemID string `json:"item_id"`
	Title  string `json:"title,omitempty"`
	Count  int    `json:"count"`
}

// CatalogSummary aggregates portfolio structure, logistics mix, stock risk, and listing quality.
type CatalogSummary struct {
	TotalItems               int     `json:"total_items"`
	ActiveItems              int     `json:"active_items"`
	PausedItems              int     `json:"paused_items"`
	UnderReviewItems         int     `json:"under_review_items"`
	ClosedItems              int     `json:"closed_items"`
	AnalyzedItems            int     `json:"analyzed_items"`
	MissingGTINCount         int     `json:"missing_gtin_count"`
	UnhealthyExposureCount   int     `json:"unhealthy_exposure_count"`
	WarningExposureCount     int     `json:"warning_exposure_count"`
	FreeShippingCount        int     `json:"free_shipping_count"`
	FulfillmentCount         int     `json:"fulfillment_count"`
	FlexCount                int     `json:"flex_count"`
	CatalogListingCount      int     `json:"catalog_listing_count"`
	ClassicCount             int     `json:"classic_count"`
	PremiumCount             int     `json:"premium_count"`
	LowStockCount            int     `json:"low_stock_count"`
	OutOfStockActiveCount    int     `json:"out_of_stock_active_count"`
	LowPictureCount          int     `json:"low_picture_count"`
	QualityEvaluatedCount    int     `json:"quality_evaluated_count"`
	AvgQualityScore          float64 `json:"avg_quality_score"`
	QualityBasicCount        int     `json:"quality_basic_count"`
	QualitySatisfactoryCount int     `json:"quality_satisfactory_count"`
	QualityProfessionalCount int     `json:"quality_professional_count"`
	TotalStockUnits          int     `json:"total_stock_units"`
	InventoryRetailValue     float64 `json:"inventory_retail_value"`
	CostedListingsCount      int     `json:"costed_listings_count"`
	HistoricUnitsSold        int     `json:"historic_units_sold"`
}

// ListingMetric captures performance, quality, traffic, sales, financial margins, and purchase experience for one item.
type ListingMetric struct {
	ID                     string        `json:"id"`
	Marketplace            MarketplaceID `json:"marketplace,omitempty"`
	UserProductID          string        `json:"user_product_id,omitempty"`
	SellerSKU              string        `json:"seller_sku,omitempty"`
	Title                  string        `json:"title"`
	Status                 string        `json:"status"`
	CategoryID             string        `json:"category_id,omitempty"`
	Permalink              string        `json:"permalink,omitempty"`
	ListingTypeID          string        `json:"listing_type_id,omitempty"`
	LogisticType           string        `json:"logistic_type,omitempty"`
	FreeShipping           bool          `json:"free_shipping"`
	CatalogListing         bool          `json:"catalog_listing"`
	CatalogProductID       string        `json:"catalog_product_id,omitempty"`
	Price                  float64       `json:"price"`
	RegularPrice           float64       `json:"regular_price,omitempty"`
	PromoPrice             float64       `json:"promo_price,omitempty"`
	PromoDiscountPct       float64       `json:"promo_discount_pct,omitempty"`
	ActivePromotionType    string        `json:"active_promotion_type,omitempty"`
	EstimatedUnitFee       float64       `json:"estimated_unit_fee,omitempty"`
	EstimatedFeePct        float64       `json:"estimated_fee_pct,omitempty"`
	EstimatedUnitNet       float64       `json:"estimated_unit_net,omitempty"`
	ReviewAverage          float64       `json:"review_average,omitempty"`
	ReviewCount            int           `json:"review_count,omitempty"`
	AdSpend                float64       `json:"ad_spend,omitempty"`
	AdRevenue              float64       `json:"ad_revenue,omitempty"`
	AdClicks               int           `json:"ad_clicks,omitempty"`
	AdImpressions          int           `json:"ad_impressions,omitempty"`
	AdACOS                 float64       `json:"ad_acos,omitempty"`
	AdStatus               string        `json:"ad_status,omitempty"`
	CurrencyID             string        `json:"currency_id,omitempty"`
	AvailableQuantity      int           `json:"available_quantity"`
	SoldQuantity           int           `json:"sold_quantity"`
	PictureCount           int           `json:"picture_count"`
	HasGTIN                bool          `json:"has_gtin"`
	Likes                  int           `json:"likes,omitempty"`
	RatingStar             float64       `json:"rating_star,omitempty"`
	CommentCount           int           `json:"comment_count,omitempty"`
	HealthGauge            string        `json:"health_gauge,omitempty"` // "unhealthy" | "warning" | "healthy"
	PeriodVisits           int           `json:"period_visits"`
	PeriodOrders           int           `json:"period_orders"`
	PeriodUnits            int           `json:"period_units"`
	PeriodRevenue          float64       `json:"period_revenue"`
	PeriodSaleFees         float64       `json:"period_sale_fees"`
	PeriodShippingCost     float64       `json:"period_shipping_cost"`
	PeriodDiscounts        float64       `json:"period_discounts"`
	PeriodMarketplaceCosts float64       `json:"period_marketplace_costs"`
	PeriodNetRevenue       float64       `json:"period_net_revenue"`
	UnitCost               float64       `json:"unit_cost"`
	HasProductCost         bool          `json:"has_product_cost"`
	PeriodProductCost      float64       `json:"period_product_cost"`
	PeriodNetProfit        float64       `json:"period_net_profit"`
	ProfitMarginPct        float64       `json:"profit_margin_pct"`
	ConversionRatePct      float64       `json:"conversion_rate_pct"`
	QualityScore           *float64      `json:"quality_score,omitempty"`
	QualityLevel           string        `json:"quality_level,omitempty"`
	PendingActions         []string      `json:"pending_actions,omitempty"`
	PurchaseExpColor       string        `json:"purchase_exp_color,omitempty"`
	PurchaseExpScore       *int          `json:"purchase_exp_score,omitempty"`
	PurchaseExpProblem     string        `json:"purchase_exp_problem,omitempty"`
	PurchaseExpRemedy      string        `json:"purchase_exp_remedy,omitempty"`
	AttentionReasons       []string      `json:"attention_reasons,omitempty"`
}

// ImprovementRecommendation is a prioritized, data-backed action item for the seller.
type ImprovementRecommendation struct {
	Priority      string   `json:"priority"` // "critica" | "alta" | "media" | "oportunidade"
	Category      string   `json:"category"`
	Title         string   `json:"title"`
	Evidence      string   `json:"evidence"`
	Impact        string   `json:"impact"`
	ActionSteps   []string `json:"action_steps"`
	AffectedItems []string `json:"affected_items,omitempty"`
}

// BillingSummaryMetrics consolidates official Mercado Livre monthly billing statements (DRE).
type BillingSummaryMetrics struct {
	CurrencyID      string                 `json:"currency_id,omitempty"`
	TotalCharges    float64                `json:"total_charges"`
	SaleFees        float64                `json:"sale_fees"`
	ShippingCharges float64                `json:"shipping_charges"`
	AdsCharges      float64                `json:"ads_charges"`
	OtherCharges    float64                `json:"other_charges"`
	Bonuses         float64                `json:"bonuses"`
	TotalPaid       float64                `json:"total_paid"`
	TotalDebt       float64                `json:"total_debt"`
	DocumentsCount  int                    `json:"documents_count"`
	Periods         []BillingPeriodSummary `json:"periods,omitempty"`
}

// BillingPeriodSummary captures one official ML monthly billing period from /billing/integration/periods/key/{KEY}/summary/details.
type BillingPeriodSummary struct {
	Key             string               `json:"key"`
	DateFrom        string               `json:"date_from,omitempty"`
	DateTo          string               `json:"date_to,omitempty"`
	Status          string               `json:"status,omitempty"`
	ExpirationDate  string               `json:"expiration_date,omitempty"`
	TotalCharges    float64              `json:"total_charges"`
	SaleFees        float64              `json:"sale_fees"`
	ShippingCharges float64              `json:"shipping_charges"`
	AdsCharges      float64              `json:"ads_charges"`
	OtherCharges    float64              `json:"other_charges"`
	Bonuses         float64              `json:"bonuses"`
	TotalPaid       float64              `json:"total_paid"`
	TotalDebt       float64              `json:"total_debt"`
	DocumentsCount  int                  `json:"documents_count"`
	ChargeBreakdown []BillingChargeGroup `json:"charge_breakdown,omitempty"`
}

// BillingChargeGroup aggregates one charge label/category inside a billing statement.
type BillingChargeGroup struct {
	Label  string  `json:"label"`
	Type   string  `json:"type,omitempty"`
	Amount float64 `json:"amount"`
}

// AdvertisingMetrics captures Mercado Livre Product Ads performance at store & campaign level.
type AdvertisingMetrics struct {
	Enabled         bool               `json:"enabled"`
	AdvertiserID    int64              `json:"advertiser_id,omitempty"`
	AdvertiserName  string             `json:"advertiser_name,omitempty"`
	CurrencyID      string             `json:"currency_id,omitempty"`
	Note            string             `json:"note,omitempty"`
	TotalSpend      float64            `json:"total_spend"`
	TotalRevenue    float64            `json:"total_revenue"`
	DirectRevenue   float64            `json:"direct_revenue"`
	IndirectRevenue float64            `json:"indirect_revenue"`
	Impressions     int                `json:"impressions"`
	Clicks          int                `json:"clicks"`
	CTR             float64            `json:"ctr_pct"`
	CPC             float64            `json:"cpc"`
	ACOS            float64            `json:"acos_pct"`
	ROAS            float64            `json:"roas"`
	CVR             float64            `json:"cvr_pct"`
	AttributedUnits int                `json:"attributed_units"`
	ActiveCampaigns int                `json:"active_campaigns"`
	Campaigns       []AdCampaignMetric `json:"campaigns,omitempty"`
}

// AdCampaignMetric represents one Product Ads campaign with period KPIs.
type AdCampaignMetric struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	Strategy    string  `json:"strategy,omitempty"`
	Budget      float64 `json:"budget"`
	ACOSTarget  float64 `json:"acos_target,omitempty"`
	Spend       float64 `json:"spend"`
	Revenue     float64 `json:"revenue"`
	Impressions int     `json:"impressions"`
	Clicks      int     `json:"clicks"`
	CTR         float64 `json:"ctr_pct"`
	CPC         float64 `json:"cpc"`
	ACOS        float64 `json:"acos_pct"`
	ROAS        float64 `json:"roas"`
	Units       int     `json:"units"`
}

// PromotionsMetrics captures active/eligible seller promotions and discounted items count.
type PromotionsMetrics struct {
	ActiveCount          int                       `json:"active_count"`
	CandidateCount       int                       `json:"candidate_count"`
	DiscountedItemsCount int                       `json:"discounted_items_count"`
	Campaigns            []PromotionCampaignMetric `json:"campaigns,omitempty"`
}

// PromotionCampaignMetric represents one invitation or active campaign in /seller-promotions/users/{user_id}.
type PromotionCampaignMetric struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Type          string  `json:"type"`
	Status        string  `json:"status"`
	StartDate     string  `json:"start_date,omitempty"`
	FinishDate    string  `json:"finish_date,omitempty"`
	DeadlineDate  string  `json:"deadline_date,omitempty"`
	MeliPercent   float64 `json:"meli_percent,omitempty"`
	SellerPercent float64 `json:"seller_percent,omitempty"`
}

// PostSaleMetrics consolidates claims/mediations, unread post-sale messages, and product buyer reviews.
type PostSaleMetrics struct {
	OpenClaimsCount          int                      `json:"open_claims_count"`
	RecentClaimsCount        int                      `json:"recent_claims_count"`
	UnreadMessagesCount      int                      `json:"unread_messages_count"`
	UnreadConversationsCount int                      `json:"unread_conversations_count"`
	ReviewedItemsCount       int                      `json:"reviewed_items_count"`
	TotalReviewsCount        int                      `json:"total_reviews_count"`
	AvgStoreRating           float64                  `json:"avg_store_rating"`
	Claims                   []ClaimMetric            `json:"claims,omitempty"`
	UnreadPacks              []UnreadMessagePack      `json:"unread_packs,omitempty"`
	RecentReviews            []ProductReviewHighlight `json:"recent_reviews,omitempty"`
}

// ClaimMetric summarizes one post-purchase claim or mediation from /post-purchase/v1/claims/search.
type ClaimMetric struct {
	ID           int64  `json:"id"`
	Status       string `json:"status"`
	Stage        string `json:"stage,omitempty"`
	Type         string `json:"type,omitempty"`
	ReasonID     string `json:"reason_id,omitempty"`
	ReasonDetail string `json:"reason_detail,omitempty"`
	ResourceID   string `json:"resource_id,omitempty"`
	DateCreated  string `json:"date_created,omitempty"`
	LastUpdated  string `json:"last_updated,omitempty"`
}

// UnreadMessagePack represents one buyer conversation pack with unread post-sale messages.
type UnreadMessagePack struct {
	Resource string `json:"resource"`
	PackID   string `json:"pack_id,omitempty"`
	Count    int    `json:"count"`
}

// ProductReviewHighlight captures a recent buyer opinion on one of the store's listings.
type ProductReviewHighlight struct {
	ItemID      string        `json:"item_id"`
	ItemTitle   string        `json:"item_title,omitempty"`
	Channel     MarketplaceID `json:"channel,omitempty"`
	Rate        int           `json:"rate"`
	Title       string        `json:"title,omitempty"`
	Content     string        `json:"content,omitempty"`
	BuyerName   string        `json:"buyer_name,omitempty"`
	OrderID     string        `json:"order_id,omitempty"`
	Variation   string        `json:"variation,omitempty"`
	SellerReply string        `json:"seller_reply,omitempty"`
	MediaURLs   []string      `json:"media_urls,omitempty"`
	DateCreated string        `json:"date_created,omitempty"`
}

// MarketIntelligenceMetrics captures category search trends and top 20 best sellers for the seller's main category.
type MarketIntelligenceMetrics struct {
	SiteID              string                    `json:"site_id,omitempty"`
	PrimaryCategoryID   string                    `json:"primary_category_id,omitempty"`
	PrimaryCategoryName string                    `json:"primary_category_name,omitempty"`
	CategoryItemShare   int                       `json:"category_item_share,omitempty"`
	Trends              []TrendKeywordMetric      `json:"trends,omitempty"`
	BestSellers         []CategoryHighlightMetric `json:"best_sellers,omitempty"`
}

// TrendKeywordMetric is one trending search keyword from /trends/{site_id}/{category_id}.
type TrendKeywordMetric struct {
	Keyword string `json:"keyword"`
	URL     string `json:"url,omitempty"`
	Group   string `json:"group,omitempty"` // "em_alta" | "mais_desejados" | "populares"
}

// CategoryHighlightMetric is one ranked entry from /highlights/{site_id}/category/{category_id}.
type CategoryHighlightMetric struct {
	Position  int     `json:"position"`
	ID        string  `json:"id"`
	Type      string  `json:"type"`
	Title     string  `json:"title,omitempty"`
	Price     float64 `json:"price,omitempty"`
	Permalink string  `json:"permalink,omitempty"`
}
