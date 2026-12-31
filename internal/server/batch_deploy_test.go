package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/pandanrain/chartrun/internal/contract"
	"github.com/pandanrain/chartrun/internal/workspace"
)

func seedSecondPipeline(t *testing.T, wsDir, id string) {
	t.Helper()
	pipeDir := filepath.Join(workspace.ProjectDir(wsDir, contract.DefaultProjectID), "pipelines", id)
	if err := os.MkdirAll(pipeDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", id, err)
	}
	manifestYAML := `name: ` + id + `
title_zh: 渠道订单统计
description: Orders by channel
extracts:
  - name: raw_orders
    source_ref: biz_sqlite
    sql: "SELECT channel, SUM(orders_cnt) AS orders_cnt FROM orders GROUP BY channel ORDER BY channel"
transform:
  sql: "SELECT channel, orders_cnt FROM raw_orders ORDER BY channel"
`
	chartJSON := `{"type":"bar","title_zh":"渠道订单统计","xAxis":"channel","series":[{"field":"orders_cnt"}]}`
	if err := os.WriteFile(filepath.Join(pipeDir, "manifest.yaml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatalf("write manifest.yaml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pipeDir, "chart.json"), []byte(chartJSON), 0o644); err != nil {
		t.Fatalf("write chart.json: %v", err)
	}
}

func TestBatchAndReportWorkspaceDeploy(t *testing.T) {
	h := newE2EHarness(t)

	setupRec := h.do("POST", "/api/v1/auth/setup", map[string]string{"password": "AdminPass123!"}, nil, nil)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	adminCookie := extractSessionCookie(t, setupRec)

	// Register datasource so performance audit passes
	dsRec := h.do("POST", "/api/v1/datasources", map[string]any{
		"name":   "biz_sqlite",
		"type":   "sqlite",
		"config": map[string]any{"path": h.bizDBPath},
	}, adminCookie, nil)
	if dsRec.Code != http.StatusCreated {
		t.Fatalf("create datasource failed: %d %s", dsRec.Code, dsRec.Body.String())
	}

	seedSecondPipeline(t, h.wsDir, "channel_orders")

	// 1. Empty payload -> 400
	if rec := h.do("POST", "/api/v1/pipelines/deploy-batch", map[string]any{}, adminCookie, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty batch deploy, got %d", rec.Code)
	}

	// 2. Non-existent report -> 404
	if rec := h.do("POST", "/api/v1/pipelines/deploy-batch", map[string]any{"report_name": "missing_report"}, adminCookie, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing report, got %d", rec.Code)
	}

	// 3. Draft batch deploy without Pro -> 402
	if rec := h.do("POST", "/api/v1/pipelines/deploy-batch", map[string]any{
		"pipeline_ids": []string{"daily_rev"},
		"draft":        true,
	}, adminCookie, nil); rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for unlicensed draft batch deploy, got %d", rec.Code)
	}

	// 4. Create a multi-chart report referencing both pipelines (plus duplicate panel ID to test dedup)
	repRec := h.do("POST", "/api/v1/reports", map[string]any{
		"name":  "recharge_overview",
		"title": "营收与订单总览",
		"panels": []map[string]any{
			{"pipeline_id": "daily_rev", "col_span": 6},
			{"pipeline_id": "channel_orders", "col_span": 6},
			{"pipeline_id": "daily_rev", "col_span": 12},
		},
	}, adminCookie, nil)
	if repRec.Code != http.StatusCreated {
		t.Fatalf("create report failed: %d %s", repRec.Code, repRec.Body.String())
	}

	// 5. Deploy by report_name -> deploys both unique pipelines
	batchRec := h.do("POST", "/api/v1/pipelines/deploy-batch", map[string]any{
		"report_name": "recharge_overview",
	}, adminCookie, nil)
	if batchRec.Code != http.StatusOK {
		t.Fatalf("report batch deploy failed: %d %s", batchRec.Code, batchRec.Body.String())
	}
	res := decodeJSON(t, batchRec)
	if int(res["total"].(float64)) != 2 || int(res["deployed"].(float64)) != 2 || int(res["skipped"].(float64)) != 0 || int(res["failed"].(float64)) != 0 {
		t.Fatalf("unexpected first report batch deploy result: %v", res)
	}

	// 6. Repeat deploy by report_name -> skips both (unchanged checksum)
	repeatRec := h.do("POST", "/api/v1/pipelines/deploy-batch", map[string]any{
		"report_name": "recharge_overview",
	}, adminCookie, nil)
	if repeatRec.Code != http.StatusOK {
		t.Fatalf("repeat batch deploy failed: %d %s", repeatRec.Code, repeatRec.Body.String())
	}
	repeatRes := decodeJSON(t, repeatRec)
	if int(repeatRes["deployed"].(float64)) != 0 || int(repeatRes["skipped"].(float64)) != 2 || int(repeatRes["failed"].(float64)) != 0 {
		t.Fatalf("expected 2 skipped on unchanged repeat deploy, got %v", repeatRes)
	}

	// 7. Partial failure in pipeline_ids mode: missing pipeline fails without aborting valid ones
	mixedRec := h.do("POST", "/api/v1/pipelines/deploy-batch", map[string]any{
		"pipeline_ids": []string{"daily_rev", "nonexistent_chart"},
	}, adminCookie, nil)
	if mixedRec.Code != http.StatusOK {
		t.Fatalf("mixed batch deploy failed: %d %s", mixedRec.Code, mixedRec.Body.String())
	}
	mixedRes := decodeJSON(t, mixedRec)
	if int(mixedRes["skipped"].(float64)) != 1 || int(mixedRes["failed"].(float64)) != 1 {
		t.Fatalf("expected 1 skipped + 1 failed, got %v", mixedRes)
	}
}
