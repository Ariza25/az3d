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

func TestAmazonOAuthCallbackConsumesStateAndPersistsConnectedAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key := "12345678901234567890123456789012"
	t.Setenv("CREDENTIAL_ENCRYPTION_KEY", key)
	t.Setenv("AMAZON_CLIENT_ID", "amzn1.application-oa2-client.test")
	t.Setenv("AMAZON_CLIENT_SECRET", "amazon-client-secret-test")

	lwaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse LWA form: %v", err)
			return
		}
		if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "amz-oauth-code" {
			t.Errorf("unexpected LWA form: %v", r.Form)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "Atza|access-123",
			"refresh_token": "Atzr|refresh-456",
			"expires_in":    3600,
		})
	}))
	defer lwaServer.Close()
	t.Setenv("AMAZON_LWA_TOKEN_URL", lwaServer.URL)

	state := "amazon-single-use-state"
	mock := installMarketplaceOAuthMockDB(t)
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "marketplace_o_auth_sessions"`).
		WillReturnRows(sqlmock.NewRows([]string{
			"state_hash", "tenant_id", "provider", "encrypted_code_verifier", "expires_at", "used_at", "created_at",
		}).AddRow(hashMarketplaceOAuthState(state), uint(1), amazonProvider, "amazon_lwa_v2", now.Add(time.Minute), nil, now))
	mock.ExpectExec(`UPDATE "marketplace_o_auth_sessions" SET`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	mock.ExpectQuery(`SELECT .* FROM "marketplace_accounts"`).
		WillReturnError(gorm.ErrRecordNotFound)
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "marketplace_accounts"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(77))
	mock.ExpectCommit()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodGet,
		"/api/marketplaces/amazon/oauth/callback?state="+state+"&spapi_oauth_code=amz-oauth-code&selling_partner_id=A1SELLERBR",
		nil,
	)
	handler := NewMarketplaceHandler(&config.Config{
		CredentialEncryptionKey: key,
		FrontendBaseURL:         "https://app.az3d.test",
		Env:                     "production",
	})
	handler.AmazonOAuthCallback(ctx)

	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("callback status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	location := recorder.Header().Get("Location")
	if !strings.Contains(location, "marketplace_oauth=connected") || !strings.Contains(location, "provider=amazon") || !strings.Contains(location, "section=marketplaces") {
		t.Fatalf("unexpected callback redirect: %q", location)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
