import { useId } from 'react';
import { Flower2, Sparkles, Settings } from 'lucide-react';
import type {
  AnalyzeLogoResponse,
  PlanterConfig,
  SystemCapabilities,
  VolumetricJobStatus,
  VolumetricProvider,
  VolumetricQualityPreset,
} from '../../../../types/makerStudio';

interface VolumetricControlsPanelProps {
  analysis: AnalyzeLogoResponse | null;
  capabilities: SystemCapabilities | null;
  provider: VolumetricProvider;
  onProviderChange: (p: VolumetricProvider) => void;
  prompt: string;
  onPromptChange: (v: string) => void;
  targetHeightMm: number;
  onTargetHeightChange: (v: number) => void;
  depthScale: number;
  onDepthScaleChange: (v: number) => void;
  doubleSided: boolean;
  onDoubleSidedChange: (v: boolean) => void;
  addFlatBase: boolean;
  onAddFlatBaseChange: (v: boolean) => void;
  basePedestalMm: number;
  onBasePedestalChange: (v: number) => void;
  removeBackground: boolean;
  onRemoveBackgroundChange: (v: boolean) => void;
  smoothing: number;
  onSmoothingChange: (v: number) => void;
  qualityPreset: VolumetricQualityPreset;
  onQualityPresetChange: (q: VolumetricQualityPreset) => void;
  surfacePolish: number;
  onSurfacePolishChange: (v: number) => void;
  nozzleMm: number;
  onNozzleChange: (v: number) => void;
  planter: PlanterConfig;
  onPlanterChange: (patch: Partial<PlanterConfig>) => void;
  job: VolumetricJobStatus | null;
  isGenerating: boolean;
  onGenerate: () => void;
  onOpenSettings: () => void;
}

export function VolumetricControlsPanel({
  analysis,
  capabilities,
  provider,
  onProviderChange,
  prompt,
  onPromptChange,
  targetHeightMm,
  onTargetHeightChange,
  depthScale,
  onDepthScaleChange,
  doubleSided,
  onDoubleSidedChange,
  addFlatBase,
  onAddFlatBaseChange,
  basePedestalMm,
  onBasePedestalChange,
  removeBackground,
  onRemoveBackgroundChange,
  smoothing,
  onSmoothingChange,
  qualityPreset,
  onQualityPresetChange,
  surfacePolish,
  onSurfacePolishChange,
  nozzleMm,
  onNozzleChange,
  planter,
  onPlanterChange,
  job,
  isGenerating,
  onGenerate,
  onOpenSettings,
}: VolumetricControlsPanelProps) {
  const uid = useId();
  const providers = capabilities?.providers ?? {};
  const isSculptSelected = provider === 'sculpt_local';
  const supportsTextOnly =
    provider === 'tripo3d' ||
    provider === 'meshy' ||
    (provider === 'auto' && Boolean(providers.tripo3d?.available || providers.meshy?.available));

  const canGenerate =
    !isGenerating &&
    ((Boolean(analysis) && !analysis?.is_svg) || (supportsTextOnly && prompt.trim().length > 2));

  return (
    <div className="space-y-5">
      <section className="space-y-2.5">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
            <Sparkles className="w-3.5 h-3.5" aria-hidden="true" />
            2. Motor 360° Volumétrico
          </h3>
          <button
            type="button"
            onClick={onOpenSettings}
            className="text-xs font-medium flex items-center gap-1 cursor-pointer min-h-[28px] px-2 rounded"
            style={{ color: 'var(--maker-accent)' }}
          >
            <Settings className="w-3 h-3" aria-hidden="true" />
            GPU/APIs
          </button>
        </div>

        <div className="maker-surface-elevated border rounded-xl p-3 space-y-3">
          <div>
            <label htmlFor={`${uid}-provider`} className="block text-xs font-medium mb-1">
              Provedor de Reconstrução 3D
            </label>
            <select
              id={`${uid}-provider`}
              value={provider}
              onChange={(e) => onProviderChange(e.target.value as VolumetricProvider)}
              className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
            >
              <option value="auto">Automático (melhor disponível)</option>
              <option value="sculpt_local">Escultura Volumétrica Local (Instantânea 2.5D)</option>
              <option value="hunyuan3d_local" disabled={!providers.hunyuan3d_local?.available}>
                Hunyuan3D-2mini GPU Local{' '}
                {providers.hunyuan3d_local?.available ? '✓' : '(instale na RTX 4060)'}
              </option>
              <option value="triposr_local" disabled={!providers.triposr_local?.available}>
                TripoSR GPU Local {providers.triposr_local?.available ? '✓' : '(não instalado)'}
              </option>
              <option value="tripo3d" disabled={!providers.tripo3d?.available}>
                Tripo3D Cloud API (Imagem ou Texto){' '}
                {providers.tripo3d?.available ? '✓' : '(adicione API Key)'}
              </option>
              <option value="meshy" disabled={!providers.meshy?.available}>
                Meshy Cloud API (Imagem ou Texto){' '}
                {providers.meshy?.available ? '✓' : '(adicione API Key)'}
              </option>
            </select>
            <p className="text-[11px] maker-text-muted mt-1.5 leading-relaxed">
              {provider === 'auto'
                ? 'Usa Hunyuan3D-2mini local na RTX 4060 ou Tripo3D/Meshy API quando disponíveis; sem eles, aplica Escultura Volumétrica Local.'
                : (providers[provider]?.description ?? '')}
            </p>
          </div>

          {(provider === 'hunyuan3d_local' ||
            (provider === 'auto' && Boolean(providers.hunyuan3d_local?.available))) && (
            <div>
              <label htmlFor={`${uid}-quality`} className="block text-xs font-medium mb-1">
                Qualidade da Malha GPU (Hunyuan3D)
              </label>
              <select
                id={`${uid}-quality`}
                name="quality_preset"
                value={qualityPreset}
                onChange={(e) => onQualityPresetChange(e.target.value as VolumetricQualityPreset)}
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
              >
                <option value="turbo">Rápida — Turbo (5 passos, ~15s)</option>
                <option value="high">Alta — 2mini Completo (35 passos, octree 384, ~45s)</option>
                <option value="ultra">
                  Ultra Estúdio — Hunyuan3D-2 Full (50 passos, octree 400, ~2 min)
                </option>
              </select>
              <p className="text-[11px] maker-text-muted mt-1 leading-snug">
                Alta e Ultra usam difusão completa sem aproximação FlashVDM para superfícies bem
                mais lisas e detalhes nítidos.
              </p>
            </div>
          )}

          <div>
            <div className="flex items-center justify-between text-xs mb-1">
              <label htmlFor={`${uid}-polish`} className="font-medium">
                Polimento de superfície (estilo argila)
              </label>
              <span className="font-mono font-semibold">
                {surfacePolish === 0 ? 'Desligado' : `Nível ${surfacePolish}`}
              </span>
            </div>
            <input
              id={`${uid}-polish`}
              name="surface_polish"
              type="range"
              min={0}
              max={5}
              step={1}
              value={surfacePolish}
              onChange={(e) => onSurfacePolishChange(Number(e.target.value))}
              className="w-full cursor-pointer"
            />
          </div>

          {supportsTextOnly && (
            <div>
              <label htmlFor={`${uid}-prompt`} className="block text-xs font-medium mb-1">
                Prompt Texto → 3D (opcional se enviar imagem)
              </label>
              <textarea
                id={`${uid}-prompt`}
                rows={2}
                value={prompt}
                onChange={(e) => onPromptChange(e.target.value)}
                placeholder="Ex.: Stylized figurine standing on flat base, clean 3D printable sculpt"
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs resize-y"
              />
            </div>
          )}

          <div>
            <div className="flex items-center justify-between text-xs mb-1">
              <label htmlFor={`${uid}-height`} className="font-medium">
                Altura final do modelo
              </label>
              <span className="font-mono font-semibold">{targetHeightMm} mm</span>
            </div>
            <input
              id={`${uid}-height`}
              type="range"
              min={25}
              max={220}
              step={5}
              value={targetHeightMm}
              onChange={(e) => onTargetHeightChange(Number(e.target.value))}
              className="w-full cursor-pointer"
            />
          </div>

          {(isSculptSelected || provider === 'auto') && (
            <>
              <div>
                <div className="flex items-center justify-between text-xs mb-1">
                  <label htmlFor={`${uid}-depth`} className="font-medium">
                    Volume / inflação orgânica
                  </label>
                  <span className="font-mono font-semibold">{depthScale.toFixed(1)}×</span>
                </div>
                <input
                  id={`${uid}-depth`}
                  type="range"
                  min={0.4}
                  max={2.2}
                  step={0.1}
                  value={depthScale}
                  onChange={(e) => onDepthScaleChange(Number(e.target.value))}
                  className="w-full cursor-pointer"
                />
              </div>

              <div>
                <div className="flex items-center justify-between text-xs mb-1">
                  <label htmlFor={`${uid}-smooth`} className="font-medium">
                    Suavização de superfície
                  </label>
                  <span className="font-mono font-semibold">Nível {smoothing}</span>
                </div>
                <input
                  id={`${uid}-smooth`}
                  type="range"
                  min={0}
                  max={6}
                  step={1}
                  value={smoothing}
                  onChange={(e) => onSmoothingChange(Number(e.target.value))}
                  className="w-full cursor-pointer"
                />
              </div>

              <label htmlFor={`${uid}-double`} className="flex items-center gap-2 text-xs cursor-pointer">
                <input
                  id={`${uid}-double`}
                  type="checkbox"
                  checked={doubleSided}
                  onChange={(e) => onDoubleSidedChange(e.target.checked)}
                />
                <span>Dupla face (frente e verso simétricos)</span>
              </label>
            </>
          )}

          <div
            className="pt-2 border-t space-y-2.5"
            style={{ borderColor: 'var(--maker-border)' }}
          >
            <div>
              <label htmlFor={`${uid}-nozzle`} className="block text-xs font-medium mb-1">
                Bico da impressora (análise DFM)
              </label>
              <select
                id={`${uid}-nozzle`}
                value={nozzleMm}
                onChange={(e) => onNozzleChange(Number(e.target.value))}
                className="w-full rounded-lg border maker-surface-panel px-2.5 py-1.5 text-xs min-h-[36px]"
              >
                <option value={0.2}>0.2 mm (miniaturas)</option>
                <option value={0.4}>0.4 mm (padrão)</option>
                <option value={0.6}>0.6 mm</option>
              </select>
            </div>

            <label htmlFor={`${uid}-rmbg`} className="flex items-center gap-2 text-xs cursor-pointer">
              <input
                id={`${uid}-rmbg`}
                type="checkbox"
                checked={removeBackground}
                onChange={(e) => onRemoveBackgroundChange(e.target.checked)}
              />
              <span>Remover fundo antes de reconstruir</span>
            </label>

            <fieldset
              className="pt-2.5 border-t space-y-2.5"
              style={{ borderColor: 'var(--maker-border)' }}
            >
              <legend className="text-[11px] font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5 px-0.5">
                <Flower2 className="w-3.5 h-3.5" aria-hidden="true" />
                Modo Vasinho / Cachepô (Cavidade CAD)
              </legend>

              <div className="flex items-start gap-2">
                <input
                  id={`${uid}-planter-enabled`}
                  name="planter_enabled"
                  type="checkbox"
                  checked={planter.enabled}
                  aria-describedby={`${uid}-planter-help`}
                  onChange={(e) => {
                    const enabled = e.target.checked;
                    onPlanterChange({ enabled });
                    if (enabled && targetHeightMm === 100) {
                      onTargetHeightChange(60);
                    }
                  }}
                  className="mt-0.5 cursor-pointer"
                />
                <div className="space-y-0.5">
                  <label
                    htmlFor={`${uid}-planter-enabled`}
                    className="text-xs font-semibold cursor-pointer block"
                  >
                    Escavar cavidade circular de vasinho
                  </label>
                  <p id={`${uid}-planter-help`} className="text-[11px] maker-text-muted leading-snug">
                    Nivela a base em Z = 0 sem pedestal e escava o interior liso com parede segura
                    via manifold3d.
                  </p>
                </div>
              </div>

              {planter.enabled && (
                <div className="pl-4 space-y-3 pt-1">
                  <div className="flex flex-wrap gap-1.5">
                    <button
                      type="button"
                      onClick={() => {
                        onTargetHeightChange(60);
                        onPlanterChange({
                          cavity_diameter_mm: 56,
                          wall_min_mm: 4.5,
                          floor_thickness_mm: 3.5,
                          drainage_hole_mm: 0,
                          rim_flatten_mm: 1.5,
                          rim_chamfer_mm: 1.5,
                        });
                      }}
                      className="text-[11px] font-medium px-2 py-1 rounded-md border maker-surface-panel cursor-pointer"
                    >
                      Cozy 60 mm
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        onTargetHeightChange(65);
                        onPlanterChange({
                          cavity_diameter_mm: 58,
                          wall_min_mm: 4.5,
                          floor_thickness_mm: 3.5,
                          drainage_hole_mm: 10,
                          rim_flatten_mm: 1.5,
                          rim_chamfer_mm: 1.5,
                        });
                      }}
                      className="text-[11px] font-medium px-2 py-1 rounded-md border maker-surface-panel cursor-pointer"
                    >
                      Pote 6 + Furo
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        onTargetHeightChange(90);
                        onPlanterChange({
                          cavity_diameter_mm: 78,
                          wall_min_mm: 5.5,
                          floor_thickness_mm: 4.0,
                          drainage_hole_mm: 0,
                          rim_flatten_mm: 2.0,
                          rim_chamfer_mm: 2.0,
                        });
                      }}
                      className="text-[11px] font-medium px-2 py-1 rounded-md border maker-surface-panel cursor-pointer"
                    >
                      Grande 90 mm
                    </button>
                  </div>

                  <div>
                    <div className="flex items-center justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-planter-diam`}>Diâmetro alvo da boca</label>
                      <span className="font-mono font-semibold">
                        {planter.cavity_diameter_mm.toFixed(0)} mm
                      </span>
                    </div>
                    <input
                      id={`${uid}-planter-diam`}
                      name="planter_cavity_diameter_mm"
                      type="range"
                      min={24}
                      max={140}
                      step={2}
                      value={planter.cavity_diameter_mm}
                      onChange={(e) =>
                        onPlanterChange({ cavity_diameter_mm: Number(e.target.value) })
                      }
                      className="w-full cursor-pointer"
                    />
                  </div>

                  <div>
                    <div className="flex items-center justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-planter-wall`}>Parede mínima segura</label>
                      <span className="font-mono font-semibold">
                        {planter.wall_min_mm.toFixed(1)} mm
                      </span>
                    </div>
                    <input
                      id={`${uid}-planter-wall`}
                      name="planter_wall_min_mm"
                      type="range"
                      min={2.4}
                      max={10.0}
                      step={0.5}
                      value={planter.wall_min_mm}
                      onChange={(e) => onPlanterChange({ wall_min_mm: Number(e.target.value) })}
                      className="w-full cursor-pointer"
                    />
                  </div>

                  <div>
                    <div className="flex items-center justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-planter-floor`}>Espessura do fundo</label>
                      <span className="font-mono font-semibold">
                        {planter.floor_thickness_mm.toFixed(1)} mm
                      </span>
                    </div>
                    <input
                      id={`${uid}-planter-floor`}
                      name="planter_floor_thickness_mm"
                      type="range"
                      min={2.0}
                      max={8.0}
                      step={0.5}
                      value={planter.floor_thickness_mm}
                      onChange={(e) =>
                        onPlanterChange({ floor_thickness_mm: Number(e.target.value) })
                      }
                      className="w-full cursor-pointer"
                    />
                  </div>

                  <div>
                    <div className="flex items-center justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-planter-drain`}>
                        Furo de drenagem (0 = fechado)
                      </label>
                      <span className="font-mono font-semibold">
                        {planter.drainage_hole_mm <= 0.1
                          ? 'Fechado'
                          : `${planter.drainage_hole_mm.toFixed(0)} mm`}
                      </span>
                    </div>
                    <input
                      id={`${uid}-planter-drain`}
                      name="planter_drainage_hole_mm"
                      type="range"
                      min={0}
                      max={18}
                      step={2}
                      value={planter.drainage_hole_mm}
                      onChange={(e) => onPlanterChange({ drainage_hole_mm: Number(e.target.value) })}
                      className="w-full cursor-pointer"
                    />
                  </div>

                  <div>
                    <div className="flex items-center justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-planter-rim`}>
                        Nivelar borda superior (0 = manter orelhas/topo)
                      </label>
                      <span className="font-mono font-semibold">
                        {planter.rim_flatten_mm.toFixed(1)} mm
                      </span>
                    </div>
                    <input
                      id={`${uid}-planter-rim`}
                      name="planter_rim_flatten_mm"
                      type="range"
                      min={0}
                      max={6.0}
                      step={0.5}
                      value={planter.rim_flatten_mm}
                      onChange={(e) => onPlanterChange({ rim_flatten_mm: Number(e.target.value) })}
                      className="w-full cursor-pointer"
                    />
                  </div>
                </div>
              )}
            </fieldset>

            {!planter.enabled && (
              <>
                <label
                  htmlFor={`${uid}-base`}
                  className="flex items-center gap-2 text-xs font-medium cursor-pointer"
                >
                  <input
                    id={`${uid}-base`}
                    type="checkbox"
                    checked={addFlatBase}
                    onChange={(e) => onAddFlatBaseChange(e.target.checked)}
                  />
                  <span>Preparar base plana para impressão 3D</span>
                </label>

                {addFlatBase && (
                  <div className="pl-5">
                    <div className="flex items-center justify-between text-[11px] mb-1">
                      <label htmlFor={`${uid}-pedestal`}>
                        Altura do pedestal (0 = só cortar fundo plano)
                      </label>
                      <span className="font-mono font-semibold">{basePedestalMm.toFixed(1)} mm</span>
                    </div>
                    <input
                      id={`${uid}-pedestal`}
                      type="range"
                      min={0}
                      max={8}
                      step={0.5}
                      value={basePedestalMm}
                      onChange={(e) => onBasePedestalChange(Number(e.target.value))}
                      className="w-full cursor-pointer"
                    />
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      </section>

      {analysis?.is_svg && !supportsTextOnly && (
        <p
          className="text-xs rounded-lg border p-2.5"
          style={{ borderColor: 'var(--maker-warning)', color: 'var(--maker-warning)' }}
        >
          Você enviou um SVG vetorial. Para reconstrução 360°, envie uma imagem PNG, JPG ou WebP —
          ou volte para Logos &amp; CAD.
        </p>
      )}

      {isGenerating && job && (
        <div className="maker-surface-elevated border rounded-xl p-3 space-y-2">
          <div className="flex items-center justify-between text-xs">
            <label htmlFor={`${uid}-progress`} className="font-medium truncate pr-2">
              {job.message}
            </label>
            <span className="font-mono font-semibold">{job.progress}%</span>
          </div>
          <progress
            id={`${uid}-progress`}
            max={100}
            value={job.progress}
            className="maker-progress w-full"
          />
        </div>
      )}

      <button
        type="button"
        onClick={onGenerate}
        disabled={!canGenerate}
        className="w-full maker-btn-primary rounded-xl py-2.5 px-4 text-sm font-bold flex items-center justify-center gap-2 shadow-sm transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
      >
        <Sparkles className="w-4 h-4" aria-hidden="true" />
        {isGenerating ? 'Reconstruindo objeto 3D...' : 'Gerar Objeto 3D 360° (STL + 3MF)'}
      </button>
    </div>
  );
}
