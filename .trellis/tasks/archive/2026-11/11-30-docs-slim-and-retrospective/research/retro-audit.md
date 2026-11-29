# 历史演化复盘与隐形坑洞审计报告（Retrospective Audit）

> 审计范围：`git log`（全库 287 条提交，重点抽样最近 120 条与关键 `fix`/`refactor`/`security` 提交）、`.trellis/tasks/`（`archive/2026-09`~`2026-11` 及未提交活跃目录）、`.trellis/workspace/coding-leaf/`（52 次会话日志）、`docs/archive/sdlc/`、`trellis mem` 历史会话及当前工作区未提交变更。  
> 原则：仅基于已观测到的源码、任务工件与命令输出，所有结论附带真实 commit hash、任务目录或 `file:line` 证据。

---

## 一、演化脉络与量化热点概览

1. **高强度迭代与高比率修复/返工**：
   - 全库共 **287** 条提交；最近 **120** 条提交（`2026-10-24` ~ `2026-11-29`，涵盖 `v2.6.6` → `v2.9.0`）统计分布：
     - `chore: record journal` / `chore(task): archive ...`：**58 条（48.3%）**；
     - `feat` / `feat(...)`：**21 条**（其中 `cc5b214`、`4a5872e`、`5200eca`、`adc3600` 等同时夹带缺陷修复）；
     - `fix` / `security`：**20 条**；
     - `docs` / `release`：**22 条**；
     - `refactor` / `perf`：**6 条**。
2. **代码体积与修改热点（最近 120 条提交 `--name-only` 频次 & 当前行数）**：
   - 频繁返工的业务代码核心热点：
     - `internal/service/node_service.go`（变更 **17 次**，现 **2,547 行**；对应 `node_service_test.go` 变更 16 次、**2,466 行**）
     - `internal/service/config_service.go`（变更 **10 次**，现 **1,765 行**；对应 `config_service_test.go` 变更 9 次、**2,081 行**）
     - `internal/adapter/xray/compiler.go`（变更 **7 次**，现 **810 行**；对应 `compiler_test.go` 变更 8 次、**2,679 行**）
     - `internal/service/user_service.go`（变更 **7 次**，现 **1,011 行**；对应 `user_service_test.go` **1,767 行**）
     - 前端高频返工热点：`web/src/views/RoutingView.vue`（变更 **11 次**，**1,580 行**）、`InboundFormDrawer.vue`（变更 **10 次**，**1,782 行**）、`useInboundList.ts`（**10 次**）、`App.vue`（**9 次**）、`NodesView.vue`（**7 次**，**1,092 行**）、`LogsView.vue`（**7 次**，**1,922 行**）、`NodeWorkbenchView.vue`（**1,509 行**）、`NodeOpsDrawer.vue`（**1,420 行**）。
   - 非业务代码提交噪点：`web/dist/index.html`（**38 次**）、`.trellis/workspace/coding-leaf/journal-1.md` & `index.md`（各 **27 次**）、`.trellis/spec/backend/quality-guidelines.md`（**14 次**，膨胀至 **660 行**）。

---

## 二、反复踩坑与返工的六大问题类别

### 类别 1：多源真相分裂与 DB / 磁盘 / 运行态三态漂移（SSOT 失守）

同一份状态在「SQLite DB」「磁盘 `config.json`」「Xray 内存 gRPC / 前端内存」之间缺乏唯一权威源或反向同步边界失控，导致同类 Bug 反复出现：

| 反复踩坑案例 | 演进时间线与证据 | 根因本质 |
|---|---|---|
| **VLESS `settings.flow` / Vision 流控覆盖顽疾（前后修 4 次）** | 1. `v2.2.0` (`f82ef16`)：初版解绑 Vision 流控；<br>2. `10-15-fix-vless-vision-flow-disable` (`2cb9554`, `v2.6.4`)：修复流控关闭持久化与回显；<br>3. `11-01-prep-agent-arch-and-fixes` (`3e9f8a5`, `v2.6.7`)：修复重启后空 flow (`none`) 自动恢复为 `xtls-rprx-vision`；<br>4. `11-13-fix-vless-vision-override` (`fba12a4`)：再次根治同一顽疾（见 [vless-vision-audit.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/archive/2026-11/11-13-fix-vless-vision-override/research/vless-vision-audit.md)）。 | ① `DecorateSettings` 在编译态保留顶层 `inbounds[].settings.flow="xtls-rprx-vision"`，而 `XrayClient.Flow` 带 `omitempty` 省略 `""`，导致 Xray 重载时自动把顶层 flow 回填给 `none` 用户；<br>② `main.go:136-139` 启动先调 `SyncFromFile` 再调 `RecompileAndApply`，`SyncFromFile` 用已裁剪字段的 `config.json` 全量覆写 DB `SettingsJSON` 与 `StreamSettings`（甚至导致实机 Reality `pbk`/`fp` 丢失）。 |
| **用户 CRUD / 删除的三态幽灵复活 & Agent gRPC 热更新漂移** | 1. `10-11-user-crud-saga-compensation` (`cc9c876`) & `10-11-user-delete-consistency-remediation` (`8271051`)：原 `DeleteUser` 先 `SyncUserToFile`（此时 DB 仍有该用户！）再 `userRepo.Delete`，重启 `SyncFromFile` 使已删用户复活；且补偿复用易被取消的请求 `ctx`；<br>2. `11-21-fix-agent-grpc-user-sync-drift` (`c1e9715`)：多节点上线仅 2 天，**同类三态漂移在 Agent 侧完整重演**：Agent 仅调 gRPC 热更新用户不落盘 `config.json`、`Runner` 哈希与 `UserSyncer.applied` 仅驻留内存、`AddUser` 误吞 `handler not found`，导致 `xray.service` 独立重启即丢用户且永久不自愈。 | 只在单机 Master 修复过三态一致性，新增 `cmd/agent` 时未把“运行态变更必须与磁盘权威快照收敛”作为跨端硬契约迁移，也未做真实 `xray` 进程重启自愈测试。 |
| **路由编译“两层皮”与远端 `SubRoute` 编译缺口** | 1. `10-15-refine-routing-and-compiler-delegation` (`a613192`) & `10-15-unify-routing-single-source-and-ui-controls` (`593344c`)：废除 `compiler.go` 隐式过滤/追加 Layer 3 规则导致的“读出→保存→翻倍”；<br>2. `11-19-m1-stability-hotfix-and-cleanup` (`459c8ab`, P1-2)：远端节点 UI 读取走 `normalizeRoutingConfig` 临时补全 `SubRoute`，但 `getOrBuildSnapshot` 与 `GetNodeCompiledConfigRaw` 未调用 `ensureSubRouteRules`，导致界面看得到、Agent 实际运行的 `config.json` 没有该规则。 | UI 预览、Snapshot 编译、Raw 预览各自拼装配置，缺少单一共享编译管道（后在 `2a613eb` 收敛为共享链路）。 |
| **前端双数据源与缓存失效遗漏** | 1. `11-19` 上线多节点时 `useNodes.ts` (15s) 与 `useActiveNode.ts` (5s) 各维护一份节点列表轮询不同步（`2a613eb` 合并）；<br>2. `SaveRawConfig`/`RollbackSnapshot` 漏清远端缓存（`459c8ab` P1-6）；`SaveOutboundByNode`/`DeleteOutboundByNode` 漏清跨节点中转缓存（`cc5b214`）。 | 新增状态/配置路径时未建立“写入口 → 统一缓存失效清单”机制。 |

### 类别 2：快步堆功能后的“集中审计止血”与 UX 推倒重来

2026-11-19 至 2026-11-29 仅 10 天内，多节点架构经历了**四轮大震荡**：

1. **Day 1（11-19）集中上线 + 同日大审计三连收口**：
   - 先一口气提交 `e3bf065`（M1, +5,354 行）、`e76747f`（M2）、`b64734b`（M3）、`5c9f559`（全局切换器+配置日志, +3,932/-256 行）、`b77f0de`（同步徽章+GeoData, +2,910/-241 行）。
   - 当日立即触发全面审查 [11-19-audit-today-stability-cleanup](file:///d:/code/Workspace/xray-panel/.trellis/tasks/archive/2026-11/11-19-audit-today-stability-cleanup/prd.md)，一次性检出 **2 个 P0、8 个 P1、4 个 P2** 及大量重复代码（[02-stability-risks.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/archive/2026-11/11-19-audit-today-stability-cleanup/research/02-stability-risks.md)、[03-redundancy-and-consolidation.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/archive/2026-11/11-19-audit-today-stability-cleanup/research/03-redundancy-and-consolidation.md)），随后耗费 M1/M2/M3（`459c8ab`、`6e0ed5c`、`2a613eb`，合计变更 >1.1 万行）专门止血和去重。
2. **Day 9（11-28）安全与运维审计**：
   - `11-28-security-hardening-and-ops-audit`（`5fb60f8`、`5200eca`）一次性补救 JWT 无吊销版本号、TOTP 可重放、`admin123` 硬编码默认密码、弱 JWT fallback、`/api/agent/*` 无独立限流直击 SQLite、`config.json` 权限过宽、CORS 与安装脚本无 SHA-256 校验等 7 项高危债。
3. **Day 10（11-29）UX 推倒重来（推翻 11-19 导航设计）**：
   - `11-19` 在 `5c9f559` 引入的**顶栏全局节点切换器（`activeNodeId`）**与分散在 5 个页面间的远端运维视图，导致“Dashboard/Users/Settings/重启核心无视 `activeNodeId` 却让用户误以为在操作远端节点”“`InboundsView` 默认 `showAllNodes=false` 隐藏其他节点入站”“切换远端节点后审计日志入口蒸发”“删节点无依赖明细”。
   - 仅 10 天后，`11-29-multi-node-ux-audit` (`4a5872e`) 与 `11-29-multi-node-ux-m2-workbench` (`1a948e1`, +5,081/-2,827 行) 将其推翻重构：移除顶栏全局切换器、将侧边栏从 11 个收束为 6 个、引入统一 `/nodes/:id` 工作台（含 Master `#0`）。
   - 同日 `11-29-remote-routing-and-quick-relay` (`cc5b214`) 又修复“新装 0 入站远端节点路由因 `rules: null` 导致前端 `rules.push` 崩溃”及单向中转限制。

### 类别 3：外部依赖（Xray-core / Clash / 系统环境）隐形契约摩擦

许多 Bug 并非 Go/TS 逻辑错误，而是对外部系统隐性行为“想当然假设”所致：

1. **Xray-core 内部机制假设错误**：
   - **REALITY 假兜底与目标探测**：早期硬编码/互推伪装目标并假装补全（`091707d`、`3d7b496`、`baa52bc`、`d970b2d`），直到引入真机 `xray -test` 验证（`0bea056`、`11-01-verify-xray-real-binary-acceptance`）和原生 H2 探测（`da753ca`）才稳定。
   - **断流行为与日志风暴**：`AlterInbound(RemoveUserOperation)` 只拦截新握手不杀存量连接，导致超额/停用用户连接排空期间每 5s 被 `TrafficSyncJob` 重复 `RemoveUser` 并在 `traffic_sync.go:343` 刷屏 `WARN`——`10-24` (`7da74f1`) 修过一次失效入站容错，直到 `11-28` (`f310956`) 才通过导出 `service.IsXrayIgnorableRemoveError` 和短接 `!inbound.Enabled` 彻底根治。
   - **Schema 位置变更**：`freedom` 的 `domainStrategy` 放在 `settings` 或 `outbound.targetStrategy` 都会触发 Xray 26.x 迁移告警，实际无告警位置是 `streamSettings.sockopt.domainStrategy`（`11-09` `a3663ec` 刚做策略枚举对齐，`11-28` `f310956` 又不得不迁移字段层级）。
   - **`xray -test` 文件后缀与属主权限**：临时配置不带 `.json` 扩展名导致 Xray 拒绝识别格式，`0600` 属主配置导致以 `nobody` 运行的 `xray.service` 启动失败（`f7d7d06`、`5fb60f8`）。
2. **Clash / Mihomo 订阅兼容盲区**：
   - Xray 26.11.9 下 Clash/Mihomo 拉取 REALITY 节点全量超时，根因是缺少 `reality-opts.support-x25519mlkem768: true`，且虚拟信息节点被混入 `AUTO` 测速组（`11-20-fix-clash-sub-timeout`, `7c2e9fe`）。
3. **跨平台与 Linux 发行版工具链差异**：
   - Windows 宿主机编辑 `deploy/install.sh` 注入 CRLF 导致 Linux 部署失败（`f523540`）；
   - Debian/Ubuntu 默认 `mawk 1.3.4` 不支持 `{64}` 正则区间量词导致 SHA-256 校验脚本静默匹配失败（`5200eca`）。

### 类别 4：前后端与跨层契约漂移（含默认值、可空性与 Mock 脱节）

| 漂移点 | 表现与证据 |
|---|---|
| **`null` 切片 vs `[]` 空数组** | `RoutingConfig.Rules` 在 Go 零值为 `nil` 序列化为 `"rules": null`（`internal/domain/outbound.go:34`），前端 `RoutingView.vue` 直接调用 `.push()` 导致 0 入站远端节点无法添加任何规则（`cc5b214`）。 |
| **两端默认值长期不一致** | ① VLESS 空 `flow`：后端默认 `'xtls-rprx-vision'`，前端 `getNodeFlow` 默认 `'none'`（`fba12a4`）；<br>② 节点离线心跳窗口：后端已改为 `180s`（`b0330a6`），前端 `NodesView.vue` 文案仍写 `90s`，`cmd/agent` `--interval` 仍残留 `20s`（`459c8ab` P1-8 & P2-2）；<br>③ 远端直连入站未填 `ExternalPort (0)`：被 `sub_service.go` 覆写为 Master `public_port (443)` 而非入站自身 `Port`（`459c8ab` P1-4）；<br>④ 出站默认 `xhttp + vlessFlow='xtls-rprx-vision'` 一打开就误报 Mux 互斥告警（`cc5b214`）。 |
| **Mock 滞后与 API 路径兼容债** | ① `web/src/mock/index.ts` 在多节点上线时完全缺失 `/admin/nodes` 处理器（`2a613eb` 才补全），之后每次改 `/dependencies`、`realityPublicKey`、`rules:[]` 都必须手工双写追赶；<br>② 历史 SDLC 文档 `docs/archive/sdlc/reality-domain-monitor/spec.md:82-83` 写了 `/api/v1/inbounds/reality-status`，而项目统一前缀是 `/api/*`，导致 `internal/delivery/http/router.go:169-172` 至今同时挂载 `/inbounds/reality-status` 与 `/v1/inbounds/reality-status` 两套路由。 |

### 类别 5：并发竞态、同步阻塞越过 HTTP 超时与存储生命周期缺失

1. **同步等待撞穿 `http.Server.WriteTimeout` (60s) 与并发覆写**：
   - `internal/delivery/http/server.go:44-45` 硬编码 `WriteTimeout: 60s`。但 `RequestNodeLogs`（等待 25s < 心跳 60s，且超时 `defer` 删除了待拉取请求，形成永远拉不到日志的死循环 -> P0-2）和 `pendingGeoReqs`（等待 75s > 60s 且同步阻塞 `SyncOnce` 导致节点误判离线 -> P1-1）都在 `11-19` 被检出，最终在 `6e0ed5c` 重构为异步 `NodeCommand`（`202 Accepted` + 轮询）。
2. **共享状态与跨组件并发竞态**：
   - `da753ca`（`11-13` M1）一次性清零 gRPC 连接重建、Supervisor 状态、节点转换中的多处并发竞态；
   - `98355e5`（`10-09`）与 `e2f7251`（`11-13`）两次治理前端标签页切入后台后的轮询空转与重入/定时器泄漏。
3. **只写不删的持久化表与未限流同步入口**：
   - `NodeTrafficBatch` 每分钟写入一条却没有任何生产代码调用 `PruneBatchesBefore`，`DeleteNode` 也未级联删子表（`459c8ab`/`6e0ed5c` P1-7）；
   - `/api/agent/*` 心跳初期未做限流且每次校验全库查 SQLite，在 `5fb60f8` 才补齐 `120-M` 限流与内存 token 快照缓存（同时 `ListNodes` 直到 `5200eca` 才补齐 `singleflight` 与拆分 `structuralHashes`）。

### 类别 6：文档/Spec 与源码脱节及工作区规范污染

- **历史 SDLC 工件 vs 现网代码**：`docs/archive/sdlc/` 在 `2026-09-20~21` 创建并立即于 `2026-09-30` (`f253b8f`) 整体封存停用，其中 `backend-dataflow-perf/spec.md:87-89` 所写 `/api/v1/dashboard`、`/api/v1/users/speeds`、`/api/v1/logs` 在当前 `router.go:140-200` 中均为 `/api/...`；`reality-domain-monitor/spec.md` 与 `subroute-user-isolation/spec.md` 也因多节点演进、Routing 单一事实源重构（`593344c` 废除隐式 Layer 3）与默认 SubRoute 清理（`adc3600`）而大幅失真。
- **活文档同样快速过期**：`.trellis/spec/backend/index.md:36` 仍标注“当前 `v2.6.5`”，而 `main.go` 与 `CHANGELOG.md` 已推进至 `v2.9.0`；`docs/ARCHITECTURE_AND_LOGIC.md` 从 `v2.0.0` 重写为 `v2.6.0-beta.1` 后又在新功能演进中迅速落后。
- **当前未提交工作区反映的工程痛点**：
  - `git status` 显示未入库残留任务目录 `.trellis/tasks/11-19-m4-invite-code-onboarding/` 与 `.trellis/tasks/11-19-multi-node-direct-agent/`（因 `11-19` M4 延后，父任务与 M4 stub 长期滞留在 active 目录）；
  - `.agent/hooks/trellis_agy_hook.py`（`+483` 行改造）、`.trellis/workflow.md`（109 行改写）、`AGENTS.md` 等 14 个文件存在大量跨平台/Antigravity 工具链适配改动；且历史上多次出现 `.trellis/.template-hashes.json` 被 `__pycache__/*.pyc` 字节码污染（已在 `11-19-audit-today-stability-cleanup/prd.md` AC #4 明文列为防污染禁令）。

---

## 三、事后看“过度设计或本可避免的弯路”

1. **过度接口拆分（为了 ISP 而 ISP 的单实现接口）**：
   - `2026-09-20` `arch-domain-decoupling`（`08cda5f`、`6cacd1d`）引入调用方最小接口理念后，在 `11-19` 多节点实现（`e3bf065`）中被机械套用成将同一个 `*GORMNodeRepository` 拆成 **4 个接口**（`NodeRepository`、`NodeTrafficBatchRepository`、`NodeQuotaRepository`、`NodeConfigRepository`），把单一 `*xray.XrayCompiler` 拆成 `RemoteNodeCompiler` + `RemoteNodeFullCompiler`，迫使服务层在运行时做 `type assertion` 探测接口（`config_service.go:1581`）。随后在 `11-19-m3`（`2a613eb`）又不得不合并回单一 `domain.NodeRepository` 与统一编译接口。
   - **关联隐患**：`main.go:131-135` 使用链式 `.WithNodeCacheInvalidator(nodeSvc)` ↔ `nodeSvc.WithLocalOutboundsProvider(configSvc.ListOutbounds)` 的双向可选回调注入，以及 `UserService` 允许 `xrayManager == nil`，直接导致 `agent_e2e_test.go` 漏传 `xrayManager` 掩盖了 P0-1（直到 `459c8ab` 才发现远端入站会打挂本机 gRPC）。
2. **引入即闲置的抽象与短命 UI 入口**：
   - **空置 `pinia`**：`web/src/main.ts` 长期注册 `createPinia()` 却全仓零 `defineStore`（见 `trellis mem` 多次会话记录与 `frontend/index.md`），直到 `11-13`（`e2f7251`）才清理卸载。
   - **3 份逐字节一致的 Portal HTML**：`deploy/cloudflare-pages/portal.html`、`deploy/cloudflare-pages/portal/index.html`、`deploy/standalone-portal.html` 在每次改版时人工同步三份（`d23b104`），直到 `2a613eb` 才单源化。
   - **短命的全局节点切换器与拓扑一键发布**：`11-19` 在 `5c9f559` 急于上线顶栏 `activeNodeId` 切换器与 `QuickPublishWizardModal`，未先厘清“全局资源 vs 单节点资源”作用域边界，导致 `QuickPublish` 忽略 `activeNodeId`（`459c8ab` 直接砍掉）及整个顶栏切换器在 10 天后被 `1a948e1` 推翻替换为 `/nodes/:id` 工作台。
   - **“先拆旧巨石、又长新巨石”的循环**：`09-29` 刚拆解完 1935 行的 `UsersView` 与 1222 行的 `OutboundsView`，后续演进又让 `node_service.go`（2,547 行）、`LogsView.vue`（1,922 行）、`InboundFormDrawer.vue`（1,782 行）、`NodeWorkbenchView.vue`（1,509 行）重新膨胀。
3. **重型/重复的文档与工作流税**：
   - `docs/sdlc/`（`intent.md` + `spec.md` + `plan.md` + `ARCHIVE.md`）每任务 3-4 份大文档在 10 天内即因维护成本过高而封存；
   - `.trellis/spec/backend/quality-guidelines.md` 采用“每次修 Bug 就往末尾追加一段 `## Scenario` / `## N.`”的模式，膨胀至 **660 行**，信息密度急剧稀释；
   - 测试桩分散复制：81 个 `mock*` 结构体散落在 `internal/**/_test.go` 各文件（`03-redundancy-and-consolidation.md:44`），与 `agent_e2e_test.go`（1,807 行）等大测试文件共同推高重构摩擦；
   - 每次微调前端即提交 `web/dist` 散列资产（38/120 次提交），污染 `git log --stat` 与 diff 审阅视野。

---

## 四、本可提前规避的工程措施（可落地防线）

### 1. 应由代码结构、类型与自动化测试守住（不要靠文档嘴上约束）

| 历史痛点 | 下次如何用结构/类型/测试物理防呆 |
|---|---|
| **远端 `NodeID != 0` 误调本机 gRPC / 漏传依赖** | ① `domain.Inbound.IsLocal()` 作为唯一门禁，在 `xray.Manager` 入口硬拦截非本机入站；<br>② Service 构造函数不再把关键协作者藏在可忽略的 `.With...` 链或允许 `nil` 静默跳过，核心 E2E 测试必须注入真实或非空 stub 的 `xray.Manager`。 |
| **JSON `rules: null` 等切片可空崩溃** | 在序列化边界或 Domain 归一化构造函数（如 `NormalizeRoutingConfig`）保证所有切片字段初始化为非 `nil` 空切片 `make([]T, 0)`，并加一条 JSON 契约单测断言输出 `"rules":[]` 而非 `null`。 |
| **Xray 编译后配置 / Schema / 流控被内核静默改写或报错** | 把 `xray run -test -c <tmp.json>` 变成所有典型协议组合（VLESS+Vision/None 混部、SS2022、Freedom sockopt、空入站远端路由、静态中转凭据）的自动化回归测试，不依赖人工经验记忆。 |
| **DB ↔ 磁盘 `config.json` ↔ 运行态三态漂移** | 固定一条核心集成回归测试：**Create/Update/Delete -> Compile -> WriteFile -> SyncFromFile(重启) -> RecompileAndApply** 全链路跑真 SQLite + 临时目录，验证 `SettingsJSON`/`StreamSettings`（含 Reality `pbk`/`fp`）及 `none` flow 零丢失、已删用户零复活。 |
| **多处重复逻辑漂移（Portal HTML / 计费公式 / GeoData / 编译管道）** | ① 共用算法下沉到纯标准库包（`domain`、`internal/pkg/geodata`），`cmd/agent` 直接引用而非复制；<br>② 静态副本（Portal HTML）只留单一源文件由脚本/构建分发；<br>③ 远端 Snapshot 编译与 Preview 共用同一纯函数管道。 |
| **长阻塞 HTTP 超时 & 写接口缓存脏读** | 约定所有跨节点/外部 I/O 动作（耗时 > 5s）默认走 `NodeCommand` 异步 `202` 通道，不再新增阻塞等待的 `pending*Map`；所有影响远端编译输出的写操作统一经过单一 `invalidateRemoteSnapshots()` 入口。 |

### 2. 应沉淀进精简 `.trellis/spec/` 的硬契约（源码中不易直接看出的隐形坑洞）

仅保留“读单处源码看不出来、踩过会致命”的外部契约与架构不变量（并采用**原地合并更新、禁止 `## Scenario` 追加日志**）：

1. **Xray-core 外部内核隐形行为（必须保留）**：
   - `inbounds[].settings.flow` 若保留顶层值，Xray 加载 JSON 时会将其回填给省略 `flow` 的客户端（导致 `none` 用户失效）；
   - `freedom` 出站策略必须落在 `streamSettings.sockopt.domainStrategy`，避免 `settings.domainStrategy` / `targetStrategy` 在 Xray 26.x 产生警告；
   - `AlterInbound(RemoveUserOperation)` 不中断已建立连接，停用用户排空期会持续上报流量并触发 `"not found"`，需忽略该类移除错误；
   - `xray run -test` 强依赖 `.json` 扩展名，且 `config.json` 权限需兼容非 root 服务用户（`0640 root:<xray-group>` / `0600`）。
2. **启动顺序与跨层权威源边界（必须保留）**：
   - `main.go` 启动 `SyncFromFile` → `RecompileAndApply` 顺序及“绝不用裁剪后的运行态 `config.json` 覆写面板专属 DB 字段”的不变量；
   - 多节点 SSOT：Master `cachedNodeSnapshot`（`FullConfigHash`）是唯一配置权威，Agent 禁止本地 Patch `config.json`，gRPC 热更新必须与 `ConfigManager.Persist` 同步收敛；
   - `http.Server.WriteTimeout = 60s`（`server.go:44-45`）与 Agent 默认心跳 `60s` / 在线窗口 `180s` 约束。
3. **安全与运维环境不变量（必须保留）**：
   - `PANEL_HOST` 默认 `127.0.0.1`、严格同源 CORS、JWT `TokenVersion` 吊销与 TOTP 单调步长防重放、`agent.env` `0600`（严禁 CLI `--token`）；
   - 脚本与订阅外部兼容坑：`install*.sh` 必须 LF 换行、兼容 Debian `mawk 1.3.4`（禁用 `{N}` 正则量词）、Clash Mihomo REALITY 需 `support-x25519mlkem768: true` 且 `AUTO` 组剔除虚拟信息节点。

### 3. 流程与文档防反弹准则

1. **先定作用域与删除闭环，再写代码**：新增跨资源实体（如 `Node`）或导航上下文前，先写清三件套：**作用域边界（Global vs Node-Scoped）**、**级联删除与依赖预检**、**跨节点缓存失效与 Mock 同步清单**。
2. **Spec 实行“合并替换制”而非“追加日记制”**：`backend/quality-guidelines.md` 应拆解/瘦身，新教训合并进对应主题条目，禁止不断累加 `## 12..15` 与 `## Scenario:`。
3. **控制非源码提交噪音**：`web/dist` 仅在阶段/发版前重编提交；提交前检查 `.trellis/.template-hashes.json` 无 `__pycache__/*.pyc` 污染；定期清理已放弃/已并入主线的悬空 `.trellis/tasks/` 目录。

---

## 附：本次审计涉及的 `.trellis/spec/` 路径清单（供 `implement.jsonl` / `check.jsonl` 编排）

- `d:/code/Workspace/xray-panel/.trellis/spec/backend/index.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/backend/directory-structure.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/backend/database-guidelines.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/backend/error-handling.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/backend/logging-guidelines.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/backend/quality-guidelines.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/frontend/index.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/frontend/directory-structure.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/frontend/api-and-dataflow.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/frontend/components-and-routing.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/frontend/quality-guidelines.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/guides/index.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/guides/code-reuse-thinking-guide.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/guides/cross-layer-thinking-guide.md`
- `d:/code/Workspace/xray-panel/.trellis/spec/guides/review-3pass-guide.md`
