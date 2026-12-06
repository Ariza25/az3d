import { useId } from 'react';
import { Layers, Play, SlidersHorizontal } from 'lucide-react';
import type {
  AnalyzeLogoResponse,
  BasePlateConfig,
  BasePlateShape,
  ColorLayer,
  CookieCutterConfig,
  DetailPreset,
  ExtrusionMode,
  KeychainConfig,
  KeychainPosition,
} from '../../../../types/makerStudio';

interface LogoControlsPanelProps {
  analysis: AnalyzeLogoResponse | null;
  targetWidthMm: number;
  onTargetWidthChange: (v: number) => void;
  extrusionMode: ExtrusionMode;
  onExtrusionModeChange: (v: ExtrusionMode) => void;
  inlayDepthMm: number;
  onInlayDepthChange: (v: number) => void;
  bevelMm: number;
  onBevelChange: (v: number) => void;
  detailPreset: DetailPreset;
  onDetailPresetChange: (v: DetailPreset) => void;
  maxColors: number;
  onMaxColorsChange: (v: number) => void;
  nozzleMm: number;
  onNozzleChange: (v: number) => void;
  removeBackground: boolean;
  onRemoveBackgroundChange: (v: boolean) => void;
  onReanalyze: () => void;
  layers: ColorLayer[];
  onLayerChange: (id: string, patch: Partial<ColorLayer>) => void;
  basePlate: BasePlateConfig;
  onBasePlateChange: (patch: Partial<BasePlateConfig>) => void;
  keychain: KeychainConfig;
  onKeychainChange: (patch: Partial<KeychainConfig>) => void;
  cookieCutter: CookieCutterConfig;
  onCookieCutterChange: (patch: Partial<CookieCutterConfig>) => void;
  isGenerating: boolean;
  isAnalyzing: boolean;
  onGenerate: () => void;
}

export function LogoControlsPanel({
  analysis,
  targetWidthMm,
  onTargetWidthChange,
  extrusionMode,
  onExtrusionModeChange,
  inlayDepthMm,
  onInlayDepthChange,
  bevelMm,
  onBevelChange,
  detailPreset,
  onDetailPresetChange,
  maxColors,
  onMaxColorsChange,
  nozzleMm,
  onNozzleChange,
  removeBackground,
  onRemoveBackgroundChange,
  onReanalyze,
  layers,
  onLayerChange,
  basePlate,
  onBasePlateChange,
  keychain,
  onKeychainChange,
  cookieCutter,
  onCookieCutterChange,
  isGenerating,
  isAnalyzing,
  onGenerate,
}: LogoControlsPanelProps) {
  const uid = useId();
  const estHeightMm = analysis
    ? Math.round((targetWidthMm / Math.max(0.1, analysis.aspect_ratio)) * 10) / 10
    : null;
  const isCookie = extrusionMode === 'cookie_cutter';
  const isMirroredStamp = extrusionMode === 'mirrored_stamp';

  return (
    <div className="space-y-5">
      {/* Preset de produto 3D */}
      <section className="space-y-2.5">
        <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
          <SlidersHorizontal className="w-3.5 h-3.5" aria-hidden="true" />
          2. Preset &amp; Dimensões (mm)
        </h3>

        <div className="grid grid-cols-2 sm:grid-cols-3 gap-1.5">
          {(
            [
              { id: 'relief', label: 'Relevo 3D', desc: 'Logo / placa elevada' },
              { id: 'flush_inlay', label: 'AMS Liso', desc: 'Embutido face plana' },
              { id: 'cookie_cutter', label: 'Cortador', desc: 'Biscoito / pasta' },
              { id: 'mirrored_stamp', label: 'Carimbo', desc: 'Espelhado auto.' },
              { id: 'stamp', label: 'Vazado', desc: 'Stencil / recorte' },
            ] as const
          ).map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onExtrusionModeChange(item.id)}
              aria-pressed={extrusionMode === item.id}
              className="rounded-lg border p-2 text-left transition-colors cursor-pointer min-h-[48px]"
              style={
                extrusionMode === item.id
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
              <label htmlFor={`${uid}-width`} className="font-medium">
                Tamanho maior lado
              </label>
              <span className="font-mono font-semibold">
                {targetWidthMm} mm {estHeightMm ? `(≈ ${estHeightMm} mm)` : ''}
              </span>
            </div>
            <input
              id={`${uid}-width`}
              type="range"
              min={20}
              max={240}
              step={1}
              value={targetWidthMm}
              onChange={(e) => onTargetWidthChange(Number(e.target.value))}
              className="w-full cursor-pointer"
            />
          </div>

          {extrusionMode === 'flush_inlay' && (
            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-inlay`} className="font-medium">
                  Profundidade do embutido AMS
                </label>
                <span className="font-mono font-semibold">{inlayDepthMm.toFixed(1)} mm</span>
              </div>
              <input
                id={`${uid}-inlay`}
                type="range"
                min={0.4}
                max={3.0}
                step={0.2}
                value={inlayDepthMm}
                onChange={(e) => onInlayDepthChange(Number(e.target.value))}
                className="w-full cursor-pointer"
              />
            </div>
          )}

          {(extrusionMode === 'relief' || isMirroredStamp) && (
            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-bevel`} className="font-medium">
                  Chanfro superior (Bevel)
                </label>
                <span className="font-mono font-semibold">
                  {bevelMm === 0 ? 'Reto' : `${bevelMm.toFixed(1)} mm`}
                </span>
              </div>
              <input
                id={`${uid}-bevel`}
                type="range"
                min={0}
                max={1.4}
                step={0.1}
                value={bevelMm}
                onChange={(e) => onBevelChange(Number(e.target.value))}
                className="w-full cursor-pointer"
              />
            </div>
          )}

          {isMirroredStamp && (
            <p
              className="text-[11px] rounded-lg border px-2.5 py-1.5"
              style={{ borderColor: 'var(--maker-accent)', color: 'var(--maker-accent)' }}
            >
              Espelhamento horizontal automático ativo: letras e logos saem invertidas na peça para
              carimbar corretamente.
            </p>
          )}

          {isCookie && (
            <div
              className="space-y-2.5 pt-2 border-t"
              style={{ borderColor: 'var(--maker-border)' }}
            >
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <div className="flex justify-between text-[11px] mb-1">
                    <label htmlFor={`${uid}-cch`}>Altura corte</label>
                    <span className="font-mono font-semibold">{cookieCutter.blade_height_mm} mm</span>
                  </div>
                  <input
                    id={`${uid}-cch`}
                    type="range"
                    min={8}
                    max={24}
                    step={1}
                    value={cookieCutter.blade_height_mm}
                    onChange={(e) =>
                      onCookieCutterChange({ blade_height_mm: Number(e.target.value) })
                    }
                    className="w-full cursor-pointer"
                  />
                </div>

                <div>
                  <div className="flex justify-between text-[11px] mb-1">
                    <label htmlFor={`${uid}-cct`}>Lâmina</label>
                    <span className="font-mono font-semibold">
                      {cookieCutter.blade_thickness_mm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    id={`${uid}-cct`}
                    type="range"
                    min={0.7}
                    max={2.0}
                    step={0.1}
                    value={cookieCutter.blade_thickness_mm}
                    onChange={(e) =>
                      onCookieCutterChange({ blade_thickness_mm: Number(e.target.value) })
                    }
                    className="w-full cursor-pointer"
                  />
                </div>

                <div>
                  <div className="flex justify-between text-[11px] mb-1">
                    <label htmlFor={`${uid}-cchw`}>Borda pega</label>
                    <span className="font-mono font-semibold">
                      {cookieCutter.handle_width_mm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    id={`${uid}-cchw`}
                    type="range"
                    min={2.0}
                    max={8.0}
                    step={0.5}
                    value={cookieCutter.handle_width_mm}
                    onChange={(e) =>
                      onCookieCutterChange({ handle_width_mm: Number(e.target.value) })
                    }
                    className="w-full cursor-pointer"
                  />
                </div>

                <div>
                  <div className="flex justify-between text-[11px] mb-1">
                    <label htmlFor={`${uid}-cchh`}>Esp. pega</label>
                    <span className="font-mono font-semibold">
                      {cookieCutter.handle_height_mm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    id={`${uid}-cchh`}
                    type="range"
                    min={1.6}
                    max={5.0}
                    step={0.2}
                    value={cookieCutter.handle_height_mm}
                    onChange={(e) =>
                      onCookieCutterChange({ handle_height_mm: Number(e.target.value) })
                    }
                    className="w-full cursor-pointer"
                  />
                </div>
              </div>

              <label htmlFor={`${uid}-ccinner`} className="flex items-center gap-2 text-xs cursor-pointer">
                <input
                  id={`${uid}-ccinner`}
                  type="checkbox"
                  checked={cookieCutter.include_inner_stamp}
                  onChange={(e) => onCookieCutterChange({ include_inner_stamp: e.target.checked })}
                />
                <span>Incluir relevo interno (marcador de detalhes na massa)</span>
              </label>
            </div>
          )}

          <div className="grid grid-cols-2 gap-2">
            <div>
              <label htmlFor={`${uid}-detail`} className="block text-xs font-medium mb-1">
                Fidelidade das curvas
              </label>
              <select
                id={`${uid}-detail`}
                value={detailPreset}
                onChange={(e) => onDetailPresetChange(e.target.value as DetailPreset)}
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
              >
                <option value="smooth">Suave (menos nós)</option>
                <option value="balanced">Equilibrado</option>
                <option value="sharp">Máximo detalhe</option>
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
                <option value={0.2}>0.2 mm (ultra fino)</option>
                <option value={0.4}>0.4 mm (padrão)</option>
                <option value={0.6}>0.6 mm</option>
                <option value={0.8}>0.8 mm</option>
              </select>
            </div>
          </div>

          {(!analysis || !analysis.is_svg) && (
            <div>
              <div className="flex items-center justify-between text-xs mb-1">
                <label htmlFor={`${uid}-colors`} className="font-medium">
                  Máximo de cores detectadas
                </label>
                <span className="font-mono font-semibold">{maxColors}</span>
              </div>
              <input
                id={`${uid}-colors`}
                type="range"
                min={1}
                max={8}
                step={1}
                value={maxColors}
                onChange={(e) => onMaxColorsChange(Number(e.target.value))}
                className="w-full cursor-pointer"
              />
            </div>
          )}

          {analysis && !analysis.is_svg && (
            <div
              className="flex items-center justify-between pt-1 border-t"
              style={{ borderColor: 'var(--maker-border)' }}
            >
              <label htmlFor={`${uid}-rmbg`} className="flex items-center gap-2 text-xs cursor-pointer">
                <input
                  id={`${uid}-rmbg`}
                  type="checkbox"
                  checked={removeBackground}
                  onChange={(e) => onRemoveBackgroundChange(e.target.checked)}
                />
                <span>Remover fundo automático</span>
              </label>
              <button
                type="button"
                onClick={onReanalyze}
                disabled={isAnalyzing}
                className="text-xs font-semibold px-2.5 py-1 rounded-md border maker-surface-panel cursor-pointer min-h-[28px] disabled:opacity-50"
              >
                Reanalisar
              </button>
            </div>
          )}
        </div>
      </section>

      {/* Camadas de Cor */}
      {layers.length > 0 && (
        <section className="space-y-2">
          <div className="flex items-center justify-between">
            <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
              <Layers className="w-3.5 h-3.5" aria-hidden="true" />
              3. Camadas de Cor ({layers.filter((l) => l.enabled).length}/{layers.length})
            </h3>
            <span className="text-[11px] maker-text-muted">Separadas no .3MF</span>
          </div>

          <ul className="space-y-1.5">
            {layers.map((layer) => {
              const chkId = `${uid}-chk-${layer.id}`;
              const hId = `${uid}-h-${layer.id}`;
              return (
                <li
                  key={layer.id}
                  className="maker-surface-elevated border rounded-lg p-2.5 space-y-2"
                  style={{ opacity: layer.enabled ? 1 : 0.6 }}
                >
                  <div className="flex items-center justify-between gap-2">
                    <label
                      htmlFor={chkId}
                      className="flex items-center gap-2 text-xs font-medium cursor-pointer min-w-0"
                    >
                      <input
                        id={chkId}
                        type="checkbox"
                        checked={layer.enabled}
                        onChange={(e) => onLayerChange(layer.id, { enabled: e.target.checked })}
                      />
                      <span
                        className="w-4 h-4 rounded border shrink-0"
                        style={{ backgroundColor: layer.hex, borderColor: 'var(--maker-border)' }}
                        aria-hidden="true"
                      />
                      <span className="truncate">{layer.name}</span>
                    </label>
                    <span className="text-[11px] font-mono maker-text-muted shrink-0">
                      {layer.area_pct}%
                    </span>
                  </div>

                  {layer.enabled && extrusionMode !== 'flush_inlay' && !isCookie && (
                    <div className="flex items-center gap-2 pl-5">
                      <label htmlFor={hId} className="text-[11px] maker-text-muted shrink-0">
                        Altura:
                      </label>
                      <input
                        id={hId}
                        type="range"
                        min={0.4}
                        max={12.0}
                        step={0.2}
                        value={layer.height_mm}
                        onChange={(e) => onLayerChange(layer.id, { height_mm: Number(e.target.value) })}
                        className="w-full cursor-pointer"
                      />
                      <span className="text-[11px] font-mono font-semibold w-12 text-right shrink-0">
                        {layer.height_mm.toFixed(1)} mm
                      </span>
                    </div>
                  )}
                </li>
              );
            })}
          </ul>
        </section>
      )}

      {/* Base de Apoio & Chaveiro */}
      {!isCookie && (
        <section className="space-y-2.5">
          <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted">
            4. Base &amp; Chaveiro
          </h3>
          <div className="maker-surface-elevated border rounded-xl p-3 space-y-3">
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label htmlFor={`${uid}-baseshape`} className="block text-xs font-medium mb-1">
                  Formato da base
                </label>
                <select
                  id={`${uid}-baseshape`}
                  value={basePlate.shape}
                  onChange={(e) => onBasePlateChange({ shape: e.target.value as BasePlateShape })}
                  className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
                >
                  <option value="none">Sem base (apenas logo)</option>
                  <option value="outline">Contorno da logo</option>
                  <option value="rounded_rect">Placa arredondada</option>
                  <option value="circle">Medalha redonda</option>
                  <option value="rect">Placa retangular</option>
                </select>
              </div>

              <div>
                <label htmlFor={`${uid}-basecolor`} className="block text-xs font-medium mb-1">
                  Cor da base (3MF)
                </label>
                <div className="flex items-center gap-2 maker-surface-panel border rounded-lg px-2 py-1 min-h-[36px]">
                  <input
                    id={`${uid}-basecolor`}
                    type="color"
                    value={basePlate.color_hex}
                    onChange={(e) => onBasePlateChange({ color_hex: e.target.value })}
                    className="w-6 h-6 rounded cursor-pointer border-0 bg-transparent p-0"
                  />
                  <span className="text-xs font-mono maker-text-muted">{basePlate.color_hex}</span>
                </div>
              </div>
            </div>

            {basePlate.shape !== 'none' && (
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <div className="flex justify-between text-[11px] mb-1">
                    <label htmlFor={`${uid}-basethick`}>Espessura</label>
                    <span className="font-mono font-semibold">
                      {basePlate.thickness_mm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    id={`${uid}-basethick`}
                    type="range"
                    min={0.8}
                    max={10.0}
                    step={0.2}
                    value={basePlate.thickness_mm}
                    onChange={(e) => onBasePlateChange({ thickness_mm: Number(e.target.value) })}
                    className="w-full cursor-pointer"
                  />
                </div>

                <div>
                  <div className="flex justify-between text-[11px] mb-1">
                    <label htmlFor={`${uid}-basemargin`}>Margem</label>
                    <span className="font-mono font-semibold">
                      {basePlate.margin_mm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    id={`${uid}-basemargin`}
                    type="range"
                    min={0.5}
                    max={15.0}
                    step={0.5}
                    value={basePlate.margin_mm}
                    onChange={(e) => onBasePlateChange({ margin_mm: Number(e.target.value) })}
                    className="w-full cursor-pointer"
                  />
                </div>
              </div>
            )}

            <div
              className="pt-2 border-t space-y-2.5"
              style={{ borderColor: 'var(--maker-border)' }}
            >
              <label
                htmlFor={`${uid}-kc`}
                className="flex items-center gap-2 text-xs font-semibold cursor-pointer"
              >
                <input
                  id={`${uid}-kc`}
                  type="checkbox"
                  checked={keychain.enabled}
                  onChange={(e) => onKeychainChange({ enabled: e.target.checked })}
                />
                <span>Adicionar argola de chaveiro (furo passante)</span>
              </label>

              {keychain.enabled && (
                <div className="grid grid-cols-2 gap-2.5 pl-5">
                  <div className="col-span-2">
                    <label htmlFor={`${uid}-kcpos`} className="block text-[11px] maker-text-muted mb-1">
                      Posição da argola
                    </label>
                    <select
                      id={`${uid}-kcpos`}
                      value={keychain.position}
                      onChange={(e) =>
                        onKeychainChange({ position: e.target.value as KeychainPosition })
                      }
                      className="w-full rounded-lg border maker-surface-panel px-2.5 py-1 text-xs min-h-[32px]"
                    >
                      <option value="top">Topo central</option>
                      <option value="top_left">Topo esquerdo</option>
                      <option value="top_right">Topo direito</option>
                      <option value="left">Lateral esquerda</option>
                      <option value="right">Lateral direita</option>
                    </select>
                  </div>

                  <div>
                    <div className="flex justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-kcout`}>Externo</label>
                      <span className="font-mono">{keychain.outer_diameter_mm} mm</span>
                    </div>
                    <input
                      id={`${uid}-kcout`}
                      type="range"
                      min={6}
                      max={18}
                      step={0.5}
                      value={keychain.outer_diameter_mm}
                      onChange={(e) => onKeychainChange({ outer_diameter_mm: Number(e.target.value) })}
                      className="w-full cursor-pointer"
                    />
                  </div>

                  <div>
                    <div className="flex justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-kchole`}>Furo</label>
                      <span className="font-mono">{keychain.hole_diameter_mm} mm</span>
                    </div>
                    <input
                      id={`${uid}-kchole`}
                      type="range"
                      min={2}
                      max={12}
                      step={0.5}
                      value={keychain.hole_diameter_mm}
                      onChange={(e) => onKeychainChange({ hole_diameter_mm: Number(e.target.value) })}
                      className="w-full cursor-pointer"
                    />
                  </div>
                </div>
              )}
            </div>
          </div>
        </section>
      )}

      <button
        type="button"
        onClick={onGenerate}
        disabled={!analysis || isGenerating || isAnalyzing}
        className="w-full maker-btn-primary rounded-xl py-2.5 px-4 text-sm font-bold flex items-center justify-center gap-2 shadow-sm transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
      >
        <Play className="w-4 h-4" aria-hidden="true" />
        {isGenerating ? 'Extrudando malha CAD manifold...' : 'Gerar Modelo 3D (STL + 3MF)'}
      </button>
    </div>
  );
}
