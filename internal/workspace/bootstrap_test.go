package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapIdempotent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	written, err := Bootstrap(dir, false)
	if err != nil {
		t.Fatalf("Bootstrap failed: %v", err)
	}
	if len(written) != 3 {
		t.Fatalf("expected 3 starter files written, got %d", len(written))
	}

	projDir := ProjectDir(dir, "default")
	// Custom edits must not be overwritten when force=false.
	corrPath := filepath.Join(projDir, "context", "corrections.md")
	if err := os.WriteFile(corrPath, []byte("custom rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	written2, err := Bootstrap(dir, false)
	if err != nil {
		t.Fatalf("second Bootstrap failed: %v", err)
	}
	if len(written2) != 0 {
		t.Fatalf("expected 0 overwritten files, got %d", len(written2))
	}
	raw, _ := os.ReadFile(corrPath)
	if string(raw) != "custom rule" {
		t.Fatalf("expected custom rule preserved, got %q", string(raw))
	}

	// Force overwrites starter files.
	written3, err := Bootstrap(dir, true)
	if err != nil {
		t.Fatalf("force Bootstrap failed: %v", err)
	}
	if len(written3) != 3 {
		t.Fatalf("expected 3 files rewritten on force, got %d", len(written3))
	}
	skillRaw, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if !strings.Contains(string(skillRaw), "list_datasources") {
		t.Fatalf("expected SKILL.md content to include list_datasources")
	}
}

func TestBootstrapProjectIsolation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := BootstrapProject(dir, "ecommerce", false); err != nil {
		t.Fatalf("BootstrapProject ecommerce failed: %v", err)
	}
	if _, err := BootstrapProject(dir, "saas_crm", false); err != nil {
		t.Fatalf("BootstrapProject saas_crm failed: %v", err)
	}
	p1 := ProjectDir(dir, "ecommerce")
	p2 := ProjectDir(dir, "saas_crm")
	if p1 == p2 {
		t.Fatalf("expected distinct project dirs, got %q", p1)
	}
	if _, err := os.Stat(filepath.Join(p1, "pipelines")); err != nil {
		t.Fatalf("missing ecommerce pipelines dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p2, "context", "corrections.md")); err != nil {
		t.Fatalf("missing saas_crm corrections.md: %v", err)
	}
}
