package cache

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPlanDailyIncrementalCacheHitsAndMissRanges(t *testing.T) {
	c := NewPartitionCache(t.TempDir())
	qHash := QueryHash("orders_db", "SELECT dt, sum(amount) FROM orders", map[string]any{"region": "sg"}, "start_date", "end_date")

	// Pre-populate 30 days of cached parquet files: 2026-12-01 through 2026-12-30
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 30; i++ {
		dt := start.AddDate(0, 0, i).Format(dateLayout)
		p := c.PartitionPath("orders_db", qHash, dt)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		// Skip 2026-12-10 to simulate a mid-range missing day
		if dt == "2026-12-10" {
			continue
		}
		if err := os.WriteFile(p, []byte("PAR1dummy"), 0o644); err != nil {
			t.Fatalf("write dummy parquet: %v", err)
		}
	}

	// Today is 2026-12-30, immutable_after = 2d => cutoff = 2026-12-28.
	// 2026-12-29 and 2026-12-30 are mutable and must be refetched even though files exist!
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	plan, err := c.PlanDaily("orders_db", qHash, "2026-12-01", "2026-12-30", 48*time.Hour, now)
	if err != nil {
		t.Fatalf("PlanDaily failed: %v", err)
	}

	// 28 immutable days minus 1 missing day (Dec 10) = 27 cache hits
	if plan.CacheHits != 27 {
		t.Fatalf("expected 27 cache hits, got %d", plan.CacheHits)
	}
	// Misses: Dec 10 (1 day) + Dec 29..30 (2 mutable days) = 3 misses grouped into 2 ranges
	if plan.CacheMisses != 3 {
		t.Fatalf("expected 3 cache misses, got %d", plan.CacheMisses)
	}
	if len(plan.MissRanges) != 2 {
		t.Fatalf("expected 2 contiguous miss ranges, got %+v", plan.MissRanges)
	}
	if plan.MissRanges[0] != (DateRange{Start: "2026-12-10", End: "2026-12-10"}) {
		t.Fatalf("unexpected first miss range: %+v", plan.MissRanges[0])
	}
	if plan.MissRanges[1] != (DateRange{Start: "2026-12-29", End: "2026-12-30"}) {
		t.Fatalf("unexpected second miss range: %+v", plan.MissRanges[1])
	}
}

func TestSingleflightDeduplicatesConcurrentExtracts(t *testing.T) {
	c := NewPartitionCache(t.TempDir())
	var execCount atomic.Int32

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	results := make([]string, workers)

	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			val, _, err := c.DoSingleflight(context.Background(), "same-key", func(_ context.Context) (string, error) {
				execCount.Add(1)
				time.Sleep(30 * time.Millisecond)
				return "/tmp/shared.parquet", nil
			})
			if err != nil {
				t.Errorf("DoSingleflight failed: %v", err)
				return
			}
			results[idx] = val
		}(i)
	}
	wg.Wait()

	if got := execCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 underlying execution, got %d", got)
	}
	for i, r := range results {
		if r != "/tmp/shared.parquet" {
			t.Fatalf("worker %d got unexpected result %q", i, r)
		}
	}
}

func TestParseImmutableDuration(t *testing.T) {
	d, err := ParseImmutableDuration("2d")
	if err != nil || d != 48*time.Hour {
		t.Fatalf("expected 48h for 2d, got %v (err=%v)", d, err)
	}
	d, err = ParseImmutableDuration("12h")
	if err != nil || d != 12*time.Hour {
		t.Fatalf("expected 12h, got %v (err=%v)", d, err)
	}
}
