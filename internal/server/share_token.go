package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
)

const defaultShareTokenTTLHours = 24 * 7 // 7 days

var shareSecretMu sync.Mutex

func shareTokenTTL() time.Duration {
	hours := defaultShareTokenTTLHours
	if raw := strings.TrimSpace(os.Getenv("CHARTRUN_SHARE_TOKEN_TTL_HOURS")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 1 && parsed <= 8760 {
			hours = parsed
		}
	}
	return time.Duration(hours) * time.Hour
}

// loadOrCreateShareSecret returns a persistent HMAC signing secret for scoped share links.
// Prefers auth.json's SessionSecret (so resetting admin password also revokes prior share links),
// falling back to a dedicated persisted <dataDir>/share.key when auth is not yet initialized.
func loadOrCreateShareSecret(dataDir string) string {
	if cfg, ok := LoadAuthConfig(dataDir); ok && strings.TrimSpace(cfg.SessionSecret) != "" {
		return strings.TrimSpace(cfg.SessionSecret)
	}
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = ".chartrun"
	}
	p := filepath.Join(dir, "share.key")
	shareSecretMu.Lock()
	defer shareSecretMu.Unlock()
	if raw, err := os.ReadFile(p); err == nil {
		if s := strings.TrimSpace(string(raw)); s != "" {
			return s
		}
	}
	secret := randomHex(32)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(secret+"\n"), 0o600)
	return secret
}

// SignShareToken creates a scoped, expiring HMAC-SHA256 token bound strictly to
// (projectID, kind="report"|"pipeline", targetName).
func SignShareToken(secret, projectID, kind, targetName string, exp time.Time) string {
	secret = strings.TrimSpace(secret)
	kind = strings.ToLower(strings.TrimSpace(kind))
	targetName = strings.TrimSpace(targetName)
	proj := contract.NormalizeProjectID(projectID)
	if secret == "" || (kind != "report" && kind != "pipeline") || targetName == "" {
		return ""
	}
	expStr := strconv.FormatInt(exp.UTC().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(fmt.Sprintf("chartrun-share-v1|%s|%s|%s|%s", proj, kind, targetName, expStr)))
	return expStr + "." + hex.EncodeToString(mac.Sum(nil))
}

// VerifyShareToken verifies that token is validly signed, unexpired, and bound to the exact
// (projectID, kind, targetName).
func VerifyShareToken(secret, token, projectID, kind, targetName string, now time.Time) bool {
	secret = strings.TrimSpace(secret)
	token = strings.TrimSpace(token)
	kind = strings.ToLower(strings.TrimSpace(kind))
	targetName = strings.TrimSpace(targetName)
	proj := contract.NormalizeProjectID(projectID)
	if secret == "" || token == "" || (kind != "report" && kind != "pipeline") || targetName == "" {
		return false
	}
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return false
	}
	expUnix, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || expUnix < now.UTC().Unix() {
		return false
	}
	sig, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(fmt.Sprintf("chartrun-share-v1|%s|%s|%s|%s", proj, kind, targetName, parts[0])))
	return hmac.Equal(sig, mac.Sum(nil))
}

// BuildShareURL builds a permission-free, mobile-friendly headless share URL (/share?...)
// authenticated by a scoped, expiring share_token.
func BuildShareURL(dataDir, baseURL, projectID, kind, targetName string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	proj := contract.NormalizeProjectID(projectID)
	kind = strings.ToLower(strings.TrimSpace(kind))
	targetName = strings.TrimSpace(targetName)
	qs := url.Values{}
	qs.Set("project", proj)
	if kind == "report" {
		qs.Set("report", targetName)
	} else {
		qs.Set("pipeline", targetName)
	}
	secret := loadOrCreateShareSecret(dataDir)
	if tok := SignShareToken(secret, proj, kind, targetName, time.Now().UTC().Add(shareTokenTTL())); tok != "" {
		qs.Set("share_token", tok)
	}
	return fmt.Sprintf("%s/share?%s", base, qs.Encode())
}

// BuildShareURL generates a scoped headless share URL for a report or pipeline using this server's config.
func (s *Server) BuildShareURL(projectID, kind, targetName string) string {
	base := s.publicURL
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	return BuildShareURL(s.dataDir, base, projectID, kind, targetName)
}

func parsePreviewShareTarget(reqPath string) (kind string, targetName string, ok bool) {
	if !strings.HasSuffix(reqPath, "/preview") {
		return "", "", false
	}
	const reportPrefix = "/api/v1/reports/"
	const pipePrefix = "/api/v1/pipelines/"
	var raw string
	switch {
	case strings.HasPrefix(reqPath, reportPrefix):
		kind = "report"
		raw = strings.TrimSuffix(strings.TrimPrefix(reqPath, reportPrefix), "/preview")
	case strings.HasPrefix(reqPath, pipePrefix):
		kind = "pipeline"
		raw = strings.TrimSuffix(strings.TrimPrefix(reqPath, pipePrefix), "/preview")
	default:
		return "", "", false
	}
	if raw == "" || strings.Contains(raw, "/") {
		return "", "", false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || decoded == "" || strings.Contains(decoded, "/") || decoded == "." || decoded == ".." {
		return "", "", false
	}
	return kind, decoded, true
}

func (s *Server) isValidShareTokenForRequest(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	tok := strings.TrimSpace(r.URL.Query().Get("share_token"))
	if tok == "" {
		return false
	}
	kind, targetName, ok := parsePreviewShareTarget(r.URL.Path)
	if !ok {
		return false
	}
	proj := s.projectID(r)
	secret := loadOrCreateShareSecret(s.dataDir)
	return VerifyShareToken(secret, tok, proj, kind, targetName, time.Now().UTC())
}
