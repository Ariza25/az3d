import React, { useId, useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  Award,
  BarChart3,
  Download,
  ExternalLink,
  Eye,
  FileText,
  MessageCircleQuestion,
  Package,
  RefreshCw,
  ShoppingBag,
  Sparkles,
  TrendingUp,
} from 'lucide-react';
import { HubImprovementRecommendation, HubStoreMetricsReport } from '../../../../types';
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

          {/* Top Performers Table */}
          {report.top_performers && report.top_performers.length > 0 && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <h3 className="mb-3 text-sm font-extrabold text-slate-900 dark:text-white">
                Top Anúncios no Período ({report.top_performers.length})
              </h3>
              <div
                tabIndex={0}
                role="region"
                aria-label="Top anúncios no período"
                className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
              >
                <table className="min-w-full border-separate border-spacing-0 text-left text-xs">
                  <caption className="sr-only">Anúncios com melhor faturamento e conversão</caption>
                  <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                    <tr>
                      <th scope="col" className="px-3 py-2 font-bold">Anúncio</th>
                      <th scope="col" className="px-3 py-2 font-bold">Preço</th>
                      <th scope="col" className="px-3 py-2 font-bold">Visitas</th>
                      <th scope="col" className="px-3 py-2 font-bold">Pedidos</th>
                      <th scope="col" className="px-3 py-2 font-bold">Conv.</th>
                      <th scope="col" className="px-3 py-2 font-bold">Receita</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                    {report.top_performers.map((item) => (
                      <tr key={item.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                        <td className="max-w-xs px-3 py-2 font-semibold text-slate-900 dark:text-white">
                          {item.permalink ? (
                            <a
                              href={item.permalink}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="inline-flex items-center gap-1 hover:text-cyan-700 hover:underline dark:hover:text-laser-400"
                            >
                              <span className="truncate">{item.title}</span>
                              <ExternalLink className="h-3 w-3 shrink-0" />
                            </a>
                          ) : (
                            <span className="truncate">{item.title}</span>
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
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}

          {/* Needs Attention Table */}
          {report.needs_attention && report.needs_attention.length > 0 && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <div className="mb-3 flex items-center gap-2">
                <AlertCircle className="h-4 w-4 text-rose-600 dark:text-rose-400" />
                <h3 className="text-sm font-extrabold text-slate-900 dark:text-white">
                  Anúncios que Precisam de Atenção ({report.needs_attention.length})
                </h3>
              </div>
              <div
                tabIndex={0}
                role="region"
                aria-label="Anúncios que precisam de atenção"
                className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
              >
                <table className="min-w-full border-separate border-spacing-0 text-left text-xs">
                  <caption className="sr-only">Anúncios com alertas de qualidade, estoque ou conversão</caption>
                  <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                    <tr>
                      <th scope="col" className="px-3 py-2 font-bold">Anúncio</th>
                      <th scope="col" className="px-3 py-2 font-bold">Estoque</th>
                      <th scope="col" className="px-3 py-2 font-bold">Fotos</th>
                      <th scope="col" className="px-3 py-2 font-bold">Pontos de Atenção</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                    {report.needs_attention.map((item) => (
                      <tr key={item.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                        <td className="max-w-xs px-3 py-2 font-semibold text-slate-900 dark:text-white">
                          <div className="truncate">{item.title}</div>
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
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          )}
        </div>
      )}
    </div>
  );
};
