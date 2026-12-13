import {
  CEPLookupResult,
  EmitNFeInput,
  FiscalInvoice,
  ListNFeInvoicesFilters,
  NFeHealthStatus,
  NFePreviewResponse,
  Product,
  ProductFiscalUpdateInput,
  TenantFiscalConfig,
  TenantFiscalConfigInput,
} from '../../types';
import {
  API_BASE_URL,
  extractApiErrorMessage,
  getAdminHeaders,
  readJsonResponse,
} from './client';

const NFE_BASE = `${API_BASE_URL}/admin/nfe`;

const extractFilename = (response: Response, fallback: string): string => {
  const disp = response.headers.get('Content-Disposition') || '';
  const match = disp.match(/filename="?([^";]+)"?/i);
  return match?.[1] || fallback;
};

const handleBinaryDownload = async (
  response: Response,
  fallbackFilename: string,
  fallbackError: string,
  inline: boolean,
): Promise<{ filename: string }> => {
  if (!response.ok) {
    let body: unknown = null;
    try {
      body = await response.json();
    } catch {
      body = null;
    }
    throw new Error(extractApiErrorMessage(body, response, fallbackError));
  }

  const blob = await response.blob();
  const filename = extractFilename(response, fallbackFilename);
  const blobUrl = URL.createObjectURL(blob);

  if (inline) {
    window.open(blobUrl, '_blank', 'noopener,noreferrer');
    setTimeout(() => URL.revokeObjectURL(blobUrl), 60_000);
  } else {
    const link = document.createElement('a');
    link.href = blobUrl;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(blobUrl), 15_000);
  }

  return { filename };
};

export const nfeApi = {
  getNFeHealth: async (tenantId?: number): Promise<NFeHealthStatus> => {
    const res = await fetch(`${NFE_BASE}/health`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao verificar motor fiscal NF-e');
  },

  getNFeConfig: async (tenantId?: number): Promise<TenantFiscalConfig> => {
    const res = await fetch(`${NFE_BASE}/config`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao carregar configurações padrão da NF-e');
  },

  saveNFeConfig: async (
    payload: TenantFiscalConfigInput,
    tenantId?: number,
  ): Promise<TenantFiscalConfig> => {
    const res = await fetch(`${NFE_BASE}/config`, {
      method: 'PUT',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao salvar configurações padrão da NF-e');
  },

  lookupNFeCEP: async (cep: string, tenantId?: number): Promise<CEPLookupResult> => {
    const digits = cep.replace(/\D/g, '');
    const res = await fetch(`${NFE_BASE}/cep/${encodeURIComponent(digits)}`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao consultar CEP');
  },

  listNFeInvoices: async (
    tenantId?: number,
    filters?: ListNFeInvoicesFilters,
  ): Promise<FiscalInvoice[]> => {
    const params = new URLSearchParams();
    if (filters?.month && filters.month !== 'all') params.set('month', filters.month);
    if (filters?.status && filters.status !== 'all') params.set('status', filters.status);
    if (filters?.ambiente && filters.ambiente !== 'all') params.set('ambiente', filters.ambiente);
    if (filters?.q && filters.q.trim()) params.set('q', filters.q.trim());
    const qs = params.toString() ? `?${params.toString()}` : '';
    const res = await fetch(`${NFE_BASE}/invoices${qs}`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao listar notas fiscais emitidas');
  },

  cancelNFe: async (
    invoiceId: number,
    justificativa: string,
    tenantId?: number,
  ): Promise<FiscalInvoice> => {
    const res = await fetch(`${NFE_BASE}/invoices/${invoiceId}/cancel`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify({ justificativa }),
    });
    return readJsonResponse(res, 'Erro ao cancelar NF-e na SEFAZ');
  },

  downloadNFeCancelXML: async (
    invoiceId: number,
    chaveAcesso?: string,
    tenantId?: number,
  ): Promise<{ filename: string }> => {
    const res = await fetch(`${NFE_BASE}/invoices/${invoiceId}/cancel-xml`, {
      headers: getAdminHeaders(tenantId),
    });
    const fallback = chaveAcesso
      ? `${chaveAcesso}-canc-nfe.xml`
      : `nfe-${invoiceId}-cancelamento.xml`;
    return handleBinaryDownload(res, fallback, 'Erro ao baixar XML de cancelamento', false);
  },

  previewNFe: async (
    payload: EmitNFeInput,
    tenantId?: number,
  ): Promise<NFePreviewResponse> => {
    const res = await fetch(`${NFE_BASE}/preview`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao gerar pré-visualização da NF-e');
  },

  emitNFe: async (
    payload: EmitNFeInput,
    tenantId?: number,
  ): Promise<FiscalInvoice> => {
    const res = await fetch(`${NFE_BASE}/emit`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao emitir NF-e');
  },

  downloadNFeXML: async (
    invoiceId: number,
    chaveAcesso?: string,
    tenantId?: number,
  ): Promise<{ filename: string }> => {
    const res = await fetch(`${NFE_BASE}/invoices/${invoiceId}/xml`, {
      headers: getAdminHeaders(tenantId),
    });
    const fallback = chaveAcesso ? `${chaveAcesso}-nfe.xml` : `nfe-${invoiceId}.xml`;
    return handleBinaryDownload(res, fallback, 'Erro ao baixar XML da NF-e', false);
  },

  downloadNFePDF: async (
    invoiceId: number,
    options?: { inline?: boolean; chaveAcesso?: string },
    tenantId?: number,
  ): Promise<{ filename: string }> => {
    const inline = Boolean(options?.inline);
    const qs = inline ? '?inline=1' : '';
    const res = await fetch(`${NFE_BASE}/invoices/${invoiceId}/pdf${qs}`, {
      headers: getAdminHeaders(tenantId),
    });
    const fallback = options?.chaveAcesso
      ? `${options.chaveAcesso}-danfe.pdf`
      : `danfe-${invoiceId}.pdf`;
    return handleBinaryDownload(res, fallback, 'Erro ao obter PDF da DANFE', inline);
  },

  updateProductFiscal: async (
    productId: number,
    payload: ProductFiscalUpdateInput,
    tenantId?: number,
  ): Promise<Product> => {
    const res = await fetch(`${NFE_BASE}/products/${productId}/fiscal`, {
      method: 'PATCH',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao salvar pré-registro fiscal do produto');
  },

  applyProductFiscalDefaults: async (
    overwriteExisting: boolean,
    tenantId?: number,
  ): Promise<{ updated: number; total: number }> => {
    const res = await fetch(`${NFE_BASE}/products/apply-defaults`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify({ overwrite_existing: overwriteExisting }),
    });
    return readJsonResponse(res, 'Erro ao aplicar padrão fiscal nos produtos');
  },
};
