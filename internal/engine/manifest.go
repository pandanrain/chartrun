package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/pandanrain/chartrun/internal/contract"
)

// CrossSourceMaps represents workspace/context/cross_source_maps.yaml.
type CrossSourceMaps struct {
	Version    int                          `yaml:"version"`
	Dimensions map[string]map[string]string `yaml:"dimensions"`
}

// PipelineBundle is a self-contained, immutable snapshot stored in pipeline_versions.manifest_yaml
// so deployed versions and rollbacks execute identically without depending on local workspace files.
type PipelineBundle struct {
	Manifest contract.PipelineManifest `json:"manifest" yaml:"manifest"`
	Chart    map[string]any            `json:"chart,omitempty" yaml:"chart,omitempty"`
}

// LoadPipelineBundle loads a pipeline directory, inlining all referenced SQL files and chart.json.
func LoadPipelineBundle(pipelineDir string) (PipelineBundle, error) {
	manifest, err := LoadPipelineManifest(pipelineDir)
	if err != nil {
		return PipelineBundle{}, err
	}
	var chart map[string]any
	chartName := manifest.ChartFile
	if chartName == "" {
		chartName = "chart.json"
	}
	chartPath := chartName
	if !filepath.IsAbs(chartPath) {
		chartPath = filepath.Join(pipelineDir, chartName)
	}
	if b, err := os.ReadFile(chartPath); err == nil {
		_ = json.Unmarshal(b, &chart)
	}
	return PipelineBundle{Manifest: manifest, Chart: chart}, nil
}

// MarshalBundle serializes a PipelineBundle into YAML for immutable version storage.
func MarshalBundle(b PipelineBundle) (string, error) {
	raw, err := yaml.Marshal(b)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// BundleLogicChecksum computes a deterministic 16-hex-char checksum over the pipeline's
// execution and chart-structure logic only. Pure display/ops metadata (titles, descriptions,
// column labels/docs, and schedule/webhook settings) are excluded so renaming a chart,
// editing column descriptions, or tweaking a cron schedule does not trigger a new version.
func BundleLogicChecksum(b PipelineBundle) (string, error) {
	norm := PipelineBundle{Manifest: b.Manifest}
	norm.Manifest.Title = ""
	norm.Manifest.TitleZH = ""
	norm.Manifest.TitleEN = ""
	norm.Manifest.Description = ""
	norm.Manifest.Schedule = ""
	norm.Manifest.Enabled = nil
	norm.Manifest.WebhookURL = ""
	norm.Manifest.BaseDir = ""

	if len(b.Chart) > 0 {
		cleanChart := make(map[string]any, len(b.Chart))
		for k, v := range b.Chart {
			switch k {
			case "title", "title_zh", "title_en", "subtitle", "description", "columns":
				continue
			default:
				cleanChart[k] = v
			}
		}
		if len(cleanChart) > 0 {
			norm.Chart = cleanChart
		}
	}

	raw, err := yaml.Marshal(norm)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8]), nil
}

// UnmarshalBundle parses either a PipelineBundle YAML or a raw PipelineManifest YAML.
func UnmarshalBundle(raw string) (PipelineBundle, error) {
	var bundle PipelineBundle
	if err := yaml.Unmarshal([]byte(raw), &bundle); err == nil && len(bundle.Manifest.Extracts) > 0 {
		return bundle, nil
	}
	var manifest contract.PipelineManifest
	if err := yaml.Unmarshal([]byte(raw), &manifest); err != nil {
		return PipelineBundle{}, fmt.Errorf("parse deployed manifest: %w", err)
	}
	return PipelineBundle{Manifest: manifest}, nil
}

// LoadPipelineManifest parses pipelines/<name>/manifest.yaml and resolves relative SQL files.
func LoadPipelineManifest(pipelineDir string) (contract.PipelineManifest, error) {
	manifestPath := filepath.Join(pipelineDir, "manifest.yaml")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return contract.PipelineManifest{}, fmt.Errorf("read manifest %q: %w", manifestPath, err)
	}

	var m contract.PipelineManifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return contract.PipelineManifest{}, fmt.Errorf("parse manifest %q: %w", manifestPath, err)
	}
	if strings.TrimSpace(m.Name) == "" {
		m.Name = filepath.Base(pipelineDir)
	}
	m.BaseDir = pipelineDir

	for i := range m.Extracts {
		ext := &m.Extracts[i]
		if ext.SQL == "" && ext.SQLFile != "" {
			sqlPath := ext.SQLFile
			if !filepath.IsAbs(sqlPath) {
				sqlPath = filepath.Join(pipelineDir, sqlPath)
			}
			b, err := os.ReadFile(sqlPath)
			if err != nil {
				return contract.PipelineManifest{}, fmt.Errorf("read extract[%d] sql_file %q: %w", i, sqlPath, err)
			}
			ext.SQL = string(b)
		}
		if ext.Script != nil && ext.Script.Dir != "" && !filepath.IsAbs(ext.Script.Dir) {
			ext.Script.Dir = filepath.Clean(filepath.Join(pipelineDir, ext.Script.Dir))
		}
		if ext.CSV != nil && ext.CSV.Path != "" && !filepath.IsAbs(ext.CSV.Path) {
			ext.CSV.Path = filepath.Clean(filepath.Join(pipelineDir, ext.CSV.Path))
		}
	}

	if m.Transform.SQL == "" && m.Transform.SQLFile != "" {
		sqlPath := m.Transform.SQLFile
		if !filepath.IsAbs(sqlPath) {
			sqlPath = filepath.Join(pipelineDir, sqlPath)
		}
		b, err := os.ReadFile(sqlPath)
		if err != nil {
			return contract.PipelineManifest{}, fmt.Errorf("read transform sql_file %q: %w", sqlPath, err)
		}
		m.Transform.SQL = string(b)
	}

	return m, nil
}

// LoadCrossSourceMaps parses context/cross_source_maps.yaml if present.
func LoadCrossSourceMaps(workspaceDir string) (CrossSourceMaps, error) {
	path := filepath.Join(workspaceDir, "context", "cross_source_maps.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return CrossSourceMaps{}, nil
		}
		return CrossSourceMaps{}, err
	}
	var maps CrossSourceMaps
	if err := yaml.Unmarshal(raw, &maps); err != nil {
		return CrossSourceMaps{}, fmt.Errorf("parse %q: %w", path, err)
	}
	return maps, nil
}
