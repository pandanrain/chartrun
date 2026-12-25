# Chartrun Coding Agent Skill (`SKILL.md`)

> Authoritative workflow rules for Codex / Claude Code / Cursor when building deterministic reporting pipelines in a Chartrun workspace.

## 1. Golden Workflow (Always Follow This Order)

1. **Read business source code first**: Locate the backend ORM models, enums, status constants, and settlement/attribution code in the repository before writing any SQL.
2. **Read workspace context**: Call `read_workspace_context` (or read `context/corrections.md` and `context/cross_source_maps.yaml`) to catch historical data quirks and cross-source dimension aliases invisible in code.
3. **Inspect available datasources**: Call `list_datasources` to see configured `source_ref` names and secret key names. Never ask for or embed plaintext passwords/tokens.
4. **Explore with `query_datasource` / `dry_run_extract`**:
   - All MCP queries run in a read-only sandbox with automatic `LIMIT 100` and PII redaction.
   - Always push `WHERE` date filters and `GROUP BY` pre-aggregation down to the source database. Never `SELECT *` from raw high-volume fact tables.
5. **Author the pipeline under `pipelines/<name>/`**:
   - `manifest.yaml` (multi-source `extracts` + `transform` + `assertions` + `chart_file`)
   - `extract_*.sql` (parameterized with `{{param.start_date}}` / `{{param.end_date}}`)
   - `transform.sql` (DuckDB federated Join over extracted virtual tables)
   - `chart.json` (Recharts / Vega-Lite binding)
6. **Verify deterministically**: Run `dry_run_pipeline` via MCP (or `chartrun dry-run --pipeline pipelines/<name>`) until all `assertions` pass.
7. **Preview & Deploy**: Hand off to the developer to run `chartrun preview` and `chartrun deploy` (or `chartrun deploy --draft` for team approval).

## 2. Hard Red Lines

- **Zero writes to production**: Only `SELECT` / `WITH ... SELECT` queries are allowed. Never run DML/DDL, multi-statement SQL, or `SELECT INTO`.
- **Zero credentials in files**: Never hardcode passwords, API keys, or tokens in YAML, SQL, or Python scripts. Reference them via `{{secret.<key>}}` (HTTP/DSN) or `os.environ["CHARTRUN_SECRET_<KEY>"]` (script extractors).
- **6-Type Parquet Exchange Contract**: Every extract schema must use only `string`, `int64`, `float64`, `bool`, `date`, or `timestamp` (UTC).
- **Partition caching for time series**: For daily trend queries, always set `partition_by: dt` and `immutable_after: 2d` so historical days hit local Parquet cache (<5ms).

## 3. Built-in Standard DuckDB Operators (Use Instead of Fragile Hand-Rolled SQL)

| Operator | Purpose | Key Params |
| --- | --- | --- |
| `project_map` | Select, rename, cast columns | `columns: [{from, to, cast}]` |
| `dedupe` | Deduplicate rows deterministically | `keys: [...]`, `order_by` |
| `normalize_nulls` | Coalesce NULLs to default literals | `defaults: {col: val}` |
| `map_values` | Align cross-source dimension aliases | `column`, `mapping`, `default` |
| `fill_date_gaps` | Fill missing calendar days with zeros | `date_column`, `group_by`, `zero_fill` |
| `top_n_with_others` | Keep Top-N by metric, roll up rest | `dimension`, `metric`, `n`, `others_label`, `sum_columns` |
| `derive_columns` | Append computed metrics (ROI, CPC…) | `columns: {name: "sql_expr"}` |

## 4. Mandatory Assertions

Every production pipeline should declare at least:
- `not_empty` (`severity: error`)
- `unique_key` on the chart's grain columns (`severity: error`)
- At least one domain sanity `sql_expr` check (e.g., `spend_usd >= 0 AND gmv >= 0`)
