package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/chartrun/internal/contract"
)

func TestSQLiteStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "chartrun.db")

	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open sqlite store failed: %v", err)
	}
	defer store.Close()

	// 1. DataSource CRUD
	ds := contract.DataSource{
		ID:               "ds_1",
		Name:             "orders_sqlite",
		Type:             contract.SourceSQLite,
		Config:           map[string]any{"path": "/tmp/orders.db"},
		EncryptedSecrets: "v1:encrypted",
		SecretKeys:       []string{"password"},
		MaxConcurrency:   4,
		QPSLimit:         20,
		Enabled:          true,
	}
	if err := store.DataSources().Create(ctx, ds); err != nil {
		t.Fatalf("Create datasource failed: %v", err)
	}
	gotDS, err := store.DataSources().GetByName(ctx, "orders_sqlite")
	if err != nil {
		t.Fatalf("GetByName failed: %v", err)
	}
	if gotDS.ID != "ds_1" || gotDS.EncryptedSecrets != "v1:encrypted" {
		t.Fatalf("unexpected datasource: %+v", gotDS)
	}

	// 2. Pipeline immutable versioning & rollback
	if err := store.Pipelines().SaveVersion(ctx, contract.PipelineVersion{
		ID: "pv_1", PipelineID: "daily_roi", Version: 1, Status: "active", ManifestYAML: "v1", Checksum: "c1",
	}); err != nil {
		t.Fatalf("SaveVersion v1 failed: %v", err)
	}
	if err := store.Pipelines().SaveVersion(ctx, contract.PipelineVersion{
		ID: "pv_2", PipelineID: "daily_roi", Version: 2, Status: "draft", ManifestYAML: "v2", Checksum: "c2",
	}); err != nil {
		t.Fatalf("SaveVersion v2 failed: %v", err)
	}
	if err := store.Pipelines().SetActiveVersion(ctx, "daily_roi", 2); err != nil {
		t.Fatalf("SetActiveVersion v2 failed: %v", err)
	}
	active, err := store.Pipelines().GetActiveVersion(ctx, "daily_roi")
	if err != nil || active.Version != 2 {
		t.Fatalf("expected active v2, got %+v (err=%v)", active, err)
	}

	// 3. Run history
	now := time.Now().UTC()
	if err := store.Runs().Create(ctx, contract.RunRecord{
		ID: "run_1", PipelineID: "daily_roi", Version: 2, Trigger: "manual", Status: contract.RunRunning, ParamsJSON: "{}", StartedAt: now,
	}); err != nil {
		t.Fatalf("Create run failed: %v", err)
	}
	fin := now.Add(150 * time.Millisecond)
	if err := store.Runs().Update(ctx, contract.RunRecord{
		ID: "run_1", Status: contract.RunSucceeded, RowCount: 42, DurationMs: 150, FinishedAt: &fin,
	}); err != nil {
		t.Fatalf("Update run failed: %v", err)
	}
	runs, err := store.Runs().ListByPipeline(ctx, "daily_roi", 10)
	if err != nil || len(runs) != 1 || runs[0].RowCount != 42 {
		t.Fatalf("unexpected runs: %+v (err=%v)", runs, err)
	}

	// 4. MCP Tokens
	if err := store.MCPTokens().Create(ctx, contract.MCPToken{
		ID: "tok_1", Name: "local-dev", TokenHash: "sha256:abc", Scope: "readonly", ExpiresAt: now.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("Create token failed: %v", err)
	}
	if err := store.MCPTokens().Revoke(ctx, "tok_1"); err != nil {
		t.Fatalf("Revoke token failed: %v", err)
	}
	tok, err := store.MCPTokens().GetByHash(ctx, "sha256:abc")
	if err != nil || tok.RevokedAt == nil {
		t.Fatalf("expected revoked token, got %+v (err=%v)", tok, err)
	}
}
