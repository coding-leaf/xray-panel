# `.trellis/spec/` 瘦身与更新审计报告

> 审计基准：当前仓库真实源码（`main.go`, `cmd/agent/main.go`, `go.mod`, `mise.toml`, `internal/**`, `web/**`, `.github/workflows/**`）。  
> 核心原则：**源码是唯一权威来源；Spec 只保留源码难以直接看出的“当初决策、隐形坑洞、外部/跨层契约、不可违反的红线”**。

---

## 0. 已发现的 `.trellis/spec/` 全量路径清单（共 15 个文件 / 2,130 行）

- `.trellis/spec/backend/index.md`
- `.trellis/spec/backend/directory-structure.md`
- `.trellis/spec/backend/database-guidelines.md`
- `.trellis/spec/backend/error-handling.md`
- `.trellis/spec/backend/logging-guidelines.md`
- `.trellis/spec/backend/quality-guidelines.md`
- `.trellis/spec/frontend/index.md`
- `.trellis/spec/frontend/directory-structure.md`
- `.trellis/spec/frontend/api-and-dataflow.md`
- `.trellis/spec/frontend/components-and-routing.md`
- `.trellis/spec/frontend/quality-guidelines.md`
- `.trellis/spec/guides/index.md`
- `.trellis/spec/guides/code-reuse-thinking-guide.md`
- `.trellis/spec/guides/cross-layer-thinking-guide.md`
- `.trellis/spec/guides/review-3pass-guide.md`

---

## 1. 逐文件行数与核心内容统计

| 目录 | 文件 | 行数 | 当前核心内容 | 冗余/失真度评估 |
|---|---|---:|---|---|
| `backend/` | `index.md` | 57 | `internal/` 目录树、版本号同步事实源（写死 `v2.6.5`）、子文档索引 | **中**：目录树缺新模块、版本号严重过期 |
| `backend/` | `directory-structure.md` | 40 | 5 层职责边界、`cmd/agent` 依赖隔离红线、文件命名与 KISS | **低**：简练且有价值，可与 `backend/index.md` 合并 |
| `backend/` | `database-guidelines.md` | 55 | SQLite WAL + 单写连接池、初始管理员密码、流量保护/CAS/批量同步/裁剪与级联删除 | **中**：行号全部漂移，且缺 `Delete` vs `DeleteCascade` 区分 |
| `backend/` | `error-handling.md` | 85 | `%w` 包装、HTTP 错误格式、10 条三态一致性/Saga 规则、HTTP 错误契约边界 | **中**：第 79 行截断残缺、成功/错误体与现状不完全一致、行号过期 |
| `backend/` | `logging-guidelines.md` | 147 | `slog` 初始化、`FromContext` 统计（过时）、日志等级/示例盘点、Xray 日志零分配扫描、敏感信息处理 | **高**：大量源码行号与调用次数盘点（约 50 处 vs 实测 160 处）、编号错乱（`4 -> 6 -> 6 -> 7`） |
| `backend/` | `quality-guidelines.md` | 660 | 通用并发/KISS/安全原则 + 11 个历史 Scenario 契约大杂烩（含大量签名、Good/Base/Bad Cases、Tests Required、代码示例） | **极高**：体量膨胀成“发版变更日志归档”，大量测试名/函数签名/代码示例可直接从代码读取 |
| `frontend/` | `index.md` | 45 | 技术栈、零全局 Store 规范、索引表、`go:embed` 与 Portal 自毁说明 | **低**：精简，但内容与 `directory-structure.md` / `quality-guidelines.md` 有重叠 |
| `frontend/` | `directory-structure.md` | 54 | `web/src/` 目录树（含矛盾的 `createPinia`）、3 类状态存放、命名约定 | **高**：直接矛盾（写了 `createPinia`）、引用已拆分视图的幽灵行号 |
| `frontend/` | `api-and-dataflow.md` | 99 | `api/index.ts` 逐行复述、类型化接口、mock 触发、2FA 续签、Inbound/Outbound 清洗契约 | **中**：前半段逐行复述 `api/index.ts` 与过期行号；后半段协议清洗契约有价值 |
| `frontend/` | `components-and-routing.md` | 100 | SFC 约定、UI 分层、Design Tokens、拓扑画布、上下文导航、6 入口工作台重构记录 | **高**：后半段（55-100 行）近似 Changelog 复述组件交互细节，行号过期 |
| `frontend/` | `quality-guidelines.md` | 111 | npm 脚本全表、`modern-web-guidance`、tsconfig 字段复述、无测试现状（有误）、响应式/文案规范 | **中**：包含过期依赖列表（含 `pinia`）、自相矛盾的“唯一自动化保障” |
| `guides/` | `index.md` | 97 | 通用思考触发器、AI 交叉审查误报清单、Pre-Modification grep 习惯 | **中**：通用说教，非项目特定 |
| `guides/` | `code-reuse-thinking-guide.md` | 223 | 通用 DRY 原则 + **147-223 行全篇是 Trellis CLI 自身源码模板（Python `cli_adapter.py`、`src/templates/trellis/index.ts`）** | **极高（污染严重）**：约 35% 为他仓模板残留，其余为常识 |
| `guides/` | `cross-layer-thinking-guide.md` | 327 | 通用跨层清单 + **126-288 行全文重复粘贴两次且全为 Trellis CLI 自身模板（`docs-site`、`giget`、`@mindfoldhq/trellis`、`ThreadChannelEvent`）** | **极高（污染严重）**：约 65% 为重复的外部仓残留模板 |
| `guides/` | `review-3pass-guide.md` | 30 | `trellis-check` 3-Pass 审查门禁 | **低**：简明，但与 `AGENTS.md` / `.trellis/workflow.md` 门禁高度重合 |

---

## 2. 与源码重复 / 可直接从代码看出的冗余内容（建议删减或合并）

1. **Trellis CLI 上游模板污染与整块重复（必须立即清理）**：
   - `.trellis/spec/guides/code-reuse-thinking-guide.md:147-223`：整段 `Gotcha: Python if/elif/else Exhaustive Check`、`Gotcha: Asymmetric Mechanisms Producing Same Output`、`Template File Registration (Trellis-specific)` 均来自 `@mindfoldhq/trellis` CLI 自身仓库（引用不存在的 `cli_adapter.py`、`src/templates/trellis/index.ts`、`packages/cli/src/templates/trellis/scripts/`）。
   - `.trellis/spec/guides/cross-layer-thinking-guide.md:126-288` 与 `302-327`：不仅全篇引用 Trellis 自身源码（`src/templates/*/commands/trellis/`、`docs-site/`、`giget`、`ThreadChannelEvent`），**且 126-220 行与 223-288 行在同一个文件内一模一样重复了两遍**。
   - **建议**：直接删除上述污染段落；其余通用 DRY/跨层清单在 `guides/` 中可大幅浓缩甚至合并为单个 40-60 行指南。

2. **被当作“发版编年史”堆叠的 Scenario 模板（`backend/quality-guidelines.md:91-660`）**：
   - `quality-guidelines.md` 从 91 行到 660 行（占全文件 **86%**）用 7 段式模板（`Scope/Trigger`、`Signatures`、`Contracts`、`Validation & Error Matrix`、`Good/Base/Bad Cases`、`Tests Required`、`Wrong vs Correct`）平铺了 6 个历史需求快照。
   - 其中 `Signatures`、`Tests Required`（具体测试函数名）、`Good/Base/Bad Cases` 均已固化在对应源码和 `*_test.go` 中；`Wrong vs Correct` 大量只是局部 Go 语法展示（例如 `net.JoinHostPort`、awk 写法）。
   - **建议**：剥离代码签名清单、测试用例枚举和教学示例，每条只保留 **2-5 行不可从单处代码读出的跨层不变量/外部约束**（如 Xray `Build()` 自动回填顶层 `flow`、`26+` 移除 `outbound.proxySettings`、Debian `mawk` 不支持 `{64}` 量词、非 root `xray.service` 必须 `0640 root:<gid>`）。

3. **逐行“翻译源码”和易失效的精确行号锚点**：
   - `backend/logging-guidelines.md:10-147`：逐条罗列 `logger.Init` 内部实现、盘点 `slog.Info/Warn/Error` 数量与具体示例消息、列出 18 个 `file:line` 锚点。只要改一行代码，这些行号和数量统计就全部失效。
   - `frontend/api-and-dataflow.md:21-35`：逐行复述 `web/src/api/index.ts` 的 60 行实现。
   - `frontend/quality-guidelines.md:18-32, 43-56`：整张表照抄 `web/package.json` 的 `scripts`、照抄 `web/tsconfig.json` 的 4 个 boolean 编译选项。
   - `frontend/components-and-routing.md:45-100`：大段文字复述 `NodesView`/`NodeWorkbenchView`/`useTopologyGraph` 的 UI 布局与文案（如卡片行高、按钮文字、路由重定向表），这属于代码结构本身，极易与后续 UI 迭代脱节。
   - `backend/index.md:11-30` & `frontend/directory-structure.md:9-21`：ASCII 目录树每次加包/拆目录都会过时，只需保留“职责边界”，不必手绘完整文件树。

4. **多处重复声明的基础常识与门禁**：
   - “禁止硬编码真实 IP/密钥/Token”、“必须加锁与 `go test -race ./...`”、“禁止单实现 interface/KISS”、“禁止静默吞错”在 `AGENTS.md`、`backend/directory-structure.md`、`backend/error-handling.md`、`backend/quality-guidelines.md`、`frontend/quality-guidelines.md`、`guides/review-3pass-guide.md` 中重复出现了 4~6 次。

---

## 3. 已过时或与当前源码直接矛盾的描述（附源码证据）

### A. 后端 Spec 矛盾清单

1. **版本号完全过期且漏掉 `cmd/agent/main.go`**：
   - **Spec 宣称**（`backend/index.md:36,42`）：`当前 v2.6.5`、`如 2.6.1`，且只列了四处同步位置（`README.md` + `CHANGELOG.md`、`main.go`、`web/package.json` + `package-lock.json`）。
   - **源码事实**：当前发布线为 **`v2.9.0`**（`README.md:4`、`CHANGELOG.md:7`、`main.go:32`、`web/package.json:3`），且 **`cmd/agent/main.go:22`** 同样定义了 `var Version = "v2.9.0"` 并由 `.github/workflows/release.yml:196` 通过 `-X 'main.Version=${TAG_VERSION}'` 注入。

2. **后端目录树遗漏多个核心目录**：
   - **Spec 宣称**（`backend/index.md:11-30`）：`internal/` 下未列出 `internal/agent/`、`internal/pkg/crypto/`、`internal/pkg/fileperm/`、`internal/pkg/geodata/`，也未包含 `cmd/agent/`（尽管 `directory-structure.md:29` 补充了）。
   - **源码事实**：上述目录均真实存在且承担核心职责（`cmd/agent/main.go`、`internal/agent/*`、`internal/pkg/{crypto,fileperm,geodata}/`）。

3. **日志统计与 `FromContext` 引用严重失真**：
   - **Spec 宣称**（`backend/logging-guidelines.md:25,30`）：`约 50 处直接调用 slog.Info/Warn/Error`；`logger.FromContext(ctx) 仅 5 处生产调用`。且编号断层为 `1 -> 2 -> 3 -> 4 -> 6 -> 6 -> 7`。
   - **源码事实**：当前全仓（`internal/` + `main.go` + `cmd/`）共有 **160 处** `slog.(Debug|Info|Warn|Error)` 调用；`logger.FromContext` 有 **7 处**生产调用（`alert_service.go:84,211,289,393`、`telegram/notifier.go:134`、`reality_monitor_service.go:195`、`xray/config_parser.go:91`）。另有 `slog.WarnContext` / `slog.InfoContext`（如 `sub_service.go:130`、`user_service.go:597`）绕过 `logger.FromContext` 直接调用标准库。

4. **HTTP 响应契约表述残缺且与多个 Handler 矛盾**：
   - **Spec 宣称**（`backend/error-handling.md:29-33,78-84`）：第 79 行句子开头被截断（`封装，也没有 code 常量表。`）；称“成功且无数据返回时使用 `message` 字段”，且“唯一的 `{code, msg, data}` 信封是 Reality 专用”。
   - **源码事实**：
     - `internal/delivery/http/handler_log.go:97` 返回 `{"success": true}`；
     - `internal/delivery/http/handler_agent.go:100` 返回 `{"status": "ok"}`；
     - `internal/delivery/http/handler_inbound.go:172-175` Reality 错误返回 `{"code": -1, "error": err.Error()}`；
     - `internal/delivery/http/handler_sub.go:28,51` 失败直接返回纯文本 `c.String(400/403, ...)`；
     - `internal/delivery/http/handler_node.go:176-179` 返回 `{"message": "node deleted", "deletedInboundTags": ...}`。

5. **大量精确行号锚点已全面漂移**：
   - `database-guidelines.md:10-21` 引用的 `sqlite_db.go:27-51` 实际在 **`sqlite_db.go:100-128`**；`inbound_repo.go:25` 现已改为动态省略 `sub_exposed`（`inbound_repo.go:25-29`）。
   - `error-handling.md:20,28,33,35,83` 引用的 `sqlite_db.go:32`（实际 `:105`）、`handler_auth.go:38,41`（实际 `:47,40`）、`handler_inbound.go:43,101,114-158`（实际 `:58,124,137-184`）全部错位。
   - `logging-guidelines.md:57,62,106,130,141-147` 引用的 `main.go:52,95,97`（实际 `:54,99,101`）、`config.go:39-40`（实际 `:64-65`）、`server.go:85`（实际 `:102`）、`setting_service.go:55,61`（实际 `:77,90`）、`notifier.go:40,79,97`（实际 `:62,116,134`）全部错位。

6. **“静默吞错”红线 vs `setting_service.go` / `user_service.go` 现实不一致**：
   - **Spec 宣称**（`error-handling.md:10`）：严禁用 `_ = ...` 忽略可能失败的数据库操作。
   - **源码事实**：`internal/service/setting_service.go:100` 存在 `_ = s.settingRepo.Set(ctx, k, strVal)`；`internal/adapter/repository/audit_log_repo.go:28` 存在 `_ = r.Prune(ctx, 3000)`；`internal/adapter/telegram/bot.go:290` 等也存在 `_ = bot.Send(...)`。

7. **节点删除方法命名混淆**：
   - `database-guidelines.md:55` 描述 `GORMNodeRepository.DeleteCascade`，而 `quality-guidelines.md:354` 描述 `GORMNodeRepository.Delete`。两者并存（`node_repo.go:128,149`），分别服务于 `DELETE /admin/nodes/:id` 默认模式（先校验无入站否则 `409`）与 `?action=cascade` 级联模式。

### B. 前端 Spec 矛盾清单

1. **Pinia 幽灵残留（同一目录内的直接矛盾）**：
   - `frontend/index.md:19` 与 `frontend/directory-structure.md:30` 明确声明“已卸载空置的 `pinia`、没有 Pinia store”。
   - **矛盾点 1**：`frontend/directory-structure.md:18` 仍写着 `main.ts # createApp + createPinia 注册`（源码 `web/src/main.ts:1-11` 仅挂载 `router`，无任何 `Pinia`）。
   - **矛盾点 2**：`frontend/quality-guidelines.md:110` 仍写着 `(当前核心依赖仅 vue、vue-router、pinia、axios、lucide-vue-next、qrcode.vue)`（`web/package.json:18-24` 无 `pinia`）。

2. **目录结构与 API 导出描述过期**：
   - `frontend/directory-structure.md:11-16` 遗漏 `composables/useActiveNode.ts`、`views/logs/`、`views/nodes/`、`views/NodeWorkbenchView.vue`、`components/ui/Modal.vue` 及 `Table*.vue`；`api/` 仅写 `index.ts + reality.ts`（实际还有 `api/users.ts`、`api/nodes.ts`，`web/src/api/index.ts:57-59` 三者均 re-export，与 `api-and-dataflow.md:34` 不符）。

3. **引用已拆分文件的幽灵行号**：
   - `frontend/directory-structure.md:33,44` 引用 `InboundsView.vue:925-995` 与 `:916-923`，但该文件拆分后全长仅 **374 行**。
   - `frontend/components-and-routing.md:40` 引用 `UsersView.vue:909`（拆分后全长仅 **224 行**，实际 `QrcodeVue` 在 `web/src/views/users/components/UserShareModal.vue:278`）与 `SettingsView.vue:380`（实际在 `SettingsView.vue:884`）。
   - `frontend/components-and-routing.md:39` 引用 `App.vue:304-320,47-51`（实际 `item.icon` 在 `:56,166,333`，`ToastContainer` 在 `:3,366`）。
   - `frontend/directory-structure.md:37-38` 引用 `router/index.ts:39-42`（实际 `:65-77`）、`LoginView.vue:235-236`（实际 `:256-257`）、`App.vue:342,443-444`（实际 `:379,419,584,596,614-615`）。
   - `frontend/api-and-dataflow.md:41` 引用 `DashboardView.vue:278`（实际 `:530`）。

4. **自动化检查/测试陈述自相矛盾**：
   - `frontend/quality-guidelines.md:64` 写“唯一自动化保障是 `typecheck` 与 `build`”，与同文件 `:12-16` 的 `format:check`（Prettier）、`lint`（ESLint 9）以及 `backend/quality-guidelines.md:403` 引用的 `deploy/gateway.test.js` 矛盾；且 `components-and-routing.md:10` 还明确依赖 ESLint 规则强制 `<template> -> <script> -> <style>` 与 `button[type]`。

5. **桌面/移动双套列表规则与现状有例外**：
   - `frontend/components-and-routing.md:18` 指出高行数视图用 `window.matchMedia` 单套挂载，实际仅 `LogsView.vue` 和 `AuditLogsPanel.vue` 使用了 `matchMedia`（`NodesView.vue:132`、`RoutingView.vue:156`、`InboundTable.vue:5`、`OutboundTable.vue:71`、`UserTable.vue:206` 仍为 CSS `hidden sm:block` 双套 DOM）。

---

## 4. 源码中隐蔽的坑洞、历史妥协与外部/跨层契约（Spec 缺失或未写清）

### 1. VLESS 16-bit `routeId` 编码进 UUID 第 3 组（核心跨层黑魔法，Spec 完全未记录）
- **源码证据**：`internal/pkg/crypto/reality.go:70-81`（`ApplyVlessRouteToUUID`）、`internal/domain/inbound.go:23,53`、`internal/adapter/xray/schema.go:217`。
- **隐蔽契约**：单入站多出口（`SubRoute`）并不是靠修改订阅参数实现的，而是**在服务端导出订阅时将 16 位 `routeId`（`1..65535`）以 `%04x` 覆写进用户 UUID 的第 3 段（`parts[2]`）**！Xray-core 侧的认证仅匹配标准客户端（或路由层读取 VLESS 协议头 `vlessRoute` 字段分流）。如果不了解这一编码契约，修改 UUID 生成/校验或订阅转换逻辑极易破坏多出口分流。

### 2. `TrafficSyncJob` 每日清理 `traffic_logs` 挂在 `syncOnce` 末尾导致纯控制面模式永不裁剪
- **源码证据**：`internal/delivery/cron/traffic_sync.go:118, 165-175, 334, 360-375`。
- **隐蔽坑洞**：`quality-guidelines.md:369` 专门警告不要把 `PruneBatchesBefore` 挂在 `xrayManager == nil` 会早退的 `syncOnce` 末尾，但源码中 **`pruneOldTrafficLogsIfNeeded`（保留 180 天 `traffic_logs`）目前仍然位于 `syncOnce:334`**！当 Master 不运行本地 Xray（`QueryTrafficStats` 报错早退或 `xrayManager == nil`）只托管远端节点时，`node_traffic_batches` 会正常清理，而 `traffic_logs` 将无限增长。

### 3. `GetRealClientIP` 信任代理开关未接通启动配置 + 空 `RemoteAddr` 放行陷阱 + Portal 伪造 Host 风险
- **源码证据**：`internal/delivery/http/router.go:37`、`internal/delivery/http/middleware/limiter.go:29,75,259-280`、`internal/delivery/http/handler_ticket.go:48-59,91-102`。
- **隐蔽坑洞与历史妥协**：
  - `limiter.go` 虽提供 `SetTrustedProxyCIDRs`，但**全仓生产代码（`main.go`/`router.go`）从未调用过它**，没有对应的 CLI/ENV 配置项；若面板部署在非本机反代（如 Docker 桥接或独立 Nginx/Caddy 节点）后，所有流量将共享反代 IP 的限流桶。
  - `limiter.go:261` 条件为 `if remoteAddr != "" && !isTrustedProxyIP(remoteIP)`，当 `RemoteAddr == ""`（测试或特殊 transport）时会自动信任 `CF-Connecting-IP`/`X-Real-IP`/`X-Forwarded-For`。
  - `handler_ticket.go:49-55,92-98` 生成 Portal 链接时**无条件信任** `X-Forwarded-Proto` 和 `X-Forwarded-Host`（未校验来源是否为可信反代），若直接暴露公网存在 Host Header 投毒风险。

### 4. Telegram Bot HTML 模式未全量转义引发告警静默丢包 + 单实例轮询浅拷贝妥协
- **源码证据**：`internal/adapter/telegram/notifier.go:130-200` vs `internal/adapter/telegram/bot.go:182-186, 510-599`。
- **隐蔽坑洞**：
  - `BotAdapter.SendMessage` 固定使用 `msg.ParseMode = "HTML"`（`notifier.go:131`），但 `SendTrafficAlert` / `SendSystemAlert` / `SendServiceStatusAlert` / `SendCertAlert` 直接用 `fmt.Sprintf` 拼接 `Email`、`Description`、`SubState`、`DomainName` 等字段，**未使用 `html.EscapeString`**（仅 `bot.go` 新增的节点命令使用了 `html.EscapeString`）。一旦用户邮箱或错误信息含 `<`、`>`、`&`，Telegram API 将返回 400 parse error 导致告警丢失。
  - `bot.go:182-186` 之所以构造 `pollBot := *bot` 浅拷贝并替换 `pollBot.Client`，是为了在不重构 `tgbotapi.BotAPI` 的前提下避免长轮询修改 `Client` 时与并发 `SendMessage` 产生数据竞态（`ReloadChan` 容积为 1 的非阻塞信号也依赖此设计）。

### 5. Xray 编译器隐式默认行为与 `remoteAPIPort` 硬编码契约
- **源码证据**：`internal/adapter/xray/compiler.go:80-84, 171-182, 236-249, 349, 407`、`cmd/agent/main.go:72`。
- **隐蔽外部契约**：
  - **远端 API 端口锁定 8080**：`CompileRemoteNodeFull` 硬编码 `const remoteAPIPort = 8080` 注入 `127.0.0.1:8080` `api` 入站（不受 Master `cfg.XrayGRPCAddr` 影响），因此 `cmd/agent` 必须使用默认的 `--xray-grpc 127.0.0.1:8080`，改端口会导致远端流量统计与用户热更新全挂。
  - **自动兜底与静默丢弃**：`compileOutbounds` 缺失时自动补入 `direct`（`freedom`）和 `block`（`blackhole`）；`compileRoutingConfig` 会静默丢弃没有任何匹配条件（`hasMatchCondition == false`）的规则；`newBaseXrayConfig` 固定写入 `/var/log/xray/{access,error}.log`。

### 6. Windows vs Linux 跨平台运行差异（Spec 几乎空白）
- **源码证据**：
  - `internal/adapter/xray/supervisor.go:50-60, 99-104`：非 Linux 环境下 `GetStatus` 返回伪造的 `running (dev-mode)` / `PID: 1`，`Restart`/`Reload` 仅更新 `lastReload` 时间戳而不操作真实进程。
  - `internal/pkg/fileperm/fileperm_other.go:8-10` vs `fileperm_linux.go`：非 Linux 一律返回 `0600` 无 `chown`；Linux 仅在 `geteuid() == 0` 时探测 `xray.service` 属主属组，否则同样降级 `0600`。
  - `internal/service/geodata_service.go:81-87`：Linux 下若 `/usr/local/share/xray` 目录存在则强制优先使用（高于 `filepath.Dir(xrayBinPath)`，除非设置 `xray_geodata_dir`）；Windows 下始终使用 `xray.exe` 同级目录。
  - `internal/agent/metrics_other.go:8-10` & `internal/agent/log_collector.go:35-46`：Agent 在非 Linux 宿主上 `HostMetrics` 静默归零；远端日志采集硬依赖 `journalctl -u xray|xray-agent`，不兼容 Alpine/OpenRC 或非 systemd 环境。
  - `internal/config/config.go:96-132`：Windows 搜索 `xray.exe` / `../xray-core/xray.exe`，Linux 搜索 `/usr/local/bin/xray` 等路径。

### 7. Agent 断点续传与熔断状态跨文件持久化契约
- **源码证据**：`internal/agent/spool.go:15-73, 122-144`、`internal/agent/quota_store.go:16-96`、`internal/agent/protocol.go:16-114`。
- **隐蔽契约**：Agent 的 `spoolDir`（默认 `/var/lib/xray-agent`）下同时维护三份状态文件：`pending_batch.json`（单未确认流量批次，JSON 损坏或 `batchId` 为空时重命名为 `.corrupt` 隔离以防卡死后续心跳）、`quota_state.json`（离线配额与本地 `LocalCircuitBroken` 熔断标记）和 `sync_state.json`（与 `DiskConfigHash` 校验联动防重启重载）。`Spool.Ack` 会比对文件中的 `BatchID`，防止误删新生成批次。

### 8. 前端与 Mock 模式隐藏契约
- **源码证据**：`web/src/router/index.ts:66-68`、`web/src/views/SettingsView.vue:1254,1294,1322`、`web/src/mock/index.ts:10-13`。
- **隐蔽细节**：
  - `mock` 模式在 `router.beforeEach` 会自动向 `localStorage` 注入 `'demo-mock-jwt-token'`，并在 `api/index.ts` 完全拦截 HTTP 请求；修改真实 API 响应结构时若未同步 `web/src/mock/`，会导致 GitHub Pages Demo 演示站崩溃。
  - `UserService.DeleteUser` / `BatchDelete` 的孤儿清理（`tickets`、`traffic_logs`）在 `user_service.go:556, 631-647` 位于主删除成功之后、事务之外，属于 best-effort 清理（失败仅打 `Warn` 日志而不回滚删除）。

---

## 5. `.trellis/spec/` 具体瘦身与重构建议

| 目标文件 | 建议动作 | 具体改法 |
|---|---|---|
| `backend/index.md` + `backend/directory-structure.md` | **合并重写** | 合并为 1 个简练的 `backend/index.md`（≤ 60 行）：去掉冗长目录树，只保留 5 层边界、`cmd/agent` 依赖隔离红线、版本号 5 处同步清单（补齐 `cmd/agent/main.go`，更新至最新释放线，不再手写易过期版本号或改称“以 `main.go` + `README.md` 为准”）。 |
| `backend/database-guidelines.md` | **精简保留** | 删去全部易漂移 `:line` 行号；保留 WAL + `SetMaxOpenConns(1)` 原因、`Omit("up_bytes","down_bytes")`、CAS 抢占、单事务 `BatchSyncTraffic`、裁剪上界及 `Delete` vs `DeleteCascade` 区别。补齐 `traffic_logs` 裁剪当前绑定 `syncOnce` 的已知陷阱。 |
| `backend/error-handling.md` | **精简修复** | 修复第 79 行截断句；按真实源码修正 HTTP 返回体说明（补齐 `/sub` 纯文本、`agent` `{"status":"ok"}`、`logs/clear` 历史例外）；保留第 4 节 10 条三态 Saga 不变量，去掉过时行号。 |
| `backend/logging-guidelines.md` | **大幅瘦身（147→~45 行）** | 删除 `slog` 数量统计、示例行号盘点、初始化逐行复述；仅保留“唯一 `slog` + `os.Stdout`”、“`FromContext` 仅局部串联 `request_id` 现状”、“`xray_log_level` + `log_reader.go` 零分配铁律”、“禁写明文 Secret/Token/Ticket 红线”。 |
| `backend/quality-guidelines.md` | **拆解瘦身（660→~180 行）** | 去掉所有历史 Scenario 的 `Scope/Trigger`、`Signatures`、`Good/Base/Bad`、`Tests Required` 和教学代码块；按主题提炼为高密度的**硬性不变量清单**（并发/锁序 `ConfigService.mu -> NodeService.mu`、协议与 Schema 坑洞如 `proxySettings`/`PreferIPv4`/`freedom.sockopt`、VLESS Flow 编译/同步规则、Agent SSOT 与 `remoteAPIPort=8080`、异步 `NodeCommand`、安装脚本 `mawk`/ELF 校验、`subRoute` UUID 第 3 段编码、Windows/Linux 平台差异、TG HTML 转义陷阱）。 |
| `frontend/index.md` + `frontend/directory-structure.md` | **合并重写** | 合并为 1 个 `frontend/index.md`（≤ 50 行）：彻底删除 `createPinia` 矛盾描述、过时目录树与幽灵行号，只保留“零全局 Store 三类状态存放 + 特性就近组织 + `useActiveNode` 单源 + 相对路径导入”。 |
| `frontend/api-and-dataflow.md` | **精简（99→~55 行）** | 删去 `api/index.ts` 逐行复述和过期行号；保留 401/错误解包契约、`TokenVersion` 无感续签、`mock/` 同步维护要求，以及 Inbound/Outbound 参数清洗与 `sockopt` 非破坏合并契约。 |
| `frontend/components-and-routing.md` | **大幅瘦身（100→~45 行）** | 删去具体 UI 布局、文案描述和过期行号；保留 Vue 3.4 禁 `useId()`、`inheritAttrs: false`、Design Tokens 禁毛玻璃/内联 Hex、6 入口嵌入视图 Props/防冲刷 `?tab=`、定时器清理与单调序号防乱序、`LogsView`/`AuditLogsPanel` `matchMedia` 约定。 |
| `frontend/quality-guidelines.md` | **精简修复（111→~45 行）** | 删去 `pinia` 残留引用、照抄 `package.json` 脚本表与 `tsconfig` 字段说明；修复“唯一保障”自相矛盾；保留 4 条构建/Lint/Format/Typecheck 门禁、无自动化测试现状、文案与安全红线。 |
| `guides/code-reuse-thinking-guide.md` | **删除污染/大瘦身（223→~35 行）** | 彻底删除 147-223 行 Trellis CLI 外部模板；保留与本仓相关的“改前先 grep”与“多处读同一非类型化 JSON 应收敛 decoder”。 |
| `guides/cross-layer-thinking-guide.md` | **删除污染/大瘦身（327→~45 行）** | 彻底删除 126-288 行（重复两遍的 Trellis 模板）及 302-327 行；仅保留“Go ↔ JSON ↔ TS 类型对齐”、“`[]` 严禁序列化为 `null`”、“`mock/` 随 API 同步”等本仓跨层检查点。 |
| `guides/index.md` & `guides/review-3pass-guide.md` | **合并（127→~45 行）** | 将 `guides/index.md` 与 `review-3pass-guide.md` 合并精简，消除与 `AGENTS.md` 重复的通用红线。 |

**预计总体效果**：`.trellis/spec/` 可从 **15 个文件 / 2,130 行** 精简至 **9~10 个文件 / ~550 行左右**（瘦身约 **74%**），且零过期行号、零他仓模板污染、零事实矛盾。
