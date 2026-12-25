package engine

import (
	"context"
	"sync"
	"time"
)

// SourceLimiter enforces per-datasource maximum concurrency and QPS token-bucket throttling.
type SourceLimiter struct {
	mu       sync.Mutex
	limiters map[string]*perSourceGate
}

type perSourceGate struct {
	sem     chan struct{}
	qps     float64
	mu      sync.Mutex
	nextAt  time.Time
	minStep time.Duration
}

// NewSourceLimiter creates an empty per-source rate & concurrency limiter.
func NewSourceLimiter() *SourceLimiter {
	return &SourceLimiter{
		limiters: make(map[string]*perSourceGate),
	}
}

// Acquire blocks until a concurrency slot and QPS token are available for sourceKey,
// returning a release function that must be called when the extract finishes.
func (l *SourceLimiter) Acquire(ctx context.Context, sourceKey string, maxConcurrency int, qpsLimit float64) (func(), error) {
	gate := l.getOrCreate(sourceKey, maxConcurrency, qpsLimit)

	// 1. Acquire concurrency semaphore slot
	select {
	case gate.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	release := func() {
		<-gate.sem
	}

	// 2. Enforce QPS pacing if configured
	if gate.minStep > 0 {
		wait := gate.reserveSlot()
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				release()
				return nil, ctx.Err()
			}
		}
	}

	return release, nil
}

func (l *SourceLimiter) getOrCreate(sourceKey string, maxConcurrency int, qpsLimit float64) *perSourceGate {
	l.mu.Lock()
	defer l.mu.Unlock()
	if g, ok := l.limiters[sourceKey]; ok {
		return g
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 4
	}
	var step time.Duration
	if qpsLimit > 0 {
		step = time.Duration(float64(time.Second) / qpsLimit)
	}
	g := &perSourceGate{
		sem:     make(chan struct{}, maxConcurrency),
		qps:     qpsLimit,
		minStep: step,
	}
	l.limiters[sourceKey] = g
	return g
}

func (g *perSourceGate) reserveSlot() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now()
	if g.nextAt.IsZero() || !g.nextAt.After(now) {
		g.nextAt = now.Add(g.minStep)
		return 0
	}
	wait := g.nextAt.Sub(now)
	g.nextAt = g.nextAt.Add(g.minStep)
	return wait
}
