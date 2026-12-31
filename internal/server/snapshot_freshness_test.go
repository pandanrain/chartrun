package server

import (
	"net/http"
	"testing"
	"time"
)

func TestTryReadSnapshotFreshnessAndParams(t *testing.T) {
	h := newE2EHarness(t)

	setupRec := h.do("POST", "/api/v1/auth/setup", map[string]string{"password": "AdminPass123!"}, nil, nil)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d", setupRec.Code)
	}
	adminCookie := extractSessionCookie(t, setupRec)

	if rec := h.do("POST", "/api/v1/datasources", map[string]any{
		"name":   "biz_sqlite",
		"type":   "sqlite",
		"config": map[string]any{"path": h.bizDBPath},
	}, adminCookie, nil); rec.Code != http.StatusCreated {
		t.Fatalf("create datasource failed: %d %s", rec.Code, rec.Body.String())
	}

	// 1. Manual run with custom params creates a snapshot, but default (no-param) preview must NOT reuse it.
	if rec := h.do("POST", "/api/v1/pipelines/daily_rev/run", map[string]any{
		"params": map[string]any{"start_date": "2026-12-20", "end_date": "2026-12-24"},
	}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("custom-param run failed: %d %s", rec.Code, rec.Body.String())
	}
	prevCustom := h.do("GET", "/api/v1/pipelines/daily_rev/preview", nil, adminCookie, nil)
	if prevCustom.Code != http.StatusOK {
		t.Fatalf("preview failed: %d", prevCustom.Code)
	}
	if fromSnap, _ := decodeJSON(t, prevCustom)["from_snapshot"].(bool); fromSnap {
		t.Fatalf("expected default preview to bypass snapshot created with custom params")
	}

	// 2. Manual run with default (empty) params creates a today snapshot -> default preview reuses it.
	if rec := h.do("POST", "/api/v1/pipelines/daily_rev/run", map[string]any{}, adminCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("default run failed: %d %s", rec.Code, rec.Body.String())
	}
	prevSameDay := h.do("GET", "/api/v1/pipelines/daily_rev/preview", nil, adminCookie, nil)
	if prevSameDay.Code != http.StatusOK {
		t.Fatalf("same-day preview failed: %d", prevSameDay.Code)
	}
	if fromSnap, _ := decodeJSON(t, prevSameDay)["from_snapshot"].(bool); !fromSnap {
		t.Fatalf("expected same-day default preview to serve from snapshot")
	}

	// 3. Advance server clock to next calendar day -> stale cross-day snapshot must be bypassed automatically.
	h.srv.nowFn = func() time.Time { return time.Now().AddDate(0, 0, 1) }
	prevNextDay := h.do("GET", "/api/v1/pipelines/daily_rev/preview", nil, adminCookie, nil)
	if prevNextDay.Code != http.StatusOK {
		t.Fatalf("next-day preview failed: %d", prevNextDay.Code)
	}
	if fromSnap, _ := decodeJSON(t, prevNextDay)["from_snapshot"].(bool); fromSnap {
		t.Fatalf("expected cross-day default preview to bypass stale snapshot and re-execute")
	}
}
