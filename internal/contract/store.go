package contract

import (
	"context"
	"errors"
)

var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("record already exists")
)

// ProjectRepository persists business project namespaces.
type ProjectRepository interface {
	Create(ctx context.Context, p Project) error
	Update(ctx context.Context, p Project) error
	GetByID(ctx context.Context, id string) (Project, error)
	List(ctx context.Context) ([]Project, error)
	Delete(ctx context.Context, id string) error
}

// DataSourceRepository persists datasource configurations and encrypted credentials scoped by project.
type DataSourceRepository interface {
	Create(ctx context.Context, ds DataSource) error
	Update(ctx context.Context, ds DataSource) error
	GetByID(ctx context.Context, id string) (DataSource, error)
	GetByName(ctx context.Context, projectID, name string) (DataSource, error)
	List(ctx context.Context, projectID string) ([]DataSource, error)
	Delete(ctx context.Context, id string) error
}

// PipelineRepository persists immutable pipeline versions and active pointers scoped by project.
type PipelineRepository interface {
	SaveVersion(ctx context.Context, v PipelineVersion) error
	GetActiveVersion(ctx context.Context, projectID, pipelineID string) (PipelineVersion, error)
	GetVersion(ctx context.Context, projectID, pipelineID string, version int) (PipelineVersion, error)
	ListVersions(ctx context.Context, projectID, pipelineID string) ([]PipelineVersion, error)
	SetActiveVersion(ctx context.Context, projectID, pipelineID string, version int) error
	SetActiveVersionWithReview(ctx context.Context, projectID, pipelineID string, version int, reviewedBy, comment string) error
	RejectVersion(ctx context.Context, projectID, pipelineID string, version int, reviewedBy, comment string) error
}

// RunRepository persists pipeline execution records and snapshot references scoped by project.
type RunRepository interface {
	Create(ctx context.Context, run RunRecord) error
	Update(ctx context.Context, run RunRecord) error
	GetByID(ctx context.Context, id string) (RunRecord, error)
	ListByPipeline(ctx context.Context, projectID, pipelineID string, limit int) ([]RunRecord, error)
}

// MCPTokenRepository persists read-only MCP sandbox tokens scoped by project.
type MCPTokenRepository interface {
	Create(ctx context.Context, token MCPToken) error
	GetByHash(ctx context.Context, tokenHash string) (MCPToken, error)
	List(ctx context.Context, projectID string) ([]MCPToken, error)
	Revoke(ctx context.Context, id string) error
	TouchLastUsed(ctx context.Context, id string) error
}

// AuditLogRepository persists append-only audit events for sensitive administrative operations.
type AuditLogRepository interface {
	Append(ctx context.Context, entry AuditLog) error
	List(ctx context.Context, projectID, action string, limit int) ([]AuditLog, error)
	ListPage(ctx context.Context, projectID, action string, limit, offset int) ([]AuditLog, int, error)
}

// UserRepository persists console accounts for multi-user RBAC (Pro).
type UserRepository interface {
	Create(ctx context.Context, u User) error
	Update(ctx context.Context, u User) error
	GetByID(ctx context.Context, id string) (User, error)
	GetByUsername(ctx context.Context, username string) (User, error)
	List(ctx context.Context) ([]User, error)
	Delete(ctx context.Context, id string) error
}

// Store aggregates all persistence repositories so SQLite can later be swapped for PostgreSQL.
type Store interface {
	Projects() ProjectRepository
	DataSources() DataSourceRepository
	Pipelines() PipelineRepository
	Runs() RunRepository
	MCPTokens() MCPTokenRepository
	AuditLogs() AuditLogRepository
	Users() UserRepository
	Close() error
}
