package federation

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

// DuckDBEngine executes federated SQL, standard operators, and assertions in-process using embedded DuckDB.
type DuckDBEngine struct {
	memoryLimit string
	threads     int
	guard       *sqlguard.Guard
}

var _ Engine = (*DuckDBEngine)(nil)

// NewDuckDBEngine returns an embedded DuckDB federation engine with safe memory and thread bounds.
func NewDuckDBEngine() *DuckDBEngine {
	mem := strings.TrimSpace(os.Getenv("CHARTRUN_DUCKDB_MEMORY_LIMIT"))
	if mem == "" {
		mem = "512MB"
	}
	return &DuckDBEngine{
		memoryLimit: mem,
		threads:     2,
		guard:       sqlguard.New(),
	}
}

func (e *DuckDBEngine) openSession(ctx context.Context) (*sql.DB, *sql.Conn, error) {
	db, err := sql.Open("duckdb", "")
	if err != nil {
		return nil, nil, fmt.Errorf("open embedded duckdb: %w", err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("acquire duckdb session conn: %w", err)
	}
	_, _ = conn.ExecContext(ctx, fmt.Sprintf("SET memory_limit=%s", quoteString(e.memoryLimit)))
	_, _ = conn.ExecContext(ctx, fmt.Sprintf("SET threads=%d", e.threads))
	_, _ = conn.ExecContext(ctx, "SET autoinstall_known_extensions=false")
	_, _ = conn.ExecContext(ctx, "SET autoload_known_extensions=false")
	_, _ = conn.ExecContext(ctx, "SET allow_community_extensions=false")
	return db, conn, nil
}

// Run registers all Parquet virtual tables, runs federated SQL + 7 operators,
// exports the final Parquet output, evaluates assertions, and returns preview rows.
func (e *DuckDBEngine) Run(ctx context.Context, req RunRequest) (RunOutput, error) {
	if len(req.Tables) == 0 {
		return RunOutput{}, fmt.Errorf("federation requires at least one extracted table")
	}

	compiledSQL, err := CompilePipelineSQL(req.BaseSQL, req.Operators)
	if err != nil {
		return RunOutput{}, err
	}

	guard := e.guard
	if guard == nil {
		guard = sqlguard.New()
	}
	guarded, err := guard.ValidateAndRewrite(compiledSQL, contract.GuardOptions{
		AllowCTEs:      true,
		EnforceLimit:   false,
		DisallowedFunc: sqlguard.DuckDBDisallowedFuncs,
	})
	if err != nil {
		return RunOutput{}, fmt.Errorf("transform SQL rejected by guard: %w", err)
	}
	compiledSQL = guarded.RewrittenSQL

	db, conn, err := e.openSession(ctx)
	if err != nil {
		return RunOutput{}, err
	}
	defer db.Close()
	defer conn.Close()

	needsFileExport := strings.TrimSpace(req.OutputPath) != ""

	// 1. Register each extracted table's Parquet file(s).
	// When no final Parquet file export is needed (preview / dry-run), materialize input tables
	// in memory and lock down DuckDB external access before executing user/agent transform SQL.
	for name, paths := range req.Tables {
		if len(paths) == 0 {
			return RunOutput{}, fmt.Errorf("table %q has no parquet files", name)
		}
		quotedPaths := make([]string, len(paths))
		for i, p := range paths {
			quotedPaths[i] = quoteString(p)
		}
		kind := "VIEW"
		if !needsFileExport {
			kind = "TABLE"
		}
		regSQL := fmt.Sprintf(
			"CREATE TEMP %s %s AS SELECT * FROM read_parquet([%s], union_by_name=true)",
			kind,
			quoteIdent(name),
			strings.Join(quotedPaths, ", "),
		)
		if _, err := conn.ExecContext(ctx, regSQL); err != nil {
			return RunOutput{}, fmt.Errorf("register parquet table %q: %w", name, err)
		}
	}
	if !needsFileExport {
		_, _ = conn.ExecContext(ctx, "SET enable_external_access=false")
	}

	// 2. Materialize transformed result into a TEMP TABLE so assertions, preview, and Parquet export reuse it once.
	createResultSQL := fmt.Sprintf("CREATE TEMP TABLE _chartrun_result AS %s", compiledSQL)
	if _, err := conn.ExecContext(ctx, createResultSQL); err != nil {
		return RunOutput{}, fmt.Errorf("execute federated transform: %w", err)
	}

	// 3. Count total rows.
	var rowCount int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM _chartrun_result").Scan(&rowCount); err != nil {
		return RunOutput{}, fmt.Errorf("count result rows: %w", err)
	}

	// 4. Evaluate assertions against _chartrun_result.
	assertions, hasWarnings, err := evaluateAssertions(ctx, conn, req.Assertions, rowCount)
	if err != nil {
		return RunOutput{}, err
	}

	// 5. Export final Parquet atomically if OutputPath is specified.
	if strings.TrimSpace(req.OutputPath) != "" {
		if err := os.MkdirAll(filepath.Dir(req.OutputPath), 0o755); err != nil {
			return RunOutput{}, fmt.Errorf("create output dir: %w", err)
		}
		tmpPath := req.OutputPath + ".tmp"
		copySQL := fmt.Sprintf("COPY _chartrun_result TO %s (FORMAT PARQUET)", quoteString(tmpPath))
		if _, err := conn.ExecContext(ctx, copySQL); err != nil {
			_ = os.Remove(tmpPath)
			return RunOutput{}, fmt.Errorf("export parquet %q: %w", req.OutputPath, err)
		}
		if err := os.Rename(tmpPath, req.OutputPath); err != nil {
			_ = os.Remove(tmpPath)
			return RunOutput{}, fmt.Errorf("finalize parquet %q: %w", req.OutputPath, err)
		}
	}

	// 6. Read preview rows and column names.
	previewLimit := req.PreviewLimit
	if previewLimit <= 0 {
		previewLimit = 20
	}
	cols, previewRows, err := readPreviewRows(ctx, conn, "_chartrun_result", previewLimit)
	if err != nil {
		return RunOutput{}, err
	}

	return RunOutput{
		OutputPath:  req.OutputPath,
		Columns:     cols,
		RowCount:    rowCount,
		PreviewRows: previewRows,
		Assertions:  assertions,
		HasWarnings: hasWarnings,
	}, nil
}

// SplitParquetByDate splits a multi-day Parquet file into atomic per-day <YYYY-MM-DD>.parquet files
// so subsequent incremental runs hit local daily partitions directly (<5ms).
func (e *DuckDBEngine) SplitParquetByDate(ctx context.Context, srcParquet string, dateCol string, destDir string) ([]string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("create partition dir: %w", err)
	}
	db, conn, err := e.openSession(ctx)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	defer conn.Close()

	qCol := quoteIdent(dateCol)
	qSrc := quoteString(srcParquet)

	rows, err := conn.QueryContext(ctx, fmt.Sprintf(
		"SELECT DISTINCT strftime(CAST(%s AS DATE), '%%Y-%%m-%%d') AS dt FROM read_parquet(%s) WHERE %s IS NOT NULL ORDER BY dt",
		qCol, qSrc, qCol,
	))
	if err != nil {
		return nil, fmt.Errorf("discover partition dates on %q: %w", dateCol, err)
	}
	var dates []string
	for rows.Next() {
		var dt string
		if err := rows.Scan(&dt); err == nil && dt != "" {
			dates = append(dates, dt)
		}
	}
	_ = rows.Close()

	written := make([]string, 0, len(dates))
	for _, dt := range dates {
		finalPath := filepath.Join(destDir, dt+".parquet")
		tmpPath := finalPath + ".tmp"
		copySQL := fmt.Sprintf(
			"COPY (SELECT * FROM read_parquet(%s) WHERE strftime(CAST(%s AS DATE), '%%Y-%%m-%%d') = %s) TO %s (FORMAT PARQUET)",
			qSrc, qCol, quoteString(dt), quoteString(tmpPath),
		)
		if _, err := conn.ExecContext(ctx, copySQL); err != nil {
			_ = os.Remove(tmpPath)
			return nil, fmt.Errorf("write daily partition %s: %w", dt, err)
		}
		if err := os.Rename(tmpPath, finalPath); err != nil {
			_ = os.Remove(tmpPath)
			return nil, fmt.Errorf("rename daily partition %s: %w", dt, err)
		}
		written = append(written, finalPath)
	}
	return written, nil
}

// ReadParquetPreview reads preview rows directly from an existing snapshot Parquet file
// without re-executing upstream extracts.
func (e *DuckDBEngine) ReadParquetPreview(ctx context.Context, parquetPath string, limit int) ([]string, []map[string]any, int64, error) {
	if limit <= 0 {
		limit = 500
	}
	db, conn, err := e.openSession(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	defer db.Close()
	defer conn.Close()

	viewSQL := fmt.Sprintf("CREATE TEMP VIEW _snap AS SELECT * FROM read_parquet(%s)", quoteString(parquetPath))
	if _, err := conn.ExecContext(ctx, viewSQL); err != nil {
		return nil, nil, 0, fmt.Errorf("open snapshot parquet %q: %w", parquetPath, err)
	}
	var total int64
	if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM _snap").Scan(&total); err != nil {
		return nil, nil, 0, err
	}
	cols, rows, err := readPreviewRows(ctx, conn, "_snap", limit)
	return cols, rows, total, err
}

func evaluateAssertions(
	ctx context.Context,
	conn *sql.Conn,
	specs []contract.AssertionSpec,
	rowCount int64,
) ([]contract.AssertionResult, bool, error) {
	results := make([]contract.AssertionResult, 0, len(specs))
	hasWarnings := false

	for _, spec := range specs {
		sev := spec.Severity
		if sev == "" {
			sev = contract.SeverityError
		}
		res := contract.AssertionResult{
			Name:     spec.Name,
			Type:     spec.Type,
			Severity: sev,
			Passed:   true,
		}

		switch strings.ToLower(strings.TrimSpace(spec.Type)) {
		case "not_empty":
			if rowCount == 0 {
				res.Passed = false
				res.Message = "result set is empty (0 rows)"
			}
		case "row_count_min":
			if rowCount < spec.Value {
				res.Passed = false
				res.Message = fmt.Sprintf("row count %d is less than minimum %d", rowCount, spec.Value)
			}
		case "row_count_max":
			if rowCount > spec.Value {
				res.Passed = false
				res.Message = fmt.Sprintf("row count %d exceeds maximum %d", rowCount, spec.Value)
			}
		case "no_nulls":
			if spec.Column == "" {
				return nil, false, fmt.Errorf("assertion %q (no_nulls) requires 'column'", spec.Name)
			}
			var nulls int64
			q := fmt.Sprintf("SELECT COUNT(*) FROM _chartrun_result WHERE %s IS NULL", quoteIdent(spec.Column))
			if err := conn.QueryRowContext(ctx, q).Scan(&nulls); err != nil {
				return nil, false, fmt.Errorf("assertion %q query failed: %w", spec.Name, err)
			}
			if nulls > 0 {
				res.Passed = false
				res.FailedCount = nulls
				res.Message = fmt.Sprintf("column %q contains %d NULL values", spec.Column, nulls)
			}
		case "unique_key":
			cols := spec.Columns
			if len(cols) == 0 && spec.Column != "" {
				cols = []string{spec.Column}
			}
			if len(cols) == 0 {
				return nil, false, fmt.Errorf("assertion %q (unique_key) requires 'columns'", spec.Name)
			}
			quoted := make([]string, len(cols))
			for i, c := range cols {
				quoted[i] = quoteIdent(c)
			}
			var dups int64
			q := fmt.Sprintf("SELECT COUNT(*) FROM (SELECT 1 FROM _chartrun_result GROUP BY %s HAVING COUNT(*) > 1)", strings.Join(quoted, ", "))
			if err := conn.QueryRowContext(ctx, q).Scan(&dups); err != nil {
				return nil, false, fmt.Errorf("assertion %q query failed: %w", spec.Name, err)
			}
			if dups > 0 {
				res.Passed = false
				res.FailedCount = dups
				res.Message = fmt.Sprintf("found %d duplicate key groups on (%s)", dups, strings.Join(cols, ", "))
			}
		case "sql_expr":
			if strings.TrimSpace(spec.Expr) == "" {
				return nil, false, fmt.Errorf("assertion %q (sql_expr) requires 'expr'", spec.Name)
			}
			if err := sqlguard.ValidateExpression(spec.Expr); err != nil {
				return nil, false, fmt.Errorf("assertion %q invalid sql_expr: %w", spec.Name, err)
			}
			var failed int64
			q := fmt.Sprintf("SELECT COUNT(*) FROM _chartrun_result WHERE NOT (%s)", spec.Expr)
			if err := conn.QueryRowContext(ctx, q).Scan(&failed); err != nil {
				return nil, false, fmt.Errorf("assertion %q query failed: %w", spec.Name, err)
			}
			if failed > 0 {
				res.Passed = false
				res.FailedCount = failed
				res.Message = fmt.Sprintf("%d rows violated expression (%s)", failed, spec.Expr)
			}
		default:
			return nil, false, fmt.Errorf("unsupported assertion type %q", spec.Type)
		}

		results = append(results, res)
		if !res.Passed {
			if sev == contract.SeverityWarn {
				hasWarnings = true
			} else {
				return results, hasWarnings, fmt.Errorf("assertion %q failed: %s", res.Name, res.Message)
			}
		}
	}

	return results, hasWarnings, nil
}

func readPreviewRows(ctx context.Context, conn *sql.Conn, tableName string, limit int) ([]string, []map[string]any, error) {
	rows, err := conn.QueryContext(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT %d", tableName, limit))
	if err != nil {
		return nil, nil, fmt.Errorf("query preview rows: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}

	out := make([]map[string]any, 0, limit)
	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		rowMap := make(map[string]any, len(cols))
		for i, c := range cols {
			switch v := raw[i].(type) {
			case []byte:
				rowMap[c] = string(v)
			case time.Time:
				// Normalize midnight UTC dates to YYYY-MM-DD for cleaner charts/tables.
				u := v.UTC()
				if u.Hour() == 0 && u.Minute() == 0 && u.Second() == 0 && u.Nanosecond() == 0 {
					rowMap[c] = u.Format("2006-01-02")
				} else {
					rowMap[c] = u.Format(time.RFC3339)
				}
			default:
				rowMap[c] = v
			}
		}
		out = append(out, rowMap)
	}
	return cols, out, rows.Err()
}
