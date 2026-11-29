# M2：节点工作台化与侧边栏极简收敛

## Goal & User Value

在 M1 止血闭环（commit `4a5872e`）之上，将全站前端信息架构彻底升级为**「以节点为容器」的集群工作台模型**：
1. **心智统一**：把 **Master 本机 (ID 0)** 与所有远端托管节点统一纳入「节点工作台 (`/nodes` & `/nodes/:id`)」，点进任意节点即可在同一工作台内完成 `概览运维 / 入站 / 出站 / 路由 / DNS / 配置与快照 / 节点日志` 全套管理，告别跨 5 个平级页面反复横跳；
2. **导航减负**：侧边栏从 11 个一级入口收敛为 **6 个核心入口**，彻底移除容易导致上下文错乱的顶栏全局 `activeNodeId` 下拉切换器；
3. **全局清晰**：首页 `/` 增加全集群节点健康与流量摘要卡片；「面板审计日志」抽离为独立组件挂入「系统与审计 (`/settings?tab=audit`)」；「线路与拓扑 (`/topology`)」内置页内节点选择器；旧路由全部平滑重定向不破坏书签。

## Confirmed Facts (From M2 Frontend Reuse Audit)

详见 [m2-component-reuse-audit.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-m2-workbench/research/m2-component-reuse-audit.md)：
- 后端无需任何新增接口：`/dashboard`、`/admin/nodes`（含 M1 摘要字段）、`/inbounds`、`/outbounds?nodeId=`、`/routing?nodeId=`、`/dns?nodeId=`、`/config/raw?nodeId=`、`/logs?nodeId=`、`/audit-logs`、`/geodata/update?nodeId=` 已完整支撑 M2 全部需求。
- `App.vue` 当前平铺 11 个导航项（`:684-714`）及桌面/移动顶栏全局切换器（`:211-285, :358-417`）；`router/index.ts:18-33` 含 7 个 `meta.nodeScoped: true` 路由；全仓共 16 个文件引用 `useActiveNode`。
- `OutboundsView`、`RoutingView`、`DNSView`、`ConfigView`、`LogsView` 及 `InboundsView` 均可通过统一可选 `defineProps<{ nodeId?: number; embedded?: boolean }>()` 零重复嵌入 `/nodes/:id` 工作台。
- `LogsView.vue` 中的审计日志部分（UI `:598-619, 1027-1262, 1368-1461`；脚本 `:1550-1607, 1682-1699, 2004-2090`）与节点完全解耦，可无损抽离为 `AuditLogsPanel.vue`。
- 移除顶栏切换器时，必须同步将 `InboundsView`/`useInboundList`/`InboundFormDrawer` 与 `TopologyView` 子组件（`OutboundNodeCard`、`TopologyPoolsView`）从全局 `activeNodeId` 解耦，防止隐式锁定至 `localStorage` 遗留节点。

## Locked Product Decisions

- **D1**：采用方向 A「节点工作台化 + 侧边栏大幅收敛」，本任务为第二期（M2）。
- **D2**：采用方案 2A —— 侧边栏收敛为 6 个一级入口（审计日志收进系统设置 Tab），彻底取消顶栏全局切换器，旧路由自动重定向至对应节点工作台 Tab。
- **Swarm 模型分级**：难度攻坚任务使用 `Gemini 4 Neon (High)` (`gemini-4-neon-high`)，繁杂多点适配与护航使用 `Gemini 4 Hydrogen (High)` (`gemini-4-hydrogen-high`)。

## Requirements

### R1. 侧边栏 6 入口收敛、取消顶栏全局切换器与旧路由重定向
- **R1.1 侧边栏精简为 6 个一级入口**（`web/src/App.vue`）：
  1. `运行监控` (`/`)
  2. `节点工作台` (`/nodes`，同时高亮匹配 `/nodes/:id`)
  3. `入站总览` (`/inbounds`)
  4. `用户与订阅` (`/users`)
  5. `线路与拓扑` (`/topology`)
  6. `系统与审计` (`/settings`)
  - 移动端底部 4 项快捷栏同步调整为：`监控 (/)`、`节点 (/nodes)`、`入站 (/inbounds)`、`用户 (/users)`。
- **R1.2 彻底取消顶栏全局 `activeNodeId` 下拉切换器**：
  - 移除 `App.vue` 桌面与移动顶栏中的全局节点 `<select>` 及 `meta.nodeScoped` 导致的时隐时现徽标；顶栏保持清晰的 Master 核心运行状态、刷新与重启核心快捷操作；
  - `useActiveNode.ts` 保留全局唯一 `nodesList` 数据源、轮询与 `refreshNodesNow()`，但不再由全局顶栏驱动页面过滤。
- **R1.3 旧路由无缝重定向**（`web/src/router/index.ts`）：
  - `/outbounds` → `/nodes/${query.nodeId ?? 0}?tab=outbounds`（透传 `edit`/`action`/`create` 等其余 query）
  - `/routing` → `/nodes/${query.nodeId ?? 0}?tab=routing`
  - `/dns` → `/nodes/${query.nodeId ?? 0}?tab=dns`
  - `/config` → `/nodes/${query.nodeId ?? 0}?tab=config`
  - `/logs` → 若 `query.type === 'audit'` 重定向至 `/settings?tab=audit`，否则重定向至 `/nodes/${query.nodeId ?? 0}?tab=logs`（透传 `type`/`inbound` 等 query）。

### R2. 统一节点矩阵 (`/nodes`) 与全页节点工作台 (`/nodes/:id`)
- **R2.1 `NodesView.vue` 纳入 Master 本机 (ID 0)**：
  - 在桌面表格与移动端卡片列表顶部置顶固定展示「本机 Master (`#0`)」条目（展示本机在线/核心状态、本机入站数、直达工作台入口；禁用停用/排空/轮换 Token/删除按钮）；
  - 点击任意节点（含 Master）或「进入工作台」按钮直接跳转 `/nodes/:id`；点击节点「N 条入站」徽标直接跳转 `/nodes/:id?tab=inbounds`；
  - 保留新增/编辑节点、Token/安装脚本弹窗与 M1 智能删节点弹窗，下线冗余的 `NodeOpsDrawer` 挂载。
- **R2.2 新建全页 `NodeWorkbenchView.vue` (`/nodes/:id`)**：
  - 顶部工作台 Header：返回「节点列表」面包屑、**快速切换节点下拉框**（在 Master 0 与所有远端节点间切换并停留在当前 Tab）、状态/同步徽标与快捷操作（Master：重启本机核心；远端：排空/恢复、安装脚本/Token、编辑、删除）；
  - 7 个结构化 Tab（由 `?tab=` 驱动，默认 `overview`）：
    1. `overview`（概览与运维）：Master 展示本机核心状态、版本、入站数与前往系统设置 GeoData 快捷入口；远端展示节点心跳/配额/流量进度、排空与重置流量、远程 GeoData 更新与安装脚本快捷入口；
    2. `inbounds`（入站网关）：嵌入 `<InboundsView :node-id="nodeId" embedded />`；
    3. `outbounds`（出站出口）：嵌入 `<OutboundsView :node-id="nodeId" embedded />`；
    4. `routing`（路由分流）：嵌入 `<RoutingView :node-id="nodeId" embedded />`；
    5. `dns`（DNS 设置）：嵌入 `<DNSView :node-id="nodeId" embedded />`；
    6. `config`（配置与快照 / 只读预览）：嵌入 `<ConfigView :node-id="nodeId" embedded />`；
    7. `logs`（运行日志）：嵌入 `<LogsView :node-id="nodeId" embedded />`（隐藏审计 Tab，不冲刷工作台 `tab` 参数）。
  - 非法/不存在的远端 `:id` 展示清晰空态与「返回节点列表」引导，不白屏报错。

### R3. 五大配置/日志视图与入站视图无损嵌入化 + 审计日志独立
- **R3.1 嵌入模式 Props 契约**：`InboundsView`、`OutboundsView`、`RoutingView`、`DNSView`、`ConfigView`、`LogsView` 统一支持 `nodeId?: number; embedded?: boolean`；响应 `nodeId` 变化即时重载，并在 `embedded` 模式下精简重复页头；
- **R3.2 `AuditLogsPanel.vue` 抽离与挂入 `SettingsView.vue`**：
  - 将 `LogsView.vue` 中的审计日志列表、动作筛选、分页、详情弹窗与清空确认弹窗抽离为独立组件 `web/src/views/logs/components/AuditLogsPanel.vue`；
  - `SettingsView.vue` 新增顶部 Tab 栏（`系统配置` | `操作审计日志`），支持 `?tab=audit` 直达；切至审计日志 Tab 时隐藏顶部「保存全部设置」按钮并渲染 `AuditLogsPanel`。
- **R3.3 入站总览解耦全局 `activeNodeId`**：
  - `InboundsView` / `useInboundList` / `InboundFormDrawer` 不再读取可能已过期的 `localStorage` `activeNodeId`（全部节点模式下新建入站默认回落 `0` Master）；
  - `InboundTable` 中的节点徽标支持点击直达 `/nodes/:id` 工作台；查看日志跳 `/nodes/:id?tab=logs&type=access&inbound=...`。

### R4. 运行监控集群总览卡片 + 线路拓扑内置节点选择器
- **R4.1 `DashboardView.vue` 集群摘要卡片**：在 KPI 卡片与网络吞吐区之间新增「集群节点健康与流量摘要」全宽卡片，聚合 Master 本机 + 所有远端节点在线状态、周期/累计流量与入站数，每节点点击直达 `/nodes/:id`。
- **R4.2 `TopologyView.vue` 内置节点选择器**：使用本地 `selectedNodeId = ref(0)`（支持 `?nodeId=` 初始化）并在页面动作栏提供 `<select>` 节点选择器；将 `:node-id="selectedNodeId"` 透传至 `TopologyCanvas` → `OutboundNodeCard` 与 `TopologyPoolsView`，彻底解除子组件对全局 `activeNodeId` 的隐式依赖；跳转编辑出站/路由统一指向 `/nodes/:id?tab=outbounds|routing`。

## Acceptance Criteria

- **AC1（导航与顶栏收敛）**：侧边栏精确展示 6 个一级入口，全局顶栏不再出现节点切换器 `<select>`；访问 `/outbounds`、`/routing`、`/dns`、`/config`、`/logs`（含 `?nodeId=`、`?type=audit`、`?inbound=`）全部正确重定向并保留参数。
- **AC2（节点矩阵与工作台）**：`/nodes` 顶部固定展示本机 Master (`#0`) 及全部远端节点；进入 `/nodes/0` 与 `/nodes/<remoteId>` 均可完整操作 7 个 Tab，且通过工作台顶部节点选择器切换节点时各 Tab 数据即时刷新无串台。
- **AC3（审计日志独立）**：`/settings?tab=audit` 完整支持操作审计日志筛选、分页、详情与清空，且与节点状态完全无关；节点工作台内「运行日志」Tab 聚焦该节点访问/错误/远程日志且不破坏路由 `tab` 参数。
- **AC4（入站、首页与拓扑闭环）**：`/inbounds` 跨节点总览与工作台内嵌入模式均正常增删改查且不再受 `localStorage` 旧 `activeNodeId` 污染；`/` 首页展示全集群节点摘要卡片并可直达各节点工作台；`/topology` 可在页内自由切换 Master 与远端节点，跨节点中转匹配与跳转链接准确无误。
- **AC5（全套质量门禁）**：`cd web && mise x -- npm run typecheck && mise x -- npm run lint && mise x -- npm run build` 零错误零告警；`mise x -- go test ./...`、`mise x -- go vet ./...`、`mise x -- go build .` 全绿（含最新 `web/dist` 嵌入）。

## Out of Scope

- 不修改任何后端 Go 代码或数据库 Schema；
- 不重构 `TopologyCanvas` 的单节点 DAG 图形算法为跨节点物理网状图（仅做页内节点选择器与子组件脱钩）；
- 不新增第三方 UI/状态库（继续严守零 Pinia 规范）。
