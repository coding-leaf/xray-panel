# 全站导航结构与多节点上下文切换机制审计

> 审计员：audit-nav | 依据：真实源码与用户运维心智 | 范围：导航、状态流转、13 个视图消费矩阵与反直觉盲区

---

## 一、 侧边栏导航分组与顶栏切换器机制

### 1.1 侧边栏菜单拓扑 ([web/src/App.vue:684-714](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L684-L714))
全站路由划分为 4 大导航分组（11 个业务路由）及 2 个独立白屏路由：
- **OVERVIEW**：`运行监控` (`/`, `nodeScoped: false`)
- **RESOURCES**：`入站网关` (`/inbounds`, `nodeScoped: true`), `出站出口` (`/outbounds`, `nodeScoped: true`), `路由分流` (`/routing`, `nodeScoped: true`), `用户与订阅` (`/users`, `nodeScoped: false`), `节点管理` (`/nodes`, `nodeScoped: false`)
- **OPERATIONS**：`线路与拓扑` (`/topology`, `nodeScoped: true`), `运行日志` (`/logs`, `nodeScoped: true`)
- **SYSTEM**：`DNS 设置` (`/dns`, `nodeScoped: true`), `配置编辑` (`/config`, `nodeScoped: true`), `系统设置` (`/settings`, `nodeScoped: false`)
- **独立路由**：`系统登录` (`/login`, `nodeScoped: false`), `节点接入认领` (`/portal`, `nodeScoped: false`)

### 1.2 顶栏切换器与作用域徽标行为
- **渲染条件**：依赖路由元数据 `isNodeScopedRoute = route.meta?.nodeScoped` ([web/src/App.vue:578](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L578))。
- **节点级页面** (`nodeScoped: true`)：渲染桌面/移动端 `<select>` 切换器 ([web/src/App.vue:243-260](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L243-L260), [:379-395](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L379-L395))，并联动远端同步状态三态药丸（已同步/待同步/同步失败，[:555-574](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L555-L574)）。
- **全局级页面** (`nodeScoped: false`)：切换器被移除，替换为静态只读徽标；`/` 与 `/settings` 标注为「主控 Master」，`/nodes` 与 `/users` 标注为「全局视图」([web/src/App.vue:277-285](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L277-L285), [:581-593](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L581-L593))。

### 1.3 `useActiveNode` 状态持久化与重置闭环
- **持久化机制**：`activeNodeId` 存储在 `localStorage('xray_panel_active_node_id')` ([web/src/composables/useActiveNode.ts:4, 16, 31, 79](file:///d:/code/Workspace/xray-panel/web/src/composables/useActiveNode.ts#L4))。切换路由与刷新页面均保留。
- **自动回退**：`loadNodes()` 拉取远端列表后，若当前暂存的 `activeNodeId > 0` 且不在远端节点列表中，静默回退为 `0` (Master) 并写回存储 ([:106-108](file:///d:/code/Workspace/xray-panel/web/src/composables/useActiveNode.ts#L106-L108))。
- **外部篡改**：`/logs?nodeId=xxx` ([web/src/views/LogsView.vue:1672](file:///d:/code/Workspace/xray-panel/web/src/views/LogsView.vue#L1672)) 以及节点运维抽屉的「查看日志/在线配置编辑」([web/src/views/nodes/components/NodeOpsDrawer.vue:806, 849](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L806)) 会直接调用 `setActiveNode()`，产生隐式全局切换副作用。

---

## 二、 全站视图页面对 `activeNodeId` 消费审计矩阵

| 页面名称 | 路由 | 语义 | 跟随顶栏 activeNodeId | 默认过滤 / 隐藏行为 | 用户易踩的反直觉坑 (锚点) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **运行监控** | `/` | 全局/主控 | 否 (隐藏切换器) | 不显示任何远端节点指标 | 顶栏标「主控 Master」，用户误以为大盘是集群综合监控，实际无任何子节点指标 ([web/src/views/DashboardView.vue:407](file:///d:/code/Workspace/xray-panel/web/src/views/DashboardView.vue#L407))。 |
| **线路与拓扑** | `/topology` | 节点级 | 是 (`watch` 联动) | 仅拉取当前节点的入站/出站/路由 | 虽名“线路与拓扑”，实际是**单节点孤岛图**；跨节点出站匹配 `matchManagedNodeForOutbound` 仅在 `activeNodeId === 0` 生效 ([web/src/views/topology/types.ts:91](file:///d:/code/Workspace/xray-panel/web/src/views/topology/types.ts#L91))，无法查看跨节点中转网流。 |
| **入站网关** | `/inbounds` | 混合 (全局拉取+节点过滤) | 是 (`watch` 联动) | **默认隐藏非当前节点的全部入站** (`showAllNodes=false`) | **全站最大反直觉陷阱**：后端 `GET /inbounds` 返回全量数据，但前端默认按当前节点过滤，切节点还会被强制重置 `showAllNodes=false` ([web/src/views/inbounds/composables/useInboundList.ts:257, 377](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/composables/useInboundList.ts#L257))；表单新建时支持任意选节点，保存后直接从列表“蒸发”；删节点报 409 关联入站后，进此页因当前是 Master 查不到入站，误判已清空。 |
| **出站出口** | `/outbounds` | 节点级 | 是 (`watch` 联动) | 仅拉取当前节点的出站规则 | 无跨节点合并查看开关；多节点共有出口（如 Direct/Block/WARP）无法全局复用或统一比对，须逐个节点来回切换排查 ([web/src/views/OutboundsView.vue:77](file:///d:/code/Workspace/xray-panel/web/src/views/OutboundsView.vue#L77))。 |
| **路由分流** | `/routing` | 节点级 | 是 (`watch` 联动) | 仅拉取当前节点的分流规则 | 分流规则完全按节点割裂存储，同出站一样无全网聚合视图；分流规则中的入站/出站下拉仅包含当前节点对象 ([web/src/views/RoutingView.vue:1063](file:///d:/code/Workspace/xray-panel/web/src/views/RoutingView.vue#L1063))。 |
| **用户与订阅** | `/users` | 全局 | 否 (隐藏切换器) | 不做任何节点过滤 | 顶栏显示「全局视图」；用户表单内可勾选绑定跨节点入站并带节点标签 ([web/src/views/users/components/UserFormDrawer.vue:173](file:///d:/code/Workspace/xray-panel/web/src/views/users/components/UserFormDrawer.vue#L173))，但此处的全量列表与入站网关页的默认过滤规则心智冲突。 |
| **节点管理** | `/nodes` | 全局 | 否 (隐藏切换器) | 汇总展示全量节点状态与用量 | 删节点遇 409 时只弹泛化提示（吞掉具体入站名称）([web/src/views/nodes/composables/useNodes.ts:230](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/composables/useNodes.ts#L230))；点击抽屉操作会隐式修改全站 `activeNodeId`。 |
| **DNS 设置** | `/dns` | 节点级 | 是 (`watch` 联动) | 仅拉取当前节点的 DNS 配置 | 位于侧边栏 `SYSTEM` 分组，极易被误解为全站系统全局 DNS；实际上切节点会导致配置完全不同 ([web/src/views/DNSView.vue:356](file:///d:/code/Workspace/xray-panel/web/src/views/DNSView.vue#L356))。 |
| **配置编辑** | `/config` | 节点级 (主控可写/远端只读) | 是 (`watch` 联动) | 远端节点下禁用全部编辑/测试/快照能力 | 菜单名为“配置编辑”，切换至远端节点后无任何预警直接变为不可交互的「只读编译预览」([web/src/views/ConfigView.vue:210](file:///d:/code/Workspace/xray-panel/web/src/views/ConfigView.vue#L210))，心智落差极大。 |
| **运行日志** | `/logs` | 混合 (主控三合一/远端按需) | 是 (`watch` 联动) | 远端节点下**彻底隐藏「审计日志」** | Master 下包含访问/错误/审计日志；切到远端节点后直接突变为按需命令拉取界面 ([web/src/views/LogsView.vue:3](file:///d:/code/Workspace/xray-panel/web/src/views/LogsView.vue#L3))，全站唯一的面板操作「审计日志」入口直接蒸发。 |
| **系统设置** | `/settings` | 全局/主控 | 否 (隐藏切换器) | 仅针对主控核心与面板本体设置 | 顶栏标「主控 Master」；包含节点订阅模板等全局项 ([web/src/views/SettingsView.vue:322](file:///d:/code/Workspace/xray-panel/web/src/views/SettingsView.vue#L322))。 |
| **系统登录** | `/login` | 全局 | 否 (无顶栏) | N/A | 无顶栏与侧边栏 ([web/src/router/index.ts:19](file:///d:/code/Workspace/xray-panel/web/src/router/index.ts#L19))。 |
| **接入认领** | `/portal` | 全局 | 否 (无顶栏) | N/A | 无顶栏与侧边栏 ([web/src/router/index.ts:20](file:///d:/code/Workspace/xray-panel/web/src/router/index.ts#L20))。 |

---

## 三、 核心反直觉交互陷阱深剖

### 陷阱 1：入站网关的「假局部」与数据隐藏（本次用户报错根因）
- **根因链条**：后端 `node_service.go:752` 在 `DeleteNode` 时校验 `CountInbounds > 0` 返回 409。前端 `useNodes.ts:230` 捕获 409 弹出 `请先在「入站网关」中解绑或删除对应入站`，但不告知具体入站 Tag。用户导航至 `/inbounds`，此时顶栏 `activeNodeId` 仍为本机 Master（0），而 `useInboundList.ts:257` 默认 `showAllNodes = false`，该被删节点的入站被**完全静默隐藏**。用户看到入站列表为空，误判数据已删除，产生系统故障错觉。
- **强制重置漏洞**：用户好不容易打开 `showAllNodes = true`，一旦在顶栏不小心点选了任意节点，`useInboundList.ts:377` 中的 `watch(activeNodeId)` 会粗暴将其复位为 `showAllNodes = false`，再次隐藏。

### 陷阱 2：顶栏切换器与全局页的「感知断层」
- **不可预测性**：用户在 `/inbounds` 选择远端节点 `TR-1`，切到 `/nodes` 查状态时顶栏变为「全局视图」（下拉消失），再切到 `/outbounds` 时顶栏又突然变回 `TR-1`。用户在全局页中无法知晓切回网络页时生效的究竟是哪台节点，也无法在全局页中“预选”节点。
- **分类心智失调**：`DNS 设置` 和 `配置编辑` 位于 `SYSTEM`（系统设置分组），与 `系统设置` 并列，极易给人“全站全局配置”的预期；但实际两页都是纯节点作用域，且切到远端节点后配置编辑甚至失去编辑功能。

### 陷阱 3：运维操作流中的隐式「状态篡改」
- 在 `NodesView` 的运维抽屉中，点击「查看日志」([NodeOpsDrawer.vue:806](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L806)) 或「在线配置编辑」([:849](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L849)) 会调用 `setActiveNode(node.id)`。此举不仅改变了目标页，还改变了全站全局状态。随后用户点击侧边栏的「出站出口」或「路由分流」，会发现展示的内容不再是之前的节点，带来非预期的上下文漂移。

### 陷阱 4：拓扑图与运行监控的「多节点信息盲区」
- **拓扑图孤岛**：`/topology` 本质是单个 Xray 进程内部的流水线（Inbound -> Channel -> Outbound），并未连通 Master 与 Edge Nodes。用户期望的“全网链路拓扑”（如 Master 怎么流转到 TR-1）完全不存在。
- **监控无子节点**：`/` (Dashboard) 仅监控 Master 宿主机 CPU/内存/磁盘与主控流量，全网远端节点的健康与带宽在监控首页完全看不见，必须进入 `/nodes` 列表查看。

---

## 四、 架构与 UX 优化建议（供后续页面重组参考）

1. **废弃顶栏脆弱的隐式过滤，推进「节点内联上下文 / 资源汇总视图」**：
   - 入站网关、出站出口、路由分流应默认呈现**全网资源大表**（带清晰的节点分组/标签筛选），而非在前端隐式过滤；
   - 过滤栏提供统一的多选/单选节点 Filter，记忆用户显式选择，彻底消除“新建后蒸发”与“删节点找不到入站”的困境。
2. **入站与节点删除防御闭环**：
   - 后端 409 错误返回具体冲突的 Inbound Tags 与 ID；
   - 前端拦截后提供「一键查看关联入站」或直接弹出确认解绑/迁移关联入站的引导弹窗，避免用户在盲区中排错。
3. **功能分组与路由层权重收敛**：
   - 将强绑定的「节点级网络配置」（入站、出站、路由、DNS、配置预览）收敛入统一的「节点详情/配置中心」Tab 视图；
   - 将面板级全局日志（审计日志）从节点级运行日志（Xray Core / Systemd）中物理剥离，审计日志提至全局运维分组。
