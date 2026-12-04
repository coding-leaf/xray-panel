# Plan: online-ip-limit

## 给人看（确认后再动工）

### 1. 改动链路图

```mermaid
flowchart LR
    MasterXray["Master Xray (statsUserOnline=true)"] -->|GetStatsOnlineIpList| IPLimit["IPLimitService & 全局去重 OnlineIPTracker"]
    AgentXray["远端 Agent Xray"] -->|心跳 onlineUsers (节点归属隔离)| NodeSync["NodeService.HandleAgentSync"]
    NodeSync --> IPLimit
    IPLimit -->|"OnlineIPCount > IPLimit"| Alert["Telegram 超限告警 (冷却防刷屏)"]
    IPLimit -->|"可选自动限流开启"| Suspend["持久化 SuspendedUntil + 立即踢出 Master gRPC + 失效远端用户缓存"]
    Cron["TrafficSyncJob (15s 巡检)"] -->|"冷却到期"| Recover["清零 SuspendedUntil + 自动恢复 gRPC/远端授权"]
    IPLimit --> UI["用户表/详情抽屉: 实时在线 IP 数/列表、限流状态与一键解除"]
```

### 2. 决策与变化表

| 场景 / 瓶颈 | 改动前 | 改动后（收益与代价） |
| :--- | :--- | :--- |
| 用户在线判定与 IP 观测 | `User.IPLimit` 仅存库不生效；在线状态只靠流量速率倒推，无法看到实时活跃来源 IP | 编译模板开启 `policy.levels["0"].statsUserOnline: true`，接入 Xray 原生 `GetStatsOnlineIpList`（Master + 远端 Agent 联合采集、全集群按 IP 去重），真实反映在线设备数与活跃 IP 列表；代价是更新配置模板后会触发一次平滑重载使统计生效 |
| 跨节点在线 IP 上报安全 | 远端 Agent 心跳不含在线 IP 数据 | 心跳新增可选 `onlineUsers` 字段（向后兼容旧版 Agent），Master 侧严格按当前 `nodeID` 启用入站归属校验，越权/未知邮箱直接告警丢弃，阻断受损边缘节点伪造 IP 触发全局用户限流 DoS |
| `IPLimit` 超限处置与冷却恢复 | 无任何超限告警或限流能力 | 默认**仅告警防误杀**（可配置告警冷却时间）；开启可选自动限流后，写入独立 `users.suspended_until` 字段（不覆盖管理员 `enabled` 开关），立即通过 gRPC 与远端用户快照踢出，冷却到期自动恢复并通知，且支持面板一键「解除限流」 |
| 纯控制面/无本地 Xray 兼容 | 依赖本地 Xray 的巡检在纯控 Master 上容易停摆 | 在线 IP 聚合与 `IPLimit` 冷却恢复在独立巡检分支运行，即便 Master 未运行本地 Xray，也能对远端节点上报的在线 IP 完整执行告警、限流与到期恢复 |

### 3. 不动区、风险与取舍
- **不动区与边界**：
  - 不修改现有流量计费口径与 `ApplyNodeTrafficBatch` / `BatchSyncTraffic` 事务逻辑；
  - 不引入 `github.com/xtls/xray-core` 重依赖（`internal/xrayrpc/proto` 继续保持零重依赖轻量 wire 协议，`cmd/agent` 维持极薄体积）；
  - 不覆写管理员手动控制的 `users.enabled` 字段（自动临时限流完全隔离在新增 `default:0` 的 `users.suspended_until` 列，零停机迁移且重启不丢状态）；
  - 不包含第 3 单的 Agent OTA 升级与中转 RTT 探测。
- **风险与取舍**：
  - **Xray gRPC 协议兼容性风险（最高）**：手写 `GetStatsOnlineIpList` protobuf 描述必须与 Xray-core 线上 wire 格式严格一致（`GetStatsRequest{name, reset}` / `GetStatsOnlineIpListResponse{name, map<string,int64> ips}`），且需将未上线用户的 `"not found"` 错误归为空集；通过单测 + 本机 `temp/xray.exe` 真实集成校验兜底；
  - **跨节点心跳延迟导致的瞬时误判**：远端 Agent 默认 60s 心跳，切换网络时旧 IP 在 Xray 侧有短窗口驻留；因此默认关闭自动临时限流（仅告警），并按节点心跳周期设合理 TTL（Master 60s / 远端 `max(3*interval, 180s)`）避免僵尸节点残留 IP；
  - **单次采集耗时控制**：Master 与 Agent 查询 `GetStatsOnlineIpList` 时仅遍历当前活跃/启用用户并跳过内部中转账号 `relay-auto:*`，采用有界并发与短超时，不阻塞心跳与流量同步。

### 4. 验收证据（Proof）
- **命令验证**：
  - `mise x -- go test -v ./internal/xrayrpc/... ./internal/adapter/xray/... ./internal/domain/... ./internal/agent/... ./internal/service/... ./internal/delivery/cron/... ./internal/delivery/http/...`（含 `GetStatsOnlineIpList` wire 编解码、Xray `statsUserOnline` 编译验证、多节点去重与 TTL 过期、跨节点越权邮箱隔离、仅告警 vs 自动限流/冷却恢复/手动解除确定性时间测试）
  - `CGO_ENABLED=1 mise x -- go test -race ./internal/xrayrpc/... ./internal/domain/... ./internal/agent/... ./internal/service/... ./internal/delivery/cron/... ./internal/delivery/http/...`
  - `mise run gate` + `mise x -- go build . && mise x -- go build ./cmd/agent`（校验 `cmd/agent` 依赖隔离）
  - `cd web && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build` + 改动文件 Prettier
  - `tlx spec check && tlx diff-tests`
- **视觉/交互验证**：
  - 用户列表/详情抽屉展示实时在线 IP 数（`N / limit IP`）、活跃 IP 列表、限流冷却中徽标与一键解除限流；系统设置页展示 IP 限流策略配置（默认仅告警、冷却时长、告警冷却）；Demo Mock 同步覆盖。

---

## 给 AI 看（执行、关联与接力）

### 改动清单与顺序
1. `internal/xrayrpc/proto/stats_online.go` & `proto_test.go` — 定义与 Xray-core `/xray.app.stats.command.StatsService/GetStatsOnlineIpList` 线协议严格兼容的 `GetStatsRequest` / `GetStatsOnlineIpListResponse`（基于 `descriptorpb` + `protoimpl`，零 `protoc` 依赖）及客户端/服务端存根与单测。
2. `internal/xrayrpc/grpc_client.go` & `grpc_client_test.go`、`internal/adapter/xray/schema.go`、`compiler.go`、`manager.go`、`compiler_test.go` — 启用 `policy.levels["0"].statsUserOnline: true`；实现 `GetUserOnlineIPs`（忽略 `not found`）与有界并发 `QueryUsersOnlineIPs` 并透传至 `xray.Manager`。
3. `internal/domain/user.go`、`user_speed.go`、`user_online_ip.go`（新）、`user_test.go`、`node.go`、`repository.go` — 为 `User` 新增 `SuspendedUntil`（`default:0`）、`IsSuspendedAt`/`IsActiveAt` 与运行时 `OnlineIPCount`/`OnlineIPs`；扩展 `UserSpeedStatus` 与 `AgentSyncRequest.OnlineUsers`；实现并发安全的多节点去重 `UserOnlineIPTracker`（支持 TTL 淘汰与节点移除）；仓储接口新增 `UpdateSuspendedUntil`。
4. `internal/adapter/repository/user_repo.go` & `user_repo_test.go` — 实现单列定向 `UpdateSuspendedUntil`（保护 `up_bytes`/`down_bytes`/`enabled`）。
5. `internal/agent/protocol.go`、`xray_grpc_adapter.go`、`runner.go`、`runner_test.go` — Agent 心跳采集本机 Xray 活跃用户在线 IP（跳过 `relay-auto:*`，best-effort 不阻断心跳）并通过 `SyncRequest.OnlineUsers` 上报。
6. `internal/adapter/telegram/notifier.go` & `internal/service/alert_service.go` — 新增 HTML 转义的 `SendIPLimitAlert` / `NotifyIPLimitViolation` / `NotifyIPLimitRecovered`（带可配置冷却防刷屏）。
7. `internal/service/setting_service.go` & `setting_service_test.go` — 新增 `ip_limit_auto_suspend`（默认 `"false"`）、`ip_limit_suspend_minutes`（`1..1440`，默认 `"10"`）、`ip_limit_alert_cooldown_minutes`（`1..1440`，默认 `"30"`）的默认回填与校验。
8. `internal/service/ip_limit_service.go` & `ip_limit_service_test.go`（新）、`node_sync_service.go`、`node_lifecycle.go`、`user_service.go`、`user_mutations.go`、`internal/delivery/cron/traffic_sync.go`、`internal/delivery/http/handler_user.go`、`router.go`、`main.go` — 编排 Master 本地采集、远端节点归属隔离入库、超限判定/告警/自动临时限流/到期恢复、管理员 `POST /api/users/:id/unsuspend`（及 `SetUserEnabled(true)` 清零挂起）、`/users` & `/users/speeds` 运行态拼装与 `main.go` 装配。
9. `web/src/api/users.ts`、`web/src/views/users/**`、`web/src/views/settings/**`、`web/src/mock/**` — 展示真实在线 IP 数/活跃 IP 列表/限流冷却状态/一键解除限流，设置页补 IP 限流策略配置，Demo Mock 全量同步。

### 关联 Spec / Skill / Research
- Spec（`tlx spec match` 命中）：
  - `.trellis/spec/backend/multi-node-agent.md`
  - `.trellis/spec/backend/xray-and-protocol.md`
  - `.trellis/spec/backend/database-guidelines.md`
  - `.trellis/spec/backend/security-and-concurrency.md`
  - `.trellis/spec/backend/error-handling.md`
  - `.trellis/spec/backend/index.md`
  - `.trellis/spec/frontend/api-and-dataflow.md`
  - `.trellis/spec/frontend/components-and-routing.md`
- Skill：`.agents/skills/tlx-plan/SKILL.md`

### Handoff 快照（阶段切换/开新会话前更新）
- **当前环节**：`planning`（等待用户确认 `plan.md` 后执行 `tlx task start online-ip-limit`）
- **已确认决策**：实时在线 IP 展示 + TG 超限告警 + 可选自动临时限流（冷却后自动恢复，默认仅告警防误杀）；使用独立 `users.suspended_until` 列不覆写 `enabled`；远端节点上报强制校验节点入站归属隔离。
- **关键文件**：`.trellis/tasks/2026-12-04-online-ip-limit/plan.md`、`internal/xrayrpc/proto/stats.proto`、`internal/adapter/xray/compiler.go`、`internal/domain/user.go`、`internal/agent/protocol.go`、`internal/service/node_sync_service.go`、`internal/delivery/cron/traffic_sync.go`、`web/src/views/users/components/UserTable.vue`
- **下一步**：用户确认后运行 `tlx task start online-ip-limit`，唤醒/启动 Swarm 并行施工（`backend` + `frontend` → 只读 `verifier`）。
