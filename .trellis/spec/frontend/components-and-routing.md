---
covers:
  - web/src/style.css
  - web/src/router/**
  - web/src/components/**
  - web/src/composables/**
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
  - web/src/utils/asyncComponent.ts
watch:
  - web/src/style.css
  - web/src/router/index.ts
  - web/src/utils/uid.ts
---

# Components, Routing & Workbench Invariants

## 1. SFC、Vue 3.4 与设计红线

- **Vue 3.4 禁 `useId()`**：锁定 `vue ^3.4.x`，不可用 Vue 3.5+ `useId()`，唯一 ID 统一走 `web/src/utils/uid.ts` 的 `nextUid(prefix)`；包裹型输入原语必须 `defineOptions({ inheritAttrs: false })`。
- **SFC 与按钮/弹窗规范**：`<script setup lang="ts">`，块序 `<template> → <script> → <style>`；全站 `<button>` 必须显式声明 `type`（ESLint 强制）；重型组件懒加载统一走 `createAsyncComponent`（**禁视图层裸调 `defineAsyncComponent`**）；业务弹窗基于 `Modal.vue` + `overlayStack.ts`（不强迁原生 `<dialog>`）。
- **Neutral Design Tokens（`style.css`）**：暗色语义变量 + 纯本地系统字体栈（禁外链字体）；**严禁 `backdrop-blur`/`glass-card`、彩色发光渐变与散落内联 Hex**；图标 `lucide-vue-next`，禁引入重型图表/流程图库。

## 2. 6 入口导航与 `/nodes/:id` 嵌入式工作台红线

- **嵌入式视图禁改路由**：工作台 6 个嵌入视图统一支持 `{ nodeId?: number; embedded?: boolean }`；**`embedded` 模式下严禁调用 `router.push/replace`**（会冲掉 `/nodes/:id?tab=...`），且 `NodeWorkbenchView` 对 `LogsView` 配置了 `<keep-alive :exclude="['LogsView']">`；远端 Outbounds/Routing/DNS 顶部须明示“独立配置，不继承 Master”。
- **单源轮询与删除预检**：`useActiveNode.ts` 的 `inflightLoad` 必须始终 resolve `{ list, err, failed }` 防 Unhandled Rejection（心跳窗口 180s）；删除托管节点必经 `NodeDeleteModal` 先查 `/dependencies`。

## 3. 性能与高行数视图约束

- **KeepAlive & 轮询**：周期轮询用 `useVisibilityPoll`、KeepAlive 激活刷新用 `useKeepAliveRefresh`、确认动作复用 `useConfirmedAction`；核心视图须声明 `defineOptions({ name })` 并在 `onActivated`/`onDeactivated` 启停轮询，登出递增 `keepAliveResetKey`；异步拉取须带单调递增序号防过期响应覆盖。
- **高行数视图**：双布局列表必须经 `useDesktopMedia()` 实现**单分支 DOM 挂载**（禁桌面/移动双倍渲染）；大列表用 `shallowRef`；关联查询在 `computed` 中预建 `Map`（禁 `v-for` 热路径重复 `JSON.parse` 或线性查找）；卡片内复选框/操作按钮加 `@click.stop`。
- **拓扑 SVG SMIL（`TopologyCanvas.vue`）**：`<animateMotion>` 须同时提供 `path` 与 `<mpath>`，外层 `<circle>` 绑定 `edge.id + pathD + isActive` 复合 `:key` 确保重算后动画重启。
