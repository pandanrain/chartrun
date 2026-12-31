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
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/pandanrain/agentshim"
	"github.com/pandanrain/agentshim/adapters"

	"github.com/pandanrain/chartrun/ee/byok"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/mcp"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/pro"
	"github.com/pandanrain/chartrun/internal/renderer"
	"github.com/pandanrain/chartrun/internal/scheduler"
	"github.com/pandanrain/chartrun/internal/workspace"
	"github.com/pandanrain/chartrun/web"
)

type ctxKey string

const ctxKeyMCPToken ctxKey = "chartrun_mcp_token"

// Server exposes Chartrun's minimal management & preview REST API, MCP proxy, and embedded Web console.
type Server struct {
	store                 contract.Store
	cipher                contract.SecretCipher
	registry              contract.ExtractorRegistry
	engine                *engine.Engine
	proGate               *pro.Gate
	featureOverride       func(string) bool
	redactor              *pii.Redactor
	renderer              renderer.Renderer
	mcpSSE                *mcp.SSETransport
	workspaceDir          string
	dataDir               string
	dbPath                string
	publicURL             string
	renderToken           string
	onScheduleChange      func()
	httpClient            *http.Client
	loginLimiter          *loginRateLimiter
	agentRunner           *agentshim.Runner
	builderRuns           *builderRunManager
	engineProbeMu         sync.Mutex
	engineProbeAt         time.Time
	engineProbeCached     []builderEngineInfo
	engineProbeRefreshing bool
	nowFn                 func() time.Time
	router                chi.Router
}

// Config configures the HTTP server.
type Config struct {
	Store            contract.Store
	Cipher           contract.SecretCipher
	Registry         contract.ExtractorRegistry
	Engine           *engine.Engine
	ProGate          *pro.Gate
	Redactor         *pii.Redactor
	Renderer         renderer.Renderer
	HTTPClient       *http.Client
	WorkspaceDir     string
	DataDir          string
	DBPath           string
	PublicURL        string
	OnScheduleChange func()
	AgentRunner      *agentshim.Runner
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
	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = ".chartrun"
	}
	agentRunner := cfg.AgentRunner
	if agentRunner == nil {
		agentRunner = agentshim.New(
			adapters.Builtin(),
			agentshim.WithMaxConcurrency(2),
			agentshim.WithDefaultIdleTimeout(3*time.Minute),
			agentshim.WithDefaultMaxDuration(12*time.Minute),
			agentshim.WithStripEnvPrefixes("CHARTRUN_"),
		)
	}
	s := &Server{
		store:            cfg.Store,
		cipher:           cfg.Cipher,
		registry:         cfg.Registry,
		engine:           cfg.Engine,
		proGate:          gate,
		redactor:         redactor,
		renderer:         cfg.Renderer,
		httpClient:       cfg.HTTPClient,
		workspaceDir:     cfg.WorkspaceDir,
		dataDir:          dataDir,
		dbPath:           cfg.DBPath,
		publicURL:        strings.TrimRight(cfg.PublicURL, "/"),
		renderToken:      randomHex(24),
		onScheduleChange: cfg.OnScheduleChange,
		loginLimiter:     newLoginRateLimiter(),
		agentRunner:      agentRunner,
		builderRuns:      newBuilderRunManager(),
		nowFn:            time.Now,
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
	r.Use(securityHeadersMiddleware)

	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/health", s.handleHealth)
		api.Get("/auth/status", s.handleAuthStatus)
		api.Post("/auth/setup", s.handleAuthSetup)
		api.Post("/auth/login", s.handleAuthLogin)
		api.Post("/auth/logout", s.handleAuthLogout)

		api.Group(func(mgmt chi.Router) {
			mgmt.Use(s.requireAdminAuth)

			// Any authenticated user (viewer / editor / admin)
			mgmt.Put("/auth/password", s.handleAuthChangePassword)
			mgmt.Get("/license", s.handleLicense)
			mgmt.Get("/settings/ui", s.handleGetUIPrefs)
			mgmt.Get("/projects", s.handleListProjects)
			mgmt.Get("/pipelines", s.handleListWorkspacePipelines)
			mgmt.Get("/pipelines/{id}/versions", s.handleListPipelineVersions)
			mgmt.Get("/pipelines/{id}/runs", s.handleListRuns)
			mgmt.Get("/pipelines/{id}/preview", s.handlePreviewPipeline)
			mgmt.Get("/pipelines/{id}/render", s.handleRenderPipeline)
			mgmt.Get("/reports", s.handleListReports)
			mgmt.Get("/reports/{name}/runs", s.handleListReportRuns)
			mgmt.Get("/reports/{name}/preview", s.handlePreviewReport)
			mgmt.Get("/reports/{name}/render", s.handleRenderReport)

			// Editor & Admin routes (project-scoped authoring, datasources, tokens, schedules)
			mgmt.Group(func(ed chi.Router) {
				ed.Use(s.requireRole(contract.RoleAdmin, contract.RoleEditor))
				ed.Get("/datasources", s.handleListDataSources)
				ed.Post("/datasources", s.handleCreateDataSource)
				ed.Put("/datasources/{id}", s.handleUpdateDataSource)
				ed.Post("/datasources/test", s.handleTestDataSource)
				ed.Post("/datasources/databases", s.handleProbeDataSourceDatabases)
				ed.Delete("/datasources/{id}", s.handleDeleteDataSource)

				ed.Get("/mcp/config", s.handleGetMCPConfig)
				ed.Get("/mcp/agents", s.handleListMCPAgents)
				ed.Get("/builder/engines", s.handleListBuilderEngines)
				ed.Post("/builder/runs", s.handleStartBuilderRun)
				ed.Get("/builder/runs/{runId}/events", s.handleStreamBuilderRunEvents)
				ed.Post("/builder/runs/{runId}/cancel", s.handleCancelBuilderRun)

				ed.Get("/tokens", s.handleListTokens)
				ed.Post("/tokens", s.handleCreateToken)
				ed.Delete("/tokens/{id}", s.handleRevokeToken)

				ed.Get("/schedules/default", s.handleGetDefaultSchedule)
				ed.Delete("/pipelines/{id}", s.handleDeleteWorkspacePipeline)
				ed.Post("/pipelines/deploy-batch", s.handleDeployBatchWorkspacePipelines)
				ed.Post("/pipelines/{id}/dry-run", s.handleDryRunWorkspacePipeline)
				ed.Post("/pipelines/{id}/deploy", s.handleDeployPipeline)
				ed.Post("/pipelines/{id}/deploy-workspace", s.handleDeployWorkspacePipeline)
				ed.Post("/pipelines/{id}/versions/{version}/activate", s.handleActivateVersion)
				ed.Post("/pipelines/{id}/versions/{version}/reject", s.handleRejectVersion)
				ed.Patch("/pipelines/{id}/schedule", s.handleUpdatePipelineSchedule)
				ed.Patch("/pipelines/{id}/chart/columns", s.handleUpdatePipelineColumnMeta)
				ed.Patch("/pipelines/{id}/title", s.handleUpdatePipelineTitle)
				ed.Post("/pipelines/{id}/run", s.handleRunPipeline)

				ed.Post("/reports", s.handleSaveReport)
				ed.Post("/reports/test-sensor", s.handleTestReadinessSensor)
				ed.Put("/reports/{name}", s.handleSaveReport)
				ed.Delete("/reports/{name}", s.handleDeleteReport)
				ed.Post("/reports/{name}/run", s.handleRunReport)
				ed.Patch("/reports/{name}/config", s.handleUpdateReportConfig)
			})

			// Admin-only routes (system settings, projects, host MCP agent configs, secrets export, governance, audit logs, users)
			mgmt.Group(func(adm chi.Router) {
				adm.Use(s.requireRole(contract.RoleAdmin))
				adm.Get("/datasources/{id}/secrets", s.handleGetDataSourceSecrets)
				adm.Post("/mcp/agents/install", s.handleInstallMCPAgent)
				adm.Post("/mcp/agents/uninstall", s.handleUninstallMCPAgent)
				adm.Put("/license", s.handleSaveLicense)
				adm.Get("/audit-logs", s.handleListAuditLogs)

				adm.Post("/projects", s.handleCreateProject)
				adm.Patch("/projects/{id}", s.handleUpdateProject)
				adm.Delete("/projects/{id}", s.handleDeleteProject)

				adm.Get("/security/pii", s.handleGetPIIRules)
				adm.Put("/security/pii", s.handleUpdatePIIRules)
				adm.Get("/security/byok", s.handleGetBYOKConfig)
				adm.Put("/security/byok", s.handleUpdateBYOKConfig)
				adm.Post("/security/byok/test", s.handleTestBYOKConfig)
				adm.Get("/security/builder-policy", s.handleGetBuilderPolicy)
				adm.Put("/security/builder-policy", s.handleUpdateBuilderPolicy)
				adm.Get("/security/draft-notify", s.handleGetDraftNotifyConfig)
				adm.Put("/security/draft-notify", s.handleUpdateDraftNotifyConfig)
				adm.Post("/security/draft-notify/test", s.handleTestDraftNotifyConfig)
				adm.Get("/security/media-push", s.handleGetMediaPushConfig)
				adm.Put("/security/media-push", s.handleUpdateMediaPushConfig)
				adm.Put("/settings/ui", s.handleUpdateUIPrefs)
				adm.Put("/schedules/default", s.handleUpdateDefaultSchedule)

				adm.Get("/users", s.handleListUsers)
				adm.Post("/users", s.handleCreateUser)
				adm.Put("/users/{id}", s.handleUpdateUser)
				adm.Delete("/users/{id}", s.handleDeleteUser)
			})
		})

		// Token-authenticated remote MCP read-only proxy & SSE transport (credentials stay strictly on server).
		api.Route("/mcp", func(mcpAPI chi.Router) {
			mcpAPI.Use(s.requireMCPToken)
			mcpAPI.Get("/projects", s.handleMCPListProjects)
			mcpAPI.Get("/datasources", s.handleListDataSources)
			mcpAPI.Post("/query", s.handleMCPProxyQuery)
			mcpAPI.Get("/sse", s.mcpSSE.HandleSSE)
			mcpAPI.Post("/message", s.mcpSSE.HandleMessage)
		})
	})

	// Serve embedded React console (including /share and /_internal/render-frame) on non-API routes.
	if assets, err := web.Assets(); err == nil {
		fileServer := http.FileServer(http.FS(assets))
		r.NotFound(func(w http.ResponseWriter, req *http.Request) {
			clean := strings.TrimPrefix(req.URL.Path, "/")
			if clean != "" && clean != "index.html" {
				if info, err := fs.Stat(assets, clean); err == nil && !info.IsDir() {
					if strings.HasPrefix(clean, "assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					}
					fileServer.ServeHTTP(w, req)
					return
				}
			}
			if indexBytes, err := fs.ReadFile(assets, "index.html"); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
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

// Close terminates any active local builder agent runs during graceful shutdown.
func (s *Server) Close() {
	if s.builderRuns != nil {
		s.builderRuns.cancelAll()
	}
}

// projectID resolves the active business project for the request.
// If the request was authenticated via a project-bound MCP token, that token's project is strictly enforced.
func (s *Server) projectID(r *http.Request) string {
	if tok, ok := r.Context().Value(ctxKeyMCPToken).(contract.MCPToken); ok {
		if strings.TrimSpace(tok.ProjectID) != "" && strings.TrimSpace(tok.ProjectID) != "*" {
			return contract.NormalizeProjectID(tok.ProjectID)
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("project")); q != "" {
		return contract.NormalizeProjectID(q)
	}
	if h := strings.TrimSpace(r.Header.Get("X-Chartrun-Project")); h != "" {
		return contract.NormalizeProjectID(h)
	}
	return contract.DefaultProjectID
}

func (s *Server) projectWorkspaceDir(projectID string) string {
	return workspace.ProjectDir(s.workspaceDir, projectID)
}

// RenderToken returns the ephemeral per-process token used by internal Headless Chromium renders.
func (s *Server) RenderToken() string {
	return s.renderToken
}

func isInternalPreviewEndpoint(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	p := r.URL.Path
	return strings.HasSuffix(p, "/preview") &&
		(strings.HasPrefix(p, "/api/v1/pipelines/") || strings.HasPrefix(p, "/api/v1/reports/"))
}

// requireAdminAuth enforces mandatory admin session authentication on management APIs.
// Ephemeral render_token is strictly permitted on read-only preview endpoints for internal Headless Chromium.
func isGlobalEndpoint(path string) bool {
	return strings.HasPrefix(path, "/api/v1/auth/") ||
		path == "/api/v1/license" ||
		path == "/api/v1/projects" ||
		strings.HasPrefix(path, "/api/v1/projects/") ||
		strings.HasPrefix(path, "/api/v1/settings/") ||
		strings.HasPrefix(path, "/api/v1/security/") ||
		strings.HasPrefix(path, "/api/v1/users") ||
		path == "/api/v1/schedules/default" ||
		path == "/api/v1/audit-logs"
}

func (s *Server) requireAdminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, ok := s.resolveSessionUser(r); ok {
			if !isGlobalEndpoint(r.URL.Path) && !userCanAccessProject(u, s.projectID(r)) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error": "当前账号无权访问该项目",
					"code":  "forbidden_project",
				})
				return
			}
			next.ServeHTTP(w, r.WithContext(withAuthUser(r.Context(), u)))
			return
		}
		if isInternalPreviewEndpoint(r) && (s.isValidRenderToken(r) || s.isValidShareTokenForRequest(r)) {
			next.ServeHTTP(w, r)
			return
		}
		writeErr(w, http.StatusUnauthorized, "authentication required")
	})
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
		ctx := context.WithValue(r.Context(), ctxKeyMCPToken, tok)
		ctx = mcp.WithBoundProject(ctx, tok.ProjectID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) handleMCPProxyQuery(w http.ResponseWriter, r *http.Request) {
	if s.registry == nil {
		writeErr(w, http.StatusInternalServerError, "extractor registry not configured")
		return
	}
	var body struct {
		Project   string `json:"project"`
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

	proj := s.projectID(r)
	if tok, ok := r.Context().Value(ctxKeyMCPToken).(contract.MCPToken); !ok || tok.ProjectID == "*" {
		if strings.TrimSpace(body.Project) != "" {
			proj = contract.NormalizeProjectID(body.Project)
		}
	}

	ds, err := s.store.DataSources().GetByName(r.Context(), proj, body.SourceRef)
	if err != nil {
		writeErr(w, http.StatusNotFound, "datasource not found in project "+proj)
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
		"project":    proj,
		"source_ref": ds.Name,
		"schema":     schema.Columns,
		"row_count":  len(rows),
		"truncated":  truncated,
		"rows":       s.redactor.RedactRows(rows),
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	edition := "free"
	if s.proGate != nil {
		edition = s.proGate.EditionName()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"edition": edition,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleLicense(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.proGate.Status())
}

func (s *Server) handleListDataSources(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	list, err := s.store.DataSources().List(r.Context(), proj)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []contract.DataSource{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": proj, "items": list})
}

func (s *Server) handleCreateDataSource(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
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
		ProjectID:        proj,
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
	s.recordAudit(r, proj, "datasource.create", "datasource", ds.Name, "Created "+string(ds.Type)+" datasource")
	writeJSON(w, http.StatusCreated, ds)
}

func (s *Server) handleUpdateDataSource(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	id := chi.URLParam(r, "id")
	existing, err := s.store.DataSources().GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "datasource not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if contract.NormalizeProjectID(existing.ProjectID) != proj {
		writeErr(w, http.StatusNotFound, "datasource not found in project "+proj)
		return
	}

	var body struct {
		Name           string              `json:"name"`
		Type           contract.SourceType `json:"type"`
		Config         map[string]any      `json:"config"`
		Secrets        map[string]string   `json:"secrets"`
		MaxConcurrency int                 `json:"max_concurrency"`
		QPSLimit       float64             `json:"qps_limit"`
		Enabled        *bool               `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" || body.Type == "" {
		writeErr(w, http.StatusBadRequest, "name and type are required")
		return
	}

	// Merge new secrets on top of existing secrets so leaving password/token blank preserves saved credentials.
	encSecrets := existing.EncryptedSecrets
	secretKeys := existing.SecretKeys

	cleanedNewSecrets := map[string]string{}
	for k, v := range body.Secrets {
		if strings.TrimSpace(v) != "" {
			cleanedNewSecrets[k] = v
		}
	}

	if len(cleanedNewSecrets) > 0 {
		if s.cipher == nil {
			writeErr(w, http.StatusInternalServerError, "cipher not configured")
			return
		}
		merged := map[string]string{}
		if existing.EncryptedSecrets != "" && existing.Type == body.Type {
			if dec, dErr := s.cipher.DecryptMap(existing.EncryptedSecrets); dErr == nil {
				for k, v := range dec {
					merged[k] = v
				}
			}
		}
		for k, v := range cleanedNewSecrets {
			merged[k] = v
		}
		enc, err := s.cipher.EncryptMap(merged)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "encrypt secrets failed: "+err.Error())
			return
		}
		encSecrets = enc
		secretKeys = make([]string, 0, len(merged))
		for k := range merged {
			secretKeys = append(secretKeys, k)
		}
		sort.Strings(secretKeys)
	} else if existing.Type != body.Type {
		encSecrets = ""
		secretKeys = nil
	}

	existing.Name = strings.TrimSpace(body.Name)
	existing.Type = body.Type
	existing.Config = body.Config
	existing.EncryptedSecrets = encSecrets
	existing.SecretKeys = secretKeys
	if body.MaxConcurrency > 0 {
		existing.MaxConcurrency = body.MaxConcurrency
	}
	if body.QPSLimit > 0 {
		existing.QPSLimit = body.QPSLimit
	}
	if body.Enabled != nil {
		existing.Enabled = *body.Enabled
	}

	if err := s.store.DataSources().Update(r.Context(), existing); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, contract.ErrConflict) {
			status = http.StatusConflict
		}
		writeErr(w, status, err.Error())
		return
	}
	s.recordAudit(r, proj, "datasource.update", "datasource", existing.Name, "Updated "+string(existing.Type)+" datasource")
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteDataSource(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	id := chi.URLParam(r, "id")
	ds, err := s.store.DataSources().GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "datasource not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if contract.NormalizeProjectID(ds.ProjectID) != proj {
		writeErr(w, http.StatusNotFound, "datasource not found in project "+proj)
		return
	}
	if err := s.store.DataSources().Delete(r.Context(), id); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "datasource not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, proj, "datasource.delete", "datasource", ds.Name, "Deleted datasource "+ds.Name)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	list, err := s.store.MCPTokens().List(r.Context(), proj)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if u, ok := currentUser(r); ok && u.Role != contract.RoleAdmin {
		filtered := make([]contract.MCPToken, 0, len(list))
		for _, tok := range list {
			if strings.TrimSpace(tok.ProjectID) == "*" {
				continue
			}
			filtered = append(filtered, tok)
		}
		list = filtered
	}
	if list == nil {
		list = []contract.MCPToken{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": proj, "items": list})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	var body struct {
		Name      string `json:"name"`
		TTLHours  int    `json:"ttl_hours"`
		ProjectID string `json:"project_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.Name) == "" {
		body.Name = "mcp-readonly"
	}
	if body.TTLHours <= 0 {
		body.TTLHours = 24 * 7
	}
	targetProj := proj
	if strings.TrimSpace(body.ProjectID) == "*" {
		targetProj = "*"
	} else if strings.TrimSpace(body.ProjectID) != "" {
		targetProj = contract.NormalizeProjectID(body.ProjectID)
	}
	if u, ok := currentUser(r); ok {
		if targetProj == "*" && u.Role != contract.RoleAdmin {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "仅管理员可签发全局通配符 (*) MCP Token",
				"code":  "forbidden_role",
			})
			return
		}
		if targetProj != "*" && !userCanAccessProject(u, targetProj) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "当前账号无权为该项目签发 MCP Token",
				"code":  "forbidden_project",
			})
			return
		}
	}

	rawToken := "chrt_ro_" + randomHex(24)
	sum := sha256.Sum256([]byte(rawToken))
	tok := contract.MCPToken{
		ID:        newID("tok"),
		ProjectID: targetProj,
		Name:      body.Name,
		TokenHash: hex.EncodeToString(sum[:]),
		Scope:     "readonly",
		ExpiresAt: time.Now().UTC().Add(time.Duration(body.TTLHours) * time.Hour),
	}
	if err := s.store.MCPTokens().Create(r.Context(), tok); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, tok.ProjectID, "token.create", "token", tok.Name, fmt.Sprintf("Issued read-only MCP token (ttl=%dh)", body.TTLHours))
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":     tok,
		"raw_token": rawToken,
	})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	id := chi.URLParam(r, "id")
	tokens, err := s.store.MCPTokens().List(r.Context(), proj)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var matched *contract.MCPToken
	for i := range tokens {
		if tokens[i].ID == id {
			matched = &tokens[i]
			break
		}
	}
	if matched == nil {
		writeErr(w, http.StatusNotFound, "token not found in project "+proj)
		return
	}
	if u, ok := currentUser(r); ok && strings.TrimSpace(matched.ProjectID) == "*" && u.Role != contract.RoleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": "仅管理员可吊销全局通配符 (*) MCP Token",
			"code":  "forbidden_role",
		})
		return
	}
	if err := s.store.MCPTokens().Revoke(r.Context(), id); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "token not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, proj, "token.revoke", "token", id, "Revoked MCP token "+id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListWorkspacePipelines(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	globalSched := scheduler.LoadDefaultSchedule(s.dataDir)
	type item struct {
		ID                   string `json:"id"`
		ProjectID            string `json:"project_id"`
		Name                 string `json:"name"`
		Title                string `json:"title,omitempty"`
		TitleZH              string `json:"title_zh,omitempty"`
		TitleEN              string `json:"title_en,omitempty"`
		Description          string `json:"description"`
		Dir                  string `json:"dir"`
		Schedule             string `json:"schedule"`
		Enabled              bool   `json:"enabled"`
		EffectiveSchedule    string `json:"effective_schedule"`
		ScheduleSource       string `json:"schedule_source"`
		WebhookURL           string `json:"webhook_url,omitempty"`
		WorkspaceChecksum    string `json:"workspace_checksum,omitempty"`
		ActiveVersion        int    `json:"active_version"`
		LatestVersion        int    `json:"latest_version"`
		HasUnreleasedChanges bool   `json:"has_unreleased_changes"`
	}
	var items []item
	authUser, hasAuthUser := currentUser(r)
	var pipelineReports map[string][]string
	if hasAuthUser && !hasWildcardReportScope(authUser, proj) {
		pipelineReports = projectPipelineReportMap(projDir)
	}
	if projDir != "" {
		entries, _ := os.ReadDir(filepath.Join(projDir, "pipelines"))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if pipelineReports != nil && !userCanAccessPipelineWithMap(authUser, proj, e.Name(), pipelineReports) {
				continue
			}
			dir := filepath.Join(projDir, "pipelines", e.Name())
			bundle, err := engine.LoadPipelineBundle(dir)
			if err != nil {
				continue
			}
			m := bundle.Manifest
			title := firstNonEmpty(chartString(bundle.Chart, "title"), m.Title)
			titleZH := firstNonEmpty(chartString(bundle.Chart, "title_zh"), m.TitleZH)
			titleEN := firstNonEmpty(chartString(bundle.Chart, "title_en"), m.TitleEN)
			wsChecksum, _ := engine.BundleLogicChecksum(bundle)
			activeVer, latestVer := 0, 0
			hasChanges := true
			if s.store != nil {
				if versions, vErr := s.store.Pipelines().ListVersions(r.Context(), proj, e.Name()); vErr == nil && len(versions) > 0 {
					latestVer = versions[0].Version
					for _, v := range versions {
						if v.Status == "active" {
							activeVer = v.Version
							break
						}
					}
					if _, dup := findMatchingVersionChecksum(versions, wsChecksum); dup {
						hasChanges = false
					}
				}
			}
			eff, src, _ := scheduler.ResolvePipelineSchedule(m.Schedule, m.Enabled, globalSched)
			items = append(items, item{
				ID:                   e.Name(),
				ProjectID:            proj,
				Name:                 m.Name,
				Title:                title,
				TitleZH:              titleZH,
				TitleEN:              titleEN,
				Description:          m.Description,
				Dir:                  dir,
				Schedule:             strings.TrimSpace(m.Schedule),
				Enabled:              m.Enabled == nil || *m.Enabled,
				EffectiveSchedule:    eff,
				ScheduleSource:       src,
				WebhookURL:           strings.TrimSpace(m.WebhookURL),
				WorkspaceChecksum:    wsChecksum,
				ActiveVersion:        activeVer,
				LatestVersion:        latestVer,
				HasUnreleasedChanges: hasChanges,
			})
		}
	}
	if items == nil {
		items = []item{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": proj, "items": items})
}

func chartString(chart map[string]any, key string) string {
	if chart == nil {
		return ""
	}
	if v, ok := chart[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// findMatchingVersionChecksum reports whether checksum already matches the latest or active version.
func findMatchingVersionChecksum(versions []contract.PipelineVersion, checksum string) (contract.PipelineVersion, bool) {
	if checksum == "" || len(versions) == 0 {
		return contract.PipelineVersion{}, false
	}
	if versions[0].Checksum == checksum {
		return versions[0], true
	}
	for _, v := range versions {
		if v.Status == "active" && v.Checksum == checksum {
			return v, true
		}
	}
	return contract.PipelineVersion{}, false
}

func (s *Server) handleListPipelineVersions(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	versions, err := s.store.Pipelines().ListVersions(r.Context(), proj, pid)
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
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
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
	bundle, err := engine.UnmarshalBundle(body.ManifestYAML)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid pipeline bundle/manifest: "+err.Error())
		return
	}
	if err := engine.ValidatePipelineBundle(bundle); err != nil {
		writeErr(w, http.StatusBadRequest, "pipeline deploy rejected: "+err.Error())
		return
	}
	if body.Draft && !s.allowFeature("draft_approval") {
		writeProRequired(w, "draft_approval", "deploy --draft approval workflow requires a Chartrun Pro license")
		return
	}

	existing, _ := s.store.Pipelines().ListVersions(r.Context(), proj, pid)
	checksum, err := engine.BundleLogicChecksum(bundle)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "compute logic checksum failed: "+err.Error())
		return
	}
	if dupVer, dup := findMatchingVersionChecksum(existing, checksum); dup {
		writeErr(w, http.StatusConflict, fmt.Sprintf("no changes detected: pipeline %q already matches v%d (%s, checksum %s)", pid, dupVer.Version, dupVer.Status, checksum))
		return
	}

	nextVer := 1
	if len(existing) > 0 {
		nextVer = existing[0].Version + 1
	}

	createdBy := strings.TrimSpace(body.CreatedBy)
	if u, ok := currentUser(r); ok && strings.TrimSpace(u.Username) != "" {
		createdBy = u.Username
	}
	status := "active"
	if body.Draft {
		status = "draft"
	}
	pv := contract.PipelineVersion{
		ID:           newID("pv"),
		ProjectID:    proj,
		PipelineID:   pid,
		Version:      nextVer,
		Status:       status,
		ManifestYAML: body.ManifestYAML,
		Checksum:     checksum,
		CreatedBy:    createdBy,
	}
	if err := s.store.Pipelines().SaveVersion(r.Context(), pv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !body.Draft {
		_ = s.store.Pipelines().SetActiveVersion(r.Context(), proj, pid, nextVer)
		s.notifyScheduleChange()
	} else {
		go s.sendDraftApprovalNotice(proj, pid, nextVer, createdBy, pv.Checksum)
	}
	s.recordAudit(r, proj, "pipeline.deploy", "pipeline", pid, fmt.Sprintf("Deployed v%d (%s)", nextVer, status))
	writeJSON(w, http.StatusCreated, pv)
}

func (s *Server) handleActivateVersion(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	ver, err := strconv.Atoi(chi.URLParam(r, "version"))
	if err != nil || ver <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid version number")
		return
	}
	var body struct {
		ReviewedBy string `json:"reviewed_by"`
		Comment    string `json:"comment"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	reviewer := strings.TrimSpace(body.ReviewedBy)
	if u, ok := currentUser(r); ok && strings.TrimSpace(u.Username) != "" {
		reviewer = u.Username
	}
	if err := s.store.Pipelines().SetActiveVersionWithReview(r.Context(), proj, pid, ver, reviewer, body.Comment); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "pipeline version not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyScheduleChange()
	summary := fmt.Sprintf("Activated v%d", ver)
	if c := strings.TrimSpace(body.Comment); c != "" {
		summary += ": " + c
	}
	s.recordAudit(r, proj, "pipeline.activate", "pipeline", pid, summary)
	writeJSON(w, http.StatusOK, map[string]any{"project_id": proj, "pipeline_id": pid, "active_version": ver})
}

func (s *Server) handleRunPipeline(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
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
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	q := r.URL.Query()
	format := q.Get("format")
	locale := strings.TrimSpace(q.Get("locale"))
	runID := strings.TrimSpace(q.Get("run_id"))
	forceRerun := strings.EqualFold(q.Get("rerun"), "true") || q.Get("rerun") == "1"
	verNum, _ := strconv.Atoi(q.Get("version"))

	params := map[string]any{}
	for k, vals := range q {
		if k == "format" || k == "locale" || k == "run_id" || k == "rerun" || k == "version" || k == "project" || k == "render_token" || k == "share_token" || len(vals) == 0 || strings.TrimSpace(vals[0]) == "" {
			continue
		}
		params[k] = vals[0]
	}

	if s.store != nil && !forceRerun && len(params) == 0 && verNum == 0 {
		if snapRes, chartSpec, ok := s.tryReadSnapshot(r, pid, runID); ok {
			if strings.EqualFold(format, "csv") {
				writeCSVResponse(w, pid, snapRes.Columns, snapRes.PreviewRows, chartSpec, locale)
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
		writeCSVResponse(w, pid, res.Columns, res.PreviewRows, chartSpec, locale)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"result":        res,
		"chart":         chartSpec,
		"from_snapshot": false,
	})
}

func (s *Server) serverNow() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func isEmptyParamsJSON(raw string) bool {
	s := strings.TrimSpace(raw)
	return s == "" || s == "{}" || s == "null"
}

func isSameLocalDay(ts, now time.Time) bool {
	if ts.IsZero() {
		return false
	}
	loc := now.Location()
	a, b := ts.In(loc), now.In(loc)
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func snapshotTimestamp(rec contract.RunRecord) time.Time {
	if rec.FinishedAt != nil && !rec.FinishedAt.IsZero() {
		return *rec.FinishedAt
	}
	return rec.StartedAt
}

func (s *Server) tryReadSnapshot(r *http.Request, pid, runID string) (contract.PipelineRunResult, map[string]any, bool) {
	proj := s.projectID(r)
	var targetRun contract.RunRecord
	var err error
	if runID != "" {
		targetRun, err = s.store.Runs().GetByID(r.Context(), runID)
		if err == nil && (contract.NormalizeProjectID(targetRun.ProjectID) != proj || targetRun.PipelineID != pid) {
			return contract.PipelineRunResult{}, nil, false
		}
	} else {
		runs, listErr := s.store.Runs().ListByPipeline(r.Context(), proj, pid, 10)
		if listErr != nil {
			return contract.PipelineRunResult{}, nil, false
		}
		now := s.serverNow()
		err = contract.ErrNotFound
		for _, rec := range runs {
			if rec.Status != contract.RunSucceeded || rec.SnapshotPath == "" {
				continue
			}
			if !isEmptyParamsJSON(rec.ParamsJSON) {
				continue
			}
			if !isSameLocalDay(snapshotTimestamp(rec), now) {
				continue
			}
			targetRun = rec
			err = nil
			break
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
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	runs, err := s.store.Runs().ListByPipeline(r.Context(), proj, pid, 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if runs == nil {
		runs = []contract.RunRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

func (s *Server) resolveBundle(r *http.Request, pid string, requestedVersion int) (contract.PipelineManifest, map[string]any, int, error) {
	if !workspace.IsValidSlug(pid) {
		return contract.PipelineManifest{}, nil, 0, fmt.Errorf("invalid pipeline id %q", pid)
	}
	proj := s.projectID(r)
	if s.store != nil {
		var (
			pv  contract.PipelineVersion
			err error
		)
		if requestedVersion > 0 {
			pv, err = s.store.Pipelines().GetVersion(r.Context(), proj, pid, requestedVersion)
		} else {
			pv, err = s.store.Pipelines().GetActiveVersion(r.Context(), proj, pid)
		}
		if err == nil {
			bundle, bErr := engine.UnmarshalBundle(pv.ManifestYAML)
			if bErr == nil {
				if bundle.Manifest.Name == "" {
					bundle.Manifest.Name = pid
				}
				chartSpec := overlayWorkspaceChartColumns(s.projectWorkspaceDir(proj), pid, bundle.Chart)
				return bundle.Manifest, chartSpec, pv.Version, nil
			}
		} else if requestedVersion > 0 {
			return contract.PipelineManifest{}, nil, 0, fmt.Errorf("pipeline %q version v%d not found in project %q", pid, requestedVersion, proj)
		}
	}

	pipelineDir, err := workspace.SafeJoin(s.projectWorkspaceDir(proj), "pipelines", pid)
	if err != nil {
		return contract.PipelineManifest{}, nil, 0, err
	}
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
	proj := s.projectID(r)
	manifest, chartSpec, verNum, err := s.resolveBundle(r, pid, requestedVersion)
	if err != nil {
		return contract.PipelineRunResult{}, nil, err
	}

	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if s.store != nil {
		if list, err := s.store.DataSources().List(r.Context(), proj); err == nil {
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
			ProjectID:  proj,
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
		snapshotPath = filepath.Join(s.dataDir, "snapshots", proj, pid, runID+".parquet")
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
		var warnings []string
		if err != nil {
			rec.Status = contract.RunFailed
			rec.ErrorMessage = err.Error()
			warnings = append(warnings, err.Error())
		} else {
			for _, a := range res.Assertions {
				if !a.Passed {
					warnings = append(warnings, fmt.Sprintf("%s: %s", a.Name, a.Message))
				}
			}
		}
		if len(warnings) > 0 && s.allowFeature("byok_attribution") {
			if attr := s.newBYOKAttributor(); attr != nil && attr.Enabled() {
				sample := res.PreviewRows
				if len(sample) > 10 {
					sample = sample[:10]
				}
				attrTimeout := 15 * time.Second
				if attr.Mode() == byok.ModeCLI {
					attrTimeout = 45 * time.Second
				}
				attrCtx, cancel := context.WithTimeout(r.Context(), attrTimeout)
				if note, aErr := attr.Explain(attrCtx, byok.AttributionRequest{
					PipelineName: pid,
					Warnings:     warnings,
					SampleRows:   sample,
				}); aErr == nil && note != "" {
					rec.AttributionNote = note
				}
				cancel()
			}
		}
		_ = s.store.Runs().Update(r.Context(), rec)
	}
	return res, chartSpec, err
}

var builtinCSVColumnLabels = map[string][2]string{
	"dt":                 {"日期", "Date"},
	"date":               {"日期", "Date"},
	"stat_date":          {"统计日期", "Stat Date"},
	"dau":                {"日活 (DAU)", "DAU"},
	"normal_dau":         {"有效日活", "Valid DAU"},
	"dau_male":           {"男性日活", "Male DAU"},
	"dau_female":         {"女性日活", "Female DAU"},
	"wau":                {"周活 (WAU)", "WAU"},
	"mau":                {"月活 (MAU)", "MAU"},
	"new_users":          {"新增注册", "New Users"},
	"signups":            {"新增注册", "Signups"},
	"normal_new_users":   {"有效新增", "Valid New Users"},
	"new_male":           {"男性新增", "Male New Users"},
	"new_female":         {"女性新增", "Female New Users"},
	"new_user_ratio_pct": {"新增占比 (%)", "New / DAU (%)"},
	"new_ratio_pct":      {"新增占比 (%)", "New / DAU (%)"},
	"revenue":            {"收入", "Revenue"},
	"net_revenue":        {"净营收", "Net Revenue"},
	"gross_amount":       {"流水总额", "Gross Amount"},
	"paid_amount":        {"实付金额", "Paid Amount"},
	"discount_amount":    {"优惠立减", "Discount Amount"},
	"refund_amount":      {"退款金额", "Refund Amount"},
	"paid_orders":        {"成功订单数", "Paid Orders"},
	"orders":             {"订单数", "Orders"},
	"paid_users":         {"付费人数", "Paid Users"},
	"first_paid_users":   {"首充人数", "First-Time Payers"},
	"aov":                {"客单价 (AOV)", "AOV"},
	"arppu":              {"ARPPU", "ARPPU"},
	"arpu":               {"ARPU", "ARPU"},
	"conv_rate_pct":      {"付费转化率 (%)", "Conversion (%)"},
	"d1_pct":             {"次日留存 (%)", "D1 Retention (%)"},
	"d7_pct":             {"7 日留存 (%)", "D7 Retention (%)"},
	"d30_pct":            {"30 日留存 (%)", "D30 Retention (%)"},
	"total_jobs":         {"总执行次数", "Total Runs"},
	"failed_jobs":        {"失败次数", "Failed Runs"},
	"fail_rate_pct":      {"失败率 (%)", "Failure Rate (%)"},
	"channel":            {"渠道", "Channel"},
	"app_id":             {"应用包", "App ID"},
	"pay_type":           {"支付方式", "Payment Method"},
}

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

func humanizeCSVHeader(col string) string {
	parts := strings.Split(col, "_")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		upper := strings.ToUpper(p)
		switch upper {
		case "DAU", "WAU", "MAU", "AOV", "ARPPU", "ARPU", "ROI", "CPC", "CPM", "CTR", "VIP", "ID", "CNY", "USD", "GMV":
			out = append(out, upper)
		case "PCT":
			out = append(out, "(%)")
		default:
			out = append(out, strings.ToUpper(p[:1])+strings.ToLower(p[1:]))
		}
	}
	return strings.Join(out, " ")
}

func resolveCSVHeaders(cols []string, chartSpec map[string]any, locale string) []string {
	loc := strings.ToLower(strings.TrimSpace(locale))
	if loc == "" {
		return cols
	}
	isZH := strings.HasPrefix(loc, "zh")

	chartCols, _ := chartSpec["columns"].(map[string]any)
	seriesByField := map[string]map[string]any{}
	if rawSeries, ok := chartSpec["series"].([]any); ok {
		for _, item := range rawSeries {
			if m, ok := item.(map[string]any); ok {
				if f, _ := m["field"].(string); f != "" {
					seriesByField[strings.ToLower(f)] = m
				}
			}
		}
	}

	strField := func(m map[string]any, key string) string {
		if m == nil {
			return ""
		}
		v, _ := m[key].(string)
		return strings.TrimSpace(v)
	}

	headers := make([]string, len(cols))
	for i, col := range cols {
		key := strings.ToLower(col)
		var colMeta map[string]any
		if chartCols != nil {
			if m, ok := chartCols[col].(map[string]any); ok {
				colMeta = m
			} else if m, ok := chartCols[key].(map[string]any); ok {
				colMeta = m
			}
		}
		seriesMeta := seriesByField[key]
		builtin, hasBuiltin := builtinCSVColumnLabels[key]

		var label string
		if isZH {
			seriesLbl := strField(seriesMeta, "label")
			seriesZH := strField(seriesMeta, "label_zh")
			builtinZH := ""
			if hasBuiltin {
				builtinZH = builtin[0]
			}
			switch {
			case strField(colMeta, "label_zh") != "":
				label = strField(colMeta, "label_zh")
			case strField(colMeta, "label") != "":
				label = strField(colMeta, "label")
			case seriesZH != "":
				label = seriesZH
			case seriesLbl != "" && hasCJK(seriesLbl):
				label = seriesLbl
			case builtinZH != "":
				label = builtinZH
			case seriesLbl != "":
				label = seriesLbl
			default:
				label = col
			}
		} else {
			colLbl := strField(colMeta, "label")
			seriesLbl := strField(seriesMeta, "label")
			builtinEN := ""
			if hasBuiltin {
				builtinEN = builtin[1]
			}
			switch {
			case strField(colMeta, "label_en") != "":
				label = strField(colMeta, "label_en")
			case colLbl != "" && !hasCJK(colLbl):
				label = colLbl
			case strField(seriesMeta, "label_en") != "":
				label = strField(seriesMeta, "label_en")
			case seriesLbl != "" && !hasCJK(seriesLbl):
				label = seriesLbl
			case builtinEN != "":
				label = builtinEN
			default:
				label = humanizeCSVHeader(col)
			}
		}
		headers[i] = label
	}
	return headers
}

func writeCSVResponse(w http.ResponseWriter, pid string, cols []string, rows []map[string]any, chartSpec map[string]any, locale string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, pid))
	// Prepend UTF-8 BOM when localized headers are requested so Excel/Numbers renders CJK cleanly.
	if strings.TrimSpace(locale) != "" {
		_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	}
	cw := csv.NewWriter(w)
	_ = cw.Write(resolveCSVHeaders(cols, chartSpec, locale))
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
