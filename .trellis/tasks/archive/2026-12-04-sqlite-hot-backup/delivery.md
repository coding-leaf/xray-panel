# Delivery Report: sqlite-hot-backup

> 验收结论：**PASS（0 Blockers，5 Nits）**
> 验收角色：独立只读验收（未修改任何业务或测试文件）

---

## 1. 测试断言审计

### `tlx diff-tests` 实测输出
```text
Test Assertion Diff Audit:
  Modified/deleted existing tests: none
  Added new test files: internal/adapter/repository/sqlite_backup_test.go, internal/delivery/cron/backup_sync_test.go, internal/delivery/http/handler_backup_test.go, internal/service/backup_service_test.go
```

- **已有测试变更/删除**：无任何已有断言被削弱或删除。仅在以下 2 个既有测试文件末尾纯新增测试用例：
  - `internal/adapter/telegram/bot_test.go`（+152/-0）：新增 `TestBotAdapter_IsConfiguredAndSendDocument` 与 `TestBotAdapter_SendDocumentConcurrentWithPolling`。
  - `internal/service/setting_service_test.go`（+74/-0）：新增 `TestSettingService_BackupSettingsValidationAndReadOnlyKeys`。
- **新增测试文件覆盖**：
  - `internal/adapter/repository/sqlite_backup_test.go`：文件型 WAL 库与 `:memory:` 库 `VACUUM INTO`（`.db.gz` / `.db`）导出与只读校验、空输入/非 SQLite/损坏 gzip/伪造头损坏体/66MB gzip 炸弹拦截、缺表 `valid=false` 与可选 `audit_logs` 缺席兼容、JSON `missingTables:[]` 非 null 断言。
  - `internal/service/backup_service_test.go`：状态查询、下载格式/并发互斥 `ErrBackupInProgress`/审计日志、Telegram 推送状态落库与失败保留原 `last_sent_at`、切片归一化、定时巡检间隔去重与静默跳过。
  - `internal/delivery/cron/backup_sync_test.go`：周期 tick 触发与 `ctx.Done()` 优雅停机、瞬时错误存活、多 tick 内同周期去重防重复发送。
  - `internal/delivery/http/handler_backup_test.go`：4 个 `/api/backup/*` 路由未鉴权 401、端到端状态/下载（`gz`/`db`）/Telegram 推送（未配置 400 & 已配置 200）/multipart `file` 校验（正常 200、损坏 400、>10MB 400）、`Cache-Control: no-store`、设置项校验 400/200、并发 409 冲突。

---

## 2. 改动与偏离

### 改动范围核对
改动完全对齐 `plan.md` 清单 1~9，无越界修改无关业务模块（`TrafficSyncJob`、`AuthService`、`NodeService` 均未触碰；`cmd/agent` 保持零重依赖）：

```mermaid
flowchart LR
    UI["SettingsView + DatabaseBackupSection.vue"] --> API["web/src/api/backup.ts + index.ts (getBlob)"]
    UI -. "dev:demo" .-> Mock["web/src/mock/handlers/settings.ts"]
    API --> HTTP["router.go (JWT) -> handler_backup.go"]
    Cron["cron/backup_sync.go (10m)"] --> Svc["service/backup_service.go (TryLock)"]
    HTTP --> Svc
    Svc --> Repo["repository/sqlite_backup.go (VACUUM INTO / ro verify)"]
    Svc --> TG["telegram/notifier.go (SendDocument shallow-copy)"]
    Svc --> Set["service/setting_service.go (readonly + 1..720)"]
    Svc --> Audit["AuditLogService"]
```

- **微小合理补充（无违背计划）**：
  - `internal/delivery/http/handler_setting.go`（+6 行）：将 `settingSvc.UpdateSettings` 返回的 `domain.ErrInvalidInput` 显式映射为 HTTP `400`（支撑计划第 4 项 `backup_tg_interval_hours` / `backup_tg_enabled` 合法性校验）。
  - `web/dist/**`：执行全套门禁 `mise run gate`（`vite build`）后同步产出最新预压缩静态资产（`mock-demo` 维持独立懒加载 chunk，零侵入主包）并已通过 `go build .` 完成 `go:embed` 验证。
- **前后端契约逐字节核对**：
  - 路由与鉴权：`/api/backup/{status,download,telegram,verify}` 全部挂载于 `authGroup`（JWT + `TokenVersion`），全接口响应 `Cache-Control: no-store`。
  - JSON 字段：`BackupStatus`（10 字段）、`BackupTelegramResult`（4 字段）、`BackupVerifyResult`（7 字段 + `BackupTableCounts` 6 字段）在 `internal/domain/backup.go`、`web/src/api/backup.ts`、`web/src/mock/handlers/settings.ts` 三处完全一致；`missingTables` 与 `restoreSteps` 在适配器与服务层双重保证非 `nil`（序列化为 `[]`）。
  - 参数与状态码：`GET /api/backup/download?format=gz|db`（非法格式 400、并发 409），`POST /api/backup/telegram`（未配置或超 50MB 400、并发 409），`POST /api/backup/verify`（multipart 字段名 `file`，空/损坏/超 10MB/解压超 64MB 均返回 400）；只读设置键 `backup_last_sent_at` / `backup_last_error` / `backup_last_size` 在后端、前端 `useSystemSettings.ts` 与 Demo Mock 三端同步锁定。

### `tlx spec check` 标脏摘要
```text
Spec Check: 3/11 watched spec(s) may be stale:
- .trellis/spec/backend/index.md (content-hash)
    changed: internal/delivery/http/router.go, main.go
- .trellis/spec/backend/security-and-concurrency.md (content-hash)
    changed: internal/service/setting_service.go
- .trellis/spec/frontend/api-and-dataflow.md (content-hash)
    changed: web/src/api/backup.ts, web/src/api/index.ts
```
（命中 Spec 的契约约束均已核对达标：纯 Go SQLite 读写分离、浅拷贝并发安全、非 `null` 切片、Vue 3.4 `nextUid`、Demo Mock 懒分包与同步。）

---

## 3. 行为验货

### 核心门禁与行为矩阵

| 场景 | 预期 | 实测证据 |
| :--- | :--- | :--- |
| 全套质量门禁 (`mise run gate`) | `go test ./...` + `go vet ./...` + `vue-tsc` + `vite build` 全通过 | **PASS**（exit 0，耗时 32.72s；注：首次冷启动四任务并行时 Windows 虚拟内存瞬时抖动导致 `internal/service` 报 `0x40000015`，单独复跑 `go test -count=1 ./internal/service/...` 10.121s 通过，随后再次执行完整 `mise run gate` 全绿） |
| 竞态检测 (`CGO_ENABLED=1 go test -race`) | 5 个受影响包无数据竞态 | **PASS**：`repository` (12.30s)、`telegram` (1.36s)、`service` (1.28s)、`cron` (1.35s)、`http` (8.57s) 全部 `ok` |
| 主程序与 Agent 构建 (`go build . && go build ./cmd/agent`) | 均零错误编译，`cmd/agent` 无重依赖 | **PASS**：两者 exit 0；`go list -deps ./cmd/agent` 匹配 `gin\|gorm\|sqlite\|telegram` 结果为 0 |
| 前端质量门禁 (`lint` / `typecheck` / Prettier) | 0 error、0 warning，改动文件全部符合 Prettier | **PASS**：`npm run lint` 0 errors/warnings；`npm run typecheck` 0 errors；7 个改动/新增文件 `npx prettier --check` 全部通过（全库 `npm run format:check` 仅提示 7 个既有未触碰文件） |
| `VACUUM INTO` 安全与清理不变量 | 参数绑定、`0700` 目录、`0600` 文件、全路径 `defer os.RemoveAll` | 源码审阅 `sqlite_backup.go:86-155` + `TestSQLiteBackupAdapter_FileDB_SnapshotAndVerify` / `MemoryDB` **PASS**（LIFO 先 `f.Close()` 后 `os.RemoveAll`） |
| `VerifyBackup` 防炸弹与只读隔离 | 10MB 请求上限 + 64MB 解压上限 + 魔数 + `mode=ro&_pragma=query_only(1)` + `PRAGMA integrity_check(1)` | 源码审阅 `sqlite_backup.go:159-330` + `TestSQLiteBackupAdapter_VerifyRejectsInvalidCorruptAndGzipBomb`（含 66MB gzip 炸弹）+ `TestBackupHandler_EndToEnd...`（11MB 上传 400）**PASS** |
| `Telegram.SendDocument` 并发安全与转义 | 浅拷贝 `BotAPI`/`http.Client` (60s)、50MB 上限、`html.EscapeString` | 源码审阅 `notifier.go:137-196` + `TestBotAdapter_IsConfiguredAndSendDocument` + `TestBotAdapter_SendDocumentConcurrentWithPolling`（含 `-race`）**PASS** |
| `BackupSyncJob` 生命周期 | 10m 周期巡检、`ctx.Done()` 无泄漏退出 | 源码审阅 `backup_sync.go:41-75` + `main.go:224-236` + `TestBackupSyncJob_*`（含 `-race`）**PASS** |

### 相邻流程防回归抽查
1. **系统设置与密钥保护流程**：实跑 `TestSettingHandler_JWTSecretProtection` 与 `TestSettingService_*`（含 `GetAll_HidesJWTSecret`、`UpdateSettings_ReloadsComponents`、`UpdateSettings_LogLevel`、`MasksBotTokenAndReturnsPersistErrors`），全部 **PASS**，验证新增备份设置校验与只读键未破坏既有设置读写、Token 脱敏往返与组件热重载。
2. **HTTP 路由安全头与 `go:embed` 静态资产分发**：实跑 `TestRouter_CORS_StrictSameOriginAndAllowlist`、`TestRouter_SecurityResponseHeaders`、`TestRouter_StaticFilesAndSPAFallback`、`TestRouter_StaticGzipPrecompressed`、`TestRouter_StaticCacheControlHeaders`，全部 **PASS**；重建 `web/dist` 后 `go build .` 成功嵌入新前端包（`SettingsView-CJ6krG9q.js.gz`、`mock-demo-Cv_5_Om-.js.gz` 独立分包）。

---

## 4. 独立分级

- **Blocker（0）**：无。
- **Nit（5）**：
  1. **跨域白名单场景的下载文件名头暴露**：`internal/delivery/http/router.go` 显式 CORS 白名单未设置 `Access-Control-Expose-Headers: Content-Disposition`。默认同源部署完全不受影响；若未来配置跨源白名单访问，前端会安全降级为默认文件名 `xray-panel-backup.db.gz` / `.db`。
  2. **离线恢复命令回退模板步骤顺序微差**：后端 `domain.BuildRestoreCommand` 先 `rm -f *-wal *-shm` 再 `gzip -dc`，而 `DatabaseBackupSection.vue`（仅当 `status.restoreCommand` 为空时的回退）与 `web/src/mock/handlers/settings.ts` 先 `gzip -dc` 再 `rm -f *-wal *-shm`；因两者均在 `systemctl stop` 之后、`systemctl start` 之前执行，安全性一致，但统一顺序可读性更佳。
  3. **全库既有 Prettier 漂移**：`web` 目录全量 `npm run format:check` 报告 7 个本次未触碰的既有文件存在格式差异（`src/api/nodes.ts`、`InboundDetailDrawer.vue`、`NodeDeleteModal.vue`、`NodeFormDrawer.vue`、`useNodes.ts`、`OutboundsView.vue`、`topology/types.ts`），与本任务无关；本次 7 个改动/新增文件已 100% 通过 Prettier。
  4. **3 份受监控 Spec 待同步**：`tlx spec check` 标记 `backend/index.md`、`backend/security-and-concurrency.md`、`frontend/api-and-dataflow.md` 需在合并/验收后运行 `tlx-sync-spec` 同步更新。
  5. **UI 实机渲染截图未在本无头验收环境执行**：本次只读验收已完成编译、类型检查、ESLint、Prettier 与 Mock/组件逻辑核对，未启动浏览器抓取 `dev:demo` 实时截图（详见第 5 节）。

---

## 5. 0.1% 风险自白（必填）

1. **真实 Telegram Bot API 文件上传与生产大库体积边界**：单测均通过本地 `httptest.Server` 模拟 `sendDocument`，未对接线上真实 `api.telegram.org` 验证 TLS/代理/超时行为；此外 `BackupService.SendToTelegram` 将压缩后的 `.db.gz` 整体读入内存（上限 50MB），在极低内存（如 128MB/256MB）VPS 且数据库压缩后接近数十 MB 时可能引发瞬时内存峰值。
2. **Linux POSIX 文件权限与跨文件系统临时目录**：本轮验证运行于 Windows（`os.Chmod` 权限位语义与 Linux 不同），生产 Linux 环境下需关注 `os.TempDir()`（`/tmp`）剩余空间是否大于单份快照 + 压缩包体积（约 `1.3x~2x` 数据库大小），以及 `/tmp` 挂载为小容量 `tmpfs` 时大库导出失败的运维边界。
3. **最建议人看的 2 处**：
   - `web/src/views/settings/components/DatabaseBackupSection.vue` 在 `npm run dev:demo` 下桌面与移动端实际视觉排版、折叠恢复命令区域与校验报告徽标/计数卡片是否无截断；
   - `internal/adapter/repository/sqlite_backup.go` 中 `WithSnapshot` / `VerifyBackup` 在目标 Linux 生产镜像（含容器只读根文件系统或小 `/tmp` 分区）下的权限与临时空间表现。
