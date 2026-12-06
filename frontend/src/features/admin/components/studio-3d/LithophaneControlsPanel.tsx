import { useId } from 'react';
import { SunMedium, Play } from 'lucide-react';
import type {
  AnalyzeLogoResponse,
  LithophaneResolution,
  LithophaneShape,
} from '../../../../types/makerStudio';

interface LithophaneControlsPanelProps {
  analysis: AnalyzeLogoResponse | null;
  shape: LithophaneShape;
  onShapeChange: (s: LithophaneShape) => void;
  widthMm: number;
  onWidthChange: (v: number) => void;
  minThicknessMm: number;
  onMinThicknessChange: (v: number) => void;
  maxThicknessMm: number;
  onMaxThicknessChange: (v: number) => void;
  frameMm: number;
  onFrameChange: (v: number) => void;
  curveAngleDeg: number;
  onCurveAngleChange: (v: number) => void;
  invertLuminance: boolean;
  onInvertLuminanceChange: (v: boolean) => void;
  autoContrast: boolean;
  onAutoContrastChange: (v: boolean) => void;
  resolution: LithophaneResolution;
  onResolutionChange: (r: LithophaneResolution) => void;
  nozzleMm: number;
  onNozzleChange: (v: number) => void;
  isGenerating: boolean;
  onGenerate: () => void;
}

export function LithophaneControlsPanel({
  analysis,
  shape,
  onShapeChange,
  widthMm,
  onWidthChange,
  minThicknessMm,
  onMinThicknessChange,
  maxThicknessMm,
  onMaxThicknessChange,
  frameMm,
  onFrameChange,
  curveAngleDeg,
  onCurveAngleChange,
  invertLuminance,
  onInvertLuminanceChange,
  autoContrast,
  onAutoContrastChange,
  resolution,
  onResolutionChange,
  nozzleMm,
  onNozzleChange,
  isGenerating,
  onGenerate,
}: LithophaneControlsPanelProps) {
  const uid = useId();
  const estHeightMm = analysis
    ? Math.round((widthMm / Math.max(0.2, Math.min(5.0, analysis.aspect_ratio))) * 10) / 10
    : null;

  return (
    <div className="space-y-5">
      <section className="space-y-2.5">
        <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
          <SunMedium className="w-3.5 h-3.5" aria-hidden="true" />
          2. Formato da Litofania
        </h3>

        <div className="grid grid-cols-3 gap-1.5">
          {(
            [
              { id: 'curved', label: 'Arco Curvo', desc: 'Fica em pé só' },
              { id: 'flat', label: 'Placa Plana', desc: 'Quadro reto' },
              { id: 'cylinder', label: 'Luminária 360°', desc: 'Abajur fechado' },
            ] as const
          ).map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onShapeChange(item.id)}
              aria-pressed={shape === item.id}
              className="rounded-lg border p-2 text-left transition-colors cursor-pointer min-h-[48px]"
              style={
                shape === item.id
                  ? {
                      borderColor: 'var(--maker-accent)',
                      backgroundColor:
                        'color-mix(in srgb, var(--maker-accent) 14%, transparent)',
                    }
                  : {
                      borderColor: 'var(--maker-border)',
                      backgroundColor: 'var(--maker-bg-elevated)',
                    }
              }
            >
              <span className="block text-xs font-semibold leading-tight">{item.label}</span>
              <span className="block text-[10px] maker-text-muted mt-0.5 leading-tight">
                {item.desc}
              </span>
            </button>
          ))}
        </div>

        <div className="maker-surface-elevated border rounded-xl p-3 space-y-3">
          <div>
            <div className="flex items-center justify-between text-xs mb-1">
              <label htmlFor={`${uid}-w`} className="font-medium">
                {shape === 'cylinder' ? 'Perímetro da luminária' : 'Largura da foto'}
              </label>
              <span className="font-mono font-semibold">
                {widthMm} mm {estHeightMm ? `(altura ≈ ${estHeightMm} mm)` : ''}
              </span>
            </div>
            <input
              id={`${uid}-w`}
              type="range"
              min={45}
              max={220}
              step={5}
              value={widthMm}
              onChange={(e) => onWidthChange(Number(e.target.value))}
              className="w-full cursor-pointer"
            />
          </div>

          {shape === 'curved' && (
            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-angle`} className="font-medium">
                  Ângulo da curvatura
                </label>
                <span className="font-mono font-semibold">{curveAngleDeg}°</span>
              </div>
              <input
                id={`${uid}-angle`}
                type="range"
                min={60}
                max={180}
                step={5}
                value={curveAngleDeg}
                onChange={(e) => onCurveAngleChange(Number(e.target.value))}
                className="w-full cursor-pointer"
              />
            </div>
          )}

          <div className="grid grid-cols-2 gap-3">
            <div>
              <div className="flex justify-between text-[11px] mb-1">
                <label htmlFor={`${uid}-tmin`}>Espessura mín. (luz)</label>
                <span className="font-mono font-semibold">{minThicknessMm.toFixed(1)} mm</span>
              </div>
              <input
                id={`${uid}-tmin`}
                type="range"
                min={0.6}
                max={1.6}
                step={0.1}
                value={minThicknessMm}
                onChange={(e) => onMinThicknessChange(Number(e.target.value))}
                className="w-full cursor-pointer"
              />
            </div>

            <div>
              <div className="flex justify-between text-[11px] mb-1">
                <label htmlFor={`${uid}-tmax`}>Espessura máx. (sombra)</label>
                <span className="font-mono font-semibold">{maxThicknessMm.toFixed(1)} mm</span>
              </div>
              <input
                id={`${uid}-tmax`}
                type="range"
                min={2.0}
                max={5.0}
                step={0.2}
                value={maxThicknessMm}
                onChange={(e) => onMaxThicknessChange(Number(e.target.value))}
                className="w-full cursor-pointer"
              />
            </div>
          </div>

          <div>
            <div className="flex justify-between text-xs mb-1">
              <label htmlFor={`${uid}-frame`} className="font-medium">
                Moldura estrutural
              </label>
              <span className="font-mono font-semibold">
                {frameMm === 0 ? 'Sem moldura' : `${frameMm.toFixed(1)} mm`}
              </span>
            </div>
            <input
              id={`${uid}-frame`}
              type="range"
              min={0}
              max={10}
              step={0.5}
              value={frameMm}
              onChange={(e) => onFrameChange(Number(e.target.value))}
              className="w-full cursor-pointer"
            />
          </div>

          <div className="grid grid-cols-2 gap-2">
            <div>
              <label htmlFor={`${uid}-res`} className="block text-xs font-medium mb-1">
                Resolução da malha
              </label>
              <select
                id={`${uid}-res`}
                value={resolution}
                onChange={(e) => onResolutionChange(e.target.value as LithophaneResolution)}
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
              >
                <option value="draft">Rápida (preview)</option>
                <option value="standard">Padrão (alta nitidez)</option>
                <option value="high">Ultra HD (foto detalhada)</option>
              </select>
            </div>

            <div>
              <label htmlFor={`${uid}-nozzle`} className="block text-xs font-medium mb-1">
                Bico (DFM)
              </label>
              <select
                id={`${uid}-nozzle`}
                value={nozzleMm}
                onChange={(e) => onNozzleChange(Number(e.target.value))}
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
              >
                <option value={0.2}>0.2 mm (detalhe fino)</option>
                <option value={0.4}>0.4 mm (padrão)</option>
                <option value={0.6}>0.6 mm</option>
              </select>
            </div>
          </div>

          <div
            className="pt-2 border-t space-y-2"
            style={{ borderColor: 'var(--maker-border)' }}
          >
            <label htmlFor={`${uid}-contrast`} className="flex items-center gap-2 text-xs cursor-pointer">
              <input
                id={`${uid}-contrast`}
                type="checkbox"
                checked={autoContrast}
                onChange={(e) => onAutoContrastChange(e.target.checked)}
              />
              <span>Auto-contraste adaptativo (CLAHE — recomendado)</span>
            </label>

            <label htmlFor={`${uid}-inv`} className="flex items-center gap-2 text-xs cursor-pointer">
              <input
                id={`${uid}-inv`}
                type="checkbox"
                checked={invertLuminance}
                onChange={(e) => onInvertLuminanceChange(e.target.checked)}
              />
              <span>Inverter relevo (imagem positiva / baixo-relevo opaco)</span>
            </label>
          </div>
        </div>
      </section>

      {analysis?.is_svg && (
        <p
          className="text-xs rounded-lg border p-2.5"
          style={{ borderColor: 'var(--maker-warning)', color: 'var(--maker-warning)' }}
        >
          Litofania requer uma foto PNG, JPG ou WebP. Envie uma imagem acima para gerar.
        </p>
      )}

      <button
        type="button"
        onClick={onGenerate}
        disabled={!analysis || analysis.is_svg || isGenerating}
        className="w-full maker-btn-primary rounded-xl py-2.5 px-4 text-sm font-bold flex items-center justify-center gap-2 shadow-sm transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
      >
        <Play className="w-4 h-4" aria-hidden="true" />
        {isGenerating ? 'Gerando malha de litofania...' : 'Gerar Litofania 3D (STL + 3MF)'}
      </button>
    </div>
  );
}
