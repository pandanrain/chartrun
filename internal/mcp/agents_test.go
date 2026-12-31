package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentSpecsInstallInspectUninstallAllFormats(t *testing.T) {
	home := t.TempDir()
	bin := "/usr/local/bin/chartrun"
	args := []string{"mcp", "--db", "/tmp/chartrun.db", "--workspace", "/tmp/ws"}

	// 1. JSON format (Cursor) — preserve unrelated servers
	cursorSpec, ok := FindAgentSpec(home, "cursor")
	if !ok {
		t.Fatal("expected cursor spec")
	}
	if err := os.MkdirAll(filepath.Dir(cursorSpec.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cursorSpec.ConfigPath, []byte(`{"mcpServers":{"other":{"command":"echo"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	st := cursorSpec.Inspect(bin, args)
	if !st.Detected || st.Status != "not_installed" {
		t.Fatalf("expected detected/not_installed before install, got %+v", st)
	}
	if err := cursorSpec.Install(bin, args); err != nil {
		t.Fatalf("cursor install failed: %v", err)
	}
	st = cursorSpec.Inspect(bin, args)
	if st.Status != "installed" || st.CurrentCommand != bin {
		t.Fatalf("expected installed, got %+v", st)
	}
	stOutdated := cursorSpec.Inspect("/other/bin/chartrun", args)
	if stOutdated.Status != "outdated" || stOutdated.Reason != "binary_mismatch" {
		t.Fatalf("expected outdated/binary_mismatch, got %+v", stOutdated)
	}
	stArgs := cursorSpec.Inspect(bin, []string{"mcp"})
	if stArgs.Status != "outdated" || stArgs.Reason != "args_mismatch" {
		t.Fatalf("expected outdated/args_mismatch, got %+v", stArgs)
	}
	removed, err := cursorSpec.Uninstall()
	if err != nil || !removed {
		t.Fatalf("cursor uninstall failed: removed=%v err=%v", removed, err)
	}
	rawCursor, _ := os.ReadFile(cursorSpec.ConfigPath)
	if !strings.Contains(string(rawCursor), `"other"`) || strings.Contains(string(rawCursor), `"chartrun"`) {
		t.Fatalf("cursor uninstall should preserve other servers and remove chartrun: %s", rawCursor)
	}

	// 2. TOML format (Codex) — preserve surrounding sections
	codexSpec, ok := FindAgentSpec(home, "codex")
	if !ok {
		t.Fatal("expected codex spec")
	}
	if err := os.MkdirAll(filepath.Dir(codexSpec.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	initialTOML := "model = \"o3\"\n\n[mcp_servers.other]\ncommand = \"other-mcp\"\n"
	if err := os.WriteFile(codexSpec.ConfigPath, []byte(initialTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := codexSpec.Install(bin, args); err != nil {
		t.Fatalf("codex install failed: %v", err)
	}
	if st := codexSpec.Inspect(bin, args); st.Status != "installed" {
		t.Fatalf("expected codex installed, got %+v", st)
	}
	// Re-install with new args updates in place
	newArgs := []string{"mcp", "--workspace", "/tmp/ws2"}
	if err := codexSpec.Install(bin, newArgs); err != nil {
		t.Fatalf("codex update failed: %v", err)
	}
	if st := codexSpec.Inspect(bin, newArgs); st.Status != "installed" {
		t.Fatalf("expected codex updated installed, got %+v", st)
	}
	removed, err = codexSpec.Uninstall()
	if err != nil || !removed {
		t.Fatalf("codex uninstall failed: removed=%v err=%v", removed, err)
	}
	rawCodex, _ := os.ReadFile(codexSpec.ConfigPath)
	if !strings.Contains(string(rawCodex), "[mcp_servers.other]") || strings.Contains(string(rawCodex), "[mcp_servers.chartrun]") {
		t.Fatalf("codex uninstall should preserve other sections: %s", rawCodex)
	}

	// 3. OpenCode format
	ocSpec, ok := FindAgentSpec(home, "opencode")
	if !ok {
		t.Fatal("expected opencode spec")
	}
	if err := ocSpec.Install(bin, args); err != nil {
		t.Fatalf("opencode install failed: %v", err)
	}
	if st := ocSpec.Inspect(bin, args); st.Status != "installed" {
		t.Fatalf("expected opencode installed, got %+v", st)
	}
	removed, err = ocSpec.Uninstall()
	if err != nil || !removed {
		t.Fatalf("opencode uninstall failed: removed=%v err=%v", removed, err)
	}

	// InspectAgents returns full list
	all := InspectAgents(home, bin, args)
	if len(all) < 10 {
		t.Fatalf("expected >=10 agent specs, got %d", len(all))
	}
	if _, ok := FindAgentSpec(home, "nonexistent"); ok {
		t.Fatal("expected nonexistent agent to return false")
	}
}
