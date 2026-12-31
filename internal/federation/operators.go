package federation

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

// CompilePipelineSQL chains baseSQL with Chartrun's 7 standard operators into a single
// deterministic DuckDB CTE query.
func CompilePipelineSQL(baseSQL string, ops []contract.OperatorSpec) (string, error) {
	trimmed := strings.TrimSpace(strings.TrimRight(baseSQL, " \t\r\n;"))
	if trimmed == "" {
		return "", fmt.Errorf("transform base SQL is empty")
	}
	if len(ops) == 0 {
		return trimmed, nil
	}

	ctes := make([]string, 0, len(ops)+1)
	ctes = append(ctes, fmt.Sprintf("_step_0 AS (\n%s\n)", trimmed))
	prev := "_step_0"

	for i, op := range ops {
		stepName := fmt.Sprintf("_step_%d", i+1)
		stepSQL, err := compileOperator(prev, op)
		if err != nil {
			return "", fmt.Errorf("operator[%d] (%s): %w", i, op.Type, err)
		}
		ctes = append(ctes, fmt.Sprintf("%s AS (\n%s\n)", stepName, stepSQL))
		prev = stepName
	}

	return fmt.Sprintf("WITH %s\nSELECT * FROM %s", strings.Join(ctes, ",\n"), prev), nil
}

func compileOperator(prev string, op contract.OperatorSpec) (string, error) {
	switch op.Type {
	case contract.OpProjectMap:
		return compileProjectMap(prev, op.Params)
	case contract.OpDedupe:
		return compileDedupe(prev, op.Params)
	case contract.OpNormalizeNulls:
		return compileNormalizeNulls(prev, op.Params)
	case contract.OpMapValues:
		return compileMapValues(prev, op.Params)
	case contract.OpFillDateGaps:
		return compileFillDateGaps(prev, op.Params)
	case contract.OpTopNWithOthers:
		return compileTopNWithOthers(prev, op.Params)
	case contract.OpDeriveColumns:
		return compileDeriveColumns(prev, op.Params)
	default:
		return "", fmt.Errorf("unsupported operator type %q", op.Type)
	}
}

// 1. project_map: select, rename, and optionally cast columns.
// Params:
//   - columns: [{from: "a", to: "b", cast: "DOUBLE"}, ...]
//   - or mapping: {"old_name": "new_name"}
func compileProjectMap(prev string, params map[string]any) (string, error) {
	var exprs []string

	if rawCols, ok := params["columns"].([]any); ok && len(rawCols) > 0 {
		for idx, item := range rawCols {
			m, ok := item.(map[string]any)
			if !ok {
				return "", fmt.Errorf("columns[%d] must be an object", idx)
			}
			from := strParam(m, "from")
			to := strParam(m, "to")
			castType := strParam(m, "cast")
			if from == "" {
				return "", fmt.Errorf("columns[%d] missing 'from'", idx)
			}
			if to == "" {
				to = from
			}
			colExpr := quoteIdent(from)
			if castType != "" {
				colExpr = fmt.Sprintf("CAST(%s AS %s)", colExpr, sanitizeType(castType))
			}
			exprs = append(exprs, fmt.Sprintf("%s AS %s", colExpr, quoteIdent(to)))
		}
	} else if mapping, ok := toStringMap(params["mapping"]); ok && len(mapping) > 0 {
		keys := sortedKeys(mapping)
		for _, from := range keys {
			to := mapping[from]
			if to == "" {
				to = from
			}
			exprs = append(exprs, fmt.Sprintf("%s AS %s", quoteIdent(from), quoteIdent(to)))
		}
	} else {
		return "", fmt.Errorf("project_map requires 'columns' or 'mapping'")
	}

	return fmt.Sprintf("SELECT %s FROM %s", strings.Join(exprs, ", "), prev), nil
}

// 2. dedupe: deduplicate rows by key columns with optional deterministic ordering.
// Params:
//   - keys: ["dt", "channel"] (required)
//   - order_by: "synced_at DESC" (optional)
func compileDedupe(prev string, params map[string]any) (string, error) {
	keys := strSliceParam(params, "keys")
	if len(keys) == 0 {
		return "", fmt.Errorf("dedupe requires non-empty 'keys'")
	}
	partCols := make([]string, len(keys))
	for i, k := range keys {
		partCols[i] = quoteIdent(k)
	}

	orderClause := ""
	if ob := strParam(params, "order_by"); ob != "" {
		if err := sqlguard.ValidateExpression(ob); err != nil {
			return "", fmt.Errorf("dedupe invalid order_by: %w", err)
		}
		orderClause = " ORDER BY " + ob
	}

	return fmt.Sprintf(
		"SELECT * FROM %s QUALIFY ROW_NUMBER() OVER (PARTITION BY %s%s) = 1",
		prev, strings.Join(partCols, ", "), orderClause,
	), nil
}

// 3. normalize_nulls: replace NULLs in specified columns with default literals.
// Params:
//   - defaults: {"spend_usd": 0, "channel": "unknown"}
func compileNormalizeNulls(prev string, params map[string]any) (string, error) {
	raw, ok := params["defaults"].(map[string]any)
	if !ok || len(raw) == 0 {
		return "", fmt.Errorf("normalize_nulls requires non-empty 'defaults' map")
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	replaces := make([]string, 0, len(keys))
	for _, col := range keys {
		lit, err := sqlLiteral(raw[col])
		if err != nil {
			return "", fmt.Errorf("default for column %q: %w", col, err)
		}
		replaces = append(replaces, fmt.Sprintf("COALESCE(%s, %s) AS %s", quoteIdent(col), lit, quoteIdent(col)))
	}
	return fmt.Sprintf("SELECT * REPLACE (%s) FROM %s", strings.Join(replaces, ", "), prev), nil
}

// 4. map_values: map dimension aliases to canonical values (pairs with cross_source_maps.yaml).
// Params:
//   - column: "channel" (required)
//   - mapping: {"tiktok_ads": "tiktok", "fb_ads": "meta"} (required)
//   - default: "other" (optional; keeps original value if omitted)
func compileMapValues(prev string, params map[string]any) (string, error) {
	col := strParam(params, "column")
	if col == "" {
		return "", fmt.Errorf("map_values requires 'column'")
	}
	mapping, ok := toStringMap(params["mapping"])
	if !ok || len(mapping) == 0 {
		return "", fmt.Errorf("map_values requires non-empty 'mapping'")
	}

	keys := sortedKeys(mapping)
	var whens []string
	for _, k := range keys {
		whens = append(whens, fmt.Sprintf("WHEN %s THEN %s", quoteString(k), quoteString(mapping[k])))
	}

	elseExpr := quoteIdent(col)
	if defVal, exists := params["default"]; exists && defVal != nil {
		lit, err := sqlLiteral(defVal)
		if err != nil {
			return "", err
		}
		elseExpr = lit
	}

	caseExpr := fmt.Sprintf("CASE %s %s ELSE %s END AS %s",
		quoteIdent(col), strings.Join(whens, " "), elseExpr, quoteIdent(col))
	return fmt.Sprintf("SELECT * REPLACE (%s) FROM %s", caseExpr, prev), nil
}

// 5. fill_date_gaps: generate a continuous daily date spine and zero-fill missing metric rows.
// Params:
//   - date_column: "dt" (required)
//   - group_by: ["channel"] (optional)
//   - zero_fill: ["gmv", "spend_usd"] (optional)
//   - start_date: "2026-12-01" (optional, defaults to MIN(date_column))
//   - end_date: "2026-12-30" (optional, defaults to MAX(date_column))
func compileFillDateGaps(prev string, params map[string]any) (string, error) {
	dateCol := strParam(params, "date_column")
	if dateCol == "" {
		return "", fmt.Errorf("fill_date_gaps requires 'date_column'")
	}
	groupBy := strSliceParam(params, "group_by")
	zeroFill := strSliceParam(params, "zero_fill")

	minExpr := fmt.Sprintf("(SELECT MIN(CAST(%s AS DATE)) FROM %s)", quoteIdent(dateCol), prev)
	if sd := strParam(params, "start_date"); sd != "" {
		minExpr = fmt.Sprintf("CAST(%s AS DATE)", quoteString(sd))
	}
	maxExpr := fmt.Sprintf("(SELECT MAX(CAST(%s AS DATE)) FROM %s)", quoteIdent(dateCol), prev)
	if ed := strParam(params, "end_date"); ed != "" {
		maxExpr = fmt.Sprintf("CAST(%s AS DATE)", quoteString(ed))
	}

	spineSQL := fmt.Sprintf(
		"SELECT CAST(gs.d AS DATE) AS %s FROM generate_series(%s, %s, INTERVAL 1 DAY) AS gs(d)",
		quoteIdent(dateCol), minExpr, maxExpr,
	)

	var selectCols []string
	selectCols = append(selectCols, fmt.Sprintf("_spine.%s AS %s", quoteIdent(dateCol), quoteIdent(dateCol)))

	var joinConds []string
	joinConds = append(joinConds, fmt.Sprintf("CAST(_src.%s AS DATE) = _spine.%s", quoteIdent(dateCol), quoteIdent(dateCol)))

	fromClause := fmt.Sprintf("(%s) AS _spine", spineSQL)
	if len(groupBy) > 0 {
		quotedGroups := make([]string, len(groupBy))
		for i, g := range groupBy {
			qg := quoteIdent(g)
			quotedGroups[i] = qg
			selectCols = append(selectCols, fmt.Sprintf("_dims.%s AS %s", qg, qg))
			joinConds = append(joinConds, fmt.Sprintf("_src.%s IS NOT DISTINCT FROM _dims.%s", qg, qg))
		}
		fromClause = fmt.Sprintf(
			"(%s) AS _spine CROSS JOIN (SELECT DISTINCT %s FROM %s) AS _dims",
			spineSQL, strings.Join(quotedGroups, ", "), prev,
		)
	}

	for _, col := range zeroFill {
		qc := quoteIdent(col)
		selectCols = append(selectCols, fmt.Sprintf("COALESCE(_src.%s, 0) AS %s", qc, qc))
	}

	return fmt.Sprintf(
		"SELECT %s FROM %s LEFT JOIN %s AS _src ON %s ORDER BY _spine.%s",
		strings.Join(selectCols, ", "),
		fromClause,
		prev,
		strings.Join(joinConds, " AND "),
		quoteIdent(dateCol),
	), nil
}

// 6. top_n_with_others: keep top N dimension values by metric and roll up remainder into "Others".
// Params:
//   - dimension: "channel" (required)
//   - metric: "gmv" (required)
//   - n: 5 (required, > 0)
//   - others_label: "Others" (optional)
//   - group_by: ["dt"] (optional extra grouping dimensions preserved in output)
//   - sum_columns: ["gmv", "orders"] (optional; defaults to [metric])
func compileTopNWithOthers(prev string, params map[string]any) (string, error) {
	dim := strParam(params, "dimension")
	metric := strParam(params, "metric")
	n := intParam(params, "n")
	if dim == "" || metric == "" || n <= 0 {
		return "", fmt.Errorf("top_n_with_others requires 'dimension', 'metric', and positive 'n'")
	}
	othersLabel := strParam(params, "others_label")
	if othersLabel == "" {
		othersLabel = "Others"
	}
	groupBy := strSliceParam(params, "group_by")
	sumCols := strSliceParam(params, "sum_columns")
	if len(sumCols) == 0 {
		sumCols = []string{metric}
	}

	qDim := quoteIdent(dim)
	qMetric := quoteIdent(metric)

	var outGroups []string
	var selectExprs []string
	for _, g := range groupBy {
		qg := quoteIdent(g)
		outGroups = append(outGroups, qg)
		selectExprs = append(selectExprs, "_labeled."+qg)
	}

	dimExpr := fmt.Sprintf(
		"CASE WHEN _ranked._rn <= %d THEN _src.%s ELSE %s END AS %s",
		n, qDim, quoteString(othersLabel), qDim,
	)
	outGroups = append(outGroups, qDim)
	selectExprs = append(selectExprs, "_labeled."+qDim)

	var innerCols []string
	for _, g := range groupBy {
		innerCols = append(innerCols, "_src."+quoteIdent(g))
	}
	innerCols = append(innerCols, dimExpr)

	seenSum := make(map[string]struct{}, len(sumCols))
	for _, sc := range sumCols {
		if _, dup := seenSum[sc]; dup {
			continue
		}
		seenSum[sc] = struct{}{}
		qsc := quoteIdent(sc)
		innerCols = append(innerCols, "_src."+qsc)
		selectExprs = append(selectExprs, fmt.Sprintf("SUM(_labeled.%s) AS %s", qsc, qsc))
	}

	return fmt.Sprintf(
		`SELECT %s FROM (
	SELECT %s
	FROM %s AS _src
	LEFT JOIN (
		SELECT %s, ROW_NUMBER() OVER (ORDER BY SUM(%s) DESC) AS _rn
		FROM %s
		GROUP BY %s
	) AS _ranked ON _src.%s IS NOT DISTINCT FROM _ranked.%s
) AS _labeled
GROUP BY %s`,
		strings.Join(selectExprs, ", "),
		strings.Join(innerCols, ", "),
		prev,
		qDim, qMetric, prev, qDim,
		qDim, qDim,
		strings.Join(outGroups, ", "),
	), nil
}

// 7. derive_columns: append computed SQL expression columns.
// Params:
//   - columns: {"roi": "gmv / NULLIF(spend_usd, 0)", "cpc": "spend_usd / NULLIF(clicks, 0)"}
func compileDeriveColumns(prev string, params map[string]any) (string, error) {
	cols, ok := toStringMap(params["columns"])
	if !ok || len(cols) == 0 {
		return "", fmt.Errorf("derive_columns requires non-empty 'columns' map")
	}
	keys := sortedKeys(cols)
	derived := make([]string, 0, len(keys))
	for _, name := range keys {
		expr := strings.TrimSpace(cols[name])
		if expr == "" {
			return "", fmt.Errorf("derive_columns expression for %q is empty", name)
		}
		if err := sqlguard.ValidateExpression(expr); err != nil {
			return "", fmt.Errorf("derive_columns invalid expression for %q: %w", name, err)
		}
		derived = append(derived, fmt.Sprintf("(%s) AS %s", expr, quoteIdent(name)))
	}
	return fmt.Sprintf("SELECT *, %s FROM %s", strings.Join(derived, ", "), prev), nil
}

// --- helpers ---

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(strings.TrimSpace(name), `"`, `""`) + `"`
}

func quoteString(s string) string {
	return `'` + strings.ReplaceAll(s, `'`, `''`) + `'`
}

func sanitizeType(t string) string {
	// Keep only alphanumeric, spaces, parens, and commas for SQL type names like DECIMAL(18,2).
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(t)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '(' || r == ')' || r == ',' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sqlLiteral(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "NULL", nil
	case string:
		return quoteString(x), nil
	case bool:
		if x {
			return "TRUE", nil
		}
		return "FALSE", nil
	case int:
		return strconv.Itoa(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("unsupported literal type %T", v)
	}
}

func strParam(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func intParam(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch x := m[key].(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func strSliceParam(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch x := m[key].(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func toStringMap(v any) (map[string]string, bool) {
	switch x := v.(type) {
	case map[string]string:
		return x, true
	case map[string]any:
		out := make(map[string]string, len(x))
		for k, val := range x {
			out[k] = fmt.Sprint(val)
		}
		return out, true
	default:
		return nil, false
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
