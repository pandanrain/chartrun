package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/mcp"
	"github.com/pandanrain/chartrun/internal/sqlguard"
	"github.com/pandanrain/chartrun/internal/store/sqlite"
	"github.com/pandanrain/chartrun/internal/workspace"
)

func runInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	homeDir := fs.String("home", defaultHomeDir(), "Chartrun home directory (stores DB, cache, and default workspace)")
	workspaceDir := fs.String("workspace", "", "Optional custom workspace directory (defaults to <home>/workspace)")
	dbPath := fs.String("db", "", "Optional custom SQLite DB path (defaults to <home>/chartrun.db)")
	projectID := fs.String("project", "", "Initial business project ID (interactive prompt when omitted in TTY)")
	yes := fs.Bool("y", false, "Skip interactive prompts and use defaults")
	fs.BoolVar(yes, "yes", false, "Skip interactive prompts and use defaults")
	force := fs.Bool("force", false, "Overwrite existing starter SKILL.md and context templates")
	noMCP := fs.Bool("no-mcp", false, "Skip auto-detecting and injecting Chartrun MCP into local Coding Agents")
	_ = fs.Parse(args)

	absHome, err := filepath.Abs(*homeDir)
	if err != nil {
		absHome = *homeDir
	}
	wsDir := strings.TrimSpace(*workspaceDir)
	if wsDir == "" {
		wsDir = filepath.Join(absHome, "workspace")
	}
	dbFile := strings.TrimSpace(*dbPath)
	if dbFile == "" {
		dbFile = filepath.Join(absHome, "chartrun.db")
	}

	written, err := workspace.Bootstrap(wsDir, *force)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init workspace failed: %v\n", err)
		os.Exit(1)
	}
	_ = os.MkdirAll(filepath.Join(absHome, "cache"), 0o755)
	_ = os.MkdirAll(filepath.Join(absHome, "snapshots"), 0o755)

	st, err := sqlite.Open(context.Background(), dbFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init sqlite db failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	_, createdKey, keyErr := ensureMasterKeyFile(absHome)
	if keyErr != nil {
		fmt.Fprintf(os.Stderr, "warning: could not generate master.key (%v)\n", keyErr)
	}

	var selectedProj string
	if *yes {
		selectedProj = ensureProjectExists(context.Background(), st, wsDir, *projectID)
	} else {
		selectedProj = promptProject(context.Background(), st, wsDir, *projectID, true, true)
	}

	fmt.Printf("Chartrun initialized at %s\n", absHome)
	fmt.Printf("  Project   : %s\n", selectedProj)
	fmt.Printf("  Workspace : %s\n", wsDir)
	fmt.Printf("  Database  : %s\n", dbFile)
	if createdKey {
		fmt.Printf("  MasterKey : %s (0600, auto-generated)\n", filepath.Join(absHome, "master.key"))
	}
	if len(written) > 0 {
		fmt.Printf("  Created   : %d starter file(s) (SKILL.md, context/*)\n", len(written))
	}

	if !*noMCP {
		fmt.Println("\nCoding Agent MCP auto-setup:")
		autoInstallDetectedMCP(wsDir, dbFile)
	}

	fmt.Println("\nNext steps:")
	fmt.Println("  1. Start server            : chartrun start  (add -d for background)")
	fmt.Printf("  2. Open dashboard & setup  : %s\n", localBaseURL(":8080"))
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func autoInstallDetectedMCP(workspaceDir, dbPath string) {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Println("  - skipped (cannot resolve user home directory)")
		return
	}
	bin := mcp.ResolveSelfBinary()
	absWS, _ := filepath.Abs(workspaceDir)
	absDB, _ := filepath.Abs(dbPath)
	mcpArgs := []string{"mcp", "--workspace", absWS, "--db", absDB}

	installed := 0
	var notDetected []string
	for _, agent := range mcp.AgentSpecs(home) {
		if !agent.IsDetected() {
			notDetected = append(notDetected, agent.DisplayName)
			continue
		}
		if err := agent.Install(bin, mcpArgs); err == nil {
			fmt.Printf("  [OK] %-15s (%s)\n", agent.DisplayName, agent.ConfigPath)
			installed++
		} else {
			fmt.Printf("  [WARN] %-13s skipped (%v)\n", agent.DisplayName, err)
		}
	}
	if len(notDetected) > 0 {
		fmt.Printf("  [ - ] Not detected (%d): %s\n", len(notDetected), strings.Join(notDetected, ", "))
	}
	if installed == 0 {
		fmt.Println("  Tip: open Settings -> MCP in the Web dashboard to copy the snippet anytime.")
	}
}

func runMCPInstall(args []string) {
	fs := flag.NewFlagSet("mcp install", flag.ExitOnError)
	client := fs.String("client", "print", "Target Coding Agent: print|all|claude|claude-desktop|cursor|codex|antigravity|gemini|codebuddy|workbuddy|kimi|grok|deepseek|windsurf|trae|qwen|opencode|cline")
	dbPath := fs.String("db", defaultDBPath(), "Local SQLite DB path (ignored when --server is set)")
	workspaceDir := fs.String("workspace", defaultWorkspaceDir(), "Chartrun workspace directory")
	projectID := fs.String("project", "", "Optional default project ID to pin in MCP args (omit for global multi-project access)")
	remoteServer := fs.String("server", os.Getenv("CHARTRUN_SERVER"), "Optional remote Chartrun server URL")
	remoteToken := fs.String("token", os.Getenv("CHARTRUN_MCP_TOKEN"), "Optional remote read-only Bearer token")
	binaryPath := fs.String("binary", "", "Override chartrun binary path (defaults to current executable)")
	_ = fs.Parse(args)

	bin := strings.TrimSpace(*binaryPath)
	if bin == "" {
		bin = mcp.ResolveSelfBinary()
	}

	absWS, _ := filepath.Abs(*workspaceDir)
	absDB, _ := filepath.Abs(*dbPath)
	target := strings.ToLower(strings.TrimSpace(*client))

	mcpArgs := []string{"mcp", "--workspace", absWS}
	if p := strings.TrimSpace(*projectID); p != "" {
		mcpArgs = append(mcpArgs, "--project", contract.NormalizeProjectID(p))
	}
	if strings.TrimSpace(*remoteServer) != "" {
		mcpArgs = append(mcpArgs, "--server", strings.TrimSpace(*remoteServer))
		if strings.TrimSpace(*remoteToken) != "" {
			mcpArgs = append(mcpArgs, "--token", strings.TrimSpace(*remoteToken))
		}
	} else {
		mcpArgs = append(mcpArgs, "--db", absDB)
	}

	entry := map[string]any{
		"command": bin,
		"args":    mcpArgs,
	}

	if target == "print" || target == "" {
		jsonDoc, _ := json.MarshalIndent(map[string]any{
			"mcpServers": map[string]any{"chartrun": entry},
		}, "", "  ")
		fmt.Println("# Standard MCP JSON (Claude Code / Cursor / Antigravity / CodeBuddy / WorkBuddy / Kimi / DeepSeek / Windsurf / Trae / Gemini / Qwen / Cline):")
		fmt.Println(string(jsonDoc))
		fmt.Println()
		fmt.Println("# TOML (Codex / Grok Build):")
		fmt.Println(mcp.FormatCodexTOML(bin, mcpArgs))
		return
	}

	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve home dir: %v\n", err)
		os.Exit(1)
	}

	if target == "all" {
		autoInstallDetectedMCP(absWS, absDB)
		return
	}

	var supported []string
	for _, agent := range mcp.AgentSpecs(home) {
		supported = append(supported, agent.ID)
		if agent.ID == target {
			if err := agent.Install(bin, mcpArgs); err != nil {
				fmt.Fprintf(os.Stderr, "update %s failed: %v\n", agent.ConfigPath, err)
				os.Exit(1)
			}
			fmt.Printf("Installed Chartrun MCP into %s config: %s\n", agent.DisplayName, agent.ConfigPath)
			return
		}
	}
	fmt.Fprintf(os.Stderr, "unsupported --client %q (expected print|all|%s)\n", target, strings.Join(supported, "|"))
	os.Exit(1)
}

func runUninstall(args []string) {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	homeDir := fs.String("home", defaultHomeDir(), "Chartrun home directory to remove")
	keepData := fs.Bool("keep-data", false, "Keep ~/.chartrun data/workspace and only stop server + remove MCP registrations")
	yes := fs.Bool("y", false, "Skip confirmation prompt")
	fs.BoolVar(yes, "yes", false, "Skip confirmation prompt")
	_ = fs.Parse(args)

	absHome, err := filepath.Abs(*homeDir)
	if err != nil {
		absHome = *homeDir
	}

	if !*yes {
		if !isInteractiveTTY() {
			fmt.Fprintln(os.Stderr, "uninstall aborted: non-interactive terminal requires -y to confirm")
			os.Exit(1)
		}
		fmt.Println("Chartrun uninstall will:")
		fmt.Println("  1. Stop any running background Chartrun server")
		fmt.Println("  2. Remove 'chartrun' MCP entry from detected Coding Agents")
		if !*keepData {
			fmt.Printf("  3. Delete %s (DB, master.key, workspace, cache, snapshots)\n", absHome)
		} else {
			fmt.Printf("  3. Keep %s (--keep-data)\n", absHome)
		}
		fmt.Print("Proceed? [y/N]: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Println("Aborted.")
			os.Exit(1)
		}
	}

	if pid, alive := readRunningPID(absHome); alive {
		if proc, pErr := os.FindProcess(pid); pErr == nil {
			_ = proc.Signal(syscall.SIGTERM)
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if _, still := readRunningPID(absHome); !still {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		_ = os.Remove(pidFilePath(absHome))
		fmt.Printf("Stopped Chartrun server (PID %d)\n", pid)
	}

	if home, err := os.UserHomeDir(); err == nil {
		fmt.Println("Coding Agent MCP cleanup:")
		removed := 0
		for _, agent := range mcp.AgentSpecs(home) {
			ok, err := agent.Uninstall()
			if err != nil {
				fmt.Printf("  [WARN] %-13s skipped (%v)\n", agent.DisplayName, err)
			} else if ok {
				fmt.Printf("  [OK] Removed from %-15s (%s)\n", agent.DisplayName, agent.ConfigPath)
				removed++
			}
		}
		if removed == 0 {
			fmt.Println("  (no Chartrun MCP entries found)")
		}
	}

	if !*keepData && pathExists(absHome) {
		if err := os.RemoveAll(absHome); err != nil {
			fmt.Fprintf(os.Stderr, "remove %s failed: %v\n", absHome, err)
			os.Exit(1)
		}
		fmt.Printf("Removed %s\n", absHome)
	}

	fmt.Println("Chartrun uninstall complete.")
}

type kvFlags []string

func (k *kvFlags) String() string { return strings.Join(*k, ",") }
func (k *kvFlags) Set(v string) error {
	*k = append(*k, v)
	return nil
}

func runSource(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: chartrun source <list|add|test> [flags]")
		os.Exit(1)
	}
	switch args[0] {
	case "list":
		runSourceList(args[1:])
	case "add":
		runSourceAdd(args[1:])
	case "test":
		runSourceTest(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown source subcommand %q (expected list|add|test)\n", args[0])
		os.Exit(1)
	}
}

func runSourceList(args []string) {
	fs := flag.NewFlagSet("source list", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	projectID := fs.String("project", "", "Business project ID (interactive when multiple projects exist)")
	_ = fs.Parse(args)

	st, err := sqlite.Open(context.Background(), *dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	proj := promptProject(context.Background(), st, "", *projectID, false, false)
	list, err := st.DataSources().List(context.Background(), proj)
	if err != nil {
		fmt.Fprintf(os.Stderr, "list datasources failed: %v\n", err)
		os.Exit(1)
	}
	if len(list) == 0 {
		fmt.Printf("(no datasources configured in project %q)\n", proj)
		return
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "PROJECT\tNAME\tTYPE\tCONC\tQPS\tSECRETS\tENABLED")
	for _, ds := range list {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%.1f\t%s\t%v\n",
			ds.ProjectID, ds.Name, ds.Type, ds.MaxConcurrency, ds.QPSLimit, strings.Join(ds.SecretKeys, ","), ds.Enabled)
	}
	_ = tw.Flush()
}

func runSourceAdd(args []string) {
	fs := flag.NewFlagSet("source add", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	projectID := fs.String("project", "", "Business project ID (interactive when multiple projects exist)")
	srcType := fs.String("type", "postgres", "Datasource type: postgres|mysql|clickhouse|sqlite|http|script")
	dsn := fs.String("dsn", "", "Database DSN (stored AES-256-GCM encrypted in secrets)")
	filePath := fs.String("path", "", "SQLite/CSV file path")
	baseURL := fs.String("url", "", "Base URL for HTTP datasource")
	maxConc := fs.Int("max-concurrency", 4, "Max concurrent queries")
	qps := fs.Float64("qps", 10, "Max queries per second")
	testConn := fs.Bool("test", false, "Test connection immediately after saving")
	var rawSecrets kvFlags
	fs.Var(&rawSecrets, "secret", "Repeatable secret KEY=VALUE (encrypted at rest)")

	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name = strings.TrimSpace(args[0])
		_ = fs.Parse(args[1:])
	} else {
		_ = fs.Parse(args)
		if fs.NArg() > 0 {
			name = strings.TrimSpace(fs.Arg(0))
		}
	}
	if name == "" {
		fmt.Fprintln(os.Stderr, "usage: chartrun source add <name> --type <type> [--project P] [--dsn ...] [--path ...] [--url ...] [--secret K=V] [--test]")
		os.Exit(1)
	}

	secrets := map[string]string{}
	for _, kv := range rawSecrets {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) != "" {
			secrets[strings.TrimSpace(parts[0])] = parts[1]
		}
	}

	cfg := map[string]any{}
	stType := contract.SourceType(strings.ToLower(strings.TrimSpace(*srcType)))
	switch stType {
	case contract.SourceSQLite:
		p := strings.TrimSpace(*filePath)
		if p == "" {
			p = strings.TrimSpace(*dsn)
		}
		if p == "" {
			fmt.Fprintln(os.Stderr, "sqlite datasource requires --path <file.db>")
			os.Exit(1)
		}
		cfg["path"] = p
	case contract.SourceHTTP:
		if strings.TrimSpace(*baseURL) == "" {
			fmt.Fprintln(os.Stderr, "http datasource requires --url <base_url>")
			os.Exit(1)
		}
		cfg["base_url"] = strings.TrimSpace(*baseURL)
	default:
		if strings.TrimSpace(*dsn) != "" {
			cfg["dsn"] = "{{secret.dsn}}"
			secrets["dsn"] = strings.TrimSpace(*dsn)
		}
	}

	cipher := openCipher()
	encSecrets := ""
	var secretKeys []string
	if len(secrets) > 0 {
		var err error
		encSecrets, err = cipher.EncryptMap(secrets)
		if err != nil {
			fmt.Fprintf(os.Stderr, "encrypt secrets failed: %v\n", err)
			os.Exit(1)
		}
		for k := range secrets {
			secretKeys = append(secretKeys, k)
		}
		sort.Strings(secretKeys)
	}

	st, err := sqlite.Open(context.Background(), *dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	proj := promptProject(context.Background(), st, defaultWorkspaceDir(), *projectID, true, false)
	ds := contract.DataSource{
		ID:               fmt.Sprintf("ds_%d", time.Now().UTC().UnixNano()),
		ProjectID:        proj,
		Name:             name,
		Type:             stType,
		Config:           cfg,
		EncryptedSecrets: encSecrets,
		SecretKeys:       secretKeys,
		MaxConcurrency:   *maxConc,
		QPSLimit:         *qps,
		Enabled:          true,
	}
	if err := st.DataSources().Create(context.Background(), ds); err != nil {
		fmt.Fprintf(os.Stderr, "save datasource failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Saved datasource %q (%s) in project %q with AES-256-GCM encrypted credentials.\n", ds.Name, ds.Type, proj)

	if *testConn {
		probeDatasourceCLI(ds, secrets)
	}
}

func runSourceTest(args []string) {
	fs := flag.NewFlagSet("source test", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	projectID := fs.String("project", "", "Business project ID (interactive when multiple projects exist)")
	var name string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name = strings.TrimSpace(args[0])
		_ = fs.Parse(args[1:])
	} else {
		_ = fs.Parse(args)
		if fs.NArg() > 0 {
			name = strings.TrimSpace(fs.Arg(0))
		}
	}
	if name == "" {
		fmt.Fprintln(os.Stderr, "usage: chartrun source test <name> [--project P] [--db PATH]")
		os.Exit(1)
	}

	st, err := sqlite.Open(context.Background(), *dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open store failed: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	proj := promptProject(context.Background(), st, "", *projectID, false, false)
	ds, err := st.DataSources().GetByName(context.Background(), proj, name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "datasource %q not found in project %q: %v\n", name, proj, err)
		os.Exit(1)
	}
	var secrets map[string]string
	if ds.EncryptedSecrets != "" {
		secrets, err = openCipher().DecryptMap(ds.EncryptedSecrets)
		if err != nil {
			fmt.Fprintf(os.Stderr, "decrypt secrets failed: %v\n", err)
			os.Exit(1)
		}
	}
	probeDatasourceCLI(ds, secrets)
}

func probeDatasourceCLI(ds contract.DataSource, secrets map[string]string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	start := time.Now()
	reg := extractor.NewDefaultRegistry(sqlguard.New())
	ext, err := reg.Get(ds.Type)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FAIL %s: %v\n", ds.Name, err)
		os.Exit(1)
	}
	switch ds.Type {
	case contract.SourceSQLite, contract.SourcePostgres, contract.SourceMySQL, contract.SourceClickHouse:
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
			fmt.Fprintf(os.Stderr, "FAIL %s (%s): %v\n", ds.Name, ds.Type, err)
			os.Exit(1)
		}
		defer stream.Close()
		_ = stream.Next()
		if err := stream.Err(); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL %s (%s): %v\n", ds.Name, ds.Type, err)
			os.Exit(1)
		}
		fmt.Printf("OK %s (%s) connected in %s (SELECT 1 read-only check passed)\n",
			ds.Name, ds.Type, time.Since(start).Round(time.Millisecond))
	default:
		fmt.Printf("OK %s (%s) configuration validated in %s\n",
			ds.Name, ds.Type, time.Since(start).Round(time.Millisecond))
	}
}

func ensureWorkspaceExists(workspaceDir string) {
	if strings.TrimSpace(workspaceDir) == "" {
		return
	}
	projDir := workspace.ProjectDir(workspaceDir, contract.DefaultProjectID)
	if _, err := os.Stat(filepath.Join(projDir, "pipelines")); os.IsNotExist(err) {
		_, _ = workspace.Bootstrap(workspaceDir, false)
	}
}
