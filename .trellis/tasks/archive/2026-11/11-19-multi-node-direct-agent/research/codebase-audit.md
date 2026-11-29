# xray-panel 代码库现状深度调研报告

> 调研目标：为「多机直连节点 + 轻量 Agent + 节点流量水位告警/熔断 + 用户注册/分发/统计」大版本规划提供基于源码与 `.trellis/spec/` 的一手事实依据。

---

## 1. 当前架构与“单机 JP 中转”成因

### 1.1 模块边界与入口
本项目无 `cmd/` 目录，主入口位于根目录 [`main.go`](file:///d:/code/Workspace/xray-panel/main.go#L37-L262)，采用纯 Go 单体二进制（`//go:embed all:web/dist` 内嵌前端）：
- **`internal/config`** ([`config.go`](file:///d:/code/Workspace/xray-panel/internal/config/config.go#L11-L67)): 启动参数与环境变量装载（`ListenPort` 默认 `9000`、`XrayGRPCAddr` 默认 `127.0.0.1:8080`、`XrayConfigPath`、`DBPath` 默认 `data/panel.db`、`ServiceName` 默认 `xray`）。
- **`internal/domain`**: 纯领域模型与仓储接口（`User`, `Inbound`, `Outbound`, `RoutingConfig`, `TrafficLog`, `Ticket`, `Setting`, `AdminUser`, `AuditLog`, `ConfigSnapshot`），无外部副作用。
- **`internal/service`**: 跨领域用例编排（`UserService`, `ConfigService`, `SubService`, `AlertService`, `TicketService`, `AuthService`, `MonitorService`, `RealityMonitorService`, `SettingService`, `LogService`, `GeoDataService`, `AuditLogService`）。
- **`internal/adapter`**:
  - `xray/`: 本地 Xray-core 生命周期与配置管理（`XrayCompiler`, `ConfigManager`, `SystemdSupervisor`, `GRPCClient`, `Manager`）。
  - `repository/`: GORM + 纯 Go SQLite（`github.com/glebarez/sqlite`）仓储实现。
  - `monitor/`: 基于 `gopsutil/v3` 的**本机** CPU/内存/磁盘/网络监控。
  - `telegram/`: Telegram Bot 交互与告警推送。
  - `reality/`: REALITY 目标探测与健康度评估。
- **`internal/delivery`**:
  - `http/`: Gin HTTP REST API、公开订阅 `/sub/:token`、凭据兑换 `/api/portal/claim` 与 SPA 托管。
  - `cron/`: `TrafficSyncJob`（5s 流量轮询 + 5m 告警与月重置）与 `RealitySyncJob`（12h 探测）。
- **`internal/protocol` & `internal/sub`**: 协议解析/链接格式化及订阅导出（Base64 / Raw / Clash / Sing-box）。
- **`internal/app`** ([`service.go`](file:///d:/code/Workspace/xray-panel/internal/app/service.go#L11-L13)): `Service` 契约，由 [`main.go`](file:///d:/code/Workspace/xray-panel/main.go#L193-L223) 通过 `errgroup.WithContext` 统一编排启停。
- **`web/src/`**: Vue 3 + Tailwind CSS + Vite 扁平架构，无 Pinia/Vuex，路由见 [`web/src/router/index.ts`](file:///d:/code/Workspace/xray-panel/web/src/router/index.ts#L17-L31)。

### 1.2 Xray-core 与入站/出站管理机制
- **单机本地进程控制**:
  - 配置编译：[`XrayCompiler.Compile`](file:///d:/code/Workspace/xray-panel/internal/adapter/xray/compiler.go#L79-L279) 将数据库中的 `Inbound`、`User` 与配置文件中的 `Outbound`、`Routing`、`DNS` 编译为**单份本地 `config.json`**，并强制注入监听 `127.0.0.1:8080` 的 `api` (`dokodemo-door`) 入站。
  - 进程托管：[`SystemdSupervisor`](file:///d:/code/Workspace/xray-panel/internal/adapter/xray/supervisor.go#L15-L153) 通过本机 `systemctl restart/reload <serviceName>` 启停 Xray。
  - 热更新与统计：[`GRPCClient`](file:///d:/code/Workspace/xray-panel/internal/adapter/xray/grpc_client.go#L18-L95) 直连本地 `127.0.0.1:8080` 调用 Xray `HandlerService`（`AddUser`/`RemoveUser`）和 `StatsService`（`QueryTrafficStats`）。
- **入站与出站/路由模型**:
  - `Inbound` 存储在 SQLite 表中（[`inbound.go`](file:///d:/code/Workspace/xray-panel/internal/domain/inbound.go#L9-L34)），包含 `ExternalHost`、`ExternalPort`、`RouteID`、`SubRoutesJson`。
  - `Outbound` 与 `RoutingConfig` 无独立数据库表，由 [`ConfigService`](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L37-L67) 读写本地 `config.json` 并通过 `ConfigSnapshot` 做版本快照。

### 1.3 为什么当前是“单机 JP 中转所有”
1. **无 `Node` / `Server` / `Agent` 抽象**：整个系统假定面板与唯一一台 Xray-core 同机部署，所有统计、启停、配置下发均指向本机 `127.0.0.1`。
2. **分流线路（`SubRoute`）本质是单入口复用**：
   - [`SubRoute`](file:///d:/code/Workspace/xray-panel/internal/domain/inbound.go#L37-L45) 定义在单个 `Inbound` 下，将 `RouteID`（16 位整型）映射到 `OutboundTag`。
   - 订阅转换 [`InboundsToNodeConfigsWithDefaultFP`](file:///d:/code/Workspace/xray-panel/internal/protocol/node_converter.go#L403-L477) 在生成多条线路节点时，**全部复用同一个 `Inbound` 的 `ExternalHost`（或全局 `sub_domain`/`public_url`）和端口**，仅通过 `ApplyVlessRouteToUUID` 修改 VLESS UUID 第 3 组编码 `sr.RouteID`。
   - 所有用户流量先进入这台入口机（JP），再由本地 Xray `RoutingRule.VlessRoute`（[`outbound.go`](file:///d:/code/Workspace/xray-panel/internal/domain/outbound.go#L20)、[`compiler.go`](file:///d:/code/Workspace/xray-panel/internal/adapter/xray/compiler.go#L238)）转发到 `OutboundTag`（如落地机出站或 `direct`）。

---

## 2. 用户、认证、注册与订阅体系现状

### 2.1 用户模型与数据库 Schema
- **SQLite 配置** ([`sqlite_db.go`](file:///d:/code/Workspace/xray-panel/internal/adapter/repository/sqlite_db.go#L27-L51)): 纯 Go SQLite（WAL 模式，`SetMaxOpenConns(1)`），共 8 张表：`User`、`Inbound`、`TrafficLog`、`ConfigSnapshot`、`Setting`、`AdminUser`、`Ticket`、`AuditLog`。
- **用户模型** ([`domain.User`](file:///d:/code/Workspace/xray-panel/internal/domain/user.go#L9-L34)):
  - 身份与凭据：`ID`、`UUID`、`Email`（唯一）、`SubToken`（唯一）、`Flow`、`Remark`。
  - 权限绑定：`InboundTags`（逗号分隔的入站 Tag 列表；`SubRoute` 另有 `AllowedUsers` 按 Email 白名单控制）。
  - 配额与周期：`TotalBytes`（0 不限）、`UpBytes`、`DownBytes`、`ExpireTime`（毫秒时间戳）、`ResetDay`（1-31，0 不重置）、`LastResetMonth`（`YYYYMM`）、`IPLimit`、`Enabled`。
  - 活跃判断：[`User.IsActive()`](file:///d:/code/Workspace/xray-panel/internal/domain/user.go#L78-L89) = `Enabled && !IsTrafficExceeded() && !IsExpired()`。

### 2.2 认证、注册与自助门户现状
- **仅管理员后台**：[`AuthService`](file:///d:/code/Workspace/xray-panel/internal/service/auth_service.go#L48-L88) 仅服务 `AdminUser` 表（bcrypt + 可选 TOTP 2FA，签发 7 天 JWT）；管理 API 全部受 `middleware.JWTAuth` 保护（[`router.go`](file:///d:/code/Workspace/xray-panel/internal/delivery/http/router.go#L83-L160)）。
- **无用户注册与登录体系**：无普通用户账号密码、无开放注册接口、无邀请码模型、无用户自助面板（用量/节点/续费查看）。
- **现有分发机制（提取码 Portal）**：管理员在后台为已创建的用户生成 6 位 Crockford Base32 一次性/限次 [`Ticket`](file:///d:/code/Workspace/xray-panel/internal/domain/ticket.go#L6-L14)，用户访问公开页面 `/portal` 调用 `POST /api/portal/claim`（[`router.go`](file:///d:/code/Workspace/xray-panel/internal/delivery/http/router.go#L76-L80)，[`ticket_service.go`](file:///d:/code/Workspace/xray-panel/internal/service/ticket_service.go#L49-L64)）兑换 `EmergencyNodes` 链接与 `SubscriptionURL`。

### 2.3 订阅生成接口与策略组模板
- **接口与限流**：[`SubHandler.GetSubscription`](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_sub.go#L22-L82) 暴露 `GET /sub/:token` 与 `GET /sub?token=...`（及 `/api/sub...`），限流 60 次/分钟/IP（[`router.go`](file:///d:/code/Workspace/xray-panel/internal/delivery/http/router.go#L61-L73)）。
- **响应头**：自动注入 `Subscription-Userinfo`（`upload=...; download=...; total=...; expire=...`）、`Profile-Update-Interval`、`Profile-Title` 与禁缓存头。
- **格式支持** ([`exporter.go`](file:///d:/code/Workspace/xray-panel/internal/sub/exporter.go#L13-L80)):
  - `base64` / `b64`（默认，兼容 v2rayN）与 `raw` / `plain` / `links`（[`base64.go`](file:///d:/code/Workspace/xray-panel/internal/sub/base64.go#L12-L48)）。
  - `clash` / `clash-meta` / `mihomo`（[`clash.go`](file:///d:/code/Workspace/xray-panel/internal/sub/clash.go#L71-L96)）：生成 `PROXIES` (`select`) 与 `AUTO` (`url-test`, `interval: 300`) 策略组，规则固定 `MATCH,PROXIES`。
  - `sing-box` / `singbox`（[`singbox.go`](file:///d:/code/Workspace/xray-panel/internal/sub/singbox.go#L48-L81)）：生成 `select` 与 `auto` (`urltest`, `interval: 3m`) 出站。
- **虚拟信息节点**：[`buildVirtualInfoNodes`](file:///d:/code/Workspace/xray-panel/internal/service/sub_service.go#L31-L64) 在全量订阅顶部注入公告、剩余流量、到期时间 3 个虚拟 `trojan` 节点（`127.0.0.1:10000`）。

---

## 3. 流量统计、配额控制与告警体系现状

### 3.1 流量采集与持久化
- **采集频率与方式**：[`TrafficSyncJob`](file:///d:/code/Workspace/xray-panel/internal/delivery/cron/traffic_sync.go#L47-L60) 默认每 **5 秒** 调用本地 `xrayManager.QueryTrafficStats(ctx, true)`（查询增量并重置 Xray 内存计数器）。
- **事务落盘**：[`syncOnce`](file:///d:/code/Workspace/xray-panel/internal/delivery/cron/traffic_sync.go#L199-L234) 通过 `TrafficBatchRepository.BatchSyncTraffic` 在单事务内批量累加 `User.UpBytes/DownBytes`、`Inbound.UpBytes/DownBytes` 与按天聚合的 `TrafficLog`（[`traffic.go`](file:///d:/code/Workspace/xray-panel/internal/domain/traffic.go#L20-L28)，保留 180 天），同时更新内存实时速率 `BatchUpdateUserRuntimeSpeeds`。

### 3.2 配额踢人、月度重置与 Telegram 告警
- **用户超限/过期自动踢人**：`BatchSyncTraffic` 完成后，[`removeInactiveUserFromXray`](file:///d:/code/Workspace/xray-panel/internal/delivery/cron/traffic_sync.go#L300-L313) 检查 `!user.IsActive()`，立即调用 `xrayManager.RemoveUser` 将其从本地 Xray 所有授权入站剔除。
- **用户月度流量重置**：后台协程每 **5 分钟** 调用 [`UserService.CheckAndResetMonthlyTraffic`](file:///d:/code/Workspace/xray-panel/internal/service/user_service.go#L895-L951)，按 `ResetDay`（支持短月份自适应及 `LastResetMonth` 防重）清零流量并将活跃用户重新 `AddUser` 回 Xray。
- **Telegram Bot 与告警**：
  - [`AlertService`](file:///d:/code/Workspace/xray-panel/internal/service/alert_service.go#L47-L150) 每 5 分钟巡检：用户流量 `>= 80%`（24h 冷却）、本机 CPU `> 90%` / 内存 `> 90%` / 磁盘 `> 85%`（1h 冷却）、证书剩余 `<= 15 天`。
  - [`BotHandler`](file:///d:/code/Workspace/xray-panel/internal/adapter/telegram/bot.go#L74-L87) 支持管理员命令 `/status`、`/user`、`/adduser`、`/traffic`、`/sub`、`/restart`、`/menu`、`/help`。

### 3.3 轻量化与外部依赖现状
- **外部依赖** ([`go.mod`](file:///d:/code/Workspace/xray-panel/go.mod#L5-L19)): 纯 Go + SQLite（`glebarez/sqlite`），无 Redis、MySQL、PostgreSQL 或外部 MQ；内存缓存使用自研轻量泛型 [`pkg/cache`](file:///d:/code/Workspace/xray-panel/internal/pkg/cache/cache.go)。

### 3.4 改造复用点与最大缺口
- **可复用基座**:
  - `internal/protocol` + `internal/sub`（多格式订阅/Clash `url-test` 与 Sing-box `urltest` 模板已就绪，扩展为多机直连节点后可直接利用客户端自动测速/故障转移）。
  - `internal/adapter/telegram`（Bot 通知与命令框架成熟，可直接扩展节点水位告警与人工干预指令）。
  - `internal/service/ticket_service.go`（高熵提取码与防爆破缓存可复用于用户自助注册/邀请码或节点接入引导）。
  - `internal/adapter/xray`（`XrayCompiler`、`GRPCClient`、`SystemdSupervisor` 可下沉/复用为轻量 Node Agent 的核心执行引擎）。
- **最大缺口**:
  1. **缺少多节点领域模型与 Agent 控制面**：无 `Node` 表（Host/IP、地区、月流量上限、账单日、已用流量、心跳状态、水位状态 `healthy/draining/circuit_broken`）及 Master-Agent 安全通信/同步协议。
  2. **缺少节点级流量水位告警与自动摘流/熔断闭环**：当前仅监控**单用户**配额与本机 CPU/内存/磁盘，无**单节点总流量**统计（含 Xray 流量或网卡级流量）、预警阈值（如 80%/90%）与自动从订阅摘流（软摘流）/停机（硬熔断）机制。
  3. **缺少用户注册与自助门户**：仅支持管理员建号 + 6 位 Ticket 兑换，无用户注册/邀请码/登录/自助订阅与用量查询页面。

---

## 4. 候选 `.trellis/spec/` 文档清单

供后续 `implement.jsonl` / `check.jsonl` 编排引用：
- `d:\code\Workspace\xray-panel\.trellis\spec\backend\index.md` — 后端分层架构拓扑、版本四处同步事实源与规范总索引。
- `d:\code\Workspace\xray-panel\.trellis\spec\backend\directory-structure.md` — Go 包目录边界、`internal/` 各层职责与调用链约束。
- `d:\code\Workspace\xray-panel\.trellis\spec\backend\database-guidelines.md` — 纯 Go SQLite（WAL、`SetMaxOpenConns(1)`）、GORM 事务与并发安全规范。
- `d:\code\Workspace\xray-panel\.trellis\spec\backend\error-handling.md` — 显式错误传播、禁止静默吞错与 HTTP 状态码映射规范。
- `d:\code\Workspace\xray-panel\.trellis\spec\backend\quality-guidelines.md` — 并发互斥、goroutine 生命周期安全与 KISS 反过度设计红线。
- `d:\code\Workspace\xray-panel\.trellis\spec\backend\logging-guidelines.md` — `slog` 结构化日志规范与敏感凭据脱敏防线。
- `d:\code\Workspace\xray-panel\.trellis\spec\frontend\index.md` — 前端技术栈（Vue 3 + Tailwind + Vite）、零 Pinia Store 规范与嵌入构建约定。
- `d:\code\Workspace\xray-panel\.trellis\spec\frontend\directory-structure.md` — `web/src/` 目录划分、领域 `composables/` 与状态管理约定。
- `d:\code\Workspace\xray-panel\.trellis\spec\frontend\api-and-dataflow.md` — axios 单例、Bearer 鉴权、401 处理与 mock 分流规范。
- `d:\code\Workspace\xray-panel\.trellis\spec\frontend\components-and-routing.md` — SFC `<script setup lang="ts">`、路由表守卫与 UI 组件体系。
- `d:\code\Workspace\xray-panel\.trellis\spec\frontend\quality-guidelines.md` — 前端 `npm run build` / `vue-tsc` 门禁与安全自毁防线。
- `d:\code\Workspace\xray-panel\.trellis\spec\guides\cross-layer-thinking-guide.md` — 跨层（DB/Service/HTTP/Frontend）数据流与契约一致性检查清单。
- `d:\code\Workspace\xray-panel\.trellis\spec\guides\code-reuse-thinking-guide.md` — 代码复用与消除重复逻辑指导原则。
