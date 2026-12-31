package renderer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Renderer captures high-DPI PNG or PDF outputs of Chartrun's /_internal/render-frame route
// so Web previews and Slack/Feishu/Email push cards remain 100% visually identical.
type Renderer interface {
	RenderPNG(ctx context.Context, frameURL string, width, height int) ([]byte, error)
	RenderPDF(ctx context.Context, frameURL string) ([]byte, error)
}

// ChromiumPool runs bounded concurrent headless Chromium screenshot and PDF captures.
type ChromiumPool struct {
	mu      sync.Mutex
	binPath string
	sem     chan struct{}
	timeout time.Duration
}

// NewChromiumPool initializes a pooled headless Chromium renderer.
func NewChromiumPool(binPath string, maxWorkers int, timeout time.Duration) *ChromiumPool {
	if binPath == "" {
		binPath = detectChromiumBinary()
	}
	if maxWorkers <= 0 {
		maxWorkers = 2
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &ChromiumPool{
		binPath: binPath,
		sem:     make(chan struct{}, maxWorkers),
		timeout: timeout,
	}
}

func (p *ChromiumPool) resolveBin() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.binPath != "" {
		return p.binPath
	}
	p.binPath = detectChromiumBinary()
	return p.binPath
}

// Available reports whether a Chromium/Chrome binary was detected.
func (p *ChromiumPool) Available() bool {
	return p != nil && p.resolveBin() != ""
}

const errNoChromium = "headless Chromium/Chrome binary not found; install Google Chrome, Edge, Brave, or `brew install --cask chromium`, or set CHARTRUN_CHROMIUM_BIN"

// RenderPNG opens frameURL in an isolated headless Chromium instance and returns the rendered PNG bytes.
func (p *ChromiumPool) RenderPNG(ctx context.Context, frameURL string, width, height int) ([]byte, error) {
	bin := p.resolveBin()
	if bin == "" {
		return nil, fmt.Errorf(errNoChromium)
	}
	if width <= 0 {
		width = 1200
	}
	if height <= 0 {
		height = 675
	}

	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	runCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	// Use an ephemeral --user-data-dir so macOS Chrome/Edge/Brave never hands off the URL
	// to an already-running GUI browser window.
	profileDir, err := os.MkdirTemp("", "chartrun_chrome_profile_*")
	if err != nil {
		return nil, fmt.Errorf("create temp chromium profile: %w", err)
	}
	defer os.RemoveAll(profileDir)

	// Prefer CDP full-page capture so tall multi-panel or expanded-tab charts are never clipped.
	if pngBytes, cdpErr := renderPNGViaCDP(runCtx, bin, profileDir, frameURL, width, height); cdpErr == nil && len(pngBytes) > 0 {
		return pngBytes, nil
	}

	// Fallback to CLI --screenshot if DevTools connection is unavailable.
	fallbackProfileDir, err := os.MkdirTemp("", "chartrun_chrome_fallback_*")
	if err != nil {
		return nil, fmt.Errorf("create fallback chromium profile: %w", err)
	}
	defer os.RemoveAll(fallbackProfileDir)

	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("chartrun_frame_%d.png", time.Now().UnixNano()))
	defer os.Remove(tmpFile)

	args := []string{
		"--headless=new",
		"--user-data-dir=" + fallbackProfileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-gpu",
		"--no-sandbox",
		"--hide-scrollbars",
		"--virtual-time-budget=5000",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"--screenshot=" + tmpFile,
		frameURL,
	}
	cmd := exec.CommandContext(runCtx, bin, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("headless chromium PNG failed (%w): %s", err, string(out))
	}
	return os.ReadFile(tmpFile)
}

// RenderPDF prints frameURL to a clean PDF via an isolated headless Chromium instance.
func (p *ChromiumPool) RenderPDF(ctx context.Context, frameURL string) ([]byte, error) {
	bin := p.resolveBin()
	if bin == "" {
		return nil, fmt.Errorf(errNoChromium)
	}

	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	runCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	profileDir, err := os.MkdirTemp("", "chartrun_chrome_profile_*")
	if err != nil {
		return nil, fmt.Errorf("create temp chromium profile: %w", err)
	}
	defer os.RemoveAll(profileDir)

	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("chartrun_report_%d.pdf", time.Now().UnixNano()))
	defer os.Remove(tmpFile)

	args := []string{
		"--headless=new",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-gpu",
		"--no-sandbox",
		"--no-pdf-header-footer",
		"--virtual-time-budget=5000",
		"--print-to-pdf=" + tmpFile,
		frameURL,
	}
	cmd := exec.CommandContext(runCtx, bin, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("headless chromium PDF failed (%w): %s", err, string(out))
	}
	return os.ReadFile(tmpFile)
}

func detectChromiumBinary() string {
	if env := strings.TrimSpace(os.Getenv("CHARTRUN_CHROMIUM_BIN")); env != "" {
		return env
	}

	// Only include browsers that genuinely support `--headless=new --screenshot/--print-to-pdf`.
	// Wrapper browsers like Arc, Dia, or Opera ignore headless flags and pop open GUI windows.
	candidates := []string{
		// PATH lookups
		"chromium",
		"chromium-browser",
		"google-chrome",
		"google-chrome-stable",
		"brave-browser",
		"microsoft-edge",
		// Homebrew & common Linux paths
		"/opt/homebrew/bin/chromium",
		"/usr/local/bin/chromium",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
		"/usr/bin/google-chrome",
		"/snap/bin/chromium",
		// macOS system /Applications Chromium browsers with true headless support
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		// Prioritize Playwright / Puppeteer dedicated headless shells & Chrome for Testing
		globPatterns := []string{
			filepath.Join(home, "Library/Caches/ms-playwright/chromium_headless_shell-*/chrome-mac*/chrome-headless-shell"),
			filepath.Join(home, "Library/Caches/ms-playwright/chromium-*/chrome-mac*/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"),
			filepath.Join(home, "Library/Caches/ms-playwright/chromium-*/chrome-mac*/Chromium.app/Contents/MacOS/Chromium"),
			filepath.Join(home, ".cache/ms-playwright/chromium-*/chrome-linux/chrome"),
			filepath.Join(home, ".cache/puppeteer/chrome/*/chrome-mac*/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"),
		}
		for _, pat := range globPatterns {
			if matches, gErr := filepath.Glob(pat); gErr == nil {
				candidates = append(candidates, matches...)
			}
		}

		userApps := []string{
			filepath.Join(home, "Applications/Google Chrome.app/Contents/MacOS/Google Chrome"),
			filepath.Join(home, "Applications/Chromium.app/Contents/MacOS/Chromium"),
			filepath.Join(home, "Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
			filepath.Join(home, "Applications/Brave Browser.app/Contents/MacOS/Brave Browser"),
		}
		candidates = append(candidates, userApps...)
	}

	for _, c := range candidates {
		if !filepath.IsAbs(c) {
			if path, err := exec.LookPath(c); err == nil {
				return path
			}
			continue
		}
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}
