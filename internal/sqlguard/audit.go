package sqlguard

import (
	"fmt"
	"strings"
)

// AuditFinding describes a single security or performance issue discovered
// during static SQL analysis, database EXPLAIN inspection, or runtime profiling.
type AuditFinding struct {
	Category string `json:"category"`          // "security" | "performance"
	Severity string `json:"severity"`          // "block" | "warn" | "info"
	Rule     string `json:"rule"`              // Stable machine-readable rule ID
	Extract  string `json:"extract,omitempty"` // Extract name (if scoped to an extract)
	Table    string `json:"table,omitempty"`   // Table name (if from EXPLAIN)
	Message  string `json:"message"`
	Hint     string `json:"hint,omitempty"`
}

var indexBreakingFuncs = map[string]struct{}{
	"DATE":           {},
	"DATE_FORMAT":    {},
	"DATE_TRUNC":     {},
	"FROM_UNIXTIME":  {},
	"UNIX_TIMESTAMP": {},
	"YEAR":           {},
	"MONTH":          {},
	"DAY":            {},
	"HOUR":           {},
	"TO_DAYS":        {},
	"TO_CHAR":        {},
	"TO_DATE":        {},
	"STR_TO_DATE":    {},
	"LOWER":          {},
	"UPPER":          {},
	"TRIM":           {},
	"SUBSTR":         {},
	"SUBSTRING":      {},
	"LEFT":           {},
	"RIGHT":          {},
	"CAST":           {},
	"CONVERT":        {},
	"COALESCE":       {},
	"IFNULL":         {},
}

var sensitiveColumnNames = map[string]struct{}{
	"password":      {},
	"passwd":        {},
	"password_hash": {},
	"pwd":           {},
	"secret":        {},
	"secret_key":    {},
	"private_key":   {},
	"access_token":  {},
	"refresh_token": {},
	"id_card":       {},
	"id_number":     {},
	"bank_card":     {},
	"credit_card":   {},
	"card_no":       {},
	"cvv":           {},
	"ssn":           {},
}

// AuditExtractSQL performs static performance and data-hygiene checks on an extract SQL template.
// It inspects both the raw template (for {{param.start_date}}/{{param.end_date}}) and the tokenized SQL.
func AuditExtractSQL(extractName, rawSQL, partitionBy string) []AuditFinding {
	trimmed := strings.TrimSpace(rawSQL)
	if trimmed == "" {
		return nil
	}

	probeSQL := ReplacePlaceholdersForValidation(trimmed)
	tokens, err := tokenize(probeSQL)
	if err != nil || len(tokens) == 0 {
		return nil
	}

	var findings []AuditFinding
	add := func(cat, sev, rule, msg, hint string) {
		findings = append(findings, AuditFinding{
			Category: cat,
			Severity: sev,
			Rule:     rule,
			Extract:  extractName,
			Message:  msg,
			Hint:     hint,
		})
	}

	// 1. Detect SELECT * or SELECT alias.* (excluding COUNT(*)).
	if hasSelectStar(tokens) {
		add(
			"performance",
			"warn",
			"SELECT_STAR",
			fmt.Sprintf("Extract %q uses SELECT * which transfers all columns (including wide TEXT/JSON fields) from the source database.", extractName),
			"Explicitly list only the columns needed for the report to minimize DB I/O and Parquet size.",
		)
	}

	// 2. Detect missing WHERE clause (without LIMIT).
	hasWhere := false
	hasLimit := false
	hasCrossJoin := false
	hasLeadingWildcard := false
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == tokWord {
			switch tok.upper {
			case "WHERE":
				hasWhere = true
			case "LIMIT":
				hasLimit = true
			case "CROSS":
				if i+1 < len(tokens) && tokens[i+1].kind == tokWord && tokens[i+1].upper == "JOIN" {
					hasCrossJoin = true
				}
			case "LIKE", "ILIKE":
				if i+1 < len(tokens) && tokens[i+1].kind == tokString {
					unquoted := strings.Trim(tokens[i+1].raw, "'")
					if strings.HasPrefix(unquoted, "%") {
						hasLeadingWildcard = true
					}
				}
			}
		}
	}

	if !hasWhere && !hasLimit {
		add(
			"performance",
			"warn",
			"NO_WHERE_CLAUSE",
			fmt.Sprintf("Extract %q has no WHERE clause and no LIMIT, which may scan the entire table on every run.", extractName),
			"Add a WHERE filter on an indexed time or partition column (e.g., created_at >= {{param.start_date}}).",
		)
	}

	// 3. Detect missing time-range filter when no date param or time predicate exists.
	lowerRaw := strings.ToLower(trimmed)
	hasDateParam := strings.Contains(lowerRaw, "start_date") || strings.Contains(lowerRaw, "end_date")
	hasTimeHint := hasDateParam ||
		strings.Contains(lowerRaw, "interval") ||
		strings.Contains(lowerRaw, "curdate") ||
		strings.Contains(lowerRaw, "current_date") ||
		strings.Contains(lowerRaw, "date_sub") ||
		strings.Contains(lowerRaw, "now()")
	if hasWhere && !hasTimeHint && !hasLimit {
		add(
			"performance",
			"warn",
			"NO_TIME_FILTER",
			fmt.Sprintf("Extract %q has no {{param.start_date}}/{{param.end_date}} or relative time filter; large historical tables may be scanned repeatedly.", extractName),
			"Bound the query with {{param.start_date}} and {{param.end_date}} on an indexed timestamp/date column.",
		)
	}

	// 4. Detect function wrapping a column inside WHERE (index killer on big tables).
	if fn, col := findFuncOnWhereColumn(tokens); fn != "" {
		add(
			"performance",
			"warn",
			"FUNC_ON_FILTER_COLUMN",
			fmt.Sprintf("Extract %q wraps column %q in %s(...) inside WHERE, which prevents B-Tree index usage on large tables.", extractName, col, fn),
			fmt.Sprintf("Rewrite the predicate as a sargable range on raw %q (e.g., %s >= ... AND %s < ...).", col, col, col),
		)
	}

	// 5. Detect leading wildcard LIKE '%...'.
	if hasLeadingWildcard {
		add(
			"performance",
			"warn",
			"LEADING_WILDCARD_LIKE",
			fmt.Sprintf("Extract %q uses a leading wildcard LIKE '%%...', which cannot use standard B-Tree indexes.", extractName),
			"Use an exact match, prefix match ('abc%'), or indexed enum/status column if querying a large table.",
		)
	}

	// 6. Detect explicit CROSS JOIN.
	if hasCrossJoin {
		add(
			"performance",
			"warn",
			"CROSS_JOIN",
			fmt.Sprintf("Extract %q uses CROSS JOIN, which can trigger Cartesian row explosion on large tables.", extractName),
			"Replace CROSS JOIN with an indexed INNER/LEFT JOIN or ensure both sides are tiny pre-aggregated sets.",
		)
	}

	// 7. Recommend partition_by when using start_date/end_date so historical days hit Parquet cache.
	if hasDateParam && strings.TrimSpace(partitionBy) == "" {
		add(
			"performance",
			"warn",
			"MISSING_PARTITION_CACHE",
			fmt.Sprintf("Extract %q uses start_date/end_date parameters but manifest.yaml has no partition_by configured.", extractName),
			"Set partition_by (e.g., 'dt') and immutable_after (e.g., '24h') on this extract to enable daily incremental Parquet caching and avoid re-querying historical days.",
		)
	}

	// 8. Detect projection of sensitive/credential columns in SELECT list.
	if cols := findSensitiveProjectedColumns(tokens); len(cols) > 0 {
		add(
			"security",
			"warn",
			"SENSITIVE_COLUMN_PROJECTION",
			fmt.Sprintf("Extract %q appears to select sensitive column(s): %s.", extractName, strings.Join(cols, ", ")),
			"Avoid pulling credentials, tokens, or raw identity/payment card numbers into reporting snapshots.",
		)
	}

	return findings
}

func hasSelectStar(tokens []token) bool {
	inSelect := false
	depth := 0
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.kind {
		case tokLParen:
			depth++
			continue
		case tokRParen:
			if depth > 0 {
				depth--
			}
			continue
		}
		if tok.kind == tokWord {
			if tok.upper == "SELECT" {
				inSelect = true
				continue
			}
			if tok.upper == "FROM" && inSelect {
				inSelect = false
				continue
			}
		}
		if inSelect && tok.kind == tokSymbol && tok.raw == "*" {
			// Ignore COUNT(*) or FUNC(*) where '*' is immediately preceded by '(' and followed by ')'.
			if i > 0 && tokens[i-1].kind == tokLParen && i+1 < len(tokens) && tokens[i+1].kind == tokRParen {
				continue
			}
			// Ignore multiplication like `a * b` or `100 * col` (preceded by number/word/rparen without dot/comma/select/distinct).
			if i > 0 {
				prev := tokens[i-1]
				if prev.kind == tokSymbol && (prev.raw == "." || prev.raw == ",") {
					return true
				}
				if prev.kind == tokWord && (prev.upper == "SELECT" || prev.upper == "DISTINCT" || prev.upper == "ALL") {
					return true
				}
			}
		}
	}
	return false
}

// findFuncOnWhereColumn scans WHERE clauses for patterns like:
//
//	FUNC(col ...) <comparison_op>   (e.g., DATE(created_at) >= '2026-01-01', FROM_UNIXTIME(ts) BETWEEN ...)
func findFuncOnWhereColumn(tokens []token) (string, string) {
	inWhere := false
	whereDepth := 0
	depth := 0

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind == tokLParen {
			depth++
			continue
		}
		if tok.kind == tokRParen {
			if depth > 0 {
				depth--
			}
			continue
		}
		if tok.kind == tokWord {
			if tok.upper == "WHERE" {
				inWhere = true
				whereDepth = depth
				continue
			}
			if inWhere && depth == whereDepth &&
				(tok.upper == "GROUP" || tok.upper == "ORDER" || tok.upper == "HAVING" || tok.upper == "LIMIT" || tok.upper == "UNION") {
				inWhere = false
				continue
			}
		}
		if !inWhere || tok.kind != tokWord {
			continue
		}
		if _, isIdxBreaker := indexBreakingFuncs[tok.upper]; !isIdxBreaker {
			continue
		}
		if i+1 >= len(tokens) || tokens[i+1].kind != tokLParen {
			continue
		}

		// Find matching closing parenthesis and inspect first identifier inside.
		pDepth := 0
		endIdx := -1
		firstCol := ""
		for j := i + 1; j < len(tokens); j++ {
			if tokens[j].kind == tokLParen {
				pDepth++
			} else if tokens[j].kind == tokRParen {
				pDepth--
				if pDepth == 0 {
					endIdx = j
					break
				}
			} else if pDepth == 1 && firstCol == "" && (tokens[j].kind == tokWord || tokens[j].kind == tokIdent) {
				// Skip literal keywords like '2026-01-01' (tokString) or NOW() (word followed by lparen).
				if j+1 < len(tokens) && tokens[j+1].kind == tokLParen {
					continue
				}
				// Capture qualified name a.b if present.
				if j+2 < len(tokens) && tokens[j+1].kind == tokSymbol && tokens[j+1].raw == "." {
					firstCol = tokens[j].raw + "." + tokens[j+2].raw
				} else {
					firstCol = tokens[j].raw
				}
			}
		}
		if endIdx < 0 || firstCol == "" {
			continue
		}
		// Check if immediately followed by a comparison operator (=, >, <, !, BETWEEN, IN).
		if endIdx+1 < len(tokens) {
			next := tokens[endIdx+1]
			if next.kind == tokSymbol && (next.raw == "=" || next.raw == ">" || next.raw == "<" || next.raw == "!") {
				return tok.upper, strings.Trim(firstCol, "`\"")
			}
			if next.kind == tokWord && (next.upper == "BETWEEN" || next.upper == "IN" || next.upper == "LIKE" || next.upper == "NOT") {
				return tok.upper, strings.Trim(firstCol, "`\"")
			}
		}
	}
	return "", ""
}

func findSensitiveProjectedColumns(tokens []token) []string {
	inSelect := false
	seen := map[string]struct{}{}
	var out []string
	for _, tok := range tokens {
		if tok.kind == tokWord {
			if tok.upper == "SELECT" {
				inSelect = true
				continue
			}
			if tok.upper == "FROM" && inSelect {
				inSelect = false
				continue
			}
		}
		if !inSelect {
			continue
		}
		if tok.kind == tokWord || tok.kind == tokIdent {
			name := strings.ToLower(strings.Trim(tok.raw, "`\""))
			if _, sensitive := sensitiveColumnNames[name]; sensitive {
				if _, dup := seen[name]; !dup {
					seen[name] = struct{}{}
					out = append(out, name)
				}
			}
		}
	}
	return out
}
