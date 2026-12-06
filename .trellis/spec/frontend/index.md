---
covers:
  - web/package.json
  - web/vite.config.*
  - web/src/main.ts
  - web/src/App.vue
  - web/src/composables/**
---

# Frontend Development Guidelines

> 源码（`web/`）是唯一权威来源。本目录仅记录前端架构决策、协议清洗契约与单处代码看不出的隐形约束。

---

## 1. 架构决策与状态边界

- **零全局 Store**：已彻底移除空置 `pinia`，统一使用 `package-lock.json` 单锁。状态仅分三类存放，**严禁引入 Pinia / Vuex**：
  1. 视图局部状态：`ref` / `computed`；
  2. 领域复用与全站节点列表：`web/src/composables/`（`useActiveNode.ts` 为全站唯一 `nodesList` 数据源与引用计数轮询，**禁止再持久化 `activeNodeId` 到 `localStorage` 或另起节点轮询**；`useDesktopMedia.ts` 提供单分支响应式媒体查询；`useVisibilityPoll.ts` 统一可见性感知与防重入定时轮询；`useKeepAliveRefresh.ts` 统一 KeepAlive 激活刷新守卫；`useConfirmedAction.ts` 提供 `runConfirmedAction`/`runAsyncAction` 统一确认与提示流程；`useNodeCommandPoll.ts` 统一异步命令防乱序轮询；`useMasterDashboard.ts` 提供模块级共享 Master 状态 `shallowRef` 快照与 inflight 去重，登出须调 `clearMasterDashboardCache()`）；`main.ts` 立即挂载 `#app` 外壳（不阻塞等待 `router.isReady()`）配合 `index.html` 内联暗色背景消除首屏白闪；
  3. 跨层单例与共享基建：`web/src/api/`（axios + `ApiError` + 强类型领域模块 + 动态按需 mock 分流）、`web/src/utils/toast.ts`（提示队列）、`web/src/utils/confirm.ts`（全局异步确认弹窗队列）、`web/src/utils/overlayStack.ts`（嵌套遮罩栈）、`web/src/utils/crypto.ts`（CSPRNG 凭据生成）、`web/src/utils/format.ts`（`formatBytes`/`formatDate`/`formatDateTime`/`formatUptime`）、`web/src/utils/error.ts`（`ApiError`/`isApiError`/`getErrorMessage`）、`web/src/utils/json.ts`（`safeJsonParse`/`tryJsonParse` 安全解析）、`web/src/utils/asyncComponent.ts`（`createAsyncComponent` 懒加载重试与兜底）、`web/src/utils/xrayStream.ts`（入出站共用传输层/TLS/REALITY/`sockopt` 解析与序列化）、`web/src/constants/xray.ts`（协议/指纹/域名策略常量）、`web/src/components/xray/`（入出站共用传输层与 TLS/REALITY 表单片段）。
- **全局错误兜底与渲染隔离**：`main.ts` 注册 `app.config.errorHandler` 与 `window` `error`/`unhandledrejection` 监听（忽略 `ResizeObserver loop` 噪声，经去重与节流走 `toast.error`）；`App.vue` 空白布局与主控制台的 `<router-view>` 均由 `components/ErrorBoundary.vue`（`onErrorCaptured` + 路由变化自动复位 + 重试渲染/刷新页）包裹；`router/index.ts` 通过 `router.onError` 对动态分包加载失败按路径做 15 秒 `sessionStorage` 防循环单次自动刷新，重复失败则提示刷新浏览器。
- **目录组织**：按特性就近收敛（8 大复杂视图拆至 `views/<feature>/{components,composables,types.ts}`：`inbounds`、`outbounds`、`routing`、`settings`、`logs`、`nodes`、`users`、`topology`）；原子原语归 `components/ui/`；模块间统一相对路径导入。
- **构建交付与 `.gz` 预压缩**：`vite build`（`base: './'`）在生产构建（`command === 'build' && mode !== 'demo'`）通过内联 `gzipPrecompressPlugin()` 对 `>= 1024B` 的 `.js/.css/.svg/.html` 生成 `.gz` 并删除原文件，`embedded.go` 通过 `//go:embed all:web/dist` 编进单二进制并由 `router.go` 透明提供 gzip 响应；`build:demo`（`mode === 'demo'`）跳过压缩保留原文件供 GitHub Pages 静态托管。前端构建失败会阻断后端交付。
- **敏感页面自毁**：提取门户（Portal）支持超时锁屏物理自毁；严禁在 `localStorage` / `sessionStorage` 长期保存明文提取码。
