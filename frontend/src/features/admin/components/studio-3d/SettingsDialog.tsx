import { useEffect, useId, useRef, useState } from 'react';
import { CheckCircle2, Cpu, KeyRound, RefreshCw, Server, X } from 'lucide-react';
import type { SystemCapabilities } from '../../../../types/makerStudio';
import {
  DEFAULT_MAKER_ENGINE_URL,
  normalizeBaseUrl,
  updateMakerSettings,
} from '../../../../services/api/makerStudio';

interface SettingsDialogProps {
  open: boolean;
  onClose: () => void;
  engineUrl: string;
  onEngineUrlChange: (url: string) => void;
  onTestConnection: (url?: string) => Promise<boolean>;
  capabilities: SystemCapabilities | null;
  onCapabilitiesUpdated: (caps: SystemCapabilities) => void;
}

export function SettingsDialog({
  open,
  onClose,
  engineUrl,
  onEngineUrlChange,
  onTestConnection,
  capabilities,
  onCapabilitiesUpdated,
}: SettingsDialogProps) {
  const dialogRef = useRef<HTMLDialogElement | null>(null);
  const titleId = useId();
  const uid = useId();

  const [urlDraft, setUrlDraft] = useState(engineUrl);
  const [tripoKey, setTripoKey] = useState('');
  const [meshyKey, setMeshyKey] = useState('');
  const [hy3dPath, setHy3dPath] = useState('');
  const [persistEnv, setPersistEnv] = useState(true);
  const [saving, setSaving] = useState(false);
  const [testingUrl, setTestingUrl] = useState(false);
  const [feedback, setFeedback] = useState<{ type: 'ok' | 'error'; text: string } | null>(null);

  useEffect(() => {
    setUrlDraft(engineUrl);
  }, [engineUrl]);

  // Sync open state with native <dialog>.showModal()
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open && !dialog.open) {
      setFeedback(null);
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  // Handle native close event + Safari light-dismiss fallback per modern-web-guidance
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    const onDialogClose = () => {
      dialog.returnValue = '';
      onClose();
    };
    dialog.addEventListener('close', onDialogClose);

    let cleanupFallback = () => {};
    if (!('closedBy' in HTMLDialogElement.prototype)) {
      const onBackdropClick = (event: MouseEvent) => {
        if (event.target !== dialog) return;
        const rect = dialog.getBoundingClientRect();
        const isDialogContent =
          rect.top <= event.clientY &&
          event.clientY <= rect.top + rect.height &&
          rect.left <= event.clientX &&
          event.clientX <= rect.left + rect.width;
        if (!isDialogContent) {
          dialog.close();
        }
      };
      dialog.addEventListener('click', onBackdropClick);
      cleanupFallback = () => {
        dialog.removeEventListener('click', onBackdropClick);
      };
    }

    return () => {
      dialog.removeEventListener('close', onDialogClose);
      cleanupFallback();
    };
  }, [onClose]);

  const handleApplyAndTestUrl = async () => {
    const normalized = normalizeBaseUrl(urlDraft || DEFAULT_MAKER_ENGINE_URL);
    setUrlDraft(normalized);
    onEngineUrlChange(normalized);
    setTestingUrl(true);
    setFeedback(null);
    const ok = await onTestConnection(normalized);
    setTestingUrl(false);
    setFeedback(
      ok
        ? { type: 'ok', text: `Conectado ao Maker Engine em ${normalized}` }
        : {
            type: 'error',
            text: `Não foi possível conectar em ${normalized}. Execute Iniciar-Maker-Engine.bat na raiz do az3d.`,
          }
    );
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const targetUrl = normalizeBaseUrl(urlDraft || DEFAULT_MAKER_ENGINE_URL);
    if (targetUrl !== engineUrl) {
      onEngineUrlChange(targetUrl);
    }

    setSaving(true);
    setFeedback(null);
    try {
      const updated = await updateMakerSettings(targetUrl, {
        tripo_api_key: tripoKey || undefined,
        meshy_api_key: meshyKey || undefined,
        hunyuan3d_repo_path: hy3dPath || undefined,
        persist_to_env: persistEnv,
      });
      onCapabilitiesUpdated(updated);
      setFeedback({ type: 'ok', text: 'Configurações atualizadas com sucesso!' });
      setTripoKey('');
      setMeshyKey('');
    } catch (err) {
      setFeedback({
        type: 'error',
        text: err instanceof Error ? err.message : 'Erro ao salvar configurações.',
      });
    } finally {
      setSaving(false);
    }
  };

  const providers = capabilities?.providers ?? {};

  return (
    <dialog
      ref={dialogRef}
      className="maker-dialog"
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
    >
      <div className="p-5 space-y-5">
        <div
          className="flex items-start justify-between gap-3 border-b pb-3"
          style={{ borderColor: 'var(--maker-border)' }}
        >
          <div>
            <h2 id={titleId} className="text-base font-bold flex items-center gap-2">
              <KeyRound className="w-4 h-4" style={{ color: 'var(--maker-accent)' }} aria-hidden="true" />
              Configurações do Maker Engine &amp; IA 360°
            </h2>
            <p className="text-xs maker-text-muted mt-0.5">
              Logos &amp; CAD, Litofania e Vasinhos Cozy SDF funcionam 100% locais na sua máquina sem chaves de nuvem.
            </p>
          </div>
          <button
            type="button"
            onClick={() => dialogRef.current?.close()}
            aria-label="Fechar configurações"
            className="maker-surface-elevated border rounded-lg p-1.5 cursor-pointer min-h-[36px] min-w-[36px] flex items-center justify-center"
          >
            <X className="w-4 h-4" aria-hidden="true" />
          </button>
        </div>

        {/* Maker Engine URL */}
        <section className="maker-surface-elevated border rounded-xl p-3.5 space-y-2.5">
          <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
            <Server className="w-3.5 h-3.5" aria-hidden="true" />
            Conexão com o Maker Engine Local (Python / FastAPI)
          </h3>
          <div className="flex flex-wrap gap-2">
            <label htmlFor={`${uid}-engine-url`} className="maker-visually-hidden">
              Endereço do Maker Engine
            </label>
            <input
              id={`${uid}-engine-url`}
              type="url"
              value={urlDraft}
              onChange={(e) => setUrlDraft(e.target.value)}
              placeholder="http://127.0.0.1:8000"
              className="flex-1 min-w-[200px] rounded-lg border maker-surface-panel px-3 py-2 text-xs font-mono min-h-[36px]"
            />
            <button
              type="button"
              onClick={() => void handleApplyAndTestUrl()}
              disabled={testingUrl}
              className="maker-surface-panel border rounded-lg px-3 py-2 text-xs font-semibold flex items-center gap-1.5 cursor-pointer min-h-[36px] disabled:opacity-50"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${testingUrl ? 'animate-spin' : ''}`} aria-hidden="true" />
              Testar conexão
            </button>
          </div>
          <p className="text-[11px] maker-text-muted">
            Execute <code className="font-mono">Iniciar-Maker-Engine.bat</code> na raiz do repositório{' '}
            <code className="font-mono">az3d</code> para subir o motor local na porta 8000.
          </p>
        </section>

        {/* Hardware & Provider status */}
        <section className="maker-surface-elevated border rounded-xl p-3.5 space-y-2.5">
          <h3 className="text-xs font-bold uppercase tracking-wider maker-text-muted flex items-center gap-1.5">
            <Cpu className="w-3.5 h-3.5" aria-hidden="true" />
            Hardware &amp; Provedores Detectados
          </h3>
          <div className="text-xs space-y-1">
            <p>
              <strong>GPU:</strong>{' '}
              {capabilities?.gpu_name
                ? `${capabilities.gpu_name} (${capabilities.gpu_vram_mb} MB VRAM)`
                : capabilities
                  ? 'Nenhuma GPU NVIDIA detectada'
                  : 'Maker Engine desconectado'}
            </p>
            <p>
              <strong>PyTorch CUDA:</strong>{' '}
              {capabilities
                ? capabilities.torch_cuda_ready
                  ? 'Ativo e pronto'
                  : 'Não instalado neste venv'
                : 'Aguardando conexão'}
            </p>
          </div>

          {Object.keys(providers).length > 0 && (
            <ul className="grid grid-cols-1 sm:grid-cols-2 gap-1.5 pt-1">
              {Object.entries(providers).map(([key, info]) => (
                <li
                  key={key}
                  className="maker-surface-panel border rounded-lg px-2.5 py-1.5 text-xs flex items-center justify-between gap-2"
                >
                  <span className="truncate font-medium">{info.label.split('(')[0].trim()}</span>
                  <span
                    className="font-semibold shrink-0"
                    style={{
                      color: info.available ? 'var(--maker-success)' : 'var(--maker-text-secondary)',
                    }}
                  >
                    {info.available ? 'Pronto' : 'Inativo'}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </section>

        {/* Cloud API Keys Form */}
        <form onSubmit={handleSave} className="space-y-3.5">
          <div>
            <label htmlFor={`${uid}-tripo`} className="block text-xs font-semibold mb-1">
              Tripo3D API Key (Opcional — nuvem 360° de alta fidelidade)
            </label>
            <input
              id={`${uid}-tripo`}
              type="password"
              autoComplete="off"
              placeholder={providers.tripo3d?.available ? '•••••••• (já configurada)' : 'tsk_...'}
              value={tripoKey}
              onChange={(e) => setTripoKey(e.target.value)}
              className="w-full rounded-lg border maker-surface-elevated px-3 py-2 text-xs min-h-[36px]"
            />
          </div>

          <div>
            <label htmlFor={`${uid}-meshy`} className="block text-xs font-semibold mb-1">
              Meshy API Key (Opcional — alternativa nuvem 360°)
            </label>
            <input
              id={`${uid}-meshy`}
              type="password"
              autoComplete="off"
              placeholder={providers.meshy?.available ? '•••••••• (já configurada)' : 'msy_...'}
              value={meshyKey}
              onChange={(e) => setMeshyKey(e.target.value)}
              className="w-full rounded-lg border maker-surface-elevated px-3 py-2 text-xs min-h-[36px]"
            />
          </div>

          <div>
            <label htmlFor={`${uid}-hy3d`} className="block text-xs font-semibold mb-1">
              Caminho local do repositório Hunyuan3D-2 (Opcional — GPU RTX 4060)
            </label>
            <input
              id={`${uid}-hy3d`}
              type="text"
              autoComplete="off"
              placeholder="Padrão automático: %USERPROFILE%\.cache\projetomaker\Hunyuan3D-2"
              value={hy3dPath}
              onChange={(e) => setHy3dPath(e.target.value)}
              className="w-full rounded-lg border maker-surface-elevated px-3 py-2 text-xs min-h-[36px]"
            />
          </div>

          <label htmlFor={`${uid}-persist`} className="flex items-center gap-2 text-xs cursor-pointer">
            <input
              id={`${uid}-persist`}
              type="checkbox"
              checked={persistEnv}
              onChange={(e) => setPersistEnv(e.target.checked)}
            />
            <span>
              Salvar no arquivo local <code className="font-mono">maker-engine/.env</code> (ignorado pelo git)
            </span>
          </label>

          {feedback && (
            <p
              className="text-xs font-medium flex items-center gap-1.5"
              style={{
                color: feedback.type === 'ok' ? 'var(--maker-success)' : 'var(--maker-danger)',
              }}
            >
              <CheckCircle2 className="w-4 h-4 shrink-0" aria-hidden="true" />
              {feedback.text}
            </p>
          )}

          <div className="flex items-center justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={() => dialogRef.current?.close()}
              className="maker-surface-elevated border rounded-lg px-4 py-2 text-xs font-semibold cursor-pointer min-h-[36px]"
            >
              Fechar
            </button>
            <button
              type="submit"
              disabled={saving || !capabilities}
              className="maker-btn-primary rounded-lg px-4 py-2 text-xs font-bold cursor-pointer disabled:opacity-50"
            >
              {saving ? 'Salvando...' : 'Salvar Configurações'}
            </button>
          </div>
        </form>

        {/* Local RTX 4060 quick guide */}
        <details className="maker-disclosure maker-surface-elevated border rounded-xl p-3 text-xs">
          <summary className="font-semibold cursor-pointer">
            Como subir o Maker Engine manualmente no terminal
          </summary>
          <pre className="mt-2 p-2.5 rounded-lg maker-surface-panel border overflow-x-auto text-[11px] font-mono leading-relaxed">
{`cd maker-engine
uv sync --extra gpu
uv run --no-sync uvicorn app.main:app --host 127.0.0.1 --port 8000 --reload`}
          </pre>
        </details>
      </div>
    </dialog>
  );
}
