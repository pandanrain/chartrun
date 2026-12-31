package pro

import (
	"fmt"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/license"
)

const Edition = "free"

// BuiltinPublicKeyB64 is overridden at release build time via -ldflags.
// When non-empty, NewGate unconditionally verifies licenses against this key and ignores any external public key.
var BuiltinPublicKeyB64 = ""

// BuildDate is optionally injected at release build time (YYYY-MM-DD or RFC3339) via -ldflags.
// When set, perpetual fallback licenses whose UpdatesEnd predates BuildDate are rejected.
var BuildDate = ""

// HasBuiltinPublicKey reports whether this binary was built with a pinned Ed25519 public key.
func HasBuiltinPublicKey() bool {
	return strings.TrimSpace(BuiltinPublicKeyB64) != ""
}

// Gate validates an offline Ed25519 Pro license and authorizes Pro capabilities at runtime.
type Gate struct {
	claims *license.Claims
}

// NewGate verifies licenseKey against BuiltinPublicKeyB64 (if pinned at build time)
// or pubKeyB64 (in local dev builds where BuiltinPublicKeyB64 is empty).
func NewGate(licenseKey string, pubKeyB64 string) (*Gate, error) {
	licenseKey = strings.TrimSpace(licenseKey)
	if licenseKey == "" {
		return &Gate{}, nil
	}
	var pub string
	if HasBuiltinPublicKey() {
		pub = strings.TrimSpace(BuiltinPublicKeyB64)
	} else {
		pub = strings.TrimSpace(pubKeyB64)
	}
	if pub == "" {
		return nil, fmt.Errorf("missing Ed25519 public key: provide public_key or set CHARTRUN_LICENSE_PUBKEY")
	}
	claims, err := license.Verify(licenseKey, pub, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("verify pro license: %w", err)
	}
	if err := checkBuildUpdateWindow(BuildDate, claims.UpdatesEnd); err != nil {
		return nil, err
	}
	return &Gate{claims: &claims}, nil
}

func checkBuildUpdateWindow(rawBuildDate string, updatesEnd time.Time) error {
	rawBuildDate = strings.TrimSpace(rawBuildDate)
	if rawBuildDate == "" || updatesEnd.IsZero() {
		return nil
	}
	endUTC := updatesEnd.UTC()
	if t, err := time.Parse(time.RFC3339, rawBuildDate); err == nil {
		if t.UTC().After(endUTC) {
			return fmt.Errorf(
				"license update window ended on %s, which predates this Chartrun build (%s); renew your license or use a build released on or before %s",
				endUTC.Format("2006-01-02"), rawBuildDate, endUTC.Format("2006-01-02"),
			)
		}
		return nil
	}
	if t, err := time.Parse("2006-01-02", rawBuildDate); err == nil {
		endDay := time.Date(endUTC.Year(), endUTC.Month(), endUTC.Day(), 0, 0, 0, 0, time.UTC)
		if t.UTC().After(endDay) {
			return fmt.Errorf(
				"license update window ended on %s, which predates this Chartrun build (%s); renew your license or use a build released on or before %s",
				endUTC.Format("2006-01-02"), rawBuildDate, endUTC.Format("2006-01-02"),
			)
		}
		return nil
	}
	return nil
}

func (g *Gate) IsPro() bool             { return g != nil && g.claims != nil }
func (g *Gate) Claims() *license.Claims { return g.claims }

func (g *Gate) EditionName() string {
	if g.IsPro() {
		return "pro"
	}
	return "free"
}

func (g *Gate) Allow(feature string) bool {
	if !g.IsPro() {
		return false
	}
	return g.claims.HasFeature(feature)
}

func (g *Gate) Status() map[string]any {
	res := map[string]any{
		"edition":        "free",
		"pro":            false,
		"licensed":       false,
		"features":       []string{},
		"builtin_pubkey": HasBuiltinPublicKey(),
	}
	if bd := strings.TrimSpace(BuildDate); bd != "" {
		res["build_date"] = bd
	}
	if !g.IsPro() {
		return res
	}
	res["edition"] = "pro"
	res["pro"] = true
	res["licensed"] = true
	res["customer"] = g.claims.Customer
	res["tier"] = g.claims.Tier
	res["features"] = g.claims.Features
	res["updates_end"] = g.claims.UpdatesEnd
	return res
}
