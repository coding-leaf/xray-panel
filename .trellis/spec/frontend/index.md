---
covers:
  - web/package.json
  - web/vite.config.*
  - web/src/main.ts
  - web/src/App.vue
  - web/src/composables/**
watch: []
---

# Frontend Architecture & Build Redlines

> 仅记单处源码看不出的前端构建陷阱与架构红线；常规组件/工具清单直接查源码。

- **`build:demo` 污染单二进制 `web/dist` 致命构建坑**：`npm run build`（生产，开启 `.gz` 预压缩并删原文件供 `embedded.go` 内嵌）与 `npm run build:demo`（`MODE=demo`，关闭 `.gz` 压缩供 GitHub Pages）**共用 `web/dist`**。验证完 `build:demo` 后**必须**重跑 `mise run gate`（或 `mise run build:frontend`）恢复生产 `web/dist`，再执行 `go build .`，严禁把 Demo 产物打进生产二进制。
- **零全局 Store**：严禁引入 Pinia/Vuex，统一 `package-lock.json` 单锁；`useActiveNode.ts` 为全站唯一 `nodesList` 数据源与引用计数轮询（禁持久化 `activeNodeId` 到 `localStorage` 或另起轮询）；登出须调 `clearMasterDashboardCache()`。
- **顶层兜底与首屏**：`main.ts` 立即挂载 `#app` 配合 `index.html` 暗色背景消首屏白闪，并挂载 `errorHandler` / `window` 兜底；`App.vue` 各 `<router-view>` 由 `ErrorBoundary.vue` 包裹；`router.onError` 对 chunk 失效做 15s `sessionStorage` 防循环重载；Portal 禁在本地存储长期保存明文提取码。
