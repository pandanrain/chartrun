package contract

import (
	"context"
	"time"
)

const (
	DefaultMaxRows      = 100000
	DefaultSandboxRows  = 100
	DefaultRowGroupSize = 10000
	DefaultTimeout      = 30 * time.Second
)

// RecordStream provides forward-only streaming access to extracted rows so memory stays bounded.
type RecordStream interface {
	Schema() Schema
	Next() bool
	Record() Record
	Err() error
	Close() error
}

// ExtractRequest carries all inputs needed by an Extractor plugin.
type ExtractRequest struct {
	DataSource       DataSource
	DecryptedSecrets map[string]string
	Spec             ExtractSpec
	SandboxMode      bool // Enforces LIMIT 100 and read-only safeguards when true
	MaxRows          int
	Timeout          time.Duration
}

// EffectiveMaxRows computes the row cap applied to this extraction.
func (r ExtractRequest) EffectiveMaxRows() int {
	maxRows := r.MaxRows
	if maxRows <= 0 {
		maxRows = r.Spec.MaxRows
	}
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}
	if r.SandboxMode && maxRows > DefaultSandboxRows {
		return DefaultSandboxRows
	}
	return maxRows
}

// EffectiveTimeout computes the execution timeout applied to this extraction.
func (r ExtractRequest) EffectiveTimeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	if r.Spec.TimeoutSeconds > 0 {
		return time.Duration(r.Spec.TimeoutSeconds) * time.Second
	}
	return DefaultTimeout
}

// Extractor pulls rows from a specific SourceType as a bounded RecordStream.
type Extractor interface {
	Type() SourceType
	Extract(ctx context.Context, req ExtractRequest) (RecordStream, error)
}

// ExtractorRegistry resolves an Extractor implementation for a given SourceType.
type ExtractorRegistry interface {
	Register(ext Extractor) error
	Get(sourceType SourceType) (Extractor, error)
	Types() []SourceType
}
