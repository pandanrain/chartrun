package pii

import (
	"strings"
	"testing"
)

func TestRedactorMaskMode(t *testing.T) {
	r := NewDefaultRedactor(ModeMask)
	rows := []map[string]any{
		{
			"user_id":    1001,
			"phone":      "13812345678",
			"email":      "alice.smith@example.com",
			"note":       "contact bob@corp.io or 13987654321",
			"channel":    "tiktok",
			"amount_usd": 99.5,
		},
	}

	out := r.RedactRows(rows)
	if out[0]["phone"] == "13812345678" {
		t.Fatalf("phone column was not redacted: %v", out[0]["phone"])
	}
	if out[0]["email"] == "alice.smith@example.com" {
		t.Fatalf("email column was not redacted: %v", out[0]["email"])
	}
	note := out[0]["note"].(string)
	if strings.Contains(note, "bob@corp.io") || strings.Contains(note, "13987654321") {
		t.Fatalf("free-text PII was not redacted: %q", note)
	}
	if out[0]["channel"] != "tiktok" || out[0]["amount_usd"] != 99.5 {
		t.Fatalf("non-PII columns should remain intact: %+v", out[0])
	}
}

func TestRedactorHashMode(t *testing.T) {
	r := NewDefaultRedactor(ModeHash)
	got := r.RedactValue("mobile", "13812345678").(string)
	if !strings.HasPrefix(got, "sha256:") {
		t.Fatalf("expected sha256: prefix in hash mode, got %q", got)
	}
}
