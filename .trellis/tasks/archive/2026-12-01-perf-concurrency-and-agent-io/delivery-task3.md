# Delivery: Task 3 前端巨石拆解独立质量验收 (`perf-concurrency-and-agent-io`)

> 验收角色：独立只读质量验收官（`verifier-t3`）
> 验收日期：2026-12-01
> 总体结论：**PASS（Blocker: 0 / Warning: 3）**

---

## 一、实跑前端门禁与构建产物证据

所有命令均在 `web/` 目录下只读实跑，未修改任何 Go 或前端源码；最终先执行 `build:demo` 再执行 `build`，确保 `web/dist` 停留在生产构建。

| 检查项 | 执行命令 | 实测结果 |
|---|---|---|
| TypeScript 类型检查 | `cd web && mise x -- npm run typecheck` | **PASS**（`vue-tsc --noEmit`，退出码 0） |
| ESLint 检查 | `cd web && mise x -- npm run lint` | **PASS**（`eslint .`，退出码 0，0 errors / 0 warnings） |
| Demo 模式构建 | `cd web && mise x -- npm run build:demo` | **PASS**（`vite build --mode demo`，1784 modules，耗时 4.85s，退出码 0） |
| 生产模式构建 | `cd web && mise x -- npm run build` | **PASS**（`vite build`，1784 modules，耗时 4.73s，退出码 0；`web/dist` 为生产构建） |
| 全仓 Prettier 检查 | `cd web && mise x -- npm run format:check` | **历史 7 文件差异**（仅 `src/api/nodes.ts`、`InboundDetailDrawer.vue`、`NodeDeleteModal.vue`、`NodeFormDrawer.vue`、`useNodes.ts`、`OutboundsView.vue`、`topology/types.ts` 7 个未触碰历史文件告警；Task 3 新增及修改文件零告警） |

### 分包体积与 Demo 状态隔离核查（生产构建 `web/dist/assets/js/`）
- **入口主包体积**：`index-D-z8lO58.js` 为 **25.79 kB**（`26325` bytes，gzip `8.99 kB`），保持在 ~25kB 轻量基线（`build:demo` 产物 `index-D-H7pC8-.js` 同样为 `25.79 kB` / `26325` bytes）。
- **Mock 分包隔离**：`mock-demo-rosiPppC.js` 为 **47.93 kB**（`48694` bytes，gzip `15.36 kB`）。经全量检索 `web/dist/assets/js/*.js`，字符串 `xray_panel_demo_state` 与 `xray-panel.demo` 仅出现在 `mock-demo-rosiPppC.js` 单一异步分包中；`App.vue`、`LoginView.vue`、`router/index.ts` 与 `api/index.ts` 仅静态导入轻量 `mock/env.ts`（`isMockMode`），仅在触发 Mock 时动态 `import('./mock')` / `import('../mock')`。

---

## 二、9 大巨石拆解行数与向后兼容导出核查

### 1. 拆解前后行数对照（相对 `HEAD`）

| 文件路径 | `HEAD` 行数 | 现状行数 | 拆解/收口情况 |
|---|---:|---:|---|
| `web/src/views/inbounds/types.ts` | 763 | **150** | 抽离 `schema.ts` (893) 与 `constants/xray.ts` (44)，保留 re-export |
| `web/src/views/inbounds/components/InboundFormDrawer.vue` | 1667 | **228** | 拆为 `InboundBasicCard` / `InboundProtocolFields` / `InboundFallbackSniffing` / `InboundSubRoutesEditor` / `SubRouteUsersPopover` / `InboundUserBindCard` 及共享 `SecurityTlsRealityFields` / `TransportConfigFields` |
| `web/src/views/outbounds/types.ts` | 896 | **129** | 抽离 `schema.ts` (495) / `relay.ts` (207) / `formatters.ts` (141) / `utils/crypto.ts` (39)，保留 re-export |
| `web/src/views/outbounds/components/OutboundFormDrawer.vue` | 1116 | **162** | 拆为 `OutboundRelayImportCard` / `OutboundProtocolFields` / `OutboundMuxSection` / `OutboundAdvancedSection` |
| `web/src/views/users/components/UserFormDrawer.vue` | 651 | **676** | 保持向后兼容，UUID/SubToken 生成已统一复用 `utils/crypto.ts` CSPRNG |
| `web/src/mock/index.ts` (+ `mock/storage.ts`) | 1598 (+ 784) | **47** (已移除 `storage.ts`) | 拆分为 `mock/env.ts` (12)、`mock/state/*` (7 文件) 与 `mock/handlers/*` (10 文件) |
| `web/src/views/LogsView.vue` | 1791 | **211** | 拆分为 `logs/composables/*` (3 文件) 与 `logs/components/*` (7 新增组件) |
| `web/src/views/RoutingView.vue` | 1475 | **184** | 拆分为 `routing/{types,presets}.ts`、`routing/composables/*` (2 文件) 与 `routing/components/*` (7 组件) |
| `web/src/views/NodeWorkbenchView.vue` | 1404 | **256** | 拆分为 `useNodeWorkbench.ts` (239)、`useRemoteGeoUpdate.ts` (135)、`useMasterDashboard.ts` (131) 与工作台子组件 |
| `web/src/views/NodesView.vue` | 1024 | **205** | 拆分为 `NodesSummaryCards` / `NodesDesktopTable` / `NodesMasterRow` / `NodesMobileList` / `NodeSyncStatusBadge` 与 `useMasterDashboard.ts` |
| `web/src/views/SettingsView.vue` | 1260 | **183** | 拆分为 `settings/composables/*` (3 文件) 与 `settings/components/*` (8 组件) |
| `web/src/views/DashboardView.vue` | 623 | **682** | 接入共享 `useMasterDashboard`，保留并发拉取与 60s 降频策略 |

### 2. 外层导出符号向后兼容核查 — PASS
- `web/src/views/inbounds/types.ts`：`HEAD` 原有 11 个导出符号（`CLIENT_FINGERPRINT_OPTIONS`、`SubRouteItem`、`InboundItem`、`InboundFormData`、`InboundPayload`、`getDefaultInboundFormData`、`sanitizeInboundPayload`、`buildSettingsJSON`、`buildStreamSettingsJSON`、`buildSniffingJSON`、`buildInboundPayload`）全部保留并新增 `populateInboundForm` 导出。
- `web/src/views/outbounds/types.ts`：`HEAD` 原有 28 个导出符号（类型 `OutboundItem`、`OutboundFormState`、`OutboundPayload`、`MuxConfig`、`RelayInboundCandidate`、`RelayImportNodeMeta`、`RelayImportResult`；常量/函数 `RELAY_SUPPORTED_PROTOCOLS`、`isRelaySupportedProtocol`、`generateSecureUuid`、`generateSecurePassword`、`parseConcurrency`、`parseMuxConfig`、`parseMuxSummary`、`parseDialerProxy`、`createDefaultOutboundForm`、`populateOutboundForm`、`buildSettingsJSON`、`buildStreamSettingsJSON`、`sanitizeOutboundPayload`、`getProtocolBadgeVariant`、`getUsageDesc`、`getTargetEndpoint`、`getOutboundStreamInfo`、`getParsedSettings`、`formatSettingsSummary`、`formatJsonPretty`、`buildOutboundFormFromInbound`）全部完整保留 re-export。
- `web/src/mock/index.ts` & `web/src/mock/env.ts`：完整保留 `resetMockState`、`isMockMode` 与 `handleMockRequest` 导出；`mock/env.ts` 独立导出 `isMockMode`。

---

## 三、Task 1 & Task 2 前端关键改动保留核查

| 核查项目 | 验证位置与实测情况 | 状态 |
|---|---|---|
| **1A 只读核心路径与 `legacy_path_keys` 提示条** | `SystemCoreSection.vue` 对 `xray_service_name`、`xray_config_path`、`xray_bin_path`、`xray_geodata_dir` 保持 `readonly` + `aria-readonly="true"` + 环境变量说明，并在 `legacyPathKeys.length > 0` 时渲染 amber 提示条；`useSystemSettings.ts` 解析 `res.legacy_path_keys` 并在 `READONLY_SETTING_KEYS` 中过滤上述 5 个只读键不上送 `POST /settings` | **PASS** |
| **`tg_bot_token` `type="password"` 掩码** | `TelegramSection.vue` 使用 `type="password"` 与 `autocomplete="new-password"`；`mock/handlers/settings.ts` 保持返回 `'********'` 占位并在提交 `'********'` 时原样跳过 | **PASS** |
| **8~72 字节密码校验** | `SecurityAuthSection.vue` 保留 `minlength="8"` / `maxlength="72"`；`useAdminSecurity.ts` 使用 `new TextEncoder().encode(newPassword.value).length` 校验 `length < 8 || pwdBytes > 72`，并在修改密码及 2FA 启停后同步刷新 `localStorage.token` | **PASS** |
| **Mock `?nodeId=` 隔离** | `mock/handlers/inbounds.ts` 按 `nodeId` 过滤入站；`outbounds.ts`、`routing.ts`、`config.ts`（`/dns`、`/config/raw`）、`logs.ts`（`/logs?nodeId=...` 异步命令队列）与 `settings.ts`（`/geodata/update?nodeId=...`）均通过 `parseMockNodeId` 与 `mock/state/storage.ts` 实现节点隔离 | **PASS** |
| **`useDesktopMedia` 单分支渲染** | `UserTable.vue`（桌面表格 `v-if="isDesktop"` / 移动全选 `!isDesktop`）、`NodesView.vue`（`:is="isDesktop ? NodesDesktopTable : NodesMobileList"`）、`RoutingView.vue`（`:is="isDesktop ? RoutingRuleTable : RoutingRuleMobileList"`）、`LogsView.vue` + `AccessLogsView.vue` / `ErrorLogsView.vue`、`AuditLogsPanel.vue` 均使用 `useDesktopMedia` 单分支挂载 | **PASS** |
| **`shallowRef` 性能优化** | `useUserList.ts`（`users`/`availableInbounds`/`userSpeeds` + `selectedUserIdSet`）、`useMasterDashboard.ts`（`masterDashboard`）、`useMasterLogs.ts`（`rawAccessEntries`/`rawErrorEntries`/`rawLines`/`knownUsers`/`knownInbounds`/`knownOutbounds`）、`useRemoteLogs.ts`（`remoteLogResult`）、`useRoutingRules.ts`（`inboundsList`/`outboundsList`）、`AuditLogsPanel.vue`（`auditEntries`）均完整保留 `shallowRef` | **PASS** |
| **`DashboardView` 并发拉取与 60s 降频** | `DashboardView.vue` 使用 `Promise.all` 并发请求 `fetchMasterDashboard` 与 `getRealityStatus()`，`REALITY_REFRESH_INTERVAL_MS = 60_000` 降频刷新并带 `dashboardPollInFlight` 防重入与 `visibilitychange` 清理 | **PASS** |
| **`/nodes/:id?tab=...` 7-Tab 与 `embedded` Props 契约** | `views/nodes/types.ts` 定义 `WORKBENCH_VALID_TABS` 7 个 Tab（`overview`/`inbounds`/`outbounds`/`routing`/`dns`/`config`/`logs`），`NodeWorkbenchView.vue` 渲染 7 个 Tab 并以 `:node-id` + `:embedded="true"` 挂载子视图；`InboundsView`、`OutboundsView`、`RoutingView`、`DNSView`、`ConfigView`、`LogsView` 均声明 `nodeId?: number; embedded?: boolean`；`useLogsRouteContext.ts` 在 `embedded` 时直接调用 `applyLogContext` 禁止 `router.push`，并屏蔽 `audit` Tab | **PASS** |
| **`Modal.vue` 替代手写原生弹窗** | `LogClearModal.vue`、`RoutingPresetModal.vue`、`RoutingReorderModal.vue`、`TotpSetupModal.vue`、`TotpDisableModal.vue` 全部迁移至共享 `Modal.vue`（`NodeDeleteModal.vue`、`NodeTokenModal.vue` 同样使用 `Modal.vue`） | **PASS** |
| **协议清洗 & CSPRNG 契约（抽查）** | `utils/crypto.ts` 全走 `crypto.getRandomValues` / `crypto.randomUUID`；`InboundFormDrawer.vue`、`OutboundFormDrawer.vue`、`inbounds/schema.ts`、`outbounds/schema.ts` 完整保留 `rawSockopt` 非破坏性合并、VLESS Vision 与 Mux 互斥、REALITY 必填校验及零 `allowInsecure` | **PASS** |

---

## 四、Spec 标脏与测试断言审计摘要

- **`tlx spec check`**：报告 `7/7` scoped Spec 标脏（`backend/{database-guidelines,index,quality-guidelines}.md` 与 `frontend/{api-and-dataflow,components-and-routing,index,quality-guidelines}.md`，由 Task 1–3 累积改动触发，按任务总约定在 Task 1–4 全部收尾后统一同步）。
- **`tlx diff-tests`**：仅涉及既有 Go 测试文件（Task 1–2，Task 3 未修改任何 Go 文件或测试文件）。

---

## 五、非阻塞 Warning 与 0.1% 风险自白

1. **[Warning 1] 真实浏览器交互与断点切换未在无头/真实浏览器截图验证**：本次验收覆盖 `vue-tsc`、`eslint`、`vite build --mode demo`、`vite build` 与拆解源码走查，尚未启动真实浏览器对 7-Tab 切换、表单抽屉联动及移动端断点渲染做端到端交互截图核验。
2. **[Warning 2] `web/vite.config.ts` 残留已移除路径匹配条件**：`manualChunks` 中仍保留 `src/mock/storage` 字串判断（对应文件已在 Task 3 移除）；因 `src/mock/index` 仍命中且仅被动态 `import`，Rollup 实际仍将全部 `mock/state/*` 与 `mock/handlers/*` 完整打入独立 `mock-demo-*.js` 分包（可待后续顺手清理）。
3. **[Warning 3 / 0.1% 风险自白] `AuditLogsPanel.vue` 内嵌两条详情查看遮罩与 `shallowRef` 不可变约定**：`AuditLogsPanel.vue` 内既有的两条详情预览弹层仍保留 `fixed inset-0` 容器（未在本次 5 个拆解弹窗范围内迁移至 `Modal.vue`）；此外拆解后的多个 composable 依赖 `shallowRef` 整引用替换触发更新，后续维护需避免对数组/对象做就地变异。
