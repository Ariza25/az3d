import { AlertTriangle, Download, FileCode2, FolderOpen, Layers3, Package } from 'lucide-react';
import type { GenerateModelResponse } from '../../../../types/makerStudio';
import { resolveMakerUrl } from '../../../../services/api/makerStudio';
import { DfmReportPanel } from './DfmReportPanel';

interface ExportBarProps {
  engineUrl: string;
  model: GenerateModelResponse | null;
}

export function ExportBar({ engineUrl, model }: ExportBarProps) {
  if (!model) {
    return (
      <footer className="maker-surface-panel border-t px-4 py-3 text-xs maker-text-muted flex flex-wrap items-center justify-between gap-2 shrink-0">
        <span>Kernel CAD: vtracer + manifold3d + Vasinhos SDF + Verificador DFM automático</span>
        <span>Exportação pronta para Bambu Studio, OrcaSlicer, PrusaSlicer e Divisor 3MF</span>
      </footer>
    );
  }

  const { stats, parts } = model;
  const stlHref = resolveMakerUrl(engineUrl, model.stl_url);
  const threeMfHref = resolveMakerUrl(engineUrl, model.threemf_url);
  const svgHref = model.svg_url ? resolveMakerUrl(engineUrl, model.svg_url) : null;

  return (
    <footer className="maker-surface-panel border-t px-4 py-3 space-y-2.5 shrink-0 max-h-64 overflow-y-auto maker-scroll">
      {stats.dfm && <DfmReportPanel dfm={stats.dfm} />}

      {stats.warnings.length > 0 && (
        <div
          className="rounded-lg border px-3 py-2 text-xs flex items-start gap-2"
          style={{ borderColor: 'var(--maker-warning)', color: 'var(--maker-warning)' }}
        >
          <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <ul className="space-y-0.5">
            {stats.warnings.map((w, idx) => (
              <li key={idx}>{w}</li>
            ))}
          </ul>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
          <span>
            <strong className="font-mono">{stats.triangles.toLocaleString('pt-BR')}</strong>{' '}
            <span className="maker-text-muted">triângulos</span>
          </span>
          <span>
            <strong className="font-mono">{stats.volume_cm3.toFixed(2)} cm³</strong>{' '}
            <span className="maker-text-muted">volume</span>
          </span>
          <span>
            <strong className="font-mono">~{stats.estimated_filament_g.toFixed(1)} g</strong>{' '}
            <span className="maker-text-muted">PLA sólido</span>
          </span>
          <span className="flex items-center gap-1.5">
            <Layers3 className="w-3.5 h-3.5 maker-text-muted" aria-hidden="true" />
            <span className="maker-text-muted">{parts.length} parte(s):</span>
            <span className="inline-flex items-center gap-1">
              {parts.slice(0, 6).map((p, i) => (
                <span
                  key={`${p.name}-${i}`}
                  title={`${p.name} (${p.color_hex})`}
                  className="w-3.5 h-3.5 rounded-full border inline-block"
                  style={{ backgroundColor: p.color_hex, borderColor: 'var(--maker-border)' }}
                />
              ))}
            </span>
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <a
            href={stlHref}
            download={model.stl_filename || 'model.stl'}
            className="maker-btn-primary rounded-lg px-3.5 py-2 text-xs font-bold flex items-center gap-1.5 no-underline shadow-sm"
          >
            <Download className="w-3.5 h-3.5" aria-hidden="true" />
            Baixar .STL
          </a>

          <a
            href={threeMfHref}
            download
            className="maker-surface-elevated border rounded-lg px-3.5 py-2 text-xs font-bold flex items-center gap-1.5 no-underline min-h-[36px]"
            style={{ borderColor: 'var(--maker-accent)', color: 'var(--maker-accent)' }}
          >
            <Package className="w-3.5 h-3.5" aria-hidden="true" />
            Baixar .3MF (Multi-Cor)
          </a>

          {svgHref && (
            <a
              href={svgHref}
              download
              className="maker-surface-elevated border rounded-lg px-3 py-2 text-xs font-semibold flex items-center gap-1.5 no-underline min-h-[36px]"
            >
              <FileCode2 className="w-3.5 h-3.5" aria-hidden="true" />
              SVG Vetor
            </a>
          )}
        </div>
      </div>

      {model.stl_local_path && (
        <div
          className="text-[11px] maker-text-muted flex items-center gap-1.5 pt-1 border-t"
          style={{ borderColor: 'var(--maker-border)' }}
        >
          <FolderOpen className="w-3.5 h-3.5 shrink-0" aria-hidden="true" />
          <span className="truncate" title={model.stl_local_path}>
            STL salvo automaticamente em: <code className="font-mono">stl/{model.stl_filename}</code>
          </span>
        </div>
      )}
    </footer>
  );
}
