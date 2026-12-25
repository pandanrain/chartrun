package extractor

import (
	// Register native SQL database/sql drivers for PostgreSQL, MySQL, and ClickHouse.
	// SQLite (modernc.org/sqlite) is imported in sql_extractor.go.
	_ "github.com/ClickHouse/clickhouse-go/v2"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)
