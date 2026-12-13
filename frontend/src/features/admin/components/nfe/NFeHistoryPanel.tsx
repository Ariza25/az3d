import React, { useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  Download,
  ExternalLink,
  FileCode2,
  FileText,
  RefreshCw,
  XCircle,
} from 'lucide-react';
import { FiscalInvoice } from '../../../../types';
import { api } from '../../../../services/api';
import { formatCurrencyBRL, formatDocumentBR } from './nfeConstants';

interface NFeHistoryPanelProps {
  tenantId?: number;
  invoices: FiscalInvoice[];
  loading: boolean;
  onRefresh: () => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

export const NFeHistoryPanel: React.FC<NFeHistoryPanelProps> = ({
  tenantId,
  invoices,
  loading,
  onRefresh,
  onMessage,
}) => {
  const [busyKey, setBusyKey] = useState<string | null>(null);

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

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-bold text-slate-900 dark:text-white">
            Histórico de NF-e Emitidas (XML + PDF DANFE)
          </h3>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Guarde sempre o arquivo XML autorizado (&lt;nfeProc&gt;) por no mínimo 5 anos.
          </p>
        </div>
        <button
          type="button"
          disabled={loading}
          onClick={onRefresh}
          className="inline-flex items-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} aria-hidden="true" />
          Atualizar
        </button>
      </div>

      {invoices.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-slate-50/70 p-8 text-center dark:border-chumbo-800 dark:bg-chumbo-900/40">
          <FileText className="mx-auto h-8 w-8 text-slate-400" aria-hidden="true" />
          <p className="mt-2 text-xs font-semibold text-slate-700 dark:text-slate-300">
            Nenhuma NF-e emitida ainda.
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            Quando você emitir uma nota, o XML autorizado e o PDF da DANFE ficarão disponíveis aqui para download.
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-2xl border border-slate-200 bg-white shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50">
          <table className="w-full min-w-[760px] text-left text-xs">
            <thead className="border-b border-slate-200 bg-slate-50 text-[11px] font-bold uppercase tracking-wider text-slate-600 dark:border-chumbo-800 dark:bg-chumbo-950/70 dark:text-slate-400">
              <tr>
                <th scope="col" className="px-4 py-3">NF-e / Data</th>
                <th scope="col" className="px-4 py-3">Destinatário</th>
                <th scope="col" className="px-4 py-3">Valor</th>
                <th scope="col" className="px-4 py-3">Status SEFAZ</th>
                <th scope="col" className="px-4 py-3 text-right">Arquivos (XML / PDF)</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-chumbo-800/80">
              {invoices.map((inv) => {
                const dateStr = new Date(inv.issued_at || inv.created_at).toLocaleString('pt-BR', {
                  dateStyle: 'short',
                  timeStyle: 'short',
                });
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

                    <td className="px-4 py-3 align-top font-mono font-bold text-slate-900 dark:text-white">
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
                      {inv.has_xml || inv.has_pdf ? (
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
                        </div>
                      ) : (
                        <span className="text-[11px] text-slate-400">—</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
};
