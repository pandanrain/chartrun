<div align="center">

# Chartrun

**Self-hosted, deterministic reporting runtime built for the Coding Agent era.**

Let **Claude Code, Cursor, Codex, Windsurf, or OpenCode** explore schemas and author SQL/Python pipelines through a credential-injected MCP sandbox — then run every chart, dashboard, and scheduled report **deterministically at 0 tokens** inside a single Go binary.

**English** | [简体中文](README.zh-CN.md)

[Quick Start](#quick-start) · [Why Chartrun](#why-chartrun) · [Core Features](#core-features) · [Community vs. Pro](#community-vs-pro) · [Reference](#architecture--reference) · [Contributing](CONTRIBUTING.md)

</div>

---

## Quick Start

### Option A: Prebuilt Binary *(Recommended · macOS & Linux)*

Download the archive for your platform (`darwin_arm64`, `linux_amd64`, or `linux_arm64`) from the **GitHub Releases** page, install `chartrun` into your `PATH`, and initialize:

```bash
tar -xzf chartrun_v0.1.0_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
sudo mv chartrun /usr/local/bin/

chartrun init       # Initialize ~/.chartrun & auto-connect local Coding Agents via MCP
chartrun start -d   # Start Web Console & Cron scheduler in the background
chartrun status     # Check health, PID, and local console address (default 127.0.0.1:8080)
```

On first open, the Web Console walks you through setting an admin password and adding your first datasource (or exploring the built-in example workspace).

### Option B: Docker Compose

```bash
docker compose up --build
```

> **Note on Pro PNG/PDF exports in Docker**: The slim runtime image omits Chromium to stay lightweight. For headless PNG/PDF rendering, either run the native binary on a host with Chrome/Chromium installed, or install `chromium` in a custom image layer and set `CHARTRUN_CHROME_PATH` if needed.

### Option C: Build from Source

Requires **Go 1.25+** (with `CGO_ENABLED=1`) and **Node.js 22+**:

```bash
make web            # Build embedded React 19 console
make build          # Build unified single binary -> bin/chartrun
make check          # Run Go race-checked tests + Vitest + TypeScript build
make init           # Install into PATH and run chartrun init
chartrun start -d
```

To try the multi-source example pipeline immediately without setting up external databases:

```bash
python3 scripts/seed_demo.py
./bin/chartrun dry-run --pipeline examples/workspace/pipelines/daily_channel_roi
./bin/chartrun preview --workspace examples/workspace
```

---

## Why Chartrun?

Running LLM Text-to-SQL on every dashboard load is slow, expensive, and non-deterministic. Maintaining traditional BI stacks means managing JVM/Python clusters and clicking through brittle UI builders. Chartrun separates **AI-assisted authoring** from **deterministic execution**:

| Dimension | Ad-hoc AI / Text-to-SQL | Traditional BI (Metabase / Superset) | Chartrun |
| --- | --- | --- | --- |
| **Production runtime cost** | Tokens spent on every query/refresh | Low, but heavy server infrastructure | **0 tokens** — deterministic SQL + DuckDB + Parquet |
| **Reproducibility & drift** | Prompt/model drift changes numbers | UI state hard to diff or code-review | **Workspace-as-Code** + immutable versioned releases & rollback |
| **Multi-source joins** | Manual copy-paste or fragile scripts | Requires external warehouse / ETL | **Embedded DuckDB** federates SQL, HTTP, CSV, and Python scripts |
| **Agent security** | Raw DB credentials in `.env` / prompts | Not built for Coding Agents | **Credential-injected MCP** with read-only SQL guard, `LIMIT 100`, and PII redaction |
| **Deployment footprint** | Hosted SaaS or custom scripts | Postgres + Redis + Worker + Web | **Single Go binary** (embedded React 19 UI + SQLite WAL + Cron) |

---

## Core Features

- **Coding Agent Native (`chartrun mcp`)**: `chartrun init` auto-configures **Claude Code, Cursor, Codex, Windsurf, and OpenCode** to talk to Chartrun's built-in MCP server. Agents can inspect schemas, run guarded read-only exploration queries (`LIMIT 100`, automatic PII masking/hashing), dry-run pipelines, and deploy — **without ever seeing raw database passwords or API keys**.
- **Multi-Source Embedded DuckDB Federation**: Extract concurrently from **PostgreSQL, MySQL, ClickHouse, SQLite, CSV, declarative HTTP APIs** (with SSRF protection), and **isolated Python/Shell scripts**, then join and transform them in-process via embedded DuckDB.
- **Incremental Parquet Partition Cache**: Partitioned daily Parquet caching (`partition_by: dt`, `immutable_after: 2d`) with Singleflight deduplication and data-quality assertions (`row_count`, `not_null`, `range`, custom SQL).
- **Multi-Chart Reports & Dynamic Date Macros**: Compose multi-panel dashboards with relative date macros (`today`, `today-6d`, `today-29d`), interactive filter controls, multi-metric tab switching, and revocable read-only share links.
- **Zero-Dependency Scheduling & Delivery**: Built-in 5-field Cron scheduler with `readiness_sensor` exponential backoff and outbound notifications to **Feishu, Slack, DingTalk, WeCom, generic Webhooks, and SMTP email**.
- **Security & Multi-Project Isolation**: AES-256-GCM encryption at rest for datasource secrets, strict read-only SQL lexer/guard, per-project workspaces and datasource isolation, and local password recovery via `chartrun reset-password`.

---

## Community vs. Pro

Chartrun follows an **Open-Core** model distributed in a **single unified binary**. Community features are permanently free under **Apache-2.0**; Pro capabilities unlock offline via an Ed25519-signed license key (`CHRT-PRO-...`) with no phone-home required.

| Capability | Community (Apache-2.0) | Pro (`ee/LICENSE`) |
| --- | :---: | :---: |
| Single binary, Web Console, Embedded DuckDB & SQLite WAL | Yes | Yes |
| All extractors (Postgres, MySQL, ClickHouse, SQLite, HTTP, CSV, Script) | Yes | Yes |
| Built-in MCP Sandbox (`chartrun mcp`) & Local AI Builder | Yes | Yes |
| Multi-project workspaces, Cron scheduler, Webhooks & Share Links | Yes | Yes |
| High-DPI (2x) Headless Chromium **PNG & PDF** report export (with multi-tab expansion) | — | Yes |
| **RBAC** (Admin / Editor / Viewer, per-project & per-report scoping) | — | Yes |
| **Audit Logs** (paginated, filterable activity trail) | — | Yes |
| **Draft Release Approval** workflow & approval notifications | — | Yes |
| **BYOK AI Anomaly Attribution** on assertion/run alerts | — | Yes |

---

## Architecture & Reference

<details>
<summary><strong>Architecture Overview</strong></summary>

```text
+-------------------------------------------------------------------------+
|  Authoring Time (AI-Assisted via MCP / Local AI Builder)                |
|  Claude Code / Cursor / Codex / Windsurf / OpenCode                     |
|    └─► chartrun mcp (Credential-injected, Read-only SQL Guard, PII)     |
|    └─► chartrun dry-run / deploy (Immutable YAML + SQL + Script Bundle) |
+------------------------------------+------------------------------------+
                                     │
                                     ▼
+-------------------------------------------------------------------------+
|  Production Runtime (Single Go Binary · 0 Tokens)                       |
|  ├─ Embedded React 19 Web Console + Chi REST API + RBAC / Audit         |
|  ├─ Built-in 5-Field Cron Scheduler + Readiness Sensor                  |
|  ├─ Concurrent Extractors (SQL / HTTP / CSV / Python) + Parquet Cache   |
|  ├─ Embedded DuckDB Federation + Data Quality Assertions                |
|  ├─ Notifiers (Feishu / Slack / DingTalk / WeCom / Webhook / SMTP)      |
|  └─ Pooled Headless Chromium CDP Renderer (2x PNG / PDF · Pro)          |
+-------------------------------------------------------------------------+
```

</details>

<details>
<summary><strong>CLI Command Reference</strong></summary>

| Command | Description |
| --- | --- |
| `chartrun init [--project P]` | Initialize `~/.chartrun` and auto-connect local Coding Agents via MCP |
| `chartrun start [-d] [--addr ADDR]` | Start Web Console & Cron scheduler (`-d` runs in background; default `127.0.0.1:8080`) |
| `chartrun stop` / `status` / `logs` | Stop background daemon, inspect health/PID/URL, or view recent logs |
| `chartrun reset-password` | Reset Web Console admin password locally and invalidate existing sessions |
| `chartrun dry-run --pipeline DIR` | Run a pipeline locally in sandbox mode and verify assertions (0 tokens) |
| `chartrun preview [--workspace DIR]` | Start a local preview server with scheduler disabled |
| `chartrun deploy --pipeline DIR` | Deploy an immutable pipeline version (`--draft` for Pro approval workflow) |
| `chartrun mcp [install]` | Run MCP stdio sandbox server or install/update local Coding Agent configs |
| `chartrun source <list\|add\|test>` | Manage encrypted datasources via CLI |
| `chartrun license <keygen\|sign\|verify>` | Offline Ed25519 Pro license management |
| `chartrun uninstall [--keep-data]` | Stop server, clean MCP configs, and remove `~/.chartrun` |
| `chartrun version` | Print version and edition |

</details>

<details>
<summary><strong>Project Layout</strong></summary>

- `cmd/chartrun/` — Single-binary CLI entrypoint (`init`, `start`, `stop`, `status`, `logs`, `reset-password`, `uninstall`, `mcp`, `preview`, `deploy`, `dry-run`, `source`, `init-db`, `license`).
- `internal/contract/` — Domain models, 6-type Parquet contract, Repository & Extractor interfaces.
- `internal/crypto/` — AES-256-GCM credential encryption at rest.
- `internal/sqlguard/` — Read-only SQL lexer/guard & automatic `LIMIT` protection.
- `internal/pii/` — PII redaction (mask/hash) for MCP exploration outputs.
- `internal/parquetio/` — Streaming Parquet writer (10,000-row RowGroups, atomic writes).
- `internal/store/sqlite/` — SQLite (WAL) metadata, immutable versions, runs, RBAC users, audit logs, and MCP token store.
- `internal/extractor/` — Native SQL (`sqlite`/`postgres`/`mysql`/`clickhouse`), CSV, declarative HTTP (with SSRF protection), and isolated Python/Shell script extractors.
- `internal/cache/` — Daily partition incremental cache (`partition_by: dt`, `immutable_after: 2d`) & Singleflight deduplication.
- `internal/federation/` — Embedded DuckDB engine + standard operators + data-quality assertions.
- `internal/engine/` — Concurrent fan-out orchestration, relative date macro resolution, & per-source concurrency/QPS limiter.
- `internal/mcp/` — JSON-RPC 2.0 stdio & HTTP SSE MCP sandbox server + local Coding Agent auto-configurator.
- `internal/scheduler/` — Zero-dependency 5-field Cron scheduler.
- `internal/server/` — Chi REST API, session auth, RBAC, embedded SPA & `/_internal/render-frame`.
- `internal/license/` & `internal/pro/` — Ed25519 offline Pro license signing/verification & runtime feature gating.
- `internal/report/`, `internal/notifier/`, `internal/renderer/` — Multi-chart Report grid, `readiness_sensor` exponential backoff, Webhook/Slack/Feishu/SMTP notifications, and pooled Headless Chromium CDP PNG/PDF renderer.
- `ee/` — Commercial Chartrun Pro extensions (`ee/byok/`, `ee/draft/`), governed by `ee/LICENSE`.
- `web/` — React 19 + Tailwind CSS v4 + Recharts console (`embed.go`), Vitest unit tests, and Playwright E2E tests.
- `examples/workspace/` — Reference Workspace-as-Code (`SKILL.md`, `context/`, `extractors/`, `pipelines/`, `reports/`).

</details>

<details>
<summary><strong>Testing & Development</strong></summary>

- **Full verification**: `make check` (`gofmt`, `go vet`, `go test -race ./...`, Vitest, `tsc -b`, `vite build`).
- **Backend only**: `go test -race ./...` (unit tests + hermetic API E2E suite in `internal/server/e2e_full_test.go`).
- **Frontend unit tests**: `cd web && npm run test` (Vitest + React Testing Library).
- **Frontend browser E2E**:
  ```bash
  cd web && npx playwright install chromium
  CHARTRUN_E2E_PASSWORD=<your-password> npm run test:e2e
  ```

</details>

---

## Licensing & Community

- Repository root and all Community packages are licensed under **Apache-2.0** ([LICENSE](LICENSE)).
- Commercial extensions under `ee/` and Pro-gated capabilities are governed by the **Chartrun Pro Commercial License** ([ee/LICENSE](ee/LICENSE)).
- [Contributing Guide](CONTRIBUTING.md) · [Security Policy](SECURITY.md)
