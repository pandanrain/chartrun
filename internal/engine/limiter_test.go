package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSourceLimiterConcurrencyCap(t *testing.T) {
	limiter := NewSourceLimiter()
	var active atomic.Int32
	var maxSeen atomic.Int32

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := limiter.Acquire(context.Background(), "mysql_prod", 2, 0)
			if err != nil {
				t.Errorf("Acquire failed: %v", err)
				return
			}
			defer release()

			cur := active.Add(1)
			for {
				prev := maxSeen.Load()
				if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			active.Add(-1)
		}()
	}
	wg.Wait()

	if maxSeen.Load() > 2 {
		t.Fatalf("concurrency exceeded cap of 2: maxSeen=%d", maxSeen.Load())
	}
}

func TestSourceLimiterQPSPacing(t *testing.T) {
	limiter := NewSourceLimiter()
	start := time.Now()
	for i := 0; i < 3; i++ {
		release, err := limiter.Acquire(context.Background(), "ads_api", 4, 50) // 20ms per request
		if err != nil {
			t.Fatalf("Acquire failed: %v", err)
		}
		release()
	}
	elapsed := time.Since(start)
	if elapsed < 35*time.Millisecond {
		t.Fatalf("expected QPS pacing >= 35ms for 3 calls at 50 QPS, got %v", elapsed)
	}
}
