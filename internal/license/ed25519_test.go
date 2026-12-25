package license

import (
	"strings"
	"testing"
	"time"
)

func TestEd25519LicenseSignVerifyAndExpiry(t *testing.T) {
	pub, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair failed: %v", err)
	}

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	claims := Claims{
		LicenseID:  "lic_001",
		Customer:   "Acme Indie",
		Tier:       "pro_perpetual",
		Features:   []string{"multi_chart_report", "chromium_push", "draft_approval"},
		IssuedAt:   now,
		UpdatesEnd: now.AddDate(1, 0, 0),
	}

	key, err := Sign(claims, priv)
	if err != nil {
		t.Fatalf("Sign failed: %v", err)
	}
	if !strings.HasPrefix(key, keyPrefix) {
		t.Fatalf("unexpected key prefix: %s", key)
	}

	got, err := Verify(key, pub, now.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if got.Customer != "Acme Indie" || !got.HasFeature("chromium_push") || got.HasFeature("unknown") {
		t.Fatalf("unexpected verified claims: %+v", got)
	}

	// Tampered key must fail
	tampered := key[:len(key)-2] + "XX"
	if _, err := Verify(tampered, pub, now); err == nil {
		t.Fatalf("expected tampered license to fail verification")
	}

	// Expired key must fail
	expKey, _ := Sign(Claims{
		LicenseID: "lic_exp",
		Customer:  "Trial",
		Tier:      "pro_annual",
		Features:  []string{"*"},
		IssuedAt:  now.Add(-48 * time.Hour),
		ExpiresAt: now.Add(-1 * time.Hour),
	}, priv)
	if _, err := Verify(expKey, pub, now); err == nil {
		t.Fatalf("expected expired license to fail verification")
	}
}
