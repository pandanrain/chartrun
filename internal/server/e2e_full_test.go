package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/chartrun/internal/cache"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/crypto"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/federation"
	"github.com/pandanrain/chartrun/internal/report"
	"github.com/pandanrain/chartrun/internal/sqlguard"
	"github.com/pandanrain/chartrun/internal/store/sqlite"
	"github.com/pandanrain/chartrun/internal/workspace"
)

type mockRoundTripFunc func(*http.Request) (*http.Response, error)

func (f mockRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type e2eHarness struct {
	t            *testing.T
	srv          *Server
	store        *sqlite.Store
	wsDir        string
	dataDir      string
	bizDBPath    string
	mu           sync.Mutex
	webhookCalls []capturedWebhook
	webhookResp  func(*http.Request) (*http.Response, error)
}

type capturedWebhook struct {
	URL  string
	Body map[string]any
	Raw  string
}

func newE2EHarness(t *testing.T) *e2eHarness {
	t.Helper()
	tmp := t.TempDir()
	wsDir := filepath.Join(tmp, "workspace")
	dataDir := filepath.Join(tmp, "data")
	dbPath := filepath.Join(dataDir, "chartrun.db")
	cacheDir := filepath.Join(dataDir, "cache")
	bizDBPath := filepath.Join(tmp, "business.db")

	if _, err := workspace.BootstrapProject(wsDir, contract.DefaultProjectID, false); err != nil {
		t.Fatalf("bootstrap default workspace: %v", err)
	}

	// Seed a real SQLite business database
	db, err := sql.Open("sqlite", bizDBPath)
	if err != nil {
		t.Fatalf("open biz db: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE orders (dt TEXT, channel TEXT, email TEXT, revenue REAL, orders_cnt INTEGER);
		INSERT INTO orders VALUES
			('2026-12-24', 'tiktok', 'alice@example.test', 120.5, 3),
			('2026-12-25', 'meta',   'bob@example.test',   240.0, 5);
	`)
	if err != nil {
		t.Fatalf("seed biz db: %v", err)
	}
	_ = db.Close()

	// Seed a sample relative CSV inside default project workspace
	csvRelPath := filepath.Join(workspace.ProjectDir(wsDir, contract.DefaultProjectID), "sample.csv")
	if err := os.WriteFile(csvRelPath, []byte("\uFEFFdt,metric\n2026-12-25,42\n"), 0o644); err != nil {
		t.Fatalf("write sample.csv: %v", err)
	}

	// Seed a workspace pipeline
	pipeDir := filepath.Join(workspace.ProjectDir(wsDir, contract.DefaultProjectID), "pipelines", "daily_rev")
	if err := os.MkdirAll(pipeDir, 0o755); err != nil {
		t.Fatalf("mkdir pipeDir: %v", err)
	}
	manifestYAML := `name: daily_rev
title_zh: 每日营收
description: Daily revenue by channel
extracts:
  - name: raw_orders
    source_ref: biz_sqlite
    sql: "SELECT dt, channel, SUM(revenue) AS revenue, SUM(orders_cnt) AS orders_cnt FROM orders GROUP BY dt, channel ORDER BY dt"
transform:
  sql: "SELECT dt, channel, revenue, orders_cnt FROM raw_orders ORDER BY dt"
assertions:
  - name: non_empty
    type: row_count_min
    value: 1
`
	chartJSON := `{
  "type": "bar",
  "title_zh": "每日营收趋势",
  "xAxis": "dt",
  "series": [{"field": "revenue", "label_zh": "营收金额"}]
}`
	if err := os.WriteFile(filepath.Join(pipeDir, "manifest.yaml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatalf("write manifest.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pipeDir, "chart.json"), []byte(chartJSON), 0o644); err != nil {
		t.Fatalf("write chart.json: %v", err)
	}

	st, err := sqlite.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cipher, err := crypto.NewAESGCMCipherFromPassphrase("test-master-key-for-e2e-suite")
	if err != nil {
		t.Fatalf("init cipher: %v", err)
	}
	reg := extractor.NewDefaultRegistry(sqlguard.New())
	eng := engine.New(reg, cache.NewPartitionCache(cacheDir), federation.NewDuckDBEngine())

	h := &e2eHarness{
		t:         t,
		store:     st,
		wsDir:     wsDir,
		dataDir:   dataDir,
		bizDBPath: bizDBPath,
	}

	httpClient := &http.Client{
		Transport: mockRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			rawBytes, _ := io.ReadAll(r.Body)
			var parsed map[string]any
			_ = json.Unmarshal(rawBytes, &parsed)
			h.mu.Lock()
			h.webhookCalls = append(h.webhookCalls, capturedWebhook{
				URL:  r.URL.String(),
				Body: parsed,
				Raw:  string(rawBytes),
			})
			fn := h.webhookResp
			h.mu.Unlock()
			if fn != nil {
				return fn(r)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"code":0,"msg":"success"}`)),
				Header:     http.Header{"Content-Type": []string{"application/json"}},
			}, nil
		}),
	}

	h.srv = New(Config{
		Store:        st,
		Cipher:       cipher,
		Registry:     reg,
		Engine:       eng,
		HTTPClient:   httpClient,
		WorkspaceDir: wsDir,
		DataDir:      dataDir,
		DBPath:       dbPath,
		PublicURL:    "http" + "://127.0.0.1:8080",
	})
	return h
}

func (h *e2eHarness) do(method, path string, body any, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	return rec
}

func extractSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	t.Fatalf("expected %s cookie in response", sessionCookieName)
	return nil
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode json (status %d, body %q): %v", rec.Code, rec.Body.String(), err)
	}
	return m
}

func TestE2EFullFunctionalSuite(t *testing.T) {
	h := newE2EHarness(t)

	// =========================================================================
	// 1. Health & Auth Lifecycle (Setup, Login, Password Rotation, Logout)
	// =========================================================================
	if rec := h.do("GET", "/api/v1/health", nil, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("health expected 200, got %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/pipelines", nil, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated pipelines expected 401, got %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/auth/setup", map[string]string{"password": "short"}, nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("short setup password expected 400, got %d", rec.Code)
	}
	setupRec := h.do("POST", "/api/v1/auth/setup", map[string]string{"password": "AdminPass123!"}, nil, nil)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("auth setup failed (%d): %s", setupRec.Code, setupRec.Body.String())
	}
	oldAdminCookie := extractSessionCookie(t, setupRec)

	// Duplicate setup must return 409
	if rec := h.do("POST", "/api/v1/auth/setup", map[string]string{"password": "AdminPass123!"}, nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate setup expected 409, got %d", rec.Code)
	}
	// Wrong login password -> 401
	if rec := h.do("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": "wrong"}, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password expected 401, got %d", rec.Code)
	}
	// Change admin password rotates secret and invalidates prior session cookie
	pwdRec := h.do("PUT", "/api/v1/auth/password", map[string]string{
		"current_password": "AdminPass123!",
		"new_password":     "NewAdminPass456!",
	}, oldAdminCookie, nil)
	if pwdRec.Code != http.StatusOK {
		t.Fatalf("change password failed (%d): %s", pwdRec.Code, pwdRec.Body.String())
	}
	adminCookie := extractSessionCookie(t, pwdRec)
	if rec := h.do("GET", "/api/v1/pipelines", nil, oldAdminCookie, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old cookie after password rotation expected 401, got %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/pipelines", nil, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("new cookie after password rotation expected 200, got %d", rec.Code)
	}

	// =========================================================================
	// 2. Projects CRUD
	// =========================================================================
	projRec := h.do("POST", "/api/v1/projects", map[string]string{
		"id":          "growth",
		"name":        "Growth Analytics",
		"description": "Growth team project",
		"color":       "indigo",
	}, adminCookie, nil)
	if projRec.Code != http.StatusCreated {
		t.Fatalf("create project failed (%d): %s", projRec.Code, projRec.Body.String())
	}
	if rec := h.do("PATCH", "/api/v1/projects/growth", map[string]string{"name": "Growth Ops"}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("update project failed (%d): %s", rec.Code, rec.Body.String())
	}
	if rec := h.do("DELETE", "/api/v1/projects/default", nil, adminCookie, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete default project expected 400, got %d", rec.Code)
	}

	// =========================================================================
	// 3. Datasources CRUD, Secret Preservation, Secrets Reveal & Connection Test
	// =========================================================================
	dsCreateRec := h.do("POST", "/api/v1/datasources", map[string]any{
		"name":    "biz_sqlite",
		"type":    "sqlite",
		"config":  map[string]any{"path": h.bizDBPath},
		"secrets": map[string]string{"note_secret": "keep-me"},
	}, adminCookie, nil)
	if dsCreateRec.Code != http.StatusCreated {
		t.Fatalf("create sqlite datasource failed (%d): %s", dsCreateRec.Code, dsCreateRec.Body.String())
	}
	dsObj := decodeJSON(t, dsCreateRec)
	dsID, _ := dsObj["id"].(string)

	// Update with blank secrets must preserve saved secret
	dsUpdateRec := h.do("PUT", "/api/v1/datasources/"+dsID, map[string]any{
		"name":    "biz_sqlite",
		"type":    "sqlite",
		"config":  map[string]any{"path": h.bizDBPath},
		"secrets": map[string]string{"note_secret": ""},
	}, adminCookie, nil)
	if dsUpdateRec.Code != http.StatusOK {
		t.Fatalf("update datasource failed (%d): %s", dsUpdateRec.Code, dsUpdateRec.Body.String())
	}
	secRec := h.do("GET", "/api/v1/datasources/"+dsID+"/secrets", nil, adminCookie, nil)
	if secRec.Code != http.StatusOK {
		t.Fatalf("reveal secrets failed (%d): %s", secRec.Code, secRec.Body.String())
	}
	secMap, _ := decodeJSON(t, secRec)["secrets"].(map[string]any)
	if secMap["note_secret"] != "keep-me" {
		t.Fatalf("expected preserved secret 'keep-me', got %v", secMap["note_secret"])
	}

	// Test SQLite datasource
	testSQLiteRec := h.do("POST", "/api/v1/datasources/test", map[string]any{"name": "biz_sqlite"}, adminCookie, nil)
	if okVal, _ := decodeJSON(t, testSQLiteRec)["ok"].(bool); !okVal {
		t.Fatalf("test sqlite datasource failed: %s", testSQLiteRec.Body.String())
	}
	// Test CSV relative path against workspace dir
	testCSVRec := h.do("POST", "/api/v1/datasources/test", map[string]any{
		"type":   "csv",
		"config": map[string]any{"path": "sample.csv"},
	}, adminCookie, nil)
	if okVal, _ := decodeJSON(t, testCSVRec)["ok"].(bool); !okVal {
		t.Fatalf("test relative CSV datasource failed: %s", testCSVRec.Body.String())
	}
	// Test HTTP SSRF blocking (AWS/Alibaba metadata IPs)
	for _, badHost := range []string{"169.254.169.254", "100.100.100.200"} {
		ssrfRec := h.do("POST", "/api/v1/datasources/test", map[string]any{
			"type":   "http",
			"config": map[string]any{"base_url": "http" + "://" + badHost + "/latest/meta-data/"},
		}, adminCookie, nil)
		if okVal, _ := decodeJSON(t, ssrfRec)["ok"].(bool); okVal {
			t.Fatalf("expected SSRF host %s to be blocked in handleTestDataSource", badHost)
		}
	}

	// =========================================================================
	// 4. Pipelines: Dry-Run, Deploy, Identity Enforcement, Schedule, Run, Preview, CSV
	// =========================================================================
	dryRec := h.do("POST", "/api/v1/pipelines/daily_rev/dry-run", map[string]any{}, adminCookie, nil)
	if dryRec.Code != http.StatusOK {
		t.Fatalf("dry-run failed (%d): %s", dryRec.Code, dryRec.Body.String())
	}
	dryJSON := decodeJSON(t, dryRec)
	dryRes, _ := dryJSON["result"].(map[string]any)
	if int(dryRes["row_count"].(float64)) != 2 {
		t.Fatalf("expected 2 dry-run rows, got %v", dryRes["row_count"])
	}

	// Deploy workspace pipeline — must use authenticated "admin", ignoring spoofed created_by
	depRec := h.do("POST", "/api/v1/pipelines/daily_rev/deploy-workspace", map[string]any{
		"created_by": "spoofed-attacker",
		"draft":      false,
	}, adminCookie, nil)
	if depRec.Code != http.StatusCreated {
		t.Fatalf("deploy-workspace failed (%d): %s", depRec.Code, depRec.Body.String())
	}
	depObj := decodeJSON(t, depRec)
	if depObj["created_by"] != "admin" {
		t.Fatalf("expected created_by derived from session 'admin', got %v", depObj["created_by"])
	}

	// Duplicate deploy with identical checksum must return 409
	if rec := h.do("POST", "/api/v1/pipelines/daily_rev/deploy-workspace", map[string]any{}, adminCookie, nil); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate checksum deploy expected 409, got %d", rec.Code)
	}

	// Draft deploy without Pro must return 402
	if rec := h.do("POST", "/api/v1/pipelines/daily_rev/deploy-workspace", map[string]any{"draft": true}, adminCookie, nil); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("draft deploy without Pro expected 402, got %d", rec.Code)
	}

	// Schedule update: invalid cron -> 400, Sunday DOW=7 -> 200
	if rec := h.do("PATCH", "/api/v1/pipelines/daily_rev/schedule", map[string]any{"schedule": "invalid cron"}, adminCookie, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid pipeline cron expected 400, got %d", rec.Code)
	}
	if rec := h.do("PATCH", "/api/v1/pipelines/daily_rev/schedule", map[string]any{"schedule": "0 9 * * 7"}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("Sunday DOW=7 pipeline cron expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Title & Column metadata update
	if rec := h.do("PATCH", "/api/v1/pipelines/daily_rev/title", map[string]any{"title": "核心营收日报", "locale": "zh-CN"}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("update pipeline title failed (%d): %s", rec.Code, rec.Body.String())
	}
	if rec := h.do("PATCH", "/api/v1/pipelines/daily_rev/chart/columns", map[string]any{
		"field": "revenue", "locale": "zh-CN", "label": "实付营收",
	}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("update column meta failed (%d): %s", rec.Code, rec.Body.String())
	}

	// Manual run -> creates snapshot + run record
	runRec := h.do("POST", "/api/v1/pipelines/daily_rev/run", map[string]any{}, adminCookie, nil)
	if runRec.Code != http.StatusOK {
		t.Fatalf("run pipeline failed (%d): %s", runRec.Code, runRec.Body.String())
	}
	runsRec := h.do("GET", "/api/v1/pipelines/daily_rev/runs", nil, adminCookie, nil)
	if runsRec.Code != http.StatusOK {
		t.Fatalf("list runs failed (%d)", runsRec.Code)
	}
	runsItems, _ := decodeJSON(t, runsRec)["items"].([]any)
	if len(runsItems) == 0 {
		t.Fatalf("expected at least 1 run record")
	}

	// Preview reads from snapshot
	prevRec := h.do("GET", "/api/v1/pipelines/daily_rev/preview", nil, adminCookie, nil)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview pipeline failed (%d): %s", prevRec.Code, prevRec.Body.String())
	}
	if fromSnap, _ := decodeJSON(t, prevRec)["from_snapshot"].(bool); !fromSnap {
		t.Fatalf("expected preview to serve from snapshot")
	}

	// Preview with internal render_token works without session cookie
	if rec := h.do("GET", "/api/v1/pipelines/daily_rev/preview?render_token="+h.srv.RenderToken(), nil, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("render_token preview expected 200, got %d", rec.Code)
	}

	// Localized CSV export includes UTF-8 BOM and Chinese column label
	csvRec := h.do("GET", "/api/v1/pipelines/daily_rev/preview?format=csv&locale=zh-CN", nil, adminCookie, nil)
	if csvRec.Code != http.StatusOK {
		t.Fatalf("csv export failed (%d)", csvRec.Code)
	}
	csvBytes := csvRec.Body.Bytes()
	if len(csvBytes) < 3 || csvBytes[0] != 0xEF || csvBytes[1] != 0xBB || csvBytes[2] != 0xBF {
		t.Fatalf("expected UTF-8 BOM in localized CSV export")
	}
	if !strings.Contains(string(csvBytes), "实付营收") {
		t.Fatalf("expected updated column label '实付营收' in CSV header, got: %s", string(csvBytes))
	}

	// =========================================================================
	// 5. Multi-Chart Reports: Save, Clear Schedule, Cron Validation, Run & Notify
	// =========================================================================
	feishuHook := "https" + "://open.feishu.cn/open-apis/bot/v2/hook/test-e2e-hook"

	// Invalid cron rejected with 400
	badRepRec := h.do("POST", "/api/v1/reports", map[string]any{
		"name":     "exec_daily",
		"title":    "经营日报",
		"schedule": "not-a-cron",
		"panels":   []map[string]any{{"pipeline_id": "daily_rev", "col_span": 12}},
	}, adminCookie, nil)
	if badRepRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid report cron expected 400, got %d", badRepRec.Code)
	}

	// Create valid report with schedule + Feishu webhook
	repRec := h.do("POST", "/api/v1/reports", map[string]any{
		"name":        "exec_daily",
		"title":       "经营日报",
		"schedule":    "0 9 * * 7",
		"webhook_url": feishuHook,
		"panels":      []map[string]any{{"pipeline_id": "daily_rev", "col_span": 12}},
	}, adminCookie, nil)
	if repRec.Code != http.StatusCreated {
		t.Fatalf("create report failed (%d): %s", repRec.Code, repRec.Body.String())
	}

	// Clearing schedule via PUT with schedule: "" must persist empty schedule (regression test for Bug #5)
	clearSchedRec := h.do("PUT", "/api/v1/reports/exec_daily", map[string]any{
		"title":    "经营日报",
		"schedule": "",
		"panels":   []map[string]any{{"pipeline_id": "daily_rev", "col_span": 12}},
	}, adminCookie, nil)
	if clearSchedRec.Code != http.StatusOK {
		t.Fatalf("clear report schedule failed (%d): %s", clearSchedRec.Code, clearSchedRec.Body.String())
	}
	if sched, _ := decodeJSON(t, clearSchedRec)["schedule"].(string); sched != "" {
		t.Fatalf("expected cleared report schedule '', got %q", sched)
	}

	// PATCH /config validates cron
	if rec := h.do("PATCH", "/api/v1/reports/exec_daily/config", map[string]any{"schedule": "99 99 * * *"}, adminCookie, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("PATCH invalid cron expected 400, got %d", rec.Code)
	}
	if rec := h.do("PATCH", "/api/v1/reports/exec_daily/config", map[string]any{"schedule": "30 8 * * 1-5", "enabled": true}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("PATCH valid report config failed (%d): %s", rec.Code, rec.Body.String())
	}

	// Run report -> Feishu interactive card auto-detected + clean /dashboard preview URL
	repRunRec := h.do("POST", "/api/v1/reports/exec_daily/run", nil, adminCookie, nil)
	if repRunRec.Code != http.StatusOK {
		t.Fatalf("run report failed (%d): %s", repRunRec.Code, repRunRec.Body.String())
	}
	repRunJSON := decodeJSON(t, repRunRec)
	if int(repRunJSON["notified_targets"].(float64)) != 1 {
		t.Fatalf("expected 1 notified target, got %v (errors: %v)", repRunJSON["notified_targets"], repRunJSON["notify_errors"])
	}
	h.mu.Lock()
	if len(h.webhookCalls) != 1 {
		h.mu.Unlock()
		t.Fatalf("expected 1 webhook call, got %d", len(h.webhookCalls))
	}
	call := h.webhookCalls[0]
	h.mu.Unlock()
	if call.Body["msg_type"] != "interactive" {
		t.Fatalf("expected Feishu interactive card payload, got %v", call.Body["msg_type"])
	}
	if strings.Contains(call.Raw, "/_internal/render-frame") || strings.Contains(call.Raw, "render_token=") {
		t.Fatalf("preview URL in webhook must not leak /_internal/render-frame or render_token: %s", call.Raw)
	}
	if !strings.Contains(call.Raw, "/share?") || !strings.Contains(call.Raw, "share_token=") {
		t.Fatalf("expected scoped /share link with share_token in webhook payload: %s", call.Raw)
	}

	// Feishu HTTP 200 with business error code != 0 must surface in notify_errors
	h.mu.Lock()
	h.webhookResp = func(_ *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"code":19024,"msg":"Key Words Not Found"}`)),
			Header:     http.Header{"Content-Type": []string{"application/json"}},
		}, nil
	}
	h.mu.Unlock()
	errRunRec := h.do("POST", "/api/v1/reports/exec_daily/run", nil, adminCookie, nil)
	errRunJSON := decodeJSON(t, errRunRec)
	if int(errRunJSON["notified_targets"].(float64)) != 0 {
		t.Fatalf("expected 0 notified targets on Feishu business error, got %v", errRunJSON["notified_targets"])
	}
	if errs, _ := errRunJSON["notify_errors"].([]any); len(errs) == 0 {
		t.Fatalf("expected Feishu error surfaced in notify_errors")
	}

	// =========================================================================
	// 6. RBAC (Pro), Settings, MCP Token Proxy & Audit Logs
	// =========================================================================
	// Enable Pro features via test override to verify RBAC, Draft Approval, and Audit Logs
	h.srv.featureOverride = func(string) bool { return true }

	// Create Viewer (restricted to default project) and Editor (restricted to growth project)
	vCreate := h.do("POST", "/api/v1/users", map[string]any{
		"username":     "viewer1",
		"display_name": "Viewer One",
		"role":         "viewer",
		"password":     "ViewerPass123!",
		"project_ids":  []string{"default"},
	}, adminCookie, nil)
	if vCreate.Code != http.StatusCreated {
		t.Fatalf("create viewer failed (%d): %s", vCreate.Code, vCreate.Body.String())
	}
	eCreate := h.do("POST", "/api/v1/users", map[string]any{
		"username":     "editor1",
		"display_name": "Editor One",
		"role":         "editor",
		"password":     "EditorPass123!",
		"project_ids":  []string{"growth"},
	}, adminCookie, nil)
	if eCreate.Code != http.StatusCreated {
		t.Fatalf("create editor failed (%d): %s", eCreate.Code, eCreate.Body.String())
	}

	// Viewer login & permission checks
	vLogin := h.do("POST", "/api/v1/auth/login", map[string]string{"username": "viewer1", "password": "ViewerPass123!"}, nil, nil)
	if vLogin.Code != http.StatusOK {
		t.Fatalf("viewer login failed (%d): %s", vLogin.Code, vLogin.Body.String())
	}
	viewerCookie := extractSessionCookie(t, vLogin)
	if rec := h.do("GET", "/api/v1/pipelines", nil, viewerCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("viewer read default pipelines expected 200, got %d", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/pipelines?project=growth", nil, viewerCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer accessing unauthorized project expected 403, got %d", rec.Code)
	}
	if rec := h.do("POST", "/api/v1/datasources", map[string]any{"name": "x", "type": "sqlite"}, viewerCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer creating datasource expected 403, got %d", rec.Code)
	}

	// Editor login & admin-only endpoint isolation
	eLogin := h.do("POST", "/api/v1/auth/login", map[string]string{"username": "editor1", "password": "EditorPass123!"}, nil, nil)
	if eLogin.Code != http.StatusOK {
		t.Fatalf("editor login failed (%d): %s", eLogin.Code, eLogin.Body.String())
	}
	editorCookie := extractSessionCookie(t, eLogin)
	if rec := h.do("GET", "/api/v1/users", nil, editorCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("editor listing users expected 403, got %d", rec.Code)
	}

	// PII Rules, Default Schedule & UI Prefs
	if rec := h.do("PUT", "/api/v1/security/pii", map[string]any{"mode": "mask", "column_hints": []string{"email"}}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("update PII rules failed (%d): %s", rec.Code, rec.Body.String())
	}
	if rec := h.do("PUT", "/api/v1/schedules/default", map[string]any{"enabled": true, "schedule": "0 7 * * *"}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("update default schedule failed (%d): %s", rec.Code, rec.Body.String())
	}
	if rec := h.do("PUT", "/api/v1/settings/ui", map[string]any{"hide_pro_ui": true}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("update ui prefs failed (%d): %s", rec.Code, rec.Body.String())
	}

	// MCP Token Issue -> Proxy Query (with PII redaction!) -> Revoke -> 401
	tokRec := h.do("POST", "/api/v1/tokens", map[string]any{"name": "ci-agent", "ttl_hours": 24}, adminCookie, nil)
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create MCP token failed (%d): %s", tokRec.Code, tokRec.Body.String())
	}
	tokJSON := decodeJSON(t, tokRec)
	rawToken, _ := tokJSON["raw_token"].(string)
	tokID, _ := tokJSON["token"].(map[string]any)["id"].(string)

	mcpHeaders := map[string]string{"Authorization": "Bearer " + rawToken}
	if rec := h.do("GET", "/api/v1/mcp/projects", nil, nil, mcpHeaders); rec.Code != http.StatusOK {
		t.Fatalf("MCP list projects failed (%d): %s", rec.Code, rec.Body.String())
	}
	mcpQueryRec := h.do("POST", "/api/v1/mcp/query", map[string]any{
		"source_ref": "biz_sqlite",
		"sql":        "SELECT dt, email, revenue FROM orders ORDER BY dt",
		"limit":      10,
	}, nil, mcpHeaders)
	if mcpQueryRec.Code != http.StatusOK {
		t.Fatalf("MCP proxy query failed (%d): %s", mcpQueryRec.Code, mcpQueryRec.Body.String())
	}
	if strings.Contains(mcpQueryRec.Body.String(), "alice@example.test") {
		t.Fatalf("expected PII redactor to mask email in MCP query output: %s", mcpQueryRec.Body.String())
	}

	// Revoke token -> subsequent MCP request returns 401
	if rec := h.do("DELETE", "/api/v1/tokens/"+tokID, nil, adminCookie, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke token failed (%d)", rec.Code)
	}
	if rec := h.do("GET", "/api/v1/mcp/projects", nil, nil, mcpHeaders); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked MCP token expected 401, got %d", rec.Code)
	}

	// Audit logs recorded across operations
	audRec := h.do("GET", "/api/v1/audit-logs?limit=50", nil, adminCookie, nil)
	if audRec.Code != http.StatusOK {
		t.Fatalf("list audit logs failed (%d): %s", audRec.Code, audRec.Body.String())
	}
	audItems, _ := decodeJSON(t, audRec)["items"].([]any)
	if len(audItems) < 5 {
		t.Fatalf("expected >= 5 audit log entries, got %d", len(audItems))
	}

	// Cleanup report & project
	if rec := h.do("DELETE", "/api/v1/reports/exec_daily", nil, adminCookie, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete report failed (%d)", rec.Code)
	}
	if rec := h.do("DELETE", "/api/v1/projects/growth?purge_files=true", nil, adminCookie, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete growth project failed (%d)", rec.Code)
	}

	// Unlicensed non-webhook channel surfaces explicit Pro error instead of silent skip
	h.srv.featureOverride = func(string) bool { return false }
	summary, err := h.srv.ExecuteReport(context.Background(), contract.DefaultProjectID, reportSpecWithFeishu(feishuHook), "manual")
	if err != nil {
		t.Fatalf("ExecuteReport returned unexpected error: %v", err)
	}
	if summary.NotifiedTargets != 0 || len(summary.NotifyErrors) == 0 || !strings.Contains(summary.NotifyErrors[0], "Pro") {
		t.Fatalf("expected explicit Pro error for unlicensed feishu channel, got targets=%d errors=%v", summary.NotifiedTargets, summary.NotifyErrors)
	}
	_ = fmt.Sprint(summary)
}

func reportSpecWithFeishu(hookURL string) report.ReportSpec {
	return report.ReportSpec{
		Name:    "unlicensed_feishu",
		Title:   "Unlicensed Feishu Test",
		Enabled: true,
		Panels:  []report.PanelSpec{{PipelineID: "daily_rev", ColSpan: 12}},
		Notify:  []report.NotifyTarget{{Type: "feishu", URL: hookURL}},
	}
}
