# M2 Swarm 原生实施与编排方案

> 延续 M1 验证成功的 Swarm 编排范式：**5 路零文件重叠 `workspace:"share"` 并行开发 + 模型分级（Neon 攻坚 / Hydrogen 繁杂） + 合流后 Neon Verifier 交叉审查与全套门禁 + `monitor` 护航 + `plan.json` 总览**。

---

## 1. 模型分级策略

| 分级 | 模型 ID | M2 负责角色 |
| :--- | :--- | :--- |
| **难度攻坚** | `gemini-4-neon-high` | `m2-shell-router`（壳层/路由/重定向）、`m2-workbench-nodes`（全页工作台与节点矩阵）、`m2-logs-settings`（大文件审计日志无损抽离与设置 Tab）、`m2-verifier`（跨层交叉审查与全套门禁） |
| **繁杂多点适配** | `gemini-4-hydrogen-high` | `m2-embed-config`（4 个配置视图统一嵌入 Props 适配）、`m2-inbounds-dash-topo`（入站嵌入/解耦 + 首页集群卡片 + 拓扑内置节点选择器及子组件透传）、`monitor`（沿用现有常驻防卡死巡检） |

---

## 2. 零冲突文件所有权矩阵（Wave 1 五路完全并行）

5 个 Author 各自在独立 `workspace:"share"` 中开发、跑通 `npm run typecheck && npm run lint && npm run build`（还原 `web/dist`），严禁 `git commit`/`push` 或触碰 `.trellis/**`；**22 个目标文件零重叠**。

| Worker 名称 | 模型 | Workspace | 独占可写文件清单 | 核心交付 |
| :--- | :--- | :--- | :--- | :--- |
| **`m2-shell-router`** | `gemini-4-neon-high` | `share` | `web/src/App.vue`<br>`web/src/router/index.ts`<br>`web/src/composables/useActiveNode.ts` | R1：侧边栏收敛为 6 入口 + 移动底栏 4 项、彻底移除顶栏全局节点切换器、注册 `/nodes/:id` 与 5 条旧路由带 query 重定向（`/logs?type=audit` → `/settings?tab=audit`）。 |
| **`m2-workbench-nodes`** | `gemini-4-neon-high` | `share` | `web/src/views/NodeWorkbenchView.vue` *(新建)*<br>`web/src/views/NodesView.vue`<br>`web/src/views/nodes/components/NodeDeleteModal.vue` | R2：`NodesView` 置顶 Master (ID 0) 并直达 `/nodes/:id`（下线 `NodeOpsDrawer` 挂载）；新建全页 `NodeWorkbenchView`（顶部节点快速切换器 + 7 个 Tab + Master/Remote 概览与远程 GeoData 运维）；`NodeDeleteModal` 跳转更新。 |
| **`m2-embed-config`** | `gemini-4-hydrogen-high` | `share` | `web/src/views/OutboundsView.vue`<br>`web/src/views/RoutingView.vue`<br>`web/src/views/DNSView.vue`<br>`web/src/views/ConfigView.vue` | R3.1：统一新增 `defineProps<{ nodeId?: number; embedded?: boolean }>()`，`effectiveNodeId` 脱钩全局 `activeNodeId`，`embedded` 精简重复页头并保持远端提示/只读预览完整可用。 |
| **`m2-logs-settings`** | `gemini-4-neon-high` | `share` | `web/src/views/logs/components/AuditLogsPanel.vue` *(新建)*<br>`web/src/views/LogsView.vue`<br>`web/src/views/SettingsView.vue` | R3.2：从 `LogsView` 无损抽离独立 `AuditLogsPanel.vue`；`LogsView` 新增 `nodeId`/`embedded` Props（嵌入时隐藏审计 Tab 且不冲刷工作台 `tab` 参数）；`SettingsView` 新增 `系统配置 \| 操作审计日志` Tab（支持 `?tab=audit`）。 |
| **`m2-inbounds-dash-topo`** | `gemini-4-hydrogen-high` | `share` | `web/src/views/InboundsView.vue`<br>`web/src/views/inbounds/composables/useInboundList.ts`<br>`web/src/views/inbounds/components/InboundFormDrawer.vue`<br>`web/src/views/inbounds/components/InboundTable.vue`<br>`web/src/views/DashboardView.vue`<br>`web/src/views/TopologyView.vue`<br>`web/src/views/topology/components/TopologyCanvas.vue`<br>`web/src/views/topology/components/OutboundNodeCard.vue`<br>`web/src/views/topology/components/TopologyPoolsView.vue` | R3.3 & R4：`InboundsView` 嵌入化 + 解耦全局 `activeNodeId` + 节点徽标直达 `/nodes/:id`；`DashboardView` 新增全集群节点健康/流量摘要卡片；`TopologyView` 内置节点 `<select>` 并向子组件透传 `:node-id`、修正工作台跳转链接。 |

> **关键编译提示（零阻塞并行）**：`m2-workbench-nodes` 与 `m2-shell-router` 都会引用 `NodeWorkbenchView.vue` 或 6 个嵌入视图的新 Props（`nodeId` / `embedded`）。由于各 Author 处于独立 `share` 工作区，合流前各自工作区里对方的新 Props 尚未合入，因此：
> - `m2-workbench-nodes` 在自己工作区做 `typecheck` 时，若尚未见到其他分支的新 Props，可在 `NodeWorkbenchView.vue` 严格按冻结契约传参并在合流后由主工作区 + `m2-verifier` 统一跑完整 `vue-tsc`；
> - `m2-shell-router` 中 `router/index.ts` 动态导入 `() => import('../views/NodeWorkbenchView.vue')`，合流后立即与 `m2-workbench-nodes` 汇合并通过全量 `npm run typecheck && npm run lint && npm run build`。

---

## 3. 合流顺序与 Wave 2 质检

1. Coordinator 将 5 个 `share` 工作区的 22 个正交文件一次性合入主工作区（零文件冲突）；
2. 启动 **`m2-verifier`**（`gemini-4-neon-high`，`workspace:"inherit"`）：
   - 对照 `prd.md`（AC1~AC5）、`design.md` 与 `check.jsonl` 审阅全量 diff；
   - 核查全仓 `rg -n "activeNodeId|setActiveNode" web/src`，确保移除顶栏切换器后无遗留死状态或错误回退；
   - 核查所有 `router.push` 路径、旧路由重定向、7 个工作台 Tab 切节点响应、审计日志完整保留与 `onUnmounted` 定时器清理；
   - 在主工作区实跑全套门禁：
     ```powershell
     cd web; mise x -- npm run typecheck; mise x -- npm run lint; mise x -- npm run build
     mise x -- go test ./...
     mise x -- go vet ./...
     mise x -- go build .
     ```
   - 发现问题直接发回对应 Author 修复 -> 重新合流复验 -> `[done]`。
3. 清理临时 `panel.exe`，确认工作区干净后沉淀 Spec 并提交用户确认 commit + 归档。
