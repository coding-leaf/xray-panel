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
  - internal/service/backup_service.go
  - internal/service/ip_limit_service.go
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
- **防惊群 `RLock + singleflight + epoch` 范式**：`MonitorService.GetDashboardData`（2s TTL）、`SystemdSupervisor.GetStatus`（3s 节流缓存）、`ConfigService.ListInbounds` 本机 TCP 端口探测（按归一化地址去重 + `2s` `probeCacheMu`/`probeEpoch` 缓存，配置写入/重载/重启立即失效）、`NodeService.AuthenticateAgent`（30s `authCacheMu`）与 `NodeService.ListNodes` 冷缓存均在读锁快路径未命中后，于锁外合并回源并校验 `epoch` 防旧写覆新。
- **无竞态句柄读取与优雅停机**：`GRPCClient` 必须在锁内原子拷贝客户端句柄后解锁调用；`Telegram.Start`、`SendMessage` 与 `SendDocument`（60s 上传超时、50MB 上限与 HTML 转义）均通过浅拷贝 `*bot` 替换 `Client`，避免与并发长轮询竞争；`BackupService` 以 `TryLock` 互斥防热备重入（冲突返回 `ErrBackupInProgress` → HTTP `409`）；`GeoDataService` 绑定根生命周期上下文（`WithLifecycleContext`）并在停机阶段执行有界 `Shutdown(ctx)` 等待 `workerWG` 收敛。修改并发逻辑后须过 `CGO_ENABLED=1 mise x -- go test -race ./...`。
- **批量操作与纯远端用户跳过本机编译**：`UserService` 批量写操作在循环内仅同步 DB + gRPC，循环末尾统一执行 **1 次** `SaveConfigQuietly`；纯远端用户（`!needsMasterConfigSync`）写操作跳过 Master 本机 `config.json` 重编译。

---

## 2. 流量口径、安全基线与已知源码隐患

- **流量统计唯一口径**：`/dashboard` `totalUp`/`totalDown` 为全部现存入站（含禁用、排除 `api`）历史累计，严禁与用户累计相加或回落，严禁与主机物理网卡流量混用。
- **认证、核心路径锁定与网络边界**：
  - `PANEL_HOST` 默认 `127.0.0.1`（`CLI > ENV > Default`，用 `net.JoinHostPort` 去 IPv6 方括号）；改密强制 **`8..72` 字节**校验，改密/开关 2FA 递增 `TokenVersion`（写穿缓存防压 SQLite），登录/关 2FA 校验单调 `LastTOTPStep`，`Setup2FA` 密钥仅服务端 10m 托管；`/api/agent/*` 在 `AgentAuth` 前挂 `120-M` 限流 + 30s `authCacheMu` 0-DB 抗洪泛；CORS 默认同源无 `ACAO` 头，白名单剔除 `*`。
  - **1A 核心路径与只读状态键锁定**：`xray_bin_path`、`xray_config_path`、`xray_service_name` 与 `-xray-geodata-dir` / `XRAY_GEODATA_DIR`（`ResolveGeoDataDir` 解析）仅由 CLI/Env 决定；启动期 `config.ApplyLegacyCorePaths` 一次性兼容旧版 DB `settings` 遗留路径并打 `Warn` 告警及经 `legacy_path_keys` 透传前端迁移条；运行期 `SettingService` 静默忽略该 4 项、`jwt_secret` 与备份遥测键（`backup_last_sent_at`/`backup_last_error`/`backup_last_size`）写入，前置校验 `backup_tg_enabled`、`backup_tg_interval_hours`（`1..720`）、`ip_limit_auto_suspend`（默认 `"false"`）与 `ip_limit_suspend_minutes`/`ip_limit_alert_cooldown_minutes`（`1..1440`，非法返回 `400`），并对非空 `tg_bot_token` 做 `"********"` 脱敏往返。
  - **并发 IP 限制与全集群在线 IP 聚合**：`UserOnlineIPTracker` 按节点分源设 TTL（Master 60s / 远端 `max(3*interval, 180s)`）做全集群去重（API 展示上限 64 且保留精确 `OnlineIPCount`）；`IPLimitService` 默认仅告警（冷却防刷屏、Telegram 全量 HTML 转义），开启自动限流时写独立 `users.suspended_until`（不覆写 `enabled`）、立即移除本机 gRPC 并调 `InvalidateUsers()`，冷却到期自动恢复并记录审计日志；管理员启用用户（`SetUserEnabled`/`UpdateUser`/`BatchSetStatus`）或调用 `POST /api/users/:id/unsuspend` 均清零 `suspended_until`。
  - **SQLite 热备与只读校验边界**：`/api/backup/{status,download,telegram,verify}` 强挂管理员 JWT + `TokenVersion` 鉴权并强制 `Cache-Control: no-store`；导出通过 WriteDB `VACUUM INTO ?` 落盘 `0700` 临时目录 / `0600` 文件并 `defer os.RemoveAll` 清理；`VerifyBackup` 严守 10MB 请求体上限、64MB 解压上限（防 gzip 炸弹）、`SQLite format 3` 魔数与只读 DSN（`mode=ro&_pragma=query_only(1)`），恢复采用停服安全替换指引而非运行期热切双连接池。
  - **安全响应头与反代 IP 边界**：`router.go` 全局注入 `X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 与 `Content-Security-Policy`；`clientip.GetRealClientIP` 默认仅信任直连受信代理的 `X-Real-IP` / `X-Forwarded-For`，`CF-Connecting-IP` 仅在显式设置 `PANEL_TRUST_CF_HEADER=true` 时才优先采信；`clientip.ResolveRequestOrigin` 仅对受信代理采信 `X-Forwarded-Proto` / `X-Forwarded-Host` 并校验 Host 合法性（`handler_ticket.go` 已接入消除 Host 投毒风险）。
- **已知源码隐患（尚未修复，改动或部署时务必留意）**：
  1. **可配置信任代理未接线**：`clientip.SetTrustedProxyCIDRs` 目前仍无生产启动配置入口（默认仅信任 `127.0.0.1/8` 与 `::1/128`），非本机反代部署时会共享限流桶；`RemoteAddr == ""`（测试/特殊传输）仍放行转发头。
  2. **Telegram HTML 未全量转义**：`internal/adapter/telegram/notifier.go` 固定 `ParseMode = "HTML"`，但告警模板直接拼接 `Email`/`Description`/`SubState`/`DomainName` 未调 `html.EscapeString`（`alert_service.go` 与 `bot_commands.go` 节点相关路径已转义，但 `notifier.go` 仍有未转义路径）。

---

## 3. 物理防呆红线

- **面向前端的 JSON 切片禁序列化为 `null`**：`RoutingConfig.Rules`、`NodeDependencies.*`、`BackupVerifyResult.{MissingTables,RestoreSteps}`、`User.OnlineIPs` / `UserSpeedStatus.OnlineIPs` 等在边界归一化显式 `make([]T, 0)` 并配单测断言 `"[]"`；
- **关键协作者勿用可忽略 `.With...` 或允许 `nil` 掩盖路径**：核心依赖通过显式构造传入，避免静默空转。
