package mercadolivre

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"az3d-backend/internal/marketplacehub/domain"
)

// ItemAdsSnapshot holds per-listing Product Ads metrics returned by the bulk advertiser items endpoint.
type ItemAdsSnapshot struct {
	ItemID      string
	Status      string
	Spend       float64
	Revenue     float64
	Clicks      int
	Impressions int
	ACOS        float64
}

// ItemSalePriceInfo holds active sale & regular price details from GET /items/{id}/sale_price.
type ItemSalePriceInfo struct {
	Amount        float64
	RegularAmount float64
	CurrencyID    string
	PromotionID   string
	PromotionType string
}

// ItemReviewsSummary holds rating average, total count, and latest reviews from GET /reviews/item/{id}.
type ItemReviewsSummary struct {
	RatingAverage float64
	TotalReviews  int
	RecentReviews []domain.ProductReviewHighlight
}

// ListingFeeEstimate holds the official ML unit sale fee estimate from GET /sites/{site}/listing_prices.
type ListingFeeEstimate struct {
	SaleFeeAmount float64
	PercentageFee float64
	FixedFee      float64
}

// GetBillingSummary fetches official Mercado Livre monthly billing statements (DRE) using
// /billing/integration/monthly/periods + sequential /billing/integration/periods/key/{KEY}/summary/details
// and /billing/integration/periods/key/{KEY}/documents?limit=1.
func (p *Provider) GetBillingSummary(ctx context.Context, accountKey, siteID string, from, to time.Time) (*domain.BillingSummaryMetrics, error) {
	summary, _, err := p.buildBillingSummaryFromPeriods(ctx, accountKey, siteID, from, to, nil, nil)
	return summary, err
}

func (p *Provider) buildBillingSummaryFromPeriods(
	ctx context.Context,
	accountKey, siteID string,
	from, to time.Time,
	prefetched []billingPeriodMeta,
	rowsByPeriod map[string][]billingDetailRow,
) (*domain.BillingSummaryMetrics, []string, error) {
	fromUTC := from.UTC()
	toUTC := to.UTC()

	periods := prefetched
	if len(periods) == 0 {
		fetched, err := p.fetchBillingMonthlyPeriods(ctx, accountKey)
		if err != nil {
			return nil, nil, err
		}
		periods = fetched
	}
	if len(periods) == 0 {
		return nil, nil, nil
	}

	selected := selectOverlappingBillingPeriods(periods, fromUTC, toUTC, 6)
	// If the requested short window falls outside closed dates, still include the latest 2 periods.
	if len(selected) == 0 {
		for i := 0; i < len(periods) && i < 2; i++ {
			selected = append(selected, periods[i])
		}
	}

	out := &domain.BillingSummaryMetrics{
		CurrencyID: siteCurrency(siteID),
		Periods:    make([]domain.BillingPeriodSummary, 0, len(selected)),
	}
	var partialPeriods []string

	// Sequential queries per official ML billing guidance (never call /summary/details in parallel).
	for _, pm := range selected {
		if cached, ok := p.getCachedBillingSummary(ctx, accountKey, pm.Key); ok {
			out.TotalCharges += cached.TotalCharges
			out.SaleFees += cached.SaleFees
			out.ShippingCharges += cached.ShippingCharges
			out.AdsCharges += cached.AdsCharges
			out.OtherCharges += cached.OtherCharges
			out.Bonuses += cached.Bonuses
			out.TotalPaid += cached.TotalPaid
			out.TotalDebt += cached.TotalDebt
			out.DocumentsCount += cached.DocumentsCount
			out.Periods = append(out.Periods, cached)
			continue
		}

		periodSummary := domain.BillingPeriodSummary{
			Key:            pm.Key,
			DateFrom:       pm.DateFrom,
			DateTo:         pm.DateTo,
			Status:         pm.Status,
			ExpirationDate: pm.ExpirationDate,
			TotalCharges:   round2(pm.Amount),
			TotalDebt:      round2(pm.UnpaidAmount),
		}

		// When /group/ML/details rows were already downloaded for this period, reconcile the
		// DRE breakdown and document count directly from those rows with ZERO extra /billing
		// requests (keeps 90-day queries inside ML's strict 5 requests/minute quota).
		if rowsByPeriod != nil {
			if detailRows := rowsByPeriod[pm.Key]; len(detailRows) > 0 {
				reconcileBillingPeriodFromDetails(&periodSummary, detailRows)
				if periodSummary.TotalPaid == 0 && periodSummary.TotalCharges > 0 && strings.EqualFold(periodSummary.Status, "CLOSED") {
					if paid := periodSummary.TotalCharges - periodSummary.TotalDebt; paid > 0 {
						periodSummary.TotalPaid = round2(paid)
					}
				}
				p.setCachedBillingSummary(ctx, accountKey, pm.Key, pm.Status, periodSummary)
				out.TotalCharges += periodSummary.TotalCharges
				out.SaleFees += periodSummary.SaleFees
				out.ShippingCharges += periodSummary.ShippingCharges
				out.AdsCharges += periodSummary.AdsCharges
				out.OtherCharges += periodSummary.OtherCharges
				out.Bonuses += periodSummary.Bonuses
				out.TotalPaid += periodSummary.TotalPaid
				out.TotalDebt += periodSummary.TotalDebt
				out.DocumentsCount += periodSummary.DocumentsCount
				out.Periods = append(out.Periods, periodSummary)
				continue
			}
		}

		summaryOK := false
		sumPartial206 := false
		if !p.isBillingRateLimited(accountKey) {
			sumPath := fmt.Sprintf("/billing/integration/periods/key/%s/summary/details?group=ML", url.PathEscape(pm.Key))
			sumRes, sumErr := p.doBillingJSON(ctx, accountKey, sumPath)
			if sumErr == nil && sumRes != nil && sumRes.StatusCode == http.StatusBadRequest {
				// Defensive fallback in case ML rejects the group query parameter on /summary/details.
				sumRes, sumErr = p.doBillingJSON(ctx, accountKey, fmt.Sprintf("/billing/integration/periods/key/%s/summary/details", url.PathEscape(pm.Key)))
			}
			sumPartial206 = sumRes != nil && sumRes.StatusCode == http.StatusPartialContent
			if sumErr == nil && sumRes != nil && (sumRes.StatusCode == http.StatusOK || sumRes.StatusCode == http.StatusPartialContent) {
				var detail struct {
					Period struct {
						Key            string `json:"key"`
						DateFrom       string `json:"date_from"`
						DateTo         string `json:"date_to"`
						ExpirationDate string `json:"expiration_date"`
					} `json:"period"`
					BillIncludes struct {
						TotalAmount      float64 `json:"total_amount"`
						TotalPerceptions float64 `json:"total_perceptions"`
						Charges          []struct {
							Label  string  `json:"label"`
							Amount float64 `json:"amount"`
							Type   string  `json:"type"`
						} `json:"charges"`
						Bonuses []struct {
							Label  string  `json:"label"`
							Amount float64 `json:"amount"`
							Type   string  `json:"type"`
						} `json:"bonuses"`
					} `json:"bill_includes"`
					PaymentCollected struct {
						OperationDiscount float64 `json:"operation_discount"`
						TotalPayment      float64 `json:"total_payment"`
						TotalCreditNote   float64 `json:"total_credit_note"`
						TotalCollected    float64 `json:"total_collected"`
						TotalDebt         float64 `json:"total_debt"`
					} `json:"payment_collected"`
				}
				if json.Unmarshal(sumRes.RawBody, &detail) == nil {
					if detail.Period.DateFrom != "" {
						periodSummary.DateFrom = detail.Period.DateFrom
					}
					if detail.Period.DateTo != "" {
						periodSummary.DateTo = detail.Period.DateTo
					}
					if detail.Period.ExpirationDate != "" {
						periodSummary.ExpirationDate = detail.Period.ExpirationDate
					}
					if detail.BillIncludes.TotalAmount > 0 {
						periodSummary.TotalCharges = round2(detail.BillIncludes.TotalAmount)
					}
					if detail.PaymentCollected.TotalCollected > 0 {
						periodSummary.TotalPaid = round2(detail.PaymentCollected.TotalCollected)
					}
					if detail.PaymentCollected.TotalDebt > 0 || detail.PaymentCollected.TotalCollected > 0 {
						periodSummary.TotalDebt = round2(detail.PaymentCollected.TotalDebt)
					}

					var saleFees, shipCharges, adsCharges, otherCharges, bonuses float64
					breakdown := make([]domain.BillingChargeGroup, 0, len(detail.BillIncludes.Charges))
					for _, ch := range detail.BillIncludes.Charges {
						amt := math.Abs(ch.Amount)
						if amt == 0 {
							continue
						}
						t := strings.ToUpper(strings.TrimSpace(ch.Type))
						lbl := strings.TrimSpace(ch.Label)
						lblLow := strings.ToLower(lbl)
						switch {
						case t == "PADS" || t == "BADS" || t == "DISPLAY" || strings.Contains(lblLow, "publicidade") || strings.Contains(lblLow, "product ads"):
							adsCharges += amt
						case t == "CXD" || t == "CFLX" || t == "CFL" || t == "CENV" || strings.Contains(lblLow, "envio") || strings.Contains(lblLow, "envío") || strings.Contains(lblLow, "frete"):
							shipCharges += amt
						case t == "CV" || t == "CVG" || t == "CVF" || t == "CVC" || t == "CF" || t == "CCMP" || strings.Contains(lblLow, "venda") || strings.Contains(lblLow, "venta") || strings.Contains(lblLow, "tarifa") || strings.Contains(lblLow, "comiss"):
							saleFees += amt
						default:
							otherCharges += amt
						}
						breakdown = append(breakdown, domain.BillingChargeGroup{
							Label:  firstNonEmpty(lbl, t, "Encargo ML"),
							Type:   t,
							Amount: round2(amt),
						})
					}
					for _, b := range detail.BillIncludes.Bonuses {
						bonuses += math.Abs(b.Amount)
					}
					sort.Slice(breakdown, func(i, j int) bool { return breakdown[i].Amount > breakdown[j].Amount })

					periodSummary.SaleFees = round2(saleFees)
					periodSummary.ShippingCharges = round2(shipCharges)
					periodSummary.AdsCharges = round2(adsCharges)
					periodSummary.OtherCharges = round2(otherCharges)
					periodSummary.Bonuses = round2(bonuses)
					periodSummary.ChargeBreakdown = breakdown
					if periodSummary.TotalCharges == 0 {
						periodSummary.TotalCharges = round2(saleFees + shipCharges + adsCharges + otherCharges)
					}
					if len(detail.BillIncludes.Charges) > 0 || len(detail.BillIncludes.Bonuses) > 0 || detail.BillIncludes.TotalAmount > 0 {
						summaryOK = true
					}
				}
			}
		}

		if !summaryOK && periodSummary.TotalCharges > 0 {
			partialPeriods = append(partialPeriods, pm.Key)
		}
		if periodSummary.TotalPaid == 0 && periodSummary.TotalCharges > 0 && strings.EqualFold(periodSummary.Status, "CLOSED") {
			if paid := periodSummary.TotalCharges - periodSummary.TotalDebt; paid > 0 {
				periodSummary.TotalPaid = round2(paid)
			}
		}

		// Lightweight document count only when /billing budget allows (<=2 cycles and not rate-limited).
		docOK := true
		if len(selected) <= 2 && !p.isBillingRateLimited(accountKey) {
			docOK = false
			docPath := fmt.Sprintf("/billing/integration/periods/key/%s/documents?group=ML&limit=1", url.PathEscape(pm.Key))
			if docRes, docErr := p.doBillingJSONWithRetry(ctx, accountKey, docPath, false); docErr == nil && docRes != nil && docRes.StatusCode >= 200 && docRes.StatusCode < 300 {
				var docPayload struct {
					Total int `json:"total"`
				}
				if json.Unmarshal(docRes.RawBody, &docPayload) == nil {
					periodSummary.DocumentsCount = docPayload.Total
					docOK = docRes.StatusCode == http.StatusOK
				}
			}
		}

		if summaryOK && !sumPartial206 && docOK {
			p.setCachedBillingSummary(ctx, accountKey, pm.Key, pm.Status, periodSummary)
		}

		out.TotalCharges += periodSummary.TotalCharges
		out.SaleFees += periodSummary.SaleFees
		out.ShippingCharges += periodSummary.ShippingCharges
		out.AdsCharges += periodSummary.AdsCharges
		out.OtherCharges += periodSummary.OtherCharges
		out.Bonuses += periodSummary.Bonuses
		out.TotalPaid += periodSummary.TotalPaid
		out.TotalDebt += periodSummary.TotalDebt
		out.DocumentsCount += periodSummary.DocumentsCount
		out.Periods = append(out.Periods, periodSummary)
	}

	out.TotalCharges = round2(out.TotalCharges)
	out.SaleFees = round2(out.SaleFees)
	out.ShippingCharges = round2(out.ShippingCharges)
	out.AdsCharges = round2(out.AdsCharges)
	out.OtherCharges = round2(out.OtherCharges)
	out.Bonuses = round2(out.Bonuses)
	out.TotalPaid = round2(out.TotalPaid)
	out.TotalDebt = round2(out.TotalDebt)
	return out, partialPeriods, nil
}

// reconcileBillingPeriodFromDetails populates DRE charge breakdown directly from official
// /billing/integration/periods/key/{KEY}/group/ML/details rows when /summary/details is unavailable.
func reconcileBillingPeriodFromDetails(target *domain.BillingPeriodSummary, rows []billingDetailRow) {
	var saleFees, shipCharges, adsCharges, otherCharges, bonuses float64
	byGroup := make(map[string]*domain.BillingChargeGroup)
	docIDs := make(map[string]struct{})

	for _, r := range rows {
		if r.DocumentInfo != nil {
			if did := strings.TrimSpace(idString(r.DocumentInfo.DocumentID)); did != "" && did != "0" {
				docIDs[did] = struct{}{}
			}
		}
		if strings.EqualFold(strings.TrimSpace(r.ChargeInfo.DebitedFromOperation), "NO") {
			continue
		}
		subType := strings.ToUpper(strings.TrimSpace(r.ChargeInfo.DetailSubType))
		if subType == "CFONPN" {
			continue
		}
		amt := math.Abs(r.ChargeInfo.DetailAmount)
		if amt == 0 {
			continue
		}
		detailType := strings.ToUpper(strings.TrimSpace(r.ChargeInfo.DetailType))
		txDetail := strings.TrimSpace(r.ChargeInfo.TransactionDetail)
		txLow := strings.ToLower(txDetail)
		mp := ""
		if r.MarketplaceInfo != nil {
			mp = strings.ToUpper(strings.TrimSpace(r.MarketplaceInfo.Marketplace))
		}

		if detailType == "BONUS" {
			bonuses += amt
			continue
		}

		switch {
		case subType == "PADS" || subType == "BADS" || subType == "DISPLAY" || strings.Contains(txLow, "publicidade") || strings.Contains(txLow, "product ads"):
			adsCharges += amt
		case mp == "SHIPPING" || subType == "CXD" || subType == "CFLX" || subType == "CFL" || subType == "CENV" || strings.Contains(txLow, "envio") || strings.Contains(txLow, "envío") || strings.Contains(txLow, "frete"):
			shipCharges += amt
		case subType == "CV" || subType == "CVG" || subType == "CVF" || subType == "CVC" || subType == "CF" || subType == "CCMP" || mp == "CORE" || mp == "ML" || strings.Contains(txLow, "venda") || strings.Contains(txLow, "vender") || strings.Contains(txLow, "venta") || strings.Contains(txLow, "tarifa") || strings.Contains(txLow, "comiss") || strings.Contains(txLow, "custo fixo"):
			saleFees += amt
		default:
			otherCharges += amt
		}

		grpKey := firstNonEmpty(subType, txDetail, "OUTRO")
		grp, ok := byGroup[grpKey]
		if !ok {
			grp = &domain.BillingChargeGroup{
				Label: firstNonEmpty(txDetail, subType, "Encargo ML"),
				Type:  subType,
			}
			byGroup[grpKey] = grp
		}
		grp.Amount += amt
	}

	breakdown := make([]domain.BillingChargeGroup, 0, len(byGroup))
	for _, g := range byGroup {
		g.Amount = round2(g.Amount)
		breakdown = append(breakdown, *g)
	}
	sort.Slice(breakdown, func(i, j int) bool { return breakdown[i].Amount > breakdown[j].Amount })

	target.SaleFees = round2(saleFees)
	target.ShippingCharges = round2(shipCharges)
	target.AdsCharges = round2(adsCharges)
	target.OtherCharges = round2(otherCharges)
	target.Bonuses = round2(bonuses)
	target.ChargeBreakdown = breakdown
	if target.DocumentsCount == 0 && len(docIDs) > 0 {
		target.DocumentsCount = len(docIDs)
	}
	if target.TotalCharges == 0 {
		target.TotalCharges = round2(saleFees + shipCharges + adsCharges + otherCharges)
	}
}

// GetProductAdsMetrics retrieves Product Ads advertiser, campaign metrics (with summary), and per-item Ads metrics
// using the official Api-Version: 1 (/advertising/advertisers) and api-version: 2 (/advertising/advertisers/{id}/product_ads/...) endpoints.
func (p *Provider) GetProductAdsMetrics(ctx context.Context, accountKey, siteID string, from, to time.Time) (*domain.AdvertisingMetrics, map[string]ItemAdsSnapshot, error) {
	itemMap := make(map[string]ItemAdsSnapshot)
	out := &domain.AdvertisingMetrics{
		CurrencyID: siteCurrency(siteID),
	}

	// 1. Discover advertiser_id for Product Ads (PADS).
	advRes, err := p.doJSONWithHeaders(ctx, accountKey, http.MethodGet, "/advertising/advertisers?product_id=PADS", nil, map[string]string{
		"Api-Version": "1",
	})
	if err != nil {
		return nil, itemMap, err
	}
	if advRes.StatusCode == http.StatusNotFound {
		out.Enabled = false
		out.Note = "Product Ads ainda não está habilitado nesta conta (ative em Mercado Livre > Publicidade)."
		return out, itemMap, nil
	}
	if advRes.StatusCode < 200 || advRes.StatusCode >= 300 {
		return nil, itemMap, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			advRes.StatusCode,
			fmt.Sprintf("Falha ao consultar conta de Product Ads (%s).", formatUpstreamDetail(advRes.StatusCode, advRes.RawBody, advRes.JSON)),
			advRes.JSON,
		)
	}

	var advPayload struct {
		Advertisers []struct {
			AdvertiserID   int64  `json:"advertiser_id"`
			SiteID         string `json:"site_id"`
			AdvertiserName string `json:"advertiser_name"`
			AccountName    string `json:"account_name"`
		} `json:"advertisers"`
	}
	if err := json.Unmarshal(advRes.RawBody, &advPayload); err != nil {
		return nil, itemMap, fmt.Errorf("decode ML advertisers: %w", err)
	}
	if len(advPayload.Advertisers) == 0 {
		out.Enabled = false
		out.Note = "Nenhum anunciante Product Ads encontrado para esta conta."
		return out, itemMap, nil
	}

	chosen := advPayload.Advertisers[0]
	for _, a := range advPayload.Advertisers {
		if siteID != "" && strings.EqualFold(a.SiteID, siteID) {
			chosen = a
			break
		}
	}
	out.Enabled = true
	out.AdvertiserID = chosen.AdvertiserID
	out.AdvertiserName = firstNonEmpty(chosen.AdvertiserName, chosen.AccountName)

	// Product Ads metrics API supports up to 90 days backward from today.
	nowUTC := time.Now().UTC()
	toUTC := to.UTC()
	fromUTC := from.UTC()
	minFrom := nowUTC.AddDate(0, 0, -89)
	if toMin := toUTC.AddDate(0, 0, -89); toMin.After(minFrom) {
		minFrom = toMin
	}
	if toUTC.Before(minFrom) {
		out.Note = "Métricas de Product Ads ficam disponíveis na API do ML apenas nos últimos 90 dias."
		return out, itemMap, nil
	}
	if fromUTC.Before(minFrom) {
		fromUTC = minFrom
		out.Note = "Métricas de Product Ads limitadas pela API do ML aos últimos 90 dias."
	}
	dateFrom := fromUTC.Format("2006-01-02")
	dateTo := toUTC.Format("2006-01-02")

	// 2. Fetch campaigns + summarized store metrics in a single call.
	campMetrics := "clicks,prints,ctr,cost,cpc,acos,cvr,roas,units_quantity,direct_amount,indirect_amount,total_amount"
	qCamp := url.Values{}
	qCamp.Set("limit", "50")
	qCamp.Set("offset", "0")
	qCamp.Set("date_from", dateFrom)
	qCamp.Set("date_to", dateTo)
	qCamp.Set("metrics", campMetrics)
	qCamp.Set("metrics_summary", "true")

	campPath := fmt.Sprintf("/advertising/advertisers/%d/product_ads/campaigns?%s", chosen.AdvertiserID, qCamp.Encode())
	campRes, campErr := p.doJSONWithHeaders(ctx, accountKey, http.MethodGet, campPath, nil, map[string]string{
		"api-version": "2",
	})
	if campErr != nil {
		return out, itemMap, campErr
	}
	if campRes.StatusCode >= 200 && campRes.StatusCode < 300 {
		type adsMetricsBlock struct {
			Clicks         int     `json:"clicks"`
			Prints         int     `json:"prints"`
			CTR            float64 `json:"ctr"`
			Cost           float64 `json:"cost"`
			CPC            float64 `json:"cpc"`
			ACOS           float64 `json:"acos"`
			CVR            float64 `json:"cvr"`
			ROAS           float64 `json:"roas"`
			UnitsQuantity  int     `json:"units_quantity"`
			DirectAmount   float64 `json:"direct_amount"`
			IndirectAmount float64 `json:"indirect_amount"`
			TotalAmount    float64 `json:"total_amount"`
		}
		var campPayload struct {
			Results []struct {
				ID         int64           `json:"id"`
				Name       string          `json:"name"`
				Status     string          `json:"status"`
				Strategy   string          `json:"strategy"`
				Budget     float64         `json:"budget"`
				CurrencyID string          `json:"currency_id"`
				ACOSTarget float64         `json:"acos_target"`
				Metrics    adsMetricsBlock `json:"metrics"`
			} `json:"results"`
			MetricsSummary *adsMetricsBlock `json:"metrics_summary"`
		}
		if err := json.Unmarshal(campRes.RawBody, &campPayload); err == nil {
			for _, c := range campPayload.Results {
				if c.CurrencyID != "" {
					out.CurrencyID = c.CurrencyID
				}
				if strings.EqualFold(c.Status, "active") {
					out.ActiveCampaigns++
				}
				m := c.Metrics
				roas := m.ROAS
				if roas == 0 && m.Cost > 0 && m.TotalAmount > 0 {
					roas = m.TotalAmount / m.Cost
				}
				acos := m.ACOS
				if acos == 0 && m.TotalAmount > 0 && m.Cost > 0 {
					acos = (m.Cost * 100.0) / m.TotalAmount
				}
				ctr := m.CTR
				if ctr == 0 && m.Prints > 0 && m.Clicks > 0 {
					ctr = (float64(m.Clicks) * 100.0) / float64(m.Prints)
				}
				cpc := m.CPC
				if cpc == 0 && m.Clicks > 0 && m.Cost > 0 {
					cpc = m.Cost / float64(m.Clicks)
				}
				out.Campaigns = append(out.Campaigns, domain.AdCampaignMetric{
					ID:          c.ID,
					Name:        firstNonEmpty(strings.TrimSpace(c.Name), fmt.Sprintf("Campanha #%d", c.ID)),
					Status:      c.Status,
					Strategy:    c.Strategy,
					Budget:      round2(c.Budget),
					ACOSTarget:  round2(c.ACOSTarget),
					Spend:       round2(m.Cost),
					Revenue:     round2(m.TotalAmount),
					Impressions: m.Prints,
					Clicks:      m.Clicks,
					CTR:         round2(ctr),
					CPC:         round2(cpc),
					ACOS:        round2(acos),
					ROAS:        round2(roas),
					Units:       m.UnitsQuantity,
				})
			}
			sort.Slice(out.Campaigns, func(i, j int) bool {
				if out.Campaigns[i].Spend != out.Campaigns[j].Spend {
					return out.Campaigns[i].Spend > out.Campaigns[j].Spend
				}
				return out.Campaigns[i].Revenue > out.Campaigns[j].Revenue
			})

			if ms := campPayload.MetricsSummary; ms != nil {
				out.TotalSpend = round2(ms.Cost)
				out.TotalRevenue = round2(ms.TotalAmount)
				out.DirectRevenue = round2(ms.DirectAmount)
				out.IndirectRevenue = round2(ms.IndirectAmount)
				out.Impressions = ms.Prints
				out.Clicks = ms.Clicks
				out.CTR = round2(ms.CTR)
				out.CPC = round2(ms.CPC)
				out.ACOS = round2(ms.ACOS)
				out.ROAS = round2(ms.ROAS)
				out.CVR = round2(ms.CVR)
				out.AttributedUnits = ms.UnitsQuantity
			} else {
				// Aggregate from campaigns if metrics_summary was omitted.
				for _, c := range out.Campaigns {
					out.TotalSpend += c.Spend
					out.TotalRevenue += c.Revenue
					out.Impressions += c.Impressions
					out.Clicks += c.Clicks
					out.AttributedUnits += c.Units
				}
				out.TotalSpend = round2(out.TotalSpend)
				out.TotalRevenue = round2(out.TotalRevenue)
			}
			if out.CTR == 0 && out.Impressions > 0 && out.Clicks > 0 {
				out.CTR = round2(float64(out.Clicks) * 100.0 / float64(out.Impressions))
			}
			if out.CPC == 0 && out.Clicks > 0 && out.TotalSpend > 0 {
				out.CPC = round2(out.TotalSpend / float64(out.Clicks))
			}
			if out.ACOS == 0 && out.TotalRevenue > 0 && out.TotalSpend > 0 {
				out.ACOS = round2(out.TotalSpend * 100.0 / out.TotalRevenue)
			}
			if out.ROAS == 0 && out.TotalSpend > 0 && out.TotalRevenue > 0 {
				out.ROAS = round2(out.TotalRevenue / out.TotalSpend)
			}
		}
	}

	// 3. Fetch per-item Ads metrics in a single bulk call so items table shows exact Ad Spend & ACOS.
	qItems := url.Values{}
	qItems.Set("limit", "100")
	qItems.Set("offset", "0")
	qItems.Set("date_from", dateFrom)
	qItems.Set("date_to", dateTo)
	qItems.Set("metrics", "clicks,prints,cost,cpc,acos,units_quantity,total_amount")
	itemsPath := fmt.Sprintf("/advertising/advertisers/%d/product_ads/items?%s", chosen.AdvertiserID, qItems.Encode())
	if itemsRes, itemsErr := p.doJSONWithHeaders(ctx, accountKey, http.MethodGet, itemsPath, nil, map[string]string{
		"api-version": "2",
	}); itemsErr == nil && itemsRes != nil && itemsRes.StatusCode >= 200 && itemsRes.StatusCode < 300 {
		var itemsPayload struct {
			Results []struct {
				ItemID  string `json:"item_id"`
				Status  string `json:"status"`
				Metrics struct {
					Clicks      int     `json:"clicks"`
					Prints      int     `json:"prints"`
					Cost        float64 `json:"cost"`
					ACOS        float64 `json:"acos"`
					TotalAmount float64 `json:"total_amount"`
				} `json:"metrics"`
			} `json:"results"`
		}
		if json.Unmarshal(itemsRes.RawBody, &itemsPayload) == nil {
			for _, r := range itemsPayload.Results {
				if strings.TrimSpace(r.ItemID) == "" {
					continue
				}
				acos := r.Metrics.ACOS
				if acos == 0 && r.Metrics.TotalAmount > 0 && r.Metrics.Cost > 0 {
					acos = (r.Metrics.Cost * 100.0) / r.Metrics.TotalAmount
				}
				itemMap[strings.TrimSpace(r.ItemID)] = ItemAdsSnapshot{
					ItemID:      strings.TrimSpace(r.ItemID),
					Status:      strings.TrimSpace(r.Status),
					Spend:       round2(r.Metrics.Cost),
					Revenue:     round2(r.Metrics.TotalAmount),
					Clicks:      r.Metrics.Clicks,
					Impressions: r.Metrics.Prints,
					ACOS:        round2(acos),
				}
			}
		}
	}

	return out, itemMap, nil
}

// GetSellerPromotions fetches seller promotion invitations & active campaigns via
// GET /seller-promotions/users/{user_id}?app_version=v2.
func (p *Provider) GetSellerPromotions(ctx context.Context, accountKey, userID string) (*domain.PromotionsMetrics, error) {
	path := fmt.Sprintf("/seller-promotions/users/%s?app_version=v2&limit=50", url.PathEscape(userID))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		return &domain.PromotionsMetrics{}, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar promoções da loja (%s).", formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}

	var payload struct {
		Results []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Type         string `json:"type"`
			Status       string `json:"status"`
			StartDate    string `json:"start_date"`
			FinishDate   string `json:"finish_date"`
			DeadlineDate string `json:"deadline_date"`
			Benefits     *struct {
				MeliPercent   float64 `json:"meli_percent"`
				SellerPercent float64 `json:"seller_percent"`
			} `json:"benefits"`
		} `json:"results"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return nil, fmt.Errorf("decode ML seller promotions: %w", err)
	}

	out := &domain.PromotionsMetrics{
		Campaigns: make([]domain.PromotionCampaignMetric, 0, len(payload.Results)),
	}
	for _, c := range payload.Results {
		st := strings.ToLower(strings.TrimSpace(c.Status))
		if st == "started" || st == "active" {
			out.ActiveCount++
		} else if st == "candidate" || st == "pending" || st == "programmed" {
			out.CandidateCount++
		}
		var meliPct, sellerPct float64
		if c.Benefits != nil {
			meliPct = round2(c.Benefits.MeliPercent)
			sellerPct = round2(c.Benefits.SellerPercent)
		}
		out.Campaigns = append(out.Campaigns, domain.PromotionCampaignMetric{
			ID:            c.ID,
			Name:          firstNonEmpty(strings.TrimSpace(c.Name), formatPromotionTypeLabel(c.Type)),
			Type:          c.Type,
			Status:        c.Status,
			StartDate:     c.StartDate,
			FinishDate:    c.FinishDate,
			DeadlineDate:  c.DeadlineDate,
			MeliPercent:   meliPct,
			SellerPercent: sellerPct,
		})
	}
	// Show active/started campaigns first, then candidate/pending, then finished.
	rankPromo := func(st string) int {
		switch strings.ToLower(strings.TrimSpace(st)) {
		case "started", "active":
			return 0
		case "candidate", "pending", "programmed":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(out.Campaigns, func(i, j int) bool {
		return rankPromo(out.Campaigns[i].Status) < rankPromo(out.Campaigns[j].Status)
	})
	return out, nil
}

// GetItemSalePrice calls GET /items/{item_id}/sale_price?context=channel_marketplace.
func (p *Provider) GetItemSalePrice(ctx context.Context, accountKey, itemID string) (*ItemSalePriceInfo, error) {
	path := fmt.Sprintf("/items/%s/sale_price?context=channel_marketplace", url.PathEscape(itemID))
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar preço de venda do anúncio '%s'.", itemID),
			res.JSON,
		)
	}
	var payload struct {
		Amount        float64  `json:"amount"`
		RegularAmount *float64 `json:"regular_amount"`
		CurrencyID    string   `json:"currency_id"`
		Metadata      *struct {
			PromotionID   string `json:"promotion_id"`
			PromotionType string `json:"promotion_type"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(res.RawBody, &payload); err != nil {
		return nil, fmt.Errorf("decode ML item sale_price: %w", err)
	}
	info := &ItemSalePriceInfo{
		Amount:     round2(payload.Amount),
		CurrencyID: payload.CurrencyID,
	}
	if payload.RegularAmount != nil {
		info.RegularAmount = round2(*payload.RegularAmount)
	}
	if payload.Metadata != nil {
		info.PromotionID = strings.TrimSpace(payload.Metadata.PromotionID)
		info.PromotionType = strings.TrimSpace(payload.Metadata.PromotionType)
	}
	return info, nil
}

// GetListingFeeEstimate calls GET /sites/{site_id}/listing_prices to compute the exact official ML unit sale fee.
func (p *Provider) GetListingFeeEstimate(ctx context.Context, accountKey, siteID, categoryID, listingTypeID, logisticType string, price float64) (*ListingFeeEstimate, error) {
	if price <= 0 || strings.TrimSpace(siteID) == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("price", strconv.FormatFloat(price, 'f', 2, 64))
	q.Set("currency_id", siteCurrency(siteID))
	if strings.TrimSpace(categoryID) != "" {
		q.Set("category_id", strings.TrimSpace(categoryID))
	}
	if strings.TrimSpace(listingTypeID) != "" {
		q.Set("listing_type_id", strings.TrimSpace(listingTypeID))
	}
	if strings.TrimSpace(logisticType) != "" {
		q.Set("logistic_type", strings.TrimSpace(logisticType))
		q.Set("shipping_mode", "me2")
	}

	path := fmt.Sprintf("/sites/%s/listing_prices?%s", url.PathEscape(strings.ToUpper(siteID)), q.Encode())
	res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusBadRequest {
		return nil, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar tabela de tarifas ML (%s).", formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}

	type feeEntry struct {
		ListingTypeID  string  `json:"listing_type_id"`
		SaleFeeAmount  float64 `json:"sale_fee_amount"`
		SaleFeeDetails struct {
			PercentageFee float64 `json:"percentage_fee"`
			FixedFee      float64 `json:"fixed_fee"`
			GrossAmount   float64 `json:"gross_amount"`
		} `json:"sale_fee_details"`
	}

	trimmed := strings.TrimSpace(string(res.RawBody))
	if strings.HasPrefix(trimmed, "[") {
		var list []feeEntry
		if err := json.Unmarshal(res.RawBody, &list); err != nil || len(list) == 0 {
			return nil, nil
		}
		chosen := list[0]
		for _, e := range list {
			if listingTypeID != "" && strings.EqualFold(e.ListingTypeID, listingTypeID) {
				chosen = e
				break
			}
		}
		return &ListingFeeEstimate{
			SaleFeeAmount: round2(chosen.SaleFeeAmount),
			PercentageFee: round2(chosen.SaleFeeDetails.PercentageFee),
			FixedFee:      round2(chosen.SaleFeeDetails.FixedFee),
		}, nil
	}

	var single feeEntry
	if err := json.Unmarshal(res.RawBody, &single); err != nil {
		return nil, fmt.Errorf("decode ML listing_prices: %w", err)
	}
	return &ListingFeeEstimate{
		SaleFeeAmount: round2(single.SaleFeeAmount),
		PercentageFee: round2(single.SaleFeeDetails.PercentageFee),
		FixedFee:      round2(single.SaleFeeDetails.FixedFee),
	}, nil
}

// GetItemReviewsSummary calls GET /reviews/item/{item_id}?limit=10 to read buyer ratings & latest comments.
func (p *Provider) GetItemReviewsSummary(ctx context.Context, accountKey, itemID, itemTitle string) (*ItemReviewsSummary, error) {
	return p.GetItemReviewsSummaryWithCatalog(ctx, accountKey, itemID, itemTitle, "")
}

// GetItemReviewsSummaryWithCatalog calls GET /reviews/item/{item_id} (plus optional catalog_product_id)
// to read buyer ratings, full text comments, purchased variation, and review media.
// Includes defensive fallbacks when catalog_product_id or limit=10 is rejected or on transient 429.
func (p *Provider) GetItemReviewsSummaryWithCatalog(ctx context.Context, accountKey, itemID, itemTitle, catalogProductID string) (*ItemReviewsSummary, error) {
	catID := strings.TrimSpace(catalogProductID)

	fetchOnce := func(path string) (*APIResponse, error) {
		res, err := p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusTooManyRequests {
			delay := 500 * time.Millisecond
			if isLocalTestBaseURL(p.cfg.APIBaseURL) {
				delay = 10 * time.Millisecond
			}
			if sleepErr := sleepWithContext(ctx, delay); sleepErr != nil {
				return nil, sleepErr
			}
			return p.doJSON(ctx, accountKey, http.MethodGet, path, nil)
		}
		return res, nil
	}

	buildPath := func(withLimit, withCatalog bool) string {
		base := fmt.Sprintf("/reviews/item/%s", url.PathEscape(itemID))
		q := url.Values{}
		if withLimit {
			q.Set("limit", "10")
		}
		if withCatalog && catID != "" {
			q.Set("catalog_product_id", catID)
		}
		if enc := q.Encode(); enc != "" {
			return base + "?" + enc
		}
		return base
	}

	parseReviews := func(raw []byte) (*ItemReviewsSummary, error) {
		var payload struct {
			Paging struct {
				Total int `json:"total"`
			} `json:"paging"`
			RatingAverage float64 `json:"rating_average"`
			Stars         float64 `json:"stars"`
			RatingLevels  struct {
				OneStar   int `json:"one_star"`
				TwoStar   int `json:"two_star"`
				ThreeStar int `json:"three_star"`
				FourStar  int `json:"four_star"`
				FiveStar  int `json:"five_star"`
			} `json:"rating_levels"`
			Reviews []struct {
				Rate                int    `json:"rate"`
				Title               string `json:"title"`
				Content             string `json:"content"`
				Comment             string `json:"comment"`
				DateCreated         string `json:"date_created"`
				AttributesVariation []struct {
					AttributeName string `json:"attribute_name"`
					ValueName     string `json:"value_name"`
				} `json:"attributes_variation"`
				Media []struct {
					Type       string `json:"type"`
					URL        string `json:"url"`
					Thumbnail  string `json:"thumbnail"`
					Variations []struct {
						Size string `json:"size"`
						URL  string `json:"url"`
					} `json:"variations"`
				} `json:"media"`
			} `json:"reviews"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("decode ML item reviews: %w", err)
		}
		avg := payload.RatingAverage
		if avg == 0 && payload.Stars > 0 {
			avg = payload.Stars
		}
		levelSum := payload.RatingLevels.OneStar + payload.RatingLevels.TwoStar +
			payload.RatingLevels.ThreeStar + payload.RatingLevels.FourStar + payload.RatingLevels.FiveStar
		total := payload.Paging.Total
		if total == 0 && levelSum > 0 {
			total = levelSum
		}
		if total == 0 && len(payload.Reviews) > 0 {
			total = len(payload.Reviews)
		}
		out := &ItemReviewsSummary{
			RatingAverage: round2(avg),
			TotalReviews:  total,
		}
		for _, r := range payload.Reviews {
			text := strings.TrimSpace(firstNonEmpty(r.Content, r.Comment))
			title := strings.TrimSpace(r.Title)
			if title == "" && text == "" && r.Rate <= 0 {
				continue
			}
			var varParts []string
			for _, av := range r.AttributesVariation {
				v := strings.TrimSpace(av.ValueName)
				if v == "" {
					continue
				}
				k := strings.TrimSpace(av.AttributeName)
				if k != "" {
					varParts = append(varParts, k+": "+v)
				} else {
					varParts = append(varParts, v)
				}
			}
			var mediaURLs []string
			for _, m := range r.Media {
				var u string
				if strings.EqualFold(m.Type, "photo") && len(m.Variations) > 0 {
					u = strings.TrimSpace(m.Variations[0].URL)
				}
				if u == "" {
					u = strings.TrimSpace(firstNonEmpty(m.Thumbnail, m.URL))
				}
				if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
					mediaURLs = append(mediaURLs, u)
					if len(mediaURLs) >= 4 {
						break
					}
				}
			}
			out.RecentReviews = append(out.RecentReviews, domain.ProductReviewHighlight{
				ItemID:      itemID,
				ItemTitle:   itemTitle,
				Channel:     domain.MarketplaceMercadoLivre,
				Rate:        r.Rate,
				Title:       title,
				Content:     text,
				Variation:   strings.Join(varParts, " · "),
				MediaURLs:   mediaURLs,
				DateCreated: r.DateCreated,
			})
		}
		return out, nil
	}

	res, err := fetchOnce(buildPath(true, catID != ""))
	if err != nil {
		return nil, err
	}
	// Fallback 1: if ML rejects limit=10 (400 Not valid limit), retry without limit param (uses ML default 5).
	if res.StatusCode == http.StatusBadRequest {
		if retryRes, retryErr := fetchOnce(buildPath(false, catID != "")); retryErr == nil && retryRes != nil {
			res = retryRes
		}
	}
	// Fallback 2: if catalog_product_id failed with 400/404, retry plain /reviews/item/{id}.
	if catID != "" && (res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusNotFound) {
		if retryRes, retryErr := fetchOnce(buildPath(false, false)); retryErr == nil && retryRes != nil {
			res = retryRes
		}
	}

	if res.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, domain.NewUpstreamError(
			domain.MarketplaceMercadoLivre,
			res.StatusCode,
			fmt.Sprintf("Falha ao consultar avaliações do anúncio '%s' (%s).", itemID, formatUpstreamDetail(res.StatusCode, res.RawBody, res.JSON)),
			res.JSON,
		)
	}

	out, err := parseReviews(res.RawBody)
	if err != nil {
		return nil, err
	}
	// Fallback 3: if querying with catalog_product_id returned 200 with 0 reviews, try item-level reviews.
	if catID != "" && out.TotalReviews == 0 && len(out.RecentReviews) == 0 {
		if retryRes, retryErr := fetchOnce(buildPath(false, false)); retryErr == nil && retryRes != nil && retryRes.StatusCode >= 200 && retryRes.StatusCode < 300 {
			if fallbackOut, parseErr := parseReviews(retryRes.RawBody); parseErr == nil && (fallbackOut.TotalReviews > 0 || len(fallbackOut.RecentReviews) > 0) {
				return fallbackOut, nil
			}
		}
	}
	return out, nil
}

// GetPostSaleSummary gathers open/recent claims (/post-purchase/v1/claims/search with required filters)
// + reason details (/post-purchase/v1/claims/reasons/{id}) + unread buyer post-sale messages (/messages/unread?role=seller&tag=post_sale).
func (p *Provider) GetPostSaleSummary(ctx context.Context, accountKey, userID string) (*domain.PostSaleMetrics, []string) {
	return p.getPostSaleSummaryInWindow(ctx, accountKey, userID, time.Time{}, time.Time{})
}

func (p *Provider) getPostSaleSummaryInWindow(ctx context.Context, accountKey, userID string, from, to time.Time) (*domain.PostSaleMetrics, []string) {
	out := &domain.PostSaleMetrics{}
	var warns []string

	// 1. Claims search — ML requires at least one concrete filter (e.g. date range or status)
	// in addition to players.user_id + players.role=respondent; try progressively narrower filters on HTTP 400.
	const claimsDateLayout = "2006-01-02T15:04:05.000+00:00"
	var claimQueries []url.Values
	if !from.IsZero() && !to.IsZero() {
		qRange := url.Values{}
		qRange.Set("players.user_id", userID)
		qRange.Set("players.role", "respondent")
		qRange.Set("range", fmt.Sprintf("date_created:after:%s,before:%s", from.UTC().Format(claimsDateLayout), to.UTC().Format(claimsDateLayout)))
		qRange.Set("sort", "date_created:desc")
		qRange.Set("limit", "30")
		qRange.Set("offset", "0")
		claimQueries = append(claimQueries, qRange)
	}
	qOpened := url.Values{}
	qOpened.Set("players.user_id", userID)
	qOpened.Set("players.role", "respondent")
	qOpened.Set("status", "opened")
	qOpened.Set("sort", "date_created:desc")
	qOpened.Set("limit", "30")
	qOpened.Set("offset", "0")
	claimQueries = append(claimQueries, qOpened)

	qPlayerID := url.Values{}
	qPlayerID.Set("player_id", userID)
	qPlayerID.Set("status", "opened")
	qPlayerID.Set("limit", "30")
	qPlayerID.Set("offset", "0")
	claimQueries = append(claimQueries, qPlayerID)

	var claimsRes *APIResponse
	var claimsErr error
	for _, q := range claimQueries {
		claimsRes, claimsErr = p.doJSON(ctx, accountKey, http.MethodGet, "/post-purchase/v1/claims/search?"+q.Encode(), nil)
		if claimsErr != nil {
			break
		}
		if claimsRes == nil || claimsRes.StatusCode != http.StatusBadRequest {
			break
		}
	}
	if claimsErr != nil {
		warns = append(warns, "Falha ao consultar reclamações pós-venda (/post-purchase/v1/claims/search): "+claimsErr.Error())
	} else if claimsRes != nil && claimsRes.StatusCode >= 200 && claimsRes.StatusCode < 300 {
		var payload struct {
			Paging struct {
				Total int `json:"total"`
			} `json:"paging"`
			Data []struct {
				ID          int64  `json:"id"`
				ResourceID  any    `json:"resource_id"`
				Status      string `json:"status"`
				Stage       string `json:"stage"`
				Type        string `json:"type"`
				ReasonID    string `json:"reason_id"`
				DateCreated string `json:"date_created"`
				LastUpdated string `json:"last_updated"`
			} `json:"data"`
		}
		if json.Unmarshal(claimsRes.RawBody, &payload) == nil {
			out.RecentClaimsCount = max(payload.Paging.Total, len(payload.Data))
			reasonIDs := make(map[string]bool)
			for _, c := range payload.Data {
				if strings.EqualFold(strings.TrimSpace(c.Status), "opened") {
					out.OpenClaimsCount++
				}
				rid := strings.TrimSpace(c.ReasonID)
				if rid != "" {
					reasonIDs[rid] = true
				}
				out.Claims = append(out.Claims, domain.ClaimMetric{
					ID:          c.ID,
					Status:      strings.TrimSpace(c.Status),
					Stage:       strings.TrimSpace(c.Stage),
					Type:        strings.TrimSpace(c.Type),
					ReasonID:    rid,
					ResourceID:  idString(c.ResourceID),
					DateCreated: c.DateCreated,
					LastUpdated: c.LastUpdated,
				})
			}

			// Resolve up to 10 unique reason descriptions for easy reading.
			reasonDetailMap := make(map[string]string, len(reasonIDs))
			resolved := 0
			for rid := range reasonIDs {
				if resolved >= 10 {
					break
				}
				resolved++
				rPath := "/post-purchase/v1/claims/reasons/" + url.PathEscape(rid)
				if rRes, rErr := p.doJSON(ctx, accountKey, http.MethodGet, rPath, nil); rErr == nil && rRes != nil && rRes.StatusCode >= 200 && rRes.StatusCode < 300 {
					var rp struct {
						Detail string `json:"detail"`
						Name   string `json:"name"`
					}
					if json.Unmarshal(rRes.RawBody, &rp) == nil {
						reasonDetailMap[rid] = firstNonEmpty(strings.TrimSpace(rp.Detail), strings.TrimSpace(rp.Name))
					}
				}
			}
			for i := range out.Claims {
				if d := reasonDetailMap[out.Claims[i].ReasonID]; d != "" {
					out.Claims[i].ReasonDetail = d
				} else {
					out.Claims[i].ReasonDetail = fallbackClaimReasonLabel(out.Claims[i].ReasonID)
				}
			}
		}
	} else if claimsRes != nil && claimsRes.StatusCode != http.StatusNotFound {
		warns = append(warns, fmt.Sprintf("Reclamações pós-venda indisponíveis (/post-purchase/v1/claims/search — %s).", formatUpstreamDetail(claimsRes.StatusCode, claimsRes.RawBody, claimsRes.JSON)))
	}

	// 2. Unread post-sale buyer messages (/messages/unread?role=seller&tag=post_sale).
	msgRes, msgErr := p.doJSON(ctx, accountKey, http.MethodGet, "/messages/unread?role=seller&tag=post_sale", nil)
	if msgErr != nil {
		warns = append(warns, "Falha ao consultar mensagens pós-venda não lidas (/messages/unread): "+msgErr.Error())
	} else if msgRes != nil && msgRes.StatusCode >= 200 && msgRes.StatusCode < 300 {
		var payload struct {
			Results []struct {
				Resource string `json:"resource"`
				Count    int    `json:"count"`
			} `json:"results"`
		}
		if json.Unmarshal(msgRes.RawBody, &payload) == nil {
			out.UnreadConversationsCount = len(payload.Results)
			for _, r := range payload.Results {
				out.UnreadMessagesCount += r.Count
				out.UnreadPacks = append(out.UnreadPacks, domain.UnreadMessagePack{
					Resource: r.Resource,
					PackID:   extractPackIDFromResource(r.Resource),
					Count:    r.Count,
				})
			}
			sort.Slice(out.UnreadPacks, func(i, j int) bool { return out.UnreadPacks[i].Count > out.UnreadPacks[j].Count })
		}
	} else if msgRes != nil && msgRes.StatusCode != http.StatusNotFound {
		warns = append(warns, fmt.Sprintf("Mensagens pós-venda indisponíveis (/messages/unread — %s).", formatUpstreamDetail(msgRes.StatusCode, msgRes.RawBody, msgRes.JSON)))
	}

	return out, warns
}

// GetCategoryMarketIntel fetches search trends (/trends/{site}/{category}) and top 20 best sellers
// (/highlights/{site}/category/{category}) for the seller's dominant active category, resolving titles and prices.
func (p *Provider) GetCategoryMarketIntel(ctx context.Context, accountKey, siteID, categoryID string, categoryShare int) (*domain.MarketIntelligenceMetrics, error) {
	site := strings.ToUpper(strings.TrimSpace(siteID))
	if site == "" {
		site = "MLB"
	}
	catID := strings.TrimSpace(categoryID)
	out := &domain.MarketIntelligenceMetrics{
		SiteID:            site,
		PrimaryCategoryID: catID,
		CategoryItemShare: categoryShare,
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	// 1. Category Name
	if catID != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := p.doJSON(ctx, accountKey, http.MethodGet, "/categories/"+url.PathEscape(catID), nil); err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
				var cat struct {
					Name string `json:"name"`
				}
				if json.Unmarshal(res.RawBody, &cat) == nil && strings.TrimSpace(cat.Name) != "" {
					mu.Lock()
					out.PrimaryCategoryName = strings.TrimSpace(cat.Name)
					mu.Unlock()
				}
			}
		}()
	}

	// 2. Search Trends (category first, fallback to site-level trends if category returns 404/empty)
	wg.Add(1)
	go func() {
		defer wg.Done()
		var rawTrends []struct {
			Keyword string `json:"keyword"`
			URL     string `json:"url"`
		}
		if catID != "" {
			tPath := fmt.Sprintf("/trends/%s/%s", url.PathEscape(site), url.PathEscape(catID))
			if res, err := p.doJSON(ctx, accountKey, http.MethodGet, tPath, nil); err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
				_ = json.Unmarshal(res.RawBody, &rawTrends)
			}
		}
		if len(rawTrends) == 0 {
			tPath := fmt.Sprintf("/trends/%s", url.PathEscape(site))
			if res, err := p.doJSON(ctx, accountKey, http.MethodGet, tPath, nil); err == nil && res != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
				_ = json.Unmarshal(res.RawBody, &rawTrends)
			}
		}
		if len(rawTrends) > 0 {
			trends := make([]domain.TrendKeywordMetric, 0, len(rawTrends))
			for idx, tr := range rawTrends {
				kw := strings.TrimSpace(tr.Keyword)
				if kw == "" {
					continue
				}
				grp := "populares"
				if idx < 10 {
					grp = "em_alta"
				} else if idx < 30 {
					grp = "mais_desejados"
				}
				trends = append(trends, domain.TrendKeywordMetric{
					Keyword: kw,
					URL:     strings.TrimSpace(tr.URL),
					Group:   grp,
				})
			}
			mu.Lock()
			out.Trends = trends
			mu.Unlock()
		}
	}()

	// 3. Top 20 Best Sellers (Highlights) in primary category
	if catID != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hPath := fmt.Sprintf("/highlights/%s/category/%s", url.PathEscape(site), url.PathEscape(catID))
			res, err := p.doJSON(ctx, accountKey, http.MethodGet, hPath, nil)
			if err != nil || res == nil || res.StatusCode < 200 || res.StatusCode >= 300 {
				return
			}
			var payload struct {
				Content []struct {
					ID       string `json:"id"`
					Position int    `json:"position"`
					Type     string `json:"type"`
				} `json:"content"`
			}
			if json.Unmarshal(res.RawBody, &payload) != nil || len(payload.Content) == 0 {
				return
			}

			highlights := make([]domain.CategoryHighlightMetric, 0, len(payload.Content))
			var itemIDs []string
			var productIDs []string
			for _, c := range payload.Content {
				if strings.TrimSpace(c.ID) == "" {
					continue
				}
				t := strings.ToUpper(strings.TrimSpace(c.Type))
				highlights = append(highlights, domain.CategoryHighlightMetric{
					Position: c.Position,
					ID:       strings.TrimSpace(c.ID),
					Type:     t,
				})
				if t == "ITEM" && len(itemIDs) < 20 {
					itemIDs = append(itemIDs, strings.TrimSpace(c.ID))
				} else if t == "PRODUCT" && len(productIDs) < 10 {
					productIDs = append(productIDs, strings.TrimSpace(c.ID))
				}
			}
			sort.Slice(highlights, func(i, j int) bool { return highlights[i].Position < highlights[j].Position })

			// Enrich ITEM highlights in one single /items/bulk call.
			titleMap := make(map[string]string)
			priceMap := make(map[string]float64)
			linkMap := make(map[string]string)

			if len(itemIDs) > 0 {
				if bulkItems, bErr := p.GetItemsBulk(ctx, accountKey, itemIDs); bErr == nil {
					for _, raw := range bulkItems {
						id := asString(raw["id"])
						if id == "" {
							continue
						}
						titleMap[id] = firstNonEmpty(asString(raw["title"]), asString(raw["family_name"]))
						priceMap[id] = floatVal(raw["price"])
						linkMap[id] = asString(raw["permalink"])
					}
				}
			}

			// Enrich up to 10 PRODUCT catalog highlights (bounded concurrency = 4).
			if len(productIDs) > 0 {
				var pwg sync.WaitGroup
				var pmu sync.Mutex
				sem := make(chan struct{}, 4)
				for _, pid := range productIDs {
					productID := pid
					pwg.Add(1)
					sem <- struct{}{}
					go func() {
						defer pwg.Done()
						defer func() { <-sem }()
						pRes, pErr := p.doJSON(ctx, accountKey, http.MethodGet, "/products/"+url.PathEscape(productID), nil)
						if pErr != nil || pRes == nil || pRes.StatusCode < 200 || pRes.StatusCode >= 300 {
							return
						}
						var prod struct {
							Name         string `json:"name"`
							Permalink    string `json:"permalink"`
							BuyBoxWinner *struct {
								Price float64 `json:"price"`
							} `json:"buy_box_winner"`
						}
						if json.Unmarshal(pRes.RawBody, &prod) == nil {
							pmu.Lock()
							if strings.TrimSpace(prod.Name) != "" {
								titleMap[productID] = strings.TrimSpace(prod.Name)
							}
							if prod.BuyBoxWinner != nil && prod.BuyBoxWinner.Price > 0 {
								priceMap[productID] = round2(prod.BuyBoxWinner.Price)
							}
							if strings.TrimSpace(prod.Permalink) != "" {
								linkMap[productID] = strings.TrimSpace(prod.Permalink)
							}
							pmu.Unlock()
						}
					}()
				}
				pwg.Wait()
			}

			for i := range highlights {
				id := highlights[i].ID
				if t := titleMap[id]; t != "" {
					highlights[i].Title = t
				}
				if pr := priceMap[id]; pr > 0 {
					highlights[i].Price = round2(pr)
				}
				if lnk := linkMap[id]; lnk != "" {
					highlights[i].Permalink = lnk
				} else if highlights[i].Type == "PRODUCT" && site == "MLB" {
					highlights[i].Permalink = "https://www.mercadolivre.com.br/p/" + id
				}
			}

			mu.Lock()
			out.BestSellers = highlights
			mu.Unlock()
		}()
	}

	wg.Wait()
	if len(out.Trends) == 0 && len(out.BestSellers) == 0 {
		return nil, nil
	}
	return out, nil
}

func siteCurrency(siteID string) string {
	switch strings.ToUpper(strings.TrimSpace(siteID)) {
	case "MLB", "":
		return "BRL"
	case "MLA":
		return "ARS"
	case "MLM":
		return "MXN"
	case "MLC":
		return "CLP"
	case "MCO":
		return "COP"
	default:
		return "BRL"
	}
}

func formatPromotionTypeLabel(t string) string {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "DEAL":
		return "Campanha Tradicional"
	case "MARKETPLACE_CAMPAIGN":
		return "Campanha Cofinanciada ML"
	case "PRICE_DISCOUNT", "CUSTOM":
		return "Desconto Individual"
	case "LIGHTNING":
		return "Oferta Relâmpago"
	case "DOD":
		return "Oferta do Dia"
	case "VOLUME":
		return "Desconto por Quantidade"
	case "SELLER_CAMPAIGN":
		return "Campanha do Vendedor"
	case "SELLER_COUPON_CAMPAIGN":
		return "Cupom do Vendedor"
	case "SMART":
		return "Campanha Smart Cofinanciada"
	case "PRICE_MATCHING":
		return "Preço Competitivo"
	case "PRE_NEGOTIATED":
		return "Desconto Pré-Acordado"
	default:
		return firstNonEmpty(strings.TrimSpace(t), "Promoção")
	}
}

func fallbackClaimReasonLabel(reasonID string) string {
	r := strings.ToUpper(strings.TrimSpace(reasonID))
	switch {
	case strings.HasPrefix(r, "PDD"):
		return "Produto diferente ou com defeito (" + r + ")"
	case strings.HasPrefix(r, "PNR"):
		return "Produto não recebido (" + r + ")"
	case strings.HasPrefix(r, "CS"):
		return "Compra cancelada (" + r + ")"
	default:
		return r
	}
}

func extractPackIDFromResource(resource string) string {
	// Typical ML resource: "/packs/2000001234567890/sellers/3624201494"
	parts := strings.Split(strings.TrimSpace(resource), "/")
	for i := 0; i < len(parts)-1; i++ {
		if strings.EqualFold(parts[i], "packs") && strings.TrimSpace(parts[i+1]) != "" {
			return strings.TrimSpace(parts[i+1])
		}
	}
	return ""
}
