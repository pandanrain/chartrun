<div align="center">

# Chartrun

**让 Claude Code / Cursor 帮你建好数据看板，然后以 0 Token 成本永久自动运行。**

你的 Coding Agent 已经能直接读懂业务代码里的模型、枚举与结算逻辑。Chartrun 给它提供**不暴露密码的安全只读沙箱**，把 AI 写好的分析一键变成在线看板和每日飞书/企微/钉钉/Slack 汇报，并部署在你自己的服务器上确定性运行。

**无按人头 BI 席位税 · 数据不出内网 · 生产运行 0 Token 成本**

[English](README.md) | **简体中文**

[三步上手](#三步完成从提问到每日汇报) · [产品演示](#产品演示) · [为什么切换 Chartrun](#为什么团队选择-chartrun) · [Chartrun Pro 团队版](#chartrun-pro--为团队决策而生) · [快速开始](#2-分钟快速部署) · [技术参考](#技术参考)

</div>

---

## 产品演示

<!-- 在 GitHub Issue/PR 编辑框拖入 .mp4 后，将生成的 https://github.com/user-attachments/assets/... 链接粘贴到下方即可直接内嵌播放 -->

> **演示视频即将上线** — 90 秒完整流程：一次配置加密数据源 → 在 Claude Code / Cursor 中通过 MCP 生成多图看板 → 生产端 0 Token 自动运行与 2x 高清 PNG/PDF 简报导出。

---

## 三步完成从提问到每日汇报

市面上的 AI Text-to-SQL 工具只看得到晦涩的数据库字段（如 `status = 3`），看不懂真实业务代码，口径飘忽不定且每次刷新都在烧 Token；而传统 BI 往往按人头收取高昂年费，部署沉重，点出来的图表也难以版本化管理。

Chartrun 将 **AI 辅助构建** 与 **确定性生产运行** 彻底分离：

1. **接一次数据源，密码留在内网**
   在 Chartrun 中配置 PostgreSQL、MySQL、ClickHouse、SQLite、HTTP 接口、CSV 或 Python 脚本。所有连接凭据在本地加密保存，**绝不暴露给大模型或第三方云端**。
2. **用自然语言让 Coding Agent 干活**
   直接在你的业务代码仓库里对 Claude Code / Cursor / Codex / Windsurf 说：
   > *「帮我做一个近 7 天分渠道付费转化漏斗与 ROI 看板。」*
   Agent 会结合你的真实业务代码，通过 Chartrun 内置的只读 MCP 沙箱安全探查数据（自动限流与 PII 脱敏），跑通数据断言，几秒内发布成不可变版本报表。
3. **0 Token 永久自动运行与推送**
   团队成员直接打开 Web 控制台或只读分享链接查看最新数据，定时任务每天自动把报表推送到**飞书、钉钉、企业微信、Slack、Webhook 或邮件**——口径 100% 稳定，后续运行不花一分钱 Token。

---

## 适合谁用？

- **创业团队与独立产品负责人**：10 分钟搭出营收、留存、投放 ROI 核心看板，不必花几周部署重型 BI 或专门招人维护报表。
- **产品、增长与运营团队**：每天早上在群里直接收到清晰准确的业务简报，不用学写 SQL，也不会再为「昨天和今天算出来的数怎么不一样」扯皮。
- **注重数据主权的自托管团队**：交易、支付、用户数据 100% 留在自己的 VPC 或服务器内，单文件部署，零 SaaS 数据外泄风险。

---

## 为什么团队选择 Chartrun？

| 团队最关心的事 | AI Text-to-SQL 工具 | 传统 BI（Metabase / Looker / Tableau） | **Chartrun** |
| --- | --- | --- | --- |
| **数据口径准确度** | 靠猜表字段，口径经常漂移 | 需人工维护厚重语义层 | **直接读懂业务代码** + 不可变版本发布与回滚 |
| **长期使用成本** | 每次查数/刷新都在烧 Token | 昂贵的**按人头席位年费** | **生产 0 Token 消耗** · 无按人头席位税 |
| **数据安全边界** | 表结构与数据传往外部云端 | 需维护多组件服务端集群 | **100% 自托管** · 凭据加密 · PII 脱敏沙箱 |
| **跨源联合统计** | 难以关联多库与三方广告/支付 API | 需额外建设数仓与 ETL | **内置多源联合计算**（SQL + HTTP + CSV + Python） |
| **上线速度** | 快，但不适合生产级日常汇报 | 需数天部署与权限配置 | **2 分钟启动** — 单一二进制，零外部依赖 |

---

## Chartrun Pro — 为团队决策而生

Chartrun 采用 **Open-Core** 模式，社区版与 Pro 版打包在**同一个二进制**中。个人开发者与小团队日常建表、定时调度、多源统计与分享链接在 **Apache-2.0 社区版中永久免费**。

当报表开始服务管理层与跨部门团队时，**Chartrun Pro** 为你提供开箱即用的团队治理与高管级交付能力——**一次性离线授权，不限查看人数，告别按席位订阅税**：

- **高管级高清图文简报（2x PNG & PDF）**：自动把包含多个指标子 Tab 的复杂看板完整展开，渲染为 2 倍高清 PNG/PDF 直接推送到飞书、企微、钉钉、Slack 或邮件，老板和业务方无需登录即可一眼看完。
- **细粒度团队权限控制（RBAC）**：为产品、运营、财务分配 Admin / Editor / Viewer 角色，精准授权到具体项目和报表，核心营收数据与原始 SQL 严格隔离。
- **生产发布安全与合规审计（草稿审批 + 审计日志）**：支持让 AI 或分析师先提交草稿，管理员预览 Diff 审批后再上线；所有登录、发布、权限变更均留存可分页检索的完整审计记录。
- **异常波动自动归因（BYOK AI）**：当日报触发数据断言告警或指标异常下跌时，使用你自己的大模型 Key 自动附带一段简明归因分析，帮团队第一时间定位问题。

| 能力 | 社区版（永久免费 · Apache-2.0） | **Chartrun Pro**（`ee/LICENSE`） |
| --- | :---: | :---: |
| 单一二进制、Web 控制台、多源联合计算与增量缓存 | 包含 | 包含 |
| 原生 MCP 沙箱（Claude Code / Cursor / Codex / Windsurf） | 包含 | 包含 |
| 多项目隔离、Cron 定时调度、Webhook 推送与只读分享链接 | 包含 | 包含 |
| **2x 高清 PNG & PDF 报表导出**（自动展开多指标子 Tab） | — | **包含** |
| **RBAC 团队权限管理**（按项目与报表细粒度授权） | — | **包含** |
| **操作审计日志**（服务端分页、多维度筛选追溯） | — | **包含** |
| **草稿发布审批流**与审批通知 | — | **包含** |
| **BYOK AI 异常归因**（告警自动附带根因摘要） | — | **包含** |
| **授权方式** | 永久免费 | **离线永久授权 · 不限查看人数** |

> **试用或获取 Chartrun Pro**
> Pro 能力通过离线 Ed25519 许可证密钥（`CHRT-PRO-...`）原地解锁——无需联网激活、无隐私回传、支持纯内网环境部署，含 1 年版本更新。
> 欢迎在 **GitHub Discussions** 或 **Issues** 中联系我们获取团队试用密钥或永久商业授权。

---

## 2 分钟快速部署

### 方式一：预编译二进制（推荐 · macOS / Linux）

从 **GitHub Releases** 页面下载对应平台压缩包（`darwin_arm64`、`linux_amd64` 或 `linux_arm64`），放到 `PATH` 后直接启动：

```bash
tar -xzf chartrun_v0.1.0_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz
sudo mv chartrun /usr/local/bin/

chartrun init       # 初始化 ~/.chartrun 并自动为本机 Coding Agent 配置 MCP
chartrun start -d   # 后台启动 Web 控制台与定时调度器
chartrun status     # 查看服务状态与控制台地址（默认 127.0.0.1:8080）
```

### 方式二：Docker Compose

```bash
docker compose up --build
```

> **提示（Docker 内的 Pro PNG/PDF 导出）**：slim 运行时镜像默认不包含 Chromium 以保持精简。如需使用无头浏览器导出 PNG/PDF，建议在安装有 Chrome/Chromium 的宿主机运行原生二进制，或在自定义镜像层中安装 `chromium` 并按需配置 `CHARTRUN_CHROME_PATH`。

### 方式三：源码构建与内置示例体验

需要 **Go 1.25+**（`CGO_ENABLED=1`）和 **Node.js 22+**：

```bash
make init           # 编译内嵌 React 19 控制台与 Go 二进制、安装到 PATH 并初始化
chartrun start -d

# 或无需外部数据库，直接体验内置多源联邦示例看板：
python3 scripts/seed_demo.py
./bin/chartrun dry-run --pipeline examples/workspace/pipelines/daily_channel_roi
./bin/chartrun preview --workspace examples/workspace
```

---

## 技术参考

<details>
<summary><strong>系统架构总览</strong></summary>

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
<summary><strong>代码目录与测试</strong></summary>

- **全量校验**：`make check`（`gofmt`、`go vet`、`go test -race ./...`、Vitest、`tsc -b`、`vite build`）。
- **前端浏览器 E2E**：`cd web && npx playwright install chromium && CHARTRUN_E2E_PASSWORD=<pw> npm run test:e2e`。
- **核心模块**：
  - `cmd/chartrun/` — 单一二进制 CLI 入口与后台守护进程管理。
  - `internal/extractor/`、`internal/federation/`、`internal/cache/`、`internal/engine/` — 多源抽取器（Postgres/MySQL/ClickHouse/SQLite/HTTP/CSV/Script）、内置 DuckDB 联邦引擎、按天 Parquet 增量缓存、动态日期宏与数据断言。
  - `internal/mcp/`、`internal/sqlguard/`、`internal/pii/`、`internal/crypto/` — 凭据注入 MCP 沙箱、只读 SQL 守卫、PII 脱敏与 AES-256-GCM 静态加密。
  - `internal/server/`、`internal/scheduler/`、`internal/notifier/`、`internal/renderer/` — REST API、RBAC、Cron 调度、多渠道推送与无头 Chromium CDP 渲染池。
  - `ee/` — Chartrun Pro 商业扩展（`ee/byok/`、`ee/draft/`），遵循 `ee/LICENSE`。
  - `web/` — 内嵌 React 19 + Tailwind CSS v4 + Recharts 控制台。

</details>

---

## 许可协议与社区

- 仓库根目录与全部社区版模块遵循 **Apache-2.0** 协议（[LICENSE](LICENSE)）。
- `ee/` 目录下的商业扩展与 Pro 特性遵循 **Chartrun Pro Commercial License**（[ee/LICENSE](ee/LICENSE)）。
- [贡献指南](CONTRIBUTING.md) · [安全策略](SECURITY.md)
