package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dateLayout = "2006-01-02"

// DateRange represents an inclusive calendar date window [Start, End] in YYYY-MM-DD.
type DateRange struct {
	Start string
	End   string
}

// PartitionPlan describes which daily partitions already exist in local cache
// and which contiguous date ranges must be fetched from the remote source.
type PartitionPlan struct {
	CachedPaths []string
	MissRanges  []DateRange
	CacheHits   int
	CacheMisses int
}

// PartitionCache manages daily Parquet partition caching and in-flight singleflight deduplication.
type PartitionCache struct {
	rootDir string
	sf      *Singleflight[string]
}

// NewPartitionCache creates a partition cache rooted at rootDir.
func NewPartitionCache(rootDir string) *PartitionCache {
	return &PartitionCache{
		rootDir: rootDir,
		sf:      NewSingleflight[string](),
	}
}

// RootDir returns the cache base directory.
func (c *PartitionCache) RootDir() string {
	return c.rootDir
}

// QueryHash deterministically hashes the extract identity (sourceRef + query/config + non-date params).
func QueryHash(sourceRef string, queryFingerprint string, params map[string]any, excludeKeys ...string) string {
	excluded := make(map[string]struct{}, len(excludeKeys))
	for _, k := range excludeKeys {
		excluded[k] = struct{}{}
	}

	filtered := make(map[string]any, len(params))
	for k, v := range params {
		if _, skip := excluded[k]; skip {
			continue
		}
		filtered[k] = v
	}

	canonicalParams := canonicalJSON(filtered)
	h := sha256.New()
	_, _ = h.Write([]byte(sourceRef))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(queryFingerprint))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(canonicalParams))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// PartitionPath returns the deterministic Parquet path for a single daily partition.
func (c *PartitionCache) PartitionPath(sourceRef, queryHash, dt string) string {
	safeSource := sanitizePathSegment(sourceRef)
	return filepath.Join(c.rootDir, "partitions", safeSource, queryHash, dt+".parquet")
}

// UnpartitionedPath returns the deterministic Parquet path for a full (non-partitioned) extract.
func (c *PartitionCache) UnpartitionedPath(sourceRef, queryHash string) string {
	safeSource := sanitizePathSegment(sourceRef)
	return filepath.Join(c.rootDir, "runs", safeSource, queryHash+".parquet")
}

// PlanDaily computes cache hits vs. minimal contiguous miss ranges for [startDate, endDate].
// Partitions older than (now - immutableAfter) that exist on disk are served directly from cache.
func (c *PartitionCache) PlanDaily(
	sourceRef string,
	queryHash string,
	startDate string,
	endDate string,
	immutableAfter time.Duration,
	now time.Time,
) (PartitionPlan, error) {
	start, err := time.Parse(dateLayout, strings.TrimSpace(startDate))
	if err != nil {
		return PartitionPlan{}, fmt.Errorf("invalid start_date %q: %w", startDate, err)
	}
	end, err := time.Parse(dateLayout, strings.TrimSpace(endDate))
	if err != nil {
		return PartitionPlan{}, fmt.Errorf("invalid end_date %q: %w", endDate, err)
	}
	if end.Before(start) {
		return PartitionPlan{}, fmt.Errorf("end_date %q is before start_date %q", endDate, startDate)
	}

	if immutableAfter <= 0 {
		immutableAfter = 48 * time.Hour // default 2d
	}
	todayUTC := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	immutableCutoff := todayUTC.Add(-immutableAfter)

	var plan PartitionPlan
	var currentMiss *DateRange

	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		dt := d.Format(dateLayout)
		path := c.PartitionPath(sourceRef, queryHash, dt)

		isImmutable := !d.After(immutableCutoff)
		if isImmutable && fileExistsNonEmpty(path) {
			if currentMiss != nil {
				plan.MissRanges = append(plan.MissRanges, *currentMiss)
				currentMiss = nil
			}
			plan.CachedPaths = append(plan.CachedPaths, path)
			plan.CacheHits++
			continue
		}

		plan.CacheMisses++
		if currentMiss == nil {
			currentMiss = &DateRange{Start: dt, End: dt}
		} else {
			currentMiss.End = dt
		}
	}

	if currentMiss != nil {
		plan.MissRanges = append(plan.MissRanges, *currentMiss)
	}
	return plan, nil
}

// DoSingleflight deduplicates concurrent identical extractions by key so only one caller
// hits the remote datasource while peers wait and reuse the resulting Parquet path.
func (c *PartitionCache) DoSingleflight(ctx context.Context, key string, fn func(context.Context) (string, error)) (string, bool, error) {
	return c.sf.Do(ctx, key, fn)
}

// ParseImmutableDuration parses strings like "2d", "7d", "48h", or "0d".
func ParseImmutableDuration(raw string) (time.Duration, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 48 * time.Hour, nil
	}
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || days < 0 {
			return 0, fmt.Errorf("invalid day duration %q", raw)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// Singleflight deduplicates concurrent function calls sharing the same key.
type Singleflight[T any] struct {
	mu    sync.Mutex
	calls map[string]*sfCall[T]
}

type sfCall[T any] struct {
	done chan struct{}
	val  T
	err  error
}

// NewSingleflight creates a typed Singleflight group.
func NewSingleflight[T any]() *Singleflight[T] {
	return &Singleflight[T]{
		calls: make(map[string]*sfCall[T]),
	}
}

// Do executes fn at most once concurrently for a given key.
// Returns (value, shared, error) where shared=true indicates the caller reused an in-flight call.
func (g *Singleflight[T]) Do(ctx context.Context, key string, fn func(context.Context) (T, error)) (T, bool, error) {
	g.mu.Lock()
	if call, ok := g.calls[key]; ok {
		g.mu.Unlock()
		select {
		case <-call.done:
			return call.val, true, call.err
		case <-ctx.Done():
			var zero T
			return zero, true, ctx.Err()
		}
	}

	call := &sfCall[T]{done: make(chan struct{})}
	g.calls[key] = call
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(call.done)
	}()

	call.val, call.err = fn(ctx)
	return call.val, false, call.err
}

func fileExistsNonEmpty(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Size() > 0
}

func sanitizePathSegment(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

func canonicalJSON(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		vb, _ := json.Marshal(m[k])
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.String()
}
