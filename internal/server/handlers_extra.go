package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/report"
	"github.com/pandanrain/chartrun/internal/scheduler"
	"github.com/pandanrain/chartrun/internal/workspace"
)

func (s *Server) piiRulesPath() string {
	dir := s.dataDir
	if strings.TrimSpace(dir) == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "pii_rules.json")
}

func (s *Server) handleGetMCPConfig(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	binPath := "chartrun"
	if exe, err := os.Executable(); err == nil {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			binPath = resolved
		} else {
			binPath = exe
		}
	}
	absWS := s.workspaceDir
	if absWS != "" {
		if a, err := filepath.Abs(absWS); err == nil {
			absWS = a
		}
	}
	absProjWS := s.projectWorkspaceDir(proj)
	if absProjWS != "" {
		if a, err := filepath.Abs(absProjWS); err == nil {
			absProjWS = a
		}
	}
	absDB := s.dbPath
	if absDB != "" {
		if a, err := filepath.Abs(absDB); err == nil {
			absDB = a
		}
	}
	pubURL := s.publicURL
	if pubURL == "" && r.Host != "" {
		pubURL = "http://" + r.Host
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project":               proj,
		"binary_path":           binPath,
		"db_path":               absDB,
		"workspace_dir":         absWS,
		"project_workspace_dir": absProjWS,
		"public_url":            pubURL,
	})
}

func (s *Server) handleTestDataSource(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	var body struct {
		ID      string              `json:"id"`
		Name    string              `json:"name"`
		Type    contract.SourceType `json:"type"`
		Config  map[string]any      `json:"config"`
		Secrets map[string]string   `json:"secrets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}

	var ds contract.DataSource
	secrets := map[string]string{}
	for k, v := range body.Secrets {
		if strings.TrimSpace(v) != "" {
			secrets[k] = v
		}
	}

	if strings.TrimSpace(body.Name) != "" && body.Type == "" {
		if s.store == nil {
			writeErr(w, http.StatusInternalServerError, "store not configured")
			return
		}
		found, err := s.store.DataSources().GetByName(r.Context(), proj, strings.TrimSpace(body.Name))
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":    false,
				"error": "datasource not found in project " + proj,
			})
			return
		}
		ds = found
		if ds.EncryptedSecrets != "" && s.cipher != nil {
			dec, err := s.cipher.DecryptMap(ds.EncryptedSecrets)
			if err != nil {
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":    false,
					"error": "decrypt secrets failed: " + err.Error(),
				})
				return
			}
			secrets = dec
		}
	} else {
		// When testing edits to an existing datasource, inherit saved secrets for any blank fields.
		if strings.TrimSpace(body.ID) != "" && s.store != nil && s.cipher != nil {
			if existing, err := s.store.DataSources().GetByID(r.Context(), strings.TrimSpace(body.ID)); err == nil &&
				contract.NormalizeProjectID(existing.ProjectID) == proj &&
				existing.EncryptedSecrets != "" {
				if dec, dErr := s.cipher.DecryptMap(existing.EncryptedSecrets); dErr == nil {
					for k, v := range dec {
						if _, overridden := secrets[k]; !overridden {
							secrets[k] = v
						}
					}
				}
			}
		}
		ds = contract.DataSource{
			ProjectID: proj,
			Name:      strings.TrimSpace(body.Name),
			Type:      body.Type,
			Config:    body.Config,
			Enabled:   true,
		}
		if ds.Name == "" {
			ds.Name = "connection_test"
		}
	}

	if ds.Type == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "datasource type is required"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	start := time.Now()

	switch ds.Type {
	case contract.SourceSQLite, contract.SourcePostgres, contract.SourceMySQL, contract.SourceClickHouse:
		if s.registry == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "extractor registry not configured"})
			return
		}
		ext, err := s.registry.Get(ds.Type)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		stream, err := ext.Extract(ctx, contract.ExtractRequest{
			DataSource:       ds,
			DecryptedSecrets: secrets,
			SandboxMode:      true,
			MaxRows:          1,
			Spec: contract.ExtractSpec{
				Name:      "connection_test",
				SourceRef: ds.Name,
				SQL:       "SELECT 1 AS ok",
			},
		})
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":         false,
				"latency_ms": time.Since(start).Milliseconds(),
				"error":      err.Error(),
			})
			return
		}
		defer stream.Close()
		_ = stream.Next()
		if err := stream.Err(); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":         false,
				"latency_ms": time.Since(start).Milliseconds(),
				"error":      err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"latency_ms": time.Since(start).Milliseconds(),
			"message":    "Connected (read-only SELECT 1 succeeded)",
		})

	case contract.SourceHTTP:
		rawURL, _ := ds.Config["base_url"].(string)
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "base_url is required"})
			return
		}
		if err := validateOutboundURL(rawURL); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if tok := strings.TrimSpace(secrets["token"]); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		client := s.httpClient
		if client == nil {
			client = &http.Client{Timeout: 8 * time.Second}
		}
		resp, err := client.Do(req)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":         false,
				"latency_ms": time.Since(start).Milliseconds(),
				"error":      err.Error(),
			})
			return
		}
		_ = resp.Body.Close()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         resp.StatusCode < 500,
			"latency_ms": time.Since(start).Milliseconds(),
			"message":    fmt.Sprintf("HTTP %d reachable", resp.StatusCode),
		})

	case contract.SourceCSV:
		p, _ := ds.Config["path"].(string)
		checkPath := strings.TrimSpace(p)
		if checkPath == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "path is required"})
			return
		}
		if !filepath.IsAbs(checkPath) && projDir != "" {
			checkPath = filepath.Join(projDir, checkPath)
		}
		if _, err := os.Stat(checkPath); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"latency_ms": time.Since(start).Milliseconds(),
			"message":    "CSV file readable",
		})

	case contract.SourceScript:
		dir, _ := ds.Config["dir"].(string)
		if strings.TrimSpace(dir) == "" {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":         true,
				"latency_ms": time.Since(start).Milliseconds(),
				"message":    "Script credentials ready (dir specified per pipeline)",
			})
			return
		}
		checkDir := dir
		if !filepath.IsAbs(checkDir) && projDir != "" {
			checkDir = filepath.Join(projDir, checkDir)
		}
		if _, err := os.Stat(filepath.Join(checkDir, "extractor.yaml")); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "extractor.yaml not found in " + checkDir})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"latency_ms": time.Since(start).Milliseconds(),
			"message":    "Script extractor.yaml verified",
		})

	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "unsupported datasource type: " + string(ds.Type)})
	}
}

func (s *Server) handleListReports(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	specs, err := report.LoadWorkspaceReports(s.projectWorkspaceDir(proj))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if u, ok := currentUser(r); ok && !hasWildcardReportScope(u, proj) {
		filtered := make([]report.ReportSpec, 0, len(specs))
		for _, sp := range specs {
			if userCanAccessReport(u, proj, sp.Name) {
				filtered = append(filtered, sp)
			}
		}
		specs = filtered
	}
	if specs == nil {
		specs = []report.ReportSpec{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": proj, "items": specs})
}

func (s *Server) handlePreviewReport(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	name := chi.URLParam(r, "name")
	if !s.checkReportAccess(w, r, proj, name) {
		return
	}
	specs, err := report.LoadWorkspaceReports(s.projectWorkspaceDir(proj))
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

	q := r.URL.Query()
	forceRerun := strings.EqualFold(q.Get("rerun"), "true") || q.Get("rerun") == "1"
	queryParams := map[string]any{}
	for k, vals := range q {
		if k == "rerun" || k == "project" || k == "format" || k == "render_token" || k == "share_token" || k == "locale" || k == "lang" || len(vals) == 0 || strings.TrimSpace(vals[0]) == "" {
			continue
		}
		queryParams[k] = vals[0]
	}

	outputs := make([]panelOutput, 0, len(found.Panels))
	for _, p := range found.Panels {
		mergedParams := map[string]any{}
		for k, v := range p.Params {
			mergedParams[k] = v
		}
		for k, v := range queryParams {
			mergedParams[k] = v
		}

		if !forceRerun && len(mergedParams) == 0 && s.store != nil {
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
		res, chartSpec, execErr := s.executePipeline(r, p.PipelineID, mergedParams, 0, "preview")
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
		"project": proj,
		"report":  found,
		"panels":  outputs,
	})
}

func isValidReportSlug(name string) bool {
	if name == "" || len(name) > 80 {
		return false
	}
	for _, ch := range name {
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		if !isLower && !isDigit && ch != '_' && ch != '-' {
			return false
		}
	}
	return true
}

func (s *Server) handleSaveReport(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	pathName := strings.TrimSpace(chi.URLParam(r, "name"))

	var body struct {
		Name                 string                 `json:"name"`
		Title                string                 `json:"title"`
		Schedule             *string                `json:"schedule"`
		Enabled              *bool                  `json:"enabled"`
		WebhookURL           *string                `json:"webhook_url"`
		Notify               *[]report.NotifyTarget `json:"notify"`
		ReadinessSensor      *report.SensorSpec     `json:"readiness_sensor"`
		ClearReadinessSensor bool                   `json:"clear_readiness_sensor"`
		Panels               []report.PanelSpec     `json:"panels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}

	name := strings.ToLower(strings.TrimSpace(body.Name))
	if pathName != "" {
		name = strings.ToLower(pathName)
	}
	if !isValidReportSlug(name) {
		writeErr(w, http.StatusBadRequest, "report name must use lowercase letters, digits, underscores, or hyphens")
		return
	}
	if !s.checkReportAccess(w, r, proj, name) {
		return
	}
	if len(body.Panels) == 0 {
		writeErr(w, http.StatusBadRequest, "at least one panel is required")
		return
	}

	cleanPanels := make([]report.PanelSpec, 0, len(body.Panels))
	for _, p := range body.Panels {
		pid := strings.TrimSpace(p.PipelineID)
		if pid == "" {
			continue
		}
		span := p.ColSpan
		if span <= 0 || span > 12 {
			span = 12
		}
		cleanPanels = append(cleanPanels, report.PanelSpec{
			PipelineID: pid,
			Title:      strings.TrimSpace(p.Title),
			ColSpan:    span,
			Params:     p.Params,
		})
	}
	if len(cleanPanels) == 0 {
		writeErr(w, http.StatusBadRequest, "at least one valid panel with pipeline_id is required")
		return
	}
	if u, ok := currentUser(r); ok && !hasWildcardReportScope(u, proj) {
		pipelineReports := projectPipelineReportMap(projDir)
		for _, p := range cleanPanels {
			if !userCanAccessPipelineWithMap(u, proj, p.PipelineID, pipelineReports) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error": "当前账号无权引用图表 " + p.PipelineID,
					"code":  "forbidden_pipeline",
				})
				return
			}
		}
	}

	// Preserve existing schedule, enabled, readiness_sensor, and notify entries when omitted.
	enabled := true
	schedule := ""
	var existingSensor *report.SensorSpec
	var existingNotify []report.NotifyTarget
	if existing, err := report.LoadWorkspaceReports(projDir); err == nil {
		for _, sp := range existing {
			if sp.Name == name {
				enabled = sp.Enabled
				schedule = sp.Schedule
				existingSensor = sp.ReadinessSensor
				existingNotify = sp.Notify
				break
			}
		}
	}
	if body.Schedule != nil {
		trimmed := strings.TrimSpace(*body.Schedule)
		if trimmed != "" {
			if _, err := scheduler.ParseCron(trimmed); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid cron schedule: "+err.Error())
				return
			}
		}
		schedule = trimmed
	}
	if body.Enabled != nil {
		enabled = *body.Enabled
	}

	sensor := existingSensor
	if body.ClearReadinessSensor {
		sensor = nil
	} else if body.ReadinessSensor != nil {
		srcRef := strings.TrimSpace(body.ReadinessSensor.SourceRef)
		sqlStr := strings.TrimSpace(body.ReadinessSensor.SQL)
		if srcRef == "" && sqlStr == "" {
			sensor = nil
		} else {
			if !s.allowFeature("readiness_sensor") {
				writeProRequired(w, "readiness_sensor", "Upstream readiness_sensor requires a Chartrun Pro license")
				return
			}
			if srcRef == "" || sqlStr == "" {
				writeErr(w, http.StatusBadRequest, "readiness_sensor requires both source_ref and sql")
				return
			}
			maxRetries := body.ReadinessSensor.MaxRetries
			if maxRetries <= 0 {
				maxRetries = 3
			}
			backoff := body.ReadinessSensor.InitialBackoffSec
			if backoff <= 0 {
				backoff = 30
			}
			sensor = &report.SensorSpec{
				SourceRef:         srcRef,
				SQL:               sqlStr,
				ExpectedMin:       body.ReadinessSensor.ExpectedMin,
				MaxRetries:        maxRetries,
				InitialBackoffSec: backoff,
			}
		}
	}

	notify := existingNotify
	if body.Notify != nil {
		cleaned := make([]report.NotifyTarget, 0, len(*body.Notify))
		for _, n := range *body.Notify {
			kind := strings.ToLower(strings.TrimSpace(n.Type))
			if kind == "" {
				kind = "webhook"
			}
			if (kind != "webhook" || n.AttachPNG || n.AttachPDF) && !s.allowFeature("media_push") {
				writeProRequired(w, "media_push", "Rich media / IM / Email push channels require a Chartrun Pro license")
				return
			}
			u := strings.TrimSpace(n.URL)
			ch := strings.TrimSpace(n.Channel)
			if kind == "email" {
				if ch == "" {
					writeErr(w, http.StatusBadRequest, "Email 推送目标需要填写收件人邮箱")
					return
				}
			} else {
				if u != "" && !isValidHTTPURL(u) {
					writeErr(w, http.StatusBadRequest, "推送 Webhook URL 需以 http:// 或 https:// 开头")
					return
				}
				if u == "" && !(kind == "slack" && ch != "") {
					continue
				}
			}
			cleaned = append(cleaned, report.NotifyTarget{
				Type:       kind,
				URL:        u,
				Channel:    ch,
				AttachPNG:  n.AttachPNG,
				AttachPDF:  n.AttachPDF,
				OnWarnOnly: n.OnWarnOnly,
			})
		}
		notify = cleaned
	} else if body.WebhookURL != nil {
		trimmedURL := strings.TrimSpace(*body.WebhookURL)
		if trimmedURL != "" && !isValidHTTPURL(trimmedURL) {
			writeErr(w, http.StatusBadRequest, "Webhook URL 需以 http:// 或 https:// 开头")
			return
		}
		filtered := make([]report.NotifyTarget, 0, len(existingNotify)+1)
		var prevWebhook *report.NotifyTarget
		for _, n := range existingNotify {
			k := strings.ToLower(strings.TrimSpace(n.Type))
			if k == "webhook" || k == "" {
				if prevWebhook == nil {
					cp := n
					prevWebhook = &cp
				}
				continue
			}
			filtered = append(filtered, n)
		}
		if trimmedURL != "" {
			tgt := report.NotifyTarget{Type: "webhook", URL: trimmedURL}
			if prevWebhook != nil {
				tgt.OnWarnOnly = prevWebhook.OnWarnOnly
				tgt.AttachPNG = prevWebhook.AttachPNG
				tgt.AttachPDF = prevWebhook.AttachPDF
			}
			filtered = append(filtered, tgt)
		}
		notify = filtered
	}

	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = name
	}

	spec := report.ReportSpec{
		Name:            name,
		Title:           title,
		Schedule:        schedule,
		Enabled:         enabled,
		ReadinessSensor: sensor,
		Panels:          cleanPanels,
		Notify:          notify,
	}
	if err := report.SaveWorkspaceReport(projDir, spec); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyScheduleChange()
	s.recordAudit(r, proj, "report.save", "report", spec.Name, "Saved report "+spec.Title)
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}
	writeJSON(w, status, spec)
}

func (s *Server) handleDeleteReport(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	name := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "name")))
	if !isValidReportSlug(name) {
		writeErr(w, http.StatusBadRequest, "invalid report name")
		return
	}
	if !s.checkReportAccess(w, r, proj, name) {
		return
	}
	if err := report.DeleteWorkspaceReport(projDir, name); err != nil {
		if os.IsNotExist(err) {
			writeErr(w, http.StatusNotFound, "report not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notifyScheduleChange()
	s.recordAudit(r, proj, "report.delete", "report", name, "Deleted report "+name)
	w.WriteHeader(http.StatusNoContent)
}

func normalizeRenderLocale(raw string) string {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case norm == "":
		return ""
	case norm == "zh" || strings.HasPrefix(norm, "zh-") || strings.HasPrefix(norm, "zh_"):
		return "zh-CN"
	case norm == "en" || strings.HasPrefix(norm, "en-") || strings.HasPrefix(norm, "en_"):
		return "en"
	default:
		return ""
	}
}

func resolveRenderLocale(r *http.Request) string {
	q := r.URL.Query()
	if loc := normalizeRenderLocale(q.Get("locale")); loc != "" {
		return loc
	}
	if loc := normalizeRenderLocale(q.Get("lang")); loc != "" {
		return loc
	}
	accept := strings.ToLower(r.Header.Get("Accept-Language"))
	for _, part := range strings.Split(accept, ",") {
		tag := strings.TrimSpace(strings.Split(part, ";")[0])
		if loc := normalizeRenderLocale(tag); loc != "" {
			return loc
		}
	}
	return ""
}

func (s *Server) handleRenderReport(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("media_push") {
		writeProRequired(w, "media_push", "Headless PNG/PDF export requires a Chartrun Pro license")
		return
	}
	proj := s.projectID(r)
	name := chi.URLParam(r, "name")
	if !workspace.IsValidSlug(name) {
		writeErr(w, http.StatusBadRequest, "invalid report name")
		return
	}
	if !s.checkReportAccess(w, r, proj, name) {
		return
	}
	q := r.URL.Query()
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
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
	params := url.Values{}
	params.Set("project", proj)
	params.Set("report", name)
	params.Set("expand_tabs", "1")
	if s.renderToken != "" {
		params.Set("render_token", s.renderToken)
	}
	if loc := resolveRenderLocale(r); loc != "" {
		params.Set("locale", loc)
	}
	if sd := strings.TrimSpace(q.Get("start_date")); sd != "" {
		params.Set("start_date", sd)
	}
	if ed := strings.TrimSpace(q.Get("end_date")); ed != "" {
		params.Set("end_date", ed)
	}
	frameURL := fmt.Sprintf("%s/_internal/render-frame?%s", strings.TrimRight(base, "/"), params.Encode())

	switch format {
	case "pdf":
		pdfBytes, err := s.renderer.RenderPDF(r.Context(), frameURL)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, name))
		_, _ = w.Write(pdfBytes)
	default:
		pngBytes, err := s.renderer.RenderPNG(r.Context(), frameURL, 1280, 960)
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.png"`, name))
		_, _ = w.Write(pngBytes)
	}
}

func (s *Server) handleUpdateReportConfig(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	name := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "name")))
	if !isValidReportSlug(name) {
		writeErr(w, http.StatusBadRequest, "invalid report name")
		return
	}
	if !s.checkReportAccess(w, r, proj, name) {
		return
	}
	var body struct {
		Enabled  *bool   `json:"enabled"`
		Schedule *string `json:"schedule"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if body.Schedule != nil {
		trimmed := strings.TrimSpace(*body.Schedule)
		if trimmed != "" {
			if _, err := scheduler.ParseCron(trimmed); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid cron schedule: "+err.Error())
				return
			}
		}
	}

	specs, err := report.LoadWorkspaceReports(projDir)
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
		if err := report.SaveWorkspaceReport(projDir, sp); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.notifyScheduleChange()
		s.recordAudit(r, proj, "report.update_config", "report", sp.Name, "Updated report schedule/enabled config")
		writeJSON(w, http.StatusOK, sp)
		return
	}
	writeErr(w, http.StatusNotFound, "report not found")
}

func (s *Server) handleGetDefaultSchedule(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, scheduler.LoadDefaultSchedule(s.dataDir))
}

func (s *Server) handleUpdateDefaultSchedule(w http.ResponseWriter, r *http.Request) {
	var cfg scheduler.DefaultScheduleConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cfg.Schedule = strings.TrimSpace(cfg.Schedule)
	if cfg.Enabled && cfg.Schedule == "" {
		writeErr(w, http.StatusBadRequest, "cron expression is required when global default schedule is enabled")
		return
	}
	if err := scheduler.SaveDefaultSchedule(s.dataDir, cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid cron schedule: "+err.Error())
		return
	}
	s.notifyScheduleChange()
	writeJSON(w, http.StatusOK, cfg)
}

// loadRawPipelineManifest parses manifest.yaml directly without inlining external sql_file contents
// or rewriting relative script/csv paths, so metadata updates (title/schedule) never clobber sql_file references.
func loadRawPipelineManifest(manifestPath string) (contract.PipelineManifest, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return contract.PipelineManifest{}, err
	}
	var m contract.PipelineManifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return contract.PipelineManifest{}, err
	}
	return m, nil
}

func (s *Server) handleUpdatePipelineSchedule(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	var body struct {
		Enabled    *bool   `json:"enabled"`
		Schedule   *string `json:"schedule"`
		WebhookURL *string `json:"webhook_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}

	pipelineDir, err := workspace.SafeJoin(projDir, "pipelines", pid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	manifestPath := filepath.Join(pipelineDir, "manifest.yaml")
	m, err := loadRawPipelineManifest(manifestPath)
	if err != nil {
		writeErr(w, http.StatusNotFound, "pipeline manifest not found: "+err.Error())
		return
	}
	if body.Enabled != nil {
		m.Enabled = body.Enabled
	}
	if body.Schedule != nil {
		trimmed := strings.TrimSpace(*body.Schedule)
		if trimmed != "" {
			if _, err := scheduler.ParseCron(trimmed); err != nil {
				writeErr(w, http.StatusBadRequest, "invalid cron schedule: "+err.Error())
				return
			}
		}
		m.Schedule = trimmed
	}
	if body.WebhookURL != nil {
		trimmedURL := strings.TrimSpace(*body.WebhookURL)
		if trimmedURL != "" && !isValidHTTPURL(trimmedURL) {
			writeErr(w, http.StatusBadRequest, "Webhook URL 需以 http:// 或 https:// 开头")
			return
		}
		m.WebhookURL = trimmedURL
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
	s.notifyScheduleChange()
	eff, src, _ := scheduler.ResolvePipelineSchedule(m.Schedule, m.Enabled, scheduler.LoadDefaultSchedule(s.dataDir))
	writeJSON(w, http.StatusOK, map[string]any{
		"project_id":         proj,
		"id":                 pid,
		"enabled":            m.Enabled == nil || *m.Enabled,
		"schedule":           m.Schedule,
		"effective_schedule": eff,
		"schedule_source":    src,
		"webhook_url":        m.WebhookURL,
	})
}

// overlayWorkspaceChartColumns merges display metadata (titles and column labels/rules)
// from workspace chart.json onto a deployed bundle's chart spec so inline edits take effect
// immediately without mutating immutable deployed pipeline versions.
func overlayWorkspaceChartColumns(projDir, pid string, base map[string]any) map[string]any {
	if !workspace.IsValidSlug(pid) {
		return base
	}
	chartPath, err := workspace.SafeJoin(projDir, "pipelines", pid, "chart.json")
	if err != nil {
		return base
	}
	raw, err := os.ReadFile(chartPath)
	if err != nil {
		return base
	}
	var wsChart map[string]any
	if err := json.Unmarshal(raw, &wsChart); err != nil {
		return base
	}
	wsCols, hasCols := wsChart["columns"].(map[string]any)
	hasTitle := false
	for _, key := range []string{"title", "title_zh", "title_en"} {
		if s, ok := wsChart[key].(string); ok && strings.TrimSpace(s) != "" {
			hasTitle = true
			break
		}
	}
	if (!hasCols || len(wsCols) == 0) && !hasTitle {
		return base
	}
	merged := map[string]any{}
	for k, v := range base {
		merged[k] = v
	}
	for _, key := range []string{"title", "title_zh", "title_en"} {
		if s, ok := wsChart[key].(string); ok && strings.TrimSpace(s) != "" {
			merged[key] = strings.TrimSpace(s)
		}
	}
	if hasCols && len(wsCols) > 0 {
		cols := map[string]any{}
		if existing, ok := merged["columns"].(map[string]any); ok {
			for k, v := range existing {
				cols[k] = v
			}
		}
		for k, v := range wsCols {
			cols[k] = v
		}
		merged["columns"] = cols
	}
	return merged
}

func (s *Server) handleUpdatePipelineColumnMeta(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	var body struct {
		Field       string `json:"field"`
		Locale      string `json:"locale"`
		Label       string `json:"label"`
		Description string `json:"description"`
		Formula     string `json:"formula"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	field := strings.TrimSpace(body.Field)
	if field == "" {
		writeErr(w, http.StatusBadRequest, "field is required")
		return
	}

	pipelineDir, err := workspace.SafeJoin(projDir, "pipelines", pid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if info, err := os.Stat(pipelineDir); err != nil || !info.IsDir() {
		writeErr(w, http.StatusNotFound, "pipeline directory not found in workspace")
		return
	}

	chartPath := filepath.Join(pipelineDir, "chart.json")
	chart := map[string]any{}
	if raw, err := os.ReadFile(chartPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &chart); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid existing chart.json: "+err.Error())
			return
		}
	}

	cols, ok := chart["columns"].(map[string]any)
	if !ok || cols == nil {
		cols = map[string]any{}
	}
	entry, ok := cols[field].(map[string]any)
	if !ok || entry == nil {
		entry = map[string]any{}
	}

	isEn := strings.EqualFold(strings.TrimSpace(body.Locale), "en")
	labelKey := "label_zh"
	descKey := "description_zh"
	if isEn {
		labelKey = "label_en"
		descKey = "description_en"
	}

	if v := strings.TrimSpace(body.Label); v != "" {
		entry[labelKey] = v
	} else {
		delete(entry, labelKey)
	}
	if v := strings.TrimSpace(body.Description); v != "" {
		entry[descKey] = v
	} else {
		delete(entry, descKey)
	}
	if v := strings.TrimSpace(body.Formula); v != "" {
		entry["formula"] = v
	} else {
		delete(entry, "formula")
	}

	if len(entry) == 0 {
		delete(cols, field)
	} else {
		cols[field] = entry
	}
	if len(cols) == 0 {
		delete(chart, "columns")
	} else {
		chart["columns"] = cols
	}

	out, err := json.MarshalIndent(chart, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(chartPath, append(out, '\n'), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Return the full effective chart spec (with active deployed series/xAxis preserved).
	effectiveChart := chart
	if _, resolvedChart, _, err := s.resolveBundle(r, pid, 0); err == nil && resolvedChart != nil {
		effectiveChart = resolvedChart
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project_id":  proj,
		"pipeline_id": pid,
		"field":       field,
		"chart":       effectiveChart,
	})
}

func (s *Server) handleUpdatePipelineTitle(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	projDir := s.projectWorkspaceDir(proj)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	var body struct {
		Title  string `json:"title"`
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	if len([]rune(title)) > 120 {
		writeErr(w, http.StatusBadRequest, "title must be 120 characters or fewer")
		return
	}

	pipelineDir, err := workspace.SafeJoin(projDir, "pipelines", pid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if info, err := os.Stat(pipelineDir); err != nil || !info.IsDir() {
		writeErr(w, http.StatusNotFound, "pipeline directory not found in workspace")
		return
	}

	isEn := strings.EqualFold(strings.TrimSpace(body.Locale), "en")

	// 1. Update workspace chart.json
	chartPath := filepath.Join(pipelineDir, "chart.json")
	chart := map[string]any{}
	if raw, err := os.ReadFile(chartPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &chart); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid existing chart.json: "+err.Error())
			return
		}
	}
	if isEn {
		chart["title_en"] = title
		if existingTitle, _ := chart["title"].(string); strings.TrimSpace(existingTitle) == "" || !hasCJK(existingTitle) {
			chart["title"] = title
		}
	} else {
		chart["title_zh"] = title
		chart["title"] = title
	}
	out, err := json.MarshalIndent(chart, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(chartPath, append(out, '\n'), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// 2. Sync manifest.yaml title fields without inlining external sql_file contents
	manifestPath := filepath.Join(pipelineDir, "manifest.yaml")
	if m, mErr := loadRawPipelineManifest(manifestPath); mErr == nil {
		if isEn {
			m.TitleEN = title
			if strings.TrimSpace(m.Title) == "" || !hasCJK(m.Title) {
				m.Title = title
			}
		} else {
			m.TitleZH = title
			m.Title = title
		}
		if rawYAML, yErr := yaml.Marshal(m); yErr == nil {
			_ = os.WriteFile(manifestPath, rawYAML, 0o644)
		}
	}

	effectiveChart := chart
	if _, resolvedChart, _, err := s.resolveBundle(r, pid, 0); err == nil && resolvedChart != nil {
		effectiveChart = resolvedChart
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project_id":  proj,
		"pipeline_id": pid,
		"title":       title,
		"chart":       effectiveChart,
	})
}

func (s *Server) handleRenderPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("media_push") {
		writeProRequired(w, "media_push", "Headless PNG/PDF export requires a Chartrun Pro license")
		return
	}
	proj := s.projectID(r)
	pid := chi.URLParam(r, "id")
	if !workspace.IsValidSlug(pid) {
		writeErr(w, http.StatusBadRequest, "invalid pipeline id")
		return
	}
	if !s.checkPipelineAccess(w, r, proj, pid) {
		return
	}
	q := r.URL.Query()
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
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
	params := url.Values{}
	params.Set("project", proj)
	params.Set("pipeline", pid)
	params.Set("expand_tabs", "1")
	if s.renderToken != "" {
		params.Set("render_token", s.renderToken)
	}
	if loc := resolveRenderLocale(r); loc != "" {
		params.Set("locale", loc)
	}
	if runID := strings.TrimSpace(q.Get("run_id")); runID != "" {
		params.Set("run_id", runID)
	}
	if sd := strings.TrimSpace(q.Get("start_date")); sd != "" {
		params.Set("start_date", sd)
	}
	if ed := strings.TrimSpace(q.Get("end_date")); ed != "" {
		params.Set("end_date", ed)
	}
	frameURL := fmt.Sprintf("%s/_internal/render-frame?%s", strings.TrimRight(base, "/"), params.Encode())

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
		p := s.piiRulesPath()
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, raw, 0o644)
	}
	s.recordAudit(r, "", "pii.update", "settings", "pii", "Updated PII redaction rules (mode="+string(saved.Mode)+")")
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) loadPersistedPIIRules() {
	raw, err := os.ReadFile(s.piiRulesPath())
	if err != nil {
		return
	}
	var cfg pii.RuleConfig
	if err := json.Unmarshal(raw, &cfg); err == nil {
		s.redactor.UpdateConfig(cfg)
	}
}
