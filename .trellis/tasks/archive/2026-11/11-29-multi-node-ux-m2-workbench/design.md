# M2 技术设计方案：节点工作台化与侧边栏极简收敛

## 1. 架构原则与零后端改动前提

M2 为纯前端信息架构与组件编排重构，**零后端 API / Schema 改动**，继续严格遵守零 Pinia 规范（模块级 `useActiveNode()` 仅作全站 `nodesList` 单一数据源与引用计数轮询）。

---

## 2. 路由与壳层设计 (`web/src/router/index.ts`, `web/src/App.vue`)

### 2.1 新路由表
- 一级业务路由（6 个）：
  - `/` (`DashboardView`)
  - `/nodes` (`NodesView`) + `/nodes/:id` (`NodeWorkbenchView`，支持 `id = 0` Master 与正整数远端节点)
  - `/inbounds` (`InboundsView`)
  - `/users` (`UsersView`)
  - `/topology` (`TopologyView`)
  - `/settings` (`SettingsView`)
- 独立认证路由（2 个）：`/login`、`/portal`
- 旧路由重定向函数（保留 query 参数不丢失）：
  ```ts
  const redirectToWorkbenchTab = (tab: string) => (to: RouteLocationNormalized) => {
    const rawId = Array.isArray(to.query.nodeId) ? to.query.nodeId[0] : to.query.nodeId
    const parsed = rawId !== undefined && /^\d+$/.test(String(rawId).trim()) ? String(rawId).trim() : '0'
    const restQuery = { ...to.query }
    delete restQuery.nodeId
    return { path: `/nodes/${parsed}`, query: { ...restQuery, tab } }
  }
  ```
  - `/outbounds` -> `redirectToWorkbenchTab('outbounds')`
  - `/routing` -> `redirectToWorkbenchTab('routing')`
  - `/dns` -> `redirectToWorkbenchTab('dns')`
  - `/config` -> `redirectToWorkbenchTab('config')`
  - `/logs` -> 若 `query.type === 'audit'` 则 `{ path: '/settings', query: { tab: 'audit' } }`，否则走 `redirectToWorkbenchTab('logs')`。

### 2.2 `App.vue` 壳层瘦身
- 侧边栏收敛为 6 项（分组精简为 2~3 组，如 `总览与节点`：`运行监控 /`、`节点工作台 /nodes`、`入站总览 /inbounds`；`用户与策略`：`用户与订阅 /users`、`线路与拓扑 /topology`；`系统`：`系统与审计 /settings`）；`/nodes` 菜单激活态同时匹配 `route.path === '/nodes' || route.path.startsWith('/nodes/')`。
- 移除桌面/移动顶栏中的全局 `activeNodeId` `<select>` 与 `isNodeScopedRoute` 分支逻辑；顶栏统一展示当前页面上下文标题（紧凑简洁）+ Master 核心运行状态徽标 + 刷新/重启核心按钮。
- 移动端底部 4 项更新为：`监控 (/)`、`节点 (/nodes)`、`入站 (/inbounds)`、`用户 (/users)`。

---

## 3. 统一嵌入 Props 契约（跨 5 个并行 Worker 的冻结边界）

所有嵌入 `NodeWorkbenchView.vue` 的子视图统一采用以下可选 Props，确保独立访问与工作台嵌入双模式零冲突：

```ts
export interface WorkbenchEmbeddedProps {
  nodeId?: number      // 工作台显式传入的节点 ID (0 = Master, >0 = 远端节点)
  embedded?: boolean   // true 时精简顶层大标题，禁用覆盖父路由 query.tab 的导航行为
}
```

各子视图行为约定：
1. **`OutboundsView.vue` / `RoutingView.vue` / `DNSView.vue` / `ConfigView.vue`**：
   - `effectiveNodeId = computed(() => (props.nodeId !== undefined ? props.nodeId : 0))`（彻底不再从全局 `activeNodeId` 继承过期值）；
   - `effectiveNode = computed(() => effectiveNodeId.value > 0 ? nodesList.value.find(n => n.id === effectiveNodeId.value) ?? null : null)`；
   - `isEffectiveRemoteNode = computed(() => effectiveNodeId.value > 0)`；
   - `watch(effectiveNodeId)` 自动重载数据；`embedded` 时隐藏顶部重复的大号 `<h1>` 标题区块，保留操作按钮与远端独立配置提示条。
2. **`InboundsView.vue`**：
   - 接收 `nodeId?: number; embedded?: boolean`，定义 `emit('inbounds-changed')`；
   - 当 `props.nodeId !== undefined` 时，锁定 `nodeFilter` 为 `props.nodeId`，隐藏跨节点下拉筛选器，新建入站 `default-node-id` 固定为 `props.nodeId`，入站保存/删除后 `emit('inbounds-changed')`；
   - 非嵌入模式（`/inbounds` 入站总览）：默认 `nodeFilter = 'all'`，新建入站默认回落 `0`（Master）或当前显式选中的 `nodeFilter`，不再消费 `localStorage` 中的 `activeNodeId`；
   - `InboundTable.vue`：点击节点徽标可跳转 `/nodes/:id`（阻止行点击冒泡）；`viewLogs` 跳转 `/nodes/:id?tab=logs&type=access&inbound=...`。
3. **`LogsView.vue` + `AuditLogsPanel.vue`**：
   - 将审计日志（筛选、列表、分页、详情弹窗、清空弹窗）完整抽离至 `web/src/views/logs/components/AuditLogsPanel.vue`；
   - `LogsView.vue` 接收 `nodeId?: number; embedded?: boolean`：`effectiveNodeId` 优先取 `props.nodeId`（次选 `route.query.nodeId`，默认 `0`）；
   - 当 `props.embedded === true` 时：隐藏顶部「面板审计日志」Tab（审计日志已归位 `/settings?tab=audit`），精简顶部大标题，`syncRouteQuery` 仅更新内部状态不调用 `router.replace/push` 冲刷工作台的 `tab` 参数；仍读取初始 `route.query.type` / `route.query.inbound` 以支持从入站跳转定位日志。

---

## 4. `NodeWorkbenchView.vue` (`/nodes/:id`) 与 `NodesView.vue` 设计

### 4.1 `NodesView.vue` 统一集群列表
- 在表格和移动卡片顶部置顶固定展示 **「本机 Master (`#0`)」**：
  - 数据源：复用 `GET /dashboard`（获取核心运行状态、版本）+ `GET /inbounds?nodeId=0`（或从入站列表统计本机入站数）；
  - 展示本机徽标（`主控 Master`）、在线/运行态、本机入站数（点击直达 `/nodes/0?tab=inbounds`）与「进入工作台」主按钮（直达 `/nodes/0`）；不展示停用/排空/Token/删除操作。
- 远端节点行/卡片：
  - 点击行或「工作台」按钮跳转 `/nodes/${node.id}`；点击「N 条入站」跳转 `/nodes/${node.id}?tab=inbounds`；
  - 保留行内编辑、Token/安装脚本弹窗、排空/恢复、删节点智能弹窗（`NodeDeleteModal`）；移除冗余 `NodeOpsDrawer` 挂载。

### 4.2 `NodeWorkbenchView.vue` (`/nodes/:id`)
- **路由驱动状态**：
  - `nodeId` 从 `route.params.id` 解析（仅接受非负整数，`0` 为 Master，`>0` 查找 `nodesList`）；
  - `activeTab` 从 `route.query.tab` 解析（合法枚举：`overview | inbounds | outbounds | routing | dns | config | logs`，非法默认 `overview`）；切换 Tab 使用 `router.replace({ query: { tab } })`；
  - 顶部提供**快速节点切换 `<select>`**（`0 — 本机 Master` + 所有远端节点），切换时执行 `router.push({ path: '/nodes/' + nextId, query: { tab: activeTab.value } })`，保持当前 Tab 不变！
- **Tab 1 (`overview` 概览与运维)**：
  - Master (`id === 0`)：核心运行状态、Xray 版本、快捷重启核心、本机入站数与前往「系统设置 GeoData 维护」快捷入口；
  - Remote (`id > 0`)：节点基本信息、在线心跳/同步状态、CPU/内存与周期流量配额卡片（含离线网卡兜底说明）、排空/恢复/重置流量/编辑/Token/删除快捷操作、以及**远程 GeoData 更新卡片**（迁移自原 `NodeOpsDrawer` 的 GeoData 轮询与单调序号保护逻辑，离开页面/`onUnmounted` 清理定时器）。
- **Tab 2–7**：懒加载/按需挂载 `InboundsView`、`OutboundsView`、`RoutingView`、`DNSView`、`ConfigView`、`LogsView`（传入 `:node-id="nodeId" embedded`，绑定 `:key="nodeId"` 或响应式 `nodeId` 保证切节点无残留）。

---

## 5. `SettingsView.vue`、`DashboardView.vue` 与 `TopologyView.vue` 改造

1. **`SettingsView.vue`**：
   - 顶部增加 2 Tab 栏：`系统配置` (`config`) | `操作审计日志` (`audit`)，由 `route.query.tab` 驱动（`?tab=audit` 直达审计日志）；
   - `audit` Tab 隐藏顶部「保存全部设置」按钮，直接挂载 `<AuditLogsPanel />`。
2. **`DashboardView.vue`**：
   - 引入 `useActiveNode()`（`loadNodes` + `startListPolling`/`stopListPolling`）与 `GET /inbounds?nodeId=0`（或复用已有 `dashboard.inboundsCount`）；
   - 在 KPI 卡片（`:173`）与网络吞吐区之间插入全宽「集群节点总览」卡片：展示 Master 本机 + 所有远端节点的紧凑网格/行，含在线状态点、同步状态、入站数、周期流量占比与点击直达 `/nodes/:id`。
3. **`TopologyView.vue` 及子组件**：
   - `TopologyView.vue` 使用本地 `selectedNodeId = ref(0)`（支持 `?nodeId=` 初始化），在动作栏加入 `<select>` 节点选择器；
   - 透传 `:node-id="selectedNodeId"` 给 `TopologyCanvas` -> `OutboundNodeCard` 和 `TopologyPoolsView`；子组件使用 `props.nodeId ?? 0` 替代 `useActiveNode().activeNodeId`；
   - `TopologyView` 内跳转编辑出站/路由/日志统一指向 `/nodes/${selectedNodeId.value}?tab=outbounds|routing|logs`。

---

## 6. 兼容性与回滚

- 旧书签与代码内遗留 `/outbounds`、`/routing`、`/dns`、`/config`、`/logs` 链接均由 Router 自动重定向，无死链；
- 纯前端改动，无后端接口或数据库变更，可单次 `git revert` 无损回滚。
