export type HubMarketplaceID = 'mercadolivre' | 'shopee' | 'amazon';
export type HubReportChannelID = 'mercadolivre' | 'shopee' | 'amazon' | 'all';

export interface HubMarketplaceInfo {
  id: HubMarketplaceID;
  name: string;
  status: string;
  configured: boolean;
  authenticated: boolean;
  seller_id?: string;
  seller_name?: string;
  capabilities: string[];
}

export interface HubListingTemplate {
  id: string;
  marketplace: HubMarketplaceID;
  account_key: string;
  name: string;
  source_url?: string;
  source_item_id?: string;
  source_user_product_id?: string;
  category_id?: string;
  model_type?: string;
  description?: string;
  sanitized_payload: Record<string, any>;
  metadata?: Record<string, any>;
  created_at: string;
  updated_at: string;
}

export interface HubPictureInput {
  id?: string;
  source?: string;
}

export interface HubAttributeInput {
  id: string;
  value_id?: string;
  value_name?: string;
}

export interface HubSaleTermInput {
  id: string;
  value_id?: string;
  value_name?: string;
}

export interface HubVariationInput {
  name: string;
  sku?: string;
  price?: number;
  stock?: number;
  image_id?: string;
  image_source?: string;
}

export interface HubImportReferenceRequest {
  marketplace: HubMarketplaceID;
  name?: string;
  reference: string;
}

export interface HubImportRawJSONRequest {
  marketplace: HubMarketplaceID;
  name?: string;
  description?: string;
  source_url?: string;
  force_user_products?: boolean;
  raw_listing_json: Record<string, any>;
  raw_user_product_json?: Record<string, any>;
}

export interface HubPublishProductRequest {
  marketplace?: HubMarketplaceID;
  template_id: string;
  title?: string;
  family_name?: string;
  category_id?: string;
  price?: number;
  available_quantity?: number;
  listing_type_id?: string;
  condition?: string;
  sku?: string;
  gtin?: string;
  description?: string;
  item_status?: 'NORMAL' | 'UNLIST' | string;
  variation_tier_name?: string;
  variations?: HubVariationInput[];
  pictures?: HubPictureInput[];
  attributes?: HubAttributeInput[];
  sale_terms?: HubSaleTermInput[];
  extra_fields?: Record<string, any>;
  skip_remote_validate?: boolean;
  allow_reuse_template_pictures?: boolean;
  allow_reuse_template_gtin?: boolean;
}

export interface HubComplianceIssue {
  severity: 'error' | 'warning' | string;
  rule: string;
  field: string;
  message: string;
}

export interface HubComplianceReport {
  passed: boolean;
  errors?: HubComplianceIssue[];
  warnings?: HubComplianceIssue[];
}

export interface HubPreparedListing {
  marketplace: HubMarketplaceID;
  template_id: string;
  model_type?: string;
  payload: Record<string, any>;
  description?: string;
  compliance: HubComplianceReport;
}

export interface HubValidationResult {
  valid: boolean;
  marketplace: HubMarketplaceID;
  template_id: string;
  payload: Record<string, any>;
  description?: string;
  compliance: HubComplianceReport;
  remote_checked: boolean;
  remote_valid: boolean;
  remote_status_code?: number;
  remote_response?: any;
}

export interface HubPublishResult {
  log_id: string;
  marketplace: HubMarketplaceID;
  template_id: string;
  published: boolean;
  external_item_id?: string;
  user_product_id?: string;
  permalink?: string;
  description_applied: boolean;
  description_error?: string;
  variations_applied?: boolean;
  variations_count?: number;
  variations_error?: string;
  compliance: HubComplianceReport;
  payload_sent: Record<string, any>;
  raw_response?: any;
}

export interface HubPublishLog {
  id: string;
  marketplace: HubMarketplaceID;
  account_key: string;
  template_id: string;
  action: 'validate' | 'publish' | string;
  status: 'success' | 'failed' | 'blocked_compliance' | string;
  external_item_id?: string;
  permalink?: string;
  error_message?: string;
  created_at: string;
}

export interface HubSellerProfileMetrics {
  user_id: string;
  nickname: string;
  site_id: string;
  permalink?: string;
  user_product_seller: boolean;
  reputation_level_id?: string;
  reputation_label: string;
  power_seller_status?: string;
  protected?: boolean;
  historic_completed: number;
  historic_canceled: number;
  historic_total: number;
  rating_positive: number;
  rating_neutral: number;
  rating_negative: number;
  sales_period?: string;
  sales_completed: number;
  claims_rate: number;
  claims_count: number;
  delayed_handling_rate: number;
  delayed_handling_count: number;
  cancellations_rate: number;
  cancellations_count: number;
  penalty_points?: number;
  chat_response_rate_pct?: number;
  shop_rating?: number;
}

export interface HubDailyVisitsPoint {
  date: string;
  visits: number;
}

export interface HubTrafficMetrics {
  total_visits: number;
  avg_daily_visits: number;
  series_label?: string;
  daily_series?: HubDailyVisitsPoint[];
}

export interface HubSalesMetrics {
  period_orders: number;
  paid_orders: number;
  canceled_orders: number;
  units_sold: number;
  gross_revenue: number;
  total_sale_fees: number;
  total_shipping_cost?: number;
  total_discounts?: number;
  total_marketplace_costs?: number;
  fee_share_pct: number;
  marketplace_cost_pct?: number;
  net_revenue?: number;
  net_revenue_pct?: number;
  total_product_cost?: number;
  total_ads_cost?: number;
  tacos_pct?: number;
  fixed_costs_monthly?: number;
  fixed_costs_period?: number;
  contribution_profit?: number;
  net_profit?: number;
  net_margin_pct?: number;
  costed_units?: number;
  cost_coverage_pct?: number;
  avg_ticket: number;
  revenue_per_visit?: number;
  currency_id: string;
  conversion_rate_pct: number;
  data_source?: string;
}

export interface HubQuestionsMetrics {
  total_recent: number;
  unanswered_count: number;
  answered_sample: number;
  avg_response_minutes: number;
  median_response_minutes: number;
  unanswered_oldest_hours: number;
  top_unanswered_items?: Array<{ item_id: string; title?: string; count: number }>;
}

export interface HubCatalogSummary {
  total_items: number;
  active_items: number;
  paused_items: number;
  under_review_items: number;
  closed_items: number;
  analyzed_items: number;
  missing_gtin_count: number;
  unhealthy_exposure_count: number;
  warning_exposure_count: number;
  free_shipping_count: number;
  fulfillment_count: number;
  flex_count: number;
  catalog_listing_count: number;
  classic_count: number;
  premium_count: number;
  low_stock_count: number;
  out_of_stock_active_count: number;
  low_picture_count: number;
  quality_evaluated_count: number;
  avg_quality_score: number;
  quality_basic_count: number;
  quality_satisfactory_count: number;
  quality_professional_count: number;
  total_stock_units?: number;
  inventory_retail_value?: number;
  costed_listings_count?: number;
  historic_units_sold?: number;
}

export interface HubListingMetric {
  id: string;
  marketplace?: HubMarketplaceID;
  user_product_id?: string;
  seller_sku?: string;
  title: string;
  status: string;
  category_id?: string;
  permalink?: string;
  listing_type_id?: string;
  logistic_type?: string;
  free_shipping: boolean;
  catalog_listing: boolean;
  price: number;
  regular_price?: number;
  promo_price?: number;
  promo_discount_pct?: number;
  active_promotion_type?: string;
  estimated_unit_fee?: number;
  estimated_fee_pct?: number;
  estimated_unit_net?: number;
  review_average?: number;
  review_count?: number;
  ad_spend?: number;
  ad_revenue?: number;
  ad_clicks?: number;
  ad_impressions?: number;
  ad_acos?: number;
  ad_status?: string;
  currency_id?: string;
  available_quantity: number;
  sold_quantity: number;
  picture_count: number;
  has_gtin: boolean;
  likes?: number;
  rating_star?: number;
  comment_count?: number;
  health_gauge?: string;
  period_visits: number;
  period_orders: number;
  period_units: number;
  period_revenue: number;
  period_sale_fees?: number;
  period_shipping_cost?: number;
  period_discounts?: number;
  period_marketplace_costs?: number;
  period_net_revenue?: number;
  unit_cost?: number;
  has_product_cost?: boolean;
  period_product_cost?: number;
  period_net_profit?: number;
  profit_margin_pct?: number;
  conversion_rate_pct: number;
  quality_score?: number;
  quality_level?: string;
  pending_actions?: string[];
  purchase_exp_color?: string;
  purchase_exp_score?: number;
  purchase_exp_problem?: string;
  purchase_exp_remedy?: string;
  attention_reasons?: string[];
}

export interface HubImprovementRecommendation {
  priority: 'critica' | 'alta' | 'media' | 'oportunidade' | string;
  category: string;
  title: string;
  evidence: string;
  impact: string;
  action_steps: string[];
  affected_items?: string[];
}

export interface HubBillingChargeGroup {
  label: string;
  type?: string;
  amount: number;
}

export interface HubBillingPeriodSummary {
  key: string;
  date_from?: string;
  date_to?: string;
  status?: string;
  expiration_date?: string;
  total_charges: number;
  sale_fees: number;
  shipping_charges: number;
  ads_charges: number;
  other_charges: number;
  bonuses: number;
  total_paid: number;
  total_debt: number;
  documents_count: number;
  charge_breakdown?: HubBillingChargeGroup[];
}

export interface HubBillingSummaryMetrics {
  currency_id?: string;
  total_charges: number;
  sale_fees: number;
  shipping_charges: number;
  ads_charges: number;
  other_charges: number;
  bonuses: number;
  total_paid: number;
  total_debt: number;
  documents_count: number;
  periods?: HubBillingPeriodSummary[];
}

export interface HubAdCampaignMetric {
  id: number;
  name: string;
  status: string;
  strategy?: string;
  budget: number;
  acos_target?: number;
  spend: number;
  revenue: number;
  impressions: number;
  clicks: number;
  ctr_pct: number;
  cpc: number;
  acos_pct: number;
  roas: number;
  units: number;
}

export interface HubAdvertisingMetrics {
  enabled: boolean;
  advertiser_id?: number;
  advertiser_name?: string;
  currency_id?: string;
  note?: string;
  total_spend: number;
  total_revenue: number;
  direct_revenue: number;
  indirect_revenue: number;
  impressions: number;
  clicks: number;
  ctr_pct: number;
  cpc: number;
  acos_pct: number;
  roas: number;
  cvr_pct: number;
  attributed_units: number;
  active_campaigns: number;
  campaigns?: HubAdCampaignMetric[];
}

export interface HubPromotionCampaignMetric {
  id: string;
  name: string;
  type: string;
  status: string;
  start_date?: string;
  finish_date?: string;
  deadline_date?: string;
  meli_percent?: number;
  seller_percent?: number;
}

export interface HubPromotionsMetrics {
  active_count: number;
  candidate_count: number;
  discounted_items_count: number;
  campaigns?: HubPromotionCampaignMetric[];
}

export interface HubClaimMetric {
  id: number;
  status: string;
  stage?: string;
  type?: string;
  reason_id?: string;
  reason_detail?: string;
  resource_id?: string;
  date_created?: string;
  last_updated?: string;
}

export interface HubUnreadMessagePack {
  resource: string;
  pack_id?: string;
  count: number;
}

export interface HubProductReviewHighlight {
  item_id: string;
  item_title?: string;
  channel?: HubMarketplaceID;
  rate: number;
  title?: string;
  content?: string;
  buyer_name?: string;
  order_id?: string;
  variation?: string;
  seller_reply?: string;
  media_urls?: string[];
  date_created?: string;
}

export interface HubPostSaleMetrics {
  open_claims_count: number;
  recent_claims_count: number;
  unread_messages_count: number;
  unread_conversations_count: number;
  reviewed_items_count: number;
  total_reviews_count: number;
  avg_store_rating: number;
  claims?: HubClaimMetric[];
  unread_packs?: HubUnreadMessagePack[];
  recent_reviews?: HubProductReviewHighlight[];
}

export interface HubTrendKeywordMetric {
  keyword: string;
  url?: string;
  group?: string;
}

export interface HubCategoryHighlightMetric {
  position: number;
  id: string;
  type: string;
  title?: string;
  price?: number;
  permalink?: string;
}

export interface HubMarketIntelligenceMetrics {
  site_id?: string;
  primary_category_id?: string;
  primary_category_name?: string;
  category_item_share?: number;
  trends?: HubTrendKeywordMetric[];
  best_sellers?: HubCategoryHighlightMetric[];
}

export interface HubStoreMetricsDateRange {
  dateFrom?: string;
  dateTo?: string;
}

export interface HubStoreMetricsReport {
  marketplace: HubMarketplaceID | 'all';
  account_key: string;
  generated_at: string;
  period_days: number;
  date_from?: string;
  date_to?: string;
  seller: HubSellerProfileMetrics;
  traffic: HubTrafficMetrics;
  sales: HubSalesMetrics;
  questions: HubQuestionsMetrics;
  catalog: HubCatalogSummary;
  top_performers?: HubListingMetric[];
  needs_attention?: HubListingMetric[];
  items?: HubListingMetric[];
  recommendations?: HubImprovementRecommendation[];
  billing_summary?: HubBillingSummaryMetrics;
  advertising?: HubAdvertisingMetrics;
  promotions?: HubPromotionsMetrics;
  post_sale?: HubPostSaleMetrics;
  market_intel?: HubMarketIntelligenceMetrics;
  warnings?: string[];
}

export interface ShopeeBoostedItem {
  item_id: number;
  title?: string;
  cooldown_second: number;
  sales?: number;
  views?: number;
}

export interface ShopeeBoostFailure {
  item_id: number;
  title?: string;
  failed_reason: string;
  error_code?: string;
}

export interface ShopeeBoostCandidate {
  item_id: number;
  title: string;
  sku?: string;
  sales: number;
  views: number;
  likes: number;
  stock: number;
  boosted: boolean;
  cooldown_second: number;
}

export interface ShopeeAutoBoostResult {
  executed_at: string;
  status: 'boosted' | 'partial' | 'cooldown' | 'no_eligible_items' | string;
  message: string;
  active_slots: number;
  max_slots: number;
  next_available_in_sec: number;
  boosted_now?: ShopeeBoostedItem[];
  currently_boosted?: ShopeeBoostedItem[];
  failures?: ShopeeBoostFailure[];
  candidates?: ShopeeBoostCandidate[];
}

export interface ShopeeAutoBoostConfig {
  enabled: boolean;
  mode: 'top_sales' | 'manual';
  max_items: number;
  pinned_item_ids: number[];
  last_run_at?: string;
  last_status: string;
  last_message: string;
  next_eligible_at?: string;
  last_result?: ShopeeAutoBoostResult | null;
}

export interface ShopeeAutoBoostStatusResponse {
  config: ShopeeAutoBoostConfig;
  currently_boosted: ShopeeBoostedItem[] | null;
  candidates: ShopeeBoostCandidate[] | null;
  live_warning?: string;
  cron_configured: boolean;
  max_slots: number;
}
