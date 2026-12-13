import React, { useCallback, useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  FileCheck2,
  History,
  Package,
  Send,
  Settings2,
} from 'lucide-react';
import {
  FiscalInvoice,
  NFeHealthStatus,
  Order,
  Product,
  TenantFiscalConfig,
} from '../../../types';
import { api } from '../../../services/api';
import { NFeConfigPanel } from './nfe/NFeConfigPanel';
import { NFeEmitPanel } from './nfe/NFeEmitPanel';
import { NFeHistoryPanel, getCurrentYearMonth } from './nfe/NFeHistoryPanel';
import { NFeProductsFiscalPanel } from './nfe/NFeProductsFiscalPanel';

type NFeSubTab = 'emit' | 'items' | 'config' | 'history';

const EMPTY_CONFIG: TenantFiscalConfig = {
  ambiente: 2,
  crt: 4,
  razao_social: '55.742.577 MATHEUS JOSE SANCHES ARIZA',
  nome_fantasia: 'AZ3D',
  cnpj: '55742577000160',
  ie: '9125369712',
  fone: '',
  cep: '86303096',
  logradouro: 'Rua Rubi',
  numero: '377',
  complemento: '',
  bairro: 'Setor 04',
  cmun: '4106407',
  municipio: 'Cornélio Procópio',
  uf: 'PR',
  serie: 5,
  next_nfe_number: 1,
  default_nat_op: 'VENDA DE MERCADORIA',
  default_ncm: '39264000',
  default_unidade: 'UN',
  default_csosn: '400',
  default_cfop_interno: '5102',
  default_cfop_interestadual: '6102',
  default_ind_pres: 2,
  default_ind_intermed: 0,
  default_mod_frete: 9,
  default_payment_type: '17',
  default_inf_cpl:
    'DOCUMENTO EMITIDO POR MEI OPTANTE PELO SIMPLES NACIONAL. NAO GERA DIREITO A CREDITO FISCAL DE ICMS/IPI.',
  schemes: '',
  resp_tec_cnpj: '55742577000160',
  resp_tec_contato: 'MATHEUS JOSE SANCHES ARIZA',
  has_certificate: false,
  has_logo: false,
  has_resp_tec_csrt: false,
};

interface AdminNFeTabProps {
  tenantId?: number;
  orders: Order[];
  products: Product[];
  onRefreshProducts: () => void;
  onMessage: (message: { type: 'success' | 'error'; text: string }) => void;
}

export const AdminNFeTab: React.FC<AdminNFeTabProps> = ({
  tenantId,
  orders,
  products,
  onRefreshProducts,
  onMessage,
}) => {
  const [subTab, setSubTab] = useState<NFeSubTab>('emit');
  const [config, setConfig] = useState<TenantFiscalConfig>(EMPTY_CONFIG);
  const [health, setHealth] = useState<NFeHealthStatus | null>(null);
  const [invoices, setInvoices] = useState<FiscalInvoice[]>([]);
  const [selectedMonth, setSelectedMonth] = useState<string>(getCurrentYearMonth);
  const [loading, setLoading] = useState(true);

  const loadInvoices = useCallback(
    async (month: string) => {
      if (!tenantId) return;
      setLoading(true);
      try {
        const invRes = await api.listNFeInvoices(tenantId, { month });
        setInvoices(invRes || []);
      } catch (err: any) {
        onMessage({
          type: 'error',
          text: err.message || 'Erro ao carregar histórico de notas fiscais.',
        });
      } finally {
        setLoading(false);
      }
    },
    [tenantId, onMessage],
  );

  const loadConfigAndHealth = useCallback(async () => {
    if (!tenantId) return;
    try {
      const [cfgRes, healthRes] = await Promise.all([
        api.getNFeConfig(tenantId),
        api.getNFeHealth(tenantId),
      ]);
      setConfig(cfgRes);
      setHealth(healthRes);
    } catch (err: any) {
      onMessage({
        type: 'error',
        text: err.message || 'Erro ao carregar módulo fiscal NF-e.',
      });
    }
  }, [tenantId, onMessage]);

  useEffect(() => {
    void loadConfigAndHealth();
  }, [loadConfigAndHealth]);

  useEffect(() => {
    void loadInvoices(selectedMonth);
  }, [loadInvoices, selectedMonth]);

  const handleMonthChange = (month: string) => {
    setSelectedMonth(month);
  };

  const handleInvoiceEmitted = (invoice: FiscalInvoice) => {
    const currentMonth = getCurrentYearMonth();
    if (selectedMonth === 'all' || selectedMonth === currentMonth) {
      setInvoices((prev) => [invoice, ...prev]);
    }
    setConfig((prev) => ({
      ...prev,
      next_nfe_number: Math.max(prev.next_nfe_number, invoice.numero + 1),
    }));
  };

  const handleInvoiceUpdated = (updated: FiscalInvoice) => {
    setInvoices((prev) => prev.map((item) => (item.id === updated.id ? updated : item)));
  };

  return (
    <section className="space-y-5">
      {/* Cabeçalho + Status do Motor Fiscal */}
      <div className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm dark:border-chumbo-800 dark:bg-chumbo-950/40">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-start gap-3">
            <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-cyan-200 bg-cyan-50 text-cyan-700 dark:border-laser-500/30 dark:bg-laser-500/10 dark:text-laser-400">
              <FileCheck2 className="h-5 w-5" aria-hidden="true" />
            </div>
            <div>
              <h2 className="text-base font-extrabold text-slate-900 dark:text-white">
                Emissão de NF-e (Modelo 55 — MEI Simples Nacional)
              </h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Emissão direta na SEFAZ via motor local <code className="font-mono">sped-nfe</code> +{' '}
                <code className="font-mono">sped-da</code> (CRT 4 · XML autorizado &lt;nfeProc&gt; + PDF DANFE).
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {health && (
              <span
                className={`inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-[11px] font-bold ${
                  health.ok
                    ? 'border-emerald-300 bg-emerald-50 text-emerald-800 dark:border-emerald-500/30 dark:bg-emerald-950/40 dark:text-emerald-300'
                    : 'border-amber-300 bg-amber-50 text-amber-900 dark:border-amber-500/30 dark:bg-amber-950/40 dark:text-amber-300'
                }`}
              >
                {health.ok ? (
                  <>
                    <CheckCircle2 className="h-3.5 w-3.5" aria-hidden="true" />
                    Motor PHP {health.php_version} pronto ({health.detected_scheme || 'XSD'})
                  </>
                ) : (
                  <>
                    <AlertTriangle className="h-3.5 w-3.5" aria-hidden="true" />
                    Motor PHP pendente (rodar via Docker)
                  </>
                )}
              </span>
            )}
          </div>
        </div>

        {health && !health.ok && health.error && (
          <p className="mt-3 rounded-xl border border-amber-200 bg-amber-50/80 px-3 py-2 text-[11px] text-amber-900 dark:border-amber-500/20 dark:bg-amber-950/20 dark:text-amber-300">
            <strong>Status do motor fiscal:</strong> {health.error} Você já pode salvar todas as configurações padrão abaixo normalmente.
          </p>
        )}

        {/* Sub-navegação interna */}
        <div className="mt-4 flex flex-wrap gap-2 border-t border-slate-200 pt-4 dark:border-chumbo-800/80" role="tablist" aria-label="Seções de NF-e">
          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'emit'}
            onClick={() => setSubTab('emit')}
            className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-bold transition-colors ${
              subTab === 'emit'
                ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                : 'border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-800 dark:bg-chumbo-900 dark:text-slate-300'
            }`}
          >
            <Send className="h-3.5 w-3.5" aria-hidden="true" />
            Emitir NF-e
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'items'}
            onClick={() => setSubTab('items')}
            className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-bold transition-colors ${
              subTab === 'items'
                ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                : 'border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-800 dark:bg-chumbo-900 dark:text-slate-300'
            }`}
          >
            <Package className="h-3.5 w-3.5" aria-hidden="true" />
            Pré-Registro de Itens ({products.length})
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'config'}
            onClick={() => setSubTab('config')}
            className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-bold transition-colors ${
              subTab === 'config'
                ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                : 'border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-800 dark:bg-chumbo-900 dark:text-slate-300'
            }`}
          >
            <Settings2 className="h-3.5 w-3.5" aria-hidden="true" />
            Configurações Padrão (MEI)
            {!config.has_certificate && (
              <span className="rounded-full bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-extrabold text-amber-800 dark:text-amber-300">
                Pendente
              </span>
            )}
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={subTab === 'history'}
            onClick={() => setSubTab('history')}
            className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-bold transition-colors ${
              subTab === 'history'
                ? 'bg-cyan-600 text-white shadow-sm dark:bg-laser-400 dark:text-chumbo-950'
                : 'border border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100 dark:border-chumbo-800 dark:bg-chumbo-900 dark:text-slate-300'
            }`}
          >
            <History className="h-3.5 w-3.5" aria-hidden="true" />
            Histórico (por mês)
            {invoices.length > 0 && (
              <span className="rounded-full bg-white/25 px-1.5 py-0.5 text-[10px] font-extrabold">
                {invoices.length}
              </span>
            )}
          </button>
        </div>
      </div>

      {/* Conteúdo da sub-aba ativa */}
      {subTab === 'emit' && (
        <NFeEmitPanel
          tenantId={tenantId}
          config={config}
          orders={orders}
          products={products}
          onEmitted={handleInvoiceEmitted}
          onGoToConfig={() => setSubTab('config')}
          onMessage={onMessage}
        />
      )}

      {subTab === 'items' && (
        <NFeProductsFiscalPanel
          tenantId={tenantId}
          config={config}
          products={products}
          onRefreshProducts={onRefreshProducts}
          onMessage={onMessage}
        />
      )}

      {subTab === 'config' && (
        <NFeConfigPanel
          tenantId={tenantId}
          config={config}
          encryptionConfigured={Boolean(health?.encryption_configured)}
          onConfigSaved={setConfig}
          onMessage={onMessage}
        />
      )}

      {subTab === 'history' && (
        <NFeHistoryPanel
          tenantId={tenantId}
          invoices={invoices}
          loading={loading}
          selectedMonth={selectedMonth}
          onMonthChange={handleMonthChange}
          onRefresh={() => void loadInvoices(selectedMonth)}
          onInvoiceUpdated={handleInvoiceUpdated}
          onMessage={onMessage}
        />
      )}
    </section>
  );
};
