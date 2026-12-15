package report

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
	"github.com/go-pdf/fpdf"
)

type rgb struct{ r, g, b int }

var (
	colNavy      = rgb{24, 42, 74}
	colYellow    = rgb{255, 224, 27}
	colShopee    = rgb{238, 77, 45}
	colAmazon    = rgb{255, 153, 0}
	colCardBg    = rgb{247, 249, 252}
	colBorder    = rgb{220, 226, 235}
	colText      = rgb{38, 46, 58}
	colMuted     = rgb{108, 117, 132}
	colWhite     = rgb{255, 255, 255}
	colGreen     = rgb{22, 163, 74}
	colLightGrn  = rgb{101, 163, 13}
	colAmber     = rgb{217, 119, 6}
	colOrange    = rgb{234, 88, 12}
	colRed       = rgb{220, 38, 38}
	colBlue      = rgb{37, 99, 235}
	colRowStripe = rgb{249, 250, 252}
)

// GenerateStoreMetricsPDF renders a multi-page executive PDF report from a StoreMetricsReport.
// It uses only standard PDF fonts and pure Go (CGO_ENABLED=0 safe for Cloud Run distroless).
func GenerateStoreMetricsPDF(r domain.StoreMetricsReport) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(14, 14, 14)
	pdf.SetAutoPageBreak(true, 16)
	pdf.AliasNbPages("{nb}")

	trRaw := pdf.UnicodeTranslatorFromDescriptor("")
	tr := func(s string) string {
		s = sanitizeForCP1252(s)
		return trRaw(s)
	}

	mpName := marketplaceDisplayName(r.Marketplace)
	storeName := r.Seller.Nickname
	if storeName == "" {
		storeName = "Loja " + mpName
	}
	genDate := r.GeneratedAt
	if genDate.IsZero() {
		genDate = time.Now().UTC()
	}
	brt := time.FixedZone("BRT", -3*3600)
	genDateStr := genDate.In(brt).Format("02/01/2006 15:04 (BRT)")

	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		setDraw(pdf, colBorder)
		pdf.Line(14, pdf.GetY(), 196, pdf.GetY())
		pdf.Ln(2)
		pdf.SetFont("Helvetica", "", 8)
		setText(pdf, colMuted)
		pdf.CellFormat(120, 5, tr(fmt.Sprintf("API Multi-Marketplace - Diagnóstico %s (%s)", mpName, storeName)), "", 0, "L", false, 0, "")
		pdf.CellFormat(62, 5, tr(fmt.Sprintf("Página %d de {nb}", pdf.PageNo())), "", 0, "R", false, 0, "")
	})

	// =========================================================================
	// PAGE 1: EXECUTIVE HEADER, KPI CARDS, REPUTATION GAUGES, DAILY CHART
	// =========================================================================
	pdf.AddPage()
	drawHeaderBanner(pdf, tr, r, mpName, storeName, genDateStr)

	pdf.Ln(5)
	drawSectionTitle(pdf, tr, "1. Resumo Executivo do Período")
	drawKPICards(pdf, tr, r)

	pdf.Ln(6)
	switch r.Marketplace {
	case domain.MarketplaceShopee:
		drawSectionTitle(pdf, tr, "2. Saúde da Conta (Limites Oficiais Shopee Brasil)")
	case domain.MarketplaceAmazon:
		drawSectionTitle(pdf, tr, "2. Saúde da Conta (Limites Oficiais Amazon Brasil)")
	case domain.MarketplaceAll:
		drawSectionTitle(pdf, tr, "2. Saúde Consolidada das Contas (Multi-Marketplace)")
	default:
		drawSectionTitle(pdf, tr, "2. Saúde da Reputação (Limites Oficiais MLB)")
	}
	drawReputationSection(pdf, tr, r)

	pdf.Ln(6)
	seriesTitle := fallbackStr(r.Traffic.SeriesLabel, "Visitas Diárias")
	drawSectionTitle(pdf, tr, fmt.Sprintf("3. Evolução de %s (%s)", seriesTitle, formatReportPeriodHeading(r)))
	drawVisitsChart(pdf, tr, r)

	// =========================================================================
	// PAGE 2: CATALOG + Q&A SUMMARY, TOP PERFORMERS, NEEDS ATTENTION
	// =========================================================================
	pdf.AddPage()
	drawSectionTitle(pdf, tr, "4. Raio-X do Catálogo, Logística e Atendimento")
	drawCatalogAndQuestionsRow(pdf, tr, r)

	if len(r.TopPerformers) > 0 {
		pdf.Ln(6)
		ensureSpace(pdf, 40)
		drawSectionTitle(pdf, tr, "5. Top Anúncios por Desempenho")
		drawTopItemsTable(pdf, tr, r.TopPerformers)
	}

	if len(r.NeedsAttention) > 0 {
		pdf.Ln(6)
		ensureSpace(pdf, 42)
		drawSectionTitle(pdf, tr, "6. Anúncios Prioritários para Otimização")
		drawAttentionTable(pdf, tr, r.NeedsAttention)
	}

	if hasExtraIntelligence(r) {
		pdf.Ln(6)
		ensureSpace(pdf, 58)
		drawSectionTitle(pdf, tr, "7. DRE Oficial, Publicidade (Ads), Promoções, Pós-Venda e Mercado")
		drawExtraIntelligenceSection(pdf, tr, r)
	}

	// =========================================================================
	// ACTION PLAN: PRIORITIZED RECOMMENDATIONS
	// =========================================================================
	if pdf.GetY() > 210 {
		pdf.AddPage()
	} else {
		pdf.Ln(7)
	}
	planTitle := "7. Plano de Ação Priorizado (Onde Melhorar)"
	if hasExtraIntelligence(r) {
		planTitle = "8. Plano de Ação Priorizado (Onde Melhorar)"
	}
	drawSectionTitle(pdf, tr, planTitle)
	for i, rec := range r.Recommendations {
		drawRecommendationCard(pdf, tr, i+1, rec)
	}

	// Optional partial collection warnings
	if len(r.Warnings) > 0 {
		pdf.Ln(4)
		ensureSpace(pdf, 28)
		drawWarningsBox(pdf, tr, r.Warnings)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("render pdf: %w", err)
	}
	return buf.Bytes(), nil
}

func drawHeaderBanner(pdf *fpdf.Fpdf, tr func(string) string, r domain.StoreMetricsReport, mpName, storeName, genDateStr string) {
	// Navy header rectangle across full printable width (182mm)
	x, y, w, h := 14.0, 12.0, 182.0, 32.0
	setFill(pdf, colNavy)
	pdf.RoundedRect(x, y, w, h, 2.5, "1234", "F")

	// Marketplace accent bar at bottom of banner (Yellow for ML, Orange-Red for Shopee, Amber for Amazon, Blue for All)
	accentBar := colYellow
	if r.Marketplace == domain.MarketplaceShopee {
		accentBar = colShopee
	} else if r.Marketplace == domain.MarketplaceAmazon {
		accentBar = colAmazon
	} else if r.Marketplace == domain.MarketplaceAll {
		accentBar = colBlue
	}
	setFill(pdf, accentBar)
	pdf.Rect(x, y+h-2.2, w, 2.2, "F")

	// Title & subtitle
	pdf.SetXY(x+6, y+4.5)
	pdf.SetFont("Helvetica", "B", 14.5)
	setText(pdf, colWhite)
	pdf.CellFormat(122, 7, tr(fmt.Sprintf("Relatório de Métricas — %s", mpName)), "", 1, "L", false, 0, "")

	pdf.SetXY(x+6, y+12.5)
	pdf.SetFont("Helvetica", "", 9.5)
	setText(pdf, rgb{215, 224, 240})
	idLbl, regionLbl := "Seller ID", "Site"
	defaultRegion := "MLB"
	if r.Marketplace == domain.MarketplaceShopee {
		idLbl, regionLbl, defaultRegion = "Shop ID", "Região", "BR"
	} else if r.Marketplace == domain.MarketplaceAmazon {
		idLbl, regionLbl, defaultRegion = "Seller ID", "Marketplace", "BR"
	} else if r.Marketplace == domain.MarketplaceAll {
		idLbl, regionLbl, defaultRegion = "Canais", "Região", "BR"
	}
	metaLine := fmt.Sprintf("Loja: %s  |  %s: %s  |  %s: %s", storeName, idLbl, fallbackStr(r.Seller.UserID, "-"), regionLbl, fallbackStr(r.Seller.SiteID, defaultRegion))
	pdf.CellFormat(122, 5, tr(metaLine), "", 1, "L", false, 0, "")

	pdf.SetXY(x+6, y+18.5)
	pdf.SetFont("Helvetica", "", 8.5)
	setText(pdf, rgb{185, 198, 220})
	periodLine := fmt.Sprintf("Janela analisada: %s  |  Gerado em: %s", formatReportPeriodBanner(r), genDateStr)
	pdf.CellFormat(122, 5, tr(periodLine), "", 1, "L", false, 0, "")

	// Right-side Reputation / Account Health Pill
	repCol := reputationColor(r.Seller.ReputationLevelID)
	pillX, pillY, pillW, pillH := x+w-52, y+5.5, 46.0, 18.5
	setFill(pdf, repCol)
	pdf.RoundedRect(pillX, pillY, pillW, pillH, 2.0, "1234", "F")

	pillHeading := "REPUTAÇÃO"
	if r.Marketplace == domain.MarketplaceShopee || r.Marketplace == domain.MarketplaceAmazon {
		pillHeading = "SAÚDE DA CONTA"
	} else if r.Marketplace == domain.MarketplaceAll {
		pillHeading = "CONSOLIDADO"
	}
	pdf.SetXY(pillX+2, pillY+2.5)
	pdf.SetFont("Helvetica", "B", 7.5)
	setText(pdf, colWhite)
	pdf.CellFormat(pillW-4, 4, tr(pillHeading), "", 1, "C", false, 0, "")

	pdf.SetXY(pillX+2, pillY+7.2)
	pdf.SetFont("Helvetica", "B", 9.2)
	pdf.CellFormat(pillW-4, 5, tr(truncateStr(fallbackStr(r.Seller.ReputationLabel, "Sem cor"), 20)), "", 1, "C", false, 0, "")

	var subPill string
	if r.Marketplace == domain.MarketplaceShopee {
		if r.Seller.ShopRating > 0 {
			subPill = fmt.Sprintf("Nota %.2f/5.0 | %d penal.", r.Seller.ShopRating, r.Seller.PenaltyPoints)
		} else {
			subPill = fmt.Sprintf("%d pts penalidade", r.Seller.PenaltyPoints)
		}
	} else if r.Seller.PowerSellerStatus != "" {
		subPill = "MercadoLíder " + strings.ToUpper(r.Seller.PowerSellerStatus)
	} else if r.Seller.UserProductSeller {
		subPill = "User Products"
	}
	if subPill != "" {
		pdf.SetXY(pillX+2, pillY+12.8)
		pdf.SetFont("Helvetica", "", 7.2)
		pdf.CellFormat(pillW-4, 4, tr(subPill), "", 1, "C", false, 0, "")
	}

	pdf.SetY(y + h)
}

func formatISODateBR(iso string) string {
	s := strings.TrimSpace(iso)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
	}
	return s
}

func formatReportPeriodBanner(r domain.StoreMetricsReport) string {
	days := maxInt(r.PeriodDays, 1)
	if strings.TrimSpace(r.DateFrom) != "" && strings.TrimSpace(r.DateTo) != "" {
		return fmt.Sprintf("%s a %s (%dd)", formatISODateBR(r.DateFrom), formatISODateBR(r.DateTo), days)
	}
	return fmt.Sprintf("últimos %d dias", maxInt(r.PeriodDays, 30))
}

func formatReportPeriodHeading(r domain.StoreMetricsReport) string {
	days := maxInt(r.PeriodDays, 1)
	if strings.TrimSpace(r.DateFrom) != "" && strings.TrimSpace(r.DateTo) != "" {
		return fmt.Sprintf("%s a %s · %d dias", formatISODateBR(r.DateFrom), formatISODateBR(r.DateTo), days)
	}
	return fmt.Sprintf("Últimos %d dias", days)
}

func drawSectionTitle(pdf *fpdf.Fpdf, tr func(string) string, title string) {
	y := pdf.GetY()
	setFill(pdf, colNavy)
	pdf.Rect(14, y+0.8, 2.5, 5.2, "F")
	pdf.SetXY(18.5, y)
	pdf.SetFont("Helvetica", "B", 11)
	setText(pdf, colNavy)
	pdf.CellFormat(177, 6.8, tr(title), "", 1, "L", false, 0, "")
	pdf.Ln(1.5)
}

func drawKPICards(pdf *fpdf.Fpdf, tr func(string) string, r domain.StoreMetricsReport) {
	y := pdf.GetY()
	gap := 3.5
	cardW := (182.0 - 3*gap) / 4.0
	cardH := 25.0

	qualVal := "N/D"
	qualSub := "Sem score /performance"
	qualAccent := colMuted
	if r.Catalog.QualityEvaluatedCount > 0 {
		qualVal = fmt.Sprintf("%.1f / 100", r.Catalog.AvgQualityScore)
		qualSub = fmt.Sprintf("%d Prof. | %d Sat. | %d Bás.", r.Catalog.QualityProfessionalCount, r.Catalog.QualitySatisfactoryCount, r.Catalog.QualityBasicCount)
		switch {
		case r.Catalog.AvgQualityScore >= 80:
			qualAccent = colGreen
		case r.Catalog.AvgQualityScore >= 60:
			qualAccent = colAmber
		default:
			qualAccent = colRed
		}
	}

	feeLine := fmt.Sprintf("Tarifas ML: %.1f%%", r.Sales.FeeSharePct)
	if r.Marketplace == domain.MarketplaceShopee {
		feeLine = fmt.Sprintf("Moeda: %s | Período: %dd", fallbackStr(r.Sales.CurrencyID, "BRL"), maxInt(r.PeriodDays, 30))
	} else if r.Marketplace == domain.MarketplaceAmazon {
		feeLine = fmt.Sprintf("Tarifas Amazon: %.1f%%", r.Sales.FeeSharePct)
	}

	cards := []struct {
		label  string
		value  string
		sub1   string
		sub2   string
		accent rgb
	}{
		{
			label:  "FATURAMENTO BRUTO",
			value:  formatBRL(r.Sales.GrossRevenue),
			sub1:   fmt.Sprintf("Ticket médio: %s", formatBRL(r.Sales.AvgTicket)),
			sub2:   feeLine,
			accent: colNavy,
		},
		{
			label:  "PEDIDOS PAGOS",
			value:  fmt.Sprintf("%s", formatInt(r.Sales.PaidOrders)),
			sub1:   fmt.Sprintf("%s unid. vendidas", formatInt(r.Sales.UnitsSold)),
			sub2:   fmt.Sprintf("Cancelados: %d", r.Sales.CanceledOrders),
			accent: colBlue,
		},
		{
			label:  "VISITAS E CONVERSÃO",
			value:  fmt.Sprintf("%s", formatInt(r.Traffic.TotalVisits)),
			sub1:   fmt.Sprintf("Conversão: %.2f%%", r.Sales.ConversionRatePct),
			sub2:   fmt.Sprintf("Média: %.1f vis./dia", r.Traffic.AvgDailyVisits),
			accent: colGreen,
		},
		{
			label:  "QUALIDADE MÉDIA",
			value:  qualVal,
			sub1:   qualSub,
			sub2:   fmt.Sprintf("%d ativos / %d analisados", r.Catalog.ActiveItems, r.Catalog.AnalyzedItems),
			accent: qualAccent,
		},
	}

	for i, c := range cards {
		cx := 14.0 + float64(i)*(cardW+gap)
		setFill(pdf, colCardBg)
		setDraw(pdf, colBorder)
		pdf.RoundedRect(cx, y, cardW, cardH, 1.8, "1234", "FD")

		// Top thin accent bar
		setFill(pdf, c.accent)
		pdf.Rect(cx+0.4, y+0.4, cardW-0.8, 1.6, "F")

		pdf.SetXY(cx+2.5, y+3.5)
		pdf.SetFont("Helvetica", "B", 7)
		setText(pdf, colMuted)
		pdf.CellFormat(cardW-5, 3.8, tr(c.label), "", 1, "L", false, 0, "")

		pdf.SetXY(cx+2.5, y+8.2)
		pdf.SetFont("Helvetica", "B", 12)
		setText(pdf, colText)
		pdf.CellFormat(cardW-5, 6, tr(c.value), "", 1, "L", false, 0, "")

		pdf.SetXY(cx+2.5, y+15.0)
		pdf.SetFont("Helvetica", "", 7.2)
		setText(pdf, colMuted)
		pdf.CellFormat(cardW-5, 4, tr(c.sub1), "", 1, "L", false, 0, "")

		pdf.SetXY(cx+2.5, y+19.2)
		pdf.CellFormat(cardW-5, 4, tr(c.sub2), "", 1, "L", false, 0, "")
	}

	pdf.SetY(y + cardH)

	// Second compact financial strip: Marketplace Costs, Net Revenue, Production/Fixed Costs, Net Profit
	y2 := pdf.GetY() + 3.0
	cardH2 := 21.5
	totalMpCosts := r.Sales.TotalMarketplaceCosts
	if totalMpCosts == 0 && (r.Sales.TotalSaleFees > 0 || r.Sales.TotalShippingCost > 0 || r.Sales.TotalDiscounts > 0) {
		totalMpCosts = r.Sales.TotalSaleFees + r.Sales.TotalShippingCost + r.Sales.TotalDiscounts
	}
	netRev := r.Sales.NetRevenue
	if netRev == 0 && r.Sales.GrossRevenue > 0 && totalMpCosts > 0 {
		netRev = r.Sales.GrossRevenue - totalMpCosts
	}
	netProfit := r.Sales.NetProfit
	if netProfit == 0 && netRev > 0 && r.Sales.TotalProductCost == 0 && r.Sales.FixedCostsPeriod == 0 {
		netProfit = netRev
	}
	profitAccent := colGreen
	if netProfit < 0 {
		profitAccent = colRed
	}
	mpCostSub := fmt.Sprintf("Comissão: %s | Frete: %s", formatBRLShort(r.Sales.TotalSaleFees), formatBRLShort(r.Sales.TotalShippingCost))
	if r.Sales.TotalDiscounts > 0 {
		mpCostSub = fmt.Sprintf("Com.: %s | Fr.: %s | Desc.: %s", formatBRLShort(r.Sales.TotalSaleFees), formatBRLShort(r.Sales.TotalShippingCost), formatBRLShort(r.Sales.TotalDiscounts))
	}
	costSub := fmt.Sprintf("Cobertura: %.0f%% (%d/%d un.)", r.Sales.CostCoveragePct, r.Sales.CostedUnits, r.Sales.UnitsSold)
	if r.Sales.FixedCostsPeriod > 0 {
		costSub = fmt.Sprintf("Fixos (%dd): %s | Cob.: %.0f%%", maxInt(r.PeriodDays, 30), formatBRLShort(r.Sales.FixedCostsPeriod), r.Sales.CostCoveragePct)
	}

	netRevLabel := "REPASSE LÍQUIDO (ML)"
	if r.Marketplace == domain.MarketplaceShopee {
		netRevLabel = "REPASSE LÍQUIDO (SHOPEE)"
	} else if r.Marketplace == domain.MarketplaceAmazon {
		netRevLabel = "REPASSE LÍQUIDO (AMAZON)"
	} else if r.Marketplace == domain.MarketplaceAll {
		netRevLabel = "REPASSE LÍQUIDO (CANAIS)"
	}

	finCards := []struct {
		label  string
		value  string
		sub    string
		accent rgb
	}{
		{
			label:  "TAXAS + FRETE MARKETPLACE",
			value:  formatBRL(totalMpCosts),
			sub:    mpCostSub,
			accent: colAmber,
		},
		{
			label:  netRevLabel,
			value:  formatBRL(netRev),
			sub:    fmt.Sprintf("%.1f%% do bruto | RPV: %s", r.Sales.NetRevenuePct, formatBRLShort(r.Sales.RevenuePerVisit)),
			accent: colBlue,
		},
		{
			label:  "CUSTO PRODUÇÃO (AZ3D)",
			value:  formatBRL(r.Sales.TotalProductCost),
			sub:    costSub,
			accent: colMuted,
		},
		{
			label:  "LUCRO LÍQUIDO ESTIMADO",
			value:  formatBRL(netProfit),
			sub:    fmt.Sprintf("Margem líquida: %.1f%% | Estoque: %s", r.Sales.NetMarginPct, formatBRLShort(r.Catalog.InventoryRetailValue)),
			accent: profitAccent,
		},
	}

	for i, c := range finCards {
		cx := 14.0 + float64(i)*(cardW+gap)
		setFill(pdf, colCardBg)
		setDraw(pdf, colBorder)
		pdf.RoundedRect(cx, y2, cardW, cardH2, 1.8, "1234", "FD")

		setFill(pdf, c.accent)
		pdf.Rect(cx+0.4, y2+0.4, cardW-0.8, 1.4, "F")

		pdf.SetXY(cx+2.5, y2+3.0)
		pdf.SetFont("Helvetica", "B", 6.6)
		setText(pdf, colMuted)
		pdf.CellFormat(cardW-5, 3.6, tr(c.label), "", 1, "L", false, 0, "")

		pdf.SetXY(cx+2.5, y2+7.4)
		pdf.SetFont("Helvetica", "B", 11)
		setText(pdf, colText)
		pdf.CellFormat(cardW-5, 5.5, tr(c.value), "", 1, "L", false, 0, "")

		pdf.SetXY(cx+2.5, y2+14.0)
		pdf.SetFont("Helvetica", "", 6.7)
		setText(pdf, colMuted)
		pdf.CellFormat(cardW-5, 4, tr(truncateStr(c.sub, 34)), "", 1, "L", false, 0, "")
	}

	pdf.SetY(y2 + cardH2)
}

func drawReputationSection(pdf *fpdf.Fpdf, tr func(string) string, r domain.StoreMetricsReport) {
	s := r.Seller
	isShopee := r.Marketplace == domain.MarketplaceShopee
	isAmazon := r.Marketplace == domain.MarketplaceAmazon

	y := pdf.GetY()
	boxH := 34.0
	if s.Protected {
		boxH = 44.0
	}
	setFill(pdf, colCardBg)
	setDraw(pdf, colBorder)
	pdf.RoundedRect(14, y, 182, boxH, 1.8, "1234", "FD")

	// Top summary line inside box
	pdf.SetXY(18, y+3)
	pdf.SetFont("Helvetica", "", 8.5)
	setText(pdf, colText)
	var salesSummary string
	if isShopee {
		salesSummary = fmt.Sprintf("Pedidos pagos (%dd): %s  |  Cancelados: %s  |  Nota da loja: %.2f/5.0  |  Penalidades: %d pts  |  Chat: %.0f%%",
			maxInt(r.PeriodDays, 30),
			formatInt(r.Sales.PaidOrders),
			formatInt(r.Sales.CanceledOrders),
			s.ShopRating,
			s.PenaltyPoints,
			s.ChatResponseRatePct,
		)
	} else if isAmazon {
		salesSummary = fmt.Sprintf("Pedidos pagos (%dd): %s  |  Unidades: %s  |  Cancelados: %s  |  Status: %s",
			maxInt(r.PeriodDays, 30),
			formatInt(r.Sales.PaidOrders),
			formatInt(r.Sales.UnitsSold),
			formatInt(r.Sales.CanceledOrders),
			fallbackStr(s.ReputationLabel, "Ideal"),
		)
	} else {
		salesSummary = fmt.Sprintf("Vendas no período (%s): %s concluídas  |  Histórico total: %s concluídas, %s canceladas  |  Avaliações positivas: %.0f%%",
			fallbackStr(s.SalesPeriod, "60 days"),
			formatInt(s.SalesCompleted),
			formatInt(s.HistoricCompleted),
			formatInt(s.HistoricCanceled),
			s.RatingPositive*100,
		)
	}
	pdf.CellFormat(174, 5, tr(salesSummary), "", 1, "L", false, 0, "")

	type repGauge struct {
		name      string
		rate      float64
		count     int
		leaderMax float64
		greenMax  float64
		scaleMax  float64
	}
	var gauges []repGauge
	if isShopee {
		gauges = []repGauge{
			{"Não Cumprimento (NFR)", s.ClaimsRate, s.ClaimsCount, 0.05, 0.10, 0.20},
			{"Envio Atrasado (LSR)", s.DelayedHandlingRate, s.DelayedHandlingCount, 0.05, 0.10, 0.20},
			{"Cancelamentos", s.CancellationsRate, s.CancellationsCount, 0.05, 0.10, 0.20},
		}
	} else if isAmazon {
		gauges = []repGauge{
			{"Defeito Pedido (ODR)", s.ClaimsRate, s.ClaimsCount, 0.005, 0.01, 0.04},
			{"Envio Atrasado (LSR)", s.DelayedHandlingRate, s.DelayedHandlingCount, 0.02, 0.04, 0.10},
			{"Pré-envio Cancel. (CR)", s.CancellationsRate, s.CancellationsCount, 0.015, 0.025, 0.08},
		}
	} else {
		gauges = []repGauge{
			{"Reclamações", maxFloat(s.ClaimsRate, s.ClaimsRealRate), maxInt(s.ClaimsCount, s.ClaimsRealCount), 0.01, 0.02, 0.08},
			{"Atraso no Envio", maxFloat(s.DelayedHandlingRate, s.DelayedRealRate), maxInt(s.DelayedHandlingCount, s.DelayedRealCount), 0.06, 0.10, 0.22},
			{"Cancelamentos", maxFloat(s.CancellationsRate, s.CancellationsRealRate), maxInt(s.CancellationsCount, s.CancellationsRealCount), 0.005, 0.015, 0.05},
		}
	}

	colW := 55.0
	gap := 4.5
	gy := y + 11.0
	for i, g := range gauges {
		gx := 18.0 + float64(i)*(colW+gap)
		barCol := colGreen
		statusTxt := "Líder"
		if isShopee {
			statusTxt = "Indicado"
		}
		if g.rate > g.greenMax {
			barCol = colRed
			statusTxt = "Acima"
		} else if g.rate > g.leaderMax {
			barCol = colAmber
			if isShopee {
				statusTxt = "Padrão"
			} else {
				statusTxt = "Verde"
			}
		}

		pdf.SetXY(gx, gy)
		pdf.SetFont("Helvetica", "B", 8)
		setText(pdf, colText)
		pdf.CellFormat(colW-20, 4.5, tr(g.name), "", 0, "L", false, 0, "")
		setText(pdf, barCol)
		valStr := fmt.Sprintf("%.2f%% (%d)", g.rate*100, g.count)
		if isShopee && g.count == 0 {
			valStr = fmt.Sprintf("%.2f%%", g.rate*100)
		}
		pdf.CellFormat(20, 4.5, tr(valStr), "", 1, "R", false, 0, "")

		// Progress track
		barY := gy + 5.5
		barH := 4.0
		setFill(pdf, rgb{230, 235, 242})
		pdf.RoundedRect(gx, barY, colW, barH, 1.0, "1234", "F")

		pct := g.rate / g.scaleMax
		if pct > 1.0 {
			pct = 1.0
		}
		if pct > 0 {
			fillW := math.Max(1.5, colW*pct)
			setFill(pdf, barCol)
			pdf.RoundedRect(gx, barY, fillW, barH, 1.0, "1234", "F")
		}

		// Threshold vertical tick marker
		greenX := gx + colW*(g.greenMax/g.scaleMax)
		setDraw(pdf, colNavy)
		pdf.SetLineWidth(0.4)
		pdf.Line(greenX, barY-1, greenX, barY+barH+1)
		pdf.SetLineWidth(0.2)

		pdf.SetXY(gx, barY+5.2)
		pdf.SetFont("Helvetica", "", 6.8)
		setText(pdf, colMuted)
		if isShopee {
			pdf.CellFormat(colW, 3.8, tr(fmt.Sprintf("Padrão <= %.0f%% | Indicado <= %.0f%% [%s]", g.greenMax*100, g.leaderMax*100, statusTxt)), "", 0, "L", false, 0, "")
		} else if isAmazon {
			pdf.CellFormat(colW, 3.8, tr(fmt.Sprintf("Meta Amazon <= %.1f%% | Alerta <= %.1f%% [%s]", g.greenMax*100, g.leaderMax*100, statusTxt)), "", 0, "L", false, 0, "")
		} else {
			pdf.CellFormat(colW, 3.8, tr(fmt.Sprintf("Verde <= %.1f%% | Líder <= %.1f%% [%s]", g.greenMax*100, g.leaderMax*100, statusTxt)), "", 0, "L", false, 0, "")
		}
	}

	if s.Protected {
		ay := y + 32.5
		setFill(pdf, rgb{254, 243, 199})
		setDraw(pdf, colAmber)
		pdf.RoundedRect(18, ay, 174, 8.5, 1.2, "1234", "FD")
		pdf.SetXY(20.5, ay+1.8)
		pdf.SetFont("Helvetica", "B", 7.5)
		setText(pdf, rgb{146, 64, 14})
		alertTxt := fmt.Sprintf("ALERTA PROTEÇÃO: nível real %s (fim: %s). Taxas reais — Reclamações %.2f%% | Atrasos %.2f%% | Cancelamentos %.2f%%.",
			fallbackStr(s.RealLevelID, "oculto"), fallbackStr(s.ProtectionEndDate, "N/D"),
			s.ClaimsRealRate*100, s.DelayedRealRate*100, s.CancellationsRealRate*100)
		pdf.CellFormat(169, 4.8, tr(alertTxt), "", 0, "L", false, 0, "")
	}

	pdf.SetY(y + boxH)
}

func drawVisitsChart(pdf *fpdf.Fpdf, tr func(string) string, r domain.StoreMetricsReport) {
	traffic := r.Traffic
	y := pdf.GetY()
	boxH := 50.0
	setFill(pdf, colCardBg)
	setDraw(pdf, colBorder)
	pdf.RoundedRect(14, y, 182, boxH, 1.8, "1234", "FD")

	if len(traffic.DailySeries) == 0 {
		pdf.SetXY(18, y+20)
		pdf.SetFont("Helvetica", "I", 9)
		setText(pdf, colMuted)
		pdf.CellFormat(174, 6, tr("Sem série diária disponível para o período consultado."), "", 0, "C", false, 0, "")
		pdf.SetY(y + boxH)
		return
	}

	// Find max value and sum of chart series
	maxV := 0
	seriesSum := 0
	for _, pt := range traffic.DailySeries {
		seriesSum += pt.Visits
		if pt.Visits > maxV {
			maxV = pt.Visits
		}
	}
	if maxV == 0 {
		maxV = 1
	}
	seriesAvg := float64(seriesSum) / float64(len(traffic.DailySeries))

	chartX, chartY := 28.0, y+7.0
	chartW, chartH := 162.0, 31.0

	// Horizontal gridlines (0%, 50%, 100%)
	pdf.SetFont("Helvetica", "", 7)
	setText(pdf, colMuted)
	for _, frac := range []float64{0, 0.5, 1.0} {
		gy := chartY + chartH*(1.0-frac)
		setDraw(pdf, rgb{226, 232, 240})
		pdf.Line(chartX, gy, chartX+chartW, gy)
		lbl := formatInt(int(math.Round(float64(maxV) * frac)))
		pdf.SetXY(15, gy-2)
		pdf.CellFormat(11.5, 4, lbl, "", 0, "R", false, 0, "")
	}

	// Bars
	n := len(traffic.DailySeries)
	slotW := chartW / float64(n)
	barW := slotW * 0.72
	if barW > 8.0 {
		barW = 8.0
	}
	if barW < 1.2 {
		barW = 1.2
	}
	barBaseCol := colBlue
	if r.Marketplace == domain.MarketplaceShopee {
		barBaseCol = colShopee
	} else if r.Marketplace == domain.MarketplaceAmazon {
		barBaseCol = colAmazon
	}

	for i, pt := range traffic.DailySeries {
		h := (float64(pt.Visits) / float64(maxV)) * chartH
		bx := chartX + float64(i)*slotW + (slotW-barW)/2.0
		by := chartY + chartH - h
		if pt.Visits == maxV {
			setFill(pdf, colNavy)
		} else {
			setFill(pdf, barBaseCol)
		}
		if h > 0.3 {
			pdf.Rect(bx, by, barW, h, "F")
		}
	}

	// Average horizontal reference line
	if seriesAvg > 0 {
		avgY := chartY + chartH*(1.0-math.Min(1.0, seriesAvg/float64(maxV)))
		setDraw(pdf, colAmber)
		pdf.SetLineWidth(0.35)
		pdf.Line(chartX, avgY, chartX+chartW, avgY)
		pdf.SetLineWidth(0.2)
	}

	// X-axis date labels (start, middle, end)
	pdf.SetFont("Helvetica", "", 7)
	setText(pdf, colMuted)
	labelIdx := []int{0}
	if n > 2 {
		labelIdx = append(labelIdx, n/2)
	}
	if n > 1 {
		labelIdx = append(labelIdx, n-1)
	}
	for _, idx := range labelIdx {
		lx := chartX + float64(idx)*slotW
		align := "C"
		if idx == 0 {
			align = "L"
		} else if idx == n-1 {
			align = "R"
			lx -= 20
		} else {
			lx -= 10
		}
		pdf.SetXY(lx, chartY+chartH+1.5)
		pdf.CellFormat(22, 4, formatShortDate(traffic.DailySeries[idx].Date), "", 0, align, false, 0, "")
	}

	// Legend line at bottom
	pdf.SetXY(28, y+boxH-6)
	pdf.SetFont("Helvetica", "", 7.2)
	setText(pdf, colMuted)
	if r.Marketplace == domain.MarketplaceShopee {
		pdf.CellFormat(162, 4.5, tr(fmt.Sprintf("Pedidos no gráfico: %s  |  Pico diário: %s  |  Média diária: %.1f  |  Views 30d itens: %s", formatInt(seriesSum), formatInt(maxV), seriesAvg, formatInt(traffic.TotalVisits))), "", 0, "R", false, 0, "")
	} else if r.Marketplace == domain.MarketplaceAmazon && traffic.TotalVisits == 0 {
		pdf.CellFormat(162, 4.5, tr(fmt.Sprintf("Pedidos no gráfico: %s  |  Pico diário: %s  |  Média diária: %.1f pedidos/dia", formatInt(seriesSum), formatInt(maxV), seriesAvg)), "", 0, "R", false, 0, "")
	} else {
		pdf.CellFormat(162, 4.5, tr(fmt.Sprintf("Total: %s visitas  |  Pico diário: %s  |  Linha âmbar = média diária (%.1f)", formatInt(traffic.TotalVisits), formatInt(maxV), traffic.AvgDailyVisits)), "", 0, "R", false, 0, "")
	}

	pdf.SetY(y + boxH)
}

func drawCatalogAndQuestionsRow(pdf *fpdf.Fpdf, tr func(string) string, r domain.StoreMetricsReport) {
	cat := r.Catalog
	qs := r.Questions
	isShopee := r.Marketplace == domain.MarketplaceShopee
	isAmazon := r.Marketplace == domain.MarketplaceAmazon

	y := pdf.GetY()
	boxH := 52.0
	leftW, rightW, gap := 96.0, 82.0, 4.0

	// Left box: Catalog & Logistics
	setFill(pdf, colCardBg)
	setDraw(pdf, colBorder)
	pdf.RoundedRect(14, y, leftW, boxH, 1.8, "1234", "FD")
	pdf.SetXY(18, y+3)
	pdf.SetFont("Helvetica", "B", 9)
	setText(pdf, colNavy)
	pdf.CellFormat(leftW-8, 5, tr("Catálogo, Logística e Saúde dos Anúncios"), "", 1, "L", false, 0, "")

	var rowsLeft [][2]string
	if isShopee {
		rowsLeft = [][2]string{
			{"Total / Ativos / Ocultos", fmt.Sprintf("%d / %d / %d (Rev.: %d)", cat.TotalItems, cat.ActiveItems, cat.PausedItems, cat.UnderReviewItems)},
			{"Anúncios Banidos / Nota < 4,5", fmt.Sprintf("%d banidos | %d alerta nota", cat.ClosedItems, cat.WarningExposureCount)},
			{"Sem GTIN (Código Universal)", fmt.Sprintf("%d de %d analisados", cat.MissingGTINCount, cat.AnalyzedItems)},
			{"Frete Grátis (amostra)", fmt.Sprintf("%d de %d analisados", cat.FreeShippingCount, cat.AnalyzedItems)},
			{"Qualidade (Prof. / Sat. / Bás.)", fmt.Sprintf("%d / %d / %d (Média: %.1f)", cat.QualityProfessionalCount, cat.QualitySatisfactoryCount, cat.QualityBasicCount, cat.AvgQualityScore)},
			{"Estoque Crítico (<= 3 un.)", fmt.Sprintf("%d baixo | %d zerados ativos", cat.LowStockCount, cat.OutOfStockActiveCount)},
			{"Galeria Fraca (< 4 fotos)", fmt.Sprintf("%d de %d analisados", cat.LowPictureCount, cat.AnalyzedItems)},
		}
	} else if isAmazon {
		fbmCount := maxInt(cat.AnalyzedItems-cat.FulfillmentCount, 0)
		rowsLeft = [][2]string{
			{"Total / Ativos / Inativos", fmt.Sprintf("%d / %d / %d (Pend.: %d)", cat.TotalItems, cat.ActiveItems, cat.PausedItems, cat.UnderReviewItems)},
			{"Pendências SP-API (Erros/Alertas)", fmt.Sprintf("%d erros | %d alertas", cat.UnhealthyExposureCount, cat.WarningExposureCount)},
			{"Logística (FBA / FBM)", fmt.Sprintf("FBA: %d | FBM (Próprio): %d", cat.FulfillmentCount, fbmCount)},
			{"Sem GTIN / Isenção", fmt.Sprintf("%d de %d analisados", cat.MissingGTINCount, cat.AnalyzedItems)},
			{"Qualidade (Prof. / Sat. / Bás.)", fmt.Sprintf("%d / %d / %d (Média: %.1f)", cat.QualityProfessionalCount, cat.QualitySatisfactoryCount, cat.QualityBasicCount, cat.AvgQualityScore)},
			{"Estoque Crítico (<= 3 un.)", fmt.Sprintf("%d baixo | %d zerados ativos", cat.LowStockCount, cat.OutOfStockActiveCount)},
			{"Galeria Fraca (< 4 fotos)", fmt.Sprintf("%d de %d analisados", cat.LowPictureCount, cat.AnalyzedItems)},
		}
	} else {
		rowsLeft = [][2]string{
			{"Total / Ativos / Pausados", fmt.Sprintf("%d / %d / %d (Revisão: %d)", cat.TotalItems, cat.ActiveItems, cat.PausedItems, cat.UnderReviewItems)},
			{"Sem GTIN (Código Universal)", fmt.Sprintf("%d ativos", cat.MissingGTINCount)},
			{"Exposição em Risco", fmt.Sprintf("%d unhealthy | %d warning", cat.UnhealthyExposureCount, cat.WarningExposureCount)},
			{"Logística (amostra analisada)", fmt.Sprintf("Full: %d | Flex: %d | Frete Grátis: %d", cat.FulfillmentCount, cat.FlexCount, cat.FreeShippingCount)},
			{"Tipo / Catálogo", fmt.Sprintf("Clássico: %d | Premium: %d | Catálogo: %d", cat.ClassicCount, cat.PremiumCount, cat.CatalogListingCount)},
			{"Estoque Crítico (<= 3 un.)", fmt.Sprintf("%d baixo | %d zerados ativos", cat.LowStockCount, cat.OutOfStockActiveCount)},
			{"Galeria Fraca (< 4 fotos)", fmt.Sprintf("%d de %d analisados", cat.LowPictureCount, cat.AnalyzedItems)},
		}
	}
	cy := y + 9.5
	for _, row := range rowsLeft {
		pdf.SetXY(18, cy)
		pdf.SetFont("Helvetica", "", 7.5)
		setText(pdf, colMuted)
		pdf.CellFormat(43, 5.5, tr(row[0]), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 7.5)
		setText(pdf, colText)
		pdf.CellFormat(45, 5.5, tr(row[1]), "", 1, "R", false, 0, "")
		cy += 5.7
	}

	// Right box: Questions / Shopee Chat & Engagement
	rx := 14 + leftW + gap
	setFill(pdf, colCardBg)
	setDraw(pdf, colBorder)
	pdf.RoundedRect(rx, y, rightW, boxH, 1.8, "1234", "FD")
	pdf.SetXY(rx+4, y+3)
	pdf.SetFont("Helvetica", "B", 9)
	setText(pdf, colNavy)
	if isShopee {
		pdf.CellFormat(rightW-8, 5, tr("Atendimento (Chat) e Engajamento"), "", 1, "L", false, 0, "")
		totalLikes := 0
		totalComments := 0
		for _, it := range r.Items {
			totalLikes += it.Likes
			totalComments += it.CommentCount
		}
		rowsRight := [][2]string{
			{"Taxa de Resposta no Chat", fmt.Sprintf("%.1f%% (meta >= 85%%)", r.Seller.ChatResponseRatePct)},
			{"Tempo Médio no Chat", fmt.Sprintf("%.0f min", qs.AvgResponseMinutes)},
			{"Avaliação da Loja", fmt.Sprintf("%.2f / 5.0 (Indicado >= 4,8)", r.Seller.ShopRating)},
			{"Pontos de Penalidade", fmt.Sprintf("%d pts (alerta >= 3)", r.Seller.PenaltyPoints)},
			{"Curtidas / Favoritos (itens)", formatInt(totalLikes)},
			{"Avaliações de Clientes", formatInt(totalComments)},
		}
		ry := y + 9.5
		for _, row := range rowsRight {
			pdf.SetXY(rx+4, ry)
			pdf.SetFont("Helvetica", "", 7.5)
			setText(pdf, colMuted)
			pdf.CellFormat(40, 5.5, tr(row[0]), "", 0, "L", false, 0, "")
			pdf.SetFont("Helvetica", "B", 7.5)
			setText(pdf, colText)
			pdf.CellFormat(34, 5.5, tr(row[1]), "", 1, "R", false, 0, "")
			ry += 6.2
		}
	} else if isAmazon {
		pdf.CellFormat(rightW-8, 5, tr("Operação & Finanças Amazon BR"), "", 1, "L", false, 0, "")
		rowsRight := [][2]string{
			{"Pedidos Pagos no Período", formatInt(r.Sales.PaidOrders)},
			{"Unidades Vendidas", formatInt(r.Sales.UnitsSold)},
			{"Tarifas Amazon (Comissão)", formatBRL(r.Sales.TotalSaleFees)},
			{"Frete / Logística", formatBRL(r.Sales.TotalShippingCost)},
			{"Promoções / Descontos", formatBRL(r.Sales.TotalDiscounts)},
			{"Repasse Líquido Estimado", formatBRL(r.Sales.NetRevenue)},
		}
		ry := y + 9.5
		for _, row := range rowsRight {
			pdf.SetXY(rx+4, ry)
			pdf.SetFont("Helvetica", "", 7.5)
			setText(pdf, colMuted)
			pdf.CellFormat(40, 5.5, tr(row[0]), "", 0, "L", false, 0, "")
			pdf.SetFont("Helvetica", "B", 7.5)
			setText(pdf, colText)
			pdf.CellFormat(34, 5.5, tr(row[1]), "", 1, "R", false, 0, "")
			ry += 6.2
		}
	} else {
		pdf.CellFormat(rightW-8, 5, tr("Atendimento Pré-Venda (Perguntas)"), "", 1, "L", false, 0, "")

		rowsRight := [][2]string{
			{"Perguntas sem resposta", fmt.Sprintf("%d abertas", qs.UnansweredCount)},
			{"Mais antiga aguardando", fmt.Sprintf("%.1f horas", qs.UnansweredOldestHours)},
			{"Tempo médio de resposta", fmt.Sprintf("%.0f min (n=%d)", qs.AvgResponseMinutes, qs.AnsweredSample)},
			{"Mediana de resposta", fmt.Sprintf("%.0f min (meta <= 15 min)", qs.MedianResponseMinutes)},
		}
		ry := y + 9.5
		for _, row := range rowsRight {
			pdf.SetXY(rx+4, ry)
			pdf.SetFont("Helvetica", "", 7.5)
			setText(pdf, colMuted)
			pdf.CellFormat(38, 5.5, tr(row[0]), "", 0, "L", false, 0, "")
			pdf.SetFont("Helvetica", "B", 7.5)
			setText(pdf, colText)
			pdf.CellFormat(36, 5.5, tr(row[1]), "", 1, "R", false, 0, "")
			ry += 5.7
		}

		if len(qs.TopUnansweredItems) > 0 {
			pdf.SetXY(rx+4, ry+1.5)
			pdf.SetFont("Helvetica", "B", 7.3)
			setText(pdf, colAmber)
			pdf.CellFormat(rightW-8, 4.2, tr("Anúncios com perguntas em aberto:"), "", 1, "L", false, 0, "")
			ry += 5.8
			pdf.SetFont("Helvetica", "", 7)
			setText(pdf, colText)
			for i, iq := range qs.TopUnansweredItems {
				if i >= 3 {
					break
				}
				label := iq.ItemID
				if iq.Title != "" {
					label += " - " + truncateStr(iq.Title, 28)
				}
				pdf.SetXY(rx+4, ry)
				pdf.CellFormat(rightW-18, 4.2, tr(label), "", 0, "L", false, 0, "")
				pdf.SetFont("Helvetica", "B", 7)
				pdf.CellFormat(10, 4.2, fmt.Sprintf("%dx", iq.Count), "", 1, "R", false, 0, "")
				pdf.SetFont("Helvetica", "", 7)
				ry += 4.3
			}
		}
	}

	pdf.SetY(y + boxH)
}

func drawTopItemsTable(pdf *fpdf.Fpdf, tr func(string) string, items []domain.ListingMetric) {
	widths := []float64{48, 16, 12, 12, 13, 21, 20, 20, 20}
	headers := []string{"Anúncio", "Preço", "Vis.", "Vend.", "Conv.", "Rec. Bruta", "Taxas ML", "Repasse", "Lucro Líq."}
	aligns := []string{"L", "R", "R", "R", "R", "R", "R", "R", "R"}

	drawTableHeader(pdf, tr, headers, widths, aligns)

	for i, it := range items {
		if i >= 10 {
			break
		}
		if pdf.GetY() > 268 {
			pdf.AddPage()
			drawTableHeader(pdf, tr, headers, widths, aligns)
		}
		mpCosts := it.PeriodMarketplaceCosts
		if mpCosts == 0 {
			mpCosts = it.PeriodSaleFees + it.PeriodShippingCost + it.PeriodDiscounts
		}
		netRev := it.PeriodNetRevenue
		if netRev == 0 && it.PeriodRevenue > 0 {
			netRev = it.PeriodRevenue - mpCosts
		}
		netProfit := it.PeriodNetProfit
		if netProfit == 0 && netRev > 0 && it.PeriodProductCost == 0 {
			netProfit = netRev
		}
		row := []string{
			truncateStr(it.Title, 30),
			formatBRLShort(it.Price),
			formatInt(it.PeriodVisits),
			formatInt(it.PeriodUnits),
			fmt.Sprintf("%.1f%%", it.ConversionRatePct),
			formatBRLShort(it.PeriodRevenue),
			formatBRLShort(mpCosts),
			formatBRLShort(netRev),
			formatBRLShort(netProfit),
		}
		drawTableRow(pdf, tr, row, widths, aligns, i%2 == 1)
	}
}

func drawAttentionTable(pdf *fpdf.Fpdf, tr func(string) string, items []domain.ListingMetric) {
	widths := []float64{23, 52, 14, 13, 15, 65}
	headers := []string{"Item ID", "Título", "Vis.", "Ped.", "Score", "Principal Motivo / Pendência"}
	aligns := []string{"L", "L", "R", "R", "R", "L"}

	drawTableHeader(pdf, tr, headers, widths, aligns)

	for i, it := range items {
		if i >= 12 {
			break
		}
		if pdf.GetY() > 268 {
			pdf.AddPage()
			drawTableHeader(pdf, tr, headers, widths, aligns)
		}
		scoreStr := "-"
		if it.QualityScore != nil {
			scoreStr = fmt.Sprintf("%.0f", *it.QualityScore)
		}
		reason := strings.Join(it.AttentionReasons, "; ")
		if it.PurchaseExpProblem != "" {
			reason = it.PurchaseExpProblem + " | " + reason
		}
		row := []string{
			it.ID,
			truncateStr(it.Title, 31),
			formatInt(it.PeriodVisits),
			formatInt(it.PeriodOrders),
			scoreStr,
			truncateStr(reason, 44),
		}
		drawTableRow(pdf, tr, row, widths, aligns, i%2 == 1)
	}
}

func drawTableHeader(pdf *fpdf.Fpdf, tr func(string) string, headers []string, widths []float64, aligns []string) {
	setFill(pdf, colNavy)
	setText(pdf, colWhite)
	setDraw(pdf, colNavy)
	pdf.SetFont("Helvetica", "B", 7.5)
	for i, h := range headers {
		pdf.CellFormat(widths[i], 6.5, tr(h), "1", 0, aligns[i], true, 0, "")
	}
	pdf.Ln(-1)
}

func drawTableRow(pdf *fpdf.Fpdf, tr func(string) string, cells []string, widths []float64, aligns []string, shaded bool) {
	if shaded {
		setFill(pdf, colRowStripe)
	} else {
		setFill(pdf, colWhite)
	}
	setText(pdf, colText)
	setDraw(pdf, colBorder)
	pdf.SetFont("Helvetica", "", 7.3)
	for i, c := range cells {
		pdf.CellFormat(widths[i], 5.8, tr(c), "1", 0, aligns[i], true, 0, "")
	}
	pdf.Ln(-1)
}

func drawRecommendationCard(pdf *fpdf.Fpdf, tr func(string) string, idx int, rec domain.ImprovementRecommendation) {
	accent, badgeLabel := priorityStyle(rec.Priority)

	// Pre-measure card height so we never split a card awkwardly across page boundaries.
	innerW := 172.0
	lineH := 4.3

	pdf.SetFont("Helvetica", "B", 9.5)
	titleLines := len(pdf.SplitLines([]byte(tr(fmt.Sprintf("%d. %s", idx, rec.Title))), innerW-28))
	pdf.SetFont("Helvetica", "", 8)
	evLines := len(pdf.SplitLines([]byte(tr("Evidência: "+rec.Evidence)), innerW))
	impLines := len(pdf.SplitLines([]byte(tr("Impacto: "+rec.Impact)), innerW))

	stepLines := 0
	for _, st := range rec.ActionSteps {
		stepLines += len(pdf.SplitLines([]byte(tr("- "+st)), innerW-3))
	}
	affLines := 0
	if len(rec.AffectedItems) > 0 {
		affLines = len(pdf.SplitLines([]byte(tr("Anúncios afetados: "+strings.Join(rec.AffectedItems, ", "))), innerW))
	}

	cardH := 9.0 + float64(titleLines)*4.8 + float64(evLines+impLines)*lineH + float64(stepLines)*4.1 + 5.0
	if affLines > 0 {
		cardH += float64(affLines)*4.0 + 2.0
	}
	if cardH < 28 {
		cardH = 28
	}

	ensureSpace(pdf, cardH+4)
	y := pdf.GetY()

	// Card background + border
	setFill(pdf, colCardBg)
	setDraw(pdf, colBorder)
	pdf.RoundedRect(14, y, 182, cardH, 1.8, "1234", "FD")

	// Left vertical severity stripe
	setFill(pdf, accent)
	pdf.Rect(14, y+0.5, 2.8, cardH-1.0, "F")

	// Priority badge pill (top right)
	badgeW := 24.0
	setFill(pdf, accent)
	pdf.RoundedRect(196-badgeW-3, y+3, badgeW, 5.2, 1.2, "1234", "F")
	pdf.SetXY(196-badgeW-3, y+3.4)
	pdf.SetFont("Helvetica", "B", 6.8)
	setText(pdf, colWhite)
	pdf.CellFormat(badgeW, 4.4, tr(badgeLabel), "", 0, "C", false, 0, "")

	// Category tag + Title
	pdf.SetXY(19.5, y+3)
	pdf.SetFont("Helvetica", "B", 7.2)
	setText(pdf, accent)
	pdf.CellFormat(140, 4, tr(strings.ToUpper(rec.Category)), "", 1, "L", false, 0, "")

	pdf.SetX(19.5)
	pdf.SetFont("Helvetica", "B", 9.5)
	setText(pdf, colNavy)
	pdf.MultiCell(innerW-28, 4.8, tr(fmt.Sprintf("%d. %s", idx, rec.Title)), "", "L", false)

	pdf.Ln(0.8)
	pdf.SetX(19.5)
	pdf.SetFont("Helvetica", "", 8)
	setText(pdf, colText)
	pdf.MultiCell(innerW, lineH, tr("Evidência: "+rec.Evidence), "", "L", false)

	pdf.SetX(19.5)
	setText(pdf, colMuted)
	pdf.MultiCell(innerW, lineH, tr("Impacto: "+rec.Impact), "", "L", false)

	if len(rec.ActionSteps) > 0 {
		pdf.Ln(0.8)
		setText(pdf, colText)
		pdf.SetFont("Helvetica", "", 7.8)
		for _, st := range rec.ActionSteps {
			pdf.SetX(22.0)
			pdf.MultiCell(innerW-3, 4.1, tr("- "+st), "", "L", false)
		}
	}

	if len(rec.AffectedItems) > 0 {
		pdf.Ln(0.8)
		pdf.SetX(19.5)
		pdf.SetFont("Helvetica", "B", 7.3)
		setText(pdf, colNavy)
		pdf.MultiCell(innerW, 4.0, tr("Anúncios afetados: "+strings.Join(rec.AffectedItems, ", ")), "", "L", false)
	}

	pdf.SetY(y + cardH + 3.2)
}

func drawWarningsBox(pdf *fpdf.Fpdf, tr func(string) string, warnings []string) {
	y := pdf.GetY()
	pdf.SetFont("Helvetica", "", 7.5)
	lines := 0
	for _, w := range warnings {
		lines += len(pdf.SplitLines([]byte(tr("- "+w)), 172))
	}
	boxH := 10.0 + float64(lines)*4.0
	ensureSpace(pdf, boxH+2)
	y = pdf.GetY()

	setFill(pdf, rgb{254, 249, 235})
	setDraw(pdf, colAmber)
	pdf.RoundedRect(14, y, 182, boxH, 1.5, "1234", "FD")

	pdf.SetXY(18, y+2.5)
	pdf.SetFont("Helvetica", "B", 8)
	setText(pdf, rgb{146, 64, 14})
	pdf.CellFormat(174, 4.5, tr("Observações da Coleta (avisos parciais da API)"), "", 1, "L", false, 0, "")

	pdf.SetFont("Helvetica", "", 7.5)
	setText(pdf, colText)
	for _, w := range warnings {
		pdf.SetX(18)
		pdf.MultiCell(174, 4.0, tr("- "+w), "", "L", false)
	}
	pdf.SetY(y + boxH + 2)
}

func hasExtraIntelligence(r domain.StoreMetricsReport) bool {
	return r.BillingSummary != nil || r.Advertising != nil || r.Promotions != nil || r.PostSale != nil
}

func drawExtraIntelligenceSection(pdf *fpdf.Fpdf, tr func(string) string, r domain.StoreMetricsReport) {
	// 2x2 grid of clean summary cards (90mm x 32mm each, 2mm gap).
	type miniCard struct {
		title  string
		accent rgb
		lines  []string
	}
	var cards []miniCard

	if bs := r.BillingSummary; bs != nil && len(bs.Periods) > 0 {
		cards = append(cards, miniCard{
			title:  fmt.Sprintf("DRE Faturamento ML (%d períodos)", len(bs.Periods)),
			accent: colBlue,
			lines: []string{
				fmt.Sprintf("Total encargos: %s | Bonificações: %s", formatBRL(bs.TotalCharges), formatBRL(bs.Bonuses)),
				fmt.Sprintf("Venda: %s | Envios: %s | Ads: %s", formatBRL(bs.SaleFees), formatBRL(bs.ShippingCharges), formatBRL(bs.AdsCharges)),
				fmt.Sprintf("Pago: %s | Saldo devedor: %s | Docs: %d", formatBRL(bs.TotalPaid), formatBRL(bs.TotalDebt), bs.DocumentsCount),
			},
		})
	}

	if ad := r.Advertising; ad != nil {
		if ad.Enabled {
			cards = append(cards, miniCard{
				title:  fmt.Sprintf("Product Ads (%d camp. ativas)", ad.ActiveCampaigns),
				accent: colGreen,
				lines: []string{
					fmt.Sprintf("Investido: %s | Receita Ads: %s", formatBRL(ad.TotalSpend), formatBRL(ad.TotalRevenue)),
					fmt.Sprintf("ROAS: %.2fx | ACOS: %.1f%% | TACOS: %.1f%%", ad.ROAS, ad.ACOS, r.Sales.TACOS),
					fmt.Sprintf("Cliques: %s | Impressões: %s | CTR: %.2f%%", formatInt(ad.Clicks), formatInt(ad.Impressions), ad.CTR),
				},
			})
		} else {
			cards = append(cards, miniCard{
				title:  "Product Ads",
				accent: colMuted,
				lines: []string{
					truncateStr(fallbackStr(ad.Note, "Product Ads ainda não ativado nesta conta."), 64),
				},
			})
		}
	}

	if ps := r.PostSale; ps != nil {
		ratingStr := "Sem avaliações"
		if ps.TotalReviewsCount > 0 {
			ratingStr = fmt.Sprintf("%.2f/5,0 (%d avaliações em %d anúncios)", ps.AvgStoreRating, ps.TotalReviewsCount, ps.ReviewedItemsCount)
		}
		cards = append(cards, miniCard{
			title:  "Pós-Venda & Avaliações",
			accent: colAmber,
			lines: []string{
				fmt.Sprintf("Reclamações abertas: %d | Recentes: %d", ps.OpenClaimsCount, ps.RecentClaimsCount),
				fmt.Sprintf("Mensagens não lidas: %d (%d conversas)", ps.UnreadMessagesCount, ps.UnreadConversationsCount),
				"Avaliações produtos: " + ratingStr,
			},
		})
	}

	if pr := r.Promotions; pr != nil {
		cards = append(cards, miniCard{
			title:  "Promoções & Ofertas",
			accent: colNavy,
			lines: []string{
				fmt.Sprintf("Campanhas ativas: %d | Elegíveis/convites: %d", pr.ActiveCount, pr.CandidateCount),
				fmt.Sprintf("Anúncios com preço promocional ativo: %d", pr.DiscountedItemsCount),
			},
		})
	}

	cardW := 89.0
	gap := 4.0
	cardH := 23.0
	for i := 0; i < len(cards); i += 2 {
		ensureSpace(pdf, cardH+4)
		rowY := pdf.GetY()
		for col := 0; col < 2 && i+col < len(cards); col++ {
			c := cards[i+col]
			x := 14.0 + float64(col)*(cardW+gap)
			setFill(pdf, colCardBg)
			setDraw(pdf, colBorder)
			pdf.RoundedRect(x, rowY, cardW, cardH, 1.8, "1234", "FD")
			setFill(pdf, c.accent)
			pdf.Rect(x, rowY+0.6, 2.2, cardH-1.2, "F")

			pdf.SetXY(x+4.5, rowY+2.5)
			pdf.SetFont("Helvetica", "B", 8.0)
			setText(pdf, colNavy)
			pdf.CellFormat(cardW-7, 4.2, tr(c.title), "", 1, "L", false, 0, "")

			pdf.SetFont("Helvetica", "", 7.1)
			setText(pdf, colText)
			for li, line := range c.lines {
				pdf.SetXY(x+4.5, rowY+7.6+float64(li)*4.4)
				pdf.CellFormat(cardW-7, 4.0, tr(truncateStr(line, 66)), "", 0, "L", false, 0, "")
			}
		}
		pdf.SetY(rowY + cardH + 3.0)
	}
}

func ensureSpace(pdf *fpdf.Fpdf, neededMM float64) {
	if pdf.GetY()+neededMM > 280.0 {
		pdf.AddPage()
	}
}

func priorityStyle(p string) (rgb, string) {
	switch strings.ToLower(p) {
	case "critica":
		return colRed, "CRÍTICA"
	case "alta":
		return colAmber, "ALTA"
	case "media":
		return colBlue, "MÉDIA"
	default:
		return colGreen, "OPORTUNIDADE"
	}
}

func reputationColor(levelID string) rgb {
	switch levelID {
	case "5_green":
		return colGreen
	case "4_light_green":
		return colLightGrn
	case "3_yellow":
		return colAmber
	case "2_orange":
		return colOrange
	case "1_red":
		return colRed
	default:
		return colMuted
	}
}

func setFill(pdf *fpdf.Fpdf, c rgb) { pdf.SetFillColor(c.r, c.g, c.b) }
func setDraw(pdf *fpdf.Fpdf, c rgb) { pdf.SetDrawColor(c.r, c.g, c.b) }
func setText(pdf *fpdf.Fpdf, c rgb) { pdf.SetTextColor(c.r, c.g, c.b) }

func sanitizeForCP1252(s string) string {
	replacer := strings.NewReplacer(
		"—", "-",
		"–", "-",
		"“", "\"",
		"”", "\"",
		"’", "'",
		"‘", "'",
		"•", "-",
		"≤", "<=",
		"≥", ">=",
		"×", "x",
		"→", "->",
	)
	return replacer.Replace(s)
}

func formatBRL(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	intPart := int64(v)
	cents := int64(math.Round((v - float64(intPart)) * 100))
	if cents == 100 {
		intPart++
		cents = 0
	}
	s := fmt.Sprintf("R$ %s,%02d", formatInt64(intPart), cents)
	if neg {
		return "-" + s
	}
	return s
}

func formatBRLShort(v float64) string {
	return fmt.Sprintf("R$ %.2f", v)
}

func formatInt(v int) string {
	return formatInt64(int64(v))
}

func formatInt64(v int64) string {
	s := fmt.Sprintf("%d", v)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte('.')
		}
	}
	for i := rem; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte('.')
		}
	}
	return b.String()
}

func formatShortDate(iso string) string {
	if len(iso) >= 10 && iso[4] == '-' && iso[7] == '-' {
		return iso[8:10] + "/" + iso[5:7]
	}
	return iso
}

func truncateStr(s string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

func fallbackStr(v, fb string) string {
	if strings.TrimSpace(v) == "" {
		return fb
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func marketplaceDisplayName(mp domain.MarketplaceID) string {
	switch mp {
	case domain.MarketplaceShopee:
		return "Shopee"
	case domain.MarketplaceAmazon:
		return "Amazon"
	case domain.MarketplaceAll:
		return "Todos os Marketplaces"
	default:
		return "Mercado Livre"
	}
}
