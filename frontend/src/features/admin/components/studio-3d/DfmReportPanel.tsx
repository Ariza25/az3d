import { AlertTriangle, CheckCircle2, ShieldAlert, ShieldCheck, XCircle } from 'lucide-react';
import type { DfmReport } from '../../../../types/makerStudio';

interface DfmReportPanelProps {
  dfm: DfmReport;
}

export function DfmReportPanel({ dfm }: DfmReportPanelProps) {
  const statusColor =
    dfm.status === 'ready'
      ? 'var(--maker-success)'
      : dfm.status === 'caution'
        ? 'var(--maker-warning)'
        : 'var(--maker-danger)';

  const statusText =
    dfm.status === 'ready'
      ? 'Pronto para imprimir'
      : dfm.status === 'caution'
        ? 'Imprimível com atenção'
        : 'Ajuste recomendado';

  const StatusIcon = dfm.status === 'ready' ? ShieldCheck : ShieldAlert;

  return (
    <details
      className="maker-disclosure maker-surface-elevated border rounded-xl text-xs"
      open={dfm.status !== 'ready'}
    >
      <summary className="px-3 py-2 cursor-pointer flex flex-wrap items-center justify-between gap-2 select-none">
        <span className="flex items-center gap-2 font-semibold">
          <StatusIcon className="w-4 h-4 shrink-0" style={{ color: statusColor }} aria-hidden="true" />
          <span>Análise DFM (Bico {dfm.nozzle_mm.toFixed(1)} mm):</span>
          <span style={{ color: statusColor }}>{statusText}</span>
        </span>

        <span className="flex flex-wrap items-center gap-2 font-mono text-[11px] maker-text-muted">
          <span
            className="px-2 py-0.5 rounded-full font-bold"
            style={{
              backgroundColor: 'var(--maker-bg-panel)',
              color: statusColor,
              border: '1px solid var(--maker-border)',
            }}
          >
            Nota {dfm.score}/100
          </span>
          <span>Ilhas: {dfm.island_count}</span>
          <span>Overhang &gt;45°: {dfm.overhang_45_pct}%</span>
          <span>Base: {dfm.bed_contact_area_mm2.toFixed(0)} mm²</span>
        </span>
      </summary>

      <div
        className="px-3 pb-3 pt-1 border-t space-y-1.5"
        style={{ borderColor: 'var(--maker-border)' }}
      >
        <ul className="space-y-1.5">
          {dfm.checks.map((check) => {
            const Icon =
              check.level === 'pass'
                ? CheckCircle2
                : check.level === 'warn'
                  ? AlertTriangle
                  : XCircle;
            const color =
              check.level === 'pass'
                ? 'var(--maker-success)'
                : check.level === 'warn'
                  ? 'var(--maker-warning)'
                  : 'var(--maker-danger)';

            return (
              <li
                key={check.id}
                className="maker-surface-panel border rounded-lg px-2.5 py-1.5 flex items-start gap-2"
              >
                <Icon className="w-3.5 h-3.5 shrink-0 mt-0.5" style={{ color }} aria-hidden="true" />
                <div className="min-w-0">
                  <span className="font-semibold block leading-snug">{check.label}</span>
                  <span className="text-[11px] maker-text-muted block leading-snug">
                    {check.detail}
                  </span>
                  {check.recommendation && (
                    <span className="text-[11px] block mt-0.5 leading-snug" style={{ color }}>
                      Dica: {check.recommendation}
                    </span>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      </div>
    </details>
  );
}
