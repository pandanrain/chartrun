package renderer

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

const (
	maxCaptureHeightPX = 16000
	minCaptureHeightPX = 240
)

type cdpConn struct {
	conn   net.Conn
	br     *bufio.Reader
	nextID int
}

func dialCDP(ctx context.Context, rawWSURL string) (*cdpConn, error) {
	u, err := url.Parse(rawWSURL)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	var keyBytes [16]byte
	if _, err := rand.Read(keyBytes[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	secKey := base64.StdEncoding.EncodeToString(keyBytes[:])
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	req := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, u.Host, secKey,
	)
	if _, err := io.WriteString(conn, req); err != nil {
		_ = conn.Close()
		return nil, err
	}

	br := bufio.NewReaderSize(conn, 64*1024)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !strings.Contains(statusLine, " 101 ") {
		_ = conn.Close()
		return nil, fmt.Errorf("cdp websocket upgrade failed: %s", strings.TrimSpace(statusLine))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	return &cdpConn{conn: conn, br: br}, nil
}

func (c *cdpConn) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *cdpConn) writeFrame(opcode byte, payload []byte) error {
	var header [14]byte
	header[0] = 0x80 | (opcode & 0x0f)
	n := len(payload)
	idx := 2
	switch {
	case n < 126:
		header[1] = 0x80 | byte(n)
	case n <= 65535:
		header[1] = 0x80 | 126
		binary.BigEndian.PutUint16(header[2:4], uint16(n))
		idx = 4
	default:
		header[1] = 0x80 | 127
		binary.BigEndian.PutUint64(header[2:10], uint64(n))
		idx = 10
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	copy(header[idx:idx+4], mask[:])
	idx += 4

	if _, err := c.conn.Write(header[:idx]); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i&3]
	}
	_, err := c.conn.Write(masked)
	return err
}

func (c *cdpConn) readMessage() ([]byte, error) {
	var full []byte
	for {
		var hdr [2]byte
		if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
			return nil, err
		}
		fin := (hdr[0] & 0x80) != 0
		opcode := hdr[0] & 0x0f
		masked := (hdr[1] & 0x80) != 0
		length := uint64(hdr[1] & 0x7f)

		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			length = uint64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			length = binary.BigEndian.Uint64(ext[:])
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.br, mask[:]); err != nil {
				return nil, err
			}
		}
		if length > 64*1024*1024 {
			return nil, fmt.Errorf("cdp frame too large: %d bytes", length)
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(c.br, payload); err != nil {
			return nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i&3]
			}
		}

		switch opcode {
		case 0x8: // close
			return nil, io.EOF
		case 0x9: // ping
			_ = c.writeFrame(0xA, payload)
			continue
		case 0xA: // pong
			continue
		}

		full = append(full, payload...)
		if fin {
			return full, nil
		}
	}
}

func (c *cdpConn) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
	}
	c.nextID++
	reqID := c.nextID
	reqBody := map[string]any{
		"id":     reqID,
		"method": method,
	}
	if params != nil {
		reqBody["params"] = params
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	if err := c.writeFrame(0x1, raw); err != nil {
		return nil, err
	}

	for {
		msg, err := c.readMessage()
		if err != nil {
			return nil, err
		}
		var resp struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(msg, &resp); err != nil {
			continue
		}
		if resp.ID != reqID {
			continue
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("cdp %s error (%d): %s", method, resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func waitForCDPPageWS(ctx context.Context, port int) (string, error) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json", port)
	client := &http.Client{Timeout: 800 * time.Millisecond}
	deadline := time.Now().Add(8 * time.Second)
	if ctxDL, ok := ctx.Deadline(); ok && ctxDL.Before(deadline) {
		deadline = ctxDL
	}
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		resp, err := client.Do(req)
		if err == nil {
			var targets []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&targets)
			_ = resp.Body.Close()
			for _, t := range targets {
				if t.Type == "page" && t.WebSocketDebuggerURL != "" {
					return t.WebSocketDebuggerURL, nil
				}
			}
		}
		time.Sleep(80 * time.Millisecond)
	}
	return "", fmt.Errorf("timed out waiting for headless chromium CDP target")
}

// renderPNGViaCDP launches headless Chromium with a temporary DevTools endpoint,
// waits for the Chartrun render frame to finish painting, measures the full document
// scrollHeight, and captures an unclipped high-DPI PNG covering all panels and expanded tabs.
func renderPNGViaCDP(ctx context.Context, bin, profileDir, frameURL string, width, height int) ([]byte, error) {
	port, err := pickFreePort()
	if err != nil {
		return nil, err
	}
	args := []string{
		"--headless=new",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-gpu",
		"--no-sandbox",
		"--hide-scrollbars",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		"about:blank",
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	wsURL, err := waitForCDPPageWS(ctx, port)
	if err != nil {
		return nil, err
	}
	cdp, err := dialCDP(ctx, wsURL)
	if err != nil {
		return nil, err
	}
	defer cdp.Close()

	_, _ = cdp.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             width,
		"height":            height,
		"deviceScaleFactor": 2,
		"mobile":            false,
	})
	if _, err := cdp.call(ctx, "Page.navigate", map[string]any{"url": frameURL}); err != nil {
		return nil, err
	}

	const probeJS = `(() => {
		const root = document.documentElement;
		const body = document.body;
		const ready = !!(root && root.dataset && root.dataset.chartrunReady === '1');
		const docComplete = document.readyState === 'complete';
		const h = Math.ceil(Math.max(
			body ? body.scrollHeight : 0,
			root ? root.scrollHeight : 0
		));
		const containers = document.querySelectorAll('.recharts-responsive-container').length;
		let paintedSvgs = 0;
		document.querySelectorAll('.recharts-responsive-container svg.recharts-surface').forEach((svg) => {
			const r = svg.getBoundingClientRect();
			if (r.width > 0 && r.height > 0) paintedSvgs++;
		});
		return { ready, docComplete, height: h, containers, paintedSvgs };
	})()`

	captureHeight := height
	currentViewportHeight := height
	waitDeadline := time.Now().Add(15 * time.Second)
	fallbackAfter := time.Now().Add(6 * time.Second)
	if ctxDL, ok := ctx.Deadline(); ok && ctxDL.Before(waitDeadline) {
		waitDeadline = ctxDL.Add(-1500 * time.Millisecond)
	}
	for time.Now().Before(waitDeadline) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		resRaw, err := cdp.call(ctx, "Runtime.evaluate", map[string]any{
			"expression":    probeJS,
			"returnByValue": true,
		})
		if err == nil {
			var evalRes struct {
				Result struct {
					Value struct {
						Ready       bool `json:"ready"`
						DocComplete bool `json:"docComplete"`
						Height      int  `json:"height"`
						Containers  int  `json:"containers"`
						PaintedSvgs int  `json:"paintedSvgs"`
					} `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(resRaw, &evalRes) == nil {
				v := evalRes.Result.Value
				if v.Height > 0 {
					captureHeight = v.Height
				}
				clampedH := captureHeight
				if clampedH < minCaptureHeightPX {
					clampedH = minCaptureHeightPX
				}
				if clampedH > maxCaptureHeightPX {
					clampedH = maxCaptureHeightPX
				}
				// Expand viewport height as soon as content grows so below-the-fold
				// Recharts ResizeObservers fire and rasterize every SVG chart.
				if clampedH > currentViewportHeight {
					currentViewportHeight = clampedH
					_, _ = cdp.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
						"width":             width,
						"height":            currentViewportHeight,
						"deviceScaleFactor": 2,
						"mobile":            false,
					})
					time.Sleep(150 * time.Millisecond)
					continue
				}
				chartsPainted := v.Containers == 0 || v.PaintedSvgs >= v.Containers
				if (v.Ready && chartsPainted) || (v.DocComplete && chartsPainted && time.Now().After(fallbackAfter)) {
					break
				}
			}
		}
		time.Sleep(120 * time.Millisecond)
	}

	if captureHeight < minCaptureHeightPX {
		captureHeight = minCaptureHeightPX
	}
	if captureHeight > maxCaptureHeightPX {
		captureHeight = maxCaptureHeightPX
	}
	// Let the final compositor frame commit before capturing.
	time.Sleep(150 * time.Millisecond)

	shotRaw, err := cdp.call(ctx, "Page.captureScreenshot", map[string]any{
		"format":                "png",
		"fromSurface":           true,
		"captureBeyondViewport": true,
		"clip": map[string]any{
			"x":      0,
			"y":      0,
			"width":  width,
			"height": captureHeight,
			"scale":  1,
		},
	})
	if err != nil {
		return nil, err
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(shotRaw, &shot); err != nil || shot.Data == "" {
		return nil, fmt.Errorf("cdp captureScreenshot returned empty data")
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}
