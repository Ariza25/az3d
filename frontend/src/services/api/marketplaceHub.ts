import {
  HubImportRawJSONRequest,
  HubImportReferenceRequest,
  HubListingTemplate,
  HubMarketplaceID,
  HubMarketplaceInfo,
  HubPreparedListing,
  HubPublishLog,
  HubPublishProductRequest,
  HubPublishResult,
  HubStoreMetricsReport,
  HubValidationResult,
  ShopeeAutoBoostConfig,
  ShopeeAutoBoostResult,
  ShopeeAutoBoostStatusResponse,
} from '../../types';
import {
  API_BASE_URL,
  extractApiErrorMessage,
  getAdminHeaders,
  getUploadHeaders,
  readJsonResponse,
} from './client';

const HUB_BASE = `${API_BASE_URL}/admin/marketplace-hub`;

const extractFilename = (response: Response, fallback: string): string => {
  const disp = response.headers.get('Content-Disposition') || '';
  const match = disp.match(/filename="?([^";]+)"?/i);
  return match?.[1] || fallback;
};

const handlePdfResponse = async (
  response: Response,
  fallbackName: string,
  inline: boolean,
): Promise<{ filename: string }> => {
  if (!response.ok) {
    let body: unknown = null;
    try {
      body = await response.json();
    } catch {
      body = null;
    }
    throw new Error(extractApiErrorMessage(body, response, 'Erro ao gerar relatório PDF'));
  }

  const blob = await response.blob();
  const filename = extractFilename(response, fallbackName);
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

export const marketplaceHubApi = {
  getHubStatus: async (tenantId?: number): Promise<{ marketplaces: HubMarketplaceInfo[] }> => {
    const res = await fetch(`${HUB_BASE}/status`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao carregar status do hub de marketplaces');
  },

  // --- Templates ---
  listHubTemplates: async (
    marketplace?: HubMarketplaceID,
    tenantId?: number,
  ): Promise<{ count: number; templates: HubListingTemplate[] }> => {
    const params = new URLSearchParams();
    if (marketplace) params.set('marketplace', marketplace);
    const qs = params.toString() ? `?${params.toString()}` : '';
    const res = await fetch(`${HUB_BASE}/templates${qs}`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao carregar moldes de anúncios');
  },

  importHubTemplateByReference: async (
    payload: HubImportReferenceRequest,
    tenantId?: number,
  ): Promise<HubListingTemplate> => {
    const res = await fetch(`${HUB_BASE}/templates/import/reference`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao importar molde a partir da URL/ID');
  },

  importHubTemplateByJSON: async (
    payload: HubImportRawJSONRequest,
    tenantId?: number,
  ): Promise<HubListingTemplate> => {
    const res = await fetch(`${HUB_BASE}/templates/import/json`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao importar molde via JSON');
  },

  deleteHubTemplate: async (id: string, tenantId?: number): Promise<{ deleted: boolean; id: string }> => {
    const res = await fetch(`${HUB_BASE}/templates/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao excluir molde');
  },

  // --- Listings Preview / Validate / Publish / History ---
  previewHubListing: async (
    payload: HubPublishProductRequest,
    tenantId?: number,
  ): Promise<HubPreparedListing> => {
    const res = await fetch(`${HUB_BASE}/listings/preview`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao gerar preview e validar compliance');
  },

  validateHubListing: async (
    payload: HubPublishProductRequest,
    tenantId?: number,
  ): Promise<HubValidationResult> => {
    const res = await fetch(`${HUB_BASE}/listings/validate`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    const raw = await res.text();
    let parsed: any = null;
    try {
      parsed = raw ? JSON.parse(raw) : null;
    } catch {
      parsed = null;
    }
    // Validate returns 422 with structured ValidationResult when compliance or remote validation rejects.
    if (res.status === 422 && parsed && typeof parsed === 'object' && 'compliance' in parsed) {
      return parsed as HubValidationResult;
    }
    if (!res.ok) {
      throw new Error(extractApiErrorMessage(parsed, res, 'Erro na validação remota do anúncio'));
    }
    return parsed as HubValidationResult;
  },

  publishHubListing: async (
    payload: HubPublishProductRequest,
    tenantId?: number,
  ): Promise<HubPublishResult> => {
    const res = await fetch(`${HUB_BASE}/listings/publish`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao publicar anúncio no marketplace');
  },

  listHubPublishHistory: async (
    marketplace?: HubMarketplaceID,
    limit = 50,
    tenantId?: number,
  ): Promise<{ count: number; logs: HubPublishLog[] }> => {
    const params = new URLSearchParams();
    if (marketplace) params.set('marketplace', marketplace);
    params.set('limit', String(limit));
    const res = await fetch(`${HUB_BASE}/listings/history?${params.toString()}`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao carregar histórico de publicações');
  },

  // --- Helpers ---
  parseHubUrl: async (
    marketplace: HubMarketplaceID,
    reference: string,
    tenantId?: number,
  ): Promise<Record<string, any>> => {
    const res = await fetch(`${HUB_BASE}/${marketplace}/parse-url`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify({ reference }),
    });
    return readJsonResponse(res, 'Erro ao interpretar URL/ID do marketplace');
  },

  getHubMLCategoryAttributes: async (
    categoryId: string,
    requiredOnly = true,
    tenantId?: number,
  ): Promise<{ category_id: string; count: number; attributes: Array<Record<string, any>> }> => {
    const res = await fetch(
      `${HUB_BASE}/mercadolivre/categories/${encodeURIComponent(categoryId)}/attributes?required_only=${requiredOnly}`,
      { headers: getAdminHeaders(tenantId) },
    );
    return readJsonResponse(res, 'Erro ao consultar atributos da categoria no Mercado Livre');
  },

  uploadHubPicture: async (
    marketplace: 'mercadolivre' | 'shopee' | 'amazon',
    file: File,
    tenantId?: number,
  ): Promise<Record<string, any>> => {
    const form = new FormData();
    form.append('file', file);
    const res = await fetch(`${HUB_BASE}/${marketplace}/pictures/upload`, {
      method: 'POST',
      headers: getUploadHeaders(tenantId),
      body: form,
    });
    return readJsonResponse(res, 'Erro ao enviar imagem para o marketplace');
  },

  getHubAmazonProductTypeDefinition: async (productType: string, tenantId?: number): Promise<any> => {
    const res = await fetch(`${HUB_BASE}/amazon/product-types/${encodeURIComponent(productType)}`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao consultar atributos do productType na Amazon');
  },

  getHubShopeeLogistics: async (tenantId?: number): Promise<any> => {
    const res = await fetch(`${HUB_BASE}/shopee/logistics`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao carregar logística da Shopee');
  },

  getHubShopeeCategoryAttributes: async (
    categoryId: string,
    language = 'pt-BR',
    tenantId?: number,
  ): Promise<any> => {
    const params = new URLSearchParams({ language });
    const res = await fetch(
      `${HUB_BASE}/shopee/categories/${encodeURIComponent(categoryId)}/attributes?${params.toString()}`,
      { headers: getAdminHeaders(tenantId) },
    );
    return readJsonResponse(res, 'Erro ao consultar atributos da categoria na Shopee');
  },

  getHubShopeeItemModels: async (itemId: string, tenantId?: number): Promise<any> => {
    const res = await fetch(`${HUB_BASE}/shopee/items/${encodeURIComponent(itemId)}/models`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao consultar variações do anúncio na Shopee');
  },

  // --- Store Diagnostics & Executive PDF Reports ---
  getHubStoreMetrics: async (
    marketplace: 'mercadolivre' | 'shopee' | 'amazon',
    days = 30,
    maxItems = 50,
    tenantId?: number,
    dateRange?: { dateFrom?: string; dateTo?: string },
  ): Promise<HubStoreMetricsReport> => {
    const params = new URLSearchParams({ days: String(days), max_items: String(maxItems) });
    if (dateRange?.dateFrom) params.set('date_from', dateRange.dateFrom);
    if (dateRange?.dateTo) params.set('date_to', dateRange.dateTo);
    const res = await fetch(`${HUB_BASE}/${marketplace}/metrics/overview?${params.toString()}`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao coletar métricas da loja');
  },

  downloadHubStoreMetricsPDF: async (
    marketplace: 'mercadolivre' | 'shopee' | 'amazon',
    days = 30,
    maxItems = 50,
    inline = false,
    tenantId?: number,
    dateRange?: { dateFrom?: string; dateTo?: string },
  ): Promise<{ filename: string }> => {
    const params = new URLSearchParams({
      days: String(days),
      max_items: String(maxItems),
      inline: inline ? 'true' : 'false',
    });
    if (dateRange?.dateFrom) params.set('date_from', dateRange.dateFrom);
    if (dateRange?.dateTo) params.set('date_to', dateRange.dateTo);
    const res = await fetch(`${HUB_BASE}/${marketplace}/metrics/report.pdf?${params.toString()}`, {
      headers: getAdminHeaders(tenantId),
    });
    return handlePdfResponse(res, `relatorio-${marketplace}.pdf`, inline);
  },

  renderHubStoreMetricsPDFFromSnapshot: async (
    marketplace: 'mercadolivre' | 'shopee' | 'amazon' | 'all',
    report: HubStoreMetricsReport,
    inline = false,
    tenantId?: number,
  ): Promise<{ filename: string }> => {
    const res = await fetch(
      `${HUB_BASE}/${marketplace}/metrics/report.pdf?inline=${inline ? 'true' : 'false'}`,
      {
        method: 'POST',
        headers: getAdminHeaders(tenantId),
        body: JSON.stringify(report),
      },
    );
    const fallbackName = marketplace === 'all' ? 'relatorio-consolidado.pdf' : `relatorio-${marketplace}.pdf`;
    return handlePdfResponse(res, fallbackName, inline);
  },

  // --- Shopee Official Auto-Boost (v2.product.boost_item / get_boosted_list) ---
  getShopeeAutoBoostStatus: async (tenantId?: number): Promise<ShopeeAutoBoostStatusResponse> => {
    const res = await fetch(`${HUB_BASE}/shopee/boost`, {
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao consultar status de Auto-Boost da Shopee');
  },

  updateShopeeAutoBoostConfig: async (
    payload: {
      enabled?: boolean;
      mode?: 'top_sales' | 'manual';
      max_items?: number;
      pinned_item_ids?: number[];
    },
    tenantId?: number,
  ): Promise<{ config: ShopeeAutoBoostConfig; message: string }> => {
    const res = await fetch(`${HUB_BASE}/shopee/boost/config`, {
      method: 'PATCH',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    return readJsonResponse(res, 'Erro ao salvar configuração de Auto-Boost da Shopee');
  },

  runShopeeAutoBoostNow: async (
    tenantId?: number,
  ): Promise<{ config: ShopeeAutoBoostConfig; result: ShopeeAutoBoostResult }> => {
    const res = await fetch(`${HUB_BASE}/shopee/boost/run`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
    });
    return readJsonResponse(res, 'Erro ao impulsionar anúncios na Shopee');
  },
};
