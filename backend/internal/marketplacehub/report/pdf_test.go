package report

import (
	"bytes"
	"testing"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

func TestGenerateStoreMetricsPDF_ProducesValidMultiSectionPDF(t *testing.T) {
	qHigh := 86.0
	qLow := 54.0
	expScore := 50

	sample := domain.StoreMetricsReport{
		Marketplace: domain.MarketplaceMercadoLivre,
		AccountKey:  "default",
		GeneratedAt: time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC),
		PeriodDays:  30,
		Seller: domain.SellerProfileMetrics{
			UserID:               "123456789",
			Nickname:             "MINHA_LOJA_BR",
			SiteID:               "MLB",
			UserProductSeller:    true,
			ReputationLevelID:    "4_light_green",
			ReputationLabel:      "Verde Claro (4/5)",
			PowerSellerStatus:    "",
			Protected:            true,
			RealLevelID:          "3_yellow",
			ProtectionEndDate:    "2026-12-31",
			HistoricCompleted:    410,
			HistoricCanceled:     18,
			HistoricTotal:        428,
			RatingPositive:       0.92,
			SalesPeriod:          "60 days",
			SalesCompleted:       82,
			ClaimsRate:           0.012,
			ClaimsCount:          1,
			ClaimsRealRate:       0.032,
			ClaimsRealCount:      3,
			DelayedHandlingRate:  0.085,
			DelayedHandlingCount: 7,
			CancellationsRate:    0.018,
			CancellationsCount:   2,
		},
		Traffic: domain.TrafficMetrics{
			TotalVisits:    4820,
			AvgDailyVisits: 160.67,
			DailySeries: []domain.DailyVisitsPoint{
				{Date: "2026-11-25", Visits: 120},
				{Date: "2026-11-26", Visits: 155},
				{Date: "2026-11-27", Visits: 240},
				{Date: "2026-11-28", Visits: 195},
				{Date: "2026-11-29", Visits: 140},
				{Date: "2026-11-30", Visits: 180},
				{Date: "2026-12-01", Visits: 210},
			},
		},
		Sales: domain.SalesMetrics{
			PeriodOrders:      64,
			PaidOrders:        61,
			CanceledOrders:    3,
			UnitsSold:         74,
			GrossRevenue:      14890.50,
			TotalSaleFees:     2812.30,
			FeeSharePct:       18.89,
			AvgTicket:         244.11,
			CurrencyID:        "BRL",
			ConversionRatePct: 1.27,
		},
		Questions: domain.QuestionsMetrics{
			TotalRecent:           42,
			UnansweredCount:       4,
			AnsweredSample:        38,
			AvgResponseMinutes:    48.5,
			MedianResponseMinutes: 22.0,
			UnansweredOldestHours: 6.4,
			TopUnansweredItems: []domain.ItemQuestionCount{
				{ItemID: "MLB7513260754", Title: "Cafeteira Expressa Inox 110V", Count: 3},
				{ItemID: "MLB7513269999", Title: "Moedor de Café Elétrico", Count: 1},
			},
		},
		Catalog: domain.CatalogSummary{
			TotalItems:               48,
			ActiveItems:              35,
			PausedItems:              10,
			UnderReviewItems:         1,
			ClosedItems:              2,
			AnalyzedItems:            35,
			MissingGTINCount:         6,
			UnhealthyExposureCount:   2,
			WarningExposureCount:     3,
			FreeShippingCount:        16,
			FulfillmentCount:         4,
			FlexCount:                2,
			CatalogListingCount:      9,
			ClassicCount:             20,
			PremiumCount:             15,
			LowStockCount:            5,
			OutOfStockActiveCount:    0,
			LowPictureCount:          11,
			QualityEvaluatedCount:    35,
			AvgQualityScore:          68.4,
			QualityBasicCount:        7,
			QualitySatisfactoryCount: 16,
			QualityProfessionalCount: 12,
		},
		TopPerformers: []domain.ListingMetric{
			{
				ID: "MLB7513260754", Title: "Cafeteira Expressa Inox 110V Profissional",
				Price: 399.90, PeriodVisits: 920, PeriodOrders: 24, ConversionRatePct: 2.61,
				AvailableQuantity: 12, QualityScore: &qHigh,
			},
		},
		NeedsAttention: []domain.ListingMetric{
			{
				ID: "MLB7513269999", Title: "Moedor de Café Elétrico Compacto",
				Price: 159.90, PeriodVisits: 410, PeriodOrders: 1, ConversionRatePct: 0.24,
				AvailableQuantity: 2, QualityScore: &qLow, HealthGauge: "unhealthy",
				PurchaseExpScore:   &expScore,
				PurchaseExpProblem: "Produto chegou avariado",
				AttentionReasons:   []string{"Perdendo exposição", "Qualidade baixa (54/100)", "Sem GTIN/EAN"},
			},
		},
		Recommendations: []domain.ImprovementRecommendation{
			{
				Priority:      "critica",
				Category:      "Reputação",
				Title:         "Reduzir reclamações reais antes do fim da proteção",
				Evidence:      "Taxa real em 3,20% (limite Verde MLB: <= 2,00%).",
				Impact:        "Evita queda imediata para Amarelo ao encerrar a proteção.",
				ActionSteps:   []string{"Reforçar embalagem do SKU MLB7513269999.", "Atualizar ficha técnica com voltagem e dimensões."},
				AffectedItems: []string{"MLB7513269999"},
			},
			{
				Priority:    "alta",
				Category:    "Conversão",
				Title:       "Otimizar anúncios com tráfego alto e conversão abaixo de 1,5%",
				Evidence:    "Conversão geral em 1,27% com 410 visitas em 1 venda no item MLB7513269999.",
				Impact:      "Aumenta vendas sem ampliar investimento em anúncios patrocinados.",
				ActionSteps: []string{"Revisar foto principal em fundo branco.", "Comparar preço final com os 3 primeiros concorrentes."},
			},
		},
		BillingSummary: &domain.BillingSummaryMetrics{
			CurrencyID:      "BRL",
			TotalCharges:    3420.50,
			SaleFees:        2812.30,
			ShippingCharges: 458.20,
			AdsCharges:      150.00,
			Bonuses:         42.00,
			TotalPaid:       3378.50,
			DocumentsCount:  2,
			Periods:         []domain.BillingPeriodSummary{{Key: "2026-12-01", TotalCharges: 3420.50}},
		},
		Advertising: &domain.AdvertisingMetrics{
			Enabled:         true,
			TotalSpend:      150.00,
			TotalRevenue:    1200.00,
			ROAS:            8.0,
			ACOS:            12.5,
			Clicks:          320,
			Impressions:     12000,
			CTR:             2.67,
			ActiveCampaigns: 1,
		},
		Promotions: &domain.PromotionsMetrics{
			ActiveCount:          1,
			CandidateCount:       2,
			DiscountedItemsCount: 4,
		},
		PostSale: &domain.PostSaleMetrics{
			OpenClaimsCount:          1,
			RecentClaimsCount:        3,
			UnreadMessagesCount:      2,
			UnreadConversationsCount: 1,
			ReviewedItemsCount:       5,
			TotalReviewsCount:        28,
			AvgStoreRating:           4.85,
		},
		MarketIntel: &domain.MarketIntelligenceMetrics{
			PrimaryCategoryID:   "MLB1574",
			PrimaryCategoryName: "Organização para Casa",
			Trends:              []domain.TrendKeywordMetric{{Keyword: "organizador 3d", Group: "em_alta"}},
			BestSellers:         []domain.CategoryHighlightMetric{{Position: 1, ID: "MLB1", Type: "ITEM", Title: "Suporte"}},
		},
		Warnings: []string{"Exemplo de aviso parcial de endpoint opcional."},
	}

	pdfBytes, err := GenerateStoreMetricsPDF(sample)
	if err != nil {
		t.Fatalf("GenerateStoreMetricsPDF failed: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("output does not start with %%PDF- header (len=%d)", len(pdfBytes))
	}
	if len(pdfBytes) < 4000 {
		t.Fatalf("unexpectedly small PDF output: %d bytes", len(pdfBytes))
	}

	// Amazon Seller snapshot must also render a valid PDF.
	sample.Marketplace = domain.MarketplaceAmazon
	sample.Seller.Nickname = "AZ 3D Studio"
	sample.Seller.ReputationLabel = "Ideal (Saudável)"
	amzPDF, err := GenerateStoreMetricsPDF(sample)
	if err != nil {
		t.Fatalf("GenerateStoreMetricsPDF (amazon) failed: %v", err)
	}
	if !bytes.HasPrefix(amzPDF, []byte("%PDF-")) || len(amzPDF) < 4000 {
		t.Fatalf("invalid amazon PDF output (len=%d)", len(amzPDF))
	}

	// Consolidated "all" marketplace snapshot must also render a valid PDF.
	sample.Marketplace = domain.MarketplaceAll
	sample.Seller.Nickname = "AZ3D_ML + AZ3D_Shopee + AZ3D_Amazon"
	sample.Seller.ReputationLabel = "Consolidado (3 canais)"
	allPDF, err := GenerateStoreMetricsPDF(sample)
	if err != nil {
		t.Fatalf("GenerateStoreMetricsPDF (all) failed: %v", err)
	}
	if !bytes.HasPrefix(allPDF, []byte("%PDF-")) || len(allPDF) < 4000 {
		t.Fatalf("invalid consolidated PDF output (len=%d)", len(allPDF))
	}
}
