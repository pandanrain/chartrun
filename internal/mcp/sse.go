package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// SSETransport exposes the MCP Server over HTTP Server-Sent Events (GET /sse + POST /message)
// so remote Coding Agents that prefer MCP SSE over stdio can connect via Bearer chrt_ro_* tokens.
type SSETransport struct {
	server   *Server
	mu       sync.RWMutex
	sessions map[string]chan []byte
}

// NewSSETransport wraps an existing MCP Server with HTTP SSE session management.
func NewSSETransport(srv *Server) *SSETransport {
	return &SSETransport{
		server:   srv,
		sessions: make(map[string]chan []byte),
	}
}

// HandleSSE opens a Server-Sent Events stream and announces the message POST endpoint.
func (t *SSETransport) HandleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	sessionID := newSSESessionID()
	ch := make(chan []byte, 32)

	t.mu.Lock()
	t.sessions[sessionID] = ch
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.sessions, sessionID)
		t.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Announce JSON-RPC POST endpoint per MCP SSE spec.
	fmt.Fprintf(w, "event: endpoint\ndata: /api/v1/mcp/message?session=%s\n\n", sessionID)
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case payload := <-ch:
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

// HandleMessage accepts a JSON-RPC 2.0 request for an active SSE session and pushes the response over SSE.
func (t *SSETransport) HandleMessage(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session")
	t.mu.RLock()
	ch, ok := t.sessions[sessionID]
	t.mu.RUnlock()
	if !ok {
		http.Error(w, "unknown or closed SSE session", http.StatusNotFound)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON-RPC request: "+err.Error(), http.StatusBadRequest)
		return
	}

	resp := t.server.HandleRequest(r.Context(), req)
	encoded, err := json.Marshal(resp)
	if err != nil {
		http.Error(w, "marshal response failed", http.StatusInternalServerError)
		return
	}

	select {
	case ch <- encoded:
		w.WriteHeader(http.StatusAccepted)
	default:
		http.Error(w, "session buffer full", http.StatusServiceUnavailable)
	}
}

func newSSESessionID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
