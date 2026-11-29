# M2 前端架构与组件复用侦察报告

> 只读审计基准：M1 落地后的主工作区 `web/src/**`。所有结论均附 `file:line` 锚点。

---

## 1. `App.vue`、`router/index.ts` 与全局 `useActiveNode` 引用清单

### 1.1 `App.vue` 关键区间
- **桌面端顶栏**：`web/src/App.vue:199-338`
  - 节点切换器 (`select :value="activeNodeId"`) + 同步徽标 + 全局徽标：`:211-285`（受 `isNodeScopedRoute` 控制）
  - 核心/远端状态徽标 + 全局刷新 + 重启核心按钮：`:304-337`（`restartCore` 见 `:792-804`）
- **移动端抽屉与顶栏**：
  - 抽屉核心状态与重启按钮：`:123-143`
  - 移动顶栏节点切换器与状态/重启按钮：`:358-449`
  - 底部 4 项快捷栏 (`mobileNavItems`)：`:452-471`（数组定义 `:718-723`：监控/网关/用户/日志）
- **侧边栏导航 `navSections`**：`:684-714`（4 组共 11 项：`/` 监控、`/inbounds` 网关、`/outbounds` 出站、`/routing` 路由、`/users` 用户、`/nodes` 节点、`/topology` 拓扑、`/logs` 日志、`/dns` DNS、`/config` 配置、`/settings` 设置）
- **状态逻辑**：`useActiveNode()` 解构 `:517-525`；`activeNodeLabel / activeNodeSyncBadge` `:537-574`；`isNodeScopedRoute / isRemoteScopedContext` `:578-579`；`statusPill` `:595-640`；`onNodeSelectChange` `:642-645`；`coreStatus / pollCoreStatus` `:742-778`

### 1.2 `router/index.ts` 路由与 `meta.nodeScoped` 现状
- 路由表 `web/src/router/index.ts:18-33`（13 个命名路由 + 通配重定向 `/:pathMatch(.*)*`）：
  - `nodeScoped: false`（6 个）：`/login` (`:19`), `/portal` (`:20`), `/` (`:21`), `/nodes` (`:24`), `/users` (`:28`), `/settings` (`:31`)
  - `nodeScoped: true`（7 个）：`/topology` (`:22`), `/inbounds` (`:23`), `/outbounds` (`:25`), `/routing` (`:26`), `/dns` (`:27`), `/config` (`:29`), `/logs` (`:30`)
- M2 收敛为 6 个一级入口建议：`/` (监控)、`/nodes` (节点矩阵 + `/nodes/:id` 工作台)、`/inbounds` (入站网关)、`/users` (用户与订阅)、`/topology` (线路拓扑)、`/settings` (系统设置含审计日志)；旧路由 `/outbounds` `/routing` `/dns` `/config` `/logs` 可自动重定向至 `/nodes/0?tab=...`（或保留兼容性跳转）。

### 1.3 `rg -l "useActiveNode" web/src` 完整清单（共 16 个文件）
- **基础设施 & 壳层（2）**：`composables/useActiveNode.ts:253`、`App.vue:510`
- **待嵌入工作台的 5 个视图（5）**：`views/OutboundsView.vue:56`、`views/RoutingView.vue:974`、`views/DNSView.vue:257`、`views/ConfigView.vue:198`、`views/LogsView.vue:1491`
- **拓扑页及其子组件（3）**：`views/TopologyView.vue:134`、`views/topology/components/OutboundNodeCard.vue:108`、`views/topology/components/TopologyPoolsView.vue:356`
- **其他保留页面与抽屉（6）**：
  - `views/InboundsView.vue:185`（`createDefaultNodeId` 回退 `activeNodeId` `:206`，`watch(activeNodeId)` 关抽屉 `:333`）
  - `views/inbounds/composables/useInboundList.ts:10,234`（默认拉取 `outbounds?nodeId=${activeNodeId}` `:358`、提供 `nodesList`）
  - `views/inbounds/components/InboundFormDrawer.vue:1206`（`defaultNodeId === undefined` 时回退 `activeNodeId` `:1687`）
  - `views/nodes/composables/useNodes.ts:10,153`（复用全局 `nodesList` 与轮询方法）
  - `views/nodes/components/NodeOpsDrawer.vue:762,806`（仅读取 `nodesList` 传给 `InboundFormDrawer` `:723`）
  - `views/users/composables/useUserList.ts:4,12` & `views/users/components/UserFormDrawer.vue:408,513`（仅消费 `nodesList / loadNodes`）

> ⚠️ **移除顶栏切换器隐患**：`InboundsView`、`useInboundList`、`InboundFormDrawer` 与拓扑子组件仍消费 `activeNodeId`，移除顶栏切换器后若不清理，它们将隐式锁定为 localStorage 遗留值或 `0`。

---

## 2. 现有视图嵌入 `NodeWorkbenchView.vue` 及各页面改造审计

### 2.1 五个工作台候选视图复用可行性
各视图当前均**无 `defineProps`**，统一通过 `props?: { nodeId?: number; embedded?: boolean }` 改造即可低成本嵌入 `/nodes/:id`（无需在工作台调用 `setActiveNode` 污染全局状态）：

| 视图文件 (行数) | `useActiveNode` 依赖锚点 | `route.query` 依赖锚点 | 改造成本与要点 |
|---|---|---|---|
| `OutboundsView.vue` (169L) | `:66` 解构 `activeNodeId/activeNode/isRemoteNode`；`:77,110,124,162` | `:137-159` 监听 `edit/action/create` | **极低 (~20L)**：新增 `effectiveNodeId = props.nodeId ?? activeNodeId`、`effectiveNode`；`embedded` 时隐藏顶部横幅 `:4-18` |
| `RoutingView.vue` (1503L) | `:1020` 解构含 `refreshNodesNow`；`:1080,1465-1470,1493` | 无 | **低 (~20L)**：`effectiveNodeId` 替换 `activeNodeId`；`embedded` 时隐藏/精简 `<h1>` 标题 `:9-35`；保存远端保留 `refreshNodesNow()` |
| `DNSView.vue` (390L) | `:259` 解构；`:274,373-374,383` | 无 | **极低 (~15L)**：`effectiveNodeId` 替换；`embedded` 时精简页头 `:4-39` 与提示横幅 `:43-55` |
| `ConfigView.vue` (323L) | `:200` 解构；`:210,217,314` | 无 | **极低 (~15L)**：`effectiveNodeId` 替换；`embedded` 时精简页头 `:4-68`；Master 可编辑+快照、远端只读预览逻辑保持不变 |
| `LogsView.vue` (2363L) | `:1495` 解构；`:1508` 已有 `effectiveNodeId` | `:1507,1635-1655,1739,2291-2304` (`type/inbound/nodeId`) | **中 (~40L)**：优先采用 `props.nodeId ?? routeNodeId ?? activeNodeId`；`embedded` 时禁用 `router.push({ query })` (`:1655`) 以免冲刷工作台 Tab 参数，改为内部状态切换（且可隐藏审计 Tab） |

### 2.2 `LogsView.vue`「审计日志」抽取 `AuditLogsPanel.vue` 可行性
- **模板区间**：清空按钮 `:466-475`；动作分类下拉 & 每页条数 `:598-619, 634-643`；桌面表格+移动端卡片+分页 `:1027-1262`；清空确认弹窗 `:1311-1366`；审计详情弹窗 `:1368-1461`。
- **脚本区间**：分页/列表状态 `:1550-1560, 1566`；动作枚举 `auditActionOptions` `:1585-1607`；拉取 `/audit-logs` `:1682-1699`；分页与清空 `:1806-1810, 1836-1844`；计算与格式化 `:2004-2009, 2060-2090`。
- **结论**：**100% 与节点上下文解耦**（仅依赖 `/audit-logs` 接口及 `isDesktop` 媒体查询 `:1573-1583`），可零重复抽为独立组件 `AuditLogsPanel.vue`，同时供 `SettingsView` 与 `LogsView` 复用。

### 2.3 `SettingsView.vue` 当前结构
- 当前为**单页垂直 6 卡片布局**（无 Tab）：顶栏含总保存按钮 (`:3-22`)，下方依次为 `① Xray 核心解耦` (`:24-215`)、`② 公网与订阅地址` (`:218-291`)、`③ 订阅导出` (`:294-535`)、`④ TG 告警` (`:538-582`)、`⑤ 修改密码` (`:585-621`)、`⑥ 2FA` (`:624-789`)，脚本起始于 `:793`。
- **改造点**：在头部下方增加 Tab 栏（如「核心与系统设置」|「安全与认证」|「操作审计日志」或「系统配置」|「审计日志」），切换到审计日志 Tab 时隐藏顶部「保存全部设置」按钮，直接挂载 `AuditLogsPanel.vue`（支持 `?tab=audit` 直达）。

### 2.4 `DashboardView.vue` 布局与集群摘要卡片插入点
- **布局**：Header (`:4-40`) → Reality 告警 (`:43-83`) → 4 列 KPI (`:86-172`) → 3 列主网格（左 2 列网速+入站概要 `:177-306`，右 1 列服务信息+快捷重启 `:309-353`）。
- **数据源**：当前仅轮询 `GET /dashboard` (`:407`) 与 `getRealityStatus()` (`:394`)，尚未引入 `useActiveNode`。
- **精确插入点**：`DashboardView.vue:173`（4 列 KPI 卡片结束与 `:175` 吞吐网格之间）插入全宽「全集群节点健康与流量摘要」卡片，引入 `useActiveNode()` 获取 `nodesList`（调用 `loadNodes` + `startListPolling`/`stopListPolling`）并结合 `dashboard` 本机指标展示 Master + 远端节点汇总，每节点支持跳转 `/nodes/:id`（Master 为 `/nodes/0`）。

### 2.5 `TopologyView.vue` 内置节点选择器改造锚点
- **主视图**：`:140-141` 解构 `activeNodeId, activeNode, isRemoteNode, nodesList`；节点标签渲染 `:16-35`；API 请求与操作 `:213, 222, 233, 236, 273, 306, 349, 372, 382`；`watch(activeNodeId)` `:409`。
- **关键子组件联动（易遗漏）**：`OutboundNodeCard.vue:119-123` 与 `TopologyPoolsView.vue:366-370` 直接调 `useActiveNode()` 将 `activeNodeId` 传给 `matchManagedNodeForOutbound` (`topology/types.ts:88-92`)！
- **改造点**：`TopologyView` 改用本地 `selectedNodeId = ref(0)`（支持 `?nodeId=`），在 `:38-41` 动作栏左侧加入 `<select>` 节点选择器（`0=本机 Master` + `nodesList`），并通过 `TopologyCanvas` -> `OutboundNodeCard` 与 `TopologyPoolsView` 透传 `:node-id="selectedNodeId"` 取代子组件对全局 `activeNodeId` 的读取；同时更新 `:195-205, 219-228` 的跳转目标至新工作台或新参数。

### 2.6 `NodesView.vue` 接入 Master (ID 0) 与直达 `/nodes/:id`
- **当前渲染**：KPI 卡片 `:38-85`（`:46` 注明不含 Master）；筛选栏 `:88-119`；桌面表格 `:122-447`（`:172-176` `@click="openOpsDrawer(node)"`、`:392-399`「运维」按钮）；移动端卡片 `:450-668`（`:454-455` `@click="openOpsDrawer(node)"`）；抽屉挂载 `:671-684`（`NodeOpsDrawer` 含 `overview/inbounds/logs/config/geodata` 5 个 Tab，与新工作台高度重叠）。
- **改造点**：在表格 `<tbody>` 顶部 (`:171`) 与移动端卡片列表顶部 (`:453`) 增加「本机 Master (ID 0)」固定行/卡片（展示核心状态与本地入口，禁停用/轮换/删除）；将行点击及主操作按钮从 `openOpsDrawer(node)` 升级为 `router.push('/nodes/' + node.id)`（保留 `NodeFormDrawer`、`NodeTokenModal`、`NodeDeleteModal` 处理元信息编辑/Token/删除，并将 `NodeOpsDrawer` 的部署脚本/GeoData/排空/配额重置能力并入 `/nodes/:id` 概览与部署 Tab，可下线冗余的 `NodeOpsDrawer`）。
