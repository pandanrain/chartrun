package extractor

import (
	"testing"
)

func TestEvaluateMySQLExplainRows_BlocksLargeFullScan(t *testing.T) {
	rows := []map[string]any{
		{
			"table":         "pay_orders",
			"type":          "ALL",
			"possible_keys": nil,
			"key":           nil,
			"rows":          int64(1_200_000),
			"Extra":         "Using where; Using filesort",
		},
	}
	steps, findings, maxRows, fullScans := EvaluateMySQLExplainRows("orders", rows)
	if len(steps) != 1 || maxRows != 1_200_000 || len(fullScans) != 1 {
		t.Fatalf("unexpected summary: steps=%d maxRows=%d fullScans=%v", len(steps), maxRows, fullScans)
	}
	hasBlock := false
	hasFilesort := false
	for _, f := range findings {
		if f.Rule == "EXPLAIN_FULL_TABLE_SCAN_LARGE" && f.Severity == "block" {
			hasBlock = true
		}
		if f.Rule == "EXPLAIN_TEMP_OR_FILESORT" && f.Severity == "warn" {
			hasFilesort = true
		}
	}
	if !hasBlock || !hasFilesort {
		t.Fatalf("expected block + filesort warnings, got %+v", findings)
	}
}

func TestEvaluateMySQLExplainRows_IndexedRangeClean(t *testing.T) {
	rows := []map[string]any{
		{
			"table":         "pay_orders",
			"type":          "range",
			"possible_keys": "idx_created_at",
			"key":           "idx_created_at",
			"rows":          int64(4200),
			"Extra":         "Using index condition",
		},
	}
	_, findings, maxRows, fullScans := EvaluateMySQLExplainRows("orders", rows)
	if maxRows != 4200 || len(fullScans) != 0 || len(findings) != 0 {
		t.Fatalf("expected clean indexed plan, got maxRows=%d fullScans=%v findings=%+v", maxRows, fullScans, findings)
	}
}

func TestEvaluatePostgresExplainJSON_BlocksLargeSeqScan(t *testing.T) {
	raw := `[{"Plan":{"Node Type":"Aggregate","Plan Rows":30,"Plans":[{"Node Type":"Seq Scan","Relation Name":"events","Plan Rows":850000}]}}]`
	_, findings, maxRows, fullScans := EvaluatePostgresExplainJSON("events_daily", raw)
	if maxRows != 850_000 || len(fullScans) != 1 || fullScans[0] != "events" {
		t.Fatalf("unexpected pg summary: maxRows=%d fullScans=%v", maxRows, fullScans)
	}
	if len(findings) == 0 || findings[0].Severity != "block" {
		t.Fatalf("expected block finding for 850k Seq Scan, got %+v", findings)
	}
}
