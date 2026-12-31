package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/pandanrain/agentshim"
	"golang.org/x/crypto/bcrypt"

	"github.com/pandanrain/chartrun/ee/byok"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/workspace"
)

const (
	sessionCookieName = "chartrun_session"
	sessionMaxAgeSec  = 30 * 24 * 3600
	minPasswordLength = 8
)

// PersistedAuthConfig stores the bcrypt admin password hash and HMAC session secret under <dataDir>/auth.json.
type PersistedAuthConfig struct {
	PasswordHash  string `json:"password_hash"`
	SessionSecret string `json:"session_secret"`
	UpdatedAt     string `json:"updated_at"`
}

// AuthConfigPath returns the path to <dataDir>/auth.json.
func AuthConfigPath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "auth.json")
}

// LoadAuthConfig loads persisted admin password credentials. Returns (cfg, true) when initialized.
func LoadAuthConfig(dataDir string) (PersistedAuthConfig, bool) {
	raw, err := os.ReadFile(AuthConfigPath(dataDir))
	if err != nil {
		return PersistedAuthConfig{}, false
	}
	var cfg PersistedAuthConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return PersistedAuthConfig{}, false
	}
	if strings.TrimSpace(cfg.PasswordHash) == "" || strings.TrimSpace(cfg.SessionSecret) == "" {
		return PersistedAuthConfig{}, false
	}
	return cfg, true
}

// SaveAdminPassword hashes password with bcrypt, rotates the HMAC session secret, and persists <dataDir>/auth.json (0600).
func SaveAdminPassword(dataDir, password string) (PersistedAuthConfig, error) {
	if len(password) < minPasswordLength {
		return PersistedAuthConfig{}, errors.New("password must be at least 8 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return PersistedAuthConfig{}, err
	}
	cfg := PersistedAuthConfig{
		PasswordHash:  string(hash),
		SessionSecret: randomHex(32),
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return PersistedAuthConfig{}, err
	}
	p := AuthConfigPath(dataDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return PersistedAuthConfig{}, err
	}
	if err := os.WriteFile(p, append(out, '\n'), 0o600); err != nil {
		return PersistedAuthConfig{}, err
	}
	return cfg, nil
}

func signSessionCookie(secret string, exp time.Time) string {
	expStr := strconv.FormatInt(exp.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("chartrun-admin:" + expStr))
	return expStr + "." + hex.EncodeToString(mac.Sum(nil))
}

func verifySessionCookie(secret, val string, now time.Time) bool {
	if secret == "" || val == "" {
		return false
	}
	parts := strings.SplitN(strings.TrimSpace(val), ".", 2)
	if len(parts) != 2 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || expUnix <= now.Unix() {
		return false
	}
	sig, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("chartrun-admin:" + parts[0]))
	expected := mac.Sum(nil)
	return hmac.Equal(sig, expected)
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, secret string) {
	exp := time.Now().UTC().Add(time.Duration(sessionMaxAgeSec) * time.Second)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    signSessionCookie(secret, exp),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   sessionMaxAgeSec,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// PersistedBYOKConfig stores encrypted BYOK / local CLI attribution settings under <dataDir>/byok_config.json.
type PersistedBYOKConfig struct {
	Mode            string `json:"mode,omitempty"` // "api" (default) | "cli"
	BaseURL         string `json:"base_url"`
	Model           string `json:"model"`
	EncryptedAPIKey string `json:"encrypted_api_key,omitempty"`
	CLIEngine       string `json:"cli_engine,omitempty"`
	CLIModel        string `json:"cli_model,omitempty"`
}

// PersistedDraftNotifyConfig stores draft approval webhook settings under <dataDir>/draft_notify.json.
type PersistedDraftNotifyConfig struct {
	URL  string `json:"url"`
	Kind string `json:"kind"`
}

// LoadBYOKConfig loads AI attribution settings from <dataDir>/byok_config.json, decrypting the API key when present,
// and falls back to CHARTRUN_BYOK_* environment variables.
func LoadBYOKConfig(dataDir string, cipher contract.SecretCipher) byok.Config {
	cfg := byok.Config{}
	if strings.TrimSpace(dataDir) != "" {
		raw, err := os.ReadFile(filepath.Join(dataDir, "byok_config.json"))
		if err == nil {
			var p PersistedBYOKConfig
			if json.Unmarshal(raw, &p) == nil {
				cfg.Mode = strings.TrimSpace(p.Mode)
				cfg.BaseURL = strings.TrimSpace(p.BaseURL)
				cfg.Model = strings.TrimSpace(p.Model)
				cfg.CLIEngine = strings.TrimSpace(p.CLIEngine)
				cfg.CLIModel = strings.TrimSpace(p.CLIModel)
				if p.EncryptedAPIKey != "" && cipher != nil {
					if dec, dErr := cipher.DecryptMap(p.EncryptedAPIKey); dErr == nil {
						cfg.APIKey = strings.TrimSpace(dec["api_key"])
					}
				}
			}
		}
	}
	return cfg
}

// LoadDraftNotifyConfig loads draft approval webhook settings from <dataDir>/draft_notify.json.
func LoadDraftNotifyConfig(dataDir string) PersistedDraftNotifyConfig {
	cfg := PersistedDraftNotifyConfig{Kind: "webhook"}
	if strings.TrimSpace(dataDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(dataDir, "draft_notify.json")); err == nil {
			_ = json.Unmarshal(raw, &cfg)
		}
	}
	if strings.TrimSpace(cfg.URL) == "" {
		cfg.URL = strings.TrimSpace(os.Getenv("CHARTRUN_DRAFT_NOTIFY_URL"))
	}
	if strings.TrimSpace(cfg.Kind) == "" {
		if envKind := strings.TrimSpace(os.Getenv("CHARTRUN_DRAFT_NOTIFY_KIND")); envKind != "" {
			cfg.Kind = envKind
		} else {
			cfg.Kind = "webhook"
		}
	}
	return cfg
}

// allowFeature evaluates Pro feature gates with backward-compatible aliases.
func (s *Server) allowFeature(feature string) bool {
	if s.featureOverride != nil {
		return s.featureOverride(feature)
	}
	if s.proGate == nil {
		return false
	}
	if s.proGate.Allow(feature) {
		return true
	}
	if feature == "media_push" {
		return s.proGate.Allow("chromium_push") || s.proGate.Allow("im_push")
	}
	return false
}

func writeProRequired(w http.ResponseWriter, feature, msg string) {
	writeJSON(w, http.StatusPaymentRequired, map[string]any{
		"error":   msg,
		"code":    "pro_feature_required",
		"feature": feature,
	})
}

func (s *Server) isAuthenticated(r *http.Request) bool {
	_, ok := s.resolveSessionUser(r)
	return ok
}

func (s *Server) isValidRenderToken(r *http.Request) bool {
	if s.renderToken == "" {
		return false
	}
	tok := strings.TrimSpace(r.URL.Query().Get("render_token"))
	if tok == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.renderToken)) == 1
}

// --- Mandatory Password-Based Admin Auth Endpoints ---

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	_, initialized := LoadAuthConfig(s.dataDir)
	u, authed := s.resolveSessionUser(r)
	resp := map[string]any{
		"initialized":   initialized,
		"authenticated": initialized && authed,
	}
	if initialized && authed {
		resp["user"] = u
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if _, initialized := LoadAuthConfig(s.dataDir); initialized {
		writeErr(w, http.StatusConflict, "admin password already initialized")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if len(body.Password) < minPasswordLength {
		writeErr(w, http.StatusBadRequest, "密码长度至少需要 8 位")
		return
	}
	cfg, err := SaveAdminPassword(s.dataDir, body.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "save admin password failed: "+err.Error())
		return
	}
	adminUser := defaultAdminUser()
	setUserSessionCookie(w, r, cfg.SessionSecret, adminUser.Username, adminUser.Role, passwordDigestTag(cfg.PasswordHash))
	s.recordAudit(r.WithContext(withAuthUser(r.Context(), adminUser)), "", "auth.setup", "session", "admin", "Initialized admin password via Web Console")
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":   true,
		"authenticated": true,
		"user":          adminUser,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	cfg, initialized := LoadAuthConfig(s.dataDir)
	if !initialized {
		writeErr(w, http.StatusConflict, "admin password not initialized")
		return
	}
	ip := clientIPKey(r)
	now := time.Now().UTC()
	if allowed, retryAfter := s.loginLimiter.Allow(ip, now); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	username := strings.ToLower(strings.TrimSpace(body.Username))
	if username == "" {
		username = "admin"
	}
	if username == "admin" {
		if err := bcrypt.CompareHashAndPassword([]byte(cfg.PasswordHash), []byte(body.Password)); err != nil {
			s.loginLimiter.RecordFailure(ip, now)
			writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
			return
		}
		s.loginLimiter.Reset(ip)
		adminUser := defaultAdminUser()
		setUserSessionCookie(w, r, cfg.SessionSecret, adminUser.Username, adminUser.Role, passwordDigestTag(cfg.PasswordHash))
		s.recordAudit(r.WithContext(withAuthUser(r.Context(), adminUser)), "", "auth.login", "session", "admin", "Admin signed in via Web Console")
		writeJSON(w, http.StatusOK, map[string]any{
			"initialized":   true,
			"authenticated": true,
			"user":          adminUser,
		})
		return
	}

	if !s.allowFeature("team_governance") {
		writeProRequired(w, "team_governance", "多账号登录需要 Chartrun Pro 许可证")
		return
	}
	if s.store == nil || s.store.Users() == nil {
		s.loginLimiter.RecordFailure(ip, now)
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	u, err := s.store.Users().GetByUsername(r.Context(), username)
	if err != nil || u.Disabled {
		s.loginLimiter.RecordFailure(ip, now)
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误或账号已禁用")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(body.Password)); err != nil {
		s.loginLimiter.RecordFailure(ip, now)
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	s.loginLimiter.Reset(ip)
	authUser := AuthenticatedUser{
		ID:           u.ID,
		Username:     u.Username,
		DisplayName:  u.DisplayName,
		Role:         u.Role,
		ProjectIDs:   u.ProjectIDs,
		ReportScopes: u.ReportScopes,
	}
	setUserSessionCookie(w, r, cfg.SessionSecret, authUser.Username, authUser.Role, passwordDigestTag(u.PasswordHash))
	s.recordAudit(r.WithContext(withAuthUser(r.Context(), authUser)), "", "auth.login", "session", authUser.Username, "User signed in via Web Console")
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":   true,
		"authenticated": true,
		"user":          authUser,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	u, authed := s.resolveSessionUser(r)
	clearSessionCookie(w, r)
	if authed && strings.TrimSpace(u.Username) != "" {
		s.recordAudit(r.WithContext(withAuthUser(r.Context(), u)), "", "auth.logout", "session", u.Username, "User "+u.Username+" signed out")
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthChangePassword(w http.ResponseWriter, r *http.Request) {
	cfg, initialized := LoadAuthConfig(s.dataDir)
	if !initialized {
		writeErr(w, http.StatusConflict, "admin password not initialized")
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if len(body.NewPassword) < minPasswordLength {
		writeErr(w, http.StatusBadRequest, "新密码长度至少需要 8 位")
		return
	}
	actor, ok := currentUser(r)
	if !ok || actor.Username == "" || actor.Username == "admin" {
		if err := bcrypt.CompareHashAndPassword([]byte(cfg.PasswordHash), []byte(body.CurrentPassword)); err != nil {
			writeErr(w, http.StatusUnauthorized, "当前密码不正确")
			return
		}
		nextCfg, err := SaveAdminPassword(s.dataDir, body.NewPassword)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "update password failed: "+err.Error())
			return
		}
		setUserSessionCookie(w, r, nextCfg.SessionSecret, "admin", contract.RoleAdmin, passwordDigestTag(nextCfg.PasswordHash))
		s.recordAudit(r, "", "auth.password_change", "session", "admin", "Admin changed password (rotated session secret)")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if s.store == nil || s.store.Users() == nil {
		writeErr(w, http.StatusInternalServerError, "user repository not configured")
		return
	}
	u, err := s.store.Users().GetByUsername(r.Context(), actor.Username)
	if err != nil {
		writeErr(w, http.StatusNotFound, "user not found")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(body.CurrentPassword)); err != nil {
		writeErr(w, http.StatusUnauthorized, "当前密码不正确")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash password failed")
		return
	}
	u.PasswordHash = string(hash)
	if err := s.store.Users().Update(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, "update password failed: "+err.Error())
		return
	}
	setUserSessionCookie(w, r, cfg.SessionSecret, u.Username, u.Role, passwordDigestTag(u.PasswordHash))
	s.recordAudit(r, "", "auth.password_change", "session", u.Username, "User "+u.Username+" changed password (invalidated prior sessions)")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Audit Logging ---

func (s *Server) recordAudit(r *http.Request, projectID, action, resourceType, resourceID, summary string) {
	if s.store == nil || s.store.AuditLogs() == nil {
		return
	}
	actor := "system"
	clientIP := ""
	if r != nil {
		clientIP = strings.TrimSpace(r.RemoteAddr)
		if u, ok := currentUser(r); ok && strings.TrimSpace(u.Username) != "" {
			actor = u.Username
		} else if u, ok := s.resolveSessionUser(r); ok && strings.TrimSpace(u.Username) != "" {
			actor = u.Username
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.store.AuditLogs().Append(ctx, contract.AuditLog{
		ID:           newID("aud"),
		ProjectID:    projectID,
		Actor:        actor,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Summary:      summary,
		ClientIP:     clientIP,
		CreatedAt:    time.Now().UTC(),
	})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("team_governance") {
		writeProRequired(w, "team_governance", "Audit log viewing requires a Chartrun Pro license")
		return
	}
	if s.store == nil || s.store.AuditLogs() == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items":        []contract.AuditLog{},
			"total":        0,
			"page":         1,
			"page_size":    20,
			"total_pages":  1,
			"pro_unlocked": s.allowFeature("team_governance"),
		})
		return
	}
	q := r.URL.Query()
	proj := strings.TrimSpace(q.Get("project"))
	if proj == "all" {
		proj = ""
	}
	action := strings.TrimSpace(q.Get("action"))

	var limit, offset, page, pageSize int
	if q.Get("page") != "" || q.Get("page_size") != "" {
		page, _ = strconv.Atoi(q.Get("page"))
		if page < 1 {
			page = 1
		}
		pageSize, _ = strconv.Atoi(q.Get("page_size"))
		if pageSize <= 0 {
			pageSize = 20
		}
		if pageSize > 200 {
			pageSize = 200
		}
		limit = pageSize
		offset = (page - 1) * pageSize
	} else {
		limit, _ = strconv.Atoi(q.Get("limit"))
		if limit <= 0 {
			limit = 100
		}
		if limit > 500 {
			limit = 500
		}
		offset, _ = strconv.Atoi(q.Get("offset"))
		if offset < 0 {
			offset = 0
		}
		pageSize = limit
		page = offset/limit + 1
	}

	items, total, err := s.store.AuditLogs().ListPage(r.Context(), proj, action, limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []contract.AuditLog{}
	}
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":        items,
		"total":        total,
		"page":         page,
		"page_size":    pageSize,
		"total_pages":  totalPages,
		"pro_unlocked": s.allowFeature("team_governance"),
	})
}

// --- BYOK Attribution Settings ---

func (s *Server) byokConfigPath() string {
	dir := s.dataDir
	if strings.TrimSpace(dir) == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "byok_config.json")
}

func (s *Server) newBYOKAttributor() *byok.Attributor {
	cfg := LoadBYOKConfig(s.dataDir, s.cipher)
	if !localAgentDisabled() && s.agentRunner != nil {
		cfg.CLIRunFunc = func(ctx context.Context, engineID, model, prompt string) (string, error) {
			modelName := strings.TrimSpace(model)
			if modelName == "__default__" {
				modelName = ""
			}
			res, err := s.agentRunner.RunCollect(ctx, agentshim.RunRequest{
				Engine:           engineID,
				Model:            modelName,
				Prompt:           prompt,
				ApprovalMode:     agentshim.ApprovalModeReadOnly,
				SkipGitRepoCheck: true,
				MaxDuration:      45 * time.Second,
			})
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(res.Text), nil
		}
	}
	return byok.New(cfg)
}

func (s *Server) handleGetBYOKConfig(w http.ResponseWriter, _ *http.Request) {
	cfg := LoadBYOKConfig(s.dataDir, s.cipher)
	att := s.newBYOKAttributor()
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_BASE_URL"))
	}
	model := cfg.Model
	if model == "" {
		model = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_MODEL"))
	}
	cliEngine := cfg.CLIEngine
	if cliEngine == "" {
		cliEngine = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_CLI_ENGINE"))
	}
	cliModel := cfg.CLIModel
	if cliModel == "" {
		cliModel = strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_CLI_MODEL"))
	}
	hasKey := cfg.APIKey != "" || strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_API_KEY")) != ""
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":                att.Mode(),
		"base_url":            baseURL,
		"model":               model,
		"has_api_key":         hasKey,
		"cli_engine":          cliEngine,
		"cli_model":           cliModel,
		"local_agent_enabled": !localAgentDisabled() && s.agentRunner != nil,
		"enabled":             att.Enabled(),
		"pro_unlocked":        s.allowFeature("byok_attribution"),
	})
}

func isValidHTTPURL(raw string) bool {
	return validateOutboundURL(raw) == nil
}

func (s *Server) handleUpdateBYOKConfig(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("byok_attribution") {
		writeProRequired(w, "byok_attribution", "BYOK anomaly attribution requires a Chartrun Pro license")
		return
	}
	var body struct {
		Mode        string `json:"mode"`
		BaseURL     string `json:"base_url"`
		Model       string `json:"model"`
		APIKey      string `json:"api_key"`
		CLIEngine   string `json:"cli_engine"`
		CLIModel    string `json:"cli_model"`
		ClearAPIKey bool   `json:"clear_api_key"`
		ClearAll    bool   `json:"clear_all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	var persisted PersistedBYOKConfig
	if raw, err := os.ReadFile(s.byokConfigPath()); err == nil {
		_ = json.Unmarshal(raw, &persisted)
	}

	if body.ClearAll {
		persisted = PersistedBYOKConfig{}
	} else if body.ClearAPIKey {
		persisted.EncryptedAPIKey = ""
	} else {
		mode := byok.NormalizeMode(body.Mode)
		persisted.Mode = mode
		if mode == byok.ModeCLI {
			if localAgentDisabled() || s.agentRunner == nil {
				writeErr(w, http.StatusBadRequest, "当前服务器已禁用本地 CLI 执行（CHARTRUN_DISABLE_LOCAL_AGENT）")
				return
			}
			cliEngine := strings.TrimSpace(body.CLIEngine)
			if cliEngine == "" {
				writeErr(w, http.StatusBadRequest, "请选择本地 CLI 引擎")
				return
			}
			cliModel := strings.TrimSpace(body.CLIModel)
			if cliModel == "__default__" {
				cliModel = ""
			}
			persisted.CLIEngine = cliEngine
			persisted.CLIModel = cliModel
		} else {
			baseURL := strings.TrimSpace(body.BaseURL)
			model := strings.TrimSpace(body.Model)
			key := strings.TrimSpace(body.APIKey)
			if baseURL == "" || !isValidHTTPURL(baseURL) {
				writeErr(w, http.StatusBadRequest, "API Base URL 不能为空，且需以 http:// 或 https:// 开头")
				return
			}
			if model == "" {
				writeErr(w, http.StatusBadRequest, "模型名称不能为空")
				return
			}
			hasExistingKey := persisted.EncryptedAPIKey != "" || strings.TrimSpace(os.Getenv("CHARTRUN_BYOK_API_KEY")) != ""
			if key == "" && !hasExistingKey {
				writeErr(w, http.StatusBadRequest, "请填写 API Key")
				return
			}
			persisted.BaseURL = baseURL
			persisted.Model = model
			if key != "" {
				if s.cipher == nil {
					writeErr(w, http.StatusInternalServerError, "cipher not configured")
					return
				}
				enc, err := s.cipher.EncryptMap(map[string]string{"api_key": key})
				if err != nil {
					writeErr(w, http.StatusInternalServerError, "encrypt api_key failed: "+err.Error())
					return
				}
				persisted.EncryptedAPIKey = enc
			}
		}
	}

	out, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := s.byokConfigPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, append(out, '\n'), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyScheduleChange()
	summary := "Updated AI anomaly attribution settings (" + byok.NormalizeMode(persisted.Mode) + ")"
	if body.ClearAll {
		summary = "Cleared AI anomaly attribution settings"
	} else if body.ClearAPIKey {
		summary = "Cleared BYOK API key"
	}
	s.recordAudit(r, "", "byok.update", "settings", "byok", summary)
	s.handleGetBYOKConfig(w, r)
}

// --- Draft Approval Notification Settings ---

func (s *Server) draftNotifyConfigPath() string {
	dir := s.dataDir
	if strings.TrimSpace(dir) == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "draft_notify.json")
}

func (s *Server) handleGetDraftNotifyConfig(w http.ResponseWriter, _ *http.Request) {
	cfg := LoadDraftNotifyConfig(s.dataDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"url":          cfg.URL,
		"kind":         cfg.Kind,
		"pro_unlocked": s.allowFeature("draft_approval"),
	})
}

func (s *Server) handleUpdateDraftNotifyConfig(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("draft_approval") {
		writeProRequired(w, "draft_approval", "Draft approval notifications require a Chartrun Pro license")
		return
	}
	var body struct {
		URL   string `json:"url"`
		Kind  string `json:"kind"`
		Clear bool   `json:"clear"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cfg := PersistedDraftNotifyConfig{
		URL:  strings.TrimSpace(body.URL),
		Kind: strings.ToLower(strings.TrimSpace(body.Kind)),
	}
	if cfg.Kind == "" {
		cfg.Kind = "webhook"
	}
	if body.Clear {
		cfg.URL = ""
	} else if cfg.URL == "" || !isValidHTTPURL(cfg.URL) {
		writeErr(w, http.StatusBadRequest, "Webhook URL 不能为空，且需以 http:// 或 https:// 开头")
		return
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := s.draftNotifyConfigPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, append(out, '\n'), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	summary := "Updated draft approval webhook (" + cfg.Kind + ")"
	if body.Clear {
		summary = "Cleared draft approval webhook"
	}
	s.recordAudit(r, "", "draft_notify.update", "settings", "draft_notify", summary)
	writeJSON(w, http.StatusOK, map[string]any{
		"url":          cfg.URL,
		"kind":         cfg.Kind,
		"pro_unlocked": s.allowFeature("draft_approval"),
	})
}

// --- Draft Reject Endpoint ---

func (s *Server) handleRejectVersion(w http.ResponseWriter, r *http.Request) {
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
	if reviewer == "" {
		reviewer = "admin"
	}
	if err := s.store.Pipelines().RejectVersion(r.Context(), proj, pid, ver, reviewer, strings.TrimSpace(body.Comment)); err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "draft pipeline version not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	summary := "Rejected draft v" + strconv.Itoa(ver)
	if c := strings.TrimSpace(body.Comment); c != "" {
		summary += ": " + c
	}
	s.recordAudit(r, proj, "pipeline.reject_draft", "pipeline", pid, summary)
	writeJSON(w, http.StatusOK, map[string]any{
		"project_id":  proj,
		"pipeline_id": pid,
		"version":     ver,
		"status":      "rejected",
	})
}

// --- UI Preferences (Hide Unlicensed Pro Upsell Entries) ---

// PersistedUIPrefs stores global UI preferences under <dataDir>/ui_prefs.json.
type PersistedUIPrefs struct {
	HideProUI bool `json:"hide_pro_ui"`
}

func (s *Server) uiPrefsPath() string {
	dir := s.dataDir
	if strings.TrimSpace(dir) == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "ui_prefs.json")
}

// LoadUIPrefs returns (hideProUI, lockedByEnv).
// Setting CHARTRUN_HIDE_PRO_UI=true/1 forces hide_pro_ui=true at runtime.
func LoadUIPrefs(dataDir string) (bool, bool) {
	if env := strings.ToLower(strings.TrimSpace(os.Getenv("CHARTRUN_HIDE_PRO_UI"))); env == "1" || env == "true" || env == "yes" || env == "on" {
		return true, true
	}
	if strings.TrimSpace(dataDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(dataDir, "ui_prefs.json")); err == nil {
			var p PersistedUIPrefs
			if json.Unmarshal(raw, &p) == nil {
				return p.HideProUI, false
			}
		}
	}
	return false, false
}

func (s *Server) handleGetUIPrefs(w http.ResponseWriter, _ *http.Request) {
	hide, locked := LoadUIPrefs(s.dataDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"hide_pro_ui":   hide,
		"locked_by_env": locked,
	})
}

func (s *Server) handleUpdateUIPrefs(w http.ResponseWriter, r *http.Request) {
	_, locked := LoadUIPrefs(s.dataDir)
	if locked {
		writeErr(w, http.StatusConflict, "CHARTRUN_HIDE_PRO_UI is enforced by server environment")
		return
	}
	var body PersistedUIPrefs
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	out, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := s.uiPrefsPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, append(out, '\n'), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	summary := "Show unlicensed Pro entries in UI"
	if body.HideProUI {
		summary = "Hide unlicensed Pro entries in UI"
	}
	s.recordAudit(r, "", "settings.ui_update", "settings", "ui_prefs", summary)
	writeJSON(w, http.StatusOK, map[string]any{
		"hide_pro_ui":   body.HideProUI,
		"locked_by_env": false,
	})
}
