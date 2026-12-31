package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	loginMaxFailures = 10
	loginWindow      = 5 * time.Minute
)

// securityHeadersMiddleware adds baseline HTTP security headers to all responses.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// isHTTPSRequest reports whether the request arrived over TLS directly or via an HTTPS reverse proxy.
func isHTTPSRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if idx := strings.IndexByte(proto, ','); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	return strings.EqualFold(proto, "https")
}

// passwordDigestTag computes a short non-reversible tag of a user's password hash
// so session cookies are cryptographically bound to the current password.
func passwordDigestTag(passwordHash string) string {
	sum := sha256.Sum256([]byte("chartrun-pwd-v3:" + passwordHash))
	return hex.EncodeToString(sum[:8])
}

// validateOutboundURL validates HTTP/HTTPS egress URLs and blocks cloud metadata / link-local SSRF targets.
func validateOutboundURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("URL 不能为空")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return errors.New("URL 格式无效")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("URL 必须以 http:// 或 https:// 开头")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return errors.New("URL 缺少有效主机名")
	}

	// Block well-known cloud metadata hostnames.
	switch host {
	case "metadata.google.internal", "metadata.goog", "metadata.azure.com", "instance-data", "instance-data.ec2.internal":
		return errors.New("出于安全策略，禁止访问云元数据地址")
	}

	// Block link-local (169.254.0.0/16, fe80::/10), Alibaba Cloud metadata (100.100.100.200),
	// and unspecified addresses (0.0.0.0, ::).
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.String() == "100.100.100.200" {
			return errors.New("出于安全策略，禁止访问云元数据或链路本地地址")
		}
	}
	return nil
}

// loginRateLimiter tracks recent failed login attempts per client IP using a sliding window.
type loginRateLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		attempts: make(map[string][]time.Time),
	}
}

func clientIPKey(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil && host != "" {
		return host
	}
	if raw == "" {
		return "unknown"
	}
	return raw
}

func (l *loginRateLimiter) Allow(ip string, now time.Time) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-loginWindow)
	recent := pruneTimes(l.attempts[ip], cutoff)
	if len(recent) == 0 {
		delete(l.attempts, ip)
		return true, 0
	}
	l.attempts[ip] = recent
	if len(recent) >= loginMaxFailures {
		retryAfter := recent[0].Add(loginWindow).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}
	return true, 0
}

func (l *loginRateLimiter) RecordFailure(ip string, now time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-loginWindow)
	// Periodic hygiene if map grows large under distributed probes.
	if len(l.attempts) > 2048 {
		for k, list := range l.attempts {
			if p := pruneTimes(list, cutoff); len(p) == 0 {
				delete(l.attempts, k)
			} else {
				l.attempts[k] = p
			}
		}
	}
	recent := pruneTimes(l.attempts[ip], cutoff)
	recent = append(recent, now)
	l.attempts[ip] = recent
}

func (l *loginRateLimiter) Reset(ip string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.attempts, ip)
	l.mu.Unlock()
}

func pruneTimes(in []time.Time, cutoff time.Time) []time.Time {
	if len(in) == 0 {
		return nil
	}
	out := in[:0]
	for _, ts := range in {
		if ts.After(cutoff) {
			out = append(out, ts)
		}
	}
	return out
}
