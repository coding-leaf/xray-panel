# Plan: 代理出站扁平化（切片 1A：双兼容读取与前端扁平写入）

## 本片目标与改动（仅 1 个可独立验证的最小闭环）

为兼容 Xray-core `v26.12.22` 移除代理出站嵌套 `vnext`/`servers` 的破坏性变更，并保证线上 Master 与多台 Agent 在 **`Xray-core >= v26.9.9`**（`X25519MLKEM768` 强制基线，覆盖 `v26.9.9 ~ v26.12.22` 混跑）全区间无缝运行，本片先完成**全链路双兼容读取 + 前端扁平写入**（兼容面板自身升级前的存量 DB/配置/快照，并为切片 1B 开启编译器扁平自愈消除 Master 配置读回断层）。

```mermaid
flowchart LR
  UI["前端出站表单\nschema.ts"] -->|写入扁平 JSON| API["既有出站保存/编译"]
  Legacy["存量 DB / 旧配置\nvnext / servers"] --> Relay["node_relay.go\n双兼容提取"]
  Legacy --> UI
  API --> Relay
  API --> Helper["outboundEndpoint.ts\n零依赖纯提取"]
  Legacy --> Helper
  Helper --> OutFmt["outbounds/formatters.ts"]
  Helper --> Topo["topology 卡片与节点匹配"]
  Helper --> Mock["mock-demo 测速与依赖预检"]
```

- **后端中转 / 依赖 / RTT 双兼容读取**（`internal/service/node_relay.go` + 补充 `internal/service/node_service_test.go`）：
  - 重构 `extractOutboundTargetEndpoints` 的 JSON 解码，避免单结构体反序列化被 `wireguard` 数组 `address` 或异常端口类型整包打挂（按字段容错解析并在畸形 JSON 时记录 `slog.Warn`）；在 `ExtractOutboundProbeTargets` 中显式跳过 `wireguard` 与 Mock 对齐。
  - 6 种代理协议（`vless`/`vmess`/`trojan`/`shadowsocks`/`socks`/`http`）采用**严格互斥双分支**：以**顶层 `address` 非空**作为扁平分支唯一判据（不因旧格式带顶层 `flow` 误判，也不混拼扁平与嵌套字段），扁平分支读取顶层 `address`/`port`/`id`/`flow`/`password`；否则回退解析旧 `vnext`/`servers`（大小写不敏感）。保留 `vless` `flow=="none"` 归为空串与 `normalizeHostForMatch` 归一化。
  - 在 `internal/service/node_service_test.go` 保留既有旧 `vnext`/`servers` 兼容回归测试，补充扁平格式（含顶层 `flow`+旧 `vnext` 共存、畸形字段容错）在依赖预检、静态中转凭据注入与出站 RTT 探测中的单测。
- **前端公共零依赖纯提取工具**（新增 `web/src/utils/outboundEndpoint.ts`）：
  - 零 Vue/UI/toast 依赖，严守 `mock-demo` 独立分包边界；入参同时兼容**已解析对象与 JSON 字符串**（兼顾 Mock 的 `ob.settings` 对象与视图的 `ob.settingsJson` 字符串）。
  - 导出统一契约：`OutboundEndpoint`、`PROXY_OUTBOUND_PROTOCOLS`、`isProxyOutboundProtocol`、`extractPrimaryOutboundEndpoint`（顶层 `address` 非空字符串优先，互斥回退大小写不敏感的 `vnext[0]`/`servers[0]`）与 `extractOutboundEndpoints`（提取扁平或全部嵌套端点）。
- **前端出站表单双兼容读 + 扁平写入 + 未知字段无损保留**（`web/src/views/outbounds/types.ts`、`web/src/views/outbounds/schema.ts`、`web/src/views/outbounds/formatters.ts`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`）：
  - `OutboundFormState` 新增 `rawSettings`、`rawSettingsProtocol`、`vlessEncryption` 与 `legacyMultiEntryWarning`（标识多条目旧配置）。
  - `OutboundProtocolFields.vue`：切换协议时清空 `rawSettings`/`rawSettingsProtocol`/`legacyMultiEntryWarning` 并重置 `vlessEncryption`；移除已从 Xray 扁平 VMess 废除的 `AlterID` 输入项；代理端口输入框补齐 `min="1" max="65535"` 防清空写出 `port: 0`；`socks`/`http` 只填密码留空用户名时给出简明内联提示（防 Xray 静默忽略密码）；检测到多条目旧配置时展示克制风险提示条。
  - `populateOutboundForm`：严格以**顶层 `address` 非空字符串**区分扁平与旧嵌套分支，禁止混拼；嵌套分支仅在顶层 `s.flow` 为非空字符串时覆盖 `u.flow`（避免 `""`/`null` 阴影吞掉 `u.flow`）；已有 VLESS 配置缺省 `flow` 时回填 `'none'`；同步从嵌套层（`vnext[0]`/`users[0]`/`servers[0]`）与顶层合并提取 `encryption` 及 `level`/`email`/`experiments`/`reverse`/`testpre`/`testseed`/`headers` 等非托管扩展键至 `rawSettings`，并**大小写不敏感**剥离全部 `vnext`/`servers`（含 `null` 值）及托管键；若旧配置含多条目 `vnext`/`servers`/`users`（长度 `>1`），标记 `legacyMultiEntryWarning`。
  - `buildSettingsJSON`：6 协议输出 Xray `v26.12.22` 扁平 JSON（`vless` 保留 `vlessEncryption || 'none'`、仅非空写 `flow`；`vmess` 不再写 `alterId`；`trojan` 不写 `flow`；`socks`/`http` 仅在用户名非空时写 `user`/`pass`），合并同协议 `rawSettings` 并**大小写不敏感**防御性删除任何 `vnext`/`servers` 键及清空的可选键。
  - `formatters.ts`：改用 `extractPrimaryOutboundEndpoint`；对 6 种代理协议提取端点失败时统一返回安全占位文案（`未配置端点`），**严禁回退 `JSON.stringify(s)` 或原文**以彻底杜绝明文 UUID/密码泄露。
- **前端拓扑与 Mock 全量同步**（`web/src/views/topology/types.ts`、`web/src/views/topology/components/OutboundNodeCard.vue`、`web/src/views/topology/components/TopologyPoolsView.vue`、`web/src/mock/state/seedInfra.ts`、`web/src/mock/state/nodeHelpers.ts`、`web/src/mock/handlers/nodes.ts`）：
  - 拓扑托管节点匹配与卡片摘要统一复用 `extractPrimaryOutboundEndpoint`；`OutboundNodeCard.vue` 与 `TopologyPoolsView.vue` 同步补齐 `dns` 协议摘要且对 6 种代理协议禁止回退原始 `ob.settingsJson`。
  - `seedInfra.ts` 代理种子改为扁平格式；`nodeHelpers.ts` 与 `nodes.ts` 接入 `outboundEndpoint.ts`（保留 `ob.settings || parseMockNodeJSON(ob.settingsJson)` 与 `SKIP_PROBE_PROTOCOLS` 兼容旧浏览器缓存 Demo 状态）。

- **留待后续切片**：
  - **切片 1B（紧随本片）**：新增 `internal/adapter/xray/outbound_normalize.go` 编译期兼容层（6 协议旧 `vnext`/`servers` 大小写不敏感自动扁平化自愈 + `slog.Warn` 弃用告警 + 多条目告警/保护 + 清理 Trojan `flow`/VMess `alterId`）接入 `internal/adapter/xray/compiler_outbound_routing.go`；升级 `.github/workflows/ci.yml` 与 `.github/workflows/release.yml` 中 `XRAY_VER` 至 `v26.12.22`；更新后端测试夹具并跑真机 `v26.12.22` 回归；在 `CHANGELOG.md` 添加最低 `Xray-core >= v26.9.9` 基线、回滚边界说明与旧嵌套格式废弃警告，并同步更新 `.trellis/spec/`。
  - **切片 2**：清理 `shadowsocks`/`vmess` `none` 选项及 gRPC `CipherType_NONE` 并补充公网未加密 `vless`/`trojan` 出站校验提示；将 Mux 迁移至 `vless`/`vmess` 的 `settings.multiplex`（新键 `maxInnerConns`/`xudpMaxInnerConns`，禁负值、`0` 为关闭、收口 `upsertOutboundItem` 防旧 `ob.Mux` 复活，注：Mux 新格式仅对 `>= v26.12.22` 生效）。
  - **切片 3**：`wsSettings.headers.Host` 迁至 `wsSettings.host`；REALITY 归一化为 `target`；入站读写兼容 `users`/`clients`/`accounts`（含 Agent）；清理 `v26.12.22` 未知入站字段（含入站 `vmess.default.alterId`）；补齐 `XrayXHTTPSettings.Extra` 透传；**暂保留 `blackhole`**（防 `v26.9.9 ~ v26.11.9` 混跑节点忽略 `freedom.firewall` 导致阻断变放行，待全集群升 `>= v26.12.22` 后再通过 `isBlockingOutbound` 迁移）。

## 不动区与风险
- **不动区**：本片不修改 `internal/adapter/xray/compiler_outbound_routing.go` 编译输出、不批量改写 SQLite 存量 `nodes.outbounds_json`、不修改 HTTP API 路径与 DTO、不触碰 `.github/workflows/`、`CHANGELOG.md` 及 Mux/加密/入站逻辑。
- **风险与真实边界**：
  - **最低 Xray-core 版本基线（`>= v26.9.9`）**：只保障 `X25519MLKEM768` 强制基线 `v26.9.9` 及以上（Master 与多 Agent 在 `v26.9.9 ~ v26.12.22` 混跑 100% 兼容）；不兼容 `<= v25.9.11` 老旧内核。
  - **回滚真实边界**：未编辑/未重编译的存量远端节点 DB 不受影响；**凡在 1A 新建或编辑保存过的扁平代理出站（及 1B 编译后的宿主机配置），回滚旧版面板前必须恢复升级前快照/DB 备份**。
  - **Demo 种子行为微调**：`seedInfra.ts` 中 `jp-landing` 原无 `flow` 键，本片后编辑抽屉如实显示为 `none`（符合 Xray 运行态语义）。
  - **遗留小项备注**：`web/src/views/outbounds/relay.ts` 中无 Vision 导入暂留 `vlessFlow: ''` 与 `@deprecated` `vmessAlterId`（待后续切片清理）。

## 验证方式
- 后端单测与竞态：`mise x -- go test -v -run "TestNodeService_|TestNodeHandler_AgentUpgradeAndOutboundRTT" ./internal/service/... ./internal/delivery/http/... && CGO_ENABLED=1 mise x -- go test -race ./internal/service/...`
- 全量门禁与 Demo 构建：`mise run gate && npm --prefix web run build:demo`（核验 Go test/vet、`vue-tsc`、生产构建、Demo 构建、`mock-demo` 分包隔离与 strict spec 全绿）。

## 关键文件与接力
- **关键文件**：
  - `internal/service/node_relay.go`（测试：`internal/service/node_service_test.go`）
  - `web/src/utils/outboundEndpoint.ts`
  - `web/src/views/outbounds/types.ts`、`web/src/views/outbounds/schema.ts`、`web/src/views/outbounds/formatters.ts`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`
  - `web/src/views/topology/types.ts`、`web/src/views/topology/components/OutboundNodeCard.vue`、`web/src/views/topology/components/TopologyPoolsView.vue`
  - `web/src/mock/state/seedInfra.ts`、`web/src/mock/state/nodeHelpers.ts`、`web/src/mock/handlers/nodes.ts`
- **决策与理由**：
  - **最低支持基线收敛至 `Xray-core >= v26.9.9`（放弃 `v25.x` 兼容，切片 3 暂留 `blackhole`）**：用户确认只保障 `X25519MLKEM768` 强制基线之后版本且线上为 Master + 多 Agent 混跑；`v26.9.9 ~ v26.12.22` 原生全支持扁平出站（1A/1B 零版本分支），同时保留 `blackhole` 杜绝 `v26.11.9` 节点忽略 `freedom.firewall` 导致阻断变放行的安全事故。重评前提：全集群确认均升至 `>= v26.12.22` 后再推进 `blackhole` 迁移。
  - **Swarm 并行编排参数（`/swarm 使用氦猫`：`Gemini Helium (XHigh)` + `Claude Opus 5.5 (High)`）**：
    - `backend`（`gemini-helium-xhigh`）：独占 `internal/service/node_relay.go` + `internal/service/node_service_test.go`；
    - `frontend`（`claude-opus-5-5-high`）：独占 `web/src/utils/outboundEndpoint.ts` + `web/src/views/outbounds/{types.ts,schema.ts,formatters.ts,components/OutboundProtocolFields.vue}`；
    - `topo-mock`（`claude-opus-5-5-high`）：独占 `web/src/views/topology/{types.ts,components/OutboundNodeCard.vue,components/TopologyPoolsView.vue}` + `web/src/mock/{state/seedInfra.ts,state/nodeHelpers.ts,handlers/nodes.ts}`，对齐共享契约 `web/src/utils/outboundEndpoint.ts`；
    - `verifier`（`gemini-helium-xhigh`，作者全部 `[done]` 后接入）：独立只读执行 `tlx-verify`、全量 `mise run gate`、`npm --prefix web run build:demo`、`go test -race` 与 `tlx diff-tests`；
    - `monitor`（默认模型）：按 `swarm_monitor` 监控卡顿。
  - **1A → 1B 拆分、兼容层与回滚边界、大小写不敏感剥离 `vnext`/`servers`、`outboundEndpoint.ts` 零依赖隔离**：均经红队对抗核验确认，见上文具体设计。
- **下一步**：执行 `node .trellis/bin/cli.js task start outbound-flat-read-write` 进入 `building` 态，立即拉起 Swarm 团队并行落地本片实现并交由独立只读 `verifier` 验收。
