package marketplacehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
	"az3d-backend/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GormTenantStore implements domain.Store backed by AZ3D's multi-tenant Postgres database.
// OAuth tokens are read/written directly against models.MarketplaceAccount (preserving
// encryption via AfterFind/BeforeSave), while templates and publish logs are strictly
// isolated by TenantID from context.
type GormTenantStore struct {
	dbProvider func() *gorm.DB
}

func NewGormTenantStore(dbProvider func() *gorm.DB) *GormTenantStore {
	return &GormTenantStore{dbProvider: dbProvider}
}

func (s *GormTenantStore) db() (*gorm.DB, error) {
	if s == nil || s.dbProvider == nil {
		return nil, domain.NewBadRequest("DB_UNAVAILABLE", "Banco de dados indisponível.", nil)
	}
	db := s.dbProvider()
	if db == nil {
		return nil, domain.NewBadRequest("DB_UNAVAILABLE", "Banco de dados ainda não inicializado.", nil)
	}
	return db, nil
}

func (s *GormTenantStore) Backend() string { return "postgres" }
func (s *GormTenantStore) Close() error    { return nil }

// SaveOAuthState / ConsumeOAuthState are unused when OAuth is handled by AZ3D's MarketplaceHandler,
// but retained to satisfy domain.Store cleanly.
func (s *GormTenantStore) SaveOAuthState(_ context.Context, _ domain.OAuthState) error {
	return nil
}

func (s *GormTenantStore) ConsumeOAuthState(_ context.Context, _ string, _ domain.MarketplaceID) (*domain.OAuthState, error) {
	return nil, domain.NewBadRequest("OAUTH_MANAGED_BY_AZ3D", "Use o fluxo OAuth integrado na aba Marketplaces do AZ3D.", nil)
}

func (s *GormTenantStore) GetOAuthToken(ctx context.Context, marketplace domain.MarketplaceID, accountKey string) (*domain.OAuthToken, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return nil, domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado para consultar credenciais do marketplace.")
	}

	var account models.MarketplaceAccount
	err = db.WithContext(ctx).
		Where("tenant_id = ? AND provider = ?", tenantID, string(marketplace)).
		First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load tenant marketplace account: %w", err)
	}

	// Ensure credentials are decrypted even if hooks weren't triggered in custom queries.
	if strings.TrimSpace(account.AccessToken) == "" && strings.TrimSpace(account.EncryptedCredentials) != "" {
		_ = account.AfterFind(nil)
	}

	if strings.TrimSpace(account.AccessToken) == "" && strings.TrimSpace(account.RefreshToken) == "" {
		return nil, nil
	}

	expiresAt := time.Time{}
	if account.TokenExpiresAt != nil {
		expiresAt = account.TokenExpiresAt.UTC()
	} else if strings.TrimSpace(account.AccessToken) != "" && strings.TrimSpace(account.RefreshToken) == "" {
		// Static/manual access token without expiry or refresh token: treat as valid so caller uses it.
		expiresAt = time.Now().UTC().Add(1 * time.Hour)
	}

	sellerID := strings.TrimSpace(account.SellerID)
	if marketplace == domain.MarketplaceShopee && strings.TrimSpace(account.ShopID) != "" {
		sellerID = strings.TrimSpace(account.ShopID)
	}

	if accountKey == "" {
		accountKey = fmt.Sprintf("tenant_%d", tenantID)
	}

	return &domain.OAuthToken{
		Marketplace:  marketplace,
		AccountKey:   accountKey,
		AccessToken:  strings.TrimSpace(account.AccessToken),
		RefreshToken: strings.TrimSpace(account.RefreshToken),
		TokenType:    "bearer",
		ExpiresAt:    expiresAt,
		SellerID:     sellerID,
		SellerName:   strings.TrimSpace(account.AccountName),
		UpdatedAt:    account.UpdatedAt.UTC(),
	}, nil
}

func (s *GormTenantStore) UpsertOAuthToken(ctx context.Context, tok domain.OAuthToken) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado para atualizar token do marketplace.")
	}

	var account models.MarketplaceAccount
	err = db.WithContext(ctx).
		Where("tenant_id = ? AND provider = ?", tenantID, string(tok.Marketplace)).
		First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		account = models.MarketplaceAccount{
			TenantID:    tenantID,
			Provider:    string(tok.Marketplace),
			AccountName: tok.SellerName,
			IsActive:    true,
			SyncCatalog: true,
			SyncOrders:  true,
			SyncStock:   true,
		}
	} else if err != nil {
		return fmt.Errorf("lookup tenant marketplace account: %w", err)
	}

	if strings.TrimSpace(tok.AccessToken) != "" {
		account.AccessToken = strings.TrimSpace(tok.AccessToken)
	}
	if strings.TrimSpace(tok.RefreshToken) != "" {
		account.RefreshToken = strings.TrimSpace(tok.RefreshToken)
	}
	if !tok.ExpiresAt.IsZero() {
		exp := tok.ExpiresAt.UTC()
		account.TokenExpiresAt = &exp
	}
	if strings.TrimSpace(tok.SellerID) != "" {
		if tok.Marketplace == domain.MarketplaceShopee {
			account.ShopID = strings.TrimSpace(tok.SellerID)
		}
		account.SellerID = strings.TrimSpace(tok.SellerID)
	}
	if strings.TrimSpace(tok.SellerName) != "" && strings.TrimSpace(account.AccountName) == "" {
		account.AccountName = strings.TrimSpace(tok.SellerName)
	}
	account.IsConnected = true
	account.SyncStatus = "connected"
	account.LastError = ""

	return db.WithContext(ctx).Save(&account).Error
}

func (s *GormTenantStore) SaveTemplate(ctx context.Context, tpl domain.ListingTemplate) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado para salvar template.")
	}

	payloadBytes, err := json.Marshal(tpl.SanitizedPayload)
	if err != nil {
		return fmt.Errorf("marshal sanitized payload: %w", err)
	}
	metaBytes, err := json.Marshal(tpl.Metadata)
	if err != nil {
		return fmt.Errorf("marshal template metadata: %w", err)
	}

	now := time.Now().UTC()
	if tpl.AccountKey == "" {
		tpl.AccountKey = fmt.Sprintf("tenant_%d", tenantID)
	}
	rec := models.MarketplaceListingTemplate{
		ID:                   tpl.ID,
		TenantID:             tenantID,
		Marketplace:          string(tpl.Marketplace),
		AccountKey:           tpl.AccountKey,
		Name:                 tpl.Name,
		SourceURL:            tpl.SourceURL,
		SourceItemID:         tpl.SourceItemID,
		SourceUserProductID:  tpl.SourceUserProductID,
		CategoryID:           tpl.CategoryID,
		ModelType:            tpl.ModelType,
		Description:          tpl.Description,
		SanitizedPayloadJSON: string(payloadBytes),
		RawSourceJSON:        string(tpl.RawSourceJSON),
		MetadataJSON:         string(metaBytes),
		CreatedAt:            now,
		UpdatedAt:            now,
	}

	return db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"name", "source_url", "source_item_id", "source_user_product_id",
			"category_id", "model_type", "description", "sanitized_payload_json",
			"raw_source_json", "metadata_json", "updated_at",
		}),
	}).Create(&rec).Error
}

func (s *GormTenantStore) GetTemplate(ctx context.Context, id string) (*domain.ListingTemplate, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return nil, domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado.")
	}

	var rec models.MarketplaceListingTemplate
	err = db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", strings.TrimSpace(id), tenantID).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.NewNotFound("TEMPLATE_NOT_FOUND", fmt.Sprintf("Template '%s' não encontrado para esta loja.", id))
	}
	if err != nil {
		return nil, err
	}
	tpl := templateModelToDomain(rec)
	return &tpl, nil
}

func (s *GormTenantStore) ListTemplates(ctx context.Context, marketplace domain.MarketplaceID) ([]domain.ListingTemplate, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return nil, domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado.")
	}

	query := db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(string(marketplace)) != "" {
		query = query.Where("marketplace = ?", strings.TrimSpace(string(marketplace)))
	}

	var recs []models.MarketplaceListingTemplate
	if err := query.Order("updated_at DESC").Find(&recs).Error; err != nil {
		return nil, err
	}
	out := make([]domain.ListingTemplate, 0, len(recs))
	for _, r := range recs {
		out = append(out, templateModelToDomain(r))
	}
	return out, nil
}

func (s *GormTenantStore) DeleteTemplate(ctx context.Context, id string) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado.")
	}

	res := db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", strings.TrimSpace(id), tenantID).
		Delete(&models.MarketplaceListingTemplate{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domain.NewNotFound("TEMPLATE_NOT_FOUND", fmt.Sprintf("Template '%s' não encontrado para remoção.", id))
	}
	return nil
}

func (s *GormTenantStore) SavePublishLog(ctx context.Context, entry domain.PublishLog) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado.")
	}
	if entry.AccountKey == "" {
		entry.AccountKey = fmt.Sprintf("tenant_%d", tenantID)
	}
	rec := models.MarketplacePublishLog{
		ID:             entry.ID,
		TenantID:       tenantID,
		Marketplace:    string(entry.Marketplace),
		AccountKey:     entry.AccountKey,
		TemplateID:     entry.TemplateID,
		Action:         entry.Action,
		Status:         entry.Status,
		ExternalItemID: entry.ExternalItemID,
		Permalink:      entry.Permalink,
		RequestJSON:    string(entry.RequestJSON),
		ResponseJSON:   string(entry.ResponseJSON),
		ErrorMessage:   entry.ErrorMessage,
		CreatedAt:      time.Now().UTC(),
	}
	return db.WithContext(ctx).Create(&rec).Error
}

func (s *GormTenantStore) ListPublishLogs(ctx context.Context, marketplace domain.MarketplaceID, limit int) ([]domain.PublishLog, error) {
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 {
		return nil, domain.NewUnauthorized("MISSING_TENANT", "Tenant não identificado.")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	query := db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(string(marketplace)) != "" {
		query = query.Where("marketplace = ?", strings.TrimSpace(string(marketplace)))
	}

	var recs []models.MarketplacePublishLog
	if err := query.Order("created_at DESC").Limit(limit).Find(&recs).Error; err != nil {
		return nil, err
	}
	out := make([]domain.PublishLog, 0, len(recs))
	for _, r := range recs {
		out = append(out, domain.PublishLog{
			ID:             r.ID,
			Marketplace:    domain.MarketplaceID(r.Marketplace),
			AccountKey:     r.AccountKey,
			TemplateID:     r.TemplateID,
			Action:         r.Action,
			Status:         r.Status,
			ExternalItemID: r.ExternalItemID,
			Permalink:      r.Permalink,
			RequestJSON:    json.RawMessage(r.RequestJSON),
			ResponseJSON:   json.RawMessage(r.ResponseJSON),
			ErrorMessage:   r.ErrorMessage,
			CreatedAt:      r.CreatedAt.UTC(),
		})
	}
	return out, nil
}

func templateModelToDomain(r models.MarketplaceListingTemplate) domain.ListingTemplate {
	tpl := domain.ListingTemplate{
		ID:                  r.ID,
		Marketplace:         domain.MarketplaceID(r.Marketplace),
		AccountKey:          r.AccountKey,
		Name:                r.Name,
		SourceURL:           r.SourceURL,
		SourceItemID:        r.SourceItemID,
		SourceUserProductID: r.SourceUserProductID,
		CategoryID:          r.CategoryID,
		ModelType:           r.ModelType,
		Description:         r.Description,
		RawSourceJSON:       json.RawMessage(r.RawSourceJSON),
		CreatedAt:           r.CreatedAt.UTC(),
		UpdatedAt:           r.UpdatedAt.UTC(),
	}
	if r.SanitizedPayloadJSON != "" {
		_ = json.Unmarshal([]byte(r.SanitizedPayloadJSON), &tpl.SanitizedPayload)
	}
	if r.MetadataJSON != "" {
		_ = json.Unmarshal([]byte(r.MetadataJSON), &tpl.Metadata)
	}
	return tpl
}

// GetBillingCache retrieves a non-expired persisted billing payload scoped to the active tenant.
func (s *GormTenantStore) GetBillingCache(ctx context.Context, marketplace domain.MarketplaceID, cacheKey string) ([]byte, bool) {
	db, err := s.db()
	if err != nil {
		return nil, false
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 || strings.TrimSpace(cacheKey) == "" {
		return nil, false
	}

	var rec models.MarketplaceBillingCache
	err = db.WithContext(ctx).
		Where("tenant_id = ? AND provider = ? AND cache_key = ? AND expires_at > ?",
			tenantID, string(marketplace), strings.TrimSpace(cacheKey), time.Now().UTC()).
		First(&rec).Error
	if err != nil || strings.TrimSpace(rec.PayloadJSON) == "" {
		return nil, false
	}
	return []byte(rec.PayloadJSON), true
}

// SetBillingCache upserts a billing payload into PostgreSQL so closed periods survive cold starts and deploys.
func (s *GormTenantStore) SetBillingCache(ctx context.Context, marketplace domain.MarketplaceID, cacheKey string, payload []byte, ttl time.Duration) {
	db, err := s.db()
	if err != nil || ttl <= 0 || len(payload) == 0 {
		return
	}
	tenantID := domain.TenantIDFromContext(ctx)
	if tenantID == 0 || strings.TrimSpace(cacheKey) == "" {
		return
	}

	now := time.Now().UTC()
	rec := models.MarketplaceBillingCache{
		TenantID:    tenantID,
		Provider:    string(marketplace),
		CacheKey:    strings.TrimSpace(cacheKey),
		PayloadJSON: string(payload),
		ExpiresAt:   now.Add(ttl),
		UpdatedAt:   now,
	}
	_ = db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "provider"}, {Name: "cache_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"payload_json", "expires_at", "updated_at"}),
	}).Create(&rec).Error
}
