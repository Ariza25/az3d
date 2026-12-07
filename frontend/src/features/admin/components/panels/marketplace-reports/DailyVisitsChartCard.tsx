import React, { useMemo, useState } from 'react';
import { BarChart3 } from 'lucide-react';
import { HubTrafficMetrics } from '../../../../../types';

interface DailyVisitsChartCardProps {
  traffic: HubTrafficMetrics;
  periodDays: number;
}

const numberBR = (val: number) => new Intl.NumberFormat('pt-BR').format(val || 0);

const formatShortDateBR = (iso: string) => {
  if (iso.length >= 10 && iso[4] === '-' && iso[7] === '-') {
    return `${iso.slice(8, 10)}/${iso.slice(5, 7)}`;
  }
  return iso;
};

export const DailyVisitsChartCard: React.FC<DailyVisitsChartCardProps> = ({ traffic, periodDays }) => {
  const series = traffic.daily_series || [];
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null);

  const stats = useMemo(() => {
    if (series.length === 0) {
      return { maxVal: 0, seriesTotal: 0, seriesAvg: 0, peakPoint: null as { date: string; visits: number } | null };
    }
    let maxVal = 0;
    let seriesTotal = 0;
    let peakPoint = series[0];
    for (const pt of series) {
      seriesTotal += pt.visits || 0;
      if (pt.visits > maxVal) {
        maxVal = pt.visits;
        peakPoint = pt;
      }
    }
    const seriesAvg = series.length > 0 ? seriesTotal / series.length : 0;
    return { maxVal, seriesTotal, seriesAvg, peakPoint };
  }, [series]);

  if (series.length === 0) {
    return null;
  }

  const chartHeight = 160;
  const maxY = Math.max(stats.maxVal, 1);
  const label = traffic.series_label || 'Visitas Diárias';
  const unitLabel = label.toLowerCase().includes('pedido') ? 'pedidos' : 'visitas';
  const displayTotal = stats.seriesTotal;
  const displayAvg = stats.seriesAvg;
  const avgPct = Math.min(100, Math.max(0, (displayAvg / maxY) * 100));
  const activePoint = hoveredIdx !== null ? series[hoveredIdx] : null;

  // Pick evenly spaced x-axis labels (max ~7 labels to avoid crowding).
  const tickStep = Math.max(1, Math.ceil(series.length / 7));

  return (
    <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/60">
      <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 className="flex items-center gap-2 text-sm font-extrabold text-slate-900 dark:text-white">
            <BarChart3 className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
            Evolução de {label} (Últimos {periodDays} dias)
          </h3>
          <p className="text-[11px] text-slate-500 dark:text-slate-400">
            Total da série: <strong className="text-slate-800 dark:text-slate-200">{numberBR(displayTotal)}</strong> ·
            Média diária:{' '}
            <strong className="text-slate-800 dark:text-slate-200">{displayAvg.toFixed(1)}</strong>
            {stats.peakPoint
              ? ` · Pico: ${numberBR(stats.peakPoint.visits)} em ${formatShortDateBR(stats.peakPoint.date)}`
              : ''}
          </p>
        </div>

        <div className="min-h-[28px] flex items-center">
          {activePoint ? (
            <span className="rounded-lg border border-cyan-300 bg-cyan-50 px-2.5 py-1 text-xs font-bold tabular-nums text-cyan-900 dark:border-laser-400/40 dark:bg-laser-400/10 dark:text-laser-300">
              {formatShortDateBR(activePoint.date)}: {numberBR(activePoint.visits)} {unitLabel}
            </span>
          ) : (
            <span className="text-[11px] text-slate-400 dark:text-slate-500">
              Passe o cursor sobre as barras para inspecionar cada dia
            </span>
          )}
        </div>
      </div>

      <div className="relative pt-2">
        {/* Dashed daily average guide line */}
        {displayAvg > 0 && (
          <div
            className="pointer-events-none absolute inset-x-0 z-10 border-t border-dashed border-amber-500/70 dark:border-amber-400/60"
            style={{ bottom: `calc(24px + ${(avgPct / 100) * chartHeight}px)` }}
          >
            <span className="absolute -top-4 right-0 rounded bg-amber-100/90 px-1.5 py-0.5 text-[9px] font-bold text-amber-900 dark:bg-amber-500/20 dark:text-amber-200">
              Média {displayAvg.toFixed(1)}/dia
            </span>
          </div>
        )}

        {/* Bar plot area */}
        <div
          className="flex items-end gap-[2px] border-b border-slate-200 pb-0.5 dark:border-chumbo-700"
          style={{ height: `${chartHeight}px` }}
          role="img"
          aria-label={`Gráfico de ${label} com ${series.length} dias, total de ${displayTotal}`}
        >
          {series.map((pt, idx) => {
            const hPct = pt.visits > 0 ? Math.max(3, (pt.visits / maxY) * 100) : 0;
            const isHovered = hoveredIdx === idx;
            const isPeak = stats.peakPoint && pt.date === stats.peakPoint.date && pt.visits > 0;
            return (
              <button
                key={pt.date}
                type="button"
                onMouseEnter={() => setHoveredIdx(idx)}
                onMouseLeave={() => setHoveredIdx(null)}
                onFocus={() => setHoveredIdx(idx)}
                onBlur={() => setHoveredIdx(null)}
                title={`${formatShortDateBR(pt.date)}: ${numberBR(pt.visits)}`}
                aria-label={`${formatShortDateBR(pt.date)}: ${numberBR(pt.visits)}`}
                className="group relative flex h-full flex-1 items-end focus:outline-none"
              >
                <span
                  className={`block w-full rounded-t-sm transition-all ${
                    isHovered
                      ? 'bg-cyan-500 dark:bg-laser-300'
                      : isPeak
                        ? 'bg-emerald-500/90 dark:bg-emerald-400/90'
                        : 'bg-cyan-600/75 group-hover:bg-cyan-500 dark:bg-laser-400/75 dark:group-hover:bg-laser-300'
                  }`}
                  style={{ height: `${hPct}%` }}
                />
              </button>
            );
          })}
        </div>

        {/* X-Axis ticks */}
        <div className="mt-1.5 flex items-center justify-between text-[10px] font-mono text-slate-400 dark:text-slate-500">
          {series.map((pt, idx) => {
            const show = idx === 0 || idx === series.length - 1 || idx % tickStep === 0;
            return (
              <span key={pt.date} className={show ? 'truncate' : 'hidden'}>
                {formatShortDateBR(pt.date)}
              </span>
            );
          })}
        </div>
      </div>
    </section>
  );
};
