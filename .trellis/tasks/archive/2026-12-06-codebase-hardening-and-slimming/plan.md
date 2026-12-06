# Plan: codebase-hardening-and-slimming

## 目标与改动

分 3 个独立可验收阶段完成全栈代码加固、API 契约收束与稳健精简（每阶段跑通全套门禁并汇报确认后再进入下一阶段）：

### Phase 1：消除高风险静默吞错 + 补齐前后端全链路顶层兜底
1. **后端高风险静默吞错修复**：
   - `internal/service/geodata_service.go`：`os.MkdirAll` 与 `RestartService` 失败不再静默忽略，改为显式报错并置失败状态（禁止假 `100% done`）。
   - `internal/adapter/xray/compiler_inbound.go`、`compiler_outbound_routing.go`、`internal/protocol/node_converter.go`、`internal/xrayrpc/protocol_adapter.go`：校验/传播 `json.Unmarshal`/`Marshal` 错误（防止坏 JSON 跳过 Reality 校验或撞坏规则去重键）。
   - `internal/pkg/crypto/reality.go`：检查 `rand.Read(shortBytes[:])` 错误并返回，消除全零 ShortID 风险。
   - `internal/service/user_mutations.go`、`internal/agent/self_updater.go`：Saga 补偿与 OTA 回滚失败记录明确 `slog.Error` 并在错误文案中如实反映回滚失败。
   - `internal/service/audit_log_service.go`、`auth_service.go`、`alert_service.go`、`ip_limit_service.go`、`ticket_service.go`、`sub_service.go`、`user_service.go`、`internal/adapter/repository/audit_log_repo.go`、`internal/adapter/telegram/bot_*.go`、`internal/delivery/http/middleware/gzip.go`、`main.go`：补齐失败返回或 `slog.Warn`/`Error` 记录，消除无日志吞错。
2. **后端全链路顶层 Panic 兜底**：
   - `internal/delivery/http/middleware/logger.go`：`Recovery()` 补齐 `request_id`、`method`、`debug.Stack()` 结构化日志，并检查 `c.Writer.Written()` 防流式响应中途拼坏 JSON。
   - `internal/delivery/http/handler_auth.go`：消除 5 处未检查的 `username.(string)` 断言。
   - 新增轻量零依赖 `internal/pkg/safego`（提供 `Go`/`Run`/`Recover` 辅助，统一打 `slog.Error` + `debug.Stack()`）：
     - 接入 `main.go` 全部 6 个 `errgroup` 顶层服务，确保单服务 panic 转为 error 触发优雅停机与 DB/gRPC 清理阶段；
     - 覆盖 Master 全部后台协程（`http/server.go`、`cron/{traffic,reality,backup}_sync.go`、`telegram/bot.go`、`geodata_service.go`、`ticket_service.go`、`config_inbound.go`、`reality_monitor_service.go`、`node_lifecycle.go`、`xrayrpc/grpc_client.go`、`pkg/cache/cache.go`）；
     - 覆盖 `cmd/agent/main.go`、`internal/agent/{runner,runner_commands,rtt_prober,self_updater}.go`（单次 tick 或异步指令 panic 不拉崩 Agent，且异步指令 panic 上报 `failed`）。
3. **前端高风险静默吞错 + 顶层错误边界**：
   - 新增 `web/src/utils/json.ts`（`safeJsonParse` 带可选 `onError`）与 `web/src/utils/error.ts`（统一 `getErrorMessage`），并在 `DNSView.vue`、`useSystemSettings.ts`、`useRoutingRules.ts`、`useAdminSecurity.ts`、`useMasterDashboard.ts`、`DashboardView.vue`、`useInboundList.ts`、`OutboundsView.vue`、`useUserList.ts`、`TopologyView.vue`、`InboundFormDrawer.vue`、`useOutboundRtt.ts`、`useMasterLogs.ts`、`useDatabaseBackup.ts`、`useActiveNode.ts`、`useNodeWorkbench.ts` 中消除 console-only 静默失败与默认值覆盖风险；修复 `useMasterGeoData.ts` 500ms 轮询异常死循环；修复 `inbounds/schema.ts`、`outbounds/schema.ts` 损坏 JSON 静默清空提示；修复 `App.vue` `handleResetDemo` 未捕获异步错误。
   - 顶层兜底：`web/src/main.ts` 挂载 `app.config.errorHandler`、`window` `error` & `unhandledrejection`；`web/src/router/index.ts` 增加 `router.onError`（chunk 加载失败引导刷新并防无限重载）；新增 `web/src/components/ErrorBoundary.vue` 包裹 `App.vue` 的 `<router-view>`；封装 `createAsyncView`/`createAsyncComponent` 覆盖 24 处 `defineAsyncComponent` 错误回退。

### Phase 2：报错规范统一 + 前后端 API 契约平滑收束
1. **后端统一错误响应与输入校验**：
   - 扩展 `internal/delivery/http/error_response.go`：提供统一 `writeError(c, err, fallbackMsg)`（映射 `domain.Err*` / `service` 哨兵错误到准确 HTTP 状态码 + `{"error": "...", "code": "<MACHINE_CODE>"}`，所有 500 统一走 `writeInternalError` 脱敏）、`parsePositiveUintID(c, param)`（拦截 `<= 0` 与尾随字符）、`bindJSON[T](c)`。
   - 修复 `handler_user.go`、`handler_inbound.go`、`handler_config.go`、`handler_setting.go`、`handler_auth.go`、`handler_geodata.go`、`handler_log.go`、`handler_node.go` 等将 500 误报为 400/401 并透出 `err.Error()` 及负数 ID 绕回问题。
   - 平滑收束管理端成功响应：统一为"直返实体/DTO"或 `{"message": "..."}`，收掉 `handler_inbound.go` Reality 接口的 `{"code":0,"msg","data"}` 与 `handler_log.go`/`handler_audit_log.go` 的 `{"success":true}`，并同步更新前端、`web/src/mock/` 与后端 HTTP 测试。
2. **前端统一 `ApiError` 与全领域 API 收口**：
   - `web/src/api/index.ts`：拦截器统一抛出强类型 `ApiError`（含 `status`/`code`/`message`/`raw`），Mock 同步抛出 `ApiError` 且未匹配路由返回 404 错误；区分只读 POST（如 `/config/validate`、`/settings/test-telegram`）与写操作缓存失效；清理死缓存规则 `/v1/inbounds/reality-status`。
   - 将视图层 79 处裸调 `api.get/post/put/delete` 收口至强类型 `web/src/api/*.ts` 领域模块（修复 `api/users.ts` 倒挂引用 `views/users/types`），消除视图层 5 套错误提取写法与 Reality 三重解包，统一 `streamSettings` 字段访问口径。

### Phase 3：稳健高收益结构精简（目标净减 ~4,000–5,600 非注释行 / 7%–9%）
1. **Go 后端去重精简（预计净减 ~1,700–2,500 行）**：
   - 移除 `internal/adapter/xray/` ↔ `internal/xrayrpc/` 零调用重复文件与纯转发垫片（`account_builder.go`、`protocol_adapter.go`、`proto/alias.go`、`stream_accessor.go` 等），统一 `StreamSettings` DTO（消除 `protocol/node_converter.go` 重复结构）。
   - 收敛 `internal/agent/{spool,quota_store,sync_state}.go` 三份重复原子 JSON 落盘与 `.corrupt` 隔离逻辑为泛型 `atomicJSONFile[T]`。
   - 抽离 `node_command_service.go` 4 处入队模板、`user_batch_cron.go` 批量操作骨架、`alert_service.go` 防抖告警、`ticket_service.go` 重复 URL 解析、`adapter/repository/` 6 个仓储的 `readWriteDB` 嵌入与 Telegram `bot_transport`/`bot_callbacks` 重复锁封装。
2. **Vue 前端去重精简（预计净减 ~2,200–3,000 行）**：
   - 抽取共用 `useVisibilityPoll`、`useKeepAliveRefresh`、`runConfirmedAction`、`<Select>` 基础组件，替换 `AuditLogsPanel.vue`/`ConfigView.vue` 手写弹窗为 `<Modal>`，去重 `App.vue` 桌面侧栏/移动抽屉导航与死代码（`getNode`、`formatDuration`、重复 `formatUptime`/`formatAuditTime`/`getSyncBadge`）。
   - 提炼 11 个桌面/移动双布局表格的共用单元格、状态徽标、操作按钮栏与空态片段，共享 `inbounds/schema.ts` 与 `outbounds/schema.ts` 公共流/安全参数序列化逻辑。
3. **Spec 同步与验收**：按实际变更同步更新 `.trellis/spec/backend/error-handling.md` 与 `.trellis/spec/frontend/api-and-dataflow.md`，执行 `tlx spec check && tlx diff-tests`。

## 不动区与风险

- **严格向后兼容不动区**：
  - 远端 Agent 协议（`/api/agent/sync`、`/api/agent/commands/:id/result`）响应结构不变，避免老版本远端 Agent 断联；
  - 公开订阅 `/sub` 保持纯文本错误响应供代理客户端读取；登录 2FA 保留 `require2fa` 标志；
  - `cmd/agent` / `internal/agent` 保持零重依赖（`internal/pkg/safego` 仅依赖标准库）；
  - 不修改 SQLite 表结构与 `config.json` 持久化格式；不删除任何现有产品功能；不破坏 `TestLogScannerBytes_ZeroAllocations`（0 allocs/op）与 `web/src/mock/env.ts` 零静态导入分包边界。
- **主要风险与缓解**：
  - 编译器改严 JSON 校验后，需核查现有单测是否存在故意传非法 JSON 期望静默忽略的用例，并与合理业务语义对齐；
  - Phase 2 修改 Reality 与 ClearLogs 响应结构时，须同步改动后端 handler、后端单测、前端 API、前端调用方与 `web/src/mock/`，确保 Demo 与生产一致。

## 验证方式

每个 Phase 完成后均实跑并通过以下门禁后再汇报交付：
1. `mise run gate`（Go test + Go vet + `vue-tsc --noEmit` + `vite build`）
2. `cd web && mise x -- npm run format:check && mise x -- npm run lint`（0 errors, 0 warnings）
3. `mise run build:backend && mise run build:agent`（验证双二进制与 `cmd/agent` 零重依赖构建）
4. `CGO_ENABLED=1 mise x -- go test -race ./...`（并发与新增 panic 恢复路径竞态校验）
5. Phase 3 收尾前补跑 `tlx spec check && tlx diff-tests` 与代码行数前后对比统计，并按需核验关键前端交互与错误边界回退。

## 关键文件与接力

- **关键文件**：
  - Phase 1：`main.go`、`cmd/agent/main.go`、`internal/pkg/safego/`、`internal/delivery/http/middleware/logger.go`、`internal/service/{geodata,user_mutations,audit_log,auth,alert,ip_limit,ticket,sub,user}_*.go`、`internal/adapter/xray/compiler_*.go`、`internal/agent/{runner,runner_commands,self_updater,rtt_prober}.go`、`web/src/{main.ts,App.vue,router/index.ts,components/ErrorBoundary.vue,utils/json.ts,utils/error.ts}`
  - Phase 2：`internal/delivery/http/{error_response,handler_*}.go`、`web/src/api/**`、`web/src/mock/**`
  - Phase 3：`internal/adapter/xray/**`、`internal/xrayrpc/**`、`internal/agent/{spool,quota_store,sync_state}.go`、`internal/service/{node_command_service,user_batch_cron,alert_service}.go`、`internal/adapter/repository/**`、`web/src/views/**`、`web/src/components/**`、`web/src/composables/**`
- **已确认决策**：平滑收束 API 契约（错误 `{"error","code"}`，成功直返数据或 `{"message"}`，保 Agent `/api/agent/*` 与 `/sub` 兼容）；稳健精简（零功能删减，净减 7%–9%）；分 3 批验收交付。
- **下一步**：待用户确认本计划后执行 `tlx task start codebase-hardening-and-slimming`，启动 Phase 1 实现与门禁验收。
