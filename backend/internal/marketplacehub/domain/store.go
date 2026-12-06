package domain

import "context"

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
