package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"

	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/report"
)

const piiRulesFile = ".chartrun/pii_rules.json"

func (s *Server) handleListReports(w http.ResponseWriter, _ *http.Request) {
	specs, err := report.LoadWorkspaceReports(s.workspaceDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if specs == nil {
		specs = []report.ReportSpec{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": specs})
}

func (s *Server) handlePreviewReport(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	specs, err := report.LoadWorkspaceReports(s.workspaceDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var found *report.ReportSpec
	for i := range specs {
		if specs[i].Name == name {
			found = &specs[i]
			break
		}
	}
	if found == nil {
		writeErr(w, http.StatusNotFound, "report not found")
		return
	}

	type panelOutput struct {
		Panel        report.PanelSpec `json:"panel"`
		Result       any              `json:"result,omitempty"`
		Chart        map[string]any   `json:"chart,omitempty"`
		FromSnapshot bool             `json:"from_snapshot"`
		Error        string           `json:"error,omitempty"`
	}

	outputs := make([]panelOutput, 0, len(found.Panels))
	for _, p := range found.Panels {
		if len(p.Params) == 0 && s.store != nil {
			if snapRes, chartSpec, ok := s.tryReadSnapshot(r, p.PipelineID, ""); ok {
				outputs = append(outputs, panelOutput{
					Panel:        p,
					Result:       snapRes,
					Chart:        chartSpec,
					FromSnapshot: true,
				})
				continue
			}
		}
		res, chartSpec, execErr := s.executePipeline(r, p.PipelineID, p.Params, 0, "preview")
		if execErr != nil {
			outputs = append(outputs, panelOutput{Panel: p, Error: execErr.Error()})
			continue
		}
		outputs = append(outputs, panelOutput{
			Panel:        p,
			Result:       res,
			Chart:        chartSpec,
			FromSnapshot: false,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"report": found,
		"panels": outputs,
	})
}

func (s *Server) handleUpdateReportConfig(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var body struct {
		Enabled  *bool   `json:"enabled"`
		Schedule *string `json:"schedule"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}

	specs, err := report.LoadWorkspaceReports(s.workspaceDir)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, sp := range specs {
		if sp.Name != name {
			continue
		}
		if body.Enabled != nil {
			sp.Enabled = *body.Enabled
		}
		if body.Schedule != nil {
			sp.Schedule = strings.TrimSpace(*body.Schedule)
		}
		if err := report.SaveWorkspaceReport(s.workspaceDir, sp); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, sp)
		return
	}
	writeErr(w, http.StatusNotFound, "report not found")
}

func (s *Server) handleUpdatePipelineSchedule(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	var body struct {
		Enabled    *bool   `json:"enabled"`
		Schedule   *string `json:"schedule"`
		WebhookURL *string `json:"webhook_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}

	manifestPath := filepath.Join(s.workspaceDir, "pipelines", pid, "manifest.yaml")
	m, err := engine.LoadPipelineManifest(filepath.Join(s.workspaceDir, "pipelines", pid))
	if err != nil {
		writeErr(w, http.StatusNotFound, "pipeline manifest not found: "+err.Error())
		return
	}
	if body.Enabled != nil {
		m.Enabled = body.Enabled
	}
	if body.Schedule != nil {
		m.Schedule = strings.TrimSpace(*body.Schedule)
	}
	if body.WebhookURL != nil {
		m.WebhookURL = strings.TrimSpace(*body.WebhookURL)
	}
	raw, err := yaml.Marshal(m)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          pid,
		"enabled":     m.Enabled == nil || *m.Enabled,
		"schedule":    m.Schedule,
		"webhook_url": m.WebhookURL,
	})
}

func (s *Server) handleRenderPipeline(w http.ResponseWriter, r *http.Request) {
	pid := chi.URLParam(r, "id")
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "png"
	}
	if s.renderer == nil {
		writeErr(w, http.StatusServiceUnavailable, "headless Chromium renderer not configured")
		return
	}
	base := s.publicURL
	if base == "" {
		base = "http://" + r.Host
	}
	frameURL := fmt.Sprintf("%s/_internal/render-frame?pipeline=%s", strings.TrimRight(base, "/"), pid)

	switch format {
	case "pdf":
		pdfBytes, err := s.renderer.RenderPDF(r.Context(), frameURL)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, pid))
		_, _ = w.Write(pdfBytes)
	default:
		pngBytes, err := s.renderer.RenderPNG(r.Context(), frameURL, 1200, 675)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.png"`, pid))
		_, _ = w.Write(pngBytes)
	}
}

func (s *Server) handleGetPIIRules(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.redactor.SnapshotConfig())
}

func (s *Server) handleUpdatePIIRules(w http.ResponseWriter, r *http.Request) {
	var cfg pii.RuleConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	s.redactor.UpdateConfig(cfg)
	saved := s.redactor.SnapshotConfig()
	if raw, err := json.MarshalIndent(saved, "", "  "); err == nil {
		_ = os.MkdirAll(filepath.Dir(piiRulesFile), 0o755)
		_ = os.WriteFile(piiRulesFile, raw, 0o644)
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) loadPersistedPIIRules() {
	raw, err := os.ReadFile(piiRulesFile)
	if err != nil {
		return
	}
	var cfg pii.RuleConfig
	if err := json.Unmarshal(raw, &cfg); err == nil {
		s.redactor.UpdateConfig(cfg)
	}
}
