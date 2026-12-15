import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  ArrowUpDown,
  Award,
  BarChart3,
  Calendar,
  ChevronLeft,
  ChevronRight,
  Coins,
  Download,
  ExternalLink,
  Eye,
  FileText,
  FileUp,
  History,
  Layers,
  Megaphone,
  MessageCircleQuestion,
  Package,
  Percent,
  Receipt,
  RefreshCw,
  Search,
  ShieldAlert,
  ShoppingBag,
  Sparkles,
  Star,
  TrendingUp,
  Wallet,
} from 'lucide-react';
import {
  HubImprovementRecommendation,
  HubListingMetric,
  HubReportChannelID,
  HubStoreMetricsReport,
} from '../../../../types';
import { api } from '../../../../services/api';
import { DailyVisitsChartCard } from './marketplace-reports/DailyVisitsChartCard';
import { BillingSummarySection } from './marketplace-reports/BillingSummarySection';
import { AdsAndPromotionsSection } from './marketplace-reports/AdsAndPromotionsSection';
import { PostSaleAndReviewsSection } from './marketplace-reports/PostSaleAndReviewsSection';
import {
  ChannelBreakdownRow,
  applyListingUnitCostToReport,
  channelLabel,
  channelShortLabel,
  consolidateStoreReports,
  formatReputationSalesPeriod,
} from './marketplace-reports/consolidateReports';
import { ListingCostModal } from './marketplace-reports/ListingCostModal';
import { FixedCostsModal } from './marketplace-reports/FixedCostsModal';

interface MarketplaceReportsPanelProps {
  tenantId?: number;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

const currencyBRL = (val: number, currency = 'BRL') =>
  new Intl.NumberFormat('pt-BR', { style: 'currency', currency: currency || 'BRL' }).format(val || 0);

const numberBR = (val: number) => new Intl.NumberFormat('pt-BR').format(val || 0);

const MAX_CUSTOM_RANGE_DAYS = 150;

type PeriodPresetValue = '7' | '15' | '30' | '60' | '90' | '120' | '150' | 'this_month' | 'last_month' | 'custom';

interface TemporalPlainDateLike {
  year: number;
  month: number;
  day: number;
  add(duration: { days?: number; months?: number }): TemporalPlainDateLike;
  until(other: TemporalPlainDateLike, options?: { largestUnit?: string }): { days: number };
  toString(): string;
}

const getTemporalPlainDate = (): {
  Now?: { plainDateISO: () => TemporalPlainDateLike };
  PlainDate?: { from: (val: string | { year: number; month: number; day: number }) => TemporalPlainDateLike };
} | null => {
  const t = (globalThis as { Temporal?: any }).Temporal;
  return t && typeof t.PlainDate?.from === 'function' ? t : null;
};

const pad2 = (n: number) => String(n).padStart(2, '0');

const parseISODateParts = (iso: string): [number, number, number] | null => {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso.trim());
  if (!m) return null;
  const y = Number(m[1]);
  const mo = Number(m[2]);
  const d = Number(m[3]);
  if (mo < 1 || mo > 12 || d < 1 || d > 31) return null;
  return [y, mo, d];
};

const todayLocalISODate = (): string => {
  const t = getTemporalPlainDate();
  if (t?.Now?.plainDateISO) {
    return t.Now.plainDateISO().toString();
  }
  const now = new Date();
  return `${now.getFullYear()}-${pad2(now.getMonth() + 1)}-${pad2(now.getDate())}`;
};

const shiftISODate = (iso: string, deltaDays: number): string => {
  const t = getTemporalPlainDate();
  if (t?.PlainDate) {
    try {
      return t.PlainDate.from(iso).add({ days: deltaDays }).toString();
    } catch {
      // fall through to integer UTC calendar math
    }
  }
  const parts = parseISODateParts(iso);
  if (!parts) return iso;
  const dt = new Date(Date.UTC(parts[0], parts[1] - 1, parts[2] + deltaDays));
  return `${dt.getUTCFullYear()}-${pad2(dt.getUTCMonth() + 1)}-${pad2(dt.getUTCDate())}`;
};

const diffISODaysInclusive = (fromISO: string, toISO: string): number => {
  const t = getTemporalPlainDate();
  if (t?.PlainDate) {
    try {
      const a = t.PlainDate.from(fromISO);
      const b = t.PlainDate.from(toISO);
      return a.until(b, { largestUnit: 'day' }).days + 1;
    } catch {
      // fall through
    }
  }
  const a = parseISODateParts(fromISO);
  const b = parseISODateParts(toISO);
  if (!a || !b) return 0;
  const msA = Date.UTC(a[0], a[1] - 1, a[2]);
  const msB = Date.UTC(b[0], b[1] - 1, b[2]);
  return Math.round((msB - msA) / 86_400_000) + 1;
};

const monthRangeISO = (offsetMonths: 0 | -1): { dateFrom: string; dateTo: string } => {
  const today = todayLocalISODate();
  const parts = parseISODateParts(today) || [2026, 1, 1];
  const [y, mo] = parts;
  if (offsetMonths === 0) {
    return { dateFrom: `${y}-${pad2(mo)}-01`, dateTo: today };
  }
  const prevFirst = new Date(Date.UTC(y, mo - 2, 1));
  const prevLast = new Date(Date.UTC(y, mo - 1, 0));
  return {
    dateFrom: `${prevFirst.getUTCFullYear()}-${pad2(prevFirst.getUTCMonth() + 1)}-01`,
    dateTo: `${prevLast.getUTCFullYear()}-${pad2(prevLast.getUTCMonth() + 1)}-${pad2(prevLast.getUTCDate())}`,
  };
};

const formatISODateBR = (iso?: string): string => {
  if (!iso) return '';
  const parts = parseISODateParts(iso);
  if (!parts) return iso;
  return `${pad2(parts[2])}/${pad2(parts[1])}/${parts[0]}`;
};

const formatISODateShortBR = (iso?: string): string => {
  if (!iso) return '';
  const parts = parseISODateParts(iso);
  if (!parts) return iso;
  return `${pad2(parts[2])}/${pad2(parts[1])}`;
};

const formatReportPeriodLabel = (report: HubStoreMetricsReport): string => {
  if (report.date_from && report.date_to) {
    return `${formatISODateBR(report.date_from)} a ${formatISODateBR(report.date_to)} · ${report.period_days}d`;
  }
  return `${report.period_days} dias`;
};

const formatReportShortBadge = (report: HubStoreMetricsReport): string => {
  if (report.date_from && report.date_to) {
    return `${formatISODateShortBR(report.date_from)}–${formatISODateShortBR(report.date_to)}`;
  }
  return `${report.period_days}d`;
};

const PRIORITY_STYLES: Record<string, { label: string; cls: string }> = {
  critica: {
    label: 'CRÍTICA',
    cls: 'border-rose-300 bg-rose-50 text-rose-900 dark:border-rose-500/40 dark:bg-rose-500/10 dark:text-rose-200',
  },
  alta: {
    label: 'ALTA',
    cls: 'border-amber-300 bg-amber-50 text-amber-900 dark:border-amber-500/40 dark:bg-amber-500/10 dark:text-amber-200',
  },
  media: {
    label: 'MÉDIA',
    cls: 'border-cyan-300 bg-cyan-50 text-cyan-900 dark:border-cyan-500/40 dark:bg-cyan-500/10 dark:text-cyan-200',
  },
  oportunidade: {
    label: 'OPORTUNIDADE',
    cls: 'border-emerald-300 bg-emerald-50 text-emerald-900 dark:border-emerald-500/40 dark:bg-emerald-500/10 dark:text-emerald-200',
  },
};

const PAGE_SIZE_OPTIONS = [10, 20, 50] as const;

type AttentionFilter = 'all' | 'stock' | 'photos' | 'gtin' | 'exposure';
type PerformanceSort = 'revenue' | 'profit' | 'units' | 'visits' | 'conversion' | 'historic' | 'rating';
type ReportTabId = 'overview' | 'listings' | 'ads_promos' | 'post_sale' | 'action_plan';

const itemMarketplaceCosts = (item: HubListingMetric) =>
  item.period_marketplace_costs ??
  (item.period_sale_fees || 0) + (item.period_shipping_cost || 0) + (item.period_discounts || 0);

const itemNetRevenue = (item: HubListingMetric) =>
  item.period_net_revenue ?? Math.max(0, (item.period_revenue || 0) - itemMarketplaceCosts(item));

const itemNetProfit = (item: HubListingMetric) =>
  item.period_net_profit ?? itemNetRevenue(item) - (item.period_product_cost || 0);

interface TablePaginationProps {
  label: string;
  currentPage: number;
  pageSize: number;
  totalItems: number;
  onPageChange: (page: number) => void;
  onPageSizeChange: (size: number) => void;
}

const buildPageRange = (current: number, totalPages: number): Array<number | 'ellipsis'> => {
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, i) => i + 1);
  }
  const pages: Array<number | 'ellipsis'> = [1];
  const start = Math.max(2, current - 1);
  const end = Math.min(totalPages - 1, current + 1);
  if (start > 2) pages.push('ellipsis');
  for (let p = start; p <= end; p++) pages.push(p);
  if (end < totalPages - 1) pages.push('ellipsis');
  pages.push(totalPages);
  return pages;
};

const TablePagination: React.FC<TablePaginationProps> = ({
  label,
  currentPage,
  pageSize,
  totalItems,
  onPageChange,
  onPageSizeChange,
}) => {
  const selectId = useId();
  const totalPages = Math.max(1, Math.ceil(totalItems / pageSize));
  const safePage = Math.min(Math.max(1, currentPage), totalPages);
  const startIdx = totalItems === 0 ? 0 : (safePage - 1) * pageSize + 1;
  const endIdx = Math.min(totalItems, safePage * pageSize);
  const pages = buildPageRange(safePage, totalPages);

  return (
    <div className="mt-3 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between text-xs">
      <div className="flex flex-wrap items-center gap-3 text-slate-600 dark:text-slate-400">
        <span>
          Mostrando <strong className="text-slate-900 dark:text-white">{startIdx}–{endIdx}</strong> de{' '}
          <strong className="text-slate-900 dark:text-white">{totalItems}</strong> anúncio(s)
        </span>
        <div className="flex items-center gap-1.5">
          <label htmlFor={selectId} className="text-[11px] font-semibold">
            Por página:
          </label>
          <select
            id={selectId}
            value={pageSize}
            onChange={(e) => onPageSizeChange(Number(e.target.value))}
            className="rounded-lg border border-slate-300 bg-white px-2 py-1 text-xs font-semibold text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
          >
            {PAGE_SIZE_OPTIONS.map((size) => (
              <option key={size} value={size}>
                {size}
              </option>
            ))}
          </select>
        </div>
      </div>

      {totalPages > 1 && (
        <nav aria-label={label} className="flex flex-wrap items-center gap-1">
          <button
            type="button"
            onClick={() => onPageChange(safePage - 1)}
            disabled={safePage <= 1}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-semibold text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200 dark:hover:bg-chumbo-800"
          >
            <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
            <span>Anterior</span>
          </button>

          {pages.map((entry, idx) =>
            entry === 'ellipsis' ? (
              <span
                key={`ellipsis-${idx}`}
                aria-hidden="true"
                className="px-1.5 text-slate-400 dark:text-slate-500"
              >
                …
              </span>
            ) : (
              <button
                key={entry}
                type="button"
                onClick={() => onPageChange(entry)}
                aria-current={entry === safePage ? 'page' : undefined}
                className={`min-w-[30px] rounded-lg border px-2 py-1.5 text-xs font-bold transition ${
                  entry === safePage
                    ? 'border-cyan-600 bg-cyan-600 text-white shadow-sm dark:border-laser-400 dark:bg-laser-400 dark:text-chumbo-950'
                    : 'border-slate-200 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200 dark:hover:bg-chumbo-800'
                }`}
              >
                {entry}
              </button>
            )
          )}

          <button
            type="button"
            onClick={() => onPageChange(safePage + 1)}
            disabled={safePage >= totalPages}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-semibold text-slate-700 transition hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200 dark:hover:bg-chumbo-800"
          >
            <span>Próxima</span>
            <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </nav>
      )}
    </div>
  );
};

export const MarketplaceReportsPanel: React.FC<MarketplaceReportsPanelProps> = ({
  tenantId,
  onMessage,
}) => {
  const uid = useId();
  const todayISO = todayLocalISODate();
  const [marketplace, setMarketplace] = useState<HubReportChannelID>('mercadolivre');
  const [periodPreset, setPeriodPreset] = useState<PeriodPresetValue>('30');
  const [customDateFrom, setCustomDateFrom] = useState<string>(() => shiftISODate(todayLocalISODate(), -29));
  const [customDateTo, setCustomDateTo] = useState<string>(() => todayLocalISODate());
  const [dateRangeTouched, setDateRangeTouched] = useState(false);
  const [maxItems, setMaxItems] = useState(50);
  const dateFromInputRef = useRef<HTMLInputElement | null>(null);
  const dateToInputRef = useRef<HTMLInputElement | null>(null);

  const isDateRangeMode = periodPreset === 'custom' || periodPreset === 'this_month' || periodPreset === 'last_month';
  const customSpanDays = useMemo(
    () => (isDateRangeMode ? diffISODaysInclusive(customDateFrom, customDateTo) : 0),
    [isDateRangeMode, customDateFrom, customDateTo],
  );

  const dateRangeValidationError = useMemo<string | null>(() => {
    if (!isDateRangeMode) return null;
    if (!customDateFrom || !customDateTo) {
      return 'Informe a data inicial e a data final.';
    }
    if (!parseISODateParts(customDateFrom) || !parseISODateParts(customDateTo)) {
      return 'Formato de data inválido.';
    }
    if (customDateFrom > customDateTo) {
      return 'A data inicial deve ser anterior ou igual à data final.';
    }
    if (customDateFrom > todayISO) {
      return 'A data inicial não pode estar no futuro.';
    }
    if (customSpanDays > MAX_CUSTOM_RANGE_DAYS) {
      return `O período personalizado permite até ${MAX_CUSTOM_RANGE_DAYS} dias (selecionado: ${customSpanDays} dias).`;
    }
    return null;
  }, [isDateRangeMode, customDateFrom, customDateTo, todayISO, customSpanDays]);

  const days = useMemo(() => {
    if (isDateRangeMode) {
      return Math.min(Math.max(customSpanDays || 30, 1), MAX_CUSTOM_RANGE_DAYS);
    }
    return Number(periodPreset) || 30;
  }, [isDateRangeMode, customSpanDays, periodPreset]);

  const activeDateRange = useMemo(
    () =>
      isDateRangeMode && customDateFrom && customDateTo
        ? { dateFrom: customDateFrom, dateTo: customDateTo > todayISO ? todayISO : customDateTo }
        : undefined,
    [isDateRangeMode, customDateFrom, customDateTo, todayISO],
  );

  const [report, setReport] = useState<HubStoreMetricsReport | null>(null);
  const [channelBreakdown, setChannelBreakdown] = useState<ChannelBreakdownRow[]>([]);
  const [channelSnapshots, setChannelSnapshots] = useState<
    Record<
      string,
      {
        mercadolivre?: HubStoreMetricsReport;
        shopee?: HubStoreMetricsReport;
        amazon?: HubStoreMetricsReport;
      }
    >
  >({});
  const [busy, setBusy] = useState<'overview' | 'download_pdf' | 'preview_pdf' | null>(null);
  const [activeTab, setActiveTab] = useState<ReportTabId>('overview');
  const tabRefs = useRef<Partial<Record<ReportTabId, HTMLButtonElement | null>>>({});
  const [costModalTarget, setCostModalTarget] = useState<{
    item: HubListingMetric;
    marketplace: 'mercadolivre' | 'shopee' | 'amazon';
  } | null>(null);
  const [fixedCostsOpen, setFixedCostsOpen] = useState(false);

  // Pagination & filtering state for both listing tables
  const [perfSearch, setPerfSearch] = useState('');
  const [perfSort, setPerfSort] = useState<PerformanceSort>('revenue');
  const [perfPage, setPerfPage] = useState(1);
  const [perfPageSize, setPerfPageSize] = useState<number>(10);

  const [attnSearch, setAttnSearch] = useState('');
  const [attnFilter, setAttnFilter] = useState<AttentionFilter>('all');
  const [attnPage, setAttnPage] = useState(1);
  const [attnPageSize, setAttnPageSize] = useState<number>(10);

  const filterKey = isDateRangeMode
    ? `range:${activeDateRange?.dateFrom || ''}:${activeDateRange?.dateTo || ''}:${maxItems}`
    : `${days}d:${maxItems}`;

  const handlePeriodPresetChange = (next: PeriodPresetValue) => {
    setPeriodPreset(next);
    setDateRangeTouched(false);
    if (next === 'this_month') {
      const r = monthRangeISO(0);
      setCustomDateFrom(r.dateFrom);
      setCustomDateTo(r.dateTo);
    } else if (next === 'last_month') {
      const r = monthRangeISO(-1);
      setCustomDateFrom(r.dateFrom);
      setCustomDateTo(r.dateTo);
    } else if (next === 'custom' && (!customDateFrom || !customDateTo)) {
      setCustomDateFrom(shiftISODate(todayISO, -29));
      setCustomDateTo(todayISO);
    }
  };

  const validateBeforeSubmit = (): boolean => {
    if (!dateRangeValidationError) return true;
    setDateRangeTouched(true);
    if (!customDateFrom || customDateFrom > customDateTo || customDateFrom > todayISO) {
      dateFromInputRef.current?.focus();
    } else {
      dateToInputRef.current?.focus();
    }
    onMessage({ type: 'error', text: dateRangeValidationError });
    return false;
  };

  useEffect(() => {
    setPerfPage(1);
    setAttnPage(1);
    setActiveTab('overview');
  }, [report?.marketplace, report?.period_days, report?.generated_at]);

  const handleListingCostSaved = (saved: {
    itemId: string;
    marketplace: 'mercadolivre' | 'shopee' | 'amazon';
    unitCost: number;
  }) => {
    const bucket = channelSnapshots[filterKey] || {};
    const targetReport = bucket[saved.marketplace];
    const nextBucket = { ...bucket };
    if (targetReport) {
      nextBucket[saved.marketplace] = applyListingUnitCostToReport(
        targetReport,
        saved.itemId,
        saved.unitCost,
      );
    }

    setChannelSnapshots((prev) => ({
      ...prev,
      [filterKey]: nextBucket,
    }));

    if (marketplace === 'all') {
      const list = [nextBucket.mercadolivre, nextBucket.shopee, nextBucket.amazon].filter(
        (r): r is HubStoreMetricsReport => Boolean(r),
      );
      if (list.length > 0) {
        const merged = consolidateStoreReports(list, days, [], activeDateRange);
        setReport((curr) => ({
          ...merged.report,
          generated_at: curr?.generated_at || merged.report.generated_at,
        }));
        setChannelBreakdown(merged.channels);
      }
    } else if (nextBucket[saved.marketplace]) {
      setReport(nextBucket[saved.marketplace]!);
    } else {
      setReport((curr) => (curr ? applyListingUnitCostToReport(curr, saved.itemId, saved.unitCost) : curr));
    }

    onMessage({
      type: 'success',
      text: `Custo de produção (${currencyBRL(saved.unitCost, report?.sales.currency_id)}/un.) vinculado ao anúncio ${saved.itemId}. Relatório atualizado!`,
    });
  };

  const handleSelectMarketplace = (nextMp: HubReportChannelID) => {
    setMarketplace(nextMp);
    const bucket = channelSnapshots[filterKey];
    if (!bucket) return;
    if (nextMp === 'all') {
      const available = [bucket.mercadolivre, bucket.shopee, bucket.amazon].filter(
        (r): r is HubStoreMetricsReport => Boolean(r),
      );
      if (available.length >= 2) {
        const merged = consolidateStoreReports(available, days, [], activeDateRange);
        setReport(merged.report);
        setChannelBreakdown(merged.channels);
      }
      return;
    }
    const cached = bucket[nextMp];
    if (cached) {
      setReport(cached);
      setChannelBreakdown([]);
    }
  };

  const rankedItems = useMemo<HubListingMetric[]>(() => {
    if (!report) return [];
    const base = report.items && report.items.length > 0 ? [...report.items] : [...(report.top_performers || [])];
    base.sort((a, b) => {
      switch (perfSort) {
        case 'profit':
          if (itemNetProfit(b) !== itemNetProfit(a)) return itemNetProfit(b) - itemNetProfit(a);
          break;
        case 'units':
          if (b.period_units !== a.period_units) return b.period_units - a.period_units;
          break;
        case 'visits':
          if (b.period_visits !== a.period_visits) return b.period_visits - a.period_visits;
          break;
        case 'conversion':
          if (b.conversion_rate_pct !== a.conversion_rate_pct) return b.conversion_rate_pct - a.conversion_rate_pct;
          break;
        case 'historic':
          if (b.sold_quantity !== a.sold_quantity) return b.sold_quantity - a.sold_quantity;
          break;
        case 'rating':
          if ((b.review_average || 0) !== (a.review_average || 0))
            return (b.review_average || 0) - (a.review_average || 0);
          if ((b.review_count || 0) !== (a.review_count || 0)) return (b.review_count || 0) - (a.review_count || 0);
          break;
        default:
          if (b.period_revenue !== a.period_revenue) return b.period_revenue - a.period_revenue;
          break;
      }
      if (b.period_revenue !== a.period_revenue) return b.period_revenue - a.period_revenue;
      if (b.period_orders !== a.period_orders) return b.period_orders - a.period_orders;
      if (b.period_visits !== a.period_visits) return b.period_visits - a.period_visits;
      return b.sold_quantity - a.sold_quantity;
    });
    const q = perfSearch.trim().toLowerCase();
    if (!q) return base;
    return base.filter(
      (item) =>
        item.title.toLowerCase().includes(q) ||
        item.id.toLowerCase().includes(q) ||
        (item.seller_sku || '').toLowerCase().includes(q) ||
        channelLabel(item.marketplace).toLowerCase().includes(q) ||
        channelShortLabel(item.marketplace).toLowerCase().includes(q)
    );
  }, [report, perfSearch, perfSort]);

  const rankedTotals = useMemo(() => {
    let visits = 0;
    let orders = 0;
    let units = 0;
    let historic = 0;
    let gross = 0;
    let mpCosts = 0;
    let netRev = 0;
    let prodCost = 0;
    let netProfit = 0;
    for (const item of rankedItems) {
      visits += item.period_visits || 0;
      orders += item.period_orders || 0;
      units += item.period_units || 0;
      historic += item.sold_quantity || 0;
      gross += item.period_revenue || 0;
      mpCosts += itemMarketplaceCosts(item);
      netRev += itemNetRevenue(item);
      prodCost += item.period_product_cost || 0;
      netProfit += itemNetProfit(item);
    }
    const convPct = visits > 0 && orders > 0 ? (orders * 100) / visits : 0;
    const marginPct = gross > 0 ? (netProfit * 100) / gross : 0;
    return { visits, orders, units, historic, gross, mpCosts, netRev, prodCost, netProfit, convPct, marginPct };
  }, [rankedItems]);

  const macroFinancials = useMemo(() => {
    if (!report) return null;
    const s = report.sales;
    const gross = s.gross_revenue || 0;
    const saleFees = s.total_sale_fees || 0;
    const shipping = s.total_shipping_cost || 0;
    const discounts = s.total_discounts || 0;
    const mpCosts = s.total_marketplace_costs ?? saleFees + shipping + discounts;
    const mpCostPct = s.marketplace_cost_pct ?? (gross > 0 ? (mpCosts * 100) / gross : 0);
    const netRev = s.net_revenue ?? gross - mpCosts;
    const netRevPct = s.net_revenue_pct ?? (gross > 0 ? (netRev * 100) / gross : 0);
    const prodCost = s.total_product_cost || 0;
    const adsCost = s.total_ads_cost || 0;
    const tacosPct = s.tacos_pct ?? (gross > 0 && adsCost > 0 ? (adsCost * 100) / gross : 0);
    const fixedPeriod = s.fixed_costs_period || 0;
    const contributionProfit = s.contribution_profit ?? netRev - prodCost;
    const netProfit = s.net_profit ?? netRev - prodCost - adsCost - fixedPeriod;
    const netMarginPct = s.net_margin_pct ?? (gross > 0 ? (netProfit * 100) / gross : 0);
    const costedUnits = s.costed_units || 0;
    const costCoveragePct = s.cost_coverage_pct ?? (s.units_sold > 0 ? (costedUnits * 100) / s.units_sold : 0);
    const rpv = s.revenue_per_visit ?? (report.traffic.total_visits > 0 ? gross / report.traffic.total_visits : 0);
    const totalStock =
      report.catalog.total_stock_units ??
      (report.items || []).reduce((acc, it) => acc + (it.available_quantity || 0), 0);
    const inventoryValue =
      report.catalog.inventory_retail_value ??
      (report.items || []).reduce((acc, it) => acc + (it.price || 0) * (it.available_quantity || 0), 0);
    return {
      gross,
      saleFees,
      shipping,
      discounts,
      mpCosts,
      mpCostPct,
      netRev,
      netRevPct,
      prodCost,
      adsCost,
      tacosPct,
      fixedPeriod,
      fixedMonthly: s.fixed_costs_monthly || 0,
      contributionProfit,
      netProfit,
      netMarginPct,
      costedUnits,
      costCoveragePct,
      rpv,
      totalStock,
      inventoryValue,
      costedListings: report.catalog.costed_listings_count || 0,
    };
  }, [report]);

  const attentionItems = useMemo<HubListingMetric[]>(() => {
    if (!report) return [];
    const ordered: HubListingMetric[] = [];
    const seen = new Set<string>();
    const itemKey = (it: HubListingMetric) => `${it.marketplace || report.marketplace}:${it.id}`;
    for (const item of report.needs_attention || []) {
      ordered.push(item);
      seen.add(itemKey(item));
    }
    for (const item of report.items || []) {
      const k = itemKey(item);
      if (!seen.has(k) && item.attention_reasons && item.attention_reasons.length > 0) {
        ordered.push(item);
        seen.add(k);
      }
    }
    const q = attnSearch.trim().toLowerCase();
    return ordered.filter((item) => {
      if (
        q &&
        !item.title.toLowerCase().includes(q) &&
        !item.id.toLowerCase().includes(q) &&
        !channelLabel(item.marketplace).toLowerCase().includes(q) &&
        !channelShortLabel(item.marketplace).toLowerCase().includes(q)
      ) {
        return false;
      }
      if (attnFilter === 'all') return true;
      const joined = (item.attention_reasons || []).join(' ').toLowerCase();
      if (attnFilter === 'stock') return joined.includes('estoque');
      if (attnFilter === 'photos') return joined.includes('foto');
      if (attnFilter === 'gtin') return joined.includes('gtin') || joined.includes('ean');
      if (attnFilter === 'exposure') {
        return (
          joined.includes('exposição') ||
          joined.includes('conversão') ||
          joined.includes('visitas sem venda') ||
          joined.includes('qualidade')
        );
      }
      return true;
    });
  }, [report, attnSearch, attnFilter]);

  const pagedRankedItems = useMemo(() => {
    const start = (perfPage - 1) * perfPageSize;
    return rankedItems.slice(start, start + perfPageSize);
  }, [rankedItems, perfPage, perfPageSize]);

  const pagedAttentionItems = useMemo(() => {
    const start = (attnPage - 1) * attnPageSize;
    return attentionItems.slice(start, start + attnPageSize);
  }, [attentionItems, attnPage, attnPageSize]);

  const reportTabs = useMemo(() => {
    if (!report) return [];
    const postSaleAlerts =
      (report.questions.unanswered_count || 0) +
      (report.post_sale?.open_claims_count || 0) +
      (report.post_sale?.unread_messages_count || 0);
    const adsPromosCount =
      (report.advertising?.active_campaigns || 0) +
      (report.promotions?.active_count || 0) +
      (report.promotions?.discounted_items_count || 0);
    const actionCount = (report.recommendations?.length || 0) + attentionItems.length;

    return [
      {
        id: 'overview' as ReportTabId,
        label: 'Visão Geral & DRE',
        icon: Wallet,
        badge: report.billing_summary?.periods?.length ? `${report.billing_summary.periods.length}m` : undefined,
        alert: false,
      },
      {
        id: 'listings' as ReportTabId,
        label: 'Desempenho por Anúncio',
        icon: BarChart3,
        badge: rankedItems.length > 0 ? String(rankedItems.length) : undefined,
        alert: false,
      },
      {
        id: 'ads_promos' as ReportTabId,
        label: 'Ads & Promoções',
        icon: Megaphone,
        badge: adsPromosCount > 0 ? String(adsPromosCount) : undefined,
        alert: false,
      },
      {
        id: 'post_sale' as ReportTabId,
        label: 'Atendimento & Pós-Venda',
        icon: ShieldAlert,
        badge: postSaleAlerts > 0 ? String(postSaleAlerts) : report.post_sale?.total_reviews_count ? `★ ${report.post_sale.avg_store_rating.toFixed(1)}` : undefined,
        alert: postSaleAlerts > 0,
      },
      {
        id: 'action_plan' as ReportTabId,
        label: 'Atenção & Plano de Ação',
        icon: Sparkles,
        badge: actionCount > 0 ? String(actionCount) : undefined,
        alert: false,
      },
    ];
  }, [report, rankedItems.length, attentionItems.length]);

  const selectTab = (id: ReportTabId, focusTab = false) => {
    setActiveTab(id);
    const el = tabRefs.current[id];
    if (el) {
      el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      if (focusTab) el.focus();
    }
  };

  const handleTabKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>, currentIndex: number) => {
    if (reportTabs.length === 0) return;
    let nextIdx: number | null = null;
    if (e.key === 'ArrowRight') nextIdx = (currentIndex + 1) % reportTabs.length;
    else if (e.key === 'ArrowLeft') nextIdx = (currentIndex - 1 + reportTabs.length) % reportTabs.length;
    else if (e.key === 'Home') nextIdx = 0;
    else if (e.key === 'End') nextIdx = reportTabs.length - 1;
    if (nextIdx !== null) {
      e.preventDefault();
      selectTab(reportTabs[nextIdx].id, true);
    }
  };

  const fetchConsolidatedOverview = async () => {
    const [mlRes, shRes, amzRes] = await Promise.allSettled([
      api.getHubStoreMetrics('mercadolivre', days, maxItems, tenantId, activeDateRange),
      api.getHubStoreMetrics('shopee', days, maxItems, tenantId, activeDateRange),
      api.getHubStoreMetrics('amazon', days, maxItems, tenantId, activeDateRange),
    ]);

    const collected: HubStoreMetricsReport[] = [];
    const extraWarnings: string[] = [];
    const nextBucket: {
      mercadolivre?: HubStoreMetricsReport;
      shopee?: HubStoreMetricsReport;
      amazon?: HubStoreMetricsReport;
    } = {};

    if (mlRes.status === 'fulfilled') {
      collected.push(mlRes.value);
      nextBucket.mercadolivre = mlRes.value;
    } else {
      extraWarnings.push(
        `[Mercado Livre] Não foi possível coletar métricas: ${mlRes.reason?.message || 'conta desconectada ou indisponível.'}`,
      );
    }

    if (shRes.status === 'fulfilled') {
      collected.push(shRes.value);
      nextBucket.shopee = shRes.value;
    } else {
      extraWarnings.push(
        `[Shopee] Não foi possível coletar métricas: ${shRes.reason?.message || 'conta desconectada ou indisponível.'}`,
      );
    }

    if (amzRes.status === 'fulfilled') {
      collected.push(amzRes.value);
      nextBucket.amazon = amzRes.value;
    } else {
      extraWarnings.push(
        `[Amazon] Não foi possível coletar métricas: ${amzRes.reason?.message || 'conta desconectada ou indisponível.'}`,
      );
    }

    if (collected.length === 0) {
      throw new Error('Não foi possível coletar métricas de nenhum marketplace (Mercado Livre, Shopee e Amazon falharam).');
    }

    setChannelSnapshots((prev) => ({
      ...prev,
      [filterKey]: {
        ...(prev[filterKey] || {}),
        ...nextBucket,
      },
    }));

    return consolidateStoreReports(collected, days, extraWarnings, activeDateRange);
  };

  const handleLoadOverview = async () => {
    if (!tenantId) return;
    if (!validateBeforeSubmit()) return;
    setBusy('overview');
    try {
      if (marketplace === 'all') {
        const merged = await fetchConsolidatedOverview();
        setReport(merged.report);
        setChannelBreakdown(merged.channels);
        const channelList = merged.channels.map((ch) => ch.label).join(' + ');
        onMessage({
          type: 'success',
          text: `Diagnóstico consolidado atualizado: ${channelList} (${merged.report.catalog.analyzed_items} anúncios analisados).`,
        });
      } else {
        const data = await api.getHubStoreMetrics(marketplace, days, maxItems, tenantId, activeDateRange);
        setReport(data);
        setChannelBreakdown([]);
        setChannelSnapshots((prev) => ({
          ...prev,
          [filterKey]: {
            ...(prev[filterKey] || {}),
            [marketplace]: data,
          },
        }));
        onMessage({
          type: 'success',
          text: `Diagnóstico ${channelLabel(marketplace)} atualizado (${data.catalog.analyzed_items} anúncios analisados).`,
        });
      }
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao coletar métricas da loja.' });
    } finally {
      setBusy(null);
    }
  };

  const handleExportPDF = async (inline: boolean) => {
    if (!tenantId) return;
    if (!validateBeforeSubmit()) return;
    setBusy(inline ? 'preview_pdf' : 'download_pdf');
    try {
      const snapshotMatchesRange = isDateRangeMode
        ? report?.date_from === activeDateRange?.dateFrom && report?.date_to === activeDateRange?.dateTo
        : report?.period_days === days;
      const hasMatchingSnapshot =
        Boolean(report) && report!.marketplace === marketplace && snapshotMatchesRange;

      let result: { filename: string };
      if (marketplace === 'all') {
        let consolidatedReport = hasMatchingSnapshot ? report : null;
        if (!consolidatedReport) {
          const merged = await fetchConsolidatedOverview();
          setReport(merged.report);
          setChannelBreakdown(merged.channels);
          consolidatedReport = merged.report;
        }
        result = await api.renderHubStoreMetricsPDFFromSnapshot('all', consolidatedReport, inline, tenantId);
      } else {
        result = hasMatchingSnapshot
          ? await api.renderHubStoreMetricsPDFFromSnapshot(marketplace, report!, inline, tenantId)
          : await api.downloadHubStoreMetricsPDF(marketplace, days, maxItems, inline, tenantId, activeDateRange);
      }
      onMessage({
        type: 'success',
        text: inline
          ? `PDF aberto em nova aba (${result.filename}).`
          : `Relatório executivo baixado: ${result.filename}`,
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Falha ao gerar o relatório PDF.' });
    } finally {
      setBusy(null);
    }
  };

  const reportChannelShort =
    report?.marketplace === 'all'
      ? 'Canais'
      : report?.marketplace === 'shopee'
        ? 'Shopee'
        : report?.marketplace === 'amazon'
          ? 'Amazon'
          : 'ML';

  const resolveListingChannel = (item: HubListingMetric): 'mercadolivre' | 'shopee' | 'amazon' => {
    const mp = item.marketplace || (report?.marketplace !== 'all' ? report?.marketplace : undefined);
    if (mp === 'shopee' || mp === 'amazon') return mp;
    return 'mercadolivre';
  };

  const channelBadgeCls = (mp?: string) =>
    mp === 'mercadolivre'
      ? 'bg-amber-100 text-amber-900 dark:bg-amber-500/20 dark:text-amber-200'
      : mp === 'amazon'
        ? 'bg-sky-100 text-sky-900 dark:bg-sky-500/20 dark:text-sky-200'
        : 'bg-orange-100 text-orange-900 dark:bg-orange-500/20 dark:text-orange-200';

  return (
    <div className="space-y-6">
      {/* Control Bar */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <FileText className="h-5 w-5 text-cyan-600 dark:text-laser-400" />
              <h2 className="text-base font-extrabold text-slate-900 dark:text-white">
                Relatórios Executivos & Diagnóstico em PDF
              </h2>
            </div>
            <p className="mt-1 text-xs text-slate-600 dark:text-slate-400">
              Coleta ao vivo de reputação, vendas, visitas, conversão, SLA de perguntas, saúde do catálogo e plano de
              melhorias priorizado — pronto para exportar em PDF profissional.
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Selecionar marketplace do relatório">
            {(
              [
                { id: 'mercadolivre', label: 'Mercado Livre' },
                { id: 'shopee', label: 'Shopee' },
                { id: 'amazon', label: 'Amazon' },
                { id: 'all', label: 'Todos' },
              ] as const
            ).map((mp) => (
              <button
                key={mp.id}
                type="button"
                aria-pressed={marketplace === mp.id}
                onClick={() => handleSelectMarketplace(mp.id)}
                className={`relative inline-flex items-center gap-1.5 rounded-xl border px-3.5 py-2 text-xs font-bold transition focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cyan-600 dark:focus-visible:outline-laser-400 ${
                  marketplace === mp.id
                    ? 'border-cyan-600 bg-cyan-600 text-white shadow-sm dark:border-laser-400 dark:bg-laser-400 dark:text-chumbo-950'
                    : 'border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-slate-300'
                }`}
              >
                {mp.id === 'all' && <Layers className="h-3.5 w-3.5" aria-hidden="true" />}
                <span>{mp.label}</span>
              </button>
            ))}
          </div>
        </div>

        <search aria-label="Filtros do diagnóstico da loja">
          <form
            noValidate
            onSubmit={(e) => {
              e.preventDefault();
              void handleLoadOverview();
            }}
            className="mt-4 space-y-3 border-t border-slate-100 pt-4 dark:border-chumbo-800"
          >
            <div className="flex flex-wrap items-end gap-3">
              <div className="space-y-1">
                <label htmlFor={`${uid}-days`} className="block text-[11px] font-bold text-slate-600 dark:text-slate-400">
                  Janela de análise
                </label>
                <select
                  id={`${uid}-days`}
                  name="period_preset"
                  value={periodPreset}
                  onChange={(e) => handlePeriodPresetChange(e.target.value as PeriodPresetValue)}
                  className="rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-semibold text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                >
                  <option value="7">Últimos 7 dias</option>
                  <option value="15">Últimos 15 dias</option>
                  <option value="30">Últimos 30 dias</option>
                  <option value="60">Últimos 60 dias</option>
                  <option value="90">Últimos 90 dias</option>
                  <option value="120">Últimos 120 dias</option>
                  <option value="150">Últimos 150 dias</option>
                  <option value="this_month">Mês atual</option>
                  <option value="last_month">Mês anterior</option>
                  <option value="custom">Período personalizado…</option>
                </select>
              </div>

              {isDateRangeMode && (
                <fieldset className="flex flex-wrap items-end gap-2.5">
                  <legend className="sr-only">Selecionar intervalo de datas personalizado</legend>
                  <div className="space-y-1">
                    <label
                      htmlFor={`${uid}-date-from`}
                      className="flex items-center gap-1 text-[11px] font-bold text-slate-600 dark:text-slate-400"
                    >
                      <Calendar className="h-3 w-3 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                      <span>Data inicial</span>
                    </label>
                    <input
                      ref={dateFromInputRef}
                      id={`${uid}-date-from`}
                      name="date_from"
                      type="date"
                      required
                      value={customDateFrom}
                      max={customDateTo && customDateTo <= todayISO ? customDateTo : todayISO}
                      aria-invalid={dateRangeTouched && dateRangeValidationError ? 'true' : 'false'}
                      aria-describedby={dateRangeTouched && dateRangeValidationError ? `${uid}-date-error` : undefined}
                      onBlur={() => setDateRangeTouched(true)}
                      onChange={(e) => {
                        setCustomDateFrom(e.target.value);
                        if (periodPreset !== 'custom') setPeriodPreset('custom');
                      }}
                      className={`rounded-xl border bg-white px-3 py-2 text-xs font-semibold tabular-nums text-slate-900 dark:bg-chumbo-950 dark:text-white ${
                        dateRangeTouched && dateRangeValidationError
                          ? 'border-rose-500 dark:border-rose-400'
                          : 'border-slate-300 dark:border-chumbo-700'
                      }`}
                    />
                  </div>

                  <div className="space-y-1">
                    <label
                      htmlFor={`${uid}-date-to`}
                      className="flex items-center gap-1 text-[11px] font-bold text-slate-600 dark:text-slate-400"
                    >
                      <Calendar className="h-3 w-3 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                      <span>Data final</span>
                    </label>
                    <input
                      ref={dateToInputRef}
                      id={`${uid}-date-to`}
                      name="date_to"
                      type="date"
                      required
                      value={customDateTo}
                      min={customDateFrom || undefined}
                      max={todayISO}
                      aria-invalid={dateRangeTouched && dateRangeValidationError ? 'true' : 'false'}
                      aria-describedby={dateRangeTouched && dateRangeValidationError ? `${uid}-date-error` : undefined}
                      onBlur={() => setDateRangeTouched(true)}
                      onChange={(e) => {
                        setCustomDateTo(e.target.value);
                        if (periodPreset !== 'custom') setPeriodPreset('custom');
                      }}
                      className={`rounded-xl border bg-white px-3 py-2 text-xs font-semibold tabular-nums text-slate-900 dark:bg-chumbo-950 dark:text-white ${
                        dateRangeTouched && dateRangeValidationError
                          ? 'border-rose-500 dark:border-rose-400'
                          : 'border-slate-300 dark:border-chumbo-700'
                      }`}
                    />
                  </div>

                  {!dateRangeValidationError && customSpanDays > 0 && (
                    <span className="inline-flex items-center rounded-xl border border-cyan-200 bg-cyan-50 px-2.5 py-2 text-[11px] font-bold tabular-nums text-cyan-800 dark:border-laser-400/30 dark:bg-laser-400/10 dark:text-laser-300">
                      {customSpanDays} {customSpanDays === 1 ? 'dia' : 'dias'}
                    </span>
                  )}
                </fieldset>
              )}

              <div className="space-y-1">
                <label htmlFor={`${uid}-max`} className="block text-[11px] font-bold text-slate-600 dark:text-slate-400">
                  Anúncios detalhados
                </label>
                <select
                  id={`${uid}-max`}
                  name="max_items"
                  value={maxItems}
                  onChange={(e) => setMaxItems(Number(e.target.value))}
                  className="rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-semibold text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                >
                  <option value={25}>Até 25 anúncios (mais rápido)</option>
                  <option value={50}>Até 50 anúncios (recomendado)</option>
                  <option value={100}>Até 100 anúncios</option>
                </select>
              </div>

              <div className="flex flex-wrap gap-2">
                <button
                  type="submit"
                  disabled={busy !== null}
                  className="inline-flex items-center gap-2 rounded-xl bg-cyan-600 px-4 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-cyan-700 disabled:opacity-50 dark:bg-laser-400 dark:text-chumbo-950 dark:hover:bg-laser-300"
                >
                  <RefreshCw className={`h-4 w-4 ${busy === 'overview' ? 'animate-spin' : ''}`} aria-hidden="true" />
                  {busy === 'overview' ? 'Coletando métricas...' : 'Gerar Diagnóstico'}
                </button>

                <button
                  type="button"
                  onClick={() => void handleExportPDF(false)}
                  disabled={busy !== null}
                  className="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-emerald-700 disabled:opacity-50"
                >
                  <Download className="h-4 w-4" aria-hidden="true" />
                  {busy === 'download_pdf' ? 'Gerando PDF...' : 'Baixar PDF Executivo'}
                </button>

                <button
                  type="button"
                  onClick={() => void handleExportPDF(true)}
                  disabled={busy !== null}
                  className="inline-flex items-center gap-2 rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-xs font-bold text-slate-700 transition hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-slate-200 dark:hover:bg-chumbo-700"
                >
                  <Eye className="h-4 w-4" aria-hidden="true" />
                  {busy === 'preview_pdf' ? 'Abrindo...' : 'Visualizar PDF'}
                </button>

                <button
                  type="button"
                  onClick={() => setFixedCostsOpen(true)}
                  className="inline-flex items-center gap-2 rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-xs font-bold text-slate-700 transition hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-slate-200 dark:hover:bg-chumbo-700"
                >
                  <Receipt className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                  Custos Fixos
                </button>
              </div>
            </div>

            {dateRangeTouched && dateRangeValidationError && (
              <p
                id={`${uid}-date-error`}
                role="alert"
                aria-live="polite"
                className="flex items-center gap-1.5 text-xs font-semibold text-rose-600 dark:text-rose-400"
              >
                <AlertCircle className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span>{dateRangeValidationError}</span>
              </p>
            )}
          </form>
        </search>
      </section>

      {!report ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-white/70 p-10 text-center dark:border-chumbo-800 dark:bg-chumbo-900/30">
          <BarChart3 className="mx-auto h-8 w-8 text-slate-400" />
          <h3 className="mt-3 text-sm font-extrabold text-slate-800 dark:text-white">
            Pronto para auditar sua loja ao vivo
          </h3>
          <p className="mx-auto mt-1 max-w-lg text-xs text-slate-500 dark:text-slate-400">
            Clique em <strong>Gerar Diagnóstico</strong> para visualizar os indicadores na tela e depois exportar o PDF
            instantaneamente — ou clique direto em <strong>Baixar PDF Executivo</strong>.
          </p>
        </div>
      ) : (
        <div className="space-y-6">
          {/* Warnings */}
          {report.warnings && report.warnings.length > 0 && (
            <div className="rounded-2xl border border-amber-300 bg-amber-50 p-4 text-xs text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
              <div className="flex items-center gap-2 font-extrabold">
                <AlertTriangle className="h-4 w-4" />
                Avisos parciais da coleta
              </div>
              <ul className="mt-1.5 list-disc space-y-1 pl-5">
                {report.warnings.map((w, i) => (
                  <li key={i}>{w}</li>
                ))}
              </ul>
            </div>
          )}

          {/* Seller Reputation Banner */}
          <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
            <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <div className="flex items-center gap-3">
                <div className="flex h-11 w-11 items-center justify-center rounded-xl bg-cyan-100 text-cyan-800 dark:bg-laser-500/15 dark:text-laser-300">
                  <Award className="h-6 w-6" />
                </div>
                <div>
                  <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                    {report.seller.nickname || `Conta ${report.seller.user_id}`}
                  </h3>
                  <p className="text-xs text-slate-500 dark:text-slate-400">
                    Reputação: <strong>{report.seller.reputation_label || 'Não informada'}</strong>
                    {report.seller.power_seller_status ? ` · Medalha: ${report.seller.power_seller_status}` : ''}
                    {report.seller.user_product_seller ? ' · User Products ativo' : ''}
                  </p>
                </div>
              </div>
              <div className="flex flex-wrap gap-2 font-mono text-[11px]">
                <span className="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-slate-700 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300">
                  Reclamações: {(report.seller.claims_rate * 100).toFixed(2)}% ({report.seller.claims_count})
                </span>
                <span className="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-slate-700 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300">
                  Atrasos: {(report.seller.delayed_handling_rate * 100).toFixed(2)}% ({report.seller.delayed_handling_count})
                </span>
                <span className="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-slate-700 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300">
                  Cancelamentos: {(report.seller.cancellations_rate * 100).toFixed(2)}% ({report.seller.cancellations_count})
                </span>
              </div>
            </div>
          </section>

          {/* Accessible Single-Row Section Tab Navigation */}
          <div className="rounded-2xl border border-slate-200 bg-white px-2 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
            <div
              role="tablist"
              aria-label="Seções do diagnóstico da loja"
              className="flex flex-nowrap items-center gap-1 overflow-x-auto [scroll-snap-type:inline_proximity]"
            >
              {reportTabs.map((tab, idx) => {
                const Icon = tab.icon;
                const isSelected = activeTab === tab.id;
                return (
                  <button
                    key={tab.id}
                    ref={(el) => {
                      tabRefs.current[tab.id] = el;
                    }}
                    id={`${uid}-tab-${tab.id}`}
                    type="button"
                    role="tab"
                    aria-selected={isSelected}
                    tabIndex={isSelected ? 0 : -1}
                    onClick={() => selectTab(tab.id)}
                    onKeyDown={(e) => handleTabKeyDown(e, idx)}
                    className={`relative flex flex-none [scroll-snap-align:start] items-center gap-2 whitespace-nowrap px-3.5 py-3 text-xs font-bold transition focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-cyan-600 dark:focus-visible:outline-laser-400 after:content-[''] after:absolute after:inset-x-2 after:bottom-0 after:border-b-[3px] after:rounded-t-full ${
                      isSelected
                        ? 'text-cyan-700 after:border-cyan-600 dark:text-laser-400 dark:after:border-laser-400'
                        : 'text-slate-600 hover:text-slate-900 after:border-transparent dark:text-slate-400 dark:hover:text-white'
                    }`}
                  >
                    <Icon className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                    <span>{tab.label}</span>
                    {tab.badge && (
                      <span
                        className={`rounded-full px-1.5 py-0.5 text-[10px] font-extrabold tabular-nums ${
                          tab.alert
                            ? 'bg-rose-600 text-white'
                            : isSelected
                              ? 'bg-cyan-100 text-cyan-800 dark:bg-laser-400/20 dark:text-laser-300'
                              : 'bg-slate-100 text-slate-600 dark:bg-chumbo-800 dark:text-slate-300'
                        }`}
                      >
                        {tab.badge}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          </div>

          {/* TAB 1: VISÃO GERAL & DRE */}
          {activeTab === 'overview' && (
            <div role="tabpanel" aria-labelledby={`${uid}-tab-overview`} className="space-y-6">
              {/* Macro Financial Summary (Account Level) */}
              {macroFinancials && (
                <section className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="flex items-center gap-2 text-xs font-extrabold uppercase tracking-wider text-slate-600 dark:text-slate-300">
                  <Wallet className="h-4 w-4 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                  Visão Macro Financeira da Conta ({formatReportPeriodLabel(report)})
                </h3>
                <div className="flex flex-wrap items-center gap-2 text-[11px] text-slate-500 dark:text-slate-400">
                  {report.sales.data_source === 'az3d_synced_orders' && (
                    <span className="rounded-full border border-amber-300 bg-amber-50 px-2 py-0.5 font-semibold text-amber-800 dark:border-amber-500/40 dark:bg-amber-500/10 dark:text-amber-200">
                      Fonte: pedidos sincronizados AZ3D
                    </span>
                  )}
                  {report.sales.data_source === 'ml_billing_api' && (
                    <span className="rounded-full border border-cyan-300 bg-cyan-50 px-2 py-0.5 font-semibold text-cyan-800 dark:border-laser-400/40 dark:bg-laser-400/10 dark:text-laser-300">
                      Fonte: Faturamento ML (/billing)
                    </span>
                  )}
                  {report.sales.data_source === 'consolidated' && (
                    <span className="rounded-full border border-indigo-300 bg-indigo-50 px-2 py-0.5 font-semibold text-indigo-800 dark:border-indigo-400/40 dark:bg-indigo-500/15 dark:text-indigo-200">
                      Consolidado: {channelBreakdown.map((c) => c.label).join(' + ') || 'Todos os canais'}
                    </span>
                  )}
                  <span>
                    Anúncios com custo AZ3D vinculado:{' '}
                    <strong className="text-slate-800 dark:text-slate-200">
                      {macroFinancials.costedListings}/{report.catalog.analyzed_items}
                    </strong>
                  </span>
                </div>
              </div>

              {/* Row 1: Financial Macro Cards */}
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Faturamento Bruto ({formatReportShortBadge(report)})</span>
                    <ShoppingBag className="h-4 w-4 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
                    {currencyBRL(macroFinancials.gross, report.sales.currency_id)}
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    {numberBR(report.sales.paid_orders)} pedidos pagos ·{' '}
                    <strong>{numberBR(report.sales.units_sold)} unid.</strong> · Ticket médio{' '}
                    {currencyBRL(report.sales.avg_ticket, report.sales.currency_id)}
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Valor com taxas do marketplace embutidas · Cancelados: {report.sales.canceled_orders}
                  </p>
                </div>

                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Taxas & Custos Marketplace</span>
                    <Percent className="h-4 w-4 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-amber-700 dark:text-amber-300">
                    {currencyBRL(macroFinancials.mpCosts, report.sales.currency_id)}
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    <strong>{macroFinancials.mpCostPct.toFixed(1)}%</strong> da receita bruta retida pelo canal
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Comissão {currencyBRL(macroFinancials.saleFees, report.sales.currency_id)} · Frete vend.{' '}
                    {currencyBRL(macroFinancials.shipping, report.sales.currency_id)}
                    {macroFinancials.discounts > 0
                      ? ` · Desc. ${currencyBRL(macroFinancials.discounts, report.sales.currency_id)}`
                      : ''}
                  </p>
                </div>

                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Repasse Líquido ({reportChannelShort})</span>
                    <Coins className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-cyan-700 dark:text-laser-400">
                    {currencyBRL(macroFinancials.netRev, report.sales.currency_id)}
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    <strong>{macroFinancials.netRevPct.toFixed(1)}%</strong> de repasse sobre o bruto
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Receita líquida após comissões, frete vendedor e descontos
                  </p>
                </div>

                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Lucro Líquido da Operação</span>
                    <Wallet
                      className={`h-4 w-4 ${
                        macroFinancials.netProfit < 0
                          ? 'text-rose-600 dark:text-rose-400'
                          : 'text-emerald-600 dark:text-emerald-400'
                      }`}
                      aria-hidden="true"
                    />
                  </div>
                  <div className="mt-2 flex items-baseline gap-2">
                    <p
                      className={`text-xl font-black tabular-nums ${
                        macroFinancials.netProfit < 0
                          ? 'text-rose-600 dark:text-rose-400'
                          : 'text-emerald-700 dark:text-emerald-400'
                      }`}
                    >
                      {currencyBRL(macroFinancials.netProfit, report.sales.currency_id)}
                    </p>
                    <span className="rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-bold tabular-nums text-slate-700 dark:bg-chumbo-800 dark:text-slate-200">
                      {macroFinancials.netMarginPct.toFixed(1)}% margem
                    </span>
                  </div>
                  <p className="mt-1 text-[11px] text-slate-600 dark:text-slate-300">
                    Líquido vendas:{' '}
                    <strong className="tabular-nums text-slate-900 dark:text-white">
                      {currencyBRL(macroFinancials.contributionProfit, report.sales.currency_id)}
                    </strong>{' '}
                    · Prod. 3D {currencyBRL(macroFinancials.prodCost, report.sales.currency_id)}
                    {macroFinancials.adsCost > 0
                      ? ` · Ads ${currencyBRL(macroFinancials.adsCost, report.sales.currency_id)} (${macroFinancials.tacosPct.toFixed(1)}%)`
                      : ''}
                    {macroFinancials.fixedPeriod > 0
                      ? ` · Fixos ${currencyBRL(macroFinancials.fixedPeriod, report.sales.currency_id)}`
                      : ''}
                  </p>
                  <div className="mt-1 flex flex-wrap items-center justify-between gap-1 text-[10px] text-slate-400 dark:text-slate-500">
                    <span>
                      {report.sales.units_sold > 0 && macroFinancials.costCoveragePct < 100
                        ? `Cobertura .3MF: ${macroFinancials.costCoveragePct.toFixed(0)}% (${macroFinancials.costedUnits}/${report.sales.units_sold} un.)`
                        : macroFinancials.costedListings > 0
                          ? `Custos 3D (filamento + kWh + embalagem) deduzidos`
                          : 'Sem .3MF vinculado ainda'}
                    </span>
                    {macroFinancials.costCoveragePct < 100 && rankedItems.length > 0 && (
                      <button
                        type="button"
                        onClick={() => selectTab('listings')}
                        className="font-bold text-cyan-700 hover:underline dark:text-laser-400"
                      >
                        Anexar .3MF →
                      </button>
                    )}
                  </div>
                </div>
              </div>

              {/* Row 2: Operational & Account Macro Cards */}
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Tráfego & Conversão</span>
                    <TrendingUp className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
                    {numberBR(report.traffic.total_visits)} visitas
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    Média {report.traffic.avg_daily_visits.toFixed(1)}/dia · Conversão{' '}
                    <strong>{report.sales.conversion_rate_pct.toFixed(2)}%</strong>
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Receita por visita (RPV): {currencyBRL(macroFinancials.rpv, report.sales.currency_id)}
                  </p>
                </div>

                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Histórico Macro da Conta</span>
                    <History className="h-4 w-4 text-indigo-600 dark:text-indigo-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
                    {numberBR(report.seller.historic_completed)} vendas
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    Janela reputação ({formatReputationSalesPeriod(report.seller.sales_period) || '60d'}):{' '}
                    <strong>{numberBR(report.seller.sales_completed)}</strong> concluídas
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Canceladas histórico: {numberBR(report.seller.historic_canceled)} · Avaliações positivas:{' '}
                    {(report.seller.rating_positive * 100).toFixed(0)}%
                  </p>
                </div>

                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Catálogo & Valor em Estoque</span>
                    <Package className="h-4 w-4 text-violet-600 dark:text-violet-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
                    {report.catalog.active_items} ativos / {report.catalog.total_items}
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    Estoque analisado: <strong>{numberBR(macroFinancials.totalStock)} un.</strong> (
                    {currencyBRL(macroFinancials.inventoryValue, report.sales.currency_id)})
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Sem GTIN: {report.catalog.missing_gtin_count} · Poucas fotos: {report.catalog.low_picture_count} ·
                    Qualidade: {report.catalog.avg_quality_score.toFixed(0)}
                  </p>
                </div>

                <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                    <span>Perguntas & SLA</span>
                    <MessageCircleQuestion className="h-4 w-4 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                  </div>
                  <p className="mt-2 text-xl font-black tabular-nums text-slate-900 dark:text-white">
                    {report.questions.unanswered_count} pendentes
                  </p>
                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    Tempo médio: {report.questions.avg_response_minutes.toFixed(0)} min · Mediana:{' '}
                    {report.questions.median_response_minutes.toFixed(0)} min
                  </p>
                  <p className="mt-0.5 text-[10px] text-slate-400 dark:text-slate-500">
                    Amostra recente: {report.questions.answered_sample} respondidas
                  </p>
                </div>
              </div>
            </section>
          )}

              {/* Channel Breakdown Table (only on Consolidated "Todos" view) */}
              {report.marketplace === 'all' && channelBreakdown.length > 0 && macroFinancials && (
                <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="mb-3 flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
                    <div>
                      <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
                        <Layers className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
                        Comparativo Consolidado por Marketplace ({formatReportPeriodLabel(report)})
                      </h3>
                      <p className="text-[11px] text-slate-500 dark:text-slate-400">
                        Soma das vendas, repasses, taxas e visitas de cada canal no período selecionado.
                        {macroFinancials.fixedPeriod > 0
                          ? ` Custos fixos (${currencyBRL(macroFinancials.fixedPeriod, report.sales.currency_id)}) são deduzidos uma única vez no Lucro Líquido Consolidado.`
                          : ''}
                      </p>
                    </div>
                  </div>

                  <div
                    tabIndex={0}
                    role="region"
                    aria-label="Comparativo consolidado por marketplace"
                    className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
                  >
                    <table className="min-w-[760px] w-full border-separate border-spacing-0 text-left text-xs">
                      <caption className="sr-only">
                        Resumo financeiro e operacional por canal somado no período filtrado
                      </caption>
                      <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                        <tr>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 font-bold dark:border-chumbo-800">
                            Canal
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Participação
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Visitas
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Pedidos / Un.
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Faturamento Bruto
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Taxas + Frete
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Repasse Líq.
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Custo Prod.
                          </th>
                          <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                            Contribuição
                          </th>
                        </tr>
                      </thead>
                      <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                        {channelBreakdown.map((ch) => {
                          const barCls =
                            ch.marketplace === 'mercadolivre'
                              ? 'bg-amber-400'
                              : ch.marketplace === 'amazon'
                                ? 'bg-sky-500'
                                : 'bg-orange-500';
                          return (
                            <tr key={ch.marketplace} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                              <th scope="row" className="px-3 py-2.5 font-bold text-slate-900 dark:text-white">
                                <div className="flex items-center gap-2">
                                  <span
                                    className={`inline-flex rounded-md px-1.5 py-0.5 text-[10px] font-extrabold ${channelBadgeCls(ch.marketplace)}`}
                                  >
                                    {channelShortLabel(ch.marketplace)}
                                  </span>
                                  <span>{ch.label}</span>
                                </div>
                                <div className="mt-0.5 text-[10px] font-normal text-slate-400">
                                  {ch.nickname} · {ch.activeItems} ativos
                                </div>
                              </th>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums">
                                <div className="font-bold text-slate-800 dark:text-slate-200">
                                  {ch.revenueSharePct.toFixed(1)}%
                                </div>
                                <div className="mt-1 ml-auto h-1.5 w-20 overflow-hidden rounded-full bg-slate-100 dark:bg-chumbo-800">
                                  <div
                                    className={`h-full rounded-full ${barCls}`}
                                    style={{ width: `${Math.min(100, Math.max(0, ch.revenueSharePct))}%` }}
                                  />
                                </div>
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-slate-700 dark:text-slate-300">
                                {numberBR(ch.visits)}
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums">
                                <div className="font-bold text-slate-900 dark:text-white">{numberBR(ch.paidOrders)} ped.</div>
                                <div className="text-[10px] text-slate-400">{numberBR(ch.unitsSold)} un.</div>
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums font-bold text-slate-900 dark:text-white">
                                {currencyBRL(ch.grossRevenue, report.sales.currency_id)}
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums font-semibold text-amber-700 dark:text-amber-300">
                                {ch.marketplaceCosts > 0
                                  ? `-${currencyBRL(ch.marketplaceCosts, report.sales.currency_id)}`
                                  : currencyBRL(0, report.sales.currency_id)}
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums font-bold text-cyan-700 dark:text-laser-400">
                                {currencyBRL(ch.netRevenue, report.sales.currency_id)}
                              </td>
                              <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-slate-700 dark:text-slate-200">
                                {currencyBRL(ch.productCost, report.sales.currency_id)}
                              </td>
                              <td
                                className={`whitespace-nowrap px-3 py-2.5 text-right tabular-nums font-extrabold ${
                                  ch.contributionProfit < 0
                                    ? 'text-rose-600 dark:text-rose-400'
                                    : 'text-emerald-700 dark:text-emerald-400'
                                }`}
                              >
                                {currencyBRL(ch.contributionProfit, report.sales.currency_id)}
                              </td>
                            </tr>
                          );
                        })}
                      </tbody>
                      <tfoot className="bg-slate-100 text-[11px] font-extrabold text-slate-900 dark:bg-chumbo-950 dark:text-white">
                        <tr>
                          <td className="border-t border-slate-300 px-3 py-2.5 dark:border-chumbo-700">
                            Total Consolidado ({channelBreakdown.length} {channelBreakdown.length === 1 ? 'canal' : 'canais'})
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                            100%
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                            {numberBR(report.traffic.total_visits)}
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                            {numberBR(report.sales.paid_orders)} ped. · {numberBR(report.sales.units_sold)} un.
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                            {currencyBRL(macroFinancials.gross, report.sales.currency_id)}
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums text-amber-700 dark:border-chumbo-700 dark:text-amber-300">
                            {macroFinancials.mpCosts > 0
                              ? `-${currencyBRL(macroFinancials.mpCosts, report.sales.currency_id)}`
                              : currencyBRL(0, report.sales.currency_id)}
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums text-cyan-700 dark:border-chumbo-700 dark:text-laser-400">
                            {currencyBRL(macroFinancials.netRev, report.sales.currency_id)}
                          </td>
                          <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                            {currencyBRL(macroFinancials.prodCost, report.sales.currency_id)}
                          </td>
                          <td
                            className={`border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700 ${
                              macroFinancials.netProfit < 0
                                ? 'text-rose-600 dark:text-rose-400'
                                : 'text-emerald-700 dark:text-emerald-400'
                            }`}
                          >
                            {currencyBRL(macroFinancials.netRev - macroFinancials.prodCost - macroFinancials.adsCost, report.sales.currency_id)}
                          </td>
                        </tr>
                      </tfoot>
                    </table>
                  </div>
                </section>
              )}

              {/* Daily Visits Interactive Bar Chart */}
              <DailyVisitsChartCard traffic={report.traffic} periodDays={report.period_days} />

              {/* Official Monthly Billing Statement (DRE) */}
              <BillingSummarySection billing={report.billing_summary} currency={report.sales.currency_id} />
            </div>
          )}

          {/* TAB 2: DESEMPENHO POR ANÚNCIO */}
          {activeTab === 'listings' && (
            <div role="tabpanel" aria-labelledby={`${uid}-tab-listings`} className="space-y-6">
              {/* Top Performers / All Analyzed Items Paginated Financial Table */}
              {((report.items && report.items.length > 0) ||
                (report.top_performers && report.top_performers.length > 0)) ? (
                <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="mb-3 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
                <div>
                  <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                    Desempenho Financeiro por Anúncio no Período ({rankedItems.length})
                  </h3>
                  <p className="text-[11px] text-slate-500 dark:text-slate-400">
                    Vendidos, conversão, receita bruta (com taxas ML embutidas), taxas + frete do vendedor, repasse
                    líquido, custo de produção e lucro líquido. Deslize horizontalmente para ver todas as colunas.
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <div className="relative flex items-center">
                    <ArrowUpDown
                      className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-slate-400"
                      aria-hidden="true"
                    />
                    <select
                      value={perfSort}
                      onChange={(e) => {
                        setPerfSort(e.target.value as PerformanceSort);
                        setPerfPage(1);
                      }}
                      aria-label="Ordenar anúncios por"
                      className="rounded-xl border border-slate-300 bg-white py-1.5 pl-8 pr-3 text-xs font-semibold text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                    >
                      <option value="revenue">Ordenar: Receita bruta</option>
                      <option value="profit">Ordenar: Lucro líquido</option>
                      <option value="units">Ordenar: Mais vendidos</option>
                      <option value="visits">Ordenar: Mais visitas</option>
                      <option value="conversion">Ordenar: Maior conversão</option>
                      <option value="historic">Ordenar: Histórico total</option>
                      <option value="rating">Ordenar: Melhor avaliação (★)</option>
                    </select>
                  </div>
                  <div className="relative w-full sm:w-56">
                    <Search
                      className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
                      aria-hidden="true"
                    />
                    <input
                      type="search"
                      value={perfSearch}
                      onChange={(e) => {
                        setPerfSearch(e.target.value);
                        setPerfPage(1);
                      }}
                      placeholder="Filtrar por título, código, SKU ou canal..."
                      aria-label="Filtrar anúncios por título, código ou SKU"
                      className="w-full rounded-xl border border-slate-300 bg-white py-1.5 pl-8 pr-3 text-xs text-slate-900 placeholder:text-slate-400 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                    />
                  </div>
                </div>
              </div>

              {report.sales.paid_orders === 0 && report.seller.sales_completed > 0 && (
                <div className="mb-3 rounded-xl border border-amber-300/70 bg-amber-50/70 px-3 py-2 text-[11px] text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
                  A conta possui <strong>{report.seller.sales_completed} vendas</strong> registradas na janela de
                  reputação, mas o Mercado Livre não retornou pedidos no período (confira os avisos no topo — se houver{' '}
                  <code>HTTP 403 PolicyAgent</code>, habilite a permissão de <strong>Vendas e Envios</strong> no
                  DevCenter e reconecte o OAuth).
                </div>
              )}

              <div
                tabIndex={0}
                role="region"
                aria-label="Desempenho financeiro dos anúncios no período"
                className="max-h-[560px] overflow-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
              >
                <table className="min-w-[1060px] w-full border-separate border-spacing-0 text-left text-xs">
                  <caption className="sr-only">
                    Anúncios com vendas, conversão, receita bruta, taxas do marketplace, repasse líquido, custo de
                    produção e lucro líquido no período
                  </caption>
                  <thead className="sticky top-0 z-20 bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                    <tr>
                      <th
                        scope="col"
                        className="border-b border-slate-200 bg-slate-50 px-3 py-2.5 font-bold sm:sticky sm:left-0 sm:z-30 sm:border-r dark:border-chumbo-800 dark:bg-chumbo-950"
                      >
                        Anúncio
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                        Preço
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                        Visitas
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                        Vendidos
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                        Conv.
                      </th>
                      <th
                        scope="col"
                        title="Valor bruto vendido no período com as taxas do marketplace embutidas no preço"
                        className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800"
                      >
                        Receita Bruta
                      </th>
                      <th
                        scope="col"
                        title="Comissão de venda (sale_fee) + frete pago pelo vendedor + descontos do vendedor"
                        className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800"
                      >
                        Taxas + Frete {reportChannelShort}
                      </th>
                      <th
                        scope="col"
                        title="Receita líquida após descontar comissão, frete do vendedor e descontos do marketplace"
                        className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800"
                      >
                        Repasse Líq. {reportChannelShort}
                      </th>
                      <th
                        scope="col"
                        title="Custo de produção 3D vinculado ao produto no catálogo AZ3D"
                        className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800"
                      >
                        Custo Prod.
                      </th>
                      <th
                        scope="col"
                        title="Repasse líquido do marketplace menos o custo de produção cadastrado no AZ3D"
                        className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800"
                      >
                        Lucro Líquido
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                    {pagedRankedItems.length === 0 ? (
                      <tr>
                        <td colSpan={10} className="px-3 py-6 text-center text-xs text-slate-500 dark:text-slate-400">
                          Nenhum anúncio encontrado para o filtro informado.
                        </td>
                      </tr>
                    ) : (
                      pagedRankedItems.map((item) => {
                        const mpCosts = itemMarketplaceCosts(item);
                        const netRev = itemNetRevenue(item);
                        const netProfit = itemNetProfit(item);
                        const mpPct = item.period_revenue > 0 ? (mpCosts * 100) / item.period_revenue : 0;
                        const marginPct =
                          item.profit_margin_pct ??
                          (item.period_revenue > 0 ? (netProfit * 100) / item.period_revenue : 0);

                        return (
                          <tr
                            key={`${item.marketplace || report.marketplace}-${item.id}`}
                            className="group hover:bg-slate-50/80 dark:hover:bg-chumbo-800/40"
                          >
                            <td className="max-w-[260px] sm:max-w-[300px] bg-white px-3 py-2 font-semibold text-slate-900 group-hover:bg-slate-50 sm:sticky sm:left-0 sm:z-10 sm:border-r sm:border-slate-200 dark:bg-chumbo-900 dark:text-white dark:group-hover:bg-chumbo-800 dark:sm:border-chumbo-800">
                              {item.permalink ? (
                                <a
                                  href={item.permalink}
                                  target="_blank"
                                  rel="noopener noreferrer"
                                  title={item.title}
                                  className="flex w-full min-w-0 items-center gap-1 hover:text-cyan-700 hover:underline dark:hover:text-laser-400"
                                >
                                  <span className="truncate">{item.title}</span>
                                  <ExternalLink className="h-3 w-3 shrink-0" aria-hidden="true" />
                                </a>
                              ) : (
                                <div className="truncate" title={item.title}>
                                  {item.title}
                                </div>
                              )}
                              <div className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-[10px] text-slate-400">
                                {report.marketplace === 'all' && item.marketplace && (
                                  <span
                                    className={`rounded px-1 py-0.2 font-sans text-[9px] font-extrabold ${channelBadgeCls(item.marketplace)}`}
                                  >
                                    {channelShortLabel(item.marketplace)}
                                  </span>
                                )}
                                <span>{item.id}</span>
                                {item.seller_sku && <span className="truncate">· SKU {item.seller_sku}</span>}
                                {(item.review_count || 0) > 0 && (
                                  <span
                                    className="inline-flex items-center gap-0.5 rounded bg-amber-100/80 px-1 py-0.2 font-sans font-bold text-amber-800 dark:bg-amber-500/20 dark:text-amber-300"
                                    title={`Nota média ${(item.review_average || 0).toFixed(2)} em ${item.review_count} avaliações`}
                                  >
                                    <Star className="h-2.5 w-2.5 fill-amber-400 text-amber-500" aria-hidden="true" />
                                    {(item.review_average || 0).toFixed(1)} ({item.review_count})
                                  </span>
                                )}
                                {(item.promo_discount_pct || 0) > 0 && (
                                  <span className="rounded bg-emerald-100 px-1 py-0.2 font-sans font-bold text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300">
                                    -{item.promo_discount_pct?.toFixed(0)}% OFF
                                  </span>
                                )}
                                {(item.ad_spend || 0) > 0 && (
                                  <span
                                    className="rounded bg-violet-100 px-1 py-0.2 font-sans font-bold text-violet-800 dark:bg-violet-500/20 dark:text-violet-300"
                                    title={`Product Ads: Gasto ${currencyBRL(item.ad_spend || 0, item.currency_id)} | Receita ${currencyBRL(item.ad_revenue || 0, item.currency_id)} | ACOS ${(item.ad_acos || 0).toFixed(1)}%`}
                                  >
                                    Ads {currencyBRL(item.ad_spend || 0, item.currency_id)}
                                  </span>
                                )}
                              </div>
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                              {(item.promo_discount_pct || 0) > 0 ? (
                                <div>
                                  <div className="text-[10px] text-slate-400 line-through">
                                    {currencyBRL(item.regular_price || item.price, item.currency_id)}
                                  </div>
                                  <div className="font-bold text-emerald-700 dark:text-emerald-400">
                                    {currencyBRL(item.promo_price || item.price, item.currency_id)}
                                  </div>
                                </div>
                              ) : (
                                <div>{currencyBRL(item.price, item.currency_id)}</div>
                              )}
                              {(item.estimated_unit_fee || 0) > 0 && (
                                <div
                                  className="text-[10px] text-slate-400"
                                  title={`Tarifa oficial ML estimada: ${currencyBRL(item.estimated_unit_fee || 0, item.currency_id)} (${(item.estimated_fee_pct || 0).toFixed(1)}%) → Líq. unitário: ${currencyBRL(item.estimated_unit_net || 0, item.currency_id)}`}
                                >
                                  Tar. est. {currencyBRL(item.estimated_unit_fee || 0, item.currency_id)}
                                </div>
                              )}
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                              {numberBR(item.period_visits)}
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                              <div className="font-bold text-slate-900 dark:text-white">
                                {numberBR(item.period_units)} un.
                              </div>
                              <div className="text-[10px] text-slate-400">
                                {item.period_orders > 0 ? `${item.period_orders} ped.` : '0 ped.'}
                                {item.sold_quantity > 0 ? ` · hist. ${numberBR(item.sold_quantity)}` : ''}
                              </div>
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-semibold">
                              {item.conversion_rate_pct.toFixed(2)}%
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-bold text-slate-900 dark:text-white">
                              {currencyBRL(item.period_revenue, item.currency_id)}
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                              <div className="font-semibold text-amber-700 dark:text-amber-300">
                                {mpCosts > 0 ? `-${currencyBRL(mpCosts, item.currency_id)}` : currencyBRL(0, item.currency_id)}
                              </div>
                              {mpCosts > 0 && (
                                <div
                                  className="text-[10px] text-slate-400"
                                  title={`Comissão: ${currencyBRL(item.period_sale_fees || 0, item.currency_id)} | Frete vendedor: ${currencyBRL(item.period_shipping_cost || 0, item.currency_id)} | Descontos: ${currencyBRL(item.period_discounts || 0, item.currency_id)}`}
                                >
                                  {mpPct.toFixed(1)}%
                                  {(item.period_shipping_cost || 0) > 0
                                    ? ` · fr. ${currencyBRL(item.period_shipping_cost || 0, item.currency_id)}`
                                    : ''}
                                </div>
                              )}
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-bold text-cyan-700 dark:text-laser-400">
                              {currencyBRL(netRev, item.currency_id)}
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                              {item.has_product_cost ? (
                                <div className="flex flex-col items-end gap-0.5">
                                  <div className="font-semibold text-slate-700 dark:text-slate-200">
                                    {currencyBRL(item.period_product_cost || 0, item.currency_id)}
                                  </div>
                                  <div className="flex items-center gap-1.5 text-[10px] text-slate-400">
                                    <span>{currencyBRL(item.unit_cost || 0, item.currency_id)}/un.</span>
                                    <button
                                      type="button"
                                      onClick={() =>
                                        setCostModalTarget({
                                          item,
                                          marketplace: resolveListingChannel(item),
                                        })
                                      }
                                      className="font-sans font-bold text-cyan-700 hover:underline dark:text-laser-400"
                                      title="Atualizar .3MF, kWh ou embalagem deste anúncio"
                                    >
                                      Editar
                                    </button>
                                  </div>
                                </div>
                              ) : (
                                <button
                                  type="button"
                                  onClick={() =>
                                    setCostModalTarget({
                                      item,
                                      marketplace: resolveListingChannel(item),
                                    })
                                  }
                                  className="inline-flex items-center gap-1 rounded-lg border border-cyan-300 bg-cyan-50 px-2 py-1 text-[10px] font-bold text-cyan-800 transition hover:bg-cyan-100 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300 dark:hover:bg-laser-500/20"
                                  title="Anexar arquivo .3MF e configurar kWh + embalagem para calcular o lucro líquido real"
                                >
                                  <FileUp className="h-3 w-3" aria-hidden="true" />
                                  <span>Anexar .3MF</span>
                                </button>
                              )}
                            </td>
                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                              <div
                                className={`font-extrabold ${
                                  netProfit < 0
                                    ? 'text-rose-600 dark:text-rose-400'
                                    : netProfit > 0
                                      ? 'text-emerald-700 dark:text-emerald-400'
                                      : 'text-slate-500 dark:text-slate-400'
                                }`}
                              >
                                {currencyBRL(netProfit, item.currency_id)}
                              </div>
                              {item.period_revenue > 0 && (
                                <div className="text-[10px] text-slate-400">
                                  {marginPct.toFixed(1)}%
                                  {!item.has_product_cost ? ' · s/ custo' : ''}
                                </div>
                              )}
                            </td>
                          </tr>
                        );
                      })
                    )}
                  </tbody>
                  {rankedItems.length > 0 && (
                    <tfoot className="sticky bottom-0 z-10 bg-slate-100 text-[11px] font-extrabold text-slate-900 dark:bg-chumbo-950 dark:text-white">
                      <tr>
                        <td className="border-t border-slate-300 bg-slate-100 px-3 py-2.5 sm:sticky sm:left-0 sm:z-20 sm:border-r dark:border-chumbo-700 dark:bg-chumbo-950">
                          Total filtrado ({rankedItems.length} anúncios)
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right text-slate-400 dark:border-chumbo-700">
                          —
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                          {numberBR(rankedTotals.visits)}
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                          {numberBR(rankedTotals.units)} un.
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                          {rankedTotals.convPct.toFixed(2)}%
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                          {currencyBRL(rankedTotals.gross, report.sales.currency_id)}
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums text-amber-700 dark:border-chumbo-700 dark:text-amber-300">
                          {rankedTotals.mpCosts > 0
                            ? `-${currencyBRL(rankedTotals.mpCosts, report.sales.currency_id)}`
                            : currencyBRL(0, report.sales.currency_id)}
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums text-cyan-700 dark:border-chumbo-700 dark:text-laser-400">
                          {currencyBRL(rankedTotals.netRev, report.sales.currency_id)}
                        </td>
                        <td className="border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700">
                          {currencyBRL(rankedTotals.prodCost, report.sales.currency_id)}
                        </td>
                        <td
                          className={`border-t border-slate-300 px-3 py-2.5 text-right tabular-nums dark:border-chumbo-700 ${
                            rankedTotals.netProfit < 0
                              ? 'text-rose-600 dark:text-rose-400'
                              : 'text-emerald-700 dark:text-emerald-400'
                          }`}
                        >
                          {currencyBRL(rankedTotals.netProfit, report.sales.currency_id)}
                          {rankedTotals.gross > 0 ? ` (${rankedTotals.marginPct.toFixed(1)}%)` : ''}
                        </td>
                      </tr>
                    </tfoot>
                  )}
                </table>
              </div>

              <TablePagination
                label="Paginação de desempenho dos anúncios"
                currentPage={perfPage}
                pageSize={perfPageSize}
                totalItems={rankedItems.length}
                onPageChange={setPerfPage}
                onPageSizeChange={(size) => {
                  setPerfPageSize(size);
                  setPerfPage(1);
                }}
              />
            </section>
              ) : (
                <div className="rounded-2xl border border-dashed border-slate-300 bg-white/70 p-8 text-center text-xs text-slate-500 dark:border-chumbo-800 dark:bg-chumbo-900/30 dark:text-slate-400">
                  Nenhum anúncio analisado encontrado neste relatório.
                </div>
              )}
            </div>
          )}

          {/* TAB 3: PUBLICIDADE (ADS) & PROMOÇÕES */}
          {activeTab === 'ads_promos' && (
            <div role="tabpanel" aria-labelledby={`${uid}-tab-ads_promos`}>
              <AdsAndPromotionsSection
                advertising={report.advertising}
                promotions={report.promotions}
                items={report.items}
                tacosPct={macroFinancials?.tacosPct || 0}
                currency={report.sales.currency_id}
              />
            </div>
          )}

          {/* TAB 4: ATENDIMENTO, PÓS-VENDA & AVALIAÇÕES */}
          {activeTab === 'post_sale' && (
            <div role="tabpanel" aria-labelledby={`${uid}-tab-post_sale`}>
              <PostSaleAndReviewsSection
                questions={report.questions}
                postSale={report.post_sale}
              />
            </div>
          )}

          {/* TAB 6: ATENÇÃO & PLANO DE AÇÃO */}
          {activeTab === 'action_plan' && (
            <div role="tabpanel" aria-labelledby={`${uid}-tab-action_plan`} className="space-y-6">
              {/* Prioritized Improvement Recommendations */}
              {report.recommendations && report.recommendations.length > 0 && (
                <section className="space-y-3 rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
                  <div className="flex items-center gap-2">
                    <Sparkles className="h-5 w-5 text-cyan-600 dark:text-laser-400" />
                    <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                      Plano de Melhorias Priorizado ({report.recommendations.length})
                    </h3>
                  </div>
                  <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                    {report.recommendations.map((rec: HubImprovementRecommendation, idx: number) => {
                      const style = PRIORITY_STYLES[rec.priority] || PRIORITY_STYLES.media;
                      return (
                        <article key={idx} className={`rounded-xl border p-4 text-xs ${style.cls}`}>
                          <div className="flex items-center justify-between gap-2">
                            <span className="rounded-full bg-black/10 px-2 py-0.5 text-[10px] font-black dark:bg-white/10">
                              {style.label} · {rec.category}
                            </span>
                          </div>
                          <h4 className="mt-2 text-xs font-extrabold">{rec.title}</h4>
                          <p className="mt-1 opacity-90">{rec.evidence}</p>
                          <p className="mt-1 font-semibold opacity-90">Impacto: {rec.impact}</p>
                          {rec.action_steps && rec.action_steps.length > 0 && (
                            <ul className="mt-2 list-disc space-y-0.5 pl-4 opacity-90">
                              {rec.action_steps.map((step, sIdx) => (
                                <li key={sIdx}>{step}</li>
                              ))}
                            </ul>
                          )}
                        </article>
                      );
                    })}
                  </div>
                </section>
              )}

              {/* Needs Attention Paginated Table */}
              {((report.needs_attention && report.needs_attention.length > 0) ||
                (report.items && report.items.some((it) => (it.attention_reasons || []).length > 0))) && (
                <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="mb-3 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
                <div className="flex items-center gap-2">
                  <AlertCircle className="h-4 w-4 text-rose-600 dark:text-rose-400" aria-hidden="true" />
                  <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                    Anúncios que Precisam de Atenção ({attentionItems.length})
                  </h3>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <div className="flex flex-wrap gap-1" role="group" aria-label="Filtrar por tipo de alerta">
                    {(
                      [
                        { id: 'all', label: 'Todos' },
                        { id: 'stock', label: 'Estoque' },
                        { id: 'photos', label: 'Fotos' },
                        { id: 'gtin', label: 'GTIN/EAN' },
                        { id: 'exposure', label: 'Conversão/Exposição' },
                      ] as const
                    ).map((chip) => (
                      <button
                        key={chip.id}
                        type="button"
                        aria-pressed={attnFilter === chip.id}
                        onClick={() => {
                          setAttnFilter(chip.id);
                          setAttnPage(1);
                        }}
                        className={`rounded-lg border px-2.5 py-1 text-[11px] font-bold transition ${
                          attnFilter === chip.id
                            ? 'border-cyan-600 bg-cyan-600 text-white dark:border-laser-400 dark:bg-laser-400 dark:text-chumbo-950'
                            : 'border-slate-200 bg-slate-50 text-slate-600 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-300 dark:hover:bg-chumbo-800'
                        }`}
                      >
                        {chip.label}
                      </button>
                    ))}
                  </div>

                  <div className="relative w-full sm:w-56">
                    <Search
                      className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
                      aria-hidden="true"
                    />
                    <input
                      type="search"
                      value={attnSearch}
                      onChange={(e) => {
                        setAttnSearch(e.target.value);
                        setAttnPage(1);
                      }}
                      placeholder="Buscar anúncio..."
                      aria-label="Buscar anúncios que precisam de atenção"
                      className="w-full rounded-xl border border-slate-300 bg-white py-1.5 pl-8 pr-3 text-xs text-slate-900 placeholder:text-slate-400 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                    />
                  </div>
                </div>
              </div>

              <div
                tabIndex={0}
                role="region"
                aria-label="Anúncios que precisam de atenção"
                className="max-h-[540px] overflow-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
              >
                <table className="min-w-full border-separate border-spacing-0 text-left text-xs">
                  <caption className="sr-only">Anúncios com alertas de qualidade, estoque ou conversão</caption>
                  <thead className="sticky top-0 z-10 bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                    <tr>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Anúncio
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Estoque
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Fotos
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Pontos de Atenção
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                    {pagedAttentionItems.length === 0 ? (
                      <tr>
                        <td colSpan={4} className="px-3 py-6 text-center text-xs text-slate-500 dark:text-slate-400">
                          Nenhum anúncio encontrado com os filtros atuais.
                        </td>
                      </tr>
                    ) : (
                      pagedAttentionItems.map((item) => (
                        <tr
                          key={`${item.marketplace || report.marketplace}-${item.id}`}
                          className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40"
                        >
                          <td className="max-w-[260px] sm:max-w-sm px-3 py-2 font-semibold text-slate-900 dark:text-white">
                            {item.permalink ? (
                              <a
                                href={item.permalink}
                                target="_blank"
                                rel="noopener noreferrer"
                                title={item.title}
                                className="flex w-full min-w-0 items-center gap-1 hover:text-cyan-700 hover:underline dark:hover:text-laser-400"
                              >
                                <span className="truncate">{item.title}</span>
                                <ExternalLink className="h-3 w-3 shrink-0" aria-hidden="true" />
                              </a>
                            ) : (
                              <div className="truncate" title={item.title}>
                                {item.title}
                              </div>
                            )}
                            <div className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-[10px] text-slate-400">
                              {report.marketplace === 'all' && item.marketplace && (
                                <span
                                  className={`rounded px-1 py-0.2 font-sans text-[9px] font-extrabold ${channelBadgeCls(item.marketplace)}`}
                                >
                                  {channelShortLabel(item.marketplace)}
                                </span>
                              )}
                              <span>{item.id}</span>
                            </div>
                          </td>
                          <td className="whitespace-nowrap px-3 py-2">{item.available_quantity}</td>
                          <td className="whitespace-nowrap px-3 py-2">{item.picture_count}</td>
                          <td className="px-3 py-2">
                            <div className="flex flex-wrap gap-1">
                              {(item.attention_reasons || []).map((reason, rIdx) => (
                                <span
                                  key={rIdx}
                                  className="rounded-full bg-rose-100 px-2 py-0.5 text-[10px] font-bold text-rose-800 dark:bg-rose-500/20 dark:text-rose-200"
                                >
                                  {reason}
                                </span>
                              ))}
                            </div>
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>

              <TablePagination
                label="Paginação de anúncios que precisam de atenção"
                currentPage={attnPage}
                pageSize={attnPageSize}
                totalItems={attentionItems.length}
                onPageChange={setAttnPage}
                onPageSizeChange={(size) => {
                  setAttnPageSize(size);
                  setAttnPage(1);
                }}
              />
            </section>
              )}
            </div>
          )}
        </div>
      )}

      <ListingCostModal
        item={costModalTarget?.item || null}
        marketplace={costModalTarget?.marketplace || 'mercadolivre'}
        tenantId={tenantId}
        currency={report?.sales.currency_id || 'BRL'}
        onClose={() => setCostModalTarget(null)}
        onSaved={handleListingCostSaved}
      />

      <FixedCostsModal
        open={fixedCostsOpen}
        tenantId={tenantId}
        onClose={() => setFixedCostsOpen(false)}
        onChanged={() => {
          onMessage({
            type: 'success',
            text: 'Custos fixos atualizados! Clique em "Gerar Diagnóstico" para recalcular o rateio do período.',
          });
        }}
      />
    </div>
  );
};
