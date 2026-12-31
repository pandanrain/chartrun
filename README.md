<div align="center">

# Chartrun

**Turn Claude Code & Cursor into your BI team — then run every report forever at \$0 AI cost.**

Your coding agent already understands your business logic, enums, and settlement rules from your codebase. Chartrun gives it safe, read-only database access without ever exposing passwords, turns its work into live dashboards and daily Feishu/Slack/Email briefings, and runs everything deterministically on your own server.

**No per-seat BI tax · No cloud data uploads · \$0 LLM cost in production**

**English** | [简体中文](README.zh-CN.md)

[How It Works](#how-it-works) · [Demo](#product-demo) · [Why Chartrun](#why-teams-switch-to-chartrun) · [Chartrun Pro](#chartrun-pro--built-for-teams) · [Quick Start](#quick-start-2-minutes) · [Technical Reference](#technical-reference)

</div>

---

## Product Demo

<!-- Upload an .mp4 in a GitHub Issue/PR editor and paste the generated https://github.com/user-attachments/assets/... URL below to render an inline video player -->

> **Demo video coming soon** — 90-second walkthrough: connect a database once → ask Claude Code / Cursor to build a multi-chart dashboard via MCP → run at \$0 token cost & export 2x HD PNG/PDF briefings.

---

## How It Works

Traditional Text-to-SQL fails because AI only sees cryptic column names (`status = 3`) — never your real business code. Traditional BI traps teams in expensive per-seat licenses and brittle drag-and-drop UIs.

Chartrun separates **AI-assisted report building** from **deterministic production execution**:

1. **Connect your data once, keep it private**
   Add PostgreSQL, MySQL, ClickHouse, SQLite, REST APIs, CSVs, or Python scripts in Chartrun. Credentials are encrypted on your own server and **never** sent to an LLM or third-party cloud.
2. **Ask your Coding Agent in plain language**
   Inside your own codebase, ask Claude Code, Cursor, Codex, or Windsurf:
   > *"Build a 7-day paid conversion funnel & channel ROI dashboard."*
   Your agent reads your real ORM models and business rules, safely probes live data through Chartrun's read-only MCP sandbox (auto-limited & PII-masked), verifies data assertions, and deploys a versioned report in seconds.
3. **Run on autopilot forever at \$0 token cost**
   Open the built-in Web console, share read-only links with stakeholders, or push scheduled daily reports straight to **Feishu, Slack, DingTalk, WeCom, Webhooks, or Email** — with 100% reproducible numbers and zero ongoing AI spend.

---

## Who It's For

- **Founders & Lean Startups**: Ship executive revenue, retention, and funnel dashboards in 10 minutes instead of spending weeks setting up a BI stack or hiring a data analyst.
- **Product, Growth & Ops Teams**: Get trustworthy daily metrics delivered directly into team group chats — no SQL needed, no *"why did yesterday's number change?"* debates.
- **Data-Sensitive & Self-Hosted Teams**: Keep financial, payment, and user databases 100% inside your own VPC or laptop. One binary, zero SaaS data leakage.

---

## Why Teams Switch to Chartrun

| What Matters | AI Text-to-SQL Tools | Traditional BI (Metabase / Looker / Tableau) | **Chartrun** |
| --- | --- | --- | --- |
| **Metric accuracy** | Guesses from raw table schemas; numbers drift | Manual SQL + fragile semantic layer | **Reads your real codebase** + immutable versioned pipelines |
| **Monthly cost** | Ongoing token bill on every refresh | Steep **per-seat** monthly fees | **\$0 AI cost in production** · No per-seat BI tax |
| **Data security** | DB schemas/rows sent to external clouds | Requires hosting heavy BI infrastructure | **100% self-hosted** · Encrypted secrets · PII-masked MCP |
| **Cross-source reports** | Struggles across DBs + ad/payment APIs | Requires a separate data warehouse & ETL | **Built-in multi-source joins** (SQL + HTTP APIs + CSV + Python) |
| **Time to first dashboard** | Fast, but unreliable for daily ops | Days of setup + cluster maintenance | **2 minutes** — single binary, zero external dependencies |

---

## Chartrun Pro — Built for Teams

Chartrun is **Open-Core** and ships in a **single unified binary**. Everything an individual builder or dev team needs to build, schedule, and share deterministic dashboards is **free forever under Apache-2.0**.

When your whole company relies on daily reports, **Chartrun Pro** unlocks executive delivery and enterprise-grade team governance — with a **perpetual offline license and zero per-seat pricing**:

- **Executive-Ready Visual Briefings (HD PNG & PDF)**: Automatically render crisp 2x Retina PNG and PDF snapshots — expanding every multi-metric tab into a complete visual grid — and deliver them straight into Feishu, Slack, DingTalk, WeCom, or Email. Leadership sees the full picture without logging in.
- **Team Access Control (RBAC)**: Give Product, Ops, and Finance members read-only access scoped strictly to their assigned projects and reports, while keeping raw SQL and database connections locked to engineers.
- **Safe Production Governance (Draft Approval + Audit Logs)**: Let AI agents or teammates submit dashboard updates as drafts for admin review before going live, backed by a complete, filterable audit trail of every action.
- **Instant Anomaly Explanations (BYOK AI)**: When a daily KPI breaks a data assertion or fails, automatically attach a plain-language root-cause summary to the alert using your own LLM API key.

| Capability | Community (Free · Apache-2.0) | **Chartrun Pro** (`ee/LICENSE`) |
| --- | :---: | :---: |
| Single binary, Web Console, Multi-source Joins & Caching | Included | Included |
| Built-in MCP Sandbox for Claude Code / Cursor / Codex / Windsurf | Included | Included |
| Multi-project workspaces, Cron scheduling, Webhooks & Share Links | Included | Included |
| **HD (2x) PNG & PDF Report Exports** (with multi-tab expansion) | — | **Included** |
| **Role-Based Access Control (RBAC)** per project & report | — | **Included** |
| **Audit Logs** (paginated, filterable compliance trail) | — | **Included** |
| **Draft Release Approval** workflow & approval notifications | — | **Included** |
| **BYOK AI Anomaly Attribution** on metric alerts | — | **Included** |
| **Licensing Model** | Free Forever | **Offline Perpetual · Unlimited Viewers** |

> **Evaluate or License Chartrun Pro**
> Pro unlocks offline in the exact same binary via a signed Ed25519 key (`CHRT-PRO-...`) — no cloud activation, no phone-home, air-gapped VPC ready, includes 1 year of updates.
> Open a **GitHub Discussion** or **Issue** to request a team trial key or perpetual license.

---

## Quick Start (2 Minutes)

### Option 1: Prebuilt Binary *(Recommended · macOS & Linux)*

Download the archive for your platform (`darwin_arm64`, `linux_amd64`, or `linux_arm64`) from the **GitHub Releases** page, move `chartrun` into your `PATH`, and start:

```bash
tar -xzf chartrun_v0.1.0_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
sudo mv chartrun /usr/local/bin/

chartrun init       # Initialize ~/.chartrun & auto-connect local Coding Agents via MCP
chartrun start -d   # Start Web Console & Cron scheduler in the background
chartrun status     # Show health, PID, and console URL (default 127.0.0.1:8080)
```

### Option 2: Docker Compose

```bash
docker compose up --build
```

> **Note (Pro PNG/PDF exports in Docker)**: The slim Docker image omits Chromium to stay lightweight. For headless PNG/PDF rendering, run the native binary on a host with Chrome/Chromium installed, or install `chromium` in a custom image layer and set `CHARTRUN_CHROME_PATH` if needed.

### Option 3: Build from Source & Try Demo Data

Requires **Go 1.25+** (`CGO_ENABLED=1`) and **Node.js 22+**:

```bash
make init           # Build embedded React 19 UI + Go binary, install to PATH, and init
chartrun start -d

# Or try the multi-source example pipeline immediately without external databases:
python3 scripts/seed_demo.py
./bin/chartrun dry-run --pipeline examples/workspace/pipelines/daily_channel_roi
./bin/chartrun preview --workspace examples/workspace
```

---

## Technical Reference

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
<summary><strong>Project Layout & Testing</strong></summary>

- **Full verification**: `make check` (`gofmt`, `go vet`, `go test -race ./...`, Vitest, `tsc -b`, `vite build`).
- **Frontend Browser E2E**: `cd web && npx playwright install chromium && CHARTRUN_E2E_PASSWORD=<pw> npm run test:e2e`.
- **Key directories**:
  - `cmd/chartrun/` — Single-binary CLI entrypoint & daemon lifecycle.
  - `internal/extractor/`, `internal/federation/`, `internal/cache/`, `internal/engine/` — Multi-source extractors (Postgres/MySQL/ClickHouse/SQLite/HTTP/CSV/Script), embedded DuckDB federation, daily Parquet partition cache, relative date macros, and assertions.
  - `internal/mcp/`, `internal/sqlguard/`, `internal/pii/`, `internal/crypto/` — Credential-injected MCP sandbox, read-only SQL guard, PII redaction, and AES-256-GCM encryption.
  - `internal/server/`, `internal/scheduler/`, `internal/notifier/`, `internal/renderer/` — REST API, RBAC, Cron scheduler, multi-channel notifications, and Headless Chromium CDP renderer.
  - `ee/` — Commercial Chartrun Pro extensions (`ee/byok/`, `ee/draft/`), governed by `ee/LICENSE`.
  - `web/` — Embedded React 19 + Tailwind CSS v4 + Recharts console.

</details>

---

## Licensing & Community

- Repository root and all Community packages are licensed under **Apache-2.0** ([LICENSE](LICENSE)).
- Commercial extensions under `ee/` and Pro-gated capabilities are governed by the **Chartrun Pro Commercial License** ([ee/LICENSE](ee/LICENSE)).
- [Contributing Guide](CONTRIBUTING.md) · [Security Policy](SECURITY.md)
