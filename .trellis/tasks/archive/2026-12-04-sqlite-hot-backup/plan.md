# Plan: sqlite-hot-backup

## 给人看（确认后再动工）

### 1. 改动链路图

```mermaid
flowchart LR
    UI["设置页: 数据库热备与校验卡片"] --> API["HTTP /api/backup/* (JWT)"]
    Cron["BackupSyncJob (后台定时巡检)"] --> Svc["BackupService (互斥防重入)"]
    API --> Svc
    Svc --> DB["SQLite WriteDB: VACUUM INTO 临时快照 (0600)"]
    Svc --> Inspect["只读检验: gzip解包 + integrity_check + 核心表计数"]
    Svc --> TG["Telegram BotAdapter.SendDocument (浅拷贝超时客户端)"]
    Svc --> Audit["AuditLogService 记录操作审计"]
```

### 2. 决策与变化表

| 场景 / 瓶颈 | 改动前 | 改动后（收益与代价） |
| :--- | :--- | :--- |
| 数据库备份与防 WAL 撕裂 | 无内置备份能力，直接拷贝运行中的 `panel.db` 易遗漏 `-wal` 事务导致损坏 | 使用 SQLite 原生 `VACUUM INTO` 生成一致热备快照，支持面板一键下载 `.db.gz` / `.db`；导出期间短暂持有写池锁（典型面板库 < 50ms），通过并发互斥防重复触发 |
| 定时异地容灾（Telegram） | 仅有文本告警，无自动数据库异地留存 | 复用现有 `settings` 与 Telegram Bot 配置，新增开关与周期（小时），后台每 10 分钟轻量检查并按周期推送 `.db.gz` 备份文档；持久化上次发送时间与错误状态，重启不丢节奏 |
| 备份可靠性与恢复安全 | 无法在停服替换前确认备份文件是否损坏或版本缺表 | 新增 `POST /api/backup/verify` 只读校验（支持 `.db` / `.db.gz`，防 64MB gzip 炸弹），校验 `PRAGMA integrity_check(1)` 与核心表记录数，并生成基于当前 `dbPath` 的安全停服替换命令指引 |
| 敏感数据与权限边界 | 无相关边界 | 备份接口强挂管理员 JWT + `TokenVersion` 鉴权，响应强制 `Cache-Control: no-store`；临时目录 `0700`、快照 `0600`、结束必清理；下载/推送/校验全量写入审计日志 |

### 3. 不动区、风险与取舍
- **不动区与边界**：
  - 不做运行期热替换现役 `panel.db` 与读写双连接池重连（已确认走安全停服替换指引，避免在线切池竞态与数据撕裂）；
  - 不新增 SQLite 数据表，定时配置与状态直接复用 `settings` 表（保持 Schema 零侵入）；
  - 不修改现有 `TrafficSyncJob`、`AuthService` 与 `NodeService` 逻辑；本次仅落第 1 单，在线 IP / `IPLimit` 与 Agent 命令扩展留待后续 2 单独立推进。
- **风险与取舍**：
  - **上传文件安全风险（最高）**：`VerifyBackup` 接收 `.db` / `.db.gz`，需严格做 10MB 请求体上限（复用全局 `MaxBytesReader`）+ 64MB 解压上限（防 gzip bomb）+ `SQLite format 3` 魔数校验 + 只读 DSN（`mode=ro&_pragma=query_only(1)`）+ `defer os.RemoveAll`；
  - **Telegram 并发竞态风险**：`SendDocument` 必须沿用 `SendMessage` 的浅拷贝 `sendBot := *bot` + 独立 `contextAwareHTTPClient`（60s 超时）模式，避免与长轮询竞争，并以 `-race` 验证；
  - **`:memory:` 内存库与空 TG 配置边界**：内存库支持 `VACUUM INTO` 热备但 status 标记 `isMemory: true`；未配置 TG Bot 时手工推送明确返回 `400`、定时任务静默跳过不刷屏报错。

### 4. 验收证据（Proof）
- **命令验证**：
  - `mise x -- go test -v ./internal/adapter/repository/... ./internal/adapter/telegram/... ./internal/service/... ./internal/delivery/cron/... ./internal/delivery/http/...`（覆盖 `VACUUM INTO` 热备、损坏/伪造/超限 gzip 检验、TG `SendDocument` 模拟上传、定时任务防重复发送与优雅停机、HTTP 鉴权与 `Cache-Control: no-store`）
  - `CGO_ENABLED=1 mise x -- go test -race ./...`（无竞态）
  - `mise run gate` + `mise x -- go build . && mise x -- go build ./cmd/agent`
  - `cd web && mise x -- npm run format:check && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build`
  - `tlx spec check && tlx diff-tests`
- **视觉/交互验证**：
  - 前端 `dev:demo` 模式验证 `SettingsView`（「系统配置」Tab）新增的「数据库热备与恢复校验」卡片：配置开关/周期保存、一键下载、立即推送 TG、选择文件校验报告展示与恢复命令一键复制。

---

## 给 AI 看（执行、关联与接力）

### 改动清单与顺序
1. `internal/domain/backup.go` — 定义 `BackupStatus`、`BackupVerifyResult`、`BackupTableCounts` 与 `ErrBackupInProgress` / `ErrBackupInvalid` 等领域模型与哨兵错误。
2. `internal/adapter/repository/sqlite_backup.go` & `sqlite_backup_test.go` — 实现基于 WriteDB 的 `VACUUM INTO` 热备导出（`0700` 临时目录 + `0600` 快照）及只读校验（支持 `.db` / `.db.gz`、64MB 解压防炸弹、魔数检查、`PRAGMA integrity_check(1)` 与核心表计数）。
3. `internal/adapter/telegram/notifier.go` & `bot_test.go` — 为 `BotAdapter` 新增并发安全的 `SendDocument(ctx, fileName, data, caption)`（浅拷贝 `BotAPI` + 60s 超时 + 50MB Telegram 限制检查 + HTML 转义）及单测。
4. `internal/service/setting_service.go` & `setting_service_test.go` — 将 `backup_last_sent_at`、`backup_last_error`、`backup_last_size` 加入只读设置保护键；校验 `backup_tg_interval_hours`（`1..720`）与 `backup_tg_enabled` 合法性。
5. `internal/service/backup_service.go` & `backup_service_test.go` — 编排状态查询、并发互斥防重入、流式/gzip 热备导出、TG 推送（含状态落库与失败记录）、上传校验与审计日志写入。
6. `internal/delivery/cron/backup_sync.go` & `backup_sync_test.go` — 实现 `app.Service` 定时巡检任务（10 分钟 tick，按 `backup_tg_interval_hours` 与 `backup_last_sent_at` 判断是否触发，ctx 取消优雅退出）。
7. `internal/delivery/http/handler_backup.go`、`handler_backup_test.go`、`router.go`、`main.go` — 挂载 `/api/backup/{status,download,telegram,verify}`（JWT 保护、`Cache-Control: no-store`、multipart 上传校验）并在 `main.go` 装配 `BackupService`、`BackupHandler` 与 `BackupSyncJob`。
8. `web/src/api/backup.ts`、`web/src/api/index.ts`、`web/src/mock/handlers/settings.ts`（及 `mock/index.ts`）— 补齐备份 API 封装（支持 Blob 下载与错误提取）和 Demo Mock 全量同步。
9. `web/src/views/settings/composables/useDatabaseBackup.ts`、`useSystemSettings.ts`、`components/DatabaseBackupSection.vue`、`web/src/views/SettingsView.vue` — 在系统配置页接入「数据库热备与校验」卡片与安全恢复指引。

### 关联 Spec / Skill / Research
- Spec（`tlx spec match` 命中）：
  - `.trellis/spec/backend/database-guidelines.md`
  - `.trellis/spec/backend/security-and-concurrency.md`
  - `.trellis/spec/backend/index.md`
  - `.trellis/spec/backend/error-handling.md`
  - `.trellis/spec/backend/logging-guidelines.md`
  - `.trellis/spec/frontend/api-and-dataflow.md`
  - `.trellis/spec/frontend/components-and-routing.md`
  - `.trellis/spec/frontend/quality-guidelines.md`
- Skill / Research：`.agents/skills/tlx-plan/SKILL.md`

### Handoff 快照（阶段切换/开新会话前更新）
- **当前环节**：`planning`（等待用户确认 `plan.md` 后执行 `tlx task start sqlite-hot-backup`）
- **已确认决策**：拆 3 单按「SQLite 热备/TG 备份 → 在线 IP + IPLimit → Agent 命令扩展」推进；本单做 `VACUUM INTO` 热备 + 面板下载 + 定时推 TG + 上传完整性校验 + 停服安全恢复指引（不做运行期热切双连接池）。
- **关键文件**：`.trellis/tasks/2026-12-04-sqlite-hot-backup/plan.md`、`internal/adapter/repository/sqlite_db.go`、`internal/adapter/telegram/notifier.go`、`internal/service/setting_service.go`、`internal/delivery/http/router.go`、`main.go`、`web/src/views/SettingsView.vue`
- **下一步**：用户确认后运行 `tlx task start sqlite-hot-backup`，按「改动清单与顺序」1→9 实施并跑全套门禁与 `tlx-verify`。
