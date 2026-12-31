package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/pandanrain/agentshim"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/mcp"
)

const (
	builderEngineCacheTTL = 10 * time.Minute
	maxRetainedRuns       = 30
	maxRunEvents          = 2000
)

type builderPipelineDiff struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	Action string `json:"action"` // created | modified
}

type builderWorkspaceDiff struct {
	ChangedPipelines []builderPipelineDiff `json:"changed_pipelines"`
	ChangedReports   []string              `json:"changed_reports"`
}

type builderSSEEvent struct {
	Type       string                `json:"type"`
	Engine     string                `json:"engine,omitempty"`
	Timestamp  string                `json:"timestamp"`
	Text       string                `json:"text,omitempty"`
	SessionID  string                `json:"session_id,omitempty"`
	Tool       *agentshim.ToolEvent  `json:"tool,omitempty"`
	Usage      *agentshim.Usage      `json:"usage,omitempty"`
	Status     string                `json:"status,omitempty"`
	ExitCode   int                   `json:"exit_code,omitempty"`
	DurationMs int64                 `json:"duration_ms,omitempty"`
	Error      string                `json:"error,omitempty"`
	Diff       *builderWorkspaceDiff `json:"diff,omitempty"`
}

type builderEngineInfo struct {
	Engine        string                  `json:"engine"`
	Name          string                  `json:"name"`
	Available     bool                    `json:"available"`
	BinaryPath    string                  `json:"binary_path,omitempty"`
	Version       string                  `json:"version,omitempty"`
	DefaultModel  string                  `json:"default_model,omitempty"`
	Models        []agentshim.ModelOption `json:"models,omitempty"`
	Efforts       []string                `json:"efforts,omitempty"`
	DefaultEffort string                  `json:"default_effort,omitempty"`
	MCPStatus     string                  `json:"mcp_status"` // installed | outdated | not_installed | not_detected
	Ready         bool                    `json:"ready"`
	Reason        string                  `json:"reason,omitempty"`
}

type builderQuotaInfo struct {
	DailyLimit int  `json:"daily_limit"`
	UsedToday  int  `json:"used_today"`
	Remaining  int  `json:"remaining"`
	Exempt     bool `json:"exempt"`
}

type builderRunSummary struct {
	RunID      string                `json:"run_id"`
	Engine     string                `json:"engine"`
	Model      string                `json:"model,omitempty"`
	Effort     string                `json:"effort,omitempty"`
	Status     string                `json:"status"`
	StartedBy  string                `json:"started_by,omitempty"`
	SessionID  string                `json:"session_id,omitempty"`
	StartedAt  string                `json:"started_at"`
	FinishedAt string                `json:"finished_at,omitempty"`
	DurationMs int64                 `json:"duration_ms,omitempty"`
	Error      string                `json:"error,omitempty"`
	Diff       *builderWorkspaceDiff `json:"diff,omitempty"`
}

func (r *builderRun) summary() *builderRunSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	sum := &builderRunSummary{
		RunID:     r.id,
		Engine:    r.engine,
		Model:     r.model,
		Effort:    r.effort,
		Status:    r.status,
		StartedBy: r.startedBy,
		SessionID: r.sessionID,
		StartedAt: r.startedAt.Format(time.RFC3339),
		Error:     r.errorMsg,
		Diff:      r.diff,
	}
	if !r.finishedAt.IsZero() {
		sum.FinishedAt = r.finishedAt.Format(time.RFC3339)
		sum.DurationMs = r.finishedAt.Sub(r.startedAt).Milliseconds()
	} else {
		sum.DurationMs = time.Since(r.startedAt).Milliseconds()
	}
	return sum
}

type builderRun struct {
	mu         sync.Mutex
	id         string
	projectID  string
	engine     string
	model      string
	effort     string
	status     string // running | succeeded | failed | canceled
	startedBy  string
	sessionID  string
	startedAt  time.Time
	finishedAt time.Time
	errorMsg   string
	diff       *builderWorkspaceDiff
	events     []builderSSEEvent
	subs       map[chan builderSSEEvent]struct{}
	closed     bool
	cancel     context.CancelFunc
}

func (r *builderRun) appendEvent(ev builderSSEEvent) {
	r.mu.Lock()
	if len(r.events) < maxRunEvents {
		r.events = append(r.events, ev)
	}
	for ch := range r.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	r.mu.Unlock()
}

func (r *builderRun) finish(status, errMsg string, diff *builderWorkspaceDiff) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.status = status
	r.errorMsg = errMsg
	r.diff = diff
	r.finishedAt = time.Now().UTC()
	r.closed = true
	for ch := range r.subs {
		close(ch)
		delete(r.subs, ch)
	}
	r.mu.Unlock()
}

func (r *builderRun) subscribe() (replay []builderSSEEvent, ch chan builderSSEEvent, done bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	replay = make([]builderSSEEvent, len(r.events))
	copy(replay, r.events)
	if r.closed {
		return replay, nil, true
	}
	ch = make(chan builderSSEEvent, 128)
	r.subs[ch] = struct{}{}
	return replay, ch, false
}

func (r *builderRun) unsubscribe(ch chan builderSSEEvent) {
	if ch == nil {
		return
	}
	r.mu.Lock()
	if _, ok := r.subs[ch]; ok {
		delete(r.subs, ch)
		close(ch)
	}
	r.mu.Unlock()
}

type builderRunManager struct {
	mu              sync.Mutex
	runs            map[string]*builderRun
	runOrder        []string
	activeByProject map[string]string
	dailyUsage      map[string]int // key: YYYY-MM-DD|username (UTC)
}

func newBuilderRunManager() *builderRunManager {
	return &builderRunManager{
		runs:            make(map[string]*builderRun),
		activeByProject: make(map[string]string),
		dailyUsage:      make(map[string]int),
	}
}

func builderDailyKey(username string, now time.Time) string {
	return now.UTC().Format("2006-01-02") + "|" + strings.ToLower(strings.TrimSpace(username))
}

func (m *builderRunManager) recordUserRun(username string) {
	if strings.TrimSpace(username) == "" {
		return
	}
	now := time.Now().UTC()
	todayPrefix := now.Format("2006-01-02") + "|"
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dailyUsage == nil {
		m.dailyUsage = make(map[string]int)
	}
	for k := range m.dailyUsage {
		if !strings.HasPrefix(k, todayPrefix) {
			delete(m.dailyUsage, k)
		}
	}
	m.dailyUsage[builderDailyKey(username, now)]++
}

func (m *builderRunManager) memoryRunsToday(username string) int {
	if strings.TrimSpace(username) == "" {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dailyUsage[builderDailyKey(username, time.Now().UTC())]
}

func (m *builderRunManager) register(run *builderRun) (*builderRunSummary, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if activeID, ok := m.activeByProject[run.projectID]; ok {
		if existing, exists := m.runs[activeID]; exists {
			existing.mu.Lock()
			stillRunning := !existing.closed
			existing.mu.Unlock()
			if stillRunning {
				return existing.summary(), false
			}
		}
		delete(m.activeByProject, run.projectID)
	}
	m.runs[run.id] = run
	m.runOrder = append(m.runOrder, run.id)
	m.activeByProject[run.projectID] = run.id
	m.pruneLocked()
	return nil, true
}

func (m *builderRunManager) releaseProject(projectID, runID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeByProject[projectID] == runID {
		delete(m.activeByProject, projectID)
	}
}

func (m *builderRunManager) get(runID string) (*builderRun, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[runID]
	return r, ok
}

func (m *builderRunManager) latestForProject(projectID string) *builderRunSummary {
	m.mu.Lock()
	var target *builderRun
	if activeID, ok := m.activeByProject[projectID]; ok {
		target = m.runs[activeID]
	}
	if target == nil {
		for i := len(m.runOrder) - 1; i >= 0; i-- {
			r, ok := m.runs[m.runOrder[i]]
			if !ok {
				continue
			}
			if r.projectID == projectID {
				target = r
				break
			}
		}
	}
	m.mu.Unlock()
	if target == nil {
		return nil
	}
	return target.summary()
}

func (m *builderRunManager) cancelAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.runs))
	for _, r := range m.runs {
		r.mu.Lock()
		if !r.closed && r.cancel != nil {
			cancels = append(cancels, r.cancel)
		}
		r.mu.Unlock()
	}
	m.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

func (m *builderRunManager) pruneLocked() {
	if len(m.runOrder) <= maxRetainedRuns {
		return
	}
	kept := make([]string, 0, len(m.runOrder))
	excess := len(m.runOrder) - maxRetainedRuns
	for _, id := range m.runOrder {
		r, ok := m.runs[id]
		if !ok {
			continue
		}
		if excess > 0 {
			r.mu.Lock()
			isClosed := r.closed
			r.mu.Unlock()
			if isClosed {
				delete(m.runs, id)
				excess--
				continue
			}
		}
		kept = append(kept, id)
	}
	m.runOrder = kept
}

func localAgentDisabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CHARTRUN_DISABLE_LOCAL_AGENT")))
	return v == "1" || v == "true" || v == "yes"
}

// PersistedBuilderPolicy stores shared-CLI builder quota and model whitelist settings under <dataDir>/builder_policy.json.
type PersistedBuilderPolicy struct {
	DailyQuota    int      `json:"daily_quota"`
	AllowedModels []string `json:"allowed_models,omitempty"`
}

func normalizeModelList(models []string) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, part := range models {
		m := strings.TrimSpace(part)
		if m == "" {
			continue
		}
		key := strings.ToLower(m)
		if key == "__default__" || strings.HasSuffix(key, ":__default__") {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, m)
	}
	return out
}

func builderPolicyPath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "builder_policy.json")
}

// LoadBuilderPolicy loads shared-CLI policy from <dataDir>/builder_policy.json if present,
// falling back to CHARTRUN_BUILDER_DAILY_QUOTA and CHARTRUN_BUILDER_ALLOWED_MODELS env vars.
func LoadBuilderPolicy(dataDir string) PersistedBuilderPolicy {
	if strings.TrimSpace(dataDir) != "" {
		if raw, err := os.ReadFile(builderPolicyPath(dataDir)); err == nil {
			var p PersistedBuilderPolicy
			if json.Unmarshal(raw, &p) == nil {
				if p.DailyQuota < 0 {
					p.DailyQuota = 0
				}
				p.AllowedModels = normalizeModelList(p.AllowedModels)
				return p
			}
		}
	}
	var policy PersistedBuilderPolicy
	if raw := strings.TrimSpace(os.Getenv("CHARTRUN_BUILDER_DAILY_QUOTA")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			policy.DailyQuota = n
		}
	}
	if raw := strings.TrimSpace(os.Getenv("CHARTRUN_BUILDER_ALLOWED_MODELS")); raw != "" {
		policy.AllowedModels = normalizeModelList(strings.Split(raw, ","))
	}
	return policy
}

func (s *Server) builderDailyQuotaLimit() int {
	return LoadBuilderPolicy(s.dataDir).DailyQuota
}

func (s *Server) builderAllowedModels() []string {
	return LoadBuilderPolicy(s.dataDir).AllowedModels
}

func (s *Server) handleGetBuilderPolicy(w http.ResponseWriter, _ *http.Request) {
	policy := LoadBuilderPolicy(s.dataDir)
	if policy.AllowedModels == nil {
		policy.AllowedModels = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"daily_quota":         policy.DailyQuota,
		"allowed_models":      policy.AllowedModels,
		"local_agent_enabled": !localAgentDisabled() && s.agentRunner != nil,
	})
}

func (s *Server) handleUpdateBuilderPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DailyQuota    int      `json:"daily_quota"`
		AllowedModels []string `json:"allowed_models"`
		ClearAll      bool     `json:"clear_all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	p := builderPolicyPath(s.dataDir)
	if body.ClearAll {
		_ = os.Remove(p)
		s.recordAudit(r, "", "builder_policy.update", "settings", "builder_policy", "Reset shared CLI builder policy to defaults")
		s.handleGetBuilderPolicy(w, r)
		return
	}
	if body.DailyQuota < 0 {
		writeErr(w, http.StatusBadRequest, "每日配额不能为负数")
		return
	}
	policy := PersistedBuilderPolicy{
		DailyQuota:    body.DailyQuota,
		AllowedModels: normalizeModelList(body.AllowedModels),
	}
	out, err := json.MarshalIndent(policy, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, append(out, '\n'), 0o600); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAudit(r, "", "builder_policy.update", "settings", "builder_policy", fmt.Sprintf("Updated shared CLI policy (quota=%d, models=%d)", policy.DailyQuota, len(policy.AllowedModels)))
	s.handleGetBuilderPolicy(w, r)
}

func isModelInWhitelist(engineID, model string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	target := strings.ToLower(strings.TrimSpace(model))
	if target == "" || target == "__default__" {
		return false
	}
	targetEngine := strings.ToLower(strings.TrimSpace(engineID))
	for _, a := range allowed {
		entry := strings.ToLower(strings.TrimSpace(a))
		if entry == "" {
			continue
		}
		if engPart, modPart, hasColon := strings.Cut(entry, ":"); hasColon {
			if strings.TrimSpace(engPart) == targetEngine && (strings.TrimSpace(modPart) == "*" || strings.TrimSpace(modPart) == target) {
				return true
			}
			continue
		}
		if entry == target {
			return true
		}
	}
	return false
}

func isBuilderPolicyExempt(u AuthenticatedUser, ok bool) bool {
	if !ok {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(string(u.Role)), "admin")
}

func builderActorDisplay(u AuthenticatedUser, ok bool) string {
	if !ok {
		return "其他成员"
	}
	if dn := strings.TrimSpace(u.DisplayName); dn != "" {
		return dn
	}
	if un := strings.TrimSpace(u.Username); un != "" {
		return un
	}
	return "其他成员"
}

func filterEnginesByAllowedModels(engines []builderEngineInfo, allowed []string) []builderEngineInfo {
	if len(allowed) == 0 {
		return engines
	}
	out := make([]builderEngineInfo, 0, len(engines))
	for _, eng := range engines {
		cp := eng
		if len(eng.Models) > 0 {
			filtered := make([]agentshim.ModelOption, 0, len(eng.Models))
			for _, m := range eng.Models {
				val := strings.TrimSpace(m.Value)
				if val == "__default__" {
					if isModelInWhitelist(eng.Engine, eng.DefaultModel, allowed) {
						filtered = append(filtered, m)
					}
					continue
				}
				if isModelInWhitelist(eng.Engine, val, allowed) {
					filtered = append(filtered, m)
				}
			}
			cp.Models = filtered
		}
		if !isModelInWhitelist(eng.Engine, cp.DefaultModel, allowed) {
			cp.DefaultModel = ""
			for _, m := range cp.Models {
				if val := strings.TrimSpace(m.Value); val != "" && val != "__default__" {
					cp.DefaultModel = val
					break
				}
			}
		}
		out = append(out, cp)
	}
	return out
}

func (s *Server) countBuilderRunsToday(ctx context.Context, username string) int {
	un := strings.TrimSpace(username)
	if un == "" {
		return 0
	}
	memCount := 0
	if s.builderRuns != nil {
		memCount = s.builderRuns.memoryRunsToday(un)
	}
	auditCount := 0
	if s.store != nil {
		now := time.Now().UTC()
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		if logs, err := s.store.AuditLogs().List(ctx, "", "builder.agent_run", 500); err == nil {
			for _, l := range logs {
				if l.CreatedAt.UTC().Before(startOfDay) {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(l.Actor), un) {
					auditCount++
				}
			}
		}
	}
	if auditCount > memCount {
		return auditCount
	}
	return memCount
}

func (s *Server) builderQuotaForRequest(r *http.Request) *builderQuotaInfo {
	limit := s.builderDailyQuotaLimit()
	u, ok := currentUser(r)
	exempt := isBuilderPolicyExempt(u, ok)
	used := 0
	if ok && strings.TrimSpace(u.Username) != "" {
		used = s.countBuilderRunsToday(r.Context(), u.Username)
	}
	remaining := -1
	if limit > 0 && !exempt {
		remaining = limit - used
		if remaining < 0 {
			remaining = 0
		}
	}
	return &builderQuotaInfo{
		DailyLimit: limit,
		UsedToday:  used,
		Remaining:  remaining,
		Exempt:     exempt,
	}
}

type workspaceSnapshot struct {
	pipelines map[string]string // pipeline_id -> logic checksum
	reports   map[string]string // report_name -> sha256
}

func snapshotProjectWorkspace(projDir string) workspaceSnapshot {
	snap := workspaceSnapshot{
		pipelines: make(map[string]string),
		reports:   make(map[string]string),
	}
	if strings.TrimSpace(projDir) == "" {
		return snap
	}
	if entries, err := os.ReadDir(filepath.Join(projDir, "pipelines")); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			bundle, bErr := engine.LoadPipelineBundle(filepath.Join(projDir, "pipelines", e.Name()))
			if bErr != nil {
				continue
			}
			if sum, sErr := engine.BundleLogicChecksum(bundle); sErr == nil {
				snap.pipelines[e.Name()] = sum
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(projDir, "reports")); err == nil {
		for _, e := range entries {
			if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
				continue
			}
			raw, rErr := os.ReadFile(filepath.Join(projDir, "reports", e.Name()))
			if rErr != nil {
				continue
			}
			sum := sha256.Sum256(raw)
			name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".yaml"), ".yml")
			snap.reports[name] = hex.EncodeToString(sum[:])
		}
	}
	return snap
}

func diffProjectWorkspace(projDir string, before, after workspaceSnapshot) *builderWorkspaceDiff {
	diff := &builderWorkspaceDiff{
		ChangedPipelines: make([]builderPipelineDiff, 0),
		ChangedReports:   make([]string, 0),
	}
	for pid, afterSum := range after.pipelines {
		beforeSum, existed := before.pipelines[pid]
		if !existed || beforeSum != afterSum {
			action := "modified"
			if !existed {
				action = "created"
			}
			title := ""
			if bundle, err := engine.LoadPipelineBundle(filepath.Join(projDir, "pipelines", pid)); err == nil {
				title = firstNonEmpty(chartString(bundle.Chart, "title_zh"), chartString(bundle.Chart, "title"), bundle.Manifest.Title)
			}
			diff.ChangedPipelines = append(diff.ChangedPipelines, builderPipelineDiff{
				ID:     pid,
				Title:  title,
				Action: action,
			})
		}
	}
	sort.Slice(diff.ChangedPipelines, func(i, j int) bool {
		return diff.ChangedPipelines[i].ID < diff.ChangedPipelines[j].ID
	})

	for repName, afterSum := range after.reports {
		if beforeSum, existed := before.reports[repName]; !existed || beforeSum != afterSum {
			diff.ChangedReports = append(diff.ChangedReports, repName)
		}
	}
	sort.Strings(diff.ChangedReports)
	return diff
}

func defaultBuilderEngineEfforts(engineID string) ([]string, string) {
	switch strings.ToLower(strings.TrimSpace(engineID)) {
	case "antigravity":
		return []string{"none", "low", "medium", "high", "xhigh", "max"}, ""
	case "codex":
		return []string{"low", "medium", "high", "xhigh"}, ""
	default:
		return nil, ""
	}
}

func normalizeBuilderModels(defaultModel string, probed []agentshim.ModelOption, engineEfforts []string) []agentshim.ModelOption {
	if len(probed) == 0 {
		return nil
	}
	hasDefault := false
	for _, m := range probed {
		if strings.TrimSpace(m.Value) == "__default__" {
			hasDefault = true
			break
		}
	}
	if hasDefault {
		return probed
	}
	defLabel := "默认模型"
	if dm := strings.TrimSpace(defaultModel); dm != "" {
		defLabel = fmt.Sprintf("默认 (%s)", dm)
	}
	defaultOpt := agentshim.ModelOption{
		Value:   "__default__",
		Label:   defLabel,
		Efforts: engineEfforts,
	}
	out := make([]agentshim.ModelOption, 0, len(probed)+1)
	out = append(out, defaultOpt)
	out = append(out, probed...)
	return out
}

// WarmupBuilderEngines pre-populates the local CLI engine & model cache in the background at server startup.
func (s *Server) WarmupBuilderEngines() {
	if localAgentDisabled() || s.agentRunner == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = s.probeBuilderEngines(ctx, true)
	}()
}

func (s *Server) probeBuilderEngines(ctx context.Context, forceRefresh bool) []builderEngineInfo {
	if s.agentRunner == nil {
		return []builderEngineInfo{}
	}
	s.engineProbeMu.Lock()
	if !forceRefresh && s.engineProbeCached != nil {
		cached := make([]builderEngineInfo, len(s.engineProbeCached))
		copy(cached, s.engineProbeCached)
		needsBgRefresh := time.Since(s.engineProbeAt) >= builderEngineCacheTTL && !s.engineProbeRefreshing
		if needsBgRefresh {
			s.engineProbeRefreshing = true
		}
		s.engineProbeMu.Unlock()
		if needsBgRefresh {
			go func() {
				bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				defer func() {
					s.engineProbeMu.Lock()
					s.engineProbeRefreshing = false
					s.engineProbeMu.Unlock()
				}()
				_ = s.probeBuilderEngines(bgCtx, true)
			}()
		}
		return cached
	}
	s.engineProbeMu.Unlock()

	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	probes := s.agentRunner.ProbeAll(probeCtx)

	mcpStatusMap := make(map[string]string)
	if home, bin, _, _, args, err := s.resolveLocalMCPTarget(); err == nil {
		for _, item := range mcp.InspectAgents(home, bin, args) {
			mcpStatusMap[strings.ToLower(strings.TrimSpace(item.ID))] = item.Status
		}
	}

	out := make([]builderEngineInfo, 0, len(probes))
	for _, p := range probes {
		id := strings.ToLower(strings.TrimSpace(p.Engine))
		mcpSt := mcpStatusMap[id]
		if mcpSt == "" {
			mcpSt = "not_detected"
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = p.Engine
		}
		engineEfforts, engineDefEffort := defaultBuilderEngineEfforts(id)
		models := normalizeBuilderModels(p.DefaultModel, p.Models, engineEfforts)
		out = append(out, builderEngineInfo{
			Engine:        p.Engine,
			Name:          name,
			Available:     p.Available,
			BinaryPath:    p.BinaryPath,
			Version:       p.Version,
			DefaultModel:  p.DefaultModel,
			Models:        models,
			Efforts:       engineEfforts,
			DefaultEffort: engineDefEffort,
			MCPStatus:     mcpSt,
			Ready:         p.Available && mcpSt == "installed",
			Reason:        p.Reason,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Ready != out[j].Ready {
			return out[i].Ready
		}
		if out[i].Available != out[j].Available {
			return out[i].Available
		}
		return out[i].Engine < out[j].Engine
	})

	s.engineProbeMu.Lock()
	s.engineProbeCached = make([]builderEngineInfo, len(out))
	copy(s.engineProbeCached, out)
	s.engineProbeAt = time.Now()
	s.engineProbeMu.Unlock()

	return out
}

func (s *Server) handleListBuilderEngines(w http.ResponseWriter, r *http.Request) {
	if localAgentDisabled() || s.agentRunner == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":         false,
			"disabled_reason": "CHARTRUN_DISABLE_LOCAL_AGENT",
			"default_engine":  "",
			"engines":         []builderEngineInfo{},
		})
		return
	}
	forceRefresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	engines := s.probeBuilderEngines(r.Context(), forceRefresh)

	u, ok := currentUser(r)
	if !isBuilderPolicyExempt(u, ok) {
		if allowed := s.builderAllowedModels(); len(allowed) > 0 {
			engines = filterEnginesByAllowedModels(engines, allowed)
		}
	}

	defaultEngine := ""
	for _, e := range engines {
		if e.Ready {
			defaultEngine = e.Engine
			break
		}
	}
	if defaultEngine == "" {
		for _, e := range engines {
			if e.Available {
				defaultEngine = e.Engine
				break
			}
		}
	}

	var latestRun *builderRunSummary
	if s.builderRuns != nil {
		latestRun = s.builderRuns.latestForProject(s.projectID(r))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        true,
		"default_engine": defaultEngine,
		"engines":        engines,
		"latest_run":     latestRun,
		"quota":          s.builderQuotaForRequest(r),
	})
}

func (s *Server) handleStartBuilderRun(w http.ResponseWriter, r *http.Request) {
	if localAgentDisabled() || s.agentRunner == nil {
		writeErr(w, http.StatusForbidden, "local agent execution is disabled on this server")
		return
	}
	proj := s.projectID(r)

	var body struct {
		Engine    string `json:"engine"`
		Model     string `json:"model"`
		Effort    string `json:"effort"`
		Prompt    string `json:"prompt"`
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	engineID := strings.TrimSpace(body.Engine)
	prompt := strings.TrimSpace(body.Prompt)
	if engineID == "" || prompt == "" {
		writeErr(w, http.StatusBadRequest, "engine and prompt are required")
		return
	}

	modelName := strings.TrimSpace(body.Model)
	if modelName == "__default__" {
		modelName = ""
	}
	effortName := strings.TrimSpace(body.Effort)
	if effortName == "__default__" {
		effortName = ""
	}

	u, hasUser := currentUser(r)
	exempt := isBuilderPolicyExempt(u, hasUser)
	if !exempt {
		if allowed := s.builderAllowedModels(); len(allowed) > 0 {
			effectiveModel := modelName
			if effectiveModel == "" {
				for _, eng := range s.probeBuilderEngines(r.Context(), false) {
					if strings.EqualFold(strings.TrimSpace(eng.Engine), engineID) {
						effectiveModel = strings.TrimSpace(eng.DefaultModel)
						break
					}
				}
			}
			if !isModelInWhitelist(engineID, effectiveModel, allowed) {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"code":           "builder_model_not_allowed",
					"error":          fmt.Sprintf("当前账号仅允许使用以下模型：%s", strings.Join(allowed, "、")),
					"allowed_models": allowed,
				})
				return
			}
		}
		if quota := s.builderQuotaForRequest(r); quota != nil && quota.DailyLimit > 0 && quota.Remaining <= 0 {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"code":  "builder_quota_exceeded",
				"error": fmt.Sprintf("今日 AI 编排次数已用完（%d / %d 次），请明天再试或联系管理员调整配额", quota.UsedToday, quota.DailyLimit),
				"quota": quota,
			})
			return
		}
	}

	projDir := s.projectWorkspaceDir(proj)
	if projDir != "" {
		_ = os.MkdirAll(filepath.Join(projDir, "pipelines"), 0o755)
		_ = os.MkdirAll(filepath.Join(projDir, "reports"), 0o755)
	}
	absWorkDir := projDir
	if absWorkDir != "" {
		if abs, err := filepath.Abs(absWorkDir); err == nil {
			absWorkDir = abs
		}
	}
	var writableDirs []string
	if strings.TrimSpace(s.dataDir) != "" {
		if absData, err := filepath.Abs(s.dataDir); err == nil {
			writableDirs = append(writableDirs, absData)
		} else {
			writableDirs = append(writableDirs, s.dataDir)
		}
	}

	startedBy := builderActorDisplay(u, hasUser)
	runID := newID("brun")
	runCtx, cancel := context.WithCancel(context.Background())
	run := &builderRun{
		id:        runID,
		projectID: proj,
		engine:    engineID,
		model:     modelName,
		effort:    effortName,
		status:    "running",
		startedBy: startedBy,
		startedAt: time.Now().UTC(),
		subs:      make(map[chan builderSSEEvent]struct{}),
		cancel:    cancel,
	}

	if active, ok := s.builderRuns.register(run); !ok {
		cancel()
		activeUser := strings.TrimSpace(active.StartedBy)
		if activeUser == "" {
			activeUser = "其他成员"
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"code":          "builder_busy",
			"error":         fmt.Sprintf("%s 正在使用 %s 编排当前项目，请等待完成或稍后再试", activeUser, active.Engine),
			"active_run_id": active.RunID,
			"active_user":   activeUser,
			"active_engine": active.Engine,
			"started_at":    active.StartedAt,
		})
		return
	}

	beforeSnap := snapshotProjectWorkspace(projDir)

	req := agentshim.RunRequest{
		TaskID:           runID,
		Engine:           engineID,
		Model:            modelName,
		Effort:           effortName,
		Prompt:           prompt,
		WorkDir:          absWorkDir,
		SessionID:        strings.TrimSpace(body.SessionID),
		ApprovalMode:     agentshim.ApprovalModeWorkspaceWrite,
		AllowedTools:     []string{"mcp__chartrun__*", "Read", "Write", "Edit", "Glob", "Grep"},
		WritableDirs:     writableDirs,
		SkipGitRepoCheck: true,
	}

	evCh, err := s.agentRunner.Run(runCtx, req)
	if err != nil {
		cancel()
		run.finish("failed", err.Error(), nil)
		s.builderRuns.releaseProject(proj, runID)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	if hasUser {
		s.builderRuns.recordUserRun(u.Username)
	}
	s.recordAudit(r, proj, "builder.agent_run", "builder", runID, fmt.Sprintf("Started local %s agent run", engineID))

	go func() {
		defer cancel()
		defer s.builderRuns.releaseProject(proj, runID)

		finalStatus := "succeeded"
		finalErr := ""
		var lastExitCode int

		for ev := range evCh {
			ts := ev.Timestamp
			if ts.IsZero() {
				ts = time.Now().UTC()
			}
			if ev.SessionID != "" {
				run.mu.Lock()
				run.sessionID = ev.SessionID
				run.mu.Unlock()
			}
			if ev.Type == agentshim.EventError {
				finalStatus = "failed"
				if ev.Error != "" {
					finalErr = ev.Error
				}
			}
			if ev.Type == agentshim.EventDone {
				lastExitCode = ev.ExitCode
				if ev.ExitCode != 0 && finalStatus == "succeeded" {
					finalStatus = "failed"
				}
				continue
			}

			sseEv := builderSSEEvent{
				Type:      string(ev.Type),
				Engine:    ev.Engine,
				Timestamp: ts.Format(time.RFC3339Nano),
				Text:      ev.Text,
				SessionID: ev.SessionID,
				Tool:      ev.Tool,
				Usage:     ev.Usage,
				Error:     ev.Error,
			}
			run.appendEvent(sseEv)
		}

		if runCtx.Err() == context.Canceled {
			finalStatus = "canceled"
		}

		afterSnap := snapshotProjectWorkspace(projDir)
		diff := diffProjectWorkspace(projDir, beforeSnap, afterSnap)
		if len(diff.ChangedPipelines) > 0 || len(diff.ChangedReports) > 0 {
			run.appendEvent(builderSSEEvent{
				Type:      "workspace_diff",
				Engine:    engineID,
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
				Diff:      diff,
			})
		}

		run.mu.Lock()
		sid := run.sessionID
		durMs := time.Since(run.startedAt).Milliseconds()
		run.mu.Unlock()

		run.appendEvent(builderSSEEvent{
			Type:       "done",
			Engine:     engineID,
			Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
			Status:     finalStatus,
			SessionID:  sid,
			ExitCode:   lastExitCode,
			DurationMs: durMs,
			Error:      finalErr,
			Diff:       diff,
		})
		run.finish(finalStatus, finalErr, diff)
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"run_id":     runID,
		"engine":     engineID,
		"status":     "running",
		"started_at": run.startedAt.Format(time.RFC3339),
	})
}

func (s *Server) handleStreamBuilderRunEvents(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	runID := strings.TrimSpace(chi.URLParam(r, "runId"))
	run, ok := s.builderRuns.get(runID)
	if !ok || run.projectID != proj {
		writeErr(w, http.StatusNotFound, "builder run not found")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE := func(ev builderSSEEvent) bool {
		raw, err := json.Marshal(ev)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	replay, subCh, done := run.subscribe()
	defer run.unsubscribe(subCh)

	for _, ev := range replay {
		if !writeSSE(ev) {
			return
		}
	}
	if done {
		return
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-subCh:
			if !open {
				return
			}
			if !writeSSE(ev) {
				return
			}
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleCancelBuilderRun(w http.ResponseWriter, r *http.Request) {
	proj := s.projectID(r)
	runID := strings.TrimSpace(chi.URLParam(r, "runId"))
	run, ok := s.builderRuns.get(runID)
	if !ok || run.projectID != proj {
		writeErr(w, http.StatusNotFound, "builder run not found")
		return
	}
	run.mu.Lock()
	cancelFn := run.cancel
	alreadyClosed := run.closed
	status := run.status
	run.mu.Unlock()

	if !alreadyClosed && cancelFn != nil {
		cancelFn()
		status = "canceling"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": runID,
		"status": status,
	})
}
