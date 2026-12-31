package pro

import (
	"strings"
	"testing"
	"time"

	"github.com/pandanrain/chartrun/internal/license"
)

func TestNewGateBuiltinPublicKeyCannotBeOverridden(t *testing.T) {
	origPub := BuiltinPublicKeyB64
	origBuild := BuildDate
	t.Cleanup(func() {
		BuiltinPublicKeyB64 = origPub
		BuildDate = origBuild
	})

	officialPub, officialPriv, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate official keypair: %v", err)
	}
	attackerPub, attackerPriv, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate attacker keypair: %v", err)
	}

	now := time.Now().UTC()
	officialKey, err := license.Sign(license.Claims{
		LicenseID:  "lic_official",
		Customer:   "Acme Corp",
		Tier:       "pro_perpetual",
		Features:   []string{"*"},
		IssuedAt:   now,
		UpdatesEnd: now.AddDate(1, 0, 0),
	}, officialPriv)
	if err != nil {
		t.Fatalf("sign official license: %v", err)
	}
	attackerKey, err := license.Sign(license.Claims{
		LicenseID:  "lic_attacker",
		Customer:   "Attacker",
		Tier:       "pro_perpetual",
		Features:   []string{"*"},
		IssuedAt:   now,
		UpdatesEnd: now.AddDate(1, 0, 0),
	}, attackerPriv)
	if err != nil {
		t.Fatalf("sign attacker license: %v", err)
	}

	BuiltinPublicKeyB64 = officialPub
	BuildDate = ""

	if !HasBuiltinPublicKey() {
		t.Fatalf("expected HasBuiltinPublicKey() to be true")
	}

	// Attacker tries to pass their own public key alongside a self-signed license.
	if _, err := NewGate(attackerKey, attackerPub); err == nil {
		t.Fatalf("expected attacker self-signed license to be rejected when BuiltinPublicKeyB64 is set")
	}

	// Official license must still verify even if an external public key is passed.
	gate, err := NewGate(officialKey, attackerPub)
	if err != nil {
		t.Fatalf("expected official license to verify against BuiltinPublicKeyB64, got: %v", err)
	}
	if !gate.IsPro() || gate.Claims().Customer != "Acme Corp" {
		t.Fatalf("unexpected gate claims: %+v", gate.Claims())
	}
}

func TestNewGateBuildDateUpdateWindow(t *testing.T) {
	origPub := BuiltinPublicKeyB64
	origBuild := BuildDate
	t.Cleanup(func() {
		BuiltinPublicKeyB64 = origPub
		BuildDate = origBuild
	})

	pub, priv, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	BuiltinPublicKeyB64 = pub

	updatesEnd := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	key, err := license.Sign(license.Claims{
		LicenseID:  "lic_window",
		Customer:   "Window Test",
		Tier:       "pro_perpetual",
		Features:   []string{"*"},
		IssuedAt:   time.Date(2025, 6, 15, 0, 0, 0, 0, time.UTC),
		UpdatesEnd: updatesEnd,
	}, priv)
	if err != nil {
		t.Fatalf("sign license: %v", err)
	}

	// Build released before UpdatesEnd -> valid (perpetual fallback).
	BuildDate = "2026-06-14"
	if gate, err := NewGate(key, ""); err != nil || !gate.IsPro() {
		t.Fatalf("expected build before UpdatesEnd to succeed, got err=%v", err)
	}

	// Build released on the exact UpdatesEnd date -> valid.
	BuildDate = "2026-06-15"
	if gate, err := NewGate(key, ""); err != nil || !gate.IsPro() {
		t.Fatalf("expected build on UpdatesEnd day to succeed, got err=%v", err)
	}

	// Build released after UpdatesEnd -> rejected.
	BuildDate = "2026-06-16"
	if _, err := NewGate(key, ""); err == nil || !strings.Contains(err.Error(), "update window ended") {
		t.Fatalf("expected build after UpdatesEnd to fail with update window error, got: %v", err)
	}

	// Dev build with empty BuildDate -> allowed.
	BuildDate = ""
	if gate, err := NewGate(key, ""); err != nil || !gate.IsPro() {
		t.Fatalf("expected empty BuildDate to succeed, got err=%v", err)
	}

	// License with zero UpdatesEnd -> allowed even when BuildDate is set.
	noLimitKey, err := license.Sign(license.Claims{
		LicenseID: "lic_unlimited",
		Customer:  "Unlimited",
		Tier:      "pro_perpetual",
		Features:  []string{"*"},
		IssuedAt:  time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}, priv)
	if err != nil {
		t.Fatalf("sign unlimited license: %v", err)
	}
	BuildDate = "2028-01-01"
	if gate, err := NewGate(noLimitKey, ""); err != nil || !gate.IsPro() {
		t.Fatalf("expected zero UpdatesEnd license to succeed, got err=%v", err)
	}
}

func TestGateStatusReportsBuiltinPubkey(t *testing.T) {
	origPub := BuiltinPublicKeyB64
	origBuild := BuildDate
	t.Cleanup(func() {
		BuiltinPublicKeyB64 = origPub
		BuildDate = origBuild
	})

	BuiltinPublicKeyB64 = ""
	BuildDate = ""
	freeGate, err := NewGate("", "")
	if err != nil {
		t.Fatalf("new free gate: %v", err)
	}
	st := freeGate.Status()
	if st["builtin_pubkey"] != false {
		t.Fatalf("expected builtin_pubkey=false, got %v", st["builtin_pubkey"])
	}
	if _, ok := st["build_date"]; ok {
		t.Fatalf("expected build_date omitted when empty")
	}

	pub, priv, err := license.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	BuiltinPublicKeyB64 = pub
	BuildDate = "2026-12-28"
	key, err := license.Sign(license.Claims{
		LicenseID:  "lic_status",
		Customer:   "Status Co",
		Tier:       "pro_perpetual",
		Features:   []string{"*"},
		IssuedAt:   time.Now().UTC(),
		UpdatesEnd: time.Now().UTC().AddDate(1, 0, 0),
	}, priv)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	proGate, err := NewGate(key, "")
	if err != nil {
		t.Fatalf("new pro gate: %v", err)
	}
	proSt := proGate.Status()
	if proSt["builtin_pubkey"] != true {
		t.Fatalf("expected builtin_pubkey=true, got %v", proSt["builtin_pubkey"])
	}
	if proSt["build_date"] != "2026-12-28" {
		t.Fatalf("expected build_date=2026-12-28, got %v", proSt["build_date"])
	}
}
