# Database Guidelines

> 纯 Go SQLite 持久化、并发控制与 GORM 规范

---

## 核心技术选型

- **驱动**：`github.com/glebarez/sqlite`（纯 Go 实现，无 CGO 依赖，保证跨平台一键打包）；
  初始化位于 `internal/adapter/repository/sqlite_db.go:28`。
- **连接字符串**（`sqlite_db.go:27`）：必须携带五个核心 pragma：
  ```
  {dbPath}?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)
  ```
- **连接池**（`sqlite_db.go:37-38`）：
  - `sqlDB.SetMaxOpenConns(1)` 串行排队写入，杜绝 SQLite `database is locked` 异常；
  - `sqlDB.SetMaxIdleConns(1)` 保持单连接空闲复用；
  - 配合 WAL 模式，读操作在其它线程/进程中完全并发无锁。
- **GORM 日志**：`gormlogger.Default.LogMode(gormlogger.Silent)`（`sqlite_db.go:29`），
  ORM 层不打印 SQL，面板自身日志走 `log/slog`（见 logging-guidelines.md）。
- **自动迁移**：`db.AutoMigrate(...)`（`sqlite_db.go:42-51`）集中列出全部领域模型，
  新增持久化模型必须在此登记。
- **初始管理员**：库为空时不再写死 `admin123`（`sqlite_db.go`）：优先使用环境变量 `PANEL_INIT_PASSWORD`；未设置时用 `crypto/rand` 生成 20 位 CSPRNG 随机密码写入 `0600` `<db_dir>/initial-password.txt`（`:memory:` 库跳过写盘，日志仅输出文件路径不打明文，且管理员首次 `ChangePassword` 后自动删除该文件）；数据库目录创建权限收紧为 `0700`，`bcrypt`/`db.Create` 错误必须显式传播。`AdminUser` 包含 `TokenVersion` 与 `LastTOTPStep`（均 `default:0` 零停机迁移）。

---

## GORM 研发规范

1. **流量字段保护更新**：
   更新用户/入站普通资料时，必须显式排除上传/下载计数器，防止并发覆盖：
   ```go
   r.db.WithContext(ctx).Model(user).Omit("up_bytes", "down_bytes").Save(user).Error
   ```
   参考 `internal/adapter/repository/user_repo.go:30`、`internal/adapter/repository/inbound_repo.go:25`。

2. **原子条件抢占 (CAS)**：
   提件码（Ticket）等高并发消费场景必须使用带条件的原子扣减：
   ```go
   r.db.WithContext(ctx).Model(&domain.Ticket{}).
       Where("code = ? AND remaining_uses > 0 AND expires_at > ?", code, now).
       Update("remaining_uses", gorm.Expr("remaining_uses - 1"))
   ```
   参考 `internal/adapter/repository/ticket_repo.go:38-39`。

3. **批量数据同步与原生用户/入站独立核算**：
   定时任务同步多用户流量时，必须走仓储的 `BatchSyncTraffic`
   （`internal/adapter/repository/user_repo.go`），
   在**单一原子事务**中批量累加用户与入站增量，并基于复合唯一索引 `idx_user_email_date`（`user_email`, `date`）通过 GORM `clause.OnConflict`（`CreateInBatches(..., 200)`）原子累加每日流量日志，禁止逐用户执行 `SELECT + INSERT/UPDATE` 或循环单条开启独立事务。接口定义见 `internal/domain/repository.go`。
   原生用户与入站各自独立核算用量，入站流量不自动复制或额外归属给用户，
   杜绝同轮双计；遗留 `BoundUserEmail` 仅作向后兼容保留，不产生计费或核算效果。

4. **高频历史表容量自裁剪与级联清理**：
   - `audit_logs`、`config_snapshots`（原子写计数器定期保留最新 100 条）与 `traffic_logs`（`TrafficSyncJob` 每日低频触发 `PruneBefore` 保留最近 180 天）必须具备自动裁剪上界，防止小磁盘 VPS 上 `panel.db` 无限膨胀；
   - 删除用户（`DeleteUser` / `BatchDelete`）确认成功后，必须同步清理关联 `tickets`（`DeleteByUserID`）与 `traffic_logs`（`DeleteByUser` 按 `user_id` 或 `user_email`），防止同名邮箱重建用户串用旧历史流量；
   - 托管节点级联删除（`GORMNodeRepository.DeleteCascade`，`internal/adapter/repository/node_repo.go`）必须在单个事务内拒绝 `id == 0`（保护主控 Master）、原子删除关联 `inbounds`、`node_traffic_batches`、`node_traffic_dailies` 与节点本身，并**按逗号精确拆分为集合**过滤 `users.inbound_tags` / 兼容列 `inbound_tag`（严禁 `LIKE` 子串替换误伤同名包含前缀的 Tag，且仅定向 `Updates` 标签列以保护流量计数器）。
