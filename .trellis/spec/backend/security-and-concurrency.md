---
covers:
  - internal/service/config_service.go
  - internal/service/config_inbound.go
  - internal/service/config_routing.go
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
ignore:
  - "**/*_test.go"
---

# Security, Concurrency & Runtime Invariants

## 1. 并发与锁序红线

- **锁序铁律**：`ConfigService.mu`（`RWMutex`，内部互调走 `*Locked`）→ **`NodeService.mu`（叶锁）**，严禁反向持锁。
- **防惊群范式**：高频读缓存（Dashboard 2s、Supervisor 3s、本机端口探测 2s、Agent 鉴权 30s、节点列表）统一 `RLock` 快路径 → 锁外 `singleflight`（`DoChan` + `WithoutCancel`）→ `epoch` 校验防旧写覆新；并发改动必跑 `CGO_ENABLED=1 mise x -- go test -race ./...`。
- **句柄安全**：`GRPCClient` 锁内原子拷贝句柄后解锁调用；`Telegram` 通过浅拷贝 `*bot` 替换 `Client` 防与长轮询竞争；`UserService` 批量操作循环末尾统一 1 次 `SaveConfigQuietly`，纯远端用户跳过本机重编译。
- **入站改名 Saga 顺序与 `preNormalizeRouting` 防坑**：`ConfigService.UpdateInbound` 在 `ConfigService.mu` 内严守 `预读计算（用户 + 归属不变的远端 node.RoutingJSON）→ inboundRepo.Update → 用户级联 → 远端 UpdateNodeConfig → 失效受影响节点缓存（ConfigService.mu -> NodeService.mu）→ 本机重编译`；本机改名须在 `normalizeRoutingConfig`/`ensureSubRouteRules` **之前**经 `preNormalizeRouting` 钩子原位重写 `oldTag -> newTag`（避免回退规则被删后追加到底部丢失优先级），任一步失败用 `createCompensatingContext` 逆序回滚并重失效缓存。

## 2. 口径、安全边界与已知隐患

- **流量统计唯一口径**：`/dashboard` `totalUp`/`totalDown` 为全部现存入站（含禁用、排除 `api`）历史累计，严禁与用户累计或物理网卡流量混算。
- **1A 核心路径锁定与密钥脱敏**：`xray_bin_path`/`xray_config_path`/`xray_service_name`/`xray_geodata_dir` 仅由 CLI/Env 决定，运行期 `SettingService` 静默忽略上述 4 项、`jwt_secret` 及 `backup_last_*` 遥测键写入；密钥类设置（如 `tg_bot_token`）`GET` 返 `"********"`，`POST` 回传 `"********"` 保留原值、`""` 清空。
- **鉴权与限流**：改密 `8..72` 字节，改密/开关 2FA 递增 `TokenVersion`；IP 限流自动暂停写独立 `users.suspended_until`（不覆写 `enabled`）；SQLite 热备接口强制 `Cache-Control: no-store`，`VerifyBackup` 严守 10MB 请求体 + 64MB 解压上限 + `mode=ro`。
- **已知未修隐患（改动/部署须留意）**：
  1. `clientip.SetTrustedProxyCIDRs` 尚无生产启动配置入口（默认仅信回环），非本机反代部署会共享限流桶；
  2. `internal/adapter/telegram/notifier.go`（`ParseMode = "HTML"`）部分告警模板拼接字段未做 `html.EscapeString`。
- **JSON 非 `null` 切片**：面向前端的切片边界统一 `make([]T, 0)`，严禁序列化为 `null`。
