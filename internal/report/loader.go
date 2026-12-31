package report

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// LoadWorkspaceReports reads all reports/*.yaml definitions from workspaceDir.
func LoadWorkspaceReports(workspaceDir string) ([]ReportSpec, error) {
	if strings.TrimSpace(workspaceDir) == "" {
		return nil, nil
	}
	dir := filepath.Join(workspaceDir, "reports")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var specs []ReportSpec
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var spec ReportSpec
		if err := yaml.Unmarshal(raw, &spec); err != nil {
			continue
		}
		if spec.Name == "" {
			spec.Name = strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".yml")
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

// SaveWorkspaceReport writes an updated ReportSpec back to workspaceDir/reports/<name>.yaml.
func SaveWorkspaceReport(workspaceDir string, spec ReportSpec) error {
	if strings.TrimSpace(workspaceDir) == "" || strings.TrimSpace(spec.Name) == "" {
		return fmt.Errorf("workspaceDir and report name are required")
	}
	dir := filepath.Join(workspaceDir, "reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := yaml.Marshal(spec)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, spec.Name+".yaml")
	return os.WriteFile(target, raw, 0o644)
}

// DeleteWorkspaceReport removes workspaceDir/reports/<name>.yaml (or .yml).
func DeleteWorkspaceReport(workspaceDir, name string) error {
	if strings.TrimSpace(workspaceDir) == "" || strings.TrimSpace(name) == "" {
		return fmt.Errorf("workspaceDir and report name are required")
	}
	dir := filepath.Join(workspaceDir, "reports")
	removed := false
	for _, ext := range []string{".yaml", ".yml"} {
		p := filepath.Join(dir, name+ext)
		if err := os.Remove(p); err == nil {
			removed = true
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if !removed {
		return os.ErrNotExist
	}
	return nil
}
