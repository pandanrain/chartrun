package renderer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
		timeout = 20 * time.Second
	}
	return &ChromiumPool{
		binPath: binPath,
		sem:     make(chan struct{}, maxWorkers),
		timeout: timeout,
	}
}

// Available reports whether a Chromium/Chrome binary was detected.
func (p *ChromiumPool) Available() bool {
	return p != nil && p.binPath != ""
}

// RenderPNG opens frameURL in headless Chromium and returns the rendered PNG bytes.
func (p *ChromiumPool) RenderPNG(ctx context.Context, frameURL string, width, height int) ([]byte, error) {
	if p.binPath == "" {
		return nil, fmt.Errorf("chromium/chrome binary not found in PATH or CHARTRUN_CHROMIUM_BIN")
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

	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("chartrun_frame_%d.png", time.Now().UnixNano()))
	defer os.Remove(tmpFile)

	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--hide-scrollbars",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"--screenshot=" + tmpFile,
		frameURL,
	}
	cmd := exec.CommandContext(runCtx, p.binPath, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("headless chromium PNG failed (%w): %s", err, string(out))
	}
	return os.ReadFile(tmpFile)
}

// RenderPDF prints frameURL to a clean PDF via headless Chromium.
func (p *ChromiumPool) RenderPDF(ctx context.Context, frameURL string) ([]byte, error) {
	if p.binPath == "" {
		return nil, fmt.Errorf("chromium/chrome binary not found in PATH or CHARTRUN_CHROMIUM_BIN")
	}

	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	runCtx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("chartrun_report_%d.pdf", time.Now().UnixNano()))
	defer os.Remove(tmpFile)

	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--no-pdf-header-footer",
		"--print-to-pdf=" + tmpFile,
		frameURL,
	}
	cmd := exec.CommandContext(runCtx, p.binPath, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("headless chromium PDF failed (%w): %s", err, string(out))
	}
	return os.ReadFile(tmpFile)
}

func detectChromiumBinary() string {
	if env := os.Getenv("CHARTRUN_CHROMIUM_BIN"); env != "" {
		return env
	}
	candidates := []string{
		"chromium",
		"chromium-browser",
		"google-chrome",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	}
	for _, c := range candidates {
		if path, err := exec.LookPath(c); err == nil {
			return path
		}
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}
