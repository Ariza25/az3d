package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"az3d-backend/database"
	"az3d-backend/internal/services"
	"az3d-backend/internal/threemfparser"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type PricingHandler struct {
	db      *gorm.DB
	service *services.PricingService
}

func NewPricingHandler(db *gorm.DB, service *services.PricingService) *PricingHandler {
	if service == nil && db != nil {
		service = services.NewPricingService(db)
	}
	return &PricingHandler{
		db:      db,
		service: service,
	}
}

func (h *PricingHandler) gormDB() *gorm.DB {
	if h != nil && h.db != nil {
		return h.db
	}
	return database.DB
}

func (h *PricingHandler) svc() *services.PricingService {
	if h != nil && h.service != nil {
		return h.service
	}
	return services.NewPricingService(h.gormDB())
}

func calculatePricingForTenant(tenantID uint, input models.PricingCalculationInput) (models.PricingCalculationInput, models.PricingCalculationResult) {
	return services.NewPricingService(database.DB).CalculatePricingForTenant(tenantID, input)
}

func createProductPricingSnapshot(tenantID uint, productID uint, input models.PricingCalculationInput) error {
	return services.NewPricingService(database.DB).CreateProductPricingSnapshot(tenantID, productID, input)
}

func parseIDParam(c *gin.Context, name string) (uint, bool) {
	parsed, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || parsed == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID invalido"})
		return 0, false
	}
	return uint(parsed), true
}

func (h *PricingHandler) Calculate(c *gin.Context) {
	tenantID := getTenantID(c)
	var input models.PricingCalculationInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados invalidos para calculo: " + err.Error()})
		return
	}

	normalizedInput, result := h.svc().CalculatePricingForTenant(tenantID, input)
	c.JSON(http.StatusOK, gin.H{
		"input":  normalizedInput,
		"result": result,
	})
}

// Parse3MFFile extrai dados técnicos de tempo, peso, dimensões e fatiamento de um arquivo .3mf enviado.
func (h *PricingHandler) Parse3MFFile(c *gin.Context) {
	const max3MFUploadBytes = 25 << 20 // 25 MB (compatível com projetos e .gcode.3mf detalhados no Cloud Run)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Arquivo .3mf obrigatório no campo 'file'"})
		return
	}
	if fileHeader.Size > max3MFUploadBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Arquivo .3mf excede o limite de 25 MB"})
		return
	}
	if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(fileHeader.Filename)), ".3mf") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Envie um arquivo com extensão .3mf"})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Falha ao abrir arquivo enviado: " + err.Error()})
		return
	}
	defer file.Close()

	readerAt, ok := file.(io.ReaderAt)
	if !ok {
		data, err := io.ReadAll(file)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Falha ao ler dados do arquivo: " + err.Error()})
			return
		}
		readerAt = bytes.NewReader(data)
	}

	parsed, err := threemfparser.Parse3MF(readerAt, fileHeader.Size, fileHeader.Filename)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "Não foi possível processar o arquivo .3mf: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, parsed)
}

type MarketplaceListingPricingInput struct {
	Provider       string                         `json:"provider" binding:"required"`
	ExternalItemID string                         `json:"external_item_id" binding:"required"`
	ExternalTitle  string                         `json:"external_title"`
	ExternalSKU    string                         `json:"external_sku"`
	ExternalURL    string                         `json:"external_url"`
	ListingPrice   float64                        `json:"listing_price"`
	SaveAsDefaults bool                           `json:"save_as_defaults"`
	Pricing        models.PricingCalculationInput `json:"pricing"`
}

func (h *PricingHandler) resolveLinkedMarketplaceProduct(tenantID uint, provider, externalItemID, externalSKU string) (*models.Product, *models.MarketplaceProductMapping) {
	db := h.gormDB()
	provider = normalizeProvider(provider)
	externalItemID = strings.TrimSpace(externalItemID)
	externalSKU = strings.TrimSpace(externalSKU)

	var mapping models.MarketplaceProductMapping
	if externalItemID != "" {
		if err := db.Where("tenant_id = ? AND provider = ? AND external_item_id = ?", tenantID, provider, externalItemID).First(&mapping).Error; err == nil && mapping.ProductID > 0 {
			var p models.Product
			if err := db.Where("tenant_id = ? AND id = ?", tenantID, mapping.ProductID).First(&p).Error; err == nil {
				return &p, &mapping
			}
		}
	}

	if externalItemID != "" {
		var p models.Product
		if err := db.Where("tenant_id = ? AND source_provider = ? AND source_external_id = ?", tenantID, provider, externalItemID).First(&p).Error; err == nil {
			return &p, nil
		}
	}

	if externalSKU != "" {
		var p models.Product
		if err := db.Where("tenant_id = ? AND LOWER(sku) = LOWER(?)", tenantID, externalSKU).First(&p).Error; err == nil {
			return &p, nil
		}
	}

	return nil, nil
}

// GetMarketplaceListingPricing retorna o custo salvo (snapshot) e os padrões da loja para um anúncio de marketplace.
func (h *PricingHandler) GetMarketplaceListingPricing(c *gin.Context) {
	tenantID := getTenantID(c)
	db := h.gormDB()
	provider := normalizeProvider(c.Query("provider"))
	externalItemID := strings.TrimSpace(c.Query("external_item_id"))
	externalSKU := strings.TrimSpace(c.Query("seller_sku"))

	defaults, _ := h.svc().GetOrCreateTenantPricingSettings(tenantID)
	product, mapping := h.resolveLinkedMarketplaceProduct(tenantID, provider, externalItemID, externalSKU)

	var snapshot *models.ProductPricingSnapshot
	if product != nil {
		var snap models.ProductPricingSnapshot
		if err := db.Where("tenant_id = ? AND product_id = ?", tenantID, product.ID).
			Order("created_at desc, id desc").
			First(&snap).Error; err == nil {
			snapshot = &snap
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"linked":   product != nil,
		"product":  product,
		"mapping":  mapping,
		"snapshot": snapshot,
		"defaults": defaults,
	})
}

// ApplyToMarketplaceListing vincula um cálculo .3mf (filamento + energia kWh + embalagem + extras)
// diretamente a um anúncio do Mercado Livre, Shopee ou Amazon, garantindo que os relatórios financeiros
// deduzam automaticamente o custo de produção para exibir o valor líquido da venda e da operação.
func (h *PricingHandler) ApplyToMarketplaceListing(c *gin.Context) {
	tenantID := getTenantID(c)
	db := h.gormDB()
	var req MarketplaceListingPricingInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados inválidos: " + err.Error()})
		return
	}

	provider := normalizeProvider(req.Provider)
	if provider == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Marketplace inválido (use mercadolivre, shopee ou amazon)"})
		return
	}
	externalItemID := strings.TrimSpace(req.ExternalItemID)
	if externalItemID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID externo do anúncio é obrigatório"})
		return
	}

	defaults, _ := h.svc().GetOrCreateTenantPricingSettings(tenantID)

	// Opcionalmente atualiza os padrões globais da loja (kWh, potência, rolo, embalagem, mão de obra, extras, perdas).
	if req.SaveAsDefaults {
		if req.Pricing.SpoolPrice > 0 {
			defaults.DefaultSpoolPrice = req.Pricing.SpoolPrice
		}
		if req.Pricing.SpoolWeightGrams > 0 {
			defaults.DefaultSpoolWeight = req.Pricing.SpoolWeightGrams
		}
		if req.Pricing.PrinterPowerKW > 0 {
			defaults.DefaultPrinterPowerKW = req.Pricing.PrinterPowerKW
		}
		if req.Pricing.EnergyTariffPerKWh > 0 {
			defaults.DefaultEnergyTariff = req.Pricing.EnergyTariffPerKWh
		}
		if req.Pricing.PackagingCost >= 0 {
			defaults.DefaultPackagingCost = req.Pricing.PackagingCost
		}
		if req.Pricing.LaborCost >= 0 {
			defaults.DefaultLaborCost = req.Pricing.LaborCost
		}
		if req.Pricing.ExtraCost >= 0 {
			defaults.DefaultExtraCost = req.Pricing.ExtraCost
		}
		if req.Pricing.FailureRatePercent >= 0 {
			defaults.DefaultFailureRatePct = req.Pricing.FailureRatePercent
		}
		_ = db.Save(&defaults).Error
	}

	// Preenche apenas parâmetros estruturais ausentes (<= 0), preservando valores explícitos (inclusive 0 em embalagem/mão de obra/extras).
	calcInput := req.Pricing
	if calcInput.SpoolPrice <= 0 {
		calcInput.SpoolPrice = defaults.DefaultSpoolPrice
	}
	if calcInput.SpoolWeightGrams <= 0 {
		calcInput.SpoolWeightGrams = defaults.DefaultSpoolWeight
		if calcInput.SpoolWeightGrams <= 0 {
			calcInput.SpoolWeightGrams = 1000
		}
	}
	if calcInput.PrinterPowerKW <= 0 {
		calcInput.PrinterPowerKW = defaults.DefaultPrinterPowerKW
	}
	if calcInput.EnergyTariffPerKWh <= 0 {
		calcInput.EnergyTariffPerKWh = defaults.DefaultEnergyTariff
	}
	if calcInput.MarginPercent <= 0 {
		calcInput.MarginPercent = defaults.DefaultMarginPct
	}
	if calcInput.PlatformFeePercent <= 0 {
		calcInput.PlatformFeePercent = defaults.DefaultPlatformFeePct
	}
	if calcInput.PaymentFeePercent <= 0 {
		calcInput.PaymentFeePercent = defaults.DefaultPaymentFeePct
	}
	if calcInput.FixedFee <= 0 {
		calcInput.FixedFee = defaults.DefaultFixedFee
	}

	result := services.CalculatePrintingPricing(calcInput)

	if result.OperationalCost <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Informe peso, tempo de impressão ou custos (embalagem/extras) maiores que zero."})
		return
	}

	product, existingMapping := h.resolveLinkedMarketplaceProduct(tenantID, provider, externalItemID, req.ExternalSKU)
	now := time.Now()

	totalWeight := calcInput.ProductWeightGrams + calcInput.SupportWeightGrams
	weightStr := ""
	if totalWeight > 0 {
		weightStr = fmt.Sprintf("%.2fg", totalWeight)
	}
	printTimeStr := ""
	if calcInput.PrintMinutes > 0 {
		hTotal := int(calcInput.PrintMinutes) / 60
		mTotal := int(calcInput.PrintMinutes) % 60
		if hTotal > 0 {
			printTimeStr = fmt.Sprintf("%dh %02dmin", hTotal, mTotal)
		} else {
			printTimeStr = fmt.Sprintf("%d min", mTotal)
		}
	}

	if product == nil {
		title := strings.TrimSpace(req.ExternalTitle)
		if title == "" {
			title = fmt.Sprintf("Anúncio %s %s", marketplaceLabel(provider), externalItemID)
		}
		sku := strings.TrimSpace(req.ExternalSKU)
		if sku == "" {
			sku = fmt.Sprintf("%s-%s", strings.ToUpper(provider), externalItemID)
		}
		price := req.ListingPrice
		if price <= 0 {
			price = math.Round(result.SuggestedPrice*100) / 100
		}
		categoryID := importedMarketplaceCategoryID(tenantID, provider)
		newProd := models.Product{
			TenantID:         tenantID,
			Title:            title,
			Slug:             marketplaceProductSlug(provider, externalItemID, title),
			SKU:              sku,
			Price:            price,
			CategoryID:       categoryID,
			Material:         defaultString(calcInput.Material, "PLA"),
			LayerHeight:      defaultString(calcInput.LayerHeight, "0.20mm"),
			PrintTime:        defaultString(printTimeStr, "A confirmar"),
			Dimensions:       defaultString(calcInput.Dimensions, "A confirmar"),
			Weight:           defaultString(weightStr, "0g"),
			SlicerSettings:   strings.TrimSpace(calcInput.SlicerSettings),
			Status:           "draft",
			SourceProvider:   provider,
			SourceExternalID: externalItemID,
			SourceSyncedAt:   &now,
		}
		if err := db.Create(&newProd).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao criar produto vinculado ao anúncio: " + err.Error()})
			return
		}
		product = &newProd
	} else {
		if weightStr != "" {
			product.Weight = weightStr
		}
		if printTimeStr != "" {
			product.PrintTime = printTimeStr
		}
		if strings.TrimSpace(calcInput.Dimensions) != "" {
			product.Dimensions = strings.TrimSpace(calcInput.Dimensions)
		}
		if strings.TrimSpace(calcInput.Material) != "" {
			product.Material = strings.TrimSpace(calcInput.Material)
		}
		if strings.TrimSpace(calcInput.LayerHeight) != "" {
			product.LayerHeight = strings.TrimSpace(calcInput.LayerHeight)
		}
		if strings.TrimSpace(calcInput.SlicerSettings) != "" {
			product.SlicerSettings = strings.TrimSpace(calcInput.SlicerSettings)
		}
		if err := db.Save(product).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao atualizar dados técnicos do produto"})
			return
		}
	}

	// Upsert do mapeamento Marketplace -> Produto AZ3D para o relatório reconhecer instantaneamente
	var mapping models.MarketplaceProductMapping
	if existingMapping != nil && existingMapping.ID > 0 {
		mapping = *existingMapping
	} else if err := db.Where("tenant_id = ? AND provider = ? AND external_item_id = ?", tenantID, provider, externalItemID).First(&mapping).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		mapping = models.MarketplaceProductMapping{
			TenantID:       tenantID,
			Provider:       provider,
			ExternalItemID: externalItemID,
		}
	}
	mapping.ProductID = product.ID
	mapping.InternalSKU = product.SKU
	if strings.TrimSpace(req.ExternalSKU) != "" {
		mapping.ExternalSKU = strings.TrimSpace(req.ExternalSKU)
	} else if mapping.ExternalSKU == "" {
		mapping.ExternalSKU = product.SKU
	}
	if strings.TrimSpace(req.ExternalTitle) != "" {
		mapping.ExternalTitle = strings.TrimSpace(req.ExternalTitle)
	} else if mapping.ExternalTitle == "" {
		mapping.ExternalTitle = product.Title
	}
	if strings.TrimSpace(req.ExternalURL) != "" {
		mapping.ExternalURL = strings.TrimSpace(req.ExternalURL)
	}
	if mapping.SyncStatus == "" {
		mapping.SyncStatus = "linked"
	}
	mapping.LastSyncedAt = &now
	if err := db.Save(&mapping).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar vínculo do anúncio com o produto"})
		return
	}

	// Salva o snapshot de custo de produção (OperationalCost é usado diretamente pelos relatórios)
	snapshot := models.ProductPricingSnapshot{
		TenantID:            tenantID,
		ProductID:           product.ID,
		ProductWeightGrams:  calcInput.ProductWeightGrams,
		SupportWeightGrams:  calcInput.SupportWeightGrams,
		PrintMinutes:        calcInput.PrintMinutes,
		SpoolPrice:          calcInput.SpoolPrice,
		SpoolWeightGrams:    calcInput.SpoolWeightGrams,
		PrinterPowerKW:      calcInput.PrinterPowerKW,
		EnergyTariffPerKWh:  calcInput.EnergyTariffPerKWh,
		PackagingCost:       calcInput.PackagingCost,
		LaborCost:           calcInput.LaborCost,
		ExtraCost:           calcInput.ExtraCost,
		FailureRatePercent:  calcInput.FailureRatePercent,
		MarginPercent:       calcInput.MarginPercent,
		PlatformFeePercent:  calcInput.PlatformFeePercent,
		PaymentFeePercent:   calcInput.PaymentFeePercent,
		FixedFee:            calcInput.FixedFee,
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
		SlicerSettings:      calcInput.SlicerSettings,
	}
	if err := db.Create(&snapshot).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar custo de produção do anúncio"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"product":   product,
		"mapping":   mapping,
		"snapshot":  snapshot,
		"defaults":  defaults,
		"input":     calcInput,
		"result":    result,
		"unit_cost": roundHubMoney(result.OperationalCost),
	})
}

func (h *PricingHandler) GetProductSnapshots(c *gin.Context) {
	tenantID := getTenantID(c)
	productID, ok := parseProductIDParam(c)
	if !ok {
		return
	}

	var snapshots []models.ProductPricingSnapshot
	if err := h.gormDB().Where("tenant_id = ? AND product_id = ?", tenantID, productID).Order("created_at desc").Limit(30).Find(&snapshots).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar historico de precificacao"})
		return
	}
	c.JSON(http.StatusOK, snapshots)
}

func (h *PricingHandler) GetFixedCosts(c *gin.Context) {
	tenantID := getTenantID(c)
	var fixedCosts []models.TenantFixedCost
	if err := h.gormDB().Where("tenant_id = ?", tenantID).Order("is_active desc, name asc").Find(&fixedCosts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar custos fixos"})
		return
	}
	c.JSON(http.StatusOK, fixedCosts)
}

func (h *PricingHandler) SaveFixedCost(c *gin.Context) {
	tenantID := getTenantID(c)
	var input models.TenantFixedCostInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados invalidos: " + err.Error()})
		return
	}
	if strings.TrimSpace(input.AllocationBasis) == "" {
		input.AllocationBasis = "print_hours"
	}

	fixedCost := models.TenantFixedCost{
		TenantID:        tenantID,
		Name:            strings.TrimSpace(input.Name),
		MonthlyAmount:   input.MonthlyAmount,
		AllocationBasis: input.AllocationBasis,
		IsActive:        input.IsActive,
	}
	if err := h.gormDB().Create(&fixedCost).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar custo fixo"})
		return
	}
	c.JSON(http.StatusCreated, fixedCost)
}

func (h *PricingHandler) UpdateFixedCost(c *gin.Context) {
	tenantID := getTenantID(c)
	id, ok := parseIDParam(c, "cost_id")
	if !ok {
		return
	}
	var fixedCost models.TenantFixedCost
	if err := h.gormDB().Where("tenant_id = ? AND id = ?", tenantID, id).First(&fixedCost).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Custo fixo nao encontrado"})
		return
	}
	var input models.TenantFixedCostInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados invalidos: " + err.Error()})
		return
	}
	fixedCost.Name = strings.TrimSpace(input.Name)
	fixedCost.MonthlyAmount = input.MonthlyAmount
	fixedCost.AllocationBasis = input.AllocationBasis
	fixedCost.IsActive = input.IsActive
	if fixedCost.AllocationBasis == "" {
		fixedCost.AllocationBasis = "print_hours"
	}
	if err := h.gormDB().Save(&fixedCost).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao atualizar custo fixo"})
		return
	}
	c.JSON(http.StatusOK, fixedCost)
}

func (h *PricingHandler) DeleteFixedCost(c *gin.Context) {
	tenantID := getTenantID(c)
	id, ok := parseIDParam(c, "cost_id")
	if !ok {
		return
	}
	if err := h.gormDB().Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&models.TenantFixedCost{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao remover custo fixo"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Custo fixo removido"})
}
