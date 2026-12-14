package domain

import (
	"context"
	"encoding/json"
	"time"
)

// MarketplaceID identifies each isolated marketplace adapter.
type MarketplaceID string

const (
	MarketplaceMercadoLivre MarketplaceID = "mercadolivre"
	MarketplaceShopee       MarketplaceID = "shopee"
	MarketplaceAmazon       MarketplaceID = "amazon"
	MarketplaceAll          MarketplaceID = "all"
)

// MarketplaceInfo describes an adapter's status and capabilities.
type MarketplaceInfo struct {
	ID            MarketplaceID `json:"id"`
	Name          string        `json:"name"`
	Status        string        `json:"status"` // "active" | "scaffold"
	Configured    bool          `json:"configured"`
	Authenticated bool          `json:"authenticated"`
	SellerID      string        `json:"seller_id,omitempty"`
	SellerName    string        `json:"seller_name,omitempty"`
	Capabilities  []string      `json:"capabilities"`
}

// OAuthToken persists credentials per marketplace/account.
type OAuthToken struct {
	Marketplace  MarketplaceID `json:"marketplace"`
	AccountKey   string        `json:"account_key"`
	AccessToken  string        `json:"-"`
	RefreshToken string        `json:"-"`
	TokenType    string        `json:"token_type"`
	Scope        string        `json:"scope,omitempty"`
	ExpiresAt    time.Time     `json:"expires_at"`
	SellerID     string        `json:"seller_id,omitempty"`
	SellerName   string        `json:"seller_name,omitempty"`
	MetadataJSON string        `json:"-"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

func (t *OAuthToken) IsExpiredOrExpiring(buffer time.Duration) bool {
	if t == nil || t.AccessToken == "" {
		return true
	}
	return time.Now().UTC().Add(buffer).After(t.ExpiresAt)
}

// OAuthState stores short-lived CSRF state and PKCE verifier during OAuth login.
type OAuthState struct {
	State        string
	Marketplace  MarketplaceID
	AccountKey   string
	CodeVerifier string
	ExpiresAt    time.Time
}

// AuthURLResult is returned when initiating an OAuth flow.
type AuthURLResult struct {
	Marketplace MarketplaceID `json:"marketplace"`
	AccountKey  string        `json:"account_key"`
	AuthURL     string        `json:"auth_url"`
	State       string        `json:"state"`
	ExpiresAt   time.Time     `json:"expires_at"`
}

// AuthStatus summarizes whether an account is connected.
type AuthStatus struct {
	Marketplace   MarketplaceID  `json:"marketplace"`
	AccountKey    string         `json:"account_key"`
	Configured    bool           `json:"configured"`
	Authenticated bool           `json:"authenticated"`
	SellerID      string         `json:"seller_id,omitempty"`
	SellerName    string         `json:"seller_name,omitempty"`
	ExpiresAt     *time.Time     `json:"expires_at,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

// ListingTemplate represents a sanitized, reusable template extracted from an existing listing.
type ListingTemplate struct {
	ID                  string          `json:"id"`
	Marketplace         MarketplaceID   `json:"marketplace"`
	AccountKey          string          `json:"account_key"`
	Name                string          `json:"name"`
	SourceURL           string          `json:"source_url,omitempty"`
	SourceItemID        string          `json:"source_item_id,omitempty"`
	SourceUserProductID string          `json:"source_user_product_id,omitempty"`
	CategoryID          string          `json:"category_id,omitempty"`
	ModelType           string          `json:"model_type,omitempty"` // e.g., "user_products" | "legacy"
	Description         string          `json:"description,omitempty"`
	SanitizedPayload    map[string]any  `json:"sanitized_payload"`
	RawSourceJSON       json.RawMessage `json:"raw_source_json,omitempty"`
	Metadata            map[string]any  `json:"metadata,omitempty"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

// PictureInput supports both ML uploaded picture IDs and external public image URLs.
type PictureInput struct {
	ID     string `json:"id,omitempty"`
	Source string `json:"source,omitempty"`
}

// AttributeInput represents a marketplace attribute override.
type AttributeInput struct {
	ID        string `json:"id"`
	ValueID   string `json:"value_id,omitempty"`
	ValueName string `json:"value_name,omitempty"`
}

// SaleTermInput represents a marketplace sale term override (e.g., warranty).
type SaleTermInput struct {
	ID        string `json:"id"`
	ValueID   string `json:"value_id,omitempty"`
	ValueName string `json:"value_name,omitempty"`
}

// VariationInput represents a variation option (e.g., color) attached to a listing
// via marketplace variation APIs such as Shopee POST /api/v2/product/init_tier_variation.
type VariationInput struct {
	Name        string   `json:"name"`
	SKU         string   `json:"sku,omitempty"`
	Price       *float64 `json:"price,omitempty"`
	Stock       *int     `json:"stock,omitempty"`
	ImageID     string   `json:"image_id,omitempty"`
	ImageSource string   `json:"image_source,omitempty"`
}

// ImportFromReferenceRequest imports a live listing by URL or ID as a template.
type ImportFromReferenceRequest struct {
	Marketplace MarketplaceID `json:"marketplace"`
	AccountKey  string        `json:"account_key,omitempty"`
	Name        string        `json:"name"`
	Reference   string        `json:"reference"` // Full URL (e.g. ML seller URL) or item/user_product ID
}

// ImportFromRawJSONRequest creates a reusable template from a raw listing JSON provided offline.
type ImportFromRawJSONRequest struct {
	Marketplace        MarketplaceID   `json:"marketplace"`
	AccountKey         string          `json:"account_key,omitempty"`
	Name               string          `json:"name"`
	Description        string          `json:"description,omitempty"`
	SourceURL          string          `json:"source_url,omitempty"`
	ForceUserProducts  *bool           `json:"force_user_products,omitempty"`
	RawListingJSON     json.RawMessage `json:"raw_listing_json"`
	RawUserProductJSON json.RawMessage `json:"raw_user_product_json,omitempty"`
}

// PublishProductRequest describes a new product to build/validate/publish from a template.
type PublishProductRequest struct {
	Marketplace                MarketplaceID    `json:"marketplace"`
	AccountKey                 string           `json:"account_key,omitempty"`
	TemplateID                 string           `json:"template_id"`
	Title                      string           `json:"title,omitempty"`
	FamilyName                 string           `json:"family_name,omitempty"`
	FamilyID                   any              `json:"family_id,omitempty"`
	CategoryID                 string           `json:"category_id,omitempty"`
	Price                      *float64         `json:"price,omitempty"`
	AvailableQuantity          *int             `json:"available_quantity,omitempty"`
	ListingTypeID              string           `json:"listing_type_id,omitempty"`
	Condition                  string           `json:"condition,omitempty"`
	ItemStatus                 string           `json:"item_status,omitempty"`
	SKU                        string           `json:"sku,omitempty"`
	GTIN                       string           `json:"gtin,omitempty"`
	Description                string           `json:"description,omitempty"`
	Pictures                   []PictureInput   `json:"pictures,omitempty"`
	Attributes                 []AttributeInput `json:"attributes,omitempty"`
	SaleTerms                  []SaleTermInput  `json:"sale_terms,omitempty"`
	VariationTierName          string           `json:"variation_tier_name,omitempty"`
	Variations                 []VariationInput `json:"variations,omitempty"`
	Shipping                   map[string]any   `json:"shipping,omitempty"`
	ExtraFields                map[string]any   `json:"extra_fields,omitempty"`
	SkipRemoteValidate         bool             `json:"skip_remote_validate,omitempty"`
	AllowReuseTemplatePictures bool             `json:"allow_reuse_template_pictures,omitempty"`
	AllowReuseTemplateGTIN     bool             `json:"allow_reuse_template_gtin,omitempty"`
}

// ComplianceIssue describes a guideline violation or warning caught before sending to a marketplace.
type ComplianceIssue struct {
	Severity string `json:"severity"` // "error" | "warning"
	Rule     string `json:"rule"`
	Field    string `json:"field"`
	Message  string `json:"message"`
}

// ComplianceReport aggregates local policy checks.
type ComplianceReport struct {
	Passed   bool              `json:"passed"`
	Errors   []ComplianceIssue `json:"errors,omitempty"`
	Warnings []ComplianceIssue `json:"warnings,omitempty"`
}

// PreparedListing is the final marketplace-specific payload ready for preview/validation/publish.
type PreparedListing struct {
	Marketplace MarketplaceID    `json:"marketplace"`
	TemplateID  string           `json:"template_id"`
	ModelType   string           `json:"model_type,omitempty"`
	Payload     map[string]any   `json:"payload"`
	Description string           `json:"description,omitempty"`
	Compliance  ComplianceReport `json:"compliance"`
}

// ValidationResult combines local compliance checks and upstream marketplace dry-run validation.
type ValidationResult struct {
	Valid            bool             `json:"valid"`
	Marketplace      MarketplaceID    `json:"marketplace"`
	TemplateID       string           `json:"template_id"`
	Payload          map[string]any   `json:"payload"`
	Description      string           `json:"description,omitempty"`
	Compliance       ComplianceReport `json:"compliance"`
	RemoteChecked    bool             `json:"remote_checked"`
	RemoteValid      bool             `json:"remote_valid"`
	RemoteStatusCode int              `json:"remote_status_code,omitempty"`
	RemoteResponse   any              `json:"remote_response,omitempty"`
}

// PublishResult returns the created listing reference and full audit details.
type PublishResult struct {
	LogID              string           `json:"log_id"`
	Marketplace        MarketplaceID    `json:"marketplace"`
	TemplateID         string           `json:"template_id"`
	Published          bool             `json:"published"`
	ExternalItemID     string           `json:"external_item_id,omitempty"`
	UserProductID      string           `json:"user_product_id,omitempty"`
	Permalink          string           `json:"permalink,omitempty"`
	DescriptionApplied bool             `json:"description_applied"`
	DescriptionError   string           `json:"description_error,omitempty"`
	VariationsApplied  bool             `json:"variations_applied,omitempty"`
	VariationsCount    int              `json:"variations_count,omitempty"`
	VariationsError    string           `json:"variations_error,omitempty"`
	Compliance         ComplianceReport `json:"compliance"`
	PayloadSent        map[string]any   `json:"payload_sent"`
	RawResponse        any              `json:"raw_response,omitempty"`
}

// PublishLog persists every validation/publish attempt for traceability.
type PublishLog struct {
	ID             string          `json:"id"`
	Marketplace    MarketplaceID   `json:"marketplace"`
	AccountKey     string          `json:"account_key"`
	TemplateID     string          `json:"template_id"`
	Action         string          `json:"action"` // "validate" | "publish"
	Status         string          `json:"status"` // "success" | "failed" | "blocked_compliance"
	ExternalItemID string          `json:"external_item_id,omitempty"`
	Permalink      string          `json:"permalink,omitempty"`
	RequestJSON    json.RawMessage `json:"request_json,omitempty"`
	ResponseJSON   json.RawMessage `json:"response_json,omitempty"`
	ErrorMessage   string          `json:"error_message,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// MarketplaceProvider defines the uniform contract every marketplace module implements.
type MarketplaceProvider interface {
	ID() MarketplaceID
	Info(ctx context.Context, accountKey string) (MarketplaceInfo, error)

	// Authentication lifecycle
	BuildAuthURL(ctx context.Context, accountKey string) (AuthURLResult, error)
	HandleOAuthCallback(ctx context.Context, code, state string) (AuthStatus, error)
	RefreshAuth(ctx context.Context, accountKey string) (AuthStatus, error)
	AuthStatus(ctx context.Context, accountKey string) (AuthStatus, error)

	// Template extraction & listing lifecycle
	ImportTemplateFromReference(ctx context.Context, req ImportFromReferenceRequest) (ListingTemplate, error)
	ImportTemplateFromRawJSON(ctx context.Context, req ImportFromRawJSONRequest) (ListingTemplate, error)
	PrepareListing(ctx context.Context, tpl ListingTemplate, req PublishProductRequest) (PreparedListing, error)
	ValidateListing(ctx context.Context, tpl ListingTemplate, req PublishProductRequest) (ValidationResult, error)
	PublishListing(ctx context.Context, tpl ListingTemplate, req PublishProductRequest) (PublishResult, error)
}
