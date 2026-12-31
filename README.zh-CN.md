<div align="center">

# Chartrun

**面向 Coding Agent 时代的自托管确定性报表运行时。**

让 **Claude Code、Cursor、Codex、Windsurf 或 OpenCode** 通过内置的凭据注入 MCP 沙箱探索数据结构并编写 SQL/Python 管道——随后在单个 Go 二进制中以 **0 Token 成本**确定性运行所有图表、看板与定时推送报表。

[English](README.md) | **简体中文**

[快速开始](#快速开始) · [为什么选择 Chartrun](#为什么选择-chartrun) · [核心特性](#核心特性) · [社区版与 Pro 对比](#社区版与-pro-对比) · [架构与参考](#架构与参考) · [参与贡献](CONTRIBUTING.md)

</div>

---

## 快速开始

### 方式一：预编译二进制（推荐 · macOS / Linux）

从 **GitHub Releases** 页面下载对应平台的压缩包（`darwin_arm64`、`linux_amd64` 或 `linux_arm64`），解压到 `PATH` 后直接初始化并启动：

```bash
tar -xzf chartrun_v0.1.0_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
sudo mv chartrun /usr/local/bin/

chartrun init       # 初始化 ~/.chartrun 并自动为本机 Coding Agent 配置 MCP
chartrun start -d   # 后台启动 Web 控制台与内置 Cron 调度器
chartrun status     # 查看服务健康状态、PID 与控制台地址（默认 127.0.0.1:8080）
```

首次打开 Web 控制台会引导你设置管理员密码并配置第一个数据源（或直接浏览内置示例工作区）。

### 方式二：Docker Compose

```bash
docker compose up --build
```

> **关于 Docker 内的 Pro PNG/PDF 导出**：slim 运行时镜像默认不包含 Chromium 以保持镜像精简。如需使用无头浏览器 PNG/PDF 渲染，建议直接在安装有 Chrome/Chromium 的宿主机运行原生二进制，或在自定义镜像层中安装 `chromium` 并按需配置 `CHARTRUN_CHROME_PATH`。

### 方式三：从源码构建

需要 **Go 1.25+**（开启 `CGO_ENABLED=1`）和 **Node.js 22+**：

```bash
make web            # 构建内嵌 React 19 前端控制台
make build          # 构建单一 Go 二进制 -> bin/chartrun
make check          # 运行 Go 竞态测试 + 前端 Vitest + TypeScript 构建检查
make init           # 安装到全局 PATH 并执行 chartrun init
chartrun start -d
```

无需外部数据库，直接体验内置多源联邦示例管道：

```bash
python3 scripts/seed_demo.py
./bin/chartrun dry-run --pipeline examples/workspace/pipelines/daily_channel_roi
./bin/chartrun preview --workspace examples/workspace
```

---

## 为什么选择 Chartrun？

每次刷新看板都调用大模型做 Text-to-SQL 既慢又贵，而且口径容易漂移；而传统 BI 往往需要维护庞大的服务端集群，在 Web 界面里点选出来的配置也难以做代码审查与版本回滚。Chartrun 将 **AI 辅助构建** 与 **确定性生产执行** 彻底解耦：

| 维度 | 临时 AI / Text-to-SQL | 传统 BI（Metabase / Superset） | Chartrun |
| --- | --- | --- | --- |
| **生产运行成本** | 每次查询/刷新都在消耗 Token | 需维护较重的服务端组件 | **0 Token** — 确定性 SQL + DuckDB + Parquet |
| **口径确定性与可追溯** | Prompt 或模型波动导致数字变化 | 界面配置难以 Diff 与 Code Review | **Workspace-as-Code** + 不可变版本发布与一键回滚 |
| **跨源关联计算** | 手动导出拼接或临时脚本 | 依赖额外数仓 / ETL 链路 | **内置 DuckDB** 直接联邦关联 SQL、HTTP、CSV 与 Python 脚本 |
| **Agent 安全边界** | 容易把数据库密码放进 `.env` 或 Prompt | 并非为 Coding Agent 设计 | **凭据注入 MCP 沙箱**：只读 SQL 守卫、`LIMIT 100`、PII 脱敏 |
| **部署体积** | 云端 SaaS 或零散脚本 | Postgres + Redis + Worker + Web | **单个 Go 二进制**（内嵌 React 19 控制台 + SQLite WAL + Cron） |

---

## 核心特性

- **原生适配 Coding Agent（`chartrun mcp`）**：`chartrun init` 自动为 **Claude Code、Cursor、Codex、Windsurf、OpenCode** 接入内置 MCP 服务。Agent 可以查看表结构、执行受保护的只读探查查询（自动 `LIMIT 100` 与 PII 脱敏/哈希）、本地 `dry-run` 并发布管道，**全程不接触真实数据库密码或 API Key**。
- **多源并发抽取与内置 DuckDB 联邦**：支持 **PostgreSQL、MySQL、ClickHouse、SQLite、CSV、声明式 HTTP API**（带 SSRF 防护）以及 **隔离的 Python/Shell 脚本**，在进程内直接通过 DuckDB 完成关联与指标计算。
- **Parquet 按天增量分区缓存**：支持按天分区缓存（`partition_by: dt`、`immutable_after: 2d`）、Singleflight 并发去重，以及内置数据质量断言（行数、非空、区间、自定义 SQL）。
- **多图表组合报表与动态日期宏**：支持多面板看板排版、相对日期宏（`today`、`today-6d`、`today-29d`）、交互式筛选参数、多指标子 Tab 切换，以及可撤销的只读分享链接。
- **零依赖定时调度与多渠道推送**：内置 5 段式 Cron 调度器与 `readiness_sensor` 指数退避就绪检测，支持推送到 **飞书、Slack、钉钉、企业微信、通用 Webhook 及 SMTP 邮件**。
- **安全加密与多项目隔离**：数据源凭据采用 AES-256-GCM 静态加密，内置严格只读 SQL 词法守卫，支持多项目工作区与数据源隔离，遗忘密码时可通过 `chartrun reset-password` 本地重置。

---

## 社区版与 Pro 对比

Chartrun 采用 **Open-Core** 架构，以**单一二进制**分发。社区版遵循 **Apache-2.0** 协议永久免费；Pro 能力通过离线 Ed25519 签名许可证（`CHRT-PRO-...`）原地解锁，无需联网校验。

| 能力 | 社区版（Apache-2.0） | Pro 版（`ee/LICENSE`） |
| --- | :---: | :---: |
| 单一二进制、Web 控制台、内置 DuckDB 与 SQLite WAL | 支持 | 支持 |
| 全部数据源抽取器（Postgres / MySQL / ClickHouse / SQLite / HTTP / CSV / Script） | 支持 | 支持 |
| 内置 MCP 沙箱（`chartrun mcp`）与本地 AI Builder | 支持 | 支持 |
| 多项目隔离、Cron 定时调度、Webhook 推送与只读分享链接 | 支持 | 支持 |
| 无头 Chromium **2x 高清 PNG & PDF** 导出（自动展开多指标子 Tab） | — | 支持 |
| **RBAC 团队权限**（Admin / Editor / Viewer，按项目与报表细粒度授权） | — | 支持 |
| **操作审计日志**（服务端分页、按项目与动作筛选） | — | 支持 |
| **草稿发布审批**流程与审批通知 | — | 支持 |
| **BYOK AI 异常归因**（断言告警或运行失败时自动生成归因摘要） | — | 支持 |

---

## 架构与参考

<details>
<summary><strong>架构总览</strong></summary>

```text
+-------------------------------------------------------------------------+
|  构建期（AI 辅助 · 通过 MCP / 本地 AI Builder）                          |
|  Claude Code / Cursor / Codex / Windsurf / OpenCode                     |
|    └─► chartrun mcp（凭据注入、只读 SQL 守卫、PII 自动脱敏）             |
|    └─► chartrun dry-run / deploy（不可变 YAML + SQL + 脚本发布包）       |
+------------------------------------+------------------------------------+
                                     │
                                     ▼
+-------------------------------------------------------------------------+
|  生产运行期（单个 Go 二进制 · 0 Token 消耗）                             |
|  ├─ 内嵌 React 19 Web 控制台 + Chi REST API + RBAC / 审计日志            |
|  ├─ 内置 5 段式 Cron 调度器 + Readiness Sensor                           |
|  ├─ 并发多源抽取（SQL / HTTP / CSV / Python）+ Parquet 分区缓存          |
|  ├─ 内置 DuckDB 联邦计算 + 数据质量断言                                  |
|  ├─ 多渠道推送（飞书 / Slack / 钉钉 / 企业微信 / Webhook / SMTP）        |
|  └─ 无头 Chromium CDP 渲染池（2x 高清 PNG / PDF · Pro）                  |
+-------------------------------------------------------------------------+
```

</details>

<details>
<summary><strong>CLI 命令速查</strong></summary>

| 命令 | 说明 |
| --- | --- |
| `chartrun init [--project P]` | 初始化 `~/.chartrun` 并自动连接本机 Coding Agent 的 MCP 配置 |
| `chartrun start [-d] [--addr ADDR]` | 启动 Web 控制台与 Cron 调度器（`-d` 后台运行，默认 `127.0.0.1:8080`） |
| `chartrun stop` / `status` / `logs` | 停止后台服务、查看健康状态/PID/地址，或查看最近运行日志 |
| `chartrun reset-password` | 本地重置 Web 控制台管理员密码并使现有会话失效 |
| `chartrun dry-run --pipeline DIR` | 在沙箱模式本地试跑管道并校验数据断言（0 Token） |
| `chartrun preview [--workspace DIR]` | 启动本地预览服务（不启用定时调度） |
| `chartrun deploy --pipeline DIR` | 发布不可变管道版本（Pro 支持 `--draft` 提交草稿审批） |
| `chartrun mcp [install]` | 启动 MCP stdio 沙箱服务或安装/更新本机 Coding Agent 配置 |
| `chartrun source <list\|add\|test>` | 通过 CLI 管理加密数据源 |
| `chartrun license <keygen\|sign\|verify>` | 离线 Ed25519 Pro 许可证签发与校验 |
| `chartrun uninstall [--keep-data]` | 停止服务、清理 MCP 配置并移除 `~/.chartrun` |
| `chartrun version` | 查看当前版本号与版本类型 |

</details>

<details>
<summary><strong>目录结构</strong></summary>

- `cmd/chartrun/` — 单一二进制 CLI 入口（`init`、`start`、`stop`、`status`、`logs`、`reset-password`、`uninstall`、`mcp`、`preview`、`deploy`、`dry-run`、`source`、`init-db`、`license`）。
- `internal/contract/` — 领域模型、6 类型 Parquet 契约、存储与抽取器接口定义。
- `internal/crypto/` — AES-256-GCM 凭据静态加密。
- `internal/sqlguard/` — 只读 SQL 词法守卫与自动 `LIMIT` 保护。
- `internal/pii/` — MCP 探查结果 PII 脱敏（mask/hash）。
- `internal/parquetio/` — 流式 Parquet 写入（10,000 行 RowGroup，原子落盘）。
- `internal/store/sqlite/` — SQLite (WAL) 元数据、不可变版本、运行记录、RBAC 用户、审计日志与 MCP Token 存储。
- `internal/extractor/` — 原生 SQL（`sqlite`/`postgres`/`mysql`/`clickhouse`）、CSV、声明式 HTTP（含 SSRF 防护）与隔离的 Python/Shell 脚本抽取器。
- `internal/cache/` — 按天 Parquet 分区增量缓存（`partition_by: dt`、`immutable_after: 2d`）与 Singleflight 去重。
- `internal/federation/` — 内置 DuckDB 联邦引擎、标准算子与数据质量断言。
- `internal/engine/` — 并发抽取编排、相对日期宏解析与数据源并发/QPS 限流。
- `internal/mcp/` — JSON-RPC 2.0 stdio 与 HTTP SSE MCP 沙箱服务及本机 Coding Agent 自动配置器。
- `internal/scheduler/` — 零依赖 5 段式 Cron 调度器。
- `internal/server/` — Chi REST API、会话认证、RBAC、内嵌 SPA 与 `/_internal/render-frame`。
- `internal/license/` & `internal/pro/` — Ed25519 离线 Pro 许可证签发/验签与特性门控。
- `internal/report/`、`internal/notifier/`、`internal/renderer/` — 多图表组合报表、`readiness_sensor` 指数退避、多渠道推送通知与无头 Chromium CDP PNG/PDF 渲染池。
- `ee/` — Chartrun Pro 商业扩展（`ee/byok/`、`ee/draft/`），遵循 `ee/LICENSE`。
- `web/` — React 19 + Tailwind CSS v4 + Recharts 控制台（`embed.go`）、Vitest 单测与 Playwright E2E 测试。
- `examples/workspace/` — Workspace-as-Code 示例工作区（`SKILL.md`、`context/`、`extractors/`、`pipelines/`、`reports/`）。

</details>

<details>
<summary><strong>测试与开发</strong></summary>

- **全量校验**：`make check`（`gofmt`、`go vet`、`go test -race ./...`、Vitest、`tsc -b`、`vite build`）。
- **后端测试**：`go test -race ./...`（含 `internal/server/e2e_full_test.go` 全链路 API E2E）。
- **前端单测**：`cd web && npm run test`（Vitest + React Testing Library）。
- **前端浏览器 E2E**：
  ```bash
  cd web && npx playwright install chromium
  CHARTRUN_E2E_PASSWORD=<your-password> npm run test:e2e
  ```

</details>

---

## 许可协议与社区

- 仓库根目录与全部社区版模块遵循 **Apache-2.0** 协议（[LICENSE](LICENSE)）。
- `ee/` 目录下的商业扩展与 Pro 特性遵循 **Chartrun Pro Commercial License**（[ee/LICENSE](ee/LICENSE)）。
- [贡献指南](CONTRIBUTING.md) · [安全策略](SECURITY.md)
