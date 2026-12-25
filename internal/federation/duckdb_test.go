package federation

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/parquetio"
)

type testStream struct {
	schema contract.Schema
	rows   []contract.Record
	idx    int
}

func (s *testStream) Schema() contract.Schema { return s.schema }
func (s *testStream) Next() bool {
	if s.idx >= len(s.rows) {
		return false
	}
	s.idx++
	return true
}
func (s *testStream) Record() contract.Record { return s.rows[s.idx-1] }
func (s *testStream) Err() error              { return nil }
func (s *testStream) Close() error            { return nil }

func TestDuckDBEngineFederatedJoinOperatorsAndAssertions(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	ordersPath := filepath.Join(tmpDir, "orders.parquet")
	_, err := parquetio.WriteStreamToFile(ctx, ordersPath, &testStream{
		schema: contract.Schema{
			Columns: []contract.ColumnSpec{
				{Name: "dt", Type: contract.TypeDate},
				{Name: "channel", Type: contract.TypeString},
				{Name: "gmv", Type: contract.TypeFloat64},
			},
		},
		rows: []contract.Record{
			{"2026-12-23", "tiktok", 500.0},
			{"2026-12-25", "tiktok", 700.0},
			{"2026-12-25", "meta", 300.0},
		},
	}, 100, 10000)
	if err != nil {
		t.Fatalf("write orders parquet: %v", err)
	}

	adsPath := filepath.Join(tmpDir, "ads.parquet")
	_, err = parquetio.WriteStreamToFile(ctx, adsPath, &testStream{
		schema: contract.Schema{
			Columns: []contract.ColumnSpec{
				{Name: "dt", Type: contract.TypeDate},
				{Name: "raw_channel", Type: contract.TypeString},
				{Name: "spend_usd", Type: contract.TypeFloat64},
			},
		},
		rows: []contract.Record{
			{"2026-12-23", "tiktok_ads", 100.0},
			{"2026-12-25", "tiktok_ads", 140.0},
			{"2026-12-25", "fb_ads", 100.0},
		},
	}, 100, 10000)
	if err != nil {
		t.Fatalf("write ads parquet: %v", err)
	}

	eng := NewDuckDBEngine()
	outParquet := filepath.Join(tmpDir, "roi.parquet")
	out, err := eng.Run(ctx, RunRequest{
		Tables: map[string][]string{
			"orders": {ordersPath},
			"ads":    {adsPath},
		},
		BaseSQL: `
			SELECT
				COALESCE(o.dt, a.dt) AS dt,
				COALESCE(a.raw_channel, o.channel) AS channel,
				o.gmv,
				a.spend_usd
			FROM orders o
			FULL OUTER JOIN ads a
				ON o.dt = a.dt
				AND o.channel = CASE a.raw_channel WHEN 'tiktok_ads' THEN 'tiktok' WHEN 'fb_ads' THEN 'meta' ELSE a.raw_channel END
		`,
		Operators: []contract.OperatorSpec{
			{
				Type: contract.OpMapValues,
				Params: map[string]any{
					"column":  "channel",
					"mapping": map[string]string{"tiktok_ads": "tiktok", "fb_ads": "meta"},
				},
			},
			{
				Type: contract.OpNormalizeNulls,
				Params: map[string]any{
					"defaults": map[string]any{"gmv": 0.0, "spend_usd": 0.0},
				},
			},
			{
				Type: contract.OpFillDateGaps,
				Params: map[string]any{
					"date_column": "dt",
					"start_date":  "2026-12-23",
					"end_date":    "2026-12-25",
					"group_by":    []string{"channel"},
					"zero_fill":   []string{"gmv", "spend_usd"},
				},
			},
			{
				Type: contract.OpDeriveColumns,
				Params: map[string]any{
					"columns": map[string]string{
						"roi": "ROUND(gmv / NULLIF(spend_usd, 0), 2)",
					},
				},
			},
		},
		Assertions: []contract.AssertionSpec{
			{Name: "not_empty", Type: "not_empty", Severity: contract.SeverityError},
			{Name: "unique_dt_channel", Type: "unique_key", Columns: []string{"dt", "channel"}, Severity: contract.SeverityError},
			{Name: "non_negative_gmv", Type: "sql_expr", Expr: "gmv >= 0", Severity: contract.SeverityError},
		},
		OutputPath:   outParquet,
		PreviewLimit: 20,
	})
	if err != nil {
		t.Fatalf("DuckDBEngine.Run failed: %v", err)
	}
	// 3 days x 2 channels = 6 rows after fill_date_gaps
	if out.RowCount != 6 {
		t.Fatalf("expected 6 rows after fill_date_gaps, got %d", out.RowCount)
	}
	if len(out.Assertions) != 3 {
		t.Fatalf("expected 3 assertion results, got %d", len(out.Assertions))
	}
}
