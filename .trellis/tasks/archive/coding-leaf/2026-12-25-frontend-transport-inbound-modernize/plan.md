# Plan: 前端传输层规范化、入站清理与更新日志汇总（切片 3B）

## 本片目标与改动（仅 1 个可独立验证的最小闭环）

作为整个 Xray-core `v26.12.22` 兼容改造系列的收官切片，本片接续已归档的切片 3A（后端传输层规范化、XHTTP `extra` 无损透传与入站兼容），完成前端、Demo Mock 与 `CHANGELOG.md` 的最后同步（严格 12 个核心文件）：

- **传输层公共解析、WS `host` 规范化与 `wsHost`/`xhttpHost`/`xhttpExtra` 无损透传**（`web/src/utils/xrayStream.ts`、`web/src/views/outbounds/types.ts`、`web/src/views/outbounds/schema.ts`、`web/src/views/inbounds/types.ts`、`web/src/views/inbounds/schema.ts`）：
  - `xrayStream.ts`：
    - 新增共用纯函数：`extractTransportHost(block)`（`host` trim 非空优先，否则按 `"Host"` > `"host"` > 其余大小写不敏感 `host` 字典序取首个非空 trim 值，1:1 对齐后端 `FirstHeaderHost`）、`extractXhttpExtra(xhttpSettings)`（大小写不敏感查 `extra`，精确 `"extra"` 优先，仅非空 plain object 返回深拷贝，过滤 `null`/`""`/`{}`/非对象防触发后端 3A 报错）、`extractRealityTarget(reality)`（`target` > `dest`，兼容 `string` trim 与 `1..65535` 整数端口）、`resolveShadowsocksMethod(settings, fallback)`（大小写不敏感 `method` > `cipher` > fallback）、`extractInboundClients(settings)` 与 `extractInboundAccounts(settings)`（严格对齐 Xray 优先级：精确小写键优先、大小写不敏感主建非 `null`/`undefined` 即屏蔽 `users`，非数组返回 `[]`）。
    - `applyTransportSettings`：`wsSettings` 改写规范顶层 `host`（移除旧 `headers: { Host }` 及冗余 `headers: undefined` 键），对 `wsHost`/`httpupgradeHost`/`xhttpHost` 统一 `.trim()`（空则省略）；保留 `xhttpExtra` 透传。
  - `outbounds/types.ts` & `outbounds/schema.ts`：
    - `OutboundFormState` 新增 `xhttpExtra?: Record<string, any>` 与 `xhttpExtraProtocol?: string`（切协议自动失效，零额外文件改动）；
    - `populateOutboundForm` 对 `wsHost`/`httpupgradeHost`/`xhttpHost` 统一改用 `extractTransportHost`，并提取 `xhttpExtra = extractXhttpExtra(str.xhttpSettings)` 与 `xhttpExtraProtocol = ob.protocol`；`buildStreamSettingsJSON` 仅在 `streamNetwork === 'xhttp' && xhttpExtraProtocol === protocol` 时深拷贝透传 `xhttpExtra`。
  - `inbounds/types.ts` & `inbounds/schema.ts`：
    - 新增 `wsHost?: string`、`xhttpHost?: string`、`xhttpExtra?: Record<string, any>`、`preserveExistingXhttpExtra?: boolean`（编辑含 `wsSettings.host`/`xhttpSettings.host` 的入站如 `vmess-ws` 不再静默丢 `host`）；
    - `populateInboundForm` 对 `wsHost`/`xhttpHost`/`httpupgradeHost` 统一走 `extractTransportHost`，且仅当原入站满足 `stream.network === 'xhttp' || Boolean(stream.xhttpSettings)` 时置 `preserveExistingXhttpExtra = true` 并提取 `xhttpExtra`；
    - **`sanitizeInboundPayload` 显式深拷贝透传** `wsHost`/`xhttpHost`/`xhttpExtra`/`preserveExistingXhttpExtra`（避免重建 `clean` 时静默归零）；`buildStreamSettingsJSON` 按 `clean.preserveExistingXhttpExtra ? clean.xhttpExtra : (clean.xhttpExtra ?? DEFAULT_INBOUND_XHTTP_EXTRA)` 精准覆盖新建、已有无 `extra`、已有自定义 `extra` 与切网到 `xhttp` 全部 4 场景。
- **REALITY `dest` → `target`、入站 `clients`/`accounts`/`users` 对齐 Xray 优先级双读与 Mock 同步**（`web/src/views/inbounds/schema.ts`、`web/src/views/inbounds/composables/useInboundList.ts`、`web/src/views/inbounds/components/InboundDetailDrawer.vue`、`web/src/views/outbounds/relay.ts`、`web/src/mock/state/seedInfra.ts`、`web/src/mock/handlers/inbounds.ts`）：
  - **REALITY `target`**：`inbounds/schema.ts` 改为写入 `target`（`.trim()`），回填走 `extractRealityTarget`；`useInboundList.ts` 的 `getInboundRealityField` 对 `'target'`/`'dest'` 复用 `extractRealityTarget`；`InboundDetailDrawer.vue` 展示更新为 `回落伪装目标 (Target)` 并读 `'target'`（不动 `fallback.dest`、`destOverride` 与后端 DTO `item.dest`）；`seedInfra.ts` 种子升级为 `target` 与 `wsSettings.host`；`mock/handlers/inbounds.ts` 兼读 `inb.streamSettingsJson || inb.streamSettings` 并内联提取 `target || dest`（兼容数字端口与 trim，**不导入 `xrayStream.ts` 防止把 `toast` 拉进 `mock-demo`**）。
  - **入站凭据双读 + 协议守卫**：`inbounds/schema.ts`、`useInboundList.ts`、`InboundDetailDrawer.vue`、`outbounds/relay.ts` 统一复用 `extractInboundClients`/`extractInboundAccounts`，并在 `inbounds/schema.ts` 与 `useInboundList.ts` 补齐 `['vless', 'vmess', 'trojan', 'shadowsocks'].includes(inb.protocol)` 动态协议守卫（防 `socks`/`http` 的 `users` 污染 `selectedUserEmails`）；保存仍续写 `clients`/`accounts` 保护未升级远端 Agent。
- **清理 5 项废弃入站字段、`dokodemo-door` 规范化与 SS 废弃算法徽标**（`web/src/views/inbounds/types.ts`、`web/src/views/inbounds/schema.ts`、`web/src/views/inbounds/components/InboundProtocolFields.vue`、`web/src/views/inbounds/components/InboundDetailDrawer.vue`、`web/src/views/inbounds/composables/useInboundList.ts`）：
  - 移除 `inbounds/types.ts`、`inbounds/schema.ts`、`InboundProtocolFields.vue` 中已在 `v26.9.9+` 废除的 5 个字段及 UI 控件：`http.timeout`（`httpTimeout`）、`dokodemo-door.timeout`（`dokoTimeout`）、`shadowsocks.ivCheck`（`ssIvCheck`）、`vmess.default.alterId`（`vmessAlterId`）、`vmess.disableInsecureEncryption`（`vmessDisableInsecure`）。
  - `dokodemo-door`：将 `inbounds/schema.ts` 读取收进 `else if (inb.protocol === 'dokodemo-door')` 分支，按 Xray 源码语义大小写不敏感双读（trimmed `address > rewriteAddress`、非零 `port > rewritePort`、trimmed `network > allowedNetwork`），保存改写规范键 `rewriteAddress`/`rewritePort`/`allowedNetwork`；同步更新 `InboundProtocolFields.vue` 标签括号为 `(rewriteAddress)`/`(rewritePort)`/`(allowedNetwork)` 与 `InboundDetailDrawer.vue` 双读展示；顺手在 `useInboundList.ts` `isUdp` 判定兼容 `dokodemo-door` 的 `network`/`allowedNetwork`。
  - SS 废弃算法识别补齐 `cipher` 别名：`inbounds/schema.ts` 与 `InboundDetailDrawer.vue` 统一复用 `resolveShadowsocksMethod` + `isDeprecatedShadowsocksMethod`，让 `{"cipher":"none"}` / `{"Method":"NONE"}` 同样触发详情警示徽标与编辑拦截。
- **更新日志总览收口**（`CHANGELOG.md`）：
  - 在 `## Unreleased (2026-12)` 中完整汇总切片 1A/1B、2A（去 SS/VMess `none` 与 gRPC `CipherType_NONE`、1:1 公网明文出站校验）、2B（Mux 迁至 `vless`/`vmess` `settings.multiplex`、旧顶层 `mux` 废弃警告与混跑行为说明）及 3A/3B（WS `host`、REALITY `target`、XHTTP `extra` 无损透传、入站 `clients`/`accounts`/`users` 兼容、清理 5 项废弃入站字段、`dokodemo-door` 规范键要求 `>= v26.9.9` 及暂保留 `blackhole` 混跑安全说明）。

- **留待后续切片**：
  - 无（本片完成即收官整个 Xray `v26.12.22` 兼容改造计划；`blackhole` 迁 `freedom + firewall` 按约定暂缓至全集群均升至 `>= v26.12.22` 后另启独立任务）。

## 不动区与风险
- **不动区**：本片不修改任何后端 Go 代码、不修改 `web/src/components/xray/TransportConfigFields.vue`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`、`web/src/mock/handlers/users.ts`，不触碰 `blackhole`、Mux 逻辑、`fallback.dest`、`destOverride` 与后端 DTO `item.dest`；`web/src/mock/` 严禁导入 `web/src/utils/xrayStream.ts`（防拉入 `toast` 污染 `mock-demo`）。
- **风险与缓释**：
  - **入站 `wsHost`/`xhttpHost` 透传**：虽不改动 `TransportConfigFields.vue` 增加入站输入框，但通过表单状态无损透传彻底杜绝编辑 `vmess-ws` 等入站时静默抹除 `host`。
  - **`dokodemo-door` 保存写规范键**：已由红队全栈核验后端/前端/Agent/Mock 读方零破坏，依赖既定最低基线 `Xray-core >= v26.9.9`（已在 `CHANGELOG.md` 标明）。

## 验证方式
- 前端与全量门禁：`npm --prefix web run build:demo && npm --prefix web run lint && mise run gate && mise x -- go build . && mise x -- go build ./cmd/agent && XRAY_BIN=<scratch>\xray.exe mise x -- go test -count=1 ./internal/adapter/xray/... && node .trellis/bin/cli.js diff-tests`（确保 `web/dist/` 最终停留在生产构建态，且 8/8 spec `spec check --strict` 全绿）。

## 关键文件与接力
- **关键文件**：
  - `web/src/utils/xrayStream.ts`
  - `web/src/views/inbounds/types.ts`、`web/src/views/inbounds/schema.ts`、`web/src/views/inbounds/components/InboundProtocolFields.vue`、`web/src/views/inbounds/components/InboundDetailDrawer.vue`、`web/src/views/inbounds/composables/useInboundList.ts`
  - `web/src/views/outbounds/types.ts`、`web/src/views/outbounds/schema.ts`、`web/src/views/outbounds/relay.ts`
  - `web/src/mock/state/seedInfra.ts`、`web/src/mock/handlers/inbounds.ts`
  - `CHANGELOG.md`
- **决策与理由**：
  - **经 Gemini Neon (XHigh) 独立红队对抗修正的关键事实**：
    - 移除误占配额的 prose 文件名并正式纳入 `web/src/views/outbounds/types.ts`（修复 `xhttpExtra` `TS2339` 编译失败），加 `xhttpExtraProtocol` 零额外文件守住切协议清理，总计严格 12/12 核心文件；
    - 补齐入站 `wsHost`/`xhttpHost` 表单状态无损透传及 `extractTransportHost`（覆盖 WS/HTTPUpgrade/XHTTP `headers.Host` 回退 + `.trim()`），杜绝编辑 `vmess-ws` 等入站静默丢失 `host`；
    - 补齐 `inbounds/schema.ts` 的 `sanitizeInboundPayload` 显式深拷贝与 `preserveExistingXhttpExtra` 状态机，避免已有无 `extra` 的 XHTTP 入站被强注默认值；
    - 补齐 `resolveShadowsocksMethod`（支持 `cipher` 别名与大小写），修复 `InboundDetailDrawer.vue` 与 `inbounds/schema.ts` 漏标/漏拦 `{"cipher":"none"}`；
    - 补齐 `extractRealityTarget` 数字端口/空白容错、`extractInboundClients`/`Accounts` 动态协议守卫、`dokodemo-door` 分支收口与标签更新、`mock/handlers/inbounds.ts` 不导入 `xrayStream.ts` 保分包隔离。
  - **Swarm 全氦编码编排（全部 `Gemini Helium (XHigh)`，互不重叠文件组）**：
    - `frontend`：独占 11 个 `web/src/` 文件；
    - `ops-docs`：独占 `CHANGELOG.md` 及 `.trellis/spec/frontend/api-and-dataflow.md`（同步签收 `spec ack`）；
    - `verifier`：独立只读 `tlx-verify`，执行 `build:demo`、`lint`、`mise run gate`、`go build`、真机 `Xray v26.12.22` 与 `tlx diff-tests`。
- **下一步**：用户审阅修订后的 `plan.md` 后，执行 `node .trellis/bin/cli.js task start frontend-transport-inbound-modernize` 进入 `building` 态并派发全氦 Swarm 落地收官。
