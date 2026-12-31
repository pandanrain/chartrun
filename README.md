# Chartrun

Self-hosted, deterministic reporting runtime built for the Coding Agent era (Claude Code / Cursor / Codex / Windsurf).

## Architecture

Unified single Go binary (`cmd/chartrun`) with embedded React 19 console (`web/embed.go`), embedded DuckDB federation, SQLite metadata store, and built-in Cron scheduler:

- `chartrun init` — Initialize `~/.chartrun` and auto-connect local Coding Agents (Cursor / Claude Code / Codex / Windsurf / OpenCode).
- `chartrun start [-d]` — Deterministic production runtime (Cron scheduler, in-memory `engine.RunPipeline()`, REST API + Web console, zero AI / zero token cost). Manage lifecycle via `chartrun stop`, `chartrun status`, `chartrun logs`, and `chartrun reset-password`.
- `chartrun mcp` — Credential-injected, read-only exploration sandbox over stdio (`LIMIT 100`, SQL guard, PII redaction, no prod writes).
- `chartrun dry-run` / `preview` / `deploy` / `license` — Local developer workflow and offline Ed25519 Pro license management.

## Quick Start

### 1. Prebuilt Binary (Recommended)

Download the archive for your platform (`darwin_arm64`, `linux_amd64`, or `linux_arm64`) from the GitHub Releases page, extract `chartrun` into your `PATH`, then initialize and start:

```bash
tar -xzf chartrun_v0.1.0_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
sudo mv chartrun /usr/local/bin/

chartrun init
chartrun start -d
chartrun status
```

### 2. Docker Compose

```bash
docker compose up --build
```

> **Note (Pro PNG/PDF exports in Docker)**: The slim Docker image omits Chromium to keep image size small. For headless PNG/PDF rendering, either run the native binary on a host with Chrome/Chromium installed, or install `chromium` in a custom image layer and set `CHARTRUN_CHROME_PATH` if needed.

### 3. Build from Source

Requires Go 1.25+ (with CGO enabled) and Node.js 22+:

```bash
# Build embedded React console + unified single Go binary
make web
make build

# Run full backend (Go race-checked) + frontend (Vitest + tsc + build) checks
make check

# One-shot install to global PATH and initialize local workspace
make init
chartrun start -d
chartrun status

# Or run a multi-source pipeline dry-run / local preview against the example workspace
python3 scripts/seed_demo.py
./bin/chartrun dry-run --pipeline examples/workspace/pipelines/daily_channel_roi
./bin/chartrun preview --workspace examples/workspace

# Forgot admin password? Reset locally via CLI (invalidates all existing sessions)
chartrun reset-password
```

## Testing

- **Backend**: `go test -race ./...` (unit tests + full hermetic API E2E suite in `internal/server/e2e_full_test.go`).
- **Frontend Unit & Integration**: `cd web && npm run test` (Vitest + React Testing Library).
- **Frontend Browser E2E**:
  ```bash
  cd web && npx playwright install chromium
  CHARTRUN_E2E_PASSWORD=<your-password> npm run test:e2e
  ```

## Project Layout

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
- `internal/engine/` — Concurrent fan-out orchestration + per-source concurrency & QPS limiter.
- `internal/mcp/` — JSON-RPC 2.0 stdio & HTTP SSE MCP sandbox server + local Coding Agent auto-configurator.
- `internal/scheduler/` — Zero-dependency 5-field Cron scheduler.
- `internal/server/` — Chi REST API, session auth, RBAC, embedded SPA & `/_internal/render-frame`.
- `internal/license/` & `internal/pro/` — Ed25519 offline Pro license signing/verification & runtime feature gating.
- `internal/report/`, `internal/notifier/`, `internal/renderer/` — Multi-chart Report grid, `readiness_sensor` exponential backoff, Webhook/Slack/Feishu/SMTP notifications, and pooled Headless Chromium PNG/PDF renderer.
- `ee/` — Commercial Chartrun Pro extensions (BYOK anomaly attribution `ee/byok/` and draft approval notifications `ee/draft/`), governed by `ee/LICENSE`.
- `web/` — React 19 + Tailwind v4 + Recharts console (`embed.go`), Vitest unit tests, and Playwright E2E tests.
- `examples/workspace/` — Reference Workspace-as-Code (`SKILL.md`, `context/`, `extractors/`, `pipelines/`, `reports/`).

## Licensing (Open-Core)

- Repository root and all Community packages are licensed under **Apache-2.0** (`LICENSE`).
- Commercial extensions under `ee/` and Pro-gated capabilities are governed by the **Chartrun Pro Commercial License** (`ee/LICENSE`) and unlock in the unified binary via an offline Ed25519 license key (`CHRT-PRO-...`).
