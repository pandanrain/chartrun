package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMandatoryPasswordAuthAndRenderToken(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	srv := New(Config{
		DataDir:      dataDir,
		WorkspaceDir: wsDir,
	})

	// 1. Before setup: initialized=false, authenticated=false, management APIs return 401.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status expected 200, got %d", rec.Code)
	}
	var st struct {
		Initialized   bool `json:"initialized"`
		Authenticated bool `json:"authenticated"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Initialized || st.Authenticated {
		t.Fatalf("expected uninitialized & unauthenticated, got %+v", st)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/license", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /license expected 401, got %d", rec.Code)
	}

	// 2. Setup with short password fails.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"password":"short"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short setup password expected 400, got %d", rec.Code)
	}

	// 3. Setup with valid password succeeds and sets chartrun_session cookie.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"password":"my-strong-pass"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookieName {
		t.Fatalf("expected %s cookie, got %+v", sessionCookieName, cookies)
	}
	sessionCookie := cookies[0]

	// 4. Second setup call is rejected with 409.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"password":"another-pass"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate setup expected 409, got %d", rec.Code)
	}

	// 5. Management API succeeds with session cookie.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated /license expected 200, got %d", rec.Code)
	}

	// 6. Change password rotates session secret and issues a new cookie; old cookie becomes invalid.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", bytes.NewBufferString(`{"current_password":"my-strong-pass","new_password":"new-strong-pass"}`))
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("change password expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	newCookie := rec.Result().Cookies()[0]

	req = httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("old cookie after password change expected 401, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req.AddCookie(newCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("new cookie after password change expected 200, got %d", rec.Code)
	}

	// 7. Ephemeral render_token is allowed strictly on preview endpoints, NOT on other management endpoints.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/license?render_token="+srv.RenderToken(), nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("render_token on /license expected 401, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/reports/missing_report/preview?render_token="+srv.RenderToken(), nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("render_token on report preview expected 404 (passed auth), got %d", rec.Code)
	}
}
