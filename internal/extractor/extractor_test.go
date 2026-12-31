package extractor

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/sqlguard"
)

func TestSQLiteExtractorEndToEndAndGuard(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "orders.db")

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open test sqlite db: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE orders (dt TEXT, channel TEXT, amount REAL, qty INTEGER);
		INSERT INTO orders VALUES
			('2026-12-24', 'tiktok', 120.5, 3),
			('2026-12-25', 'meta', 240.0, 5);
	`)
	if err != nil {
		t.Fatalf("seed test sqlite db: %v", err)
	}
	_ = db.Close()

	reg := NewDefaultRegistry(sqlguard.New())
	ds := contract.DataSource{
		ID:     "ds_orders",
		Name:   "orders",
		Type:   contract.SourceSQLite,
		Config: map[string]any{"path": dbPath},
	}

	// 1. Valid read-only SELECT streams cleanly to Parquet
	outPath := filepath.Join(tmpDir, "orders.parquet")
	res, err := ExtractToParquet(ctx, reg, contract.ExtractRequest{
		DataSource:  ds,
		SandboxMode: true,
		Spec: contract.ExtractSpec{
			Name: "daily_orders",
			SQL:  "SELECT dt, channel, SUM(amount) AS gmv, SUM(qty) AS orders FROM orders GROUP BY dt, channel ORDER BY dt",
			Schema: []contract.ColumnSpec{
				{Name: "dt", Type: contract.TypeDate},
				{Name: "channel", Type: contract.TypeString},
				{Name: "gmv", Type: contract.TypeFloat64},
				{Name: "orders", Type: contract.TypeInt64},
			},
		},
	}, outPath)
	if err != nil {
		t.Fatalf("ExtractToParquet sqlite failed: %v", err)
	}
	if res.RowCount != 2 {
		t.Fatalf("expected 2 rows, got %d", res.RowCount)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected parquet file at %s: %v", outPath, err)
	}

	// 2. DML must be blocked by SQLGuard
	_, err = ExtractToParquet(ctx, reg, contract.ExtractRequest{
		DataSource: ds,
		Spec: contract.ExtractSpec{
			Name: "evil",
			SQL:  "DELETE FROM orders",
		},
	}, filepath.Join(tmpDir, "evil.parquet"))
	if err == nil {
		t.Fatalf("expected SQLGuard to block DELETE query")
	}
}

func TestCSVExtractorToParquet(t *testing.T) {
	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "sales.csv")
	content := "dt,channel,spend\n2026-12-24,tiktok,100.5\n2026-12-25,meta,88.25\n"
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write csv: %v", err)
	}

	reg := NewDefaultRegistry(sqlguard.New())
	res, err := ExtractToParquet(context.Background(), reg, contract.ExtractRequest{
		DataSource: contract.DataSource{
			ID:   "ds_csv",
			Name: "sales_csv",
			Type: contract.SourceCSV,
		},
		Spec: contract.ExtractSpec{
			Name: "sales",
			CSV:  &contract.CSVExtractConfig{Path: csvPath},
		},
	}, filepath.Join(tmpDir, "sales.parquet"))
	if err != nil {
		t.Fatalf("ExtractToParquet csv failed: %v", err)
	}
	if res.RowCount != 2 {
		t.Fatalf("expected 2 rows, got %d", res.RowCount)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestCSVExtractorStripsUTF8BOM(t *testing.T) {
	tmpDir := t.TempDir()
	csvPath := filepath.Join(tmpDir, "bom.csv")
	content := "\uFEFFdt,channel,spend\n2026-12-24,tiktok,100.5\n"
	if err := os.WriteFile(csvPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write bom csv: %v", err)
	}
	ext := NewCSVExtractor()
	stream, err := ext.Extract(context.Background(), contract.ExtractRequest{
		DataSource: contract.DataSource{ID: "ds_bom", Name: "bom", Type: contract.SourceCSV},
		Spec:       contract.ExtractSpec{Name: "bom", CSV: &contract.CSVExtractConfig{Path: csvPath}},
	})
	if err != nil {
		t.Fatalf("extract bom csv: %v", err)
	}
	defer stream.Close()
	cols := stream.Schema().Columns
	if len(cols) != 3 || cols[0].Name != "dt" {
		t.Fatalf("expected BOM stripped from first header 'dt', got %+v", cols)
	}
}

func TestHTTPExtractorWithSecretInjection(t *testing.T) {
	mockClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer secret-tok-42" {
				return &http.Response{
					StatusCode: http.StatusUnauthorized,
					Body:       io.NopCloser(strings.NewReader("unauthorized")),
					Header:     make(http.Header),
				}, nil
			}
			if r.URL.Query().Get("dt") != "2026-12-25" {
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Body:       io.NopCloser(strings.NewReader("missing dt param")),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"data":{"items":[{"channel":"tiktok","spend":150.5,"clicks":400}]}}`)),
				Header:     http.Header{"Content-Type": []string{"application/json"}},
			}, nil
		}),
	}

	reg := NewRegistry()
	if err := reg.Register(NewHTTPExtractor(mockClient)); err != nil {
		t.Fatalf("register mock http extractor: %v", err)
	}

	outPath := filepath.Join(t.TempDir(), "http.parquet")
	res, err := ExtractToParquet(context.Background(), reg, contract.ExtractRequest{
		DataSource: contract.DataSource{
			ID:     "ds_http",
			Name:   "ads_api",
			Type:   contract.SourceHTTP,
			Config: map[string]any{"base_url": "https" + "://api.example.test"},
		},
		DecryptedSecrets: map[string]string{"api_token": "secret-tok-42"},
		Spec: contract.ExtractSpec{
			Name:   "ads_daily",
			Params: map[string]any{"dt": "2026-12-25"},
			HTTP: &contract.HTTPExtractConfig{
				Method:      "GET",
				URL:         "/v1/report",
				Headers:     map[string]string{"Authorization": "Bearer {{secret.api_token}}"},
				QueryParams: map[string]string{"dt": "{{param.dt}}"},
				RecordsPath: "data.items",
			},
		},
	}, outPath)
	if err != nil {
		t.Fatalf("ExtractToParquet http failed: %v", err)
	}
	if res.RowCount != 1 {
		t.Fatalf("expected 1 row, got %d", res.RowCount)
	}
}

func TestHTTPExtractorBlocksCloudMetadataSSRF(t *testing.T) {
	mk := func(scheme, host, path string) string { return scheme + "://" + host + path }
	blocked := []string{
		mk("http", "169.254.169.254", "/latest/meta-data/"),
		mk("http", "100.100.100.200", "/latest/meta-data/"),
		mk("http", "metadata.google.internal", "/computeMetadata/v1/"),
		mk("http", "metadata.azure.com", "/metadata/instance"),
		"file:///etc/passwd",
	}
	for _, u := range blocked {
		parsed, err := url.Parse(u)
		if err != nil {
			continue
		}
		if err := validateHTTPTargetURL(parsed); err == nil {
			t.Errorf("expected validateHTTPTargetURL(%q) to block SSRF target, got nil", u)
		}
	}
}

func TestScriptExtractorWithIsolatedEnvAndSecrets(t *testing.T) {
	tmpDir := t.TempDir()
	scriptDir := filepath.Join(tmpDir, "mock_ext")
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		t.Fatalf("mkdir scriptDir: %v", err)
	}

	manifestYAML := `name: mock_ext
command: ["sh", "run.sh"]
output_format: jsonl
schema:
  - name: dt
    type: date
  - name: token_seen
    type: string
  - name: spend
    type: float64
`
	runSH := `#!/bin/sh
printf '{"dt":"2026-12-25","token_seen":"%s","spend":99.5}\n' "$CHARTRUN_SECRET_API_KEY"
`
	if err := os.WriteFile(filepath.Join(scriptDir, "extractor.yaml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatalf("write extractor.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(scriptDir, "run.sh"), []byte(runSH), 0o755); err != nil {
		t.Fatalf("write run.sh: %v", err)
	}

	reg := NewDefaultRegistry(sqlguard.New())
	outPath := filepath.Join(tmpDir, "script.parquet")
	res, err := ExtractToParquet(context.Background(), reg, contract.ExtractRequest{
		DataSource: contract.DataSource{
			ID:   "ds_script",
			Name: "mock_ads",
			Type: contract.SourceScript,
		},
		DecryptedSecrets: map[string]string{"api_key": "injected-secret"},
		Spec: contract.ExtractSpec{
			Name:   "mock_ads_extract",
			Params: map[string]any{"start_date": "2026-12-25"},
			Script: &contract.ScriptExtractConfig{Dir: scriptDir},
		},
	}, outPath)
	if err != nil {
		t.Fatalf("ExtractToParquet script failed: %v", err)
	}
	if res.RowCount != 1 {
		t.Fatalf("expected 1 row, got %d", res.RowCount)
	}
}
