package parquetio

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"

	"github.com/pandanrain/chartrun/internal/contract"
)

type sliceStream struct {
	schema contract.Schema
	rows   []contract.Record
	idx    int
}

func (s *sliceStream) Schema() contract.Schema { return s.schema }
func (s *sliceStream) Next() bool {
	if s.idx >= len(s.rows) {
		return false
	}
	s.idx++
	return true
}
func (s *sliceStream) Record() contract.Record { return s.rows[s.idx-1] }
func (s *sliceStream) Err() error              { return nil }
func (s *sliceStream) Close() error            { return nil }

func TestWriteStreamToFileAllSixTypesAndRowGroups(t *testing.T) {
	schema := contract.Schema{
		Columns: []contract.ColumnSpec{
			{Name: "dt", Type: contract.TypeDate},
			{Name: "channel", Type: contract.TypeString},
			{Name: "orders", Type: contract.TypeInt64},
			{Name: "gmv", Type: contract.TypeFloat64},
			{Name: "is_paid", Type: contract.TypeBool},
			{Name: "synced_at", Type: contract.TypeTimestamp},
		},
	}

	ts := time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC)
	rows := []contract.Record{
		{"2026-12-24", "tiktok", int64(42), 1299.5, true, ts},
		{"2026-12-25", nil, "18", "450.25", "false", "2026-12-25T11:00:00Z"},
		{"2026-12-25", "meta", int64(99), 3100.0, true, ts},
	}

	outPath := filepath.Join(t.TempDir(), "metrics.parquet")
	stats, err := WriteStreamToFile(context.Background(), outPath, &sliceStream{
		schema: schema,
		rows:   rows,
	}, 100, 2) // rowGroupSize = 2 so 3 rows produce 2 row groups
	if err != nil {
		t.Fatalf("WriteStreamToFile failed: %v", err)
	}
	if stats.RowCount != 3 {
		t.Fatalf("expected 3 rows, got %d", stats.RowCount)
	}
	if stats.Truncated {
		t.Fatalf("expected Truncated=false")
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open parquet file: %v", err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		t.Fatalf("stat parquet file: %v", err)
	}
	pf, err := parquet.OpenFile(f, fi.Size())
	if err != nil {
		t.Fatalf("parquet.OpenFile failed: %v", err)
	}
	if pf.NumRows() != 3 {
		t.Fatalf("expected parquet NumRows=3, got %d", pf.NumRows())
	}
	if len(pf.RowGroups()) != 2 {
		t.Fatalf("expected 2 row groups (size=2 for 3 rows), got %d", len(pf.RowGroups()))
	}
}

func TestWriteStreamToFileEnforcesMaxRows(t *testing.T) {
	schema := contract.Schema{
		Columns: []contract.ColumnSpec{
			{Name: "id", Type: contract.TypeInt64},
		},
	}
	var rows []contract.Record
	for i := 0; i < 10; i++ {
		rows = append(rows, contract.Record{int64(i)})
	}

	outPath := filepath.Join(t.TempDir(), "capped.parquet")
	stats, err := WriteStreamToFile(context.Background(), outPath, &sliceStream{
		schema: schema,
		rows:   rows,
	}, 4, 10000)
	if err != nil {
		t.Fatalf("WriteStreamToFile failed: %v", err)
	}
	if stats.RowCount != 4 || !stats.Truncated {
		t.Fatalf("expected RowCount=4 Truncated=true, got %+v", stats)
	}
}
