import React, { useEffect, useId, useMemo, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  Award,
  BarChart3,
  ChevronLeft,
  ChevronRight,
  Download,
  ExternalLink,
  Eye,
  FileText,
  MessageCircleQuestion,
  Package,
  RefreshCw,
  Search,
  ShoppingBag,
  Sparkles,
  TrendingUp,
} from 'lucide-react';
import { HubImprovementRecommendation, HubListingMetric, HubStoreMetricsReport } from '../../../../types';
import { api } from '../../../../services/api';

interface MarketplaceReportsPanelProps {
  tenantId?: number;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

const currencyBRL = (val: number, currency = 'BRL') =>
  new Intl.NumberFormat('pt-BR', { style: 'currency', currency: currency || 'BRL' }).format(val || 0);

const numberBR = (val: number) => new Intl.NumberFormat('pt-BR').format(val || 0);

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
  const [marketplace, setMarketplace] = useState<'mercadolivre' | 'shopee'>('mercadolivre');
  const [days, setDays] = useState(30);
  const [maxItems, setMaxItems] = useState(50);

  const [report, setReport] = useState<HubStoreMetricsReport | null>(null);
  const [busy, setBusy] = useState<'overview' | 'download_pdf' | 'preview_pdf' | null>(null);

  // Pagination & filtering state for both listing tables
  const [perfSearch, setPerfSearch] = useState('');
  const [perfPage, setPerfPage] = useState(1);
  const [perfPageSize, setPerfPageSize] = useState<number>(10);

  const [attnSearch, setAttnSearch] = useState('');
  const [attnFilter, setAttnFilter] = useState<AttentionFilter>('all');
  const [attnPage, setAttnPage] = useState(1);
  const [attnPageSize, setAttnPageSize] = useState<number>(10);

  useEffect(() => {
    setPerfPage(1);
    setAttnPage(1);
  }, [report]);

  const rankedItems = useMemo<HubListingMetric[]>(() => {
    if (!report) return [];
    const base = report.items && report.items.length > 0 ? [...report.items] : [...(report.top_performers || [])];
    base.sort((a, b) => {
      if (b.period_revenue !== a.period_revenue) return b.period_revenue - a.period_revenue;
      if (b.period_orders !== a.period_orders) return b.period_orders - a.period_orders;
      if (b.period_visits !== a.period_visits) return b.period_visits - a.period_visits;
      return b.sold_quantity - a.sold_quantity;
    });
    const q = perfSearch.trim().toLowerCase();
    if (!q) return base;
    return base.filter(
      (item) => item.title.toLowerCase().includes(q) || item.id.toLowerCase().includes(q)
    );
  }, [report, perfSearch]);

  const attentionItems = useMemo<HubListingMetric[]>(() => {
    if (!report) return [];
    const ordered: HubListingMetric[] = [];
    const seen = new Set<string>();
    for (const item of report.needs_attention || []) {
      ordered.push(item);
      seen.add(item.id);
    }
    for (const item of report.items || []) {
      if (!seen.has(item.id) && item.attention_reasons && item.attention_reasons.length > 0) {
        ordered.push(item);
        seen.add(item.id);
      }
    }
    const q = attnSearch.trim().toLowerCase();
    return ordered.filter((item) => {
      if (q && !item.title.toLowerCase().includes(q) && !item.id.toLowerCase().includes(q)) {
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

  const handleLoadOverview = async () => {
    if (!tenantId) return;
    setBusy('overview');
    try {
      const data = await api.getHubStoreMetrics(marketplace, days, maxItems, tenantId);
      setReport(data);
      onMessage({
        type: 'success',
        text: `Diagnóstico ${marketplace === 'mercadolivre' ? 'Mercado Livre' : 'Shopee'} atualizado (${data.catalog.analyzed_items} anúncios analisados).`,
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao coletar métricas da loja.' });
    } finally {
      setBusy(null);
    }
  };

  const handleExportPDF = async (inline: boolean) => {
    if (!tenantId) return;
    setBusy(inline ? 'preview_pdf' : 'download_pdf');
    try {
      const hasMatchingSnapshot =
        report && report.marketplace === marketplace && report.period_days === days;
      const result = hasMatchingSnapshot
        ? await api.renderHubStoreMetricsPDFFromSnapshot(marketplace, report, inline, tenantId)
        : await api.downloadHubStoreMetricsPDF(marketplace, days, maxItems, inline, tenantId);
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

          <div className="flex flex-wrap items-center gap-2">
            {(
              [
                { id: 'mercadolivre', label: 'Mercado Livre' },
                { id: 'shopee', label: 'Shopee' },
              ] as const
            ).map((mp) => (
              <button
                key={mp.id}
                type="button"
                aria-pressed={marketplace === mp.id}
                onClick={() => setMarketplace(mp.id)}
                className={`rounded-xl border px-3.5 py-2 text-xs font-bold transition ${
                  marketplace === mp.id
                    ? 'border-cyan-600 bg-cyan-600 text-white shadow-sm dark:border-laser-400 dark:bg-laser-400 dark:text-chumbo-950'
                    : 'border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-slate-300'
                }`}
              >
                {mp.label}
              </button>
            ))}
          </div>
        </div>

        <div className="mt-4 flex flex-wrap items-end gap-3 border-t border-slate-100 pt-4 dark:border-chumbo-800">
          <div className="space-y-1">
            <label htmlFor={`${uid}-days`} className="block text-[11px] font-bold text-slate-600 dark:text-slate-400">
              Janela de análise
            </label>
            <select
              id={`${uid}-days`}
              value={days}
              onChange={(e) => setDays(Number(e.target.value))}
              className="rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-semibold text-slate-900 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
            >
              <option value={7}>Últimos 7 dias</option>
              <option value={15}>Últimos 15 dias</option>
              <option value={30}>Últimos 30 dias</option>
              <option value={60}>Últimos 60 dias</option>
              <option value={90}>Últimos 90 dias</option>
            </select>
          </div>

          <div className="space-y-1">
            <label htmlFor={`${uid}-max`} className="block text-[11px] font-bold text-slate-600 dark:text-slate-400">
              Anúncios detalhados
            </label>
            <select
              id={`${uid}-max`}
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
              type="button"
              onClick={() => void handleLoadOverview()}
              disabled={busy !== null}
              className="inline-flex items-center gap-2 rounded-xl bg-cyan-600 px-4 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-cyan-700 disabled:opacity-50 dark:bg-laser-400 dark:text-chumbo-950 dark:hover:bg-laser-300"
            >
              <RefreshCw className={`h-4 w-4 ${busy === 'overview' ? 'animate-spin' : ''}`} />
              {busy === 'overview' ? 'Coletando métricas...' : 'Gerar Diagnóstico'}
            </button>

            <button
              type="button"
              onClick={() => void handleExportPDF(false)}
              disabled={busy !== null}
              className="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-emerald-700 disabled:opacity-50"
            >
              <Download className="h-4 w-4" />
              {busy === 'download_pdf' ? 'Gerando PDF...' : 'Baixar PDF Executivo'}
            </button>

            <button
              type="button"
              onClick={() => void handleExportPDF(true)}
              disabled={busy !== null}
              className="inline-flex items-center gap-2 rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-xs font-bold text-slate-700 transition hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-800 dark:text-slate-200 dark:hover:bg-chumbo-700"
            >
              <Eye className="h-4 w-4" />
              {busy === 'preview_pdf' ? 'Abrindo...' : 'Visualizar PDF'}
            </button>
          </div>
        </div>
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

          {/* KPI Cards */}
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                <span>Faturamento ({report.period_days}d)</span>
                <ShoppingBag className="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
              </div>
              <p className="mt-2 text-xl font-black text-slate-900 dark:text-white">
                {currencyBRL(report.sales.gross_revenue, report.sales.currency_id)}
              </p>
              <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                {report.sales.paid_orders} pedidos pagos · Ticket médio{' '}
                {currencyBRL(report.sales.avg_ticket, report.sales.currency_id)}
              </p>
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                <span>Tráfego & Conversão</span>
                <TrendingUp className="h-4 w-4 text-cyan-600 dark:text-laser-400" />
              </div>
              <p className="mt-2 text-xl font-black text-slate-900 dark:text-white">
                {numberBR(report.traffic.total_visits)} visitas
              </p>
              <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                Média {report.traffic.avg_daily_visits.toFixed(1)}/dia · Conversão{' '}
                <strong>{report.sales.conversion_rate_pct.toFixed(2)}%</strong>
              </p>
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                <span>Perguntas & SLA</span>
                <MessageCircleQuestion className="h-4 w-4 text-amber-600 dark:text-amber-400" />
              </div>
              <p className="mt-2 text-xl font-black text-slate-900 dark:text-white">
                {report.questions.unanswered_count} pendentes
              </p>
              <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                Tempo médio resposta: {report.questions.avg_response_minutes.toFixed(0)} min
              </p>
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="flex items-center justify-between text-xs font-bold text-slate-500 dark:text-slate-400">
                <span>Saúde do Catálogo</span>
                <Package className="h-4 w-4 text-violet-600 dark:text-violet-400" />
              </div>
              <p className="mt-2 text-xl font-black text-slate-900 dark:text-white">
                {report.catalog.active_items} ativos / {report.catalog.total_items}
              </p>
              <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                Sem GTIN: {report.catalog.missing_gtin_count} · Poucas fotos: {report.catalog.low_picture_count} · Qualidade média:{' '}
                {report.catalog.avg_quality_score.toFixed(0)}
              </p>
            </div>
          </div>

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

          {/* Top Performers / All Analyzed Items Paginated Table */}
          {((report.items && report.items.length > 0) ||
            (report.top_performers && report.top_performers.length > 0)) && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="mb-3 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                    Desempenho dos Anúncios no Período ({rankedItems.length})
                  </h3>
                  <p className="text-[11px] text-slate-500 dark:text-slate-400">
                    Ordenado por receita, pedidos, visitas no período e histórico de vendas.
                  </p>
                </div>
                <div className="relative w-full sm:w-64">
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
                    placeholder="Filtrar por título ou MLB..."
                    aria-label="Filtrar anúncios por título ou código"
                    className="w-full rounded-xl border border-slate-300 bg-white py-1.5 pl-8 pr-3 text-xs text-slate-900 placeholder:text-slate-400 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
                  />
                </div>
              </div>

              <div
                tabIndex={0}
                role="region"
                aria-label="Desempenho dos anúncios no período"
                className="max-h-[540px] overflow-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
              >
                <table className="min-w-full border-separate border-spacing-0 text-left text-xs">
                  <caption className="sr-only">Anúncios ordenados por desempenho no período</caption>
                  <thead className="sticky top-0 z-10 bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                    <tr>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Anúncio
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Preço
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Visitas
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Pedidos
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Conv.
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Receita
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                    {pagedRankedItems.length === 0 ? (
                      <tr>
                        <td colSpan={6} className="px-3 py-6 text-center text-xs text-slate-500 dark:text-slate-400">
                          Nenhum anúncio encontrado para o filtro informado.
                        </td>
                      </tr>
                    ) : (
                      pagedRankedItems.map((item) => (
                        <tr key={item.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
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
                            <div className="font-mono text-[10px] text-slate-400">{item.id}</div>
                          </td>
                          <td className="whitespace-nowrap px-3 py-2">{currencyBRL(item.price, item.currency_id)}</td>
                          <td className="whitespace-nowrap px-3 py-2">{numberBR(item.period_visits)}</td>
                          <td className="whitespace-nowrap px-3 py-2">{item.period_orders}</td>
                          <td className="whitespace-nowrap px-3 py-2">{item.conversion_rate_pct.toFixed(2)}%</td>
                          <td className="whitespace-nowrap px-3 py-2 font-bold text-emerald-700 dark:text-emerald-400">
                            {currencyBRL(item.period_revenue, item.currency_id)}
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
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
                        <tr key={item.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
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
                            <div className="font-mono text-[10px] text-slate-400">{item.id}</div>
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
  );
};
