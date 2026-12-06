---
covers:
  - internal/adapter/repository/**
  - internal/delivery/cron/**
watch:
  - internal/adapter/repository/sqlite_db.go
  - internal/adapter/repository/node_repo.go
  - internal/adapter/repository/traffic_batch_helper.go
  - internal/adapter/repository/user_repo.go
  - internal/adapter/repository/ticket_repo.go
  - internal/delivery/cron/traffic_sync.go
ignore:
  - "**/*_test.go"
---

# Database Guidelines

> 纯 Go SQLite 持久化选型、并发写串行化与数据生命周期契约（实现见 `internal/adapter/repository/`）。

---

## 1. SQLite 配置与初始化不变量

- **纯 Go 无 CGO 驱动**：使用 `github.com/glebarez/sqlite` 保证跨平台零 CGO 构建；写库 DSN 保留五个核心 pragma：`journal_mode(WAL)`、`busy_timeout(5000)`、`synchronous(NORMAL)`、`temp_store(MEMORY)`、`cache_size(-8000)`。
- **读写分离双池与内存单池守卫（`InitSQLitePool`）**：
  - 文件型数据库使用双池：写池保持 `SetMaxOpenConns(1)` 与 `SetMaxIdleConns(1)` 串行排队消除 `database is locked`；只读池（`OpenSQLiteReadOnly`）开启 `mode=ro&_pragma=query_only(1)` 与 `SetMaxOpenConns(4)` / `SetMaxIdleConns(4)`，各仓储统一嵌入 `readWriteDB`（`rw_db.go`）并通过 `WithReadDB` 注入读池；
  - **`:memory:` / `mode=memory` DSN 强守单池**：`ReadDB` 直接复用 `WriteDB` 实例保证同库可见性，且 `SQLitePool.Close()` 避免重复关闭同一句柄。
- **复合索引不变量**：`domain.Inbound` 保留 `idx_inbounds_node_sort_id`（`node_id, sort_order, id`），`domain.User` 保留 `idx_users_reset_day_month`（`reset_day, last_reset_month`）与 `idx_users_enabled_total_bytes`（`enabled, total_bytes`），防止节点入站查询与月度/配额扫描退化。
- **日志与迁移**：GORM 使用 `gormlogger.Silent`（面板日志统一走 `log/slog`）；新增持久化模型必须在 `sqlite_db.go` 的 `db.AutoMigrate(...)` 登记。
- **初始管理员与零停机字段**：空库严禁硬编码默认密码；优先读取 `PANEL_INIT_PASSWORD`，未设置时以 `crypto/rand` 生成 20 位密码写入 `0600 <db_dir>/initial-password.txt`（`:memory:` 跳过写盘，日志仅打文件路径不打明文，首次 `ChangePassword` 自动删除该文件）；DB 目录权限 `0700`。`AdminUser.TokenVersion` 与 `LastTOTPStep` 均设 `default:0` 支持无停机迁移。

---

## 2. GORM 读写与事务硬契约

1. **流量字段保护更新与单列限流**：更新用户/入站基础资料必须 `Omit("up_bytes", "down_bytes")`（`inbound_repo.go` 视调用场景动态处理 `sub_exposed`），防止覆盖后台流量同步累加结果；临时 IP 限流通过 `UpdateSuspendedUntil` 单列定向更新 `users.suspended_until`（`default:0` 零停机迁移，不触碰 `up_bytes`/`down_bytes`/`enabled`），且 `GetDashboardStats` 与 `User.IsActiveAt` 同步排除临时限流期用户。
2. **重置防冲正窗口**：用户流量重置后 6 秒内（`IsUserRecentlyReset`），定时流量同步必须跳过该用户的迟到统计增量，避免重置后被在途采样冲正回弹。
3. **CAS 原子抢占**：提件码（Ticket）消费必须使用带条件 `UPDATE ... WHERE code = ? AND remaining_uses > 0 AND expires_at > ?` 扣减，严禁读-改-写非原子操作。
4. **单事务批量流量同步与节点批归属隔离**：定时同步统一走 `BatchSyncTraffic` 在单一原子事务中批量累加用户与入站增量，并按 `(user_email, date)` 唯一索引 `OnConflict` 分批写入每日日志（禁逐条开事务）。远端节点上报走 `ApplyNodeTrafficBatch`（`node_repo.go` + `traffic_batch_helper.go`），在单事务内以 `(node_id, batch_id)` 幂等去重并**严格校验节点归属隔离**（仅归属当前 `nodeID` 启用入站的用户与该节点入站才允许累加，越权增量记 `Warn` 丢弃），随后通过 `batchIncrementTraffic` 按 **200 条分批** `CASE ... WHEN ... WHERE ... IN (...)` 原子更新计数器，缩短写锁持有时间。用户与入站各自独立核算，入站流量不自动归属用户（`BoundUserEmail` 仅向后兼容保留，不参与计费）。

---

## 3. 表容量裁剪、级联删除与已知坑洞

- **容量自裁剪上界**：`audit_logs`（按写保留 3000 条）、`config_snapshots`（定期保留最新 100 条）、`node_traffic_batches`（由不依赖 `xrayManager` 的独立后台协程每日清理，保留 7 天幂等窗口）与 `traffic_logs`（保留 180 天）均需受控裁剪，防小磁盘 VPS 膨胀。
- **节点删除语义区分（`node_repo.go`）**：
  - `Delete`（`DELETE /admin/nodes/:id` 默认）：校验无关联入站（否则 `409`），单事务清理 `node_traffic_batches`、`node_traffic_dailies` 与 `nodes` 主记录；
  - `DeleteCascade`（`?action=cascade`）：单事务拒绝 `id == 0`（保护 Master），原子删除节点及其入站、批次与日表，并**按逗号精确拆分集合**过滤 `users.inbound_tags` / `inbound_tag`（严禁 `LIKE` 子串替换误伤同名包含前缀的 Tag，且只定向更新标签列以保护流量计数器）。
- **已知隐形坑洞（源码现状，修改或运维需注意）**：
  - **`traffic_logs` 纯控制面裁剪盲区**：`TrafficSyncJob.pruneOldTrafficLogsIfNeeded`（180 天裁剪）目前仍在 `syncOnce` 末尾调用；若 Master 不运行本地 Xray（`xrayManager == nil` 或 `QueryTrafficStats` 报错早退），`node_traffic_batches` 清理与 15s `IPLimitService.Evaluate` 照常运行但 `traffic_logs` 不会被裁剪。
  - **用户孤儿数据 best-effort 清理**：`UserService.DeleteUser` / `BatchDelete` 清理关联 `tickets` 与 `traffic_logs`（防同名邮箱重建串用历史流量）位于主删除事务外，失败仅打 `Warn` 不回滚删除。
