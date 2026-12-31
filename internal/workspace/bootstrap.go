package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultSKILLMD is written to <workspace>/SKILL.md on `chartrun init` so any Coding Agent
// (Claude Code / Cursor / Codex) immediately knows Chartrun's workflow and safety guardrails.
const DefaultSKILLMD = `# Chartrun Coding Agent Skill (SKILL.md)

> Authoritative workflow rules for Codex / Claude Code / Cursor when building deterministic reporting pipelines in a Chartrun workspace.

## 1. Golden Workflow (Always Follow This Order)

1. **Identify the target business project first**: Check if the repository root has a ` + "`.chartrun.yaml`" + ` file declaring ` + "`project: <id>`" + `, or call ` + "`list_projects`" + ` via MCP to discover isolated business projects (defaults to ` + "`default`" + `). Pass ` + "`project: \"<id>\"`" + ` on all MCP tool calls.
2. **Read business source code**: Locate the backend ORM models, enums, status constants, and settlement/attribution code in the repository before writing any SQL.
3. **Read workspace context**: Call ` + "`read_workspace_context`" + ` (with ` + "`project`" + `) to inspect ` + "`context/corrections.md`" + ` and ` + "`context/cross_source_maps.yaml`" + ` for historical data quirks and cross-source dimension aliases invisible in code.
4. **Inspect available datasources**: Call ` + "`list_datasources`" + ` (with ` + "`project`" + `) to see configured ` + "`source_ref`" + ` names and secret key names. Never ask for or embed plaintext passwords/tokens.
5. **Explore with ` + "`query_datasource`" + ` / ` + "`dry_run_extract`" + `**:
   - All MCP queries run in a read-only sandbox with automatic ` + "`LIMIT 100`" + ` and PII redaction.
   - Always push ` + "`WHERE`" + ` date filters and ` + "`GROUP BY`" + ` pre-aggregation down to the source database. Never ` + "`SELECT *`" + ` from raw high-volume fact tables.
6. **Author the pipeline under ` + "`projects/<project_id>/pipelines/<name>/`" + `**:
   - ` + "`manifest.yaml`" + ` (multi-source ` + "`extracts`" + ` + ` + "`transform`" + ` + ` + "`assertions`" + ` + ` + "`chart_file`" + `; set ` + "`title_zh`" + ` / ` + "`title_en`" + ` without repeating the project name prefix; for rolling date windows set relative ` + "`params`" + ` such as ` + "`start_date: \"today-6d\"`" + ` / ` + "`end_date: \"today\"`" + ` — or ` + "`today-1d`" + ` for T-1, ` + "`today-29d`" + ` for 30d — NEVER hardcode static ` + "`YYYY-MM-DD`" + ` dates)
   - ` + "`extract_*.sql`" + ` (parameterized with ` + "`{{param.start_date}}`" + ` / ` + "`{{param.end_date}}`" + `)
   - ` + "`transform.sql`" + ` (DuckDB federated Join over extracted virtual tables)
   - ` + "`chart.json`" + ` (Recharts / Vega-Lite binding; set ` + "`title`" + `, ` + "`title_zh`" + `, ` + "`title_en`" + `, and **MUST** populate ` + "`columns: { <field>: { label_zh, label_en, description_zh, description_en, formula } }`" + ` for **every** output column of ` + "`transform.sql`" + ` so table headers and hover tooltips automatically display clear Chinese business definitions without manual user editing)
7. **Bundle related charts into a Multi-Chart Report**: Whenever a business topic is split across 2+ pipelines (e.g., daily trend + channel/merchant breakdown), also create ` + "`projects/<project_id>/reports/<report_name>.yaml`" + ` (` + "`name`" + `, ` + "`title`" + `, ` + "`enabled: true`" + `, ` + "`panels: [{pipeline_id, title, col_span: 12}]`" + `) so they appear together under **Reports (组合报表)**.
8. **Verify & self-optimize deterministically**: ALWAYS run ` + "`dry_run_pipeline`" + ` via MCP (or ` + "`chartrun dry-run --project <id> --pipeline <dir>`" + `) after authoring or editing a pipeline. If ` + "`ready_for_handoff`" + ` is ` + "`false`" + ` or ` + "`has_warnings`" + ` is ` + "`true`" + ` (any audit/EXPLAIN warning, failed assertion, or ` + "`missing_column_docs`" + `), **do not hand off yet** — optimize the SQL/manifest/` + "`chart.json`" + ` and re-run ` + "`dry_run_pipeline`" + ` until ` + "`ready_for_handoff: true`" + ` (0 blocks, 0 avoidable warnings, all assertions PASS).
9. **Preview & Deploy**: Hand off to the developer to deploy from Web **Releases** or CLI ` + "`chartrun deploy --project <id> --pipeline <dir>`" + ` (or ` + "`--draft`" + ` in Pro).

## 2. Hard Red Lines

- **Never modify the business repository**: Read the business repo strictly read-only to confirm models, enums, and status logic. NEVER edit business repo code, and NEVER create database tables, backend APIs, or cron jobs. Write ALL output files exclusively under ` + "`<workspace_project_dir>/pipelines/<name>/`" + `.
- **Zero writes to production**: Only ` + "`SELECT`" + ` / ` + "`WITH ... SELECT`" + ` queries are allowed. Never run DML/DDL, multi-statement SQL, or ` + "`SELECT INTO`" + `.
- **Large-table SQL performance guardrails (enforced by automatic ` + "`EXPLAIN`" + ` + static audit)**:
  - NEVER ` + "`SELECT *`" + ` from production tables; explicitly select only required columns and never project sensitive credential/token columns.
  - ALWAYS filter large tables with sargable ` + "`WHERE`" + ` predicates on indexed time columns (` + "`created_at >= '{{param.start_date}} 00:00:00'`" + `); NEVER wrap indexed filter columns in functions (` + "`DATE(created_at) >= ...`" + `, ` + "`FROM_UNIXTIME(ts) >= ...`" + `) or use leading-wildcard ` + "`LIKE '%...'`" + ` / ` + "`CROSS JOIN`" + `.
  - ` + "`dry_run_pipeline`" + ` runs read-only ` + "`EXPLAIN`" + ` before executing and automatically **BLOCKS** full table scans estimating ` + "`>= 500,000`" + ` rows or any step scanning ` + "`>= 2,000,000`" + ` rows. Fix all ` + "`block`" + ` findings before handing off.
- **Zero credentials in files**: Never hardcode passwords, API keys, or tokens in YAML, SQL, or Python scripts. Reference them via ` + "`{{secret.<key>}}`" + ` (HTTP/DSN) or ` + "`os.environ[\"CHARTRUN_SECRET_<KEY>\"]`" + ` (script extractors).
- **6-Type Parquet Exchange Contract**: Every extract schema must use only ` + "`string`" + `, ` + "`int64`" + `, ` + "`float64`" + `, ` + "`bool`" + `, ` + "`date`" + `, or ` + "`timestamp`" + ` (UTC).
- **Partition caching for time series**: For daily trend queries, always set ` + "`partition_by: dt`" + ` and ` + "`immutable_after: 2d`" + ` so historical days hit local Parquet cache (<5ms).

## 3. Built-in Standard DuckDB Operators

| Operator | Purpose | Key Params |
| --- | --- | --- |
| ` + "`project_map`" + ` | Select, rename, cast columns | ` + "`columns: [{from, to, cast}]`" + ` |
| ` + "`dedupe`" + ` | Deduplicate rows deterministically | ` + "`keys: [...]`" + `, ` + "`order_by`" + ` |
| ` + "`normalize_nulls`" + ` | Coalesce NULLs to default literals | ` + "`defaults: {col: val}`" + ` |
| ` + "`map_values`" + ` | Align cross-source dimension aliases | ` + "`column`" + `, ` + "`mapping`" + `, ` + "`default`" + ` |
| ` + "`fill_date_gaps`" + ` | Fill missing calendar days with zeros | ` + "`date_column`" + `, ` + "`group_by`" + `, ` + "`zero_fill`" + ` |
| ` + "`top_n_with_others`" + ` | Keep Top-N by metric, roll up rest | ` + "`dimension`" + `, ` + "`metric`" + `, ` + "`n`" + `, ` + "`others_label`" + `, ` + "`sum_columns`" + ` |
| ` + "`derive_columns`" + ` | Append computed metrics (ROI, CPC...) | ` + "`columns: {name: \"sql_expr\"}`" + ` |

## 4. Mandatory Assertions

Every production pipeline should declare at least:
- ` + "`not_empty`" + ` (` + "`severity: error`" + `)
- ` + "`unique_key`" + ` on the chart's grain columns (` + "`severity: error`" + `)
- At least one domain sanity ` + "`sql_expr`" + ` check (e.g., ` + "`amount >= 0`" + `)
`

// DefaultCorrectionsMD seeds context/corrections.md for recording tribal knowledge invisible in source code.
const DefaultCorrectionsMD = `# Business Data Corrections

Record historical data quirks, test account ranges, and finance definitions that are not obvious from backend source code.
Coding Agents read this automatically via ` + "`read_workspace_context`" + `.

## Examples
- Exclude internal QA accounts (e.g. ` + "`user_id < 1000`" + ` or ` + "`is_test = 1`" + `).
- Recognized revenue excludes refunded orders (` + "`status IN ('paid', 'completed')`" + `).
`

// DefaultCrossSourceMapsYAML seeds context/cross_source_maps.yaml for cross-source dimension alignment.
const DefaultCrossSourceMapsYAML = `# Cross-source dimension alias maps (used with DuckDB map_values operator)
channel_aliases:
  tt: tiktok
  tiktok_ads: tiktok
  fb: meta
  facebook: meta
`

// ProjectDir resolves the workspace directory for a given projectID.
// For the "default" project, it preserves legacy root-level workspaces (where pipelines/ or context/
// already exist directly under workspaceDir) while placing newly bootstrapped and named projects under
// <workspaceDir>/projects/<projectID>/.
func ProjectDir(workspaceDir, projectID string) string {
	if workspaceDir == "" {
		return ""
	}
	pid := normalizeProjectSlug(projectID)
	projPath := filepath.Join(workspaceDir, "projects", pid)
	if pid == "default" {
		if _, err := os.Stat(projPath); err == nil {
			return projPath
		}
		if _, err := os.Stat(filepath.Join(workspaceDir, "pipelines")); err == nil {
			return workspaceDir
		}
		if _, err := os.Stat(filepath.Join(workspaceDir, "context")); err == nil {
			return workspaceDir
		}
	}
	return projPath
}

func normalizeProjectSlug(id string) string {
	s := strings.ToLower(strings.TrimSpace(id))
	if s == "" {
		return "default"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '/':
			b.WriteRune('_')
		}
	}
	res := strings.Trim(b.String(), "_-")
	if res == "" {
		return "default"
	}
	return res
}

// Bootstrap creates the standard Chartrun workspace skeleton, root SKILL.md, and default project directories.
// Existing files are preserved unless force is true.
func Bootstrap(workspaceDir string, force bool) ([]string, error) {
	return BootstrapProject(workspaceDir, "default", force)
}

// BootstrapProject ensures root SKILL.md and initializes an isolated project workspace directory.
func BootstrapProject(workspaceDir, projectID string, force bool) ([]string, error) {
	if workspaceDir == "" {
		return nil, fmt.Errorf("workspace directory cannot be empty")
	}
	projDir := ProjectDir(workspaceDir, projectID)

	dirs := []string{
		workspaceDir,
		projDir,
		filepath.Join(projDir, "context"),
		filepath.Join(projDir, "context", "rules"),
		filepath.Join(projDir, "extractors"),
		filepath.Join(projDir, "pipelines"),
		filepath.Join(projDir, "reports"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, fmt.Errorf("create workspace dir %s: %w", d, err)
		}
	}

	files := []struct {
		full    string
		content string
	}{
		{filepath.Join(workspaceDir, "SKILL.md"), DefaultSKILLMD},
		{filepath.Join(projDir, "context", "corrections.md"), DefaultCorrectionsMD},
		{filepath.Join(projDir, "context", "cross_source_maps.yaml"), DefaultCrossSourceMapsYAML},
	}

	var written []string
	for _, f := range files {
		if !force {
			if _, err := os.Stat(f.full); err == nil {
				continue
			}
		}
		if err := os.WriteFile(f.full, []byte(f.content), 0o644); err != nil {
			return written, fmt.Errorf("write %s: %w", f.full, err)
		}
		written = append(written, f.full)
	}
	return written, nil
}
