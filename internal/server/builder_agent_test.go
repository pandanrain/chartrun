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
)

type mockBuilderAdapter struct {
	mu       sync.Mutex
	lastReq  agentshim.RunRequest
	sleepSec string
	createWS bool
}

func (m *mockBuilderAdapter) ID() string          { return "mock-agent" }
func (m *mockBuilderAdapter) Aliases() []string   { return nil }
func (m *mockBuilderAdapter) Name() string        { return "Mock Agent" }
func (m *mockBuilderAdapter) MaxConcurrency() int { return 0 }

func (m *mockBuilderAdapter) Probe(_ context.Context) agentshim.ProbeResult {
	return agentshim.ProbeResult{
		Engine:     "mock-agent",
		Name:       "Mock Agent",
		Available:  true,
		BinaryPath: "/bin/sh",
		Version:    "mock 1.0",
	}
}

func (m *mockBuilderAdapter) BuildCommand(_ context.Context, req agentshim.RunRequest) (*agentshim.BuiltCommand, error) {
	m.mu.Lock()
	m.lastReq = req
	sleepSec := m.sleepSec
	createWS := m.createWS
	m.mu.Unlock()

	var script strings.Builder
	script.WriteString(`echo '{"type":"system","subtype":"init","session_id":"sess-mock-1"}'` + "\n")
	script.WriteString(`echo '{"type":"assistant","message":{"content":[{"type":"text","text":"Analyzing schema and creating pipeline..."}]}}'` + "\n")
	if createWS {
		script.WriteString(`mkdir -p "$PWD/pipelines/mock_sales"` + "\n")
		script.WriteString(`cat > "$PWD/pipelines/mock_sales/manifest.yaml" << 'EOF'
name: mock_sales
title: Mock Sales
extracts:
  - name: raw
    source_ref: demo
    sql: "SELECT 1 AS val"
transform:
  sql: "SELECT val FROM raw"
EOF` + "\n")
		script.WriteString(`echo '{"title":"Mock Sales","type":"bar"}' > "$PWD/pipelines/mock_sales/chart.json"` + "\n")
	}
	if sleepSec != "" {
		script.WriteString("sleep " + sleepSec + "\n")
	}
	script.WriteString(`echo '{"type":"result","result":"Done"}'` + "\n")

	cmd := exec.Command("sh", "-c", script.String())
	return &agentshim.BuiltCommand{Cmd: cmd}, nil
}

func TestBuilderAgentEnginesRunSSEAndWorkspaceDiff(t *testing.T) {
	mock := &mockBuilderAdapter{createWS: true}
	runner := agentshim.New([]agentshim.Adapter{mock})
	wsDir := t.TempDir()
	dataDir := t.TempDir()

	srv := New(Config{
		WorkspaceDir: wsDir,
		DataDir:      dataDir,
		AgentRunner:  runner,
	})
	defer srv.Close()

	// Setup admin auth session
	cookie := setupTestAdminSession(t, srv)

	// 1. Probe engines
	req := httptest.NewRequest(http.MethodGet, "/api/v1/builder/engines?refresh=1", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("engines status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var engResp struct {
		Enabled       bool                `json:"enabled"`
		DefaultEngine string              `json:"default_engine"`
		Engines       []builderEngineInfo `json:"engines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &engResp); err != nil {
		t.Fatalf("decode engines: %v", err)
	}
	if !engResp.Enabled || engResp.DefaultEngine != "mock-agent" || len(engResp.Engines) != 1 {
		t.Fatalf("unexpected engines resp: %+v", engResp)
	}

	// 2. Start builder run
	startBody, _ := json.Marshal(map[string]string{
		"engine": "mock-agent",
		"prompt": "build mock sales chart",
	})
	startReq := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(startBody))
	startReq.AddCookie(cookie)
	startRec := httptest.NewRecorder()
	srv.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusAccepted {
		t.Fatalf("start status = %d, body = %s", startRec.Code, startRec.Body.String())
	}
	var startResp struct {
		RunID string `json:"run_id"`
	}
	_ = json.Unmarshal(startRec.Body.Bytes(), &startResp)
	if startResp.RunID == "" {
		t.Fatalf("expected non-empty run_id")
	}

	// 3. Stream SSE events until completion
	sseReq := httptest.NewRequest(http.MethodGet, "/api/v1/builder/runs/"+startResp.RunID+"/events?project=default", nil)
	sseReq.AddCookie(cookie)
	sseRec := httptest.NewRecorder()
	srv.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK {
		t.Fatalf("sse status = %d, body = %s", sseRec.Code, sseRec.Body.String())
	}
	bodyStr := sseRec.Body.String()
	if !strings.Contains(bodyStr, `"type":"workspace_diff"`) || !strings.Contains(bodyStr, `"mock_sales"`) {
		t.Fatalf("expected workspace_diff for mock_sales in SSE stream, got:\n%s", bodyStr)
	}
	if !strings.Contains(bodyStr, `"type":"done"`) || !strings.Contains(bodyStr, `"sess-mock-1"`) {
		t.Fatalf("expected done event with session_id in SSE stream, got:\n%s", bodyStr)
	}

	// Verify agentshim request fields passed by Chartrun
	mock.mu.Lock()
	gotReq := mock.lastReq
	mock.mu.Unlock()
	if !gotReq.SkipGitRepoCheck {
		t.Fatalf("expected SkipGitRepoCheck=true")
	}
	if gotReq.ApprovalMode != agentshim.ApprovalModeWorkspaceWrite {
		t.Fatalf("approval mode = %q, want workspace-write", gotReq.ApprovalMode)
	}
	if len(gotReq.AllowedTools) == 0 || gotReq.AllowedTools[0] != "mcp__chartrun__*" {
		t.Fatalf("unexpected AllowedTools: %v", gotReq.AllowedTools)
	}
	if len(gotReq.WritableDirs) == 0 {
		t.Fatalf("expected WritableDirs to include dataDir")
	}

	// 4. Cross-project isolation check
	crossReq := httptest.NewRequest(http.MethodGet, "/api/v1/builder/runs/"+startResp.RunID+"/events?project=other_proj", nil)
	crossReq.AddCookie(cookie)
	crossRec := httptest.NewRecorder()
	srv.ServeHTTP(crossRec, crossReq)
	if crossRec.Code != http.StatusNotFound {
		t.Fatalf("cross-project SSE expected 404, got %d", crossRec.Code)
	}

	// 5. Disable via env var
	t.Setenv("CHARTRUN_DISABLE_LOCAL_AGENT", "1")
	disReq := httptest.NewRequest(http.MethodGet, "/api/v1/builder/engines", nil)
	disReq.AddCookie(cookie)
	disRec := httptest.NewRecorder()
	srv.ServeHTTP(disRec, disReq)
	if !strings.Contains(disRec.Body.String(), `"enabled":false`) {
		t.Fatalf("expected enabled:false when CHARTRUN_DISABLE_LOCAL_AGENT=1, got %s", disRec.Body.String())
	}
}

func TestBuilderAgentConcurrencyLockAndCancel(t *testing.T) {
	mock := &mockBuilderAdapter{sleepSec: "5"}
	runner := agentshim.New([]agentshim.Adapter{mock})
	srv := New(Config{
		WorkspaceDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AgentRunner:  runner,
	})
	defer srv.Close()

	cookie := setupTestAdminSession(t, srv)

	startBody, _ := json.Marshal(map[string]string{
		"engine": "mock-agent",
		"prompt": "long task",
	})
	r1 := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(startBody))
	r1.AddCookie(cookie)
	rec1 := httptest.NewRecorder()
	srv.ServeHTTP(rec1, r1)
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("first run status = %d", rec1.Code)
	}
	var resp1 struct {
		RunID string `json:"run_id"`
	}
	_ = json.Unmarshal(rec1.Body.Bytes(), &resp1)

	// Second concurrent run in same project must return 409 Conflict
	r2 := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs?project=default", bytes.NewReader(startBody))
	r2.AddCookie(cookie)
	rec2 := httptest.NewRecorder()
	srv.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusConflict {
		t.Fatalf("concurrent run expected 409, got %d: %s", rec2.Code, rec2.Body.String())
	}

	// Cancel active run
	cReq := httptest.NewRequest(http.MethodPost, "/api/v1/builder/runs/"+resp1.RunID+"/cancel?project=default", nil)
	cReq.AddCookie(cookie)
	cRec := httptest.NewRecorder()
	srv.ServeHTTP(cRec, cReq)
	if cRec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, body = %s", cRec.Code, cRec.Body.String())
	}

	// Wait briefly for process-group termination and lock release
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		run, _ := srv.builderRuns.get(resp1.RunID)
		run.mu.Lock()
		closed := run.closed
		run.mu.Unlock()
		if closed {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	run, _ := srv.builderRuns.get(resp1.RunID)
	run.mu.Lock()
	closed := run.closed
	run.mu.Unlock()
	if !closed {
		t.Fatalf("expected canceled run to close promptly")
	}
}

func setupTestAdminSession(t *testing.T, srv *Server) *http.Cookie {
	t.Helper()
	setupBody, _ := json.Marshal(map[string]string{"password": "test-password-123"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", bytes.NewReader(setupBody))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("auth setup status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if strings.Contains(strings.ToLower(c.Name), "session") || strings.Contains(strings.ToLower(c.Name), "chartrun") {
			return c
		}
	}
	// Fallback: return first cookie
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("no session cookie returned by auth setup (dataDir=%s)", filepath.Clean(srv.dataDir))
	}
	_ = os.Setenv("CHARTRUN_TEST_SESSION", "1")
	return cookies[0]
}
