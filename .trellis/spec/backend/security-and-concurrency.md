---
covers:
  - internal/service/config_service.go
  - internal/service/user_*.go
  - internal/service/auth_service.go
  - internal/service/setting_service.go
  - internal/service/monitor_service.go
  - internal/service/geodata_service.go
  - internal/service/alert_service.go
  - internal/service/audit_log_service.go
  - internal/service/ticket_service.go
  - internal/adapter/telegram/**
  - internal/adapter/monitor/**
  - internal/pkg/clientip/**
  - internal/pkg/jwt/**
  - internal/pkg/totp/**
  - internal/pkg/cache/**
  - internal/pkg/jsonc/**
watch:
  - internal/service/config_service.go
  - internal/service/setting_service.go
  - internal/service/auth_service.go
  - internal/pkg/clientip/clientip.go
ignore:
  - "**/*_test.go"
---

# Security, Concurrency & Runtime Invariants

> 并发防惊群、安全边界、流量统计唯一口径、已知源码隐患与物理防呆红线（实行合并替换制）。

---

## 1. 并发、防惊群与优雅停机

- **读写锁与 Saga 守卫**：`ConfigService` 的 `Read → Modify → Compile → Write` 由 `ConfigService.mu`（`sync.RWMutex`：只读路径持 `RLock`，写路径持 `Lock`，内部互调走 `*Locked` 防自死锁）保护，且 `CreateInbound`/`UpdateInbound`/`DeleteInbound` 遵循 Saga 补偿（`DeleteInbound` 级联清理受影响用户标签后再编译）；跨服务锁序固定为 **`ConfigService.mu → NodeService.mu`**，严禁反向持锁。
- **防惊群 `RLock + singleflight + epoch` 范式**：`MonitorService.GetDashboardData`（2s TTL）、`SystemdSupervisor.GetStatus`（3s 节流缓存）、`NodeService.AuthenticateAgent`（30s `authCacheMu`）与 `NodeService.ListNodes` 冷缓存均在读锁快路径未命中后，于锁外通过 `singleflight` 合并回源（`context.WithoutCancel` 有界超时）并校验 `epoch` 防旧写覆新。
- **无竞态句柄读取与优雅停机**：`GRPCClient` 必须在锁内原子拷贝客户端句柄后解锁调用；`Telegram.Start` 通过 `pollBot := *bot` 浅拷贝替换长轮询 `Client`，避免与并发 `SendMessage` 竞争；`GeoDataService` 绑定根生命周期上下文（`WithLifecycleContext`）并在停机阶段执行有界 `Shutdown(ctx)` 等待 `workerWG` 收敛。修改并发逻辑后须过 `CGO_ENABLED=1 mise x -- go test -race ./...`。
- **批量操作与纯远端用户跳过本机编译**：`UserService` 批量写操作在循环内仅同步 DB + gRPC，循环末尾统一执行 **1 次** `SaveConfigQuietly`；纯远端用户（`!needsMasterConfigSync`）写操作跳过 Master 本机 `config.json` 重编译。

---

## 2. 流量口径、安全基线与已知源码隐患

- **流量统计唯一口径**：`/dashboard` `totalUp`/`totalDown` 为全部现存入站（含禁用、排除 `api`）历史累计，严禁与用户累计相加或回落，严禁与主机物理网卡流量混用。
- **认证、核心路径锁定与网络边界**：
  - `PANEL_HOST` 默认 `127.0.0.1`（`CLI > ENV > Default`，用 `net.JoinHostPort` 去 IPv6 方括号）；改密强制 **`8..72` 字节**校验，改密/开关 2FA 递增 `TokenVersion`（写穿缓存防压 SQLite），登录/关 2FA 校验单调 `LastTOTPStep`，`Setup2FA` 密钥仅服务端 10m 托管；`/api/agent/*` 在 `AgentAuth` 前挂 `120-M` 限流 + 30s `authCacheMu` 0-DB 抗洪泛；CORS 默认同源无 `ACAO` 头，白名单剔除 `*`。
  - **1A 核心路径只读锁定**：`xray_bin_path`、`xray_config_path`、`xray_service_name` 与 `-xray-geodata-dir` / `XRAY_GEODATA_DIR`（`ResolveGeoDataDir` 解析）仅由 CLI/Env 决定；启动期 `config.ApplyLegacyCorePaths` 一次性兼容旧版 DB `settings` 遗留路径并打 `Warn` 告警及经 `legacy_path_keys` 透传前端迁移条；运行期 `SettingService` 静默忽略该 4 项与 `jwt_secret` 写入，并对非空 `tg_bot_token` 做 `"********"` 脱敏往返。
  - **安全响应头与反代 IP 边界**：`router.go` 全局注入 `X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 与 `Content-Security-Policy`；`clientip.GetRealClientIP` 默认仅信任直连受信代理的 `X-Real-IP` / `X-Forwarded-For`，`CF-Connecting-IP` 仅在显式设置 `PANEL_TRUST_CF_HEADER=true` 时才优先采信；`clientip.ResolveRequestOrigin` 仅对受信代理采信 `X-Forwarded-Proto` / `X-Forwarded-Host` 并校验 Host 合法性（`handler_ticket.go` 已接入消除 Host 投毒风险）。
- **已知源码隐患（尚未修复，改动或部署时务必留意）**：
  1. **可配置信任代理未接线**：`clientip.SetTrustedProxyCIDRs` 目前仍无生产启动配置入口（默认仅信任 `127.0.0.1/8` 与 `::1/128`），非本机反代部署时会共享限流桶；`RemoteAddr == ""`（测试/特殊传输）仍放行转发头。
  2. **Telegram HTML 未全量转义**：`internal/adapter/telegram/notifier.go` 固定 `ParseMode = "HTML"`，但告警模板直接拼接 `Email`/`Description`/`SubState`/`DomainName` 未调 `html.EscapeString`（`alert_service.go` 与 `bot_commands.go` 节点相关路径已转义，但 `notifier.go` 仍有未转义路径）。

---

## 3. 物理防呆红线

- **面向前端的 JSON 切片禁序列化为 `null`**：`RoutingConfig.Rules`、`NodeDependencies.*` 等在边界归一化显式 `make([]T, 0)` 并配单测断言 `"[]"`；
- **关键协作者勿用可忽略 `.With...` 或允许 `nil` 掩盖路径**：核心依赖通过显式构造传入，避免静默空转。
