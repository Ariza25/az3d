import { useCallback, useEffect, useState } from 'react';
import {
  AlertCircle,
  Box,
  Cpu,
  Flower2,
  RefreshCw,
  Settings,
  Sparkles,
  SunMedium,
  Zap,
} from 'lucide-react';
import { useTheme } from '../../../../context/ThemeContext';
import {
  analyzeMakerImage,
  fetchMakerHealth,
  generateMakerCozyPlanter3D,
  generateMakerLithophane3D,
  generateMakerLogo3D,
  getSavedMakerEngineUrl,
  pollMakerVolumetricJob,
  saveMakerEngineUrl,
  startMakerVolumetric3D,
} from '../../../../services/api/makerStudio';
import type {
  AnalyzeLogoResponse,
  BasePlateConfig,
  ColorLayer,
  CookieCutterConfig,
  CozyPlanterRequest,
  DetailPreset,
  ExtrusionMode,
  GenerateModelResponse,
  KeychainConfig,
  LithophaneResolution,
  LithophaneShape,
  MakerStudioMode,
  PlanterConfig,
  SystemCapabilities,
  VolumetricJobStatus,
  VolumetricProvider,
  VolumetricQualityPreset,
} from '../../../../types/makerStudio';
import { CozyPlanterControlsPanel } from './CozyPlanterControlsPanel';
import { ExportBar } from './ExportBar';
import { LithophaneControlsPanel } from './LithophaneControlsPanel';
import { LogoControlsPanel } from './LogoControlsPanel';
import { SettingsDialog } from './SettingsDialog';
import { UploadDropzone } from './UploadDropzone';
import { Viewport3D } from './Viewport3D';
import { VolumetricControlsPanel } from './VolumetricControlsPanel';
import './makerStudio.css';

interface MakerStudioWorkspaceProps {
  onSwitchToBrowserQuick: () => void;
}

export function MakerStudioWorkspace({ onSwitchToBrowserQuick }: MakerStudioWorkspaceProps) {
  const { theme } = useTheme();
  const resolvedDark = theme === 'dark';

  const [engineUrl, setEngineUrl] = useState<string>(() => getSavedMakerEngineUrl());
  const [engineStatus, setEngineStatus] = useState<'checking' | 'online' | 'offline'>('checking');
  const [capabilities, setCapabilities] = useState<SystemCapabilities | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);

  const [mode, setMode] = useState<MakerStudioMode>('logo');

  // Image & analysis state
  const [analysis, setAnalysis] = useState<AnalyzeLogoResponse | null>(null);
  const [previewObjectUrl, setPreviewObjectUrl] = useState<string | null>(null);
  const [isAnalyzing, setIsAnalyzing] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [nozzleMm, setNozzleMm] = useState(0.4);

  // Logo CAD settings
  const [targetWidthMm, setTargetWidthMm] = useState(80);
  const [extrusionMode, setExtrusionMode] = useState<ExtrusionMode>('relief');
  const [inlayDepthMm, setInlayDepthMm] = useState(0.8);
  const [bevelMm, setBevelMm] = useState(0.2);
  const [detailPreset, setDetailPreset] = useState<DetailPreset>('balanced');
  const [maxColors, setMaxColors] = useState(4);
  const [removeBackground, setRemoveBackground] = useState(true);
  const [layers, setLayers] = useState<ColorLayer[]>([]);
  const [basePlate, setBasePlate] = useState<BasePlateConfig>({
    shape: 'outline',
    thickness_mm: 2.0,
    margin_mm: 3.0,
    corner_radius_mm: 4.0,
    color_hex: '#f4f4f5',
  });
  const [keychain, setKeychain] = useState<KeychainConfig>({
    enabled: false,
    position: 'top',
    outer_diameter_mm: 9.0,
    hole_diameter_mm: 4.5,
  });
  const [cookieCutter, setCookieCutter] = useState<CookieCutterConfig>({
    blade_height_mm: 14.0,
    blade_thickness_mm: 0.9,
    handle_width_mm: 4.0,
    handle_height_mm: 3.0,
    include_inner_stamp: false,
    inner_stamp_recess_mm: 3.0,
  });

  // Lithophane settings
  const [lithoShape, setLithoShape] = useState<LithophaneShape>('curved');
  const [lithoWidthMm, setLithoWidthMm] = useState(110);
  const [lithoMinT, setLithoMinT] = useState(0.8);
  const [lithoMaxT, setLithoMaxT] = useState(3.2);
  const [lithoFrameMm, setLithoFrameMm] = useState(3.0);
  const [lithoCurveDeg, setLithoCurveDeg] = useState(120);
  const [lithoInvert, setLithoInvert] = useState(false);
  const [lithoContrast, setLithoContrast] = useState(true);
  const [lithoRes, setLithoRes] = useState<LithophaneResolution>('standard');

  // Volumetric 360° settings
  const [volProvider, setVolProvider] = useState<VolumetricProvider>('auto');
  const [volPrompt, setVolPrompt] = useState('');
  const [volHeightMm, setVolHeightMm] = useState(100);
  const [volDepthScale, setVolDepthScale] = useState(1.1);
  const [volDoubleSided, setVolDoubleSided] = useState(true);
  const [volFlatBase, setVolFlatBase] = useState(true);
  const [volPedestalMm, setVolPedestalMm] = useState(2.5);
  const [volSmoothing, setVolSmoothing] = useState(2);
  const [volQualityPreset, setVolQualityPreset] = useState<VolumetricQualityPreset>('high');
  const [volSurfacePolish, setVolSurfacePolish] = useState(2);
  const [volPlanter, setVolPlanter] = useState<PlanterConfig>({
    enabled: false,
    cavity_diameter_mm: 56.0,
    wall_min_mm: 4.5,
    floor_thickness_mm: 3.5,
    drainage_hole_mm: 0.0,
    rim_flatten_mm: 1.5,
    rim_chamfer_mm: 1.5,
  });
  const [volJob, setVolJob] = useState<VolumetricJobStatus | null>(null);

  // Cozy Planter Parametric CAD SDF settings
  const [cozyPlanter, setCozyPlanter] = useState<CozyPlanterRequest>({
    theme: 'gamer',
    expression: 'happy',
    target_height_mm: 60,
    wall_thickness_mm: 5.2,
    floor_thickness_mm: 3.6,
    drainage_hole_mm: 0,
    detail_level: 'ultra',
    color_hex: '#8da86e',
    nozzle_mm: 0.4,
  });

  // Active 3D output
  const [model, setModel] = useState<GenerateModelResponse | null>(null);
  const [isGenerating, setIsGenerating] = useState(false);

  const checkEngineHealth = useCallback(
    async (overrideUrl?: string): Promise<boolean> => {
      const targetUrl = overrideUrl ?? engineUrl;
      setEngineStatus('checking');
      try {
        const res = await fetchMakerHealth(targetUrl);
        setCapabilities(res.system);
        setEngineStatus('online');
        return true;
      } catch {
        setCapabilities(null);
        setEngineStatus('offline');
        return false;
      }
    },
    [engineUrl]
  );

  useEffect(() => {
    void checkEngineHealth(engineUrl);
  }, [checkEngineHealth, engineUrl]);

  useEffect(() => {
    return () => {
      if (previewObjectUrl) URL.revokeObjectURL(previewObjectUrl);
    };
  }, [previewObjectUrl]);

  const handleEngineUrlChange = (nextUrl: string) => {
    const saved = saveMakerEngineUrl(nextUrl);
    setEngineUrl(saved);
  };

  const runLogoGenerate = useCallback(
    async (overrideAnalysis?: AnalyzeLogoResponse, overrideLayers?: ColorLayer[]) => {
      const targetAnalysis = overrideAnalysis ?? analysis;
      const targetLayers = overrideLayers ?? layers;
      if (!targetAnalysis) return;

      setIsGenerating(true);
      setErrorMsg(null);
      try {
        const res = await generateMakerLogo3D(engineUrl, {
          image_id: targetAnalysis.image_id,
          target_width_mm: targetWidthMm,
          extrusion_mode: extrusionMode,
          inlay_depth_mm: inlayDepthMm,
          bevel_mm: bevelMm,
          detail_preset: detailPreset,
          remove_background: removeBackground,
          max_colors: maxColors,
          nozzle_mm: nozzleMm,
          layers: targetLayers,
          base_plate: basePlate,
          keychain,
          cookie_cutter: cookieCutter,
        });
        setModel(res);
      } catch (err) {
        setErrorMsg(err instanceof Error ? err.message : 'Erro ao gerar modelo 3D.');
      } finally {
        setIsGenerating(false);
      }
    },
    [
      engineUrl,
      analysis,
      layers,
      targetWidthMm,
      extrusionMode,
      inlayDepthMm,
      bevelMm,
      detailPreset,
      removeBackground,
      maxColors,
      nozzleMm,
      basePlate,
      keychain,
      cookieCutter,
    ]
  );

  const handleLithophaneGenerate = async (overrideAnalysis?: AnalyzeLogoResponse) => {
    const targetAnalysis = overrideAnalysis ?? analysis;
    if (!targetAnalysis) return;

    setIsGenerating(true);
    setErrorMsg(null);
    try {
      const res = await generateMakerLithophane3D(engineUrl, {
        image_id: targetAnalysis.image_id,
        shape: lithoShape,
        width_mm: lithoWidthMm,
        min_thickness_mm: lithoMinT,
        max_thickness_mm: lithoMaxT,
        frame_mm: lithoFrameMm,
        curve_angle_deg: lithoCurveDeg,
        invert_luminance: lithoInvert,
        auto_contrast: lithoContrast,
        resolution: lithoRes,
        nozzle_mm: nozzleMm,
      });
      setModel(res);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Erro ao gerar litofania 3D.');
    } finally {
      setIsGenerating(false);
    }
  };

  const handleFileSelected = async (file: File) => {
    setErrorMsg(null);
    setIsAnalyzing(true);
    const objUrl = URL.createObjectURL(file);
    setPreviewObjectUrl((prev) => {
      if (prev) URL.revokeObjectURL(prev);
      return objUrl;
    });

    try {
      const result = await analyzeMakerImage(engineUrl, {
        file,
        maxColors,
        removeBackground,
      });
      setAnalysis(result);
      setLayers(result.layers);
      setEngineStatus('online');

      if (mode === 'logo') {
        setIsAnalyzing(false);
        await runLogoGenerate(result, result.layers);
        return;
      }
      if (mode === 'lithophane' && !result.is_svg) {
        setIsAnalyzing(false);
        await handleLithophaneGenerate(result);
        return;
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Erro ao analisar imagem.');
    } finally {
      setIsAnalyzing(false);
    }
  };

  const handleReanalyze = async () => {
    if (!analysis) return;
    setErrorMsg(null);
    setIsAnalyzing(true);
    try {
      const result = await analyzeMakerImage(engineUrl, {
        imageId: analysis.image_id,
        maxColors,
        removeBackground,
      });
      setAnalysis(result);
      setLayers(result.layers);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Erro ao reanalisar imagem.');
    } finally {
      setIsAnalyzing(false);
    }
  };

  const handleCozyPlanterGenerate = async () => {
    setErrorMsg(null);
    setIsGenerating(true);
    try {
      const res = await generateMakerCozyPlanter3D(engineUrl, {
        ...cozyPlanter,
        nozzle_mm: nozzleMm,
      });
      setModel(res);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Erro ao gerar vasinho Cozy 3D.');
    } finally {
      setIsGenerating(false);
    }
  };

  const handleVolumetricGenerate = async () => {
    setErrorMsg(null);
    setIsGenerating(true);
    setVolJob(null);

    try {
      const started = await startMakerVolumetric3D(engineUrl, {
        image_id: analysis && !analysis.is_svg ? analysis.image_id : null,
        prompt: volPrompt.trim() || null,
        provider: volProvider,
        target_height_mm: volHeightMm,
        depth_scale: volDepthScale,
        double_sided: volDoubleSided,
        add_flat_base: volFlatBase,
        base_pedestal_mm: volPedestalMm,
        remove_background: removeBackground,
        smoothing: volSmoothing,
        quality_preset: volQualityPreset,
        surface_polish: volSurfacePolish,
        nozzle_mm: nozzleMm,
        planter: volPlanter,
      });
      setVolJob(started);

      let current = started;
      while (current.status === 'queued' || current.status === 'running') {
        await new Promise((r) => setTimeout(r, 450));
        current = await pollMakerVolumetricJob(engineUrl, started.job_id);
        setVolJob(current);
      }

      if (current.status === 'completed' && current.result) {
        setModel(current.result);
      } else if (current.status === 'failed') {
        setErrorMsg(current.error ?? 'Falha na reconstrução volumétrica 3D.');
      }
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Erro ao iniciar geração 360°.');
    } finally {
      setIsGenerating(false);
    }
  };

  const gpuLabel = capabilities?.gpu_name
    ? `${capabilities.gpu_name.replace('NVIDIA GeForce ', '')} (${Math.round((capabilities.gpu_vram_mb ?? 0) / 1024)} GB)`
    : engineStatus === 'online'
      ? 'Maker Engine (CPU)'
      : engineStatus === 'checking'
        ? 'Conectando...'
        : 'Engine Offline';

  return (
    <div className="maker-studio rounded-2xl border maker-surface-panel overflow-hidden shadow-sm">
      {/* Studio Toolbar Header */}
      <div className="maker-surface-panel border-b px-4 py-3 flex flex-wrap items-center justify-between gap-3">
        <nav
          aria-label="Modo do Estúdio Maker 3D"
          className="maker-surface-elevated border rounded-lg p-1 flex flex-wrap items-center gap-1"
        >
          {(
            [
              { id: 'logo', label: 'Logos & CAD', Icon: Box },
              { id: 'lithophane', label: 'Litofania', Icon: SunMedium },
              { id: 'cozy_planter', label: 'Vasinhos Cozy', Icon: Flower2 },
              { id: 'volumetric', label: 'Objetos 360° (IA)', Icon: Sparkles },
            ] as const
          ).map(({ id, label, Icon }) => {
            const active = mode === id;
            return (
              <button
                key={id}
                type="button"
                onClick={() => setMode(id)}
                aria-pressed={active}
                className="px-3 py-1.5 rounded-md text-xs font-semibold flex items-center gap-1.5 transition-colors cursor-pointer min-h-[36px]"
                style={
                  active
                    ? { backgroundColor: 'var(--maker-accent)', color: 'var(--maker-accent-fg)' }
                    : { color: 'var(--maker-text-secondary)' }
                }
              >
                <Icon className="w-3.5 h-3.5" aria-hidden="true" />
                {label}
              </button>
            );
          })}
        </nav>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void checkEngineHealth()}
            title={`Status do Maker Engine (${engineUrl}) — clique para testar`}
            className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg border maker-surface-elevated text-xs font-medium cursor-pointer min-h-[36px]"
          >
            <span
              className="w-2 h-2 rounded-full shrink-0"
              style={{
                backgroundColor:
                  engineStatus === 'online'
                    ? 'var(--maker-success)'
                    : engineStatus === 'checking'
                      ? 'var(--maker-warning)'
                      : 'var(--maker-danger)',
              }}
            />
            <Cpu className="w-3.5 h-3.5 shrink-0 maker-text-muted" aria-hidden="true" />
            <span className="truncate max-w-[12rem]">{gpuLabel}</span>
          </button>

          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            aria-label="Abrir configurações do Maker Engine e IA"
            className="maker-surface-elevated border rounded-lg px-2.5 py-1.5 text-xs font-medium flex items-center gap-1.5 cursor-pointer min-h-[36px]"
          >
            <Settings className="w-4 h-4" aria-hidden="true" />
            <span className="hidden sm:inline">Configurações IA</span>
          </button>
        </div>
      </div>

      {/* Offline Engine Helper Banner */}
      {engineStatus === 'offline' && (
        <div
          className="px-4 py-3 border-b flex flex-wrap items-center justify-between gap-3 text-xs"
          style={{
            borderColor: 'var(--maker-border)',
            backgroundColor: 'color-mix(in srgb, var(--maker-warning) 10%, var(--maker-bg-elevated))',
          }}
        >
          <div className="flex items-start gap-2.5 min-w-0">
            <AlertCircle
              className="w-4 h-4 shrink-0 mt-0.5"
              style={{ color: 'var(--maker-warning)' }}
              aria-hidden="true"
            />
            <div className="space-y-0.5">
              <p className="font-semibold">
                Maker Engine local desconectado (<code className="font-mono">{engineUrl}</code>)
              </p>
              <p className="maker-text-muted leading-snug">
                Execute <code className="font-mono font-semibold">Iniciar-Maker-Engine.bat</code> na
                raiz do projeto <code className="font-mono">az3d</code> para ativar CAD manifold,
                Vasinhos Cozy SDF, análise DFM e IA 360° na GPU.
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={() => void checkEngineHealth()}
              className="maker-surface-panel border rounded-lg px-3 py-1.5 text-xs font-semibold flex items-center gap-1.5 cursor-pointer min-h-[34px]"
            >
              <RefreshCw className="w-3.5 h-3.5" aria-hidden="true" />
              Testar conexão
            </button>
            <button
              type="button"
              onClick={onSwitchToBrowserQuick}
              className="maker-surface-panel border rounded-lg px-3 py-1.5 text-xs font-semibold flex items-center gap-1.5 cursor-pointer min-h-[34px]"
              style={{ borderColor: 'var(--maker-accent)', color: 'var(--maker-accent)' }}
            >
              <Zap className="w-3.5 h-3.5" aria-hidden="true" />
              Usar Modo Rápido (Navegador)
            </button>
          </div>
        </div>
      )}

      {/* Main Split Workspace */}
      <div className="flex flex-col lg:flex-row min-h-[640px] lg:h-[740px]">
        {/* Left Studio Controls Sidebar */}
        <aside
          aria-label="Parâmetros de conversão 3D"
          className="maker-surface-panel border-b lg:border-b-0 lg:border-r w-full lg:w-[360px] xl:w-[395px] shrink-0 overflow-y-auto maker-scroll p-4 space-y-5"
        >
          {mode !== 'cozy_planter' && (
            <UploadDropzone
              engineUrl={engineUrl}
              analysis={analysis}
              previewObjectUrl={previewObjectUrl}
              isAnalyzing={isAnalyzing}
              onSelectFile={handleFileSelected}
            />
          )}

          {errorMsg && (
            <div
              role="alert"
              className="rounded-xl border px-3 py-2.5 text-xs flex items-start gap-2"
              style={{ borderColor: 'var(--maker-danger)', color: 'var(--maker-danger)' }}
            >
              <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
              <span>{errorMsg}</span>
            </div>
          )}

          {mode === 'logo' && (
            <LogoControlsPanel
              analysis={analysis}
              targetWidthMm={targetWidthMm}
              onTargetWidthChange={setTargetWidthMm}
              extrusionMode={extrusionMode}
              onExtrusionModeChange={setExtrusionMode}
              inlayDepthMm={inlayDepthMm}
              onInlayDepthChange={setInlayDepthMm}
              bevelMm={bevelMm}
              onBevelChange={setBevelMm}
              detailPreset={detailPreset}
              onDetailPresetChange={setDetailPreset}
              maxColors={maxColors}
              onMaxColorsChange={setMaxColors}
              nozzleMm={nozzleMm}
              onNozzleChange={setNozzleMm}
              removeBackground={removeBackground}
              onRemoveBackgroundChange={setRemoveBackground}
              onReanalyze={handleReanalyze}
              layers={layers}
              onLayerChange={(id, patch) =>
                setLayers((prev) => prev.map((l) => (l.id === id ? { ...l, ...patch } : l)))
              }
              basePlate={basePlate}
              onBasePlateChange={(patch) => setBasePlate((prev) => ({ ...prev, ...patch }))}
              keychain={keychain}
              onKeychainChange={(patch) => setKeychain((prev) => ({ ...prev, ...patch }))}
              cookieCutter={cookieCutter}
              onCookieCutterChange={(patch) => setCookieCutter((prev) => ({ ...prev, ...patch }))}
              isGenerating={isGenerating}
              isAnalyzing={isAnalyzing}
              onGenerate={() => void runLogoGenerate()}
            />
          )}

          {mode === 'lithophane' && (
            <LithophaneControlsPanel
              analysis={analysis}
              shape={lithoShape}
              onShapeChange={setLithoShape}
              widthMm={lithoWidthMm}
              onWidthChange={setLithoWidthMm}
              minThicknessMm={lithoMinT}
              onMinThicknessChange={setLithoMinT}
              maxThicknessMm={lithoMaxT}
              onMaxThicknessChange={setLithoMaxT}
              frameMm={lithoFrameMm}
              onFrameChange={setLithoFrameMm}
              curveAngleDeg={lithoCurveDeg}
              onCurveAngleChange={setLithoCurveDeg}
              invertLuminance={lithoInvert}
              onInvertLuminanceChange={setLithoInvert}
              autoContrast={lithoContrast}
              onAutoContrastChange={setLithoContrast}
              resolution={lithoRes}
              onResolutionChange={setLithoRes}
              nozzleMm={nozzleMm}
              onNozzleChange={setNozzleMm}
              isGenerating={isGenerating}
              onGenerate={() => void handleLithophaneGenerate()}
            />
          )}

          {mode === 'cozy_planter' && (
            <CozyPlanterControlsPanel
              config={cozyPlanter}
              onChange={(patch) => setCozyPlanter((prev) => ({ ...prev, ...patch }))}
              isGenerating={isGenerating}
              onGenerate={() => void handleCozyPlanterGenerate()}
            />
          )}

          {mode === 'volumetric' && (
            <VolumetricControlsPanel
              analysis={analysis}
              capabilities={capabilities}
              provider={volProvider}
              onProviderChange={setVolProvider}
              prompt={volPrompt}
              onPromptChange={setVolPrompt}
              targetHeightMm={volHeightMm}
              onTargetHeightChange={setVolHeightMm}
              depthScale={volDepthScale}
              onDepthScaleChange={setVolDepthScale}
              doubleSided={volDoubleSided}
              onDoubleSidedChange={setVolDoubleSided}
              addFlatBase={volFlatBase}
              onAddFlatBaseChange={setVolFlatBase}
              basePedestalMm={volPedestalMm}
              onBasePedestalChange={setVolPedestalMm}
              removeBackground={removeBackground}
              onRemoveBackgroundChange={setRemoveBackground}
              smoothing={volSmoothing}
              onSmoothingChange={setVolSmoothing}
              qualityPreset={volQualityPreset}
              onQualityPresetChange={setVolQualityPreset}
              surfacePolish={volSurfacePolish}
              onSurfacePolishChange={setVolSurfacePolish}
              nozzleMm={nozzleMm}
              onNozzleChange={setNozzleMm}
              planter={volPlanter}
              onPlanterChange={(patch) => setVolPlanter((prev) => ({ ...prev, ...patch }))}
              job={volJob}
              isGenerating={isGenerating}
              onGenerate={() => void handleVolumetricGenerate()}
              onOpenSettings={() => setSettingsOpen(true)}
            />
          )}
        </aside>

        {/* Main 3D Print-Bed Canvas + Export Dock */}
        <div className="flex-1 flex flex-col min-w-0 min-h-0">
          <Viewport3D
            engineUrl={engineUrl}
            model={model}
            isLoading={isGenerating}
            resolvedDark={resolvedDark}
          />
          <ExportBar engineUrl={engineUrl} model={model} />
        </div>
      </div>

      <SettingsDialog
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        engineUrl={engineUrl}
        onEngineUrlChange={handleEngineUrlChange}
        onTestConnection={checkEngineHealth}
        capabilities={capabilities}
        onCapabilitiesUpdated={setCapabilities}
      />
    </div>
  );
}
