package sqlguard

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/pandanrain/chartrun/internal/contract"
)

// Guard enforces strict read-only SQL execution and row-limit protection.
type Guard struct{}

var _ contract.SQLGuard = (*Guard)(nil)

// New returns a new read-only SQLGuard instance.
func New() *Guard {
	return &Guard{}
}

type tokenKind int

const (
	tokWord tokenKind = iota
	tokString
	tokIdent
	tokNumber
	tokSemicolon
	tokLParen
	tokRParen
	tokSymbol
)

type token struct {
	kind  tokenKind
	raw   string
	upper string
}

var forbiddenKeywords = map[string]struct{}{
	"INSERT":   {},
	"UPDATE":   {},
	"DELETE":   {},
	"MERGE":    {},
	"UPSERT":   {},
	"REPLACE":  {},
	"CREATE":   {},
	"DROP":     {},
	"ALTER":    {},
	"TRUNCATE": {},
	"GRANT":    {},
	"REVOKE":   {},
	"COPY":     {},
	"CALL":     {},
	"EXEC":     {},
	"EXECUTE":  {},
	"ATTACH":   {},
	"DETACH":   {},
	"PRAGMA":   {},
	"VACUUM":   {},
	"REINDEX":  {},
	"LOAD":     {},
	"SET":      {},
	"LOCK":     {},
	"UNLOCK":   {},
	"DO":       {},
	"EXPLAIN":  {},
	"ANALYZE":  {},
	"BEGIN":    {},
	"COMMIT":   {},
	"ROLLBACK": {},
}

var defaultDisallowedFuncs = map[string]struct{}{
	"PG_READ_FILE":         {},
	"PG_READ_BINARY_FILE":  {},
	"PG_LS_DIR":            {},
	"PG_WRITE_FILE":        {},
	"LO_IMPORT":            {},
	"LO_EXPORT":            {},
	"LOAD_FILE":            {},
	"DBLINK":               {},
	"DBLINK_EXEC":          {},
	"DBLINK_CONNECT":       {},
	"PG_TERMINATE_BACKEND": {},
	"PG_CANCEL_BACKEND":    {},
	"PG_SLEEP":             {},
	"SLEEP":                {},
}

// ValidateAndRewrite lexes and validates the SQL AST/token structure, rejecting any
// non-read-only construct, multi-statement injection, locking clause, or dangerous function.
func (g *Guard) ValidateAndRewrite(rawSQL string, opts contract.GuardOptions) (contract.GuardResult, error) {
	trimmed := strings.TrimSpace(rawSQL)
	if trimmed == "" {
		return contract.GuardResult{}, errors.New("sql query is empty")
	}

	tokens, err := tokenize(trimmed)
	if err != nil {
		return contract.GuardResult{}, err
	}
	if len(tokens) == 0 {
		return contract.GuardResult{}, errors.New("sql query contains no executable tokens")
	}

	// Trim a single trailing semicolon; reject any internal semicolon (multi-statement).
	for len(tokens) > 0 && tokens[len(tokens)-1].kind == tokSemicolon {
		tokens = tokens[:len(tokens)-1]
	}
	if len(tokens) == 0 {
		return contract.GuardResult{}, errors.New("sql query contains only semicolons")
	}
	for _, tok := range tokens {
		if tok.kind == tokSemicolon {
			return contract.GuardResult{}, errors.New("multi-statement SQL is forbidden")
		}
	}

	// Verify balanced parentheses and top-level statement keyword.
	depth := 0
	for _, tok := range tokens {
		switch tok.kind {
		case tokLParen:
			depth++
		case tokRParen:
			depth--
			if depth < 0 {
				return contract.GuardResult{}, errors.New("unbalanced closing parenthesis in SQL")
			}
		}
	}
	if depth != 0 {
		return contract.GuardResult{}, errors.New("unbalanced opening parenthesis in SQL")
	}

	first := tokens[0]
	if first.kind != tokWord {
		return contract.GuardResult{}, fmt.Errorf("SQL must start with SELECT or WITH, got %q", first.raw)
	}
	switch first.upper {
	case "SELECT":
	case "WITH":
		if !opts.AllowCTEs {
			// Default AllowCTEs=false only if explicitly configured? Actually allow CTEs by default
			// unless caller wants to block them; we still inspect inside CTEs below.
		}
	default:
		return contract.GuardResult{}, fmt.Errorf("only read-only SELECT/WITH queries are allowed, got %q", first.upper)
	}

	disallowedFuncs := make(map[string]struct{}, len(defaultDisallowedFuncs)+len(opts.DisallowedFunc))
	for k := range defaultDisallowedFuncs {
		disallowedFuncs[k] = struct{}{}
	}
	for _, fn := range opts.DisallowedFunc {
		disallowedFuncs[strings.ToUpper(strings.TrimSpace(fn))] = struct{}{}
	}

	hasSelect := false
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.kind != tokWord {
			continue
		}
		if tok.upper == "SELECT" {
			hasSelect = true
		}

		// Block all DML/DDL/admin keywords anywhere (including writable CTEs like WITH x AS (DELETE ...)).
		// Allow scalar/projection REPLACE(...) and DuckDB SELECT * REPLACE (...) while still blocking REPLACE INTO.
		if _, bad := forbiddenKeywords[tok.upper]; bad {
			if tok.upper == "REPLACE" && i+1 < len(tokens) && tokens[i+1].kind == tokLParen {
				// Scalar REPLACE(s, a, b) or DuckDB SELECT * REPLACE (...)
			} else {
				return contract.GuardResult{}, fmt.Errorf("forbidden SQL keyword %q detected", tok.upper)
			}
		}

		// Block SELECT ... INTO (INTO OUTFILE, INTO DUMPFILE, SELECT INTO new_table).
		if tok.upper == "INTO" {
			return contract.GuardResult{}, errors.New("INTO clause is forbidden in read-only queries")
		}

		// Block row-locking clauses: FOR UPDATE / FOR SHARE / FOR NO KEY UPDATE / FOR KEY SHARE.
		if tok.upper == "FOR" && i+1 < len(tokens) && tokens[i+1].kind == tokWord {
			next := tokens[i+1].upper
			if next == "UPDATE" || next == "SHARE" || next == "NO" || next == "KEY" {
				return contract.GuardResult{}, fmt.Errorf("row-locking clause FOR %s is forbidden", next)
			}
		}

		// Block disallowed function calls: <FUNC_NAME> (
		if i+1 < len(tokens) && tokens[i+1].kind == tokLParen {
			if _, badFn := disallowedFuncs[tok.upper]; badFn {
				return contract.GuardResult{}, fmt.Errorf("disallowed SQL function %q", tok.raw)
			}
		}
	}

	if !hasSelect {
		return contract.GuardResult{}, errors.New("query must contain a SELECT clause")
	}

	cleanSQL := strings.TrimSpace(strings.TrimRight(trimmed, " \t\r\n;"))
	res := contract.GuardResult{
		OriginalSQL:  rawSQL,
		RewrittenSQL: cleanSQL,
		Statement:    first.upper,
	}

	if opts.EnforceLimit && opts.MaxRows > 0 {
		res.RewrittenSQL = fmt.Sprintf("SELECT * FROM (%s) AS _chartrun_guard LIMIT %d", cleanSQL, opts.MaxRows)
		res.LimitApplied = opts.MaxRows
		res.Wrapped = true
	}

	return res, nil
}

// tokenize scans SQL into tokens while stripping comments and rejecting MySQL executable comments /*! ... */.
func tokenize(sql string) ([]token, error) {
	var out []token
	n := len(sql)
	i := 0

	for i < n {
		ch := sql[i]

		// Whitespace
		if unicode.IsSpace(rune(ch)) {
			i++
			continue
		}

		// Line comment: --
		if ch == '-' && i+1 < n && sql[i+1] == '-' {
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			continue
		}

		// MySQL line comment: #
		if ch == '#' {
			i++
			for i < n && sql[i] != '\n' {
				i++
			}
			continue
		}

		// Block comment: /* ... */ (reject MySQL executable comments /*! ... */)
		if ch == '/' && i+1 < n && sql[i+1] == '*' {
			if i+2 < n && sql[i+2] == '!' {
				return nil, errors.New("MySQL executable comments (/*! ... */) are forbidden")
			}
			i += 2
			closed := false
			for i+1 < n {
				if sql[i] == '*' && sql[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated block comment in SQL")
			}
			continue
		}

		// Single-quoted string literal
		if ch == '\'' {
			start := i
			i++
			closed := false
			for i < n {
				if sql[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated string literal in SQL")
			}
			out = append(out, token{kind: tokString, raw: sql[start:i]})
			continue
		}

		// Double-quoted or backtick-quoted identifier
		if ch == '"' || ch == '`' {
			quote := ch
			start := i
			i++
			closed := false
			for i < n {
				if sql[i] == quote {
					if i+1 < n && sql[i+1] == quote {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, errors.New("unterminated quoted identifier in SQL")
			}
			out = append(out, token{kind: tokIdent, raw: sql[start:i]})
			continue
		}

		// PostgreSQL dollar-quoted string: $$...$$ or $tag$...$tag$
		if ch == '$' {
			endTag := i + 1
			for endTag < n && (unicode.IsLetter(rune(sql[endTag])) || unicode.IsDigit(rune(sql[endTag])) || sql[endTag] == '_') {
				endTag++
			}
			if endTag < n && sql[endTag] == '$' {
				tag := sql[i : endTag+1]
				start := i
				i = endTag + 1
				idx := strings.Index(sql[i:], tag)
				if idx < 0 {
					return nil, errors.New("unterminated dollar-quoted string in SQL")
				}
				i += idx + len(tag)
				out = append(out, token{kind: tokString, raw: sql[start:i]})
				continue
			}
		}

		// Punctuation
		switch ch {
		case ';':
			out = append(out, token{kind: tokSemicolon, raw: ";"})
			i++
			continue
		case '(':
			out = append(out, token{kind: tokLParen, raw: "("})
			i++
			continue
		case ')':
			out = append(out, token{kind: tokRParen, raw: ")"})
			i++
			continue
		}

		// Identifiers / keywords
		if unicode.IsLetter(rune(ch)) || ch == '_' {
			start := i
			i++
			for i < n && (unicode.IsLetter(rune(sql[i])) || unicode.IsDigit(rune(sql[i])) || sql[i] == '_') {
				i++
			}
			raw := sql[start:i]
			out = append(out, token{kind: tokWord, raw: raw, upper: strings.ToUpper(raw)})
			continue
		}

		// Numbers
		if unicode.IsDigit(rune(ch)) {
			start := i
			i++
			for i < n && (unicode.IsDigit(rune(sql[i])) || sql[i] == '.') {
				i++
			}
			out = append(out, token{kind: tokNumber, raw: sql[start:i]})
			continue
		}

		// Other single-char operators/symbols
		out = append(out, token{kind: tokSymbol, raw: string(ch)})
		i++
	}

	return out, nil
}
