package sqlguard

import (
	"strings"
	"testing"
)

func TestInterpolateParamsSanitizesAndBlocksInjection(t *testing.T) {
	got, err := InterpolateParams(
		"SELECT * FROM orders WHERE dt >= '{{param.start_date}}' AND note = '${note}'",
		map[string]any{
			"start_date": "2026-12-01",
			"note":       "O'Brien",
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, "'2026-12-01'") || !strings.Contains(got, "'O''Brien'") {
		t.Fatalf("unexpected interpolated SQL: %s", got)
	}

	badValues := []string{
		"2026-12-01' OR 1=1 --",
		"2026-12-01; DROP TABLE users",
		"abc /* comment */",
		"line1\nline2",
	}
	for _, bad := range badValues {
		if _, err := InterpolateParams("SELECT * FROM t WHERE x = '{{param.v}}'", map[string]any{"v": bad}); err == nil {
			t.Fatalf("expected injection param %q to be rejected", bad)
		}
	}
}

func TestValidateExpression(t *testing.T) {
	valid := []string{
		"gmv >= 0 AND dau >= new_users",
		"gmv / NULLIF(spend_usd, 0)",
		"synced_at DESC, id ASC",
	}
	for _, expr := range valid {
		if err := ValidateExpression(expr); err != nil {
			t.Fatalf("expected valid expr %q, got %v", expr, err)
		}
	}

	invalid := []string{
		"1=1; DROP TABLE _chartrun_result",
		"read_csv_auto('/etc/passwd') IS NOT NULL",
		"read_parquet('/tmp/a.parquet') IS NOT NULL",
		"getenv('CHARTRUN_MASTER_KEY') != ''",
		"1=1) UNION SELECT 1",
	}
	for _, expr := range invalid {
		if err := ValidateExpression(expr); err == nil {
			t.Fatalf("expected dangerous expr %q to be blocked", expr)
		}
	}
}
