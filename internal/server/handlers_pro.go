package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/pandanrain/chartrun/ee/byok"
	"github.com/pandanrain/chartrun/ee/draft"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/notifier"
	"github.com/pandanrain/chartrun/internal/renderer"
	"github.com/pandanrain/chartrun/internal/report"
)

// MediaPushConfig holds decrypted Pro media-push credentials (SMTP, Feishu App, Slack Bot).
type MediaPushConfig struct {
	SMTPHost        string
	SMTPPort        string
	SMTPUser        string
	SMTPPass        string
	SMTPFrom        string
	FeishuAppID     string
	FeishuAppSecret string
	SlackBotToken   string
}

// PersistedMediaPushConfig stores non-secret fields and AES-GCM encrypted secrets under <dataDir>/media_push.json.
type PersistedMediaPushConfig struct {
	SMTPHost         string `json:"smtp_host,omitempty"`
	SMTPPort         string `json:"smtp_port,omitempty"`
	SMTPUser         string `json:"smtp_user,omitempty"`
	SMTPFrom         string `json:"smtp_from,omitempty"`
	FeishuAppID      string `json:"feishu_app_id,omitempty"`
	EncryptedSecrets string `json:"encrypted_secrets,omitempty"`
}

func mediaPushConfigPath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "media_push.json")
}

// LoadMediaPushConfig loads Pro media-push credentials from <dataDir>/media_push.json
// and falls back to CHARTRUN_SMTP_* / CHARTRUN_FEISHU_* / CHARTRUN_SLACK_BOT_TOKEN env vars.
func LoadMediaPushConfig(dataDir string, cipher contract.SecretCipher) MediaPushConfig {
	cfg := MediaPushConfig{}
	if strings.TrimSpace(dataDir) != "" {
		if raw, err := os.ReadFile(mediaPushConfigPath(dataDir)); err == nil {
			var p PersistedMediaPushConfig
			if json.Unmarshal(raw, &p) == nil {
				cfg.SMTPHost = strings.TrimSpace(p.SMTPHost)
				cfg.SMTPPort = strings.TrimSpace(p.SMTPPort)
				cfg.SMTPUser = strings.TrimSpace(p.SMTPUser)
				cfg.SMTPFrom = strings.TrimSpace(p.SMTPFrom)
				cfg.FeishuAppID = strings.TrimSpace(p.FeishuAppID)
				if p.EncryptedSecrets != "" && cipher != nil {
					if dec, dErr := cipher.DecryptMap(p.EncryptedSecrets); dErr == nil {
						cfg.SMTPPass = strings.TrimSpace(dec["smtp_pass"])
						cfg.FeishuAppSecret = strings.TrimSpace(dec["feishu_app_secret"])
						cfg.SlackBotToken = strings.TrimSpace(dec["slack_bot_token"])
					}
				}
			}
		}
	}
	if cfg.SMTPHost == "" {
		cfg.SMTPHost = strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_HOST"))
	}
	if cfg.SMTPPort == "" {
		cfg.SMTPPort = strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_PORT"))
	}
	if cfg.SMTPPort == "" {
		cfg.SMTPPort = "587"
	}
	if cfg.SMTPUser == "" {
		cfg.SMTPUser = strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_USER"))
	}
	if cfg.SMTPPass == "" {
		cfg.SMTPPass = strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_PASS"))
	}
	if cfg.SMTPFrom == "" {
		cfg.SMTPFrom = strings.TrimSpace(os.Getenv("CHARTRUN_SMTP_FROM"))
	}
	if cfg.SMTPFrom == "" {
		cfg.SMTPFrom = cfg.SMTPUser
	}
	if cfg.FeishuAppID == "" {
		cfg.FeishuAppID = strings.TrimSpace(os.Getenv("CHARTRUN_FEISHU_APP_ID"))
	}
	if cfg.FeishuAppSecret == "" {
		cfg.FeishuAppSecret = strings.TrimSpace(os.Getenv("CHARTRUN_FEISHU_APP_SECRET"))
	}
	if cfg.SlackBotToken == "" {
		cfg.SlackBotToken = strings.TrimSpace(os.Getenv("CHARTRUN_SLACK_BOT_TOKEN"))
	}
	return cfg
}

func (s *Server) chromiumAvailable() bool {
	if s.renderer == nil {
		return false
	}
	if cp, ok := s.renderer.(*renderer.ChromiumPool); ok {
		return cp.Available()
	}
	return true
}

func (s *Server) handleGetMediaPushConfig(w http.ResponseWriter, _ *http.Request) {
	cfg := LoadMediaPushConfig(s.dataDir, s.cipher)
	writeJSON(w, http.StatusOK, map[string]any{
		"smtp_host":             cfg.SMTPHost,
		"smtp_port":             cfg.SMTPPort,
		"smtp_user":             cfg.SMTPUser,
		"smtp_from":             cfg.SMTPFrom,
		"has_smtp_pass":         cfg.SMTPPass != "",
		"feishu_app_id":         cfg.FeishuAppID,
		"has_feishu_app_secret": cfg.FeishuAppSecret != "",
		"has_slack_bot_token":   cfg.SlackBotToken != "",
		"chromium_available":    s.chromiumAvailable(),
		"pro_unlocked":          s.allowFeature("media_push"),
	})
}

func (s *Server) handleUpdateMediaPushConfig(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("media_push") {
		writeProRequired(w, "media_push", "Rich media push credentials require a Chartrun Pro license")
		return
	}
	var body struct {
		SMTPHost        string `json:"smtp_host"`
		SMTPPort        string `json:"smtp_port"`
		SMTPUser        string `json:"smtp_user"`
		SMTPPass        string `json:"smtp_pass"`
		SMTPFrom        string `json:"smtp_from"`
		FeishuAppID     string `json:"feishu_app_id"`
		FeishuAppSecret string `json:"feishu_app_secret"`
		SlackBotToken   string `json:"slack_bot_token"`
		ClearAll        bool   `json:"clear_all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}

	var persisted PersistedMediaPushConfig
	p := mediaPushConfigPath(s.dataDir)
	if raw, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(raw, &persisted)
	}

	if body.ClearAll {
		persisted = PersistedMediaPushConfig{}
	} else {
		persisted.SMTPHost = strings.TrimSpace(body.SMTPHost)
		persisted.SMTPPort = strings.TrimSpace(body.SMTPPort)
		if persisted.SMTPPort == "" {
			persisted.SMTPPort = "587"
		}
		persisted.SMTPUser = strings.TrimSpace(body.SMTPUser)
		persisted.SMTPFrom = strings.TrimSpace(body.SMTPFrom)
		persisted.FeishuAppID = strings.TrimSpace(body.FeishuAppID)

		secrets := map[string]string{}
		if persisted.EncryptedSecrets != "" && s.cipher != nil {
			if dec, dErr := s.cipher.DecryptMap(persisted.EncryptedSecrets); dErr == nil {
				for k, v := range dec {
					secrets[k] = v
				}
			}
		}
		if v := strings.TrimSpace(body.SMTPPass); v != "" {
			secrets["smtp_pass"] = v
		}
		if v := strings.TrimSpace(body.FeishuAppSecret); v != "" {
			secrets["feishu_app_secret"] = v
		}
		if v := strings.TrimSpace(body.SlackBotToken); v != "" {
			secrets["slack_bot_token"] = v
		}
		if len(secrets) > 0 {
			if s.cipher == nil {
				writeErr(w, http.StatusInternalServerError, "cipher not configured")
				return
			}
			enc, err := s.cipher.EncryptMap(secrets)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "encrypt media push secrets failed: "+err.Error())
				return
			}
			persisted.EncryptedSecrets = enc
		}
	}

	out, err := json.MarshalIndent(persisted, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, append(out, '\n'), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	summary := "Updated Pro media push credentials"
	if body.ClearAll {
		summary = "Cleared Pro media push credentials"
	}
	s.recordAudit(r, "", "media_push.update", "settings", "media_push", summary)
	s.handleGetMediaPushConfig(w, r)
}

func (s *Server) handleTestBYOKConfig(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("byok_attribution") {
		writeProRequired(w, "byok_attribution", "BYOK anomaly attribution requires a Chartrun Pro license")
		return
	}
	att := s.newBYOKAttributor()
	if att == nil || !att.Enabled() {
		msg := "BYOK API Key 尚未配置，请先保存配置后再测试"
		if att != nil && att.Mode() == byok.ModeCLI {
			msg = "本地 CLI 引擎尚未配置或服务器已禁用本地 CLI 执行"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    false,
			"error": msg,
		})
		return
	}
	timeout := 15 * time.Second
	if att.Mode() == byok.ModeCLI {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	start := time.Now()
	reply, err := att.Explain(ctx, byok.AttributionRequest{
		ReportName:   "connectivity_test",
		PipelineName: "connectivity_test",
		Warnings:     []string{"Synthetic connectivity check: revenue dropped 15% vs 7-day average"},
		SampleRows:   []map[string]any{{"dt": time.Now().UTC().Format("2006-01-02"), "revenue": 8500}},
	})
	if err != nil {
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
		"reply":      reply,
	})
}

func (s *Server) handleTestDraftNotifyConfig(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("draft_approval") {
		writeProRequired(w, "draft_approval", "Draft approval notifications require a Chartrun Pro license")
		return
	}
	cfg := LoadDraftNotifyConfig(s.dataDir)
	if strings.TrimSpace(cfg.URL) == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    false,
			"error": "请先配置并保存草稿审批 Webhook URL",
		})
		return
	}
	base := s.publicURL
	if base == "" && r.Host != "" {
		base = "http://" + r.Host
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	err := draft.SendApprovalNotice(ctx, draft.NotifyEvent{
		PipelineID: "connectivity_test",
		Version:    1,
		CreatedBy:  "admin",
		Checksum:   "test0000",
		BaseURL:    base,
		WebhookURL: cfg.URL,
		Kind:       cfg.Kind,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// RunReadinessProbe executes a single read-only SQL readiness check against the given datasource.
func (s *Server) RunReadinessProbe(ctx context.Context, projectID string, sensor report.SensorSpec) (int64, bool, error) {
	if s.store == nil || s.registry == nil {
		return 0, false, fmt.Errorf("store or extractor registry not configured")
	}
	ds, err := s.store.DataSources().GetByName(ctx, projectID, strings.TrimSpace(sensor.SourceRef))
	if err != nil {
		return 0, false, fmt.Errorf("datasource %q not found in project %q", sensor.SourceRef, projectID)
	}
	var secrets map[string]string
	if ds.EncryptedSecrets != "" && s.cipher != nil {
		secrets, err = s.cipher.DecryptMap(ds.EncryptedSecrets)
		if err != nil {
			return 0, false, err
		}
	}
	ext, err := s.registry.Get(ds.Type)
	if err != nil {
		return 0, false, err
	}
	stream, err := ext.Extract(ctx, contract.ExtractRequest{
		DataSource:       ds,
		DecryptedSecrets: secrets,
		SandboxMode:      true,
		MaxRows:          1,
		Spec: contract.ExtractSpec{
			Name:      "readiness_probe",
			SourceRef: ds.Name,
			SQL:       sensor.SQL,
		},
	})
	if err != nil {
		return 0, false, err
	}
	defer stream.Close()
	if !stream.Next() {
		if err := stream.Err(); err != nil {
			return 0, false, err
		}
		return 0, 0 >= sensor.ExpectedMin, nil
	}
	rec := stream.Record()
	if len(rec) == 0 {
		return 0, false, nil
	}
	val, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(rec[0])), 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("readiness probe returned non-integer %v", rec[0])
	}
	return val, val >= sensor.ExpectedMin, nil
}

func (s *Server) handleTestReadinessSensor(w http.ResponseWriter, r *http.Request) {
	if !s.allowFeature("readiness_sensor") {
		writeProRequired(w, "readiness_sensor", "Upstream readiness_sensor requires a Chartrun Pro license")
		return
	}
	proj := s.projectID(r)
	var sensor report.SensorSpec
	if err := json.NewDecoder(r.Body).Decode(&sensor); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(sensor.SourceRef) == "" || strings.TrimSpace(sensor.SQL) == "" {
		writeErr(w, http.StatusBadRequest, "source_ref and sql are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	val, ready, err := s.RunReadinessProbe(ctx, proj, sensor)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           false,
			"ready":        false,
			"expected_min": sensor.ExpectedMin,
			"latency_ms":   time.Since(start).Milliseconds(),
			"error":        err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"ready":        ready,
		"value":        val,
		"expected_min": sensor.ExpectedMin,
		"latency_ms":   time.Since(start).Milliseconds(),
	})
}

// ReportRunSummary summarizes a full scheduled or on-demand multi-chart report execution.
type ReportRunSummary struct {
	Report          string   `json:"report"`
	ProjectID       string   `json:"project_id"`
	PanelCount      int      `json:"panel_count"`
	TotalRows       int64    `json:"total_rows"`
	Warnings        []string `json:"warnings,omitempty"`
	AttributionNote string   `json:"attribution_note,omitempty"`
	NotifiedTargets int      `json:"notified_targets"`
	NotifyErrors    []string `json:"notify_errors,omitempty"`
	DurationMs      int64    `json:"duration_ms"`
}

// ExecuteReport runs a multi-chart ReportSpec end-to-end: optional Pro readiness_sensor,
// deterministic panel execution & snapshot persistence, optional Pro BYOK attribution,
// optional Pro Headless Chromium PNG/PDF rendering, and multi-channel notifications.
func (s *Server) ExecuteReport(ctx context.Context, projectID string, spec report.ReportSpec, trigger string) (ReportRunSummary, error) {
	started := time.Now().UTC()
	out := ReportRunSummary{
		Report:     spec.Name,
		ProjectID:  projectID,
		PanelCount: len(spec.Panels),
	}

	if spec.ReadinessSensor != nil {
		if s.allowFeature("readiness_sensor") {
			sensor := spec.ReadinessSensor
			probeFn := func(probeCtx context.Context) (bool, error) {
				_, ready, err := s.RunReadinessProbe(probeCtx, projectID, *sensor)
				return ready, err
			}
			backoff := time.Duration(sensor.InitialBackoffSec) * time.Second
			if err := report.WaitReadiness(ctx, probeFn, sensor.MaxRetries, backoff); err != nil {
				return out, err
			}
		} else {
			fmt.Fprintf(os.Stderr, "report %q: skipping readiness_sensor (requires Chartrun Pro)\n", spec.Name)
		}
	}

	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if s.store != nil {
		if list, err := s.store.DataSources().List(ctx, projectID); err == nil {
			for _, ds := range list {
				if !ds.Enabled {
					continue
				}
				sources[ds.Name] = ds
				if ds.EncryptedSecrets != "" && s.cipher != nil {
					if dec, err := s.cipher.DecryptMap(ds.EncryptedSecrets); err == nil {
						secrets[ds.Name] = dec
					}
				}
			}
		}
	}

	var warnings []string
	var firstPanelID string
	var warnSampleRows []map[string]any
	var lastWarnRec *contract.RunRecord
	failedPanels := 0

	for _, panel := range spec.Panels {
		if firstPanelID == "" {
			firstPanelID = panel.PipelineID
		}
		manifest, verNum, err := s.resolveReportPanelManifest(ctx, projectID, panel.PipelineID)
		if err != nil {
			failedPanels++
			warnings = append(warnings, fmt.Sprintf("%s: load failed (%v)", panel.PipelineID, err))
			continue
		}
		runID := fmt.Sprintf("%s_%s_%d", trigger, panel.PipelineID, time.Now().UTC().UnixNano())
		pStart := time.Now().UTC()
		paramsBytes, _ := json.Marshal(panel.Params)
		if s.store != nil {
			_ = s.store.Runs().Create(ctx, contract.RunRecord{
				ID:         runID,
				ProjectID:  projectID,
				PipelineID: panel.PipelineID,
				Version:    verNum,
				Trigger:    trigger,
				Status:     contract.RunRunning,
				ParamsJSON: string(paramsBytes),
				StartedAt:  pStart,
			})
		}

		snapPath := filepath.Join(s.dataDir, "snapshots", projectID, panel.PipelineID, runID+".parquet")
		res, runErr := s.engine.RunPipeline(ctx, contract.PipelineRunRequest{
			Manifest:     manifest,
			DataSources:  sources,
			Secrets:      secrets,
			Params:       panel.Params,
			OutputPath:   snapPath,
			PreviewLimit: 50,
		})
		pEnd := time.Now().UTC()
		rec := contract.RunRecord{
			ID:           runID,
			Status:       contract.RunSucceeded,
			SnapshotPath: res.OutputPath,
			RowCount:     res.RowCount,
			DurationMs:   pEnd.Sub(pStart).Milliseconds(),
			FinishedAt:   &pEnd,
		}
		panelHasWarn := false
		if runErr != nil {
			failedPanels++
			rec.Status = contract.RunFailed
			rec.ErrorMessage = runErr.Error()
			warnings = append(warnings, fmt.Sprintf("%s: run failed (%v)", panel.PipelineID, runErr))
			panelHasWarn = true
		} else {
			out.TotalRows += res.RowCount
			for _, a := range res.Assertions {
				if !a.Passed {
					warnings = append(warnings, fmt.Sprintf("%s/%s: %s", panel.PipelineID, a.Name, a.Message))
					panelHasWarn = true
					if len(warnSampleRows) == 0 && len(res.PreviewRows) > 0 {
						limit := 10
						if len(res.PreviewRows) < limit {
							limit = len(res.PreviewRows)
						}
						warnSampleRows = res.PreviewRows[:limit]
					}
				}
			}
		}
		if s.store != nil {
			_ = s.store.Runs().Update(ctx, rec)
		}
		if panelHasWarn {
			recCopy := rec
			lastWarnRec = &recCopy
		}
	}

	out.Warnings = warnings
	var summary string
	switch {
	case failedPanels > 0:
		summary = fmt.Sprintf("共执行 %d 张图表，其中 %d 张执行失败，请及时排查数据源与查询日志。", len(spec.Panels), failedPanels)
	case len(warnings) > 0:
		summary = fmt.Sprintf("共完成 %d 张图表的数据计算，触发 %d 条数据告警，请及时关注。", len(spec.Panels), len(warnings))
	case len(spec.Panels) == 1:
		summary = "图表数据已按最新口径刷新完成，各项指标与断言正常。"
	default:
		summary = fmt.Sprintf("共完成 %d 张图表的数据计算，各项指标与断言正常。", len(spec.Panels))
	}
	if len(warnings) > 0 && s.allowFeature("byok_attribution") {
		attributor := s.newBYOKAttributor()
		if attributor != nil && attributor.Enabled() {
			if note, err := attributor.Explain(ctx, byok.AttributionRequest{
				ReportName:   spec.Name,
				PipelineName: firstPanelID,
				Warnings:     warnings,
				SampleRows:   warnSampleRows,
			}); err == nil && note != "" {
				out.AttributionNote = note
				if lastWarnRec != nil && s.store != nil {
					lastWarnRec.AttributionNote = note
					_ = s.store.Runs().Update(ctx, *lastWarnRec)
				}
			}
		}
	}

	var pngBytes, pdfBytes []byte
	wantsPNG, wantsPDF := false, false
	for _, t := range spec.Notify {
		if t.AttachPNG {
			wantsPNG = true
		}
		if t.AttachPDF {
			wantsPDF = true
		}
	}

	baseURL := s.publicURL
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	previewURL := s.BuildShareURL(projectID, "pipeline", firstPanelID)
	renderParams := url.Values{}
	renderParams.Set("project", projectID)
	renderParams.Set("expand_tabs", "1")
	renderW, renderH := 1200, 675
	if len(spec.Panels) > 1 {
		previewURL = s.BuildShareURL(projectID, "report", spec.Name)
		renderParams.Set("report", spec.Name)
		renderW, renderH = 1280, 960
	} else {
		renderParams.Set("pipeline", firstPanelID)
	}
	reportIsZH := hasCJK(spec.Title)
	if !reportIsZH {
		for _, panel := range spec.Panels {
			if hasCJK(panel.Title) {
				reportIsZH = true
				break
			}
		}
	}
	if reportIsZH {
		renderParams.Set("locale", "zh-CN")
	}
	if s.renderToken != "" {
		renderParams.Set("render_token", s.renderToken)
	}
	renderURL := fmt.Sprintf("%s/_internal/render-frame?%s", strings.TrimRight(baseURL, "/"), renderParams.Encode())
	allowMediaPush := s.allowFeature("media_push")
	if (wantsPNG || wantsPDF) && firstPanelID != "" && allowMediaPush && s.renderer != nil {
		outDir := filepath.Join(s.dataDir, "snapshots", projectID, "reports")
		_ = os.MkdirAll(outDir, 0o755)
		if wantsPNG {
			if b, err := s.renderer.RenderPNG(ctx, renderURL, renderW, renderH); err == nil {
				pngBytes = b
				renderedPNGPath := filepath.Join(outDir, fmt.Sprintf("%s_%d.png", spec.Name, time.Now().UTC().Unix()))
				_ = os.WriteFile(renderedPNGPath, b, 0o644)
			} else {
				out.NotifyErrors = append(out.NotifyErrors, "chromium PNG: "+err.Error())
			}
		}
		if wantsPDF {
			if b, err := s.renderer.RenderPDF(ctx, renderURL); err == nil {
				pdfBytes = b
				_ = os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%s_%d.pdf", spec.Name, time.Now().UTC().Unix())), b, 0o644)
			} else {
				out.NotifyErrors = append(out.NotifyErrors, "chromium PDF: "+err.Error())
			}
		}
	}

	title := spec.Title
	if title == "" {
		title = spec.Name
	}
	msg := notifier.Message{
		Title:           title,
		Summary:         summary,
		ProjectID:       projectID,
		PanelCount:      len(spec.Panels),
		FailedPanels:    failedPanels,
		AttributionNote: out.AttributionNote,
		ActionText:      "查看完整看板",
		PreviewURL:      previewURL,
		ImageBytes:      pngBytes,
		PDFBytes:        pdfBytes,
		AttachmentName:  spec.Name + ".png",
		Warnings:        warnings,
		RowCount:        out.TotalRows,
		DurationMs:      time.Since(started).Milliseconds(),
		GeneratedAt:     time.Now().UTC(),
	}

	mediaCfg := LoadMediaPushConfig(s.dataDir, s.cipher)
	var deliveries []ReportDeliveryTargetLog
	for _, target := range spec.Notify {
		kind := strings.ToLower(strings.TrimSpace(target.Type))
		if kind == "" {
			kind = "webhook"
		}
		targetLabel := maskNotifyTarget(target.URL, target.Channel)
		if target.OnWarnOnly && len(warnings) == 0 {
			deliveries = append(deliveries, ReportDeliveryTargetLog{
				Type:   kind,
				Target: targetLabel,
				Status: "skipped",
				Error:  "仅异常时推送（本次无告警）",
			})
			continue
		}
		if kind != "webhook" && !allowMediaPush {
			errMsg := fmt.Sprintf("%s: requires Chartrun Pro license (media_push)", kind)
			out.NotifyErrors = append(out.NotifyErrors, errMsg)
			deliveries = append(deliveries, ReportDeliveryTargetLog{
				Type:   kind,
				Target: targetLabel,
				Status: "failed",
				Error:  errMsg,
			})
			continue
		}

		if kind == "email" {
			var recips []string
			for _, r := range strings.Split(target.Channel, ",") {
				if addr := strings.TrimSpace(r); addr != "" {
					recips = append(recips, addr)
				}
			}
			smtpSender := &notifier.SMTPSender{
				Cfg: notifier.SMTPConfig{
					Host:     mediaCfg.SMTPHost,
					Port:     mediaCfg.SMTPPort,
					Username: mediaCfg.SMTPUser,
					Password: mediaCfg.SMTPPass,
					From:     mediaCfg.SMTPFrom,
					To:       recips,
				},
			}
			if err := smtpSender.Send(ctx, msg); err != nil {
				out.NotifyErrors = append(out.NotifyErrors, "email: "+err.Error())
				deliveries = append(deliveries, ReportDeliveryTargetLog{
					Type:   "email",
					Target: targetLabel,
					Status: "failed",
					Error:  err.Error(),
				})
			} else {
				out.NotifiedTargets++
				deliveries = append(deliveries, ReportDeliveryTargetLog{
					Type:   "email",
					Target: targetLabel,
					Status: "sent",
				})
			}
			continue
		}

		targetMsg := msg
		if (kind == "feishu" || kind == "lark") && len(pngBytes) > 0 {
			if mediaCfg.FeishuAppID != "" && mediaCfg.FeishuAppSecret != "" {
				if imgKey, err := notifier.UploadFeishuImage(ctx, s.httpClient, mediaCfg.FeishuAppID, mediaCfg.FeishuAppSecret, pngBytes); err == nil {
					targetMsg.ImageKey = imgKey
				} else {
					out.NotifyErrors = append(out.NotifyErrors, "feishu image upload: "+err.Error())
				}
			}
		}
		slackUploaded := false
		if kind == "slack" && target.Channel != "" && mediaCfg.SlackBotToken != "" {
			if len(pngBytes) > 0 {
				if err := notifier.UploadSlackFile(ctx, s.httpClient, mediaCfg.SlackBotToken, target.Channel, spec.Name+".png", pngBytes, title+" — "+summary); err != nil {
					out.NotifyErrors = append(out.NotifyErrors, "slack PNG upload: "+err.Error())
					deliveries = append(deliveries, ReportDeliveryTargetLog{
						Type:   "slack",
						Target: targetLabel + " (PNG)",
						Status: "failed",
						Error:  err.Error(),
					})
				} else {
					out.NotifiedTargets++
					slackUploaded = true
					deliveries = append(deliveries, ReportDeliveryTargetLog{
						Type:   "slack",
						Target: targetLabel + " (PNG)",
						Status: "sent",
					})
				}
			}
			if len(pdfBytes) > 0 {
				if err := notifier.UploadSlackFile(ctx, s.httpClient, mediaCfg.SlackBotToken, target.Channel, spec.Name+".pdf", pdfBytes, title+" (PDF)"); err != nil {
					out.NotifyErrors = append(out.NotifyErrors, "slack PDF upload: "+err.Error())
					deliveries = append(deliveries, ReportDeliveryTargetLog{
						Type:   "slack",
						Target: targetLabel + " (PDF)",
						Status: "failed",
						Error:  err.Error(),
					})
				} else {
					out.NotifiedTargets++
					slackUploaded = true
					deliveries = append(deliveries, ReportDeliveryTargetLog{
						Type:   "slack",
						Target: targetLabel + " (PDF)",
						Status: "sent",
					})
				}
			}
		}

		if strings.TrimSpace(target.URL) == "" {
			if !slackUploaded {
				deliveries = append(deliveries, ReportDeliveryTargetLog{
					Type:   kind,
					Target: targetLabel,
					Status: "failed",
					Error:  "未配置推送目标 URL",
				})
			}
			continue
		}
		sender := &notifier.WebhookSender{Kind: target.Type, URL: target.URL, Client: s.httpClient}
		if err := sender.Send(ctx, targetMsg); err != nil {
			out.NotifyErrors = append(out.NotifyErrors, fmt.Sprintf("%s: %v", target.Type, err))
			deliveries = append(deliveries, ReportDeliveryTargetLog{
				Type:   kind,
				Target: targetLabel,
				Status: "failed",
				Error:  err.Error(),
			})
		} else {
			out.NotifiedTargets++
			deliveries = append(deliveries, ReportDeliveryTargetLog{
				Type:   kind,
				Target: targetLabel,
				Status: "sent",
			})
		}
	}

	out.DurationMs = time.Since(started).Milliseconds()
	runStatus := "succeeded"
	if failedPanels > 0 && failedPanels == len(spec.Panels) {
		runStatus = "failed"
	} else if failedPanels > 0 || len(out.NotifyErrors) > 0 {
		runStatus = "partial"
	}
	s.appendReportRunLog(ReportRunLog{
		ID:              newID("rrun"),
		ProjectID:       projectID,
		ReportName:      spec.Name,
		ReportTitle:     title,
		Trigger:         trigger,
		Status:          runStatus,
		PanelCount:      out.PanelCount,
		TotalRows:       out.TotalRows,
		Warnings:        out.Warnings,
		AttributionNote: out.AttributionNote,
		NotifiedTargets: out.NotifiedTargets,
		NotifyErrors:    out.NotifyErrors,
		Deliveries:      deliveries,
		DurationMs:      out.DurationMs,
		CreatedAt:       started.Format(time.RFC3339),
	})
	return out, nil
}

func (s *Server) resolveReportPanelManifest(ctx context.Context, projectID, pid string) (contract.PipelineManifest, int, error) {
	if s.store != nil {
		if pv, err := s.store.Pipelines().GetActiveVersion(ctx, projectID, pid); err == nil {
			if bundle, bErr := engine.UnmarshalBundle(pv.ManifestYAML); bErr == nil {
				if bundle.Manifest.Name == "" {
					bundle.Manifest.Name = pid
				}
				return bundle.Manifest, pv.Version, nil
			}
		}
	}
	projDir := s.projectWorkspaceDir(projectID)
	m, err := engine.LoadPipelineManifest(filepath.Join(projDir, "pipelines", pid))
	return m, 0, err
}

func (s *Server) handleRunReport(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeErr(w, http.StatusInternalServerError, "engine not configured")
		return
	}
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
	summary, err := s.ExecuteReport(r.Context(), proj, *found, "manual")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// ReportDeliveryTargetLog records the outcome of pushing a report to one target channel.
type ReportDeliveryTargetLog struct {
	Type   string `json:"type"`
	Target string `json:"target,omitempty"`
	Status string `json:"status"` // sent | failed | skipped
	Error  string `json:"error,omitempty"`
}

// ReportRunLog persists a combined report execution and push delivery history entry.
type ReportRunLog struct {
	ID              string                    `json:"id"`
	ProjectID       string                    `json:"project_id"`
	ReportName      string                    `json:"report_name"`
	ReportTitle     string                    `json:"report_title,omitempty"`
	Trigger         string                    `json:"trigger"`
	Status          string                    `json:"status"` // succeeded | partial | failed
	PanelCount      int                       `json:"panel_count"`
	TotalRows       int64                     `json:"total_rows"`
	Warnings        []string                  `json:"warnings,omitempty"`
	AttributionNote string                    `json:"attribution_note,omitempty"`
	NotifiedTargets int                       `json:"notified_targets"`
	NotifyErrors    []string                  `json:"notify_errors,omitempty"`
	Deliveries      []ReportDeliveryTargetLog `json:"deliveries,omitempty"`
	DurationMs      int64                     `json:"duration_ms"`
	CreatedAt       string                    `json:"created_at"`
}

var reportRunLogMu sync.Mutex

func maskNotifyTarget(rawURL, channel string) string {
	if ch := strings.TrimSpace(channel); ch != "" {
		return ch
	}
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		path := u.Path
		if len(path) > 18 {
			path = path[:10] + "…" + path[len(path)-6:]
		}
		return u.Host + path
	}
	if len(raw) > 32 {
		return raw[:20] + "…" + raw[len(raw)-6:]
	}
	return raw
}

func (s *Server) reportRunLogPath(projectID, reportName string) string {
	dir := strings.TrimSpace(s.dataDir)
	if dir == "" {
		dir = ".chartrun"
	}
	safeProj := contract.NormalizeProjectID(projectID)
	safeName := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(strings.TrimSpace(reportName))
	return filepath.Join(dir, "report_runs", safeProj, safeName+".jsonl")
}

func (s *Server) appendReportRunLog(rec ReportRunLog) {
	if strings.TrimSpace(rec.ReportName) == "" {
		return
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return
	}
	p := s.reportRunLogPath(rec.ProjectID, rec.ReportName)
	reportRunLogMu.Lock()
	defer reportRunLogMu.Unlock()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(raw, '\n'))
	_ = f.Close()
}

func (s *Server) listReportRunLogs(projectID, reportName string, limit int) []ReportRunLog {
	if limit <= 0 {
		limit = 100
	}
	p := s.reportRunLogPath(projectID, reportName)
	reportRunLogMu.Lock()
	defer reportRunLogMu.Unlock()
	f, err := os.Open(p)
	if err != nil {
		return []ReportRunLog{}
	}
	defer f.Close()

	var all []ReportRunLog
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec ReportRunLog
		if json.Unmarshal([]byte(line), &rec) == nil {
			all = append(all, rec)
		}
	}
	// Return newest first, capped at limit.
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	if len(all) > limit {
		all = all[:limit]
	}
	if all == nil {
		all = []ReportRunLog{}
	}
	return all
}

func (s *Server) handleListReportRuns(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	name := chi.URLParam(r, "name")
	if !s.checkReportAccess(w, r, proj, name) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	items := s.listReportRunLogs(proj, name, limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// sendDraftApprovalNotice renders a draft preview PNG via Headless Chromium when available,
// uploads it to Feishu if configured, and dispatches the Pro draft approval card.
func (s *Server) sendDraftApprovalNotice(projectID, pipelineID string, version int, createdBy, checksum string) {
	draftCfg := LoadDraftNotifyConfig(s.dataDir)
	if strings.TrimSpace(draftCfg.URL) == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	base := strings.TrimRight(s.publicURL, "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}

	var pngBytes []byte
	var imageKey string
	if s.renderer != nil && s.chromiumAvailable() && s.allowFeature("media_push") {
		qs := url.Values{}
		qs.Set("project", projectID)
		qs.Set("pipeline", pipelineID)
		qs.Set("version", strconv.Itoa(version))
		qs.Set("expand_tabs", "1")
		if s.renderToken != "" {
			qs.Set("render_token", s.renderToken)
		}
		renderURL := fmt.Sprintf("%s/_internal/render-frame?%s", base, qs.Encode())
		if b, err := s.renderer.RenderPNG(ctx, renderURL, 1200, 675); err == nil && len(b) > 0 {
			pngBytes = b
			kind := strings.ToLower(strings.TrimSpace(draftCfg.Kind))
			if kind == "feishu" || kind == "lark" {
				mediaCfg := LoadMediaPushConfig(s.dataDir, s.cipher)
				if mediaCfg.FeishuAppID != "" && mediaCfg.FeishuAppSecret != "" {
					if key, uErr := notifier.UploadFeishuImage(ctx, nil, mediaCfg.FeishuAppID, mediaCfg.FeishuAppSecret, pngBytes); uErr == nil {
						imageKey = key
					}
				}
			}
		}
	}

	_ = draft.SendApprovalNotice(ctx, draft.NotifyEvent{
		PipelineID: pipelineID,
		Version:    version,
		CreatedBy:  createdBy,
		Checksum:   checksum,
		BaseURL:    base,
		WebhookURL: draftCfg.URL,
		Kind:       draftCfg.Kind,
		ImageKey:   imageKey,
		ImageBytes: pngBytes,
	})
}
