package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/chartrun/internal/contract"
)

// Store implements contract.Store backed by SQLite in WAL mode.
type Store struct {
	db          *sql.DB
	projects    *projectRepo
	dataSources *dataSourceRepo
	pipelines   *pipelineRepo
	runs        *runRepo
	mcpTokens   *mcpTokenRepo
	auditLogs   *auditLogRepo
	users       *userRepo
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
		projects:    &projectRepo{db: db},
		dataSources: &dataSourceRepo{db: db},
		pipelines:   &pipelineRepo{db: db},
		runs:        &runRepo{db: db},
		mcpTokens:   &mcpTokenRepo{db: db},
		auditLogs:   &auditLogRepo{db: db},
		users:       &userRepo{db: db},
	}
	return s, nil
}

func (s *Store) Projects() contract.ProjectRepository       { return s.projects }
func (s *Store) DataSources() contract.DataSourceRepository { return s.dataSources }
func (s *Store) Pipelines() contract.PipelineRepository     { return s.pipelines }
func (s *Store) Runs() contract.RunRepository               { return s.runs }
func (s *Store) MCPTokens() contract.MCPTokenRepository     { return s.mcpTokens }
func (s *Store) AuditLogs() contract.AuditLogRepository     { return s.auditLogs }
func (s *Store) Users() contract.UserRepository             { return s.users }
func (s *Store) Close() error                               { return s.db.Close() }

const schemaDDL = `
CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	color TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS data_sources (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT 'default',
	name TEXT NOT NULL,
	type TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	encrypted_secrets TEXT NOT NULL DEFAULT '',
	secret_keys_json TEXT NOT NULL DEFAULT '[]',
	labels_json TEXT NOT NULL DEFAULT '{}',
	max_concurrency INTEGER NOT NULL DEFAULT 4,
	qps_limit REAL NOT NULL DEFAULT 10.0,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(project_id, name)
);

CREATE TABLE IF NOT EXISTS pipeline_versions (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT 'default',
	pipeline_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'active',
	manifest_yaml TEXT NOT NULL,
	checksum TEXT NOT NULL,
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	reviewed_by TEXT NOT NULL DEFAULT '',
	review_comment TEXT NOT NULL DEFAULT '',
	reviewed_at TEXT,
	UNIQUE(project_id, pipeline_id, version)
);
CREATE INDEX IF NOT EXISTS idx_pipeline_versions_pid ON pipeline_versions(project_id, pipeline_id, version DESC);

CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT 'default',
	pipeline_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	trigger TEXT NOT NULL,
	status TEXT NOT NULL,
	params_json TEXT NOT NULL DEFAULT '{}',
	snapshot_path TEXT NOT NULL DEFAULT '',
	row_count INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	attribution_note TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_runs_pipeline_started ON runs(project_id, pipeline_id, started_at DESC);

CREATE TABLE IF NOT EXISTS mcp_tokens (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT 'default',
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	scope TEXT NOT NULL DEFAULT 'readonly',
	expires_at TEXT NOT NULL,
	revoked_at TEXT,
	created_at TEXT NOT NULL,
	last_used_at TEXT
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT 'admin',
	action TEXT NOT NULL,
	resource_type TEXT NOT NULL DEFAULT '',
	resource_id TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	client_ip TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'viewer',
	project_ids_json TEXT NOT NULL DEFAULT '["*"]',
	report_scopes_json TEXT NOT NULL DEFAULT '["*"]',
	password_hash TEXT NOT NULL,
	disabled INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
`

func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaDDL); err != nil {
		return err
	}
	// Seamless upgrade for existing projects table missing color column.
	if err := ensureColumn(ctx, db, "projects", "color", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	// Seamless upgrade for pre-multi-project SQLite databases missing project_id columns.
	for _, table := range []string{"data_sources", "pipeline_versions", "runs", "mcp_tokens"} {
		if err := ensureProjectIDColumn(ctx, db, table); err != nil {
			return err
		}
	}
	// Rebuild legacy tables whose UNIQUE constraints did not include project_id.
	if err := ensureCompositeUniqueConstraint(ctx, db, "data_sources", "UNIQUE(project_id, name)", `
		CREATE TABLE data_sources_new (
			id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL DEFAULT 'default',
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			config_json TEXT NOT NULL DEFAULT '{}',
			encrypted_secrets TEXT NOT NULL DEFAULT '',
			secret_keys_json TEXT NOT NULL DEFAULT '[]',
			labels_json TEXT NOT NULL DEFAULT '{}',
			max_concurrency INTEGER NOT NULL DEFAULT 4,
			qps_limit REAL NOT NULL DEFAULT 10.0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(project_id, name)
		);
		INSERT INTO data_sources_new (
			id, project_id, name, type, config_json, encrypted_secrets, secret_keys_json,
			labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		) SELECT
			id, project_id, name, type, config_json, encrypted_secrets, secret_keys_json,
			labels_json, max_concurrency, qps_limit, enabled, created_at, updated_at
		FROM data_sources;
		DROP TABLE data_sources;
		ALTER TABLE data_sources_new RENAME TO data_sources;
	`); err != nil {
		return err
	}
	if err := ensureCompositeUniqueConstraint(ctx, db, "pipeline_versions", "UNIQUE(project_id, pipeline_id, version)", `
		CREATE TABLE pipeline_versions_new (
			id TEXT PRIMARY KEY,
			project_id TEXT NOT NULL DEFAULT 'default',
			pipeline_id TEXT NOT NULL,
			version INTEGER NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			manifest_yaml TEXT NOT NULL,
			checksum TEXT NOT NULL,
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			UNIQUE(project_id, pipeline_id, version)
		);
		INSERT INTO pipeline_versions_new (
			id, project_id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		) SELECT
			id, project_id, pipeline_id, version, status, manifest_yaml, checksum, created_by, created_at
		FROM pipeline_versions;
		DROP TABLE pipeline_versions;
		ALTER TABLE pipeline_versions_new RENAME TO pipeline_versions;
		CREATE INDEX IF NOT EXISTS idx_pipeline_versions_pid ON pipeline_versions(project_id, pipeline_id, version DESC);
	`); err != nil {
		return err
	}
	// Seamless upgrade for governance/attribution columns on existing databases.
	if err := ensureColumn(ctx, db, "pipeline_versions", "reviewed_by", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureColumn(ctx, db, "pipeline_versions", "review_comment", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureColumn(ctx, db, "pipeline_versions", "reviewed_at", "TEXT"); err != nil {
		return err
	}
	if err := ensureColumn(ctx, db, "runs", "attribution_note", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureColumn(ctx, db, "users", "report_scopes_json", `TEXT NOT NULL DEFAULT '["*"]'`); err != nil {
		return err
	}

	now := formatTime(time.Now().UTC())
	_, err := db.ExecContext(ctx, `
		INSERT OR IGNORE INTO projects (id, name, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`,
		contract.DefaultProjectID, "Default", "Default business project", now, now,
	)
	return err
}

func ensureCompositeUniqueConstraint(ctx context.Context, db *sql.DB, table, expectedSnippet, rebuildSQL string) error {
	var createSQL string
	err := db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&createSQL)
	if err != nil {
		return err
	}
	if strings.Contains(createSQL, expectedSnippet) {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, rebuildSQL); err != nil {
		return fmt.Errorf("rebuild %s for multi-project unique constraint: %w", table, err)
	}
	return tx.Commit()
}

func ensureProjectIDColumn(ctx context.Context, db *sql.DB, table string) error {
	return ensureColumn(ctx, db, table, "project_id", fmt.Sprintf("TEXT NOT NULL DEFAULT '%s'", contract.DefaultProjectID))
}

func ensureColumn(ctx context.Context, db *sql.DB, table, colName, colDef string) error {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()

	hasCol := false
	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			dfltValue  sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &primaryKey); err != nil {
			return err
		}
		if name == colName {
			hasCol = true
			break
		}
	}
	if hasCol {
		return nil
	}
	_, err = db.ExecContext(ctx, fmt.Sprintf(
		"ALTER TABLE %s ADD COLUMN %s %s",
		table, colName, colDef,
	))
	return err
}
