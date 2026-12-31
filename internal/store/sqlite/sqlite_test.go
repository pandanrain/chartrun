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

	// 0. Projects (default seeded + second independent business project)
	projects, err := store.Projects().List(ctx)
	if err != nil || len(projects) != 1 || projects[0].ID != contract.DefaultProjectID {
		t.Fatalf("expected seeded default project, got %+v (err=%v)", projects, err)
	}
	if err := store.Projects().Create(ctx, contract.Project{ID: "biz_b", Name: "Business B"}); err != nil {
		t.Fatalf("Create project biz_b failed: %v", err)
	}

	// 1. DataSource CRUD + cross-project isolation (same datasource name allowed in separate projects)
	dsA := contract.DataSource{
		ID:               "ds_1",
		ProjectID:        contract.DefaultProjectID,
		Name:             "orders_sqlite",
		Type:             contract.SourceSQLite,
		Config:           map[string]any{"path": "/tmp/orders_a.db"},
		EncryptedSecrets: "v1:encrypted",
		SecretKeys:       []string{"password"},
		MaxConcurrency:   4,
		QPSLimit:         20,
		Enabled:          true,
	}
	dsB := contract.DataSource{
		ID:        "ds_2",
		ProjectID: "biz_b",
		Name:      "orders_sqlite",
		Type:      contract.SourceSQLite,
		Config:    map[string]any{"path": "/tmp/orders_b.db"},
		Enabled:   true,
	}
	if err := store.DataSources().Create(ctx, dsA); err != nil {
		t.Fatalf("Create datasource A failed: %v", err)
	}
	if err := store.DataSources().Create(ctx, dsB); err != nil {
		t.Fatalf("Create datasource B failed: %v", err)
	}
	gotDS, err := store.DataSources().GetByName(ctx, contract.DefaultProjectID, "orders_sqlite")
	if err != nil || gotDS.ID != "ds_1" || gotDS.EncryptedSecrets != "v1:encrypted" {
		t.Fatalf("unexpected datasource A: %+v (err=%v)", gotDS, err)
	}
	gotDSB, err := store.DataSources().GetByName(ctx, "biz_b", "orders_sqlite")
	if err != nil || gotDSB.ID != "ds_2" {
		t.Fatalf("unexpected datasource B: %+v (err=%v)", gotDSB, err)
	}

	// 2. Pipeline immutable versioning & rollback scoped by project
	if err := store.Pipelines().SaveVersion(ctx, contract.PipelineVersion{
		ID: "pv_1", ProjectID: contract.DefaultProjectID, PipelineID: "daily_roi", Version: 1, Status: "active", ManifestYAML: "v1", Checksum: "c1",
	}); err != nil {
		t.Fatalf("SaveVersion v1 failed: %v", err)
	}
	if err := store.Pipelines().SaveVersion(ctx, contract.PipelineVersion{
		ID: "pv_2", ProjectID: contract.DefaultProjectID, PipelineID: "daily_roi", Version: 2, Status: "draft", ManifestYAML: "v2", Checksum: "c2",
	}); err != nil {
		t.Fatalf("SaveVersion v2 failed: %v", err)
	}
	if err := store.Pipelines().SaveVersion(ctx, contract.PipelineVersion{
		ID: "pv_b1", ProjectID: "biz_b", PipelineID: "daily_roi", Version: 1, Status: "active", ManifestYAML: "b_v1", Checksum: "cb1",
	}); err != nil {
		t.Fatalf("SaveVersion biz_b v1 failed: %v", err)
	}
	if err := store.Pipelines().SetActiveVersion(ctx, contract.DefaultProjectID, "daily_roi", 2); err != nil {
		t.Fatalf("SetActiveVersion v2 failed: %v", err)
	}
	active, err := store.Pipelines().GetActiveVersion(ctx, contract.DefaultProjectID, "daily_roi")
	if err != nil || active.Version != 2 {
		t.Fatalf("expected active v2, got %+v (err=%v)", active, err)
	}
	activeB, err := store.Pipelines().GetActiveVersion(ctx, "biz_b", "daily_roi")
	if err != nil || activeB.Version != 1 || activeB.ManifestYAML != "b_v1" {
		t.Fatalf("expected biz_b active v1 untouched, got %+v (err=%v)", activeB, err)
	}

	// 3. Run history scoped by project
	now := time.Now().UTC()
	if err := store.Runs().Create(ctx, contract.RunRecord{
		ID: "run_1", ProjectID: contract.DefaultProjectID, PipelineID: "daily_roi", Version: 2, Trigger: "manual", Status: contract.RunRunning, ParamsJSON: "{}", StartedAt: now,
	}); err != nil {
		t.Fatalf("Create run failed: %v", err)
	}
	fin := now.Add(150 * time.Millisecond)
	if err := store.Runs().Update(ctx, contract.RunRecord{
		ID: "run_1", Status: contract.RunSucceeded, RowCount: 42, DurationMs: 150, FinishedAt: &fin,
	}); err != nil {
		t.Fatalf("Update run failed: %v", err)
	}
	runs, err := store.Runs().ListByPipeline(ctx, contract.DefaultProjectID, "daily_roi", 10)
	if err != nil || len(runs) != 1 || runs[0].RowCount != 42 {
		t.Fatalf("unexpected runs: %+v (err=%v)", runs, err)
	}
	runsB, err := store.Runs().ListByPipeline(ctx, "biz_b", "daily_roi", 10)
	if err != nil || len(runsB) != 0 {
		t.Fatalf("expected 0 runs for biz_b, got %+v (err=%v)", runsB, err)
	}

	// 4. MCP Tokens scoped by project
	if err := store.MCPTokens().Create(ctx, contract.MCPToken{
		ID: "tok_1", ProjectID: "biz_b", Name: "biz-b-dev", TokenHash: "sha256:abc", Scope: "readonly", ExpiresAt: now.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("Create token failed: %v", err)
	}
	if err := store.MCPTokens().Revoke(ctx, "tok_1"); err != nil {
		t.Fatalf("Revoke token failed: %v", err)
	}
	tok, err := store.MCPTokens().GetByHash(ctx, "sha256:abc")
	if err != nil || tok.RevokedAt == nil || tok.ProjectID != "biz_b" {
		t.Fatalf("expected revoked biz_b token, got %+v (err=%v)", tok, err)
	}

	// 5. Cascade-delete project cleans up its scoped rows without touching default project
	if err := store.Projects().Delete(ctx, "biz_b"); err != nil {
		t.Fatalf("Delete project biz_b failed: %v", err)
	}
	if listB, _ := store.DataSources().List(ctx, "biz_b"); len(listB) != 0 {
		t.Fatalf("expected biz_b datasources cascaded, got %+v", listB)
	}
	if listA, _ := store.DataSources().List(ctx, contract.DefaultProjectID); len(listA) != 1 {
		t.Fatalf("expected default datasources untouched, got %+v", listA)
	}
}
