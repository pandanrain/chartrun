Chartrun 最终完整技术与商业化落地方案

1. 产品定位与核心理念

Chartrun 是一款专为 Coding Agent 时代（Codex / Claude Code / Cursor） 打造的自托管、确定性数据报表运行态。

⚬ 一句话定位：让 Coding Agent 读懂你的业务源码，一次性生成多源数据清洗与图表管道；确认后一键固化为 零 Token、毫秒级、可审计、自动推送 的确定性报表服务。
⚬ 核心破局点：
  ⚬ 不造 AI 聊天轮子：构建期交互全部交给开发者手头的 Codex / Claude Code，不自研重型 ChatBI 对话工作台。
  ⚬ 不手写重型语义层：业务后端源码（ORM、Enum、结算逻辑）本身就是最鲜活的语义层，只需维护极简的“纠偏备忘录”。
  ⚬ 专治“散装脚本维护噩梦”：相比手搓 Python + Crontab，提供开箱即用的多源联邦聚合、分区增量缓存、历史快照对比、异常断言告警、无头高清截图推送与极简 Web 控制台。

2. 总体架构：单核心引擎 + 三大入口

整个系统编译为单个 Go 二进制（内嵌极简 React 前端），彻底消除开发态与运行态的割裂：

⚬ 唯一核心引擎（internal/engine）：负责多源连接、凭据管理、分区缓存、并行提取、DuckDB 联邦聚合、断言校验与快照落盘。
⚬ 入口 1：开发期入口（chartrun mcp） — 供 Codex / Claude Code 调用。作为极薄的协议适配层，提供受控沙箱试跑，强制开启 LIMIT 100、PII 脱敏、不写生产快照。业务方无需自行开发任何 MCP。
⚬ 入口 2：生产运行入口（chartrun serve） — 供内网定时任务与 Web 端调用。直接走 Go 内存调用 engine.RunPipeline()（零 MCP 开销、零 AI 参与、零 Token 消耗），负责 Cron/Sensor 调度、全量/增量跑数、Chromium 截图与 IM 推送。
⚬ 入口 3：本地命令行入口（chartrun cli） — 供开发者本地执行 chartrun dry-run、chartrun preview 与 chartrun deploy。

极简技术栈（单人可维护）

层次  选型  选型理由
微内核 / CLI / MCP Go 1.24+ + Chi + oapi-codegen 单二进制分发，高并发提取，天然适合微内核 + 插件架构。
元数据与调度  SQLite（WAL 模式） + 内置轻量 Cron  零外部依赖，docker compose up 一条命令启动；底层走 Repository 接口，日后平滑切 PG。
联邦聚合与算子 嵌入式 DuckDB  进程内毫秒级完成多源 Parquet 联邦 Join 与标准清洗算子，无需部署 Trino/数仓。
长尾提取兜底  通用脚本提取器（Python / Shell） 吃掉第三方 API、ES、MongoDB、gRPC 等长尾源，遵守极简 I/O 契约即可接入。
出图与推送渲染 Headless Chromium（Go rod 池化）  渲染前端 /_internal/render-frame，保证 Web 预览与 Slack/飞书推送截图 100% 一致。
极简 Web 控制台  React 19 + Tailwind + shadcn/ui 仅做管理、预览、监控与配置；图表引擎采用 Recharts + Vega-Lite。


3. 多源统一抽象、工作区与高效运行机制

3.1 瘦身后的工作区结构（Workspace-as-Code）

砍掉重型表结构 YAML 抄写，保留极轻的“纠偏层”和可复用的“提取器层”：

workspace/
├── SKILL.md                     # 给 Coding Agent 的工作流铁律与红线约束
├── context/
│   ├── corrections.md           # 纠偏备忘录（记录源码里看不出来的历史脏数据与暗坑）
│   ├── cross_source_maps.yaml   # 跨源 Join 维度对齐字典（如渠道/国家别名映射）
│   └── rules/                   # 仅放 2–3 条高频共享 SQL 过滤宏
├── extractors/                  # 全局可复用参数化提取器（一次编写，多报表引用）
│   └── tiktok_ad_spend/
│       ├── extractor.yaml       # 声明入参（start_date, end_date）与输出 Schema
│       └── run.py               # 接收 --params-json 与环境变量凭据，输出标准 Parquet/JSONL
├── pipelines/
│   └── daily_channel_roi/
│       ├── manifest.yaml        # 多路 extracts + DuckDB 联邦加工 + 断言 + 图表绑定
│       ├── extract_orders.sql
│       └── chart.json
└── reports/
    └── daily_exec_brief.yaml    # 多图表组合布局、Cron 调度、Sensor 探针与推送配置


3.2 三档远程数据源接入（Agent 统一凭据代理）

Agent 永远拿不到真实明文密码，所有远程探查均通过 chartrun mcp 的凭据注入沙箱完成：

1. 原生结构化源（MySQL / PG / ClickHouse / SQLite / CSV）：MCP 转发至内网只读网关执行 SELECT（带 AST 拦截与 LIMIT 100）。
2. 声明式远程源（REST API / GraphQL / S3 / ES）：Agent 写 YAML 请求配置，网关注入加密 Header/Token/AKSK 发请求并脱敏截断返回。
3. 复杂长尾源（广告 API / MongoDB / 内部 gRPC）：Agent 读 SDK/文档写出 run.py，调 dry_run_extract，由 Chartrun 拉起受控子进程注入临时环境变量凭据，脱敏返回前 5 行样本供校验。

统一数据交换契约：所有数据源在离开 Extractor 边界时，全部流式归一化落盘为 6 类型标准 Parquet（string、int64、float64、bool、date、timestamp(UTC)），下游 DuckDB 彻底屏蔽数据源差异。

3.3 定时任务高效拉取的 5 项工程机制

1. 按天分区增量缓存：支持 partition_by: dt 与 immutable_after: 2d。跑近 30 天趋势时，前 28 天直接命中本地 Parquet 缓存（<5ms），仅向远程源拉取最近 2 天增量。
2. 同批次提取去重（Singleflight）：同一份 Report 或同一时间窗口的多张图共用相同 (source_ref, query_hash, params) 时，只向远程源拉取 1 次，Parquet 并行复用。
3. 并发扇出 + 分源限流：多路 extracts 通过 Go errgroup 并发拉取；每个 Source 独立配置最大并发数与 QPS 令牌桶，保护业务库与防第三方 API 限流。
4. 流式落盘防 OOM：游标流式读取 + 分块（每 10,000 行一个 RowGroup）直写 Parquet，单机内存稳定在几十 MB。
5. 强制源端下推：SKILL.md 与网关 max_rows 熔断倒逼 Agent 在源库先完成 WHERE 与 GROUP BY 预聚合，只拉聚合结果进 DuckDB 做跨源 Join。

4. 安全防线、三档发布与极简 Web 控制台

4.1 四层安全防线

⚬ 凭据物理隔离：数据库密码与 API Key 仅存服务端（AES-256-GCM 加密），本地 chartrun mcp 仅持短期只读 Token。
⚬ 只读强拦截：SQL AST 解析拦截所有 DML/DDL，强制只读事务、超时与行数熔断。
⚬ PII 出口脱敏：手机号、邮箱、身份证等敏感字段在返回给 Agent 上下文前自动掩码/哈希。
⚬ 写权限隔离：Agent 只能改本地文件，无权直接操作生产调度。

4.2 三档渐进发布（默认零 CI）

⚬ 默认模式（1–3 人）：本地预览无误后直接 chartrun deploy 推给服务端，自动生成不可变版本号（v1, v2…），支持一键回滚。
⚬ 轻量审批（Pro / 5–20 人）：chartrun deploy --draft 推送草稿，内网服务端渲染预览图并发链接到 Slack/飞书，Leader 点击确认上线（彻底避开外部 CI 连内网库难题）。
⚬ GitOps / CI（纯可选）：强合规团队可在自有内网 CI 里配一行 chartrun deploy，零额外开发成本。

4.3 极简 Web 控制台（4 大模块，坚决不做在线编辑）

为防止“网页改 SQL 导致与本地 Git/Agent 撕裂”并严控前端工作量，Web 端只做看、启停、回滚、推送和配数据源：

导航模块  核心页面与能力
1. 报表管理与预览  管理：Pipeline/Report 列表、一键启停、立即运行（Run Now）、历史版本一键回滚、推送渠道与时间微调、Pro 草稿验收。
预览：高清图表 + 折叠明细表与 CSV 导出、带参重跑、切换历史快照、推送卡片仿真预览（Chromium 实景出图）、草稿对比预览。
2. 运行监控与预警  Cron 定时任务执行流水、耗时与失败日志、Assertion 异常告警列表（同比/环比异动高亮）。
3. 数据源与安全 远程数据源凭据录入（AES 加密）、分源限流配置、PII 脱敏规则、签发本地 chartrun mcp 只读 Token。
4. 内部渲染画布 /_internal/render-frame（无边框纯画布，供本地 chartrun preview 与线上 Headless Chromium 截图复用）。

5. 独立开发者商业化方案（路径 A）

面向海外中小研发团队与独立开发者，采用 轻 Open-Core（Apache-2.0）+ 自托管 Pro License，避开多租户托管云的运维与合规深坑。

5.1 Core（开源免费）vs Pro（付费自托管）切分

维度  Community 开源免费版（GitHub 引流）  Pro 商业授权版（//go:build pro + 离线 Key）
核心能力  多源并行提取、分区缓存、DuckDB 联邦算子、chartrun mcp、CLI 预览与 deploy 包含全部免费版能力
协作与调度 单 Pipeline 手动重跑、基础 Cron、普通 Webhook  多图表 Report 网格编排、上游 readiness_sensor 探针、指数退避重试
触达与治理 Web 浏览、CSV 导出、版本回滚  Headless Chromium 高清 PNG/PDF 推送（Slack/飞书/Email）、deploy --draft 审批流、断言 warn 触发 BYOK 异动归因、PII 脱敏规则

5.2 定价与“商务延后”过渡策略

⚬ 定价锚点：买断制起步（含单实例永久使用 + 1 年更新），早鸟价 $79 / 正式价 $149。
⚬ 离线授权：采用 Ed25519 非对称签名 生成离线 License Key，公钥内置镜像，完全支持无外网内网环境。
⚬ 商务延后：前 4 周不折腾海外收款审核。先用 Pro Waitlist + GitHub Sponsors（国内前几单可用爱发电或私域转账 + 本地 CLI 30 秒签发 Key）验证真实付费意愿；拿到 3–5 个海外真实询单后再接 Lemon Squeezy / Paddle / Creem 自动发码。

6. 6 周单人落地实施路线图

全职开发周期约 6 周（业余时间按 1.8 倍拉长至 10–12 周）：

⚬ Phase 1：契约冻结与多源提取闭环
  第 1 周
  初始化 chartrun Monorepo；完成 backend/internal/contract/ 核心 Go 接口、SQLite 存储、AES 凭据加密、AST 只读防线，以及原生数据库 + HTTP + 通用 script 提取器与流式 Parquet 落盘。
⚬ Phase 2：DuckDB 联邦引擎、缓存与 CLI
  第 2 周
  实现多路并行 extracts、按天分区增量缓存与 singleflight 去重；接入嵌入式 DuckDB 联邦 SQL 与首批 7 个标准算子（project_map、dedupe、normalize_nulls、map_values、fill_date_gaps、top_n_with_others、derive_columns）、断言与 chartrun dry-run。
⚬ Phase 3：MCP 网关、SKILL.md 与极简控制台
  第 3 周
  实现 chartrun mcp 凭据注入沙箱与 PII 脱敏；编写标准 SKILL.md；完成 React 极简控制台（报表管理与预览、运行监控、数据源配置、内部渲染画布）与 chartrun preview / deploy。
⚬ Phase 4：Docker 极速体验包与种子验证
  第 4 周
  打包单机 docker-compose.yaml（内置模拟电商+广告多源 Demo 库）；邀请 3–5 位技术同行用 Claude Code / Codex 连真实业务源码试用，收集跨源 Join 与算子痛点并快速迭代。
⚬ Phase 5：Pro 商业特性与离线 License
  第 5 周
  用 Go Build Tags 隔离 Pro 模块；实现 Ed25519 离线授权；交付多图表 Report 调度、readiness_sensor、Headless Chromium 高清截图池、Slack/飞书/Email 推送与 deploy --draft 审批流。
⚬ Phase 6：60 秒 Demo 与海外社区冷启动
  第 6 周
  录制 60 秒一镜到底演示（Claude Code 读源码写多源管道 → 一键 deploy → 0 Token 150ms 跑出高清图表推 Slack）；发布 GitHub、Show HN、Reddit (r/selfhosted, r/dataengineering) 与 X，依据真实转化数据决定后续投入。