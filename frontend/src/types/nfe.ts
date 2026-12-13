export interface NFeHealthStatus {
  ok: boolean;
  php_version?: string;
  vendor_installed?: boolean;
  missing_extensions?: string[];
  detected_scheme?: string;
  available_schemes?: string[];
  php_bin?: string;
  cli_path?: string;
  error?: string;
  encryption_configured: boolean;
}

export interface TenantFiscalConfig {
  id?: number;
  tenant_id?: number;
  ambiente: 1 | 2;
  crt: number;
  razao_social: string;
  nome_fantasia: string;
  cnpj: string;
  ie: string;
  fone: string;
  cep: string;
  logradouro: string;
  numero: string;
  complemento: string;
  bairro: string;
  cmun: string;
  municipio: string;
  uf: string;
  serie: number;
  next_nfe_number: number;
  default_nat_op: string;
  default_ncm: string;
  default_unidade: string;
  default_csosn: string;
  default_cfop_interno: string;
  default_cfop_interestadual: string;
  default_ind_pres: number;
  default_ind_intermed: number;
  default_mod_frete: number;
  default_payment_type: string;
  default_inf_cpl: string;
  schemes: string;
  logo_base64?: string;
  resp_tec_cnpj?: string;
  resp_tec_contato?: string;
  resp_tec_email?: string;
  resp_tec_fone?: string;
  resp_tec_id_csrt?: string;
  certificate_filename?: string;
  certificate_updated_at?: string;
  has_certificate: boolean;
  has_logo: boolean;
  has_resp_tec_csrt?: boolean;
}

export interface TenantFiscalConfigInput
  extends Omit<
    TenantFiscalConfig,
    'id' | 'tenant_id' | 'crt' | 'has_certificate' | 'has_logo' | 'has_resp_tec_csrt' | 'certificate_updated_at'
  > {
  clear_logo?: boolean;
  resp_tec_csrt?: string;
  certificate_pfx_base64?: string;
  certificate_password?: string;
  certificate_filename?: string;
}

export interface NFeAddress {
  cep: string;
  logradouro: string;
  numero: string;
  complemento?: string;
  bairro: string;
  cmun: string;
  municipio: string;
  uf: string;
  fone?: string;
}

export interface NFeRecipient {
  nome: string;
  cpf_cnpj: string;
  ind_ie_dest: number;
  ie?: string;
  email?: string;
  endereco: NFeAddress;
}

export interface NFeItemInput {
  codigo: string;
  descricao: string;
  ncm: string;
  cest?: string;
  cfop: string;
  csosn: string;
  origem: number;
  ean?: string;
  unidade: string;
  quantidade: number;
  valor_unitario: number;
  frete: number;
  desconto: number;
  peso_liquido_kg?: number;
  peso_bruto_kg?: number;
}

export interface ProductFiscalUpdateInput {
  sku?: string;
  fiscal_title?: string;
  fiscal_ean?: string;
  fiscal_ncm?: string;
  fiscal_cest?: string;
  fiscal_unit?: string;
  fiscal_origin?: number;
  fiscal_csosn?: string;
  fiscal_net_weight_kg?: number;
  fiscal_gross_weight_kg?: number;
}

export interface NFePaymentInput {
  tipo: string;
  ind_pag: number;
  valor: number;
  tp_integra: number;
  descricao_outros?: string;
}

export interface EmitNFeInput {
  order_id?: number;
  serie?: number;
  numero?: number;
  nat_op?: string;
  ind_final?: number;
  ind_pres?: number;
  ind_intermed?: number;
  mod_frete?: number;
  inf_cpl?: string;
  gerar_pdf?: boolean;
  destinatario: NFeRecipient;
  itens: NFeItemInput[];
  pagamento: NFePaymentInput;
}

export interface FiscalInvoice {
  id: number;
  tenant_id: number;
  order_id?: number;
  ambiente: number;
  modelo: string;
  serie: number;
  numero: number;
  natureza_operacao: string;
  chave_acesso: string;
  protocolo: string;
  status: 'authorized' | 'cancelled' | 'rejected' | 'error' | string;
  cstat: string;
  motivo: string;
  dest_nome: string;
  dest_cpf_cnpj: string;
  dest_uf: string;
  valor_total: number;
  cancel_protocolo?: string;
  cancel_justificativa?: string;
  cancelled_at?: string;
  has_xml: boolean;
  has_pdf: boolean;
  has_cancel_xml?: boolean;
  issued_at?: string;
  created_at: string;
  updated_at: string;
}

export interface ListNFeInvoicesFilters {
  month?: string; // "YYYY-MM" ou "all"
  status?: string;
  ambiente?: string;
  q?: string;
}

export interface CEPLookupResult {
  cep: string;
  logradouro: string;
  complemento: string;
  bairro: string;
  municipio: string;
  uf: string;
  cmun: string;
}

export interface NFePreviewNota {
  cuf: number;
  nat_op: string;
  serie: number;
  numero: number;
  ind_final: number;
  ind_pres: number;
  ind_intermed: number;
  mod_frete: number;
  inf_cpl?: string;
  emitente: {
    razao_social: string;
    nome_fantasia?: string;
    cnpj: string;
    ie: string;
    endereco: NFeAddress;
  };
  destinatario: NFeRecipient;
  itens: NFeItemInput[];
  pagamento: NFePaymentInput;
}

export interface NFePreviewResponse {
  ambiente: 1 | 2;
  crt: number;
  serie: number;
  numero: number;
  valor_produtos: number;
  valor_frete: number;
  valor_desconto: number;
  valor_total: number;
  peso_liquido_kg: number;
  peso_bruto_kg: number;
  nota: NFePreviewNota;
  warnings: string[];
  can_emit: boolean;
  engine_rendered: boolean;
  engine_note?: string;
  chave_preview?: string;
  xml_preview?: string;
  pdf_base64?: string;
}
