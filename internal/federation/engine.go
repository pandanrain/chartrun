package federation

import (
	"context"

	"github.com/pandanrain/chartrun/internal/contract"
)

// RunRequest holds inputs for executing a federated DuckDB transform + assertions.
type RunRequest struct {
	Tables       map[string][]string // virtual_table_name -> one or more Parquet paths
	BaseSQL      string
	Operators    []contract.OperatorSpec
	Assertions   []contract.AssertionSpec
	OutputPath   string
	PreviewLimit int
}

// RunOutput holds the materialized Parquet path, schema, preview rows, and assertion results.
type RunOutput struct {
	OutputPath  string
	Columns     []string
	RowCount    int64
	PreviewRows []map[string]any
	Assertions  []contract.AssertionResult
	HasWarnings bool
}

// Engine executes federated SQL + standard operators + assertions over extracted Parquet tables.
type Engine interface {
	Run(ctx context.Context, req RunRequest) (RunOutput, error)
	SplitParquetByDate(ctx context.Context, srcParquet string, dateCol string, destDir string) ([]string, error)
	ReadParquetPreview(ctx context.Context, parquetPath string, limit int) (cols []string, rows []map[string]any, total int64, err error)
}
