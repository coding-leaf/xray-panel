# Plan: Phase 1: SQLite 读写分离、后端并发锁优化、Agent 零无谓落盘与前端运行时性能优化

## 给人看（确认后再动工）

### 1. 改动链路图

```mermaid
flowchart LR
    subgraph DB["SQLite 并发读优化"]
        D1["高频读请求 /sub /dashboard /agent"] --> D2["只读连接池 (WAL, MaxOpen=4)\n:memory: 保持单池"]
        D3["写请求 & 流量批量事务"] --> D4["单写连接池 (MaxOpen=1)"]
    end

    subgraph Backend["Go 后端锁、协程与编译止损"]
        B1["Dashboard / AuthenticateAgent / Supervisor"] --> B2["singleflight 锁外聚合 (微秒临界区)"]
        B3["ConfigService / ListInbounds / CheckAll"] --> B4["RWMutex 读写分离 + 有界 Worker 池"]
        B5["纯远端用户变更 / GeoData / log_reader"] --> B6["跳过 Master 重编译 + 优雅退出 + O(N) 拼接"]
    end

    subgraph Agent["Agent 低内存稳态减负"]
        A1["60s 心跳循环"] --> A2["Quota/SyncState 脏检查跳过无谓 fsync"]
        A1 --> A3["ConfigManager stat 缓存 + 低分配 /proc 扫描"]
    end

    subgraph Frontend["前端运行时渲染减负"]
        F1["UserTable / NodesView"] --> F2["useDesktopMedia 单分支 DOM + Map 预计算 + shallowRef"]
        F3["Dashboard / App / LogsView"] --> F4["并发请求 + 降频 /reality/status + 清理重叠轮询/Timer"]
    end
```

### 2. 行为变化表

| 场景 | 改动前 | 改动后 |
| :--- | :--- | :--- |
| 高并发读取（`/sub/:token`、管理台列表、`/api/dashboard`）遇流量同步写事务 | 读写共用 `MaxOpenConns(1)` 单连接槽，读请求被迫排队等待写事务完成 | 文件型 SQLite 启用独立只读池（`mode=ro&_pragma=query_only(1)`，`MaxOpenConns(4)`）走 WAL 无锁并发快照读；写与事务仍走单写池；`:memory:` 单测保持单池 |
| `/api/dashboard` 与 `/api/agent/*` 缓存过期瞬间的并发请求 | `MonitorService` 持写锁扫全表+fork `systemctl`；`AuthenticateAgent` 持写锁 `ListAll`；`Dashboard` 逐行加载全部用户 | `singleflight.Group` 锁外聚合防惊群；Dashboard 改 SQL 聚合统计；`SystemdSupervisor.GetStatus` 同步加 `singleflight` |
| 配置只读查询遇核心重载、入站端口探测、纯远端用户增删改 | 只读查询被 `ConfigService.mu` 独占阻塞；`ListInbounds` 无界起协程；纯远端用户变更仍触发 Master 本机重编译与快照落库 | `ConfigService.mu` 升级 `sync.RWMutex`；端口探测与 Reality 检查改有界 Worker 池；纯远端用户（无本机入站）变更跳过本机 `config.json` 重编译 |
| 定时告警/配额检查、GeoData 更新与超长日志行 | `CheckNodeQuotasAt` N+1 查库；同步 45s Telegram 超时阻塞重置协程；`GeoDataService` 协程不受优雅退出管理；超长单行触发 `O(N²)` 内存拷贝 | 批量查节点日流量；Telegram 通知缩短超时并防阻塞维护主循环；GeoData 接入根 `ctx` + `WaitGroup`；`log_reader` 反向暂存分块单次合并并设单行上限 |
| 远端 Agent 空闲稳态运行（每 60s 心跳） | 每次心跳强制 2 次全文件 `fsync`+`Rename`、2 次全量读 `config.json`、深拷贝全量用户并可能发多余 ACK | 策略/状态未变化时跳过写盘与 `fsync`；基于 `(ModTime, Size)` 缓存配置哈希与入站元数据；仅跳过“哈希未变的本地漂移修复”多余 ACK（保留新哈希确认 ACK）；低分配扫描 `/proc/*` |
| 前端千级用户表、节点表与仪表盘渲染 | 桌面表格 + 移动卡片 CSS 双倍挂载 DOM；模板每行重复 6 次 `new Set` + 2 次 `JSON.parse`；Dashboard 串行拉取并每 4s 轮询 12h 才变的 `/reality/status` | `useDesktopMedia` 单分支 `v-if` 砍半 DOM；`computed Map` 预解析入站与子路由；实时速率改 `shallowRef`、多选改 `Set`；Dashboard 并发拉取并将 `/reality/status` 降频；清理 `App.vue` 残留 `setTimeout` 与重叠轮询 |

### 3. 不动区与能力边界、风险与取舍
- **不动区与能力边界**：
  - 本任务（Task 2）**不拆解**前后端超千行巨石文件结构（留给 Task 3 / Task 4）；**不改动**任何外部 HTTP API 路径与 JSON 字段契约；**暂不回写** `.trellis/spec/`（按用户要求在 Task 1–4 全部收尾后统一同步）。
  - 保留 `InitSQLite(dbPath)` 原函数签名以兼容全部现有测试，新增 `InitSQLitePool` / 可选 `WithReadDB` 注入。
  - **暂不新增** `user_inbounds` 关联表结构迁移（避免引入破坏性 Schema 迁移），本轮优先通过只读池、SQL 聚合计数、精准 `WHERE` 过滤与复合索引获得最大收益。
- **自检（会破坏什么 / 最高风险 / 是否过度设计）**：
  - **潜在破坏点**：① 文件型 SQLite 若在刚写完的同一 HTTP 请求内立刻走只读连接池读取，WAL 模式下同进程新连接可见已提交事务，但写事务内部读必须严格使用 `tx` 而非 `readDB`；② `:memory:` 数据库若误开只读池会读到空库，必须在 `isMemorySQLitePath` 分支强守单池；③ Agent 跳过 `sendConfigAck` 若误跳 `!UsersUnchanged` / `persisted` 会导致面板 `last_users_hash` 永不同步，必须严格限定仅跳过“哈希未变的本地漂移修复”；④ `UserTable.vue` / `NodesView.vue` 改 `v-if="isDesktop"` 后须确保窗口缩放时状态不丢且桌面/移动端测试均正常。
  - **最高风险步骤**：SQLite 双池生命周期与测试隔离、`ConfigService` `RWMutex` 锁升级（严守 `ConfigService.mu -> NodeService.mu` 锁序且禁读写锁重入死锁）、纯远端用户跳过 Master 编译的边界判断（需覆盖“从本机迁往远端”或“混合绑定本机+远端入站”场景：只有**变更前后均无本机入站**的纯远端用户才可跳过 Master 重编译！）。
  - **是否过度设计**：否。均针对已核实的 P0/P1 实测瓶颈，零新增第三方重依赖。

### 4. 验收证据（Proof）
- **命令验证**：
  - `mise run gate` 全部通过；
  - `CGO_ENABLED=1 mise x -- go test -race ./...` 全部通过（零数据竞态、零死锁）；
  - `go test -bench=BenchmarkReadLastLines -benchmem ./internal/adapter/xray/...` 验证 `log_reader` 零分配快路径未退化；
  - `cd web && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build && mise x -- npm run build:demo` 全部通过；
  - `tlx diff-tests` 复核零断言削弱；新增单测覆盖 SQLite 双池并发读写、`:memory:` 单池、Agent 稳态零写盘、纯远端 vs 混合用户编译跳过、以及 `log_reader` 超长单行防 OOM。
- **视觉/交互验证**：
  - 核查 `UserTable.vue` / `NodesView.vue` 桌面与移动断点的 `v-if="isDesktop"` 渲染逻辑、`DashboardView` 并发加载与 `App.vue` 状态同步无回归。

---

## 给 AI 看（执行、关联与接力）

### 改动清单与顺序
1. **后端数据层与并发锁（`be-perf-fixer`）**：
   - `internal/domain/inbound.go`、`internal/domain/user.go` — 补充复合索引标签（`inbounds(node_id, sort_order, id)`、`users(reset_day, last_reset_month)`、`users(enabled, total_bytes)`）。
   - `internal/adapter/repository/sqlite_db.go`、`main.go`、`internal/adapter/repository/{user,inbound,node,audit_log,traffic_log,setting}_repo.go` — 新增文件型 SQLite 并发只读池（`:memory:` 保持单池）与停机双池关闭；新增 Dashboard 聚合统计、`ListUsersForAlert`/`ListUsersForMonthlyReset` 条件过滤查询及 `ListRecentDailyTrafficByNodes` 批量查询；优化 `DeleteCascade` 批量更新。
   - `internal/service/monitor_service.go`、`internal/adapter/xray/supervisor.go`、`internal/service/node_service.go` — 引入 `singleflight.Group` 锁外聚合（`GetDashboardData`、`GetStatus`、`AuthenticateAgent`）。
   - `internal/service/config_service.go`、`internal/service/user_service.go`、`internal/service/alert_service.go`、`internal/service/reality_monitor_service.go`、`internal/service/geodata_service.go`、`internal/delivery/cron/traffic_sync.go`、`internal/adapter/telegram/{bot,notifier}.go`、`internal/adapter/xray/log_reader.go` — `ConfigService` 升级 `RWMutex` + `ListInbounds`/`CheckAll` 有界并发池；纯远端用户（前后均无本机入站）跳过 Master 重编译；`GeoDataService` 接入根 `ctx` + `WaitGroup`；Telegram 超时与异步化防阻塞；`log_reader.go` 修复超长单行 `O(N²)` 分配。
2. **Agent 守护进程与前端运行时优化（`agent-fe-perf-fixer`）**：
   - `internal/agent/{runner,quota_store,sync_state,config_manager,metrics_linux,metrics,client}.go` 及测试 — `QuotaStore`/`SyncState` 脏检查跳过无谓 `fsync`；`ConfigManager` `(ModTime, Size)` 缓存；稳态避免 `cloneRemoteUsers` 深拷贝并仅跳过哈希未变漂移修复 ACK；`/proc/*` 低分配扫描；独立 `http.Transport`。
   - `web/src/composables/useDesktopMedia.ts`（新建）、`web/src/views/users/{composables/useUserList.ts,services/subscription.ts,components/UserTable.vue}`、`web/src/views/UsersView.vue`、`web/src/views/NodesView.vue`、`web/src/views/DashboardView.vue`、`web/src/views/LogsView.vue`、`web/src/App.vue` — 单分支 DOM 渲染、入站/子路由 `Map` 预计算、`shallowRef` + `Set`、并发加载与降频 `/reality/status`、清理 `setTimeout` 与重叠轮询、`LogsView` `knownUsers` 改 `shallowRef` 与样式预计算。

### 关联 Spec / Skill / Research
- Spec（`tlx spec match` 命中 + 全局横切）：
  - `.trellis/spec/backend/database-guidelines.md`
  - `.trellis/spec/backend/quality-guidelines.md`
  - `.trellis/spec/backend/error-handling.md`
  - `.trellis/spec/backend/logging-guidelines.md`
  - `.trellis/spec/frontend/api-and-dataflow.md`
  - `.trellis/spec/frontend/index.md`
  - `.trellis/spec/frontend/quality-guidelines.md`
  - `.trellis/spec/guides/code-reuse-thinking-guide.md`
  - `.trellis/spec/guides/cross-layer-thinking-guide.md`
- Skill：`.agents/skills/tlx-plan/SKILL.md`、`.agents/skills/tlx-verify/SKILL.md`
- 调研记录：主会话 Artifact `xray_panel_audit_report.md`（第四节性能与并发审计结论）

### Handoff 快照
- **当前环节**：`building`（Task 1–4 全部代码实施、Spec 全量对齐与最终独立只读总验收均已 PASS，等待用户授权提交、归档与 Push）
- **已确认决策**：Task 1–4 连续自治落地并在全部收口后统一同步 Spec；归档（`tlx task archive`）与 `git commit` / `git push` 须待用户明确授权
- **关键文件**：`.trellis/tasks/2026-12-01-perf-concurrency-and-agent-io/delivery-final.md`、`delivery.md`、`delivery-task3.md`
- **下一步**：用户审阅总验收报告后，按授权执行本地提交、`tlx task archive perf-concurrency-and-agent-io` 及（如需）`git push`
