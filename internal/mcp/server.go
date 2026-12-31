package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/workspace"
)

const (
	protocolVersion = "2024-11-05"
	maxSampleRows   = 100
	scriptSampleMax = 5

	mcpServerInstructions = `Chartrun MCP builds standalone, deterministic reporting pipelines outside the business repository.

HARD BOUNDARIES (NEVER VIOLATE):
- NEVER modify any code in the user's business repository.
- NEVER create database tables, migrations, backend APIs, or cron jobs.
- Read business repo source code strictly read-only for schema/enum definitions.
- Write ALL pipeline files exclusively under the workspace_project_dir/pipelines/<pipeline_id>/ returned by read_workspace_context.

MANDATORY WORKFLOW:
1. Identify the project ID from .chartrun.yaml in the repo root (or call list_projects).
2. Call read_workspace_context and list_datasources with project="<id>" to get workspace_project_dir, SKILL.md rules, and available datasources.
3. Inspect business models/enums read-only and explore samples via query_datasource (read-only, auto LIMIT 100, never SELECT * full tables).
4. Author manifest.yaml (with title_zh/title_en without repeating the project name prefix, assertions, partition_by for date-ranged extracts, and dynamic relative date params such as start_date: "today-6d" / end_date: "today" or "today-1d" for T-1 instead of hardcoded YYYY-MM-DD dates), extract_*.sql (explicit columns — never SELECT *, sargable WHERE filters on indexed time columns using {{param.start_date}} / {{param.end_date}} without wrapping indexed columns in DATE()/FROM_UNIXTIME()), transform.sql, and chart.json under workspace_project_dir/pipelines/<pipeline_id>/. In chart.json, ALWAYS populate columns.<field> for EVERY output column of transform.sql with {label_zh, label_en, description_zh, description_en, formula} so table headers and metric tooltips explain the exact business rule in plain Chinese without manual editing.
5. Whenever a single business request is split into 2 or more related pipelines (e.g., trend + breakdown), ALSO create workspace_project_dir/reports/<report_name>.yaml (fields: name, title, enabled: true, panels: [{pipeline_id, title, col_span}]) so they render together under the Dashboard's Multi-Chart Reports tab.
6. MANDATORY SELF-CHECK & OPTIMIZATION LOOP: After authoring or modifying any pipeline, ALWAYS call dry_run_pipeline. If ready_for_handoff is false or has_warnings is true (any audit block/warn finding, EXPLAIN full-scan/slow-query warning, failed assertion, or missing_column_docs), DO NOT hand off to the user yet — automatically optimize the SQL/manifest/chart.json (add indexed time-range WHERE predicates, avoid wrapping indexed columns in functions, add partition_by/immutable_after, avoid SELECT *, fix assertions/column docs) and re-run dry_run_pipeline until ready_for_handoff is true (0 blocks, 0 avoidable warnings, all assertions PASS, missing_column_docs empty). Only then stop and hand off to the user for review in the Chartrun Web console (do not deploy automatically).`
)

type boundProjectKey struct{}

// WithBoundProject pins an MCP request context to a single project (used by project-scoped tokens).
// Wildcard "*" or empty values leave the context unbound.
func WithBoundProject(ctx context.Context, projectID string) context.Context {
	p := strings.TrimSpace(projectID)
	if p == "" || p == "*" {
		return ctx
	}
	return context.WithValue(ctx, boundProjectKey{}, contract.NormalizeProjectID(p))
}

// BoundProject returns the project ID pinned on ctx, or "" if the request is not pinned.
func BoundProject(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(boundProjectKey{}).(string); ok {
		return v
	}
	return ""
}

// Server implements Chartrun's thin credential-injected MCP sandbox over JSON-RPC 2.0 stdio.
// It enforces read-only queries, LIMIT 100, PII redaction, project isolation, and never writes production snapshots.
// When RemoteServerURL is configured, list_datasources and query_datasource proxy through the
// server's Bearer-token-authenticated /api/v1/mcp/* gateway so credentials never leave the server.
type Server struct {
	store           contract.Store
	cipher          contract.SecretCipher
	registry        contract.ExtractorRegistry
	engine          *engine.Engine
	redactor        *pii.Redactor
	workspaceDir    string
	defaultProject  string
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
	DefaultProject  string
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
		defaultProject:  contract.NormalizeProjectID(cfg.DefaultProject),
		remoteServerURL: strings.TrimRight(strings.TrimSpace(cfg.RemoteServerURL), "/"),
		remoteToken:     strings.TrimSpace(cfg.RemoteToken),
		httpClient:      httpClient,
	}
}

func (s *Server) resolveProject(ctx context.Context, args map[string]any) string {
	if bound := BoundProject(ctx); bound != "" {
		return bound
	}
	if p := strArg(args, "project"); p != "" {
		return contract.NormalizeProjectID(p)
	}
	if s.defaultProject != "" {
		return s.defaultProject
	}
	return contract.DefaultProjectID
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
				"instructions": mcpServerInstructions,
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
	case "list_projects":
		return s.toolListProjects(ctx)
	case "list_datasources":
		return s.toolListDataSources(ctx, args)
	case "query_datasource":
		return s.toolQueryDataSource(ctx, args)
	case "dry_run_extract":
		return s.toolDryRunExtract(ctx, args)
	case "dry_run_pipeline":
		return s.toolDryRunPipeline(ctx, args)
	case "read_workspace_context":
		return s.toolReadWorkspaceContext(ctx, args)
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

func (s *Server) toolListProjects(ctx context.Context) (any, error) {
	if s.remoteServerURL != "" {
		return s.proxyJSON(ctx, http.MethodGet, "/api/v1/mcp/projects", nil)
	}
	bound := BoundProject(ctx)
	if s.store == nil {
		if bound != "" {
			return map[string]any{
				"default_project": bound,
				"projects":        []map[string]any{{"id": bound, "name": bound}},
			}, nil
		}
		return map[string]any{
			"default_project": s.defaultProject,
			"projects":        []map[string]any{{"id": contract.DefaultProjectID, "name": "Default"}},
		}, nil
	}
	if bound != "" {
		p, err := s.store.Projects().GetByID(ctx, bound)
		if err != nil {
			return map[string]any{
				"default_project": bound,
				"projects":        []contract.Project{},
			}, nil
		}
		return map[string]any{
			"default_project": bound,
			"projects":        []contract.Project{p},
		}, nil
	}
	list, err := s.store.Projects().List(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"default_project": s.defaultProject,
		"projects":        list,
	}, nil
}

func (s *Server) toolListDataSources(ctx context.Context, args map[string]any) (any, error) {
	proj := s.resolveProject(ctx, args)
	if s.remoteServerURL != "" {
		return s.proxyJSON(ctx, http.MethodGet, "/api/v1/mcp/datasources?project="+url.QueryEscape(proj), nil)
	}
	if s.store == nil {
		return map[string]any{"project": proj, "datasources": []any{}}, nil
	}
	list, err := s.store.DataSources().List(ctx, proj)
	if err != nil {
		return nil, err
	}
	sanitized := make([]map[string]any, 0, len(list))
	for _, ds := range list {
		sanitized = append(sanitized, map[string]any{
			"project_id":      ds.ProjectID,
			"name":            ds.Name,
			"type":            ds.Type,
			"enabled":         ds.Enabled,
			"max_concurrency": ds.MaxConcurrency,
			"qps_limit":       ds.QPSLimit,
			"secret_keys":     ds.SecretKeys,
			"labels":          ds.Labels,
		})
	}
	return map[string]any{"project": proj, "datasources": sanitized}, nil
}

func (s *Server) toolQueryDataSource(ctx context.Context, args map[string]any) (any, error) {
	proj := s.resolveProject(ctx, args)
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
		return s.proxyJSON(ctx, http.MethodPost, "/api/v1/mcp/query?project="+url.QueryEscape(proj), map[string]any{
			"project":    proj,
			"source_ref": sourceName,
			"sql":        sqlQuery,
			"limit":      limit,
		})
	}

	ds, secrets, err := s.resolveDataSourceAndSecrets(ctx, proj, sourceName)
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
		SandboxMode:      true,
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
		"project":    proj,
		"source_ref": sourceName,
		"schema":     stream.Schema().Columns,
		"row_count":  len(redacted),
		"truncated":  truncated,
		"rows":       redacted,
	}, nil
}

func (s *Server) toolDryRunExtract(ctx context.Context, args map[string]any) (any, error) {
	proj := s.resolveProject(ctx, args)
	projDir := workspace.ProjectDir(s.workspaceDir, proj)
	scriptDir := strArg(args, "script_dir")
	sourceName := strArg(args, "source_ref")
	params, _ := args["params"].(map[string]any)
	if scriptDir == "" {
		return nil, fmt.Errorf("dry_run_extract requires 'script_dir'")
	}
	if !filepath.IsAbs(scriptDir) && projDir != "" {
		scriptDir = filepath.Join(projDir, scriptDir)
	}
	if projDir != "" && !workspace.IsWithinDir(projDir, scriptDir) {
		return nil, fmt.Errorf("script_dir %q escapes project %q workspace", scriptDir, proj)
	}

	var secrets map[string]string
	ds := contract.DataSource{ID: "sandbox_script", ProjectID: proj, Name: "sandbox_script", Type: contract.SourceScript}
	if sourceName != "" && s.store != nil {
		resolvedDS, sec, err := s.resolveDataSourceAndSecrets(ctx, proj, sourceName)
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
		"project":    proj,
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
	proj := s.resolveProject(ctx, args)
	projDir := workspace.ProjectDir(s.workspaceDir, proj)
	pipelineDir := strArg(args, "pipeline_dir")
	if pipelineDir == "" {
		return nil, fmt.Errorf("dry_run_pipeline requires 'pipeline_dir'")
	}
	if !filepath.IsAbs(pipelineDir) && projDir != "" {
		pipelineDir = filepath.Join(projDir, pipelineDir)
	}
	if projDir != "" && !workspace.IsWithinDir(projDir, pipelineDir) {
		return nil, fmt.Errorf("pipeline_dir %q escapes project %q workspace", pipelineDir, proj)
	}
	params, _ := args["params"].(map[string]any)

	bundle, err := engine.LoadPipelineBundle(pipelineDir)
	if err != nil {
		return nil, err
	}
	if err := engine.ValidatePipelineBundle(bundle); err != nil {
		return map[string]any{
			"pipeline_name":     bundle.Manifest.Name,
			"blocked":           true,
			"has_warnings":      true,
			"ready_for_handoff": false,
			"action_required":   "fix_and_rerun",
			"error":             "pipeline validation failed: " + err.Error(),
			"optimization_hint": "Fix the pipeline bundle/manifest/chart validation error and call dry_run_pipeline again.",
		}, nil
	}
	manifest := bundle.Manifest

	sources, secrets := s.loadAllDataSources(ctx, proj)
	runReq := contract.PipelineRunRequest{
		Manifest:     manifest,
		DataSources:  sources,
		Secrets:      secrets,
		Params:       params,
		SandboxMode:  true,
		PreviewLimit: 20,
	}

	// Run security & large-table EXPLAIN performance audit BEFORE executing any extract query.
	audit := s.engine.AuditPipeline(ctx, runReq)
	if audit.Blocked {
		return map[string]any{
			"pipeline_name":     manifest.Name,
			"blocked":           true,
			"has_warnings":      true,
			"ready_for_handoff": false,
			"action_required":   "fix_and_rerun",
			"audit":             audit,
			"audit_hint":        "Pipeline execution was BLOCKED by Chartrun's security/performance audit (e.g., unsafe SQL or large-table full scan in EXPLAIN). Fix all 'block' findings in audit.findings (add indexed time-range WHERE predicates, avoid wrapping indexed columns in functions, avoid SELECT *) and re-run dry_run_pipeline.",
		}, nil
	}

	res, err := s.engine.RunPipeline(ctx, runReq)
	if err != nil {
		return nil, err
	}
	res.PreviewRows = s.redactor.RedactRows(res.PreviewRows)
	audit.AppendFindings(engine.AuditRunDurations(res, true)...)

	failedAssertions := 0
	for _, a := range res.Assertions {
		if !a.Passed {
			failedAssertions++
		}
	}
	missingDocs := findMissingColumnDocs(pipelineDir, manifest.ChartFile, res.Columns)
	hasWarnings := res.HasWarnings || failedAssertions > 0 || audit.WarnCount > 0 || len(missingDocs) > 0
	out := map[string]any{
		"pipeline_name":     res.PipelineName,
		"output_path":       res.OutputPath,
		"columns":           res.Columns,
		"row_count":         res.RowCount,
		"preview_rows":      res.PreviewRows,
		"extracts":          res.Extracts,
		"assertions":        res.Assertions,
		"has_warnings":      hasWarnings,
		"ready_for_handoff": !hasWarnings,
		"duration":          res.Duration,
		"audit":             audit,
	}
	if len(missingDocs) > 0 {
		out["missing_column_docs"] = missingDocs
		out["column_docs_hint"] = "Update chart.json -> columns.<field> with label_zh, label_en, description_zh (plain Chinese business definition), description_en, and formula for every column listed in missing_column_docs, then re-run dry_run_pipeline."
	}
	if hasWarnings {
		out["action_required"] = "fix_and_rerun"
		var issues []string
		if audit.WarnCount > 0 {
			issues = append(issues, fmt.Sprintf("%d audit/EXPLAIN warning(s)", audit.WarnCount))
		}
		if failedAssertions > 0 {
			issues = append(issues, fmt.Sprintf("%d failed assertion(s)", failedAssertions))
		}
		if len(missingDocs) > 0 {
			issues = append(issues, fmt.Sprintf("%d column(s) missing chart.json docs", len(missingDocs)))
		}
		out["optimization_hint"] = fmt.Sprintf(
			"DO NOT hand off to the user yet — dry_run_pipeline reported %s. Automatically optimize SQL/manifest/chart.json to resolve every finding in audit.findings, failed assertions, and missing_column_docs, then call dry_run_pipeline again until ready_for_handoff is true. Only if a warning is genuinely unavoidable due to underlying table schema/lack of indexes, explain why in your final summary.",
			strings.Join(issues, ", "),
		)
	}
	return out, nil
}

func findMissingColumnDocs(pipelineDir, chartFile string, columns []string) []string {
	if len(columns) == 0 {
		return nil
	}
	cf := strings.TrimSpace(chartFile)
	if cf == "" {
		cf = "chart.json"
	}
	chartPath := filepath.Join(pipelineDir, cf)
	var chartCols map[string]any
	if raw, err := os.ReadFile(chartPath); err == nil {
		var doc map[string]any
		if json.Unmarshal(raw, &doc) == nil {
			chartCols, _ = doc["columns"].(map[string]any)
		}
	}
	var missing []string
	for _, col := range columns {
		entry, ok := chartCols[col].(map[string]any)
		if !ok || entry == nil {
			missing = append(missing, col)
			continue
		}
		labelZH, _ := entry["label_zh"].(string)
		labelEN, _ := entry["label_en"].(string)
		descZH, _ := entry["description_zh"].(string)
		if strings.TrimSpace(labelZH) == "" || strings.TrimSpace(labelEN) == "" || strings.TrimSpace(descZH) == "" {
			missing = append(missing, col)
		}
	}
	return missing
}

func (s *Server) toolReadWorkspaceContext(ctx context.Context, args map[string]any) (any, error) {
	proj := s.resolveProject(ctx, args)
	projDir := workspace.ProjectDir(s.workspaceDir, proj)
	skillMD := workspace.DefaultSKILLMD
	if s.workspaceDir != "" {
		if b, err := os.ReadFile(filepath.Join(s.workspaceDir, "SKILL.md")); err == nil && len(bytes.TrimSpace(b)) > 0 {
			skillMD = string(b)
		}
	}
	hardBoundaries := []string{
		"NEVER modify any code in the business repository; read repo code strictly read-only for schema/enum definitions.",
		"NEVER create database tables, migrations, backend APIs, or cron jobs.",
		"Write ALL pipeline files exclusively under workspace_project_dir/pipelines/<pipeline_id>/.",
		"After writing or editing a pipeline, ALWAYS call dry_run_pipeline and keep optimizing automatically until ready_for_handoff is true (0 audit blocks, 0 avoidable warnings, all assertions PASS, missing_column_docs empty), then stop for user review in the Chartrun Web console.",
	}
	if projDir == "" {
		return map[string]any{
			"project":                proj,
			"hard_boundaries":        hardBoundaries,
			"skill_md":               skillMD,
			"corrections_md":         "",
			"cross_source_maps_yaml": "",
		}, nil
	}
	readOpt := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(projDir, rel))
		if err != nil {
			return ""
		}
		return string(b)
	}
	return map[string]any{
		"project":                proj,
		"workspace_project_dir":  projDir,
		"hard_boundaries":        hardBoundaries,
		"skill_md":               skillMD,
		"corrections_md":         readOpt("context/corrections.md"),
		"cross_source_maps_yaml": readOpt("context/cross_source_maps.yaml"),
	}, nil
}

func (s *Server) resolveDataSourceAndSecrets(ctx context.Context, projectID, name string) (contract.DataSource, map[string]string, error) {
	if s.store == nil {
		return contract.DataSource{}, nil, fmt.Errorf("datasource %q not found (no store configured)", name)
	}
	ds, err := s.store.DataSources().GetByName(ctx, projectID, name)
	if err != nil {
		return contract.DataSource{}, nil, fmt.Errorf("load datasource %q in project %q: %w", name, projectID, err)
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

func (s *Server) loadAllDataSources(ctx context.Context, projectID string) (map[string]contract.DataSource, map[string]map[string]string) {
	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if s.store == nil {
		return sources, secrets
	}
	list, err := s.store.DataSources().List(ctx, projectID)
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
	projectProp := map[string]any{
		"type":        "string",
		"description": "Optional business project ID (defaults to 'default'). Use list_projects to discover isolated projects.",
	}
	return []map[string]any{
		{
			"name":        "read_workspace_context",
			"description": "START HERE before designing or coding any Chartrun report. Returns workspace_project_dir, hard_boundaries (NEVER edit business repo code or create DB tables/APIs; write all files only under workspace_project_dir/pipelines/<id>/), full SKILL.md authoring guide, corrections.md, and cross_source_maps.yaml.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"project": projectProp},
			},
		},
		{
			"name":        "list_projects",
			"description": "List all isolated business projects configured in this Chartrun instance. Check .chartrun.yaml in the repo root first or call this to resolve the project ID before calling read_workspace_context.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "list_datasources",
			"description": "List configured read-only datasources for a project (metadata and secret key names only; credentials are never exposed). Call this alongside read_workspace_context before querying.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"project": projectProp},
			},
		},
		{
			"name":        "query_datasource",
			"description": "Execute a read-only SELECT/WITH query against a project's configured SQL datasource (auto LIMIT 100, PII redacted). Use this to explore schemas and samples; never run write SQL or SELECT * full tables.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"source_ref", "sql"},
				"properties": map[string]any{
					"project":    projectProp,
					"source_ref": map[string]any{"type": "string"},
					"sql":        map[string]any{"type": "string"},
					"limit":      map[string]any{"type": "integer", "maximum": maxSampleRows},
				},
			},
		},
		{
			"name":        "dry_run_extract",
			"description": "Run a reusable script extractor under workspace_project_dir in a credential-injected sandbox and return at most 5 PII-redacted sample rows.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"script_dir"},
				"properties": map[string]any{
					"project":    projectProp,
					"script_dir": map[string]any{"type": "string"},
					"source_ref": map[string]any{"type": "string"},
					"params":     map[string]any{"type": "object"},
				},
			},
		},
		{
			"name":        "dry_run_pipeline",
			"description": "MANDATORY verification step after writing or editing any pipeline under workspace_project_dir/pipelines/<id>/. Runs full bundle validation, static SQL security/performance audit, live read-only EXPLAIN, sandbox execution (LIMIT 100, PII redacted, zero production writes), assertions, and chart.json column-doc checks. If ready_for_handoff is false or has_warnings is true (audit warnings, EXPLAIN warnings, failed assertions, or missing_column_docs), DO NOT hand off yet — automatically optimize and re-run dry_run_pipeline until ready_for_handoff is true.",
			"inputSchema": map[string]any{
				"type":     "object",
				"required": []string{"pipeline_dir"},
				"properties": map[string]any{
					"project":      projectProp,
					"pipeline_dir": map[string]any{"type": "string"},
					"params":       map[string]any{"type": "object"},
				},
			},
		},
	}
}

// DefaultRegistry exposes the default extractor registry helper for callers wiring MCP.
var DefaultRegistry = extractor.NewDefaultRegistry
