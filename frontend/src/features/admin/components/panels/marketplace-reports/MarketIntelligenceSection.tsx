import React from 'react';
import { ExternalLink, Flame, Search, Trophy } from 'lucide-react';
import { HubMarketIntelligenceMetrics } from '../../../../../types';

interface MarketIntelligenceSectionProps {
  marketIntel?: HubMarketIntelligenceMetrics;
  currency?: string;
}

const currencyBRL = (val: number, currency = 'BRL') =>
  new Intl.NumberFormat('pt-BR', { style: 'currency', currency: currency || 'BRL' }).format(val || 0);

const TREND_GROUPS = [
  {
    id: 'em_alta',
    title: 'Em Alta — Maior Crescimento (Top 10)',
    badgeCls:
      'border-rose-200 bg-rose-50 text-rose-900 hover:bg-rose-100 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-200 dark:hover:bg-rose-500/20',
  },
  {
    id: 'mais_desejados',
    title: 'Mais Desejados na Categoria (11–30)',
    badgeCls:
      'border-cyan-200 bg-cyan-50 text-cyan-900 hover:bg-cyan-100 dark:border-laser-400/30 dark:bg-laser-400/10 dark:text-laser-300 dark:hover:bg-laser-400/20',
  },
  {
    id: 'populares',
    title: 'Populares da Semana (31–50)',
    badgeCls:
      'border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300 dark:hover:bg-chumbo-800',
  },
] as const;

export const MarketIntelligenceSection: React.FC<MarketIntelligenceSectionProps> = ({
  marketIntel,
  currency = 'BRL',
}) => {
  if (!marketIntel || ((marketIntel.trends || []).length === 0 && (marketIntel.best_sellers || []).length === 0)) {
    return (
      <div className="rounded-2xl border border-dashed border-slate-300 bg-white/70 p-8 text-center text-xs text-slate-500 dark:border-chumbo-800 dark:bg-chumbo-900/30 dark:text-slate-400">
        Sem dados de tendências ou mais vendidos coletados para a categoria principal desta conta.
      </div>
    );
  }

  const trends = marketIntel.trends || [];
  const bestSellers = marketIntel.best_sellers || [];

  return (
    <div className="space-y-6">
      {/* Category Banner */}
      <div className="rounded-2xl border border-cyan-200 bg-cyan-50/60 px-4 py-3 text-xs text-cyan-950 dark:border-laser-400/30 dark:bg-laser-400/10 dark:text-laser-200">
        <strong>Categoria principal analisada:</strong>{' '}
        {marketIntel.primary_category_name || marketIntel.primary_category_id || 'Geral MLB'}
        {marketIntel.primary_category_id ? ` (${marketIntel.primary_category_id})` : ''}
        {marketIntel.category_item_share
          ? ` — presente em ${marketIntel.category_item_share} anúncio(s) ativos do seu catálogo.`
          : '.'}
      </div>

      {/* BLOCK 1: SEARCH TRENDS */}
      {trends.length > 0 && (
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="mb-4">
            <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
              <Flame className="h-4 w-4 text-rose-500" aria-hidden="true" />
              Termos Mais Buscados pelos Compradores ({trends.length})
            </h3>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Use estas palavras-chave reais do Mercado Livre para otimizar títulos, ficha técnica e criar novos modelos
              3D com demanda comprovada. Clique em qualquer termo para abrir a busca no ML.
            </p>
          </div>

          <div className="space-y-4">
            {TREND_GROUPS.map((grp) => {
              const items = trends.filter((t) => (t.group || 'populares') === grp.id);
              if (items.length === 0) return null;
              return (
                <div key={grp.id}>
                  <h4 className="mb-2 flex items-center gap-1.5 text-[11px] font-extrabold uppercase tracking-wide text-slate-600 dark:text-slate-300">
                    <Search className="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
                    {grp.title}
                  </h4>
                  <div className="flex flex-wrap gap-1.5">
                    {items.map((t, idx) =>
                      t.url ? (
                        <a
                          key={`${t.keyword}-${idx}`}
                          href={t.url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className={`inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-[11px] font-semibold transition ${grp.badgeCls}`}
                        >
                          <span>{t.keyword}</span>
                          <ExternalLink className="h-2.5 w-2.5 opacity-70" aria-hidden="true" />
                        </a>
                      ) : (
                        <span
                          key={`${t.keyword}-${idx}`}
                          className={`inline-flex items-center rounded-full border px-2.5 py-1 text-[11px] font-semibold ${grp.badgeCls}`}
                        >
                          {t.keyword}
                        </span>
                      )
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {/* BLOCK 2: TOP 20 BEST SELLERS */}
      {bestSellers.length > 0 && (
        <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
          <div className="mb-4">
            <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
              <Trophy className="h-4 w-4 text-amber-500" aria-hidden="true" />
              Top {bestSellers.length} Mais Vendidos da Categoria (Benchmark)
            </h3>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Líderes oficiais de venda na categoria {marketIntel.primary_category_name || marketIntel.primary_category_id} — ótimo
              para comparar preço, capa, kit e posicionamento com seus anúncios.
            </p>
          </div>

          <div
            tabIndex={0}
            role="region"
            aria-label="Ranking dos mais vendidos da categoria no Mercado Livre"
            className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
          >
            <table className="min-w-[640px] w-full border-separate border-spacing-0 text-left text-xs">
              <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
                <tr>
                  <th scope="col" className="w-12 border-b border-slate-200 px-3 py-2 text-center font-bold dark:border-chumbo-800">
                    #
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Produto / Anúncio Líder
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 font-bold dark:border-chumbo-800">
                    Tipo
                  </th>
                  <th scope="col" className="border-b border-slate-200 px-3 py-2 text-right font-bold dark:border-chumbo-800">
                    Preço Ref.
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
                {bestSellers.map((bs) => (
                  <tr key={`${bs.position}-${bs.id}`} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                    <td className="px-3 py-2 text-center font-black tabular-nums text-slate-700 dark:text-slate-200">
                      {bs.position <= 3 ? (
                        <span className="inline-flex h-6 w-6 items-center justify-center rounded-full bg-amber-100 text-amber-900 dark:bg-amber-500/20 dark:text-amber-300">
                          {bs.position}
                        </span>
                      ) : (
                        bs.position
                      )}
                    </td>
                    <td className="px-3 py-2">
                      {bs.permalink ? (
                        <a
                          href={bs.permalink}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="inline-flex items-center gap-1 font-bold text-slate-900 hover:text-cyan-700 hover:underline dark:text-white dark:hover:text-laser-400"
                        >
                          <span>{bs.title || bs.id}</span>
                          <ExternalLink className="h-3 w-3 shrink-0" aria-hidden="true" />
                        </a>
                      ) : (
                        <div className="font-bold text-slate-900 dark:text-white">{bs.title || bs.id}</div>
                      )}
                      <div className="font-mono text-[10px] text-slate-400">{bs.id}</div>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2">
                      <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-bold text-slate-700 dark:bg-chumbo-800 dark:text-slate-300">
                        {bs.type === 'PRODUCT' ? 'Catálogo' : bs.type === 'ITEM' ? 'Anúncio' : bs.type}
                      </span>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums font-bold text-slate-900 dark:text-white">
                      {bs.price && bs.price > 0 ? currencyBRL(bs.price, currency) : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </div>
  );
};
