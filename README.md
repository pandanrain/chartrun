# Chartrun

Self-hosted, deterministic reporting runtime built for the Coding Agent era (Codex / Claude Code / Cursor).

## Architecture

Single Go binary (`cmd/chartrun`) with embedded React 19 console (`web/embed.go`) and one core engine (`internal/engine`):

- `chartrun mcp` — Credential-injected, read-only exploration sandbox over stdio (`LIMIT 100`, PII redaction, no prod writes).
- `chartrun serve` — Deterministic production runtime (built-in Cron scheduler, in-memory `engine.RunPipeline()`, REST API + Web console, zero AI / zero token cost).
- `chartrun cli` (`dry-run`, `preview`, `deploy`, `license`) — Local developer & offline Pro license workflow.

## Quick Start

```bash
# 1. Sync Go modules & run all tests (including embedded DuckDB federation)
make tidy
make test

# 2. Build embedded React console + single Go binary
make web-build
make build          # Community edition
make build-pro      # Pro edition (//go:build pro + Ed25519 offline license)

# 3. Seed demo SQLite DB & run multi-source pipeline dry-run
make seed-demo
./bin/chartrun dry-run --pipeline examples/workspace/pipelines/daily_channel_roi

# 4. Launch local preview console & frameless render canvas
./bin/chartrun preview --workspace examples/workspace

# 5. Or start everything with Docker Compose
docker compose up --build
```

## Project Layout

- `cmd/chartrun/` — Single-binary entrypoint (`mcp`, `serve`, `preview`, `deploy`, `dry-run`, `init-db`, `license`).
- `internal/contract/` — Frozen domain models, 6-type Parquet contract, Repository & Extractor interfaces.
- `internal/crypto/` — AES-256-GCM credential encryption at rest.
- `internal/sqlguard/` — Read-only SQL lexer/guard & automatic `LIMIT` protection.
- `internal/pii/` — PII redaction (mask/hash) for MCP exploration outputs.
- `internal/parquetio/` — Streaming Parquet writer (10,000-row RowGroups, atomic writes).
- `internal/store/sqlite/` — SQLite (WAL) metadata, immutable versions, runs, and MCP token store.
- `internal/extractor/` — Native SQL (`sqlite`/`postgres`/`mysql`/`clickhouse`), CSV, declarative HTTP, and isolated Python/Shell script extractors.
- `internal/cache/` — Daily partition incremental cache (`partition_by: dt`, `immutable_after: 2d`) & Singleflight deduplication.
- `internal/federation/` — Embedded DuckDB engine + 7 standard operators + data-quality assertions.
- `internal/engine/` — Concurrent fan-out orchestration + per-source concurrency & QPS limiter.
- `internal/mcp/` — JSON-RPC 2.0 stdio MCP sandbox server.
- `internal/scheduler/` — Lightweight zero-dependency 5-field Cron scheduler.
- `internal/server/` — Chi REST API + embedded SPA & `/_internal/render-frame`.
- `internal/license/` & `internal/pro/` — Ed25519 offline Pro license signing/verification & `//go:build pro` feature gating.
- `internal/report/`, `internal/notifier/`, `internal/renderer/` — Multi-chart Report grid, `readiness_sensor` exponential backoff, Webhook/Slack/Feishu notifications, and pooled Headless Chromium PNG renderer.
- `ee/` — Commercial Chartrun Pro extensions (`//go:build pro`): BYOK anomaly attribution (`ee/byok/`) and draft approval notifications (`ee/draft/`), governed by `ee/LICENSE`.
- `web/` — Minimal React 19 + Tailwind + Recharts console (`embed.go`).
- `examples/workspace/` — Reference Workspace-as-Code (`SKILL.md`, `context/`, `extractors/`, `pipelines/`, `reports/`).

## Licensing (Open-Core)

- Repository root and all Community packages are licensed under **Apache-2.0** (`LICENSE`).
- Files under `ee/` (compiled via `-tags pro`) are governed by the **Chartrun Pro Commercial License** (`ee/LICENSE`) and require a signed offline Ed25519 license key (`CHRT-PRO-...`) in production.
