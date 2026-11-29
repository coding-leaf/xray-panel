# Multi-Node Direct Agent & Traffic Failover — Architecture Design

## 1. High-Level Topology

```
                  +--------------------------------------------------+
                  |        xray-panel Master (1GB RAM VPS)           |
                  |  Go Single Binary + Embedded Vue + SQLite (WAL)  |
                  |                                                  |
                  |  [Admin UI / TG Bot]  [Sub Aggregator /sub/:tok] |
                  |  [Local Node (NodeID=0) -> local Xray gRPC]      |
                  |  [Agent Control Plane: POST /api/agent/sync]     |
                  +-------------------+------------------------------+
                                      ^  HTTPS Short-Polling (15-30s)
                                      |  Bearer NodeToken + Hash Short-Circuit
             +------------------------+------------------------+
             |                                                 |
+------------+-------------------------+  +--------------------+-------------------+
| Direct Node A (e.g. US/SG/JP Direct) |  | Direct Node B (Backup Direct VPS)      |
|  - xray-agent (cmd/agent, <10MB RAM) |  |  - xray-agent (cmd/agent, <10MB RAM)   |
|  - Official xray-core (latest proto) |  |  - Official xray-core (latest proto)   |
|  - Local gRPC 127.0.0.1:8080         |  |  - Local gRPC 127.0.0.1:8080           |
|  - Local traffic spool + self-cap    |  |  - Local traffic spool + self-cap      |
+--------------------------------------+  +----------------------------------------+
```

## 2. Core Architectural Principles

1. **1GB RAM & SQLite Single-Writer Safety**：
   - 保持 `SetMaxOpenConns(1)` WAL 模式，绝不引入外部 DB/Redis；
   - Master 在内存中维护每个节点的 `ConfigHash` 与 `UsersHash` 摘要缓存（`sync.RWMutex`），心跳无变化时 **0 次 DB 读**；
   - Agent 流量上报合并为单事务批量累加（复用 `BatchSyncTraffic` 思路），附带 `(node_id, batch_id)` 幂等去重表，消除锁竞争。
2. **Official Xray Binary Decoupling**：
   - 远端节点运行官方原版 `xray` 二进制而非内嵌库，确保第一时间支持 XHTTP / Reality 等最新协议参数；
   - `cmd/agent` 独立编译，剥离 `web/dist`、SQLite、Gin 与 Telegram 依赖，仅复用 `internal/adapter/xray` 与轻量标准库 HTTP Client，常驻内存控制在 `<10MB`。
3. **Zero-Migration Backward Compatibility**：
   - `Inbound.NodeID` 默认 `0` 表示当前 Master 本机（Local Node）；
   - 现有 `SubRoute`、`ConfigService`、`TrafficSyncJob` 仅操作 `NodeID == 0` 的本机入站，现有 JP 单机升级零迁移风险；
   - `Inbound.Tag` 维持全局唯一（如 `jp-main-vless`、`us-direct-xhttp`），现有 `User.InboundTags` 授权机制天然兼容多节点。
4. **Pull-Only, Zero Inbound Control Port**：
   - 所有远端节点均由 Agent 主动发起 HTTPS 请求连 Master，节点机不暴露任何管理端口，天然穿透 Cloudflare/Nginx 反代与 NAT VPS。
5. **Failure-Safe Configuration & Autonomous Protection**：
   - 配置下发遵循 `tmp file -> xray run -test -> atomic rename -> reload -> gRPC probe -> auto-rollback on failure`；
   - 流量采集遵循 `gRPC reset=true -> local spool with batch_id -> POST /api/agent/sync -> ack & delete spool`；
   - 节点硬熔断（M3）在面板在线时由 Master 下发 `desired_state=circuit_broken`，面板失联时由 Agent 本地持久化配额触发自治熔断。

## 3. Data Model Evolution (Across M1–M4)

| Table | Milestone | Purpose |
| :--- | :--- | :--- |
| `nodes` | M1 (core) / M3 (quota fields) | 远端节点元数据、认证 Token Hash、状态、心跳、主机/网卡统计、月流量配额与水位状态 |
| `inbounds` (`+node_id`) | M1 | 新增 `node_id`（`default:0`，索引），区分本机与远端节点入站 |
| `node_traffic_batches` | M1 | `(node_id, batch_id)` 唯一索引，保证跨网重试流量上报严格幂等，定期清理过期记录 |
| `node_traffic_logs` | M3 | 按节点按日/按账期统计 Xray 与网卡双口径流量 |
| `invite_codes` | M4 | 复用 Ticket 高熵码机制的限次邀请码与默认配额模板 |

## 4. Security Boundaries

- **Per-Node Least-Privilege Token**：每节点独立 32 字节高熵随机 Token，数据库仅存 `SHA-256` 哈希与前缀提示（展示一次，支持随时重置吊销）；Agent 中间件校验 `Authorization: Bearer <token>` 后仅注入该 `node_id` 上下文，严禁跨节点或越权访问管理 API。
- **Credential Hygiene**：禁止在日志、测试、代码或安装脚本中硬编码任何真实 IP、域名或明文 Token。
- **HTTPS Enforcement**：生产环境安装脚本强制校验 Master URL（支持显式 `--insecure` 仅用于内网自签调试）。

## 5. Rollback & Incremental Delivery

- 每个 Milestone（M1 → M2 → M3 → M4）均为独立可编译、可测试、可回滚的交付单元；
- M1 仅扩展表结构与新增 `/api/admin/nodes`、`/api/agent/sync` 和 `cmd/agent`，不改变任何既有单机用户路由与订阅输出，零回归风险。
