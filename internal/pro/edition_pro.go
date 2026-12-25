//go:build pro

package pro

import (
	"fmt"
	"time"

	"github.com/pandanrain/chartrun/internal/license"
)

const Edition = "pro"

// BuiltinPublicKeyB64 is overridden at release build time via -ldflags "-X github.com/pandanrain/chartrun/internal/pro.BuiltinPublicKeyB64=...".
var BuiltinPublicKeyB64 = ""

// Gate validates an offline Ed25519 Pro license and authorizes Pro capabilities.
type Gate struct {
	claims *license.Claims
}

// NewGate verifies licenseKey against pubKeyB64 (falling back to BuiltinPublicKeyB64).
func NewGate(licenseKey string, pubKeyB64 string) (*Gate, error) {
	if licenseKey == "" {
		return &Gate{}, nil
	}
	pub := pubKeyB64
	if pub == "" {
		pub = BuiltinPublicKeyB64
	}
	if pub == "" {
		return nil, fmt.Errorf("pro build requires CHARTRUN_LICENSE_PUBKEY or release-embedded public key")
	}
	claims, err := license.Verify(licenseKey, pub, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("verify pro license: %w", err)
	}
	return &Gate{claims: &claims}, nil
}

func (g *Gate) IsPro() bool             { return g != nil && g.claims != nil }
func (g *Gate) Claims() *license.Claims { return g.claims }

func (g *Gate) Allow(feature string) bool {
	if !g.IsPro() {
		return false
	}
	return g.claims.HasFeature(feature)
}

func (g *Gate) Status() map[string]any {
	if !g.IsPro() {
		return map[string]any{
			"edition":  Edition,
			"pro":      false,
			"licensed": false,
			"features": []string{},
		}
	}
	return map[string]any{
		"edition":     Edition,
		"pro":         true,
		"licensed":    true,
		"customer":    g.claims.Customer,
		"tier":        g.claims.Tier,
		"features":    g.claims.Features,
		"updates_end": g.claims.UpdatesEnd,
	}
}
