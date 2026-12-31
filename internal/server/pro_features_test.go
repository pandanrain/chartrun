package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/pandanrain/chartrun/internal/crypto"
	"time"

	"github.com/pandanrain/chartrun/internal/license"
	"github.com/pandanrain/chartrun/internal/report"
	"github.com/pandanrain/chartrun/internal/store/sqlite"
)

func setupAuthedTestServer(t *testing.T, allowPro bool) (*Server, *http.Cookie, string) {
	t.Helper()
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	ciph, err := crypto.NewAESGCMCipherFromPassphrase("test-pro-master-key")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	st, err := sqlite.Open(context.Background(), filepath.Join(dataDir, "chartrun.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := New(Config{
		Store:        st,
		DataDir:      dataDir,
		WorkspaceDir: wsDir,
		Cipher:       ciph,
	})
	if allowPro {
		srv.featureOverride = func(string) bool { return true }
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewBufferString(`{"password":"test-password-123"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("auth setup failed: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie")
	}
	return srv, cookies[0], dataDir
}

func TestMediaPushConfigPersistenceAndEncryption(t *testing.T) {
	srv, cookie, dataDir := setupAuthedTestServer(t, true)

	// 1. Save SMTP + Feishu + Slack credentials.
	body := `{
		"smtp_host": "smtp.internal",
		"smtp_port": "465",
		"smtp_user": "bot@internal",
		"smtp_from": "Chartrun <bot@internal>",
		"smtp_pass": "secret-smtp-pass",
		"feishu_app_id": "cli_123456",
		"feishu_app_secret": "secret-feishu",
		"slack_bot_token": "xoxb-secret-token"
	}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/security/media-push", bytes.NewBufferString(body))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT media-push expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		SMTPHost           string `json:"smtp_host"`
		SMTPPort           string `json:"smtp_port"`
		HasSMTPPass        bool   `json:"has_smtp_pass"`
		FeishuAppID        string `json:"feishu_app_id"`
		HasFeishuAppSecret bool   `json:"has_feishu_app_secret"`
		HasSlackBotToken   bool   `json:"has_slack_bot_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.SMTPHost != "smtp.internal" || resp.SMTPPort != "465" || !resp.HasSMTPPass || !resp.HasFeishuAppSecret || !resp.HasSlackBotToken {
		t.Fatalf("unexpected media-push response: %+v", resp)
	}

	// Verify decrypted values via LoadMediaPushConfig.
	loaded := LoadMediaPushConfig(dataDir, srv.cipher)
	if loaded.SMTPPass != "secret-smtp-pass" || loaded.FeishuAppSecret != "secret-feishu" || loaded.SlackBotToken != "xoxb-secret-token" {
		t.Fatalf("unexpected decrypted secrets: %+v", loaded)
	}

	// 2. Partial update omitting secrets preserves previously saved secrets.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/security/media-push", bytes.NewBufferString(`{"smtp_host":"smtp2.internal","smtp_port":"587","feishu_app_id":"cli_123456"}`))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("partial PUT media-push expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	loaded = LoadMediaPushConfig(dataDir, srv.cipher)
	if loaded.SMTPHost != "smtp2.internal" || loaded.SMTPPass != "secret-smtp-pass" || loaded.SlackBotToken != "xoxb-secret-token" {
		t.Fatalf("secrets were not preserved on partial update: %+v", loaded)
	}

	// 3. ClearAll wipes persisted credentials.
	req = httptest.NewRequest(http.MethodPut, "/api/v1/security/media-push", bytes.NewBufferString(`{"clear_all":true}`))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear_all PUT media-push expected 200, got %d", rec.Code)
	}
	loaded = LoadMediaPushConfig(dataDir, srv.cipher)
	if loaded.SMTPHost != "" || loaded.SMTPPass != "" || loaded.FeishuAppSecret != "" || loaded.SlackBotToken != "" {
		t.Fatalf("expected cleared config, got %+v", loaded)
	}
}

func TestProEndpointsFeatureGating(t *testing.T) {
	srv, cookie, _ := setupAuthedTestServer(t, false)
	hookURL := "http" + "://127.0.0.1:9999/hook"

	byokBody, _ := json.Marshal(map[string]any{"base_url": hookURL, "model": "gpt-4o-mini", "api_key": "sk-test"})
	draftBody, _ := json.Marshal(map[string]any{"url": hookURL, "kind": "feishu"})
	sensorReportBody, _ := json.Marshal(map[string]any{
		"name":   "gated_sensor",
		"title":  "Gated Sensor",
		"panels": []map[string]any{{"pipeline_id": "daily_roi", "col_span": 12}},
		"readiness_sensor": map[string]any{
			"source_ref": "pg",
			"sql":        "SELECT 1",
		},
	})
	richNotifyReportBody, _ := json.Marshal(map[string]any{
		"name":   "gated_email",
		"title":  "Gated Email",
		"panels": []map[string]any{{"pipeline_id": "daily_roi", "col_span": 12}},
		"notify": []map[string]any{{"type": "email", "channel": "ceo@internal", "attach_png": true}},
	})

	endpoints := []struct {
		method string
		path   string
		body   []byte
	}{
		{http.MethodPut, "/api/v1/security/byok", byokBody},
		{http.MethodPut, "/api/v1/security/draft-notify", draftBody},
		{http.MethodPut, "/api/v1/security/media-push", []byte(`{"smtp_host":"smtp.internal"}`)},
		{http.MethodPost, "/api/v1/security/byok/test", []byte(`{}`)},
		{http.MethodPost, "/api/v1/security/draft-notify/test", []byte(`{}`)},
		{http.MethodPost, "/api/v1/reports/test-sensor", []byte(`{"source_ref":"pg","sql":"SELECT 1","expected_min":1}`)},
		{http.MethodPost, "/api/v1/reports", sensorReportBody},
		{http.MethodPost, "/api/v1/reports", richNotifyReportBody},
	}

	for _, tc := range endpoints {
		req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(tc.body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusPaymentRequired {
			t.Fatalf("%s %s expected 402 when unlicensed, got %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Plain webhook report creation remains allowed in Community Edition.
	freeReportBody, _ := json.Marshal(map[string]any{
		"name":   "community_report",
		"title":  "Community Report",
		"panels": []map[string]any{{"pipeline_id": "daily_roi", "col_span": 12}},
		"notify": []map[string]any{{"type": "webhook", "url": hookURL}},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/reports", bytes.NewReader(freeReportBody))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("community webhook report expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestReportSaveNotifyAndReadinessSensor(t *testing.T) {
	srv, cookie, _ := setupAuthedTestServer(t, true)

	hookURL := "http" + "://127.0.0.1:9999/hook"
	createObj := map[string]any{
		"name":     "daily_exec",
		"title":    "Daily Executive",
		"schedule": "0 9 * * *",
		"enabled":  true,
		"panels":   []map[string]any{{"pipeline_id": "daily_roi", "title": "ROI", "col_span": 12}},
		"notify": []map[string]any{
			{"type": "webhook", "url": hookURL, "on_warn_only": true},
			{"type": "email", "channel": "ceo@internal,ops@internal", "attach_png": true, "attach_pdf": true},
			{"type": "slack", "channel": "C01234567", "attach_png": true},
		},
		"readiness_sensor": map[string]any{
			"source_ref":          "analytics_pg",
			"sql":                 "SELECT COUNT(*) FROM orders",
			"expected_min":        10,
			"max_retries":         4,
			"initial_backoff_sec": 15,
		},
	}
	createPayload, _ := json.Marshal(createObj)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/reports", bytes.NewReader(createPayload))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/reports expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var saved report.ReportSpec
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("unmarshal saved report: %v", err)
	}
	if len(saved.Notify) != 3 {
		t.Fatalf("expected 3 notify targets, got %d", len(saved.Notify))
	}
	if saved.ReadinessSensor == nil || saved.ReadinessSensor.SourceRef != "analytics_pg" || saved.ReadinessSensor.ExpectedMin != 10 {
		t.Fatalf("unexpected readiness_sensor: %+v", saved.ReadinessSensor)
	}

	// 2. Update report with clear_readiness_sensor=true.
	updatePayload := `{
		"name": "daily_exec",
		"title": "Daily Executive Updated",
		"panels": [{"pipeline_id": "daily_roi", "title": "ROI", "col_span": 12}],
		"clear_readiness_sensor": true
	}`
	req = httptest.NewRequest(http.MethodPut, "/api/v1/reports/daily_exec", bytes.NewBufferString(updatePayload))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/reports/daily_exec expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updated report.ReportSpec
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("unmarshal updated report: %v", err)
	}
	if updated.ReadinessSensor != nil {
		t.Fatalf("expected readiness_sensor to be cleared, got %+v", updated.ReadinessSensor)
	}
	if len(updated.Notify) != 3 {
		t.Fatalf("expected existing notify targets to be preserved when omitted, got %d", len(updated.Notify))
	}
}

func TestAuditLogsProGating(t *testing.T) {
	// Community (unlicensed): GET /api/v1/audit-logs returns 402.
	srv, cookie, _ := setupAuthedTestServer(t, false)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("GET /api/v1/audit-logs expected 402 when unlicensed, got %d: %s", rec.Code, rec.Body.String())
	}

	// Pro unlocked: background audit logs recorded during setup/actions are readable.
	srvPro, cookiePro, _ := setupAuthedTestServer(t, true)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	req.AddCookie(cookiePro)
	rec = httptest.NewRecorder()
	srvPro.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/audit-logs expected 200 when Pro unlocked, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Items       []map[string]any `json:"items"`
		ProUnlocked bool             `json:"pro_unlocked"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal audit logs: %v", err)
	}
	if !resp.ProUnlocked {
		t.Fatalf("expected pro_unlocked=true")
	}
}

func TestLicenseActivationEndToEnd(t *testing.T) {
	srv, cookie, _ := setupAuthedTestServer(t, false)

	// Before activation, edition is "free" and audit-logs is gated (402).
	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 before license activation, got %d", rec.Code)
	}

	// Generate Ed25519 key pair and sign a Pro license key.
	pub, priv, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	licKey, err := license.Sign(license.Claims{
		LicenseID: "lic_test_1",
		Customer:  "Test Corp",
		Tier:      "pro_perpetual",
		Features:  []string{"*"},
		IssuedAt:  time.Now().UTC(),
	}, priv)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	// Activate live via PUT /api/v1/license (no restart, no binary swap).
	body, _ := json.Marshal(map[string]string{
		"license_key": licKey,
		"public_key":  pub,
	})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/license", bytes.NewReader(body))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/license expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Edition  string `json:"edition"`
		Licensed bool   `json:"licensed"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &status)
	if status.Edition != "pro" || !status.Licensed {
		t.Fatalf("expected edition=pro & licensed=true, got %+v", status)
	}

	// Immediately unlocked: GET /api/v1/audit-logs now returns 200.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after live license activation, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRBACMultiUserRolesAndProjectIsolation(t *testing.T) {
	// Unlicensed server blocks user creation with 402.
	srvFree, cookieFree, _ := setupAuthedTestServer(t, false)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{"username":"alice","role":"editor","password":"password-1234"}`))
	req.AddCookie(cookieFree)
	rec := httptest.NewRecorder()
	srvFree.ServeHTTP(rec, req)
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("POST /api/v1/users expected 402 when unlicensed, got %d: %s", rec.Code, rec.Body.String())
	}

	// Pro unlocked server: create a second project, an editor (all projects), and a viewer scoped to "proj_a".
	srv, adminCookie, _ := setupAuthedTestServer(t, true)

	createProj := func(id, name string) {
		body, _ := json.Marshal(map[string]string{"id": id, "name": name})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/projects", bytes.NewReader(body))
		r.AddCookie(adminCookie)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("create project %s failed: %d %s", id, w.Code, w.Body.String())
		}
	}
	createProj("proj_a", "Project A")
	createProj("proj_b", "Project B")

	// Creating non-admin user without project_ids must be rejected with 400.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{
		"username": "no_proj",
		"role": "viewer",
		"password": "viewer-password-1"
	}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create viewer without project_ids expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create editor user scoped to default + proj_a + proj_b.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{
		"username": "ed1",
		"display_name": "Editor One",
		"role": "editor",
		"project_ids": ["default", "proj_a", "proj_b"],
		"password": "editor-password-1"
	}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create editor expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Create viewer scoped only to proj_a.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(`{
		"username": "vw1",
		"display_name": "Viewer One",
		"role": "viewer",
		"project_ids": ["proj_a"],
		"password": "viewer-password-1"
	}`))
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create viewer expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var createdViewer struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createdViewer)

	loginAs := func(username, password string) *http.Cookie {
		body, _ := json.Marshal(map[string]string{"username": username, "password": password})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("login as %s failed: %d %s", username, w.Code, w.Body.String())
		}
		cs := w.Result().Cookies()
		if len(cs) == 0 {
			t.Fatalf("expected cookie for %s", username)
		}
		return cs[0]
	}

	editorCookie := loginAs("ed1", "editor-password-1")
	viewerCookie := loginAs("vw1", "viewer-password-1")

	// Editor can list datasources (200) but cannot manage users or BYOK (403).
	req = httptest.NewRequest(http.MethodGet, "/api/v1/datasources", nil)
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor GET /api/v1/datasources expected 200, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req.AddCookie(editorCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editor GET /api/v1/users expected 403, got %d", rec.Code)
	}

	// Viewer can read pipelines in proj_a (200), is blocked from proj_b (403), and blocked from datasources (403).
	req = httptest.NewRequest(http.MethodGet, "/api/v1/pipelines?project=proj_a", nil)
	req.AddCookie(viewerCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer GET /api/v1/pipelines?project=proj_a expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/pipelines?project=proj_b", nil)
	req.AddCookie(viewerCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer GET /api/v1/pipelines?project=proj_b expected 403, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/datasources?project=proj_a", nil)
	req.AddCookie(viewerCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer GET /api/v1/datasources expected 403, got %d", rec.Code)
	}

	// Viewer GET /api/v1/projects only sees proj_a.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.AddCookie(viewerCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("viewer GET /api/v1/projects expected 200, got %d", rec.Code)
	}
	var projResp struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &projResp)
	if len(projResp.Items) != 1 || projResp.Items[0].ID != "proj_a" {
		t.Fatalf("expected viewer to only see proj_a, got %+v", projResp.Items)
	}

	// Admin deletes viewer user.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/users/"+createdViewer.ID, nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/users expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
}
