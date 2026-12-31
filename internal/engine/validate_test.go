package engine

import (
	"testing"

	"github.com/pandanrain/chartrun/internal/contract"
)

func TestValidatePipelineBundle(t *testing.T) {
	good := PipelineBundle{
		Manifest: contract.PipelineManifest{
			Name: "daily_active",
			Extracts: []contract.ExtractSpec{
				{
					Name:      "users",
					SourceRef: "gochat",
					SQL:       "SELECT dt, COUNT(*) AS cnt FROM users WHERE dt >= '{{param.start_date}}' GROUP BY dt",
				},
			},
			Transform: contract.TransformSpec{
				SQL: "SELECT dt, cnt FROM users ORDER BY dt",
			},
			Assertions: []contract.AssertionSpec{
				{Name: "non_negative", Type: "sql_expr", Expr: "cnt >= 0"},
			},
		},
	}
	if err := ValidatePipelineBundle(good); err != nil {
		t.Fatalf("expected valid bundle, got %v", err)
	}

	// Reject write SQL in extract
	badExtract := good
	badExtract.Manifest.Extracts = []contract.ExtractSpec{
		{Name: "users", SourceRef: "gochat", SQL: "DELETE FROM users"},
	}
	if err := ValidatePipelineBundle(badExtract); err == nil {
		t.Fatalf("expected DML extract to be rejected")
	}

	// Reject DuckDB file read in transform.sql
	badTransform := good
	badTransform.Manifest.Transform.SQL = "SELECT * FROM read_csv_auto('/etc/passwd')"
	if err := ValidatePipelineBundle(badTransform); err == nil {
		t.Fatalf("expected DuckDB read_csv_auto in transform.sql to be rejected")
	}

	// Reject dangerous sql_expr assertion
	badAssert := good
	badAssert.Manifest.Assertions = []contract.AssertionSpec{
		{Name: "evil", Type: "sql_expr", Expr: "1=1; DROP TABLE _chartrun_result"},
	}
	if err := ValidatePipelineBundle(badAssert); err == nil {
		t.Fatalf("expected dangerous sql_expr assertion to be rejected")
	}
}
