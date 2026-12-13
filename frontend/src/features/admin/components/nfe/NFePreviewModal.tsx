import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  Copy,
  ExternalLink,
  Eye,
  FileCode2,
  FileText,
  Send,
  X,
} from 'lucide-react';
import { NFePreviewResponse } from '../../../../types';
import {
  NFE_FREIGHT_MODES,
  NFE_PAYMENT_TYPES,
  formatCurrencyBRL,
  formatDocumentBR,
} from './nfeConstants';

interface NFePreviewModalProps {
  preview: NFePreviewResponse | null;
  emitting: boolean;
  onClose: () => void;
  onConfirmEmit: () => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

type PreviewViewMode = 'pdf' | 'danfe' | 'xml';

const formatCEP = (cep: string): string => {
  const digits = cep.replace(/\D/g, '');
  if (digits.length === 8) return `${digits.slice(0, 5)}-${digits.slice(5)}`;
  return cep;
};

export const NFePreviewModal: React.FC<NFePreviewModalProps> = ({
  preview,
  emitting,
  onClose,
  onConfirmEmit,
  onMessage,
}) => {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const [viewMode, setViewMode] = useState<PreviewViewMode>('danfe');

  const hasPdf = Boolean(preview?.pdf_base64);

  // Cria Blob URL do PDF da prévia quando disponível
  const pdfBlobUrl = useMemo(() => {
    if (!preview?.pdf_base64) return null;
    try {
      const bin = atob(preview.pdf_base64);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) {
        bytes[i] = bin.charCodeAt(i);
      }
      const blob = new Blob([bytes], { type: 'application/pdf' });
      return URL.createObjectURL(blob);
    } catch {
      return null;
    }
  }, [preview?.pdf_base64]);

  useEffect(() => {
    return () => {
      if (pdfBlobUrl) URL.revokeObjectURL(pdfBlobUrl);
    };
  }, [pdfBlobUrl]);

  useEffect(() => {
    if (preview) {
      setViewMode(preview.pdf_base64 ? 'pdf' : 'danfe');
    }
  }, [preview]);

  // Controle nativo do <dialog> via showModal()
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (preview) {
      if (!dialog.open) {
        dialog.showModal();
      }
    } else if (dialog.open) {
      dialog.close();
    }
  }, [preview]);

  // Fallback para light-dismiss fora do dialog onde `closedby` ainda não é suportado
  useEffect(() => {
    const dialog = dialogRef.current;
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
      if (pressedOutside && isOutside(e)) {
        dialog.close();
      }
    };

    dialog.addEventListener('pointerdown', onDown);
    dialog.addEventListener('pointerup', onUp);
    return () => {
      dialog.removeEventListener('pointerdown', onDown);
      dialog.removeEventListener('pointerup', onUp);
    };
  }, []);

  const handleDialogClose = () => {
    if (dialogRef.current) {
      dialogRef.current.returnValue = '';
    }
    onClose();
  };

  const handleCopyXML = async () => {
    if (!preview?.xml_preview) return;
    try {
      await navigator.clipboard.writeText(preview.xml_preview);
      onMessage({ type: 'success', text: 'XML rascunho copiado!' });
    } catch {
      onMessage({ type: 'error', text: 'Não foi possível copiar o XML.' });
    }
  };

  const paymentLabel =
    NFE_PAYMENT_TYPES.find((p) => p.value === preview?.nota.pagamento.tipo)?.label ||
    preview?.nota.pagamento.tipo ||
    '—';
  const freightLabel =
    NFE_FREIGHT_MODES.find((f) => f.value === preview?.nota.mod_frete)?.label ||
    String(preview?.nota.mod_frete ?? 9);

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      onClose={handleDialogClose}
      {...({ closedby: 'any' } as Record<string, string>)}
      className="m-auto w-[min(96vw,1040px)] max-h-[92vh] flex-col overflow-hidden rounded-3xl border border-slate-200 bg-slate-100 p-0 text-slate-900 shadow-2xl open:flex dark:border-chumbo-800 dark:bg-chumbo-950 dark:text-white"
    >
      {preview && (
        <>
          {/* Cabeçalho */}
          <header className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-white px-5 py-4 dark:border-chumbo-800 dark:bg-chumbo-900/80">
            <div className="flex items-center gap-3 min-w-0">
              <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-cyan-200 bg-cyan-50 text-cyan-700 dark:border-laser-500/30 dark:bg-laser-500/10 dark:text-laser-400">
                <Eye className="h-5 w-5" aria-hidden="true" />
              </div>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h1 id={titleId} className="text-base font-extrabold text-slate-900 dark:text-white">
                    Pré-visualização da NF-e nº {preview.numero} (Série {preview.serie})
                  </h1>
                  <span className="rounded-full bg-slate-200 px-2 py-0.5 text-[10px] font-extrabold uppercase text-slate-700 dark:bg-chumbo-800 dark:text-slate-300">
                    Sem valor fiscal (Prévia)
                  </span>
                  <span
                    className={`rounded-full px-2 py-0.5 text-[10px] font-extrabold uppercase ${
                      preview.ambiente === 1
                        ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-950/60 dark:text-emerald-300'
                        : 'bg-amber-100 text-amber-900 dark:bg-amber-950/60 dark:text-amber-300'
                    }`}
                  >
                    {preview.ambiente === 1 ? 'Produção' : 'Homologação'}
                  </span>
                </div>
                <p className="text-xs text-slate-500 dark:text-slate-400">
                  Confira todos os dados antes de transmitir para a SEFAZ. Nada foi enviado ou numerado ainda.
                </p>
              </div>
            </div>

            <button
              type="button"
              onClick={() => dialogRef.current?.close()}
              aria-label="Fechar pré-visualização"
              className="rounded-xl p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-chumbo-800 dark:hover:text-white"
            >
              <X className="h-5 w-5" aria-hidden="true" />
            </button>
          </header>

          {/* Barra de abas + alertas */}
          <div className="border-b border-slate-200 bg-slate-50 px-5 py-3 space-y-2.5 dark:border-chumbo-800 dark:bg-chumbo-900/40">
            {preview.warnings.length > 0 && (
              <div className="space-y-1.5">
                {preview.warnings.map((w, i) => (
                  <div
                    key={i}
                    className="flex items-start gap-2 rounded-xl border border-amber-300/70 bg-amber-50 px-3 py-1.5 text-[11px] text-amber-950 dark:border-amber-500/30 dark:bg-amber-950/30 dark:text-amber-200"
                  >
                    <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
                    <span>{w}</span>
                  </div>
                ))}
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap gap-2" role="tablist" aria-label="Formato da pré-visualização">
                {hasPdf && (
                  <button
                    type="button"
                    role="tab"
                    aria-selected={viewMode === 'pdf'}
                    onClick={() => setViewMode('pdf')}
                    className={`inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-bold transition-colors ${
                      viewMode === 'pdf'
                        ? 'bg-cyan-600 text-white dark:bg-laser-400 dark:text-chumbo-950'
                        : 'border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-300'
                    }`}
                  >
                    <FileText className="h-3.5 w-3.5" aria-hidden="true" />
                    PDF DANFE Real (sped-da)
                  </button>
                )}

                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'danfe'}
                  onClick={() => setViewMode('danfe')}
                  className={`inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-bold transition-colors ${
                    viewMode === 'danfe'
                      ? 'bg-cyan-600 text-white dark:bg-laser-400 dark:text-chumbo-950'
                      : 'border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-300'
                  }`}
                >
                  <Eye className="h-3.5 w-3.5" aria-hidden="true" />
                  Espelho DANFE (Conferência)
                </button>

                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'xml'}
                  onClick={() => setViewMode('xml')}
                  className={`inline-flex items-center gap-1.5 rounded-xl px-3.5 py-1.5 text-xs font-bold transition-colors ${
                    viewMode === 'xml'
                      ? 'bg-cyan-600 text-white dark:bg-laser-400 dark:text-chumbo-950'
                      : 'border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-300'
                  }`}
                >
                  <FileCode2 className="h-3.5 w-3.5" aria-hidden="true" />
                  XML Rascunho
                </button>
              </div>

              {pdfBlobUrl && (
                <a
                  href={pdfBlobUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
                >
                  <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
                  Abrir PDF em nova aba
                </a>
              )}
            </div>
          </div>

          {/* Corpo com rolagem */}
          <div className="flex-1 overflow-y-auto p-5">
            {/* MODO 1: PDF DANFE Real gerado pelo sped-da */}
            {viewMode === 'pdf' && pdfBlobUrl && (
              <div className="overflow-hidden rounded-2xl border border-slate-300 bg-white shadow-sm dark:border-chumbo-700">
                <iframe
                  title={`Pré-visualização PDF da DANFE nº ${preview.numero}`}
                  src={pdfBlobUrl}
                  className="h-[62vh] w-full border-0"
                />
              </div>
            )}

            {/* MODO 2: Espelho DANFE Visual (funciona sempre, mesmo sem PHP local) */}
            {viewMode === 'danfe' && (
              <div className="relative mx-auto max-w-4xl overflow-hidden rounded-2xl border-2 border-slate-800 bg-white p-5 text-slate-900 shadow-lg">
                {/* Marca d'água diagonal */}
                <div
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-0 flex items-center justify-center overflow-hidden"
                >
                  <span className="-rotate-24 select-none whitespace-nowrap text-3xl sm:text-5xl font-black uppercase tracking-widest text-rose-500/15">
                    PRÉ-VISUALIZAÇÃO · SEM VALOR FISCAL
                  </span>
                </div>

                <div className="relative space-y-3 text-[11px]">
                  {/* Canhoto */}
                  <div className="grid grid-cols-[1fr_auto] gap-2 border border-slate-700 p-2 text-[10px]">
                    <div>
                      <p className="font-bold uppercase">
                        RECEBEMOS DE {preview.nota.emitente.razao_social} OS PRODUTOS CONSTANTES DA NOTA FISCAL INDICADA AO LADO
                      </p>
                      <div className="mt-2 grid grid-cols-2 gap-4 pt-1 text-slate-500">
                        <span className="border-t border-slate-400 pt-0.5">DATA DE RECEBIMENTO</span>
                        <span className="border-t border-slate-400 pt-0.5">IDENTIFICAÇÃO E ASSINATURA DO RECEBEDOR</span>
                      </div>
                    </div>
                    <div className="border-l border-slate-700 pl-3 text-center">
                      <strong className="block text-xs">NF-e</strong>
                      <span className="block font-mono font-bold">Nº {String(preview.numero).padStart(9, '0')}</span>
                      <span className="block font-mono">SÉRIE {preview.serie}</span>
                    </div>
                  </div>

                  {/* Cabeçalho Principal DANFE */}
                  <div className="grid gap-0 border border-slate-700 sm:grid-cols-[1.4fr_0.7fr_1.3fr]">
                    <div className="border-b border-slate-700 p-2.5 sm:border-b-0 sm:border-r">
                      <strong className="block text-sm font-black uppercase text-slate-950">
                        {preview.nota.emitente.nome_fantasia || preview.nota.emitente.razao_social}
                      </strong>
                      <p className="font-semibold">{preview.nota.emitente.razao_social}</p>
                      <p className="text-slate-700">
                        {preview.nota.emitente.endereco.logradouro}, {preview.nota.emitente.endereco.numero}
                        {preview.nota.emitente.endereco.complemento ? ` — ${preview.nota.emitente.endereco.complemento}` : ''}
                      </p>
                      <p className="text-slate-700">
                        {preview.nota.emitente.endereco.bairro} — {preview.nota.emitente.endereco.municipio}/{preview.nota.emitente.endereco.uf} · CEP{' '}
                        {formatCEP(preview.nota.emitente.endereco.cep)}
                      </p>
                      <p className="mt-1 font-mono text-[10px] text-slate-600">
                        CRT 4 (MEI Simples Nacional) · IBGE {preview.nota.emitente.endereco.cmun}
                      </p>
                    </div>

                    <div className="border-b border-slate-700 p-2.5 text-center sm:border-b-0 sm:border-r">
                      <strong className="block text-sm font-black">DANFE</strong>
                      <span className="block text-[9px] leading-tight text-slate-600">
                        Documento Auxiliar da Nota Fiscal Eletrônica
                      </span>
                      <div className="my-1.5 inline-block border border-slate-700 px-2 py-0.5 text-[10px] font-bold">
                        1 — SAÍDA
                      </div>
                      <p className="font-mono font-bold">Nº {String(preview.numero).padStart(9, '0')}</p>
                      <p className="font-mono text-[10px]">SÉRIE {preview.serie} · MOD. 55</p>
                    </div>

                    <div className="p-2.5 space-y-1.5">
                      <div>
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Chave de Acesso (Prévia)</span>
                        <p className="font-mono text-[10px] font-bold break-all">
                          {preview.chave_preview || 'Será gerada na transmissão para a SEFAZ'}
                        </p>
                      </div>
                      <div className="border-t border-slate-300 pt-1">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Protocolo de Autorização</span>
                        <p className="font-mono text-[10px] font-bold text-rose-700">
                          AGUARDANDO TRANSMISSÃO — SEM VALOR FISCAL
                        </p>
                      </div>
                    </div>
                  </div>

                  {/* Natureza da Operação / CNPJ / IE */}
                  <div className="grid grid-cols-1 border border-slate-700 sm:grid-cols-3">
                    <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                      <span className="block text-[9px] font-bold uppercase text-slate-500">Natureza da Operação</span>
                      <strong className="uppercase">{preview.nota.nat_op}</strong>
                    </div>
                    <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                      <span className="block text-[9px] font-bold uppercase text-slate-500">CNPJ Emitente</span>
                      <strong className="font-mono">{formatDocumentBR(preview.nota.emitente.cnpj)}</strong>
                    </div>
                    <div className="p-2">
                      <span className="block text-[9px] font-bold uppercase text-slate-500">Inscrição Estadual</span>
                      <strong className="font-mono">{preview.nota.emitente.ie}</strong>
                    </div>
                  </div>

                  {/* Destinatário */}
                  <div>
                    <div className="bg-slate-200 px-2 py-0.5 text-[10px] font-extrabold uppercase text-slate-800">
                      Destinatário / Remetente
                    </div>
                    <div className="grid border border-slate-700 sm:grid-cols-3">
                      <div className="border-b border-slate-700 p-2 sm:col-span-2 sm:border-r">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Nome / Razão Social</span>
                        <strong>
                          {preview.ambiente === 2
                            ? `${preview.nota.destinatario.nome} (em homologação vai como texto padrão SEFAZ)`
                            : preview.nota.destinatario.nome}
                        </strong>
                      </div>
                      <div className="border-b border-slate-700 p-2">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">CPF / CNPJ</span>
                        <strong className="font-mono">{formatDocumentBR(preview.nota.destinatario.cpf_cnpj)}</strong>
                      </div>
                      <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Endereço</span>
                        <span>
                          {preview.nota.destinatario.endereco.logradouro}, {preview.nota.destinatario.endereco.numero}
                          {preview.nota.destinatario.endereco.complemento ? ` (${preview.nota.destinatario.endereco.complemento})` : ''}
                        </span>
                      </div>
                      <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Bairro / CEP</span>
                        <span>
                          {preview.nota.destinatario.endereco.bairro} · CEP {formatCEP(preview.nota.destinatario.endereco.cep)}
                        </span>
                      </div>
                      <div className="p-2">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Município / UF / IBGE</span>
                        <span>
                          {preview.nota.destinatario.endereco.municipio}/{preview.nota.destinatario.endereco.uf} ·{' '}
                          <span className="font-mono">{preview.nota.destinatario.endereco.cmun}</span>
                        </span>
                      </div>
                    </div>
                  </div>

                  {/* Cálculo do Imposto / Totais */}
                  <div>
                    <div className="bg-slate-200 px-2 py-0.5 text-[10px] font-extrabold uppercase text-slate-800">
                      Cálculo do Imposto (MEI — CRT 4) &amp; Totais
                    </div>
                    <div className="grid grid-cols-2 border border-slate-700 sm:grid-cols-5">
                      <div className="border-b border-r border-slate-700 p-2 sm:border-b-0">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Valor Produtos</span>
                        <strong className="font-mono">{formatCurrencyBRL(preview.valor_produtos)}</strong>
                      </div>
                      <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Frete</span>
                        <strong className="font-mono">{formatCurrencyBRL(preview.valor_frete)}</strong>
                      </div>
                      <div className="border-b border-r border-slate-700 p-2 sm:border-b-0">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">Desconto</span>
                        <strong className="font-mono">{formatCurrencyBRL(preview.valor_desconto)}</strong>
                      </div>
                      <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                        <span className="block text-[9px] font-bold uppercase text-slate-500">ICMS / PIS / COFINS</span>
                        <strong className="font-mono">R$ 0,00 (DAS-MEI)</strong>
                      </div>
                      <div className="col-span-2 bg-slate-100 p-2 sm:col-span-1">
                        <span className="block text-[9px] font-bold uppercase text-slate-600">Valor Total NF-e</span>
                        <strong className="font-mono text-sm font-black text-emerald-800">
                          {formatCurrencyBRL(preview.valor_total)}
                        </strong>
                      </div>
                    </div>
                  </div>

                  {/* Transporte / Pagamento */}
                  <div className="grid border border-slate-700 sm:grid-cols-3">
                    <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                      <span className="block text-[9px] font-bold uppercase text-slate-500">Modalidade de Frete</span>
                      <span>{freightLabel}</span>
                    </div>
                    <div className="border-b border-slate-700 p-2 sm:border-b-0 sm:border-r">
                      <span className="block text-[9px] font-bold uppercase text-slate-500">Pesos (Líquido / Bruto)</span>
                      <span className="font-mono">
                        {preview.peso_liquido_kg.toFixed(3)} kg / {preview.peso_bruto_kg.toFixed(3)} kg
                      </span>
                    </div>
                    <div className="p-2">
                      <span className="block text-[9px] font-bold uppercase text-slate-500">Pagamento</span>
                      <span>
                        {paymentLabel} · <strong className="font-mono">{formatCurrencyBRL(preview.nota.pagamento.valor)}</strong>
                      </span>
                    </div>
                  </div>

                  {/* Tabela de Produtos */}
                  <div>
                    <div className="bg-slate-200 px-2 py-0.5 text-[10px] font-extrabold uppercase text-slate-800">
                      Dados dos Produtos / Serviços ({preview.nota.itens.length})
                    </div>
                    <div className="overflow-x-auto border border-slate-700">
                      <table className="w-full text-left text-[10px]">
                        <thead className="border-b border-slate-700 bg-slate-100 font-bold uppercase">
                          <tr>
                            <th className="border-r border-slate-400 px-2 py-1">Cód.</th>
                            <th className="border-r border-slate-400 px-2 py-1">Descrição</th>
                            <th className="border-r border-slate-400 px-2 py-1">NCM</th>
                            <th className="border-r border-slate-400 px-2 py-1">CSOSN</th>
                            <th className="border-r border-slate-400 px-2 py-1">CFOP</th>
                            <th className="border-r border-slate-400 px-2 py-1">UN</th>
                            <th className="border-r border-slate-400 px-2 py-1 text-right">Qtd</th>
                            <th className="border-r border-slate-400 px-2 py-1 text-right">V. Unit</th>
                            <th className="px-2 py-1 text-right">V. Total</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y divide-slate-300">
                          {preview.nota.itens.map((it, idx) => (
                            <tr key={idx}>
                              <td className="border-r border-slate-300 px-2 py-1 font-mono">{it.codigo}</td>
                              <td className="border-r border-slate-300 px-2 py-1">
                                <span className="font-semibold">{it.descricao}</span>
                                {it.cest && (
                                  <span className="ml-1.5 font-mono text-[9px] text-slate-500">CEST {it.cest}</span>
                                )}
                              </td>
                              <td className="border-r border-slate-300 px-2 py-1 font-mono">{it.ncm}</td>
                              <td className="border-r border-slate-300 px-2 py-1 font-mono">{it.origem}{it.csosn}</td>
                              <td className="border-r border-slate-300 px-2 py-1 font-mono">{it.cfop}</td>
                              <td className="border-r border-slate-300 px-2 py-1 font-mono">{it.unidade}</td>
                              <td className="border-r border-slate-300 px-2 py-1 text-right font-mono">{it.quantidade}</td>
                              <td className="border-r border-slate-300 px-2 py-1 text-right font-mono">
                                {formatCurrencyBRL(it.valor_unitario)}
                              </td>
                              <td className="px-2 py-1 text-right font-mono font-bold">
                                {formatCurrencyBRL(it.quantidade * it.valor_unitario)}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>

                  {/* Dados Adicionais */}
                  <div className="border border-slate-700 p-2">
                    <span className="block text-[9px] font-bold uppercase text-slate-500">
                      Dados Adicionais — Informações Complementares
                    </span>
                    <p className="mt-0.5 whitespace-pre-wrap text-[10px] text-slate-800">
                      {preview.nota.inf_cpl}
                    </p>
                  </div>

                  {!preview.engine_rendered && preview.engine_note && (
                    <p className="rounded-lg border border-slate-300 bg-slate-100 px-3 py-1.5 text-[10px] text-slate-600">
                      <strong>Nota:</strong> exibindo espelho visual de conferência (para pré-visualizar também o PDF real do{' '}
                      <code className="font-mono">sped-da</code> e o XML <code className="font-mono">&lt;NFe&gt;</code>, suba o backend via Docker). Detalhe: {preview.engine_note}
                    </p>
                  )}
                </div>
              </div>
            )}

            {/* MODO 3: XML Rascunho */}
            {viewMode === 'xml' && (
              <div className="space-y-2.5">
                {preview.xml_preview ? (
                  <>
                    <div className="flex items-center justify-between">
                      <span className="text-xs font-semibold text-slate-600 dark:text-slate-300">
                        XML &lt;NFe&gt; validado pelo <code className="font-mono">sped-nfe</code> (sem assinatura e sem protocolo)
                      </span>
                      <button
                        type="button"
                        onClick={() => void handleCopyXML()}
                        className="inline-flex items-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3 py-1.5 text-xs font-bold text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
                      >
                        <Copy className="h-3.5 w-3.5" aria-hidden="true" />
                        Copiar XML
                      </button>
                    </div>
                    <pre className="max-h-[56vh] overflow-auto rounded-2xl border border-slate-300 bg-slate-950 p-4 font-mono text-[11px] leading-relaxed text-emerald-300 dark:border-chumbo-700">
                      {preview.xml_preview}
                    </pre>
                  </>
                ) : (
                  <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-6 text-center text-xs text-slate-600 dark:border-chumbo-700 dark:bg-chumbo-900/50 dark:text-slate-300">
                    <FileCode2 className="mx-auto h-7 w-7 text-slate-400" aria-hidden="true" />
                    <p className="mt-2 font-bold text-slate-800 dark:text-white">
                      XML rascunho disponível quando o motor PHP (Docker) estiver ativo
                    </p>
                    <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                      {preview.engine_note || 'Suba o backend com docker compose up --build backend para renderizar o XML oficial e o PDF real do sped-da na pré-visualização.'}
                    </p>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Rodapé de confirmação */}
          <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-200 bg-white px-5 py-3.5 dark:border-chumbo-800 dark:bg-chumbo-900/80">
            <div className="text-xs text-slate-600 dark:text-slate-300">
              Total da NF-e:{' '}
              <strong className="font-mono text-sm font-extrabold text-emerald-700 dark:text-emerald-400">
                {formatCurrencyBRL(preview.valor_total)}
              </strong>
            </div>

            <div className="flex flex-wrap items-center gap-2.5">
              <button
                type="button"
                autoFocus
                disabled={emitting}
                onClick={() => dialogRef.current?.close()}
                className="rounded-xl border border-slate-300 bg-white px-4 py-2 text-xs font-bold text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200 dark:hover:bg-chumbo-800"
              >
                Voltar e editar
              </button>

              <button
                type="button"
                disabled={emitting || !preview.can_emit}
                onClick={onConfirmEmit}
                className="inline-flex items-center gap-2 rounded-xl bg-gradient-to-r from-cyan-600 to-emerald-600 px-5 py-2 text-xs font-bold text-white shadow-md hover:from-cyan-500 hover:to-emerald-500 disabled:opacity-50"
              >
                <Send className="h-4 w-4" aria-hidden="true" />
                {emitting
                  ? 'Transmitindo à SEFAZ...'
                  : preview.can_emit
                    ? 'Confirmar e Emitir NF-e na SEFAZ'
                    : 'Envie o Certificado A1 para emitir'}
              </button>
            </div>
          </footer>
        </>
      )}
    </dialog>
  );
};
