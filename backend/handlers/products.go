package handlers

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"az3d-backend/config"
	"az3d-backend/database"
	"az3d-backend/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ProductHandler struct {
	cfg *config.Config
}

func NewProductHandler(cfg *config.Config) *ProductHandler {
	return &ProductHandler{cfg: cfg}
}

func withProductRelations(db *gorm.DB) *gorm.DB {
	return db.Preload("Category").Preload("ColorImages", func(db *gorm.DB) *gorm.DB {
		return db.Order("sort_order asc, id asc")
	}).Preload("Variants", func(db *gorm.DB) *gorm.DB {
		return db.Order("sort_order asc, id asc")
	}).Preload("ColorStocks", func(db *gorm.DB) *gorm.DB {
		return db.Order("color_name asc, id asc")
	})
}

func publishedProductQuery(query *gorm.DB, tenantID uint) *gorm.DB {
	return query.Where(
		"tenant_id = ? AND (status IS NULL OR status = '' OR LOWER(status) = 'active' OR (source_provider IS NOT NULL AND source_provider <> '') OR LOWER(status) NOT IN ('inactive', 'deleted', 'archived', 'paused'))",
		tenantID,
	)
}

func attachReviewSummaries(tenantID uint, products []models.Product) []models.Product {
	if len(products) == 0 {
		return products
	}

	productIDs := make([]uint, 0, len(products))
	for _, product := range products {
		productIDs = append(productIDs, product.ID)
	}

	type reviewAggregate struct {
		ProductID     uint
		AverageRating float64
		ReviewCount   int64
	}

	var aggregates []reviewAggregate
	database.DB.Model(&models.ProductReview{}).
		Select("product_id, AVG(rating) AS average_rating, COUNT(*) AS review_count").
		Where("tenant_id = ? AND product_id IN ?", tenantID, productIDs).
		Group("product_id").
		Scan(&aggregates)

	summaries := make(map[uint]models.ProductReviewSummary, len(aggregates))
	for _, aggregate := range aggregates {
		summaries[aggregate.ProductID] = models.ProductReviewSummary{
			AverageRating: aggregate.AverageRating,
			ReviewCount:   aggregate.ReviewCount,
		}
	}

	for i := range products {
		if summary, ok := summaries[products[i].ID]; ok {
			products[i].ReviewSummary = &summary
		}
	}

	return products
}

func attachReviewSummary(tenantID uint, product *models.Product) {
	products := attachReviewSummaries(tenantID, []models.Product{*product})
	if len(products) == 1 {
		*product = products[0]
	}
}

func attachSalesCounts(tenantID uint, products []models.Product) []models.Product {
	if len(products) == 0 {
		return products
	}

	productIDs := make([]uint, 0, len(products))
	for _, product := range products {
		productIDs = append(productIDs, product.ID)
	}

	type salesAggregate struct {
		ProductID uint  `gorm:"column:product_id"`
		TotalQty  int64 `gorm:"column:total_qty"`
	}

	salesMap := make(map[uint]int, len(productIDs))

	// 1. Vendas de pedidos diretos da loja (não cancelados)
	var regularAggs []salesAggregate
	database.DB.Table("order_items").
		Select("order_items.product_id, COALESCE(SUM(order_items.quantity), 0) AS total_qty").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where("orders.tenant_id = ? AND orders.status <> 'cancelled' AND order_items.product_id IN ?", tenantID, productIDs).
		Group("order_items.product_id").
		Scan(&regularAggs)

	for _, agg := range regularAggs {
		salesMap[agg.ProductID] += int(agg.TotalQty)
	}

	// 2. Vendas de pedidos de marketplaces externos vinculados
	var marketAggs []salesAggregate
	database.DB.Table("external_marketplace_order_items").
		Select("product_id, COALESCE(SUM(quantity), 0) AS total_qty").
		Where("tenant_id = ? AND product_id IS NOT NULL AND product_id IN ?", tenantID, productIDs).
		Group("product_id").
		Scan(&marketAggs)

	for _, agg := range marketAggs {
		salesMap[agg.ProductID] += int(agg.TotalQty)
	}

	for i := range products {
		products[i].SalesCount = salesMap[products[i].ID]
	}

	return products
}

func attachSalesCount(tenantID uint, product *models.Product) {
	products := attachSalesCounts(tenantID, []models.Product{*product})
	if len(products) == 1 {
		*product = products[0]
	}
}

func syncProductColorImages(tenantID uint, productID uint, inputs []models.ProductColorImageInput) error {
	if err := database.DB.Where("tenant_id = ? AND product_id = ?", tenantID, productID).Delete(&models.ProductColorImage{}).Error; err != nil {
		return err
	}

	for _, input := range inputs {
		colorName := strings.TrimSpace(input.ColorName)
		imageURL := strings.TrimSpace(input.ImageURL)
		if colorName == "" || imageURL == "" {
			continue
		}

		image := models.ProductColorImage{
			TenantID:  tenantID,
			ProductID: productID,
			ColorName: colorName,
			ImageURL:  imageURL,
			VideoURL:  strings.TrimSpace(input.VideoURL),
			SortOrder: input.SortOrder,
		}
		if err := database.DB.Create(&image).Error; err != nil {
			return err
		}
	}

	return nil
}

func syncProductVariants(tenantID uint, productID uint, inputs []models.ProductVariantInput) error {
	if err := database.DB.Where("tenant_id = ? AND product_id = ?", tenantID, productID).Delete(&models.ProductVariant{}).Error; err != nil {
		return err
	}

	for _, input := range inputs {
		colorName := strings.TrimSpace(input.ColorName)
		variationName := strings.TrimSpace(input.VariationName)
		if variationName == "" {
			variationName = colorName
		}
		if colorName == "" {
			colorName = variationName
		}
		if colorName == "" || input.Price <= 0 {
			continue
		}

		variant := models.ProductVariant{
			TenantID:      tenantID,
			ProductID:     productID,
			ColorName:     colorName,
			VariationName: variationName,
			Attributes:    defaultString(input.Attributes, "[]"),
			Price:         input.Price,
			Material:      strings.TrimSpace(input.Material),
			LayerHeight:   strings.TrimSpace(input.LayerHeight),
			PrintTime:     strings.TrimSpace(input.PrintTime),
			Weight:        strings.TrimSpace(input.Weight),
			IsActive:      input.IsActive,
			SortOrder:     input.SortOrder,
		}
		if err := database.DB.Create(&variant).Error; err != nil {
			return err
		}
	}

	return nil
}

func syncProductColorStocks(tenantID uint, productID uint, inputs []models.ProductColorStockInput) error {
	if err := database.DB.Where("tenant_id = ? AND product_id = ?", tenantID, productID).Delete(&models.ProductColorStock{}).Error; err != nil {
		return err
	}

	for _, input := range inputs {
		colorName := strings.TrimSpace(input.ColorName)
		if colorName == "" {
			continue
		}

		stock := models.ProductColorStock{
			TenantID:  tenantID,
			ProductID: productID,
			ColorName: colorName,
			StockQty:  input.StockQty,
		}
		if err := database.DB.Create(&stock).Error; err != nil {
			return err
		}
	}

	return nil
}

func createStockMovement(db *gorm.DB, tenantID uint, productID uint, orderID *uint, colorName string, movementType string, delta int, quantityAfter int, reason string) error {
	if delta == 0 && movementType != "snapshot" {
		return nil
	}
	movement := models.StockMovement{
		TenantID:      tenantID,
		ProductID:     productID,
		OrderID:       orderID,
		ColorName:     strings.TrimSpace(colorName),
		MovementType:  movementType,
		QuantityDelta: delta,
		QuantityAfter: quantityAfter,
		Reason:        strings.TrimSpace(reason),
	}
	return db.Create(&movement).Error
}

func productColorStockMap(tenantID uint, productID uint) map[string]int {
	var rows []models.ProductColorStock
	database.DB.Where("tenant_id = ? AND product_id = ?", tenantID, productID).Find(&rows)
	result := make(map[string]int, len(rows))
	for _, row := range rows {
		result[strings.TrimSpace(row.ColorName)] = row.StockQty
	}
	return result
}

func getCustomerUserID(c *gin.Context) (uint, bool) {
	role, exists := c.Get("userRole")
	if !exists || role != "customer" {
		c.JSON(http.StatusForbidden, gin.H{"error": "Apenas compradores podem avaliar ou favoritar produtos"})
		return 0, false
	}

	userID, ok := getUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Usuario nao autenticado"})
		return 0, false
	}

	return userID, true
}

func (h *ProductHandler) GetStockMovements(c *gin.Context) {
	tenantID := getTenantID(c)
	query := database.DB.Preload("Product").Where("tenant_id = ?", tenantID)
	if productID := c.Query("product_id"); productID != "" {
		query = query.Where("product_id = ?", productID)
	}

	var movements []models.StockMovement
	if err := query.Order("created_at desc").Limit(100).Find(&movements).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar historico de estoque"})
		return
	}

	c.JSON(http.StatusOK, movements)
}

func (h *ProductHandler) GetStockAlerts(c *gin.Context) {
	tenantID := getTenantID(c)
	threshold := 3
	if raw := strings.TrimSpace(c.Query("threshold")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			threshold = parsed
		}
	}

	var products []models.Product
	if err := withProductRelations(database.DB).Where("tenant_id = ?", tenantID).Order("stock_qty asc, title asc").Find(&products).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar alertas de estoque"})
		return
	}

	alerts := make([]gin.H, 0)
	for _, product := range products {
		if len(product.ColorStocks) > 0 {
			for _, stock := range product.ColorStocks {
				if stock.StockQty <= threshold {
					alerts = append(alerts, gin.H{
						"product_id": product.ID,
						"product":    product,
						"color_name": stock.ColorName,
						"stock_qty":  stock.StockQty,
						"threshold":  threshold,
						"severity":   stockAlertSeverity(stock.StockQty),
					})
				}
			}
			continue
		}
		if product.StockQty <= threshold {
			alerts = append(alerts, gin.H{
				"product_id": product.ID,
				"product":    product,
				"color_name": "",
				"stock_qty":  product.StockQty,
				"threshold":  threshold,
				"severity":   stockAlertSeverity(product.StockQty),
			})
		}
	}

	c.JSON(http.StatusOK, alerts)
}

func stockAlertSeverity(qty int) string {
	if qty <= 0 {
		return "out"
	}
	if qty <= 2 {
		return "critical"
	}
	return "low"
}

func (h *ProductHandler) AdjustStock(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.StockAdjustmentInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados de estoque invalidos: " + err.Error()})
		return
	}

	color := strings.TrimSpace(input.ColorName)
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "Ajuste manual no admin"
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var product models.Product
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ?", tenantID).First(&product, input.ProductID).Error; err != nil {
			return err
		}

		if color != "" {
			var stock models.ProductColorStock
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND product_id = ? AND color_name = ?", tenantID, product.ID, color).First(&stock).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				stock = models.ProductColorStock{TenantID: tenantID, ProductID: product.ID, ColorName: color}
				if err := tx.Create(&stock).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			delta := input.StockQty - stock.StockQty
			stock.StockQty = input.StockQty
			if err := tx.Save(&stock).Error; err != nil {
				return err
			}
			var totalColorStock int64
			if err := tx.Model(&models.ProductColorStock{}).Where("tenant_id = ? AND product_id = ?", tenantID, product.ID).Select("COALESCE(SUM(stock_qty), 0)").Scan(&totalColorStock).Error; err != nil {
				return err
			}
			product.StockQty = int(totalColorStock)
			product.InStock = product.StockQty > 0
			if err := tx.Save(&product).Error; err != nil {
				return err
			}
			return createStockMovement(tx, tenantID, product.ID, nil, color, "manual_adjustment", delta, stock.StockQty, reason)
		}

		delta := input.StockQty - product.StockQty
		product.StockQty = input.StockQty
		product.InStock = input.StockQty > 0
		if err := tx.Save(&product).Error; err != nil {
			return err
		}
		return createStockMovement(tx, tenantID, product.ID, nil, "", "manual_adjustment", delta, product.StockQty, reason)
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Produto nao encontrado"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao ajustar estoque"})
		return
	}

	var product models.Product
	withProductRelations(database.DB).Where("tenant_id = ?", tenantID).First(&product, input.ProductID)
	c.JSON(http.StatusOK, product)
}

func parseProductIDParam(c *gin.Context) (uint, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de produto invalido"})
		return 0, false
	}
	return uint(id), true
}

func ensureTenantProduct(tenantID uint, productID uint) bool {
	var count int64
	database.DB.Model(&models.Product{}).Where("tenant_id = ? AND id = ?", tenantID, productID).Count(&count)
	return count > 0
}

func customerPurchasedProduct(tenantID uint, userID uint, productID uint) bool {
	var count int64
	database.DB.Table("order_items").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where("orders.tenant_id = ? AND orders.user_id = ? AND order_items.product_id = ? AND orders.status <> ?", tenantID, userID, productID, "cancelled").
		Count(&count)
	return count > 0
}

// GET /api/categories
func (h *ProductHandler) GetCategories(c *gin.Context) {
	tenantID := getTenantID(c)
	var categories []models.Category
	if err := database.DB.Where("tenant_id = ?", tenantID).Find(&categories).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar categorias"})
		return
	}
	c.JSON(http.StatusOK, categories)
}

// GET /api/products
func (h *ProductHandler) GetProducts(c *gin.Context) {
	tenantID := getTenantID(c)
	categorySlug := strings.TrimSpace(c.Query("category"))
	searchQuery := strings.TrimSpace(c.Query("q"))
	pageStr := strings.TrimSpace(c.Query("page"))
	limitStr := strings.TrimSpace(c.Query("limit"))
	isPaginated := c.Query("paginated") == "true" || pageStr != ""

	// Produtos publicados continuam visiveis mesmo sem estoque para que a loja
	// possa sinalizar indisponibilidade. Anuncios importados de marketplaces sao
	// publicados automaticamente, independentemente do status externo do anuncio.
	query := publishedProductQuery(database.DB.Model(&models.Product{}), tenantID)

	if categorySlug != "" && strings.ToLower(categorySlug) != "todas" {
		var category models.Category
		if err := database.DB.Where("tenant_id = ? AND LOWER(slug) = ?", tenantID, strings.ToLower(categorySlug)).First(&category).Error; err == nil {
			query = query.Where("category_id = ?", category.ID)
		}
	}

	if searchQuery != "" {
		searchTerm := "%" + strings.ToLower(searchQuery) + "%"
		query = query.Where("LOWER(title) LIKE ? OR LOWER(description) LIKE ? OR LOWER(material) LIKE ?", searchTerm, searchTerm, searchTerm)
	}

	var totalCount int64
	if err := query.Count(&totalCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao contar produtos"})
		return
	}

	c.Header("X-Total-Count", strconv.FormatInt(totalCount, 10))

	sortBy := c.Query("sort")
	switch sortBy {
	case "price_asc":
		query = query.Order("price asc, id asc")
	case "price_desc":
		query = query.Order("price desc, id asc")
	case "name":
		query = query.Order("title asc, id asc")
	case "featured":
		query = query.Order("in_stock desc, id desc")
	default:
		query = query.Order("in_stock desc, id desc")
	}

	if isPaginated {
		page := 1
		if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
			page = p
		}
		limit := 12
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
			if limit > 100 {
				limit = 100
			}
		}

		offset := (page - 1) * limit
		totalPages := int(math.Ceil(float64(totalCount) / float64(limit)))
		if totalPages == 0 {
			totalPages = 1
		}
		hasMore := page < totalPages

		c.Header("X-Total-Pages", strconv.Itoa(totalPages))
		c.Header("X-Current-Page", strconv.Itoa(page))
		c.Header("X-Page-Size", strconv.Itoa(limit))
		c.Header("X-Has-More", strconv.FormatBool(hasMore))

		var products []models.Product
		if err := withProductRelations(query).Offset(offset).Limit(limit).Find(&products).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar produtos"})
			return
		}

		items := attachSalesCounts(tenantID, attachReviewSummaries(tenantID, ensureWebPProducts(products)))
		c.JSON(http.StatusOK, gin.H{
			"items":       items,
			"total":       totalCount,
			"page":        page,
			"limit":       limit,
			"total_pages": totalPages,
			"has_more":    hasMore,
		})
		return
	}

	var products []models.Product
	if err := withProductRelations(query).Find(&products).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar produtos"})
		return
	}

	c.JSON(http.StatusOK, attachSalesCounts(tenantID, attachReviewSummaries(tenantID, ensureWebPProducts(products))))
}

func optimizeProductWebPURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "http://") {
		u = "https://" + strings.TrimPrefix(u, "http://")
	}
	if strings.Contains(u, "mlstatic.com") || strings.Contains(u, "mercadolibre.com") {
		parts := strings.SplitN(u, "?", 2)
		base := parts[0]
		baseLower := strings.ToLower(base)
		if strings.HasSuffix(baseLower, ".jpg") {
			base = base[:len(base)-4] + ".webp"
		} else if strings.HasSuffix(baseLower, ".jpeg") {
			base = base[:len(base)-5] + ".webp"
		} else if strings.HasSuffix(baseLower, ".png") {
			base = base[:len(base)-4] + ".webp"
		}
		if len(parts) > 1 {
			return base + "?" + parts[1]
		}
		return base
	}
	return u
}

func ensureWebPProducts(products []models.Product) []models.Product {
	for i := range products {
		products[i].ImageURL = optimizeProductWebPURL(products[i].ImageURL)
		for j := range products[i].ColorImages {
			products[i].ColorImages[j].ImageURL = optimizeProductWebPURL(products[i].ColorImages[j].ImageURL)
		}
	}
	return products
}

func ensureWebPProduct(product *models.Product) *models.Product {
	if product == nil {
		return nil
	}
	product.ImageURL = optimizeProductWebPURL(product.ImageURL)
	for j := range product.ColorImages {
		product.ColorImages[j].ImageURL = optimizeProductWebPURL(product.ColorImages[j].ImageURL)
	}
	return product
}

// GET /api/products/:id
func (h *ProductHandler) GetProductByID(c *gin.Context) {
	tenantID := getTenantID(c)
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de produto inválido"})
		return
	}

	var product models.Product
	if err := withProductRelations(publishedProductQuery(database.DB, tenantID)).First(&product, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Produto não encontrado"})
		return
	}

	ensureWebPProduct(&product)
	attachReviewSummary(tenantID, &product)
	attachSalesCount(tenantID, &product)
	c.JSON(http.StatusOK, product)
}

// --- ROTAS ADMINISTRATIVAS ---

// GET /api/admin/products
func (h *ProductHandler) GetAdminProducts(c *gin.Context) {
	tenantID := getTenantID(c)
	searchQuery := c.Query("q")
	pageStr := strings.TrimSpace(c.Query("page"))
	limitStr := strings.TrimSpace(c.Query("limit"))
	isPaginated := c.Query("paginated") == "true" || pageStr != ""

	query := database.DB.Model(&models.Product{}).Where("tenant_id = ?", tenantID)
	if searchQuery != "" {
		searchTerm := "%" + strings.ToLower(searchQuery) + "%"
		query = query.Where("LOWER(title) LIKE ? OR LOWER(description) LIKE ? OR LOWER(material) LIKE ?", searchTerm, searchTerm, searchTerm)
	}

	var totalCount int64
	if err := query.Count(&totalCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao contar produtos do admin"})
		return
	}

	c.Header("X-Total-Count", strconv.FormatInt(totalCount, 10))

	query = query.Order("created_at desc")

	if isPaginated {
		page := 1
		if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
			page = p
		}
		limit := 20
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
			if limit > 100 {
				limit = 100
			}
		}

		offset := (page - 1) * limit
		totalPages := int(math.Ceil(float64(totalCount) / float64(limit)))
		if totalPages == 0 {
			totalPages = 1
		}
		hasMore := page < totalPages

		c.Header("X-Total-Pages", strconv.Itoa(totalPages))
		c.Header("X-Current-Page", strconv.Itoa(page))
		c.Header("X-Page-Size", strconv.Itoa(limit))
		c.Header("X-Has-More", strconv.FormatBool(hasMore))

		var products []models.Product
		if err := withProductRelations(query).Offset(offset).Limit(limit).Find(&products).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar produtos do admin"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"items":       attachSalesCounts(tenantID, attachReviewSummaries(tenantID, products)),
			"total":       totalCount,
			"page":        page,
			"limit":       limit,
			"total_pages": totalPages,
			"has_more":    hasMore,
		})
		return
	}

	var products []models.Product
	if err := withProductRelations(query).Find(&products).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar produtos do admin"})
		return
	}

	c.JSON(http.StatusOK, attachSalesCounts(tenantID, attachReviewSummaries(tenantID, products)))
}

// POST /api/admin/products
func (h *ProductHandler) CreateProduct(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.ProductInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados inválidos: " + err.Error()})
		return
	}

	// Gerar slug amigável se não for fornecido
	slug := input.Slug
	if slug == "" {
		slug = strconv.FormatInt(int64(input.CategoryID), 10) + "-" + strconv.FormatInt(int64(input.Price), 10)
	}

	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "active"
	}

	if input.Pricing != nil {
		_, pricingResult := calculatePricingForTenant(tenantID, *input.Pricing)
		input.Price = math.Round(pricingResult.SuggestedPrice*100) / 100
	}

	product := models.Product{
		TenantID:            tenantID,
		Title:               input.Title,
		Slug:                slug,
		SKU:                 strings.TrimSpace(input.SKU),
		Description:         input.Description,
		Price:               input.Price,
		ImageURL:            input.ImageURL,
		VideoURL:            strings.TrimSpace(input.VideoURL),
		CategoryID:          input.CategoryID,
		Material:            input.Material,
		LayerHeight:         input.LayerHeight,
		PrintTime:           input.PrintTime,
		Dimensions:          input.Dimensions,
		Weight:              input.Weight,
		InStock:             input.InStock,
		StockQty:            input.StockQty,
		Status:              status,
		FiscalTitle:         strings.TrimSpace(input.FiscalTitle),
		FiscalEAN:           firstNonEmpty(strings.TrimSpace(input.FiscalEAN), "SEM GTIN"),
		FiscalNCM:           firstNonEmpty(strings.TrimSpace(input.FiscalNCM), "39264000"),
		FiscalCEST:          strings.TrimSpace(input.FiscalCEST),
		FiscalUnit:          strings.ToUpper(firstNonEmpty(strings.TrimSpace(input.FiscalUnit), "UN")),
		FiscalCSOSN:         firstNonEmpty(strings.TrimSpace(input.FiscalCSOSN), "400"),
		FiscalNetWeightKG:   parseWeightToKG(input.Weight),
		FiscalGrossWeightKG: defaultGrossWeightKG(parseWeightToKG(input.Weight)),
	}
	if input.FiscalOrigin != nil {
		product.FiscalOrigin = *input.FiscalOrigin
	}
	if input.FiscalNetWeightKG != nil && *input.FiscalNetWeightKG >= 0 {
		product.FiscalNetWeightKG = *input.FiscalNetWeightKG
	}
	if input.FiscalGrossWeightKG != nil && *input.FiscalGrossWeightKG >= 0 {
		product.FiscalGrossWeightKG = *input.FiscalGrossWeightKG
	}

	if err := database.DB.Create(&product).Error; err != nil {
		if isDuplicateKeyError(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "Já existe um produto com o mesmo SKU ou slug cadastrado. Altere o SKU ou título."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao criar produto: " + err.Error()})
		return
	}
	if product.SKU == "" {
		product.SKU = fmt.Sprintf("AZ3D-%d-%d", tenantID, product.ID)
		if err := database.DB.Save(&product).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao gerar SKU do produto"})
			return
		}
	}

	if err := syncProductColorImages(tenantID, product.ID, input.ColorImages); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar imagens por cor: " + err.Error()})
		return
	}
	if err := syncProductVariants(tenantID, product.ID, input.Variants); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar variacoes: " + err.Error()})
		return
	}
	if err := syncProductColorStocks(tenantID, product.ID, input.ColorStocks); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar estoque por cor: " + err.Error()})
		return
	}
	if input.Pricing != nil {
		if err := createProductPricingSnapshot(tenantID, product.ID, *input.Pricing); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar historico de precificacao: " + err.Error()})
			return
		}
	}

	withProductRelations(database.DB).First(&product, product.ID)
	c.JSON(http.StatusCreated, product)
}

// PUT /api/admin/products/:id
func (h *ProductHandler) UpdateProduct(c *gin.Context) {
	tenantID := getTenantID(c)
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de produto invalido"})
		return
	}

	var product models.Product
	if err := database.DB.Where("tenant_id = ?", tenantID).First(&product, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Produto nao encontrado"})
		return
	}
	previousStockQty := product.StockQty
	previousColorStocks := productColorStockMap(tenantID, product.ID)

	var input models.ProductInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados invalidos: " + err.Error()})
		return
	}

	product.Title = input.Title
	if input.Slug != "" {
		product.Slug = input.Slug
	}
	if strings.TrimSpace(input.SKU) != "" {
		product.SKU = strings.TrimSpace(input.SKU)
	} else if product.SKU == "" {
		product.SKU = fmt.Sprintf("AZ3D-%d-%d", tenantID, product.ID)
	}
	product.Description = input.Description
	if input.Pricing != nil {
		_, pricingResult := calculatePricingForTenant(tenantID, *input.Pricing)
		product.Price = math.Round(pricingResult.SuggestedPrice*100) / 100
	} else {
		product.Price = input.Price
	}
	if input.ImageURL != "" {
		product.ImageURL = input.ImageURL
	}
	product.VideoURL = strings.TrimSpace(input.VideoURL)
	if input.CategoryID > 0 {
		product.CategoryID = input.CategoryID
	}
	if input.Material != "" {
		product.Material = input.Material
	}
	if input.LayerHeight != "" {
		product.LayerHeight = input.LayerHeight
	}
	if input.PrintTime != "" {
		product.PrintTime = input.PrintTime
	}
	if input.Dimensions != "" {
		product.Dimensions = input.Dimensions
	}
	if input.Weight != "" {
		product.Weight = input.Weight
	}
	product.InStock = input.InStock
	product.StockQty = input.StockQty
	if input.Status != "" {
		product.Status = input.Status
	}
	if strings.TrimSpace(input.FiscalTitle) != "" {
		product.FiscalTitle = strings.TrimSpace(input.FiscalTitle)
	}
	if strings.TrimSpace(input.FiscalEAN) != "" {
		product.FiscalEAN = strings.TrimSpace(input.FiscalEAN)
	}
	if strings.TrimSpace(input.FiscalNCM) != "" {
		product.FiscalNCM = strings.TrimSpace(input.FiscalNCM)
	}
	if strings.TrimSpace(input.FiscalCEST) != "" {
		product.FiscalCEST = strings.TrimSpace(input.FiscalCEST)
	}
	if strings.TrimSpace(input.FiscalUnit) != "" {
		product.FiscalUnit = strings.ToUpper(strings.TrimSpace(input.FiscalUnit))
	}
	if input.FiscalOrigin != nil {
		product.FiscalOrigin = *input.FiscalOrigin
	}
	if strings.TrimSpace(input.FiscalCSOSN) != "" {
		product.FiscalCSOSN = strings.TrimSpace(input.FiscalCSOSN)
	}
	if input.FiscalNetWeightKG != nil && *input.FiscalNetWeightKG >= 0 {
		product.FiscalNetWeightKG = *input.FiscalNetWeightKG
	}
	if input.FiscalGrossWeightKG != nil && *input.FiscalGrossWeightKG >= 0 {
		product.FiscalGrossWeightKG = *input.FiscalGrossWeightKG
	}

	if err := database.DB.Save(&product).Error; err != nil {
		if isDuplicateKeyError(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "Já existe outro produto cadastrado com o mesmo SKU ou slug."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao atualizar produto: " + err.Error()})
		return
	}
	if previousStockQty != product.StockQty {
		_ = createStockMovement(database.DB, tenantID, product.ID, nil, "", "manual_adjustment", product.StockQty-previousStockQty, product.StockQty, "Ajuste no cadastro do produto")
	}

	if err := syncProductColorImages(tenantID, product.ID, input.ColorImages); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar imagens por cor"})
		return
	}
	if err := syncProductVariants(tenantID, product.ID, input.Variants); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar variacoes"})
		return
	}
	if err := syncProductColorStocks(tenantID, product.ID, input.ColorStocks); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar estoque por cor"})
		return
	}
	for _, stockInput := range input.ColorStocks {
		colorName := strings.TrimSpace(stockInput.ColorName)
		if colorName == "" {
			continue
		}
		previousQty := previousColorStocks[colorName]
		if previousQty != stockInput.StockQty {
			_ = createStockMovement(database.DB, tenantID, product.ID, nil, colorName, "manual_adjustment", stockInput.StockQty-previousQty, stockInput.StockQty, "Ajuste no cadastro do produto")
		}
	}
	if input.Pricing != nil {
		if err := createProductPricingSnapshot(tenantID, product.ID, *input.Pricing); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar historico de precificacao"})
			return
		}
	}

	withProductRelations(database.DB).First(&product, product.ID)
	c.JSON(http.StatusOK, product)
}

// GET /api/products/:id/reviews
func (h *ProductHandler) GetProductReviews(c *gin.Context) {
	tenantID := getTenantID(c)
	productID, ok := parseProductIDParam(c)
	if !ok {
		return
	}

	if !ensureTenantProduct(tenantID, productID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Produto nao encontrado"})
		return
	}

	var reviews []models.ProductReview
	if err := database.DB.Preload("User").Where("tenant_id = ? AND product_id = ?", tenantID, productID).Order("created_at desc").Find(&reviews).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar avaliacoes"})
		return
	}

	c.JSON(http.StatusOK, reviews)
}

// GET /api/products/:id/review-eligibility
func (h *ProductHandler) GetReviewEligibility(c *gin.Context) {
	tenantID := getTenantID(c)
	productID, ok := parseProductIDParam(c)
	if !ok {
		return
	}

	userID, ok := getCustomerUserID(c)
	if !ok {
		return
	}

	role, _ := c.Get("userRole")
	isAdmin := role == "admin" || role == "master"
	purchased := customerPurchasedProduct(tenantID, userID, productID)

	c.JSON(http.StatusOK, gin.H{
		"can_review":        purchased || isAdmin,
		"is_verified_buyer": purchased,
		"is_admin":          isAdmin,
	})
}

// POST /api/products/:id/reviews
func (h *ProductHandler) UpsertProductReview(c *gin.Context) {
	tenantID := getTenantID(c)
	productID, ok := parseProductIDParam(c)
	if !ok {
		return
	}

	userID, ok := getCustomerUserID(c)
	if !ok {
		return
	}

	if !ensureTenantProduct(tenantID, productID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Produto nao encontrado"})
		return
	}

	purchased := customerPurchasedProduct(tenantID, userID, productID)
	role, _ := c.Get("userRole")
	isAdmin := role == "admin" || role == "master"

	if !purchased && !isAdmin {
		c.JSON(http.StatusForbidden, gin.H{"error": "Somente clientes que compraram este produto podem avaliá-lo."})
		return
	}

	var input models.ProductReviewInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados da avaliacao invalidos: " + err.Error()})
		return
	}

	var review models.ProductReview
	err := database.DB.Where("tenant_id = ? AND product_id = ? AND user_id = ?", tenantID, productID, userID).First(&review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		review = models.ProductReview{
			TenantID:        tenantID,
			ProductID:       productID,
			UserID:          userID,
			Rating:          input.Rating,
			Comment:         strings.TrimSpace(input.Comment),
			ImageURL:        strings.TrimSpace(input.ImageURL),
			IsVerifiedBuyer: purchased,
		}
		if err := database.DB.Create(&review).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar avaliacao"})
			return
		}
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar avaliacao"})
		return
	} else {
		review.Rating = input.Rating
		review.Comment = strings.TrimSpace(input.Comment)
		review.ImageURL = strings.TrimSpace(input.ImageURL)
		review.IsVerifiedBuyer = purchased
		if err := database.DB.Save(&review).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao atualizar avaliacao"})
			return
		}
	}

	_ = database.DB.Preload("User").First(&review, review.ID)
	c.JSON(http.StatusOK, review)
}

// POST /api/products/:id/favorite
func (h *ProductHandler) AddProductFavorite(c *gin.Context) {
	tenantID := getTenantID(c)
	productID, ok := parseProductIDParam(c)
	if !ok {
		return
	}

	userID, ok := getCustomerUserID(c)
	if !ok {
		return
	}

	if !ensureTenantProduct(tenantID, productID) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Produto nao encontrado"})
		return
	}

	favorite := models.ProductFavorite{TenantID: tenantID, ProductID: productID, UserID: userID}
	if err := database.DB.Where("tenant_id = ? AND product_id = ? AND user_id = ?", tenantID, productID, userID).FirstOrCreate(&favorite).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao favoritar produto"})
		return
	}

	c.JSON(http.StatusOK, favorite)
}

// DELETE /api/products/:id/favorite
func (h *ProductHandler) RemoveProductFavorite(c *gin.Context) {
	tenantID := getTenantID(c)
	productID, ok := parseProductIDParam(c)
	if !ok {
		return
	}

	userID, ok := getCustomerUserID(c)
	if !ok {
		return
	}

	if err := database.DB.Where("tenant_id = ? AND product_id = ? AND user_id = ?", tenantID, productID, userID).Delete(&models.ProductFavorite{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao remover favorito"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Favorito removido com sucesso"})
}

// GET /api/favorites
func (h *ProductHandler) GetMyFavorites(c *gin.Context) {
	tenantID := getTenantID(c)
	userID, ok := getCustomerUserID(c)
	if !ok {
		return
	}

	var favorites []models.ProductFavorite
	if err := database.DB.Preload("Product.Category").Preload("Product.ColorImages", func(db *gorm.DB) *gorm.DB {
		return db.Order("sort_order asc, id asc")
	}).Where("tenant_id = ? AND user_id = ?", tenantID, userID).Order("created_at desc").Find(&favorites).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar favoritos"})
		return
	}

	c.JSON(http.StatusOK, favorites)
}

// POST /api/admin/uploads/products
func (h *ProductHandler) UploadProductImage(c *gin.Context) {
	tenantID := getTenantID(c)
	file, err := c.FormFile("image")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Imagem nao enviada"})
		return
	}
	if h.cfg != nil && h.cfg.MaxUploadBytes > 0 && file.Size > h.cfg.MaxUploadBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Imagem acima do tamanho maximo permitido"})
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowed := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}
	if !allowed[ext] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Formato de imagem invalido"})
		return
	}

	dir := filepath.Join("uploads", "products", strconv.Itoa(int(tenantID)))
	if err := os.MkdirAll(dir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao preparar diretorio de upload"})
		return
	}

	filename := fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)
	destination := filepath.Join(dir, filename)
	if err := c.SaveUploadedFile(file, destination); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar imagem"})
		return
	}

	publicURL := "/" + filepath.ToSlash(destination)
	c.JSON(http.StatusCreated, gin.H{"url": publicURL})
}

// DELETE /api/admin/products/:id
func (h *ProductHandler) DeleteProduct(c *gin.Context) {
	tenantID := getTenantID(c)
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de produto inválido"})
		return
	}

	var product models.Product
	if err := database.DB.Where("tenant_id = ?", tenantID).First(&product, id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Produto não encontrado"})
		return
	}

	if err := database.DB.Delete(&product).Error; err != nil {
		if isForeignKeyError(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "Não é possível excluir este produto pois ele possui pedidos ou histórico associados. Você pode desativá-lo alterando seu status para inativo."})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao excluir produto: " + err.Error()})
		return
	}

	// Remover qualquer mapeamento de marketplace associado a este produto para evitar re-importação automática
	_ = database.DB.Where("tenant_id = ? AND product_id = ?", tenantID, product.ID).Delete(&models.MarketplaceProductMapping{}).Error

	c.JSON(http.StatusOK, gin.H{"message": "Produto removido com sucesso"})
}

// POST /api/admin/categories
func (h *ProductHandler) CreateCategory(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.CategoryInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados inválidos: " + err.Error()})
		return
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "O nome da categoria é obrigatório."})
		return
	}

	slug := strings.TrimSpace(input.Slug)
	if slug == "" {
		slug = name
	}

	icon := strings.TrimSpace(input.Icon)
	if icon == "" {
		icon = "box"
	}

	// Verificar previamente se já existe categoria com o mesmo nome ou slug para este tenant
	var existing models.Category
	if err := database.DB.Where("tenant_id = ? AND (LOWER(TRIM(name)) = LOWER(?) OR LOWER(TRIM(slug)) = LOWER(?))", tenantID, name, slug).First(&existing).Error; err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Já existe uma categoria cadastrada com o nome \"%s\". Escolha um nome diferente.", name)})
		return
	}

	category := models.Category{
		TenantID:    tenantID,
		Name:        name,
		Slug:        slug,
		Description: strings.TrimSpace(input.Description),
		Icon:        icon,
	}

	if err := database.DB.Create(&category).Error; err != nil {
		if isDuplicateKeyError(err) {
			c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Já existe uma categoria cadastrada com o nome \"%s\". Escolha um nome diferente.", name)})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar categoria no banco: " + err.Error()})
		return
	}

	c.JSON(http.StatusCreated, category)
}
