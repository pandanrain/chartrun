package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/report"
)

const ctxKeyUser ctxKey = "chartrun_auth_user"

// AuthenticatedUser represents the verified console account attached to a request context.
type AuthenticatedUser struct {
	ID           string            `json:"id,omitempty"`
	Username     string            `json:"username"`
	DisplayName  string            `json:"display_name,omitempty"`
	Role         contract.UserRole `json:"role"`
	ProjectIDs   []string          `json:"project_ids"`
	ReportScopes []string          `json:"report_scopes"`
}

func defaultAdminUser() AuthenticatedUser {
	return AuthenticatedUser{
		Username:     "admin",
		DisplayName:  "Admin",
		Role:         contract.RoleAdmin,
		ProjectIDs:   []string{"*"},
		ReportScopes: []string{"*"},
	}
}

func currentUser(r *http.Request) (AuthenticatedUser, bool) {
	if r == nil {
		return AuthenticatedUser{}, false
	}
	u, ok := r.Context().Value(ctxKeyUser).(AuthenticatedUser)
	return u, ok
}

func userCanAccessProject(u AuthenticatedUser, projectID string) bool {
	if u.Role == contract.RoleAdmin {
		return true
	}
	target := contract.NormalizeProjectID(projectID)
	for _, p := range u.ProjectIDs {
		p = strings.TrimSpace(p)
		if p == "*" || contract.NormalizeProjectID(p) == target {
			return true
		}
	}
	return false
}

func hasWildcardReportScope(u AuthenticatedUser, projectID string) bool {
	if u.Role == contract.RoleAdmin || len(u.ReportScopes) == 0 {
		return true
	}
	proj := contract.NormalizeProjectID(projectID)
	for _, raw := range u.ReportScopes {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "*" || s == proj+":*" {
			return true
		}
	}
	return false
}

func userCanAccessReportScope(u AuthenticatedUser, projectID, scopeKey string) bool {
	if hasWildcardReportScope(u, projectID) {
		return true
	}
	proj := contract.NormalizeProjectID(projectID)
	target := strings.ToLower(strings.TrimSpace(scopeKey))
	if target == "" {
		return false
	}
	qualified := proj + ":" + target
	for _, raw := range u.ReportScopes {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == target || s == qualified {
			return true
		}
	}
	return false
}

func userCanAccessReport(u AuthenticatedUser, projectID, reportName string) bool {
	return userCanAccessReportScope(u, projectID, reportName)
}

func userCanAccessDefaultCharts(u AuthenticatedUser, projectID string) bool {
	return userCanAccessReportScope(u, projectID, contract.DefaultChartsScope)
}

func projectPipelineReportMap(projDir string) map[string][]string {
	m := make(map[string][]string)
	if strings.TrimSpace(projDir) == "" {
		return m
	}
	specs, err := report.LoadWorkspaceReports(projDir)
	if err != nil {
		return m
	}
	for _, sp := range specs {
		for _, p := range sp.Panels {
			pid := strings.TrimSpace(p.PipelineID)
			if pid == "" {
				continue
			}
			m[pid] = append(m[pid], sp.Name)
		}
	}
	return m
}

func userCanAccessPipelineWithMap(u AuthenticatedUser, projectID, pipelineID string, pipelineReports map[string][]string) bool {
	if hasWildcardReportScope(u, projectID) {
		return true
	}
	reps := pipelineReports[strings.TrimSpace(pipelineID)]
	if len(reps) == 0 {
		return userCanAccessDefaultCharts(u, projectID)
	}
	for _, repName := range reps {
		if userCanAccessReport(u, projectID, repName) {
			return true
		}
	}
	return false
}

func (s *Server) checkReportAccess(w http.ResponseWriter, r *http.Request, projectID, reportName string) bool {
	u, ok := currentUser(r)
	if !ok {
		return true
	}
	if userCanAccessReport(u, projectID, reportName) {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error": "当前账号无权访问该报表",
		"code":  "forbidden_report",
	})
	return false
}

func (s *Server) checkPipelineAccess(w http.ResponseWriter, r *http.Request, projectID, pipelineID string) bool {
	u, ok := currentUser(r)
	if !ok {
		return true
	}
	if hasWildcardReportScope(u, projectID) {
		return true
	}
	m := projectPipelineReportMap(s.projectWorkspaceDir(projectID))
	if userCanAccessPipelineWithMap(u, projectID, pipelineID, m) {
		return true
	}
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error": "当前账号无权访问该图表",
		"code":  "forbidden_pipeline",
	})
	return false
}

func signUserSessionCookie(secret, username string, role contract.UserRole, pwdTag string, exp time.Time) string {
	uEnc := base64.RawURLEncoding.EncodeToString([]byte(strings.ToLower(strings.TrimSpace(username))))
	expStr := strconv.FormatInt(exp.Unix(), 10)
	payload := "v3." + uEnc + "." + string(role) + "." + pwdTag + "." + expStr
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("chartrun-session:" + payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

// parseUserSessionCookie verifies a v3 (password-bound), v2, or legacy admin session cookie.
func parseUserSessionCookie(secret, val string, now time.Time) (username string, role contract.UserRole, pwdTag string, ok bool) {
	if secret == "" || strings.TrimSpace(val) == "" {
		return "", "", "", false
	}
	raw := strings.TrimSpace(val)
	if strings.HasPrefix(raw, "v3.") {
		parts := strings.Split(raw, ".")
		if len(parts) != 6 {
			return "", "", "", false
		}
		expUnix, err := strconv.ParseInt(parts[4], 10, 64)
		if err != nil || expUnix <= now.Unix() {
			return "", "", "", false
		}
		sig, err := hex.DecodeString(parts[5])
		if err != nil {
			return "", "", "", false
		}
		payload := strings.Join(parts[:5], ".")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte("chartrun-session:" + payload))
		if !hmac.Equal(sig, mac.Sum(nil)) {
			return "", "", "", false
		}
		uBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil || len(uBytes) == 0 {
			return "", "", "", false
		}
		r := contract.UserRole(parts[2])
		if !r.IsValid() {
			return "", "", "", false
		}
		return string(uBytes), r, parts[3], true
	}
	if strings.HasPrefix(raw, "v2.") {
		parts := strings.Split(raw, ".")
		if len(parts) != 5 {
			return "", "", "", false
		}
		expUnix, err := strconv.ParseInt(parts[3], 10, 64)
		if err != nil || expUnix <= now.Unix() {
			return "", "", "", false
		}
		sig, err := hex.DecodeString(parts[4])
		if err != nil {
			return "", "", "", false
		}
		payload := strings.Join(parts[:4], ".")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte("chartrun-session:" + payload))
		if !hmac.Equal(sig, mac.Sum(nil)) {
			return "", "", "", false
		}
		uBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil || len(uBytes) == 0 {
			return "", "", "", false
		}
		r := contract.UserRole(parts[2])
		if !r.IsValid() {
			return "", "", "", false
		}
		return string(uBytes), r, "", true
	}
	if verifySessionCookie(secret, raw, now) {
		return "admin", contract.RoleAdmin, "", true
	}
	return "", "", "", false
}

func setUserSessionCookie(w http.ResponseWriter, r *http.Request, secret, username string, role contract.UserRole, pwdTag string) {
	exp := time.Now().UTC().Add(time.Duration(sessionMaxAgeSec) * time.Second)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    signUserSessionCookie(secret, username, role, pwdTag, exp),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPSRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   sessionMaxAgeSec,
	})
}

func (s *Server) resolveSessionUser(r *http.Request) (AuthenticatedUser, bool) {
	cfg, ok := LoadAuthConfig(s.dataDir)
	if !ok {
		return AuthenticatedUser{}, false
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return AuthenticatedUser{}, false
	}
	username, role, pwdTag, valid := parseUserSessionCookie(cfg.SessionSecret, c.Value, time.Now().UTC())
	if !valid {
		return AuthenticatedUser{}, false
	}
	if username == "admin" {
		if pwdTag != "" && !hmac.Equal([]byte(pwdTag), []byte(passwordDigestTag(cfg.PasswordHash))) {
			return AuthenticatedUser{}, false
		}
		if s.store != nil && s.store.Users() != nil {
			if u, err := s.store.Users().GetByUsername(r.Context(), "admin"); err == nil && !u.Disabled {
				return AuthenticatedUser{
					ID:           u.ID,
					Username:     u.Username,
					DisplayName:  u.DisplayName,
					Role:         contract.RoleAdmin,
					ProjectIDs:   []string{"*"},
					ReportScopes: []string{"*"},
				}, true
			}
		}
		return defaultAdminUser(), true
	}
	if s.store == nil || s.store.Users() == nil {
		return AuthenticatedUser{}, false
	}
	u, err := s.store.Users().GetByUsername(r.Context(), username)
	if err != nil || u.Disabled {
		return AuthenticatedUser{}, false
	}
	if pwdTag == "" || !hmac.Equal([]byte(pwdTag), []byte(passwordDigestTag(u.PasswordHash))) {
		return AuthenticatedUser{}, false
	}
	_ = role // always use authoritative role from DB
	return AuthenticatedUser{
		ID:           u.ID,
		Username:     u.Username,
		DisplayName:  u.DisplayName,
		Role:         u.Role,
		ProjectIDs:   u.ProjectIDs,
		ReportScopes: u.ReportScopes,
	}, true
}

func (s *Server) requireRole(allowed ...contract.UserRole) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := currentUser(r)
			if !ok {
				writeErr(w, http.StatusUnauthorized, "authentication required")
				return
			}
			for _, role := range allowed {
				if u.Role == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "当前账号角色无权执行此操作",
				"code":  "forbidden_role",
				"role":  u.Role,
			})
		})
	}
}

func isValidUsername(u string) bool {
	if len(u) < 2 || len(u) > 48 {
		return false
	}
	for _, ch := range u {
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		if !isLower && !isDigit && ch != '_' && ch != '-' && ch != '.' {
			return false
		}
	}
	return true
}

func sanitizeExplicitProjectIDs(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if v == "*" {
			return []string{"*"}
		}
		norm := contract.NormalizeProjectID(v)
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	return out
}

func sanitizeReportScopes(in []string) []string {
	if len(in) == 0 {
		return []string{"*"}
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		if v == "*" {
			return []string{"*"}
		}
		if strings.Contains(v, ":") {
			parts := strings.SplitN(v, ":", 2)
			p := contract.NormalizeProjectID(parts[0])
			r := strings.TrimSpace(parts[1])
			if r == "" {
				continue
			}
			v = p + ":" + r
		}
		if _, dup := seen[v]; !dup {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return []string{"*"}
	}
	return out
}

// --- RBAC User Management API (/api/v1/users) ---

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	unlocked := s.allowFeature("team_governance")
	if !unlocked || s.store == nil || s.store.Users() == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items":        []contract.User{},
			"pro_unlocked": unlocked,
		})
		return
	}
	items, err := s.store.Users().List(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []contract.User{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":        items,
		"pro_unlocked": true,
	})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("team_governance") {
		writeProRequired(w, "team_governance", "Multi-user RBAC requires a Chartrun Pro license")
		return
	}
	if s.store == nil || s.store.Users() == nil {
		writeErr(w, http.StatusInternalServerError, "user repository not configured")
		return
	}
	var body struct {
		Username     string            `json:"username"`
		DisplayName  string            `json:"display_name"`
		Role         contract.UserRole `json:"role"`
		ProjectIDs   []string          `json:"project_ids"`
		ReportScopes []string          `json:"report_scopes"`
		Password     string            `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	username := strings.ToLower(strings.TrimSpace(body.Username))
	if username == "admin" {
		writeErr(w, http.StatusConflict, "内置管理员账号 admin 已存在")
		return
	}
	if !isValidUsername(username) {
		writeErr(w, http.StatusBadRequest, "用户名需为 2-48 位小写字母、数字、点、下划线或连字符")
		return
	}
	if !body.Role.IsValid() {
		writeErr(w, http.StatusBadRequest, "无效角色，仅支持 admin / editor / viewer")
		return
	}
	if len(body.Password) < minPasswordLength {
		writeErr(w, http.StatusBadRequest, "初始密码长度至少需要 8 位")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash password failed")
		return
	}
	displayName := strings.TrimSpace(body.DisplayName)
	if displayName == "" {
		displayName = username
	}
	projectIDs := sanitizeExplicitProjectIDs(body.ProjectIDs)
	reportScopes := sanitizeReportScopes(body.ReportScopes)
	if body.Role == contract.RoleAdmin {
		projectIDs = []string{"*"}
		reportScopes = []string{"*"}
	} else if len(projectIDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请至少选择一个授权项目")
		return
	}
	u := contract.User{
		ID:           newID("usr"),
		Username:     username,
		DisplayName:  displayName,
		Role:         body.Role,
		ProjectIDs:   projectIDs,
		ReportScopes: reportScopes,
		PasswordHash: string(hash),
		Disabled:     false,
	}
	if err := s.store.Users().Create(r.Context(), u); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, contract.ErrConflict) {
			status = http.StatusConflict
		}
		writeErr(w, status, err.Error())
		return
	}
	s.recordAudit(r, "", "user.create", "user", u.Username, "Created user "+u.Username+" ("+string(u.Role)+")")
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("team_governance") {
		writeProRequired(w, "team_governance", "Multi-user RBAC requires a Chartrun Pro license")
		return
	}
	if s.store == nil || s.store.Users() == nil {
		writeErr(w, http.StatusInternalServerError, "user repository not configured")
		return
	}
	id := chi.URLParam(r, "id")
	existing, err := s.store.Users().GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var body struct {
		DisplayName  *string            `json:"display_name"`
		Role         *contract.UserRole `json:"role"`
		ProjectIDs   *[]string          `json:"project_ids"`
		ReportScopes *[]string          `json:"report_scopes"`
		Password     string             `json:"password"`
		Disabled     *bool              `json:"disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	actor, _ := currentUser(r)
	if existing.Username == "admin" || (actor.ID != "" && actor.ID == existing.ID) {
		if body.Disabled != nil && *body.Disabled {
			writeErr(w, http.StatusBadRequest, "不能禁用内置管理员或当前登录账号")
			return
		}
		if body.Role != nil && *body.Role != contract.RoleAdmin {
			writeErr(w, http.StatusBadRequest, "不能降级内置管理员或当前登录账号")
			return
		}
	}
	if body.DisplayName != nil {
		existing.DisplayName = strings.TrimSpace(*body.DisplayName)
	}
	if body.Role != nil {
		if !body.Role.IsValid() {
			writeErr(w, http.StatusBadRequest, "无效角色，仅支持 admin / editor / viewer")
			return
		}
		existing.Role = *body.Role
	}
	if body.ProjectIDs != nil {
		projectIDs := sanitizeExplicitProjectIDs(*body.ProjectIDs)
		if existing.Role != contract.RoleAdmin && len(projectIDs) == 0 {
			writeErr(w, http.StatusBadRequest, "请至少选择一个授权项目")
			return
		}
		existing.ProjectIDs = projectIDs
	}
	if body.ReportScopes != nil {
		existing.ReportScopes = sanitizeReportScopes(*body.ReportScopes)
	}
	if existing.Role == contract.RoleAdmin {
		existing.ProjectIDs = []string{"*"}
		existing.ReportScopes = []string{"*"}
	}
	if body.Disabled != nil {
		existing.Disabled = *body.Disabled
	}
	if strings.TrimSpace(body.Password) != "" {
		if len(body.Password) < minPasswordLength {
			writeErr(w, http.StatusBadRequest, "新密码长度至少需要 8 位")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "hash password failed")
			return
		}
		existing.PasswordHash = string(hash)
	}
	if err := s.store.Users().Update(r.Context(), existing); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, "", "user.update", "user", existing.Username, "Updated user "+existing.Username+" ("+string(existing.Role)+")")
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("team_governance") {
		writeProRequired(w, "team_governance", "Multi-user RBAC requires a Chartrun Pro license")
		return
	}
	if s.store == nil || s.store.Users() == nil {
		writeErr(w, http.StatusInternalServerError, "user repository not configured")
		return
	}
	id := chi.URLParam(r, "id")
	existing, err := s.store.Users().GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	actor, _ := currentUser(r)
	if existing.Username == "admin" || (actor.ID != "" && actor.ID == existing.ID) {
		writeErr(w, http.StatusBadRequest, "不能删除内置管理员或当前登录账号")
		return
	}
	if err := s.store.Users().Delete(r.Context(), id); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, "", "user.delete", "user", existing.Username, "Deleted user "+existing.Username)
	w.WriteHeader(http.StatusNoContent)
}

func withAuthUser(ctx context.Context, u AuthenticatedUser) context.Context {
	return context.WithValue(ctx, ctxKeyUser, u)
}
