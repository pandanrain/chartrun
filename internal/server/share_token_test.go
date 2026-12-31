package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestShareTokenSignVerifyAndScope(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	secret := "test-share-secret-0123456789abcdef"

	tok := SignShareToken(secret, "gochat-prod", "report", "call_1v1_quality_7d", now.Add(time.Hour))
	if tok == "" {
		t.Fatalf("expected non-empty share token")
	}

	// Exact match passes
	if !VerifyShareToken(secret, tok, "gochat-prod", "report", "call_1v1_quality_7d", now) {
		t.Fatalf("expected exact match to pass verification")
	}
	// Wrong project rejected
	if VerifyShareToken(secret, tok, "other-proj", "report", "call_1v1_quality_7d", now) {
		t.Fatalf("expected wrong project to be rejected")
	}
	// Wrong kind rejected
	if VerifyShareToken(secret, tok, "gochat-prod", "pipeline", "call_1v1_quality_7d", now) {
		t.Fatalf("expected wrong kind to be rejected")
	}
	// Wrong target rejected
	if VerifyShareToken(secret, tok, "gochat-prod", "report", "other_report", now) {
		t.Fatalf("expected wrong report name to be rejected")
	}
	// Expired token rejected
	if VerifyShareToken(secret, tok, "gochat-prod", "report", "call_1v1_quality_7d", now.Add(2*time.Hour)) {
		t.Fatalf("expected expired token to be rejected")
	}
	// Tampered token rejected
	if VerifyShareToken(secret, tok+"a", "gochat-prod", "report", "call_1v1_quality_7d", now) {
		t.Fatalf("expected tampered token to be rejected")
	}
}

func TestShareTokenAuthMiddlewareScoping(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	if _, err := SaveAdminPassword(dataDir, "super-secret-password"); err != nil {
		t.Fatalf("SaveAdminPassword: %v", err)
	}

	srv := New(Config{
		WorkspaceDir: wsDir,
		DataDir:      dataDir,
		PublicURL:    "https://bi.example.com",
	})

	shareURL := srv.BuildShareURL("gochat-prod", "report", "call_1v1_quality_7d")
	parsed, err := url.Parse(shareURL)
	if err != nil {
		t.Fatalf("parse share URL: %v", err)
	}
	if parsed.Path != "/share" {
		t.Fatalf("expected /share path, got %q", parsed.Path)
	}
	tok := parsed.Query().Get("share_token")
	if tok == "" {
		t.Fatalf("expected share_token query param in %q", shareURL)
	}

	// 1. Valid token on its exact report preview passes auth (reaches handler -> 404 since workspace has no report file, NOT 401).
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/call_1v1_quality_7d/preview?project=gochat-prod&share_token="+url.QueryEscape(tok), nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
		t.Fatalf("expected valid scoped share_token to pass auth, got HTTP %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Same token on a different report MUST be rejected with 401.
	reqOther := httptest.NewRequest(http.MethodGet, "/api/v1/reports/other_report/preview?project=gochat-prod&share_token="+url.QueryEscape(tok), nil)
	recOther := httptest.NewRecorder()
	srv.ServeHTTP(recOther, reqOther)
	if recOther.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched report, got HTTP %d", recOther.Code)
	}

	// 3. Same token on a different project MUST be rejected with 401.
	reqOtherProj := httptest.NewRequest(http.MethodGet, "/api/v1/reports/call_1v1_quality_7d/preview?project=default&share_token="+url.QueryEscape(tok), nil)
	recOtherProj := httptest.NewRecorder()
	srv.ServeHTTP(recOtherProj, reqOtherProj)
	if recOtherProj.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched project, got HTTP %d", recOtherProj.Code)
	}

	// 4. Same token on a management endpoint MUST be rejected with 401.
	reqMgmt := httptest.NewRequest(http.MethodGet, "/api/v1/reports?project=gochat-prod&share_token="+url.QueryEscape(tok), nil)
	recMgmt := httptest.NewRecorder()
	srv.ServeHTTP(recMgmt, reqMgmt)
	if recMgmt.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for non-preview endpoint, got HTTP %d", recMgmt.Code)
	}
}
