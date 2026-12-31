<div align="center">

# Chartrun

**Fast, efficient, sustainable reporting — built by AI in minutes, run forever at \$0 AI cost.**

Most teams get stuck between **slow traditional BI** (days to build, expensive per-seat fees) and **unsustainable AI chat** (burns tokens on every refresh, inconsistent numbers). Chartrun lets AI build your dashboards once directly from your business context, then runs them deterministically on your own server — **fast to ship, efficient to run, built to last**.

**Fast to Ship · Efficient to Run · Sustainable at Scale**

**English** | [简体中文](README.zh-CN.md)

[Why Fast, Efficient & Sustainable](#fast-efficient-sustainable) · [Demo](#product-demo) · [How It Works](#how-it-works) · [Chartrun Pro](#chartrun-pro--built-for-teams) · [Quick Start](#quick-start-2-minutes) · [Technical Reference](#technical-reference)

</div>

---

## Product Demo

<!-- Upload an .mp4 in a GitHub Issue/PR editor and paste the generated https://github.com/user-attachments/assets/... URL below to render an inline video player -->

> **Demo video coming soon** — 90-second walkthrough: go from a business question to a live multi-chart dashboard in minutes, running forever at \$0 token cost with automated 2x HD PNG/PDF briefings.

---

## Fast. Efficient. Sustainable.

- **Fast — From idea to live dashboard in minutes**
  Skip brittle drag-and-drop BI builders, manual ETL scripts, and heavy semantic layers. Describe the metric you need in plain language — AI reads your real business logic, safely probes live data without ever seeing credentials, verifies assertions, and ships a complete multi-chart dashboard in minutes.
- **Efficient — Zero wasted work, zero waiting**
  Extract across databases, HTTP APIs, CSVs, and scripts in parallel with incremental daily caching. Dashboards load instantly and daily visual briefings land directly in Feishu, Slack, DingTalk, WeCom, or Email — so founders, PMs, and ops never wait on manual data pulls.
- **Sustainable — Zero token drift, zero per-seat BI tax**
  - *Cost-sustainable*: AI is used only when creating or updating reports. Production execution costs **\$0 in LLM tokens**, and self-hosting means **unlimited viewers with no per-seat pricing**.
  - *Metric-sustainable*: Every report is an immutable, versioned release with data-quality assertions and one-click rollback — numbers stay 100% consistent month after month instead of drifting like ad-hoc AI chats.

---

## How It Works

1. **Connect once, stay private**: Add PostgreSQL, MySQL, ClickHouse, SQLite, REST APIs, CSVs, or Python scripts. Credentials stay encrypted on your server and never leave your network.
2. **Build with AI in minutes**: Ask AI for *"a 7-day paid conversion funnel & channel ROI dashboard."* It explores schemas through Chartrun's read-only, PII-masked MCP sandbox, passes data checks, and publishes a versioned report.
3. **Run on autopilot forever**: Share live web dashboards or schedule daily automated briefings to team chat & email — fast, reproducible, and \$0 ongoing AI cost.

---

## Why Teams Switch to Chartrun

| Dimension | Ad-hoc AI / Text-to-SQL | Traditional BI (Metabase / Looker / Tableau) | **Chartrun** |
| --- | --- | --- | --- |
| **Speed to ship** | Quick one-off answers, hard to productize | Days of SQL, ETL, and UI setup | **Minutes** from business question to live dashboard |
| **Operational efficiency** | Manual re-prompting; slow per query | Heavy cluster maintenance & manual pulls | **Incremental cache + auto-delivered daily briefings** |
| **Long-term sustainability** | Ongoing token bills; numbers drift over time | Steep **per-seat** fees as team grows | **\$0 production AI cost · Versioned & reproducible · No seat tax** |
| **Data security** | Schemas/rows sent to external AI clouds | Complex infra or cloud vendor lock-in | **100% self-hosted** · Encrypted secrets · PII-masked sandbox |
| **Cross-source reporting** | Struggles across DBs + payment/ad APIs | Requires separate data warehouse | **Built-in multi-source joins** (SQL + HTTP + CSV + Python) |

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
