# Delivery Report: agent-ota-and-rtt-probe

> 验收结论：**PASS（0 Blockers，3 Nits）**
> 验收角色：独立只读验收（未修改任何业务或测试文件）

---

## 1. 测试断言审计

### `tlx diff-tests` 实测输出
```text
Test Assertion Diff Audit:
  Modified/deleted existing tests: none
  Added new test files: internal/agent/rtt_prober_test.go, internal/agent/self_updater_test.go
```

- **已有测试变更/删除**：零现有断言被修改或删除。仅在既有测试文件末尾纯新增用例：`internal/agent/runner_test.go`（`TestRunner_AgentUpgrade_ReportBeforeRestartAndProbeRTT`）、`internal/service/node_service_test.go`（OTA 校验/去重、Master 直探与远端异步 RTT 流转、删节点清 `rttCache`）、`internal/delivery/http/handler_node_test.go`（JWT 401、`id==0` 400、HTTPS/SHA256 400、404、审计日志 `node_agent_upgrade`、Master/远端 RTT 200）。
- **新增测试文件覆盖**：
  - `internal/agent/rtt_prober_test.go`：真实本地 TCP + TLS 监听实测 RTT（按 `tag` 排序、区分 TCP 与 TLS RTT）、拦截云元数据（`169.254.169.254`、`fd00:ec2::254`、`fe80::`）与 `0.0.0.0` / `::` / 非法端口、放行合法公网与私网/VPC 中转 IP（RFC 5737 / RFC 1918）。
  - `internal/agent/self_updater_test.go`：基于 `checksums.txt` 的端到端升级成功与 `.bak` 备份保留、fail-closed 安全拦截（非 HTTPS URL、缺失 `checksums.txt`、SHA-256 不匹配、非 ELF 文件、错误 ELF 架构 `arm64` on `amd64`、`-version` 烟测失败干净中止且不污染原文件）。

---

## 2. 改动与偏离

### 改动范围核对
改动严格贴合 `plan.md` 清单 1~9：`go.mod` / `go.sum` 零改动（纯 Go 标准库实现，零新增第三方依赖），`cmd/agent` 维持零重依赖，未触碰 Xray-core 二进制与业务配置；全部 13 个改动/新增前端文件均远低于 900 行上限（最大 `web/src/mock/handlers/nodes.ts` 511 行、`TopologyView.vue` 506 行）：

```mermaid
flowchart LR
    UI["NodeWorkbenchView (OTA + RTT卡片) & TopologyView (测速 + 出站RTT胶囊)"] --> API["web/src/api/nodes.ts + useAgentUpgrade / useOutboundRtt"]
    API --> HTTP["router.go (JWT) -> handler_node.go"]
    HTTP -->|"POST /agent-upgrade (审计)"| Svc["NodeService 异步队列 (dedup + TTL)"]
    HTTP -->|"POST /probe-rtt (node=0 直探 / node>0 入队)"| Svc
    HTTP -->|"GET /outbound-rtt"| Cache["NodeService.rttCache (删节点同步清理)"]
    Svc -->|"sync commands"| Runner["Agent Runner (并发守卫)"]
    Runner -->|"agent_upgrade"| OTA["SelfUpdater (HTTPS+SHA256+ELF64+-version+原子替换 -> 先回报再SIGTERM)"]
    Runner -->|"probe_rtt"| RTT["RTTProber (防元数据SSRF, 并发4, 5s/目标, 最多32条)"]
    OTA -->|"POST /agent/commands/:id/result"| Svc
    RTT -->|"POST /agent/commands/:id/result"| Cache
```

- **前后端与 Demo Mock 逐字节契约核对**：
  - `POST /api/admin/nodes/:id/agent-upgrade`：挂载于 JWT + `TokenVersion` `authGroup`；`id==0` 返回 `400`，节点不存在返回 `404`，非空 `downloadUrl`/`checksumsUrl` 强制 `https://` 且禁空白/控制字符，非空 `expectedSha256` 强制 64 位十六进制（否则 `400`）；去重键 `agent_upgrade:<nodeID>`，写审计日志 `node_agent_upgrade`，返回 `200 { nodeId, commandId, status, message }`。
  - `GET /api/admin/nodes/:id/outbound-rtt`：同时支持 `id == 0`（Master）与 `id > 0`（远端，不存在返回 `404`），返回 `{ nodeId, cached, pending, commandId, status, probedAt, results }`，其中 `results` 始终非 `nil`（序列化为 `[]`），每项字段 `{ tag, protocol, address, port, security, ok, tcpRttMs, tlsRttMs, error, probedAt }` 与 `web/src/api/nodes.ts` 逐字节一致。
  - `POST /api/admin/nodes/:id/probe-rtt`：`id == 0` 同步探测 Master 代理/中转出站（10s 总预算）并写入 `rttCache[0]`；`id > 0` 零目标快路径立即缓存 `[]` 并返回 `pending: false, status: "succeeded"`，有目标时入队/复用 `probe_rtt:<nodeID>` 返回 `pending: true` 并保留既有缓存结果（非 `nil`）。
  - `GET /api/admin/nodes/:id/commands/:commandId`：`NodeCommandSnapshot` 扩展 `previousVersion`、`newVersion`、`appliedSha256`、`restartScheduled`、`probeResults` 与前端 `NodeCommandSnapshot` 及 Demo Mock 完全对齐。
  - `web/dist/**`：经 `mise run gate`（`vite build`）重建并通过 `go build .` 嵌入，确认 `mock-demo-CxE-CAld.js.gz` 保持独立懒加载分包；Mock 与测试零真实公网 IP。

### `tlx spec check` 标脏摘要
```text
Spec Check: 4/11 watched spec(s) may be stale:
- .trellis/spec/backend/index.md (content-hash)
    changed: cmd/agent/main.go, internal/delivery/http/router.go
- .trellis/spec/backend/multi-node-agent.md (content-hash)
    changed: internal/service/node_command_service.go, internal/service/node_service.go
- .trellis/spec/backend/xray-and-protocol.md (content-hash)
    changed: internal/service/node_relay.go
- .trellis/spec/frontend/api-and-dataflow.md (content-hash)
    changed: web/src/api/nodes.ts
```

---

## 3. 行为验货

### 核心门禁与行为矩阵

| 场景 | 预期 | 实测证据 |
| :--- | :--- | :--- |
| 全套质量门禁 (`mise run gate`) | `go test ./...` + `go vet ./...` + `vue-tsc` + `vite build` 全通过 | **PASS**（exit 0，8.91s；注：首轮并行跑时既有旧测 `TestNodeHandler_InternalErrorsRedacted` 偶发 Windows `%TEMP%` `RemoveAll` 清理抖动，复跑 `mise run gate` 全绿） |
| 竞态检测 (`CGO_ENABLED=1 go test -race`) | `internal/agent`、`internal/service`、`internal/delivery/http` 0 数据竞态 | **PASS**：`internal/agent` (2.22s)、`internal/service` (5.06s)、`internal/delivery/http` (6.60s) 全部 `ok` |
| 二进制构建与零重依赖隔离 | `go build . && go build ./cmd/agent` 成功，`go.mod` 无新增，`cmd/agent` 无重依赖 | **PASS**：均 exit 0；`git diff go.mod go.sum` 为空；`go list -deps ./cmd/agent` 匹配 `gin\|gorm\|sqlite\|telegram` 为 0 |
| 前端质量门禁 (`lint` / `typecheck` / Prettier / 行数 / 分包) | 0 error/warning，13 改动文件全过 Prettier，全文件 < 900 行，`mock-demo` 独立分包 | **PASS**：`npm run lint` 0 errors/warnings；`npm run typecheck` 0 errors；13 文件 `prettier --check` 全绿；最大文件 511 行；产出 `mock-demo-CxE-CAld.js.gz` |
| `SelfUpdater` 安全与先回报再重启不变量 | 仅 HTTPS（含 `CheckRedirect`）、fail-closed SHA-256、64MB 上限、同目录临时文件、ELF64+架构校验、`-version` 烟测、`.bak` 原子替换回滚、`deliverCommandResult` 后再触发 `restartHook` | 源码审阅 `self_updater.go:94-452`、`runner_commands.go:96-105`、`cmd/agent/main.go:188-192` + `TestSelfUpdater_*` & `TestRunner_AgentUpgrade_ReportBeforeRestartAndProbeRTT`（含 `-race`）**PASS** |
| `RTTProber` SSRF 防护与并发边界 | 拦截 `169.254.0.0/16`、`fd00:ec2::254`、`fe80::/10`、`0.0.0.0/8`、`::/128`，直连已校验 IP 防 DNS 重绑定，并发 4、5s/目标、最多 32 条、按 `tag` 排序 | 源码审阅 `rtt_prober.go:58-255` + `TestRTTProber_*`（含 `-race`）**PASS** |
| 删节点状态清理 (`purgeNodeMemoryState`) | 删除节点同步清除 `rttCache[nodeID]` 与挂起命令 | 源码审阅 `node_command_service.go:119-145` + `node_service_test.go` **PASS** |

### 相邻流程防回归抽查
1. **既有远端命令通道 (`log_tail` / `geodata_update`) 与 `TestMasterAgent_E2E_Integration`**：实跑 `-race` 全部 **PASS**（`TestRunner_OnDemandLogCollectionAndImmediateCommandResult`、`TestRunner_OnDemandGeoDataUpdate_NonBlockingFallbackAndCancel`、`TestNodeService_*Log*`、`TestNodeService_*Geo*`、`TestMasterAgent_E2E_Integration`），确认新增两种命令未破坏既有异步命令队列、防重入与回执通道。
2. **节点管理既有 CRUD / 依赖预检 / 路由鉴权 (`TestNodeHandler_*`)**：全量 `TestNodeHandler_*` 在 `-race` 下全部 **PASS**，新增 `/agent-upgrade`、`/outbound-rtt`、`/probe-rtt` 均位于 JWT `authGroup` 且未影响既有 `/admin/nodes` 路由。

---

## 4. 独立分级

- **Blocker（0）**：无。
- **Nit（3）**：
  1. **4 份受监控 Spec 待同步**：`tlx spec check` 标记 `backend/index.md`、`backend/multi-node-agent.md`、`backend/xray-and-protocol.md`、`frontend/api-and-dataflow.md` 标脏，需执行 `tlx-sync-spec` 合并更新并 `tlx spec ack`。
  2. **Master 同步测速跨标签页并发未做 singleflight**：`TriggerNodeOutboundProbe(nodeID == 0)` 在 `s.mu` 外直接同步探测（单标签页已有前端 `probingRtt` 守卫，且后端有 10s 总超时与 4 并发上限，属极轻度优化项）。
  3. **UI 实机浏览器截图未在本无头环境抓取**：已完成编译、类型检查、ESLint、Prettier 与源码核对，建议人工在 `dev:demo` 抽查工作台与拓扑页渲染（见第 5 节）。

---

## 5. 0.1% 风险自白（必填）

1. **真实 Linux systemd 环境下的 `SelfUpdater` 替换与 `SIGTERM` 自拉起**：本轮验收在 Windows 运行，虽通过可注入 `goos`/`goarch`/`execPathFn`/`smokeTestFn`/`onRestartScheduled` 验证了 ELF64 校验、原子 `os.Rename` 与先回报再重启时序，但真实 Linux systemd 下 `ExecStart` 路径若存在 `ProtectSystem=strict` / 非 root 只读目录权限、`Restart=always` 宽限期或 GitHub Release 重定向 CDN 慢速网络，仍需在目标 Linux 远端节点实机演练 1 次完整 OTA。
2. **TLS/REALITY 出站握手探测的真实服务端兼容性**：`RTTProber` 对 `tls`/`reality` 均发起标准 TLS `ClientHello`（`InsecureSkipVerify: true`）测握手耗时；对于严格校验证书/伪装目标或特殊非标准传输（如开启了强反探测回落的 REALITY 落点），TLS 握手可能与真实代理握手存在细微耗时差或触发回落站点响应，仅可作为传输可达与延迟参考指标。
3. **最建议人看的 2 处**：
   - 在测试 Linux 远端节点实机执行一次 `POST /api/admin/nodes/:id/agent-upgrade`，确认 systemd 单元配置（`Restart=always` 与二进制目录可写权限）能顺畅完成 1s 延迟 `SIGTERM` 后的新版本拉起与心跳版本刷新；
   - 在 `npm run dev:demo` 下目视检查 `NodeWorkbenchView`（`NodeAgentUpgradeCard`、`NodeOutboundRttCard`）及 `TopologyView`（顶栏「测速」按钮与出站卡片 RTT 胶囊在桌面/移动视图下的对齐与截断表现）。
