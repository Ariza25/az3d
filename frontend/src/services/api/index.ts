export * from './client';
export * from './auth';
export * from './tenants';
export * from './products';
export * from './pricing';
export * from './orders';
export * from './shipping';
export * from './marketplace';
export * from './marketplaceHub';
export * from './filaments';
export * from './chat';
export * from './nfe';

import { authApi } from './auth';
import { tenantsApi } from './tenants';
import { productsApi } from './products';
import { pricingApi } from './pricing';
import { ordersApi } from './orders';
import { shippingApi } from './shipping';
import { marketplaceApi } from './marketplace';
import { marketplaceHubApi } from './marketplaceHub';
import { filamentsApi } from './filaments';
import { chatApi } from './chat';
import { nfeApi } from './nfe';

export const api = {
  ...authApi,
  ...tenantsApi,
  ...productsApi,
  ...pricingApi,
  ...ordersApi,
  ...shippingApi,
  ...marketplaceApi,
  ...marketplaceHubApi,
  ...filamentsApi,
  ...chatApi,
  ...nfeApi,
};

export default api;
