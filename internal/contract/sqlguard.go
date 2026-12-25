package contract

// SQLDialect identifies SQL syntax quirks for read-only validation.
type SQLDialect string

const (
	DialectGeneric    SQLDialect = "generic"
	DialectSQLite     SQLDialect = "sqlite"
	DialectPostgres   SQLDialect = "postgres"
	DialectMySQL      SQLDialect = "mysql"
	DialectClickHouse SQLDialect = "clickhouse"
)

// GuardOptions configures read-only SQL enforcement and row-limit injection.
type GuardOptions struct {
	Dialect        SQLDialect
	MaxRows        int
	EnforceLimit   bool
	AllowCTEs      bool
	DisallowedFunc []string
}

// GuardResult contains the validated and optionally LIMIT-wrapped SQL query.
type GuardResult struct {
	OriginalSQL  string
	RewrittenSQL string
	Statement    string // Normalized top-level statement keyword, e.g. "SELECT" or "WITH"
	LimitApplied int
	Wrapped      bool
}

// SQLGuard validates that a query is strictly read-only and applies row-limit protection.
type SQLGuard interface {
	ValidateAndRewrite(rawSQL string, opts GuardOptions) (GuardResult, error)
}
