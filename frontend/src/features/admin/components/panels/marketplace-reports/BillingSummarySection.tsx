import React from 'react';
import { CheckCircle2, FileSpreadsheet, Receipt, AlertTriangle } from 'lucide-react';
import { HubBillingSummaryMetrics } from '../../../../../types';

interface BillingSummarySectionProps {
  billing?: HubBillingSummaryMetrics;
  currency?: string;
}

const currencyBRL = (val: number, currency = 'BRL') =>
  new Intl.NumberFormat('pt-BR', { style: 'currency', currency: currency || 'BRL' }).format(val || 0);

const formatDateBR = (iso?: string) => {
  if (!iso) return '—';
  if (iso.length >= 10 && iso[4] === '-' && iso[7] === '-') {
    return `${iso.slice(8, 10)}/${iso.slice(5, 7)}/${iso.slice(0, 4)}`;
  }
  return iso;
};

export const BillingSummarySection: React.FC<BillingSummarySectionProps> = ({ billing, currency = 'BRL' }) => {
  if (!billing || !billing.periods || billing.periods.length === 0) {
    return null;
  }

  const cur = billing.currency_id || currency;

  return (
    <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
      <div className="mb-4 flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
            <Receipt className="h-4 w-4 text-indigo-600 dark:text-indigo-400" aria-hidden="true" />
            Extrato Oficial de Faturamento ML — DRE Mensal ({billing.periods.length} período(s))
          </h3>
          <p className="text-[11px] text-slate-500 dark:text-slate-400">
            Consolidado oficial da API de Faturamento do Mercado Livre (<code>/billing/summary/details</code>):
            encargos de venda, envios, publicidade, bonificações e saldo devedor.
          </p>
        </div>
        <span className="inline-flex items-center gap-1.5 self-start rounded-full border border-slate-200 bg-slate-50 px-2.5 py-1 text-[11px] font-bold text-slate-700 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300">
          <FileSpreadsheet className="h-3.5 w-3.5 text-indigo-500" aria-hidden="true" />
          {billing.documents_count} fatura(s)/nota(s) emitidas
        </span>
      </div>

      {/* 4 Summary Cards */}
      <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
          <div className="text-[11px] font-bold text-slate-500 dark:text-slate-400">Total de Encargos ML</div>
          <div className="mt-1 text-lg font-black tabular-nums text-slate-900 dark:text-white">
            {currencyBRL(billing.total_charges, cur)}
          </div>
          <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
            Venda {currencyBRL(billing.sale_fees, cur)} · Envios {currencyBRL(billing.shipping_charges, cur)}
          </div>
        </div>

        <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
          <div className="text-[11px] font-bold text-slate-500 dark:text-slate-400">Publicidade & Outros</div>
          <div className="mt-1 text-lg font-black tabular-nums text-violet-700 dark:text-violet-300">
            {currencyBRL(billing.ads_charges + billing.other_charges, cur)}
          </div>
          <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
            Product Ads {currencyBRL(billing.ads_charges, cur)} · Outros {currencyBRL(billing.other_charges, cur)}
          </div>
        </div>

        <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
          <div className="text-[11px] font-bold text-slate-500 dark:text-slate-400">Bonificações / Estornos</div>
          <div className="mt-1 text-lg font-black tabular-nums text-emerald-700 dark:text-emerald-400">
            {currencyBRL(billing.bonuses, cur)}
          </div>
          <div className="mt-0.5 text-[10px] text-slate-500 dark:text-slate-400">
            Créditos de tarifas/fretes devolvidos pelo ML
          </div>
        </div>

        <div className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
          <div className="flex items-center justify-between text-[11px] font-bold text-slate-500 dark:text-slate-400">
            <span>Quitado vs Saldo Devedor</span>
            {billing.total_debt > 0 ? (
              <AlertTriangle className="h-3.5 w-3.5 text-rose-500" aria-hidden="true" />
            ) : (
              <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" aria-hidden="true" />
            )}
          </div>
          <div className="mt-1 text-lg font-black tabular-nums text-slate-900 dark:text-white">
            {currencyBRL(billing.total_paid, cur)}
          </div>
          <div
            className={`mt-0.5 text-[10px] font-semibold ${
              billing.total_debt > 0
                ? 'text-rose-600 dark:text-rose-400'
                : 'text-emerald-700 dark:text-emerald-400'
            }`}
          >
            Saldo em aberto: {currencyBRL(billing.total_debt, cur)}
          </div>
        </div>
      </div>

      {/* Period Breakdown Table */}
      <div
        tabIndex={0}
        role="region"
        aria-label="Detalhamento mensal do extrato oficial de faturamento do Mercado Livre"
        className="overflow-x-auto rounded-xl border border-slate-200 dark:border-chumbo-800"
      >
        <table className="min-w-[860px] w-full border-separate border-spacing-0 text-left text-xs">
          <thead className="bg-slate-50 text-[11px] uppercase tracking-wide text-slate-500 dark:bg-chumbo-950 dark:text-slate-400">
            <tr>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 font-bold dark:border-chumbo-800">
                Ciclo / Fatura
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 font-bold dark:border-chumbo-800">
                Status
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Venda (CV)
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Envios (CXD)
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Ads (PADS)
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Bonificações
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Total Fatura
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Pago / Saldo
              </th>
              <th scope="col" className="border-b border-slate-200 px-3 py-2.5 text-right font-bold dark:border-chumbo-800">
                Docs
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-200 dark:divide-chumbo-800">
            {billing.periods.map((per) => {
              const isOpen = per.status?.toUpperCase() === 'OPEN';
              return (
                <tr key={per.key} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/40">
                  <td className="px-3 py-2.5">
                    <div className="font-bold text-slate-900 dark:text-white">{per.key}</div>
                    <div className="text-[10px] text-slate-500 dark:text-slate-400">
                      {formatDateBR(per.date_from)} a {formatDateBR(per.date_to)}
                    </div>
                  </td>
                  <td className="px-3 py-2.5">
                    <span
                      className={`inline-flex rounded-full px-2 py-0.5 text-[10px] font-bold ${
                        isOpen
                          ? 'bg-cyan-100 text-cyan-800 dark:bg-laser-400/15 dark:text-laser-300'
                          : 'bg-slate-100 text-slate-700 dark:bg-chumbo-800 dark:text-slate-300'
                      }`}
                    >
                      {isOpen ? 'Aberto' : per.status || 'Fechado'}
                    </span>
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums font-semibold text-slate-800 dark:text-slate-200">
                    {currencyBRL(per.sale_fees, cur)}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-slate-700 dark:text-slate-300">
                    {currencyBRL(per.shipping_charges, cur)}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-violet-700 dark:text-violet-300">
                    {currencyBRL(per.ads_charges, cur)}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-emerald-700 dark:text-emerald-400">
                    {per.bonuses > 0 ? `-${currencyBRL(per.bonuses, cur)}` : currencyBRL(0, cur)}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums font-extrabold text-slate-900 dark:text-white">
                    {currencyBRL(per.total_charges, cur)}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums">
                    <div className="font-semibold text-slate-800 dark:text-slate-200">
                      {currencyBRL(per.total_paid, cur)}
                    </div>
                    {per.total_debt > 0 && (
                      <div className="text-[10px] font-bold text-rose-600 dark:text-rose-400">
                        Dívida: {currencyBRL(per.total_debt, cur)}
                      </div>
                    )}
                  </td>
                  <td className="whitespace-nowrap px-3 py-2.5 text-right tabular-nums text-slate-600 dark:text-slate-400">
                    {per.documents_count}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </section>
  );
};
