package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/chartrun/internal/cache"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/crypto"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/federation"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/sqlguard"
	"github.com/pandanrain/chartrun/internal/store/sqlite"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestMCPToolsStoreQueryPIIDryRunAndProxy(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	bizDBPath := filepath.Join(tmpDir, "biz.db")
	bizDB, err := sql.Open("sqlite", bizDBPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = bizDB.Exec(`
		CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT, phone TEXT, dt TEXT, revenue REAL);
		INSERT INTO users VALUES (1, 'alice@example.com', '13800138000', '2026-12-28', 100.5);
		INSERT INTO users VALUES (2, 'bob@example.com', '13900139000', '2026-12-29', 250.0);
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = bizDB.Close()

	st, err := sqlite.Open(ctx, filepath.Join(tmpDir, "meta.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cipher, err := crypto.NewAESGCMCipherFromPassphrase("mcp-test-master-key")
	if err != nil {
		t.Fatal(err)
	}
	encSecrets, err := cipher.EncryptMap(map[string]string{"dsn": bizDBPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DataSources().Create(ctx, contract.DataSource{
		ID:               "ds_biz",
		ProjectID:        contract.DefaultProjectID,
		Name:             "biz_sqlite",
		Type:             contract.SourceSQLite,
		Config:           map[string]any{"path": bizDBPath},
		EncryptedSecrets: encSecrets,
		SecretKeys:       []string{"dsn"},
		Enabled:          true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.DataSources().Create(ctx, contract.DataSource{
		ID:        "ds_disabled",
		ProjectID: contract.DefaultProjectID,
		Name:      "disabled_db",
		Type:      contract.SourceSQLite,
		Enabled:   false,
	}); err != nil {
		t.Fatal(err)
	}

	wsDir := filepath.Join(tmpDir, "workspace")
	pipeDir := filepath.Join(wsDir, "pipelines", "daily_rev")
	if err := os.MkdirAll(pipeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(pipeDir, "manifest.yaml"), []byte(`name: daily_rev
title_zh: 每日收入
title_en: Daily Revenue
extracts:
  - name: users
    source_ref: biz_sqlite
    sql_file: extract_users.sql
transform_sql: transform.sql
chart_file: chart.json
`), 0o644)
	_ = os.WriteFile(filepath.Join(pipeDir, "extract_users.sql"), []byte("SELECT dt, revenue FROM users"), 0o644)
	_ = os.WriteFile(filepath.Join(pipeDir, "transform.sql"), []byte("SELECT dt, SUM(revenue) AS total_rev FROM users GROUP BY dt ORDER BY dt"), 0o644)
	_ = os.WriteFile(filepath.Join(pipeDir, "chart.json"), []byte(`{
  "type": "line",
  "title_zh": "每日收入",
  "title_en": "Daily Revenue",
  "x": "dt",
  "series": [{"field": "total_rev", "label_zh": "收入"}],
  "columns": {
    "dt": {"label_zh": "日期", "label_en": "Date", "description_zh": "统计日期"}
  }
}`), 0o644)

	reg := extractor.NewDefaultRegistry(sqlguard.New())
	eng := engine.New(reg, cache.NewPartitionCache(filepath.Join(tmpDir, "cache")), federation.NewDuckDBEngine())
	srv := NewServer(Config{
		Store:        st,
		Cipher:       cipher,
		Registry:     reg,
		Engine:       eng,
		Redactor:     pii.NewDefaultRedactor(pii.ModeMask),
		WorkspaceDir: wsDir,
	})

	// 1. Ping, notification skip, parse error, unknown method
	var stdioOut bytes.Buffer
	stdioIn := strings.Join([]string{
		`not-valid-json`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":2,"method":"unknown/method"}`,
	}, "\n") + "\n"
	if err := srv.ServeStdio(ctx, strings.NewReader(stdioIn), &stdioOut); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}
	outLines := strings.Split(strings.TrimSpace(stdioOut.String()), "\n")
	if len(outLines) != 3 {
		t.Fatalf("expected 3 responses, got %d: %s", len(outLines), stdioOut.String())
	}

	// 2. list_projects & BoundProject
	boundCtx := WithBoundProject(ctx, "default")
	if BoundProject(boundCtx) != "default" {
		t.Fatalf("expected BoundProject=default, got %q", BoundProject(boundCtx))
	}
	projResp := srv.HandleRequest(boundCtx, rpcRequest{
		JSONRPC: "2.0",
		ID:      10,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"list_projects","arguments":{}}`),
	})
	if projResp.Error != nil {
		t.Fatalf("list_projects failed: %+v", projResp.Error)
	}

	// 3. list_datasources does not leak encrypted secrets
	dsResp := srv.HandleRequest(ctx, rpcRequest{
		JSONRPC: "2.0",
		ID:      11,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"list_datasources","arguments":{}}`),
	})
	dsJSON, _ := json.Marshal(dsResp)
	if !strings.Contains(string(dsJSON), "biz_sqlite") || strings.Contains(string(dsJSON), bizDBPath) {
		t.Fatalf("list_datasources output unexpected or leaked secret: %s", dsJSON)
	}

	// 4. query_datasource redacts PII and rejects disabled datasource
	qResp := srv.HandleRequest(ctx, rpcRequest{
		JSONRPC: "2.0",
		ID:      12,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"query_datasource","arguments":{"source_ref":"biz_sqlite","sql":"SELECT id, email, phone FROM users","limit":10}}`),
	})
	qJSON, _ := json.Marshal(qResp)
	if strings.Contains(string(qJSON), "alice@example.com") || strings.Contains(string(qJSON), "13800138000") {
		t.Fatalf("expected PII redaction in query_datasource, got: %s", qJSON)
	}

	disabledResp := srv.HandleRequest(ctx, rpcRequest{
		JSONRPC: "2.0",
		ID:      13,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"query_datasource","arguments":{"source_ref":"disabled_db","sql":"SELECT 1"}}`),
	})
	disJSON, _ := json.Marshal(disabledResp)
	if !strings.Contains(string(disJSON), "isError") {
		t.Fatalf("expected error for disabled datasource, got: %s", disJSON)
	}

	// 5. dry_run_pipeline detects missing column docs (total_rev) and rejects path escape
	drResp := srv.HandleRequest(ctx, rpcRequest{
		JSONRPC: "2.0",
		ID:      14,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"dry_run_pipeline","arguments":{"pipeline_dir":"pipelines/daily_rev"}}`),
	})
	drJSON, _ := json.Marshal(drResp)
	if !strings.Contains(string(drJSON), "revenue") || !strings.Contains(string(drJSON), "missing_column_docs") {
		t.Fatalf("expected dry_run_pipeline to report missing_column_docs for revenue: %s", drJSON)
	}

	escResp := srv.HandleRequest(ctx, rpcRequest{
		JSONRPC: "2.0",
		ID:      15,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"dry_run_pipeline","arguments":{"pipeline_dir":"../../etc"}}`),
	})
	escJSON, _ := json.Marshal(escResp)
	if !strings.Contains(string(escJSON), "escapes project") {
		t.Fatalf("expected workspace escape rejection, got: %s", escJSON)
	}

	// 6. Remote proxy mode with mock RoundTripper
	remoteBase := (&url.URL{Scheme: "https", Host: "localhost"}).String()
	proxySrv := NewServer(Config{
		RemoteServerURL: remoteBase,
		RemoteToken:     "chrt_ro_testtoken",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer chrt_ro_testtoken" {
					return &http.Response{
						StatusCode: http.StatusUnauthorized,
						Body:       io.NopCloser(strings.NewReader(`{"error":"unauthorized"}`)),
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"projects":[{"id":"default","name":"Default"}]}`)),
				}, nil
			}),
		},
	})
	proxyResp := proxySrv.HandleRequest(ctx, rpcRequest{
		JSONRPC: "2.0",
		ID:      16,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"list_projects","arguments":{}}`),
	})
	proxyJSON, _ := json.Marshal(proxyResp)
	if !strings.Contains(string(proxyJSON), "Default") {
		t.Fatalf("remote proxy list_projects failed: %s", proxyJSON)
	}

	// 7. SSETransport HandleMessage validation & session delivery
	sse := NewSSETransport(srv)
	rec404 := httptest.NewRecorder()
	sse.HandleMessage(rec404, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/message?session=missing", strings.NewReader(`{}`)))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown SSE session, got %d", rec404.Code)
	}

	sessionCh := make(chan []byte, 4)
	sse.mu.Lock()
	sse.sessions["sess_1"] = sessionCh
	sse.mu.Unlock()

	rec202 := httptest.NewRecorder()
	sse.HandleMessage(rec202, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/message?session=sess_1", strings.NewReader(`{"jsonrpc":"2.0","id":99,"method":"ping"}`)))
	if rec202.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for valid SSE message, got %d", rec202.Code)
	}
	select {
	case msg := <-sessionCh:
		if !strings.Contains(string(msg), `"id":99`) {
			t.Fatalf("unexpected SSE payload: %s", msg)
		}
	default:
		t.Fatal("expected SSE session channel to receive JSON-RPC response")
	}
}
