---
covers:
  - internal/adapter/repository/**
  - internal/delivery/cron/**
watch:
  - internal/adapter/repository/sqlite_db.go
  - internal/adapter/repository/node_repo.go
ignore:
  - "**/*_test.go"
---

# Database Gotchas & Contracts

> 纯 Go `glebarez/sqlite`（零 CGO）持久化与事务红线。

## 1. 连接池与迁移红线

- **文件双池 vs `:memory:` 单池**：文件库写池固定 `MaxOpen=1` 串行消 `database is locked`，读池 `mode=ro&_pragma=query_only(1)`（`MaxOpen=4`）；**`:memory:` / `mode=memory` 必须强守单池**（`ReadDB = WriteDB` 且 `Close()` 禁重复关）。
- **无停机迁移与初始密码**：新表在 `sqlite_db.go` `AutoMigrate` 登记；空库禁硬编码默认密码（写 `0600 initial-password.txt`，`:memory:` 跳过写盘，日志禁打明文）。

## 2. 写保护与级联语义

- **流量防覆写**：更新用户/入站基础资料必须 `Omit("up_bytes", "down_bytes")`；临时 IP 限流单列更新 `users.suspended_until`（不碰 `enabled`/流量）；流量重置后 **6 秒防冲正窗口**（`IsUserRecentlyReset`）跳过迟到增量。
- **原子抢占与归属隔离**：Ticket 消费必须单条条件 `UPDATE ... WHERE remaining_uses > 0`（禁读-改-写）；远端批上报 `ApplyNodeTrafficBatch` 严格校验 `(node_id, batch_id)` 幂等与节点入站归属，越权增量丢弃。
- **节点级联删除（`DeleteCascade`）**：拒绝 `id == 0`（保护 Master）；剔除 `users.inbound_tags` 必须**按逗号精确拆分集合**（严禁 `LIKE` 子串替换误伤前缀同名 Tag），且仅更新标签列。
- **已知坑洞**：`traffic_logs` 180 天裁剪位于 `TrafficSyncJob.syncOnce` 末尾，纯控制面无本机 Xray 时不会触发裁剪；用户删除后的 `tickets`/`traffic_logs` 清理位于主事务外（best-effort）。
