# Plan: 出站 Mux 迁移至 settings.multiplex（切片 2B）

## 本片目标与改动（仅 1 个可独立验证的最小闭环）

针对 Xray-core `v26.12.22`（PR `#7364` + `#4231`）忽略顶层 `outbound.mux`、将多路复用迁入 `vless`/`vmess` 的 `settings.multiplex`（`maxInnerConns`/`xudpMaxInnerConns` 为非负 `int16`、`maxReuseTimes`/`xudpMaxReuseTimes` 为非负 `int32`、`xudpProxyUDP443` 为精确小写枚举；主池开启时 `xudpMaxInnerConns == 0` 表示 **UDP 共享主池且 UDP 443 仍受 `xudpProxyUDP443` 约束**，仅二者皆 `0` 才彻底关闭）的变更，本片完成前后端 Multiplex 全链路迁移与存量顶层 `outbound.mux` 兼容迁入（严格 12 个核心文件）。

- **后端 Schema、编译期严格校验与无损迁移**（`internal/adapter/xray/schema.go`、`internal/adapter/xray/outbound_normalize.go`、`internal/adapter/xray/compiler_outbound_routing.go` + 测试 `internal/adapter/xray/compiler_test.go`）：
  - `schema.go`：新增严格对齐上游整数位宽的 `XrayMultiplexConfig`（`MaxInnerConns int16`、`XudpMaxInnerConns int16`、`XudpProxyUDP443 string`、`MaxReuseTimes int32`、`XudpMaxReuseTimes int32`）；保留 `XrayMuxConfig` 仅作历史解析兼容（注释标记废弃），编译输出 `XrayOutbound.Mux` 恒为 `nil`。
  - `outbound_normalize.go` & `compiler_outbound_routing.go`：
    - **协议判断前先校验 `ob.Mux`**：任何协议传入非空但语法非法或字段类型错误的 `ob.Mux` 一律返回 `domain.ErrInvalidInput`（守住既有故障契约）。
    - **先判显式键存在性 `hasExplicitMultiplex`（大小写不敏感全键扫描）再做归一化**：
      - 若 `settingsJson` 含任意大小写 `"multiplex"` 键（含 `"multiplex": null` / `{}` / 全 `0`），**完全屏蔽旧 `ob.Mux` 回退**（防显式关闭被旧 `ob.Mux` 复活，对齐上游 `xray_test` 契约）；若出现多个大小写变体且内容冲突或任一变体非法则直接返错。
      - 对 `vless`/`vmess` 显式 `settings.multiplex`：`null` 视为显式关闭并删键；非 object、字段类型错（如字符串/浮点）、负值、超 `int16`（`32767`）/ `int32`（`2147483647`）上界、或 `xudpProxyUDP443` 非精确小写 `""`/`"reject"`/`"allow"`/`"skip"` 一律返回 `domain.ErrInvalidInput`。支持草案旧键 `concurrency`/`xudpConcurrency` 在对应新键缺席时回退迁移（同样校验非负与 `int16` 上界）并打脱敏 `slog.Warn`；若 `maxInnerConns == 0 && xudpMaxInnerConns == 0` 删除全部大小写 `multiplex` 键；否则在原 `map[string]json.RawMessage` 上**保留未知扩展键**，剥离全部大小写变体及旧键（`concurrency`/`xudpConcurrency`/`enabled`）后写回规范 `"multiplex"`（与前端 `rawMultiplex` 对称）。
      - 若 `vless`/`vmess` 无显式 `settings.multiplex` 且 `ob.Mux` 为 `enabled: true`（校验 `concurrency`/`xudpConcurrency` 不超 `int16` 上界且 `xudpProxyUDP443` 为精确小写合法值）：按规则迁入 `settings.multiplex` 并打脱敏 `slog.Warn`：`concurrency < 0 → 0`、`concurrency == 0 → 8`、`concurrency > 0 → concurrency`；`xudpConcurrency < 0 → 0`、`xudpConcurrency == 0 → 0`、`xudpConcurrency > 0 → xudpConcurrency`；当旧配置为 `concurrency >= 0 && xudpConcurrency < 0` 时在告警中附带 `udp_pool_fallback="shared"` 提示（说明 `v26.12.22` 下 UDP 将共享主池）；若迁移后二者皆 `0` 则省略 `settings.multiplex`。若此时 `settingsJson` 为非法 JSON 则返回 `domain.ErrInvalidInput`。
      - **非 `vless`/`vmess` 协议**：剥离已通过校验的旧 `ob.Mux`（`enabled: true` 打脱敏 `slog.Warn`）以及 `settingsJson` 中可能残留的任意大小写 `multiplex` 键（打脱敏 `slog.Warn`），绝不向非支持协议输出 `multiplex`。
      - **VLESS Vision 互斥**：当 `hasVLESSVisionFlow(settingsStr)` 为真时，大小写不敏感删除全部 `multiplex` 键并抑制顶层 `mux`。
- **服务层防旧 `ob.Mux` 幽灵复活与非法 JSON 透传**（`internal/service/config_outbound_dns.go` + 测试 `internal/service/config_service_test.go`）：
  - `upsertOutboundItem` 严格区分 `targetOb.Mux` 为空与非空：
    - `strings.TrimSpace(targetOb.Mux) == ""`：仅当协议为 `vless`/`vmess` 且 `targetOb.SettingsJSON` 不含任意大小写 `"multiplex"` 键（JSON 解析判定，禁裸子串匹配）时继承原 `ob.Mux`；否则置 `""`。
    - `strings.TrimSpace(targetOb.Mux) != ""`：若 JSON 合法且可解码，对非 `vless`/`vmess` 协议清空为 `""`（防远端 SQLite 写入无效旧 `Mux`），对 `vless`/`vmess` 走 `cleanMux`；**若语法非法或字段类型错误则必须原样透传**给编译器返回 `domain.ErrInvalidInput`（保住远端非法 JSON 校验测试）。
- **前端表单、详情与列表全面切至 `settings.multiplex`**（`web/src/views/outbounds/types.ts`、`web/src/views/outbounds/schema.ts`、`web/src/views/outbounds/formatters.ts`、`web/src/views/outbounds/components/OutboundMuxSection.vue`、`web/src/views/outbounds/components/OutboundFormDrawer.vue`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`、`web/src/views/outbounds/components/OutboundDetailDrawer.vue`、`web/src/views/outbounds/components/OutboundTable.vue`）：
  - `types.ts` & `schema.ts`：
    - `'multiplex'` 加入 `PROXY_MANAGED_SETTING_KEYS`，`buildProxySettings` 改为 `{ ...extras, ...out }` 确保托管键始终优先；`OutboundFormState` 新增 `muxMaxReuseTimes`、`muxXudpMaxReuseTimes` 与 `rawMultiplex`（提取时大小写不敏感剥离 5 新键 + `concurrency`/`xudpConcurrency`/`enabled` 共 8 键，协议切出 `vless`/`vmess` 时清空）。
    - 抽出共享 `isMultiplexProtocol(protocol)`（仅 `vless`/`vmess`）与 `isVisionFlowOutbound(form)` 供 `schema.ts` 与 `OutboundFormDrawer.vue` 复用。
    - `parseMuxConfig(ob)` 升级为接收 `{ protocol, settingsJson, mux }`：首行门控 `!isMultiplexProtocol(ob.protocol)` 直接返回 `null`（消除远端 `trojan`/SS 等的幽灵 `MUX` 徽章）；先做大小写不敏感 `hasExplicitMultiplex` 判定（若显式存在则绝不回退 `ob.mux`）；读取存量 `ob.mux` 时 **`xudpConcurrency` 缺省与 `<= 0` 统一映射为 `0`**（与后端 100% 一致，不再回退 `16`）；新旧格式均以 `maxInnerConns > 0 || xudpMaxInnerConns > 0` 作为唯一开启判据（双 `-1` 映射 `(0,0)` 返回 `null` / `muxEnabled = false`）。
    - `buildSettingsJSON` & `sanitizeOutboundPayload`：仅当 `isMultiplexProtocol`、开启、非 Vision 且 `maxInnerConns > 0 || xudpMaxInnerConns > 0` 时合并 `rawMultiplex` 输出 `settings.multiplex`（省略为 `0` 的 `maxReuseTimes`/`xudpMaxReuseTimes`），否则删键；统一发 `mux: "{}"` 清理服务端遗留顶层 `ob.Mux`。
  - `OutboundFormDrawer.vue` & `OutboundProtocolFields.vue`：
    - 仅对 `vless`/`vmess` 展示 `OutboundMuxSection`；切换协议出 `vless`/`vmess` 时清空 `muxEnabled` 与 `rawMultiplex`。
    - 将 Vision 互斥监听改为直接 `watch(isVisionFlow, ...)` 覆盖协议/网络/安全/flow 任意切换；`handleMuxToggle(true)` 与 `clearVisionForMux()` 在当前两池均为 `0` 时自动恢复 `maxInnerConns = 8`；`handleSubmit()` 在开启且非 Vision 时拦阻 `(0, 0)`、非整数及越界值（`0..32767` / `0..2147483647`）防静默变关闭或后端报错。
  - `OutboundMuxSection.vue`：
    - 并发输入设 `min="0" max="32767"`（hint 建议 `1~1024`，不锁死合法高值如 `2048`），复用次数设 `min="0" max="2147483647"`（hint 注明 `0`/留空默认 `1024`，单连接协议上限 `65535`）；
    - 按 Xray 真实语义标注：`maxInnerConns` 为共享主池（`0` = 关闭 TCP 复用），`xudpMaxInnerConns` 为独立 XUDP 池（`0` = 主池开启时 UDP 共享主池），`xudpProxyUDP443` 在任一池开启时始终可见；当 `(0, 0)` 时显示醒目内联警示；当 `streamNetwork === 'xhttp'` 时展示克制 XMUX 重叠提示。
  - `formatters.ts`、`OutboundDetailDrawer.vue`、`OutboundTable.vue`：
    - `parseMuxSummary(ob)` 升级为接收出站对象并遵循真实语义渲染：`maxInnerConns === 0` 展示 `TCP 关闭`，`maxInnerConns > 0 && xudpMaxInnerConns === 0` 展示 **`XUDP 共享主池 (0)`**（严禁误写为“XUDP 已关闭”）。
    - `OutboundDetailDrawer.vue` 收敛 7 次重复解析为单个 `computed`，补充展示 `maxReuseTimes`/`xudpMaxReuseTimes`（`0` 展示 `1024 (默认)`），并将遗留 `outbound.mux` 原文块标注为“遗留顶层 mux（Xray v26.12+ 已忽略，重新保存后自动清理）”。

- **留待后续切片**：
  - **切片 3**：`wsSettings.headers.Host` → `wsSettings.host`、REALITY 归一化 `target`、入站读写兼容 `users`/`clients`/`accounts`（含 Agent）、清理 `v26.12.22` 未知入站字段（含入站 `vmess.default.alterId`）、补齐 `XrayXHTTPSettings.Extra` 透传、顺带处理 `node_converter.go` 旧 SS 导出与 `InboundDetailDrawer.vue` 废弃展示、统一更新 `CHANGELOG.md`；暂保留 `blackhole` 保 `v26.9.9 ~ v26.11.9` 混跑安全。

## 不动区与风险
- **不动区**：本片不修改 `web/src/api/types.ts`、`web/src/mock/`、`web/src/views/topology/`、`web/src/views/OutboundsView.vue`、`web/src/views/outbounds/relay.ts`、`CHANGELOG.md`、`internal/domain/outbound.go` 与数据库 Schema，不改动入站配置与加密校验逻辑。
- **风险与缓释**：
  - **混跑内核边界（`v26.9.9 ~ v26.11.9` vs `v26.12.22`）**：已核实上游源码，旧内核 `v26.9.9 ~ v26.11.9`（无论是否启用 `XRAY_JSON_STRICT=true`）均会静默忽略未知的 `settings.multiplex`（不会报错崩溃，仅退化为非 Mux），升至 `>= v26.12.22` 后即自动生效。
  - **Master 迁入后老 API 边界**：Master 写回 `config.json` 清空顶层 `mux` 后，老 API 若全量覆盖不含 `multiplex` 的 `SettingsJSON` 且传 `Mux: ""` 不会反向补回 `multiplex`（符合 `SettingsJSON` 替换语义）。
  - **既有单测等价演进（3 处必改 + 远端补测）**：
    - `TestXrayCompiler_OutboundMuxAndSchemaAlignment`：完整保留 `trojan-out` 的 `SendThrough`/`TargetStrategy`/`Sockopt`/`TCPSettings` 全部断言并新增断言其 `Mux == nil` 且无 `settings.multiplex`，另增 `vless`/`vmess` Multiplex 断言（杜绝 `tlx diff-tests` 覆盖弱化）；
    - `TestXrayCompiler_MuxVisionMutualExclusivity`：改为断言顶层 `Mux == nil` + 非 Vision 存在 `settings.multiplex` + 显式 `settings.multiplex`/`"Multiplex"` 遇 Vision 剥离；
    - `TestConfigService_OutboundMuxAndSchemaAlignment_RoundTrip`：适配 Master 迁入 `settings.multiplex` 后顶层 `Mux == ""` 的断言，并补充远端节点 `SaveOutboundByNode`（`nodeID > 0`）防幽灵复活、协议切换清理、非支持协议丢弃与非法 JSON 拒收测试。

## 验证方式
- 真机 `v26.12.22` 验证：`XRAY_BIN=<scratch>\xray.exe mise x -- go test -v -count=1 ./internal/adapter/xray/... ./internal/service/...`（实测 `vless`/`vmess` 的 `settings.multiplex` 通过 `v26.12.22` `xray run -test` 且无顶层 `mux` 输出）。
- 全量门禁与前端校验：`npm --prefix web run build:demo && npm --prefix web run lint && mise run gate && mise x -- go build . && mise x -- go build ./cmd/agent && CGO_ENABLED=1 mise x -- go test -race ./internal/adapter/xray/... ./internal/service/... && node .trellis/bin/cli.js diff-tests`

## 关键文件与接力
- **关键文件**：
  - `internal/adapter/xray/schema.go`、`internal/adapter/xray/outbound_normalize.go`、`internal/adapter/xray/compiler_outbound_routing.go`（测试：`internal/adapter/xray/compiler_test.go`）
  - `internal/service/config_outbound_dns.go`（测试：`internal/service/config_service_test.go`）
  - `web/src/views/outbounds/types.ts`、`web/src/views/outbounds/schema.ts`、`web/src/views/outbounds/formatters.ts`、`web/src/views/outbounds/components/OutboundMuxSection.vue`、`web/src/views/outbounds/components/OutboundFormDrawer.vue`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`、`web/src/views/outbounds/components/OutboundDetailDrawer.vue`、`web/src/views/outbounds/components/OutboundTable.vue`
- **决策与理由**：
  - **经 Gemini Neon (XHigh) 独立红队对抗修正的关键事实**：
    - 修正 `xudpMaxInnerConns == 0` 语义：实证 `v26.12.22` `proxy/vless/multiplex/client.go` 中主池开启时 `xudpMaxInnerConns == 0` 表示 **UDP 共享主池且默认阻断 UDP 443**，UI 严禁误标为“XUDP 已关闭”；
    - 严格按 `int16`/`int32` 位宽与精确小写 `xudpProxyUDP443` 校验，全键扫描大小写 `multiplex` 变体并在后端保留未知扩展键与前端 `rawMultiplex` 对称；
    - 显式 `settings.multiplex`（含 `null`/`{}`/全 `0`）存在即屏蔽旧 `ob.Mux` 回退；前后端旧 `ob.mux` 缺省 `xudpConcurrency` 统一归 `0` 消除 `16` vs `0` 分裂；
    - `upsertOutboundItem` 仅清空语法合法的非支持协议 `ob.Mux`，非法 JSON 原样透传给编译器防破坏既有远端校验测试；
    - 补全开关 `(0,0)` 防静默关闭、非 `vless`/`vmess` 幽灵 `MUX` 徽章清除、`watch(isVisionFlow)` 联动、`max="32767"` 不锁死高值配置及详情抽屉单 `computed` 展示新字段。
  - **Swarm 全氦编码编排（全部 `Gemini Helium (XHigh)`，互不重叠文件组）**：
    - `backend`：独占 4 个 Go 源码文件及 2 个 `*_test.go`；
    - `frontend`：独占 8 个 `web/src/views/outbounds/**` 文件；
    - `ops-docs`：同步更新并 `spec ack` `.trellis/spec/backend/xray-and-protocol.md` 与 `.trellis/spec/frontend/api-and-dataflow.md`；
    - `verifier`：独立只读 `tlx-verify`，实跑真机 `Xray v26.12.22`、`build:demo`、`lint`、`mise run gate`、`go build`、`-race` 与 `tlx diff-tests`。
- **下一步**：用户确认修订后的 `plan.md` 后，执行 `node .trellis/bin/cli.js task start outbound-multiplex-migration` 进入 `building` 态并派发全氦 Swarm 施工。
