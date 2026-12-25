package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const keyPrefix = "CHRT-PRO-"

// Claims defines the signed payload of an offline Chartrun Pro license key.
type Claims struct {
	LicenseID  string    `json:"license_id"`
	Customer   string    `json:"customer"`
	Email      string    `json:"email,omitempty"`
	Tier       string    `json:"tier"` // "pro_perpetual" | "pro_annual"
	Features   []string  `json:"features"`
	IssuedAt   time.Time `json:"issued_at"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`   // Zero value = perpetual instance license
	UpdatesEnd time.Time `json:"updates_end,omitempty"`  // End of 1-year update window
}

// HasFeature checks whether the license grants a specific Pro capability (or "*").
func (c Claims) HasFeature(feature string) bool {
	for _, f := range c.Features {
		if f == "*" || strings.EqualFold(f, feature) {
			return true
		}
	}
	return false
}

// GenerateKeyPair creates a fresh Ed25519 key pair (base64-encoded public & private keys).
func GenerateKeyPair() (pubB64 string, privB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv), nil
}

// Sign encodes and signs Claims using a base64-encoded Ed25519 private key,
// returning a compact offline license key: "CHRT-PRO-<b64url(payload)>.<b64url(sig)>".
func Sign(claims Claims, privB64 string) (string, error) {
	privRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privB64))
	if err != nil {
		return "", fmt.Errorf("decode private key: %w", err)
	}
	if len(privRaw) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("invalid ed25519 private key length: %d", len(privRaw))
	}
	if claims.IssuedAt.IsZero() {
		claims.IssuedAt = time.Now().UTC()
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal license claims: %w", err)
	}
	sig := ed25519.Sign(ed25519.PrivateKey(privRaw), payload)
	return keyPrefix +
		base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(sig), nil
}

// Verify validates an offline license key's Ed25519 signature and expiration timestamp.
func Verify(licenseKey string, pubB64 string, now time.Time) (Claims, error) {
	trimmed := strings.TrimSpace(licenseKey)
	if !strings.HasPrefix(trimmed, keyPrefix) {
		return Claims{}, errors.New("invalid license format: missing CHRT-PRO- prefix")
	}
	body := strings.TrimPrefix(trimmed, keyPrefix)
	parts := strings.Split(body, ".")
	if len(parts) != 2 {
		return Claims{}, errors.New("invalid license format: expected payload.signature")
	}

	pubRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil {
		return Claims{}, fmt.Errorf("decode public key: %w", err)
	}
	if len(pubRaw) != ed25519.PublicKeySize {
		return Claims{}, fmt.Errorf("invalid ed25519 public key length: %d", len(pubRaw))
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, fmt.Errorf("decode license payload: %w", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, fmt.Errorf("decode license signature: %w", err)
	}
	if !ed25519.Verify(ed25519.PublicKey(pubRaw), payload, sig) {
		return Claims{}, errors.New("invalid license signature")
	}

	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, fmt.Errorf("unmarshal license claims: %w", err)
	}
	if !claims.ExpiresAt.IsZero() && now.UTC().After(claims.ExpiresAt.UTC()) {
		return Claims{}, fmt.Errorf("license expired at %s", claims.ExpiresAt.UTC().Format(time.RFC3339))
	}
	return claims, nil
}
