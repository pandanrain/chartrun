package sqlguard

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// DuckDBDisallowedFuncs lists DuckDB file, network, and external scanner functions
// that must never be invoked from user/agent-authored transform.sql or assertions.
var DuckDBDisallowedFuncs = []string{
	"READ_CSV",
	"READ_CSV_AUTO",
	"READ_PARQUET",
	"READ_JSON",
	"READ_JSON_AUTO",
	"READ_NDJSON",
	"READ_NDJSON_AUTO",
	"READ_TEXT",
	"READ_BLOB",
	"PARQUET_SCAN",
	"PARQUET_METADATA",
	"PARQUET_SCHEMA",
	"CSV_SCAN",
	"GLOB",
	"HTTP_GET",
	"POSTGRES_SCAN",
	"POSTGRES_QUERY",
	"MYSQL_SCAN",
	"MYSQL_QUERY",
	"SQLITE_SCAN",
	"ICEBERG_SCAN",
	"DELTA_SCAN",
	"DUCKDB_SETTINGS",
	"DUCKDB_SECRETS",
	"WHICH_SECRET",
	"GETENV",
}

// SanitizeParamValue validates and escapes a single SQL template parameter value
// before interpolation into {{param.k}} or ${k}.
// It blocks control characters, statement separators, SQL comment markers, and
// escapes single quotes (') as doubled quotes (”) to prevent string-literal breakout.
func SanitizeParamValue(val any) (string, error) {
	if val == nil {
		return "", nil
	}
	switch x := val.(type) {
	case bool:
		if x {
			return "true", nil
		}
		return "false", nil
	case int:
		return strconv.Itoa(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	}

	s := strings.TrimSpace(fmt.Sprint(val))
	if len(s) > 256 {
		return "", fmt.Errorf("SQL parameter value exceeds max length (256)")
	}
	for _, r := range s {
		if r == 0 || r == '\n' || r == '\r' {
			return "", fmt.Errorf("SQL parameter value contains forbidden control character")
		}
	}
	if strings.Contains(s, ";") || strings.Contains(s, "--") || strings.Contains(s, "/*") || strings.Contains(s, "*/") {
		return "", fmt.Errorf("SQL parameter value contains forbidden SQL syntax")
	}
	// Escape single quotes so values interpolated inside '...' literals cannot break out.
	escaped := strings.ReplaceAll(s, `'`, `''`)
	return escaped, nil
}

// InterpolateParams safely substitutes {{param.k}} and ${k} placeholders in sql.
func InterpolateParams(rawSQL string, params map[string]any) (string, error) {
	if len(params) == 0 {
		return rawSQL, nil
	}
	out := rawSQL
	for k, v := range params {
		p1 := "{{param." + k + "}}"
		p2 := "${" + k + "}"
		if !strings.Contains(out, p1) && !strings.Contains(out, p2) {
			continue
		}
		safeVal, err := SanitizeParamValue(v)
		if err != nil {
			return "", fmt.Errorf("invalid parameter %q: %w", k, err)
		}
		out = strings.ReplaceAll(out, p1, safeVal)
		out = strings.ReplaceAll(out, p2, safeVal)
	}
	return out, nil
}

// ReplacePlaceholdersForValidation replaces remaining {{param.*}} and ${*} placeholders
// with harmless sentinel values so SQL can be statically validated by Guard before deploy.
func ReplacePlaceholdersForValidation(rawSQL string) string {
	out := rawSQL
	for {
		start := strings.Index(out, "{{param.")
		if start < 0 {
			break
		}
		end := strings.Index(out[start:], "}}")
		if end < 0 {
			break
		}
		out = out[:start] + "2026-01-01" + out[start+end+2:]
	}
	for {
		start := strings.Index(out, "${")
		if start < 0 {
			break
		}
		end := strings.Index(out[start:], "}")
		if end < 0 {
			break
		}
		out = out[:start] + "2026-01-01" + out[start+end+1:]
	}
	return out
}

// ValidateExpression validates a SQL boolean or scalar expression (used in sql_expr assertions,
// derive_columns, and dedupe order_by) against multi-statement injection, DML/DDL, and dangerous functions.
func ValidateExpression(expr string) error {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return errors.New("SQL expression is empty")
	}
	tokens, err := tokenize(trimmed)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return errors.New("SQL expression contains no tokens")
	}

	depth := 0
	for _, tok := range tokens {
		if tok.kind == tokSemicolon {
			return errors.New("semicolon is forbidden in SQL expression")
		}
		switch tok.kind {
		case tokLParen:
			depth++
		case tokRParen:
			depth--
			if depth < 0 {
				return errors.New("unbalanced closing parenthesis in SQL expression")
			}
		}
	}
	if depth != 0 {
		return errors.New("unbalanced opening parenthesis in SQL expression")
	}

	disallowed := make(map[string]struct{}, len(defaultDisallowedFuncs)+len(DuckDBDisallowedFuncs))
	for k := range defaultDisallowedFuncs {
		disallowed[k] = struct{}{}
	}
	for _, fn := range DuckDBDisallowedFuncs {
		disallowed[fn] = struct{}{}
	}

	for i, tok := range tokens {
		if tok.kind != tokWord {
			continue
		}
		if _, bad := forbiddenKeywords[tok.upper]; bad {
			return fmt.Errorf("forbidden SQL keyword %q in expression", tok.upper)
		}
		if tok.upper == "INTO" {
			return errors.New("INTO clause is forbidden in SQL expression")
		}
		if i+1 < len(tokens) && tokens[i+1].kind == tokLParen {
			if _, badFn := disallowed[tok.upper]; badFn {
				return fmt.Errorf("disallowed SQL function %q in expression", tok.raw)
			}
		}
	}
	return nil
}
