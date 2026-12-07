import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  Flame,
  Loader2,
  Pin,
  RefreshCw,
  Rocket,
  Save,
} from 'lucide-react';
import {
  ShopeeAutoBoostConfig,
  ShopeeBoostCandidate,
  ShopeeBoostedItem,
} from '../../../../types';
import { api } from '../../../../services/api';

interface ShopeeAutoBoostCardProps {
  tenantId?: number;
  isConnected: boolean;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

const formatCountdown = (seconds: number): string => {
  if (!seconds || seconds <= 0) return 'Pronto';
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = seconds % 60;
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
};

export const ShopeeAutoBoostCard: React.FC<ShopeeAutoBoostCardProps> = ({
  tenantId,
  isConnected,
  onMessage,
}) => {
  const [config, setConfig] = useState<ShopeeAutoBoostConfig>({
    enabled: false,
    mode: 'top_sales',
    max_items: 5,
    pinned_item_ids: [],
    last_status: 'idle',
    last_message: '',
  });
  const [currentlyBoosted, setCurrentlyBoosted] = useState<ShopeeBoostedItem[]>([]);
  const [candidates, setCandidates] = useState<ShopeeBoostCandidate[]>([]);
  const [liveWarning, setLiveWarning] = useState('');
  const [cronConfigured, setCronConfigured] = useState(false);
  const [busy, setBusy] = useState<'load' | 'save' | 'run' | null>(null);

  const loadStatus = async () => {
    if (!tenantId || !isConnected) return;
    setBusy('load');
    try {
      const data = await api.getShopeeAutoBoostStatus(tenantId);
      setConfig(data.config);
      setCurrentlyBoosted((data.currently_boosted || []).filter((b) => b.cooldown_second > 0));
      setCandidates(data.candidates || []);
      setLiveWarning(data.live_warning || '');
      setCronConfigured(Boolean(data.cron_configured));
    } catch (err: any) {
      setLiveWarning(err.message || 'Não foi possível carregar o status do Auto-Boost da Shopee.');
    } finally {
      setBusy(null);
    }
  };

  useEffect(() => {
    if (isConnected) {
      void loadStatus();
    }
  }, [tenantId, isConnected]);

  const handleSaveConfig = async (nextConfig = config) => {
    if (!tenantId) return;
    setBusy('save');
    try {
      const res = await api.updateShopeeAutoBoostConfig(
        {
          enabled: nextConfig.enabled,
          mode: nextConfig.mode,
          max_items: 5,
          pinned_item_ids: nextConfig.pinned_item_ids,
        },
        tenantId,
      );
      setConfig(res.config);
      onMessage({ type: 'success', text: res.message || 'Auto-Boost da Shopee atualizado.' });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao salvar Auto-Boost da Shopee.' });
    } finally {
      setBusy(null);
    }
  };

  const handleRunNow = async () => {
    if (!tenantId) return;
    setBusy('run');
    try {
      const res = await api.runShopeeAutoBoostNow(tenantId);
      setConfig(res.config);
      setCurrentlyBoosted((res.result.currently_boosted || []).filter((b) => b.cooldown_second > 0));
      if (res.result.candidates && res.result.candidates.length > 0) {
        setCandidates(res.result.candidates);
      }
      onMessage({
        type: res.result.status === 'boosted' || res.result.status === 'cooldown' ? 'success' : 'error',
        text: res.result.message,
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao executar boost na Shopee.' });
    } finally {
      setBusy(null);
    }
  };

  const togglePin = (itemId: number) => {
    setConfig((prev) => {
      const exists = prev.pinned_item_ids.includes(itemId);
      if (exists) {
        return { ...prev, pinned_item_ids: prev.pinned_item_ids.filter((id) => id !== itemId) };
      }
      if (prev.pinned_item_ids.length >= 5) {
        onMessage({ type: 'error', text: 'A Shopee permite impulsionar no máximo 5 anúncios por ciclo de 4h.' });
        return prev;
      }
      return { ...prev, pinned_item_ids: [...prev.pinned_item_ids, itemId] };
    });
  };

  const activeSlots = currentlyBoosted.length;
  const minCooldown = currentlyBoosted.reduce(
    (acc, item) => (item.cooldown_second > 0 && (acc === 0 || item.cooldown_second < acc) ? item.cooldown_second : acc),
    0,
  );

  return (
    <section className="rounded-2xl border border-orange-300/80 bg-white p-5 shadow-sm dark:border-orange-500/30 dark:bg-chumbo-950/60">
      <div className="flex flex-col gap-3 md:flex-row md:items-start md:justify-between">
        <div className="flex items-start gap-3">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-orange-100 text-orange-700 dark:bg-orange-500/20 dark:text-orange-300">
            <Rocket className="h-5 w-5" aria-hidden="true" />
          </div>
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h4 className="font-extrabold text-slate-900 dark:text-white">
                Auto-Boost Shopee (Top 5 a cada 4h)
              </h4>
              <span
                className={`rounded-full px-2 py-0.5 text-[10px] font-bold uppercase ${
                  config.enabled
                    ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                    : 'bg-slate-100 text-slate-600 dark:bg-chumbo-800 dark:text-slate-300'
                }`}
              >
                {config.enabled ? 'Cron Ativo' : 'Pausado'}
              </span>
              <span className="rounded-full border border-orange-200 bg-orange-50 px-2 py-0.5 font-mono text-[10px] font-bold text-orange-800 dark:border-orange-500/30 dark:bg-orange-500/10 dark:text-orange-300">
                Slots: {activeSlots}/5
                {minCooldown > 0 ? ` · próx. em ${formatCountdown(minCooldown)}` : ''}
              </span>
            </div>
            <p className="mt-1 text-xs text-slate-600 dark:text-slate-400">
              Usa a API oficial da Shopee (<code>v2.product.boost_item</code>) para impulsionar automaticamente seus 5 anúncios/kits mais vendidos sempre que o ciclo de 4 horas liberar.
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void loadStatus()}
            disabled={!isConnected || busy !== null}
            className="inline-flex items-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-bold text-slate-700 hover:bg-slate-50 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200 dark:hover:bg-chumbo-800"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${busy === 'load' ? 'animate-spin' : ''}`} />
            Atualizar
          </button>
          <button
            type="button"
            onClick={() => void handleRunNow()}
            disabled={!isConnected || busy !== null}
            className="inline-flex items-center gap-1.5 rounded-xl bg-orange-600 px-3.5 py-2 text-xs font-extrabold text-white shadow-sm transition hover:bg-orange-700 disabled:opacity-50 dark:bg-orange-500 dark:hover:bg-orange-400"
          >
            {busy === 'run' ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Rocket className="h-3.5 w-3.5" />}
            Impulsionar Top 5 Agora
          </button>
        </div>
      </div>

      {!isConnected ? (
        <p className="mt-3 rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs text-slate-500 dark:border-chumbo-800 dark:bg-chumbo-900/60 dark:text-slate-400">
          Conecte sua loja Shopee acima para habilitar o impulsionamento automático via API oficial.
        </p>
      ) : (
        <div className="mt-4 space-y-4">
          {liveWarning && (
            <div className="flex items-start gap-2 rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{liveWarning}</span>
            </div>
          )}

          {/* Controls */}
          <div className="grid gap-3 md:grid-cols-2">
            <label className="flex items-start gap-3 rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs dark:border-chumbo-800 dark:bg-chumbo-900/70">
              <input
                type="checkbox"
                checked={config.enabled}
                onChange={(e) => {
                  const next = { ...config, enabled: e.target.checked };
                  setConfig(next);
                  void handleSaveConfig(next);
                }}
                className="mt-0.5"
              />
              <span>
                <strong className="block text-slate-900 dark:text-white">
                  Ativar impulsionamento automático a cada 4h
                </strong>
                <span className="text-slate-500 dark:text-slate-400">
                  Verifica o cooldown real da Shopee e impulsiona assim que as 5 vagas liberarem (pula itens sem estoque).
                </span>
              </span>
            </label>

            <div className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs dark:border-chumbo-800 dark:bg-chumbo-900/70">
              <span className="block font-bold text-slate-900 dark:text-white">Critério de seleção dos 5 anúncios</span>
              <div className="mt-2 flex flex-wrap gap-2">
                {(
                  [
                    { id: 'top_sales', label: 'Top 5 mais vendidos (automático)' },
                    { id: 'manual', label: 'Fixar até 5 anúncios manualmente' },
                  ] as const
                ).map((opt) => (
                  <button
                    key={opt.id}
                    type="button"
                    onClick={() => setConfig((prev) => ({ ...prev, mode: opt.id }))}
                    className={`rounded-lg border px-2.5 py-1 text-[11px] font-bold transition ${
                      config.mode === opt.id
                        ? 'border-orange-600 bg-orange-600 text-white dark:border-orange-400 dark:bg-orange-500'
                        : 'border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300'
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
                <button
                  type="button"
                  onClick={() => void handleSaveConfig(config)}
                  disabled={busy !== null}
                  className="ml-auto inline-flex items-center gap-1 rounded-lg bg-slate-900 px-2.5 py-1 text-[11px] font-bold text-white hover:bg-slate-800 disabled:opacity-50 dark:bg-white dark:text-chumbo-950"
                >
                  <Save className="h-3 w-3" />
                  Salvar
                </button>
              </div>
            </div>
          </div>

          {config.last_message && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-[11px] text-slate-600 dark:border-chumbo-800 dark:bg-chumbo-900/50 dark:text-slate-300">
              <span className="flex items-center gap-1.5">
                <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" />
                <span>{config.last_message}</span>
              </span>
              {config.last_run_at && (
                <span className="font-mono text-[10px] text-slate-400">
                  Última execução: {new Date(config.last_run_at).toLocaleString('pt-BR')}
                </span>
              )}
            </div>
          )}

          {!cronConfigured && config.enabled && (
            <div className="rounded-xl border border-cyan-200 bg-cyan-50 p-2.5 text-[11px] text-cyan-900 dark:border-laser-500/30 dark:bg-laser-500/10 dark:text-laser-200">
              <strong>Agendamento em nuvem:</strong> para rodar 24h mesmo sem ninguém logado no painel, configure o Google Cloud Scheduler apontando para{' '}
              <code>POST /api/cron/shopee/auto-boost</code> com o cabeçalho <code>X-Cron-Secret</code>.
            </div>
          )}

          {/* Live Currently Boosted Slots */}
          {currentlyBoosted.length > 0 && (
            <div className="space-y-2">
              <h5 className="flex items-center gap-1.5 text-xs font-bold text-slate-800 dark:text-slate-200">
                <Clock className="h-3.5 w-3.5 text-orange-600 dark:text-orange-400" />
                <span>Impulsionados agora na Shopee ({currentlyBoosted.length}/5)</span>
              </h5>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {currentlyBoosted.map((item) => (
                  <div
                    key={item.item_id}
                    className="flex items-center justify-between gap-2 rounded-xl border border-orange-200 bg-orange-50/70 px-3 py-2 text-xs dark:border-orange-500/30 dark:bg-orange-500/10"
                  >
                    <div className="min-w-0">
                      <strong className="block truncate text-slate-900 dark:text-white">
                        {item.title || `Item #${item.item_id}`}
                      </strong>
                      <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400">
                        ID {item.item_id}
                        {typeof item.sales === 'number' ? ` · ${item.sales} vendas` : ''}
                      </span>
                    </div>
                    <span className="shrink-0 rounded-lg bg-orange-600 px-2 py-0.5 font-mono text-[10px] font-bold text-white">
                      {formatCountdown(item.cooldown_second)}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Top Candidates Ranking */}
          {candidates.length > 0 && (
            <div className="space-y-2">
              <h5 className="flex items-center justify-between text-xs font-bold text-slate-800 dark:text-slate-200">
                <span className="flex items-center gap-1.5">
                  <Flame className="h-3.5 w-3.5 text-amber-500" />
                  <span>
                    {config.mode === 'manual'
                      ? `Selecione até 5 anúncios fixos (${config.pinned_item_ids.length}/5 selecionados)`
                      : 'Ranking Top Anúncios por Vendas (Top 5 entram no ciclo automático)'}
                  </span>
                </span>
                <span className="text-[10px] font-normal text-slate-400">Mostrando top {Math.min(candidates.length, 10)}</span>
              </h5>
              <div className="max-h-60 space-y-1.5 overflow-y-auto pr-1">
                {candidates.slice(0, 10).map((cand, idx) => {
                  const isPinned = config.pinned_item_ids.includes(cand.item_id);
                  const isTop5Auto = config.mode === 'top_sales' && idx < 5 && cand.stock > 0;
                  return (
                    <div
                      key={cand.item_id}
                      className={`flex items-center justify-between gap-2 rounded-xl border px-3 py-2 text-xs ${
                        isPinned || isTop5Auto
                          ? 'border-orange-300 bg-orange-50/40 dark:border-orange-500/30 dark:bg-orange-500/5'
                          : 'border-slate-200 bg-slate-50/60 dark:border-chumbo-800 dark:bg-chumbo-900/50'
                      }`}
                    >
                      <div className="flex min-w-0 items-center gap-2.5">
                        {config.mode === 'manual' ? (
                          <button
                            type="button"
                            onClick={() => togglePin(cand.item_id)}
                            className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-lg border transition ${
                              isPinned
                                ? 'border-orange-600 bg-orange-600 text-white'
                                : 'border-slate-300 bg-white text-slate-400 hover:border-orange-400 dark:border-chumbo-700 dark:bg-chumbo-950'
                            }`}
                            title={isPinned ? 'Remover da lista fixa' : 'Fixar para boost a cada 4h'}
                          >
                            <Pin className="h-3 w-3" />
                          </button>
                        ) : (
                          <span
                            className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-lg font-mono text-[10px] font-extrabold ${
                              isTop5Auto
                                ? 'bg-orange-600 text-white'
                                : 'bg-slate-200 text-slate-600 dark:bg-chumbo-800 dark:text-slate-300'
                            }`}
                          >
                            #{idx + 1}
                          </span>
                        )}
                        <div className="min-w-0">
                          <strong className="block truncate text-slate-900 dark:text-white">{cand.title}</strong>
                          <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400">
                            ID {cand.item_id} · <strong>{cand.sales} vendas</strong> · {cand.views} visitas · Estoque {cand.stock}
                          </span>
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-1.5">
                        {cand.stock <= 0 && (
                          <span className="rounded bg-rose-100 px-1.5 py-0.5 text-[10px] font-bold text-rose-700 dark:bg-rose-500/20 dark:text-rose-300">
                            Sem estoque
                          </span>
                        )}
                        {cand.boosted && (
                          <span className="rounded bg-emerald-100 px-1.5 py-0.5 font-mono text-[10px] font-bold text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300">
                            Ativo ({formatCountdown(cand.cooldown_second)})
                          </span>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      )}
    </section>
  );
};
