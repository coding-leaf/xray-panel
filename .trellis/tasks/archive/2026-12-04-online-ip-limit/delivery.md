# Delivery Report: online-ip-limit

> 验收结论：**PASS（0 Blockers，3 Nits）**
> 验收角色：独立只读验收（未修改任何业务或测试文件）

---

## 1. 测试断言审计

### `tlx diff-tests` 实测输出
```text
Test Assertion Diff Audit:
  WARNING — Modified/deleted existing tests:
  - internal/adapter/xray/xray_integration_test.go (removed lines: 1)
  - internal/xrayrpc/grpc_client_test.go (removed lines: 3)
  Added new test files: internal/service/ip_limit_service_test.go
```

- **既有测试告警逐行核查（零断言削弱或删除）**：
  - `internal/adapter/xray/xray_integration_test.go`（+7/-1）：仅将注释 `// 3. QueryTrafficStats` 更新为 `// 3. QueryTrafficStats & GetUserOnlineIPs`，并新增基于本机真实 `temp/xray.exe` 的 `client.GetUserOnlineIPs` 线协议断言。
  - `internal/xrayrpc/grpc_client_test.go`（+85/-3）：仅将 `mockStatsServer` 升级嵌入 `UnimplementedStatsOnlineServiceServer` 并改用 `RegisterFullStatsServiceServer` 注册完整 `StatsService`，同时末尾新增 `TestGRPCClient_GetAndQueryUsersOnlineIPs`（覆盖排序去重、`NotFound` 归空、`relay-auto:*` 跳过与批量查询）。
- **新增测试覆盖**：
  - 新增 `internal/service/ip_limit_service_test.go`：覆盖多节点去重聚合、默认仅告警防误杀、开启自动限流（写 `suspended_until`、本地 gRPC 踢出、失效远端缓存、审计 `ip_limit_suspend`）、冷却到期自动恢复（纯控制面 `xrayManager == nil` 同样生效、审计 `ip_limit_recover`）、跨节点越权邮箱丢弃告警、节点删除清理、手动 `UnsuspendUser` 与 `SetUserEnabled(true)` 清零挂起。
  - 既有测试文件纯新增：`proto_test.go`（`TestGetStatsOnlineIpList_WireCompatibilityAndGRPC`）、`compiler_test.go`（`TestXrayCompiler_EnablesStatsUserOnline`）、`user_test.go`（`IsSuspendedAt`/`IsActiveAt` 与 `UserOnlineIPTracker` TTL/上限/去重）、`user_repo_test.go`（`TestUserRepo_UpdateSuspendedUntil_PreservesTrafficAndEnabled`）、`runner_test.go`（`TestRunner_ReportsOnlineUsersAndSkipsRelayAutoBestEffort`）、`bot_test.go`（`SendIPLimitAlert`/`SendIPLimitRecovered` HTML 转义）、`alert_service_test.go`（冷却防刷屏）、`setting_service_test.go`（`ip_limit_*` 默认值与 `1..1440` 边界校验）、`traffic_sync_test.go`（独立于 `xrayManager == nil` 的 15s 巡检）、`handler_user_test.go`（`/api/users/:id/unsuspend` 200/404/JWT 与 `/api/users/speeds` 运行态拼装）。

---

## 2. 改动与偏离

### 改动范围核对
改动严格贴合 `plan.md` 清单 1~9，无越界修改流量计费事务或无关模块；`cmd/agent` 维持零重依赖；所有修改/新增前端文件均在 900 行以内（最大 `UserTable.vue` 为 830 行，新增 100 行 `UserLiveStatusCell.vue` 避免膨胀）：

```mermaid
flowchart LR
    MasterXray["Master Xray (statsUserOnline=true)"] -->|GetStatsOnlineIpList| IPLimit["IPLimitService + UserOnlineIPTracker"]
    Agent["Agent Runner (best-effort, skip relay-auto)"] -->|POST /api/agent/sync onlineUsers| NodeSync["NodeService.HandleAgentSync (节点入站归属隔离)"]
    NodeSync --> IPLimit
    IPLimit -->|"超限 (默认仅告警)"| Alert["AlertService -> Telegram (HTML 转义 + 冷却)"]
    IPLimit -->|"可选自动限流"| Repo["user_repo.UpdateSuspendedUntil (单列更新)"]
    Cron["TrafficSyncJob (15s 独立协程)"] --> IPLimit
    IPLimit --> API["GET /api/users, /users/speeds, POST /users/:id/unsuspend"]
    API --> UI["UsersView / UserLiveStatusCell / UserDetailDrawer + SettingsView / IpLimitPolicySection"]
```

- **前后端与 Demo Mock 逐字节契约核对**：
  - `GET/POST /api/settings`：`ip_limit_auto_suspend`（默认 `"false"`）、`ip_limit_suspend_minutes`（`1..1440`，默认 `"10"`）、`ip_limit_alert_cooldown_minutes`（`1..1440`，默认 `"30"`）在 `setting_service.go`、`useSystemSettings.ts`、`IpLimitPolicySection.vue` 与 `web/src/mock/handlers/settings.ts` 四处完全对齐，非法值后端返回 `400`。
  - `GET /api/users` 与 `GET /api/users/speeds`：新增 `onlineIpCount`、`onlineIps`（始终非 `nil`，JSON 序列化为 `[]`）、`suspendedUntil`（Unix 毫秒），且 `isOnline` 在流量活跃或 `onlineIpCount > 0` 时均为 `true`；前端 `types.ts`、`useUserList.ts`、`UserLiveStatusCell.vue`、`UserDetailDrawer.vue` 与 `mock/handlers/users.ts` 完全对齐。
  - `POST /api/users/:id/unsuspend`：挂载于 JWT + `TokenVersion` `authGroup`，清零 `suspended_until`、恢复本地 gRPC 并失效远端缓存、写入审计日志 `ip_limit_unsuspend`，返回 `200 { message, user }` 或 `404`；管理员启用用户（`SetUserEnabled(true)`、`UpdateUser(enabled:true)`、`BatchSetStatus(enabled:true)`）均自动清零 `suspended_until`。
  - `POST /api/agent/sync`：新增可选 `onlineUsers`（`omitempty`），旧版 Agent 无此字段完全向后兼容；轻量配置 ACK（`HostMetrics == nil`）不会误清空节点在线 IP 快照。
  - `web/dist/**`：由 `mise run gate`（`vite build`）重建，确认 `mock-demo-Bf9iXXbn.js.gz` 保持独立懒分包，并已通过 `go build .` 完成 `go:embed` 验证。
  - Mock 数据合规性：`web/src/mock/state/seedEntities.ts` 全部示例 IP 使用 RFC 5737 文档网段（`192.0.2.*`、`198.51.100.*`、`203.0.113.*`），无真实公网 IP。

### `tlx spec check` 标脏摘要
```text
Spec Check: 6/11 watched spec(s) may be stale:
- .trellis/spec/backend/database-guidelines.md (content-hash)
    changed: internal/adapter/repository/user_repo.go, internal/delivery/cron/traffic_sync.go
- .trellis/spec/backend/index.md (content-hash)
    changed: internal/delivery/http/router.go, main.go
- .trellis/spec/backend/multi-node-agent.md (content-hash)
    changed: internal/service/node_service.go, internal/service/node_sync_service.go
- .trellis/spec/backend/security-and-concurrency.md (content-hash)
    changed: internal/service/setting_service.go
- .trellis/spec/backend/xray-and-protocol.md (content-hash)
    changed: internal/adapter/xray/compiler.go, internal/adapter/xray/manager.go
- .trellis/spec/frontend/api-and-dataflow.md (content-hash)
    changed: web/src/api/users.ts
```

---

## 3. 行为验货

### 核心门禁与行为矩阵

| 场景 | 预期 | 实测证据 |
| :--- | :--- | :--- |
| 全套质量门禁 (`mise run gate`) | `go test ./...` + `go vet ./...` + `vue-tsc` + `vite build` 全通过 | **PASS**（exit 0，8.91s；注：首轮并行跑时无关旧测 `TestDNSHandler_ReadWrite_NodeIsolation_And_Errors` 偶发 Windows `%TEMP%` `RemoveAll` 清理抖动，复跑 `mise run gate` 全绿） |
| 真实 Xray 二进制线协议验证 | `statsUserOnline: true` 编译并通过 `temp/xray.exe` 调用 `GetStatsOnlineIpList` | **PASS**：`TestXrayCore_GRPC_RealBinary` (1.03s，日志确认 `GetUserOnlineIPs against real Xray succeeded (offline user -> 0 IPs)`)、`TestXrayCompiler_EnablesStatsUserOnline` (0.09s) |
| 竞态检测 (`CGO_ENABLED=1 go test -race`) | 9 个改动包全量新旧关键路径 0 数据竞态 | **PASS**：`proto` (2.14s)、`xrayrpc` (2.58s)、`domain` (2.64s)、`repository` (2.09s)、`telegram` (2.46s)、`agent` (2.43s)、`service` (4.10s)、`cron` (2.34s)、`http` (4.20s) 全部 `ok` |
| 二进制构建与 Agent 依赖隔离 | `go build . && go build ./cmd/agent` 成功，Agent 无 `gin\|gorm\|sqlite\|telegram` | **PASS**：均 exit 0；`go list -deps ./cmd/agent` 匹配重依赖为 0 |
| 前端质量门禁 (`lint` / `typecheck` / Prettier / 行数 / 分包) | 0 error/warning，13 个改动/新增文件全过 Prettier，全文件 < 900 行，保留 `mock-demo` 独立分包 | **PASS**：`npm run lint` 0 errors/warnings；`npm run typecheck` 0 errors；13 文件 `prettier --check` 全绿；最大文件 `UserTable.vue` 830 行；产出 `mock-demo-Bf9iXXbn.js.gz` |
| 跨节点上报归属隔离安全 | `HandleAgentSync` 仅接收该 `nodeID` 启用入站授权邮箱，伪造邮箱打 `Warn` 丢弃 | 源码审阅 `node_sync_service.go:204-229` + `ip_limit_service_test.go` 归属隔离单测 **PASS** |
| 单列挂起更新与默认仅告警策略 | `UpdateSuspendedUntil` 不改写 `up_bytes`/`down_bytes`/`enabled`；默认 `ip_limit_auto_suspend=false`；Telegram 全字段 HTML 转义 | 源码审阅 `user_repo.go:96-110`、`ip_limit_service.go:267-447`、`notifier.go:294-339` + 单测 **PASS** |

### 相邻流程防回归抽查
1. **Master-Agent 全链路集成 (`TestMasterAgent_E2E_Integration` & `agent/runner_test.go`)**：实跑 `-race` 全部 **PASS**，验证心跳同步、流量 Spool、配置热更新、Xray 重启自愈与旧版/未实现 `GetStatsOnlineIpList` 的 Xray 服务端兼容（best-effort 降级打 `Warn`，不阻断心跳）。
2. **用户 CRUD / 系统设置 / 路由契约**：`mise run gate` 中全量 `internal/service`、`internal/delivery/http`、`internal/delivery/cron` 测试全部 **PASS**，既有设置保存、JWT/Token 脱敏、用户批量操作与流量同步零回归。

---

## 4. 独立分级

- **Blocker（0）**：无。
- **Nit（3）**：
  1. **多标签页同时打开时的跨端手动解除同步延迟**：`useUserList.ts` 中 `getUserSuspendedUntil` 在 `/api/users/speeds` 不含已离线且已解除限流的用户时会回退读取 `user.suspendedUntil`。本页点击「解除限流」会立即 `fetchAll()` 刷新、冷却自然到期也会随 `Date.now()` 自动消除，仅当另一管理员会话提前解除限流时需等待下一次列表刷新。
  2. **6 份受监控 Spec 待同步**：`tlx spec check` 标记 `database-guidelines.md`、`index.md`、`multi-node-agent.md`、`security-and-concurrency.md`、`xray-and-protocol.md`、`api-and-dataflow.md` 标脏，需通过 `tlx-sync-spec` 合并更新并执行 `tlx spec ack`。
  3. **UI 实机浏览器截图未在本无头环境抓取**：本次验收已通过 `vue-tsc`、`vite build`、ESLint、Prettier 与源码逻辑核对，建议人工在 `npm run dev:demo` 中抽查桌面/移动端渲染排版（见第 5 节）。

---

## 5. 0.1% 风险自白（必填）

1. **真实多客户端并发流下的 `GetStatsOnlineIpList` 返回值验证**：本机 `temp/xray.exe` 集成测试验证了 `statsUserOnline: true` 配置加载以及对离线用户调用 `/xray.app.stats.command.StatsService/GetStatsOnlineIpList` 的真实线协议往返，但未在测试中发起真实代理入站流量产生多条活跃 IP（非空 `map<string, int64>` 的真实线解码仅由手写 `protowire` 与 `bufconn` 单测覆盖）。
2. **大用户量集群下的逐用户 gRPC 轮询开销**：Xray-core 的 `GetStatsOnlineIpList` 接口按单个 `user>>><email>>>>online` 查询，虽已在 `QueryUsersOnlineIPs` 中做有界并发与 10s 超时且仅查启用用户并跳过 `relay-auto:*`，若单节点同时拥有数千名启用用户，15s 巡检周期下的 gRPC QPS 与 Xray 锁竞争仍需在真实大规模环境观测。
3. **最建议人看的 2 处**：
   - 线上开启 `ip_limit_auto_suspend` 前，先以默认“仅告警”模式观察 24~48 小时，确认移动网络切换 / 多节点心跳（60s）TTL 重叠期间无误报；
   - 在 `npm run dev:demo` 下目视检查 `UsersView`（`bob_vmess` 超限红色徽标、`carol_trojan` 限流冷却中徽标与「解除限流」按钮、`UserDetailDrawer` 活跃 IP 列表）及 `SettingsView` 中 `IpLimitPolicySection` 的桌面与移动端布局。
