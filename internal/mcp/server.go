package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/pii"
)

const (
	protocolVersion = "2024-11-05"
	maxSampleRows   = 100
	scriptSampleMax = 5
)

// Server implements Chartrun's thin credential-injected MCP sandbox over JSON-RPC 2.0 stdio.
// It enforces read-only queries, LIMIT 100, PII redaction, and never writes production snapshots.
// When RemoteServerURL is configured, list_datasources and query_datasource proxy through the
// server's Bearer-token-authenticated /api/v1/mcp/* gateway so credentials never leave the server.
type Server struct {
	store           contract.Store
	cipher          contract.SecretCipher
	registry        contract.ExtractorRegistry
	engine          *engine.Engine
	redactor        *pii.Redactor
	workspaceDir    string
	remoteServerURL string
	remoteToken     string
	httpClient      *http.Client
}

// Config configures the MCP sandbox server.
type Config struct {
	Store           contract.Store
	Cipher          contract.SecretCipher
	Registry        contract.ExtractorRegistry
	Engine          *engine.Engine
	Redactor        *pii.Redactor
	WorkspaceDir    string
	RemoteServerURL string
	RemoteToken     string
	HTTPClient      *http.Client
}

// NewServer creates a new credential-injected MCP sandbox server.
func NewServer(cfg Config) *Server {
	redactor := cfg.Redactor
	if redactor == nil {
		redactor = pii.NewDefaultRedactor(pii.ModeMask)
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Server{
		store:           cfg.Store,
		cipher:          cfg.Cipher,
		registry:        cfg.Registry,
		engine:          cfg.Engine,
		redactor:        redactor,
		workspaceDir:    cfg.WorkspaceDir,
		remoteServerURL: strings.TrimRight(strings.TrimSpace(cfg.RemoteServerURL), "/"),
		remoteToken:     strings.TrimSpace(cfg.RemoteToken),
		httpClient:      httpClient,
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeStdio reads newline-delimited JSON-RPC 2.0 requests from in and writes responses to out.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}
		// Notifications have no ID and expect no response.
		if req.ID == nil && strings.HasPrefix(req.Method, "notifications/") {
			continue
		}
		resp := s.HandleRequest(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// HandleRequest dispatches a single MCP JSON-RPC request.
func (s *Server) HandleRequest(ctx context.Context, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "chartrun-mcp",
					"version": "0.5.0",
				},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}
	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}}
		}
		result, err := s.callTool(ctx, call.Name, call.Arguments)
		if err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
				},
			}
		}
		payload, _ := json.MarshalIndent(result, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(payload)}},
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (any, error) {
	switch name {
	case "list_datasources":
		return s.toolListDataSources(ctx)
	case "query_datasource":
		return s.toolQueryDataSource(ctx, args)
	case "dry_run_extract":
		return s.toolDryRunExtract(ctx, args)
	case "dry_run_pipeline":
		return s.toolDryRunPipeline(ctx, args)
	case "read_workspace_context":
		return s.toolReadWorkspaceContext()
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func (s *Server) proxyJSON(ctx context.Context, method, path string, reqBody any) (map[string]any, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.remoteServerURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.remoteToken != "" {
		req.Header.Set("Authorization", "Bearer "+s.remoteToken)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("remote MCP gateway request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote MCP gateway rejected (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode remote MCP response: %w", err)
	}
	return out, nil
}

func (s *Server) toolListDataSources(ctx context.Context) (any, error) {
	if s.remoteServerURL != "" {
		return s.proxyJSON(ctx, http.MethodGet, "/api/v1/mcp/datasources", nil)
	}
	if s.store == nil {
		return map[string]any{"datasources": []any{}}, nil
	}
	list, err := s.store.DataSources().List(ctx)
	if err != nil {
		return nil, err
	}
	sanitized := make([]map[string]any, 0, len(list))
	for _, ds := range list {
		sanitized = append(sanitized, map[string]any{
			"name":            ds.Name,
			"type":            ds.Type,
			"enabled":         ds.Enabled,
			"max_concurrency": ds.MaxConcurrency,
			"qps_limit":       ds.QPSLimit,
			"secret_keys":     ds.SecretKeys, // Key names only, never plaintext secrets
			"labels":          ds.Labels,
		})
	}
	return map[string]any{"datasources": sanitized}, nil
}

func (s *Server) toolQueryDataSource(ctx context.Context, args map[string]any) (any, error) {
	sourceName := strArg(args, "source_ref")
	sqlQuery := strArg(args, "sql")
	if sourceName == "" || sqlQuery == "" {
		return nil, fmt.Errorf("query_datasource requires 'source_ref' and 'sql'")
	}
	limit := intArg(args, "limit", maxSampleRows)
	if limit <= 0 || limit > maxSampleRows {
		limit = maxSampleRows
	}

	if s.remoteServerURL != "" {
		return s.proxyJSON(ctx, http.MethodPost, "/api/v1/mcp/query", map[string]any{
			"source_ref": sourceName,
			"sql":        sqlQuery,
			"limit":      limit,
		})
	}

	ds, secrets, err := s.resolveDataSourceAndSecrets(ctx, sourceName)
	if err != nil {
		return nil, err
	}
	ext, err := s.registry.Get(ds.Type)
	if err != nil {
		return nil, err
	}

	stream, err := ext.Extract(ctx, contract.ExtractRequest{
		DataSource:       ds,
		DecryptedSecrets: secrets,
		SandboxMode:      true, // Enforces LIMIT 100 & SQLGuard
		MaxRows:          limit,
		Spec: contract.ExtractSpec{
			Name:      "mcp_query",
			SourceRef: sourceName,
			SQL:       sqlQuery,
		},
	})
	if err != nil {
		return nil, err
	}
	defer stream.Close()

	rows, truncated, err := drainSampleRows(stream, limit)
	if err != nil {
		return nil, err
	}
	redacted := s.redactor.RedactRows(rows)
	return map[string]any{
		"source_ref": sourceName,
		"schema":     stream.Schema().Columns,
		"row_count":  len(redacted),
		"truncated":  truncated,
		"rows":       redacted,
	}, nil
}

func (s *Server) toolDryRunExtract(ctx context.Context, args map[string]any) (any, error) {
	scriptDir := strArg(args, "script_dir")
	sourceName := strArg(args, "source_ref")
	params, _ := args["params"].(map[string]any)
	if scriptDir == "" {
		return nil, fmt.Errorf("dry_run_extract requires 'script_dir'")
	}
	if !filepath.IsAbs(scriptDir) && s.workspaceDir != "" {
		scriptDir = filepath.Join(s.workspaceDir, scriptDir)
	}

	var secrets map[string]string
	ds := contract.DataSource{ID: "sandbox_script", Name: "sandbox_script", Type: contract.SourceScript}
	if sourceName != "" && s.store != nil {
		resolvedDS, sec, err := s.resolveDataSourceAndSecrets(ctx, sourceName)
		if err == nil {
			ds = resolvedDS
			secrets = sec
		}
	}

	ext, err := s.registry.Get(contract.SourceScript)
	if err != nil {
		return nil, err
	}
	stream, err := ext.Extract(ctx, contract.ExtractRequest{
		DataSource:       ds,
		DecryptedSecrets: secrets,
		SandboxMode:      true,
		MaxRows:          scriptSampleMax,
		Spec: contract.ExtractSpec{
			Name:   "mcp_script_dry_run",
			Params: params,
			Script: &contract.ScriptExtractConfig{Dir: scriptDir},
		},
	})
	if err != nil {
		return nil, err
	}
	defer stream.Close()

	rows, truncated, err := drainSampleRows(stream, scriptSampleMax)
	if err != nil {
		return nil, err
	}
	redacted := s.redactor.RedactRows(rows)
	return map[string]any{
		"script_dir": scriptDir,
		"schema":     stream.Schema().Columns,
		"sample_n":   len(redacted),
		"truncated":  truncated,
		"samples":    redacted,
	}, nil
}

func (s *Server) toolDryRunPipeline(ctx context.Context, args map[string]any) (any, error) {
	if s.engine == nil {
		return nil, fmt.Errorf("pipeline engine not configured in MCP server")
	}
	pipelineDir := strArg(args, "pipeline_dir")
	if pipelineDir == "" {
		return nil, fmt.Errorf("dry_run_pipeline requires 'pipeline_dir'")
	}
	if !filepath.IsAbs(pipelineDir) && s.workspaceDir != "" {
		pipelineDir = filepath.Join(s.workspaceDir, pipelineDir)
	}
	params, _ := args["params"].(map[string]any)

	manifest, err := engine.LoadPipelineManifest(pipelineDir)
	if err != nil {
		return nil, err
	}

	sources, secrets := s.loadAllDataSources(ctx)
	res, err := s.engine.RunPipeline(ctx, contract.PipelineRunRequest{
		Manifest:     manifest,
		DataSources:  sources,
		Secrets:      secrets,
		Params:       params,
		SandboxMode:  true, // Never writes production snapshots; enforces LIMIT 100
		PreviewLimit: 20,
	})
	if err != nil {
		return nil, err
	}
	res.PreviewRows = s.redactor.RedactRows(res.PreviewRows)
	return res, nil
}

func (s *Server) toolReadWorkspaceContext() (any, error) {
	if s.workspaceDir == "" {
		return map[string]any{"corrections": "", "cross_source_maps": ""}, nil
	}
	readOpt := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(s.workspaceDir, rel))
		if err != nil {
			return ""
		}
		return string(b)
	}
	return map[string]any{
		"corrections_md":         readOpt("context/corrections.md"),
		"cross_source_maps_yaml": readOpt("context/cross_source_maps.yaml"),
	}, nil
}

func (s *Server) resolveDataSourceAndSecrets(ctx context.Context, name string) (contract.DataSource, map[string]string, error) {
	if s.store == nil {
		return contract.DataSource{}, nil, fmt.Errorf("datasource %q not found (no store configured)", name)
	}
	ds, err := s.store.DataSources().GetByName(ctx, name)
	if err != nil {
		return contract.DataSource{}, nil, fmt.Errorf("load datasource %q: %w", name, err)
	}
	if !ds.Enabled {
		return contract.DataSource{}, nil, fmt.Errorf("datasource %q is disabled", name)
	}
	var secrets map[string]string
	if ds.EncryptedSecrets != "" && s.cipher != nil {
		secrets, err = s.cipher.DecryptMap(ds.EncryptedSecrets)
		if err != nil {
			return contract.DataSource{}, nil, fmt.Errorf("decrypt datasource %q secrets: %w", name, err)
		}
	}
	return ds, secrets, nil
}

func (s *Server) loadAllDataSources(ctx context.Context) (map[string]contract.DataSource, map[string]map[string]string) {
	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if s.store == nil {
		return sources, secrets
	}
	list, err := s.store.DataSources().List(ctx)
	if err != nil {
		return sources, secrets
	}
	for _, ds := range list {
		if !ds.Enabled {
			continue
		}
		sources[ds.Name] = ds
		if ds.EncryptedSecrets != "" && s.cipher != nil {
			if sec, err := s.cipher.DecryptMap(ds.EncryptedSecrets); err == nil {
				secrets[ds.Name] = sec
			}
		}
	}
	return sources, secrets
}

func drainSampleRows(stream contract.RecordStream, maxRows int) ([]map[string]any, bool, error) {
	schema := stream.Schema()
	rows := make([]map[string]any, 0, maxRows)
	truncated := false
	for stream.Next() {
		if len(rows) >= maxRows {
			truncated = true
			break
		}
		rec := stream.Record()
		m := make(map[string]any, len(schema.Columns))
		for i, col := range schema.Columns {
			if i < len(rec) {
				m[col.Name] = rec[i]
			}
		}
		rows = append(rows, m)
	}
	if err := stream.Err(); err != nil {
		return nil, false, err
	}
	return rows, truncated, nil
}

func strArg(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func intArg(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	switch x := m[key].(type) {
	case float64:
		return int(x)
	case int:
		return x
	default:
		return def
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "list_datasources",
			"description": "List configured Chartrun datasources (metadata and secret key names only; credentials are never exposed).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "query_datasource",
			"description": "Execute a read-only SELECT/WITH query against a configured SQL datasource with automatic LIMIT 100 and PII redaction.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"source_ref", "sql"},
				"properties": map[string]any{
					"source_ref": map[string]any{"type": "string"},
					"sql":        map[string]any{"type": "string"},
					"limit":      map[string]any{"type": "integer", "maximum": maxSampleRows},
				},
			},
		},
		{
			"name":        "dry_run_extract",
			"description": "Run a reusable script extractor in a credential-injected sandbox and return at most 5 PII-redacted sample rows.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"script_dir"},
				"properties": map[string]any{
					"script_dir": map[string]any{"type": "string"},
					"source_ref": map[string]any{"type": "string"},
					"params":     map[string]any{"type": "object"},
				},
			},
		},
		{
			"name":        "dry_run_pipeline",
			"description": "Run a full multi-source pipeline manifest in sandbox mode (LIMIT 100, PII redacted, no production snapshot written).",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"pipeline_dir"},
				"properties": map[string]any{
					"pipeline_dir": map[string]any{"type": "string"},
					"params":       map[string]any{"type": "object"},
				},
			},
		},
		{
			"name":        "read_workspace_context",
			"description": "Read workspace/context/corrections.md and workspace/context/cross_source_maps.yaml.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

// DefaultRegistry exposes the default extractor registry helper for callers wiring MCP.
var DefaultRegistry = extractor.NewDefaultRegistry
