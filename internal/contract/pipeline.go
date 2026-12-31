package contract

import "time"

// OperatorType identifies one of Chartrun's built-in deterministic DuckDB transform operators.
type OperatorType string

const (
	OpProjectMap     OperatorType = "project_map"
	OpDedupe         OperatorType = "dedupe"
	OpNormalizeNulls OperatorType = "normalize_nulls"
	OpMapValues      OperatorType = "map_values"
	OpFillDateGaps   OperatorType = "fill_date_gaps"
	OpTopNWithOthers OperatorType = "top_n_with_others"
	OpDeriveColumns  OperatorType = "derive_columns"
)

// OperatorSpec declares a single standard cleaning/shaping operator applied after federated SQL.
type OperatorSpec struct {
	Type   OperatorType   `json:"type" yaml:"type"`
	Params map[string]any `json:"params,omitempty" yaml:"params,omitempty"`
}

// TransformSpec defines the DuckDB federated SQL and ordered standard operators.
type TransformSpec struct {
	SQL       string         `json:"sql,omitempty" yaml:"sql,omitempty"`
	SQLFile   string         `json:"sql_file,omitempty" yaml:"sql_file,omitempty"`
	Operators []OperatorSpec `json:"operators,omitempty" yaml:"operators,omitempty"`
}

// AssertionSeverity controls whether a failed assertion aborts the run or emits a warning.
type AssertionSeverity string

const (
	SeverityError AssertionSeverity = "error"
	SeverityWarn  AssertionSeverity = "warn"
)

// AssertionSpec declares a data-quality or anomaly check executed against the transformed output.
type AssertionSpec struct {
	Name     string            `json:"name" yaml:"name"`
	Type     string            `json:"type" yaml:"type"` // not_empty, no_nulls, row_count_min, row_count_max, unique_key, sql_expr
	Severity AssertionSeverity `json:"severity,omitempty" yaml:"severity,omitempty"`
	Column   string            `json:"column,omitempty" yaml:"column,omitempty"`
	Columns  []string          `json:"columns,omitempty" yaml:"columns,omitempty"`
	Value    int64             `json:"value,omitempty" yaml:"value,omitempty"`
	Expr     string            `json:"expr,omitempty" yaml:"expr,omitempty"` // SQL boolean predicate; rows violating it fail
}

// AssertionResult records the outcome of a single assertion check.
type AssertionResult struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Severity    AssertionSeverity `json:"severity"`
	Passed      bool              `json:"passed"`
	FailedCount int64             `json:"failed_count,omitempty"`
	Message     string            `json:"message,omitempty"`
}

// PipelineManifest is the declarative definition loaded from pipelines/<name>/manifest.yaml.
type PipelineManifest struct {
	Name        string          `json:"name" yaml:"name"`
	Title       string          `json:"title,omitempty" yaml:"title,omitempty"`
	TitleZH     string          `json:"title_zh,omitempty" yaml:"title_zh,omitempty"`
	TitleEN     string          `json:"title_en,omitempty" yaml:"title_en,omitempty"`
	Description string          `json:"description,omitempty" yaml:"description,omitempty"`
	Schedule    string          `json:"schedule,omitempty" yaml:"schedule,omitempty"`       // Community single-pipeline Cron
	WebhookURL  string          `json:"webhook_url,omitempty" yaml:"webhook_url,omitempty"` // Community plain Webhook target
	Enabled     *bool           `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	Params      map[string]any  `json:"params,omitempty" yaml:"params,omitempty"`
	Extracts    []ExtractSpec   `json:"extracts" yaml:"extracts"`
	Transform   TransformSpec   `json:"transform" yaml:"transform"`
	Assertions  []AssertionSpec `json:"assertions,omitempty" yaml:"assertions,omitempty"`
	ChartFile   string          `json:"chart_file,omitempty" yaml:"chart_file,omitempty"`
	BaseDir     string          `json:"-" yaml:"-"`
}

// ExtractSpecFileExtension allows ExtractSpec to reference external SQL files in manifest.yaml.
// Note: SQLFile is resolved relative to PipelineManifest.BaseDir when loading a manifest.

// PipelineRunRequest configures an execution of Engine.RunPipeline.
type PipelineRunRequest struct {
	Manifest     PipelineManifest
	DataSources  map[string]DataSource
	Secrets      map[string]map[string]string // source_ref -> decrypted secrets
	Params       map[string]any               // runtime overrides merged over Manifest.Params
	SandboxMode  bool                         // true for dry-run / mcp (LIMIT 100, no prod snapshot)
	OutputPath   string                       // destination Parquet path for final result
	PreviewLimit int                          // number of preview rows returned in memory (default 20)
	BypassCache  bool
}

// PipelineRunResult summarizes a completed multi-source pipeline execution.
type PipelineRunResult struct {
	PipelineName string            `json:"pipeline_name"`
	OutputPath   string            `json:"output_path"`
	Columns      []string          `json:"columns"`
	RowCount     int64             `json:"row_count"`
	PreviewRows  []map[string]any  `json:"preview_rows,omitempty"`
	Extracts     []ExtractResult   `json:"extracts"`
	Assertions   []AssertionResult `json:"assertions,omitempty"`
	HasWarnings  bool              `json:"has_warnings"`
	Duration     time.Duration     `json:"duration"`
}
