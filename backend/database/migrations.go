package database

import (
	"fmt"
	"log"

	"az3d-backend/models"

	"gorm.io/gorm"
)

// runAutoMigrate performs GORM schema migrations and configures tenant integrity constraints.
func runAutoMigrate(db *gorm.DB) error {
	// Limpeza preventiva: zeramos tenant_id de linhas órfãs antes de criar FK constraints
	// (evita erro SQLSTATE 23503 ao reiniciar após mudança de schema)
	if err := cleanupOrphanedRows(db); err != nil {
		return fmt.Errorf("remover registros orfaos antes da migracao: %w", err)
	}
	db.Exec("DROP INDEX IF EXISTS idx_marketplace_account_provider")
	db.Exec("DROP INDEX IF EXISTS idx_external_order")

	// Auto Migration das tabelas
	err := db.AutoMigrate(
		&models.Tenant{},
		&models.TenantSettings{},
		&models.TenantStoreSettings{},
		&models.TenantPricingSettings{},
		&models.TenantFulfillmentSettings{},
		&models.TenantMarketplaceSettings{},
		&models.MaterialPreset{},
		&models.PrinterPreset{},
		&models.PlatformFeePreset{},
		&models.User{},
		&models.Category{},
		&models.Product{},
		&models.ProductColorImage{},
		&models.ProductVariant{},
		&models.ProductColorStock{},
		&models.StockMovement{},
		&models.TenantCarrierAccount{},
		&models.OrderShipment{},
		&models.ShipmentEvent{},
		&models.ProductReview{},
		&models.ProductFavorite{},
		&models.ProductPricingSnapshot{},
		&models.ProductActualCost{},
		&models.TenantFixedCost{},
		&models.Coupon{},
		&models.Order{},
		&models.OrderItem{},
		&models.MarketplaceProductMapping{},
		&models.MarketplaceAccount{},
		&models.ExternalMarketplaceOrder{},
		&models.ExternalMarketplaceOrderItem{},
		&models.MarketplaceWebhookEvent{},
		&models.PaymentWebhookEvent{},
		&models.MercadoPagoPlatformConfig{},
		&models.TenantPaymentAccount{},
		&models.PaymentOAuthSession{},
		&models.MercadoLivrePlatformConfig{},
		&models.MarketplaceOAuthSession{},
		&models.FilamentSpool{},
		&models.FilamentUsageLog{},
		&models.Custom3DQuote{},
		&models.PasswordResetToken{},
		&models.ChatConversation{},
		&models.ChatMessage{},
		&models.MarketplaceListingTemplate{},
		&models.MarketplacePublishLog{},
		&models.ShopeeAutoBoostConfig{},
		&models.MarketplaceBillingCache{},
		&models.TenantFiscalConfig{},
		&models.FiscalInvoice{},
	)
	if err != nil {
		return err
	}

	// Backfill automation fields before enforcing webhook idempotency.
	db.Exec("UPDATE marketplace_accounts SET sync_catalog = true WHERE sync_catalog IS NULL")
	db.Exec("UPDATE marketplace_webhook_events SET dedup_key = 'legacy-' || id::text WHERE dedup_key IS NULL OR dedup_key = ''")
	db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_marketplace_webhook_dedup_key ON marketplace_webhook_events (dedup_key)")

	// Pre-registro fiscal padrao MEI (NCM 39264000, CSOSN 400, UN, SEM GTIN) para produtos existentes
	db.Exec("UPDATE products SET fiscal_ncm = '39264000' WHERE fiscal_ncm IS NULL OR fiscal_ncm = ''")
	db.Exec("UPDATE products SET fiscal_csosn = '400' WHERE fiscal_csosn IS NULL OR fiscal_csosn = ''")
	db.Exec("UPDATE products SET fiscal_unit = 'UN' WHERE fiscal_unit IS NULL OR fiscal_unit = ''")
	db.Exec("UPDATE products SET fiscal_ean = 'SEM GTIN' WHERE fiscal_ean IS NULL OR fiscal_ean = ''")

	// Converte imagens do catálogo do Mercado Livre para formato WebP para acelerar carregamento
	db.Exec(`UPDATE products 
		SET image_url = regexp_replace(image_url, '\.(jpg|jpeg|png)(\?.*)?$', '.webp\2', 'i')
		WHERE (image_url ILIKE '%mlstatic.com%' OR image_url ILIKE '%mercadolibre.com%') AND image_url ~* '\.(jpg|jpeg|png)(\?.*)?$'`)
	db.Exec(`UPDATE product_color_images 
		SET image_url = regexp_replace(image_url, '\.(jpg|jpeg|png)(\?.*)?$', '.webp\2', 'i')
		WHERE (image_url ILIKE '%mlstatic.com%' OR image_url ILIKE '%mercadolibre.com%') AND image_url ~* '\.(jpg|jpeg|png)(\?.*)?$'`)

	if err := ensureTenantCascadeConstraints(db); err != nil {
		return fmt.Errorf("configurar exclusao em cascata por tenant: %w", err)
	}

	return nil
}

// existingTablesWithColumn returns the set of tables in the current schema that have the given column.
func existingTablesWithColumn(db *gorm.DB, column string) (map[string]struct{}, error) {
	var tables []string
	if err := db.Raw(
		`SELECT table_name FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = ?`,
		column,
	).Scan(&tables).Error; err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(tables))
	for _, t := range tables {
		set[t] = struct{}{}
	}
	return set, nil
}

// existingForeignKeyConstraints returns the set of FK constraint names in the current schema.
func existingForeignKeyConstraints(db *gorm.DB) (map[string]struct{}, error) {
	var names []string
	if err := db.Raw(
		`SELECT c.conname FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace WHERE c.contype = 'f' AND n.nspname = current_schema()`,
	).Scan(&names).Error; err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set, nil
}

// cleanupOrphanedRows removes rows whose tenant no longer exists before the
// database starts enforcing tenant foreign keys. Tables that already have the
// cascade FK enforced are skipped to keep Cloud Run cold starts fast.
func cleanupOrphanedRows(db *gorm.DB) error {
	var tenantsTableExists bool
	if err := db.Raw(
		"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'tenants')",
	).Scan(&tenantsTableExists).Error; err != nil {
		return err
	}
	if !tenantsTableExists {
		return nil
	}

	existingFKs, err := existingForeignKeyConstraints(db)
	if err != nil {
		return err
	}
	tablesWithTenantID, err := existingTablesWithColumn(db, "tenant_id")
	if err != nil {
		return err
	}

	for _, table := range tenantScopedTables {
		if _, hasFK := existingFKs["fk_"+table+"_tenant_cascade"]; hasFK {
			continue
		}
		if _, hasCol := tablesWithTenantID[table]; !hasCol {
			continue
		}

		result := db.Exec(fmt.Sprintf(
			`DELETE FROM "%s" AS scoped WHERE scoped.tenant_id IS NULL OR NOT EXISTS (SELECT 1 FROM "tenants" AS tenant WHERE tenant.id = scoped.tenant_id)`,
			table,
		))
		if result.Error != nil {
			return fmt.Errorf("limpar tabela %s: %w", table, result.Error)
		}
		if result.RowsAffected > 0 {
			log.Printf("[cleanup] Removidos %d registros orfaos da tabela '%s'", result.RowsAffected, table)
		}
	}
	return nil
}

func ensureTenantCascadeConstraints(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		existingFKs, err := existingForeignKeyConstraints(tx)
		if err != nil {
			return err
		}
		tablesWithTenantID, err := existingTablesWithColumn(tx, "tenant_id")
		if err != nil {
			return err
		}

		for _, table := range tenantScopedTables {
			constraint := "fk_" + table + "_tenant_cascade"
			if _, ok := existingFKs[constraint]; ok {
				continue
			}
			if _, ok := tablesWithTenantID[table]; !ok {
				continue
			}
			if err := tx.Exec(fmt.Sprintf(
				`ALTER TABLE "%s" ADD CONSTRAINT "%s" FOREIGN KEY ("tenant_id") REFERENCES "tenants"("id") ON UPDATE CASCADE ON DELETE CASCADE`,
				table,
				constraint,
			)).Error; err != nil {
				return fmt.Errorf("criar constraint %s: %w", constraint, err)
			}
		}

		const orderItemsConstraint = "fk_order_items_order_cascade"
		if _, ok := existingFKs[orderItemsConstraint]; !ok {
			if err := tx.Exec(`DELETE FROM "order_items" AS item WHERE NOT EXISTS (SELECT 1 FROM "orders" AS parent_order WHERE parent_order.id = item.order_id)`).Error; err != nil {
				return fmt.Errorf("limpar itens de pedido orfaos: %w", err)
			}
			if err := tx.Exec(`ALTER TABLE "order_items" ADD CONSTRAINT "` + orderItemsConstraint + `" FOREIGN KEY ("order_id") REFERENCES "orders"("id") ON UPDATE CASCADE ON DELETE CASCADE`).Error; err != nil {
				return fmt.Errorf("criar constraint %s: %w", orderItemsConstraint, err)
			}
		}
		return nil
	})
}
