package contract

import (
	"fmt"
	"strings"
	"time"
)

// DefaultProjectID is the built-in default project namespace for single-business setups.
const DefaultProjectID = "default"

// NormalizeProjectID sanitizes a project slug and falls back to DefaultProjectID when empty.
func NormalizeProjectID(id string) string {
	s := strings.ToLower(strings.TrimSpace(id))
	if s == "" {
		return DefaultProjectID
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '/':
			b.WriteRune('_')
		}
	}
	res := strings.Trim(b.String(), "_-")
	if res == "" {
		return DefaultProjectID
	}
	return res
}

// Project isolates datasources, pipelines, reports, snapshots, and MCP access for an independent business.
type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Color       string    `json:"color,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ColumnType represents one of the 6 canonical Parquet exchange types in Chartrun.
type ColumnType string

const (
	TypeString    ColumnType = "string"
	TypeInt64     ColumnType = "int64"
	TypeFloat64   ColumnType = "float64"
	TypeBool      ColumnType = "bool"
	TypeDate      ColumnType = "date"
	TypeTimestamp ColumnType = "timestamp" // Always UTC
)

// IsValid checks whether t is one of the 6 canonical types.
func (t ColumnType) IsValid() bool {
	switch t {
	case TypeString, TypeInt64, TypeFloat64, TypeBool, TypeDate, TypeTimestamp:
		return true
	default:
		return false
	}
}

// ColumnSpec describes a single column in a normalized dataset schema.
type ColumnSpec struct {
	Name     string     `json:"name" yaml:"name"`
	Type     ColumnType `json:"type" yaml:"type"`
	Nullable bool       `json:"nullable,omitempty" yaml:"nullable,omitempty"`
}

// Schema describes the ordered columns of a RecordStream or Parquet table.
type Schema struct {
	Columns []ColumnSpec `json:"columns" yaml:"columns"`
}

// Validate ensures the schema is non-empty, has unique column names, and uses valid types.
func (s Schema) Validate() error {
	if len(s.Columns) == 0 {
		return fmt.Errorf("schema must define at least one column")
	}
	seen := make(map[string]struct{}, len(s.Columns))
	for i, col := range s.Columns {
		if col.Name == "" {
			return fmt.Errorf("column at index %d has empty name", i)
		}
		if !col.Type.IsValid() {
			return fmt.Errorf("column %q has unsupported type %q", col.Name, col.Type)
		}
		if _, dup := seen[col.Name]; dup {
			return fmt.Errorf("duplicate column name %q", col.Name)
		}
		seen[col.Name] = struct{}{}
	}
	return nil
}

// IndexOf returns the 0-based index of a column by name, or -1 if not found.
func (s Schema) IndexOf(name string) int {
	for i, c := range s.Columns {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// Record represents a single row aligned positionally with Schema.Columns.
// Nil entries represent SQL NULL.
type Record []any

// SourceType identifies the connector family for a DataSource.
type SourceType string

const (
	SourceSQLite     SourceType = "sqlite"
	SourcePostgres   SourceType = "postgres"
	SourceMySQL      SourceType = "mysql"
	SourceClickHouse SourceType = "clickhouse"
	SourceCSV        SourceType = "csv"
	SourceHTTP       SourceType = "http"
	SourceScript     SourceType = "script"
)

// DataSource stores connection metadata and rate-limit configuration.
// Sensitive credentials are stored encrypted in EncryptedSecrets and never returned raw to agents.
type DataSource struct {
	ID               string            `json:"id"`
	ProjectID        string            `json:"project_id"`
	Name             string            `json:"name"`
	Type             SourceType        `json:"type"`
	Config           map[string]any    `json:"config"`
	EncryptedSecrets string            `json:"-"`
	MaxConcurrency   int               `json:"max_concurrency"`
	QPSLimit         float64           `json:"qps_limit"`
	Enabled          bool              `json:"enabled"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	SecretKeys       []string          `json:"secret_keys,omitempty"` // Key names only, never values
	Labels           map[string]string `json:"labels,omitempty"`
}

// HTTPExtractConfig configures a declarative REST/GraphQL extraction.
type HTTPExtractConfig struct {
	Method       string            `json:"method" yaml:"method"`
	URL          string            `json:"url" yaml:"url"`
	Headers      map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	QueryParams  map[string]string `json:"query_params,omitempty" yaml:"query_params,omitempty"`
	Body         string            `json:"body,omitempty" yaml:"body,omitempty"`
	RecordsPath  string            `json:"records_path,omitempty" yaml:"records_path,omitempty"` // Dot path into JSON response, e.g. "data.items"
	MaxBodyBytes int64             `json:"max_body_bytes,omitempty" yaml:"max_body_bytes,omitempty"`
}

// ScriptExtractConfig configures a reusable parameterized script extractor (Python/Shell).
type ScriptExtractConfig struct {
	Dir           string   `json:"dir" yaml:"dir"`
	Command       []string `json:"command,omitempty" yaml:"command,omitempty"`
	OutputFormat  string   `json:"output_format,omitempty" yaml:"output_format,omitempty"` // "jsonl" (default) or "parquet"
	OutputParquet string   `json:"output_parquet,omitempty" yaml:"output_parquet,omitempty"`
}

// CSVExtractConfig configures reading a local CSV file.
type CSVExtractConfig struct {
	Path      string `json:"path" yaml:"path"`
	Delimiter string `json:"delimiter,omitempty" yaml:"delimiter,omitempty"`
	HasHeader *bool  `json:"has_header,omitempty" yaml:"has_header,omitempty"`
}

// ExtractSpec declares a single extraction step inside a pipeline or dry-run.
type ExtractSpec struct {
	Name           string               `json:"name" yaml:"name"`
	SourceRef      string               `json:"source_ref" yaml:"source_ref"`
	SQL            string               `json:"sql,omitempty" yaml:"sql,omitempty"`
	SQLFile        string               `json:"sql_file,omitempty" yaml:"sql_file,omitempty"`
	HTTP           *HTTPExtractConfig   `json:"http,omitempty" yaml:"http,omitempty"`
	Script         *ScriptExtractConfig `json:"script,omitempty" yaml:"script,omitempty"`
	CSV            *CSVExtractConfig    `json:"csv,omitempty" yaml:"csv,omitempty"`
	Params         map[string]any       `json:"params,omitempty" yaml:"params,omitempty"`
	Schema         []ColumnSpec         `json:"schema,omitempty" yaml:"schema,omitempty"`
	PartitionBy    string               `json:"partition_by,omitempty" yaml:"partition_by,omitempty"`
	ImmutableAfter string               `json:"immutable_after,omitempty" yaml:"immutable_after,omitempty"`
	MaxRows        int                  `json:"max_rows,omitempty" yaml:"max_rows,omitempty"`
	TimeoutSeconds int                  `json:"timeout_seconds,omitempty" yaml:"timeout_seconds,omitempty"`
}

// ExtractResult summarizes a completed extraction materialized to Parquet.
type ExtractResult struct {
	Name        string        `json:"name"`
	ParquetPath string        `json:"parquet_path"`
	Schema      Schema        `json:"schema"`
	RowCount    int64         `json:"row_count"`
	RowGroups   int           `json:"row_groups"`
	Truncated   bool          `json:"truncated"`
	CacheHit    bool          `json:"cache_hit"`
	Duration    time.Duration `json:"duration"`
}

// PipelineVersion represents an immutable deployed version of a pipeline.
type PipelineVersion struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"project_id"`
	PipelineID    string     `json:"pipeline_id"`
	Version       int        `json:"version"`
	Status        string     `json:"status"` // "active", "draft", "rejected", "archived"
	ManifestYAML  string     `json:"manifest_yaml"`
	Checksum      string     `json:"checksum"`
	CreatedBy     string     `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
	ReviewedBy    string     `json:"reviewed_by,omitempty"`
	ReviewComment string     `json:"review_comment,omitempty"`
	ReviewedAt    *time.Time `json:"reviewed_at,omitempty"`
}

// RunStatus represents the execution state of a pipeline or report run.
type RunStatus string

const (
	RunPending   RunStatus = "pending"
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunFailed    RunStatus = "failed"
)

// RunRecord stores execution history for observability and snapshot replay.
type RunRecord struct {
	ID              string     `json:"id"`
	ProjectID       string     `json:"project_id"`
	PipelineID      string     `json:"pipeline_id"`
	Version         int        `json:"version"`
	Trigger         string     `json:"trigger"` // "cron", "manual", "dry_run"
	Status          RunStatus  `json:"status"`
	ParamsJSON      string     `json:"params_json"`
	SnapshotPath    string     `json:"snapshot_path,omitempty"`
	RowCount        int64      `json:"row_count"`
	DurationMs      int64      `json:"duration_ms"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	AttributionNote string     `json:"attribution_note,omitempty"`
	StartedAt       time.Time  `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}

// AuditLog records sensitive administrative and governance actions.
type AuditLog struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Actor        string    `json:"actor"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resource_type"`
	ResourceID   string    `json:"resource_id"`
	Summary      string    `json:"summary"`
	ClientIP     string    `json:"client_ip,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// MCPToken represents a short-lived read-only token issued to local chartrun mcp clients.
type MCPToken struct {
	ID         string     `json:"id"`
	ProjectID  string     `json:"project_id"`
	Name       string     `json:"name"`
	TokenHash  string     `json:"-"` // SHA-256 hex digest of raw token
	Scope      string     `json:"scope"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// UserRole defines the 3-tier RBAC permission level for Chartrun console users (Pro).
type UserRole string

const (
	RoleAdmin  UserRole = "admin"
	RoleEditor UserRole = "editor"
	RoleViewer UserRole = "viewer"
)

// IsValid reports whether r is a supported RBAC role.
func (r UserRole) IsValid() bool {
	switch r {
	case RoleAdmin, RoleEditor, RoleViewer:
		return true
	default:
		return false
	}
}

// DefaultChartsScope is the built-in report scope covering standalone pipelines not assigned to any report.
const DefaultChartsScope = "__default__"

// User represents a Chartrun console account with role-based, project-scoped, and report-scoped access control.
type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"display_name,omitempty"`
	Role         UserRole  `json:"role"`
	ProjectIDs   []string  `json:"project_ids"`   // ["*"] grants access to all projects
	ReportScopes []string  `json:"report_scopes"` // ["*"] grants all reports & standalone charts; "__default__" grants standalone charts
	PasswordHash string    `json:"-"`
	Disabled     bool      `json:"disabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
