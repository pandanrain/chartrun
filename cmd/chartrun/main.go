package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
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
	"github.com/pandanrain/chartrun/internal/workspace"
)

var version = "v0.1.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "help", "-h", "--help":
		printUsage()
	case "version", "-v", "--version":
		fmt.Printf("chartrun %s (%s)\n", version, pro.Edition)
	case "init":
		runInit(os.Args[2:])
	case "uninstall":
		runUninstall(os.Args[2:])
	case "start":
		runStart(os.Args[2:])
	case "stop":
		runStop(os.Args[2:])
	case "status":
		runStatus(os.Args[2:])
	case "logs":
		runLogs(os.Args[2:])
	case "preview":
		runPreview(os.Args[2:])
	case "dry-run":
		runDryRun(os.Args[2:])
	case "deploy":
		runDeploy(os.Args[2:])
	case "mcp":
		runMCP(os.Args[2:])
	case "source":
		runSource(os.Args[2:])
	case "reset-password":
		runResetPassword(os.Args[2:])
	case "init-db":
		runInitDB(os.Args[2:])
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

Server (Dashboard & Scheduler):
  chartrun init [--project P] [-y] [--no-mcp]  Initialize ~/.chartrun & auto-connect local Coding Agents
  chartrun start [-d] [--addr 127.0.0.1:8080]  Start dashboard & scheduler (add -d for background)
  chartrun stop                                Stop background Chartrun server
  chartrun status                              Check server health, PID, and dashboard URL
  chartrun logs [-n 80]                        View recent server logs
  chartrun reset-password [--password NEW]     Reset Web Console admin password & invalidate sessions
  chartrun uninstall [--keep-data] [-y]        Stop server, clean MCP configs & remove ~/.chartrun

Developer (Pipelines — also available in Web Releases UI):
  chartrun dry-run --pipeline DIR [flags]      Run pipeline locally and verify assertions (0 tokens)
  chartrun preview [--addr 127.0.0.1:8080]     Start local preview server (scheduler disabled)
  chartrun deploy --pipeline DIR [--project P] Deploy immutable pipeline version (--draft for Pro)

Internal / Advanced:
  chartrun mcp [install|flags]                 MCP stdio sandbox for Coding Agents (--project P)
  chartrun source <list|add|test>              Manage encrypted datasources via CLI (--project P)
  chartrun license <keygen|sign|verify>        Offline Ed25519 Pro license management
  chartrun version                             Print version and edition (community/pro)`)
}

func ensureMasterKeyFile(homeDir string) (string, bool, error) {
	keyPath := filepath.Join(homeDir, "master.key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		if k := strings.TrimSpace(string(raw)); k != "" {
			return k, false, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", false, err
	}
	key := hex.EncodeToString(buf)
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return "", false, err
	}
	if err := os.WriteFile(keyPath, []byte(key+"\n"), 0o600); err != nil {
		return "", false, err
	}
	return key, true, nil
}

func openCipher() *crypto.AESGCMCipher {
	key := strings.TrimSpace(os.Getenv("CHARTRUN_MASTER_KEY"))
	if key == "" {
		loaded, _, err := ensureMasterKeyFile(defaultHomeDir())
		if err != nil || loaded == "" {
			fmt.Fprintf(os.Stderr, "init master key failed (set CHARTRUN_MASTER_KEY or ensure ~/.chartrun/master.key is writable): %v\n", err)
			os.Exit(1)
		}
		key = loaded
	}
	c, err := crypto.NewAESGCMCipherFromPassphrase(key)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init cipher failed: %v\n", err)
		os.Exit(1)
	}
	return c
}

func defaultProjectFlag() string {
	return contract.NormalizeProjectID(os.Getenv("CHARTRUN_PROJECT"))
}

func runInitDB(args []string) {
	fs := flag.NewFlagSet("init-db", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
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
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database (for encrypted datasources)")
	projectID := fs.String("project", "", "Business project ID (interactive when multiple projects exist)")
	cacheDir := fs.String("cache-dir", defaultCacheDir(), "Local Parquet partition cache directory")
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
		var sources map[string]contract.DataSource
		var secrets map[string]map[string]string
		if _, statErr := os.Stat(*dbPath); statErr == nil {
			if st, openErr := sqlite.Open(context.Background(), *dbPath); openErr == nil {
				defer st.Close()
				proj := promptProject(context.Background(), st, "", *projectID, false, false)
				sources, secrets = loadEnabledDataSources(context.Background(), st, openCipher(), proj)
			}
		}
		eng := engine.New(reg, cache.NewPartitionCache(*cacheDir), federation.NewDuckDBEngine())
		res, err := eng.RunPipeline(context.Background(), contract.PipelineRunRequest{
			Manifest:     manifest,
			DataSources:  sources,
			Secrets:      secrets,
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
		dest = filepath.Join(defaultHomeDir(), "dry_run.parquet")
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
	if len(args) > 0 && args[0] == "install" {
		runMCPInstall(args[1:])
		return
	}
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database (local mode)")
	workspaceDir := fs.String("workspace", defaultWorkspaceDir(), "Path to Chartrun workspace directory")
	projectID := fs.String("project", defaultProjectFlag(), "Default business project ID")
	cacheDir := fs.String("cache-dir", defaultCacheDir(), "Local Parquet cache directory")
	piiMode := fs.String("pii-mode", "mask", "PII redaction mode: mask|hash")
	remoteServer := fs.String("server", os.Getenv("CHARTRUN_SERVER"), "Remote Chartrun server URL (proxy mode, credentials stay on server)")
	remoteToken := fs.String("token", os.Getenv("CHARTRUN_MCP_TOKEN"), "Short-lived read-only Bearer MCP token (chrt_ro_...)")
	_ = fs.Parse(args)

	ensureWorkspaceExists(*workspaceDir)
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
		DefaultProject:  *projectID,
		RemoteServerURL: *remoteServer,
		RemoteToken:     *remoteToken,
	})
	if err := srv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "mcp server stopped: %v\n", err)
		os.Exit(1)
	}
}

func runPreview(args []string) {
	fs := flag.NewFlagSet("preview", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "Local preview listen address")
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	workspaceDir := fs.String("workspace", defaultWorkspaceDir(), "Path to Chartrun workspace directory")
	cacheDir := fs.String("cache-dir", defaultCacheDir(), "Local Parquet cache directory")
	_ = fs.Parse(args)

	fmt.Printf("Chartrun local preview ready at http://%s\n", *addr)
	fmt.Printf("Frameless render canvas: http://%s/_internal/render-frame?pipeline=daily_channel_roi\n", *addr)
	startHTTPServer(*addr, *dbPath, *workspaceDir, *cacheDir, false)
}

func startHTTPServer(addr, dbPath, workspaceDir, cacheDir string, enableScheduler bool) {
	ensureWorkspaceExists(workspaceDir)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	cipher := openCipher()
	dataDir := dataDirForDB(dbPath)
	licKey := strings.TrimSpace(os.Getenv("CHARTRUN_LICENSE_KEY"))
	if licKey == "" {
		if b, rErr := os.ReadFile(filepath.Join(dataDir, "license.key")); rErr == nil {
			licKey = strings.TrimSpace(string(b))
		}
	}
	licPub := ""
	if !pro.HasBuiltinPublicKey() {
		licPub = strings.TrimSpace(os.Getenv("CHARTRUN_LICENSE_PUBKEY"))
		if licPub == "" {
			if b, rErr := os.ReadFile(filepath.Join(dataDir, "license.pub")); rErr == nil {
				licPub = strings.TrimSpace(string(b))
			}
		}
	}
	gate, err := pro.NewGate(licKey, licPub)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: pro license verification failed (%v); running with Pro features disabled\n", err)
		gate, _ = pro.NewGate("", "")
	}

	reg := extractor.NewDefaultRegistry(sqlguard.New())
	eng := engine.New(reg, cache.NewPartitionCache(cacheDir), federation.NewDuckDBEngine())
	chromiumPool := renderer.NewChromiumPool("", 2, 25*time.Second)
	baseURL := localBaseURL(addr)

	var srv *server.Server
	var onScheduleChange func()
	var sched *scheduler.Scheduler
	if enableScheduler {
		sched = scheduler.New()
		onScheduleChange = func() {
			activeGate := gate
			if srv != nil && srv.ProGate() != nil {
				activeGate = srv.ProGate()
			}
			sched.ClearAll()
			projectIDs := []string{contract.DefaultProjectID}
			if list, lErr := store.Projects().List(context.Background()); lErr == nil && len(list) > 0 {
				projectIDs = make([]string, 0, len(list))
				for _, p := range list {
					projectIDs = append(projectIDs, p.ID)
				}
			}
			for _, proj := range projectIDs {
				var managedPipelines map[string]bool
				if srv != nil {
					managedPipelines = registerReportJobs(sched, srv, workspaceDir, proj, dataDir)
				}
				registerSinglePipelineJobs(sched, store, cipher, eng, activeGate, workspaceDir, proj, dataDir, baseURL, managedPipelines)
			}
		}
	}

	srv = server.New(server.Config{
		Store:            store,
		Cipher:           cipher,
		Registry:         reg,
		Engine:           eng,
		ProGate:          gate,
		Renderer:         chromiumPool,
		WorkspaceDir:     workspaceDir,
		DataDir:          dataDir,
		DBPath:           dbPath,
		PublicURL:        baseURL,
		OnScheduleChange: onScheduleChange,
	})
	srv.WarmupBuilderEngines()
	if enableScheduler {
		onScheduleChange()
		go sched.Start(ctx)
	}

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		srv.Close()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}

	// Record PID only after the TCP port is successfully bound, so a failed `chartrun start`
	// never overwrites or deletes the PID file of an already-running instance.
	pidPath := pidFilePath(dataDir)
	myPID := strconv.Itoa(os.Getpid())
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.WriteFile(pidPath, []byte(myPID+"\n"), 0o644)
	defer func() {
		if raw, rErr := os.ReadFile(pidPath); rErr == nil && strings.TrimSpace(string(raw)) == myPID {
			_ = os.Remove(pidPath)
		}
	}()

	fmt.Printf("Chartrun %s (%s) listening on %s\n", version, gate.EditionName(), addr)
	fmt.Printf("  Dashboard : %s\n", baseURL)
	fmt.Printf("  Workspace : %s\n", workspaceDir)
	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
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

func registerSinglePipelineJobs(
	sched *scheduler.Scheduler,
	store contract.Store,
	cipher contract.SecretCipher,
	eng *engine.Engine,
	gate *pro.Gate,
	workspaceDir string,
	projectID string,
	dataDir string,
	baseURL string,
	managedPipelines map[string]bool,
) {
	projDir := workspace.ProjectDir(workspaceDir, projectID)
	if strings.TrimSpace(projDir) == "" {
		return
	}
	entries, err := os.ReadDir(filepath.Join(projDir, "pipelines"))
	if err != nil {
		return
	}
	globalSched := scheduler.LoadDefaultSchedule(dataDir)
	registered := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid := e.Name()
		if managedPipelines[pid] {
			continue
		}
		m, err := engine.LoadPipelineManifest(filepath.Join(projDir, "pipelines", pid))
		if err != nil {
			continue
		}
		effCron, _, active := scheduler.ResolvePipelineSchedule(m.Schedule, m.Enabled, globalSched)
		if !active || effCron == "" {
			continue
		}
		cronSpec, err := scheduler.ParseCron(effCron)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: [%s] pipeline %q invalid cron %q: %v\n", projectID, pid, effCron, err)
			continue
		}
		webhookURL := strings.TrimSpace(m.WebhookURL)
		pipelineName := m.Name
		if pipelineName == "" {
			pipelineName = pid
		}
		proj := projectID
		sched.Upsert(scheduler.Job{
			ID:      proj + ":pipeline:" + pid,
			Spec:    cronSpec,
			Enabled: true,
			Run: func(runCtx context.Context) error {
				return executeScheduledSinglePipeline(runCtx, proj, pid, pipelineName, webhookURL, store, cipher, eng, gate, workspaceDir, dataDir, baseURL)
			},
		})
		registered++
	}
	if registered > 0 {
		fmt.Printf("Scheduler registered %d standalone pipeline Cron job(s) for project %q\n", registered, projectID)
	}
}

func executeScheduledSinglePipeline(
	ctx context.Context,
	projectID, pid, pipelineName, webhookURL string,
	store contract.Store,
	cipher contract.SecretCipher,
	eng *engine.Engine,
	gate *pro.Gate,
	workspaceDir, dataDir, baseURL string,
) error {
	manifest, verNum, err := resolveScheduledManifest(ctx, store, workspaceDir, projectID, pid)
	if err != nil {
		return err
	}
	sources, secrets := loadEnabledDataSources(ctx, store, cipher, projectID)

	runID := fmt.Sprintf("cron_%s_%d", pid, time.Now().UTC().UnixNano())
	started := time.Now().UTC()
	_ = store.Runs().Create(ctx, contract.RunRecord{
		ID:         runID,
		ProjectID:  projectID,
		PipelineID: pid,
		Version:    verNum,
		Trigger:    "cron",
		Status:     contract.RunRunning,
		ParamsJSON: "{}",
		StartedAt:  started,
	})

	snapPath := filepath.Join(dataDir, "snapshots", projectID, pid, runID+".parquet")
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
	if len(warnings) > 0 && gate != nil && gate.Allow("byok_attribution") {
		byokCfg := server.LoadBYOKConfig(dataDir, cipher)
		if attr := byok.New(byokCfg); attr != nil && attr.Enabled() {
			sample := res.PreviewRows
			if len(sample) > 10 {
				sample = sample[:10]
			}
			if note, err := attr.Explain(ctx, byok.AttributionRequest{
				PipelineName: pipelineName,
				Warnings:     warnings,
				SampleRows:   sample,
			}); err == nil && note != "" {
				rec.AttributionNote = note
			}
		}
	}
	_ = store.Runs().Update(ctx, rec)

	if webhookURL != "" {
		failedCount := 0
		summary := "定时图表数据已刷新完成，各项指标与断言正常。"
		if runErr != nil {
			failedCount = 1
			summary = "定时图表执行失败，请及时检查数据源与查询日志。"
		} else if len(warnings) > 0 {
			summary = fmt.Sprintf("定时图表已完成计算，触发 %d 条数据告警，请及时关注。", len(warnings))
		}
		sender := &notifier.WebhookSender{Kind: "webhook", URL: webhookURL}
		if err := sender.Send(ctx, notifier.Message{
			Title:           pipelineName,
			Summary:         summary,
			ProjectID:       projectID,
			PanelCount:      1,
			FailedPanels:    failedCount,
			AttributionNote: rec.AttributionNote,
			ActionText:      "查看图表详情",
			PreviewURL:      server.BuildShareURL(dataDir, baseURL, projectID, "pipeline", pid),
			Warnings:        warnings,
			RowCount:        res.RowCount,
			DurationMs:      rec.DurationMs,
			GeneratedAt:     finished,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "[%s] pipeline %q webhook push failed: %v\n", projectID, pid, err)
		}
	}
	return runErr
}

func registerReportJobs(
	sched *scheduler.Scheduler,
	srv *server.Server,
	workspaceDir string,
	projectID string,
	dataDir string,
) map[string]bool {
	managed := map[string]bool{}
	projDir := workspace.ProjectDir(workspaceDir, projectID)
	specs, err := report.LoadWorkspaceReports(projDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: [%s] load workspace reports failed: %v\n", projectID, err)
		return managed
	}
	globalSched := scheduler.LoadDefaultSchedule(dataDir)
	registered := 0
	for _, spec := range specs {
		for _, p := range spec.Panels {
			if pid := strings.TrimSpace(p.PipelineID); pid != "" {
				managed[pid] = true
			}
		}
		enabled := spec.Enabled
		effCron, _, active := scheduler.ResolvePipelineSchedule(spec.Schedule, &enabled, globalSched)
		if !active || effCron == "" {
			continue
		}
		cronSpec, err := scheduler.ParseCron(effCron)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: [%s] report %q invalid cron %q: %v\n", projectID, spec.Name, effCron, err)
			continue
		}
		reportSpec := spec
		proj := projectID
		sched.Upsert(scheduler.Job{
			ID:      proj + ":report:" + reportSpec.Name,
			Spec:    cronSpec,
			Enabled: true,
			Run: func(runCtx context.Context) error {
				_, runErr := srv.ExecuteReport(runCtx, proj, reportSpec, "cron")
				if runErr != nil {
					fmt.Fprintf(os.Stderr, "[%s] report %q scheduled execution failed: %v\n", proj, reportSpec.Name, runErr)
				}
				return runErr
			},
		})
		registered++
	}
	if registered > 0 {
		fmt.Printf("Scheduler registered %d report job(s) for project %q\n", registered, projectID)
	}
	return managed
}

func loadEnabledDataSources(ctx context.Context, store contract.Store, cipher contract.SecretCipher, projectID string) (map[string]contract.DataSource, map[string]map[string]string) {
	sources := map[string]contract.DataSource{}
	secrets := map[string]map[string]string{}
	if store == nil {
		return sources, secrets
	}
	if list, err := store.DataSources().List(ctx, projectID); err == nil {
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

func resolveScheduledManifest(ctx context.Context, store contract.Store, workspaceDir, projectID, pid string) (contract.PipelineManifest, int, error) {
	if pv, err := store.Pipelines().GetActiveVersion(ctx, projectID, pid); err == nil {
		if bundle, bErr := engine.UnmarshalBundle(pv.ManifestYAML); bErr == nil {
			if bundle.Manifest.Name == "" {
				bundle.Manifest.Name = pid
			}
			return bundle.Manifest, pv.Version, nil
		}
	}
	projDir := workspace.ProjectDir(workspaceDir, projectID)
	m, err := engine.LoadPipelineManifest(filepath.Join(projDir, "pipelines", pid))
	return m, 0, err
}

func runResetPassword(args []string) {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database (used to locate data dir)")
	password := fs.String("password", "", "New admin password (min 8 chars; prompted if omitted)")
	_ = fs.Parse(args)

	newPass := *password
	if newPass == "" {
		reader := bufio.NewReader(os.Stdin)
		fmt.Print("New admin password (min 8 chars): ")
		line1, _ := reader.ReadString('\n')
		newPass = strings.TrimRight(line1, "\r\n")
		fmt.Print("Confirm new admin password: ")
		line2, _ := reader.ReadString('\n')
		confirm := strings.TrimRight(line2, "\r\n")
		if newPass != confirm {
			fmt.Fprintln(os.Stderr, "passwords do not match")
			os.Exit(1)
		}
	}
	if len(newPass) < 8 {
		fmt.Fprintln(os.Stderr, "password must be at least 8 characters")
		os.Exit(1)
	}
	dataDir := dataDirForDB(*dbPath)
	if _, err := server.SaveAdminPassword(dataDir, newPass); err != nil {
		fmt.Fprintf(os.Stderr, "reset-password failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Admin password updated in %s (all existing Web Console sessions have been invalidated).\n", server.AuthConfigPath(dataDir))
}

func runDeploy(args []string) {
	fs := flag.NewFlagSet("deploy", flag.ExitOnError)
	pipelineDir := fs.String("pipeline", "", "Directory containing manifest.yaml")
	projectID := fs.String("project", "", "Target business project ID (interactive when multiple projects exist)")
	dbPath := fs.String("db", defaultDBPath(), "Local SQLite DB path (used to list projects in interactive mode)")
	serverURL := fs.String("server", "http://127.0.0.1:8080", "Target Chartrun server URL")
	password := fs.String("password", os.Getenv("CHARTRUN_ADMIN_PASSWORD"), "Admin password for Chartrun server")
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
	var st contract.Store
	if strings.TrimSpace(*projectID) == "" && strings.TrimSpace(os.Getenv("CHARTRUN_PROJECT")) == "" && isInteractiveTTY() {
		if _, statErr := os.Stat(*dbPath); statErr == nil {
			if opened, openErr := sqlite.Open(context.Background(), *dbPath); openErr == nil {
				defer opened.Close()
				st = opened
			}
		}
	}
	proj := promptProject(context.Background(), st, "", *projectID, false, false)

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	base := strings.TrimRight(*serverURL, "/")
	if *password != "" {
		loginPayload, _ := json.Marshal(map[string]string{"password": *password})
		loginResp, lErr := client.Post(base+"/api/v1/auth/login", "application/json", bytes.NewReader(loginPayload))
		if lErr != nil {
			fmt.Fprintf(os.Stderr, "login request failed: %v\n", lErr)
			os.Exit(1)
		}
		lBody, _ := io.ReadAll(loginResp.Body)
		_ = loginResp.Body.Close()
		if loginResp.StatusCode >= 300 {
			fmt.Fprintf(os.Stderr, "admin login failed (HTTP %d): %s\n", loginResp.StatusCode, string(lBody))
			os.Exit(1)
		}
	}

	payload, _ := json.Marshal(map[string]any{
		"manifest_yaml": bundleYAML,
		"created_by":    *author,
		"draft":         *draft,
	})
	endpoint := fmt.Sprintf("%s/api/v1/pipelines/%s/deploy?project=%s",
		base, url.PathEscape(pid), url.QueryEscape(proj))
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintf(os.Stderr, "deploy request failed: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized {
		fmt.Fprintf(os.Stderr, "deploy unauthorized (HTTP 401): pass --password or set CHARTRUN_ADMIN_PASSWORD\n")
		os.Exit(1)
	}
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
		pub := fs.String("pub", os.Getenv("CHARTRUN_LICENSE_PUBKEY"), "Base64 Ed25519 public key (defaults to built-in key in release builds)")
		key := fs.String("key", os.Getenv("CHARTRUN_LICENSE_KEY"), "CHRT-PRO-... license key")
		_ = fs.Parse(args[1:])
		verifyPub := strings.TrimSpace(*pub)
		if verifyPub == "" && pro.HasBuiltinPublicKey() {
			verifyPub = strings.TrimSpace(pro.BuiltinPublicKeyB64)
		}
		claims, err := license.Verify(*key, verifyPub, time.Now().UTC())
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
