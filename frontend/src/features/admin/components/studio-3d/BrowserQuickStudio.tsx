import React, { useState, useEffect, useRef } from 'react';
import {
  UploadCloud,
  Download,
  Trash2,
  Sparkles,
  Layers,
  Sun,
  RefreshCw,
  Lock,
  Unlock,
  Info,
  Sliders,
  FileCode,
  Scissors,
  KeyRound,
} from 'lucide-react';
import {
  Mesh3D,
  ReliefOptions,
  LithophaneOptions,
  loadImageToCanvas,
  generateReliefMesh,
  generateLithophaneMesh,
  exportMeshTo3MF,
  exportMeshToSTL,
  downloadMeshFile,
} from '../../../../shared/utils/meshGenerators';
import { ThreeDViewer } from './ThreeDViewer';

type QuickStudioMode = 'emboss' | 'lithophane';

export const BrowserQuickStudio: React.FC = () => {
  const [mode, setMode] = useState<QuickStudioMode>('emboss');
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [previewUrl, setPreviewUrl] = useState<string | null>(null);
  const [aspectRatio, setAspectRatio] = useState<number>(1);
  const [imageHasAlpha, setImageHasAlpha] = useState<boolean>(false);
  const [lockAspect, setLockAspect] = useState<boolean>(true);
  const [isProcessing, setIsProcessing] = useState<boolean>(false);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);

  const [currentMesh, setCurrentMesh] = useState<Mesh3D | null>(null);
  const [cachedCanvas, setCachedCanvas] = useState<HTMLCanvasElement | null>(null);
  const [isBacklightOn, setIsBacklightOn] = useState(false);

  const [reliefOptions, setReliefOptions] = useState<ReliefOptions>({
    widthMm: 90,
    heightMm: 90,
    baseThicknessMm: 2.0,
    reliefHeightMm: 2.4,
    invertRelief: false,
    smoothingRadius: 1,
    borderWidthMm: 0,
    addKeychainHole: false,
    keychainHoleDiameterMm: 4.5,
    cutoutSilhouette: false,
    autoRemoveBg: false,
    alphaThreshold: 0.3,
    flatLogoMode: false,
    contrast: 1.0,
    meshResolution: 260,
  });

  const [lithoOptions, setLithoOptions] = useState<LithophaneOptions>({
    widthMm: 120,
    heightMm: 90,
    minThicknessMm: 0.8,
    maxThicknessMm: 3.0,
    frameWidthMm: 3.0,
    frameThicknessMm: 3.4,
    curveAngleDeg: 30,
  });

  const fileInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    return () => {
      if (previewUrl) URL.revokeObjectURL(previewUrl);
    };
  }, [previewUrl]);

  useEffect(() => {
    if (!selectedFile) return;
    let cancelled = false;
    const res = reliefOptions.meshResolution || 260;
    loadImageToCanvas(selectedFile, res)
      .then(({ canvas }) => {
        if (!cancelled) {
          setCachedCanvas(canvas);
        }
      })
      .catch((err) => console.error('Falha ao atualizar resolução do canvas:', err));
    return () => {
      cancelled = true;
    };
  }, [selectedFile, reliefOptions.meshResolution]);

  const handleFileChange = async (file: File) => {
    if (!file.type.startsWith('image/')) {
      alert('Por favor, selecione um arquivo de imagem válido (PNG, JPEG ou WebP).');
      return;
    }

    if (previewUrl) {
      URL.revokeObjectURL(previewUrl);
    }

    setSelectedFile(file);
    const objectUrl = URL.createObjectURL(file);
    setPreviewUrl(objectUrl);
    setIsProcessing(true);
    setStatusMessage('Analisando imagem e construindo geometria 3D estanque no navegador...');

    try {
      const res = reliefOptions.meshResolution || 260;
      const { canvas, aspect, hasAlpha } = await loadImageToCanvas(file, res);
      setCachedCanvas(canvas);
      setAspectRatio(aspect);
      setImageHasAlpha(hasAlpha);

      const newReliefW = 90;
      const newReliefH = Math.max(20, Math.round(newReliefW / aspect));
      const updatedRelief: ReliefOptions = {
        ...reliefOptions,
        widthMm: newReliefW,
        heightMm: newReliefH,
        cutoutSilhouette: hasAlpha ? true : reliefOptions.cutoutSilhouette,
        flatLogoMode: hasAlpha ? true : reliefOptions.flatLogoMode,
      };
      setReliefOptions(updatedRelief);

      const newLithoW = 120;
      const newLithoH = Math.max(30, Math.round(newLithoW / aspect));
      const updatedLitho: LithophaneOptions = {
        ...lithoOptions,
        widthMm: newLithoW,
        heightMm: newLithoH,
      };
      setLithoOptions(updatedLitho);

      if (mode === 'emboss') {
        setCurrentMesh(generateReliefMesh(canvas, updatedRelief));
      } else {
        setCurrentMesh(generateLithophaneMesh(canvas, updatedLitho));
      }
      setStatusMessage(null);
    } catch (err) {
      console.error(err);
      setStatusMessage('Erro ao processar imagem.');
    } finally {
      setIsProcessing(false);
    }
  };

  const handleSelectMode = (newMode: QuickStudioMode) => {
    setMode(newMode);
    if (newMode === 'emboss' && cachedCanvas) {
      setCurrentMesh(generateReliefMesh(cachedCanvas, reliefOptions));
    } else if (newMode === 'lithophane' && cachedCanvas) {
      setCurrentMesh(generateLithophaneMesh(cachedCanvas, lithoOptions));
    }
  };

  useEffect(() => {
    if (!cachedCanvas) return;

    const timer = setTimeout(() => {
      try {
        if (mode === 'emboss') {
          setCurrentMesh(generateReliefMesh(cachedCanvas, reliefOptions));
        } else {
          setCurrentMesh(generateLithophaneMesh(cachedCanvas, lithoOptions));
        }
      } catch (err) {
        console.error('Erro ao recalcular malha:', err);
      }
    }, 65);

    return () => clearTimeout(timer);
  }, [cachedCanvas, mode, reliefOptions, lithoOptions]);

  const handleWidthChange = (rawW: number) => {
    const newW = Math.max(15, Math.min(256, rawW || 20));
    if (mode === 'emboss') {
      const newH = lockAspect ? Math.max(15, Math.round(newW / aspectRatio)) : reliefOptions.heightMm;
      setReliefOptions((prev) => ({ ...prev, widthMm: newW, heightMm: newH }));
    } else {
      const newH = lockAspect ? Math.max(20, Math.round(newW / aspectRatio)) : lithoOptions.heightMm;
      setLithoOptions((prev) => ({ ...prev, widthMm: newW, heightMm: newH }));
    }
  };

  const handleHeightChange = (rawH: number) => {
    const newH = Math.max(15, Math.min(256, rawH || 20));
    if (mode === 'emboss') {
      const newW = lockAspect ? Math.max(15, Math.round(newH * aspectRatio)) : reliefOptions.widthMm;
      setReliefOptions((prev) => ({ ...prev, widthMm: newW, heightMm: newH }));
    } else {
      const newW = lockAspect ? Math.max(20, Math.round(newH * aspectRatio)) : lithoOptions.widthMm;
      setLithoOptions((prev) => ({ ...prev, widthMm: newW, heightMm: newH }));
    }
  };

  const handleExport3MF = async () => {
    if (!selectedFile || !currentMesh) return;
    const baseName = selectedFile.name.replace(/\.[^/.]+$/, '');
    try {
      setIsProcessing(true);
      const modeName =
        mode === 'emboss'
          ? reliefOptions.cutoutSilhouette
            ? 'Chaveiro_Logo'
            : 'Relevo'
          : 'Litofania';
      const fileName = `${baseName}_${modeName}_Bambu.3mf`;
      const blob = await exportMeshTo3MF(currentMesh, `${baseName}_${modeName}`);
      downloadMeshFile(blob, fileName);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      alert(`Erro ao gerar .3MF: ${msg}`);
    } finally {
      setIsProcessing(false);
    }
  };

  const handleExportSTL = () => {
    if (!currentMesh || !selectedFile) return;
    try {
      const baseName = selectedFile.name.replace(/\.[^/.]+$/, '');
      const fileName = `${baseName}_3D.stl`;
      const blob = exportMeshToSTL(currentMesh);
      downloadMeshFile(blob, fileName);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : String(err);
      alert(`Erro ao gerar .STL: ${msg}`);
    }
  };

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <button
          type="button"
          onClick={() => handleSelectMode('emboss')}
          className={`flex items-start gap-3 p-3.5 rounded-2xl border text-left transition-all ${
            mode === 'emboss'
              ? 'bg-emerald-50 dark:bg-emerald-950/30 border-emerald-500 text-slate-900 dark:text-white shadow-md shadow-emerald-500/10'
              : 'bg-white dark:bg-chumbo-900 border-slate-200 dark:border-chumbo-800 text-slate-600 dark:text-slate-400 hover:border-slate-300 dark:hover:border-chumbo-700'
          }`}
        >
          <div
            className={`p-2.5 rounded-xl shrink-0 ${
              mode === 'emboss'
                ? 'bg-emerald-500 text-white shadow-sm'
                : 'bg-slate-100 dark:bg-chumbo-800 text-slate-500 dark:text-slate-300'
            }`}
          >
            <Layers className="w-5 h-5" />
          </div>
          <div>
            <div className="text-sm font-bold flex items-center gap-1.5">
              <span>Logo 3D / Chaveiro / Relevo</span>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-emerald-100 dark:bg-emerald-900/50 text-emerald-700 dark:text-emerald-300">
                100% Navegador
              </span>
            </div>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5 leading-snug">
              Geração instantânea em WebGL sem precisar do motor Python local.
            </p>
          </div>
        </button>

        <button
          type="button"
          onClick={() => handleSelectMode('lithophane')}
          className={`flex items-start gap-3 p-3.5 rounded-2xl border text-left transition-all ${
            mode === 'lithophane'
              ? 'bg-emerald-50 dark:bg-emerald-950/30 border-emerald-500 text-slate-900 dark:text-white shadow-md shadow-emerald-500/10'
              : 'bg-white dark:bg-chumbo-900 border-slate-200 dark:border-chumbo-800 text-slate-600 dark:text-slate-400 hover:border-slate-300 dark:hover:border-chumbo-700'
          }`}
        >
          <div
            className={`p-2.5 rounded-xl shrink-0 ${
              mode === 'lithophane'
                ? 'bg-emerald-500 text-white shadow-sm'
                : 'bg-slate-100 dark:bg-chumbo-800 text-slate-500 dark:text-slate-300'
            }`}
          >
            <Sun className="w-5 h-5" />
          </div>
          <div>
            <div className="text-sm font-bold flex items-center gap-1.5">
              <span>Litofania Vertical (Simulador de Luz)</span>
              <span className="text-[10px] font-mono px-1.5 py-0.5 rounded bg-emerald-100 dark:bg-emerald-900/50 text-emerald-700 dark:text-emerald-300">
                100% Navegador
              </span>
            </div>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5 leading-snug">
              Geração instantânea em pé na mesa com prévia de luz traseira no navegador.
            </p>
          </div>
        </button>
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
        <div className="lg:col-span-5 space-y-5">
          <div className="bg-white dark:bg-chumbo-900 border border-slate-200 dark:border-chumbo-800 rounded-2xl p-5 shadow-sm">
            <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 mb-3 flex items-center gap-1.5">
              <UploadCloud className="w-4 h-4 text-emerald-500" />
              1. Imagem de Origem (PNG, JPG ou WebP)
            </h3>

            {!previewUrl ? (
              <div
                onClick={() => fileInputRef.current?.click()}
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault();
                  if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
                    void handleFileChange(e.dataTransfer.files[0]);
                  }
                }}
                className="border-2 border-dashed border-slate-300 dark:border-chumbo-700 hover:border-emerald-500 dark:hover:border-emerald-500/80 rounded-2xl p-6 text-center cursor-pointer transition-colors bg-slate-50 dark:bg-chumbo-950/40"
              >
                <div className="w-12 h-12 rounded-xl bg-emerald-50 dark:bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 mx-auto flex items-center justify-center mb-2">
                  <UploadCloud className="w-6 h-6" />
                </div>
                <p className="text-xs font-bold text-slate-700 dark:text-slate-200">
                  Arraste ou clique para selecionar uma imagem
                </p>
                <p className="text-[11px] text-slate-400 dark:text-slate-500 mt-1">
                  PNG com transparência já recorta o formato exato da peça automaticamente!
                </p>
              </div>
            ) : (
              <div className="flex items-center gap-3 p-3 rounded-xl bg-slate-50 dark:bg-chumbo-950 border border-slate-200 dark:border-chumbo-800">
                <img
                  src={previewUrl}
                  alt="Pré-visualização"
                  className="w-14 h-14 object-contain rounded-lg border border-slate-200 dark:border-chumbo-700 bg-white/90 p-0.5"
                />
                <div className="min-w-0 flex-1">
                  <p className="text-xs font-bold text-slate-800 dark:text-slate-100 truncate">
                    {selectedFile?.name}
                  </p>
                  <p className="text-[11px] text-slate-400 font-mono mt-0.5">
                    {selectedFile && `${(selectedFile.size / 1024).toFixed(1)} KB`} •{' '}
                    {imageHasAlpha ? 'PNG Transparente' : `Proporção ${aspectRatio.toFixed(2)}`}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => fileInputRef.current?.click()}
                  title="Trocar imagem"
                  className="p-2 rounded-lg text-slate-500 hover:text-slate-900 dark:hover:text-white hover:bg-slate-200 dark:hover:bg-chumbo-800 transition-colors"
                >
                  <RefreshCw className="w-4 h-4" />
                </button>
                <button
                  type="button"
                  onClick={() => {
                    if (previewUrl) URL.revokeObjectURL(previewUrl);
                    setSelectedFile(null);
                    setPreviewUrl(null);
                    setCurrentMesh(null);
                    setCachedCanvas(null);
                  }}
                  title="Remover"
                  className="p-2 rounded-lg text-rose-500 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                >
                  <Trash2 className="w-4 h-4" />
                </button>
              </div>
            )}
            <input
              ref={fileInputRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              onChange={(e) => {
                if (e.target.files && e.target.files.length > 0) {
                  void handleFileChange(e.target.files[0]);
                }
              }}
              className="hidden"
            />
          </div>

          {mode === 'emboss' && (
            <div className="bg-white dark:bg-chumbo-900 border border-slate-200 dark:border-chumbo-800 rounded-2xl p-5 shadow-sm space-y-4">
              <div className="flex items-center justify-between">
                <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
                  <Sliders className="w-4 h-4 text-emerald-500" />
                  2. Geometria da Peça
                </h3>
                <select
                  value={reliefOptions.meshResolution || 260}
                  onChange={(e) =>
                    setReliefOptions((prev) => ({
                      ...prev,
                      meshResolution: parseInt(e.target.value, 10),
                    }))
                  }
                  className="px-2 py-1 text-[11px] font-bold rounded-lg border border-slate-300 dark:border-chumbo-700 bg-slate-50 dark:bg-chumbo-950 text-slate-700 dark:text-slate-200"
                >
                  <option value={180}>Malha Padrão (180px)</option>
                  <option value={260}>Alta Nitidez (260px)</option>
                  <option value={340}>Ultra Nitidez (340px)</option>
                </select>
              </div>

              <div className="p-3 rounded-xl bg-emerald-50/70 dark:bg-emerald-950/25 border border-emerald-200 dark:border-emerald-800/60 space-y-2.5">
                <label className="flex items-center justify-between gap-2 cursor-pointer">
                  <span className="text-xs font-bold text-slate-800 dark:text-slate-100 flex items-center gap-1.5">
                    <Scissors className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" />
                    Recortar Silhueta Exata
                  </span>
                  <input
                    type="checkbox"
                    checked={Boolean(reliefOptions.cutoutSilhouette)}
                    onChange={(e) =>
                      setReliefOptions((prev) => ({
                        ...prev,
                        cutoutSilhouette: e.target.checked,
                      }))
                    }
                    className="rounded border-slate-300 text-emerald-600 focus:ring-emerald-500"
                  />
                </label>

                {!imageHasAlpha && (
                  <label className="flex items-center justify-between gap-2 cursor-pointer pt-1 border-t border-emerald-200/60 dark:border-emerald-800/40">
                    <span className="text-[11px] text-slate-700 dark:text-slate-300">
                      Remover fundo sólido da imagem
                    </span>
                    <input
                      type="checkbox"
                      checked={
                        Boolean(reliefOptions.autoRemoveBg) || Boolean(reliefOptions.cutoutSilhouette)
                      }
                      onChange={(e) =>
                        setReliefOptions((prev) => ({
                          ...prev,
                          autoRemoveBg: e.target.checked,
                        }))
                      }
                      className="rounded border-slate-300 text-emerald-600 focus:ring-emerald-500"
                    />
                  </label>
                )}

                <label className="flex items-center justify-between gap-2 cursor-pointer pt-1 border-t border-emerald-200/60 dark:border-emerald-800/40">
                  <span className="text-[11px] text-slate-700 dark:text-slate-300">
                    Modo Logo Chapada (Altura uniforme)
                  </span>
                  <input
                    type="checkbox"
                    checked={Boolean(reliefOptions.flatLogoMode)}
                    onChange={(e) =>
                      setReliefOptions((prev) => ({
                        ...prev,
                        flatLogoMode: e.target.checked,
                      }))
                    }
                    className="rounded border-slate-300 text-emerald-600 focus:ring-emerald-500"
                  />
                </label>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="text-xs font-semibold text-slate-700 dark:text-slate-300 block mb-1">
                    Largura X (mm)
                  </label>
                  <input
                    type="number"
                    min={15}
                    max={256}
                    value={reliefOptions.widthMm}
                    onChange={(e) => handleWidthChange(Number(e.target.value))}
                    className="w-full px-3 py-2 text-xs rounded-xl border border-slate-300 dark:border-chumbo-700 bg-white dark:bg-chumbo-950 font-mono text-slate-900 dark:text-slate-100"
                  />
                </div>
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label className="text-xs font-semibold text-slate-700 dark:text-slate-300">
                      Altura Y (mm)
                    </label>
                    <button
                      type="button"
                      onClick={() => setLockAspect(!lockAspect)}
                      title={lockAspect ? 'Travar proporção' : 'Destravar proporção'}
                      className="text-slate-400 hover:text-emerald-500"
                    >
                      {lockAspect ? (
                        <Lock className="w-3.5 h-3.5 text-emerald-500" />
                      ) : (
                        <Unlock className="w-3.5 h-3.5" />
                      )}
                    </button>
                  </div>
                  <input
                    type="number"
                    min={15}
                    max={256}
                    value={reliefOptions.heightMm}
                    onChange={(e) => handleHeightChange(Number(e.target.value))}
                    className="w-full px-3 py-2 text-xs rounded-xl border border-slate-300 dark:border-chumbo-700 bg-white dark:bg-chumbo-950 font-mono text-slate-900 dark:text-slate-100"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <div className="flex justify-between text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
                    <span>Base</span>
                    <span className="font-mono text-emerald-600 dark:text-emerald-400">
                      {reliefOptions.baseThicknessMm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    type="range"
                    min={0.8}
                    max={6.0}
                    step={0.2}
                    value={reliefOptions.baseThicknessMm}
                    onChange={(e) =>
                      setReliefOptions({
                        ...reliefOptions,
                        baseThicknessMm: parseFloat(e.target.value),
                      })
                    }
                    className="w-full accent-emerald-500"
                  />
                </div>

                <div>
                  <div className="flex justify-between text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
                    <span>Relevo Z</span>
                    <span className="font-mono text-emerald-600 dark:text-emerald-400">
                      {reliefOptions.reliefHeightMm.toFixed(1)} mm
                    </span>
                  </div>
                  <input
                    type="range"
                    min={0.4}
                    max={8.0}
                    step={0.2}
                    value={reliefOptions.reliefHeightMm}
                    onChange={(e) =>
                      setReliefOptions({
                        ...reliefOptions,
                        reliefHeightMm: parseFloat(e.target.value),
                      })
                    }
                    className="w-full accent-emerald-500"
                  />
                </div>
              </div>

              <div className="pt-2 border-t border-slate-100 dark:border-chumbo-800 space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <label className="flex items-center gap-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={reliefOptions.addKeychainHole}
                      onChange={(e) =>
                        setReliefOptions({ ...reliefOptions, addKeychainHole: e.target.checked })
                      }
                      className="rounded border-slate-300 text-emerald-600 focus:ring-emerald-500"
                    />
                    <span className="text-xs font-semibold text-slate-700 dark:text-slate-300 flex items-center gap-1.5">
                      <KeyRound className="w-3.5 h-3.5 text-amber-500" />
                      Adicionar Argola / Furo de Chaveiro
                    </span>
                  </label>
                  {reliefOptions.addKeychainHole && (
                    <span className="text-xs font-mono text-amber-600 dark:text-amber-400">
                      Ø {reliefOptions.keychainHoleDiameterMm.toFixed(1)} mm
                    </span>
                  )}
                </div>

                {reliefOptions.addKeychainHole && (
                  <input
                    type="range"
                    min={2.5}
                    max={7.5}
                    step={0.5}
                    value={reliefOptions.keychainHoleDiameterMm}
                    onChange={(e) =>
                      setReliefOptions({
                        ...reliefOptions,
                        keychainHoleDiameterMm: parseFloat(e.target.value),
                      })
                    }
                    className="w-full accent-amber-500"
                  />
                )}

                <label className="flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={reliefOptions.invertRelief}
                    onChange={(e) =>
                      setReliefOptions({ ...reliefOptions, invertRelief: e.target.checked })
                    }
                    className="rounded border-slate-300 text-emerald-600 focus:ring-emerald-500"
                  />
                  <span className="text-xs text-slate-700 dark:text-slate-300">
                    Inverter Tons do Objeto
                  </span>
                </label>
              </div>
            </div>
          )}

          {mode === 'lithophane' && (
            <div className="bg-white dark:bg-chumbo-900 border border-slate-200 dark:border-chumbo-800 rounded-2xl p-5 shadow-sm space-y-4">
              <div className="flex items-center justify-between">
                <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
                  <Sliders className="w-4 h-4 text-emerald-500" />
                  2. Parâmetros da Litofania
                </h3>
                <button
                  type="button"
                  onClick={() => setIsBacklightOn(!isBacklightOn)}
                  className={`px-2.5 py-1 rounded-lg text-[11px] font-bold flex items-center gap-1 border transition-all ${
                    isBacklightOn
                      ? 'bg-amber-500/20 border-amber-500 text-amber-700 dark:text-amber-300'
                      : 'bg-slate-100 dark:bg-chumbo-800 border-slate-300 dark:border-chumbo-700 text-slate-600 dark:text-slate-300'
                  }`}
                >
                  <Sun className="w-3.5 h-3.5" />
                  <span>{isBacklightOn ? 'Luz Acesa' : 'Simular Luz'}</span>
                </button>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="text-xs font-semibold text-slate-700 dark:text-slate-300 block mb-1">
                    Largura X (mm)
                  </label>
                  <input
                    type="number"
                    min={30}
                    max={256}
                    value={lithoOptions.widthMm}
                    onChange={(e) => handleWidthChange(Number(e.target.value))}
                    className="w-full px-3 py-2 text-xs rounded-xl border border-slate-300 dark:border-chumbo-700 bg-white dark:bg-chumbo-950 font-mono text-slate-900 dark:text-slate-100"
                  />
                </div>
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label className="text-xs font-semibold text-slate-700 dark:text-slate-300">
                      Altura Vertical Z (mm)
                    </label>
                    <button
                      type="button"
                      onClick={() => setLockAspect(!lockAspect)}
                      className="text-slate-400 hover:text-emerald-500"
                    >
                      {lockAspect ? (
                        <Lock className="w-3.5 h-3.5 text-emerald-500" />
                      ) : (
                        <Unlock className="w-3.5 h-3.5" />
                      )}
                    </button>
                  </div>
                  <input
                    type="number"
                    min={30}
                    max={256}
                    value={lithoOptions.heightMm}
                    onChange={(e) => handleHeightChange(Number(e.target.value))}
                    className="w-full px-3 py-2 text-xs rounded-xl border border-slate-300 dark:border-chumbo-700 bg-white dark:bg-chumbo-950 font-mono text-slate-900 dark:text-slate-100"
                  />
                </div>
              </div>

              <div>
                <div className="flex justify-between text-xs font-semibold text-slate-700 dark:text-slate-300 mb-1">
                  <span>Curvatura Autoportante (Em Pé)</span>
                  <span className="font-mono text-emerald-600 dark:text-emerald-400">
                    {lithoOptions.curveAngleDeg}°
                  </span>
                </div>
                <input
                  type="range"
                  min={0}
                  max={75}
                  step={15}
                  value={lithoOptions.curveAngleDeg}
                  onChange={(e) =>
                    setLithoOptions({ ...lithoOptions, curveAngleDeg: parseInt(e.target.value, 10) })
                  }
                  className="w-full accent-emerald-500"
                />
              </div>
            </div>
          )}

          <div className="bg-white dark:bg-chumbo-900 border border-slate-200 dark:border-chumbo-800 rounded-2xl p-5 shadow-sm space-y-3">
            <h3 className="text-xs font-bold uppercase tracking-wider text-slate-500 dark:text-slate-400 flex items-center gap-1.5">
              <Download className="w-4 h-4 text-emerald-500" />
              3. Exportar Arquivo
            </h3>

            <button
              type="button"
              onClick={() => void handleExport3MF()}
              disabled={!currentMesh || isProcessing}
              className="w-full py-3 px-4 bg-emerald-600 hover:bg-emerald-700 active:bg-emerald-800 disabled:opacity-50 disabled:cursor-not-allowed text-white font-bold text-sm rounded-xl shadow-lg shadow-emerald-600/30 flex items-center justify-center gap-2 transition-all cursor-pointer"
            >
              <Download className="w-4 h-4 text-white" />
              <span className="text-white">Baixar Arquivo .3MF (Bambu Lab)</span>
            </button>

            <button
              type="button"
              onClick={handleExportSTL}
              disabled={!currentMesh}
              className="w-full py-2 px-3 text-xs font-semibold rounded-xl border border-slate-300 dark:border-chumbo-700 bg-slate-50 dark:bg-chumbo-800 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-chumbo-700 transition-colors flex items-center justify-center disabled:opacity-50"
            >
              <FileCode className="w-3.5 h-3.5 mr-1.5" />
              Baixar .STL Alternativo
            </button>

            <div className="p-3 rounded-xl bg-slate-50 dark:bg-chumbo-950 border border-slate-200 dark:border-chumbo-800 text-[11px] text-slate-500 dark:text-slate-400 flex items-start gap-2">
              <Info className="w-4 h-4 text-emerald-500 shrink-0 mt-0.5" />
              <p>
                Para vetorização Bézier, AMS Liso booleano, Cortador de Biscoito, Carimbo, Vasinhos
                Cozy SDF e Análise DFM, use o <strong>Maker Studio 3D (CAD + GPU)</strong>.
              </p>
            </div>
          </div>
        </div>

        <div className="lg:col-span-7">
          <ThreeDViewer
            mesh={currentMesh}
            mode={mode}
            isBacklightOn={isBacklightOn}
            onToggleBacklight={() => setIsBacklightOn(!isBacklightOn)}
          />

          {statusMessage && (
            <div className="mt-3 p-3 rounded-xl bg-slate-100 dark:bg-chumbo-900 border border-slate-200 dark:border-chumbo-800 text-xs text-slate-700 dark:text-slate-300 flex items-center gap-2">
              <Sparkles
                className={`w-4 h-4 text-emerald-500 shrink-0 ${isProcessing ? 'animate-spin' : ''}`}
              />
              <span>{statusMessage}</span>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
