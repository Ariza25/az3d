package domain

import "time"

// StoreMetricsOptions configures how store-level metrics are gathered for a marketplace account.
type StoreMetricsOptions struct {
	AccountKey string `json:"account_key,omitempty"`
	Days       int    `json:"days,omitempty"`      // Analysis window in days (1..150, default 30)
	MaxItems   int    `json:"max_items,omitempty"` // Max active listings to enrich in detail (1..200, default 50)
}

// StoreMetricsReport aggregates store reputation, traffic, sales, questions, catalog health,
// per-listing metrics, and prioritized improvement recommendations.
type StoreMetricsReport struct {
	Marketplace     MarketplaceID               `json:"marketplace"`
	AccountKey      string                      `json:"account_key"`
	GeneratedAt     time.Time                   `json:"generated_at"`
	PeriodDays      int                         `json:"period_days"`
	Seller          SellerProfileMetrics        `json:"seller"`
	Traffic         TrafficMetrics              `json:"traffic"`
	Sales           SalesMetrics                `json:"sales"`
	Questions       QuestionsMetrics            `json:"questions"`
	Catalog         CatalogSummary              `json:"catalog"`
	TopPerformers   []ListingMetric             `json:"top_performers,omitempty"`
	NeedsAttention  []ListingMetric             `json:"needs_attention,omitempty"`
	Items           []ListingMetric             `json:"items,omitempty"`
	Recommendations []ImprovementRecommendation `json:"recommendations,omitempty"`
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
	ID                     string   `json:"id"`
	UserProductID          string   `json:"user_product_id,omitempty"`
	SellerSKU              string   `json:"seller_sku,omitempty"`
	Title                  string   `json:"title"`
	Status                 string   `json:"status"`
	CategoryID             string   `json:"category_id,omitempty"`
	Permalink              string   `json:"permalink,omitempty"`
	ListingTypeID          string   `json:"listing_type_id,omitempty"`
	LogisticType           string   `json:"logistic_type,omitempty"`
	FreeShipping           bool     `json:"free_shipping"`
	CatalogListing         bool     `json:"catalog_listing"`
	Price                  float64  `json:"price"`
	CurrencyID             string   `json:"currency_id,omitempty"`
	AvailableQuantity      int      `json:"available_quantity"`
	SoldQuantity           int      `json:"sold_quantity"`
	PictureCount           int      `json:"picture_count"`
	HasGTIN                bool     `json:"has_gtin"`
	Likes                  int      `json:"likes,omitempty"`
	RatingStar             float64  `json:"rating_star,omitempty"`
	CommentCount           int      `json:"comment_count,omitempty"`
	HealthGauge            string   `json:"health_gauge,omitempty"` // "unhealthy" | "warning" | "healthy"
	PeriodVisits           int      `json:"period_visits"`
	PeriodOrders           int      `json:"period_orders"`
	PeriodUnits            int      `json:"period_units"`
	PeriodRevenue          float64  `json:"period_revenue"`
	PeriodSaleFees         float64  `json:"period_sale_fees"`
	PeriodShippingCost     float64  `json:"period_shipping_cost"`
	PeriodDiscounts        float64  `json:"period_discounts"`
	PeriodMarketplaceCosts float64  `json:"period_marketplace_costs"`
	PeriodNetRevenue       float64  `json:"period_net_revenue"`
	UnitCost               float64  `json:"unit_cost"`
	HasProductCost         bool     `json:"has_product_cost"`
	PeriodProductCost      float64  `json:"period_product_cost"`
	PeriodNetProfit        float64  `json:"period_net_profit"`
	ProfitMarginPct        float64  `json:"profit_margin_pct"`
	ConversionRatePct      float64  `json:"conversion_rate_pct"`
	QualityScore           *float64 `json:"quality_score,omitempty"`
	QualityLevel           string   `json:"quality_level,omitempty"`
	PendingActions         []string `json:"pending_actions,omitempty"`
	PurchaseExpColor       string   `json:"purchase_exp_color,omitempty"`
	PurchaseExpScore       *int     `json:"purchase_exp_score,omitempty"`
	PurchaseExpProblem     string   `json:"purchase_exp_problem,omitempty"`
	PurchaseExpRemedy      string   `json:"purchase_exp_remedy,omitempty"`
	AttentionReasons       []string `json:"attention_reasons,omitempty"`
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
