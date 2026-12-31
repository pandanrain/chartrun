package main

import (
	"bufio"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func pidFilePath(homeDir string) string {
	return filepath.Join(homeDir, "chartrun.pid")
}

func logFilePath(homeDir string) string {
	return filepath.Join(homeDir, "chartrun.log")
}

func readRunningPID(homeDir string) (int, bool) {
	raw, err := os.ReadFile(pidFilePath(homeDir))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return 0, false
	}
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return 0, false
	}
	return pid, true
}

func runStart(args []string) {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	workspaceDir := fs.String("workspace", defaultWorkspaceDir(), "Path to Chartrun workspace directory")
	cacheDir := fs.String("cache-dir", defaultCacheDir(), "Local Parquet cache directory")
	daemon := fs.Bool("d", false, "Run in background (daemon mode)")
	fs.BoolVar(daemon, "daemon", false, "Run in background (daemon mode)")
	_ = fs.Parse(args)

	if !*daemon {
		startHTTPServer(*addr, *dbPath, *workspaceDir, *cacheDir, true)
		return
	}

	homeDir := dataDirForDB(*dbPath)
	if pid, alive := readRunningPID(homeDir); alive {
		fmt.Printf("Chartrun is already running (PID %d).\n  Dashboard : %s\n  Logs      : %s\n",
			pid, localBaseURL(*addr), logFilePath(homeDir))
		return
	}

	_ = os.MkdirAll(homeDir, 0o755)
	ensureWorkspaceExists(*workspaceDir)

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve executable failed: %v\n", err)
		os.Exit(1)
	}

	logPath := logFilePath(homeDir)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open log file %s failed: %v\n", logPath, err)
		os.Exit(1)
	}
	defer logFile.Close()

	cmd := exec.Command(exe, "start",
		"--addr", *addr,
		"--db", *dbPath,
		"--workspace", *workspaceDir,
		"--cache-dir", *cacheDir,
	)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to start Chartrun daemon: %v\n", err)
		os.Exit(1)
	}

	pid := cmd.Process.Pid
	_ = os.WriteFile(pidFilePath(homeDir), []byte(strconv.Itoa(pid)+"\n"), 0o644)

	baseURL := localBaseURL(*addr)
	healthy := waitHealth(baseURL, 3*time.Second)

	fmt.Printf("Chartrun started in background (PID %d)\n", pid)
	fmt.Printf("  Dashboard : %s\n", baseURL)
	fmt.Printf("  Workspace : %s\n", *workspaceDir)
	fmt.Printf("  Logs      : %s\n", logPath)
	if !healthy {
		fmt.Println("  Note      : server is still warming up; run `chartrun logs` if needed.")
	}
}

func waitHealth(baseURL string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 500 * time.Millisecond}
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/api/v1/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

func findChartrunPIDOnAddr(addr string) (int, bool) {
	port := strings.TrimSpace(addr)
	if idx := strings.LastIndex(port, ":"); idx >= 0 {
		port = port[idx+1:]
	}
	if port == "" {
		return 0, false
	}
	out, err := exec.Command("lsof", "-nP", "-iTCP:"+port, "-sTCP:LISTEN").Output()
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "chartrun" {
			continue
		}
		if pid, pErr := strconv.Atoi(fields[1]); pErr == nil && pid > 0 && pid != os.Getpid() {
			return pid, true
		}
	}
	return 0, false
}

func runStop(args []string) {
	fs := flag.NewFlagSet("stop", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address fallback when PID file is missing")
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	_ = fs.Parse(args)

	homeDir := dataDirForDB(*dbPath)
	pid, alive := readRunningPID(homeDir)
	if !alive {
		pid, alive = findChartrunPIDOnAddr(*addr)
	}
	if !alive {
		_ = os.Remove(pidFilePath(homeDir))
		fmt.Println("Chartrun is not running.")
		return
	}

	proc, _ := os.FindProcess(pid)
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		fmt.Fprintf(os.Stderr, "failed to stop PID %d: %v\n", pid, err)
		os.Exit(1)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = os.Remove(pidFilePath(homeDir))
	fmt.Printf("Chartrun stopped (PID %d).\n", pid)
}

func runStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address to probe")
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	_ = fs.Parse(args)

	homeDir := dataDirForDB(*dbPath)
	baseURL := localBaseURL(*addr)
	pid, alive := readRunningPID(homeDir)
	if !alive {
		// Fallback: probe the HTTP health endpoint in case a server is running without a PID file.
		if waitHealth(baseURL, 400*time.Millisecond) {
			fmt.Printf("Chartrun status: running (healthy)\n")
			fmt.Printf("  Dashboard : %s\n", baseURL)
			return
		}
		fmt.Printf("Chartrun status: stopped (home: %s)\n", homeDir)
		return
	}
	health := "warming up"
	if waitHealth(baseURL, 800*time.Millisecond) {
		health = "healthy"
	}
	fmt.Printf("Chartrun status: running (PID %d, %s)\n", pid, health)
	fmt.Printf("  Dashboard : %s\n", baseURL)
	fmt.Printf("  Logs      : %s\n", logFilePath(homeDir))
}

func runLogs(args []string) {
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	lines := fs.Int("n", 80, "Number of trailing log lines to print")
	_ = fs.Parse(args)

	homeDir := dataDirForDB(*dbPath)
	path := logFilePath(homeDir)
	f, err := os.Open(path)
	if err != nil {
		fmt.Printf("No logs found at %s\n", path)
		return
	}
	defer f.Close()

	var buf []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		buf = append(buf, sc.Text())
	}
	start := 0
	if *lines > 0 && len(buf) > *lines {
		start = len(buf) - *lines
	}
	for _, line := range buf[start:] {
		fmt.Println(line)
	}
}
