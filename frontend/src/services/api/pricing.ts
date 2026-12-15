import {
  PrintingPricingInput,
  PricingCalculationResponse,
  ProductPricingSnapshot,
  TenantFixedCost,
  MarketplaceListingPricingLookup,
  MarketplaceListingPricingPayload,
  MarketplaceListingPricingResponse,
} from '../../types';
import { API_BASE_URL, getAdminHeaders } from './client';

export const pricingApi = {
  calculatePricing: async (input: PrintingPricingInput, tenantId?: number): Promise<PricingCalculationResponse> => {
    const res = await fetch(`${API_BASE_URL}/admin/pricing/calculate`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(input),
    });

    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Erro ao calcular precificacao');
    return data;
  },

  getMarketplaceListingPricing: async (
    provider: 'mercadolivre' | 'shopee' | 'amazon',
    externalItemId: string,
    sellerSku?: string,
    tenantId?: number
  ): Promise<MarketplaceListingPricingLookup> => {
    const params = new URLSearchParams({
      provider,
      external_item_id: externalItemId,
    });
    if (sellerSku) params.append('seller_sku', sellerSku);
    const res = await fetch(`${API_BASE_URL}/admin/pricing/marketplace-listing?${params.toString()}`, {
      headers: getAdminHeaders(tenantId),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Erro ao carregar custo do anúncio');
    return data;
  },

  applyMarketplaceListingPricing: async (
    payload: MarketplaceListingPricingPayload,
    tenantId?: number
  ): Promise<MarketplaceListingPricingResponse> => {
    const res = await fetch(`${API_BASE_URL}/admin/pricing/marketplace-listing`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Erro ao vincular custo .3mf ao anúncio');
    return data;
  },

  getProductPricingSnapshots: async (productId: number, tenantId?: number): Promise<ProductPricingSnapshot[]> => {
    const res = await fetch(`${API_BASE_URL}/admin/products/${productId}/pricing/snapshots`, {
      headers: getAdminHeaders(tenantId),
    });
    if (!res.ok) throw new Error('Erro ao carregar historico de precificacao');
    return res.json();
  },

  getFixedCosts: async (tenantId?: number): Promise<TenantFixedCost[]> => {
    const res = await fetch(`${API_BASE_URL}/admin/pricing/fixed-costs`, {
      headers: getAdminHeaders(tenantId),
    });
    if (!res.ok) throw new Error('Erro ao carregar custos fixos');
    return res.json();
  },

  saveFixedCost: async (data: Omit<TenantFixedCost, 'id' | 'tenant_id'>, tenantId?: number): Promise<TenantFixedCost> => {
    const res = await fetch(`${API_BASE_URL}/admin/pricing/fixed-costs`, {
      method: 'POST',
      headers: getAdminHeaders(tenantId),
      body: JSON.stringify(data),
    });
    const body = await res.json();
    if (!res.ok) throw new Error(body.error || 'Erro ao salvar custo fixo');
    return body;
  },

  deleteFixedCost: async (id: number, tenantId?: number): Promise<void> => {
    const res = await fetch(`${API_BASE_URL}/admin/pricing/fixed-costs/${id}`, {
      method: 'DELETE',
      headers: getAdminHeaders(tenantId),
    });
    if (!res.ok) throw new Error('Erro ao remover custo fixo');
  },
};
