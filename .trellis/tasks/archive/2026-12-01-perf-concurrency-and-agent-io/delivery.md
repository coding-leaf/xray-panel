# Delivery: Phase 1 SQLite 读写分离、后端并发锁优化、Agent 零无谓落盘与前端运行时性能优化 (`perf-concurrency-and-agent-io`)

> 验收角色：独立只读质量验收官（`verifier-t2`）
> 验收日期：2026-12-01
> 总体结论：**PASS（Blocker: 0 / Warning: 3）**

---

## 一、实跑质量门禁与基准测试证据

| 检查项 | 执行命令 | 实测结果 |
|---|---|---|
| 全套工程门禁 | `mise run gate` | **PASS**（`go vet ./...` 2.82s、`npm run typecheck` 8.48s、`npm run build` 9.12s、`go test ./...` 11.86s，总耗时 11.90s，退出码 0） |
| 全量竞态检查 | `$env:CGO_ENABLED="1"; mise x -- go test -race ./...` | **PASS**（全部测试包通过，无数据竞态；其中 `cmd/agent` 1.045s、`internal/agent` 1.729s、`internal/delivery/http` 18.367s、`internal/protocol` 1.044s、`internal/service` 38.414s、`internal/sub` 1.060s） |
| Task 2 改动包无缓存竞态复验 | `$env:CGO_ENABLED="1"; mise x -- go test -race -count=1 ./internal/agent/... ./internal/adapter/repository/... ./internal/service/... ./internal/adapter/xray/... ./internal/delivery/cron/... ./internal/adapter/telegram/...` | **PASS**（全量无缓存实跑通过：`internal/agent` 1.889s、`internal/adapter/repository` 26.384s、`internal/service` 36.093s、`internal/adapter/xray` 3.076s、`internal/adapter/xray/proto` 1.060s、`internal/delivery/cron` 1.972s、`internal/adapter/telegram` 10.429s） |
| 跨平台 Linux Vet | `$env:GOOS="linux"; $env:GOARCH="amd64"; mise x -- go vet ./internal/agent/... ./cmd/agent/... ./internal/adapter/xray/...` | **PASS**（退出码 0，`metrics_linux.go` 等 Linux 条件编译源码无误） |
| 二进制构建验证 | `mise x -- go build -o $env:TEMP\verify-t2-panel.exe .` & `go build -o $env:TEMP\verify-t2-agent.exe ./cmd/agent` | **PASS**（`BUILD_PANEL=0`、`BUILD_AGENT=0`；临时产物已清理） |
| `log_reader` 基准测试 | `mise x -- go test -bench=BenchmarkReadLastLines -benchmem ./internal/adapter/xray/...` & `-bench=BenchmarkMatch` | **PASS**：`BenchmarkReadLastLines-20` `46269 ns/op, 16470 B/op, 110 allocs/op`；`BenchmarkReadLastLines_LongLine-20` `824791 ns/op, 1599429 B/op, 23 allocs/op`；`BenchmarkMatchOutboundTagBytes-20` `18.97 ns/op, 0 B/op, 0 allocs/op`；`BenchmarkMatchLevelBytes-20` `19.85 ns/op, 0 B/op, 0 allocs/op` |
| 前端 Lint / Demo / Prod 构建 | `cd web && mise x -- npm run lint && mise x -- npm run build:demo && mise x -- npm run build` | **PASS**（`LINT=0`、`BUILD_DEMO=0` 5.14s、`BUILD=0` 5.13s；最终 `web/dist` 停留在生产构建） |
| 前端修改文件格式化检查 | `cd web && mise x -- npx prettier --check src/composables/useDesktopMedia.ts ... src/App.vue` | **PASS**（Task 2 修改的全部 10 个前端源码文件均符合 Prettier 规范） |
| Spec 与测试审计 | `tlx spec check` & `tlx diff-tests` | **执行完成**：7 个 scoped Spec 按预期标脏（按 `plan.md` 留待 Task 1–4 统一同步）；6 个修改的既有测试文件经逐行核对均无断言削弱 |

---

## 二、关键实现走查结果

### 1. SQLite 读写分离与事务边界 (`sqlite_db.go`、`main.go`、`*_repo.go`) — PASS
- `internal/adapter/repository/sqlite_db.go` 保留原 `InitSQLite(dbPath)` 签名，新增 `OpenSQLiteReadOnly`、`InitSQLitePool` 与 `SQLitePool.Close()`：
  - 文件型数据库开启独立只读池（`mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)`，`sqliteReadPoolMaxConns = 4`）。
  - `isMemorySQLitePath` 对 `:memory:` 与 `mode=memory` 强守单池（`OpenSQLiteReadOnly` 直接返回 `writeDB`），且 `SQLitePool.Close()` 显式校验 `p.ReadDB != p.WriteDB && raw != writeSQLDB`，避免重复关闭同一 `*sql.DB`。
- `main.go` 通过 `InitSQLitePool(cfg.DBPath)` 初始化双池并向 `userRepo`、`inboundRepo`、`trafficLogRepo`、`settingRepo`、`auditLogRepo`、`nodeRepo` 注入 `WithReadDB(readDB)`；停机阶段先 `geoSvc.Shutdown(geoShutdownCtx)` 与 `grpcClient.Close()`，随后 `dbPool.Close()` 统一释放双池锁。
- 逐一核查 `*_repo.go` 中所有 `Transaction(func(tx *gorm.DB) ...)` 代码块：`user_repo.go`（`BatchSyncTraffic`）与 `node_repo.go`（`UpdateHeartbeat`、`Delete`、`DeleteCascade`、`ApplyNodeTrafficBatch`、`ResetCycleTraffic`）内部查询与写入严格使用 `tx`，未误用 `r.reader()` / `readDB`。

### 2. `ConfigService` 读写锁与锁序 (`config_service.go`、`node_service.go`) — PASS
- `ConfigService.mu` 升级为 `sync.RWMutex`：只读方法 `GetRawConfig`、`ListInbounds`、`ListOutboundsByNode`、`GetRoutingConfigByNode`、`GetDNSConfigByNode`、`GetNodeCompiledConfigRaw` 使用 `s.mu.RLock()`，且 `ListInbounds` 在 `s.inboundRepo.ListAll(ctx)` 完成后立即 `s.mu.RUnlock()`，再执行 `isCoreRunning` 与有界 16-worker 端口探测（绑定 `ctx`）。
- 核查所有 `s.mu` 加锁路径，无同协程嵌套重入；`ConfigService.mu -> NodeService.mu` 锁序严格维持（`ConfigService` 持锁调用 `nodeCacheInv.InvalidateNode` / `InvalidateAll`，而 `NodeService` 在 `ListNodes` / `GetNodeDependencies` / `loadNodeRelayContext` 调用 `localOutboundsProvider` 即 `ConfigService.ListOutbounds` 时均不持有 `NodeService.mu`）。
- `MonitorService.GetDashboardData`、`SystemdSupervisor.GetStatus`、`NodeService.AuthenticateAgent`（及 `getOrBuildStructuralHashPreparsed`）均通过 `singleflight.Group`（`DoChan` + `context.WithoutCancel` + epoch 校验）实现锁外聚合。

### 3. `UserService` 纯远端用户跳过 Master 编译边界 (`user_service.go`) — PASS
- `needsMasterConfigSync(ctx, tagSets...)` 与 `loadLocalInboundTagSet` + `tagsContainLocal` 精确判断是否存在 `NodeID == 0` 的本机入站引用：
  - `CreateUser`、`DeleteUser`、`ResetTraffic`、`ResetSubToken` 及批量方法（`BatchRenew`、`BatchResetTraffic`、`BatchSetStatus`、`BatchDelete`、`CheckAndResetMonthlyTraffic`）在纯远端场景下跳过 `SyncUserToFile` / `SaveConfigQuietly`。
  - `updateUser` 同时传入 `oldTags, newTags` 并额外检查 `modifiedSubRouteInbounds`（防止改邮箱级联变更本机 SubRoute `AllowedUsers` 时漏编译），确保“混合绑定”及“本机 <-> 远端迁移”用户均照常触发 Master 重编译。

### 4. Agent 低内存稳态零写盘与缓存失效 (`internal/agent/*`) — PASS
- **稳态零写盘**：`QuotaStore.UpdatePolicy` 增加 `s.persisted && quotaPolicyEqual(...) && s.state.LocalCircuitBroken == masterBroken && s.state.LocalPendingUsedBytes == 0` 守卫，稳态跳过 `UpdatedAt` 刷新与磁盘写操作；`SyncStateStore.Save` 校验 `hasLast && syncStateEqual` 且文件存在时跳过写盘；`Runner.reconcileSyncResponse` 仅在 `wasBroken || persisted || !resp.UsersUnchanged` 时触发 `saveSyncState`，稳态直接复用只读 `r.desiredUsers` 切片。
- **新哈希 ACK 保留**：`reconcileSyncResponse` 返回 `!resp.UsersUnchanged || persisted`，严格仅跳过哈希未变的纯本地漂移修复多余 ACK，新 `UsersHash` 或 `ConfigJSON` 落盘照常发 ACK。
- **`ConfigManager` 缓存失效**：`HashCurrentConfig` 与 `InspectConfigInbounds` 基于 `statFn` `(ModTime, Size)` 缓存哈希与入站元数据；`validateAndWriteLocked`、`rollbackLocked` 及 `statFn`/`readFn` 错误路径均清空 `m.cache = configFileCache{}`。
- **低分配与独立 Transport**：`metrics_linux.go` + `metrics.go` 复用 4 KiB `bufio.Reader` 零分配解析 `/proc/{stat,meminfo,net/dev}`；`client.go` 构造独立 `*http.Transport` 且保持 `DisableCompression: false`。

### 5. 前端运行时渲染与轮询收敛 (`web/src/*`) — PASS
- **单分支挂载**：新建 `web/src/composables/useDesktopMedia.ts`（`'(min-width: 768px)'`，含旧版 `addListener` 兼容与 `onUnmounted` 清理）；`UserTable.vue` 与 `NodesView.vue` 改用 `v-if="isDesktop"` / `v-else` 单分支挂载（`LogsView.vue` 与 `AuditLogsPanel.vue` 同步接入）。
- **预解析与 `shallowRef`**：`UserSubscriptionService.buildInboundMetaMap` 预构建 `Map<tag, ParsedInboundMeta>`（含 `allowedUsersSet: Set<string> | null`），`UserTable.vue` 计算 `userDisplayRows`；`useUserList.ts` 的 `users`/`availableInbounds`/`userSpeeds` 与 `LogsView.vue` 的 `knownUsers`/`knownInbounds`/`knownOutbounds` 等改 `shallowRef`；`selectedUserIdSet` 改 `Set`；`NodesView.vue` 与 `DashboardView.vue` 预计算 `nodeDisplayRows`；`LogsView.vue` 在 `keyedRawLines` / `keyedRemoteLines` 预计算 `_lineClass` 与 `lower`。
- **轮询收敛与生命周期**：`DashboardView.vue` 使用 `Promise.all` 并发请求 `/dashboard` 与 `/reality/status`，并将 `/reality/status` 周期降至 `60_000ms`；`App.vue` 托管清理 `refreshToastTimer`、仅在 `isBlankLayout` 变更及 `storage` 事件同步 `localStorage`，并在 `/` 路由跳过重叠的 `/service/status` 定时轮询。

---

## 三、测试断言审计（`tlx diff-tests`）

`tlx diff-tests` 报告工作区相对 `HEAD` 共有 6 个既有测试文件存在删改行（含 Task 1 2 个 + Task 2 4 个），逐一核对确认**无任何断言削弱**：
1. `internal/service/alert_service_test.go`（-2 行）：仅重构 `mockAlertNodeRepo` 字段对齐结构，反而在原断言上**强化**新增 `repo.batchCalls == 1 && repo.singleCalls == 0` 断言及 `TestAlertService_CheckNodeQuotas_MultiNodeBatchEliminatesNPlusOne`。
2. `internal/service/config_service_test.go`（-1 行）：将 `mockInboundRepoWithList.ListAll` 的直接切片返回改为防御性拷贝，消除并发测试数据竞争，其余为纯新增测试。
3. `internal/adapter/repository/user_repo_test.go`（-1 行，Task 1）：将 `BatchSyncTraffic(ctx, deltas1, nil, ...)` 扩展为传入 `inDeltas` 并新增入站流量与 SQL 聚合断言。
4. `internal/delivery/http/middleware/limiter_test.go`（-2 行，Task 1）：拆分 `CF-Connecting-IP` 与 `PANEL_TRUST_CF_HEADER` 双用例并新增 `TestResolveRequestOrigin`。
5. `internal/delivery/http/router_protection_test.go`（-2 行，Task 1）：将 `t.Logf` 伪断言强化为 `t.Fatalf` 硬断言并新增安全响应头校验。
6. `internal/service/setting_service_test.go`（-4 行，Task 1）：按核心路径运行时只读策略更新旧断言并新增脱敏/报错测试。

---

## 四、Spec 标脏摘要（`tlx spec check`）

`tlx spec check` 报告 7 个 scoped Spec 处于标脏状态（与 Task 1+2 累积改动一致；按 `plan.md` 约定在 Task 1–4 全部收尾后统一执行 `tlx-sync-spec`）：
- `.trellis/spec/backend/database-guidelines.md`
- `.trellis/spec/backend/index.md`
- `.trellis/spec/backend/quality-guidelines.md`
- `.trellis/spec/frontend/api-and-dataflow.md`
- `.trellis/spec/frontend/components-and-routing.md`
- `.trellis/spec/frontend/index.md`
- `.trellis/spec/frontend/quality-guidelines.md`

---

## 五、非阻塞 Warning 与 0.1% 风险自白

1. **[Warning 1] 真实浏览器交互与断点切换未在无头/真实浏览器实操验证**：`UserTable.vue` / `NodesView.vue` 的 `v-if="isDesktop"` 跨断点缩放、`DashboardView.vue` 并发加载与 `App.vue` 轮询收敛均基于源码走查、`eslint`、`vue-tsc`、`vite build` 与 `vite build --mode demo` 验证，尚未在真实浏览器 Playwright/Puppeteer 会话中实际渲染截图核对。
2. **[Warning 2] `web/` 全仓 `npm run format:check` 存在历史格式差异**：本次 Task 2 修改的全部 10 个前端文件已实跑 `npx prettier --check` 全数通过，但仓库中未触碰的既有历史文件仍有 Prettier 格式差异（不影响 `gate` 与构建）。
3. **[Warning 3 / 0.1% 风险自白] `shallowRef` 不可变约定与静态测试边界**：
   - `useUserList.ts`（`users`/`userSpeeds`/`availableInbounds`）与 `LogsView.vue`（`knownUsers`/`knownInbounds`/`knownOutbounds`）依赖整引用替换更新视图；若后续维护者对数组/字典做就地 `push`/属性赋值而未替换顶层 `.value`，Vue 视图将不会触发重渲染。
   - `MetricsCollector.Collect` 所在的 `internal/agent/metrics_linux.go` 在 Windows 验收机上通过 `GOOS=linux GOARCH=amd64 go vet` 与平台无关的 `parseProc*Reader` 单元测试（`AllocsPerRun` 0 allocs）验证，未在真实 Linux 内核 `/proc` 上实跑集成采点。
