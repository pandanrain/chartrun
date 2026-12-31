package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
)

type AgentFormat string

const (
	AgentFmtJSON     AgentFormat = "json"     // standard {"mcpServers": {"chartrun": {"command": ..., "args": ...}}}
	AgentFmtTOML     AgentFormat = "toml"     // [mcp_servers.chartrun] (Codex, Grok TUI)
	AgentFmtOpenCode AgentFormat = "opencode" // {"mcp": {"chartrun": {"type": "local", "command": [...]}}}
)

type AgentSpec struct {
	ID          string
	DisplayName string
	Format      AgentFormat
	ConfigPath  string
	DetectPaths []string
	DetectBins  []string
}

type AgentStatus struct {
	ID             string      `json:"id"`
	DisplayName    string      `json:"display_name"`
	Format         AgentFormat `json:"format"`
	ConfigPath     string      `json:"config_path"`
	Detected       bool        `json:"detected"`
	Status         string      `json:"status"` // installed | outdated | not_installed | not_detected
	CurrentCommand string      `json:"current_command,omitempty"`
	CurrentArgs    []string    `json:"current_args,omitempty"`
	Reason         string      `json:"reason,omitempty"`
}

func ResolveSelfBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return "chartrun"
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
		return resolved
	}
	return exe
}

func agentPathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (a AgentSpec) IsDetected() bool {
	for _, p := range a.DetectPaths {
		if p != "" && agentPathExists(p) {
			return true
		}
	}
	for _, bin := range a.DetectBins {
		if bin != "" {
			if _, err := exec.LookPath(bin); err == nil {
				return true
			}
		}
	}
	return false
}

func (a AgentSpec) Install(bin string, mcpArgs []string) error {
	switch a.Format {
	case AgentFmtTOML:
		return upsertCodexTOML(a.ConfigPath, bin, mcpArgs)
	case AgentFmtOpenCode:
		return mergeOpenCodeMCPServer(a.ConfigPath, "chartrun", bin, mcpArgs)
	default:
		entry := map[string]any{"command": bin, "args": mcpArgs}
		return mergeJSONMCPServer(a.ConfigPath, "chartrun", entry)
	}
}

func (a AgentSpec) Uninstall() (bool, error) {
	if !agentPathExists(a.ConfigPath) {
		return false, nil
	}
	switch a.Format {
	case AgentFmtTOML:
		return removeCodexTOML(a.ConfigPath, "[mcp_servers.chartrun]")
	case AgentFmtOpenCode:
		return removeJSONMCPKey(a.ConfigPath, "mcp", "chartrun")
	default:
		return removeJSONMCPKey(a.ConfigPath, "mcpServers", "chartrun")
	}
}

func (a AgentSpec) readCurrentEntry() (cmd string, args []string, found bool) {
	raw, err := os.ReadFile(a.ConfigPath)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return "", nil, false
	}

	switch a.Format {
	case AgentFmtTOML:
		return readCodexTOMLEntry(string(raw), "[mcp_servers.chartrun]")
	case AgentFmtOpenCode:
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return "", nil, false
		}
		mcpMap, ok := doc["mcp"].(map[string]any)
		if !ok {
			return "", nil, false
		}
		entry, ok := mcpMap["chartrun"].(map[string]any)
		if !ok {
			return "", nil, false
		}
		fullCmd := toStringSlice(entry["command"])
		if len(fullCmd) == 0 {
			return "", nil, true
		}
		return fullCmd[0], fullCmd[1:], true
	default:
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return "", nil, false
		}
		servers, ok := doc["mcpServers"].(map[string]any)
		if !ok {
			return "", nil, false
		}
		entry, ok := servers["chartrun"].(map[string]any)
		if !ok {
			return "", nil, false
		}
		c, _ := entry["command"].(string)
		return strings.TrimSpace(c), toStringSlice(entry["args"]), true
	}
}

func (a AgentSpec) Inspect(expectedBin string, expectedArgs []string) AgentStatus {
	detected := a.IsDetected()
	curCmd, curArgs, found := a.readCurrentEntry()
	st := AgentStatus{
		ID:             a.ID,
		DisplayName:    a.DisplayName,
		Format:         a.Format,
		ConfigPath:     a.ConfigPath,
		Detected:       detected,
		CurrentCommand: curCmd,
		CurrentArgs:    curArgs,
	}
	if found {
		if curCmd == expectedBin && reflect.DeepEqual(curArgs, expectedArgs) {
			st.Status = "installed"
		} else {
			st.Status = "outdated"
			if curCmd != expectedBin {
				st.Reason = "binary_mismatch"
			} else {
				st.Reason = "args_mismatch"
			}
		}
		return st
	}
	if detected {
		st.Status = "not_installed"
	} else {
		st.Status = "not_detected"
	}
	return st
}

func AgentSpecs(home string) []AgentSpec {
	claudeDesktopDir := filepath.Join(home, ".config", "Claude")
	if runtime.GOOS == "darwin" {
		claudeDesktopDir = filepath.Join(home, "Library", "Application Support", "Claude")
	}

	codebuddyCfg := filepath.Join(home, ".codebuddy", ".mcp.json")
	if !agentPathExists(codebuddyCfg) && agentPathExists(filepath.Join(home, ".codebuddy", "mcp.json")) {
		codebuddyCfg = filepath.Join(home, ".codebuddy", "mcp.json")
	}

	kimiHome := strings.TrimSpace(os.Getenv("KIMI_CODE_HOME"))
	if kimiHome == "" {
		kimiHome = filepath.Join(home, ".kimi-code")
	}

	deepseekCfg := filepath.Join(home, ".deepseek", "mcp.json")
	if !agentPathExists(filepath.Join(home, ".deepseek")) && agentPathExists(filepath.Join(home, ".deepcode")) {
		deepseekCfg = filepath.Join(home, ".deepcode", "settings.json")
	}

	return []AgentSpec{
		{
			ID:          "claude",
			DisplayName: "Claude Code",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".claude.json"),
			DetectPaths: []string{filepath.Join(home, ".claude.json"), filepath.Join(home, ".claude")},
			DetectBins:  []string{"claude"},
		},
		{
			ID:          "claude-desktop",
			DisplayName: "Claude Desktop",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(claudeDesktopDir, "claude_desktop_config.json"),
			DetectPaths: []string{claudeDesktopDir, "/Applications/Claude.app"},
		},
		{
			ID:          "cursor",
			DisplayName: "Cursor",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".cursor", "mcp.json"),
			DetectPaths: []string{filepath.Join(home, ".cursor"), "/Applications/Cursor.app"},
		},
		{
			ID:          "codex",
			DisplayName: "Codex",
			Format:      AgentFmtTOML,
			ConfigPath:  filepath.Join(home, ".codex", "config.toml"),
			DetectPaths: []string{filepath.Join(home, ".codex")},
			DetectBins:  []string{"codex"},
		},
		{
			ID:          "antigravity",
			DisplayName: "Antigravity",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".gemini", "config", "mcp_config.json"),
			DetectPaths: []string{
				filepath.Join(home, ".gemini", "config"),
				filepath.Join(home, ".gemini", "antigravity"),
				filepath.Join(home, ".gemini", "antigravity-cli"),
				"/Applications/Antigravity.app",
			},
			DetectBins: []string{"agy"},
		},
		{
			ID:          "gemini",
			DisplayName: "Gemini CLI",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".gemini", "settings.json"),
			DetectPaths: []string{filepath.Join(home, ".gemini", "settings.json")},
			DetectBins:  []string{"gemini"},
		},
		{
			ID:          "codebuddy",
			DisplayName: "CodeBuddy",
			Format:      AgentFmtJSON,
			ConfigPath:  codebuddyCfg,
			DetectPaths: []string{
				filepath.Join(home, ".codebuddy"),
				filepath.Join(home, ".codebuddy.json"),
				"/Applications/CodeBuddy.app",
				"/Applications/CodeBuddy CN.app",
			},
			DetectBins: []string{"codebuddy"},
		},
		{
			ID:          "workbuddy",
			DisplayName: "WorkBuddy",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".workbuddy", "mcp.json"),
			DetectPaths: []string{filepath.Join(home, ".workbuddy"), "/Applications/WorkBuddy.app"},
			DetectBins:  []string{"workbuddy"},
		},
		{
			ID:          "kimi",
			DisplayName: "Kimi Code",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(kimiHome, "mcp.json"),
			DetectPaths: []string{kimiHome, filepath.Join(home, ".kimi")},
			DetectBins:  []string{"kimi"},
		},
		{
			ID:          "grok",
			DisplayName: "Grok Build",
			Format:      AgentFmtTOML,
			ConfigPath:  filepath.Join(home, ".grok", "config.toml"),
			DetectPaths: []string{filepath.Join(home, ".grok"), "/Applications/Grok Build.app"},
			DetectBins:  []string{"grok"},
		},
		{
			ID:          "deepseek",
			DisplayName: "DeepSeek CLI",
			Format:      AgentFmtJSON,
			ConfigPath:  deepseekCfg,
			DetectPaths: []string{filepath.Join(home, ".deepseek"), filepath.Join(home, ".deepcode")},
			DetectBins:  []string{"deepseek", "deepcode"},
		},
		{
			ID:          "windsurf",
			DisplayName: "Windsurf",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"),
			DetectPaths: []string{filepath.Join(home, ".codeium", "windsurf"), "/Applications/Windsurf.app"},
		},
		{
			ID:          "trae",
			DisplayName: "Trae",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".trae", "mcp.json"),
			DetectPaths: []string{
				filepath.Join(home, ".trae"),
				filepath.Join(home, "Library", "Application Support", "Trae"),
				"/Applications/Trae.app",
				"/Applications/Trae CN.app",
			},
		},
		{
			ID:          "qwen",
			DisplayName: "Qwen Code",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".qwen", "settings.json"),
			DetectPaths: []string{filepath.Join(home, ".qwen")},
			DetectBins:  []string{"qwen"},
		},
		{
			ID:          "opencode",
			DisplayName: "OpenCode",
			Format:      AgentFmtOpenCode,
			ConfigPath:  filepath.Join(home, ".config", "opencode", "opencode.json"),
			DetectPaths: []string{filepath.Join(home, ".config", "opencode")},
			DetectBins:  []string{"opencode"},
		},
		{
			ID:          "cline",
			DisplayName: "Cline",
			Format:      AgentFmtJSON,
			ConfigPath:  filepath.Join(home, ".cline", "data", "settings", "cline_mcp_settings.json"),
			DetectPaths: []string{filepath.Join(home, ".cline")},
		},
	}
}

func InspectAgents(home, expectedBin string, expectedArgs []string) []AgentStatus {
	specs := AgentSpecs(home)
	out := make([]AgentStatus, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec.Inspect(expectedBin, expectedArgs))
	}
	return out
}

func FindAgentSpec(home, id string) (AgentSpec, bool) {
	target := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range AgentSpecs(home) {
		if spec.ID == target {
			return spec, true
		}
	}
	return AgentSpec{}, false
}

func FormatCodexTOML(bin string, args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = fmt.Sprintf("%q", a)
	}
	return fmt.Sprintf("[mcp_servers.chartrun]\ncommand = %q\nargs = [%s]\n", bin, strings.Join(quoted, ", "))
}

func toStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func readCodexTOMLEntry(content, header string) (string, []string, bool) {
	idx := strings.Index(content, header)
	if idx < 0 {
		return "", nil, false
	}
	rest := content[idx+len(header):]
	if nextTbl := strings.Index(rest, "\n["); nextTbl >= 0 {
		rest = rest[:nextTbl]
	}
	var cmd string
	var args []string
	for _, line := range strings.Split(rest, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "command") {
			if eq := strings.Index(trimmed, "="); eq >= 0 {
				val := strings.TrimSpace(trimmed[eq+1:])
				var s string
				if err := json.Unmarshal([]byte(val), &s); err == nil {
					cmd = s
				} else {
					cmd = strings.Trim(val, `"'`)
				}
			}
		}
	}
	if aIdx := strings.Index(rest, "args"); aIdx >= 0 {
		sub := rest[aIdx:]
		if lBr := strings.Index(sub, "["); lBr >= 0 {
			if rBr := strings.Index(sub[lBr:], "]"); rBr >= 0 {
				rawArr := sub[lBr : lBr+rBr+1]
				cleaned := strings.ReplaceAll(rawArr, "\n", " ")
				cleaned = strings.ReplaceAll(cleaned, ",]", "]")
				cleaned = strings.ReplaceAll(cleaned, ", ]", "]")
				var parsed []string
				if err := json.Unmarshal([]byte(cleaned), &parsed); err == nil {
					args = parsed
				}
			}
		}
	}
	return cmd, args, true
}

func mergeOpenCodeMCPServer(path, name, bin string, mcpArgs []string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("parse existing JSON %s: %w", path, err)
		}
	}
	mcpMap, ok := doc["mcp"].(map[string]any)
	if !ok || mcpMap == nil {
		mcpMap = map[string]any{}
	}
	cmd := append([]string{bin}, mcpArgs...)
	mcpMap[name] = map[string]any{
		"type":    "local",
		"command": cmd,
		"enabled": true,
	}
	doc["mcp"] = mcpMap
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

func mergeJSONMCPServer(path, name string, entry map[string]any) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("parse existing JSON %s: %w", path, err)
		}
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	servers[name] = entry
	doc["mcpServers"] = servers

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

func upsertCodexTOML(path, bin string, args []string) error {
	block := FormatCodexTOML(bin, args)
	existing := ""
	if raw, err := os.ReadFile(path); err == nil {
		existing = string(raw)
	}
	const header = "[mcp_servers.chartrun]"
	var updated string
	if idx := strings.Index(existing, header); idx >= 0 {
		rest := existing[idx+len(header):]
		endOffset := len(rest)
		if nextTbl := strings.Index(rest, "\n["); nextTbl >= 0 {
			endOffset = nextTbl + 1
		}
		updated = strings.TrimRight(existing[:idx], "\n")
		if updated != "" {
			updated += "\n\n"
		}
		updated += block
		tail := strings.TrimLeft(rest[endOffset:], "\n")
		if tail != "" {
			updated += "\n" + tail
		}
	} else {
		updated = strings.TrimRight(existing, "\n")
		if updated != "" {
			updated += "\n\n"
		}
		updated += block
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(updated), 0o644)
}

func removeJSONMCPKey(path, section, name string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return false, nil
	}
	doc := map[string]any{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return false, fmt.Errorf("parse JSON %s: %w", path, err)
	}
	servers, ok := doc[section].(map[string]any)
	if !ok || servers == nil {
		return false, nil
	}
	if _, exists := servers[name]; !exists {
		return false, nil
	}
	delete(servers, name)
	doc[section] = servers
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return false, err
	}
	return true, os.WriteFile(path, append(out, '\n'), 0o644)
}

func removeCodexTOML(path, header string) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, nil
	}
	existing := string(raw)
	idx := strings.Index(existing, header)
	if idx < 0 {
		return false, nil
	}
	rest := existing[idx+len(header):]
	endOffset := len(rest)
	if nextTbl := strings.Index(rest, "\n["); nextTbl >= 0 {
		endOffset = nextTbl + 1
	}
	head := strings.TrimRight(existing[:idx], "\n")
	tail := strings.TrimLeft(rest[endOffset:], "\n")
	var updated string
	switch {
	case head != "" && tail != "":
		updated = head + "\n\n" + tail
	case head != "":
		updated = head + "\n"
	default:
		updated = tail
	}
	return true, os.WriteFile(path, []byte(updated), 0o644)
}
