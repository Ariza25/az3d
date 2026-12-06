import { useId, useRef, useState } from 'react';
import { ImagePlus, RefreshCw, Sparkles } from 'lucide-react';
import type { AnalyzeLogoResponse } from '../../../../types/makerStudio';
import { resolveMakerUrl } from '../../../../services/api/makerStudio';

interface UploadDropzoneProps {
  engineUrl: string;
  analysis: AnalyzeLogoResponse | null;
  previewObjectUrl: string | null;
  isAnalyzing: boolean;
  onSelectFile: (file: File) => void;
}

export function UploadDropzone({
  engineUrl,
  analysis,
  previewObjectUrl,
  isAnalyzing,
  onSelectFile,
}: UploadDropzoneProps) {
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [isDragging, setIsDragging] = useState(false);
  const [previewTab, setPreviewTab] = useState<'original' | 'vector'>('vector');

  const handleFiles = (files: FileList | null) => {
    const file = files?.[0];
    if (file) {
      onSelectFile(file);
    }
  };

  return (
    <section className="space-y-2.5">
      <div className="flex items-center justify-between">
        <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted">
          1. Imagem 2D / Logo
        </h3>
        {analysis && (
          <button
            type="button"
            onClick={() => inputRef.current?.click()}
            className="text-xs font-medium flex items-center gap-1 cursor-pointer min-h-[28px] px-2 rounded"
            style={{ color: 'var(--maker-accent)' }}
          >
            <RefreshCw className="w-3 h-3" aria-hidden="true" />
            Trocar arquivo
          </button>
        )}
      </div>

      <input
        ref={inputRef}
        id={inputId}
        type="file"
        accept=".png,.jpg,.jpeg,.webp,.bmp,.svg,image/png,image/jpeg,image/webp,image/svg+xml"
        className="maker-visually-hidden"
        onChange={(e) => {
          handleFiles(e.target.files);
          e.target.value = '';
        }}
      />

      {!analysis ? (
        <label
          htmlFor={inputId}
          onDragOver={(e) => {
            e.preventDefault();
            setIsDragging(true);
          }}
          onDragLeave={() => setIsDragging(false)}
          onDrop={(e) => {
            e.preventDefault();
            setIsDragging(false);
            handleFiles(e.dataTransfer.files);
          }}
          className="block rounded-xl border-2 border-dashed p-5 text-center cursor-pointer transition-colors maker-surface-elevated"
          style={isDragging ? { borderColor: 'var(--maker-accent)' } : undefined}
        >
          <ImagePlus
            className="w-8 h-8 mx-auto mb-2"
            style={{ color: 'var(--maker-accent)' }}
            aria-hidden="true"
          />
          <span className="block text-sm font-semibold">
            {isAnalyzing ? 'Analisando imagem e vetorizando...' : 'Arraste sua logo ou clique aqui'}
          </span>
          <span className="block text-xs maker-text-muted mt-1">
            PNG, JPG, WebP ou SVG vetorial (até 25 MB)
          </span>
        </label>
      ) : (
        <div className="maker-surface-elevated border rounded-xl overflow-hidden">
          <div
            className="flex items-center justify-between px-3 py-1.5 border-b"
            style={{ borderColor: 'var(--maker-border)' }}
          >
            <span className="text-xs font-medium truncate max-w-[11rem]" title={analysis.filename}>
              {analysis.filename}
            </span>
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => setPreviewTab('vector')}
                aria-pressed={previewTab === 'vector'}
                className="px-2 py-0.5 rounded text-[11px] font-semibold cursor-pointer min-h-[24px]"
                style={
                  previewTab === 'vector'
                    ? { backgroundColor: 'var(--maker-accent)', color: 'var(--maker-accent-fg)' }
                    : { color: 'var(--maker-text-secondary)' }
                }
              >
                Vetor SVG
              </button>
              <button
                type="button"
                onClick={() => setPreviewTab('original')}
                aria-pressed={previewTab === 'original'}
                className="px-2 py-0.5 rounded text-[11px] font-semibold cursor-pointer min-h-[24px]"
                style={
                  previewTab === 'original'
                    ? { backgroundColor: 'var(--maker-accent)', color: 'var(--maker-accent-fg)' }
                    : { color: 'var(--maker-text-secondary)' }
                }
              >
                Original
              </button>
            </div>
          </div>

          <div
            className="h-32 flex items-center justify-center p-2 relative"
            style={{
              backgroundImage:
                'repeating-conic-gradient(rgba(148,163,184,0.16) 0% 25%, transparent 0% 50%)',
              backgroundSize: '16px 16px',
            }}
          >
            {isAnalyzing ? (
              <div className="flex items-center gap-2 text-xs font-medium maker-text-muted">
                <Sparkles className="w-4 h-4 animate-spin" aria-hidden="true" />
                Atualizando vetorização...
              </div>
            ) : (
              <img
                src={
                  previewTab === 'vector'
                    ? `${resolveMakerUrl(engineUrl, analysis.preview_svg_url)}?t=${analysis.layers.length}`
                    : (previewObjectUrl ?? resolveMakerUrl(engineUrl, analysis.cleaned_image_url))
                }
                alt={`Prévia da imagem enviada ${analysis.filename}`}
                className="max-h-full max-w-full object-contain"
              />
            )}
          </div>

          <div
            className="px-3 py-1.5 text-[11px] maker-text-muted flex items-center justify-between border-t"
            style={{ borderColor: 'var(--maker-border)' }}
          >
            <span>
              {analysis.width_px} × {analysis.height_px} px
            </span>
            <span>
              {analysis.is_svg
                ? 'SVG Vetorial Direto'
                : `${analysis.layers.length} camada(s) detectadas`}
            </span>
          </div>
        </div>
      )}
    </section>
  );
}
