package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"az3d-backend/config"
	"az3d-backend/internal/fiscal"

	"github.com/gin-gonic/gin"
)

type fakeFiscalRunner struct {
	healthRes  *fiscal.HealthResult
	previewRes *fiscal.PreviewResult
	previewErr error
	emitRes    *fiscal.EmitResult
	emitErr    error
	cancelRes  *fiscal.CancelResult
	cancelErr  error
	pdfBytes   []byte
	pdfErr     error
}

func (f *fakeFiscalRunner) Health(_ context.Context) (*fiscal.HealthResult, error) {
	if f.healthRes != nil {
		return f.healthRes, nil
	}
	return &fiscal.HealthResult{OK: true, PHPVersion: "8.3.10", VendorInstalled: true, DetectedScheme: "PL_010_V1.30"}, nil
}

func (f *fakeFiscalRunner) Preview(_ context.Context, _ fiscal.PreviewRequest) (*fiscal.PreviewResult, error) {
	if f.previewRes != nil || f.previewErr != nil {
		return f.previewRes, f.previewErr
	}
	return &fiscal.PreviewResult{
		OK:         true,
		Chave:      "41261255742577000160550050000000011749281630",
		XMLPreview: "<NFe><infNFe/></NFe>",
		PDFBase64:  "JVBERi0xLjQ=",
	}, nil
}

func (f *fakeFiscalRunner) Emit(_ context.Context, _ fiscal.EmitRequest) (*fiscal.EmitResult, error) {
	return f.emitRes, f.emitErr
}

func (f *fakeFiscalRunner) Cancel(_ context.Context, _ fiscal.CancelRequest) (*fiscal.CancelResult, error) {
	if f.cancelRes != nil || f.cancelErr != nil {
		return f.cancelRes, f.cancelErr
	}
	return &fiscal.CancelResult{
		OK:                    true,
		CStat:                 "135",
		Motivo:                "Evento registrado e vinculado a NF-e",
		ProtocoloCancelamento: "141260000000999",
		XMLCancelamento:       "<procEventoNFe/>",
	}, nil
}

func (f *fakeFiscalRunner) RenderDANFE(_ context.Context, _ string, _ string) ([]byte, error) {
	return f.pdfBytes, f.pdfErr
}

func TestNFeHealthEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		CredentialEncryptionKey: "12345678901234567890123456789012",
	}
	h := NewNFeHandlerWithRunner(cfg, &fakeFiscalRunner{})

	r := gin.New()
	r.GET("/api/admin/nfe/health", h.GetHealth)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/nfe/health", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("esperava 200, obteve %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("json invalido: %v", err)
	}
	if body["ok"] != true || body["encryption_configured"] != true {
		t.Fatalf("payload inesperado: %+v", body)
	}
}

func TestNFeLookupCEPEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	viaCEP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cep":"01001-000","logradouro":"Praca da Se","bairro":"Se","localidade":"Sao Paulo","uf":"SP","ibge":"3550308"}`))
	}))
	defer viaCEP.Close()

	h := NewNFeHandlerWithRunner(&config.Config{}, &fakeFiscalRunner{})
	h.cepBaseURL = viaCEP.URL

	r := gin.New()
	r.GET("/api/admin/nfe/cep/:cep", h.LookupCEP)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/nfe/cep/01001-000", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("esperava 200, obteve %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("json invalido: %v", err)
	}
	if body["cmun"] != "3550308" || body["uf"] != "SP" || body["cep"] != "01001000" {
		t.Fatalf("resposta CEP inesperada: %+v", body)
	}
}

func TestValidateEmitterConfigRequiresMEIFieldsAndCert(t *testing.T) {
	incomplete := defaultFiscalConfig(1)
	if incomplete.Serie != 5 || incomplete.DefaultNCM != "39264000" || incomplete.DefaultCSOSN != "400" || incomplete.UF != "PR" {
		t.Fatalf("defaults MEI PR inesperados: serie=%d ncm=%s csosn=%s uf=%s",
			incomplete.Serie, incomplete.DefaultNCM, incomplete.DefaultCSOSN, incomplete.UF)
	}
	err := validateEmitterConfig(&incomplete)
	if err == nil || !strings.Contains(err.Error(), "Certificado Digital A1") {
		t.Fatalf("esperava erro de certificado ausente, obteve: %v", err)
	}

	complete := incomplete
	complete.EncryptedCertificatePFX = "enc_pfx"
	complete.EncryptedCertificatePass = "enc_pass"
	if err := validateEmitterConfig(&complete); err != nil {
		t.Fatalf("config completa nao deveria falhar: %v", err)
	}
}

func TestParseWeightToKG(t *testing.T) {
	if got := parseWeightToKG("150g"); got != 0.15 {
		t.Fatalf("esperava 0.15, obteve %v", got)
	}
	if got := parseWeightToKG("0,250 kg"); got != 0.25 {
		t.Fatalf("esperava 0.25, obteve %v", got)
	}
	if got := defaultGrossWeightKG(0.15); got != 0.25 {
		t.Fatalf("esperava peso bruto 0.25, obteve %v", got)
	}
}

func TestNFePreviewEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewNFeHandlerWithRunner(&config.Config{}, &fakeFiscalRunner{})

	r := gin.New()
	r.POST("/api/admin/nfe/preview", h.Preview)

	payload := `{
		"destinatario": {
			"nome": "Cliente Teste",
			"cpf_cnpj": "12345678909",
			"endereco": {
				"cep": "01001000",
				"logradouro": "Praca da Se",
				"numero": "10",
				"bairro": "Se",
				"cmun": "3550308",
				"municipio": "Sao Paulo",
				"uf": "SP"
			}
		},
		"itens": [
			{
				"codigo": "VASO-ART-BEG",
				"descricao": "Decoracao Para Casa Vasinho Pernas Articuladas",
				"ncm": "39264000",
				"csosn": "400",
				"unidade": "UN",
				"quantidade": 2,
				"valor_unitario": 39.90,
				"peso_liquido_kg": 0.15,
				"peso_bruto_kg": 0.25
			}
		],
		"pagamento": {
			"tipo": "17"
		}
	}`

	req := httptest.NewRequest(http.MethodPost, "/api/admin/nfe/preview", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("esperava 200, obteve %d: %s", rec.Code, rec.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("json invalido: %v", err)
	}
	if body["serie"] != float64(5) || body["valor_total"] != 79.8 || body["peso_liquido_kg"] != 0.3 || body["peso_bruto_kg"] != 0.5 {
		t.Fatalf("totais inesperados no preview: %+v", body)
	}
	if body["engine_rendered"] != true || body["pdf_base64"] != "JVBERi0xLjQ=" {
		t.Fatalf("preview do motor PHP inesperado: %+v", body)
	}
}

func TestParseMonthRangeBRT(t *testing.T) {
	start, end, err := parseMonthRangeBRT("2026-12")
	if err != nil {
		t.Fatalf("esperava mes valido, obteve erro: %v", err)
	}
	if start.Format("2006-01-02T15:04:05Z") != "2026-12-01T03:00:00Z" {
		t.Fatalf("inicio BRT->UTC inesperado: %s", start.Format("2006-01-02T15:04:05Z"))
	}
	if end.Format("2006-01-02T15:04:05Z") != "2027-01-01T03:00:00Z" {
		t.Fatalf("fim BRT->UTC inesperado: %s", end.Format("2006-01-02T15:04:05Z"))
	}
	if _, _, err := parseMonthRangeBRT("2026-13"); err == nil {
		t.Fatalf("esperava erro para mes invalido")
	}
}
