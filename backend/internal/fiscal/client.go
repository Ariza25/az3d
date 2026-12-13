package fiscal

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// UFCodes maps Brazilian state abbreviations to IBGE cUF numeric codes required by SEFAZ.
var UFCodes = map[string]int{
	"RO": 11, "AC": 12, "AM": 13, "RR": 14, "PA": 15, "AP": 16, "TO": 17,
	"MA": 21, "PI": 22, "CE": 23, "RN": 24, "PB": 25, "PE": 26, "AL": 27, "SE": 28, "BA": 29,
	"MG": 31, "ES": 32, "RJ": 33, "SP": 35,
	"PR": 41, "SC": 42, "RS": 43,
	"MS": 50, "MT": 51, "GO": 52, "DF": 53,
}

// Runner abstracts the PHP sped-nfe / sped-da CLI execution for easy testing.
type Runner interface {
	Health(ctx context.Context) (*HealthResult, error)
	Preview(ctx context.Context, req PreviewRequest) (*PreviewResult, error)
	Emit(ctx context.Context, req EmitRequest) (*EmitResult, error)
	Cancel(ctx context.Context, req CancelRequest) (*CancelResult, error)
	RenderDANFE(ctx context.Context, xmlAutorizado string, logoBase64 string) ([]byte, error)
}

// CLIClient invokes backend/fiscal/cli.php via php-cli using JSON over stdin/stdout.
type CLIClient struct {
	PHPBin  string
	CLIPath string
	Timeout time.Duration
}

func NewCLIClient(phpBin, cliPath string, timeout time.Duration) *CLIClient {
	if strings.TrimSpace(phpBin) == "" {
		phpBin = "php"
	}
	if strings.TrimSpace(cliPath) == "" {
		cliPath = "./fiscal/cli.php"
	}
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	return &CLIClient{
		PHPBin:  strings.TrimSpace(phpBin),
		CLIPath: strings.TrimSpace(cliPath),
		Timeout: timeout,
	}
}

type HealthResult struct {
	OK                bool     `json:"ok"`
	PHPVersion        string   `json:"php_version,omitempty"`
	VendorInstalled   bool     `json:"vendor_installed"`
	MissingExtensions []string `json:"missing_extensions,omitempty"`
	DetectedScheme    string   `json:"detected_scheme,omitempty"`
	AvailableSchemes  []string `json:"available_schemes,omitempty"`
	PHPBin            string   `json:"php_bin,omitempty"`
	CLIPath           string   `json:"cli_path,omitempty"`
	Error             string   `json:"error,omitempty"`
}

type SPEDConfig struct {
	Atualizacao string `json:"atualizacao"`
	TpAmb       int    `json:"tpAmb"`
	RazaoSocial string `json:"razaosocial"`
	SiglaUF     string `json:"siglaUF"`
	CNPJ        string `json:"cnpj"`
	Schemes     string `json:"schemes,omitempty"`
	Versao      string `json:"versao"`
}

type AddressPayload struct {
	Logradouro  string `json:"logradouro"`
	Numero      string `json:"numero"`
	Complemento string `json:"complemento,omitempty"`
	Bairro      string `json:"bairro"`
	CMun        string `json:"cmun"`
	Municipio   string `json:"municipio"`
	UF          string `json:"uf"`
	CEP         string `json:"cep"`
	Fone        string `json:"fone,omitempty"`
}

type EmitterPayload struct {
	RazaoSocial  string         `json:"razao_social"`
	NomeFantasia string         `json:"nome_fantasia,omitempty"`
	CNPJ         string         `json:"cnpj"`
	IE           string         `json:"ie"`
	Endereco     AddressPayload `json:"endereco"`
}

type RecipientPayload struct {
	Nome      string         `json:"nome"`
	CPFCNPJ   string         `json:"cpf_cnpj"`
	IndIEDest int            `json:"ind_ie_dest"`
	IE        string         `json:"ie,omitempty"`
	Email     string         `json:"email,omitempty"`
	Endereco  AddressPayload `json:"endereco"`
}

type ItemPayload struct {
	Codigo        string  `json:"codigo"`
	Descricao     string  `json:"descricao"`
	NCM           string  `json:"ncm"`
	CEST          string  `json:"cest,omitempty"`
	CFOP          string  `json:"cfop"`
	CSOSN         string  `json:"csosn"`
	Origem        int     `json:"origem"`
	EAN           string  `json:"ean,omitempty"`
	Unidade       string  `json:"unidade"`
	Quantidade    float64 `json:"quantidade"`
	ValorUnitario float64 `json:"valor_unitario"`
	Frete         float64 `json:"frete,omitempty"`
	Desconto      float64 `json:"desconto,omitempty"`
	PesoLiquidoKG float64 `json:"peso_liquido_kg,omitempty"`
	PesoBrutoKG   float64 `json:"peso_bruto_kg,omitempty"`
}

type PaymentPayload struct {
	Tipo            string  `json:"tipo"`
	IndPag          int     `json:"ind_pag"`
	Valor           float64 `json:"valor"`
	TpIntegra       int     `json:"tp_integra,omitempty"`
	DescricaoOutros string  `json:"descricao_outros,omitempty"`
}

type RespTecPayload struct {
	CNPJ    string `json:"cnpj"`
	Contato string `json:"contato"`
	Email   string `json:"email"`
	Fone    string `json:"fone"`
	IDCSRT  string `json:"id_csrt,omitempty"`
	CSRT    string `json:"csrt,omitempty"`
}

type NotaPayload struct {
	CUF          int              `json:"cuf"`
	NatOp        string           `json:"nat_op"`
	Serie        int              `json:"serie"`
	Numero       int64            `json:"numero"`
	DhEmi        string           `json:"dh_emi,omitempty"`
	IndFinal     int              `json:"ind_final"`
	IndPres      int              `json:"ind_pres"`
	IndIntermed  int              `json:"ind_intermed"`
	ModFrete     int              `json:"mod_frete"`
	InfCpl       string           `json:"inf_cpl,omitempty"`
	Emitente     EmitterPayload   `json:"emitente"`
	Destinatario RecipientPayload `json:"destinatario"`
	Itens        []ItemPayload    `json:"itens"`
	Pagamento    PaymentPayload   `json:"pagamento"`
	RespTec      *RespTecPayload  `json:"resp_tec,omitempty"`
}

type PreviewRequest struct {
	Config     SPEDConfig  `json:"config"`
	LogoBase64 string      `json:"logo_base64,omitempty"`
	Nota       NotaPayload `json:"nota"`
}

type PreviewResult struct {
	OK         bool   `json:"ok"`
	Chave      string `json:"chave"`
	XMLPreview string `json:"xml_preview"`
	PDFBase64  string `json:"pdf_base64"`
	Erro       string `json:"erro"`
}

type EmitRequest struct {
	Config        SPEDConfig  `json:"config"`
	CertPFXBase64 string      `json:"cert_pfx_base64"`
	CertPassword  string      `json:"cert_password"`
	IDLote        int64       `json:"id_lote"`
	GerarPDF      bool        `json:"gerar_pdf"`
	LogoBase64    string      `json:"logo_base64,omitempty"`
	Nota          NotaPayload `json:"nota"`
}

type EmitResult struct {
	OK            bool   `json:"ok"`
	CStat         string `json:"cstat"`
	Motivo        string `json:"motivo"`
	Chave         string `json:"chave"`
	Protocolo     string `json:"protocolo"`
	Scheme        string `json:"scheme,omitempty"`
	XMLAutorizado string `json:"xml_autorizado"`
	PDFBase64     string `json:"pdf_base64"`
	Erro          string `json:"erro"`
}

type CancelRequest struct {
	Config        SPEDConfig `json:"config"`
	CertPFXBase64 string     `json:"cert_pfx_base64"`
	CertPassword  string     `json:"cert_password"`
	Chave         string     `json:"chave"`
	Protocolo     string     `json:"protocolo"`
	Justificativa string     `json:"justificativa"`
}

type CancelResult struct {
	OK                    bool   `json:"ok"`
	CStat                 string `json:"cstat"`
	Motivo                string `json:"motivo"`
	ProtocoloCancelamento string `json:"protocolo_cancelamento"`
	XMLCancelamento       string `json:"xml_cancelamento"`
	Erro                  string `json:"erro"`
}

type danfeRequest struct {
	XMLAutorizado string `json:"xml_autorizado"`
	LogoBase64    string `json:"logo_base64,omitempty"`
}

type danfeResponse struct {
	OK        bool   `json:"ok"`
	PDFBase64 string `json:"pdf_base64"`
	Erro      string `json:"erro"`
}

// Health checks php-cli, installed extensions, and vendor/autoload.php.
func (c *CLIClient) Health(ctx context.Context) (*HealthResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, c.PHPBin, c.CLIPath, "health")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		res := &HealthResult{
			OK:      false,
			PHPBin:  c.PHPBin,
			CLIPath: c.CLIPath,
		}
		if errors.Is(err, exec.ErrNotFound) {
			res.Error = fmt.Sprintf("Binario '%s' nao encontrado no servidor. Rode via Docker Compose ou instale PHP 8.1+ com Composer.", c.PHPBin)
			return res, nil
		}
		res.Error = strings.TrimSpace(firstNonEmpty(stderr.String(), err.Error()))
		return res, nil
	}

	var res HealthResult
	if jsonErr := json.Unmarshal(stdout.Bytes(), &res); jsonErr != nil {
		return &HealthResult{
			OK:      false,
			PHPBin:  c.PHPBin,
			CLIPath: c.CLIPath,
			Error:   fmt.Sprintf("Resposta invalida do motor fiscal: %v", jsonErr),
		}, nil
	}
	res.PHPBin = c.PHPBin
	res.CLIPath = c.CLIPath
	if !res.VendorInstalled {
		res.Error = "Dependencias PHP fiscais nao instaladas (execute 'composer install' em backend/fiscal ou suba via Docker)."
	} else if len(res.MissingExtensions) > 0 {
		res.Error = fmt.Sprintf("Extensoes PHP ausentes: %s", strings.Join(res.MissingExtensions, ", "))
	}
	return &res, nil
}

// Preview builds the unsigned NF-e XML and renders a watermarked DANFE PDF without touching SEFAZ.
func (c *CLIClient) Preview(ctx context.Context, req PreviewRequest) (*PreviewResult, error) {
	rawOut, stderr, runErr := c.execJSON(ctx, "preview", req)

	var res PreviewResult
	if len(bytes.TrimSpace(rawOut)) > 0 {
		if err := json.Unmarshal(rawOut, &res); err == nil {
			if res.OK {
				return &res, nil
			}
			if res.Erro != "" {
				return &res, fmt.Errorf("%s", res.Erro)
			}
		}
	}

	if runErr != nil {
		if errors.Is(runErr, exec.ErrNotFound) {
			return nil, fmt.Errorf("motor fiscal PHP ('%s') nao encontrado no ambiente local", c.PHPBin)
		}
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return nil, fmt.Errorf("falha ao gerar pre-visualizacao: %w (%s)", runErr, detail)
		}
		return nil, fmt.Errorf("falha ao gerar pre-visualizacao: %w", runErr)
	}

	return nil, fmt.Errorf("resposta vazia ou invalida do motor fiscal na pre-visualizacao")
}

// Emit invokes cli.php emitir and parses the structured SEFAZ response.
// For SEFAZ rejections (structured JSON with ok=false and cstat), Emit returns the EmitResult with err=nil
// so the caller can persist the rejection audit record cleanly.
func (c *CLIClient) Emit(ctx context.Context, req EmitRequest) (*EmitResult, error) {
	rawOut, stderr, runErr := c.execJSON(ctx, "emitir", req)

	var res EmitResult
	if len(bytes.TrimSpace(rawOut)) > 0 {
		if err := json.Unmarshal(rawOut, &res); err == nil {
			if res.OK {
				return &res, nil
			}
			if res.CStat != "" {
				// Rejeicao estruturada pela SEFAZ
				return &res, nil
			}
			if res.Erro != "" {
				return &res, fmt.Errorf("%s", res.Erro)
			}
		}
	}

	if runErr != nil {
		if errors.Is(runErr, exec.ErrNotFound) {
			return nil, fmt.Errorf("motor fiscal PHP ('%s') nao encontrado no ambiente; execute via Docker ou instale PHP CLI + Composer em backend/fiscal", c.PHPBin)
		}
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return nil, fmt.Errorf("falha ao executar motor fiscal: %w (%s)", runErr, detail)
		}
		return nil, fmt.Errorf("falha ao executar motor fiscal: %w", runErr)
	}

	return nil, fmt.Errorf("resposta vazia ou invalida do motor fiscal")
}

// Cancel invokes cli.php cancelar to send an NF-e cancellation event (110111) to SEFAZ.
func (c *CLIClient) Cancel(ctx context.Context, req CancelRequest) (*CancelResult, error) {
	rawOut, stderr, runErr := c.execJSON(ctx, "cancelar", req)

	var res CancelResult
	if len(bytes.TrimSpace(rawOut)) > 0 {
		if err := json.Unmarshal(rawOut, &res); err == nil {
			if res.OK {
				return &res, nil
			}
			if res.CStat != "" {
				return &res, nil
			}
			if res.Erro != "" {
				return &res, fmt.Errorf("%s", res.Erro)
			}
		}
	}

	if runErr != nil {
		if errors.Is(runErr, exec.ErrNotFound) {
			return nil, fmt.Errorf("motor fiscal PHP ('%s') nao encontrado no ambiente; execute via Docker ou instale PHP CLI + Composer em backend/fiscal", c.PHPBin)
		}
		detail := strings.TrimSpace(stderr)
		if detail != "" {
			return nil, fmt.Errorf("falha ao executar cancelamento no motor fiscal: %w (%s)", runErr, detail)
		}
		return nil, fmt.Errorf("falha ao executar cancelamento no motor fiscal: %w", runErr)
	}

	return nil, fmt.Errorf("resposta vazia ou invalida do motor fiscal no cancelamento")
}

// RenderDANFE renders a DANFE PDF from an already authorized <nfeProc> XML.
func (c *CLIClient) RenderDANFE(ctx context.Context, xmlAutorizado string, logoBase64 string) ([]byte, error) {
	rawOut, stderr, runErr := c.execJSON(ctx, "danfe", danfeRequest{
		XMLAutorizado: xmlAutorizado,
		LogoBase64:    logoBase64,
	})

	var res danfeResponse
	if len(bytes.TrimSpace(rawOut)) > 0 {
		if err := json.Unmarshal(rawOut, &res); err == nil {
			if res.OK && res.PDFBase64 != "" {
				pdfBytes, decErr := base64.StdEncoding.DecodeString(res.PDFBase64)
				if decErr != nil {
					return nil, fmt.Errorf("decodificar PDF da DANFE: %w", decErr)
				}
				return pdfBytes, nil
			}
			if res.Erro != "" {
				return nil, fmt.Errorf("%s", res.Erro)
			}
		}
	}

	if runErr != nil {
		if errors.Is(runErr, exec.ErrNotFound) {
			return nil, fmt.Errorf("motor fiscal PHP ('%s') nao encontrado para gerar PDF da DANFE", c.PHPBin)
		}
		return nil, fmt.Errorf("falha ao gerar DANFE PDF: %w (%s)", runErr, strings.TrimSpace(stderr))
	}
	return nil, fmt.Errorf("nao foi possivel gerar o PDF da DANFE")
}

func (c *CLIClient) execJSON(ctx context.Context, action string, input any) ([]byte, string, error) {
	runCtx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	payload, err := json.Marshal(input)
	if err != nil {
		return nil, "", fmt.Errorf("serializar entrada do motor fiscal: %w", err)
	}

	cmd := exec.CommandContext(runCtx, c.PHPBin, c.CLIPath, action)
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	return stdout.Bytes(), stderr.String(), runErr
}

// CleanDigits keeps only ASCII digits 0-9.
func CleanDigits(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		if value[i] >= '0' && value[i] <= '9' {
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// UFToCUF converts a Brazilian UF (e.g. "SP") to its IBGE numeric code.
func UFToCUF(uf string) (int, bool) {
	code, ok := UFCodes[strings.ToUpper(strings.TrimSpace(uf))]
	return code, ok
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
