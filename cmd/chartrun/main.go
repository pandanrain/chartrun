package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/pandanrain/chartrun/ee/byok"
	"github.com/pandanrain/chartrun/internal/cache"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/crypto"
	"github.com/pandanrain/chartrun/internal/engine"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/federation"
	"github.com/pandanrain/chartrun/internal/license"
	"github.com/pandanrain/chartrun/internal/mcp"
	"github.com/pandanrain/chartrun/internal/notifier"
	"github.com/pandanrain/chartrun/internal/pii"
	"github.com/pandanrain/chartrun/internal/pro"
	"github.com/pandanrain/chartrun/internal/renderer"
	"github.com/pandanrain/chartrun/internal/report"
	"github.com/pandanrain/chartrun/internal/scheduler"
	"github.com/pandanrain/chartrun/internal/server"
	"github.com/pandanrain/chartrun/internal/sqlguard"
	"github.com/pandanrain/chartrun/internal/store/sqlite"
)

const version = "0.5.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "version", "-v", "--version":
		fmt.Printf("chartrun %s (%s)\n", version, pro.Edition)
	case "init-db":
		runInitDB(os.Args[2:])
	case "dry-run":
		runDryRun(os.Args[2:])
	case "mcp":
		runMCP(os.Args[2:])
	case "serve":
		runServe(os.Args[2:])
	case "preview":
		runPreview(os.Args[2:])
	case "deploy":
		runDeploy(os.Args[2:])
	case "license":
		runLicense(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`Chartrun — Self-hosted deterministic reporting runtime

Usage:
  chartrun version                             Print version and edition (community/pro)
  chartrun init-db [--db PATH]                 Initialize SQLite (WAL) metadata database
  chartrun dry-run --pipeline DIR [flags]      Run a multi-source pipeline (extract + DuckDB + assertions)
  chartrun mcp [flags]                         Start credential-injected MCP sandbox over stdio (local or --server/--token)
  chartrun serve [flags]                       Start production scheduler, API & Web console
  chartrun preview [flags]                     Start local preview server for workspace pipelines
  chartrun deploy --pipeline DIR [flags]       Deploy immutable pipeline snapshot (or --draft in Pro)
  chartrun license <keygen|sign|verify>        Offline Ed25519 Pro license management`)
}

func openCipher() *crypto.AESGCMCipher {
	key := os.Getenv("CHARTRUN_MASTER_KEY")
	if strings.TrimSpace(key) == "" {
		key = "chartrun-dev-insecure-default-key"
	}
	c, err := crypto.NewAESGCMCipherFromPassphrase(key)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init cipher failed: %v\n", err)
		os.Exit(1)
	}
	return c
}

func runInitDB(args []string) {
	fs := flag.NewFlagSet("init-db", flag.ExitOnError)
	dbPath := fs.String("db", ".chartrun/chartrun.db", "Path to SQLite metadata database")
	_ = fs.Parse(args)

	store, err := sqlite.Open(context.Background(), *dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init-db failed: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	abs, _ := filepath.Abs(*dbPath)
	fmt.Printf("Initialized Chartrun SQLite (WAL) store at %s\n", abs)
}

func runDryRun(args []string) {
	fs := flag.NewFlagSet("dry-run", flag.ExitOnError)
	pipelineDir := fs.String("pipeline", "", "Directory containing pipeline manifest.yaml")
	cacheDir := fs.String("cache-dir", ".chartrun/cache", "Local Parquet partition cache directory")
	bypassCache := fs.Bool("no-cache", false, "Bypass incremental partition cache")
	previewLimit := fs.Int("limit", 20, "Maximum preview rows to print")
	jsonOut := fs.Bool("json", false, "Output raw JSON instead of human-readable table")

	sourceType := fs.String("type", "script", "Single-extract source type: sqlite|csv|script")
	scriptDir := fs.String("script-dir", "", "Directory containing extractor.yaml (for type=script)")
	csvPath := fs.String("csv", "", "Path to CSV file (for type=csv)")
	sqlitePath := fs.String("sqlite", "", "Path to SQLite file (for type=sqlite)")
	query := fs.String("sql", "", "Read-only SQL query (for type=sqlite)")
	paramsStr := fs.String("params", "{}", "JSON object of extract/pipeline parameters")
	outPath := fs.String("out", "", "Output Parquet file path")
	_ = fs.Parse(args)

	var params map[string]any
	if err := json.Unmarshal([]byte(*paramsStr), &params); err != nil {
		fmt.Fprintf(os.Stderr, "invalid --params JSON: %v\n", err)
		os.Exit(1)
	}

	reg := extractor.NewDefaultRegistry(sqlguard.New())

	if *pipelineDir != "" {
		manifest, err := engine.LoadPipelineManifest(*pipelineDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load pipeline failed: %v\n", err)
			os.Exit(1)
		}
		eng := engine.New(reg, cache.NewPartitionCache(*cacheDir), federation.NewDuckDBEngine())
		res, err := eng.RunPipeline(context.Background(), contract.PipelineRunRequest{
			Manifest:     manifest,
			Params:       params,
			SandboxMode:  true,
			OutputPath:   *outPath,
			PreviewLimit: *previewLimit,
			BypassCache:  *bypassCache,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "pipeline dry-run failed: %v\n", err)
			os.Exit(1)
		}
		if *jsonOut {
			out, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(out))
			return
		}
		printDryRunTable(res)
		return
	}

	dest := *outPath
	if dest == "" {
		dest = ".chartrun/dry_run.parquet"
	}
	req := contract.ExtractRequest{
		DataSource: contract.DataSource{
			ID:     "dry_run_ds",
			Name:   "dry_run",
			Type:   contract.SourceType(*sourceType),
			Config: map[string]any{},
		},
		SandboxMode: true,
		Spec: contract.ExtractSpec{
			Name:   "dry_run",
			Params: params,
		},
	}

	switch contract.SourceType(*sourceType) {
	case contract.SourceScript:
		req.Spec.Script = &contract.ScriptExtractConfig{Dir: *scriptDir}
	case contract.SourceCSV:
		req.Spec.CSV = &contract.CSVExtractConfig{Path: *csvPath}
	case contract.SourceSQLite:
		req.DataSource.Config["path"] = *sqlitePath
		req.Spec.SQL = *query
	default:
		fmt.Fprintf(os.Stderr, "unsupported dry-run type %q\n", *sourceType)
		os.Exit(1)
	}

	res, err := extractor.ExtractToParquet(context.Background(), reg, req, dest)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dry-run failed: %v\n", err)
		os.Exit(1)
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(out))
}

func printDryRunTable(res contract.PipelineRunResult) {
	cacheHits, cacheMisses := 0, 0
	for _, s := range res.Extracts {
		if s.CacheHit {
			cacheHits++
		} else {
			cacheMisses++
		}
	}

	assertStatus := "NONE"
	if len(res.Assertions) > 0 {
		passed, failed, warned := 0, 0, 0
		for _, a := range res.Assertions {
			if a.Passed {
				passed++
			} else if strings.EqualFold(string(a.Severity), "warn") {
				warned++
			} else {
				failed++
			}
		}
		assertStatus = fmt.Sprintf("PASS=%d WARN=%d FAIL=%d", passed, warned, failed)
	}

	fmt.Printf("Pipeline: %s | Rows: %d (showing %d) | Duration: %s | Cache: %d hit / %d miss | Assertions: %s\n",
		res.PipelineName, res.RowCount, len(res.PreviewRows), res.Duration.Round(time.Millisecond),
		cacheHits, cacheMisses, assertStatus)

	if len(res.Columns) == 0 || len(res.PreviewRows) == 0 {
		fmt.Println("(no preview rows)")
		return
	}

	fmt.Println()
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(res.Columns, "\t"))
	seps := make([]string, len(res.Columns))
	for i, c := range res.Columns {
		n := len(c)
		if n < 3 {
			n = 3
		}
		seps[i] = strings.Repeat("-", n)
	}
	fmt.Fprintln(tw, strings.Join(seps, "\t"))

	for _, row := range res.PreviewRows {
		vals := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			if v, ok := row[c]; ok && v != nil {
				vals[i] = fmt.Sprint(v)
			} else {
				vals[i] = ""
			}
		}
		fmt.Fprintln(tw, strings.Join(vals, "\t"))
	}
	_ = tw.Flush()

	if len(res.Assertions) > 0 {
		fmt.Println()
		for _, a := range res.Assertions {
			tag := "PASS"
			if !a.Passed {
				if strings.EqualFold(string(a.Severity), "warn") {
					tag = "WARN"
				} else {
					tag = "FAIL"
				}
			}
			msg := ""
			if a.Message != "" {
				msg = " — " + a.Message
			}
			fmt.Printf("  [%s] %s (%s)%s\n", tag, a.Name, a.Type, msg)
		}
	}
}

func runMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	dbPath := fs.String("db", ".chartrun/chartrun.db", "Path to SQLite metadata database (local mode)")
	workspaceDir := fs.String("workspace", "examples/workspace", "Path to Chartrun workspace directory")
	cacheDir := fs.String("cache-dir", ".chartrun/cache", "Local Parquet cache directory")
	piiMode := fs.String("pii-mode", "mask", "PII redaction mode: mask|hash")
	remoteServer := fs.String("server", os.Getenv("CHARTRUN_SERVER"), "Remote Chartrun server URL (proxy mode, credentials stay on server)")
	remoteToken := fs.String("token", os.Getenv("CHARTRUN_MCP_TOKEN"), "Short-lived read-only Bearer MCP token (chrt_ro_...)")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var store contract.Store
	if strings.TrimSpace(*remoteServer) == "" {
		st, err := sqlite.Open(ctx, *dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
			os.Exit(1)
		}
		defer st.Close()
		store = st
	}

	reg := extractor.NewDefaultRegistry(sqlguard.New())
	eng := engine.New(reg, cache.NewPartitionCache(*cacheDir), federation.NewDuckDBEngine())
	srv := mcp.NewServer(mcp.Config{
		Store:           store,
		Cipher:          openCipher(),
		Registry:        reg,
		Engine:          eng,
		Redactor:        pii.NewDefaultRedactor(pii.Mode(*piiMode)),
		WorkspaceDir:    *workspaceDir,
		RemoteServerURL: *remoteServer,
		RemoteToken:     *remoteToken,
	})
	if err := srv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "mcp server stopped: %v\n", err)
		os.Exit(1)
	}
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "HTTP listen address")
	dbPath := fs.String("db", ".chartrun/chartrun.db", "Path to SQLite metadata database")
	workspaceDir := fs.String("workspace", "examples/workspace", "Path to Chartrun workspace directory")
	cacheDir := fs.String("cache-dir", ".chartrun/cache", "Local Parquet cache directory")
	_ = fs.Parse(args)

	startHTTPServer(*addr, *dbPath, *workspaceDir, *cacheDir, true)
}

func runPreview(args []string) {
	fs := flag.NewFlagSet("preview", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "Local preview listen address")
	dbPath := fs.String("db", ".chartrun/chartrun.db", "Path to SQLite metadata database")
	workspaceDir := fs.String("workspace", "examples/workspace", "Path to Chartrun workspace directory")
	cacheDir := fs.String("cache-dir", ".chartrun/cache", "Local Parquet cache directory")
	_ = fs.Parse(args)

	fmt.Printf("Chartrun local preview ready at http://%s\n", *addr)
	fmt.Printf("Frameless render canvas: http://%s/_internal/render-frame?pipeline=daily_channel_roi\n", *addr)
	startHTTPServer(*addr, *dbPath, *workspaceDir, *cacheDir, false)
}

func startHTTPServer(addr, dbPath, workspaceDir, cacheDir string, enableScheduler bool) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	cipher := openCipher()
	gate, err := pro.NewGate(os.Getenv("CHARTRUN_LICENSE_KEY"), os.Getenv("CHARTRUN_LICENSE_PUBKEY"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: pro license verification failed (%v); running with Pro features disabled\n", err)
		gate, _ = pro.NewGate("", "")
	}

	reg := extractor.NewDefaultRegistry(sqlguard.New())
	eng := engine.New(reg, cache.NewPartitionCache(cacheDir), federation.NewDuckDBEngine())
	chromiumPool := renderer.NewChromiumPool("", 2, 25*time.Second)
	baseURL := localBaseURL(addr)

	if enableScheduler {
		sched := scheduler.New()
		registerSinglePipelineJobs(sched, store, cipher, eng, workspaceDir, baseURL)
		registerReportJobs(ctx, sched, store, cipher, reg, eng, gate, chromiumPool, workspaceDir, baseURL)
		go sched.Start(ctx)
	}

	srv := server.New(server.Config{
		Store:        store,
		Cipher:       cipher,
		Registry:     reg,
		Engine:       eng,
		ProGate:      gate,
		Renderer:     chromiumPool,
		WorkspaceDir: workspaceDir,
		PublicURL:    baseURL,
	})

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	fmt.Printf("Chartrun %s (%s) listening on %s\n", version, pro.Edition, addr)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func localBaseURL(addr string) string {
	if env := strings.TrimSpace(os.Getenv("CHARTRUN_PUBLIC_URL")); env != "" {
		return strings.TrimRight(env, "/")
	}
	if strings.HasPrefix(addr, ":") {
		return "http://127.0.0.1" + addr
	}
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		return strings.TrimRight(addr, "/")
	}
	return "http://" + addr
}

// registerSinglePipelineJobs schedules Community-tier single-pipeline Cron jobs defined in pipelines/*/manifest.yaml.
func registerSinglePipelineJobs(
	sched *scheduler.Scheduler,
	store contract.Store,
	cipher contract.SecretCipher,
	eng *engine.Engine,
	workspaceDir string,
	baseURL string,
) {
	if strings.TrimSpace(workspaceDir) == "" {
		return
	}
	entries, err := os.ReadDir(filepath.Join(workspaceDir, "pipelines"))
	if err != nil {
		return
	}
	registered := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid := e.Name()
		m, err := engine.LoadPipelineManifest(filepath.Join(workspaceDir, "pipelines", pid))
		if err != nil || strings.TrimSpace(m.Schedule) == "" {
			continue
		}
		if m.Enabled != nil && !*m.Enabled {
			continue
		}
		cronSpec, err := scheduler.ParseCron(m.Schedule)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: pipeline %q invalid cron %q: %v\n", pid, m.Schedule, err)
			continue
		}
		webhookURL := strings.TrimSpace(m.WebhookURL)
		pipelineName := m.Name
		if pipelineName == "" {
			pipelineName = pid
		}
		sched.Upsert(scheduler.Job{
			ID:      "pipeline:" + pid,
			Spec:    cronSpec,
			Enabled: true,
			Run: func(runCtx context.Context) error {
				return executeScheduledSinglePipeline(runCtx, pid, pipelineName, webhookURL, store, cipher, eng, workspaceDir, baseURL)
			},
		})
		registered++
	}
	if registered > 0 {
		fmt.Printf("Scheduler registered %d single-pipeline Cron job(s) from %s/pipelines\n", registered, workspaceDir)
	}
}

func executeScheduledSinglePipeline(
	ctx context.Context,
	pid, pipelineName, webhookURL string,
	store contract.Store,
	cipher contract.SecretCipher,
	eng *engine.Engine,
	workspaceDir, baseURL string,
) error {
	manifest, verNum, err := resolveScheduledManifest(ctx, store, workspaceDir, pid)
	if err != nil {
		return err
	}
	sources, secrets := loadEnabledDataSources(ctx, store, cipher)

	runID := fmt.Sprintf("cron_%s_%d", pid, time.Now().UTC().UnixNano())
	started := time.Now().UTC()
	_ = store.Runs().Create(ctx, contract.RunRecord{
		ID:         runID,
		PipelineID: pid,
		Version:    verNum,
		Trigger:    "cron",
		Status:     contract.RunRunning,
		ParamsJSON: "{}",
		StartedAt:  started,
	})

	snapPath := filepath.Join(".chartrun", "snapshots", pid, runID+".parquet")
	res, runErr := eng.RunPipeline(ctx, contract.PipelineRunRequest{
		Manifest:     manifest,
		DataSources:  sources,
		Secrets:      secrets,
		OutputPath:   snapPath,
		PreviewLimit: 50,
	})
	finished := time.Now().UTC()
	rec := contract.RunRecord{
		ID:           runID,
		Status:       contract.RunSucceeded,
		SnapshotPath: res.OutputPath,
		RowCount:     res.RowCount,
		DurationMs:   finished.Sub(started).Milliseconds(),
		FinishedAt:   &finished,
	}
	var warnings []string
	if runErr != nil {
		rec.Status = contract.RunFailed
		rec.ErrorMessage = runErr.Error()
		warnings = append(warnings, runErr.Error())
	} else {
		for _, a := range res.Assertions {
			if !a.Passed {
				warnings = append(warnings, fmt.Sprintf("%s: %s", a.Name, a.Message))
			}
		}
	}
	_ = store.Runs().Update(ctx, rec)

	if webhookURL != "" {
		sender := &notifier.WebhookSender{Kind: "webhook", URL: webhookURL}
		_ = sender.Send(ctx, notifier.Message{
			Title:       pipelineName,
			Summary:     fmt.Sprintf("Scheduled pipeline %s finished (%s)", pid, rec.Status),
			PreviewURL:  fmt.Sprintf("%s/_internal/render-frame?pipeline=%s", baseURL, pid),
			Warnings:    warnings,
			RowCount:    res.RowCount,
			DurationMs:  rec.DurationMs,
			GeneratedAt: finished,
		})
	}
	return runErr
}

func registerReportJobs(
	_ context.Context,
	sched *scheduler.Scheduler,
	store contract.Store,
	cipher contract.SecretCipher,
	reg contract.ExtractorRegistry,
	eng *engine.Engine,
	gate *pro.Gate,
	chromiumPool *renderer.ChromiumPool,
	workspaceDir string,
	baseURL string,
) {
	specs, err := report.LoadWorkspaceReports(workspaceDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: load workspace reports failed: %v\n", err)
		return
	}
	attributor := byok.New(byok.Config{})

	registered := 0
	for _, spec := range specs {
		if !spec.Enabled || strings.TrimSpace(spec.Schedule) == "" {
			continue
		}
		if len(spec.Panels) > 1 && !gate.Allow("multi_report") {
			fmt.Fprintf(os.Stderr, "report %q: skipping multi-panel report (%d panels require Chartrun Pro)\n", spec.Name, len(spec.Panels))
			continue
		}
		cronSpec, err := scheduler.ParseCron(spec.Schedule)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: report %q invalid cron %q: %v\n", spec.Name, spec.Schedule, err)
			continue
		}
		reportSpec := spec
		sched.Upsert(scheduler.Job{
			ID:      "report:" + reportSpec.Name,
			Spec:    cronSpec,
			Enabled: true,
			Run: func(runCtx context.Context) error {
				return executeScheduledReport(runCtx, reportSpec, store, cipher, reg, eng, gate, chromiumPool, attributor, workspaceDir, baseURL)
			},
		})
		registered++
	}
	if registered > 0 {
		fmt.Printf("Scheduler registered %d report job(s) from %s/reports\n", registered, workspaceDir)
	}
}

func executeScheduledReport(
	ctx context.Context,
	spec report.ReportSpec,
	store contract.Store,
	cipher contract.SecretCipher,
	reg contract.ExtractorRegistry,
	eng *engine.Engine,
	gate *pro.Gate,
	chromiumPool *renderer.ChromiumPool,
	attributor *byok.Attributor,
	workspaceDir string,
	baseURL string,
) error {
	started := time.Now().UTC()

	// 1. Optional Pro readiness_sensor probe before executing panels.
	if spec.ReadinessSensor != nil {
		if gate.Allow("readiness_sensor") {
			sensor := spec.ReadinessSensor
			probeFn := func(probeCtx context.Context) (bool, error) {
				return runReadinessProbe(probeCtx, store, cipher, reg, *sensor)
			}
			backoff := time.Duration(sensor.InitialBackoffSec) * time.Second
			if err := report.WaitReadiness(ctx, probeFn, sensor.MaxRetries, backoff); err != nil {
				fmt.Fprintf(os.Stderr, "report %q readiness sensor failed: %v\n", spec.Name, err)
				return err
			}
		} else {
			fmt.Fprintf(os.Stderr, "report %q: skipping readiness_sensor (requires Chartrun Pro)\n", spec.Name)
		}
	}

	// 2. Load enabled datasources & decrypted secrets once for all panels.
	sources, secrets := loadEnabledDataSources(ctx, store, cipher)

	// 3. Execute each panel deterministically and record snapshots.
	var totalRows int64
	var warnings []string
	var firstPanelID string
	var warnSampleRows []map[string]any
	for _, panel := range spec.Panels {
		if firstPanelID == "" {
			firstPanelID = panel.PipelineID
		}
		manifest, verNum, err := resolveScheduledManifest(ctx, store, workspaceDir, panel.PipelineID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: load failed (%v)", panel.PipelineID, err))
			continue
		}
		runID := fmt.Sprintf("cron_%s_%d", panel.PipelineID, time.Now().UTC().UnixNano())
		pStart := time.Now().UTC()
		paramsBytes, _ := json.Marshal(panel.Params)
		_ = store.Runs().Create(ctx, contract.RunRecord{
			ID:         runID,
			PipelineID: panel.PipelineID,
			Version:    verNum,
			Trigger:    "cron",
			Status:     contract.RunRunning,
			ParamsJSON: string(paramsBytes),
			StartedAt:  pStart,
		})

		snapPath := filepath.Join(".chartrun", "snapshots", panel.PipelineID, runID+".parquet")
		res, runErr := eng.RunPipeline(ctx, contract.PipelineRunRequest{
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
		if runErr != nil {
			rec.Status = contract.RunFailed
			rec.ErrorMessage = runErr.Error()
			warnings = append(warnings, fmt.Sprintf("%s: run failed (%v)", panel.PipelineID, runErr))
		} else {
			totalRows += res.RowCount
			for _, a := range res.Assertions {
				if !a.Passed {
					warnings = append(warnings, fmt.Sprintf("%s/%s: %s", panel.PipelineID, a.Name, a.Message))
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
		_ = store.Runs().Update(ctx, rec)
	}

	// 4. Optional Pro BYOK anomaly attribution when assertion warnings fire.
	summary := fmt.Sprintf("Executed %d panel(s) deterministically", len(spec.Panels))
	if len(warnings) > 0 && gate.Allow("byok_attribution") && attributor != nil && attributor.Enabled() {
		if note, err := attributor.Explain(ctx, byok.AttributionRequest{
			ReportName:   spec.Name,
			PipelineName: firstPanelID,
			Warnings:     warnings,
			SampleRows:   warnSampleRows,
		}); err == nil && note != "" {
			summary += "\nAI Attribution (BYOK): " + note
		}
	}

	// 5. Optional Pro Headless Chromium PNG / PDF render if any notify target requests it.
	var renderedPNGPath string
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
	if (wantsPNG || wantsPDF) && firstPanelID != "" && gate.Allow("chromium_push") {
		frameURL := fmt.Sprintf("%s/_internal/render-frame?pipeline=%s", baseURL, firstPanelID)
		outDir := filepath.Join(".chartrun", "snapshots", "reports")
		_ = os.MkdirAll(outDir, 0o755)
		if wantsPNG {
			if b, err := chromiumPool.RenderPNG(ctx, frameURL, 1200, 675); err == nil {
				pngBytes = b
				renderedPNGPath = filepath.Join(outDir, fmt.Sprintf("%s_%d.png", spec.Name, time.Now().UTC().Unix()))
				_ = os.WriteFile(renderedPNGPath, b, 0o644)
			} else {
				fmt.Fprintf(os.Stderr, "report %q chromium PNG skipped: %v\n", spec.Name, err)
			}
		}
		if wantsPDF {
			if b, err := chromiumPool.RenderPDF(ctx, frameURL); err == nil {
				pdfBytes = b
				_ = os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%s_%d.pdf", spec.Name, time.Now().UTC().Unix())), b, 0o644)
			} else {
				fmt.Fprintf(os.Stderr, "report %q chromium PDF skipped: %v\n", spec.Name, err)
			}
		}
	}

	// 6. Dispatch notifications (plain webhook in Community; Slack/Feishu/Email gated to Pro).
	title := spec.Title
	if title == "" {
		title = spec.Name
	}
	msg := notifier.Message{
		Title:          title,
		Summary:        summary,
		PreviewURL:     fmt.Sprintf("%s/_internal/render-frame?pipeline=%s", baseURL, firstPanelID),
		ImageURL:       renderedPNGPath,
		ImageBytes:     pngBytes,
		PDFBytes:       pdfBytes,
		AttachmentName: spec.Name + ".png",
		Warnings:       warnings,
		RowCount:       totalRows,
		DurationMs:     time.Since(started).Milliseconds(),
		GeneratedAt:    time.Now().UTC(),
	}
	for _, target := range spec.Notify {
		if target.OnWarnOnly && len(warnings) == 0 {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(target.Type))
		if kind != "" && kind != "webhook" && !gate.Allow("im_push") {
			fmt.Fprintf(os.Stderr, "report %q: skipping %s push (requires Chartrun Pro; plain webhook is free)\n", spec.Name, kind)
			continue
		}

		if kind == "email" {
			var recips []string
			for _, r := range strings.Split(target.Channel, ",") {
				if s := strings.TrimSpace(r); s != "" {
					recips = append(recips, s)
				}
			}
			if err := notifier.NewSMTPSenderFromEnv(recips).Send(ctx, msg); err != nil {
				fmt.Fprintf(os.Stderr, "report %q email notify failed: %v\n", spec.Name, err)
			}
			continue
		}

		// Optional platform native image/file uploads when bot credentials are configured.
		targetMsg := msg
		if (kind == "feishu" || kind == "lark") && len(pngBytes) > 0 {
			if appID, appSec := os.Getenv("CHARTRUN_FEISHU_APP_ID"), os.Getenv("CHARTRUN_FEISHU_APP_SECRET"); appID != "" && appSec != "" {
				if imgKey, err := notifier.UploadFeishuImage(ctx, nil, appID, appSec, pngBytes); err == nil {
					targetMsg.ImageKey = imgKey
				}
			}
		}
		if kind == "slack" && target.Channel != "" {
			if botTok := os.Getenv("CHARTRUN_SLACK_BOT_TOKEN"); botTok != "" {
				if len(pngBytes) > 0 {
					_ = notifier.UploadSlackFile(ctx, nil, botTok, target.Channel, spec.Name+".png", pngBytes, title+" — "+summary)
				}
				if len(pdfBytes) > 0 {
					_ = notifier.UploadSlackFile(ctx, nil, botTok, target.Channel, spec.Name+".pdf", pdfBytes, title+" (PDF)")
				}
			}
		}

		if strings.TrimSpace(target.URL) == "" {
			continue
		}
		sender := &notifier.WebhookSender{Kind: target.Type, URL: target.URL}
		if err := sender.Send(ctx, targetMsg); err != nil {
			fmt.Fprintf(os.Stderr, "report %q notify (%s) failed: %v\n", spec.Name, target.Type, err)
		}
	}
	return nil
}

func loadEnabledDataSources(ctx context.Context, store contract.Store, cipher contract.SecretCipher) (map[string]contract.DataSource, map[string]map[string]string) {
	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if store == nil {
		return sources, secrets
	}
	if list, err := store.DataSources().List(ctx); err == nil {
		for _, ds := range list {
			if !ds.Enabled {
				continue
			}
			sources[ds.Name] = ds
			if ds.EncryptedSecrets != "" && cipher != nil {
				if dec, err := cipher.DecryptMap(ds.EncryptedSecrets); err == nil {
					secrets[ds.Name] = dec
				}
			}
		}
	}
	return sources, secrets
}

func resolveScheduledManifest(ctx context.Context, store contract.Store, workspaceDir, pid string) (contract.PipelineManifest, int, error) {
	if pv, err := store.Pipelines().GetActiveVersion(ctx, pid); err == nil {
		if bundle, bErr := engine.UnmarshalBundle(pv.ManifestYAML); bErr == nil {
			if bundle.Manifest.Name == "" {
				bundle.Manifest.Name = pid
			}
			return bundle.Manifest, pv.Version, nil
		}
	}
	m, err := engine.LoadPipelineManifest(filepath.Join(workspaceDir, "pipelines", pid))
	return m, 0, err
}

func runReadinessProbe(
	ctx context.Context,
	store contract.Store,
	cipher contract.SecretCipher,
	reg contract.ExtractorRegistry,
	sensor report.SensorSpec,
) (bool, error) {
	ds, err := store.DataSources().GetByName(ctx, sensor.SourceRef)
	if err != nil {
		return false, err
	}
	var secrets map[string]string
	if ds.EncryptedSecrets != "" && cipher != nil {
		secrets, err = cipher.DecryptMap(ds.EncryptedSecrets)
		if err != nil {
			return false, err
		}
	}
	ext, err := reg.Get(ds.Type)
	if err != nil {
		return false, err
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
		return false, err
	}
	defer stream.Close()
	if !stream.Next() {
		return false, stream.Err()
	}
	rec := stream.Record()
	if len(rec) == 0 {
		return false, nil
	}
	val, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(rec[0])), 10, 64)
	if err != nil {
		return false, fmt.Errorf("readiness probe returned non-integer %v", rec[0])
	}
	return val >= sensor.ExpectedMin, nil
}

func runDeploy(args []string) {
	fs := flag.NewFlagSet("deploy", flag.ExitOnError)
	pipelineDir := fs.String("pipeline", "", "Directory containing manifest.yaml")
	serverURL := fs.String("server", "http://127.0.0.1:8080", "Target Chartrun server URL")
	draft := fs.Bool("draft", false, "Deploy as draft for Web UI approval (Pro)")
	author := fs.String("by", os.Getenv("USER"), "Deployer identifier")
	_ = fs.Parse(args)

	if strings.TrimSpace(*pipelineDir) == "" {
		fmt.Fprintln(os.Stderr, "deploy requires --pipeline <dir>")
		os.Exit(1)
	}
	bundle, err := engine.LoadPipelineBundle(*pipelineDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load pipeline bundle failed: %v\n", err)
		os.Exit(1)
	}
	bundleYAML, err := engine.MarshalBundle(bundle)
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal pipeline bundle failed: %v\n", err)
		os.Exit(1)
	}
	pid := filepath.Base(filepath.Clean(*pipelineDir))

	payload, _ := json.Marshal(map[string]any{
		"manifest_yaml": bundleYAML,
		"created_by":    *author,
		"draft":         *draft,
	})
	endpoint := fmt.Sprintf("%s/api/v1/pipelines/%s/deploy", strings.TrimRight(*serverURL, "/"), pid)
	resp, err := http.Post(endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintf(os.Stderr, "deploy request failed: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		fmt.Fprintf(os.Stderr, "deploy rejected (HTTP %d): %s\n", resp.StatusCode, string(body))
		os.Exit(1)
	}
	fmt.Println(string(body))
}

func runLicense(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: chartrun license <keygen|sign|verify>")
		os.Exit(1)
	}
	switch args[0] {
	case "keygen":
		pub, priv, err := license.GenerateKeyPair()
		if err != nil {
			fmt.Fprintf(os.Stderr, "keygen failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("PUBLIC_KEY=%s\nPRIVATE_KEY=%s\n", pub, priv)
	case "sign":
		fs := flag.NewFlagSet("license sign", flag.ExitOnError)
		priv := fs.String("priv", os.Getenv("CHARTRUN_LICENSE_PRIVKEY"), "Base64 Ed25519 private key")
		customer := fs.String("customer", "", "Customer name")
		tier := fs.String("tier", "pro_perpetual", "License tier")
		features := fs.String("features", "*", "Comma-separated features or '*'")
		_ = fs.Parse(args[1:])
		if *priv == "" || *customer == "" {
			fmt.Fprintln(os.Stderr, "sign requires --priv and --customer")
			os.Exit(1)
		}
		now := time.Now().UTC()
		key, err := license.Sign(license.Claims{
			LicenseID:  fmt.Sprintf("lic_%d", now.Unix()),
			Customer:   *customer,
			Tier:       *tier,
			Features:   strings.Split(*features, ","),
			IssuedAt:   now,
			UpdatesEnd: now.AddDate(1, 0, 0),
		}, *priv)
		if err != nil {
			fmt.Fprintf(os.Stderr, "sign failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(key)
	case "verify":
		fs := flag.NewFlagSet("license verify", flag.ExitOnError)
		pub := fs.String("pub", os.Getenv("CHARTRUN_LICENSE_PUBKEY"), "Base64 Ed25519 public key")
		key := fs.String("key", os.Getenv("CHARTRUN_LICENSE_KEY"), "CHRT-PRO-... license key")
		_ = fs.Parse(args[1:])
		claims, err := license.Verify(*key, *pub, time.Now().UTC())
		if err != nil {
			fmt.Fprintf(os.Stderr, "verify failed: %v\n", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(claims, "", "  ")
		fmt.Println(string(out))
	default:
		fmt.Fprintf(os.Stderr, "unknown license subcommand %q\n", args[0])
		os.Exit(1)
	}
}
