import React, { useEffect, useId, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  Copy,
  CreditCard,
  Download,
  ExternalLink,
  Eye,
  FileCode2,
  FileText,
  Package,
  Plus,
  Search,
  Send,
  ShoppingBag,
  Trash2,
  User,
} from 'lucide-react';
import {
  EmitNFeInput,
  FiscalInvoice,
  NFeItemInput,
  NFePreviewResponse,
  Order,
  Product,
  TenantFiscalConfig,
} from '../../../../types';
import { api } from '../../../../services/api';
import {
  BRAZILIAN_UFS,
  MEI_CSOSN_OPTIONS,
  NFE_FREIGHT_MODES,
  NFE_ORIGIN_OPTIONS,
  NFE_PAYMENT_TYPES,
  NFE_PRESENCE_OPTIONS,
  cleanDigits,
  formatCurrencyBRL,
  inputBaseClass,
  monoInputClass,
} from './nfeConstants';
import { NFePreviewModal } from './NFePreviewModal';

interface NFeEmitPanelProps {
  tenantId?: number;
  config: TenantFiscalConfig;
  orders: Order[];
  products: Product[];
  onEmitted: (invoice: FiscalInvoice) => void;
  onGoToConfig: () => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

const makeBlankItem = (config: TenantFiscalConfig, cfop: string, index: number): NFeItemInput => ({
  codigo: `ITEM-${index + 1}`,
  descricao: '',
  ncm: config.default_ncm || '39264000',
  cest: '',
  cfop,
  csosn: config.default_csosn || '400',
  origem: 0,
  ean: 'SEM GTIN',
  unidade: config.default_unidade || 'UN',
  quantidade: 1,
  valor_unitario: 0,
  frete: 0,
  desconto: 0,
  peso_liquido_kg: 0,
  peso_bruto_kg: 0,
});

export const NFeEmitPanel: React.FC<NFeEmitPanelProps> = ({
  tenantId,
  config,
  orders,
  products,
  onEmitted,
  onGoToConfig,
  onMessage,
}) => {
  const idPrefix = useId();
  const formRef = useRef<HTMLFormElement>(null);

  const [selectedOrderId, setSelectedOrderId] = useState<string>('');
  const [serie, setSerie] = useState<number>(config.serie || 5);
  const [numero, setNumero] = useState<number>(config.next_nfe_number || 1);
  const [natOp, setNatOp] = useState<string>(config.default_nat_op || 'VENDA DE MERCADORIA');
  const [indPres, setIndPres] = useState<number>(config.default_ind_pres ?? 2);
  const [indIntermed, setIndIntermed] = useState<number>(config.default_ind_intermed ?? 0);
  const [modFrete, setModFrete] = useState<number>(config.default_mod_frete ?? 9);
  const [paymentType, setPaymentType] = useState<string>(config.default_payment_type || '17');
  const [infCpl, setInfCpl] = useState<string>(config.default_inf_cpl || '');

  // Destinatário
  const [destNome, setDestNome] = useState('');
  const [destDoc, setDestDoc] = useState('');
  const [destIndIE, setDestIndIE] = useState<number>(9);
  const [destIE, setDestIE] = useState('');
  const [destEmail, setDestEmail] = useState('');
  const [destFone, setDestFone] = useState('');
  const [destCEP, setDestCEP] = useState('');
  const [destLogradouro, setDestLogradouro] = useState('');
  const [destNumero, setDestNumero] = useState('');
  const [destComplemento, setDestComplemento] = useState('');
  const [destBairro, setDestBairro] = useState('');
  const [destMunicipio, setDestMunicipio] = useState('');
  const [destCMun, setDestCMun] = useState('');
  const [destUF, setDestUF] = useState(config.uf || '');

  // Itens
  const [itens, setItens] = useState<NFeItemInput[]>(() => [
    makeBlankItem(config, config.default_cfop_interno || '5102', 0),
  ]);

  const [lookingUpCep, setLookingUpCep] = useState(false);
  const [previewing, setPreviewing] = useState(false);
  const [previewData, setPreviewData] = useState<NFePreviewResponse | null>(null);
  const [emitting, setEmitting] = useState(false);
  const [downloadingAction, setDownloadingAction] = useState<string | null>(null);
  const [lastEmitted, setLastEmitted] = useState<FiscalInvoice | null>(null);

  // Sincroniza defaults quando a config do tenant é carregada/atualizada
  useEffect(() => {
    setSerie(config.serie || 5);
    setNumero(config.next_nfe_number || 1);
    setNatOp(config.default_nat_op || 'VENDA DE MERCADORIA');
    setIndPres(config.default_ind_pres ?? 2);
    setIndIntermed(config.default_ind_intermed ?? 0);
    setModFrete(config.default_mod_frete ?? 9);
    setPaymentType(config.default_payment_type || '17');
    setInfCpl(config.default_inf_cpl || '');
    if (!destUF && config.uf) {
      setDestUF(config.uf);
    }
  }, [
    config.serie,
    config.next_nfe_number,
    config.default_nat_op,
    config.default_ind_pres,
    config.default_ind_intermed,
    config.default_mod_frete,
    config.default_payment_type,
    config.default_inf_cpl,
    config.uf,
  ]);

  const suggestedCfop = useMemo(() => {
    if (config.uf && destUF && config.uf.toUpperCase() !== destUF.toUpperCase()) {
      return config.default_cfop_interestadual || '6102';
    }
    return config.default_cfop_interno || '5102';
  }, [config.uf, destUF, config.default_cfop_interno, config.default_cfop_interestadual]);

  // Atualiza automaticamente CFOP 5102 <-> 6102 quando a UF do destinatário muda
  useEffect(() => {
    const cfopIn = config.default_cfop_interno || '5102';
    const cfopOut = config.default_cfop_interestadual || '6102';
    setItens((prev) =>
      prev.map((item) =>
        item.cfop === cfopIn || item.cfop === cfopOut || !item.cfop
          ? { ...item, cfop: suggestedCfop }
          : item,
      ),
    );
  }, [suggestedCfop, config.default_cfop_interno, config.default_cfop_interestadual]);

  const totals = useMemo(() => {
    let prodCents = 0;
    let freteCents = 0;
    let descCents = 0;
    let pesoL = 0;
    let pesoB = 0;
    for (const it of itens) {
      const qty = Number(it.quantidade) || 0;
      prodCents += Math.round(qty * (Number(it.valor_unitario) || 0) * 100);
      freteCents += Math.round(Math.max(0, Number(it.frete) || 0) * 100);
      descCents += Math.round(Math.max(0, Number(it.desconto) || 0) * 100);
      pesoL += Math.max(0, Number(it.peso_liquido_kg) || 0) * qty;
      pesoB += Math.max(0, Number(it.peso_bruto_kg) || 0) * qty;
    }
    const netCents = Math.max(0, prodCents + freteCents - descCents);
    return {
      produtos: prodCents / 100,
      frete: freteCents / 100,
      desconto: descCents / 100,
      total: netCents / 100,
      pesoL: Math.round(pesoL * 1000) / 1000,
      pesoB: Math.round(pesoB * 1000) / 1000,
    };
  }, [itens]);

  const emitterReady = Boolean(
    config.cnpj &&
      config.razao_social &&
      config.ie &&
      config.cep &&
      config.cmun &&
      config.uf &&
      config.has_certificate,
  );

  const lookupCepAndFill = async (rawCep: string, silent = false) => {
    const digits = cleanDigits(rawCep);
    if (digits.length !== 8) {
      if (!silent) {
        onMessage({ type: 'error', text: 'Informe um CEP com 8 dígitos para buscar o endereço.' });
      }
      return;
    }
    setLookingUpCep(true);
    try {
      const res = await api.lookupNFeCEP(digits, tenantId);
      setDestCEP(res.cep || digits);
      if (res.logradouro) setDestLogradouro(res.logradouro);
      if (res.complemento && !destComplemento) setDestComplemento(res.complemento);
      if (res.bairro) setDestBairro(res.bairro);
      if (res.municipio) setDestMunicipio(res.municipio);
      if (res.uf) setDestUF(res.uf);
      if (res.cmun) setDestCMun(res.cmun);
      if (!silent) {
        onMessage({
          type: 'success',
          text: `Endereço preenchido: ${res.municipio}/${res.uf} (IBGE ${res.cmun}).`,
        });
      }
    } catch (err: any) {
      if (!silent) {
        onMessage({ type: 'error', text: err.message || 'Erro ao consultar CEP.' });
      }
    } finally {
      setLookingUpCep(false);
    }
  };

  const handleLoadOrder = async (orderIdStr: string) => {
    setSelectedOrderId(orderIdStr);
    if (!orderIdStr) return;
    const order = orders.find((o) => String(o.id) === orderIdStr);
    if (!order) return;

    setDestNome(order.recipient_name || order.user?.name || '');
    setDestEmail(order.user?.email || '');
    setDestFone(cleanDigits(order.recipient_phone || ''));
    setDestCEP(cleanDigits(order.zip_code || ''));
    setDestMunicipio(order.city || '');
    setDestUF((order.state || '').toUpperCase().slice(0, 2));
    if (order.shipping_address) {
      setDestLogradouro(order.shipping_address);
    }

    const mappedPayment =
      order.payment_method === 'credit_card'
        ? '03'
        : order.payment_method === 'pix'
          ? '17'
          : config.default_payment_type || '17';
    setPaymentType(mappedPayment);
    setModFrete(order.shipping_cost && order.shipping_cost > 0 ? 0 : config.default_mod_frete ?? 9);

    if (order.items && order.items.length > 0) {
      const targetUF = (order.state || '').toUpperCase().slice(0, 2);
      const cfopForOrder =
        config.uf && targetUF && config.uf.toUpperCase() !== targetUF
          ? config.default_cfop_interestadual || '6102'
          : config.default_cfop_interno || '5102';

      const mappedItems: NFeItemInput[] = order.items.map((oi, idx) => {
        const catalogProd = products.find((p) => p.id === oi.product_id) || oi.product;
        const baseTitle = catalogProd?.fiscal_title || catalogProd?.title || `Item #${idx + 1}`;
        return {
          codigo: catalogProd?.sku || (oi.product_id ? `PROD-${oi.product_id}` : `ITEM-${idx + 1}`),
          descricao: oi.color && !baseTitle.toLowerCase().includes(oi.color.toLowerCase())
            ? `${baseTitle} (${oi.color})`
            : baseTitle,
          ncm: catalogProd?.fiscal_ncm || config.default_ncm || '39264000',
          cest: catalogProd?.fiscal_cest || '',
          cfop: cfopForOrder,
          csosn: catalogProd?.fiscal_csosn || config.default_csosn || '400',
          origem: catalogProd?.fiscal_origin ?? 0,
          ean: catalogProd?.fiscal_ean || 'SEM GTIN',
          unidade: catalogProd?.fiscal_unit || config.default_unidade || 'UN',
          quantidade: oi.quantity || 1,
          valor_unitario: Number(oi.unit_price) || 0,
          frete: idx === 0 ? Number(order.shipping_cost || 0) : 0,
          desconto: idx === 0 ? Number(order.discount_amount || 0) : 0,
          peso_liquido_kg: Number(catalogProd?.fiscal_net_weight_kg || 0),
          peso_bruto_kg: Number(catalogProd?.fiscal_gross_weight_kg || 0),
        };
      });
      setItens(mappedItems);
    }

    if (cleanDigits(order.zip_code || '').length === 8) {
      await lookupCepAndFill(order.zip_code || '', true);
    }

    onMessage({
      type: 'success',
      text: `Pedido #${order.id} carregado. Informe/confira o CPF ou CNPJ e o número do endereço antes de emitir.`,
    });
  };

  const updateItem = <K extends keyof NFeItemInput>(index: number, field: K, value: NFeItemInput[K]) => {
    setItens((prev) => prev.map((it, idx) => (idx === index ? { ...it, [field]: value } : it)));
  };

  const handleSelectCatalogProduct = (index: number, productIdStr: string) => {
    const prod = products.find((p) => String(p.id) === productIdStr);
    if (!prod) return;
    setItens((prev) =>
      prev.map((it, idx) =>
        idx === index
          ? {
              ...it,
              codigo: prod.sku || `PROD-${prod.id}`,
              descricao: prod.fiscal_title || prod.title,
              ncm: prod.fiscal_ncm || config.default_ncm || '39264000',
              cest: prod.fiscal_cest || '',
              csosn: prod.fiscal_csosn || config.default_csosn || '400',
              origem: prod.fiscal_origin ?? 0,
              ean: prod.fiscal_ean || 'SEM GTIN',
              unidade: prod.fiscal_unit || config.default_unidade || 'UN',
              valor_unitario: Number(prod.price) || it.valor_unitario,
              peso_liquido_kg: Number(prod.fiscal_net_weight_kg ?? it.peso_liquido_kg ?? 0),
              peso_bruto_kg: Number(prod.fiscal_gross_weight_kg ?? it.peso_bruto_kg ?? 0),
            }
          : it,
      ),
    );
  };

  const handleAddItem = () => {
    setItens((prev) => [...prev, makeBlankItem(config, suggestedCfop, prev.length)]);
  };

  const handleRemoveItem = (index: number) => {
    if (itens.length <= 1) return;
    setItens((prev) => prev.filter((_, idx) => idx !== index));
  };

  const buildPayload = (): EmitNFeInput | null => {
    const formEl = formRef.current;
    if (formEl && !formEl.checkValidity()) {
      formEl.reportValidity();
      return null;
    }

    const docDigits = cleanDigits(destDoc);
    if (docDigits.length !== 11 && docDigits.length !== 14) {
      onMessage({ type: 'error', text: 'CPF (11 dígitos) ou CNPJ (14 dígitos) do destinatário inválido.' });
      return null;
    }

    return {
      order_id: selectedOrderId ? Number(selectedOrderId) : undefined,
      serie,
      numero,
      nat_op: natOp.trim(),
      ind_final: 1,
      ind_pres: indPres,
      ind_intermed: indIntermed,
      mod_frete: modFrete,
      inf_cpl: infCpl.trim(),
      gerar_pdf: true,
      destinatario: {
        nome: destNome.trim(),
        cpf_cnpj: docDigits,
        ind_ie_dest: docDigits.length === 11 ? 9 : destIndIE,
        ie: docDigits.length === 14 && destIndIE === 1 ? cleanDigits(destIE) : undefined,
        email: destEmail.trim() || undefined,
        endereco: {
          cep: cleanDigits(destCEP),
          logradouro: destLogradouro.trim(),
          numero: destNumero.trim(),
          complemento: destComplemento.trim() || undefined,
          bairro: destBairro.trim(),
          cmun: cleanDigits(destCMun),
          municipio: destMunicipio.trim(),
          uf: destUF.trim().toUpperCase(),
          fone: cleanDigits(destFone) || undefined,
        },
      },
      itens: itens.map((it) => ({
        ...it,
        ncm: cleanDigits(it.ncm),
        cest: cleanDigits(it.cest || ''),
        cfop: cleanDigits(it.cfop),
        csosn: cleanDigits(it.csosn) || '400',
        unidade: (it.unidade || 'UN').toUpperCase(),
        peso_liquido_kg: Number(it.peso_liquido_kg) || 0,
        peso_bruto_kg: Number(it.peso_bruto_kg) || 0,
      })),
      pagamento: {
        tipo: paymentType,
        ind_pag: 0,
        valor: totals.total,
        tp_integra: 2,
      },
    };
  };

  const handlePreview = async () => {
    const payload = buildPayload();
    if (!payload) return;

    setPreviewing(true);
    try {
      const res = await api.previewNFe(payload, tenantId);
      setPreviewData(res);
    } catch (err: any) {
      onMessage({
        type: 'error',
        text: err.message || 'Não foi possível gerar a pré-visualização da NF-e.',
      });
    } finally {
      setPreviewing(false);
    }
  };

  const executeEmit = async () => {
    const payload = buildPayload();
    if (!payload) return;

    setEmitting(true);
    setLastEmitted(null);
    try {
      const invoice = await api.emitNFe(payload, tenantId);
      setPreviewData(null);
      setLastEmitted(invoice);
      setNumero((prev) => Math.max(prev + 1, invoice.numero + 1));
      onEmitted(invoice);
      onMessage({
        type: 'success',
        text: `NF-e nº ${invoice.numero} autorizada com sucesso! Protocolo: ${invoice.protocolo}`,
      });
    } catch (err: any) {
      onMessage({
        type: 'error',
        text: err.message || 'Falha ao emitir NF-e na SEFAZ.',
      });
    } finally {
      setEmitting(false);
    }
  };

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    await executeEmit();
  };

  const handleDownloadXML = async (inv: FiscalInvoice) => {
    setDownloadingAction(`xml-${inv.id}`);
    try {
      await api.downloadNFeXML(inv.id, inv.chave_acesso, tenantId);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao baixar XML.' });
    } finally {
      setDownloadingAction(null);
    }
  };

  const handleDownloadPDF = async (inv: FiscalInvoice, inline: boolean) => {
    setDownloadingAction(`${inline ? 'view' : 'pdf'}-${inv.id}`);
    try {
      await api.downloadNFePDF(inv.id, { inline, chaveAcesso: inv.chave_acesso }, tenantId);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao gerar/baixar PDF da DANFE.' });
    } finally {
      setDownloadingAction(null);
    }
  };

  const handleCopyChave = async (chave: string) => {
    try {
      await navigator.clipboard.writeText(chave);
      onMessage({ type: 'success', text: 'Chave de acesso copiada!' });
    } catch {
      onMessage({ type: 'error', text: 'Não foi possível copiar a chave de acesso.' });
    }
  };

  const isCPF = cleanDigits(destDoc).length <= 11;

  return (
    <div className="space-y-5">
      {!emitterReady && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-300 bg-amber-50 p-4 text-xs text-amber-950 dark:border-amber-500/30 dark:bg-amber-950/30 dark:text-amber-200">
          <div>
            <strong className="block font-bold">Configure os dados padrão do seu MEI antes de emitir</strong>
            <span>
              Preencha CNPJ, Inscrição Estadual, endereço com código IBGE e envie o Certificado Digital A1 (.pfx) na aba de Configurações Padrão.
            </span>
          </div>
          <button
            type="button"
            onClick={onGoToConfig}
            className="rounded-xl bg-amber-600 px-3.5 py-2 text-xs font-bold text-white hover:bg-amber-500"
          >
            Ir para Configurações Padrão
          </button>
        </div>
      )}

      {/* Resultado imediato com downloads XML e PDF */}
      {lastEmitted && lastEmitted.status === 'authorized' && (
        <div
          role="status"
          aria-live="polite"
          className="rounded-2xl border border-emerald-400 bg-emerald-50/90 p-4 shadow-sm dark:border-emerald-500/40 dark:bg-emerald-950/30"
        >
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div className="space-y-1">
              <div className="flex items-center gap-2 text-sm font-extrabold text-emerald-900 dark:text-emerald-300">
                <CheckCircle2 className="h-5 w-5 shrink-0" aria-hidden="true" />
                NF-e nº {lastEmitted.numero} (Série {lastEmitted.serie}) autorizada!
              </div>
              <p className="text-xs text-emerald-800 dark:text-emerald-200">
                Protocolo: <strong className="font-mono">{lastEmitted.protocolo}</strong> · Valor:{' '}
                <strong>{formatCurrencyBRL(lastEmitted.valor_total)}</strong>
              </p>
              {lastEmitted.chave_acesso && (
                <div className="flex flex-wrap items-center gap-2 pt-1 text-[11px] text-emerald-900 dark:text-emerald-200">
                  <span className="font-mono break-all">Chave: {lastEmitted.chave_acesso}</span>
                  <button
                    type="button"
                    onClick={() => handleCopyChave(lastEmitted.chave_acesso)}
                    className="inline-flex items-center gap-1 rounded-lg border border-emerald-400/60 bg-white/70 px-2 py-0.5 text-[11px] font-semibold text-emerald-900 hover:bg-white dark:bg-chumbo-900 dark:text-emerald-300"
                  >
                    <Copy className="h-3 w-3" aria-hidden="true" /> Copiar
                  </button>
                </div>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={downloadingAction === `xml-${lastEmitted.id}`}
                onClick={() => handleDownloadXML(lastEmitted)}
                className="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-bold text-white hover:bg-slate-800 disabled:opacity-50 dark:bg-white dark:text-slate-900"
              >
                <FileCode2 className="h-4 w-4" aria-hidden="true" /> Baixar XML
              </button>
              <button
                type="button"
                disabled={downloadingAction === `view-${lastEmitted.id}`}
                onClick={() => handleDownloadPDF(lastEmitted, true)}
                className="inline-flex items-center gap-1.5 rounded-xl border border-emerald-600 bg-white px-3.5 py-2 text-xs font-bold text-emerald-800 hover:bg-emerald-50 disabled:opacity-50 dark:bg-chumbo-900 dark:text-emerald-300"
              >
                <ExternalLink className="h-4 w-4" aria-hidden="true" /> Ver PDF (DANFE)
              </button>
              <button
                type="button"
                disabled={downloadingAction === `pdf-${lastEmitted.id}`}
                onClick={() => handleDownloadPDF(lastEmitted, false)}
                className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-600 px-3.5 py-2 text-xs font-bold text-white hover:bg-emerald-500 disabled:opacity-50"
              >
                <Download className="h-4 w-4" aria-hidden="true" /> Baixar PDF
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Atalho opcional: carregar dados de um pedido da loja */}
      {orders.length > 0 && (
        <div className="rounded-2xl border border-slate-200 bg-slate-50/80 p-3.5 dark:border-chumbo-800 dark:bg-chumbo-900/40">
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <label
              htmlFor={`${idPrefix}-order-prefill`}
              className="flex items-center gap-2 text-xs font-bold text-slate-800 dark:text-slate-200"
            >
              <ShoppingBag className="h-4 w-4 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
              Preencher rápido a partir de um pedido da loja (opcional):
            </label>
            <select
              id={`${idPrefix}-order-prefill`}
              value={selectedOrderId}
              onChange={(e) => void handleLoadOrder(e.target.value)}
              className={`${inputBaseClass} sm:max-w-sm`}
            >
              <option value="">Preenchimento manual...</option>
              {orders.slice(0, 50).map((ord) => (
                <option key={ord.id} value={String(ord.id)}>
                  Pedido #{ord.id} — {ord.recipient_name || ord.user?.name || 'Cliente'} ({formatCurrencyBRL(ord.total_amount)})
                </option>
              ))}
            </select>
          </div>
        </div>
      )}

      <form
        ref={formRef}
        onSubmit={handleSubmit}
        className="nfe-form space-y-5"
        aria-labelledby={`${idPrefix}-emit-heading`}
      >
        <h3 id={`${idPrefix}-emit-heading`} className="sr-only">
          Formulário de emissão de NF-e modelo 55
        </h3>

        {/* 1. Destinatário */}
        <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
          <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
            <User className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
            1. Destinatário (Cliente)
          </legend>

          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div className="space-y-1 lg:col-span-2">
              <label htmlFor={`${idPrefix}-dest-nome`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Nome completo ou Razão Social <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-nome`}
                name="dest_nome"
                type="text"
                autoComplete="name"
                required
                value={destNome}
                onChange={(e) => setDestNome(e.target.value)}
                placeholder="Ex: Maria Silva"
                className={inputBaseClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-doc`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                CPF ou CNPJ (somente números) <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-doc`}
                name="dest_cpf_cnpj"
                type="text"
                inputMode="numeric"
                required
                pattern="(\d{11}|\d{14})"
                maxLength={18}
                spellCheck={false}
                value={destDoc}
                onChange={(e) => setDestDoc(cleanDigits(e.target.value).slice(0, 14))}
                placeholder="11 dígitos (CPF) ou 14 (CNPJ)"
                className={monoInputClass}
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-email`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                E-mail do cliente
              </label>
              <input
                id={`${idPrefix}-dest-email`}
                name="dest_email"
                type="email"
                autoComplete="email"
                value={destEmail}
                onChange={(e) => setDestEmail(e.target.value)}
                placeholder="cliente@exemplo.com"
                className={inputBaseClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-fone`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Telefone (opcional)
              </label>
              <input
                id={`${idPrefix}-dest-fone`}
                name="dest_fone"
                type="tel"
                inputMode="numeric"
                autoComplete="tel"
                value={destFone}
                onChange={(e) => setDestFone(cleanDigits(e.target.value).slice(0, 11))}
                placeholder="11988887777"
                className={monoInputClass}
              />
            </div>

            {!isCPF ? (
              <div className="grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <label htmlFor={`${idPrefix}-dest-indie`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                    Contribuinte IE
                  </label>
                  <select
                    id={`${idPrefix}-dest-indie`}
                    value={destIndIE}
                    onChange={(e) => setDestIndIE(Number(e.target.value))}
                    className={inputBaseClass}
                  >
                    <option value={9}>9 — Não contrib.</option>
                    <option value={1}>1 — Contribuinte</option>
                    <option value={2}>2 — Isento</option>
                  </select>
                </div>
                {destIndIE === 1 && (
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-dest-ie`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                      IE Destinatário
                    </label>
                    <input
                      id={`${idPrefix}-dest-ie`}
                      type="text"
                      inputMode="numeric"
                      required
                      value={destIE}
                      onChange={(e) => setDestIE(cleanDigits(e.target.value))}
                      className={monoInputClass}
                    />
                  </div>
                )}
              </div>
            ) : (
              <div className="flex items-end pb-2 text-[11px] text-slate-500 dark:text-slate-400">
                Pessoa Física (CPF) → Não contribuinte (indIEDest = 9).
              </div>
            )}
          </div>

          {/* Endereço do destinatário */}
          <div className="grid gap-3 sm:grid-cols-[1fr_auto_2fr]">
            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-cep`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                CEP <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-cep`}
                name="dest_cep"
                type="text"
                inputMode="numeric"
                autoComplete="postal-code"
                required
                pattern="\d{8}"
                maxLength={9}
                value={destCEP}
                onChange={(e) => setDestCEP(cleanDigits(e.target.value).slice(0, 8))}
                placeholder="01001000"
                className={monoInputClass}
              />
            </div>

            <div className="flex items-end">
              <button
                type="button"
                disabled={lookingUpCep}
                onClick={() => void lookupCepAndFill(destCEP, false)}
                className="inline-flex h-[34px] items-center gap-1.5 rounded-xl border border-cyan-600/40 bg-cyan-50 px-3.5 text-xs font-bold text-cyan-800 hover:bg-cyan-100 disabled:opacity-50 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300"
              >
                <Search className="h-3.5 w-3.5" aria-hidden="true" />
                {lookingUpCep ? 'Buscando...' : 'Buscar CEP'}
              </button>
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-lgr`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Logradouro <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-lgr`}
                name="dest_logradouro"
                type="text"
                autoComplete="address-line1"
                required
                value={destLogradouro}
                onChange={(e) => setDestLogradouro(e.target.value)}
                placeholder="Rua / Avenida"
                className={inputBaseClass}
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-nro`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Número <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-nro`}
                name="dest_numero"
                type="text"
                required
                value={destNumero}
                onChange={(e) => setDestNumero(e.target.value)}
                placeholder="123 ou S/N"
                className={inputBaseClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-cpl`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Complemento
              </label>
              <input
                id={`${idPrefix}-dest-cpl`}
                name="dest_complemento"
                type="text"
                autoComplete="address-line2"
                value={destComplemento}
                onChange={(e) => setDestComplemento(e.target.value)}
                placeholder="Apto / Bloco"
                className={inputBaseClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-bairro`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Bairro <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-bairro`}
                name="dest_bairro"
                type="text"
                required
                value={destBairro}
                onChange={(e) => setDestBairro(e.target.value)}
                placeholder="Bairro"
                className={inputBaseClass}
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-mun`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Município <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-mun`}
                name="dest_municipio"
                type="text"
                autoComplete="address-level2"
                required
                value={destMunicipio}
                onChange={(e) => setDestMunicipio(e.target.value)}
                className={inputBaseClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-cmun`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Código IBGE (7 dígitos) <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <input
                id={`${idPrefix}-dest-cmun`}
                name="dest_cmun"
                type="text"
                inputMode="numeric"
                required
                pattern="\d{7}"
                maxLength={7}
                value={destCMun}
                onChange={(e) => setDestCMun(cleanDigits(e.target.value).slice(0, 7))}
                placeholder="Use Buscar CEP"
                className={monoInputClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-dest-uf`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                UF <span aria-hidden="true" className="text-rose-500">*</span>
              </label>
              <select
                id={`${idPrefix}-dest-uf`}
                name="dest_uf"
                autoComplete="address-level1"
                required
                value={destUF}
                onChange={(e) => setDestUF(e.target.value)}
                className={inputBaseClass}
              >
                <option value="">Selecione...</option>
                {BRAZILIAN_UFS.map((uf) => (
                  <option key={uf} value={uf}>{uf}</option>
                ))}
              </select>
            </div>
          </div>
        </fieldset>

        {/* 2. Itens da NF-e */}
        <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
          <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
            <Package className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
            2. Produtos / Itens da Nota
          </legend>

          <div className="space-y-3">
            {itens.map((item, idx) => {
              const subtotal = Math.max(
                0,
                (Number(item.quantidade) || 0) * (Number(item.valor_unitario) || 0) +
                  (Number(item.frete) || 0) -
                  (Number(item.desconto) || 0),
              );
              return (
                <div
                  key={idx}
                  className="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5 space-y-3 dark:border-chumbo-800 dark:bg-chumbo-950/50"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-xs font-extrabold text-slate-800 dark:text-white">
                      Item #{idx + 1} · Subtotal: {formatCurrencyBRL(subtotal)}
                    </span>
                    <div className="flex items-center gap-2">
                      {products.length > 0 && (
                        <select
                          aria-label={`Puxar produto do catálogo para o item ${idx + 1}`}
                          defaultValue=""
                          onChange={(e) => {
                            handleSelectCatalogProduct(idx, e.target.value);
                            e.target.value = '';
                          }}
                          className="rounded-lg border border-slate-300 bg-white px-2 py-1 text-[11px] text-slate-700 dark:border-chumbo-700 dark:bg-chumbo-900 dark:text-slate-200"
                        >
                          <option value="">Puxar produto da loja...</option>
                          {products.map((p) => (
                            <option key={p.id} value={String(p.id)}>
                              {p.title} ({formatCurrencyBRL(p.price)})
                            </option>
                          ))}
                        </select>
                      )}
                      {itens.length > 1 && (
                        <button
                          type="button"
                          onClick={() => handleRemoveItem(idx)}
                          className="inline-flex items-center gap-1 rounded-lg border border-rose-300 px-2 py-1 text-[11px] font-semibold text-rose-700 hover:bg-rose-50 dark:border-rose-500/30 dark:text-rose-300"
                        >
                          <Trash2 className="h-3 w-3" aria-hidden="true" /> Remover
                        </button>
                      )}
                    </div>
                  </div>

                  <div className="grid gap-2.5 sm:grid-cols-4">
                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-cod-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Código
                      </label>
                      <input
                        id={`${idPrefix}-item-cod-${idx}`}
                        type="text"
                        required
                        value={item.codigo}
                        onChange={(e) => updateItem(idx, 'codigo', e.target.value)}
                        className={monoInputClass}
                      />
                    </div>
                    <div className="space-y-1 sm:col-span-3">
                      <label htmlFor={`${idPrefix}-item-desc-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Descrição do Produto <span aria-hidden="true" className="text-rose-500">*</span>
                      </label>
                      <input
                        id={`${idPrefix}-item-desc-${idx}`}
                        type="text"
                        required
                        value={item.descricao}
                        onChange={(e) => updateItem(idx, 'descricao', e.target.value)}
                        placeholder="Ex: Suporte 3D Personalizado PLA"
                        className={inputBaseClass}
                      />
                    </div>
                  </div>

                  <div className="grid gap-2.5 sm:grid-cols-4">
                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-ncm-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        NCM (8 dígitos) <span aria-hidden="true" className="text-rose-500">*</span>
                      </label>
                      <input
                        id={`${idPrefix}-item-ncm-${idx}`}
                        type="text"
                        inputMode="numeric"
                        required
                        pattern="\d{8}"
                        maxLength={8}
                        value={item.ncm}
                        onChange={(e) => updateItem(idx, 'ncm', cleanDigits(e.target.value).slice(0, 8))}
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-cfop-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        CFOP (MEI) <span aria-hidden="true" className="text-rose-500">*</span>
                      </label>
                      <input
                        id={`${idPrefix}-item-cfop-${idx}`}
                        type="text"
                        inputMode="numeric"
                        required
                        pattern="\d{4}"
                        maxLength={4}
                        value={item.cfop}
                        onChange={(e) => updateItem(idx, 'cfop', cleanDigits(e.target.value).slice(0, 4))}
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-csosn-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        CSOSN
                      </label>
                      <select
                        id={`${idPrefix}-item-csosn-${idx}`}
                        value={item.csosn}
                        onChange={(e) => updateItem(idx, 'csosn', e.target.value)}
                        className={inputBaseClass}
                      >
                        {MEI_CSOSN_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>{opt.value}</option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-un-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Unidade
                      </label>
                      <input
                        id={`${idPrefix}-item-un-${idx}`}
                        type="text"
                        maxLength={6}
                        value={item.unidade}
                        onChange={(e) => updateItem(idx, 'unidade', e.target.value.toUpperCase())}
                        className={monoInputClass}
                      />
                    </div>
                  </div>

                  <div className="grid gap-2.5 sm:grid-cols-4">
                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-qty-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Quantidade <span aria-hidden="true" className="text-rose-500">*</span>
                      </label>
                      <input
                        id={`${idPrefix}-item-qty-${idx}`}
                        type="number"
                        min={0.0001}
                        step="any"
                        required
                        value={item.quantidade}
                        onChange={(e) => updateItem(idx, 'quantidade', Number(e.target.value))}
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-unit-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Valor Unitário (R$) <span aria-hidden="true" className="text-rose-500">*</span>
                      </label>
                      <input
                        id={`${idPrefix}-item-unit-${idx}`}
                        type="number"
                        min={0.01}
                        step="0.01"
                        required
                        value={item.valor_unitario || ''}
                        onChange={(e) => updateItem(idx, 'valor_unitario', Number(e.target.value))}
                        placeholder="0.00"
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-frete-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Frete (R$)
                      </label>
                      <input
                        id={`${idPrefix}-item-frete-${idx}`}
                        type="number"
                        min={0}
                        step="0.01"
                        value={item.frete || ''}
                        onChange={(e) => updateItem(idx, 'frete', Number(e.target.value) || 0)}
                        placeholder="0.00"
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-desc-val-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Desconto (R$)
                      </label>
                      <input
                        id={`${idPrefix}-item-desc-val-${idx}`}
                        type="number"
                        min={0}
                        step="0.01"
                        value={item.desconto || ''}
                        onChange={(e) => updateItem(idx, 'desconto', Number(e.target.value) || 0)}
                        placeholder="0.00"
                        className={monoInputClass}
                      />
                    </div>
                  </div>

                  <div className="grid gap-2.5 sm:grid-cols-5">
                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-orig-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Origem
                      </label>
                      <select
                        id={`${idPrefix}-item-orig-${idx}`}
                        value={item.origem}
                        onChange={(e) => updateItem(idx, 'origem', Number(e.target.value))}
                        className={inputBaseClass}
                      >
                        {NFE_ORIGIN_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.value} — {opt.value === 0 ? 'Nacional' : `Cód. ${opt.value}`}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-ean-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        EAN / GTIN
                      </label>
                      <input
                        id={`${idPrefix}-item-ean-${idx}`}
                        type="text"
                        value={item.ean || 'SEM GTIN'}
                        onChange={(e) => updateItem(idx, 'ean', e.target.value)}
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-cest-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        CEST (opcional)
                      </label>
                      <input
                        id={`${idPrefix}-item-cest-${idx}`}
                        type="text"
                        inputMode="numeric"
                        maxLength={7}
                        value={item.cest || ''}
                        onChange={(e) => updateItem(idx, 'cest', cleanDigits(e.target.value).slice(0, 7))}
                        placeholder="7 dígitos"
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-pesol-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Peso Líq. (kg)
                      </label>
                      <input
                        id={`${idPrefix}-item-pesol-${idx}`}
                        type="number"
                        min={0}
                        step="0.001"
                        value={item.peso_liquido_kg || ''}
                        onChange={(e) => updateItem(idx, 'peso_liquido_kg', Number(e.target.value) || 0)}
                        placeholder="0.150"
                        className={monoInputClass}
                      />
                    </div>

                    <div className="space-y-1">
                      <label htmlFor={`${idPrefix}-item-pesob-${idx}`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                        Peso Bruto (kg)
                      </label>
                      <input
                        id={`${idPrefix}-item-pesob-${idx}`}
                        type="number"
                        min={0}
                        step="0.001"
                        value={item.peso_bruto_kg || ''}
                        onChange={(e) => updateItem(idx, 'peso_bruto_kg', Number(e.target.value) || 0)}
                        placeholder="0.250"
                        className={monoInputClass}
                      />
                    </div>
                  </div>
                </div>
              );
            })}
          </div>

          <button
            type="button"
            onClick={handleAddItem}
            className="inline-flex items-center gap-1.5 rounded-xl border border-dashed border-cyan-600/50 bg-cyan-50/60 px-3.5 py-2 text-xs font-bold text-cyan-800 hover:bg-cyan-100 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300"
          >
            <Plus className="h-4 w-4" aria-hidden="true" /> Adicionar outro item
          </button>
        </fieldset>

        {/* 3. Operação, Pagamento e Observações */}
        <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
          <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
            <CreditCard className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
            3. Operação, Pagamento e Rodapé (Pré-preenchido)
          </legend>

          <div className="grid gap-3 sm:grid-cols-4">
            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-emit-serie`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Série
              </label>
              <input
                id={`${idPrefix}-emit-serie`}
                type="number"
                min={1}
                required
                value={serie}
                onChange={(e) => setSerie(Number(e.target.value) || 1)}
                className={monoInputClass}
              />
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-emit-num`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Número NF-e
              </label>
              <input
                id={`${idPrefix}-emit-num`}
                type="number"
                min={1}
                required
                value={numero}
                onChange={(e) => setNumero(Number(e.target.value) || 1)}
                className={monoInputClass}
              />
            </div>

            <div className="space-y-1 sm:col-span-2">
              <label htmlFor={`${idPrefix}-emit-natop`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Natureza da Operação
              </label>
              <input
                id={`${idPrefix}-emit-natop`}
                type="text"
                required
                value={natOp}
                onChange={(e) => setNatOp(e.target.value)}
                className={inputBaseClass}
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-emit-pay`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Forma de Pagamento
              </label>
              <select
                id={`${idPrefix}-emit-pay`}
                value={paymentType}
                onChange={(e) => setPaymentType(e.target.value)}
                className={inputBaseClass}
              >
                {NFE_PAYMENT_TYPES.map((opt) => (
                  <option key={opt.value} value={opt.value}>{opt.label}</option>
                ))}
              </select>
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-emit-frete`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Modalidade de Frete
              </label>
              <select
                id={`${idPrefix}-emit-frete`}
                value={modFrete}
                onChange={(e) => setModFrete(Number(e.target.value))}
                className={inputBaseClass}
              >
                {NFE_FREIGHT_MODES.map((opt) => (
                  <option key={opt.value} value={opt.value}>{opt.label}</option>
                ))}
              </select>
            </div>

            <div className="space-y-1">
              <label htmlFor={`${idPrefix}-emit-pres`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
                Presença do Comprador
              </label>
              <select
                id={`${idPrefix}-emit-pres`}
                value={indPres}
                onChange={(e) => setIndPres(Number(e.target.value))}
                className={inputBaseClass}
              >
                {NFE_PRESENCE_OPTIONS.map((opt) => (
                  <option key={opt.value} value={opt.value}>{opt.label}</option>
                ))}
              </select>
            </div>
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-emit-infcpl`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Informações Complementares (opcional)
            </label>
            <textarea
              id={`${idPrefix}-emit-infcpl`}
              rows={2}
              value={infCpl}
              onChange={(e) => setInfCpl(e.target.value)}
              className={`${inputBaseClass} resize-y`}
            />
          </div>
        </fieldset>

        {/* Barra de resumo e botão de emissão */}
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-200 bg-slate-50 p-4 dark:border-chumbo-800 dark:bg-chumbo-900/70">
          <div className="flex flex-wrap items-center gap-4 text-xs">
            <div>
              <span className="block text-[11px] text-slate-500 dark:text-slate-400">Produtos</span>
              <strong className="font-mono text-slate-900 dark:text-white">{formatCurrencyBRL(totals.produtos)}</strong>
            </div>
            <div>
              <span className="block text-[11px] text-slate-500 dark:text-slate-400">Frete</span>
              <strong className="font-mono text-slate-900 dark:text-white">{formatCurrencyBRL(totals.frete)}</strong>
            </div>
            <div>
              <span className="block text-[11px] text-slate-500 dark:text-slate-400">Desconto</span>
              <strong className="font-mono text-slate-900 dark:text-white">-{formatCurrencyBRL(totals.desconto)}</strong>
            </div>
            {(totals.pesoL > 0 || totals.pesoB > 0) && (
              <div>
                <span className="block text-[11px] text-slate-500 dark:text-slate-400">Peso Líq / Bruto</span>
                <strong className="font-mono text-slate-900 dark:text-white">
                  {totals.pesoL.toFixed(3)} / {totals.pesoB.toFixed(3)} kg
                </strong>
              </div>
            )}
            <div className="border-l border-slate-300 pl-4 dark:border-chumbo-700">
              <span className="block text-[11px] font-semibold text-slate-600 dark:text-slate-300">Total da NF-e</span>
              <strong className="font-mono text-base font-extrabold text-emerald-700 dark:text-emerald-400">
                {formatCurrencyBRL(totals.total)}
              </strong>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <span
              className={`rounded-full px-2.5 py-1 text-[11px] font-bold ${
                config.ambiente === 1
                  ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-950/60 dark:text-emerald-300'
                  : 'bg-amber-100 text-amber-900 dark:bg-amber-950/60 dark:text-amber-300'
              }`}
            >
              {config.ambiente === 1 ? 'Produção' : 'Homologação (Teste)'}
            </span>

            <button
              type="button"
              disabled={previewing || emitting}
              onClick={() => void handlePreview()}
              className="inline-flex items-center gap-2 rounded-xl border border-cyan-600/50 bg-white px-4 py-2.5 text-xs font-bold text-cyan-800 shadow-sm hover:bg-cyan-50 disabled:opacity-60 dark:border-laser-500/40 dark:bg-chumbo-950 dark:text-laser-300 dark:hover:bg-chumbo-800"
            >
              <Eye className="h-4 w-4" aria-hidden="true" />
              {previewing ? 'Gerando prévia...' : 'Pré-visualizar NF-e'}
            </button>

            <button
              type="submit"
              disabled={emitting || previewing}
              className="inline-flex items-center gap-2 rounded-xl bg-gradient-to-r from-cyan-600 to-emerald-600 px-5 py-2.5 text-xs font-bold text-white shadow-md hover:from-cyan-500 hover:to-emerald-500 disabled:opacity-60"
            >
              {emitting ? (
                <>
                  <FileText className="h-4 w-4 animate-pulse" aria-hidden="true" />
                  Transmitindo à SEFAZ...
                </>
              ) : (
                <>
                  <Send className="h-4 w-4" aria-hidden="true" />
                  Emitir NF-e (gerar XML + PDF)
                </>
              )}
            </button>
          </div>
        </div>
      </form>

      <NFePreviewModal
        preview={previewData}
        emitting={emitting}
        onClose={() => setPreviewData(null)}
        onConfirmEmit={() => void executeEmit()}
        onMessage={onMessage}
      />
    </div>
  );
};
