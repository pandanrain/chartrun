package engine

import (
	"testing"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
)

func TestResolveDynamicDateExpr(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 30, 0, 0, time.FixedZone("CST", 8*3600))

	cases := []struct {
		in      string
		want    string
		matched bool
	}{
		{"today", "2026-12-31", true},
		{"  TODAY  ", "2026-12-31", true},
		{"yesterday", "2026-12-30", true},
		{"tomorrow", "2027-01-01", true},
		{"today-6d", "2026-12-25", true},
		{"today - 6d", "2026-12-25", true},
		{"today-1d", "2026-12-30", true},
		{"today-29", "2026-12-02", true},
		{"today+2d", "2027-01-02", true},
		{"yesterday-6d", "2026-12-24", true},
		{"today-1w", "2026-12-24", true},
		{"today-1m", "2026-11-30", true},
		{"month_start", "2026-12-01", true},
		{"last_month_start", "2026-11-01", true},
		{"last_month_end", "2026-11-30", true},
		{"year_start", "2026-01-01", true},
		{"2026-12-29", "", false},
		{"today_orders", "", false},
		{"", "", false},
	}

	for _, tc := range cases {
		got, ok := ResolveDynamicDateExpr(tc.in, now)
		if ok != tc.matched || got != tc.want {
			t.Errorf("ResolveDynamicDateExpr(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.matched)
		}
	}
}

func TestResolveDynamicParamsPreservesNonDateValues(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	in := map[string]any{
		"start_date": "today-6d",
		"end_date":   "today",
		"channel":    "today_special",
		"limit":      100,
	}
	got := ResolveDynamicParams(in, now)
	if got["start_date"] != "2026-12-25" {
		t.Fatalf("start_date = %v, want 2026-12-25", got["start_date"])
	}
	if got["end_date"] != "2026-12-31" {
		t.Fatalf("end_date = %v, want 2026-12-31", got["end_date"])
	}
	if got["channel"] != "today_special" {
		t.Fatalf("channel = %v, want today_special", got["channel"])
	}
	if got["limit"] != 100 {
		t.Fatalf("limit = %v, want 100", got["limit"])
	}
}

func TestApplyDefaultDateParams(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	manifest := contract.PipelineManifest{
		Name: "daily_orders",
		Extracts: []contract.ExtractSpec{
			{
				Name: "orders",
				SQL:  "SELECT dt, amount FROM orders WHERE dt >= '{{param.start_date}}' AND dt <= '{{param.end_date}}'",
			},
		},
	}

	got := ApplyDefaultDateParams(map[string]any{}, manifest, now, 6)
	if got["start_date"] != "2026-12-25" || got["end_date"] != "2026-12-31" {
		t.Fatalf("got (%v, %v), want (2026-12-25, 2026-12-31)", got["start_date"], got["end_date"])
	}

	// Explicit override must not be overwritten.
	gotOverride := ApplyDefaultDateParams(map[string]any{"start_date": "2026-12-01", "end_date": "2026-12-10"}, manifest, now, 6)
	if gotOverride["start_date"] != "2026-12-01" || gotOverride["end_date"] != "2026-12-10" {
		t.Fatalf("explicit dates overwritten: %v", gotOverride)
	}
}
