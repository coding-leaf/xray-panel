# Multi-Node Direct Agent & Traffic Failover (Parent Roadmap)

## Goal

在 **1GB RAM + 纯 Go + SQLite** 的极简硬件约束下，将 `xray-panel` 从「单机 JP 入口中转所有流量」演进为**「主机集中管理用户信息/开户 + 多机直连节点聚合分发 + 极薄 Agent 控制面 + 节点流量水位预警/熔断」**的大版本架构：当主机中转或任意节点接近/触及流量上限时，系统自动预警、摘流与熔断，确保用户可随时直接切换至其他机器的直连节点，不依赖单机中转，且第一时间兼容 Xray 最新协议参数。

## Confirmed Facts & Architectural Constraints

- **硬件与栈硬约束**：面板主机仅 **1GB 内存**，明确排除 MySQL / Redis / PHP / NestJS 等重型机场部署栈，严格保持纯 Go + SQLite（WAL、`SetMaxOpenConns(1)`）极简架构（参见 [codebase-audit.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-19-multi-node-direct-agent/research/codebase-audit.md)）。
- **单机中转现状**：现有系统无 `Node` 实体，`XrayCompiler` 仅编译单份本地 `config.json`（`internal/adapter/xray/compiler.go:79-279`），`SubRoute` 复用同一入口机的 `ExternalHost:Port` 经 `RouteID` 路由转发（`internal/protocol/node_converter.go:403-477`）。
- **协议与客户端策略**：
  - 优先采用 **Xray 最新协议与最新参数**，**天然不针对 Clash 妥协协议能力**（Clash/Mihomo 跟进 Xray 新参数滞后，不作为一等适配目标）；
  - 针对现网 Clash 直接拉取 `/sub/:token` 报错（`handler_sub.go:34-37` 无 UA 识别、`clash.go:46-49` 遇不兼容协议直接中断整份导出），在 M2 提供清晰降级/跳过或明确提示，以 Base64 / Raw / Sing-box 及 Xray 原生客户端（v2rayN / Shadowrocket / Happ 等）为一等公民。
- **开户与分发策略**：继续以**管理员后台（及 TG Bot）开户**为主，不引入重型商业支付/工单/开放注册；可选在 M4 增加轻量**邀请码自助开户**与极简用户状态页。
- **子代理模型偏好**：用户批准 `gemini 4 hy`（思考强度按复杂度自定，如 `gemini-4-hydrogen-medium` / `gemini-4-hydrogen-high`，精确模型 ID 经 Swarm 派发）。

## Requirements & Milestone Roadmap

### M1: 节点模型、Master 聚合控制面与极薄 Agent 核心（`11-19-m1-node-model-and-agent-sync`）
- 建立 `Node` 领域模型（兼容 `NodeID=0` 代表现有本机 Local Node，零破坏迁移现有数据）与 `Inbound.NodeID` 归属关联。
- 实现 Master 节点管理 REST API（CRUD、单节点独立高熵 Secret Token 签发/轮换）与**单接口聚合同步协议 `POST /api/agent/sync`**（`config_hash`/`users_hash` 内存缓存短路、`(node_id, batch_id)` 幂等批量累加用户与节点流量）。
- 交付独立极瘦 `cmd/agent` 二进制（剥离 Vue 前端、SQLite、Gin 与 TG Bot，目标运行内存 `<10MB`），运行官方原版 Xray 二进制，支持：
  - `xray run -test` 校验 + 原子配置替换 + 3s gRPC 探活 + 失败自动回滚；
  - 内存 diff 驱动的本机 gRPC 差量用户热更新（零断流）；
  - 流量本地断点暂存（防跨境超时丢账/双计）；
  - 主机资源与 `/proc/net/dev` 网卡流量采集；
  - 面板生成节点一键安装脚本。

### M2: 多机直连订阅聚合、客户端降级体验与节点管理前端 UI（`11-19-m2-direct-sub-aggregation-and-node-ui`）
- 改造 `SubService` 与 `protocol/node_converter`：聚合本机（现有中转/直连）+ 所有健康远端 `Node` 的直连入站，使每台远端机器以各自公网 Host/IP 独立直连节点呈现给用户，主机或任一节点故障时用户可直接切换直连节点。
- 优化订阅接口（UA 识别与不支持 Clash 的最新协议安全跳过/友好提示，杜绝导入崩溃）。
- 交付 Vue 3 前端「节点管理」页面（节点列表、心跳/资源状态、一键安装命令、入站节点归属绑定、节点流量概览）。

### M3: 节点月流量双口径统计、三级水位 TG 告警与自动摘流/硬熔断（`11-19-m3-node-quota-alert-and-circuit-breaker`）
- 为每个 `Node` 落地月流量上限、独立账单重置日、计费口径（双向合计 / 仅出站 / 出入取大 + 安全系数）及健康状态机（`healthy` / `draining` / `circuit_broken`）。
- 实现 80% TG 预警（含近 24h 耗尽预测）→ 90% 自动从订阅软摘流 → 95% 下发硬熔断指令（Agent 调 gRPC 移除业务入站 + 面板失联时本地按最后同步配额自治硬熔断）→ 账单日自动复位恢复。
- 扩展 TG Bot 节点运维指令（`/nodes`、手动摘流/恢复）。

### M4: 轻量邀请码自助开户与用户状态查询页（`11-19-m4-invite-code-onboarding`，可选增强）
- 复用 `TicketService` 高熵码与防爆破体系，支持管理员/TG 生成邀请码（绑定默认配额/有效期/节点权限），提供极简自助开户与用户用量/节点状态看板（无重型认证/支付商城）。

## Acceptance Criteria

- [ ] **AC-1 (M1)**：Master 可通过 API 管理 `Node` 与绑定远端 `Inbound`，现有单机（`NodeID=0`）数据与行为 100% 向下兼容；独立编译的 `cmd/agent` 可连入 Master 完成配置校验重载、gRPC 差量用户热更新及 `batch_id` 幂等流量上报，全量后端测试与构建通过。
- [ ] **AC-2 (M2)**：用户拉取订阅可同时获取本机线路与所有健康远端直连节点（各自公网 Host/IP，不经中转）；Clash/未知客户端拉取最新协议订阅不再整份崩溃；前端可完整管理节点并一键复制 Agent 部署命令。
- [ ] **AC-3 (M3)**：节点达到 80%/90%/95% 月流量水位时，按序触发 TG 预警、订阅自动摘流与 Agent 硬熔断（含面板失联本地自治熔断），账单重置日自动恢复上线。
- [ ] **AC-4 (M4)**：管理员生成的邀请码可在公开页完成限次自助开户并直接获得多机直连订阅与用量查看入口。

## Out of Scope

- 引入 MySQL / PostgreSQL / Redis / 消息队列等重型外部依赖。
- 商业机场商城（订单、支付网关、工单系统、开放无门槛注册）。
- 为迁就 Clash/Mihomo 滞后协议支持而降级 Xray 最新协议特性（不把 Clash 作为一等兼容目标）。
- 单机中转扩容 / 多跳链式转发编排（核心方向是直接分发多机直连节点）。
