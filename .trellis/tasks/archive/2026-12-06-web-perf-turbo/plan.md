# Plan: Web loading and route switching performance optimization

## 给人看（确认后再动工）

### 1. 改动链路图

```mermaid
flowchart LR
    A["用户访问 / 悬停导航"] --> B["首屏立即可见壳层 + 空闲/悬停预取 Chunk"]
    B --> C["零阻塞瞬切 + 受控 KeepAlive 6 核心视图"]
    C --> D["API 内存去重/短缓存 + 共享 Master 快照"]
    D --> E["Go 后端 /api Gzip + 静态 ETag/304 + 入站探测短缓存"]
    C --> F["单分支 DOM + 预解析展示行 + content-visibility"]
```

### 2. 决策与变化表

| 场景 / 瓶颈 | 改动前 | 改动后（收益与代价） |
| :--- | :--- | :--- |
| 路由切换阻塞 | `mode="out-in"` 串行等待 150ms 离场 + 150ms 入场（固定 300ms 卡顿） | 移除串行阻塞过渡，切换立即渲染目标视图（零动画等待） |
| 二次切回已访问页面 | 每次销毁重建 DOM，并重新并发请求 3–5 个接口 | 一级核心视图启用受控 `KeepAlive`（上限 6 页，切走自动停轮询，切回先瞬显再静默刷新）+ 共享 Master 快照；代价为略增少量前端常驻 DOM 内存 |
| 首次点击未访问页面 / 工作台 Tab | 点击后才开始下载对应懒加载 JS/CSS chunk | 导航链接与工作台 Tab 悬停/聚焦时预取 chunk，首屏空闲后温和预热高频路由（尊重省流量模式） |
| 跨页面重复拉取同一接口 | 入站/用户/拓扑页各自重复请求 `/inbounds`、`/users` 等 | `api` 单例增加并发去重 + 短 TTL 内存缓存（写操作与手动刷新/登出自动失效，实时轮询与日志接口跳过缓存） |
| 首屏外壳呈现 | `main.ts` 阻塞等待 `router.isReady()`（含懒加载页面 chunk）后才挂载 | 内联关键暗色背景样式防白闪，壳层立即挂载不阻塞首屏绘制 |
| 入站/出站表格渲染 | 同时挂载桌面+移动双倍 DOM，单行重复 10+ 次 `JSON.parse` 与 `O(N×M)` 遍历 | 改为 `useDesktopMedia` 单分支挂载、`shallowRef`、`Map` 预统计 + `computed` 预解析行，长列表卡片接入 `content-visibility: auto` |
| 后端 JSON 传输与重复探测 | `/api/*` 未压缩；静态资源无 `ETag/304`；`ListInbounds` 每次同步全量 TCP 拨号 | `/api/*` 增加 `gzip` 中间件（跳过二进制下载）；静态文件补 `ETag/304`；`ListInbounds` 端口探测加 2s TTL 缓存（写配置/重启立即失效） |

### 3. 不动区、风险与取舍
- **不动区与边界**：不改变任何后端 API JSON Schema、路由路径、鉴权边界（JWT / AgentAuth）与 `web/src/mock/` 业务语义；不引入 Pinia/Vuex 或第三方前端依赖；保留 `.gz` 单副本预压缩（不额外内嵌 `.br` 以控制单二进制体积）；`/login`、`/portal` 与动态节点 `/nodes/:id` 不进入 `KeepAlive`，避免敏感状态残留或动态路由内存增长。
- **风险与取舍**：
  - `KeepAlive` 视图切走后不会触发 `onUnmounted`，若不处理会导致定时器后台空跑 -> 在所有被缓存视图中显式配对 `onActivated` / `onDeactivated` 启停轮询，并在退出登录/401 时重置缓存键与内存缓存。
  - API 短缓存可能导致修改后看到旧数据 -> 所有 `POST`/`PUT`/`DELETE` 及全局刷新按钮均立即失效对应缓存，且高速轮询接口（`/users/speeds`、`/logs`、`/service/status` 等）绝不缓存。
  - `ListInbounds` 探测缓存若未在配置变更时失效会延迟反映状态 -> 在入站增删改、配置保存/回滚与核心重启时主动失效探测缓存。

### 4. 验收证据（Proof）
- **命令验证**：
  - `mise run gate`（Go test + vet + 前端 typecheck + build）全绿；
  - `mise x -- go build . && mise x -- go build ./cmd/agent` 双二进制构建通过；
  - `CGO_ENABLED=1 mise x -- go test -race ./internal/delivery/http/... ./internal/service/...` 无竞态；
  - `cd web && mise x -- npm run format:check && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build` 0 error / 0 warning；
  - `tlx spec check && tlx diff-tests` 通过；
  - 新增后端单测覆盖 `/api` gzip 压缩与二进制跳过、静态 `ETag/304`、`ListInbounds` 探测缓存命中与失效。
- **视觉/交互验证**：构建后校验 `web/dist` 产物正常，并在测试或本地确认 SPA 路由、静态资源与核心交互无白屏、无双倍 DOM、无轮询泄漏。

---

## 给 AI 看（执行、关联与接力）

### 改动清单与顺序
1. `internal/delivery/http/middleware/gzip.go` & `gzip_test.go` — 为 `/api` 增加基于 stdlib `compress/gzip` + `sync.Pool` 的轻量压缩中间件（跳过二进制下载/已压缩/极小响应）
2. `internal/delivery/http/router.go` & `router_spa_test.go` — 挂载 `/api` gzip 中间件，为 `serveStaticOrGzip` 增加按实例缓存的 `ETag` 与 `If-None-Match` -> `304 Not Modified`
3. `internal/service/config_service.go`, `internal/service/config_inbound.go`, `internal/service/config_service_test.go` — 为 `ListInbounds` 端口探测增加 2s TTL 并发安全缓存，并在写入/重启/回滚时失效
4. `web/src/api/index.ts` — 增加轻量 GET 并发去重与短 TTL SWR 内存缓存（写操作/刷新/401 自动失效，排除实时轮询与日志接口）
5. `web/src/composables/useMasterDashboard.ts` — 共享模块级 Master Dashboard 快照与 inflight 去重，提供缓存清理方法
6. `web/src/router/prefetch.ts`, `web/src/router/index.ts`, `web/index.html`, `web/src/main.ts` — 抽离去重路由预取器、内联首屏底色样式、立即挂载 `App` 壳层
7. `web/src/App.vue`, `web/src/style.css`, `web/src/views/NodeWorkbenchView.vue` — 移除 `mode="out-in"` 串行过渡、接入受控 `KeepAlive`（带登出重置键）、导航与工作台 Tab 悬停/聚焦/空闲预取、增加 `content-visibility: auto` 样式工具类
8. `web/src/views/DashboardView.vue`, `NodesView.vue`, `InboundsView.vue`, `UsersView.vue`, `TopologyView.vue`, `SettingsView.vue` — 补充 `defineOptions({ name })` 与 `onActivated`/`onDeactivated` 生命周期（切走停轮询，切回秒显+静默刷新）
9. `web/src/views/inbounds/composables/useInboundList.ts`, `web/src/views/inbounds/components/InboundTable.vue`, `web/src/views/outbounds/components/OutboundTable.vue`, `web/src/views/users/components/UserTable.vue` — `shallowRef`、单分支 `useDesktopMedia`、`Map`+`computed` 预解析展示行、长列表卡片 `content-visibility: auto`
10. `mise run gate`、竞态测试、双二进制编译、`tlx spec check && tlx diff-tests` 全量验收

### 关联 Spec / Skill / Research
- Spec：`.trellis/spec/backend/index.md`、`.trellis/spec/frontend/index.md`、`.trellis/spec/frontend/api-and-dataflow.md`、`.trellis/spec/frontend/components-and-routing.md`、`.trellis/spec/frontend/quality-guidelines.md`
- Skill：`modern-web-guidance`（已检索 `performance`、`improve-next-page-load-performance`、`defer-rendering-heavy-content`、`break-up-long-tasks`、`faster-spa-view-transitions`）

### Handoff 快照（阶段切换/开新会话前更新）
- **当前环节**：`planning`
- **已确认决策**：全栈协同优化（前端瞬切+受控 KeepAlive+SWR+预取+单分支渲染；后端 API gzip+静态 ETag/304+ListInbounds 探测短缓存）；移除 `mode="out-in"` 阻塞动画。
- **关键文件**：`internal/delivery/http/router.go`, `internal/service/config_inbound.go`, `web/src/App.vue`, `web/src/api/index.ts`, `web/src/router/index.ts`, `web/src/views/inbounds/components/InboundTable.vue`, `web/src/views/outbounds/components/OutboundTable.vue`
- **下一步**：用户确认方案后执行 `tlx task start web-perf-turbo` 进入编码实现
