import React, { useEffect, useId, useState } from 'react';
import {
  Building2,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Eye,
  EyeOff,
  FileKey2,
  Image as ImageIcon,
  MapPin,
  Save,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Upload,
} from 'lucide-react';
import { TenantFiscalConfig, TenantFiscalConfigInput } from '../../../../types';
import { api } from '../../../../services/api';
import {
  BRAZILIAN_UFS,
  MEI_CSOSN_OPTIONS,
  NFE_FREIGHT_MODES,
  NFE_PAYMENT_TYPES,
  NFE_PRESENCE_OPTIONS,
  cleanDigits,
  fileToBase64,
  inputBaseClass,
  monoInputClass,
} from './nfeConstants';

interface NFeConfigPanelProps {
  tenantId?: number;
  config: TenantFiscalConfig;
  encryptionConfigured: boolean;
  onConfigSaved: (saved: TenantFiscalConfig) => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

export const NFeConfigPanel: React.FC<NFeConfigPanelProps> = ({
  tenantId,
  config,
  encryptionConfigured,
  onConfigSaved,
  onMessage,
}) => {
  const idPrefix = useId();
  const [form, setForm] = useState<TenantFiscalConfig>(config);
  const [saving, setSaving] = useState(false);
  const [lookingUpCep, setLookingUpCep] = useState(false);

  // Upload local do Certificado A1 (.pfx/.p12) e senha
  const [certBase64, setCertBase64] = useState('');
  const [certFilename, setCertFilename] = useState('');
  const [certPassword, setCertPassword] = useState('');
  const [showCertPassword, setShowCertPassword] = useState(false);

  // Logo opcional da DANFE
  const [newLogoBase64, setNewLogoBase64] = useState('');
  const [clearLogo, setClearLogo] = useState(false);
  const [showRespTec, setShowRespTec] = useState(config.uf === 'PR');
  const [respTecCSRT, setRespTecCSRT] = useState('');
  const [showCSRT, setShowCSRT] = useState(false);

  useEffect(() => {
    setForm(config);
    setClearLogo(false);
    setNewLogoBase64('');
    if (config.uf === 'PR') {
      setShowRespTec(true);
    }
  }, [config]);

  const update = <K extends keyof TenantFiscalConfig>(field: K, value: TenantFiscalConfig[K]) => {
    setForm((prev) => ({ ...prev, [field]: value }));
  };

  const handleLookupCep = async () => {
    const digits = cleanDigits(form.cep);
    if (digits.length !== 8) {
      onMessage({ type: 'error', text: 'Informe um CEP com 8 dígitos para buscar o endereço e código IBGE.' });
      return;
    }
    setLookingUpCep(true);
    try {
      const res = await api.lookupNFeCEP(digits, tenantId);
      setForm((prev) => ({
        ...prev,
        cep: res.cep || digits,
        logradouro: res.logradouro || prev.logradouro,
        complemento: res.complemento || prev.complemento,
        bairro: res.bairro || prev.bairro,
        municipio: res.municipio || prev.municipio,
        uf: res.uf || prev.uf,
        cmun: res.cmun || prev.cmun,
      }));
      onMessage({ type: 'success', text: `CEP encontrado: ${res.municipio}/${res.uf} (IBGE ${res.cmun}).` });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao buscar CEP.' });
    } finally {
      setLookingUpCep(false);
    }
  };

  const handleCertFileChange = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) return;
    if (!/\.(pfx|p12)$/i.test(file.name)) {
      onMessage({ type: 'error', text: 'Selecione um arquivo de certificado A1 com extensão .pfx ou .p12.' });
      event.target.value = '';
      return;
    }
    if (file.size > 1024 * 1024) {
      onMessage({ type: 'error', text: 'O certificado A1 deve ter no máximo 1 MB.' });
      event.target.value = '';
      return;
    }
    try {
      const b64 = await fileToBase64(file);
      setCertBase64(b64);
      setCertFilename(file.name);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao ler o arquivo do certificado.' });
    }
  };

  const handleLogoFileChange = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) return;
    if (!/^image\/(png|jpeg|jpg)$/i.test(file.type)) {
      onMessage({ type: 'error', text: 'A logo da DANFE deve ser PNG ou JPG.' });
      event.target.value = '';
      return;
    }
    if (file.size > 512 * 1024) {
      onMessage({ type: 'error', text: 'A logo da DANFE deve ter no máximo 512 KB.' });
      event.target.value = '';
      return;
    }
    try {
      const b64 = await fileToBase64(file);
      setNewLogoBase64(b64);
      setClearLogo(false);
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao carregar a logo.' });
    }
  };

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!event.currentTarget.checkValidity()) {
      event.currentTarget.reportValidity();
      return;
    }
    setSaving(true);
    try {
      const payload: TenantFiscalConfigInput = {
        ambiente: form.ambiente,
        razao_social: form.razao_social.trim(),
        nome_fantasia: form.nome_fantasia.trim(),
        cnpj: cleanDigits(form.cnpj),
        ie: form.ie.trim().toUpperCase() === 'ISENTO' ? 'ISENTO' : cleanDigits(form.ie),
        fone: cleanDigits(form.fone),
        cep: cleanDigits(form.cep),
        logradouro: form.logradouro.trim(),
        numero: form.numero.trim(),
        complemento: form.complemento.trim(),
        bairro: form.bairro.trim(),
        cmun: cleanDigits(form.cmun),
        municipio: form.municipio.trim(),
        uf: form.uf.trim().toUpperCase(),
        serie: Number(form.serie) || 5,
        next_nfe_number: Number(form.next_nfe_number) || 1,
        default_nat_op: form.default_nat_op.trim() || 'VENDA DE MERCADORIA',
        default_ncm: cleanDigits(form.default_ncm),
        default_unidade: form.default_unidade.trim().toUpperCase() || 'UN',
        default_csosn: cleanDigits(form.default_csosn) || '400',
        default_cfop_interno: cleanDigits(form.default_cfop_interno) || '5102',
        default_cfop_interestadual: cleanDigits(form.default_cfop_interestadual) || '6102',
        default_ind_pres: Number(form.default_ind_pres),
        default_ind_intermed: Number(form.default_ind_intermed),
        default_mod_frete: Number(form.default_mod_frete),
        default_payment_type: form.default_payment_type,
        default_inf_cpl: form.default_inf_cpl.trim(),
        schemes: form.schemes.trim(),
        resp_tec_cnpj: cleanDigits(form.resp_tec_cnpj || ''),
        resp_tec_contato: (form.resp_tec_contato || '').trim(),
        resp_tec_email: (form.resp_tec_email || '').trim(),
        resp_tec_fone: cleanDigits(form.resp_tec_fone || ''),
        resp_tec_id_csrt: cleanDigits(form.resp_tec_id_csrt || ''),
        clear_logo: clearLogo,
      };

      if (respTecCSRT.trim()) {
        payload.resp_tec_csrt = respTecCSRT.trim();
      }
      if (newLogoBase64) {
        payload.logo_base64 = newLogoBase64;
      }
      if (certBase64) {
        payload.certificate_pfx_base64 = certBase64;
        payload.certificate_filename = certFilename || 'certificado-a1.pfx';
      }
      if (certPassword.trim()) {
        payload.certificate_password = certPassword.trim();
      }

      const saved = await api.saveNFeConfig(payload, tenantId);
      setCertBase64('');
      setCertFilename('');
      setCertPassword('');
      setRespTecCSRT('');
      setNewLogoBase64('');
      setClearLogo(false);
      onConfigSaved(saved);
      onMessage({
        type: 'success',
        text: 'Configurações padrão do emitente MEI salvas com sucesso!',
      });
    } catch (err: any) {
      onMessage({
        type: 'error',
        text: err.message || 'Erro ao salvar configurações padrão da NF-e.',
      });
    } finally {
      setSaving(false);
    }
  };

  const activeLogoPreview = !clearLogo ? (newLogoBase64 || form.logo_base64 || '') : '';
  const respTecPanelId = `${idPrefix}-resptec-panel`;

  return (
    <form
      onSubmit={handleSubmit}
      className="nfe-form space-y-5"
      aria-labelledby={`${idPrefix}-config-heading`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 id={`${idPrefix}-config-heading`} className="text-sm font-bold text-slate-900 dark:text-white">
            Dados pré-registrados padrão (Emitente MEI — CRT 4)
          </h3>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Tudo o que você salvar aqui já vem pré-preenchido automaticamente na tela de emissão de NF-e.
          </p>
        </div>
        <span className="inline-flex items-center gap-1.5 rounded-full border border-cyan-300 bg-cyan-50 px-3 py-1 text-[11px] font-bold text-cyan-800 dark:border-laser-500/30 dark:bg-laser-500/10 dark:text-laser-300">
          <ShieldCheck className="h-3.5 w-3.5" aria-hidden="true" /> Regime fixo: MEI (CRT 4 · NT 2024.001)
        </span>
      </div>

      {/* 1. Ambiente SEFAZ (2 opções exclusivas -> Radio buttons acessíveis) */}
      <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50">
        <legend className="px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
          1. Ambiente de Transmissão SEFAZ
        </legend>
        <div className="mt-2 grid gap-3 sm:grid-cols-2">
          <label
            htmlFor={`${idPrefix}-amb-2`}
            className={`flex cursor-pointer items-start gap-3 rounded-xl border p-3 text-xs transition-colors ${
              form.ambiente === 2
                ? 'border-amber-500 bg-amber-50/70 dark:border-amber-400/60 dark:bg-amber-950/25'
                : 'border-slate-200 bg-slate-50/50 dark:border-chumbo-800 dark:bg-chumbo-950/40'
            }`}
          >
            <input
              id={`${idPrefix}-amb-2`}
              type="radio"
              name="nfe_ambiente"
              value="2"
              checked={form.ambiente === 2}
              onChange={() => update('ambiente', 2)}
              className="mt-0.5 accent-amber-600"
            />
            <span>
              <strong className="block text-slate-900 dark:text-white">Homologação (Testes — tpAmb = 2)</strong>
              <span className="text-[11px] text-slate-600 dark:text-slate-400">
                Recomendado para os primeiros testes. Notas emitidas sem valor fiscal.
              </span>
            </span>
          </label>

          <label
            htmlFor={`${idPrefix}-amb-1`}
            className={`flex cursor-pointer items-start gap-3 rounded-xl border p-3 text-xs transition-colors ${
              form.ambiente === 1
                ? 'border-emerald-600 bg-emerald-50/70 dark:border-emerald-400/60 dark:bg-emerald-950/25'
                : 'border-slate-200 bg-slate-50/50 dark:border-chumbo-800 dark:bg-chumbo-950/40'
            }`}
          >
            <input
              id={`${idPrefix}-amb-1`}
              type="radio"
              name="nfe_ambiente"
              value="1"
              checked={form.ambiente === 1}
              onChange={() => update('ambiente', 1)}
              className="mt-0.5 accent-emerald-600"
            />
            <span>
              <strong className="block text-slate-900 dark:text-white">Produção (Oficial — tpAmb = 1)</strong>
              <span className="text-[11px] text-slate-600 dark:text-slate-400">
                Notas com validade jurídica e fiscal real na SEFAZ.
              </span>
            </span>
          </label>
        </div>
      </fieldset>

      {/* 2. Identificação do Emitente MEI */}
      <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
        <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
          <Building2 className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
          2. Dados do Emitente (Seu MEI)
        </legend>

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-razao`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Razão Social (como no CCMEI) <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-razao`}
              name="razao_social"
              type="text"
              required
              autoComplete="organization"
              value={form.razao_social}
              onChange={(e) => update('razao_social', e.target.value)}
              placeholder="Ex: 12.345.678 NOME COMPLETO"
              className={inputBaseClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-fantasia`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Nome Fantasia (aparece na DANFE)
            </label>
            <input
              id={`${idPrefix}-fantasia`}
              name="nome_fantasia"
              type="text"
              value={form.nome_fantasia}
              onChange={(e) => update('nome_fantasia', e.target.value)}
              placeholder="Ex: AZ3D Studio"
              className={inputBaseClass}
            />
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-cnpj`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              CNPJ (14 dígitos) <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-cnpj`}
              name="cnpj"
              type="text"
              inputMode="numeric"
              required
              pattern="\d{14}"
              maxLength={18}
              spellCheck={false}
              value={form.cnpj}
              onChange={(e) => update('cnpj', cleanDigits(e.target.value).slice(0, 14))}
              placeholder="00000000000191"
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-ie`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Inscrição Estadual (IE) <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-ie`}
              name="ie"
              type="text"
              required
              spellCheck={false}
              value={form.ie}
              onChange={(e) => update('ie', e.target.value)}
              placeholder="Números da IE ou ISENTO"
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-fone`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Telefone (com DDD)
            </label>
            <input
              id={`${idPrefix}-fone`}
              name="fone"
              type="tel"
              inputMode="numeric"
              autoComplete="tel"
              value={form.fone}
              onChange={(e) => update('fone', cleanDigits(e.target.value).slice(0, 11))}
              placeholder="11999998888"
              className={monoInputClass}
            />
          </div>
        </div>
      </fieldset>

      {/* 3. Endereço do Emitente */}
      <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
        <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
          <MapPin className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
          3. Endereço Fiscal do Emitente
        </legend>

        <div className="grid gap-3 sm:grid-cols-[1fr_auto_2fr]">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-cep`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              CEP (8 dígitos) <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-cep`}
              name="cep"
              type="text"
              inputMode="numeric"
              autoComplete="postal-code"
              required
              pattern="\d{8}"
              maxLength={9}
              value={form.cep}
              onChange={(e) => update('cep', cleanDigits(e.target.value).slice(0, 8))}
              placeholder="01001000"
              className={monoInputClass}
            />
          </div>

          <div className="flex items-end">
            <button
              type="button"
              onClick={handleLookupCep}
              disabled={lookingUpCep}
              className="inline-flex h-[34px] items-center gap-1.5 rounded-xl border border-cyan-600/40 bg-cyan-50 px-3.5 text-xs font-bold text-cyan-800 hover:bg-cyan-100 disabled:opacity-50 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300 dark:hover:bg-laser-500/20"
            >
              <Search className="h-3.5 w-3.5" aria-hidden="true" />
              {lookingUpCep ? 'Buscando...' : 'Buscar CEP'}
            </button>
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-logradouro`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Logradouro <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-logradouro`}
              name="logradouro"
              type="text"
              autoComplete="address-line1"
              required
              value={form.logradouro}
              onChange={(e) => update('logradouro', e.target.value)}
              placeholder="Rua / Avenida"
              className={inputBaseClass}
            />
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-numero`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Número <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-numero`}
              name="numero"
              type="text"
              required
              value={form.numero}
              onChange={(e) => update('numero', e.target.value)}
              placeholder="100 ou S/N"
              className={inputBaseClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-complemento`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Complemento
            </label>
            <input
              id={`${idPrefix}-complemento`}
              name="complemento"
              type="text"
              autoComplete="address-line2"
              value={form.complemento}
              onChange={(e) => update('complemento', e.target.value)}
              placeholder="Sala / Apto"
              className={inputBaseClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-bairro`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Bairro <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-bairro`}
              name="bairro"
              type="text"
              required
              value={form.bairro}
              onChange={(e) => update('bairro', e.target.value)}
              placeholder="Centro"
              className={inputBaseClass}
            />
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-municipio`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Município <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-municipio`}
              name="municipio"
              type="text"
              autoComplete="address-level2"
              required
              value={form.municipio}
              onChange={(e) => update('municipio', e.target.value)}
              placeholder="São Paulo"
              className={inputBaseClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-cmun`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Código IBGE (7 dígitos) <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <input
              id={`${idPrefix}-cmun`}
              name="cmun"
              type="text"
              inputMode="numeric"
              required
              pattern="\d{7}"
              maxLength={7}
              value={form.cmun}
              onChange={(e) => update('cmun', cleanDigits(e.target.value).slice(0, 7))}
              placeholder="Preenchido pelo Buscar CEP"
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-uf`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              UF <span aria-hidden="true" className="text-rose-500">*</span>
            </label>
            <select
              id={`${idPrefix}-uf`}
              name="uf"
              autoComplete="address-level1"
              required
              value={form.uf}
              onChange={(e) => update('uf', e.target.value)}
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

      {/* 4. Padrões de Emissão NF-e */}
      <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
        <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
          <SlidersHorizontal className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
          4. Valores Pré-Registrados Padrão da NF-e
        </legend>

        <div className="grid gap-3 sm:grid-cols-4">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-serie`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Série NF-e
            </label>
            <input
              id={`${idPrefix}-serie`}
              name="serie"
              type="number"
              min={1}
              max={999}
              required
              value={form.serie}
              onChange={(e) => update('serie', Number(e.target.value) || 1)}
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-nextnum`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Próximo Nº NF-e
            </label>
            <input
              id={`${idPrefix}-nextnum`}
              name="next_nfe_number"
              type="number"
              min={1}
              required
              value={form.next_nfe_number}
              onChange={(e) => update('next_nfe_number', Number(e.target.value) || 1)}
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1 sm:col-span-2">
            <label htmlFor={`${idPrefix}-natop`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Natureza da Operação Padrão
            </label>
            <input
              id={`${idPrefix}-natop`}
              name="default_nat_op"
              type="text"
              required
              value={form.default_nat_op}
              onChange={(e) => update('default_nat_op', e.target.value)}
              placeholder="VENDA DE MERCADORIA"
              className={inputBaseClass}
            />
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-4">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-ncm`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              NCM Padrão (8 dígitos)
            </label>
            <input
              id={`${idPrefix}-ncm`}
              name="default_ncm"
              type="text"
              inputMode="numeric"
              pattern="\d{8}"
              maxLength={8}
              value={form.default_ncm}
              onChange={(e) => update('default_ncm', cleanDigits(e.target.value).slice(0, 8))}
              placeholder="39264000"
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-unidade`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Unidade Padrão
            </label>
            <input
              id={`${idPrefix}-unidade`}
              name="default_unidade"
              type="text"
              maxLength={6}
              value={form.default_unidade}
              onChange={(e) => update('default_unidade', e.target.value.toUpperCase())}
              placeholder="UN"
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-cfop-in`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              CFOP Interno (MEI)
            </label>
            <input
              id={`${idPrefix}-cfop-in`}
              name="default_cfop_interno"
              type="text"
              inputMode="numeric"
              pattern="\d{4}"
              maxLength={4}
              value={form.default_cfop_interno}
              onChange={(e) => update('default_cfop_interno', cleanDigits(e.target.value).slice(0, 4))}
              placeholder="5102"
              className={monoInputClass}
            />
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-cfop-out`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              CFOP Interestadual (MEI)
            </label>
            <input
              id={`${idPrefix}-cfop-out`}
              name="default_cfop_interestadual"
              type="text"
              inputMode="numeric"
              pattern="\d{4}"
              maxLength={4}
              value={form.default_cfop_interestadual}
              onChange={(e) => update('default_cfop_interestadual', cleanDigits(e.target.value).slice(0, 4))}
              placeholder="6102"
              className={monoInputClass}
            />
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-3">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-csosn`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              CSOSN Padrão (MEI)
            </label>
            <select
              id={`${idPrefix}-csosn`}
              name="default_csosn"
              value={form.default_csosn}
              onChange={(e) => update('default_csosn', e.target.value)}
              className={inputBaseClass}
            >
              {MEI_CSOSN_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>{opt.label}</option>
              ))}
            </select>
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-pres`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Indicador de Presença Padrão
            </label>
            <select
              id={`${idPrefix}-pres`}
              name="default_ind_pres"
              value={form.default_ind_pres}
              onChange={(e) => update('default_ind_pres', Number(e.target.value))}
              className={inputBaseClass}
            >
              {NFE_PRESENCE_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>{opt.label}</option>
              ))}
            </select>
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-pay`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Pagamento Padrão
            </label>
            <select
              id={`${idPrefix}-pay`}
              name="default_payment_type"
              value={form.default_payment_type}
              onChange={(e) => update('default_payment_type', e.target.value)}
              className={inputBaseClass}
            >
              {NFE_PAYMENT_TYPES.map((opt) => (
                <option key={opt.value} value={opt.value}>{opt.label}</option>
              ))}
            </select>
          </div>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-frete`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Modalidade de Frete Padrão
            </label>
            <select
              id={`${idPrefix}-frete`}
              name="default_mod_frete"
              value={form.default_mod_frete}
              onChange={(e) => update('default_mod_frete', Number(e.target.value))}
              className={inputBaseClass}
            >
              {NFE_FREIGHT_MODES.map((opt) => (
                <option key={opt.value} value={opt.value}>{opt.label}</option>
              ))}
            </select>
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-intermed`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Intermediador (vendas online)
            </label>
            <select
              id={`${idPrefix}-intermed`}
              name="default_ind_intermed"
              value={form.default_ind_intermed}
              onChange={(e) => update('default_ind_intermed', Number(e.target.value))}
              className={inputBaseClass}
            >
              <option value={0}>0 — Operação sem intermediador (site próprio / venda direta)</option>
              <option value={1}>1 — Operação via marketplace / plataforma de terceiros</option>
            </select>
          </div>
        </div>

        <div className="space-y-1">
          <label htmlFor={`${idPrefix}-infcpl`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
            Informações Complementares Padrão (rodapé da DANFE)
          </label>
          <textarea
            id={`${idPrefix}-infcpl`}
            name="default_inf_cpl"
            rows={2}
            value={form.default_inf_cpl}
            onChange={(e) => update('default_inf_cpl', e.target.value)}
            className={`${inputBaseClass} resize-y`}
          />
        </div>
      </fieldset>

      {/* 5. Certificado Digital A1 (.pfx) + Logo DANFE */}
      <div className="grid gap-4 lg:grid-cols-2">
        <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
          <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
            <FileKey2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
            5. Certificado Digital e-CNPJ A1 (.pfx)
          </legend>

          {form.has_certificate ? (
            <div className="flex items-center gap-2 rounded-xl border border-emerald-300 bg-emerald-50 px-3 py-2 text-xs text-emerald-900 dark:border-emerald-500/30 dark:bg-emerald-950/30 dark:text-emerald-300">
              <CheckCircle2 className="h-4 w-4 shrink-0" aria-hidden="true" />
              <div className="min-w-0">
                <strong className="block truncate">
                  Certificado A1 salvo e criptografado ({form.certificate_filename || 'certificado.pfx'})
                </strong>
                <span className="text-[11px] opacity-80">
                  Envie um novo arquivo apenas quando precisar renovar ou trocar o certificado.
                </span>
              </div>
            </div>
          ) : (
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              O arquivo .pfx e a senha são criptografados com AES-GCM no banco e nunca retornam para o navegador.
            </p>
          )}

          {!encryptionConfigured && (
            <p className="rounded-xl border border-amber-300 bg-amber-50 px-3 py-2 text-[11px] text-amber-900 dark:border-amber-500/30 dark:bg-amber-950/30 dark:text-amber-300">
              Defina <code className="font-mono font-bold">CREDENTIAL_ENCRYPTION_KEY</code> (mínimo 32 caracteres) no{' '}
              <code className="font-mono">backend/.env</code> antes de enviar o certificado A1.
            </p>
          )}

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-pfx`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Arquivo do Certificado (.pfx ou .p12)
            </label>
            <input
              id={`${idPrefix}-pfx`}
              name="certificate_file"
              type="file"
              accept=".pfx,.p12"
              onChange={handleCertFileChange}
              className="block w-full text-xs text-slate-600 file:mr-3 file:rounded-lg file:border-0 file:bg-cyan-600 file:px-3 file:py-1.5 file:text-xs file:font-bold file:text-white hover:file:bg-cyan-500 dark:text-slate-300 dark:file:bg-laser-400 dark:file:text-chumbo-950"
            />
            {certFilename && (
              <p className="text-[11px] font-medium text-emerald-700 dark:text-emerald-400">
                Selecionado para envio: {certFilename}
              </p>
            )}
          </div>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-certpass`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Senha do Certificado A1
            </label>
            <div className="relative">
              <input
                id={`${idPrefix}-certpass`}
                name="certificate_password"
                type={showCertPassword ? 'text' : 'password'}
                autoComplete="new-password"
                value={certPassword}
                onChange={(e) => setCertPassword(e.target.value)}
                placeholder={form.has_certificate ? 'Deixe vazio para manter a senha atual' : 'Digite a senha do arquivo .pfx'}
                className={`${inputBaseClass} pr-10`}
              />
              <button
                type="button"
                onClick={() => setShowCertPassword((v) => !v)}
                aria-pressed={showCertPassword}
                aria-label={showCertPassword ? 'Ocultar senha do certificado' : 'Mostrar senha do certificado'}
                className="absolute right-2 top-1/2 -translate-y-1/2 rounded-lg p-1 text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-white"
              >
                {showCertPassword ? <EyeOff className="h-4 w-4" aria-hidden="true" /> : <Eye className="h-4 w-4" aria-hidden="true" />}
              </button>
            </div>
          </div>
        </fieldset>

        <fieldset className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50 space-y-3">
          <legend className="flex items-center gap-1.5 px-1 text-xs font-bold uppercase tracking-wider text-slate-700 dark:text-slate-300">
            <ImageIcon className="h-3.5 w-3.5 text-cyan-600 dark:text-laser-400" aria-hidden="true" />
            6. Logo na DANFE (Opcional)
          </legend>

          <p className="text-[11px] text-slate-500 dark:text-slate-400">
            Imagem PNG ou JPG (até 512 KB) impressa no cabeçalho do PDF da DANFE.
          </p>

          <div className="space-y-1">
            <label htmlFor={`${idPrefix}-logo`} className="block text-xs font-semibold text-slate-800 dark:text-slate-200">
              Selecionar imagem da logo
            </label>
            <input
              id={`${idPrefix}-logo`}
              name="logo_file"
              type="file"
              accept="image/png,image/jpeg"
              onChange={handleLogoFileChange}
              className="block w-full text-xs text-slate-600 file:mr-3 file:rounded-lg file:border-0 file:bg-slate-200 file:px-3 file:py-1.5 file:text-xs font-semibold file:text-slate-800 hover:file:bg-slate-300 dark:text-slate-300 dark:file:bg-chumbo-800 dark:file:text-white"
            />
          </div>

          {activeLogoPreview && (
            <div className="flex items-center justify-between gap-3 rounded-xl border border-slate-200 bg-slate-50 p-2.5 dark:border-chumbo-800 dark:bg-chumbo-950/60">
              <div className="flex items-center gap-2.5">
                <img
                  src={`data:image/png;base64,${activeLogoPreview}`}
                  alt="Pré-visualização da logo da DANFE"
                  className="h-10 w-10 rounded-lg border border-slate-200 bg-white object-contain p-1"
                />
                <span className="text-xs font-medium text-slate-700 dark:text-slate-300">
                  <Upload className="mr-1 inline h-3.5 w-3.5 text-emerald-600" aria-hidden="true" />
                  Logo configurada
                </span>
              </div>
              <button
                type="button"
                onClick={() => {
                  setNewLogoBase64('');
                  setClearLogo(true);
                }}
                className="inline-flex items-center gap-1 rounded-lg border border-rose-300 px-2.5 py-1 text-[11px] font-semibold text-rose-700 hover:bg-rose-50 dark:border-rose-500/30 dark:text-rose-300 dark:hover:bg-rose-950/30"
              >
                <Trash2 className="h-3.5 w-3.5" aria-hidden="true" /> Remover
              </button>
            </div>
          )}

          {/* Seção: Responsável Técnico + CSRT (obrigatório na SEFAZ-PR em produção) */}
          <div className="border-t border-slate-200 pt-3 dark:border-chumbo-800">
            <button
              type="button"
              aria-expanded={showRespTec}
              aria-controls={respTecPanelId}
              onClick={() => setShowRespTec((v) => !v)}
              className="flex w-full items-center justify-between text-xs font-semibold text-slate-700 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white"
            >
              <span>
                Responsável Técnico + CSRT{' '}
                {form.uf === 'PR' ? '(Obrigatório na SEFAZ-PR em produção)' : '(Opcional / Scheme XSD)'}
              </span>
              {showRespTec ? <ChevronUp className="h-4 w-4" aria-hidden="true" /> : <ChevronDown className="h-4 w-4" aria-hidden="true" />}
            </button>

            {showRespTec && (
              <div id={respTecPanelId} className="mt-3 space-y-2.5">
                {form.uf === 'PR' && (
                  <p className="rounded-xl border border-cyan-200 bg-cyan-50/70 px-3 py-2 text-[11px] text-cyan-950 dark:border-laser-500/30 dark:bg-laser-950/20 dark:text-laser-200">
                    No Paraná (SEFAZ-PR), a emissão própria em produção exige <strong>infRespTec</strong> com{' '}
                    <strong>idCSRT + CSRT</strong> (gerados no portal Receita/PR &gt; UPD como Software Próprio).
                  </p>
                )}

                <div className="grid gap-2 sm:grid-cols-2">
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-rt-cnpj`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                      CNPJ Resp. Técnico
                    </label>
                    <input
                      id={`${idPrefix}-rt-cnpj`}
                      name="resp_tec_cnpj"
                      type="text"
                      inputMode="numeric"
                      value={form.resp_tec_cnpj || ''}
                      onChange={(e) => update('resp_tec_cnpj', cleanDigits(e.target.value).slice(0, 14))}
                      className={monoInputClass}
                    />
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-rt-contato`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                      Nome do Contato
                    </label>
                    <input
                      id={`${idPrefix}-rt-contato`}
                      name="resp_tec_contato"
                      type="text"
                      value={form.resp_tec_contato || ''}
                      onChange={(e) => update('resp_tec_contato', e.target.value)}
                      className={inputBaseClass}
                    />
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-rt-email`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                      E-mail Técnico
                    </label>
                    <input
                      id={`${idPrefix}-rt-email`}
                      name="resp_tec_email"
                      type="email"
                      value={form.resp_tec_email || ''}
                      onChange={(e) => update('resp_tec_email', e.target.value)}
                      className={inputBaseClass}
                    />
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-rt-fone`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                      Telefone Técnico
                    </label>
                    <input
                      id={`${idPrefix}-rt-fone`}
                      name="resp_tec_fone"
                      type="tel"
                      inputMode="numeric"
                      value={form.resp_tec_fone || ''}
                      onChange={(e) => update('resp_tec_fone', cleanDigits(e.target.value).slice(0, 11))}
                      className={monoInputClass}
                    />
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-rt-idcsrt`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                      ID do CSRT (ex: 01)
                    </label>
                    <input
                      id={`${idPrefix}-rt-idcsrt`}
                      name="resp_tec_id_csrt"
                      type="text"
                      inputMode="numeric"
                      maxLength={4}
                      value={form.resp_tec_id_csrt || ''}
                      onChange={(e) => update('resp_tec_id_csrt', cleanDigits(e.target.value).slice(0, 4))}
                      placeholder="01"
                      className={monoInputClass}
                    />
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={`${idPrefix}-rt-csrt`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                      Código CSRT {form.has_resp_tec_csrt ? '(salvo e criptografado)' : ''}
                    </label>
                    <div className="relative">
                      <input
                        id={`${idPrefix}-rt-csrt`}
                        name="resp_tec_csrt"
                        type={showCSRT ? 'text' : 'password'}
                        autoComplete="new-password"
                        value={respTecCSRT}
                        onChange={(e) => setRespTecCSRT(e.target.value)}
                        placeholder={form.has_resp_tec_csrt ? 'Deixe vazio para manter atual' : 'Token CSRT da SEFAZ-PR'}
                        className={`${monoInputClass} pr-9`}
                      />
                      <button
                        type="button"
                        onClick={() => setShowCSRT((v) => !v)}
                        aria-pressed={showCSRT}
                        aria-label={showCSRT ? 'Ocultar CSRT' : 'Mostrar CSRT'}
                        className="absolute right-2 top-1/2 -translate-y-1/2 rounded-lg p-1 text-slate-500 hover:text-slate-800 dark:text-slate-400"
                      >
                        {showCSRT ? <EyeOff className="h-3.5 w-3.5" aria-hidden="true" /> : <Eye className="h-3.5 w-3.5" aria-hidden="true" />}
                      </button>
                    </div>
                  </div>
                </div>

                <div className="space-y-1">
                  <label htmlFor={`${idPrefix}-schemes`} className="block text-[11px] font-semibold text-slate-700 dark:text-slate-300">
                    Pasta de Schemas XSD (vazio = auto-detecta o mais recente)
                  </label>
                  <input
                    id={`${idPrefix}-schemes`}
                    name="schemes"
                    type="text"
                    value={form.schemes}
                    onChange={(e) => update('schemes', e.target.value)}
                    placeholder="Auto (ex: PL_010_V1.30)"
                    className={monoInputClass}
                  />
                </div>
              </div>
            )}
          </div>
        </fieldset>
      </div>

      <div className="flex justify-end">
        <button
          type="submit"
          disabled={saving}
          className="inline-flex items-center gap-2 rounded-xl bg-gradient-to-r from-cyan-600 to-emerald-600 px-5 py-2.5 text-xs font-bold text-white shadow-md hover:from-cyan-500 hover:to-emerald-500 disabled:opacity-60"
        >
          <Save className="h-4 w-4" aria-hidden="true" />
          {saving ? 'Salvando configurações...' : 'Salvar configurações padrão MEI'}
        </button>
      </div>
    </form>
  );
};
