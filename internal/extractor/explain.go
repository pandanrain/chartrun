package extractor

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

// Large-table EXPLAIN guardrails tuned to prevent reporting queries from saturating production OLTP databases.
const (
	BlockFullScanRows  int64 = 500_000   // Block full table scan (MySQL type=ALL / PG Seq Scan) >= 500k rows
	BlockEstimatedRows int64 = 2_000_000 // Block any single plan step estimating >= 2M scanned rows
	WarnFullScanRows   int64 = 10_000    // Warn on full table scan >= 10k rows
	WarnIndexScanRows  int64 = 200_000   // Warn on full index scan (MySQL type=index) >= 200k rows
	WarnTempSortRows   int64 = 50_000    // Warn on Using temporary / Using filesort >= 50k rows
	WarnJoinBufferRows int64 = 10_000    // Warn on Using join buffer >= 10k rows
	WarnNestedLoopRows int64 = 100_000   // Warn on PG Nested Loop >= 100k rows
)

// Explainer is an optional interface implemented by SQL extractors to inspect
// database execution plans before running full queries.
type Explainer interface {
	Explain(ctx context.Context, req contract.ExtractRequest) (ExplainResult, error)
}

// ExplainStep captures a normalized step from a database EXPLAIN plan.
type ExplainStep struct {
	Table        string `json:"table,omitempty"`
	AccessType   string `json:"access_type,omitempty"` // MySQL type (ALL/index/range/ref/eq_ref) or PG Node Type
	Key          string `json:"key,omitempty"`
	PossibleKeys string `json:"possible_keys,omitempty"`
	Rows         int64  `json:"rows,omitempty"`
	Extra        string `json:"extra,omitempty"`
}

// ExplainResult summarizes an EXPLAIN check for a single extract.
type ExplainResult struct {
	Extract          string                  `json:"extract"`
	Dialect          contract.SQLDialect     `json:"dialect"`
	Steps            []ExplainStep           `json:"steps,omitempty"`
	MaxEstimatedRows int64                   `json:"max_estimated_rows"`
	FullTableScans   []string                `json:"full_table_scans,omitempty"`
	Findings         []sqlguard.AuditFinding `json:"findings,omitempty"`
	Error            string                  `json:"error,omitempty"`
}

// Explain runs a read-only EXPLAIN (never EXPLAIN ANALYZE) against the target database
// on the un-wrapped validated SQL so we inspect the true production execution plan.
func (e *SQLExtractor) Explain(ctx context.Context, req contract.ExtractRequest) (ExplainResult, error) {
	out := ExplainResult{
		Extract: req.Spec.Name,
		Dialect: e.dialect,
	}
	if strings.TrimSpace(req.Spec.SQL) == "" {
		return out, nil
	}
	if e.guard == nil {
		return out, fmt.Errorf("sql guard is required for explain")
	}

	guarded, err := e.guard.ValidateAndRewrite(req.Spec.SQL, contract.GuardOptions{
		Dialect:      e.dialect,
		EnforceLimit: false,
		AllowCTEs:    true,
	})
	if err != nil {
		return out, fmt.Errorf("sql guard rejected query: %w", err)
	}

	dsn, err := resolveSQLDSN(req.DataSource, req.DecryptedSecrets)
	if err != nil {
		return out, err
	}
	db, err := e.getOrOpenPool(dsn)
	if err != nil {
		return out, err
	}

	expCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	tx, err := db.BeginTx(expCtx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, fmt.Errorf("begin read-only explain tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	applyDBStatementTimeout(expCtx, tx, e.sourceType, 10*time.Second)

	switch e.sourceType {
	case contract.SourceMySQL:
		rows, err := tx.QueryContext(expCtx, "EXPLAIN "+guarded.RewrittenSQL)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		defer rows.Close()
		rawRows, err := scanGenericRows(rows)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		steps, findings, maxRows, fullScans := EvaluateMySQLExplainRows(req.Spec.Name, rawRows)
		out.Steps = steps
		out.Findings = findings
		out.MaxEstimatedRows = maxRows
		out.FullTableScans = fullScans

	case contract.SourcePostgres:
		rows, err := tx.QueryContext(expCtx, "EXPLAIN (FORMAT JSON) "+guarded.RewrittenSQL)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		defer rows.Close()
		var jsonText strings.Builder
		for rows.Next() {
			var line string
			if scanErr := rows.Scan(&line); scanErr == nil {
				jsonText.WriteString(line)
			}
		}
		steps, findings, maxRows, fullScans := EvaluatePostgresExplainJSON(req.Spec.Name, jsonText.String())
		out.Steps = steps
		out.Findings = findings
		out.MaxEstimatedRows = maxRows
		out.FullTableScans = fullScans

	case contract.SourceSQLite:
		rows, err := tx.QueryContext(expCtx, "EXPLAIN QUERY PLAN "+guarded.RewrittenSQL)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		defer rows.Close()
		rawRows, err := scanGenericRows(rows)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		steps, findings, fullScans := evaluateSQLiteExplainRows(req.Spec.Name, rawRows)
		out.Steps = steps
		out.Findings = findings
		out.FullTableScans = fullScans

	case contract.SourceClickHouse:
		rows, err := tx.QueryContext(expCtx, "EXPLAIN "+guarded.RewrittenSQL)
		if err != nil {
			out.Error = err.Error()
			return out, nil
		}
		defer rows.Close()
		rawRows, _ := scanGenericRows(rows)
		for _, r := range rawRows {
			for _, v := range r {
				s := strings.TrimSpace(fmt.Sprint(v))
				if s != "" {
					out.Steps = append(out.Steps, ExplainStep{Extra: s})
				}
			}
		}
	}

	return out, nil
}

// EvaluateMySQLExplainRows analyzes standard MySQL EXPLAIN output rows and produces
// large-table performance findings (block on severe full-table / huge scans, warn on medium risks).
func EvaluateMySQLExplainRows(extractName string, rawRows []map[string]any) ([]ExplainStep, []sqlguard.AuditFinding, int64, []string) {
	var (
		steps     []ExplainStep
		findings  []sqlguard.AuditFinding
		maxRows   int64
		fullScans []string
	)
	for _, r := range rawRows {
		table := getCaseInsensitiveStr(r, "table")
		accessType := getCaseInsensitiveStr(r, "type")
		key := getCaseInsensitiveStr(r, "key")
		possibleKeys := getCaseInsensitiveStr(r, "possible_keys")
		estRows := getCaseInsensitiveInt64(r, "rows")
		extra := getCaseInsensitiveStr(r, "Extra")

		steps = append(steps, ExplainStep{
			Table:        table,
			AccessType:   accessType,
			Key:          key,
			PossibleKeys: possibleKeys,
			Rows:         estRows,
			Extra:        extra,
		})
		if estRows > maxRows {
			maxRows = estRows
		}

		// Skip derived/internal virtual tables for full-scan blocking unless huge.
		isDerived := strings.HasPrefix(table, "<derived") || strings.HasPrefix(table, "<union")
		upperType := strings.ToUpper(accessType)
		lowerExtra := strings.ToLower(extra)

		if upperType == "ALL" && !isDerived {
			if table != "" {
				fullScans = append(fullScans, table)
			}
			if estRows >= BlockFullScanRows {
				findings = append(findings, sqlguard.AuditFinding{
					Category: "performance",
					Severity: "block",
					Rule:     "EXPLAIN_FULL_TABLE_SCAN_LARGE",
					Extract:  extractName,
					Table:    table,
					Message:  fmt.Sprintf("MySQL EXPLAIN shows full table scan (type=ALL) on %q estimating %d rows (threshold %d).", table, estRows, BlockFullScanRows),
					Hint:     "Add a sargable WHERE filter on an indexed column (e.g. indexed time/date column without wrapping it in DATE()/FROM_UNIXTIME()) or query a summary/indexed table.",
				})
			} else if estRows >= WarnFullScanRows {
				findings = append(findings, sqlguard.AuditFinding{
					Category: "performance",
					Severity: "warn",
					Rule:     "EXPLAIN_FULL_TABLE_SCAN",
					Extract:  extractName,
					Table:    table,
					Message:  fmt.Sprintf("MySQL EXPLAIN shows full table scan (type=ALL) on %q estimating %d rows (key=%q).", table, estRows, key),
					Hint:     "Verify an index exists on the WHERE filter column so this query stays fast as the table grows.",
				})
			}
		}

		if estRows >= BlockEstimatedRows && !(upperType == "ALL" && !isDerived && estRows >= BlockFullScanRows) {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "block",
				Rule:     "EXPLAIN_HUGE_ROW_SCAN",
				Extract:  extractName,
				Table:    table,
				Message:  fmt.Sprintf("MySQL EXPLAIN estimates scanning %d rows on %q (limit %d).", estRows, table, BlockEstimatedRows),
				Hint:     "Narrow the default date window, pre-aggregate, or add a more selective composite index filter.",
			})
		}

		if upperType == "INDEX" && estRows >= WarnIndexScanRows {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "warn",
				Rule:     "EXPLAIN_FULL_INDEX_SCAN",
				Extract:  extractName,
				Table:    table,
				Message:  fmt.Sprintf("MySQL EXPLAIN shows full index scan (type=index) on %q estimating %d rows.", table, estRows),
				Hint:     "Add a range filter on the leading index column to narrow the scan.",
			})
		}

		if (strings.Contains(lowerExtra, "using temporary") || strings.Contains(lowerExtra, "using filesort")) && estRows >= WarnTempSortRows {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "warn",
				Rule:     "EXPLAIN_TEMP_OR_FILESORT",
				Extract:  extractName,
				Table:    table,
				Message:  fmt.Sprintf("MySQL EXPLAIN on %q (~%d rows) triggers %q.", table, estRows, extra),
				Hint:     "Align GROUP BY / ORDER BY with an index or push heavy aggregation to DuckDB transform.sql after extracting a compact filtered range.",
			})
		}

		if strings.Contains(lowerExtra, "using join buffer") && estRows >= WarnJoinBufferRows {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "warn",
				Rule:     "EXPLAIN_UNINDEXED_JOIN",
				Extract:  extractName,
				Table:    table,
				Message:  fmt.Sprintf("MySQL EXPLAIN on %q (~%d rows) uses a join buffer (%q), indicating an unindexed JOIN.", table, estRows, extra),
				Hint:     "Join on indexed keys or split into separate extracts and join inside DuckDB transform.sql.",
			})
		}
	}
	return steps, findings, maxRows, fullScans
}

// EvaluatePostgresExplainJSON parses PostgreSQL EXPLAIN (FORMAT JSON) output and flags
// large sequential scans, huge row estimates, and expensive nested loops.
func EvaluatePostgresExplainJSON(extractName, rawJSON string) ([]ExplainStep, []sqlguard.AuditFinding, int64, []string) {
	var parsed []struct {
		Plan map[string]any `json:"Plan"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawJSON)), &parsed); err != nil || len(parsed) == 0 {
		return nil, nil, 0, nil
	}

	var (
		steps     []ExplainStep
		findings  []sqlguard.AuditFinding
		maxRows   int64
		fullScans []string
	)

	var walk func(node map[string]any)
	walk = func(node map[string]any) {
		if node == nil {
			return
		}
		nodeType, _ := node["Node Type"].(string)
		relName, _ := node["Relation Name"].(string)
		indexName, _ := node["Index Name"].(string)
		planRows := toInt64(node["Plan Rows"])

		if planRows > maxRows {
			maxRows = planRows
		}
		if relName != "" || nodeType == "Seq Scan" || nodeType == "Nested Loop" || nodeType == "Sort" {
			steps = append(steps, ExplainStep{
				Table:      relName,
				AccessType: nodeType,
				Key:        indexName,
				Rows:       planRows,
			})
		}

		if nodeType == "Seq Scan" {
			if relName != "" {
				fullScans = append(fullScans, relName)
			}
			if planRows >= BlockFullScanRows {
				findings = append(findings, sqlguard.AuditFinding{
					Category: "performance",
					Severity: "block",
					Rule:     "EXPLAIN_FULL_TABLE_SCAN_LARGE",
					Extract:  extractName,
					Table:    relName,
					Message:  fmt.Sprintf("PostgreSQL EXPLAIN shows Seq Scan on %q estimating %d rows (threshold %d).", relName, planRows, BlockFullScanRows),
					Hint:     "Add an indexed WHERE predicate (without wrapping the indexed column in a function).",
				})
			} else if planRows >= WarnFullScanRows {
				findings = append(findings, sqlguard.AuditFinding{
					Category: "performance",
					Severity: "warn",
					Rule:     "EXPLAIN_FULL_TABLE_SCAN",
					Extract:  extractName,
					Table:    relName,
					Message:  fmt.Sprintf("PostgreSQL EXPLAIN shows Seq Scan on %q estimating %d rows.", relName, planRows),
					Hint:     "Ensure an index covers the filter condition if this table grows large.",
				})
			}
		} else if planRows >= BlockEstimatedRows && relName != "" {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "block",
				Rule:     "EXPLAIN_HUGE_ROW_SCAN",
				Extract:  extractName,
				Table:    relName,
				Message:  fmt.Sprintf("PostgreSQL EXPLAIN estimates %d rows on %q (%s, limit %d).", planRows, relName, nodeType, BlockEstimatedRows),
				Hint:     "Tighten the date range or filter predicates before extracting.",
			})
		}

		if nodeType == "Nested Loop" && planRows >= WarnNestedLoopRows {
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "warn",
				Rule:     "EXPLAIN_EXPENSIVE_NESTED_LOOP",
				Extract:  extractName,
				Message:  fmt.Sprintf("PostgreSQL EXPLAIN shows Nested Loop estimating %d rows.", planRows),
				Hint:     "Verify join keys are indexed or split extracts and join in DuckDB.",
			})
		}

		if children, ok := node["Plans"].([]any); ok {
			for _, c := range children {
				if cm, ok := c.(map[string]any); ok {
					walk(cm)
				}
			}
		}
	}

	walk(parsed[0].Plan)
	return steps, findings, maxRows, fullScans
}

func evaluateSQLiteExplainRows(extractName string, rawRows []map[string]any) ([]ExplainStep, []sqlguard.AuditFinding, []string) {
	var (
		steps     []ExplainStep
		findings  []sqlguard.AuditFinding
		fullScans []string
	)
	for _, r := range rawRows {
		detail := getCaseInsensitiveStr(r, "detail")
		if detail == "" {
			continue
		}
		steps = append(steps, ExplainStep{Extra: detail})
		upper := strings.ToUpper(detail)
		if strings.HasPrefix(upper, "SCAN ") && !strings.Contains(upper, "USING INDEX") && !strings.Contains(upper, "USING COVERING INDEX") {
			fields := strings.Fields(detail)
			table := ""
			if len(fields) >= 2 {
				table = fields[1]
				fullScans = append(fullScans, table)
			}
			findings = append(findings, sqlguard.AuditFinding{
				Category: "performance",
				Severity: "info",
				Rule:     "EXPLAIN_SQLITE_TABLE_SCAN",
				Extract:  extractName,
				Table:    table,
				Message:  fmt.Sprintf("SQLite EXPLAIN QUERY PLAN: %s", detail),
			})
		}
	}
	return steps, findings, fullScans
}

func scanGenericRows(rows *sql.Rows) ([]map[string]any, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := raw[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = raw[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func getCaseInsensitiveStr(m map[string]any, target string) string {
	for k, v := range m {
		if strings.EqualFold(k, target) && v != nil {
			return strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return ""
}

func getCaseInsensitiveInt64(m map[string]any, target string) int64 {
	for k, v := range m {
		if strings.EqualFold(k, target) && v != nil {
			return toInt64(v)
		}
	}
	return 0
}

func toInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
		return n
	default:
		return 0
	}
}

// applyDBStatementTimeout sets a best-effort server-side statement timeout inside the
// read-only transaction so runaway SELECT queries are killed by the DB engine itself.
func applyDBStatementTimeout(ctx context.Context, tx *sql.Tx, sourceType contract.SourceType, timeout time.Duration) {
	if tx == nil || timeout <= 0 {
		return
	}
	ms := timeout.Milliseconds()
	if ms < 1000 {
		ms = 1000
	}
	switch sourceType {
	case contract.SourceMySQL:
		// MySQL 5.7.8+ supports MAX_EXECUTION_TIME in milliseconds for read-only SELECT statements.
		_, _ = tx.ExecContext(ctx, fmt.Sprintf("SET SESSION MAX_EXECUTION_TIME = %d", ms))
	case contract.SourcePostgres:
		_, _ = tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", ms))
	}
}
