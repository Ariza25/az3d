package handlers

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"az3d-backend/config"
	"az3d-backend/database"
	"az3d-backend/internal/fiscal"
	"az3d-backend/models"
	"az3d-backend/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	defaultMEIInfCpl  = "DOCUMENTO EMITIDO POR MEI OPTANTE PELO SIMPLES NACIONAL. NAO GERA DIREITO A CREDITO FISCAL DE ICMS/IPI."
	maxPFXDecodedSize = 1 * 1024 * 1024 // 1 MB
	maxLogoSize       = 512 * 1024      // 512 KB
)

type NFeHandler struct {
	cfg        *config.Config
	runner     fiscal.Runner
	cepBaseURL string
	httpClient *http.Client
	emitMu     sync.Mutex
}

func NewNFeHandler(cfg *config.Config) *NFeHandler {
	timeout := time.Duration(cfg.NFeExecTimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	return &NFeHandler{
		cfg:        cfg,
		runner:     fiscal.NewCLIClient(cfg.NFePHPBin, cfg.NFeCLIPath, timeout),
		cepBaseURL: "https://viacep.com.br/ws",
		httpClient: &http.Client{Timeout: 6 * time.Second},
	}
}

func NewNFeHandlerWithRunner(cfg *config.Config, runner fiscal.Runner) *NFeHandler {
	h := NewNFeHandler(cfg)
	if runner != nil {
		h.runner = runner
	}
	return h
}

func defaultFiscalConfig(tenantID uint) models.TenantFiscalConfig {
	return models.TenantFiscalConfig{
		TenantID:              tenantID,
		Ambiente:              2, // Homologacao por padrao seguro
		CRT:                   4, // MEI Simples Nacional (NT 2024.001)
		RazaoSocial:           "55.742.577 MATHEUS JOSE SANCHES ARIZA",
		NomeFantasia:          "AZ3D",
		CNPJ:                  "55742577000160",
		IE:                    "9125369712",
		CEP:                   "86303096",
		Logradouro:            "Rua Rubi",
		Numero:                "377",
		Bairro:                "Setor 04",
		CMun:                  "4106407",
		Municipio:             "Cornélio Procópio",
		UF:                    "PR",
		Serie:                 5, // Serie 5 (series 1 e 2 reservadas)
		NextNFeNumber:         1,
		DefaultNatOp:          "VENDA DE MERCADORIA",
		DefaultNCM:            "39264000", // Estatuetas e objetos de ornamentacao de plastico
		DefaultUnidade:        "UN",
		DefaultCSOSN:          "400", // Nao tributada pelo Simples Nacional (padrao MEI informado)
		DefaultCFOPInterno:    "5102",
		DefaultCFOPInterestad: "6102",
		DefaultIndPres:        2, // Internet
		DefaultIndIntermed:    0, // Venda direta
		DefaultModFrete:       9, // Sem frete
		DefaultPaymentType:    "17",
		DefaultInfCpl:         defaultMEIInfCpl,
		RespTecCNPJ:           "55742577000160",
		RespTecContato:        "MATHEUS JOSE SANCHES ARIZA",
	}
}

func hydrateFiscalConfigFlags(cfg *models.TenantFiscalConfig) {
	cfg.CRT = 4
	cfg.HasCertificate = strings.TrimSpace(cfg.EncryptedCertificatePFX) != "" &&
		strings.TrimSpace(cfg.EncryptedCertificatePass) != ""
	cfg.HasLogo = strings.TrimSpace(cfg.LogoBase64) != ""
	cfg.HasRespTecCSRT = strings.TrimSpace(cfg.EncryptedRespTecCSRT) != ""
}

// GetHealth checks whether php-cli and sped-nfe/sped-da dependencies are ready.
func (h *NFeHandler) GetHealth(c *gin.Context) {
	res, err := h.runner.Health(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"ok":                    false,
			"error":                 err.Error(),
			"encryption_configured": len(strings.TrimSpace(h.cfg.CredentialEncryptionKey)) >= 32,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":                    res.OK,
		"php_version":           res.PHPVersion,
		"vendor_installed":      res.VendorInstalled,
		"missing_extensions":    res.MissingExtensions,
		"detected_scheme":       res.DetectedScheme,
		"available_schemes":     res.AvailableSchemes,
		"php_bin":               res.PHPBin,
		"cli_path":              res.CLIPath,
		"error":                 res.Error,
		"encryption_configured": len(strings.TrimSpace(h.cfg.CredentialEncryptionKey)) >= 32,
	})
}

// GetConfig returns the tenant's saved MEI emitter defaults without exposing secrets.
func (h *NFeHandler) GetConfig(c *gin.Context) {
	tenantID := getTenantID(c)

	var cfg models.TenantFiscalConfig
	err := database.DB.Where("tenant_id = ?", tenantID).First(&cfg).Error
	if err == gorm.ErrRecordNotFound {
		cfg = defaultFiscalConfig(tenantID)
		c.JSON(http.StatusOK, cfg)
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuracoes fiscais"})
		return
	}

	hydrateFiscalConfigFlags(&cfg)
	c.JSON(http.StatusOK, cfg)
}

// SaveConfig creates or updates the tenant's default MEI settings and optional A1 certificate.
func (h *NFeHandler) SaveConfig(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.TenantFiscalConfigInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados de configuracao fiscal invalidos: " + err.Error()})
		return
	}

	var cfg models.TenantFiscalConfig
	err := database.DB.Where("tenant_id = ?", tenantID).First(&cfg).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao consultar configuracao fiscal"})
		return
	}
	if err == gorm.ErrRecordNotFound {
		cfg = defaultFiscalConfig(tenantID)
	}

	if input.Ambiente == 1 || input.Ambiente == 2 {
		cfg.Ambiente = input.Ambiente
	}
	cfg.CRT = 4 // MEI Simples Nacional fixo

	uf := strings.ToUpper(strings.TrimSpace(input.UF))
	if uf != "" {
		if _, ok := fiscal.UFToCUF(uf); !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "UF do emitente invalida: " + uf})
			return
		}
		cfg.UF = uf
	}

	cnpj := fiscal.CleanDigits(input.CNPJ)
	if cnpj != "" && len(cnpj) != 14 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CNPJ do emitente deve conter 14 digitos"})
		return
	}

	cep := fiscal.CleanDigits(input.CEP)
	if cep != "" && len(cep) != 8 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "CEP do emitente deve conter 8 digitos"})
		return
	}

	cmun := fiscal.CleanDigits(input.CMun)
	if cmun != "" && len(cmun) != 7 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Codigo IBGE do municipio (cMun) deve conter 7 digitos"})
		return
	}

	cfg.RazaoSocial = strings.TrimSpace(input.RazaoSocial)
	cfg.NomeFantasia = strings.TrimSpace(input.NomeFantasia)
	cfg.CNPJ = cnpj
	ieClean := strings.ToUpper(strings.TrimSpace(input.IE))
	if ieClean != "ISENTO" {
		ieClean = fiscal.CleanDigits(ieClean)
	}
	cfg.IE = ieClean
	cfg.Fone = fiscal.CleanDigits(input.Fone)

	cfg.CEP = cep
	cfg.Logradouro = strings.TrimSpace(input.Logradouro)
	cfg.Numero = strings.TrimSpace(input.Numero)
	cfg.Complemento = strings.TrimSpace(input.Complemento)
	cfg.Bairro = strings.TrimSpace(input.Bairro)
	cfg.CMun = cmun
	cfg.Municipio = strings.TrimSpace(input.Municipio)

	if input.Serie > 0 {
		cfg.Serie = input.Serie
	}
	if input.NextNFeNumber > 0 {
		cfg.NextNFeNumber = input.NextNFeNumber
	}
	cfg.DefaultNatOp = firstNonEmpty(input.DefaultNatOp, cfg.DefaultNatOp, "VENDA DE MERCADORIA")
	if ncm := fiscal.CleanDigits(input.DefaultNCM); ncm != "" {
		if len(ncm) != 8 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "NCM padrao deve conter 8 digitos"})
			return
		}
		cfg.DefaultNCM = ncm
	}
	cfg.DefaultUnidade = strings.ToUpper(firstNonEmpty(input.DefaultUnidade, cfg.DefaultUnidade, "UN"))
	cfg.DefaultCSOSN = firstNonEmpty(fiscal.CleanDigits(input.DefaultCSOSN), cfg.DefaultCSOSN, "400")
	cfg.DefaultCFOPInterno = firstNonEmpty(fiscal.CleanDigits(input.DefaultCFOPInterno), cfg.DefaultCFOPInterno, "5102")
	cfg.DefaultCFOPInterestad = firstNonEmpty(fiscal.CleanDigits(input.DefaultCFOPInterestad), cfg.DefaultCFOPInterestad, "6102")
	if input.DefaultIndPres >= 0 && input.DefaultIndPres <= 9 {
		cfg.DefaultIndPres = input.DefaultIndPres
	}
	if input.DefaultIndIntermed == 0 || input.DefaultIndIntermed == 1 {
		cfg.DefaultIndIntermed = input.DefaultIndIntermed
	}
	if input.DefaultModFrete >= 0 && input.DefaultModFrete <= 9 {
		cfg.DefaultModFrete = input.DefaultModFrete
	}
	cfg.DefaultPaymentType = firstNonEmpty(fiscal.CleanDigits(input.DefaultPaymentType), cfg.DefaultPaymentType, "17")
	cfg.DefaultInfCpl = firstNonEmpty(input.DefaultInfCpl, defaultMEIInfCpl)
	cfg.Schemes = strings.TrimSpace(input.Schemes)

	cfg.RespTecCNPJ = fiscal.CleanDigits(input.RespTecCNPJ)
	cfg.RespTecContato = strings.TrimSpace(input.RespTecContato)
	cfg.RespTecEmail = strings.TrimSpace(input.RespTecEmail)
	cfg.RespTecFone = fiscal.CleanDigits(input.RespTecFone)
	cfg.RespTecIDCSRT = fiscal.CleanDigits(input.RespTecIDCSRT)
	if trimmedCSRT := strings.TrimSpace(input.RespTecCSRT); trimmedCSRT != "" && !strings.HasPrefix(trimmedCSRT, "••••") {
		encCSRT, encErr := utils.EncryptString(trimmedCSRT, h.cfg.CredentialEncryptionKey)
		if encErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Para salvar o CSRT com seguranca, configure CREDENTIAL_ENCRYPTION_KEY (minimo 32 caracteres) no backend/.env"})
			return
		}
		cfg.EncryptedRespTecCSRT = encCSRT
	}

	// Logo opcional da DANFE
	if input.ClearLogo {
		cfg.LogoBase64 = ""
	} else if trimmedLogo := strings.TrimSpace(input.LogoBase64); trimmedLogo != "" {
		cleanLogo := stripDataURIPrefix(trimmedLogo)
		rawLogo, decErr := base64.StdEncoding.DecodeString(cleanLogo)
		if decErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Logo em base64 invalida"})
			return
		}
		if len(rawLogo) > maxLogoSize {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Logo excede o limite maximo de 512 KB"})
			return
		}
		cfg.LogoBase64 = cleanLogo
	}

	// Upload opcional de Certificado A1 (.pfx/.p12) e/ou senha
	hasNewPFX := strings.TrimSpace(input.CertificatePFXBase64) != ""
	hasNewPass := strings.TrimSpace(input.CertificatePassword) != "" && !strings.HasPrefix(strings.TrimSpace(input.CertificatePassword), "••••")

	if hasNewPFX || hasNewPass {
		if hasNewPFX {
			ext := strings.ToLower(filepath.Ext(strings.TrimSpace(input.CertificateFilename)))
			if ext != "" && ext != ".pfx" && ext != ".p12" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Certificado A1 deve ter extensao .pfx ou .p12"})
				return
			}
			cleanPFX := stripDataURIPrefix(strings.TrimSpace(input.CertificatePFXBase64))
			rawPFX, decErr := base64.StdEncoding.DecodeString(cleanPFX)
			if decErr != nil || len(rawPFX) == 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Arquivo do certificado A1 em base64 invalido"})
				return
			}
			if len(rawPFX) > maxPFXDecodedSize {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Certificado A1 excede o limite de 1 MB"})
				return
			}
			encPFX, encErr := utils.EncryptString(cleanPFX, h.cfg.CredentialEncryptionKey)
			if encErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Para salvar o certificado A1 com seguranca, configure CREDENTIAL_ENCRYPTION_KEY (minimo 32 caracteres) no backend/.env"})
				return
			}
			cfg.EncryptedCertificatePFX = encPFX
			cfg.CertificateFilename = firstNonEmpty(filepath.Base(strings.TrimSpace(input.CertificateFilename)), "certificado-a1.pfx")
			now := time.Now().UTC()
			cfg.CertificateUpdatedAt = &now
		}

		if hasNewPass {
			encPass, encErr := utils.EncryptString(input.CertificatePassword, h.cfg.CredentialEncryptionKey)
			if encErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Para salvar a senha do certificado com seguranca, configure CREDENTIAL_ENCRYPTION_KEY (minimo 32 caracteres) no backend/.env"})
				return
			}
			cfg.EncryptedCertificatePass = encPass
			now := time.Now().UTC()
			cfg.CertificateUpdatedAt = &now
		}
	}

	if err := database.DB.Save(&cfg).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar configuracoes fiscais"})
		return
	}

	hydrateFiscalConfigFlags(&cfg)
	c.JSON(http.StatusOK, cfg)
}

// LookupCEP fetches Brazilian address + IBGE cMun code via ViaCEP.
func (h *NFeHandler) LookupCEP(c *gin.Context) {
	cep := fiscal.CleanDigits(c.Param("cep"))
	if len(cep) != 8 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Informe um CEP valido com 8 digitos"})
		return
	}

	url := fmt.Sprintf("%s/%s/json/", strings.TrimRight(h.cepBaseURL, "/"), cep)
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, url, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao preparar consulta de CEP"})
		return
	}

	resp, err := h.httpClient.Do(req)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Nao foi possivel consultar o CEP no ViaCEP"})
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	if err != nil || resp.StatusCode >= 400 {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Falha ao ler resposta do ViaCEP"})
		return
	}

	var data struct {
		CEP         string `json:"cep"`
		Logradouro  string `json:"logradouro"`
		Complemento string `json:"complemento"`
		Bairro      string `json:"bairro"`
		Localidade  string `json:"localidade"`
		UF          string `json:"uf"`
		IBGE        string `json:"ibge"`
		Erro        any    `json:"erro"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Resposta do ViaCEP invalida"})
		return
	}
	if data.Erro == true || fmt.Sprint(data.Erro) == "true" {
		c.JSON(http.StatusNotFound, gin.H{"error": "CEP nao encontrado"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"cep":         fiscal.CleanDigits(data.CEP),
		"logradouro":  strings.TrimSpace(data.Logradouro),
		"complemento": strings.TrimSpace(data.Complemento),
		"bairro":      strings.TrimSpace(data.Bairro),
		"municipio":   strings.TrimSpace(data.Localidade),
		"uf":          strings.ToUpper(strings.TrimSpace(data.UF)),
		"cmun":        fiscal.CleanDigits(data.IBGE),
	})
}

// parseMonthRangeBRT parses "YYYY-MM" into [start, end) boundaries in UTC equivalent to America/Sao_Paulo (-03:00).
func parseMonthRangeBRT(monthStr string) (time.Time, time.Time, error) {
	trimmed := strings.TrimSpace(monthStr)
	brt := time.FixedZone("BRT", -3*3600)
	t, err := time.ParseInLocation("2006-01", trimmed, brt)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("formato de mes invalido (use YYYY-MM)")
	}
	start := t.UTC()
	end := t.AddDate(0, 1, 0).UTC()
	return start, end, nil
}

// ListInvoices lists emitted NF-e records for the active tenant without heavy XML/PDF blobs.
// Supports optional query filters: month=YYYY-MM, status=authorized|cancelled|rejected|error, ambiente=1|2, q=<search>.
func (h *NFeHandler) ListInvoices(c *gin.Context) {
	tenantID := getTenantID(c)

	type invoiceRow struct {
		models.FiscalInvoice
		XMLSize       int `gorm:"column:xml_size"`
		PDFSize       int `gorm:"column:pdf_size"`
		CancelXMLSize int `gorm:"column:cancel_xml_size"`
	}

	query := database.DB.Table("fiscal_invoices").
		Select(`id, tenant_id, order_id, ambiente, modelo, serie, numero, natureza_operacao,
			chave_acesso, protocolo, status, cstat, motivo, dest_nome, dest_cpf_cnpj, dest_uf,
			valor_total, cancel_protocolo, cancel_justificativa, cancelled_at, issued_at, created_at, updated_at,
			COALESCE(LENGTH(authorized_xml), 0) AS xml_size,
			COALESCE(LENGTH(danfe_pdf_base64), 0) AS pdf_size,
			COALESCE(LENGTH(cancel_event_xml), 0) AS cancel_xml_size`).
		Where("tenant_id = ?", tenantID)

	if monthParam := strings.TrimSpace(c.Query("month")); monthParam != "" && monthParam != "all" {
		start, end, err := parseMonthRangeBRT(monthParam)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		query = query.Where("COALESCE(issued_at, created_at) >= ? AND COALESCE(issued_at, created_at) < ?", start, end)
	}

	if statusParam := strings.ToLower(strings.TrimSpace(c.Query("status"))); statusParam != "" && statusParam != "all" {
		query = query.Where("status = ?", statusParam)
	}

	if ambParam := strings.TrimSpace(c.Query("ambiente")); ambParam == "1" || ambParam == "2" {
		query = query.Where("ambiente = ?", ambParam)
	}

	if search := strings.TrimSpace(c.Query("q")); search != "" {
		like := "%" + search + "%"
		digits := fiscal.CleanDigits(search)
		if digits != "" {
			query = query.Where(
				"dest_nome ILIKE ? OR dest_cpf_cnpj LIKE ? OR chave_acesso LIKE ? OR CAST(numero AS TEXT) = ?",
				like, "%"+digits+"%", "%"+digits+"%", digits,
			)
		} else {
			query = query.Where("dest_nome ILIKE ? OR chave_acesso ILIKE ?", like, like)
		}
	}

	var rows []invoiceRow
	err := query.
		Order("COALESCE(issued_at, created_at) DESC, id DESC").
		Limit(500).
		Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao listar notas fiscais"})
		return
	}

	invoices := make([]models.FiscalInvoice, 0, len(rows))
	for _, r := range rows {
		inv := r.FiscalInvoice
		inv.HasXML = r.XMLSize > 0
		inv.HasPDF = r.PDFSize > 0 || r.XMLSize > 0 // PDF pode ser gerado sob demanda do XML
		inv.HasCancelXML = r.CancelXMLSize > 0
		invoices = append(invoices, inv)
	}

	c.JSON(http.StatusOK, invoices)
}

type preparedNFe struct {
	NotaPayload   fiscal.NotaPayload
	SanitizedNota fiscal.NotaPayload
	ValorProdutos float64
	ValorFrete    float64
	ValorDesconto float64
	ValorTotal    float64
	PesoLiquidoKG float64
	PesoBrutoKG   float64
	Serie         int
	Numero        int64
	NatOp         string
	DestDoc       string
	DestUF        string
	Schemes       string
	GerarPDF      bool
}

func (h *NFeHandler) buildPreparedNFe(fcfg *models.TenantFiscalConfig, input *models.EmitNFeInput) (*preparedNFe, error) {
	cUF, ok := fiscal.UFToCUF(fcfg.UF)
	if !ok {
		return nil, fmt.Errorf("UF do emitente invalida: %s", fcfg.UF)
	}

	destDoc := fiscal.CleanDigits(input.Destinatario.CPFCNPJ)
	if len(destDoc) != 11 && len(destDoc) != 14 {
		return nil, fmt.Errorf("CPF (11 digitos) ou CNPJ (14 digitos) do destinatario invalido")
	}
	destUF := strings.ToUpper(strings.TrimSpace(input.Destinatario.Endereco.UF))
	if _, ok := fiscal.UFToCUF(destUF); !ok {
		return nil, fmt.Errorf("UF do destinatario invalida: %s", destUF)
	}
	destCEP := fiscal.CleanDigits(input.Destinatario.Endereco.CEP)
	if len(destCEP) != 8 {
		return nil, fmt.Errorf("CEP do destinatario deve conter 8 digitos")
	}
	destCMun := fiscal.CleanDigits(input.Destinatario.Endereco.CMun)
	if len(destCMun) != 7 {
		return nil, fmt.Errorf("Codigo IBGE do municipio do destinatario (cMun) deve conter 7 digitos (use o botao Buscar CEP)")
	}

	serie := input.Serie
	if serie <= 0 {
		serie = fcfg.Serie
		if serie <= 0 {
			serie = 5
		}
	}
	numero := input.Numero
	if numero <= 0 {
		numero = fcfg.NextNFeNumber
		if numero <= 0 {
			numero = 1
		}
	}

	natOp := firstNonEmpty(input.NatOp, fcfg.DefaultNatOp, "VENDA DE MERCADORIA")
	indFinal := 1
	if input.IndFinal != nil {
		indFinal = *input.IndFinal
	}
	indPres := fcfg.DefaultIndPres
	if input.IndPres != nil {
		indPres = *input.IndPres
	}
	indIntermed := fcfg.DefaultIndIntermed
	if input.IndIntermed != nil {
		indIntermed = *input.IndIntermed
	}
	modFrete := fcfg.DefaultModFrete
	if input.ModFrete != nil {
		modFrete = *input.ModFrete
	}
	infCpl := firstNonEmpty(input.InfCpl, fcfg.DefaultInfCpl, defaultMEIInfCpl)

	gerarPDF := true
	if input.GerarPDF != nil {
		gerarPDF = *input.GerarPDF
	}

	isInternal := strings.EqualFold(fcfg.UF, destUF)
	defaultCFOP := firstNonEmpty(fcfg.DefaultCFOPInterno, "5102")
	if !isInternal {
		defaultCFOP = firstNonEmpty(fcfg.DefaultCFOPInterestad, "6102")
	}

	items := make([]fiscal.ItemPayload, 0, len(input.Itens))
	var prodCentsSum, freteCentsSum, descCentsSum int64
	var pesoLSum, pesoBSum float64
	for idx, it := range input.Itens {
		qty := it.Quantidade
		unit := it.ValorUnitario
		if qty <= 0 || unit <= 0 {
			return nil, fmt.Errorf("Item %d precisa de quantidade e valor unitario maiores que zero", idx+1)
		}
		prodCents := int64(math.Round(qty * unit * 100))
		freteCents := int64(math.Round(math.Max(0, it.Frete) * 100))
		descCents := int64(math.Round(math.Max(0, it.Desconto) * 100))
		prodCentsSum += prodCents
		freteCentsSum += freteCents
		descCentsSum += descCents

		pesoL := math.Max(0, it.PesoLiquidoKG)
		pesoB := math.Max(0, it.PesoBrutoKG)
		pesoLSum += pesoL * qty
		pesoBSum += pesoB * qty

		ncm := firstNonEmpty(fiscal.CleanDigits(it.NCM), fcfg.DefaultNCM, "39264000")
		if len(ncm) != 8 {
			return nil, fmt.Errorf("Item %d: NCM '%s' deve conter 8 digitos", idx+1, ncm)
		}
		cest := fiscal.CleanDigits(it.CEST)
		if cest != "" && len(cest) != 7 {
			return nil, fmt.Errorf("Item %d: CEST '%s' deve conter 7 digitos (ou ficar em branco)", idx+1, cest)
		}
		cfop := firstNonEmpty(fiscal.CleanDigits(it.CFOP), defaultCFOP)
		if len(cfop) != 4 {
			return nil, fmt.Errorf("Item %d: CFOP '%s' deve conter 4 digitos", idx+1, cfop)
		}
		code := strings.TrimSpace(it.Codigo)
		if code == "" {
			code = fmt.Sprintf("ITEM-%d", idx+1)
		}

		items = append(items, fiscal.ItemPayload{
			Codigo:        code,
			Descricao:     strings.TrimSpace(it.Descricao),
			NCM:           ncm,
			CEST:          cest,
			CFOP:          cfop,
			CSOSN:         firstNonEmpty(fiscal.CleanDigits(it.CSOSN), fcfg.DefaultCSOSN, "400"),
			Origem:        it.Origem,
			EAN:           firstNonEmpty(strings.TrimSpace(it.EAN), "SEM GTIN"),
			Unidade:       strings.ToUpper(firstNonEmpty(it.Unidade, fcfg.DefaultUnidade, "UN")),
			Quantidade:    qty,
			ValorUnitario: unit,
			Frete:         math.Max(0, it.Frete),
			Desconto:      math.Max(0, it.Desconto),
			PesoLiquidoKG: pesoL,
			PesoBrutoKG:   pesoB,
		})
	}
	totalCents := prodCentsSum + freteCentsSum - descCentsSum
	if totalCents < 0 {
		totalCents = 0
	}
	valorProdutos := float64(prodCentsSum) / 100.0
	valorFrete := float64(freteCentsSum) / 100.0
	valorDesconto := float64(descCentsSum) / 100.0
	valorTotal := float64(totalCents) / 100.0

	payValor := input.Pagamento.Valor
	if payValor <= 0 {
		payValor = valorTotal
	}
	payType := firstNonEmpty(fiscal.CleanDigits(input.Pagamento.Tipo), fcfg.DefaultPaymentType, "17")
	tpIntegra := input.Pagamento.TpIntegra
	if tpIntegra == 0 {
		tpIntegra = 2
	}

	indIEDest := input.Destinatario.IndIEDest
	if len(destDoc) == 11 || indIEDest == 0 {
		indIEDest = 9
	}

	var respTec *fiscal.RespTecPayload
	var sanitizedRespTec *fiscal.RespTecPayload
	if fcfg.RespTecCNPJ != "" && fcfg.RespTecContato != "" && fcfg.RespTecEmail != "" && fcfg.RespTecFone != "" {
		var decryptedCSRT string
		if strings.TrimSpace(fcfg.EncryptedRespTecCSRT) != "" {
			if plain, decErr := utils.DecryptString(fcfg.EncryptedRespTecCSRT, h.cfg.CredentialEncryptionKey); decErr == nil {
				decryptedCSRT = strings.TrimSpace(plain)
			}
		}
		respTec = &fiscal.RespTecPayload{
			CNPJ:    fcfg.RespTecCNPJ,
			Contato: fcfg.RespTecContato,
			Email:   fcfg.RespTecEmail,
			Fone:    fcfg.RespTecFone,
			IDCSRT:  fcfg.RespTecIDCSRT,
			CSRT:    decryptedCSRT,
		}
		sanitizedRespTec = &fiscal.RespTecPayload{
			CNPJ:    fcfg.RespTecCNPJ,
			Contato: fcfg.RespTecContato,
			Email:   fcfg.RespTecEmail,
			Fone:    fcfg.RespTecFone,
			IDCSRT:  fcfg.RespTecIDCSRT,
		}
	}

	schemes := firstNonEmpty(fcfg.Schemes, h.cfg.NFeSchemes)
	notaPayload := fiscal.NotaPayload{
		CUF:         cUF,
		NatOp:       natOp,
		Serie:       serie,
		Numero:      numero,
		IndFinal:    indFinal,
		IndPres:     indPres,
		IndIntermed: indIntermed,
		ModFrete:    modFrete,
		InfCpl:      infCpl,
		Emitente: fiscal.EmitterPayload{
			RazaoSocial:  fcfg.RazaoSocial,
			NomeFantasia: fcfg.NomeFantasia,
			CNPJ:         fcfg.CNPJ,
			IE:           fcfg.IE,
			Endereco: fiscal.AddressPayload{
				Logradouro:  fcfg.Logradouro,
				Numero:      fcfg.Numero,
				Complemento: fcfg.Complemento,
				Bairro:      fcfg.Bairro,
				CMun:        fcfg.CMun,
				Municipio:   fcfg.Municipio,
				UF:          fcfg.UF,
				CEP:         fcfg.CEP,
				Fone:        fcfg.Fone,
			},
		},
		Destinatario: fiscal.RecipientPayload{
			Nome:      strings.TrimSpace(input.Destinatario.Nome),
			CPFCNPJ:   destDoc,
			IndIEDest: indIEDest,
			IE:        fiscal.CleanDigits(input.Destinatario.IE),
			Email:     strings.TrimSpace(input.Destinatario.Email),
			Endereco: fiscal.AddressPayload{
				Logradouro:  strings.TrimSpace(input.Destinatario.Endereco.Logradouro),
				Numero:      strings.TrimSpace(input.Destinatario.Endereco.Numero),
				Complemento: strings.TrimSpace(input.Destinatario.Endereco.Complemento),
				Bairro:      strings.TrimSpace(input.Destinatario.Endereco.Bairro),
				CMun:        destCMun,
				Municipio:   strings.TrimSpace(input.Destinatario.Endereco.Municipio),
				UF:          destUF,
				CEP:         destCEP,
				Fone:        fiscal.CleanDigits(input.Destinatario.Endereco.Fone),
			},
		},
		Itens: items,
		Pagamento: fiscal.PaymentPayload{
			Tipo:            payType,
			IndPag:          input.Pagamento.IndPag,
			Valor:           payValor,
			TpIntegra:       tpIntegra,
			DescricaoOutros: strings.TrimSpace(input.Pagamento.DescricaoOutros),
		},
		RespTec: respTec,
	}

	sanitizedNota := notaPayload
	sanitizedNota.RespTec = sanitizedRespTec

	return &preparedNFe{
		NotaPayload:   notaPayload,
		SanitizedNota: sanitizedNota,
		ValorProdutos: valorProdutos,
		ValorFrete:    valorFrete,
		ValorDesconto: valorDesconto,
		ValorTotal:    valorTotal,
		PesoLiquidoKG: math.Round(pesoLSum*1000) / 1000,
		PesoBrutoKG:   math.Round(pesoBSum*1000) / 1000,
		Serie:         serie,
		Numero:        numero,
		NatOp:         natOp,
		DestDoc:       destDoc,
		DestUF:        destUF,
		Schemes:       schemes,
		GerarPDF:      gerarPDF,
	}, nil
}

// Preview validates the NF-e payload and renders a watermarked DANFE PDF + draft XML without transmitting to SEFAZ.
func (h *NFeHandler) Preview(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.EmitNFeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados da NF-e incompletos ou invalidos: " + err.Error()})
		return
	}

	var fcfg models.TenantFiscalConfig
	if database.DB != nil {
		err := database.DB.Where("tenant_id = ?", tenantID).First(&fcfg).Error
		if err == gorm.ErrRecordNotFound {
			fcfg = defaultFiscalConfig(tenantID)
		} else if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuracoes fiscais do tenant"})
			return
		}
	} else {
		fcfg = defaultFiscalConfig(tenantID)
	}
	hydrateFiscalConfigFlags(&fcfg)

	prepared, err := h.buildPreparedNFe(&fcfg, &input)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	warnings := make([]string, 0)
	if fcfg.Ambiente == 2 {
		warnings = append(warnings, "Ambiente de Homologacao (tpAmb=2): nota de teste sem valor fiscal. Na SEFAZ o nome do destinatario e substituido automaticamente pelo texto de homologacao.")
	} else {
		warnings = append(warnings, "Ambiente de Producao (tpAmb=1): ao confirmar a emissao, esta NF-e tera validade fiscal real na SEFAZ.")
	}
	if !fcfg.HasCertificate {
		warnings = append(warnings, "Certificado Digital A1 (.pfx) ainda nao configurado — salve-o em Configuracoes Padrao antes de transmitir para a SEFAZ.")
	}
	if strings.EqualFold(fcfg.UF, "PR") && fcfg.Ambiente == 1 && (fcfg.RespTecIDCSRT == "" || !fcfg.HasRespTecCSRT) {
		warnings = append(warnings, "SEFAZ-PR em Producao exige Responsavel Tecnico (infRespTec) com idCSRT + CSRT cadastrados.")
	}

	canEmit := validateEmitterConfig(&fcfg) == nil

	var engineRendered bool
	var engineNote string
	var chavePreview string
	var xmlPreview string
	var pdfBase64 string

	if h.runner != nil {
		previewRes, runErr := h.runner.Preview(c.Request.Context(), fiscal.PreviewRequest{
			Config: fiscal.SPEDConfig{
				Atualizacao: time.Now().Format("2006-01-02 15:04:05"),
				TpAmb:       fcfg.Ambiente,
				RazaoSocial: fcfg.RazaoSocial,
				SiglaUF:     fcfg.UF,
				CNPJ:        fcfg.CNPJ,
				Schemes:     prepared.Schemes,
				Versao:      "4.00",
			},
			LogoBase64: fcfg.LogoBase64,
			Nota:       prepared.SanitizedNota,
		})
		if runErr == nil && previewRes != nil && previewRes.OK {
			engineRendered = true
			chavePreview = previewRes.Chave
			xmlPreview = previewRes.XMLPreview
			pdfBase64 = previewRes.PDFBase64
		} else if runErr != nil {
			engineNote = runErr.Error()
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"ambiente":        fcfg.Ambiente,
		"crt":             4,
		"serie":           prepared.Serie,
		"numero":          prepared.Numero,
		"valor_produtos":  prepared.ValorProdutos,
		"valor_frete":     prepared.ValorFrete,
		"valor_desconto":  prepared.ValorDesconto,
		"valor_total":     prepared.ValorTotal,
		"peso_liquido_kg": prepared.PesoLiquidoKG,
		"peso_bruto_kg":   prepared.PesoBrutoKG,
		"nota":            prepared.SanitizedNota,
		"warnings":        warnings,
		"can_emit":        canEmit,
		"engine_rendered": engineRendered,
		"engine_note":     engineNote,
		"chave_preview":   chavePreview,
		"xml_preview":     xmlPreview,
		"pdf_base64":      pdfBase64,
	})
}

// Emit builds, signs, transmits the NF-e (modelo 55 / MEI CRT=4) to SEFAZ, stores XML+PDF, and returns the result.
func (h *NFeHandler) Emit(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.EmitNFeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados da NF-e incompletos ou invalidos: " + err.Error()})
		return
	}

	h.emitMu.Lock()
	defer h.emitMu.Unlock()

	var fcfg models.TenantFiscalConfig
	if err := database.DB.Where("tenant_id = ?", tenantID).First(&fcfg).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Configure primeiro os dados padrao do emitente MEI e o Certificado A1 na aba Configuracoes NF-e"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao carregar configuracoes fiscais do tenant"})
		return
	}

	if err := validateEmitterConfig(&fcfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	pfxBase64, err := utils.DecryptString(fcfg.EncryptedCertificatePFX, h.cfg.CredentialEncryptionKey)
	if err != nil || strings.TrimSpace(pfxBase64) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nao foi possivel ler o Certificado A1 criptografado. Verifique CREDENTIAL_ENCRYPTION_KEY e reenvie o arquivo .pfx"})
		return
	}
	certPass, err := utils.DecryptString(fcfg.EncryptedCertificatePass, h.cfg.CredentialEncryptionKey)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Nao foi possivel ler a senha do Certificado A1"})
		return
	}

	prepared, err := h.buildPreparedNFe(&fcfg, &input)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	snapshotBytes, _ := json.Marshal(prepared.SanitizedNota)

	emitReq := fiscal.EmitRequest{
		Config: fiscal.SPEDConfig{
			Atualizacao: time.Now().Format("2006-01-02 15:04:05"),
			TpAmb:       fcfg.Ambiente,
			RazaoSocial: fcfg.RazaoSocial,
			SiglaUF:     fcfg.UF,
			CNPJ:        fcfg.CNPJ,
			Schemes:     prepared.Schemes,
			Versao:      "4.00",
		},
		CertPFXBase64: pfxBase64,
		CertPassword:  certPass,
		IDLote:        prepared.Numero,
		GerarPDF:      prepared.GerarPDF,
		LogoBase64:    fcfg.LogoBase64,
		Nota:          prepared.NotaPayload,
	}

	res, runErr := h.runner.Emit(c.Request.Context(), emitReq)

	invoice := models.FiscalInvoice{
		TenantID:         tenantID,
		OrderID:          input.OrderID,
		Ambiente:         fcfg.Ambiente,
		Modelo:           "55",
		Serie:            prepared.Serie,
		Numero:           prepared.Numero,
		NaturezaOperacao: prepared.NatOp,
		DestNome:         strings.TrimSpace(input.Destinatario.Nome),
		DestCPFCNPJ:      prepared.DestDoc,
		DestUF:           prepared.DestUF,
		ValorTotal:       prepared.ValorTotal,
		PayloadJSON:      string(snapshotBytes),
	}

	if runErr != nil {
		invoice.Status = "error"
		invoice.Motivo = runErr.Error()
		_ = database.DB.Create(&invoice).Error
		c.JSON(http.StatusBadGateway, gin.H{
			"error":   runErr.Error(),
			"invoice": invoice,
		})
		return
	}

	if res == nil || !res.OK {
		invoice.Status = "rejected"
		if res != nil {
			invoice.CStat = res.CStat
			invoice.ChaveAcesso = res.Chave
			invoice.Motivo = firstNonEmpty(res.Motivo, res.Erro, "NF-e rejeitada pela SEFAZ")
		} else {
			invoice.Motivo = "NF-e rejeitada pela SEFAZ"
		}
		_ = database.DB.Create(&invoice).Error
		msg := invoice.Motivo
		if invoice.CStat != "" {
			msg = fmt.Sprintf("SEFAZ [%s]: %s", invoice.CStat, invoice.Motivo)
		}
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":   msg,
			"invoice": invoice,
		})
		return
	}

	now := time.Now().UTC()
	invoice.Status = "authorized"
	invoice.CStat = res.CStat
	invoice.Motivo = res.Motivo
	invoice.ChaveAcesso = res.Chave
	invoice.Protocolo = res.Protocolo
	invoice.AuthorizedXML = res.XMLAutorizado
	invoice.DanfePDFBase64 = res.PDFBase64
	invoice.IssuedAt = &now

	if err := database.DB.Create(&invoice).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "NF-e autorizada na SEFAZ, mas houve erro ao salvar no banco: " + err.Error()})
		return
	}

	if prepared.Numero >= fcfg.NextNFeNumber {
		_ = database.DB.Model(&fcfg).Update("next_nfe_number", prepared.Numero+1).Error
	}

	invoice.HasXML = strings.TrimSpace(invoice.AuthorizedXML) != ""
	invoice.HasPDF = strings.TrimSpace(invoice.DanfePDFBase64) != "" || invoice.HasXML

	c.JSON(http.StatusCreated, invoice)
}

// CancelInvoice sends an official NF-e cancellation event (110111) to SEFAZ and persists the <procEventoNFe> XML.
func (h *NFeHandler) CancelInvoice(c *gin.Context) {
	tenantID := getTenantID(c)

	var input models.CancelNFeInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Informe a justificativa do cancelamento (minimo 15 caracteres)"})
		return
	}

	just := strings.TrimSpace(input.Justificativa)
	justLen := utf8.RuneCountInString(just)
	if justLen < 15 || justLen > 255 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A justificativa do cancelamento deve ter entre 15 e 255 caracteres"})
		return
	}

	inv, ok := h.findInvoiceForTenant(c, tenantID)
	if !ok {
		return
	}

	if inv.Status == "cancelled" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Esta NF-e ja esta cancelada"})
		return
	}
	if inv.Status != "authorized" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Apenas NF-e autorizadas podem ser canceladas na SEFAZ"})
		return
	}
	if len(fiscal.CleanDigits(inv.ChaveAcesso)) != 44 || strings.TrimSpace(inv.Protocolo) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "NF-e sem chave de acesso ou protocolo de autorizacao para cancelar"})
		return
	}

	var fcfg models.TenantFiscalConfig
	if err := database.DB.Where("tenant_id = ?", tenantID).First(&fcfg).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Configuracao fiscal do emitente nao encontrada para cancelar a NF-e"})
		return
	}

	pfxBase64, err := utils.DecryptString(fcfg.EncryptedCertificatePFX, h.cfg.CredentialEncryptionKey)
	if err != nil || strings.TrimSpace(pfxBase64) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Certificado Digital A1 (.pfx) nao disponivel para assinar o cancelamento"})
		return
	}
	certPass, err := utils.DecryptString(fcfg.EncryptedCertificatePass, h.cfg.CredentialEncryptionKey)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Senha do Certificado Digital A1 indisponivel"})
		return
	}

	// Usa o ambiente ORIGINAL em que a nota foi emitida (Homologacao ou Producao).
	amb := inv.Ambiente
	if amb != 1 && amb != 2 {
		amb = fcfg.Ambiente
	}

	cancelReq := fiscal.CancelRequest{
		Config: fiscal.SPEDConfig{
			Atualizacao: time.Now().Format("2006-01-02 15:04:05"),
			TpAmb:       amb,
			RazaoSocial: fcfg.RazaoSocial,
			SiglaUF:     fcfg.UF,
			CNPJ:        fcfg.CNPJ,
			Schemes:     firstNonEmpty(fcfg.Schemes, h.cfg.NFeSchemes),
			Versao:      "4.00",
		},
		CertPFXBase64: pfxBase64,
		CertPassword:  certPass,
		Chave:         fiscal.CleanDigits(inv.ChaveAcesso),
		Protocolo:     strings.TrimSpace(inv.Protocolo),
		Justificativa: just,
	}

	res, runErr := h.runner.Cancel(c.Request.Context(), cancelReq)
	if runErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": runErr.Error()})
		return
	}
	if res == nil || !res.OK {
		motivo := "Evento de cancelamento rejeitado pela SEFAZ"
		if res != nil {
			motivo = firstNonEmpty(res.Motivo, res.Erro, motivo)
			if res.CStat != "" {
				motivo = fmt.Sprintf("SEFAZ [%s]: %s", res.CStat, motivo)
			}
		}
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": motivo})
		return
	}

	now := time.Now().UTC()
	inv.Status = "cancelled"
	inv.CStat = res.CStat
	inv.Motivo = res.Motivo
	inv.CancelProtocolo = res.ProtocoloCancelamento
	inv.CancelJustificativa = just
	inv.CancelEventXML = res.XMLCancelamento
	inv.CancelledAt = &now

	if err := database.DB.Save(inv).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "NF-e cancelada na SEFAZ, mas houve erro ao atualizar no banco: " + err.Error()})
		return
	}

	inv.HasXML = strings.TrimSpace(inv.AuthorizedXML) != ""
	inv.HasPDF = strings.TrimSpace(inv.DanfePDFBase64) != "" || inv.HasXML
	inv.HasCancelXML = strings.TrimSpace(inv.CancelEventXML) != ""

	c.JSON(http.StatusOK, inv)
}

// DownloadCancelXML serves the legally valid <procEventoNFe> XML for a cancelled NF-e.
func (h *NFeHandler) DownloadCancelXML(c *gin.Context) {
	tenantID := getTenantID(c)
	inv, ok := h.findInvoiceForTenant(c, tenantID)
	if !ok {
		return
	}

	if strings.TrimSpace(inv.CancelEventXML) == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "XML do evento de cancelamento nao disponivel para esta nota"})
		return
	}

	filename := fmt.Sprintf("nfe-%d-%d-cancelamento.xml", inv.Serie, inv.Numero)
	if inv.ChaveAcesso != "" {
		filename = fmt.Sprintf("%s-canc-nfe.xml", inv.ChaveAcesso)
	}

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(inv.CancelEventXML))
}

// DownloadXML serves the legally valid <nfeProc> XML file.
func (h *NFeHandler) DownloadXML(c *gin.Context) {
	tenantID := getTenantID(c)
	inv, ok := h.findInvoiceForTenant(c, tenantID)
	if !ok {
		return
	}

	if strings.TrimSpace(inv.AuthorizedXML) == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "XML autorizado nao disponivel para esta nota"})
		return
	}

	filename := fmt.Sprintf("nfe-%d-%d.xml", inv.Serie, inv.Numero)
	if inv.ChaveAcesso != "" {
		filename = fmt.Sprintf("%s-nfe.xml", inv.ChaveAcesso)
	}

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(inv.AuthorizedXML))
}

// DownloadPDF serves the cached DANFE PDF or regenerates it on-demand from AuthorizedXML.
func (h *NFeHandler) DownloadPDF(c *gin.Context) {
	tenantID := getTenantID(c)
	inv, ok := h.findInvoiceForTenant(c, tenantID)
	if !ok {
		return
	}

	var pdfBytes []byte
	if strings.TrimSpace(inv.DanfePDFBase64) != "" {
		decoded, err := base64.StdEncoding.DecodeString(inv.DanfePDFBase64)
		if err == nil && len(decoded) > 0 {
			pdfBytes = decoded
		}
	}

	if len(pdfBytes) == 0 {
		if strings.TrimSpace(inv.AuthorizedXML) == "" {
			c.JSON(http.StatusNotFound, gin.H{"error": "PDF e XML autorizado indisponiveis para esta nota"})
			return
		}
		var logo string
		var fcfg models.TenantFiscalConfig
		if err := database.DB.Select("logo_base64").Where("tenant_id = ?", tenantID).First(&fcfg).Error; err == nil {
			logo = fcfg.LogoBase64
		}
		rendered, err := h.runner.RenderDANFE(c.Request.Context(), inv.AuthorizedXML, logo)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Erro ao gerar DANFE PDF: " + err.Error()})
			return
		}
		pdfBytes = rendered
		_ = database.DB.Model(inv).Update("danfe_pdf_base64", base64.StdEncoding.EncodeToString(pdfBytes)).Error
	}

	filename := fmt.Sprintf("danfe-%d-%d.pdf", inv.Serie, inv.Numero)
	if inv.ChaveAcesso != "" {
		filename = fmt.Sprintf("%s-danfe.pdf", inv.ChaveAcesso)
	}

	disposition := "attachment"
	if c.Query("inline") == "1" || strings.EqualFold(c.Query("inline"), "true") {
		disposition = "inline"
	}

	c.Header("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disposition, filename))
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

func (h *NFeHandler) findInvoiceForTenant(c *gin.Context, tenantID uint) (*models.FiscalInvoice, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID da nota fiscal invalido"})
		return nil, false
	}

	var inv models.FiscalInvoice
	if err := database.DB.Where("id = ? AND tenant_id = ?", id, tenantID).First(&inv).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "Nota fiscal nao encontrada"})
			return nil, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao buscar nota fiscal"})
		return nil, false
	}
	return &inv, true
}

func validateEmitterConfig(cfg *models.TenantFiscalConfig) error {
	missing := make([]string, 0)
	if strings.TrimSpace(cfg.RazaoSocial) == "" {
		missing = append(missing, "Razao Social")
	}
	if len(fiscal.CleanDigits(cfg.CNPJ)) != 14 {
		missing = append(missing, "CNPJ (14 digitos)")
	}
	if strings.TrimSpace(cfg.IE) == "" {
		missing = append(missing, "Inscricao Estadual (IE)")
	}
	if len(fiscal.CleanDigits(cfg.CEP)) != 8 {
		missing = append(missing, "CEP")
	}
	if strings.TrimSpace(cfg.Logradouro) == "" {
		missing = append(missing, "Logradouro")
	}
	if strings.TrimSpace(cfg.Numero) == "" {
		missing = append(missing, "Numero")
	}
	if strings.TrimSpace(cfg.Bairro) == "" {
		missing = append(missing, "Bairro")
	}
	if len(fiscal.CleanDigits(cfg.CMun)) != 7 {
		missing = append(missing, "Codigo IBGE do municipio (cMun)")
	}
	if strings.TrimSpace(cfg.Municipio) == "" {
		missing = append(missing, "Municipio")
	}
	if _, ok := fiscal.UFToCUF(cfg.UF); !ok {
		missing = append(missing, "UF")
	}
	if strings.TrimSpace(cfg.EncryptedCertificatePFX) == "" || strings.TrimSpace(cfg.EncryptedCertificatePass) == "" {
		missing = append(missing, "Certificado Digital A1 (.pfx) e senha")
	}
	if len(missing) > 0 {
		return fmt.Errorf("Configuracao do emitente MEI incompleta. Preencha: %s", strings.Join(missing, ", "))
	}
	return nil
}

func stripDataURIPrefix(val string) string {
	if idx := strings.Index(val, ","); idx > 0 && strings.HasPrefix(strings.ToLower(val[:idx]), "data:") {
		return val[idx+1:]
	}
	return val
}

// UpdateProductFiscal saves the pre-registered NF-e fiscal fields for a single product.
func (h *NFeHandler) UpdateProductFiscal(c *gin.Context) {
	tenantID := getTenantID(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID de produto invalido"})
		return
	}

	var product models.Product
	if err := database.DB.Where("id = ? AND tenant_id = ?", id, tenantID).First(&product).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "Produto nao encontrado"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao consultar produto"})
		return
	}

	var input models.ProductFiscalUpdateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dados fiscais do produto invalidos: " + err.Error()})
		return
	}

	if input.SKU != nil {
		product.SKU = strings.TrimSpace(*input.SKU)
	}
	if input.FiscalTitle != nil {
		product.FiscalTitle = strings.TrimSpace(*input.FiscalTitle)
	}
	if input.FiscalEAN != nil {
		ean := strings.TrimSpace(*input.FiscalEAN)
		if ean == "" {
			ean = "SEM GTIN"
		}
		product.FiscalEAN = ean
	}
	if input.FiscalNCM != nil {
		ncm := fiscal.CleanDigits(*input.FiscalNCM)
		if ncm != "" && len(ncm) != 8 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "NCM do produto deve conter 8 digitos"})
			return
		}
		product.FiscalNCM = firstNonEmpty(ncm, "39264000")
	}
	if input.FiscalCEST != nil {
		cest := fiscal.CleanDigits(*input.FiscalCEST)
		if cest != "" && len(cest) != 7 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "CEST do produto deve conter 7 digitos ou ficar vazio"})
			return
		}
		product.FiscalCEST = cest
	}
	if input.FiscalUnit != nil {
		unit := strings.ToUpper(strings.TrimSpace(*input.FiscalUnit))
		if unit == "" || unit == "UNIDADE" {
			unit = "UN"
		}
		product.FiscalUnit = unit
	}
	if input.FiscalOrigin != nil {
		if *input.FiscalOrigin < 0 || *input.FiscalOrigin > 8 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Origem da mercadoria deve ser entre 0 e 8"})
			return
		}
		product.FiscalOrigin = *input.FiscalOrigin
	}
	if input.FiscalCSOSN != nil {
		product.FiscalCSOSN = firstNonEmpty(fiscal.CleanDigits(*input.FiscalCSOSN), "400")
	}
	if input.FiscalNetWeightKG != nil {
		if *input.FiscalNetWeightKG < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Peso liquido nao pode ser negativo"})
			return
		}
		product.FiscalNetWeightKG = math.Round(*input.FiscalNetWeightKG*1000) / 1000
	}
	if input.FiscalGrossWeightKG != nil {
		if *input.FiscalGrossWeightKG < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Peso bruto nao pode ser negativo"})
			return
		}
		product.FiscalGrossWeightKG = math.Round(*input.FiscalGrossWeightKG*1000) / 1000
	}

	if err := database.DB.Save(&product).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao salvar pre-registro fiscal do produto"})
		return
	}

	c.JSON(http.StatusOK, product)
}

// ApplyProductFiscalDefaults fills missing fiscal pre-registration fields across all tenant products.
func (h *NFeHandler) ApplyProductFiscalDefaults(c *gin.Context) {
	tenantID := getTenantID(c)

	var fcfg models.TenantFiscalConfig
	if err := database.DB.Where("tenant_id = ?", tenantID).First(&fcfg).Error; err != nil {
		fcfg = defaultFiscalConfig(tenantID)
	}

	var body struct {
		OverwriteExisting bool `json:"overwrite_existing"`
	}
	_ = c.ShouldBindJSON(&body)

	var products []models.Product
	if err := database.DB.Where("tenant_id = ?", tenantID).Find(&products).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Erro ao listar produtos do tenant"})
		return
	}

	defaultNCM := firstNonEmpty(fcfg.DefaultNCM, "39264000")
	defaultCSOSN := firstNonEmpty(fcfg.DefaultCSOSN, "400")
	defaultUnit := strings.ToUpper(firstNonEmpty(fcfg.DefaultUnidade, "UN"))
	updated := 0

	for i := range products {
		p := &products[i]
		changed := false

		if body.OverwriteExisting || strings.TrimSpace(p.FiscalTitle) == "" {
			if strings.TrimSpace(p.Title) != "" && p.FiscalTitle != strings.TrimSpace(p.Title) {
				p.FiscalTitle = strings.TrimSpace(p.Title)
				changed = true
			}
		}
		if body.OverwriteExisting || strings.TrimSpace(p.FiscalEAN) == "" {
			if p.FiscalEAN != "SEM GTIN" {
				p.FiscalEAN = "SEM GTIN"
				changed = true
			}
		}
		if body.OverwriteExisting || strings.TrimSpace(p.FiscalNCM) == "" {
			if p.FiscalNCM != defaultNCM {
				p.FiscalNCM = defaultNCM
				changed = true
			}
		}
		if body.OverwriteExisting || strings.TrimSpace(p.FiscalCSOSN) == "" {
			if p.FiscalCSOSN != defaultCSOSN {
				p.FiscalCSOSN = defaultCSOSN
				changed = true
			}
		}
		if body.OverwriteExisting || strings.TrimSpace(p.FiscalUnit) == "" {
			if p.FiscalUnit != defaultUnit {
				p.FiscalUnit = defaultUnit
				changed = true
			}
		}
		if p.FiscalNetWeightKG <= 0 {
			if inferred := parseWeightToKG(p.Weight); inferred > 0 {
				p.FiscalNetWeightKG = inferred
				changed = true
			}
		}
		if p.FiscalGrossWeightKG <= 0 && p.FiscalNetWeightKG > 0 {
			p.FiscalGrossWeightKG = defaultGrossWeightKG(p.FiscalNetWeightKG)
			changed = true
		}

		if changed {
			if err := database.DB.Save(p).Error; err == nil {
				updated++
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"updated": updated,
		"total":   len(products),
	})
}

// parseWeightToKG parses strings like "150g", "0.15kg", "180 g", "0,095 kg" into kilograms.
func parseWeightToKG(raw string) float64 {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0
	}
	s = strings.ReplaceAll(s, ",", ".")
	isKG := strings.Contains(s, "kg")
	var num strings.Builder
	dotSeen := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= '0' && ch <= '9' {
			num.WriteByte(ch)
		} else if ch == '.' && !dotSeen && num.Len() > 0 {
			dotSeen = true
			num.WriteByte(ch)
		}
	}
	if num.Len() == 0 {
		return 0
	}
	val, err := strconv.ParseFloat(num.String(), 64)
	if err != nil || val <= 0 {
		return 0
	}
	if isKG {
		return math.Round(val*1000) / 1000
	}
	// Valores acima de 5 sem "kg" sao interpretados como gramas (ex: "180g" -> 0.180 kg)
	if strings.Contains(s, "g") || val > 5 {
		return math.Round((val/1000.0)*1000) / 1000
	}
	return math.Round(val*1000) / 1000
}

// defaultGrossWeightKG adds typical 3D packaging weight (+0.100 kg) to net weight.
func defaultGrossWeightKG(netKG float64) float64 {
	if netKG <= 0 {
		return 0
	}
	return math.Round((netKG+0.100)*1000) / 1000
}
