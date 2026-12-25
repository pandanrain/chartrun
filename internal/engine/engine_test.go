package engine

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandanrain/chartrun/internal/cache"
	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/extractor"
	"github.com/pandanrain/chartrun/internal/federation"
)

type countingExtractor struct {
	calls atomic.Int32
}

func (c *countingExtractor) Type() contract.SourceType { return contract.SourceCSV }
func (c *countingExtractor) Extract(_ context.Context, req contract.ExtractRequest) (contract.RecordStream, error) {
	c.calls.Add(1)
	time.Sleep(20 * time.Millisecond)
	return extractor.NewCSVExtractor().Extract(context.Background(), req)
}

type mockFederation struct {
	lastReq federation.RunRequest
}

func (m *mockFederation) Run(_ context.Context, req federation.RunRequest) (federation.RunOutput, error) {
	m.lastReq = req
	return federation.RunOutput{
		OutputPath: req.OutputPath,
		Columns:    []string{"dt", "channel", "gmv"},
		RowCount:   2,
	}, nil
}

func (m *mockFederation) SplitParquetByDate(_ context.Context, src string, _ string, _ string) ([]string, error) {
	return []string{src}, nil
}

func (m *mockFederation) ReadParquetPreview(_ context.Context, _ string, _ int) ([]string, []map[string]any, int64, error) {
	return []string{"dt", "channel", "gmv"}, nil, 0, nil
}

func TestEngineConcurrentFanOutAndSingleflight(t *testing.T) {
	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "orders.csv")
	if err := os.WriteFile(csvPath, []byte("dt,channel,gmv\n2026-12-24,tiktok,100\n2026-12-25,meta,200\n"), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	ce := &countingExtractor{}
	reg := extractor.NewRegistry()
	_ = reg.Register(ce)

	fed := &mockFederation{}
	eng := New(reg, cache.NewPartitionCache(filepath.Join(tmpDir, "cache")), fed)

	// Two extracts sharing the exact same (source_ref, csv config, params) should deduplicate via singleflight.
	res, err := eng.RunPipeline(context.Background(), contract.PipelineRunRequest{
		Manifest: contract.PipelineManifest{
			Name: "dup_test",
			Extracts: []contract.ExtractSpec{
				{Name: "orders_a", SourceRef: "orders_csv", CSV: &contract.CSVExtractConfig{Path: csvPath}},
				{Name: "orders_b", SourceRef: "orders_csv", CSV: &contract.CSVExtractConfig{Path: csvPath}},
			},
			Transform: contract.TransformSpec{
				SQL: "SELECT * FROM orders_a",
			},
		},
		DataSources: map[string]contract.DataSource{
			"orders_csv": {ID: "ds1", Name: "orders_csv", Type: contract.SourceCSV, MaxConcurrency: 4},
		},
	})
	if err != nil {
		t.Fatalf("RunPipeline failed: %v", err)
	}
	if res.RowCount != 2 {
		t.Fatalf("expected RowCount=2, got %d", res.RowCount)
	}
	if got := ce.calls.Load(); got != 1 {
		t.Fatalf("expected singleflight to deduplicate identical concurrent extracts to 1 call, got %d", got)
	}
	if len(fed.lastReq.Tables["orders_a"]) != 1 || len(fed.lastReq.Tables["orders_b"]) != 1 {
		t.Fatalf("expected both virtual tables populated in federation request: %+v", fed.lastReq.Tables)
	}
}
