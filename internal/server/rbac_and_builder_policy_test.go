package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandanrain/agentshim"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/store/sqlite"
)

func createTestUserAndLogin(t *testing.T, srv *Server, adminCookie *http.Cookie, payload map[string]any) *http.Cookie {
	t.Helper()
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(raw))
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("create user %v status = %d, body = %s", payload["username"], rec.Code, rec.Body.String())
	}

	loginRaw, _ := json.Marshal(map[string]any{
		"username": payload["username"],
		"password": payload["password"],
	})
	lReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginRaw))
	lRec := httptest.NewRecorder()
	srv.ServeHTTP(lRec, lReq)
	if lRec.Code != http.StatusOK {
		t.Fatalf("login user %v status = %d, body = %s", payload["username"], lRec.Code, lRec.Body.String())
	}
	cookies := lRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("no session cookie returned for user %v", payload["username"])
	}
	return cookies[0]
}

func seedTestPipeline(t *testing.T, projDir, name, title string) {
	t.Helper()
	dir := filepath.Join(projDir, "pipelines", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir pipeline %s: %v", name, err)
	}
	manifest := "name: " + name + "\ntitle: " + title + "\nextracts:\n  - name: raw\n    source_ref: demo\n    sql: \"SELECT 1 AS v\"\ntransform:\n  sql: \"SELECT v FROM raw\"\n"
	if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("write manifest %s: %v", name, err)
	}
	chart := `{"title":"` + title + `","type":"bar"}`
	if err := os.WriteFile(filepath.Join(dir, "chart.json"), []byte(chart), 0o644); err != nil {
		t.Fatalf("write chart %s: %v", name, err)
	}
}

func seedTestReport(t *testing.T, projDir, name, title string, panels []string) {
	t.Helper()
	dir := filepath.Join(projDir, "reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir reports: %v", err)
	}
	var sb strings.Builder
	sb.WriteString("name: " + name + "\n")
	sb.WriteString("title: " + title + "\n")
	sb.WriteString("panels:\n")
	for _, p := range panels {
		sb.WriteString("  - pipeline_id: " + p + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("write report %s: %v", name, err)
	}
}

func TestReportScopedRBAC(t *testing.T) {
	wsDir := t.TempDir()
	dataDir := t.TempDir()
	projDir := filepath.Join(wsDir, "projects", "default")

	seedTestPipeline(t, projDir, "sales_trend", "Sales Trend")
	seedTestPipeline(t, projDir, "finance_pnl", "Finance PnL")
	seedTestPipeline(t, projDir, "shared_kpi", "Shared KPI")
	seedTestPipeline(t, projDir, "adhoc_chart", "Adhoc Chart")

	seedTestReport(t, projDir, "sales_weekly", "Sales Weekly", []string{"sales_trend", "shared_kpi"})
	seedTestReport(t, projDir, "finance_monthly", "Finance Monthly", []string{"finance_pnl", "shared_kpi"})

	st, err := sqlite.Open(context.Background(), filepath.Join(dataDir, "chartrun.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := New(Config{
		Store:        st,
		WorkspaceDir: wsDir,
		DataDir:      dataDir,
	})
	srv.featureOverride = func(string) bool { return true }
	defer srv.Close()

	adminCookie := setupTestAdminSession(t, srv)

	aliceCookie := createTestUserAndLogin(t, srv, adminCookie, map[string]any{
		"username":      "alice",
		"display_name":  "Alice",
		"password":      "pass-alice-123",
		"role":          "editor",
		"project_ids":   []string{"default"},
		"report_scopes": []string{"sales_weekly"},
	})
	bobCookie := createTestUserAndLogin(t, srv, adminCookie, map[string]any{
		"username":      "bob",
		"display_name":  "Bob",
		"password":      "pass-bob-123",
		"role":          "editor",
		"project_ids":   []string{"default"},
		"report_scopes": []string{contract.DefaultChartsScope},
	})
	carolCookie := createTestUserAndLogin(t, srv, adminCookie, map[string]any{
		"username":     "carol",
		"display_name": "Carol",
		"password":     "pass-carol-123",
		"role":         "editor",
		"project_ids":  []string{"default"},
	})

	// 1. Alice sees only sales_weekly and its pipelines (sales_trend + shared_kpi)
	{
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports?project=default", nil)
		req.AddCookie(aliceCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("alice list reports status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var repResp struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &repResp); err != nil {
			t.Fatalf("decode alice reports: %v", err)
		}
		if len(repResp.Items) != 1 || repResp.Items[0].Name != "sales_weekly" {
			t.Fatalf("alice reports = %+v, want only sales_weekly", repResp.Items)
		}

		pReq := httptest.NewRequest(http.MethodGet, "/api/v1/pipelines?project=default", nil)
		pReq.AddCookie(aliceCookie)
		pRec := httptest.NewRecorder()
		srv.ServeHTTP(pRec, pReq)
		if pRec.Code != http.StatusOK {
			t.Fatalf("alice list pipelines status = %d, body = %s", pRec.Code, pRec.Body.String())
		}
		var pipeResp struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		_ = json.Unmarshal(pRec.Body.Bytes(), &pipeResp)
		gotIDs := make(map[string]bool)
		for _, p := range pipeResp.Items {
			gotIDs[p.ID] = true
		}
		if len(gotIDs) != 2 || !gotIDs["sales_trend"] || !gotIDs["shared_kpi"] {
			t.Fatalf("alice pipelines = %v, want sales_trend + shared_kpi", gotIDs)
		}

		// Unauthorized report preview -> 403
		prevReq := httptest.NewRequest(http.MethodGet, "/api/v1/reports/finance_monthly/preview?project=default", nil)
		prevReq.AddCookie(aliceCookie)
		prevRec := httptest.NewRecorder()
		srv.ServeHTTP(prevRec, prevReq)
		if prevRec.Code != http.StatusForbidden {
			t.Fatalf("alice preview finance_monthly expected 403, got %d: %s", prevRec.Code, prevRec.Body.String())
		}

		// Unauthorized pipeline delete (other report + standalone) -> 403
		for _, pid := range []string{"finance_pnl", "adhoc_chart"} {
			dReq := httptest.NewRequest(http.MethodDelete, "/api/v1/pipelines/"+pid+"?project=default", nil)
			dReq.AddCookie(aliceCookie)
			dRec := httptest.NewRecorder()
			srv.ServeHTTP(dRec, dReq)
			if dRec.Code != http.StatusForbidden {
				t.Fatalf("alice delete %s expected 403, got %d: %s", pid, dRec.Code, dRec.Body.String())
			}
		}

		// Anti-smuggling: Alice saving sales_weekly with unauthorized panel finance_pnl -> 403
		smuggleBody, _ := json.Marshal(map[string]any{
			"name":  "sales_weekly",
			"title": "Sales Weekly",
			"panels": []map[string]any{
				{"pipeline_id": "sales_trend"},
				{"pipeline_id": "finance_pnl"},
			},
		})
		sReq := httptest.NewRequest(http.MethodPut, "/api/v1/reports/sales_weekly?project=default", bytes.NewReader(smuggleBody))
		sReq.AddCookie(aliceCookie)
		sRec := httptest.NewRecorder()
		srv.ServeHTTP(sRec, sReq)
		if sRec.Code != http.StatusForbidden {
			t.Fatalf("alice smuggling finance_pnl expected 403, got %d: %s", sRec.Code, sRec.Body.String())
		}

		// Valid save with authorized panels -> 200
		okBody, _ := json.Marshal(map[string]any{
			"name":  "sales_weekly",
			"title": "Sales Weekly Updated",
			"panels": []map[string]any{
				{"pipeline_id": "sales_trend"},
				{"pipeline_id": "shared_kpi"},
			},
		})
		okReq := httptest.NewRequest(http.MethodPut, "/api/v1/reports/sales_weekly?project=default", bytes.NewReader(okBody))
		okReq.AddCookie(aliceCookie)
		okRec := httptest.NewRecorder()
		srv.ServeHTTP(okRec, okReq)
		if okRec.Code != http.StatusOK {
			t.Fatalf("alice valid save expected 200, got %d: %s", okRec.Code, okRec.Body.String())
		}
	}

	// 2. Bob (__default__ only) sees no reports and only adhoc_chart
	{
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports?project=default", nil)
		req.AddCookie(bobCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("bob list reports status = %d", rec.Code)
		}
		var repResp struct {
			Items []map[string]any `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &repResp)
		if len(repResp.Items) != 0 {
			t.Fatalf("bob reports = %v, want empty", repResp.Items)
		}

		pReq := httptest.NewRequest(http.MethodGet, "/api/v1/pipelines?project=default", nil)
		pReq.AddCookie(bobCookie)
		pRec := httptest.NewRecorder()
		srv.ServeHTTP(pRec, pReq)
		var pipeResp struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		_ = json.Unmarshal(pRec.Body.Bytes(), &pipeResp)
		if len(pipeResp.Items) != 1 || pipeResp.Items[0].ID != "adhoc_chart" {
			t.Fatalf("bob pipelines = %+v, want only adhoc_chart", pipeResp.Items)
		}

		// Bob cannot delete sales_trend (belongs to sales_weekly)
		d1 := httptest.NewRequest(http.MethodDelete, "/api/v1/pipelines/sales_trend?project=default", nil)
		d1.AddCookie(bobCookie)
		rec1 := httptest.NewRecorder()
		srv.ServeHTTP(rec1, d1)
		if rec1.Code != http.StatusForbidden {
			t.Fatalf("bob delete sales_trend expected 403, got %d", rec1.Code)
		}

		// Bob CAN delete adhoc_chart
		d2 := httptest.NewRequest(http.MethodDelete, "/api/v1/pipelines/adhoc_chart?project=default", nil)
		d2.AddCookie(bobCookie)
		rec2 := httptest.NewRecorder()
		srv.ServeHTTP(rec2, d2)
		if rec2.Code != http.StatusOK && rec2.Code != http.StatusNoContent {
			t.Fatalf("bob delete adhoc_chart expected 200/204, got %d: %s", rec2.Code, rec2.Body.String())
		}
	}

	// 3. Carol (omitted report_scopes -> defaults to ["*"]) sees both reports
	{
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports?project=default", nil)
		req.AddCookie(carolCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("carol list reports status = %d", rec.Code)
		}
		var repResp struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &repResp)
		if len(repResp.Items) != 2 {
			t.Fatalf("carol reports count = %d, want 2", len(repResp.Items))
		}
	}
}

type policyMockAdapter struct {
	mu       sync.Mutex
	sleepSec string
}

func (m *policyMockAdapter) ID() string          { return "policy-mock" }
func (m *policyMockAdapter) Aliases() []string   { return nil }
func (m *policyMockAdapter) Name() string        { return "Policy Mock" }
func (m *policyMockAdapter) MaxConcurrency() int { return 0 }

func (m *policyMockAdapter) Probe(_ context.Context) agentshim.ProbeResult {
	return agentshim.ProbeResult{
		Engine:       "policy-mock",
		Name:         "Policy Mock",
		Available:    true,
		BinaryPath:   "/bin/sh",
		Version:      "1.0",
		DefaultModel: "opus-4",
		Models: []agentshim.ModelOption{
			{Value: "opus-4", Label: "Opus 4"},
			{Value: "sonnet-4", Label: "Sonnet 4"},
			{Value: "haiku-4", Label: "Haiku 4"},
		},
	}
}

func (m *policyMockAdapter) BuildCommand(_ context.Context, _ agentshim.RunRequest) (*agentshim.BuiltCommand, error) {
	m.mu.Lock()
	sleepSec := m.sleepSec
	m.mu.Unlock()
	var sb strings.Builder
	sb.WriteString(`echo '{"type":"system","subtype":"init","session_id":"sess-policy"}'` + "\n")
	if sleepSec != "" {
		sb.WriteString("sleep " + sleepSec + "\n")
	}
	sb.WriteString(`echo '{"type":"result","result":"ok"}'` + "\n")
	return &agentshim.BuiltCommand{Cmd: exec.Command("sh", "-c", sb.String())}, nil
}

func waitBuilderRunClosed(t *testing.T, srv *Server, runID string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if run, ok := srv.builderRuns.get(runID); ok {
			run.mu.Lock()
			closed := run.closed
			run.mu.Unlock()
			if closed {
				return
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("builder run %s did not close in time", runID)
}

func TestBuilderSharedCLIPolicies(t *testing.T) {
	mock := &policyMockAdapter{sleepSec: "5"}
	runner := agentshim.New([]agentshim.Adapter{mock})
	dataDir := t.TempDir()
	st, err := sqlite.Open(context.Background(), filepath.Join(dataDir, "chartrun.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := New(Config{
		Store:        st,
		WorkspaceDir: t.TempDir(),
		DataDir:      dataDir,
		AgentRunner:  runner,
	})
	srv.featureOverride = func(string) bool { return true }
	defer srv.Close()

	adminCookie := setupTestAdminSession(t, srv)
	aliceCookie := createTestUserAndLogin(t, srv, adminCookie, map[string]any{
		"username":     "alice",
		"display_name": "Alice",
		"password":     "pass-alice-123",
		"role":         "editor",
		"project_ids":  []string{"default"},
	})
	bobCookie := createTestUserAndLogin(t, srv, adminCookie, map[string]any{
		"username":     "bob",
		"display_name": "Bob",
		"password":     "pass-bob-123",
		"role":         "editor",
		"project_ids":  []string{"default"},
	})

	// --- 1. Friendly 409 builder_busy with active_user ---
	{
		body, _ := json.Marshal(map[string]string{
			"engine": "policy-mock",
			"model":  "sonnet-4",
			"prompt": "long task by alice",
		})
		r1 := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(body))
		r1.AddCookie(aliceCookie)
		rec1 := httptest.NewRecorder()
		srv.ServeHTTP(rec1, r1)
		if rec1.Code != http.StatusAccepted {
			t.Fatalf("alice start status = %d, body = %s", rec1.Code, rec1.Body.String())
		}
		var resp1 struct {
			RunID string `json:"run_id"`
		}
		_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)

		r2 := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(body))
		r2.AddCookie(bobCookie)
		rec2 := httptest.NewRecorder()
		srv.ServeHTTP(rec2, r2)
		if rec2.Code != http.StatusConflict {
			t.Fatalf("bob conflict expected 409, got %d: %s", rec2.Code, rec2.Body.String())
		}
		var conflictResp struct {
			Code         string `json:"code"`
			Error        string `json:"error"`
			ActiveRunID  string `json:"active_run_id"`
			ActiveUser   string `json:"active_user"`
			ActiveEngine string `json:"active_engine"`
			StartedAt    string `json:"started_at"`
		}
		_ = json.Unmarshal(rec2.Body.Bytes(), &conflictResp)
		if conflictResp.Code != "builder_busy" || conflictResp.ActiveUser != "Alice" || conflictResp.ActiveEngine != "policy-mock" || conflictResp.ActiveRunID != resp1.RunID || conflictResp.StartedAt == "" {
			t.Fatalf("unexpected conflict payload: %+v", conflictResp)
		}

		// Cancel Alice's run so subsequent tests run cleanly
		cReq := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs/"+resp1.RunID+"/cancel?project=default", nil)
		cReq.AddCookie(aliceCookie)
		cRec := httptest.NewRecorder()
		srv.ServeHTTP(cRec, cReq)
		waitBuilderRunClosed(t, srv, resp1.RunID)
	}

	// Switch mock to fast completion for whitelist + quota tests
	mock.mu.Lock()
	mock.sleepSec = ""
	mock.mu.Unlock()

	// --- 2. Non-admin model whitelist ---
	t.Setenv("CHARTRUN_BUILDER_ALLOWED_MODELS", "sonnet-4, haiku-4")
	{
		// Non-admin engines list filters out opus-4 and __default__ (since DefaultModel opus-4 is not whitelisted)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/builder/engines?refresh=1", nil)
		req.AddCookie(aliceCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("alice engines status = %d", rec.Code)
		}
		var engResp struct {
			Engines []builderEngineInfo `json:"engines"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &engResp)
		if len(engResp.Engines) != 1 || len(engResp.Engines[0].Models) != 2 {
			t.Fatalf("expected 2 whitelisted models for alice, got: %+v", engResp.Engines)
		}
		for _, m := range engResp.Engines[0].Models {
			if m.Value == "opus-4" || m.Value == "__default__" {
				t.Fatalf("disallowed model %q leaked to non-admin", m.Value)
			}
		}

		// Admin engines list is unaffected (and cache wasn't mutated)
		aReq := httptest.NewRequest(http.MethodGet, "/api/v1/builder/engines", nil)
		aReq.AddCookie(adminCookie)
		aRec := httptest.NewRecorder()
		srv.ServeHTTP(aRec, aReq)
		var aResp struct {
			Engines []builderEngineInfo `json:"engines"`
		}
		_ = json.Unmarshal(aRec.Body.Bytes(), &aResp)
		// normalizeBuilderModels adds __default__ + 3 probed models = 4
		if len(aResp.Engines) != 1 || len(aResp.Engines[0].Models) != 4 {
			t.Fatalf("expected 4 models for admin, got: %+v", aResp.Engines)
		}

		// Non-admin blocked from explicit opus-4 and from empty/__default__
		for _, model := range []string{"opus-4", "", "__default__"} {
			b, _ := json.Marshal(map[string]string{
				"engine": "policy-mock",
				"model":  model,
				"prompt": "test blocked model",
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(b))
			req.AddCookie(aliceCookie)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"builder_model_not_allowed"`) {
				t.Fatalf("model=%q expected 403 builder_model_not_allowed, got %d: %s", model, rec.Code, rec.Body.String())
			}
		}

		// Admin can still run opus-4
		b, _ := json.Marshal(map[string]string{
			"engine": "policy-mock",
			"model":  "opus-4",
			"prompt": "admin runs opus",
		})
		runReq := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(b))
		runReq.AddCookie(adminCookie)
		runRec := httptest.NewRecorder()
		srv.ServeHTTP(runRec, runReq)
		if runRec.Code != http.StatusAccepted {
			t.Fatalf("admin run opus-4 expected 202, got %d: %s", runRec.Code, runRec.Body.String())
		}
		var rr struct {
			RunID string `json:"run_id"`
		}
		_ = json.Unmarshal(runRec.Body.Bytes(), &rr)
		waitBuilderRunClosed(t, srv, rr.RunID)
	}

	// --- 3. Per-user daily quota ---
	t.Setenv("CHARTRUN_BUILDER_DAILY_QUOTA", "2")
	{
		// Bob initially has 2/2 remaining
		qReq := httptest.NewRequest(http.MethodGet, "/api/v1/builder/engines", nil)
		qReq.AddCookie(bobCookie)
		qRec := httptest.NewRecorder()
		srv.ServeHTTP(qRec, qReq)
		var qResp struct {
			Quota *builderQuotaInfo `json:"quota"`
		}
		_ = json.Unmarshal(qRec.Body.Bytes(), &qResp)
		if qResp.Quota == nil || qResp.Quota.DailyLimit != 2 || qResp.Quota.UsedToday != 0 || qResp.Quota.Remaining != 2 || qResp.Quota.Exempt {
			t.Fatalf("unexpected initial bob quota: %+v", qResp.Quota)
		}

		// Bob runs 2 allowed tasks
		for i := 0; i < 2; i++ {
			b, _ := json.Marshal(map[string]string{
				"engine": "policy-mock",
				"model":  "haiku-4",
				"prompt": "bob quota run",
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(b))
			req.AddCookie(bobCookie)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusAccepted {
				t.Fatalf("bob run #%d expected 202, got %d: %s", i+1, rec.Code, rec.Body.String())
			}
			var rr struct {
				RunID string `json:"run_id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &rr)
			waitBuilderRunClosed(t, srv, rr.RunID)
		}

		// Bob's 3rd run hits 429 builder_quota_exceeded
		b, _ := json.Marshal(map[string]string{
			"engine": "policy-mock",
			"model":  "haiku-4",
			"prompt": "bob over quota",
		})
		overReq := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(b))
		overReq.AddCookie(bobCookie)
		overRec := httptest.NewRecorder()
		srv.ServeHTTP(overRec, overReq)
		if overRec.Code != http.StatusTooManyRequests || !strings.Contains(overRec.Body.String(), `"builder_quota_exceeded"`) {
			t.Fatalf("bob 3rd run expected 429 builder_quota_exceeded, got %d: %s", overRec.Code, overRec.Body.String())
		}

		// Admin sees exempt=true
		aReq := httptest.NewRequest(http.MethodGet, "/api/v1/builder/engines", nil)
		aReq.AddCookie(adminCookie)
		aRec := httptest.NewRecorder()
		srv.ServeHTTP(aRec, aReq)
		var aQResp struct {
			Quota *builderQuotaInfo `json:"quota"`
		}
		_ = json.Unmarshal(aRec.Body.Bytes(), &aQResp)
		if aQResp.Quota == nil || !aQResp.Quota.Exempt {
			t.Fatalf("expected admin quota exempt=true, got %+v", aQResp.Quota)
		}
	}
}
