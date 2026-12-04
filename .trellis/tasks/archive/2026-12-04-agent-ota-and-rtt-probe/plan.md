# Plan: agent-ota-and-rtt-probe

## 给人看（确认后再动工）

### 1. 改动链路图

```mermaid
flowchart LR
    UI["节点工作台概览 & 拓扑页"] -->|"POST /agent-upgrade"| MasterCmd["NodeService 异步命令队列 (去重+TTL)"]
    UI -->|"POST /probe-rtt (node=0 直探 / node>0 下发)"| MasterCmd
    MasterCmd -->|"POST /api/agent/sync 下发 commands"| Agent["Agent Runner (独立并发守卫)"]
    Agent -->|"agent_upgrade"| OTA["SelfUpdater: HTTPS下载 -> SHA256 fail-closed -> ELF64校验 -> -version烟测 -> 原子替换 -> 先回报再平滑重启"]
    Agent -->|"probe_rtt"| RTT["RTTProber: TCP建连 + TLS握手 RTT (防云元数据SSRF)"]
    OTA -->|"POST /api/agent/commands/:id/result"| MasterRes["Master 更新命令状态 & rttCache"]
    RTT -->|"POST /api/agent/commands/:id/result"| MasterRes
    MasterRes -->|"轮询 & 缓存回显"| UI
```

### 2. 决策与变化表

| 场景 / 瓶颈 | 改动前 | 改动后（收益与代价） |
| :--- | :--- | :--- |
| 远端 `xray-agent` 升级 | 需逐台 SSH 登录 VPS 手动执行 `install-agent.sh` | 节点工作台一键下发 `agent_upgrade` 异步命令，复用供应链 fail-closed 安全链（仅允许 HTTPS、强制 SHA-256 校验、ELF64+架构校验、`-version` 烟测、失败回滚 `.bak`）；先回传升级成功回执再延迟 1s 平滑触发进程重启（由 systemd 自动拉起新版本），零失联假超时 |
| 节点出站与中转链路可观测性 | 拓扑页与节点工作台仅能看静态配置关系，无法得知实际中转建连延迟 | 新增共享零依赖 TCP/TLS RTT 探测器：Master（`nodeId=0`）直接测速、远端节点（`nodeId>0`）通过 `probe_rtt` 命令在节点侧实测各外部/中转出站延迟，结果缓存并同时展示于节点工作台概览与拓扑页出站卡片 |
| 探测安全边界 | 无节点侧主动拨号命令 | 目标完全由 Master 从该节点已配置的代理出站派生（防任意目标扫描），拨号侧拦截云元数据段（`169.254.0.0/16`、`fd00:ec2::254`）与 `0.0.0.0/8`，单次最多 32 条、并发上限 4、单目标 5s 超时 |
| 依赖与兼容性 | `cmd/agent` 维持极薄零重依赖 | OTA 与 RTT 探测器全部基于 Go 标准库（`crypto/sha256`、`crypto/tls`、`net`、`net/http`），零新增第三方依赖；旧版 Agent 收到新命令按既定协议返回 `unsupported command type` 不崩溃 |

### 3. 不动区、风险与取舍
- **不动区与边界**：
  - OTA 仅升级 `xray-agent` 本身，**不触碰 `Xray-core` 二进制与 Xray 业务配置**（升级期间代理数据面零中断）；
  - 链路探测仅测出站目标的 TCP 建连与 TLS/REALITY 握手 RTT，不通过代理发起目标网站 HTTP 请求（零额外流量消耗、不依赖第三方测速站）；
  - 不新增 SQLite 表（命令记录与 RTT 缓存沿用 `NodeService` 内存带 TTL 缓存，删节点同步清理）。
- **风险与取舍**：
  - **OTA 自替换与重启时序风险（最高）**：若替换后立即退出进程，Master 会收不到升级成功结果；因此固定时序为「验证通过 → 原子替换磁盘二进制 → 同步回报 `succeeded` 给 Master → 延迟 1s 发 `SIGTERM` 退出交由 systemd 拉起」，并支持非 root/只读路径失败自动保留原文件；
  - **跨文件系统替换风险**：临时下载文件必须建在当前可执行文件同目录（而非 `/tmp`），避免 `os.Rename` 跨挂载点报 `EXDEV`；
  - **TLS 握手校验取舍**：探测 REALITY/自签出站时若强制校验证书会导致合法节点报错，故 RTT 探测使用 `InsecureSkipVerify: true`（仅测传输可达与握手延迟，不传输任何业务凭据）。

### 4. 验收证据（Proof）
- **命令验证**：
  - `mise x -- go test -v ./internal/agent/... ./internal/service/... ./internal/delivery/http/...`（覆盖 OTA 成功/SHA256 不匹配/ELF 非法/烟测失败自动回滚/HTTPS 强校验/先回报再重启回调、RTT TCP+TLS 真实本地测试/元数据 SSRF 拦截/Master 直探与远端异步流转/删节点清缓存/审计日志）
  - `CGO_ENABLED=1 mise x -- go test -race ./internal/agent/... ./internal/service/... ./internal/delivery/http/...`
  - `mise run gate` + `mise x -- go build . && mise x -- go build ./cmd/agent`（校验 `cmd/agent` 零重依赖）
  - `cd web && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build` + 改动文件 Prettier
  - `tlx spec check && tlx diff-tests`
- **视觉/交互验证**：
  - 节点工作台远端概览展示 `xray-agent` OTA 升级卡片（版本比对、高级自定义源折叠区、轮询状态回执）与出站 RTT 延迟卡片；本机 Master 概览支持直测 RTT；拓扑页出站卡片展示实测 TCP/TLS RTT 延迟胶囊并支持顶栏一键测速；Demo Mock 全量同步。

---

## 给 AI 看（执行、关联与接力）

### 改动清单与顺序
1. `internal/domain/node.go` & `internal/agent/protocol.go` — 新增命令类型 `agent_upgrade`、`probe_rtt`，扩展 `AgentCommand` / `AgentCommandResult` 与 `AgentOutboundProbeTarget` / `AgentOutboundProbeResult` / `NodeOutboundRTTResponse` 模型（切片均保证非 `nil`）。
2. `internal/agent/rtt_prober.go` & `rtt_prober_test.go`（新） — 零依赖并发 TCP/TLS RTT 探测器（防云元数据/0.0.0.0 SSRF、有界并发 4、5s 单目标超时），供 Agent 与 Master 共同复用。
3. `internal/agent/self_updater.go` & `self_updater_test.go`（新） — Linux `amd64`/`arm64` fail-closed 安全 OTA 升级器（HTTPS 校验、同目录临时文件 64MB 上限、SHA-256 / `checksums.txt` 校验、ELF64+架构头校验、`-version` 烟测、`.bak` 原子替换与失败回滚、回报成功后触发延迟重启回调）。
4. `internal/agent/runner_commands.go`、`runner.go`、`runner_test.go`、`cmd/agent/main.go` — 接入 `agent_upgrade` 与 `probe_rtt` 命令分发、去重守卫、`deliverCommandResult` 后触发延迟 `SIGTERM` 重启钩子及 `cmd/agent` 默认装配。
5. `internal/service/node_relay.go`、`node_service.go`、`node_command_service.go`、`node_service_test.go` — 抽取 `ExtractNodeOutboundProbeTargets`（支持 `nodeID == 0` Master 与远端节点）；新增 `TriggerAgentUpgrade`、`TriggerNodeOutboundProbe`、`GetNodeOutboundRTT`、结果入 `rttCache` 与删节点清理。
6. `internal/delivery/http/handler_node.go`、`handler_node_test.go`、`router.go` — 挂载 `POST /api/admin/nodes/:id/agent-upgrade`（审计日志）、`POST /api/admin/nodes/:id/probe-rtt`、`GET /api/admin/nodes/:id/outbound-rtt`（全部 JWT 保护，支持 `id=0` 测速）。
7. `web/src/api/nodes.ts`、`web/src/views/nodes/types.ts`、`web/src/mock/handlers/nodes.ts` — 补齐 OTA 与 RTT API 类型封装与 Demo Mock 异步流转。
8. `web/src/views/nodes/composables/useAgentUpgrade.ts`（新）、`useOutboundRtt.ts`（新）、`components/NodeAgentUpgradeCard.vue`（新）、`components/NodeOutboundRttCard.vue`（新）、`WorkbenchRemoteOverview.vue`、`WorkbenchMasterOverview.vue`、`NodeWorkbenchView.vue` — 接入工作台 OTA 升级与 RTT 测速卡片。
9. `web/src/views/TopologyView.vue`、`web/src/views/topology/components/TopologyCanvas.vue`、`web/src/views/topology/components/OutboundNodeCard.vue` — 拓扑页接入自动加载 RTT 缓存、顶栏一键测速按钮及出站卡片 TCP/TLS 延迟胶囊。

### 关联 Spec / Skill / Research
- Spec（`tlx spec match` 命中）：
  - `.trellis/spec/backend/multi-node-agent.md`
  - `.trellis/spec/backend/ops-and-deploy.md`
  - `.trellis/spec/backend/security-and-concurrency.md`
  - `.trellis/spec/backend/error-handling.md`
  - `.trellis/spec/backend/index.md`
  - `.trellis/spec/frontend/api-and-dataflow.md`
  - `.trellis/spec/frontend/components-and-routing.md`
- Skill：`.agents/skills/tlx-plan/SKILL.md`

### Handoff 快照（阶段切换/开新会话前更新）
- **当前环节**：`planning`（等待用户确认 `plan.md` 后执行 `tlx task start agent-ota-and-rtt-probe`）
- **已确认决策**：OTA 仅升级 `xray-agent`（fail-closed SHA-256 + ELF64 + `-version` 烟测 + 先回报再重启）；RTT 探测仅测出站/中转目标 TCP 建连与 TLS 握手延迟（Master 直探 + 远端 Agent 异步命令，展示于节点工作台与拓扑页）。
- **关键文件**：`.trellis/tasks/2026-12-04-agent-ota-and-rtt-probe/plan.md`、`internal/agent/runner_commands.go`、`internal/service/node_command_service.go`、`internal/service/node_relay.go`、`internal/delivery/http/handler_node.go`、`web/src/views/nodes/components/WorkbenchRemoteOverview.vue`、`web/src/views/topology/components/OutboundNodeCard.vue`
- **下一步**：用户确认后运行 `tlx task start agent-ota-and-rtt-probe`，拉起 Swarm 并行施工（`backend` + `frontend` → 只读 `verifier`）。
