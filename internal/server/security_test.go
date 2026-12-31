package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func loginTestUser(t *testing.T, srv *Server, username, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	req.RemoteAddr = "10.0.0.10:12345"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login as %s failed: %d %s", username, rec.Code, rec.Body.String())
	}
	cs := rec.Result().Cookies()
	if len(cs) == 0 {
		t.Fatalf("expected session cookie for %s", username)
	}
	return cs[0]
}

func TestEditorMCPTokenIsolationAndPrivilegedEndpointRestrictions(t *testing.T) {
	srv, adminCookie, _ := setupAuthedTestServer(t, true)

	// Create two projects.
	for _, p := range [][2]string{{"proj_a", "Project A"}, {"proj_b", "Project B"}} {
		b, _ := json.Marshal(map[string]string{"id": p[0], "name": p[1]})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewReader(b))
		req.AddCookie(adminCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create project %s failed: %d %s", p[0], rec.Code, rec.Body.String())
		}
	}

	// Create editor scoped only to proj_a.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{
		"username": "scoped_editor",
		"display_name": "Scoped Editor",
		"role": "editor",
		"project_ids": ["proj_a"],
		"password": "editor-password-1"
	}`))
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create editor failed: %d %s", rec.Code, rec.Body.String())
	}
	editorCookie := loginTestUser(t, srv, "scoped_editor", "editor-password-1")

	// 1. Editor cannot create global ("*") MCP token.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tokens?project=proj_a", bytes.NewBufferString(`{"name":"esc","project_id":"*"}`))
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor creating * token expected 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Editor cannot create MCP token for unauthorized project proj_b.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tokens?project=proj_a", bytes.NewBufferString(`{"name":"cross","project_id":"proj_b"}`))
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor creating proj_b token expected 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Editor CAN create token for authorized proj_a.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tokens?project=proj_a", bytes.NewBufferString(`{"name":"ok-a","project_id":"proj_a"}`))
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("editor creating proj_a token expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Admin creates a global ("*") token.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/tokens", bytes.NewBufferString(`{"name":"admin-global","project_id":"*"}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin creating * token expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var adminTok struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &adminTok)

	// 5. Editor listing tokens must NOT see admin's "*" token.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/tokens?project=proj_a", nil)
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor list tokens expected 200, got %d", rec.Code)
	}
	var tokList struct {
		Items []struct {
			ID        string `json:"id"`
			ProjectID string `json:"project_id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &tokList)
	for _, item := range tokList.Items {
		if item.ProjectID == "*" || item.ID == adminTok.Token.ID {
			t.Fatalf("editor should not see wildcard token: %+v", item)
		}
	}

	// 6. Editor cannot revoke admin's "*" token.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/tokens/"+adminTok.Token.ID+"?project=proj_a", nil)
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor revoking * token expected 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// 7. Editor is blocked from admin-only endpoints: datasource secrets & MCP agent install/uninstall.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/datasources/any_id/secrets"},
		{http.MethodPost, "/api/v1/mcp/agents/install"},
		{http.MethodPost, "/api/v1/mcp/agents/uninstall"},
	} {
		req = httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{"agent":"cursor"}`))
		req.AddCookie(editorCookie)
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("editor %s %s expected 403, got %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestNonAdminPasswordChangeRevokesOldSessions(t *testing.T) {
	srv, adminCookie, _ := setupAuthedTestServer(t, true)

	// Create editor user.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{
		"username": "alice",
		"role": "editor",
		"project_ids": ["default"],
		"password": "old-password-123"
	}`))
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create alice failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	oldCookie := loginTestUser(t, srv, "alice", "old-password-123")

	// Alice changes her own password.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/auth/password", bytes.NewBufferString(`{
		"current_password": "old-password-123",
		"new_password": "new-password-456"
	}`))
	req.AddCookie(oldCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice change password expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	cs := rec.Result().Cookies()
	if len(cs) == 0 {
		t.Fatalf("expected refreshed session cookie after password change")
	}
	newCookie := cs[0]

	// Old cookie is immediately invalidated.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req.AddCookie(oldCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("old cookie after non-admin password change expected 401, got %d", rec.Code)
	}

	// New cookie works.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req.AddCookie(newCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("new cookie after non-admin password change expected 200, got %d", rec.Code)
	}

	// Admin resets alice's password -> newCookie also becomes invalid.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/users/"+created.ID, bytes.NewBufferString(`{
		"password": "admin-reset-password-789"
	}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin reset alice password expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req.AddCookie(newCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("cookie after admin password reset expected 401, got %d", rec.Code)
	}
}

func TestAuditLogNoHeaderSpoofingAndRealLogoutActor(t *testing.T) {
	srv, adminCookie, _ := setupAuthedTestServer(t, true)

	// Create editor user.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{
		"username": "bob",
		"role": "editor",
		"project_ids": ["default"],
		"password": "bob-password-123"
	}`))
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create bob failed: %d", rec.Code)
	}
	bobCookie := loginTestUser(t, srv, "bob", "bob-password-123")

	// Bob saves a report while sending a forged X-Chartrun-Actor header.
	reportPayload := `{
		"name": "audit_test_rep",
		"title": "Audit Test",
		"panels": [{"pipeline_id": "p1", "col_span": 12}]
	}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/reports", bytes.NewBufferString(reportPayload))
	req.AddCookie(bobCookie)
	req.Header.Set("X-Chartrun-Actor", "forged_superadmin")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bob save report expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Bob logs out.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(bobCookie)
	req.Header.Set("X-Chartrun-Actor", "forged_superadmin")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob logout expected 200, got %d", rec.Code)
	}

	// Admin reads audit logs and checks actor attribution.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs?limit=50", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/audit-logs expected 200, got %d", rec.Code)
	}
	var resp struct {
		Items []struct {
			Actor  string `json:"actor"`
			Action string `json:"action"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)

	var foundReportSave, foundLogout bool
	for _, it := range resp.Items {
		if it.Actor == "forged_superadmin" {
			t.Fatalf("audit log accepted spoofed X-Chartrun-Actor header: %+v", it)
		}
		if it.Action == "report.save" && it.Actor == "bob" {
			foundReportSave = true
		}
		if it.Action == "auth.logout" && it.Actor == "bob" {
			foundLogout = true
		}
	}
	if !foundReportSave {
		t.Fatalf("expected report.save audit entry by bob, got %+v", resp.Items)
	}
	if !foundLogout {
		t.Fatalf("expected auth.logout audit entry by bob, got %+v", resp.Items)
	}

	// Verify server-side pagination returns exact total, total_pages, and non-overlapping slices.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs?page=1&page_size=2", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/audit-logs page 1 expected 200, got %d", rec.Code)
	}
	var page1 struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total      int `json:"total"`
		Page       int `json:"page"`
		PageSize   int `json:"page_size"`
		TotalPages int `json:"total_pages"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &page1)
	if page1.Total < 4 || len(page1.Items) != 2 || page1.Page != 1 || page1.PageSize != 2 || page1.TotalPages < 2 {
		t.Fatalf("unexpected page 1 response: %+v", page1)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs?page=2&page_size=2", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/audit-logs page 2 expected 200, got %d", rec.Code)
	}
	var page2 struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total int `json:"total"`
		Page  int `json:"page"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &page2)
	if page2.Total != page1.Total || page2.Page != 2 || len(page2.Items) == 0 {
		t.Fatalf("unexpected page 2 response: %+v", page2)
	}
	if page2.Items[0].ID == page1.Items[0].ID || page2.Items[0].ID == page1.Items[1].ID {
		t.Fatalf("page 2 overlapped with page 1: p1=%+v p2=%+v", page1.Items, page2.Items)
	}
}

func TestLoginRateLimiterAndReset(t *testing.T) {
	srv, _, _ := setupAuthedTestServer(t, false)

	// 10 consecutive failed logins from same IP return 401.
	for i := 0; i < loginMaxFailures; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"wrong-password"}`))
		req.RemoteAddr = "192.0.2.50:5555"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, rec.Code)
		}
	}

	// 11th attempt from same IP is rate limited with 429 + Retry-After.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"test-password-123"}`))
	req.RemoteAddr = "192.0.2.50:5555"
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("11th attempt expected 429, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}

	// Different IP is unaffected and can log in cleanly.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"test-password-123"}`))
	req.RemoteAddr = "192.0.2.99:5555"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("other IP login expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestValidateOutboundURLSSRFGuard(t *testing.T) {
	mk := func(scheme, host, path string) string { return scheme + "://" + host + path }

	blocked := []string{
		mk("http", "169.254.169.254", "/latest/meta-data/"),
		mk("http", "metadata.google.internal", "/computeMetadata/v1/"),
		mk("http", "100.100.100.200", "/latest/meta-data/"),
		mk("http", "0.0.0.0:8080", "/hook"),
		mk("http", "[::]", "/hook"),
		mk("http", "[fe80::1]", "/hook"),
		mk("file", "", "/etc/passwd"),
		mk("ftp", "example.com", "/file"),
		"",
	}
	for _, u := range blocked {
		if err := validateOutboundURL(u); err == nil {
			t.Errorf("expected outbound URL %q to be blocked, but it was allowed", u)
		}
	}

	allowed := []string{
		mk("https", "open.feishu.cn", "/open-apis/bot/v2/hook/abc123"),
		mk("https", "hooks.slack.com", "/services/T00/B00/XXX"),
		mk("http", "127.0.0.1:11434", "/v1"),
		mk("http", "localhost:8080", "/webhook"),
	}
	for _, u := range allowed {
		if err := validateOutboundURL(u); err != nil {
			t.Errorf("expected outbound URL %q to be allowed, got error: %v", u, err)
		}
	}
}

func TestSecurityHeadersAndDynamicSecureCookie(t *testing.T) {
	srv, _, _ := setupAuthedTestServer(t, false)

	// Security headers present on normal response.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("missing X-Frame-Options: SAMEORIGIN")
	}
	if rec.Header().Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
		t.Fatalf("missing Referrer-Policy")
	}

	// Plain HTTP login -> Secure=false.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"test-password-123"}`))
	req.RemoteAddr = "10.0.1.1:1111"
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("http login failed: %d", rec.Code)
	}
	if rec.Result().Cookies()[0].Secure {
		t.Fatalf("plain HTTP login should not set Secure cookie")
	}

	// HTTPS behind reverse proxy (X-Forwarded-Proto: https) -> Secure=true.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"username":"admin","password":"test-password-123"}`))
	req.RemoteAddr = "10.0.1.2:1111"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("https login failed: %d", rec.Code)
	}
	if !rec.Result().Cookies()[0].Secure {
		t.Fatalf("HTTPS login (X-Forwarded-Proto: https) must set Secure cookie")
	}
}

func TestDeleteWorkspacePipelineAndProjectPurgeFiles(t *testing.T) {
	srv, adminCookie, _ := setupAuthedTestServer(t, true)

	// Create project proj_clean.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewBufferString(`{"id":"proj_clean","name":"Clean Me"}`))
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create proj_clean failed: %d %s", rec.Code, rec.Body.String())
	}

	// Create a pipeline directory & snapshot directory in proj_clean.
	pipeDir := filepath.Join(srv.workspaceDir, "projects", "proj_clean", "pipelines", "sample_chart")
	if err := os.MkdirAll(pipeDir, 0o755); err != nil {
		t.Fatalf("mkdir pipeDir: %v", err)
	}
	pipeFile := filepath.Join(pipeDir, "pipeline.yaml")
	if err := os.WriteFile(pipeFile, []byte("name: sample_chart\n"), 0o644); err != nil {
		t.Fatalf("write pipeFile: %v", err)
	}
	snapDir := filepath.Join(srv.dataDir, "snapshots", "proj_clean", "sample_chart")
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		t.Fatalf("mkdir snapDir: %v", err)
	}

	// 1. Delete single pipeline.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/pipelines/sample_chart?project=proj_clean", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE pipeline expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(pipeDir); !os.IsNotExist(err) {
		t.Fatalf("expected pipeline dir to be removed, stat err=%v", err)
	}
	if _, err := os.Stat(snapDir); !os.IsNotExist(err) {
		t.Fatalf("expected pipeline snapshot dir to be removed, stat err=%v", err)
	}

	// 2. Delete project with ?purge_files=true removes project workspace & snapshot dirs.
	projDir := filepath.Join(srv.workspaceDir, "projects", "proj_clean")
	projSnapDir := filepath.Join(srv.dataDir, "snapshots", "proj_clean")
	if err := os.MkdirAll(projSnapDir, 0o755); err != nil {
		t.Fatalf("mkdir projSnapDir: %v", err)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/projects/proj_clean?purge_files=true", nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE project purge_files expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(projDir); !os.IsNotExist(err) {
		t.Fatalf("expected project workspace dir to be purged, stat err=%v", err)
	}
	if _, err := os.Stat(projSnapDir); !os.IsNotExist(err) {
		t.Fatalf("expected project snapshot dir to be purged, stat err=%v", err)
	}
}
