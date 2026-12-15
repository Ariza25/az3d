package services

import (
	"errors"
	"math"

	"az3d-backend/models"

	"gorm.io/gorm"
)

type PricingService struct {
	db *gorm.DB
}

func NewPricingService(db *gorm.DB) *PricingService {
	return &PricingService{db: db}
}

// CalculatePrintingPricing is a pure domain function that calculates the detailed 3D print costs.
func CalculatePrintingPricing(input models.PricingCalculationInput) models.PricingCalculationResult {
	totalMaterialGrams := math.Max(0, input.ProductWeightGrams) + math.Max(0, input.SupportWeightGrams)
	materialCostPerGram := 0.0
	if input.SpoolWeightGrams > 0 {
		materialCostPerGram = input.SpoolPrice / input.SpoolWeightGrams
	}
	materialCost := totalMaterialGrams * materialCostPerGram
	energyKWh := math.Max(0, input.PrinterPowerKW) * (math.Max(0, input.PrintMinutes) / 60)
	energyCost := energyKWh * math.Max(0, input.EnergyTariffPerKWh)
	directCost := materialCost + energyCost
	failureReserve := directCost * (math.Max(0, input.FailureRatePercent) / 100)
	operationalCost := directCost + failureReserve + math.Max(0, input.PackagingCost) + math.Max(0, input.LaborCost) + math.Max(0, input.ExtraCost)
	targetNetRevenue := operationalCost * (1 + math.Max(0, input.MarginPercent)/100)
	variableFeeRate := math.Min(0.95, (math.Max(0, input.PlatformFeePercent)+math.Max(0, input.PaymentFeePercent))/100)
	fixedFee := math.Max(0, input.FixedFee)
	suggestedPrice := 0.0
	if variableFeeRate < 1 {
		suggestedPrice = (targetNetRevenue + fixedFee) / (1 - variableFeeRate)
	}
	variableFeeValue := suggestedPrice * variableFeeRate
	totalFees := variableFeeValue + fixedFee
	netAfterFees := suggestedPrice - totalFees
	profit := netAfterFees - operationalCost
	profitMarginPercent := 0.0
	if suggestedPrice > 0 {
		profitMarginPercent = (profit / suggestedPrice) * 100
	}

	return models.PricingCalculationResult{
		TotalMaterialGrams:  totalMaterialGrams,
		MaterialCostPerGram: materialCostPerGram,
		MaterialCost:        materialCost,
		EnergyKWh:           energyKWh,
		EnergyCost:          energyCost,
		DirectCost:          directCost,
		FailureReserve:      failureReserve,
		OperationalCost:     operationalCost,
		TargetNetRevenue:    targetNetRevenue,
		VariableFeeRate:     variableFeeRate,
		VariableFeeValue:    variableFeeValue,
		FixedFee:            fixedFee,
		TotalFees:           totalFees,
		SuggestedPrice:      suggestedPrice,
		NetAfterFees:        netAfterFees,
		Profit:              profit,
		ProfitMarginPercent: profitMarginPercent,
	}
}

func (s *PricingService) GetOrCreateTenantPricingSettings(tenantID uint) (models.TenantPricingSettings, error) {
	var pricing models.TenantPricingSettings
	if s.db == nil {
		return pricing, errors.New("db connection is nil")
	}
	err := s.db.Where("tenant_id = ?", tenantID).First(&pricing).Error
	if err == nil {
		return pricing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return pricing, err
	}

	var legacy models.TenantSettings
	_ = s.db.Where("tenant_id = ?", tenantID).First(&legacy).Error

	pricing = models.TenantPricingSettings{
		TenantID:              tenantID,
		DefaultSpoolPrice:     legacy.DefaultSpoolPrice,
		DefaultSpoolWeight:    legacy.DefaultSpoolWeight,
		DefaultPrinterPowerKW: legacy.DefaultPrinterPowerKW,
		DefaultEnergyTariff:   legacy.DefaultEnergyTariff,
		DefaultPackagingCost:  legacy.DefaultPackagingCost,
		DefaultLaborCost:      legacy.DefaultLaborCost,
		DefaultExtraCost:      legacy.DefaultExtraCost,
		DefaultFailureRatePct: legacy.DefaultFailureRatePct,
		DefaultMarginPct:      legacy.DefaultMarginPct,
		DefaultPlatformFeePct: legacy.DefaultPlatformFeePct,
		DefaultPaymentFeePct:  legacy.DefaultPaymentFeePct,
		DefaultFixedFee:       legacy.DefaultFixedFee,
	}
	if pricing.DefaultSpoolPrice <= 0 {
		pricing.DefaultSpoolPrice = 120
	}
	if pricing.DefaultSpoolWeight <= 0 {
		pricing.DefaultSpoolWeight = 1000
	}
	if pricing.DefaultPrinterPowerKW <= 0 {
		pricing.DefaultPrinterPowerKW = 0.07
	}
	if pricing.DefaultEnergyTariff <= 0 {
		pricing.DefaultEnergyTariff = 1
	}
	if pricing.DefaultFailureRatePct <= 0 {
		pricing.DefaultFailureRatePct = 8
	}
	if pricing.DefaultMarginPct <= 0 {
		pricing.DefaultMarginPct = 60
	}

	err = s.db.Create(&pricing).Error
	return pricing, err
}

func (s *PricingService) ApplyTenantPricingDefaults(tenantID uint, input models.PricingCalculationInput) models.PricingCalculationInput {
	pricing, _ := s.GetOrCreateTenantPricingSettings(tenantID)

	if input.SpoolPrice <= 0 {
		input.SpoolPrice = pricing.DefaultSpoolPrice
	}
	if input.SpoolWeightGrams <= 0 {
		input.SpoolWeightGrams = pricing.DefaultSpoolWeight
	}
	if input.PrinterPowerKW <= 0 {
		input.PrinterPowerKW = pricing.DefaultPrinterPowerKW
	}
	if input.EnergyTariffPerKWh <= 0 {
		input.EnergyTariffPerKWh = pricing.DefaultEnergyTariff
	}
	if input.PackagingCost <= 0 {
		input.PackagingCost = pricing.DefaultPackagingCost
	}
	if input.LaborCost <= 0 {
		input.LaborCost = pricing.DefaultLaborCost
	}
	if input.ExtraCost <= 0 {
		input.ExtraCost = pricing.DefaultExtraCost
	}
	if input.FailureRatePercent <= 0 {
		input.FailureRatePercent = pricing.DefaultFailureRatePct
	}
	if input.MarginPercent <= 0 {
		input.MarginPercent = pricing.DefaultMarginPct
	}
	if input.PlatformFeePercent <= 0 {
		input.PlatformFeePercent = pricing.DefaultPlatformFeePct
	}
	if input.PaymentFeePercent <= 0 {
		input.PaymentFeePercent = pricing.DefaultPaymentFeePct
	}
	if input.FixedFee <= 0 {
		input.FixedFee = pricing.DefaultFixedFee
	}

	if s.db != nil {
		if input.MaterialPresetID > 0 {
			var material models.MaterialPreset
			if err := s.db.Where("tenant_id = ? AND id = ? AND is_active = ?", tenantID, input.MaterialPresetID, true).First(&material).Error; err == nil {
				input.SpoolPrice = material.SpoolPrice
				input.SpoolWeightGrams = material.SpoolWeightGrams
			}
		}
		if input.PrinterPresetID > 0 {
			var printer models.PrinterPreset
			if err := s.db.Where("tenant_id = ? AND id = ? AND is_active = ?", tenantID, input.PrinterPresetID, true).First(&printer).Error; err == nil {
				input.PrinterPowerKW = printer.PowerKW
			}
		}
		if input.PlatformFeePresetID > 0 {
			var platform models.PlatformFeePreset
			if err := s.db.Where("tenant_id = ? AND id = ? AND is_active = ?", tenantID, input.PlatformFeePresetID, true).First(&platform).Error; err == nil {
				input.PlatformFeePercent = platform.PlatformFeePercent
				input.PaymentFeePercent = platform.PaymentFeePercent
				input.FixedFee = platform.FixedFee
			}
		}
	}

	return input
}

func (s *PricingService) CalculatePricingForTenant(tenantID uint, input models.PricingCalculationInput) (models.PricingCalculationInput, models.PricingCalculationResult) {
	normalizedInput := s.ApplyTenantPricingDefaults(tenantID, input)
	return normalizedInput, CalculatePrintingPricing(normalizedInput)
}

func (s *PricingService) CreateProductPricingSnapshot(tenantID uint, productID uint, input models.PricingCalculationInput) error {
	if s.db == nil {
		return errors.New("db connection is nil")
	}
	normalizedInput, result := s.CalculatePricingForTenant(tenantID, input)
	snapshot := models.ProductPricingSnapshot{
		TenantID:            tenantID,
		ProductID:           productID,
		ProductWeightGrams:  normalizedInput.ProductWeightGrams,
		SupportWeightGrams:  normalizedInput.SupportWeightGrams,
		PrintMinutes:        normalizedInput.PrintMinutes,
		SpoolPrice:          normalizedInput.SpoolPrice,
		SpoolWeightGrams:    normalizedInput.SpoolWeightGrams,
		PrinterPowerKW:      normalizedInput.PrinterPowerKW,
		EnergyTariffPerKWh:  normalizedInput.EnergyTariffPerKWh,
		PackagingCost:       normalizedInput.PackagingCost,
		LaborCost:           normalizedInput.LaborCost,
		ExtraCost:           normalizedInput.ExtraCost,
		FailureRatePercent:  normalizedInput.FailureRatePercent,
		MarginPercent:       normalizedInput.MarginPercent,
		PlatformFeePercent:  normalizedInput.PlatformFeePercent,
		PaymentFeePercent:   normalizedInput.PaymentFeePercent,
		FixedFee:            normalizedInput.FixedFee,
		TotalMaterialGrams:  result.TotalMaterialGrams,
		MaterialCostPerGram: result.MaterialCostPerGram,
		MaterialCost:        result.MaterialCost,
		EnergyKWh:           result.EnergyKWh,
		EnergyCost:          result.EnergyCost,
		DirectCost:          result.DirectCost,
		FailureReserve:      result.FailureReserve,
		OperationalCost:     result.OperationalCost,
		TargetNetRevenue:    result.TargetNetRevenue,
		VariableFeeRate:     result.VariableFeeRate,
		VariableFeeValue:    result.VariableFeeValue,
		TotalFees:           result.TotalFees,
		SuggestedPrice:      result.SuggestedPrice,
		NetAfterFees:        result.NetAfterFees,
		Profit:              result.Profit,
		ProfitMarginPercent: result.ProfitMarginPercent,
		SlicerSettings:      normalizedInput.SlicerSettings,
	}
	return s.db.Create(&snapshot).Error
}

func (s *PricingService) LatestSnapshotsByProduct(tenantID uint, productIDs []uint) map[uint]models.ProductPricingSnapshot {
	snapshots := map[uint]models.ProductPricingSnapshot{}
	if len(productIDs) == 0 || s.db == nil {
		return snapshots
	}

	var rows []models.ProductPricingSnapshot
	s.db.Where("tenant_id = ? AND product_id IN ?", tenantID, productIDs).Order("created_at desc").Find(&rows)
	for _, row := range rows {
		if _, exists := snapshots[row.ProductID]; !exists {
			snapshots[row.ProductID] = row
		}
	}
	return snapshots
}
