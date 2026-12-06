---
covers:
  - internal/agent/**
  - internal/xrayrpc/**
  - internal/service/node_*.go
watch:
  - internal/agent/config_manager.go
  - internal/agent/runner_reconcile.go
  - internal/agent/spool.go
  - internal/agent/sync_state.go
  - internal/service/node_service.go
  - internal/service/node_snapshot_cache.go
  - internal/service/node_sync_service.go
  - internal/service/node_command_service.go
ignore:
  - "**/*_test.go"
  - internal/service/node_install_script.go
  - internal/service/node_relay.go
---

# Multi-Node Agent SSOT & Sync Contracts

> 多节点 `xray-agent` 权威配置下发、本地状态持久化、异步指令、节点双层缓存与跨服务锁序契约（实行合并替换制）。

---

## 1. 本机与远端隔离、Master SSOT 与零断流落盘

- **本机 vs 远端硬隔离**：`xray.Manager.AddUser/RemoveUser` 入口必检 `inbound.IsLocal()`；Master Raw JSON 写入（`validateRawInboundsOwnershipLocked`）必拦截与远端入站碰撞的 `tag`；远端 SS/SS2022 增量热更须通过 `AgentSyncUser.Method` 透传套件并纳入 `UserSyncer` 比对。
- **Master SSOT、零断流落盘与跨节点在线 IP 隔离**：Master `cachedNodeSnapshot`（`ConfigHash` 控 reload，`FullConfigHash` 比对 `req.DiskConfigHash` 控落盘）是唯一配置权威，**严禁 Agent 本地 Patch `config.json`**。仅用户变更时 Agent 必须先 `ConfigManager.Persist`（临时文件 → `xray -test` → `.bak` → 原子 `Rename`，不重启 Xray）再 gRPC `ReconcileWithRuntime`；跳过 `relay-auto:*@internal`、`*@trojan.local` 与磁盘静态客户端；上游 gRPC 线协议严格对齐 `HandlerService.GetInboundUsers`、`StatsService.GetSysStats`（`Uptime=10`，`Unimplemented` 时降级）与 `StatsService.GetStatsOnlineIpList`（`NotFound` 归空集，Agent 心跳 best-effort 附带可选 `onlineUsers`）。Master `HandleAgentSync` **严禁轻信越权邮箱**：仅采信归属当前 `nodeID` 启用入站（`snap.Users`）的在线 IP 上报，越权邮箱记 `Warn` 丢弃防跨节点 `IPLimit` DoS，且节点删除时同步清除该节点的在线 IP 源。

---

## 2. Agent 状态持久化、stat 缓存与 ACK 节流

- **Agent 状态持久化（`spoolDir` 三文件）与稳态零无谓 `fsync`**：`pending_batch.json`（单未确认流量批次，损坏隔离为 `.corrupt`，`Ack` 校验 `BatchID`）、`quota_state.json`（离线配额与 95% 本地硬熔断标记，复用 `domain.CalcTrafficByMode`/`ReachedQuotaThreshold`）、`sync_state.json`（与磁盘 SHA-256 比对避免 Agent 健康重启触发 Xray reload）统一由零重依赖泛型 `atomicJSONFile[T]`（`internal/agent/atomic_json.go`）承载原子落盘与 `.corrupt` 隔离。稳态下 `SyncStateStore.Save`（对比 `syncStateEqual` 且文件存在）与 `QuotaStore.UpdatePolicy`（策略/熔断/待计字节无变化）均跳过写盘与 `f.Sync()`，实现零无谓 `fsync`。
- **`ConfigManager` stat 缓存与 ACK 节流红线**：`ConfigManager` 对 `HashCurrentConfig` 与 `InspectConfigInbounds` 按 `(size, modTime)` 缓存哈希与入站元数据（写盘或回滚后立即失效），消除稳态心跳重复读盘；`reconcileSyncResponse` 仅在配置落盘或用户列表变更（`!resp.UsersUnchanged || persisted`）时返回 `applied=true` 触发 1 次轻量确认 `sendConfigAck`（`HostMetrics: nil, TrafficBatch: nil`），纯本机漂移自愈严禁额外发 ACK，且 Master 对 `ConfigUnchanged && UsersUnchanged` 的响应不得触发递归 ACK。

---

## 3. 异步指令、节点双层缓存与锁序

- **60s `WriteTimeout` 与异步 `NodeCommand`**：`http.Server.WriteTimeout = 60s` 且默认心跳 `60s`（在线判定窗口 `180s`），因此**严禁 HTTP Handler 同步等待 Agent**。耗时 >5s 或跨节点动作（`log_tail`/`geodata_update`/`agent_upgrade`/`probe_rtt`）一律走 `NodeCommand`（`180s` TTL、同目标去重复用、客户端取消禁删队列、跨节点归属校验 `404`、Agent 后台 `cmdWG` 非阻塞执行并即时 POST 回报/失败入 32 条补传队列）；节点写接口返回前均须 `RefreshComputed` + `RefreshSyncStatus`。
- **Agent OTA 自升级 fail-closed 红线（`SelfUpdater` & `Runner`）**：仅支持 Linux `amd64`/`arm64`；下载与重定向（`CheckRedirect`）强制 HTTPS、硬限 64MB、同目录临时文件防跨文件系统 `EXDEV`；强制校验 SHA-256（请求显式 `expectedSha256` 或自动拉取同源 `checksums.txt`）、ELF64+目标架构头与 `-version` 5s 冒烟测试，`.bak` 原子替换且异常自动回滚；`Runner` 必须先完成 `deliverCommandResult` 回报 Master 后再异步调度自身 `SIGTERM` 重启（`POST /api/admin/nodes/:id/agent-upgrade` 拒绝 `id==0` 并记录 `node_agent_upgrade` 审计日志）。
- **出站 TCP/TLS RTT 探测与内存缓存（`RTTProber` & `NodeService.rttCache`）**：`POST /api/admin/nodes/:id/probe-rtt` 对 `nodeId == 0`（Master）执行有界同步探测，对远端节点无目标时直接返回空集、有目标时入队 `probe_rtt` 异步指令并缓存；`GET /api/admin/nodes/:id/outbound-rtt` 恒返回非 `null` `results` 数组。`RTTProber` 阻断云元数据（`169.254.0.0/16`、`fd00:ec2::254`、`fe80::/10`）及未指定地址（`0.0.0.0/8`、`::/128`）并直连解析 IP（允许私网/VPC 中转 IP），并发上限 4、单目标 5s、最多 32 目标且按 `tag` 稳定排序；`purgeNodeMemoryState(nodeID)` 必须同步清除 `rttCache[nodeID]`。
- **双层缓存失效（`NodeService`）**：
  - 用户类变更及流量超额调 `InvalidateUsers()` 仅清 `snapshots`，保留 `structuralHashes` 使 `ListNodes` 零重编译；但 `UpdateUser` 改邮箱级联修改远端 `SubRoutesJson` 时须先对受影响节点调 `InvalidateNode` 再调 `InvalidateUsers()`；
  - 任意节点（含远端）执行 `SaveOutboundByNode`、`DeleteOutboundByNode`、`DeleteNodeWithAction`、`saveAndApplyRawConfigLocked`（含 `RollbackSnapshot`）后均须触发 `invalidateAllNodeCaches()`。
- **跨服务叶锁红线与回归守卫**：跨服务锁序固定为 **`ConfigService.mu → NodeService.mu`（叶锁）**，严禁反向持锁，严禁持有 `NodeService.mu` / `Runner.mu` 期间执行 HTTP/gRPC/磁盘阻塞 I/O 或调用 `singleflight`；`ListNodes` 保持单次预加载 + 有界 `errgroup`，单节点损坏降级空哈希而非整表 500；核心 E2E（如 `agent_e2e_test.go`）必须注入非空 `xrayManager` 覆盖本机+远端共存。
