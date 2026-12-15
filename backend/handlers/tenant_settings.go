package handlers

import (
	"errors"
	"net/http"
	"strings"

	"az3d-backend/database"
	"az3d-backend/internal/services"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type TenantSettingsHandler struct{}

func NewTenantSettingsHandler() *TenantSettingsHandler {
	return &TenantSettingsHandler{}
}

func defaultTenantSettings(tenantID uint) models.TenantSettings {
	return models.TenantSettings{
		TenantID:              tenantID,
		PrimaryColor:          "#22d3ee",
		AccentColor:           "#ffffff",
		DefaultSpoolPrice:     120,
		DefaultSpoolWeight:    1000,
		DefaultPrinterPowerKW: 0.07,
		DefaultEnergyTariff:   1,
		DefaultPackagingCost:  1.5,
		DefaultLaborCost:      0,
		DefaultExtraCost:      0,
		DefaultFailureRatePct: 8,
		DefaultMarginPct:      60,
		DefaultPlatformFeePct: 12,
		DefaultPaymentFeePct:  4.99,
		DefaultFixedFee:       0,
		DeliveryPickupEnabled: true,
		DeliveryShipEnabled:   true,
	}
}

func getOrCreateTenantSettings(tenantID uint) (models.TenantSettings, error) {
	var settings models.TenantSettings
	err := database.DB.Where("tenant_id = ?", tenantID).First(&settings).Error
	if err == nil {
		return settings, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return settings, err
	}

	settings = defaultTenantSettings(tenantID)
	err = database.DB.Create(&settings).Error
	return settings, err
}

func (h *TenantSettingsHandler) GetTenantSettings(c *gin.Context) {
	tenantID := getTenantID(c)
	settings, err := tenantSettingsFromDomains(tenantID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuracoes da loja"})
		return
	}

	c.JSON(http.StatusOK, settings)
}

func (h *TenantSettingsHandler) UpdateTenantSettings(c *gin.Context) {
	tenantID := getTenantID(c)
	var input models.TenantSettingsInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados invalidos: " + err.Error()})
		return
	}

	settings, err := syncTenantSettingsDomains(tenantID, input)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar configuracoes da loja"})
		return
	}

	if settings.StoreName != "" || settings.LogoURL != "" {
		updates := map[string]interface{}{}
		if settings.StoreName != "" {
			updates["name"] = settings.StoreName
		}
		if settings.LogoURL != "" {
			updates["logo_url"] = settings.LogoURL
		}
		database.DB.Model(&models.Tenant{}).Where("id = ?", tenantID).Updates(updates)
	}

	c.JSON(http.StatusOK, settings)
}

func getOrCreateTenantStoreSettings(tenantID uint) (models.TenantStoreSettings, error) {
	var store models.TenantStoreSettings
	err := database.DB.Where("tenant_id = ?", tenantID).First(&store).Error
	if err == nil {
		return store, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return store, err
	}

	legacy, _ := getOrCreateTenantSettings(tenantID)
	store = models.TenantStoreSettings{
		TenantID:     tenantID,
		StoreName:    legacy.StoreName,
		LogoURL:      legacy.LogoURL,
		PrimaryColor: legacy.PrimaryColor,
		AccentColor:  legacy.AccentColor,
	}
	err = database.DB.Create(&store).Error
	return store, err
}

func getOrCreateTenantFulfillmentSettings(tenantID uint) (models.TenantFulfillmentSettings, error) {
	var fulfillment models.TenantFulfillmentSettings
	err := database.DB.Where("tenant_id = ?", tenantID).First(&fulfillment).Error
	if err == nil {
		return fulfillment, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fulfillment, err
	}

	legacy, _ := getOrCreateTenantSettings(tenantID)
	fulfillment = models.TenantFulfillmentSettings{
		TenantID:              tenantID,
		DeliveryPickupEnabled: legacy.DeliveryPickupEnabled,
		DeliveryShipEnabled:   legacy.DeliveryShipEnabled,
	}
	err = database.DB.Create(&fulfillment).Error
	return fulfillment, err
}

func tenantSettingsFromDomains(tenantID uint) (models.TenantSettings, error) {
	store, err := getOrCreateTenantStoreSettings(tenantID)
	if err != nil {
		return models.TenantSettings{}, err
	}
	pricing, err := services.NewPricingService(database.DB).GetOrCreateTenantPricingSettings(tenantID)
	if err != nil {
		return models.TenantSettings{}, err
	}
	fulfillment, err := getOrCreateTenantFulfillmentSettings(tenantID)
	if err != nil {
		return models.TenantSettings{}, err
	}

	// Compatibility response assembled from the canonical domain tables. The
	// legacy tenant_settings row is no longer rewritten on every read.
	settings := defaultTenantSettings(tenantID)
	settings.TenantID = tenantID
	settings.StoreName = store.StoreName
	settings.LogoURL = store.LogoURL
	settings.PrimaryColor = store.PrimaryColor
	settings.AccentColor = store.AccentColor
	settings.DefaultSpoolPrice = pricing.DefaultSpoolPrice
	settings.DefaultSpoolWeight = pricing.DefaultSpoolWeight
	settings.DefaultPrinterPowerKW = pricing.DefaultPrinterPowerKW
	settings.DefaultEnergyTariff = pricing.DefaultEnergyTariff
	settings.DefaultPackagingCost = pricing.DefaultPackagingCost
	settings.DefaultLaborCost = pricing.DefaultLaborCost
	settings.DefaultExtraCost = pricing.DefaultExtraCost
	settings.DefaultFailureRatePct = pricing.DefaultFailureRatePct
	settings.DefaultMarginPct = pricing.DefaultMarginPct
	settings.DefaultPlatformFeePct = pricing.DefaultPlatformFeePct
	settings.DefaultPaymentFeePct = pricing.DefaultPaymentFeePct
	settings.DefaultFixedFee = pricing.DefaultFixedFee
	settings.DeliveryPickupEnabled = fulfillment.DeliveryPickupEnabled
	settings.DeliveryShipEnabled = fulfillment.DeliveryShipEnabled
	settings.OriginCEP = fulfillment.OriginCEP
	return settings, nil
}

func syncTenantSettingsDomains(tenantID uint, input models.TenantSettingsInput) (models.TenantSettings, error) {
	legacy := defaultTenantSettings(tenantID)
	store, err := getOrCreateTenantStoreSettings(tenantID)
	if err != nil {
		return legacy, err
	}
	pricing, err := services.NewPricingService(database.DB).GetOrCreateTenantPricingSettings(tenantID)
	if err != nil {
		return legacy, err
	}
	fulfillment, err := getOrCreateTenantFulfillmentSettings(tenantID)
	if err != nil {
		return legacy, err
	}

	store.StoreName = input.StoreName
	store.LogoURL = input.LogoURL
	store.PrimaryColor = input.PrimaryColor
	store.AccentColor = input.AccentColor

	pricing.DefaultSpoolPrice = input.DefaultSpoolPrice
	pricing.DefaultSpoolWeight = input.DefaultSpoolWeight
	pricing.DefaultPrinterPowerKW = input.DefaultPrinterPowerKW
	pricing.DefaultEnergyTariff = input.DefaultEnergyTariff
	pricing.DefaultPackagingCost = input.DefaultPackagingCost
	pricing.DefaultLaborCost = input.DefaultLaborCost
	pricing.DefaultExtraCost = input.DefaultExtraCost
	pricing.DefaultFailureRatePct = input.DefaultFailureRatePct
	pricing.DefaultMarginPct = input.DefaultMarginPct
	pricing.DefaultPlatformFeePct = input.DefaultPlatformFeePct
	pricing.DefaultPaymentFeePct = input.DefaultPaymentFeePct
	pricing.DefaultFixedFee = input.DefaultFixedFee

	fulfillment.DeliveryPickupEnabled = input.DeliveryPickupEnabled
	fulfillment.DeliveryShipEnabled = input.DeliveryShipEnabled
	if strings.TrimSpace(input.OriginCEP) != "" {
		fulfillment.OriginCEP = cleanDigits(input.OriginCEP)
	}

	if err := database.DB.Save(&store).Error; err != nil {
		return legacy, err
	}
	if err := database.DB.Save(&pricing).Error; err != nil {
		return legacy, err
	}
	if err := database.DB.Save(&fulfillment).Error; err != nil {
		return legacy, err
	}

	return tenantSettingsFromDomains(tenantID)
}

func cleanDigits(val string) string {
	digits := ""
	for _, ch := range val {
		if ch >= '0' && ch <= '9' {
			digits += string(ch)
		}
	}
	return digits
}
