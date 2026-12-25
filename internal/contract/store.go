package contract

import (
	"context"
	"errors"
)

var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("record already exists")
)

// DataSourceRepository persists datasource configurations and encrypted credentials.
type DataSourceRepository interface {
	Create(ctx context.Context, ds DataSource) error
	Update(ctx context.Context, ds DataSource) error
	GetByID(ctx context.Context, id string) (DataSource, error)
	GetByName(ctx context.Context, name string) (DataSource, error)
	List(ctx context.Context) ([]DataSource, error)
	Delete(ctx context.Context, id string) error
}

// PipelineRepository persists immutable pipeline versions and active pointers.
type PipelineRepository interface {
	SaveVersion(ctx context.Context, v PipelineVersion) error
	GetActiveVersion(ctx context.Context, pipelineID string) (PipelineVersion, error)
	GetVersion(ctx context.Context, pipelineID string, version int) (PipelineVersion, error)
	ListVersions(ctx context.Context, pipelineID string) ([]PipelineVersion, error)
	SetActiveVersion(ctx context.Context, pipelineID string, version int) error
}

// RunRepository persists pipeline execution records and snapshot references.
type RunRepository interface {
	Create(ctx context.Context, run RunRecord) error
	Update(ctx context.Context, run RunRecord) error
	GetByID(ctx context.Context, id string) (RunRecord, error)
	ListByPipeline(ctx context.Context, pipelineID string, limit int) ([]RunRecord, error)
}

// MCPTokenRepository persists read-only MCP sandbox tokens.
type MCPTokenRepository interface {
	Create(ctx context.Context, token MCPToken) error
	GetByHash(ctx context.Context, tokenHash string) (MCPToken, error)
	List(ctx context.Context) ([]MCPToken, error)
	Revoke(ctx context.Context, id string) error
	TouchLastUsed(ctx context.Context, id string) error
}

// Store aggregates all persistence repositories so SQLite can later be swapped for PostgreSQL.
type Store interface {
	DataSources() DataSourceRepository
	Pipelines() PipelineRepository
	Runs() RunRepository
	MCPTokens() MCPTokenRepository
	Close() error
}
