package report

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitReadinessExponentialBackoff(t *testing.T) {
	var attempts atomic.Int32
	err := WaitReadiness(context.Background(), func(_ context.Context) (bool, error) {
		n := attempts.Add(1)
		return n >= 3, nil
	}, 4, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("expected sensor to succeed on 3rd attempt, got: %v", err)
	}
	if attempts.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts.Load())
	}
}

func TestWaitReadinessExhaustsRetries(t *testing.T) {
	err := WaitReadiness(context.Background(), func(_ context.Context) (bool, error) {
		return false, nil
	}, 2, 2*time.Millisecond)
	if err == nil {
		t.Fatalf("expected timeout error when sensor never becomes ready")
	}
}
