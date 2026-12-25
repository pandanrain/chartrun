package sqlguard

import (
	"strings"
	"testing"

	"github.com/pandanrain/chartrun/internal/contract"
)

func TestGuardAllowsValidReadOnlyQueries(t *testing.T) {
	g := New()
	cases := []struct {
		name string
		sql  string
	}{
		{
			name: "simple select",
			sql:  "SELECT dt, SUM(amount) AS gmv FROM orders WHERE status = 'delete_ignored' GROUP BY dt;",
		},
		{
			name: "cte with comments and quoted keywords",
			sql: `
				-- daily aggregation; ignore drop in comment
				WITH daily AS (
					SELECT dt, channel, COUNT(*) AS cnt
					FROM events
					WHERE note != 'DROP TABLE users' /* UPDATE in comment */
					GROUP BY dt, channel
				)
				SELECT dt, channel, cnt FROM daily ORDER BY dt DESC
			`,
		},
		{
			name: "union query",
			sql:  "SELECT id FROM a UNION ALL SELECT id FROM b",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := g.ValidateAndRewrite(tc.sql, contract.GuardOptions{
				MaxRows:      100,
				EnforceLimit: true,
				AllowCTEs:    true,
			})
			if err != nil {
				t.Fatalf("expected valid SQL, got error: %v", err)
			}
			if !res.Wrapped || res.LimitApplied != 100 {
				t.Fatalf("expected LIMIT 100 wrapper, got %+v", res)
			}
			if !strings.HasSuffix(res.RewrittenSQL, "AS _chartrun_guard LIMIT 100") {
				t.Fatalf("unexpected rewritten SQL: %s", res.RewrittenSQL)
			}
		})
	}
}

func TestGuardBlocksDangerousQueries(t *testing.T) {
	g := New()
	cases := []struct {
		name string
		sql  string
	}{
		{"delete", "DELETE FROM orders WHERE id = 1"},
		{"update", "UPDATE orders SET amount = 0"},
		{"insert", "INSERT INTO orders (id) VALUES (1)"},
		{"drop", "DROP TABLE orders"},
		{"multi-statement", "SELECT 1; DROP TABLE orders"},
		{"writable CTE", "WITH d AS (DELETE FROM orders RETURNING *) SELECT * FROM d"},
		{"into outfile", "SELECT * FROM orders INTO OUTFILE '/tmp/x.csv'"},
		{"for update", "SELECT * FROM orders FOR UPDATE"},
		{"mysql exec comment", "SELECT 1 /*!50000 ; DROP TABLE orders */"},
		{"pg_read_file", "SELECT pg_read_file('/etc/passwd')"},
		{"pragma", "PRAGMA table_info(orders)"},
		{"empty", "   -- just a comment   "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := g.ValidateAndRewrite(tc.sql, contract.GuardOptions{
				MaxRows:      100,
				EnforceLimit: true,
				AllowCTEs:    true,
			}); err == nil {
				t.Fatalf("expected query %q to be blocked, but it succeeded", tc.sql)
			}
		})
	}
}
