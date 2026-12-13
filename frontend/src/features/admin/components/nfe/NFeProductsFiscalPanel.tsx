import React, { useEffect, useMemo, useState } from 'react';
import { CheckCircle2, Package, Save, Search, Sparkles } from 'lucide-react';
import { Product, ProductFiscalUpdateInput, TenantFiscalConfig } from '../../../../types';
import { api } from '../../../../services/api';
import {
  MEI_CSOSN_OPTIONS,
  NFE_ORIGIN_OPTIONS,
  cleanDigits,
  formatCurrencyBRL,
  inputBaseClass,
  monoInputClass,
} from './nfeConstants';

interface NFeProductsFiscalPanelProps {
  tenantId?: number;
  config: TenantFiscalConfig;
  products: Product[];
  onRefreshProducts: () => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

interface RowDraft {
  sku: string;
  fiscal_title: string;
  fiscal_ean: string;
  fiscal_ncm: string;
  fiscal_cest: string;
  fiscal_unit: string;
  fiscal_origin: number;
  fiscal_csosn: string;
  fiscal_net_weight_kg: number;
  fiscal_gross_weight_kg: number;
  dirty: boolean;
}

const buildDraft = (p: Product, config: TenantFiscalConfig): RowDraft => ({
  sku: p.sku || `PROD-${p.id}`,
  fiscal_title: p.fiscal_title || p.title || '',
  fiscal_ean: p.fiscal_ean || 'SEM GTIN',
  fiscal_ncm: p.fiscal_ncm || config.default_ncm || '39264000',
  fiscal_cest: p.fiscal_cest || '',
  fiscal_unit: p.fiscal_unit || config.default_unidade || 'UN',
  fiscal_origin: p.fiscal_origin ?? 0,
  fiscal_csosn: p.fiscal_csosn || config.default_csosn || '400',
  fiscal_net_weight_kg: Number(p.fiscal_net_weight_kg ?? 0),
  fiscal_gross_weight_kg: Number(p.fiscal_gross_weight_kg ?? 0),
  dirty: false,
});

export const NFeProductsFiscalPanel: React.FC<NFeProductsFiscalPanelProps> = ({
  tenantId,
  config,
  products,
  onRefreshProducts,
  onMessage,
}) => {
  const [query, setQuery] = useState('');
  const [drafts, setDrafts] = useState<Record<number, RowDraft>>({});
  const [savingId, setSavingId] = useState<number | null>(null);
  const [applyingBulk, setApplyingBulk] = useState(false);

  useEffect(() => {
    setDrafts((prev) => {
      const next: Record<number, RowDraft> = {};
      for (const p of products) {
        if (prev[p.id]?.dirty) {
          next[p.id] = prev[p.id];
        } else {
          next[p.id] = buildDraft(p, config);
        }
      }
      return next;
    });
  }, [products, config.default_ncm, config.default_csosn, config.default_unidade]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return products;
    return products.filter((p) => {
      const d = drafts[p.id];
      return (
        p.title.toLowerCase().includes(q) ||
        (p.sku || '').toLowerCase().includes(q) ||
        (d?.sku || '').toLowerCase().includes(q) ||
        (d?.fiscal_title || '').toLowerCase().includes(q) ||
        (d?.fiscal_ncm || '').includes(q)
      );
    });
  }, [products, drafts, query]);

  const updateRow = <K extends keyof Omit<RowDraft, 'dirty'>>(
    productId: number,
    field: K,
    value: RowDraft[K],
  ) => {
    setDrafts((prev) => {
      const current = prev[productId];
      if (!current) return prev;
      return {
        ...prev,
        [productId]: {
          ...current,
          [field]: value,
          dirty: true,
        },
      };
    });
  };

  const handleSaveRow = async (product: Product) => {
    const draft = drafts[product.id];
    if (!draft) return;

    const ncm = cleanDigits(draft.fiscal_ncm);
    if (ncm.length !== 8) {
      onMessage({ type: 'error', text: `${product.title}: NCM precisa ter exatamente 8 dígitos.` });
      return;
    }
    const cest = cleanDigits(draft.fiscal_cest);
    if (cest && cest.length !== 7) {
      onMessage({ type: 'error', text: `${product.title}: CEST precisa ter 7 dígitos ou ficar vazio.` });
      return;
    }

    setSavingId(product.id);
    try {
      const payload: ProductFiscalUpdateInput = {
        sku: draft.sku.trim(),
        fiscal_title: draft.fiscal_title.trim(),
        fiscal_ean: draft.fiscal_ean.trim() || 'SEM GTIN',
        fiscal_ncm: ncm,
        fiscal_cest: cest,
        fiscal_unit: (draft.fiscal_unit.trim() || 'UN').toUpperCase(),
        fiscal_origin: Number(draft.fiscal_origin) || 0,
        fiscal_csosn: cleanDigits(draft.fiscal_csosn) || '400',
        fiscal_net_weight_kg: Number(draft.fiscal_net_weight_kg) || 0,
        fiscal_gross_weight_kg: Number(draft.fiscal_gross_weight_kg) || 0,
      };
      const updated = await api.updateProductFiscal(product.id, payload, tenantId);
      setDrafts((prev) => ({
        ...prev,
        [product.id]: buildDraft(updated, config),
      }));
      onRefreshProducts();
      onMessage({
        type: 'success',
        text: `Pré-registro fiscal de "${updated.fiscal_title || updated.title}" salvo!`,
      });
    } catch (err: any) {
      onMessage({
        type: 'error',
        text: err.message || 'Erro ao salvar pré-registro fiscal do item.',
      });
    } finally {
      setSavingId(null);
    }
  };

  const handleApplyDefaultsAll = async () => {
    setApplyingBulk(true);
    try {
      const res = await api.applyProductFiscalDefaults(false, tenantId);
      onRefreshProducts();
      onMessage({
        type: 'success',
        text: `Padrão MEI (NCM ${config.default_ncm || '39264000'} · CSOSN ${config.default_csosn || '400'} · UN · pesos) aplicado em ${res.updated} de ${res.total} produto(s).`,
      });
    } catch (err: any) {
      onMessage({ type: 'error', text: err.message || 'Erro ao aplicar padrão fiscal em lote.' });
    } finally {
      setApplyingBulk(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h3 className="text-sm font-bold text-slate-900 dark:text-white">
            Pré-Registro Fiscal por Item (Catálogo NF-e)
          </h3>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Configure SKU, Nome na NF-e, NCM, CSOSN, Origem e pesos uma única vez. Ao selecionar o item ou pedido na emissão, tudo já vem preenchido.
          </p>
        </div>

        <button
          type="button"
          disabled={applyingBulk || products.length === 0}
          onClick={() => void handleApplyDefaultsAll()}
          className="inline-flex items-center gap-1.5 rounded-xl border border-cyan-600/40 bg-cyan-50 px-3.5 py-2 text-xs font-bold text-cyan-800 hover:bg-cyan-100 disabled:opacity-50 dark:border-laser-500/40 dark:bg-laser-500/10 dark:text-laser-300"
        >
          <Sparkles className="h-3.5 w-3.5" aria-hidden="true" />
          {applyingBulk ? 'Aplicando...' : 'Preencher pendentes com padrão MEI'}
        </button>
      </div>

      {/* Filtro de busca */}
      <search className="relative max-w-md">
        <label htmlFor="nfe-products-search" className="sr-only">
          Filtrar produtos por título, SKU ou NCM
        </label>
        <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" aria-hidden="true" />
        <input
          id="nfe-products-search"
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Buscar por nome, SKU ou NCM..."
          className={`${inputBaseClass} pl-9`}
        />
      </search>

      {filtered.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-slate-50/70 p-8 text-center dark:border-chumbo-800 dark:bg-chumbo-900/40">
          <Package className="mx-auto h-8 w-8 text-slate-400" aria-hidden="true" />
          <p className="mt-2 text-xs font-semibold text-slate-700 dark:text-slate-300">
            Nenhum produto encontrado para exibir.
          </p>
          <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            Cadastre seus produtos na aba Produtos para gerenciar o pré-registro fiscal aqui.
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-2xl border border-slate-200 bg-white shadow-sm dark:border-chumbo-800 dark:bg-chumbo-900/50">
          <table className="w-full min-w-[1120px] text-left text-xs">
            <thead className="border-b border-slate-200 bg-slate-50 text-[11px] font-bold uppercase tracking-wider text-slate-600 dark:border-chumbo-800 dark:bg-chumbo-950/70 dark:text-slate-400">
              <tr>
                <th scope="col" className="px-3 py-2.5">Produto / Preço</th>
                <th scope="col" className="px-2 py-2.5 w-32">Código (SKU)</th>
                <th scope="col" className="px-2 py-2.5 min-w-[200px]">Nome na NF-e</th>
                <th scope="col" className="px-2 py-2.5 w-28">NCM</th>
                <th scope="col" className="px-2 py-2.5 w-32">CSOSN</th>
                <th scope="col" className="px-2 py-2.5 w-28">Origem</th>
                <th scope="col" className="px-2 py-2.5 w-20">Unid.</th>
                <th scope="col" className="px-2 py-2.5 w-24">Peso Líq. (kg)</th>
                <th scope="col" className="px-2 py-2.5 w-24">Peso Bruto (kg)</th>
                <th scope="col" className="px-2 py-2.5 w-28">EAN / CEST</th>
                <th scope="col" className="px-3 py-2.5 text-right w-24">Ação</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-chumbo-800/80">
              {filtered.map((product) => {
                const draft = drafts[product.id] || buildDraft(product, config);
                const isSaving = savingId === product.id;
                return (
                  <tr key={product.id} className="hover:bg-slate-50/70 dark:hover:bg-chumbo-800/30">
                    <td className="px-3 py-2.5 align-top">
                      <div className="flex items-center gap-2.5">
                        {product.image_url ? (
                          <img
                            src={product.image_url}
                            alt=""
                            className="h-9 w-9 shrink-0 rounded-lg border border-slate-200 object-cover dark:border-chumbo-700"
                          />
                        ) : (
                          <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-400 dark:bg-chumbo-800">
                            <Package className="h-4 w-4" aria-hidden="true" />
                          </div>
                        )}
                        <div className="min-w-0 max-w-[170px]">
                          <strong className="block truncate text-slate-900 dark:text-white" title={product.title}>
                            {product.title}
                          </strong>
                          <span className="font-mono text-[11px] text-emerald-700 dark:text-emerald-400">
                            {formatCurrencyBRL(product.price)}
                          </span>
                        </div>
                      </div>
                    </td>

                    <td className="px-2 py-2 align-top">
                      <input
                        aria-label={`SKU de ${product.title}`}
                        type="text"
                        value={draft.sku}
                        onChange={(e) => updateRow(product.id, 'sku', e.target.value)}
                        className={`${monoInputClass} py-1.5 px-2`}
                      />
                    </td>

                    <td className="px-2 py-2 align-top">
                      <input
                        aria-label={`Nome na NF-e de ${product.title}`}
                        type="text"
                        value={draft.fiscal_title}
                        onChange={(e) => updateRow(product.id, 'fiscal_title', e.target.value)}
                        className={`${inputBaseClass} py-1.5 px-2`}
                      />
                    </td>

                    <td className="px-2 py-2 align-top">
                      <input
                        aria-label={`NCM de ${product.title}`}
                        type="text"
                        inputMode="numeric"
                        maxLength={8}
                        value={draft.fiscal_ncm}
                        onChange={(e) => updateRow(product.id, 'fiscal_ncm', cleanDigits(e.target.value).slice(0, 8))}
                        className={`${monoInputClass} py-1.5 px-2`}
                      />
                    </td>

                    <td className="px-2 py-2 align-top">
                      <select
                        aria-label={`CSOSN de ${product.title}`}
                        value={draft.fiscal_csosn}
                        onChange={(e) => updateRow(product.id, 'fiscal_csosn', e.target.value)}
                        className={`${inputBaseClass} py-1.5 px-2`}
                      >
                        {MEI_CSOSN_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.value}
                          </option>
                        ))}
                      </select>
                    </td>

                    <td className="px-2 py-2 align-top">
                      <select
                        aria-label={`Origem de ${product.title}`}
                        value={draft.fiscal_origin}
                        onChange={(e) => updateRow(product.id, 'fiscal_origin', Number(e.target.value))}
                        className={`${inputBaseClass} py-1.5 px-2`}
                      >
                        {NFE_ORIGIN_OPTIONS.map((opt) => (
                          <option key={opt.value} value={opt.value}>
                            {opt.value} — {opt.value === 0 ? 'Nacional' : `Cód. ${opt.value}`}
                          </option>
                        ))}
                      </select>
                    </td>

                    <td className="px-2 py-2 align-top">
                      <input
                        aria-label={`Unidade de ${product.title}`}
                        type="text"
                        maxLength={6}
                        value={draft.fiscal_unit}
                        onChange={(e) => updateRow(product.id, 'fiscal_unit', e.target.value.toUpperCase())}
                        className={`${monoInputClass} py-1.5 px-2`}
                      />
                    </td>

                    <td className="px-2 py-2 align-top">
                      <input
                        aria-label={`Peso líquido em kg de ${product.title}`}
                        type="number"
                        min={0}
                        step="0.001"
                        value={draft.fiscal_net_weight_kg}
                        onChange={(e) => updateRow(product.id, 'fiscal_net_weight_kg', Number(e.target.value) || 0)}
                        className={`${monoInputClass} py-1.5 px-2`}
                      />
                    </td>

                    <td className="px-2 py-2 align-top">
                      <input
                        aria-label={`Peso bruto em kg de ${product.title}`}
                        type="number"
                        min={0}
                        step="0.001"
                        value={draft.fiscal_gross_weight_kg}
                        onChange={(e) => updateRow(product.id, 'fiscal_gross_weight_kg', Number(e.target.value) || 0)}
                        className={`${monoInputClass} py-1.5 px-2`}
                      />
                    </td>

                    <td className="px-2 py-2 align-top space-y-1">
                      <input
                        aria-label={`EAN/GTIN de ${product.title}`}
                        type="text"
                        value={draft.fiscal_ean}
                        onChange={(e) => updateRow(product.id, 'fiscal_ean', e.target.value)}
                        placeholder="SEM GTIN"
                        className={`${monoInputClass} py-1 px-2 text-[11px]`}
                      />
                      <input
                        aria-label={`CEST de ${product.title}`}
                        type="text"
                        inputMode="numeric"
                        maxLength={7}
                        value={draft.fiscal_cest}
                        onChange={(e) => updateRow(product.id, 'fiscal_cest', cleanDigits(e.target.value).slice(0, 7))}
                        placeholder="CEST (opcional)"
                        className={`${monoInputClass} py-1 px-2 text-[11px]`}
                      />
                    </td>

                    <td className="px-3 py-2 align-top text-right">
                      <button
                        type="button"
                        disabled={isSaving}
                        onClick={() => void handleSaveRow(product)}
                        className={`inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-[11px] font-bold transition-colors disabled:opacity-50 ${
                          draft.dirty
                            ? 'bg-emerald-600 text-white hover:bg-emerald-500'
                            : 'border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-chumbo-700 dark:bg-chumbo-950 dark:text-slate-300'
                        }`}
                      >
                        {draft.dirty ? (
                          <>
                            <Save className="h-3.5 w-3.5" aria-hidden="true" />
                            {isSaving ? '...' : 'Salvar'}
                          </>
                        ) : (
                          <>
                            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                            OK
                          </>
                        )}
                      </button>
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
