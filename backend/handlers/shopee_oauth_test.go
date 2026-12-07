package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"az3d-backend/config"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestShopeeOAuthCallbackConsumesStateAndPersistsConnectedAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key := "12345678901234567890123456789012"
	t.Setenv("CREDENTIAL_ENCRYPTION_KEY", key)
	t.Setenv("SHOPEE_PARTNER_ID", "2057924")
	t.Setenv("SHOPEE_PARTNER_KEY", "test-shopee-partner-key")

	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/auth/token/get" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("partner_id") != "2057924" || r.URL.Query().Get("sign") == "" {
			t.Errorf("missing partner_id/sign in shopee token exchange: %s", r.URL.RawQuery)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode shopee token body: %v", err)
			return
		}
		if body["code"] != "shopee-auth-code" {
			t.Errorf("unexpected code in body: %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "shopee-access-123",
			"refresh_token": "shopee-refresh-456",
			"expire_in":     14400,
		})
	}))
	defer tokenServer.Close()
	t.Setenv("SHOPEE_API_BASE_URL", tokenServer.URL)

	state := "shopee-single-use-state"
	mock := installMarketplaceOAuthMockDB(t)
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "marketplace_o_auth_sessions"`).
		WillReturnRows(sqlmock.NewRows([]string{
			"state_hash", "tenant_id", "provider", "encrypted_code_verifier", "expires_at", "used_at", "created_at",
		}).AddRow(hashMarketplaceOAuthState(state), uint(1), shopeeProvider, "shopee_hmac_v2", now.Add(time.Minute), nil, now))
	mock.ExpectExec(`UPDATE "marketplace_o_auth_sessions" SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	mock.ExpectQuery(`SELECT .* FROM "marketplace_accounts"`).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "marketplace_accounts"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	mock.ExpectCommit()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/marketplaces/shopee/oauth/callback?state="+state+"&code=shopee-auth-code&shop_id=987654", nil)
	handler := NewMarketplaceHandler(&config.Config{
		CredentialEncryptionKey: key,
		FrontendBaseURL:         "https://app.az3d.test",
		Env:                     "production",
	})
	handler.ShopeeOAuthCallback(ctx)

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("callback status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	location := recorder.Header().Get("Location")
	if !strings.Contains(location, "marketplace_oauth=connected") || !strings.Contains(location, "provider=shopee") || !strings.Contains(location, "section=marketplaces") {
		t.Fatalf("unexpected callback redirect: %q", location)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
