package models

import "time"

// MarketplaceListingTemplate persists sanitized reusable listing templates per tenant.
type MarketplaceListingTemplate struct {
	ID                   string    `gorm:"primaryKey;size:64" json:"id"`
	TenantID             uint      `gorm:"not null;index" json:"tenant_id"`
	Marketplace          string    `gorm:"size:40;not null;index" json:"marketplace"`
	AccountKey           string    `gorm:"size:80;not null;default:'default'" json:"account_key"`
	Name                 string    `gorm:"size:255;not null" json:"name"`
	SourceURL            string    `gorm:"type:text" json:"source_url,omitempty"`
	SourceItemID         string    `gorm:"size:120" json:"source_item_id,omitempty"`
	SourceUserProductID  string    `gorm:"size:120" json:"source_user_product_id,omitempty"`
	CategoryID           string    `gorm:"size:120" json:"category_id,omitempty"`
	ModelType            string    `gorm:"size:80" json:"model_type,omitempty"`
	Description          string    `gorm:"type:text" json:"description,omitempty"`
	SanitizedPayloadJSON string    `gorm:"type:text;not null" json:"-"`
	RawSourceJSON        string    `gorm:"type:text" json:"-"`
	MetadataJSON         string    `gorm:"type:text" json:"-"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// MarketplacePublishLog records every dry-run validation and live publish attempt per tenant.
type MarketplacePublishLog struct {
	ID             string    `gorm:"primaryKey;size:64" json:"id"`
	TenantID       uint      `gorm:"not null;index" json:"tenant_id"`
	Marketplace    string    `gorm:"size:40;not null;index" json:"marketplace"`
	AccountKey     string    `gorm:"size:80;not null;default:'default'" json:"account_key"`
	TemplateID     string    `gorm:"size:64;index" json:"template_id"`
	Action         string    `gorm:"size:40;not null" json:"action"`
	Status         string    `gorm:"size:40;not null" json:"status"`
	ExternalItemID string    `gorm:"size:120" json:"external_item_id,omitempty"`
	Permalink      string    `gorm:"type:text" json:"permalink,omitempty"`
	RequestJSON    string    `gorm:"type:text" json:"-"`
	ResponseJSON   string    `gorm:"type:text" json:"-"`
	ErrorMessage   string    `gorm:"type:text" json:"error_message,omitempty"`
	CreatedAt      time.Time `gorm:"index" json:"created_at"`
}
