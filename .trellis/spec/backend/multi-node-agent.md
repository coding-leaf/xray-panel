---
covers:
  - internal/agent/**
  - internal/xrayrpc/**
  - internal/service/node_*.go
watch:
  - internal/agent/protocol.go
  - internal/agent/sync_state.go
  - internal/service/node_sync_service.go
  - internal/service/node_command_service.go
ignore:
  - "**/*_test.go"
  - internal/service/node_install_script.go
  - internal/service/node_relay.go
---

# Multi-Node Agent SSOT & Sync Contracts

## 1. Master SSOT、隔离与线协议兼容

- **严禁 Agent 本地 Patch `config.json`**：Master `cachedNodeSnapshot`（`ConfigHash` 控 reload，`FullConfigHash` 比对 `DiskConfigHash` 控落盘）为唯一权威；仅用户变更时先 `ConfigManager.Persist`（`xray -test` + `.bak` 原子替换，不重启 Xray）再 gRPC `ReconcileWithRuntime`，跳过 `relay-auto:*@internal`、`*@trojan.local` 与静态客户端。`InspectConfigInbounds` 严格遵循 Xray 优先级（非 nil `Clients` 含 `[]` 优先于 `Users`，禁止合并，去重 `StaticEmails`），`api` `dokodemo-door` 入站使用 `rewriteAddress: "127.0.0.1"`。
- **跨节点安全隔离**：Master `HandleAgentSync` 仅采信归属当前 `nodeID` 启用入站（`snap.Users`）的 `onlineUsers`，越权邮箱丢弃防跨节点 `IPLimit` DoS；协议字段扩展必须向后兼容老 Agent（`omitempty`，零值不覆写 DB 已有状态）。

## 2. Agent 本地状态与稳态零 `fsync` 暗坑

- `spoolDir` 三文件（`pending_batch.json`、`quota_state.json`、`sync_state.json`）经泛型 `atomicJSONFile[T]` 落盘并隔离 `.corrupt`。
- **稳态跳过写盘暗坑**：`SyncStateStore.Save` 靠 `syncStateEqual` 跳过稳态 `fsync`，**新增 `SyncState` 字段必须同步更新 `syncStateEqual`、`snapshotSyncStateLocked()` 与 `restoreStartupState()`（置于熔断/哈希早退之前）**，否则跨重启丢失。
- **ACK 节流**：仅 `!resp.UsersUnchanged || persisted` 时发 1 次轻量 `sendConfigAck`，纯本机漂移自愈禁发 ACK，防递归 ACK。

## 3. 异步指令、OTA 与跨服务锁序

- **严禁同步等 Agent**：`http.Server.WriteTimeout = 60s`（默认心跳 60s、在线窗口 180s），耗时/跨节点动作一律走异步 `NodeCommand`（180s TTL、同目标去重、跨节点 404）；自重启类指令必须遵守 **Report-Before-Restart**（先 `deliverCommandResult` 回报 Master，再异步 `ScheduleSelfSIGTERM`）。
- **Agent OTA fail-closed**：仅 Linux `amd64`/`arm64`，HTTPS + 64MB 上限 + 同目录防 `EXDEV` + SHA-256 + ELF64/架构 + `-version` 5s 烟测 + `.bak` 回滚。
- **RTT 探测**：`RTTProber` 阻断云元数据（`169.254.0.0/16`、`fd00:ec2::254`、`fe80::/10`）及未指定地址，允许私网/VPC 中转 IP；`purgeNodeMemoryState` 须清 `rttCache[nodeID]`。
- **双层缓存与叶锁红线**：
  - `InvalidateUsers()` 仅清 `snapshots` 保留 `structuralHashes`（改邮箱级联远端 `SubRoutesJson` 须先 `InvalidateNode`）；出站/删节点/Raw 配置变更须 `invalidateAllNodeCaches()`。
  - **跨服务锁序固定 `ConfigService.mu → NodeService.mu`（叶锁）**，严禁反向持锁；严禁持 `NodeService.mu` / `Runner.mu` 执行网络/gRPC/磁盘 I/O 或 `singleflight`；核心 E2E（`agent_e2e_test.go`）须注入非空 `xrayManager`。
