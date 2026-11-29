# Swarm 原生实施与编排方案

> 延续「**零文件重叠 `workspace:"share"` 并行 + 模型分级（Neon 攻坚 / Hydrogen 繁杂）+ 独立 Neon Verifier 交叉审查**」范式。

---

## 1. 模型分级策略

| 分级 | 模型 ID | 负责角色 |
| :--- | :--- | :--- |
| **难度攻坚** | `gemini-4-neon-high` | `relay-be-core`（后端空路由根治 + 全向中转凭据与缓存联动 + 派生 `pbk` + 单测）、`relay-fe-outbound-import`（出站表单快捷导入生成器 + gRPC/UUID/默认值修复）、`relay-verifier`（跨层契约审查与全套门禁） |
| **繁杂适配** | `gemini-4-hydrogen-high` | `relay-fe-routing-polish`（`RoutingView` 空数组防御与提示 + `InboundDetailDrawer` 公钥显示 + 拓扑远端徽章 + 删节点来源节点名 + Mock 对齐）、`monitor`（沿用现有常驻巡检） |

---

## 2. 零冲突文件所有权矩阵（Wave 1 三路并行）

| Worker 名称 | 模型 | Workspace | 独占可写文件清单 | 核心交付 |
| :--- | :--- | :--- | :--- | :--- |
| **`relay-be-core`** | `gemini-4-neon-high` | `share` | `internal/domain/inbound.go`<br>`internal/domain/node.go`<br>`internal/service/config_service.go`<br>`internal/service/config_service_test.go`<br>`internal/service/node_service.go`<br>`internal/service/node_service_test.go` | R1.1（路由 `rules` 永不为 `null`）+ R2（全向 `Remote→Remote`/`ExternalHost` 静态凭据注入、远端出站变更跨节点失效缓存、`GetNodeDependencies` 补查远端引用、`ListInbounds` 派生 `realityPublicKey`）+ 完整单测；跑通 `mise x -- go test ./... && mise x -- go vet ./...` 后汇报。 |
| **`relay-fe-outbound-import`** | `gemini-4-neon-high` | `share` | `web/src/views/outbounds/types.ts`<br>`web/src/views/outbounds/components/OutboundFormDrawer.vue`<br>`web/src/views/OutboundsView.vue` | R3.1 & R3.2：出站表单顶部「从托管节点入站快捷导入」选择器（含随机 UUID/密码自动生成）、UUID/密码随机生成按钮、补齐 gRPC `serviceName` 输入框、修复默认 `xhttp+vision` 冲突告警与远端副标题；跑通 `eslint` / `prettier` / `typecheck` / `build` 后汇报。 |
| **`relay-fe-routing-polish`** | `gemini-4-hydrogen-high` | `share` | `web/src/views/RoutingView.vue`<br>`web/src/views/inbounds/types.ts`<br>`web/src/views/inbounds/components/InboundDetailDrawer.vue`<br>`web/src/views/topology/types.ts`<br>`web/src/api/nodes.ts`<br>`web/src/views/nodes/components/NodeDeleteModal.vue`<br>`web/src/mock/index.ts` | R1.2 & R3.3：`RoutingView` `rules` 空数组防御 + 0 入站提示 + 未知出站保存前确认、`InboundDetailDrawer` 展示并复制 `realityPublicKey`、`topology/types.ts` 放开远端托管节点中转徽章、`NodeDeleteModal` 展示引用来源节点名、Mock 全对齐；跑通 `eslint` / `prettier` / `typecheck` / `build` 后汇报。 |

---

## 3. 合流与 Wave 2 质检

1. Coordinator 将 3 个 `share` 工作区的 16 个正交文件零冲突合入主工作区；
2. 启动 **`relay-verifier`**（`gemini-4-neon-high`，`workspace:"inherit"`）：
   - 审阅全量 diff，重点核查：
     - `GET /api/routing?nodeId=X` 空入站返回 `"rules":[]`；
     - `Master → Remote` 邮箱格式 `relay-auto:<tag>@internal` 无破坏，`Remote → Remote` 带源节点前缀无碰撞且 `ConfigHash` 正常刷新；
     - `OutboundFormDrawer` 导入 REALITY/TLS/WS/gRPC/XHTTP/SS 参数映射准确性（含 `realityPublicKey` 与 `InboundDetailDrawer` 契约一致）；
     - Vue 3.4 / ESLint / Prettier 规范；
   - 实跑全套质量门禁：
     ```powershell
     cd web; mise x -- npm run typecheck; mise x -- npm run lint; mise x -- npm run build
     mise x -- go test ./...
     mise x -- go vet ./...
     mise x -- go build .
     ```
3. 通过后沉淀 Spec、提交用户确认 commit + 归档 + 部署验证。
