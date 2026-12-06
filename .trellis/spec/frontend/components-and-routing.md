---
covers:
  - web/src/style.css
  - web/src/router/**
  - web/src/components/**
  - web/src/composables/useActiveNode.ts
  - web/src/composables/useDesktopMedia.ts
  - web/src/composables/useNodeCommandPoll.ts
  - web/src/composables/useMasterDashboard.ts
  - web/src/composables/useVisibilityPoll.ts
  - web/src/composables/useKeepAliveRefresh.ts
  - web/src/composables/useConfirmedAction.ts
  - web/src/views/NodeWorkbenchView.vue
  - web/src/views/NodesView.vue
  - web/src/views/LogsView.vue
  - web/src/views/RoutingView.vue
  - web/src/views/TopologyView.vue
  - web/src/views/ConfigView.vue
  - web/src/views/DNSView.vue
  - web/src/views/DashboardView.vue
  - web/src/views/nodes/**
  - web/src/views/logs/**
  - web/src/views/routing/**
  - web/src/views/settings/**
  - web/src/views/topology/**
  - web/src/utils/uid.ts
  - web/src/utils/toast.ts
  - web/src/utils/confirm.ts
  - web/src/utils/overlayStack.ts
  - web/src/utils/clipboard.ts
  - web/src/utils/format.ts
  - web/src/utils/error.ts
  - web/src/utils/json.ts
  - web/src/utils/asyncComponent.ts
watch:
  - web/src/style.css
  - web/src/router/index.ts
  - web/src/components/ui/Modal.vue
  - web/src/components/ui/Drawer.vue
  - web/src/components/xray/**
  - web/src/utils/uid.ts
  - web/src/utils/toast.ts
  - web/src/utils/confirm.ts
  - web/src/composables/useActiveNode.ts
---

# Components, Routing & Workbench Invariants

> SFC 兼容性、Design Tokens、6 入口节点工作台契约与防乱序约束。

---

## 1. SFC、兼容基线与 Design Tokens

- **Vue 3.4 禁 `useId()`**：当前锁定 `vue ^3.4.x`，不可使用 Vue 3.5+ 的 `useId()`，唯一 ID 统一走 `web/src/utils/uid.ts` 的 `nextUid(prefix)`；包裹型输入原语必须 `defineOptions({ inheritAttrs: false })` 透传 `$attrs` 至原生控件。
- **SFC 与按钮规范**：全 `<script setup lang="ts">`，块序 `<template> → <script> → <style>`，全站 `<button>` 显式声明 `type`（ESLint 强制）；原生下拉选择复用 `components/ui/Select.vue`（`inheritAttrs: false`，保留 `string | number` 选中值类型）；桌面侧栏与移动抽屉导航复用 `components/SidebarNav.vue`；重型抽屉/弹窗与工作台子视图统一经 `utils/asyncComponent.ts` 的 `createAsyncComponent` 懒加载（内置 20s 超时、chunk/网络异常单次自动重试与 `AsyncChunkError.vue` 兜底卡片，严禁在视图层裸调 `defineAsyncComponent`）。`App.vue` 各 `<router-view>` 由 `components/ErrorBoundary.vue` 包裹隔离渲染异常，`router/index.ts` 通过 `router.onError` 按路径 15s `sessionStorage` 窗口防循环重载过期 chunk。全站业务弹窗统一基于 `components/ui/Modal.vue`（含 `ConfirmDialog.vue`、`ConfigView` 快照、`AuditLogsPanel` 详情及 `NodeDeleteModal`、`NodeTokenModal`、`LogClearModal`、`UserShareModal`、`UserTrafficModal`、`TotpSetupModal`、`TotpDisableModal`、`RoutingPresetModal`、`RoutingReorderModal`）；入出站共用传输层与 TLS/REALITY 字段收敛至 `components/xray/`（`TransportConfigFields.vue`、`SecurityTlsRealityFields.vue`）。
- **保守渐进增强**：`Modal.vue` / `Drawer.vue` 保留 `Teleport + Transition` 骨架与底部安全区 `pb-[max(0.875rem, env(safe-area-inset-bottom))]`（不强迁原生 `<dialog>`），通过 `utils/overlayStack.ts` 统一管理嵌套遮罩的 `Esc` 栈顶隔离与 `body` 滚动锁，支持 `role="dialog"` / `aria-modal` / `[data-autofocus]` / 焦点恢复与 `pointerdown+pointerup` 遮罩防误触关闭；滚动条遵循 `@supports not (scrollbar-color: auto)` 回退；动效支持 `prefers-reduced-motion`。
- **Neutral Design Tokens（`web/src/style.css`）**：全站暗色语义变量与 `color-scheme: dark`，纯本地系统无衬线/等宽字体栈（禁外链字体），**严禁毛玻璃 `backdrop-blur`/`glass-card`、彩色发光渐变与散落内联 Hex**；图标统一 `lucide-vue-next`，二维码 `qrcode.vue`，严禁引入重型图表/流程图库。

---

## 2. 6 入口导航与 `/nodes/:id` 工作台契约

- **单一上下文范式**：顶栏已彻底废除全局 `activeNodeId` 下拉切换器；一级导航收敛为 6 项（`/`、`/nodes`、`/inbounds`、`/users`、`/topology`、`/settings`），旧路由 `/outbounds`/`/routing`/`/dns`/`/config`/`/logs` 自动重定向至 `/nodes/:id?tab=...`（`/logs?type=audit` → `/settings?tab=audit`）。
- **工作台嵌入视图 Props 契约**：6 个嵌入视图统一支持 `defineProps<{ nodeId?: number; embedded?: boolean }>()`，监听 `nodeId` 即时重载；`embedded` 模式下精简页头且**严禁调用 `router.push/replace` 冲刷工作台 `?tab=` 参数**。远端节点的 Outbounds/Routing/DNS 顶部须明示“独立配置，不继承 Master”。节点运维已全面收敛至独立工作台 `NodeWorkbenchView.vue` 及 `views/nodes/`（原孤儿 `NodeOpsDrawer.vue` 已删除），异步命令轮询统一复用 `useNodeCommandPoll.ts`，Master 概览复用 `useMasterDashboard.ts`。
- **单源节点轮询安全（`useActiveNode.ts`）**：共享 `inflightLoad` 必须始终 resolve 为结构化结果 `{ list, err, failed }`（仅 `{ rethrow: true }` 在外层抛错），严禁引发 Unhandled Promise Rejection；在线心跳文案对齐后端 `180s` 窗口。
- **删除预检**：删除托管节点必须经 `NodeDeleteModal` 先调 `/admin/nodes/:id/dependencies` 展示依赖与中转断流预警，再按需执行 `?action=cascade`。

---

## 3. 定时轮询、拓扑画布与高行数视图约束

- **轮询清理、受控 `KeepAlive` 与防乱序**：周期轮询统一优先复用 `useVisibilityPoll.ts`（内置 `inFlight` `try/finally` 防重入、`visibilitychange` 自动启停与 `onDeactivated`/`onUnmounted` 清理），KeepAlive 二次激活刷新统一复用 `useKeepAliveRefresh.ts`，确认后变更统一复用 `useConfirmedAction.ts`（`runConfirmedAction`/`runAsyncAction`）；一级核心 6 视图（`App.vue` `<keep-alive :max="6">`）与节点工作台 Tab（`NodeWorkbenchView.vue` `<keep-alive :exclude="['LogsView']" :max="4">`）必须声明 `defineOptions({ name })` 并通过 `onActivated`/`onDeactivated` 启停轮询与全局监听（如 `useSvgBezier`），退出登录时递增 `keepAliveResetKey` 清空实例；导航与工作台 Tab 复用 `web/src/router/prefetch.ts` 在悬停/聚焦/空闲时去重预取 chunk（尊重省流量模式）；异步拉取（工作台/日志/`useNodeCommandPoll` 命令轮询/`useMasterDashboard`）须带单调递增序号拦截过期响应。
- **高行数视图、单分支 DOM 与响应式性能约束**：
  - 双形态/高行数视图（`LogsView`、`AuditLogsPanel`、`NodesView`、`RoutingView`、`UserTable`、`InboundTable`、`OutboundTable`）统一复用 `useDesktopMedia()`（`window.matchMedia`）实现桌面/移动端**单分支 DOM 挂载**，严禁双倍渲染千行 DOM；桌面/移动端共享单元格与操作按钮通过局部单分支 `*RowShell`（`UserRowShell`/`InboundRowShell`/`OutboundRowShell`/`NodeRowShell`/`RoutingRuleRowShell`）与 `LogStreamShell` 去重，长列表屏外行/卡片使用 `style.css` 的 `.cv-auto-row`/`.cv-auto-card`（`content-visibility: auto` + `contain-intrinsic-block-size`，仅作用于首屏以下项）；
  - 大列表与聚合只读数据优先使用 **`shallowRef`**（`useUserList`、`useInboundList`、`useMasterLogs`、`useRemoteLogs`、`useRoutingRules`、`AuditLogsPanel`、`useMasterDashboard`）降低深层响应式代理开销；
  - 关联查询必须通过 **`Map` 与 `computed` 预解析**（如 `UserSubscriptionService.buildInboundMetaMap`、`InboundTable`、`OutboundTable`、`OutboundRelayImportCard`、`useTopologyGraph`），严禁在 `v-for` 渲染热路径重复 `JSON.parse` 或线性查找；
  - `LogsView` 以 `route.query` 为单一驱动源，按入站过滤须精确匹配 `inbound_tag` 或 `[tag ->`/`[tag]` 边界（禁宽松子串误伤）。卡片内复选框/操作栏须 `@click.stop` 防误触检视抽屉。
- **拓扑 SVG SMIL 兼容（`TopologyCanvas.vue`）**：原生三次贝塞尔 + `ResizeObserver`/`rAF` 重绘；`<animateMotion>` 须同时提供 `path` 与 `<mpath>`，外层 `<circle>` 绑定 `edge.id + pathD + isActive` 复合 `:key` 保障重算后动画重启。
