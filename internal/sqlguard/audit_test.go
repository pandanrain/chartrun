package sqlguard

import (
	"testing"
)

func TestAuditExtractSQL_DetectsLargeTableAntiPatterns(t *testing.T) {
	sql := `
		SELECT *, password, email
		FROM orders
		CROSS JOIN users
		WHERE DATE(created_at) >= '{{param.start_date}}'
		  AND channel LIKE '%wechat%'
	`
	findings := AuditExtractSQL("orders_raw", sql, "")
	rules := map[string]bool{}
	for _, f := range findings {
		rules[f.Rule] = true
	}

	want := []string{
		"SELECT_STAR",
		"FUNC_ON_FILTER_COLUMN",
		"LEADING_WILDCARD_LIKE",
		"CROSS_JOIN",
		"MISSING_PARTITION_CACHE",
		"SENSITIVE_COLUMN_PROJECTION",
	}
	for _, r := range want {
		if !rules[r] {
			t.Errorf("expected rule %q to trigger, got findings: %+v", r, findings)
		}
	}
}

func TestAuditExtractSQL_CleanIndexedQueryPasses(t *testing.T) {
	sql := `
		SELECT DATE(created_at) AS dt, COUNT(*) AS orders, SUM(amount) AS gmv
		FROM orders
		WHERE created_at >= '{{param.start_date}} 00:00:00'
		  AND created_at <= '{{param.end_date}} 23:59:59'
		  AND status = 1
		GROUP BY 1
	`
	findings := AuditExtractSQL("orders_daily", sql, "dt")
	if len(findings) != 0 {
		t.Fatalf("expected 0 findings for clean indexed query, got: %+v", findings)
	}
}

func TestAuditExtractSQL_NoWhereNoLimitWarns(t *testing.T) {
	sql := `SELECT id, amount FROM orders`
	findings := AuditExtractSQL("all_orders", sql, "")
	found := false
	for _, f := range findings {
		if f.Rule == "NO_WHERE_CLAUSE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected NO_WHERE_CLAUSE warning, got: %+v", findings)
	}
}
