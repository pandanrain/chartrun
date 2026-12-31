package workspace

import (
	"path/filepath"
	"testing"
)

func TestIsValidSlug(t *testing.T) {
	for _, ok := range []string{"daily_active", "pay-1v1-trend", "Report_01"} {
		if !IsValidSlug(ok) {
			t.Fatalf("expected valid slug %q", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "../etc", "a/b", `a\b`, "a.b", "foo bar"} {
		if IsValidSlug(bad) {
			t.Fatalf("expected invalid slug %q to be rejected", bad)
		}
	}
}

func TestSafeJoinPreventsTraversal(t *testing.T) {
	base := filepath.Join("/tmp", "chartrun_ws", "projects", "gochat")
	p, err := SafeJoin(base, "pipelines", "daily_trend")
	if err != nil {
		t.Fatalf("expected SafeJoin success, got %v", err)
	}
	if !IsWithinDir(base, p) {
		t.Fatalf("expected %q within %q", p, base)
	}
	if _, err := SafeJoin(base, "pipelines", "../../etc/passwd"); err == nil {
		t.Fatalf("expected traversal path to be rejected")
	}
}
