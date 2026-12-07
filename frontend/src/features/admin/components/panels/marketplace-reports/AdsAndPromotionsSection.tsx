import React from 'react';
import { ExternalLink, Megaphone, MousePointerClick, Percent, Sparkles, Tag, Target } from 'lucide-react';
import { HubAdvertisingMetrics, HubListingMetric, HubPromotionsMetrics } from '../../../../../types';

interface AdsAndPromotionsSectionProps {
  advertising?: HubAdvertisingMetrics;
  promotions?: HubPromotionsMetrics;
  items?: HubListingMetric[];
  tacosPct?: number;
  currency?: string;
}

const currencyBRL = (val: number, currency = 'BRL') =>
  new Intl.NumberFormat('pt-BR', { style: 'currency', currency: currency || 'BRL' }).format(val || 0);

const numberBR = (val: number) => new Intl.NumberFormat('pt-BR').format(val || 0);

const formatDateShort = (iso?: string) => {
  if (!iso || iso.length < 10) return '—';
  return `${iso.slice(8, 10)}/${iso.slice(5, 7)}/${iso.slice(0, 4)}`;
};

const PROMO_STATUS_LABELS: Record<string, { label: string; cls: string }> = {
  started: {
    label: 'Ativa',
    cls: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300',
  },
  active: {
    label: 'Ativa',
    cls: 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300',
  },
  candidate: {
    label: 'Elegível / Convite',
    cls: 'bg-cyan-100 text-cyan-800 dark:bg-laser-400/20 dark:text-laser-300',
  },
  pending: {
    label: 'Pendente',
    cls: 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300',
  },
  programmed: {
    label: 'Programada',
    cls: 'bg-indigo-100 text-indigo-800 dark:bg-indigo-500/20 dark:text-indigo-300',
  },
};

export const AdsAndPromotionsSection: React.FC<AdsAndPromotionsSectionProps> = ({
  advertising,
  promotions,
  items = [],
  tacosPct = 0,
  currency = 'BRL',
}) => {
  const cur = advertising?.currency_id || currency;
  const discountedItems = items.filter((it) => (it.promo_discount_pct || 0) > 0);
  const adItems = items.filter((it) => (it.ad_spend || 0) > 0 || (it.ad_clicks || 0) > 0 || (it.ad_impressions || 0) > 0);

  return (
    <div className="space-y-6">
      {/* BLOCK 1: PRODUCT ADS */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
        <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
              <Megaphone className="h-4 w-4 text-violet-600 dark:text-violet-400" aria-hidden="true" />
              Publicidade — Mercado Livre Product Ads
            </h3>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Investimento em tráfego pago, receita atribuída, ROAS, ACOS, cliques, impressões e campanhas ativas.
            </p>
          </div>
          {advertising?.advertiser_name && (
            <span className="self-start rounded-full border border-violet-200 bg-violet-50 px-2.5 py-1 text-[11px] font-bold text-violet-800 dark:border-violet-500/30 dark:bg-violet-500/10 dark:text-violet-300">
              Anunciante: {advertising.advertiser_name} (#{advertising.advertiser_id})
            </span>
          )}
        </div>

        {!advertising || !advertising.enabled ? (
          <div className="rounded-xl border border-dashed border-slate-300 bg-slate-50/70 p-5 text-xs text-slate-600 dark:border-chumbo-700 dark:bg-chumbo-950/50 dark:text-slate-300">
            <p className="font-bold text-slate-800 dark:text-white">
              Product Ads não está ativo nesta conta no momento.
            </p>
            <p className="mt-1">
              {advertising?.note ||
                'Quando você ativar campanhas em Mercado Livre > Publicidade, este painel exibirá automaticamente investimento, ROAS, ACOS, cliques e campanhas.'}
            </p>
          </div>
        ) : (
          <div className="space-y-4">
            {advertising.note && (
              <p className="rounded-lg border border-amber-200 bg-amber-50 px-3 py-1.5 text-[11px] text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
                {advertising.note}
              </p>
            )}

            {/* Ads KPI Cards */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
              <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
                <div className="flex items-center justify-between text-[11px] font-bold text-slate-500 dark:text-slate-400">
                  <span>Investimento em Ads</span>
                  <Megaphone className="h-3.5 w-3.5 text-violet-500" aria-hidden="true" />
                </div>
                <div className="mt-1 text-lg font-black tabular-nums text-violet-700 dark:text-violet-300">
                  {currencyBRL(advertising.total_spend, cur)}
                </div>
                <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
                  TACOS (Ads / Receita Total): <strong>{tacosPct.toFixed(1)}%</strong> · {advertising.active_campaigns}{' '}
                  camp. ativa(s)
                </div>
              </div>

              <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
                <div className="flex items-center justify-between text-[11px] font-bold text-slate-500 dark:text-slate-400">
                  <span>Receita Atribuída a Ads</span>
                  <Sparkles className="h-3.5 w-3.5 text-emerald-500" aria-hidden="true" />
                </div>
                <div className="mt-1 text-lg font-black tabular-nums text-emerald-700 dark:text-emerald-400">
                  {currencyBRL(advertising.total_revenue, cur)}
                </div>
                <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
                  {numberBR(advertising.attributed_units)} unid. · Direta {currencyBRL(advertising.direct_revenue, cur)}{' '}
                  · Indireta {currencyBRL(advertising.indirect_revenue, cur)}
                </div>
              </div>

              <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
                <div className="flex items-center justify-between text-[11px] font-bold text-slate-500 dark:text-slate-400">
                  <span>ROAS & ACOS</span>
                  <Target className="h-3.5 w-3.5 text-cyan-500" aria-hidden="true" />
                </div>
                <div className="mt-1 flex items-baseline gap-2">
                  <span className="text-lg font-black tabular-nums text-slate-900 dark:text-white">
                    {advertising.roas.toFixed(2)}x
                  </span>
                  <span
                    className={`rounded-md px-1.5 py-0.5 text-[10px] font-bold tabular-nums ${
                      advertising.acos_pct > 25
                        ? 'bg-rose-100 text-rose-800 dark:bg-rose-500/20 dark:text-rose-300'
                        : 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                    }`}
                  >
                    ACOS {advertising.acos_pct.toFixed(1)}%
                  </span>
                </div>
                <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
                  Conversão de cliques (CVR): {advertising.cvr_pct.toFixed(2)}%
                </div>
              </div>

              <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
                <div className="flex items-center justify-between text-[11px] font-bold text-slate-500 dark:text-slate-400">
                  <span>Cliques & Impressões</span>
                  <MousePointerClick className="h-3.5 w-3.5 text-amber-500" aria-hidden="true" />
                </div>
                <div className="mt-1 text-lg font-black tabular-nums text-slate-900 dark:text-white">
                  {numberBR(advertising.clicks)} cliques
                </div>
                <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
                  {numberBR(advertising.impressions)} impr. · CTR {advertising.ctr_pct.toFixed(2)}% · CPC{' '}
                  {currencyBRL(advertising.cpc, cur)}
                </div>
              </div>
            </div>

            {/* Campaigns Table */}
            {advertising.campaigns && advertising.campaigns.length > 0 && (
              <div
                tabIndex={0}
                role="region"
                aria-label="Campanhas de Product Ads"
                className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
              >
                <table className="min-w-[820px] w-full border-separate border-spacing-0 text-left text-xs">
                  <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                    <tr>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Campanha
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                        Status
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                        Orçamento/dia
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                        Impr. / Cliques
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                        CPC / CTR
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                        Investido
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                        Receita Ads
                      </th>
                      <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                        ACOS / ROAS
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                    {advertising.campaigns.map((c) => (
                      <tr key={c.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                        <td className="px-3 py-2">
                          <div className="font-bold text-slate-900 dark:text-white">{c.name}</div>
                          <div className="text-[10px] text-slate-400">
                            ID #{c.id}
                            {c.strategy ? ` · ${c.strategy}` : ''}
                            {c.acos_target ? ` · Meta ACOS ${c.acos_target.toFixed(0)}%` : ''}
                          </div>
                        </td>
                        <td className="px-3 py-2">
                          <span
                            className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-bold ${
                              c.status === 'active'
                                ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                                : 'bg-slate-100 text-slate-600 dark:bg-chumbo-800 dark:text-slate-300'
                            }`}
                          >
                            {c.status === 'active' ? 'Ativa' : c.status}
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                          {currencyBRL(c.budget, cur)}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                          <div>{numberBR(c.clicks)} cl.</div>
                          <div className="text-[10px] text-slate-400">{numberBR(c.impressions)} impr.</div>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                          <div>{currencyBRL(c.cpc, cur)}</div>
                          <div className="text-[10px] text-slate-400">{c.ctr_pct.toFixed(2)}%</div>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-bold text-violet-700 dark:text-violet-300">
                          {currencyBRL(c.spend, cur)}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-bold text-emerald-700 dark:text-emerald-400">
                          {currencyBRL(c.revenue, cur)}
                          <div className="text-[10px] font-normal text-slate-400">{numberBR(c.units)} unid.</div>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums">
                          <div className="font-bold text-slate-900 dark:text-white">{c.acos_pct.toFixed(1)}%</div>
                          <div className="text-[10px] text-slate-400">{c.roas.toFixed(2)}x ROAS</div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {/* Per-Item Ads highlight list if present */}
            {adItems.length > 0 && (
              <div>
                <h4 className="mb-2 text-xs font-extrabold text-slate-700 dark:text-slate-200">
                  Anúncios com Tráfego em Product Ads ({adItems.length})
                </h4>
                <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
                  {adItems.slice(0, 10).map((it) => (
                    <div
                      key={it.id}
                      className="flex items-center justify-between gap-3 rounded-xl border border-slate-200 bg-slate-50/50 px-3 py-2 text-xs dark:border-chumbo-800 dark:bg-chumbo-950/50"
                    >
                      <div className="min-w-0">
                        <div className="truncate font-bold text-slate-900 dark:text-white" title={it.title}>
                          {it.title}
                        </div>
                        <div className="font-mono text-[10px] text-slate-400">
                          {it.id} · {numberBR(it.ad_clicks || 0)} cliques · {numberBR(it.ad_impressions || 0)} impr.
                        </div>
                      </div>
                      <div className="shrink-0 text-right tabular-nums">
                        <div className="font-bold text-violet-700 dark:text-violet-300">
                          Gasto {currencyBRL(it.ad_spend || 0, cur)}
                        </div>
                        <div className="text-[10px] text-slate-500 dark:text-slate-400">
                          Rec. {currencyBRL(it.ad_revenue || 0, cur)}
                          {(it.ad_acos || 0) > 0 ? ` · ACOS ${it.ad_acos?.toFixed(1)}%` : ''}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}
      </section>

      {/* BLOCK 2: PROMOTIONS & DISCOUNTED ITEMS */}
      <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
        <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
              <Tag className="h-4 w-4 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
              Central de Promoções, Cupons & Preços Promocionais
            </h3>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Campanhas ativas, convites elegíveis cofinanciados pelo ML e anúncios com preço promocional vigente.
            </p>
          </div>
          <div className="flex flex-wrap gap-2 text-[11px] font-bold">
            <span className="rounded-full bg-emerald-100 px-2.5 py-1 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300">
              {promotions?.active_count || 0} ativa(s)
            </span>
            <span className="rounded-full bg-cyan-100 px-2.5 py-1 text-cyan-800 dark:bg-laser-400/20 dark:text-laser-300">
              {promotions?.candidate_count || 0} elegível(is)
            </span>
            <span className="rounded-full bg-amber-100 px-2.5 py-1 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300">
              {promotions?.discounted_items_count || discountedItems.length} anúncio(s) em oferta
            </span>
          </div>
        </div>

        {/* Campaigns Table */}
        {promotions?.campaigns && promotions.campaigns.length > 0 ? (
          <div
            tabIndex={0}
            role="region"
            aria-label="Campanhas promocionais da conta"
            className="mb-4 overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
          >
            <table className="min-w-[700px] w-full border-separate border-spacing-0 text-left text-xs">
              <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                <tr>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Campanha
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Status
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Vigência
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                    % ML (Cofinanc.)
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                    % Vendedor
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                {promotions.campaigns.slice(0, 20).map((c) => {
                  const st = PROMO_STATUS_LABELS[c.status?.toLowerCase()] || {
                    label: c.status || '—',
                    cls: 'bg-slate-100 text-slate-700 dark:bg-chumbo-800 dark:text-slate-300',
                  };
                  return (
                    <tr key={c.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                      <td className="px-3 py-2">
                        <div className="font-bold text-slate-900 dark:text-white">{c.name}</div>
                        <div className="font-mono text-[10px] text-slate-400">
                          {c.id} · {c.type}
                        </div>
                      </td>
                      <td className="px-3 py-2">
                        <span className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-bold ${st.cls}`}>
                          {st.label}
                        </span>
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-[11px] text-slate-600 dark:text-slate-300">
                        {formatDateShort(c.start_date)} até {formatDateShort(c.finish_date)}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-bold text-emerald-700 dark:text-emerald-400">
                        {c.meli_percent ? `${c.meli_percent.toFixed(1)}%` : '—'}
                      </td>
                      <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums text-slate-700 dark:text-slate-300">
                        {c.seller_percent ? `${c.seller_percent.toFixed(1)}%` : '—'}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <div className="mb-4 rounded-xl border border-dashed border-slate-300 bg-slate-50/60 p-4 text-xs text-slate-500 dark:border-chumbo-700 dark:bg-chumbo-950/40 dark:text-slate-400">
            Nenhuma campanha promocional ativa ou convite pendente retornado pela Central de Promoções neste momento.
          </div>
        )}

        {/* Active Discounted Items List */}
        {discountedItems.length > 0 && (
          <div>
            <h4 className="mb-2 flex items-center gap-1.5 text-xs font-extrabold text-slate-700 dark:text-slate-200">
              <Percent className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
              Anúncios com Preço Promocional Ativo ({discountedItems.length})
            </h4>
            <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
              {discountedItems.map((it) => (
                <div
                  key={it.id}
                  className="flex items-center justify-between gap-3 rounded-xl border border-emerald-200/80 bg-emerald-50/40 px-3 py-2 text-xs dark:border-emerald-500/20 dark:bg-emerald-500/5"
                >
                  <div className="min-w-0">
                    {it.permalink ? (
                      <a
                        href={it.permalink}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="flex items-center gap-1 font-bold text-slate-900 hover:text-cyan-700 hover:underline dark:text-white dark:hover:text-laser-400"
                      >
                        <span className="truncate">{it.title}</span>
                        <ExternalLink className="h-3 w-3 shrink-0" aria-hidden="true" />
                      </a>
                    ) : (
                      <div className="truncate font-bold text-slate-900 dark:text-white">{it.title}</div>
                    )}
                    <div className="font-mono text-[10px] text-slate-500 dark:text-slate-400">
                      {it.id}
                      {it.active_promotion_type ? ` · ${it.active_promotion_type}` : ''}
                    </div>
                  </div>
                  <div className="shrink-0 text-right tabular-nums">
                    <div className="flex items-center justify-end gap-1.5">
                      <span className="text-[10px] text-slate-400 line-through">
                        {currencyBRL(it.regular_price || it.price, it.currency_id)}
                      </span>
                      <span className="rounded bg-emerald-600 px-1.5 py-0.5 text-[10px] font-black text-white">
                        -{it.promo_discount_pct?.toFixed(0)}%
                      </span>
                    </div>
                    <div className="font-extrabold text-emerald-700 dark:text-emerald-400">
                      {currencyBRL(it.promo_price || it.price, it.currency_id)}
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>
    </div>
  );
};
