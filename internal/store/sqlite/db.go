package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/chartrun/internal/contract"
)

// Store implements contract.Store backed by SQLite in WAL mode.
type Store struct {
	db          *sql.DB
	dataSources *dataSourceRepo
	pipelines   *pipelineRepo
	runs        *runRepo
	mcpTokens   *mcpTokenRepo
}

var _ contract.Store = (*Store)(nil)

// Open initializes a SQLite database at dbPath with WAL mode and runs schema migrations.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create sqlite parent dir: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite db: %w", err)
	}

	// Single writer pool prevents SQLITE_BUSY under concurrent goroutines.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}

	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite schema: %w", err)
	}

	s := &Store{
		db:          db,
		dataSources: &dataSourceRepo{db: db},
		pipelines:   &pipelineRepo{db: db},
		runs:        &runRepo{db: db},
		mcpTokens:   &mcpTokenRepo{db: db},
	}
	return s, nil
}

func (s *Store) DataSources() contract.DataSourceRepository { return s.dataSources }
func (s *Store) Pipelines() contract.PipelineRepository     { return s.pipelines }
func (s *Store) Runs() contract.RunRepository               { return s.runs }
func (s *Store) MCPTokens() contract.MCPTokenRepository     { return s.mcpTokens }
func (s *Store) Close() error                               { return s.db.Close() }

const schemaDDL = `
CREATE TABLE IF NOT EXISTS data_sources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	type TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	encrypted_secrets TEXT NOT NULL DEFAULT '',
	secret_keys_json TEXT NOT NULL DEFAULT '[]',
	labels_json TEXT NOT NULL DEFAULT '{}',
	max_concurrency INTEGER NOT NULL DEFAULT 4,
	qps_limit REAL NOT NULL DEFAULT 10.0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pipeline_versions (
	id TEXT PRIMARY KEY,
	pipeline_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'active',
	manifest_yaml TEXT NOT NULL,
	checksum TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(pipeline_id, version)
);
CREATE INDEX IF NOT EXISTS idx_pipeline_versions_pid ON pipeline_versions(pipeline_id, version DESC);

CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY,
	pipeline_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	trigger TEXT NOT NULL,
	status TEXT NOT NULL,
	params_json TEXT NOT NULL DEFAULT '{}',
	snapshot_path TEXT NOT NULL DEFAULT '',
	row_count INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_runs_pipeline_started ON runs(pipeline_id, started_at DESC);

CREATE TABLE IF NOT EXISTS mcp_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	scope TEXT NOT NULL DEFAULT 'readonly',
	expires_at TEXT NOT NULL,
	revoked_at TEXT,
	created_at TEXT NOT NULL,
	last_used_at TEXT
);
`

func migrate(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, schemaDDL)
	return err
}
