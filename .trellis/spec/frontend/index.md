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
  2. 领域复用与全站节点列表：`web/src/composables/`（`useActiveNode.ts` 为全站唯一 `nodesList` 数据源与引用计数轮询，**禁止再持久化 `activeNodeId` 到 `localStorage` 或另起节点轮询**）；
  3. 跨层单例：`web/src/api/index.ts`（axios + mock 分流）、`web/src/utils/toast.ts`（提示队列）。
- **目录组织**：按特性就近收敛（复杂视图拆至 `views/<feature>/components/`、`composables/`、`types.ts`）；原子原语归 `components/ui/`；模块间统一相对路径导入。
- **构建交付**：`vite build`（`base: './'`）产物落入 `web/dist`，由根目录 `embedded.go` 通过 `//go:embed all:web/dist` 编进单二进制；前端构建失败会阻断后端交付。
- **敏感页面自毁**：提取门户（Portal）支持超时锁屏物理自毁；严禁在 `localStorage` / `sessionStorage` 长期保存明文提取码。

---

## 2. 子文档索引

| 文档 | 内容 |
|---|---|
| [API & Dataflow](./api-and-dataflow.md) | 响应解包、Token 无感续签、`mock/` 同步契约、Inbound/Outbound 协议清洗与 `sockopt` 合并 |
| [Components & Routing](./components-and-routing.md) | Vue 3.4 约束、Design Tokens、6 入口工作台嵌入 Props、拓扑 SMIL 兼容与防乱序轮询 |
| [Quality Guidelines](./quality-guidelines.md) | 4 项门禁命令、TS `strict: false` 现实、移动端适配与文案/安全红线 |
