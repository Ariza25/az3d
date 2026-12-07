export type HubMarketplaceID = 'mercadolivre' | 'shopee' | 'amazon';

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

export interface HubStoreMetricsReport {
  marketplace: HubMarketplaceID;
  account_key: string;
  generated_at: string;
  period_days: number;
  seller: HubSellerProfileMetrics;
  traffic: HubTrafficMetrics;
  sales: HubSalesMetrics;
  questions: HubQuestionsMetrics;
  catalog: HubCatalogSummary;
  top_performers?: HubListingMetric[];
  needs_attention?: HubListingMetric[];
  items?: HubListingMetric[];
  recommendations?: HubImprovementRecommendation[];
  warnings?: string[];
}
