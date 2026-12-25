package extractor

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/parquetio"
)

// Registry is a thread-safe implementation of contract.ExtractorRegistry.
type Registry struct {
	mu         sync.RWMutex
	extractors map[contract.SourceType]contract.Extractor
}

var _ contract.ExtractorRegistry = (*Registry)(nil)

// NewRegistry creates an empty extractor registry.
func NewRegistry() *Registry {
	return &Registry{
		extractors: make(map[contract.SourceType]contract.Extractor),
	}
}

// NewDefaultRegistry wires all built-in Phase 1 extractors.
func NewDefaultRegistry(guard contract.SQLGuard) *Registry {
	reg := NewRegistry()
	_ = reg.Register(NewSQLExtractor(contract.SourceSQLite, "sqlite", contract.DialectSQLite, guard))
	_ = reg.Register(NewSQLExtractor(contract.SourcePostgres, "pgx", contract.DialectPostgres, guard))
	_ = reg.Register(NewSQLExtractor(contract.SourceMySQL, "mysql", contract.DialectMySQL, guard))
	_ = reg.Register(NewSQLExtractor(contract.SourceClickHouse, "clickhouse", contract.DialectClickHouse, guard))
	_ = reg.Register(NewCSVExtractor())
	_ = reg.Register(NewHTTPExtractor(nil))
	_ = reg.Register(NewScriptExtractor())
	return reg
}

// Register adds an extractor plugin to the registry.
func (r *Registry) Register(ext contract.Extractor) error {
	if ext == nil {
		return fmt.Errorf("extractor is nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t := ext.Type()
	if _, exists := r.extractors[t]; exists {
		return fmt.Errorf("extractor for source type %q already registered", t)
	}
	r.extractors[t] = ext
	return nil
}

// Get returns the extractor registered for sourceType.
func (r *Registry) Get(sourceType contract.SourceType) (contract.Extractor, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ext, ok := r.extractors[sourceType]
	if !ok {
		return nil, fmt.Errorf("no extractor registered for source type %q", sourceType)
	}
	return ext, nil
}

// Types returns all registered source types in sorted order.
func (r *Registry) Types() []contract.SourceType {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]contract.SourceType, 0, len(r.extractors))
	for t := range r.extractors {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ExtractToParquet runs an extraction and streams its normalized output straight to a Parquet file.
func ExtractToParquet(
	ctx context.Context,
	reg contract.ExtractorRegistry,
	req contract.ExtractRequest,
	destPath string,
) (contract.ExtractResult, error) {
	start := time.Now()
	ext, err := reg.Get(req.DataSource.Type)
	if err != nil {
		return contract.ExtractResult{}, err
	}

	timeout := req.EffectiveTimeout()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	stream, err := ext.Extract(runCtx, req)
	if err != nil {
		return contract.ExtractResult{}, err
	}
	defer stream.Close()

	maxRows := req.EffectiveMaxRows()
	stats, err := parquetio.WriteStreamToFile(runCtx, destPath, stream, maxRows, contract.DefaultRowGroupSize)
	if err != nil {
		return contract.ExtractResult{}, err
	}

	return contract.ExtractResult{
		Name:        req.Spec.Name,
		ParquetPath: destPath,
		Schema:      stream.Schema(),
		RowCount:    stats.RowCount,
		RowGroups:   stats.RowGroups,
		Truncated:   stats.Truncated,
		Duration:    time.Since(start),
	}, nil
}
