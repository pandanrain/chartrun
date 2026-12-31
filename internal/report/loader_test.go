package report

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceReportCRUD(t *testing.T) {
	ws := t.TempDir()

	// Empty workspace returns nil without error
	empty, err := LoadWorkspaceReports(ws)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty reports on fresh workspace, got %v err=%v", empty, err)
	}
	if _, err := LoadWorkspaceReports("   "); err != nil {
		t.Fatalf("empty path should not error: %v", err)
	}

	// Validation errors
	if err := SaveWorkspaceReport("", ReportSpec{Name: "x"}); err == nil {
		t.Fatal("expected error for empty workspaceDir")
	}
	if err := SaveWorkspaceReport(ws, ReportSpec{}); err == nil {
		t.Fatal("expected error for empty report name")
	}
	if err := DeleteWorkspaceReport("", "x"); err == nil {
		t.Fatal("expected error for empty workspaceDir on delete")
	}

	spec := ReportSpec{
		Name:     "daily_exec",
		Title:    "Daily Executive Brief",
		Schedule: "0 9 * * *",
		Enabled:  true,
		Panels: []PanelSpec{
			{PipelineID: "daily_roi", Title: "ROI", ColSpan: 6},
			{PipelineID: "daily_dau", Title: "DAU", ColSpan: 6},
		},
		Notify: []NotifyTarget{
			{Type: "webhook", AttachPNG: true},
		},
	}
	if err := SaveWorkspaceReport(ws, spec); err != nil {
		t.Fatalf("SaveWorkspaceReport failed: %v", err)
	}

	// Also drop a .yml file without explicit Name + a malformed yaml + a subdir to verify resilience
	reportsDir := filepath.Join(ws, "reports")
	if err := os.WriteFile(filepath.Join(reportsDir, "implicit_name.yml"), []byte("title: Implicit\nenabled: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reportsDir, "broken.yaml"), []byte(":::not valid yaml::: ["), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(reportsDir, "nested"), 0o755)

	loaded, err := LoadWorkspaceReports(ws)
	if err != nil {
		t.Fatalf("LoadWorkspaceReports failed: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("expected 2 valid reports, got %d: %+v", len(loaded), loaded)
	}

	byName := map[string]ReportSpec{}
	for _, r := range loaded {
		byName[r.Name] = r
	}
	if byName["daily_exec"].Title != "Daily Executive Brief" || len(byName["daily_exec"].Panels) != 2 {
		t.Fatalf("unexpected daily_exec spec: %+v", byName["daily_exec"])
	}
	if byName["implicit_name"].Title != "Implicit" {
		t.Fatalf("expected filename fallback name 'implicit_name', got %+v", byName)
	}

	// Delete both .yaml and .yml
	if err := DeleteWorkspaceReport(ws, "daily_exec"); err != nil {
		t.Fatalf("DeleteWorkspaceReport daily_exec failed: %v", err)
	}
	if err := DeleteWorkspaceReport(ws, "implicit_name"); err != nil {
		t.Fatalf("DeleteWorkspaceReport implicit_name failed: %v", err)
	}
	if err := DeleteWorkspaceReport(ws, "missing_report"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestWaitReadinessErrorsAndCancel(t *testing.T) {
	// Timeout when probe keeps returning false
	err := WaitReadiness(context.Background(), func(ctx context.Context) (bool, error) {
		return false, nil
	}, 1, 5*time.Millisecond)
	if err == nil {
		t.Fatal("expected timeout error")
	}

	// Propagates probe error after retries
	sentinel := errors.New("db down")
	err = WaitReadiness(context.Background(), func(ctx context.Context) (bool, error) {
		return false, sentinel
	}, 1, 5*time.Millisecond)
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected wrapped sentinel error, got %v", err)
	}

	// Context cancellation aborts backoff wait immediately
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	err = WaitReadiness(ctx, func(ctx context.Context) (bool, error) {
		return false, nil
	}, 5, 5*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
