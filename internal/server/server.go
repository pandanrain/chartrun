package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/pandanrain/chartrun/ee/draft"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/mcp"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/pro"
	"github.com/pandanrain/chartrun/internal/renderer"
	"github.com/pandanrain/chartrun/web"
)

// Server exposes Chartrun's minimal management & preview REST API, MCP proxy, and embedded Web console.
type Server struct {
	store        contract.Store
	cipher       contract.SecretCipher
	registry     contract.ExtractorRegistry
	engine       *engine.Engine
	proGate      *pro.Gate
	redactor     *pii.Redactor
	renderer     renderer.Renderer
	mcpSSE       *mcp.SSETransport
	workspaceDir string
	publicURL    string
	router       chi.Router
}

// Config configures the HTTP server.
type Config struct {
	Store        contract.Store
	Cipher       contract.SecretCipher
	Registry     contract.ExtractorRegistry
	Engine       *engine.Engine
	ProGate      *pro.Gate
	Redactor     *pii.Redactor
	Renderer     renderer.Renderer
	WorkspaceDir string
	PublicURL    string
}

// New constructs a Server with all API routes, MCP token-authenticated proxy, and embedded SPA fallback wired.
func New(cfg Config) *Server {
	gate := cfg.ProGate
	if gate == nil {
		gate, _ = pro.NewGate("", "")
	}
	redactor := cfg.Redactor
	if redactor == nil {
		redactor = pii.NewDefaultRedactor(pii.ModeMask)
	}
	s := &Server{
		store:        cfg.Store,
		cipher:       cfg.Cipher,
		registry:     cfg.Registry,
		engine:       cfg.Engine,
		proGate:      gate,
		redactor:     redactor,
		renderer:     cfg.Renderer,
		workspaceDir: cfg.WorkspaceDir,
		publicURL:    strings.TrimRight(cfg.PublicURL, "/"),
	}
	s.loadPersistedPIIRules()
	s.mcpSSE = mcp.NewSSETransport(mcp.NewServer(mcp.Config{
		Store:        cfg.Store,
		Cipher:       cfg.Cipher,
		Registry:     cfg.Registry,
		Engine:       cfg.Engine,
		Redactor:     redactor,
		WorkspaceDir: cfg.WorkspaceDir,
	}))

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", s.handleHealth)
		api.Get("/license", s.handleLicense)

		api.Get("/datasources", s.handleListDataSources)
		api.Post("/datasources", s.handleCreateDataSource)
		api.Delete("/datasources/{id}", s.handleDeleteDataSource)

		api.Get("/tokens", s.handleListTokens)
		api.Post("/tokens", s.handleCreateToken)
		api.Delete("/tokens/{id}", s.handleRevokeToken)

		api.Get("/security/pii", s.handleGetPIIRules)
		api.Put("/security/pii", s.handleUpdatePIIRules)

		api.Get("/pipelines", s.handleListWorkspacePipelines)
		api.Get("/pipelines/{id}/versions", s.handleListPipelineVersions)
		api.Post("/pipelines/{id}/deploy", s.handleDeployPipeline)
		api.Post("/pipelines/{id}/versions/{version}/activate", s.handleActivateVersion)
		api.Patch("/pipelines/{id}/schedule", s.handleUpdatePipelineSchedule)
		api.Post("/pipelines/{id}/run", s.handleRunPipeline)
		api.Get("/pipelines/{id}/runs", s.handleListRuns)
		api.Get("/pipelines/{id}/preview", s.handlePreviewPipeline)
		api.Get("/pipelines/{id}/render", s.handleRenderPipeline)

		api.Get("/reports", s.handleListReports)
		api.Get("/reports/{name}/preview", s.handlePreviewReport)
		api.Patch("/reports/{name}/config", s.handleUpdateReportConfig)

		// Token-authenticated remote MCP read-only proxy & SSE transport (credentials stay strictly on server).
		api.Route("/mcp", func(mcpAPI chi.Router) {
			mcpAPI.Use(s.requireMCPToken)
			mcpAPI.Get("/datasources", s.handleListDataSources)
			mcpAPI.Post("/query", s.handleMCPProxyQuery)
			mcpAPI.Get("/sse", s.mcpSSE.HandleSSE)
			mcpAPI.Post("/message", s.mcpSSE.HandleMessage)
		})
	})

	// Serve embedded React console (including /_internal/render-frame) on non-API routes.
	if assets, err := web.Assets(); err == nil {
		fileServer := http.FileServer(http.FS(assets))
		r.NotFound(func(w http.ResponseWriter, req *http.Request) {
			clean := strings.TrimPrefix(req.URL.Path, "/")
			if clean == "" {
				clean = "index.html"
			}
			if _, err := fs.Stat(assets, clean); err == nil {
				fileServer.ServeHTTP(w, req)
				return
			}
			if indexBytes, err := fs.ReadFile(assets, "index.html"); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(indexBytes)
				return
			}
			http.NotFound(w, req)
		})
	}

	s.router = r
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// requireMCPToken validates Bearer chrt_ro_* tokens against SHA-256 hashes stored in SQLite.
func (s *Server) requireMCPToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(auth, "Bearer ") {
			writeErr(w, http.StatusUnauthorized, "missing Bearer MCP token")
			return
		}
		raw := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		sum := sha256.Sum256([]byte(raw))
		tok, err := s.store.MCPTokens().GetByHash(r.Context(), hex.EncodeToString(sum[:]))
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "invalid MCP token")
			return
		}
		if tok.RevokedAt != nil || time.Now().UTC().After(tok.ExpiresAt) {
			writeErr(w, http.StatusUnauthorized, "MCP token expired or revoked")
			return
		}
		_ = s.store.MCPTokens().TouchLastUsed(r.Context(), tok.ID)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleMCPProxyQuery(w http.ResponseWriter, r *http.Request) {
	if s.registry == nil {
		writeErr(w, http.StatusInternalServerError, "extractor registry not configured")
		return
	}
	var body struct {
		SourceRef string `json:"source_ref"`
		SQL       string `json:"sql"`
		Limit     int    `json:"limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if body.Limit <= 0 || body.Limit > contract.DefaultSandboxRows {
		body.Limit = contract.DefaultSandboxRows
	}

	ds, err := s.store.DataSources().GetByName(r.Context(), body.SourceRef)
	if err != nil {
		writeErr(w, http.StatusNotFound, "datasource not found")
		return
	}
	var secrets map[string]string
	if ds.EncryptedSecrets != "" && s.cipher != nil {
		secrets, err = s.cipher.DecryptMap(ds.EncryptedSecrets)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "decrypt secrets failed")
			return
		}
	}
	ext, err := s.registry.Get(ds.Type)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	stream, err := ext.Extract(r.Context(), contract.ExtractRequest{
		DataSource:       ds,
		DecryptedSecrets: secrets,
		SandboxMode:      true,
		MaxRows:          body.Limit,
		Spec: contract.ExtractSpec{
			Name:      "mcp_proxy_query",
			SourceRef: ds.Name,
			SQL:       body.SQL,
		},
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	defer stream.Close()

	schema := stream.Schema()
	rows := make([]map[string]any, 0, body.Limit)
	truncated := false
	for stream.Next() {
		if len(rows) >= body.Limit {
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
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_ref": ds.Name,
		"schema":     schema.Columns,
		"row_count":  len(rows),
		"truncated":  truncated,
		"rows":       s.redactor.RedactRows(rows),
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"edition": pro.Edition,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleLicense(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.proGate.Status())
}

func (s *Server) handleListDataSources(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.DataSources().List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []contract.DataSource{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleCreateDataSource(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string              `json:"name"`
		Type           contract.SourceType `json:"type"`
		Config         map[string]any      `json:"config"`
		Secrets        map[string]string   `json:"secrets"`
		MaxConcurrency int                 `json:"max_concurrency"`
		QPSLimit       float64             `json:"qps_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" || body.Type == "" {
		writeErr(w, http.StatusBadRequest, "name and type are required")
		return
	}

	encSecrets := ""
	var secretKeys []string
	if len(body.Secrets) > 0 {
		if s.cipher == nil {
			writeErr(w, http.StatusInternalServerError, "cipher not configured")
			return
		}
		var err error
		encSecrets, err = s.cipher.EncryptMap(body.Secrets)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "encrypt secrets failed: "+err.Error())
			return
		}
		for k := range body.Secrets {
			secretKeys = append(secretKeys, k)
		}
		sort.Strings(secretKeys)
	}

	ds := contract.DataSource{
		ID:               newID("ds"),
		Name:             strings.TrimSpace(body.Name),
		Type:             body.Type,
		Config:           body.Config,
		EncryptedSecrets: encSecrets,
		SecretKeys:       secretKeys,
		MaxConcurrency:   body.MaxConcurrency,
		QPSLimit:         body.QPSLimit,
		Enabled:          true,
	}
	if err := s.store.DataSources().Create(r.Context(), ds); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, contract.ErrConflict) {
			status = http.StatusConflict
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, ds)
}

func (s *Server) handleDeleteDataSource(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.DataSources().Delete(r.Context(), id); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "datasource not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.MCPTokens().List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []contract.MCPToken{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		TTLHours int    `json:"ttl_hours"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Name) == "" {
		body.Name = "mcp-readonly"
	}
	if body.TTLHours <= 0 {
		body.TTLHours = 24 * 7
	}

	rawToken := "chrt_ro_" + randomHex(24)
	sum := sha256.Sum256([]byte(rawToken))
	tok := contract.MCPToken{
		ID:        newID("tok"),
		Name:      body.Name,
		TokenHash: hex.EncodeToString(sum[:]),
		Scope:     "readonly",
		ExpiresAt: time.Now().UTC().Add(time.Duration(body.TTLHours) * time.Hour),
	}
	if err := s.store.MCPTokens().Create(r.Context(), tok); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":     tok,
		"raw_token": rawToken,
	})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.store.MCPTokens().Revoke(r.Context(), id); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "token not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListWorkspacePipelines(w http.ResponseWriter, _ *http.Request) {
	type item struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Dir         string `json:"dir"`
	}
	var items []item
	if s.workspaceDir != "" {
		entries, _ := os.ReadDir(filepath.Join(s.workspaceDir, "pipelines"))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(s.workspaceDir, "pipelines", e.Name())
			m, err := engine.LoadPipelineManifest(dir)
			if err != nil {
				continue
			}
			items = append(items, item{
				ID:          e.Name(),
				Name:        m.Name,
				Description: m.Description,
				Dir:         dir,
			})
		}
	}
	if items == nil {
		items = []item{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleListPipelineVersions(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	versions, err := s.store.Pipelines().ListVersions(r.Context(), pid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if versions == nil {
		versions = []contract.PipelineVersion{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": versions})
}

func (s *Server) handleDeployPipeline(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	var body struct {
		ManifestYAML string `json:"manifest_yaml"`
		CreatedBy    string `json:"created_by"`
		Draft        bool   `json:"draft"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(body.ManifestYAML) == "" {
		writeErr(w, http.StatusBadRequest, "manifest_yaml is required")
		return
	}
	if _, err := engine.UnmarshalBundle(body.ManifestYAML); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid pipeline bundle/manifest: "+err.Error())
		return
	}
	if body.Draft && !s.proGate.Allow("draft_approval") {
		writeErr(w, http.StatusPaymentRequired, "deploy --draft approval workflow requires a Chartrun Pro license")
		return
	}

	existing, _ := s.store.Pipelines().ListVersions(r.Context(), pid)
	nextVer := 1
	if len(existing) > 0 {
		nextVer = existing[0].Version + 1
	}

	sum := sha256.Sum256([]byte(body.ManifestYAML))
	status := "active"
	if body.Draft {
		status = "draft"
	}
	pv := contract.PipelineVersion{
		ID:           newID("pv"),
		PipelineID:   pid,
		Version:      nextVer,
		Status:       status,
		ManifestYAML: body.ManifestYAML,
		Checksum:     hex.EncodeToString(sum[:8]),
		CreatedBy:    body.CreatedBy,
	}
	if err := s.store.Pipelines().SaveVersion(r.Context(), pv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !body.Draft {
		_ = s.store.Pipelines().SetActiveVersion(r.Context(), pid, nextVer)
	} else {
		go func(ev draft.NotifyEvent) {
			nCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = draft.SendApprovalNotice(nCtx, ev)
		}(draft.NotifyEvent{
			PipelineID: pid,
			Version:    nextVer,
			CreatedBy:  body.CreatedBy,
			Checksum:   pv.Checksum,
			BaseURL:    s.publicURL,
		})
	}
	writeJSON(w, http.StatusCreated, pv)
}

func (s *Server) handleActivateVersion(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	ver, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || ver <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid version number")
		return
	}
	if err := s.store.Pipelines().SetActiveVersion(r.Context(), pid, ver); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "pipeline version not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pipeline_id": pid, "active_version": ver})
}

func (s *Server) handleRunPipeline(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	var body struct {
		Params  map[string]any `json:"params"`
		Version int            `json:"version,omitempty"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	res, _, err := s.executePipeline(r, pid, body.Params, body.Version, "manual")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePreviewPipeline(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	q := r.URL.Query()
	format := q.Get("format")
	runID := strings.TrimSpace(q.Get("run_id"))
	forceRerun := strings.EqualFold(q.Get("rerun"), "true") || q.Get("rerun") == "1"
	verNum, _ := strconv.Atoi(q.Get("version"))

	params := map[string]any{}
	for k, vals := range q {
		if k == "format" || k == "run_id" || k == "rerun" || k == "version" || len(vals) == 0 || strings.TrimSpace(vals[0]) == "" {
			continue
		}
		params[k] = vals[0]
	}

	// Snapshot-first fast path (<10ms): serve historical run or latest succeeded snapshot when no custom params/version/rerun.
	if s.store != nil && !forceRerun && len(params) == 0 && verNum == 0 {
		if snapRes, chartSpec, ok := s.tryReadSnapshot(r, pid, runID); ok {
			if strings.EqualFold(format, "csv") {
				writeCSVResponse(w, pid, snapRes.Columns, snapRes.PreviewRows)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"result":        snapRes,
				"chart":         chartSpec,
				"from_snapshot": true,
			})
			return
		}
	}

	res, chartSpec, err := s.executePipeline(r, pid, params, verNum, "preview")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if strings.EqualFold(format, "csv") {
		writeCSVResponse(w, pid, res.Columns, res.PreviewRows)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"result":        res,
		"chart":         chartSpec,
		"from_snapshot": false,
	})
}

func (s *Server) tryReadSnapshot(r *http.Request, pid, runID string) (contract.PipelineRunResult, map[string]any, bool) {
	var targetRun contract.RunRecord
	var err error
	if runID != "" {
		targetRun, err = s.store.Runs().GetByID(r.Context(), runID)
	} else {
		runs, listErr := s.store.Runs().ListByPipeline(r.Context(), pid, 10)
		if listErr != nil {
			return contract.PipelineRunResult{}, nil, false
		}
		err = contract.ErrNotFound
		for _, rec := range runs {
			if rec.Status == contract.RunSucceeded && rec.SnapshotPath != "" {
				targetRun = rec
				err = nil
				break
			}
		}
	}
	if err != nil || targetRun.SnapshotPath == "" {
		return contract.PipelineRunResult{}, nil, false
	}
	if _, statErr := os.Stat(targetRun.SnapshotPath); statErr != nil {
		return contract.PipelineRunResult{}, nil, false
	}

	cols, rows, total, err := s.engine.ReadSnapshotPreview(r.Context(), targetRun.SnapshotPath, 500)
	if err != nil {
		return contract.PipelineRunResult{}, nil, false
	}
	_, chartSpec, _, _ := s.resolveBundle(r, pid, targetRun.Version)
	return contract.PipelineRunResult{
		PipelineName: pid,
		OutputPath:   targetRun.SnapshotPath,
		Columns:      cols,
		RowCount:     total,
		PreviewRows:  rows,
		Duration:     time.Duration(targetRun.DurationMs) * time.Millisecond,
	}, chartSpec, true
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	runs, err := s.store.Runs().ListByPipeline(r.Context(), pid, 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []contract.RunRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

// resolveBundle loads an immutable deployed version from SQLite first (honoring active version & rollbacks),
// falling back to local workspace files when no version has been deployed yet.
func (s *Server) resolveBundle(r *http.Request, pid string, requestedVersion int) (contract.PipelineManifest, map[string]any, int, error) {
	if s.store != nil {
		var (
			pv  contract.PipelineVersion
			err error
		)
		if requestedVersion > 0 {
			pv, err = s.store.Pipelines().GetVersion(r.Context(), pid, requestedVersion)
		} else {
			pv, err = s.store.Pipelines().GetActiveVersion(r.Context(), pid)
		}
		if err == nil {
			bundle, bErr := engine.UnmarshalBundle(pv.ManifestYAML)
			if bErr == nil {
				if bundle.Manifest.Name == "" {
					bundle.Manifest.Name = pid
				}
				return bundle.Manifest, bundle.Chart, pv.Version, nil
			}
		} else if requestedVersion > 0 {
			return contract.PipelineManifest{}, nil, 0, fmt.Errorf("pipeline %q version v%d not found", pid, requestedVersion)
		}
	}

	pipelineDir := filepath.Join(s.workspaceDir, "pipelines", pid)
	bundle, err := engine.LoadPipelineBundle(pipelineDir)
	if err != nil {
		return contract.PipelineManifest{}, nil, 0, err
	}
	return bundle.Manifest, bundle.Chart, 0, nil
}

func (s *Server) executePipeline(r *http.Request, pid string, params map[string]any, requestedVersion int, trigger string) (contract.PipelineRunResult, map[string]any, error) {
	if s.engine == nil {
		return contract.PipelineRunResult{}, nil, errors.New("engine not configured")
	}
	manifest, chartSpec, verNum, err := s.resolveBundle(r, pid, requestedVersion)
	if err != nil {
		return contract.PipelineRunResult{}, nil, err
	}

	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if s.store != nil {
		if list, err := s.store.DataSources().List(r.Context()); err == nil {
			for _, ds := range list {
				if !ds.Enabled {
					continue
				}
				sources[ds.Name] = ds
				if ds.EncryptedSecrets != "" && s.cipher != nil {
					if dec, err := s.cipher.DecryptMap(ds.EncryptedSecrets); err == nil {
						secrets[ds.Name] = dec
					}
				}
			}
		}
	}

	runID := newID("run")
	started := time.Now().UTC()
	paramsBytes, _ := json.Marshal(params)
	if s.store != nil && trigger != "preview" {
		_ = s.store.Runs().Create(r.Context(), contract.RunRecord{
			ID:         runID,
			PipelineID: pid,
			Version:    verNum,
			Trigger:    trigger,
			Status:     contract.RunRunning,
			ParamsJSON: string(paramsBytes),
			StartedAt:  started,
		})
	}

	snapshotPath := ""
	if trigger != "preview" {
		snapshotPath = filepath.Join(".chartrun", "snapshots", pid, runID+".parquet")
	}

	res, err := s.engine.RunPipeline(r.Context(), contract.PipelineRunRequest{
		Manifest:     manifest,
		DataSources:  sources,
		Secrets:      secrets,
		Params:       params,
		OutputPath:   snapshotPath,
		PreviewLimit: 500,
	})
	finished := time.Now().UTC()

	if s.store != nil && trigger != "preview" {
		rec := contract.RunRecord{
			ID:           runID,
			Status:       contract.RunSucceeded,
			SnapshotPath: res.OutputPath,
			RowCount:     res.RowCount,
			DurationMs:   finished.Sub(started).Milliseconds(),
			FinishedAt:   &finished,
		}
		if err != nil {
			rec.Status = contract.RunFailed
			rec.ErrorMessage = err.Error()
		}
		_ = s.store.Runs().Update(r.Context(), rec)
	}
	return res, chartSpec, err
}

func writeCSVResponse(w http.ResponseWriter, pid string, cols []string, rows []map[string]any) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, pid))
	cw := csv.NewWriter(w)
	_ = cw.Write(cols)
	for _, row := range rows {
		rec := make([]string, len(cols))
		for i, col := range cols {
			if v, ok := row[col]; ok && v != nil {
				rec[i] = fmt.Sprint(v)
			}
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func newID(prefix string) string {
	return prefix + "_" + randomHex(8)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
