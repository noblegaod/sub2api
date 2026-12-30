<div align="center">

<img src="assets/logo.svg" alt="Sub2API" width="86" />

# Sub2API · noblegaod

**统一接入模型、管理订阅和额度，追踪每次请求实际使用的账号。**

[版本下载](https://github.com/noblegaod/sub2api/releases) · [部署说明](deploy/README.md) · [账号与会话](docs/account-lifecycle.md) · [CPR](https://github.com/noblegaod/codex-proxy-rs) · [协议与计费](README_CN.md) · [English](README_EN.md) · [日本語](README_JA.md)

</div>

本仓库以 `production` 为主分支。Sub2API 负责用户、团队、API Key、分组、订阅、计费与调度。可以直连上游账号，也可以把 OpenAI 请求送到独立的 **Codex Proxy RS（CPR）**，由 CPR 选择实际账号并维护会话绑定。两种接入方式可以并存。

## 从哪里开始

| 我想做什么 | 后台入口 | 可以看到或执行什么 |
| --- | --- | --- |
| 接入一个渠道 | 账号管理 → 添加账号 | OAuth、API Key、CPR 等方式；配置模型、分组、代理、优先级和并发。CPR 可以先建后分组。 |
| 判断哪些账号可用 | 智能运维 → 账号检测 | 可用并发、排队、5h / 7d 额度、最近 30 轮检测、降智率、首字耗时和 503 溯源。支持排序、单账号配置和批量检测。 |
| 对照用量与质量 | 账号管理 → 检测视图 | 复用账号列表的额度和性能信息，点击规则或单轮结果查看详情。未采集的额度与 0% 分开显示。 |
| 查某个人用了哪些账号 | 智能运维 → 用户会话管理 | 用户总览 → 会话列表 → 访问记录；按用户、会话、模型、渠道、实际账号或 IP 排查，关联用量、密钥与风控记录。 |
| 查账号为什么被停调 | 智能运维 → 质量运维 / 账号生命周期 | 查单轮样本、连续异常、冷却、恢复、每日产出、到期归档、同邮箱历史及指定账号的模型和端点分布。 |
| 处理授权异常 | 智能运维 → 凭证运营 | 查看授权状态与重登任务；已移交给 CPR 的授权应在 CPR 侧维护，避免两端同时刷新。 |
| 复盘渠道成本 | 智能运维 → 渠道配置 / 利润运维 | 上游池和共享并发、供应商余额、采购成本、渠道收入、分组倍率及用量折扣。 |
| 检查 WebSocket 连接质量 | 运维监控 → OpenAI WebSocket 连接池 | 展开查看前台连接复用、后台预热利用、获取失败与取消次数，以及握手和排队耗时分位数。 |

账号管理和账号检测共用[近 10 分钟健康分](docs/account-lifecycle.md#请求健康分与连接池)。高失败率冷却是可选保护，默认关闭；CPR 渠道只展示该项评分，不由该规则停调。

## 快速开始

### 下载发行包

在 [Releases](https://github.com/noblegaod/sub2api/releases) 选定版本，下载匹配系统和架构的压缩包，以及同一版本的 `checksums.txt`。预发布版请显式选取标签，不要用 `latest` 代替。解压后按 [部署说明](deploy/README.md) 准备 PostgreSQL、Redis 和持久化数据目录。

### 从源码启动本地开发环境

需要 Git、Docker 和 Compose。以下步骤在新的部署目录执行，不覆盖已有配置：

```bash
git clone --branch production https://github.com/noblegaod/sub2api.git
cd sub2api/deploy
cp .env.example .env
chmod 600 .env
mkdir -p data postgres_data redis_data
```

在 `.env` 中设置独立的 `POSTGRES_PASSWORD`、`JWT_SECRET` 和 `TOTP_ENCRYPTION_KEY`，后两项各用一次 `openssl rand -hex 32` 生成，升级时保留原值。检查端口、数据卷和代理设置，再从本地源码构建：

```bash
docker compose -f docker-compose.dev.yml up -d --build
docker compose -f docker-compose.dev.yml ps
```

已发布容器镜像时，可改用 [本地目录版 Compose](deploy/docker-compose.local.yml)，将 `sub2api` 的镜像固定到已发布的 `ghcr.io/noblegaod/sub2api:<版本号>`。只选择一种部署方式。首次安装后先检查 `/health` 和 `/readyz`，再创建分组、账号和一把测试 Key，验证模型清单及一次小请求。

### CPR 接入与会话续接

```text
客户端 → Sub2API（用户、Key、分组、模型权限、并发、计费）
              ├─ 直连上游账号
              └─ CPR 渠道 → 会话绑定 → 实际上游账号
```

1. 在 [CPR](https://github.com/noblegaod/codex-proxy-rs) 配置可用账号、路由范围和专用 Client Key。用户路由模式选择 Sub2API 用户。不要填写 CPR 管理密钥。
2. 在 Sub2API 添加 OpenAI → CPR，填写服务端可达的 Base URL（含 `/v1`）。固定容器地址 `http://codex-proxy-rs:8080/v1` 要求两端网络互通，并满足 [内部地址校验](backend/internal/service/cpr_link.go)。公网使用 HTTPS。
3. 将渠道绑定到测试组，检查用户 Key 允许的账号、分组和模型有交集。目录检查只能证明模型清单可读；验证推理与历史请使用实际用户 Key。
4. 需要平滑切换时，在 [智能会话分组配置](docs/account-lifecycle.md#cpr-智能会话分组切换) 中指定旧入口和智能入口。新会话按规则进入智能入口，已验证的响应归属优先。不要提前下线旧渠道。

**如何看懂换号：** 渠道编号是 Sub2API 账号，实际账号来自该请求的 CPR 路由记录。可用 `gateway.cpr_account_labels` 为完整 ID 配置显示名。展开多条路径可对照请求数、最近使用时间与完整 ID；缺少路由记录时不会用当前绑定倒推历史。

- **会话换号**：连续两次成功、时间不重叠的请求使用了不同的已确认账号。**重试换号**：同一请求的连续尝试换了账号。两种事件单独统计，点击标记可定位到具体请求。
- 只有存在证据时才展示失败状态码。仅看到渠道改变，不能断定被限流或账号失效。输入、缓存和压缩趋势也不等于模型实际记住的内容。
- 客户端应保留可重放的正常对话历史。`previous_response_id` 依赖原账号、连接或持久化状态，不能保证跨账号可用。不要在切换后盲目重发有副作用的工具操作。

## 网关排障

| 现象 | 优先检查 |
| --- | --- |
| `426 openai_websocket_ingress_prefer_http` | 旧版自动模式在仅有 HTTP 账号时会拒绝升级。客户端可改用 `POST /v1/responses` + SSE；本版本自动模式优先原生 WebSocket，无原生候选时可桥接 HTTP/SSE。显式禁用 WebSocket 时仍拒绝升级。 |
| `503 Service temporarily unavailable` | 先看失败阶段。路由阶段没有选中账号时，核对 Key 的账号白名单、当前组成员、模型映射和调度状态。若上游已收到请求，再查对应渠道的错误和容量。 |
| `400 session_history_unavailable` | 核对响应 ID、原渠道和历史可用范围。客户端持有完整历史时按协议重建请求；仅有失效指针时需新建会话。 |
| `429 api_key_queue_timeout` | 检查单把 Key 的在途请求和等待时长，再看用户与账号并发。调整等待上限不会增加上游容量。 |

## 核心功能

- **账号性能**：同时查看最近 30、60、180 分钟降智率，以及首字平均值和 P25。账号检测按每条规则最近 30 轮统计，和时间窗口径不同。
- **利润对账**：按日核对分组、钱包和定价维度的差异。升级至本版前请备份数据库，启动时将自动应用迁移 468–471。
- **QQ 群机器人**：支持群消息归档、手动管理及联网搜索。启用前请检查群消息记录范围和相关权限。

| 模块 | 功能与文档 |
| --- | --- |
| 模型与协议 | OpenAI Responses、Chat Completions、Anthropic、Gemini 及其他兼容平台；模型映射、复合渠道、优先调度、WebSocket / HTTP 桥接、工具历史与压缩。[Excel / BPS](docs/excel-bps.md) · [上下文恢复](docs/openai-agent-continuation.md) |
| 账号与质量 | 生命周期、账号检测、状态探针、质量规则、调度保护、批量操作、供应商与日报。观察规则和会触发调度操作的规则需分别配置。[质量运维](docs/account-quality-operations.md) · [性能阈值](docs/account-performance-monitor.md) · [凭证运营](docs/account-token-guard.md) |
| 用量与账务 | Token、缓存、服务档位、图片和视频计费，订阅与余额、API Key 配额变动、折扣快照、供应商结算。[媒体生成](docs/media-generation.md) · [支付接入](docs/PAYMENT_CN.md) · [BEpusdt](docs/BEPUSDT_PAYMENT.md) |
| 团队与站点 | 团队成员与共享钱包、配额、分站品牌与域名、分组授权与加价、佣金账本、供应商门户、客户工单和内置 WebUI。 |
| 运行与审计 | 请求日志、IP 风控、内容审查、错误告警、受控 AI 运维、代理出口、负载均衡与节点排空。[错误报表](docs/ops-alert-error-report.md) · [AI 运维](docs/ai-ops-codex.md) · [多机部署](deploy/traffic/README.md) |

### 首次初始化管理员

全新自动安装时，`ADMIN_EMAIL` 和 `ADMIN_PASSWORD` 留空会生成随机登录邮箱和密码，可从首次启动日志中的 `Generated admin` 获取。显式指定时，邮箱必须符合登录格式，密码必须为 8–72 字节。已有管理员或已有用户的部署跳过创建与此项校验。详细配置见 [部署说明](deploy/README.md)。

## API Key 并发等待队列

当 API Key 设置了大于 `0` 的 `concurrency_limit` 时，达到上限后的新请求会在原连接上等待空闲槽位。默认值 `0` 不增加 Key 级并发限制。等待策略是全局配置，进程启动时读取：

```yaml
gateway:
  api_key_queue:
    max_waiting: 5
    timeout_seconds: 30
```


| 环境变量                                | 默认值 | 说明                                                   |
| --------------------------------------- | ------ | ------------------------------------------------------ |
| `GATEWAY_API_KEY_QUEUE_MAX_WAITING`     | `5`    | 每个受限 Key 允许额外等待的请求数；`0` 关闭 Key 排队。 |
| `GATEWAY_API_KEY_QUEUE_TIMEOUT_SECONDS` | `30`   | 单个请求最长等待秒数，必须为正整数。                   |

- 等待名额按 Key 独立计算，不保证 FIFO；`concurrency_limit: 0` 的 Key 不进入队列。
- 队列用于 HTTP/SSE、OpenAI Responses WebSocket 每轮请求和 Live 创建的 Key 准入，与用户级、账号级等待限制独立。
- 等待期间复核 Key、用户及当前请求的模型/能力权限。Key 换组、平台或计费模式变化返回可重试的 `503` / `API_KEY_GROUP_CHANGED`。WebSocket 鉴权/权限失败以 `1008` 关闭，容量或临时服务错误以 `1013` 关闭。
- 关闭排队时达到上限返回 `429` / `gateway_concurrency_limit`；队列满返回 `429` / `api_key_queue_full`；等待超时返回 `429` / `api_key_queue_timeout`。
- 两个配置值必须为整数；负数、小数、非法字符串或超出范围会阻止启动。即使关闭排队，超时也必须为正数。
- 修改 Compose `.env` 后需要重建容器以更新环境变量。调大等待时间时，需要确认客户端及反向代理的首字节超时。
- 升级自动应用 `237_add_api_key_concurrency_limit.sql`，旧 Key 默认为 `0`。回退二进制不会撤销数据库新增字段。

### 中转 API Key 的上游 429

- OpenAI 平台普通 API Key 收到上游 429 时，使用管理端已有的“429 兜底冷却”设置（默认启用、5 秒），不再把透传的 ChatGPT/Codex 周窗口、`resets_at` 或使用率快照写成整个 Key 的配额状态。关闭该设置时不新增本地兜底冷却，上游错误仍按原有响应与故障转移逻辑处理。
- OAuth / Setup Token 保留真实配额窗口；Ollama Cloud、国产供应商和 OpenCode Go 的已识别专用配额逻辑，以及池模式、自定义错误策略和显式临时停调规则，仍按原有优先级处理。
- 管理端测试 API Key 时，不再用透传的 ChatGPT 429 重置时间更新 Key 的调度状态。升级不会自动清理此前已写入的长冷却；核实状态后可使用管理端恢复功能处理。

## 开发与发布

源码以 `production` 为准。前端使用 Node.js 22 和 pnpm 9；后端版本以 [go.mod](backend/go.mod) 为准。以下命令从仓库根目录执行：

```bash
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend run build
bash deploy/web-chat/build.sh backend/internal/web/dist/chat
go -C backend build -tags embed -o sub2api ./cmd/server
```

前端构建产物嵌入服务端，工作台构建需要独立的网络与内存预算。修改依赖注入后运行 `go -C backend generate ./cmd/server`。贡献前请阅读 [工程约定](AGENTS.md) 和 [贡献指南](CONTRIBUTING.md)。

1. **准备版本**：将 [VERSION](backend/cmd/server/VERSION) 设为不含 `v` 的版本号，在同一提交创建对应的 `vX.Y.Z` 附注标签。预发布使用 `vX.Y.Z-noblegaod.N`。
2. **构建与校验**：[Release 工作流](.github/workflows/release.yml) 支持手动 dry run；完整模式构建 Linux 和 macOS 的 amd64、arm64 包及 Windows amd64 包，校验产物后发布校验和与容器镜像。实际产物以对应版本页面和 [工作流记录](https://github.com/noblegaod/sub2api/actions/workflows/release.yml) 为准。[构建规则](.github/release-tools/README.md)
3. **升级前**：备份数据库、配置和持久化目录，核对 [SQL 迁移](backend/migrations)；`sub2api -check-migrations` 用于只读核对。镜像或二进制回退不会自动撤销数据库变化。多节点部署请先核对 [会话归属](docs/multi-host-session-owner.md)。

## 来源与许可

WebSocket 连接池观测、账号健康分和流式错误归因参考 [zuchengchen/sub2api · main-czc](https://github.com/zuchengchen/sub2api/tree/5b976b4a228634d4e903b0fbe89bc8fe378d4568)，按本站调度、权限与日志模型适配。`reference/zuchengchen-main-czc` 保存原版代码供对比，部署请使用 `production` 或本仓库发行标签。

本版本由 [noblegaod](https://github.com/noblegaod/sub2api) 独立维护，合入 [ranxi2001/sub2api](https://github.com/ranxi2001/sub2api) 的生产分支，并按兼容性移植 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) 的更新。账号生命周期与检测参考 [ZluxYao/sub2api-z](https://github.com/ZluxYao/sub2api-z)，移植范围见 [账号运维文档](docs/account-lifecycle.md)。

本项目采用 [GNU LGPL v3.0](LICENSE) 或更高版本。第三方组件另见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) 与 [LICENSES](LICENSES)。

Copyright (c) 2026 Wesley Liddick
