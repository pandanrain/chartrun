package engine

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

func TestAuditPipeline_BlocksUnsafeSQL(t *testing.T) {
	eng := New(extractor.NewDefaultRegistry(sqlguard.New()), nil, nil)
	report := eng.AuditPipeline(context.Background(), contract.PipelineRunRequest{
		Manifest: contract.PipelineManifest{
			Name: "bad_pipeline",
			Extracts: []contract.ExtractSpec{
				{Name: "evil", SourceRef: "db", SQL: "DELETE FROM users"},
			},
		},
	})
	if !report.Blocked || report.Passed {
		t.Fatalf("expected unsafe SQL to be blocked, got %+v", report)
	}
}

func TestAuditPipeline_RunsStaticAndSQLiteExplain(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	_, err = db.Exec(`CREATE TABLE orders (id INTEGER PRIMARY KEY, dt TEXT, amount REAL); INSERT INTO orders VALUES (1, '2026-12-01', 99.5);`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}
	_ = db.Close()

	eng := New(extractor.NewDefaultRegistry(sqlguard.New()), nil, nil)
	report := eng.AuditPipeline(context.Background(), contract.PipelineRunRequest{
		Manifest: contract.PipelineManifest{
			Name: "orders_report",
			Extracts: []contract.ExtractSpec{
				{
					Name:      "orders",
					SourceRef: "app_db",
					SQL:       "SELECT * FROM orders WHERE DATE(dt) >= '{{param.start_date}}'",
				},
			},
		},
		DataSources: map[string]contract.DataSource{
			"app_db": {
				ID:      "ds1",
				Name:    "app_db",
				Type:    contract.SourceSQLite,
				Config:  map[string]any{"path": dbPath},
				Enabled: true,
			},
		},
	})

	if report.Blocked {
		t.Fatalf("expected warnings only (not blocked), got %+v", report)
	}
	if report.WarnCount < 2 {
		t.Fatalf("expected at least 2 warnings (SELECT_STAR + FUNC_ON_FILTER_COLUMN), got %+v", report.Findings)
	}
	if len(report.ExplainPlans) != 1 {
		t.Fatalf("expected 1 explain plan, got %d", len(report.ExplainPlans))
	}
}

func TestAuditRunDurations_FlagsSlowExtract(t *testing.T) {
	findings := AuditRunDurations(contract.PipelineRunResult{
		Extracts: []contract.ExtractResult{
			{Name: "fast", Duration: 200 * time.Millisecond},
			{Name: "slow", Duration: 7 * time.Second},
		},
	}, true)
	if len(findings) != 1 || findings[0].Rule != "SLOW_EXTRACT" || findings[0].Extract != "slow" {
		t.Fatalf("expected SLOW_EXTRACT for 'slow', got %+v", findings)
	}
}
