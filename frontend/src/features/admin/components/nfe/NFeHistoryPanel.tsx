import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  Ban,
  Calendar,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  FileCode2,
  FileText,
  RefreshCw,
  Search,
  X,
  XCircle,
} from 'lucide-react';
import { FiscalInvoice } from '../../../../types';
import { api } from '../../../../services/api';
import { formatCurrencyBRL, formatDocumentBR, inputBaseClass } from './nfeConstants';

interface NFeHistoryPanelProps {
  tenantId?: number;
  invoices: FiscalInvoice[];
  loading: boolean;
  selectedMonth: string; // "YYYY-MM" ou "all"
  onMonthChange: (month: string) => void;
  onRefresh: () => void;
  onInvoiceUpdated: (updated: FiscalInvoice) => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

const MONTH_NAMES_PT = [
  'Janeiro',
  'Fevereiro',
  'Março',
  'Abril',
  'Maio',
  'Junho',
  'Julho',
  'Agosto',
  'Setembro',
  'Outubro',
  'Novembro',
  'Dezembro',
];

export const getCurrentYearMonth = (): string => {
  const now = new Date();
  const y = now.getFullYear();
  const m = String(now.getMonth() + 1).padStart(2, '0');
  return `${y}-${m}`;
};

const formatYearMonthLabel = (ym: string): string => {
  if (ym === 'all') return 'Todos os meses';
  const [yStr, mStr] = ym.split('-');
  const mIdx = Number(mStr) - 1;
  if (!yStr || Number.isNaN(mIdx) || mIdx < 0 || mIdx > 11) return ym;
  return `${MONTH_NAMES_PT[mIdx]} / ${yStr}`;
};

const shiftYearMonth = (ym: string, deltaMonths: number): string => {
  const base = ym === 'all' ? getCurrentYearMonth() : ym;
  const [yStr, mStr] = base.split('-');
  const d = new Date(Number(yStr), Number(mStr) - 1 + deltaMonths, 1);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
};

const buildMonthOptions = (selectedMonth: string): string[] => {
  const options = new Set<string>();
  const now = new Date();
  for (let i = 0; i < 18; i++) {
    const d = new Date(now.getFullYear(), now.getMonth() - i, 1);
    options.add(`${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`);
  }
  if (selectedMonth && selectedMonth !== 'all') {
    options.add(selectedMonth);
  }
  return Array.from(options).sort((a, b) => b.localeCompare(a));
};

export const NFeHistoryPanel: React.FC<NFeHistoryPanelProps> = ({
  tenantId,
  invoices,
  loading,
  selectedMonth,
  onMonthChange,
  onRefresh,
  onInvoiceUpdated,
  onMessage,
}) => {
  const idPrefix = useId();
  const cancelDialogRef = useRef<HTMLDialogElement>(null);

  const [statusFilter, setStatusFilter] = useState<string>('all');
  const [envFilter, setEnvFilter] = useState<string>('all');
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [busyKey, setBusyKey] = useState<string | null>(null);

  // Estado do modal de cancelamento
  const [cancelTarget, setCancelTarget] = useState<FiscalInvoice | null>(null);
  const [justificativa, setJustificativa] = useState('');
  const [cancelling, setCancelling] = useState(false);

  const monthOptions = useMemo(() => buildMonthOptions(selectedMonth), [selectedMonth]);

  const filteredInvoices = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return invoices.filter((inv) => {
      if (statusFilter !== 'all' && inv.status !== statusFilter) return false;
      if (envFilter !== 'all' && String(inv.ambiente) !== envFilter) return false;
      if (q) {
        const hay = `${inv.dest_nome} ${inv.dest_cpf_cnpj} ${inv.numero} ${inv.chave_acesso}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [invoices, statusFilter, envFilter, searchQuery]);

  const summary = useMemo(() => {
    let authorizedCount = 0;
    let authorizedTotal = 0;
    let cancelledCount = 0;
    let rejectedCount = 0;

    for (const inv of filteredInvoices) {
      if (inv.status === 'authorized') {
        authorizedCount++;
        authorizedTotal += Number(inv.valor_total) || 0;
      } else if (inv.status === 'cancelled') {
        cancelledCount++;
      } else {
        rejectedCount++;
      }
    }
    return { authorizedCount, authorizedTotal, cancelledCount, rejectedCount };
  }, [filteredInvoices]);

  // Controle nativo do <dialog> de cancelamento
  useEffect(() => {
    const dialog = cancelDialogRef.current;
    if (!dialog) return;
    if (cancelTarget) {
      if (!dialog.open) dialog.showModal();
    } else if (dialog.open) {
      dialog.close();
    }
  }, [cancelTarget]);

  // Fallback light-dismiss fora do <dialog>
  useEffect(() => {
    const dialog = cancelDialogRef.current;
    if (!dialog || 'closedBy' in HTMLDialogElement.prototype) return;

    const isOutside = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    let pressedOutside = false;
    const onDown = (e: PointerEvent) => {
      pressedOutside = isOutside(e);
    };
    const onUp = (e: PointerEvent) => {
      if (pressedOutside && isOutside(e)) dialog.close();
    };
    dialog.addEventListener('pointerdown', onDown);
    dialog.addEventListener('pointerup', onUp);
    return () => {
      dialog.removeEventListener('pointerdown', onDown);
      dialog.removeEventListener('pointerup', onUp);
    };
  }, []);

  const handleOpenCancelModal = (inv: FiscalInvoice) => {
    setCancelTarget(inv);
    setJustificativa('');
  };

  const handleCloseCancelModal = () => {
    if (cancelDialogRef.current) {
      cancelDialogRef.current.returnValue = '';
    }
    setCancelTarget(null);
    setJustificativa('');
  };

  const handleConfirmCancel = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!cancelTarget) return;

    const trimmed = justificativa.trim();
    if (trimmed.length < 15 || trimmed.length > 255) {
      onMessage({
        type: 'error',
        text: 'A justificativa do cancelamento deve ter entre 15 e 255 caracteres.',
      });
      return;
    }

    setCancelling(true);
    try {
      const updated = await api.cancelNFe(cancelTarget.id, trimmed, tenantId);
      onInvoiceUpdated(updated);
      handleCloseCancelModal();
      onMessage({
        type: 'success',
        text: `NF-e nº ${updated.numero} cancelada na SEFAZ! Protocolo: ${updated.cancel_protocolo || updated.cstat}`,
      });
    } catch (err: any) {
      onMessage({
        type: 'error',
        text: err.message || 'Erro ao cancelar NF-e na SEFAZ.',
      });
    } finally {
      setCancelling(false);
    }
  };

  const handleXML = async (inv: FiscalInvoice) => {
    setBusyKey(`xml-${inv.id}`);
    try {
      await api.downloadNFeXML(inv.id, inv.chave_acesso, tenantId);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao baixar XML.' });
    } finally {
      setBusyKey(null);
    }
  };

  const handleCancelXML = async (inv: FiscalInvoice) => {
    setBusyKey(`cxml-${inv.id}`);
    try {
      await api.downloadNFeCancelXML(inv.id, inv.chave_acesso, tenantId);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao baixar XML de cancelamento.' });
    } finally {
      setBusyKey(null);
    }
  };

  const handlePDF = async (inv: FiscalInvoice, inline: boolean) => {
    setBusyKey(`${inline ? 'view' : 'pdf'}-${inv.id}`);
    try {
      await api.downloadNFePDF(inv.id, { inline, chaveAcesso: inv.chave_acesso }, tenantId);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao gerar/baixar PDF da DANFE.' });
    } finally {
      setBusyKey(null);
    }
  };

  const handleCopy = async (chave: string) => {
    try {
      await navigator.clipboard.writeText(chave);
      onMessage({ type: 'success', text: 'Chave de acesso copiada!' });
    } catch {
      onMessage({ type: 'error', text: 'Não foi possível copiar a chave.' });
    }
  };

  const trimmedJustLen = justificativa.trim().length;

  return (
    <div className="space-y-4">
      {/* Cabeçalho + Seletor de Mês */}
      <div className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm space-y-4 dark:border-chumbo-800 dark:bg-chumbo-900/50">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-sm font-bold text-slate-900 dark:text-white">
              Histórico de NF-e — {formatYearMonthLabel(selectedMonth)}
            </h3>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Baixe os arquivos XML (&lt;nfeProc&gt; / cancelamento) e PDF da DANFE ou cancele notas dentro do prazo da SEFAZ.
            </p>
          </div>

          {/* Navegação por mês */}
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              onClick={() => onMonthChange(shiftYearMonth(selectedMonth, -1))}
              aria-label="Mês anterior"
              title="Mês anterior"
              className="inline-flex h-8 w-8 items-center justify-center rounded-xl border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-200"
            >
              <ChevronLeft className="h-4 w-4" aria-hidden="true" />
            </button>

            <div className="relative flex items-center">
              <Calendar className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
              <label htmlFor={`${idPrefix}-month`} className="sr-only">
                Filtrar histórico por mês
              </label>
              <select
                id={`${idPrefix}-month`}
                value={selectedMonth}
                onChange={(e) => onMonthChange(e.target.value)}
                className="h-8 rounded-xl border border-slate-300 bg-white pl-8 pr-3 text-xs font-bold text-slate-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-cyan-600 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-white"
              >
                <option value="all">Todos os meses</option>
                {monthOptions.map((ym) => (
                  <option key={ym} value={ym}>
                    {formatYearMonthLabel(ym)}
                  </option>
                ))}
              </select>
            </div>

            <button
              type="button"
              onClick={() => onMonthChange(shiftYearMonth(selectedMonth, 1))}
              aria-label="Próximo mês"
              title="Próximo mês"
              className="inline-flex h-8 w-8 items-center justify-center rounded-xl border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-200"
            >
              <ChevronRight className="h-4 w-4" aria-hidden="true" />
            </button>

            {selectedMonth !== getCurrentYearMonth() && (
              <button
                type="button"
                onClick={() => onMonthChange(getCurrentYearMonth())}
                className="h-8 rounded-xl border border-cyan-600/40 bg-cyan-50 px-2.5 text-[11px] font-bold text-cyan-800 hover:bg-cyan-100 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300"
              >
                Mês atual
              </button>
            )}

            <button
              type="button"
              disabled={loading}
              onClick={onRefresh}
              className="inline-flex h-8 items-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-200"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} aria-hidden="true" />
              Atualizar
            </button>
          </div>
        </div>

        {/* Cards de resumo do período */}
        <div className="grid gap-3 sm:grid-cols-3">
          <div className="rounded-xl border border-emerald-200 bg-emerald-50/70 p-3 dark:border-emerald-500/20 dark:bg-emerald-950/20">
            <span className="block text-[11px] font-semibold text-emerald-800 dark:text-emerald-300">
              Autorizadas no período ({summary.authorizedCount})
            </span>
            <strong className="mt-0.5 block font-mono text-base font-extrabold text-emerald-900 dark:text-emerald-200">
              {formatCurrencyBRL(summary.authorizedTotal)}
            </strong>
          </div>

          <div className="rounded-xl border border-slate-200 bg-slate-50 p-3 dark:border-chumbo-800 dark:bg-chumbo-950/50">
            <span className="block text-[11px] font-semibold text-slate-600 dark:text-slate-400">
              Canceladas
            </span>
            <strong className="mt-0.5 block font-mono text-base font-extrabold text-slate-900 dark:text-white">
              {summary.cancelledCount}
            </strong>
          </div>

          <div className="rounded-xl border border-slate-200 bg-slate-50 p-3 dark:border-chumbo-800 dark:bg-chumbo-950/50">
            <span className="block text-[11px] font-semibold text-slate-600 dark:text-slate-400">
              Rejeitadas / Erros
            </span>
            <strong className="mt-0.5 block font-mono text-base font-extrabold text-slate-900 dark:text-white">
              {summary.rejectedCount}
            </strong>
          </div>
        </div>

        {/* Filtros secundários: busca, status e ambiente */}
        <search className="grid gap-2.5 sm:grid-cols-[1fr_auto_auto]">
          <div className="relative">
            <label htmlFor={`${idPrefix}-search`} className="sr-only">
              Buscar por cliente, CPF/CNPJ, número ou chave
            </label>
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" aria-hidden="true" />
            <input
              id={`${idPrefix}-search`}
              type="search"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="Buscar por cliente, CPF/CNPJ, nº da nota ou chave..."
              className={`${inputBaseClass} pl-9`}
            />
          </div>

          <div>
            <label htmlFor={`${idPrefix}-status`} className="sr-only">
              Filtrar por status
            </label>
            <select
              id={`${idPrefix}-status`}
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              className={inputBaseClass}
            >
              <option value="all">Todos os status</option>
              <option value="authorized">Autorizadas</option>
              <option value="cancelled">Canceladas</option>
              <option value="rejected">Rejeitadas</option>
              <option value="error">Erros</option>
            </select>
          </div>

          <div>
            <label htmlFor={`${idPrefix}-env`} className="sr-only">
              Filtrar por ambiente
            </label>
            <select
              id={`${idPrefix}-env`}
              value={envFilter}
              onChange={(e) => setEnvFilter(e.target.value)}
              className={inputBaseClass}
            >
              <option value="all">Todos ambientes</option>
              <option value="1">Produção</option>
              <option value="2">Homologação</option>
            </select>
          </div>
        </search>
      </div>

      {/* Tabela de Histórico */}
      {filteredInvoices.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-slate-50/70 p-8 text-center dark:border-chumbo-800 dark:bg-chumbo-900/40">
          <FileText className="mx-auto h-8 w-8 text-slate-400" aria-hidden="true" />
          <p className="mt-2 text-xs font-semibold text-slate-700 dark:text-slate-300">
            Nenhuma NF-e encontrada para {formatYearMonthLabel(selectedMonth)}.
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            Troque o mês acima ou emita uma nova nota na aba Emitir NF-e.
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-2xl border border-slate-200 bg-white shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50">
          <table className="w-full min-w-[840px] text-left text-xs">
            <thead className="border-b border-slate-200 bg-slate-50 text-[11px] font-bold uppercase tracking-wider text-slate-600 dark:border-chumbo-800 dark:bg-chumbo-950/70 dark:text-slate-400">
              <tr>
                <th scope="col" className="px-4 py-3">NF-e / Data</th>
                <th scope="col" className="px-4 py-3">Destinatário</th>
                <th scope="col" className="px-4 py-3">Valor</th>
                <th scope="col" className="px-4 py-3">Status SEFAZ</th>
                <th scope="col" className="px-4 py-3 text-right">Arquivos &amp; Ações</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-chumbo-800/80">
              {filteredInvoices.map((inv) => {
                const dateStr = new Date(inv.issued_at || inv.created_at).toLocaleString('pt-BR', {
                  dateStyle: 'short',
                  timeStyle: 'short',
                });
                const cancelledDateStr = inv.cancelled_at
                  ? new Date(inv.cancelled_at).toLocaleString('pt-BR', {
                      dateStyle: 'short',
                      timeStyle: 'short',
                    })
                  : '';

                return (
                  <tr key={inv.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/30">
                    <td className="px-4 py-3 align-top">
                      <div className="flex items-center gap-1.5">
                        <strong className="font-mono text-slate-900 dark:text-white">
                          #{inv.numero}
                        </strong>
                        <span className="text-[11px] text-slate-500">Série {inv.serie}</span>
                        <span
                          className={`rounded-full px-1.5 py-0.5 text-[10px] font-bold ${
                            inv.ambiente === 1
                              ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-950/60 dark:text-emerald-300'
                              : 'bg-amber-100 text-amber-800 dark:bg-amber-950/60 dark:text-amber-300'
                          }`}
                        >
                          {inv.ambiente === 1 ? 'Prod' : 'Homol'}
                        </span>
                      </div>
                      <span className="block text-[11px] text-slate-500 dark:text-slate-400">
                        {dateStr}
                      </span>
                    </td>

                    <td className="px-4 py-3 align-top">
                      <strong className="block text-slate-900 dark:text-white">{inv.dest_nome}</strong>
                      <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400">
                        {formatDocumentBR(inv.dest_cpf_cnpj)} · {inv.dest_uf}
                      </span>
                    </td>

                    <td
                      className={`px-4 py-3 align-top font-mono font-bold ${
                        inv.status === 'cancelled'
                          ? 'text-slate-400 line-through dark:text-slate-500'
                          : 'text-slate-900 dark:text-white'
                      }`}
                    >
                      {formatCurrencyBRL(inv.valor_total)}
                    </td>

                    <td className="px-4 py-3 align-top max-w-xs">
                      {inv.status === 'authorized' ? (
                        <div className="space-y-1">
                          <span className="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-bold text-emerald-800 dark:bg-emerald-950/60 dark:text-emerald-300">
                            <CheckCircle2 className="h-3.5 w-3.5" aria-hidden="true" /> Autorizada ({inv.cstat || '100'})
                          </span>
                          {inv.chave_acesso && (
                            <button
                              type="button"
                              onClick={() => void handleCopy(inv.chave_acesso)}
                              className="flex items-center gap-1 font-mono text-[10px] text-slate-500 hover:text-cyan-700 dark:text-slate-400 dark:hover:text-laser-400"
                              title="Clique para copiar a chave de acesso"
                            >
                              <span className="truncate max-w-[190px]">{inv.chave_acesso}</span>
                              <Copy className="h-3 w-3 shrink-0" aria-hidden="true" />
                            </button>
                          )}
                        </div>
                      ) : inv.status === 'cancelled' ? (
                        <div className="space-y-1">
                          <span className="inline-flex items-center gap-1 rounded-full bg-slate-200 px-2 py-0.5 text-[11px] font-bold text-slate-800 dark:bg-chumbo-800 dark:text-slate-200">
                            <Ban className="h-3.5 w-3.5 text-rose-600 dark:text-rose-400" aria-hidden="true" /> Cancelada ({inv.cstat || '135'})
                          </span>
                          {cancelledDateStr && (
                            <span className="block text-[10px] text-slate-500 dark:text-slate-400">
                              Em {cancelledDateStr}
                              {inv.cancel_protocolo ? ` · Prot. ${inv.cancel_protocolo}` : ''}
                            </span>
                          )}
                          {inv.cancel_justificativa && (
                            <p className="text-[11px] text-slate-600 dark:text-slate-400 break-words">
                              “{inv.cancel_justificativa}”
                            </p>
                          )}
                        </div>
                      ) : inv.status === 'rejected' ? (
                        <div className="space-y-1">
                          <span className="inline-flex items-center gap-1 rounded-full bg-rose-100 px-2 py-0.5 text-[11px] font-bold text-rose-800 dark:bg-rose-950/60 dark:text-rose-300">
                            <XCircle className="h-3.5 w-3.5" aria-hidden="true" /> Rejeitada ({inv.cstat || 'SEFAZ'})
                          </span>
                          <p className="text-[11px] text-rose-700 dark:text-rose-300 break-words">
                            {inv.motivo}
                          </p>
                        </div>
                      ) : (
                        <div className="space-y-1">
                          <span className="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-bold text-amber-800 dark:bg-amber-950/60 dark:text-amber-300">
                            <AlertTriangle className="h-3.5 w-3.5" aria-hidden="true" /> Erro
                          </span>
                          <p className="text-[11px] text-amber-800 dark:text-amber-300 break-words">
                            {inv.motivo}
                          </p>
                        </div>
                      )}
                    </td>

                    <td className="px-4 py-3 align-top text-right">
                      <div className="inline-flex flex-wrap justify-end gap-1.5">
                        {inv.has_xml && (
                          <button
                            type="button"
                            disabled={busyKey === `xml-${inv.id}`}
                            onClick={() => void handleXML(inv)}
                            className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-[11px] font-bold text-slate-800 hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-200"
                          >
                            <FileCode2 className="h-3.5 w-3.5" aria-hidden="true" /> XML
                          </button>
                        )}
                        {inv.has_cancel_xml && (
                          <button
                            type="button"
                            disabled={busyKey === `cxml-${inv.id}`}
                            onClick={() => void handleCancelXML(inv)}
                            className="inline-flex items-center gap-1 rounded-lg border border-rose-300 bg-rose-50 px-2.5 py-1.5 text-[11px] font-bold text-rose-800 hover:bg-rose-100 disabled:opacity-50 dark:border-rose-500/40 dark:bg-rose-950/30 dark:text-rose-300"
                            title="Baixar XML oficial do evento de cancelamento (<procEventoNFe>)"
                          >
                            <FileCode2 className="h-3.5 w-3.5" aria-hidden="true" /> XML Canc.
                          </button>
                        )}
                        {inv.has_pdf && (
                          <>
                            <button
                              type="button"
                              disabled={busyKey === `view-${inv.id}`}
                              onClick={() => void handlePDF(inv, true)}
                              className="inline-flex items-center gap-1 rounded-lg border border-cyan-600/40 bg-cyan-50 px-2.5 py-1.5 text-[11px] font-bold text-cyan-800 hover:bg-cyan-100 disabled:opacity-50 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300"
                            >
                              <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" /> Ver PDF
                            </button>
                            <button
                              type="button"
                              disabled={busyKey === `pdf-${inv.id}`}
                              onClick={() => void handlePDF(inv, false)}
                              className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-2.5 py-1.5 text-[11px] font-bold text-white hover:bg-emerald-500 disabled:opacity-50"
                            >
                              <Download className="h-3.5 w-3.5" aria-hidden="true" /> PDF
                            </button>
                          </>
                        )}
                        {inv.status === 'authorized' && (
                          <button
                            type="button"
                            onClick={() => handleOpenCancelModal(inv)}
                            className="inline-flex items-center gap-1 rounded-lg border border-rose-300 bg-white px-2.5 py-1.5 text-[11px] font-bold text-rose-700 hover:bg-rose-50 dark:border-rose-500/40 dark:bg-chumbo-950 dark:text-rose-300 dark:hover:bg-rose-950/30"
                          >
                            <Ban className="h-3.5 w-3.5" aria-hidden="true" /> Cancelar
                          </button>
                        )}
                        {!inv.has_xml && !inv.has_pdf && inv.status !== 'authorized' && (
                          <span className="text-[11px] text-slate-400">—</span>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {/* Modal nativo <dialog> de confirmação de cancelamento na SEFAZ */}
      <dialog
        ref={cancelDialogRef}
        aria-labelledby={`${idPrefix}-cancel-title`}
        onClose={handleCloseCancelModal}
        {...({ closedby: 'any' } as Record<string, string>)}
        className="m-auto w-[min(94vw,520px)] flex-col overflow-hidden rounded-3xl border border-slate-200 bg-white p-0 text-slate-900 shadow-2xl open:flex dark:border-chumbo-800 dark:bg-chumbo-950 dark:text-white"
      >
        {cancelTarget && (
          <form onSubmit={handleConfirmCancel} className="nfe-form flex flex-col">
            <header className="flex items-center justify-between border-b border-slate-200 px-5 py-4 dark:border-chumbo-800">
              <div className="flex items-center gap-2.5">
                <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-rose-100 text-rose-700 dark:bg-rose-950/50 dark:text-rose-400">
                  <Ban className="h-5 w-5" aria-hidden="true" />
                </div>
                <div>
                  <h1 id={`${idPrefix}-cancel-title`} className="text-sm font-extrabold text-slate-900 dark:text-white">
                    Cancelar NF-e nº {cancelTarget.numero} (Série {cancelTarget.serie})
                  </h1>
                  <p className="text-[11px] text-slate-500 dark:text-slate-400">
                    {cancelTarget.dest_nome} · {formatCurrencyBRL(cancelTarget.valor_total)} ·{' '}
                    {cancelTarget.ambiente === 1 ? 'Produção' : 'Homologação'}
                  </p>
                </div>
              </div>

              <button
                type="button"
                onClick={() => cancelDialogRef.current?.close()}
                aria-label="Fechar janela de cancelamento"
                className="rounded-xl p-1.5 text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-chumbo-800"
              >
                <X className="h-4 w-4" aria-hidden="true" />
              </button>
            </header>

            <div className="space-y-3 p-5 text-xs">
              <div className="rounded-xl border border-amber-300 bg-amber-50 p-3 text-[11px] text-amber-950 dark:border-amber-500/30 dark:bg-amber-950/30 dark:text-amber-200">
                <strong>Atenção (SEFAZ-PR):</strong> esta ação envia um evento oficial de cancelamento (110111) e é{' '}
                <strong>irreversível</strong>. Só pode ser feita dentro do prazo legal (até 168h / 7 dias no PR) e se a mercadoria ainda não tiver circulado.
              </div>

              <div className="space-y-1">
                <label
                  htmlFor={`${idPrefix}-cancel-just`}
                  className="block text-xs font-semibold text-slate-800 dark:text-slate-200"
                >
                  Justificativa do cancelamento (mínimo 15 caracteres) <span aria-hidden="true" className="text-rose-500">*</span>
                </label>
                <textarea
                  id={`${idPrefix}-cancel-just`}
                  name="justificativa"
                  rows={3}
                  required
                  minLength={15}
                  maxLength={255}
                  value={justificativa}
                  onChange={(e) => setJustificativa(e.target.value)}
                  placeholder="Ex: Pedido cancelado pelo cliente antes do envio da mercadoria."
                  className={`${inputBaseClass} resize-y`}
                />
                <div className="flex items-center justify-between text-[11px] text-slate-500 dark:text-slate-400">
                  <span>Exigido pela SEFAZ: 15 a 255 caracteres.</span>
                  <span className={`font-mono font-bold ${trimmedJustLen < 15 ? 'text-amber-600 dark:text-amber-400' : 'text-emerald-600 dark:text-emerald-400'}`}>
                    {trimmedJustLen}/255
                  </span>
                </div>
              </div>
            </div>

            <footer className="flex items-center justify-end gap-2.5 border-t border-slate-200 bg-slate-50 px-5 py-3.5 dark:border-chumbo-800 dark:bg-chumbo-900/60">
              <button
                type="button"
                autoFocus
                disabled={cancelling}
                onClick={() => cancelDialogRef.current?.close()}
                className="rounded-xl border border-slate-300 bg-white px-4 py-2 text-xs font-bold text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
              >
                Manter NF-e
              </button>

              <button
                type="submit"
                disabled={cancelling || trimmedJustLen < 15}
                className="inline-flex items-center gap-1.5 rounded-xl bg-rose-600 px-4 py-2 text-xs font-bold text-white shadow-sm hover:bg-rose-500 disabled:opacity-50"
              >
                <Ban className="h-3.5 w-3.5" aria-hidden="true" />
                {cancelling ? 'Cancelando na SEFAZ...' : 'Confirmar Cancelamento'}
              </button>
            </footer>
          </form>
        )}
      </dialog>
    </div>
  );
};
