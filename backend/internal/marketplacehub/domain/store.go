package domain

import (
	"context"
	"time"
)

// BillingCacheStore is an optional Store extension that persists slow/rate-limited
// marketplace billing snapshots (e.g. closed ML monthly billing cycles) across server restarts.
type BillingCacheStore interface {
	GetBillingCache(ctx context.Context, marketplace MarketplaceID, cacheKey string) ([]byte, bool)
	SetBillingCache(ctx context.Context, marketplace MarketplaceID, cacheKey string, payload []byte, ttl time.Duration)
}

// Store abstracts persistence so the API runs seamlessly on PostgreSQL (production)
// or SQLite (local development / bootstrap before DATABASE_URL is configured).
type Store interface {
	Backend() string
	Close() error

	SaveOAuthState(ctx context.Context, st OAuthState) error
	ConsumeOAuthState(ctx context.Context, state string, marketplace MarketplaceID) (*OAuthState, error)

	UpsertOAuthToken(ctx context.Context, tok OAuthToken) error
	GetOAuthToken(ctx context.Context, marketplace MarketplaceID, accountKey string) (*OAuthToken, error)

	SaveTemplate(ctx context.Context, tpl ListingTemplate) error
	GetTemplate(ctx context.Context, id string) (*ListingTemplate, error)
	ListTemplates(ctx context.Context, marketplace MarketplaceID) ([]ListingTemplate, error)
	DeleteTemplate(ctx context.Context, id string) error

	SavePublishLog(ctx context.Context, entry PublishLog) error
	ListPublishLogs(ctx context.Context, marketplace MarketplaceID, limit int) ([]PublishLog, error)
}
