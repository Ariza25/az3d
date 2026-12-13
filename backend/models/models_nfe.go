package models

import (
	"time"
)

// TenantFiscalConfig stores per-tenant default MEI emitter details, default NF-e
// emission parameters, and the encrypted A1 certificate (.pfx) + password.
type TenantFiscalConfig struct {
	ID       uint    `gorm:"primaryKey" json:"id"`
	TenantID uint    `gorm:"not null;uniqueIndex" json:"tenant_id"`
	Tenant   *Tenant `gorm:"foreignKey:TenantID" json:"tenant,omitempty"`

	// Ambiente SEFAZ: 2 = Homologacao (padrao seguro), 1 = Producao
	Ambiente int `gorm:"default:2" json:"ambiente"`
	// CRT fixo em 4 para MEI (NT 2024.001)
	CRT int `gorm:"default:4" json:"crt"`

	// Dados do Emitente (pre-registrados padrao)
	RazaoSocial  string `gorm:"size:120" json:"razao_social"`
	NomeFantasia string `gorm:"size:120" json:"nome_fantasia"`
	CNPJ         string `gorm:"size:20" json:"cnpj"`
	IE           string `gorm:"size:30" json:"ie"`
	Fone         string `gorm:"size:20" json:"fone"`

	// Endereco do Emitente
	CEP         string `gorm:"size:12" json:"cep"`
	Logradouro  string `gorm:"size:120" json:"logradouro"`
	Numero      string `gorm:"size:30" json:"numero"`
	Complemento string `gorm:"size:80" json:"complemento"`
	Bairro      string `gorm:"size:80" json:"bairro"`
	CMun        string `gorm:"size:10" json:"cmun"`
	Municipio   string `gorm:"size:80" json:"municipio"`
	UF          string `gorm:"size:2" json:"uf"`

	// Padroes de Emissao NF-e (modelo 55)
	Serie                 int    `gorm:"default:5" json:"serie"`
	NextNFeNumber         int64  `gorm:"default:1" json:"next_nfe_number"`
	DefaultNatOp          string `gorm:"size:120;default:'VENDA DE MERCADORIA'" json:"default_nat_op"`
	DefaultNCM            string `gorm:"size:12;default:'39264000'" json:"default_ncm"`
	DefaultUnidade        string `gorm:"size:10;default:'UN'" json:"default_unidade"`
	DefaultCSOSN          string `gorm:"size:6;default:'400'" json:"default_csosn"`
	DefaultCFOPInterno    string `gorm:"size:6;default:'5102'" json:"default_cfop_interno"`
	DefaultCFOPInterestad string `gorm:"size:6;default:'6102'" json:"default_cfop_interestadual"`
	DefaultIndPres        int    `gorm:"default:2" json:"default_ind_pres"`
	DefaultIndIntermed    int    `gorm:"default:0" json:"default_ind_intermed"`
	DefaultModFrete       int    `gorm:"default:9" json:"default_mod_frete"`
	DefaultPaymentType    string `gorm:"size:4;default:'17'" json:"default_payment_type"`
	DefaultInfCpl         string `gorm:"type:text" json:"default_inf_cpl"`
	Schemes               string `gorm:"size:40" json:"schemes"`
	LogoBase64            string `gorm:"type:text" json:"logo_base64,omitempty"`
	RespTecCNPJ           string `gorm:"size:20" json:"resp_tec_cnpj,omitempty"`
	RespTecContato        string `gorm:"size:80" json:"resp_tec_contato,omitempty"`
	RespTecEmail          string `gorm:"size:120" json:"resp_tec_email,omitempty"`
	RespTecFone           string `gorm:"size:20" json:"resp_tec_fone,omitempty"`
	RespTecIDCSRT         string `gorm:"size:10" json:"resp_tec_id_csrt,omitempty"`
	EncryptedRespTecCSRT  string `gorm:"type:text" json:"-"`

	// Certificado A1 criptografado em repouso (nunca exposto em JSON)
	EncryptedCertificatePFX  string     `gorm:"type:text" json:"-"`
	EncryptedCertificatePass string     `gorm:"type:text" json:"-"`
	CertificateFilename      string     `gorm:"size:180" json:"certificate_filename,omitempty"`
	CertificateUpdatedAt     *time.Time `json:"certificate_updated_at,omitempty"`

	// Campos computados apenas para resposta da API
	HasCertificate bool `gorm:"-" json:"has_certificate"`
	HasLogo        bool `gorm:"-" json:"has_logo"`
	HasRespTecCSRT bool `gorm:"-" json:"has_resp_tec_csrt"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// FiscalInvoice records each emitted NF-e (modelo 55), including authorized XML (<nfeProc>)
// and cached DANFE PDF bytes (base64).
type FiscalInvoice struct {
	ID       uint    `gorm:"primaryKey" json:"id"`
	TenantID uint    `gorm:"not null;index" json:"tenant_id"`
	Tenant   *Tenant `gorm:"foreignKey:TenantID" json:"tenant,omitempty"`
	OrderID  *uint   `gorm:"index" json:"order_id,omitempty"`

	Ambiente         int     `gorm:"default:2" json:"ambiente"`
	Modelo           string  `gorm:"size:4;default:'55'" json:"modelo"`
	Serie            int     `gorm:"default:1" json:"serie"`
	Numero           int64   `gorm:"index" json:"numero"`
	NaturezaOperacao string  `gorm:"size:120" json:"natureza_operacao"`
	ChaveAcesso      string  `gorm:"size:60;index" json:"chave_acesso"`
	Protocolo        string  `gorm:"size:60" json:"protocolo"`
	Status           string  `gorm:"size:30;index" json:"status"` // authorized, cancelled, rejected, error
	CStat            string  `gorm:"size:10" json:"cstat"`
	Motivo           string  `gorm:"type:text" json:"motivo"`
	DestNome         string  `gorm:"size:160" json:"dest_nome"`
	DestCPFCNPJ      string  `gorm:"size:20" json:"dest_cpf_cnpj"`
	DestUF           string  `gorm:"size:2" json:"dest_uf"`
	ValorTotal       float64 `gorm:"default:0" json:"valor_total"`

	// Dados de cancelamento (evento 110111)
	CancelProtocolo     string     `gorm:"size:60" json:"cancel_protocolo,omitempty"`
	CancelJustificativa string     `gorm:"type:text" json:"cancel_justificativa,omitempty"`
	CancelledAt         *time.Time `json:"cancelled_at,omitempty"`

	// Snapshot sanitizado da requisicao e artefatos fiscais (omitidos na listagem)
	PayloadJSON    string `gorm:"type:text" json:"-"`
	AuthorizedXML  string `gorm:"type:text" json:"-"`
	DanfePDFBase64 string `gorm:"type:text" json:"-"`
	CancelEventXML string `gorm:"type:text" json:"-"`

	HasXML       bool `gorm:"-" json:"has_xml"`
	HasPDF       bool `gorm:"-" json:"has_pdf"`
	HasCancelXML bool `gorm:"-" json:"has_cancel_xml"`

	IssuedAt  *time.Time `json:"issued_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// TenantFiscalConfigInput is the request payload for PUT /api/admin/nfe/config.
type TenantFiscalConfigInput struct {
	Ambiente              int    `json:"ambiente"`
	RazaoSocial           string `json:"razao_social"`
	NomeFantasia          string `json:"nome_fantasia"`
	CNPJ                  string `json:"cnpj"`
	IE                    string `json:"ie"`
	Fone                  string `json:"fone"`
	CEP                   string `json:"cep"`
	Logradouro            string `json:"logradouro"`
	Numero                string `json:"numero"`
	Complemento           string `json:"complemento"`
	Bairro                string `json:"bairro"`
	CMun                  string `json:"cmun"`
	Municipio             string `json:"municipio"`
	UF                    string `json:"uf"`
	Serie                 int    `json:"serie"`
	NextNFeNumber         int64  `json:"next_nfe_number"`
	DefaultNatOp          string `json:"default_nat_op"`
	DefaultNCM            string `json:"default_ncm"`
	DefaultUnidade        string `json:"default_unidade"`
	DefaultCSOSN          string `json:"default_csosn"`
	DefaultCFOPInterno    string `json:"default_cfop_interno"`
	DefaultCFOPInterestad string `json:"default_cfop_interestadual"`
	DefaultIndPres        int    `json:"default_ind_pres"`
	DefaultIndIntermed    int    `json:"default_ind_intermed"`
	DefaultModFrete       int    `json:"default_mod_frete"`
	DefaultPaymentType    string `json:"default_payment_type"`
	DefaultInfCpl         string `json:"default_inf_cpl"`
	Schemes               string `json:"schemes"`
	LogoBase64            string `json:"logo_base64"`
	ClearLogo             bool   `json:"clear_logo"`
	RespTecCNPJ           string `json:"resp_tec_cnpj"`
	RespTecContato        string `json:"resp_tec_contato"`
	RespTecEmail          string `json:"resp_tec_email"`
	RespTecFone           string `json:"resp_tec_fone"`
	RespTecIDCSRT         string `json:"resp_tec_id_csrt"`
	RespTecCSRT           string `json:"resp_tec_csrt"`

	// Upload opcional de Certificado A1 (.pfx/.p12) em base64 + senha
	CertificatePFXBase64 string `json:"certificate_pfx_base64"`
	CertificatePassword  string `json:"certificate_password"`
	CertificateFilename  string `json:"certificate_filename"`
}

// EmitNFeInput is the request payload for POST /api/admin/nfe/emit.
type EmitNFeInput struct {
	OrderID      *uint               `json:"order_id,omitempty"`
	Serie        int                 `json:"serie,omitempty"`
	Numero       int64               `json:"numero,omitempty"`
	NatOp        string              `json:"nat_op,omitempty"`
	IndFinal     *int                `json:"ind_final,omitempty"`
	IndPres      *int                `json:"ind_pres,omitempty"`
	IndIntermed  *int                `json:"ind_intermed,omitempty"`
	ModFrete     *int                `json:"mod_frete,omitempty"`
	InfCpl       string              `json:"inf_cpl,omitempty"`
	GerarPDF     *bool               `json:"gerar_pdf,omitempty"`
	Destinatario EmitNFeDestinatario `json:"destinatario" binding:"required"`
	Itens        []EmitNFeItem       `json:"itens" binding:"required,min=1"`
	Pagamento    EmitNFePagamento    `json:"pagamento"`
}

type EmitNFeDestinatario struct {
	Nome      string          `json:"nome" binding:"required"`
	CPFCNPJ   string          `json:"cpf_cnpj" binding:"required"`
	IndIEDest int             `json:"ind_ie_dest"`
	IE        string          `json:"ie,omitempty"`
	Email     string          `json:"email,omitempty"`
	Endereco  EmitNFeEndereco `json:"endereco" binding:"required"`
}

type EmitNFeEndereco struct {
	CEP         string `json:"cep" binding:"required"`
	Logradouro  string `json:"logradouro" binding:"required"`
	Numero      string `json:"numero" binding:"required"`
	Complemento string `json:"complemento,omitempty"`
	Bairro      string `json:"bairro" binding:"required"`
	CMun        string `json:"cmun" binding:"required"`
	Municipio   string `json:"municipio" binding:"required"`
	UF          string `json:"uf" binding:"required"`
	Fone        string `json:"fone,omitempty"`
}

type EmitNFeItem struct {
	Codigo        string  `json:"codigo"`
	Descricao     string  `json:"descricao" binding:"required"`
	NCM           string  `json:"ncm"`
	CEST          string  `json:"cest,omitempty"`
	CFOP          string  `json:"cfop"`
	CSOSN         string  `json:"csosn"`
	Origem        int     `json:"origem"`
	EAN           string  `json:"ean,omitempty"`
	Unidade       string  `json:"unidade"`
	Quantidade    float64 `json:"quantidade" binding:"required,gt=0"`
	ValorUnitario float64 `json:"valor_unitario" binding:"required,gt=0"`
	Frete         float64 `json:"frete"`
	Desconto      float64 `json:"desconto"`
	PesoLiquidoKG float64 `json:"peso_liquido_kg"`
	PesoBrutoKG   float64 `json:"peso_bruto_kg"`
}

// ProductFiscalUpdateInput updates per-product NF-e pre-registration metadata.
type ProductFiscalUpdateInput struct {
	SKU                 *string  `json:"sku,omitempty"`
	FiscalTitle         *string  `json:"fiscal_title,omitempty"`
	FiscalEAN           *string  `json:"fiscal_ean,omitempty"`
	FiscalNCM           *string  `json:"fiscal_ncm,omitempty"`
	FiscalCEST          *string  `json:"fiscal_cest,omitempty"`
	FiscalUnit          *string  `json:"fiscal_unit,omitempty"`
	FiscalOrigin        *int     `json:"fiscal_origin,omitempty"`
	FiscalCSOSN         *string  `json:"fiscal_csosn,omitempty"`
	FiscalNetWeightKG   *float64 `json:"fiscal_net_weight_kg,omitempty"`
	FiscalGrossWeightKG *float64 `json:"fiscal_gross_weight_kg,omitempty"`
}

// CancelNFeInput is the payload for POST /api/admin/nfe/invoices/:id/cancel.
type CancelNFeInput struct {
	Justificativa string `json:"justificativa" binding:"required"`
}

type EmitNFePagamento struct {
	Tipo            string  `json:"tipo"`
	IndPag          int     `json:"ind_pag"`
	Valor           float64 `json:"valor"`
	TpIntegra       int     `json:"tp_integra"`
	DescricaoOutros string  `json:"descricao_outros,omitempty"`
}
