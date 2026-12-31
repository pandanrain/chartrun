package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseCronAndMatches(t *testing.T) {
	spec, err := ParseCron("30 8 * * 1-5")
	if err != nil {
		t.Fatalf("ParseCron failed: %v", err)
	}
	// 2026-12-25 is Friday (weekday 5)
	fri := time.Date(2026, 12, 25, 8, 30, 0, 0, time.UTC)
	if !spec.Matches(fri) {
		t.Fatalf("expected Friday 08:30 to match")
	}
	sat := time.Date(2026, 12, 26, 8, 30, 0, 0, time.UTC)
	if spec.Matches(sat) {
		t.Fatalf("expected Saturday 08:30 NOT to match 1-5")
	}

	stepSpec, err := ParseCron("*/15 * * * *")
	if err != nil {
		t.Fatalf("ParseCron step failed: %v", err)
	}
	if !stepSpec.Matches(time.Date(2026, 12, 25, 10, 45, 0, 0, time.UTC)) {
		t.Fatalf("expected :45 to match */15")
	}
}

func TestSchedulerTickIdempotency(t *testing.T) {
	s := New()
	spec, _ := ParseCron("0 9 * * *")
	var ran atomic.Int32
	s.Upsert(Job{
		ID:      "daily_brief",
		Spec:    spec,
		Enabled: true,
		Run: func(_ context.Context) error {
			ran.Add(1)
			return nil
		},
	})

	ts := time.Date(2026, 12, 25, 9, 0, 10, 0, time.UTC)
	if n := s.Tick(context.Background(), ts); n != 1 {
		t.Fatalf("expected 1 job triggered, got %d", n)
	}
	// Second tick within same minute must not double-trigger
	if n := s.Tick(context.Background(), ts.Add(15*time.Second)); n != 0 {
		t.Fatalf("expected 0 jobs on duplicate minute tick, got %d", n)
	}
	time.Sleep(20 * time.Millisecond)
	if ran.Load() != 1 {
		t.Fatalf("expected job run count 1, got %d", ran.Load())
	}
}

func TestParseCronSundaySeven(t *testing.T) {
	spec, err := ParseCron("0 9 * * 7")
	if err != nil {
		t.Fatalf("ParseCron DOW=7 failed: %v", err)
	}
	// 2026-12-27 is Sunday (time.Sunday == 0)
	sun := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	if !spec.Matches(sun) {
		t.Fatalf("expected Sunday 09:00 to match DOW=7")
	}
	mon := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	if spec.Matches(mon) {
		t.Fatalf("expected Monday 09:00 NOT to match DOW=7")
	}

	rangeSpec, err := ParseCron("0 9 * * 6-7")
	if err != nil {
		t.Fatalf("ParseCron DOW=6-7 failed: %v", err)
	}
	sat := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	if !rangeSpec.Matches(sat) || !rangeSpec.Matches(sun) {
		t.Fatalf("expected Saturday and Sunday to match 6-7")
	}
}

func TestSchedulerTickRecoversPanic(t *testing.T) {
	s := New()
	spec, _ := ParseCron("* * * * *")
	var attempts atomic.Int32
	s.Upsert(Job{
		ID:      "panicky_job",
		Spec:    spec,
		Enabled: true,
		Run: func(_ context.Context) error {
			if attempts.Add(1) == 1 {
				panic("boom")
			}
			return nil
		},
	})

	t1 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	if n := s.Tick(context.Background(), t1); n != 1 {
		t.Fatalf("expected first tick to launch job, got %d", n)
	}
	time.Sleep(30 * time.Millisecond)

	// Next minute must run again (proving panic was recovered and s.running lock was cleared)
	if n := s.Tick(context.Background(), t1.Add(time.Minute)); n != 1 {
		t.Fatalf("expected second tick after panic recovery to launch job, got %d", n)
	}
	time.Sleep(30 * time.Millisecond)
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 total attempts, got %d", attempts.Load())
	}
}
