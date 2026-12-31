package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CronSpec represents a parsed 5-field standard cron expression:
// minute (0-59) hour (0-23) day-of-month (1-31) month (1-12) day-of-week (0-6, 0=Sun).
type CronSpec struct {
	Raw    string
	Minute [60]bool
	Hour   [24]bool
	DOM    [32]bool
	Month  [13]bool
	DOW    [7]bool
}

// ParseCron parses a 5-field cron string supporting '*', '*/n', 'a-b', and 'a,b,c'.
func ParseCron(expr string) (CronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return CronSpec{}, fmt.Errorf("cron expression %q must have 5 fields (min hour dom month dow)", expr)
	}
	spec := CronSpec{Raw: expr}
	if err := parseField(fields[0], 0, 59, spec.Minute[:]); err != nil {
		return CronSpec{}, fmt.Errorf("cron minute: %w", err)
	}
	if err := parseField(fields[1], 0, 23, spec.Hour[:]); err != nil {
		return CronSpec{}, fmt.Errorf("cron hour: %w", err)
	}
	if err := parseField(fields[2], 1, 31, spec.DOM[:]); err != nil {
		return CronSpec{}, fmt.Errorf("cron dom: %w", err)
	}
	if err := parseField(fields[3], 1, 12, spec.Month[:]); err != nil {
		return CronSpec{}, fmt.Errorf("cron month: %w", err)
	}
	var dowBits [8]bool
	if err := parseField(fields[4], 0, 7, dowBits[:]); err != nil {
		return CronSpec{}, fmt.Errorf("cron dow: %w", err)
	}
	for i := 0; i < 7; i++ {
		spec.DOW[i] = dowBits[i]
	}
	if dowBits[7] {
		spec.DOW[0] = true
	}
	return spec, nil
}

// Matches reports whether t (truncated to minute) satisfies the cron schedule.
func (c CronSpec) Matches(t time.Time) bool {
	return c.Minute[t.Minute()] &&
		c.Hour[t.Hour()] &&
		c.DOM[t.Day()] &&
		c.Month[int(t.Month())] &&
		c.DOW[int(t.Weekday())]
}

func parseField(field string, minVal, maxVal int, bits []bool) error {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty cron segment")
		}
		step := 1
		rangePart := part
		if strings.Contains(part, "/") {
			pieces := strings.SplitN(part, "/", 2)
			rangePart = pieces[0]
			s, err := strconv.Atoi(pieces[1])
			if err != nil || s <= 0 {
				return fmt.Errorf("invalid step %q", pieces[1])
			}
			step = s
		}

		start, end := minVal, maxVal
		if rangePart != "*" {
			if strings.Contains(rangePart, "-") {
				bounds := strings.SplitN(rangePart, "-", 2)
				var err1, err2 error
				start, err1 = strconv.Atoi(bounds[0])
				end, err2 = strconv.Atoi(bounds[1])
				if err1 != nil || err2 != nil || start < minVal || end > maxVal || start > end {
					return fmt.Errorf("invalid range %q", rangePart)
				}
			} else {
				v, err := strconv.Atoi(rangePart)
				if err != nil || v < minVal || v > maxVal {
					return fmt.Errorf("value %q out of range [%d,%d]", rangePart, minVal, maxVal)
				}
				start, end = v, v
			}
		}

		for v := start; v <= end; v += step {
			bits[v] = true
		}
	}
	return nil
}

// Job is a named recurring task executed in-process by Scheduler.
type Job struct {
	ID      string
	Spec    CronSpec
	Enabled bool
	Run     func(ctx context.Context) error
}

// Scheduler runs registered Cron jobs in-process with minute-level evaluation
// and per-job non-reentrant execution guards.
type Scheduler struct {
	mu      sync.RWMutex
	jobs    map[string]*Job
	running map[string]bool
	lastMin int64
}

// New creates a new lightweight in-process Scheduler.
func New() *Scheduler {
	return &Scheduler{
		jobs:    make(map[string]*Job),
		running: make(map[string]bool),
	}
}

// Upsert registers or updates a scheduled job.
func (s *Scheduler) Upsert(job Job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := job
	s.jobs[job.ID] = &cp
}

// Remove deletes a scheduled job by ID.
func (s *Scheduler) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.jobs, id)
}

// ClearByPrefix removes all jobs whose ID starts with prefix (used during hot-reload).
func (s *Scheduler) ClearByPrefix(prefix string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.jobs {
		if strings.HasPrefix(id, prefix) {
			delete(s.jobs, id)
		}
	}
}

// ClearAll removes all registered jobs (used during full multi-project hot-reload).
func (s *Scheduler) ClearAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = make(map[string]*Job)
}

// Tick evaluates all enabled jobs at timestamp t (idempotent per minute, non-reentrant per job).
func (s *Scheduler) Tick(ctx context.Context, t time.Time) int {
	minKey := t.Truncate(time.Minute).Unix()
	s.mu.Lock()
	if s.lastMin == minKey {
		s.mu.Unlock()
		return 0
	}
	s.lastMin = minKey
	var due []*Job
	for _, j := range s.jobs {
		if j.Enabled && j.Spec.Matches(t) && !s.running[j.ID] {
			s.running[j.ID] = true
			due = append(due, j)
		}
	}
	s.mu.Unlock()

	for _, j := range due {
		go func(job *Job) {
			defer func() {
				_ = recover()
				s.mu.Lock()
				delete(s.running, job.ID)
				s.mu.Unlock()
			}()
			_ = job.Run(ctx)
		}(j)
	}
	return len(due)
}

// Start runs the background scheduler loop until ctx is canceled.
func (s *Scheduler) Start(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.Tick(ctx, now)
		}
	}
}
