package extractor

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/chartrun/internal/contract"
)

// SQLExtractor streams read-only SQL query results from structured databases
// using a shared per-DSN connection pool.
type SQLExtractor struct {
	sourceType contract.SourceType
	driverName string
	dialect    contract.SQLDialect
	guard      contract.SQLGuard

	poolMu sync.RWMutex
	pools  map[string]*sql.DB
}

var _ contract.Extractor = (*SQLExtractor)(nil)

func NewSQLExtractor(
	sourceType contract.SourceType,
	driverName string,
	dialect contract.SQLDialect,
	guard contract.SQLGuard,
) *SQLExtractor {
	return &SQLExtractor{
		sourceType: sourceType,
		driverName: driverName,
		dialect:    dialect,
		guard:      guard,
		pools:      make(map[string]*sql.DB),
	}
}

func (e *SQLExtractor) Type() contract.SourceType {
	return e.sourceType
}

func (e *SQLExtractor) getOrOpenPool(dsn string) (*sql.DB, error) {
	e.poolMu.RLock()
	if db, ok := e.pools[dsn]; ok {
		e.poolMu.RUnlock()
		return db, nil
	}
	e.poolMu.RUnlock()

	e.poolMu.Lock()
	defer e.poolMu.Unlock()
	if db, ok := e.pools[dsn]; ok {
		return db, nil
	}

	db, err := sql.Open(e.driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s database: %w", e.driverName, err)
	}
	if e.sourceType == contract.SourceSQLite {
		db.SetMaxOpenConns(2)
	} else {
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(4)
		db.SetConnMaxLifetime(5 * time.Minute)
	}
	e.pools[dsn] = db
	return db, nil
}

func (e *SQLExtractor) Extract(ctx context.Context, req contract.ExtractRequest) (contract.RecordStream, error) {
	if strings.TrimSpace(req.Spec.SQL) == "" {
		return nil, fmt.Errorf("sql extractor requires non-empty spec.sql")
	}
	if e.guard == nil {
		return nil, fmt.Errorf("sql guard is required for sql extraction")
	}

	maxRows := req.EffectiveMaxRows()
	guarded, err := e.guard.ValidateAndRewrite(req.Spec.SQL, contract.GuardOptions{
		Dialect:      e.dialect,
		MaxRows:      maxRows,
		EnforceLimit: true,
		AllowCTEs:    true,
	})
	if err != nil {
		return nil, fmt.Errorf("sql guard rejected query: %w", err)
	}

	dsn, err := resolveSQLDSN(req.DataSource, req.DecryptedSecrets)
	if err != nil {
		return nil, err
	}

	db, err := e.getOrOpenPool(dsn)
	if err != nil {
		return nil, err
	}

	// Enforce a bounded query timeout if caller did not set a deadline.
	queryCtx := ctx
	var cancel context.CancelFunc
	timeout := 120 * time.Second
	if req.SandboxMode {
		timeout = 30 * time.Second
	}
	if dl, hasDeadline := ctx.Deadline(); hasDeadline {
		if rem := time.Until(dl); rem > 0 {
			timeout = rem
		}
	} else {
		queryCtx, cancel = context.WithTimeout(ctx, timeout)
	}

	// Enforce read-only transaction boundary at the database driver level.
	tx, err := db.BeginTx(queryCtx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		if cancel != nil {
			cancel()
		}
		return nil, fmt.Errorf("begin read-only transaction: %w", err)
	}

	// Also enforce server-side statement timeout (MySQL MAX_EXECUTION_TIME / PG statement_timeout)
	// so runaway SELECTs are aborted on the DB server even if the client disconnects.
	applyDBStatementTimeout(queryCtx, tx, e.sourceType, timeout)

	rows, err := tx.QueryContext(queryCtx, guarded.RewrittenSQL)
	if err != nil {
		_ = tx.Rollback()
		if cancel != nil {
			cancel()
		}
		return nil, fmt.Errorf("execute read-only query: %w", err)
	}

	schema, err := resolveSQLSchema(rows, req.Spec.Schema)
	if err != nil {
		_ = rows.Close()
		_ = tx.Rollback()
		if cancel != nil {
			cancel()
		}
		return nil, err
	}

	return &sqlRecordStream{
		tx:     tx,
		rows:   rows,
		cancel: cancel,
		schema: schema,
	}, nil
}

func resolveSQLDSN(ds contract.DataSource, secrets map[string]string) (string, error) {
	if raw, ok := ds.Config["dsn"].(string); ok && strings.TrimSpace(raw) != "" {
		return interpolateTemplate(raw, secrets, nil), nil
	}
	if ds.Type == contract.SourceSQLite {
		if path, ok := ds.Config["path"].(string); ok && strings.TrimSpace(path) != "" {
			return path, nil
		}
	}
	return "", fmt.Errorf("datasource %q (%s) missing dsn or path in config", ds.Name, ds.Type)
}

func resolveSQLSchema(rows *sql.Rows, override []contract.ColumnSpec) (contract.Schema, error) {
	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return contract.Schema{}, fmt.Errorf("inspect sql column types: %w", err)
	}
	if len(override) > 0 {
		if len(override) != len(colTypes) {
			return contract.Schema{}, fmt.Errorf("schema override count (%d) does not match SQL result columns (%d)", len(override), len(colTypes))
		}
		s := contract.Schema{Columns: override}
		return s, s.Validate()
	}

	cols := make([]contract.ColumnSpec, len(colTypes))
	for i, ct := range colTypes {
		cols[i] = contract.ColumnSpec{
			Name:     ct.Name(),
			Type:     mapSQLColumnType(ct.DatabaseTypeName()),
			Nullable: true,
		}
	}
	return contract.Schema{Columns: cols}, nil
}

func mapSQLColumnType(dbType string) contract.ColumnType {
	t := strings.ToUpper(strings.TrimSpace(dbType))
	switch {
	case strings.Contains(t, "BOOL"):
		return contract.TypeBool
	case strings.Contains(t, "INT") || strings.Contains(t, "SERIAL"):
		return contract.TypeInt64
	case strings.Contains(t, "REAL") || strings.Contains(t, "FLOAT") || strings.Contains(t, "DOUBLE") || strings.Contains(t, "DEC") || strings.Contains(t, "NUM"):
		return contract.TypeFloat64
	case t == "DATE":
		return contract.TypeDate
	case strings.Contains(t, "TIME") || strings.Contains(t, "TIMESTAMP"):
		return contract.TypeTimestamp
	default:
		return contract.TypeString
	}
}

type sqlRecordStream struct {
	tx     *sql.Tx
	rows   *sql.Rows
	cancel context.CancelFunc
	schema contract.Schema
	curr   contract.Record
	err    error
}

func (s *sqlRecordStream) Schema() contract.Schema { return s.schema }

func (s *sqlRecordStream) Next() bool {
	if !s.rows.Next() {
		s.err = s.rows.Err()
		return false
	}

	n := len(s.schema.Columns)
	raw := make([]any, n)
	ptrs := make([]any, n)
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	if err := s.rows.Scan(ptrs...); err != nil {
		s.err = err
		return false
	}

	rec := make(contract.Record, n)
	for i, v := range raw {
		switch x := v.(type) {
		case []byte:
			rec[i] = string(x)
		case time.Time:
			rec[i] = x.UTC()
		default:
			rec[i] = x
		}
	}
	s.curr = rec
	return true
}

func (s *sqlRecordStream) Record() contract.Record { return s.curr }
func (s *sqlRecordStream) Err() error              { return s.err }

func (s *sqlRecordStream) Close() error {
	var firstErr error
	if s.rows != nil {
		if err := s.rows.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.tx != nil {
		_ = s.tx.Rollback()
	}
	if s.cancel != nil {
		s.cancel()
	}
	return firstErr
}
