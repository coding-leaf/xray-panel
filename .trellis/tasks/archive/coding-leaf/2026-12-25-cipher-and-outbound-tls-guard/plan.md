# Plan: 清理已移除明文加密与公网未加密出站校验（切片 2A）

## 本片目标与改动（仅 1 个可独立验证的最小闭环）

针对 Xray-core `v26.7.11+`（覆盖 `>= v26.9.9` 至 `v26.12.22` 全区间）移除 Shadowsocks `none`/`plain`、VMess `none`/`zero` 与禁止公网未加密 `vless`/`trojan` 出站的破坏性变更，本片完成前后端加密选项收口、gRPC 停发/拒收已删除枚举 `CipherType_NONE` 及与 Xray 1:1 对齐的公网未加密出站校验（严格控制在 12 个核心文件，全区间 `v26.9.9 ~ v26.12.22` 零副作用）。

- **gRPC 阻断已删除枚举 `CipherType_NONE = 9` 与统一 SS 校验 helper**（`internal/xrayrpc/protocol_adapter.go`、`internal/xrayrpc/grpc_client.go` + 测试 `internal/xrayrpc/grpc_client_test.go`）：
  - 在 `protocol_adapter.go` 抽出共享辅助 `IsDeprecatedShadowsocksMethod(method)` 与 `ValidateShadowsocksSettingsMethod(settingsJSON)`：**遍历 JSON 顶层所有大小写不敏感的 `method`/`cipher` 键**（防 `"Method":"none"` 或 `{"method":"aes-128-gcm","Method":"none"}` 重复键绕过），任一值 `trim+lower` 命中 `"none"`/`"plain"` 即返回明确校验错误。
  - `ShadowsocksAdapter.BuildAccount` 与 `Shadowsocks2022Adapter.BuildAccount` 均接入上述校验，彻底阻断发射已删除的 `proto.CipherType_NONE = 9` 及绕过 `ss2022` 分支。
  - `grpc_client.go` 的 `cipherTypeToMethod` 移除 `CipherType_NONE` 映射，并在 `DecodeAccountMessage` 中当 `CipherType` 为 `CipherType_NONE` 或未识别枚举时**直接返回明确错误**（防止返回 `Method: ""` 被下游 `user_sync` 静默伪装成 `"aes-128-gcm"` 漏检漂移）。
- **编译器明文校验、VMess 归一化与公网未加密告警**（`internal/adapter/xray/compiler.go`、`internal/adapter/xray/compiler_inbound.go`、`internal/adapter/xray/outbound_normalize.go`、`internal/adapter/xray/compiler_outbound_routing.go` + 测试 `internal/adapter/xray/compiler_test.go`）：
  - **Shadowsocks `none`/`plain` 全链路拦截**：`compiler_inbound.go`、`compiler.go`（`BuildRemoteNodeUsers`）及 `compiler_outbound_routing.go`（在 `normalizeProxyOutboundSettings` 之后检查，确保旧 `servers[0].method` 已展开）统一复用全键大小写不敏感校验，命中即返回 `domain.ErrInvalidInput` 并提示具体 `<tag>` 供用户更换或删除。
  - **VMess 出站 `security: "none"` / `"zero"` 全分支归一化**：在 `outbound_normalize.go` 扁平与嵌套两分支汇聚之后，遍历最终 map 中所有大小写不敏感的 `security` 键（含重复键如 `{"security":"aes-128-gcm","Security":"zero"}`），任一命中 `"none"`/`"zero"` 即清理异大小写键、统一写回 `"security": "auto"` 并打脱敏 `slog.Warn`（仅含 `outbound_tag`/`protocol`/旧值，严禁 IP/UUID/密码）。
  - **公网未加密 `vless`/`trojan` 出站编译期告警（1:1 对齐 Xray `v26.12.22`）**：新增 `isPrivateOrLocalOutboundHost`（复刻 Xray 上游地址解析、 `requiresTransportSecurity` 与 `privateDomainMatcher`：剥一对外部 `[` `]`、去首尾空白、使用 `net.ParseIP` 拒 zone ID、解包 `::ffff:` 仅放行 `IsPrivate || IsLoopback || IsLinkLocalUnicast`、不误放 CGNAT `100.64.0.0/10` / `0.0.0.0` / `::`；域名分支仅 `TrimSuffix(".")` 一次，标签边界匹配 `lan`/`localdomain`/`example`/`invalid`/`localhost`/`test`/`local`/`home.arpa`/`internal` 及精确单标签正则 `^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`；空串/非法地址按公网处理）。当 `streamSettings.security` 经 `trim+lower` 非 `tls`/`reality`（且 VLESS 无自定义非 `none` `encryption`）并指向公网目标时，输出脱敏 `slog.Warn`（权威硬拒绝留给真实 `xray run -test`）。
- **前端加密选项收口、入/出站对称提交拦截与 1:1 地址判定**（`web/src/utils/outboundEndpoint.ts`、`web/src/views/inbounds/components/InboundProtocolFields.vue`、`web/src/views/inbounds/components/InboundFormDrawer.vue`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`、`web/src/views/outbounds/components/OutboundFormDrawer.vue`、`web/src/views/outbounds/relay.ts`）：
  - `outboundEndpoint.ts`：新增零依赖纯函数 `isPrivateOrLocalHost(host)`，完整实现 IPv4/IPv6（含 `::` 缩写、全展开与 `::ffff:` 解包）及与后端完全一致的 9 私有域 + 单标签正则判定；顺带提供纯函数 `isDeprecatedShadowsocksMethod` / `isDeprecatedVmessSecurity` 供入/出站共用。
  - `InboundProtocolFields.vue` 与 `OutboundProtocolFields.vue`：移除 SS `none` 与 VMess `none` 常规下拉项；若存量配置命中废弃值（`trim+lower` 匹配 `none`/`plain`/`zero`），条件渲染动态绑定原值的遗留 `<option :value="modelValue.ssMethod">` / `:value="modelValue.vmessSecurity"`（防 `"NONE"`/`"Plain"`/`"ZERO"` 导致 `<Select>` 渲染空白）+ 克制内联警示；`OutboundProtocolFields.vue` 同时对公网未加密 `vless`/`trojan` 出站展示简明内联警示（明确引导“请启用 TLS / REALITY，或在原生 JSON 中配置 VLESS encryption”）。
  - `InboundFormDrawer.vue` 与 `OutboundFormDrawer.vue`：对称补齐提交前拦截——入站阻断仍选 SS `none`/`plain` 的提交；出站阻断仍选 SS/VMess 废弃加密算法以及公网未加密 `vless`/`trojan` 出站的提交（尊重非 `none` 自定义 `vlessEncryption` 与私有/回环目标）。
  - `relay.ts`：导入 SS 入站时兼容读取 `settings.method ?? settings.cipher` 并以 `trim+lower` 清洗 `none`/`plain` 为 `2022-blake3-aes-128-gcm`。

- **留待后续切片**：
  - **切片 2B（紧随本片）**：Mux 迁入 `vless`/`vmess` `settings.multiplex`（`maxInnerConns`/`xudpMaxInnerConns`/`maxReuseTimes`/`xudpMaxReuseTimes`，仅 `>= v26.12.22` 生效；修 `-1` 硬报错与 `0` 语义反转、将 `'multiplex'` 纳入 `PROXY_MANAGED_SETTING_KEYS`、收口 `upsertOutboundItem` 防旧 `ob.Mux` 复活、Vision 互斥清除 `settings.multiplex`、限制表单仅 `vless`/`vmess` 开放并补 XHTTP XMUX 提示）。
  - **切片 3**：`wsSettings.headers.Host` → `wsSettings.host`、REALITY 归一化 `target`、入站读写兼容 `users`/`clients`/`accounts`（含 Agent）、清理 `v26.12.22` 未知入站字段（含入站 `vmess.default.alterId`）、补齐 `XrayXHTTPSettings.Extra` 透传、顺带处理 `node_converter.go` 导出旧 SS `none`/`plain` 及 `InboundDetailDrawer.vue` 废弃展示；暂保留 `blackhole` 保 `v26.9.9 ~ v26.11.9` 混跑安全。

## 不动区与风险
- **不动区**：严禁手改 `internal/xrayrpc/proto/*.pb.go` 与 `.proto`；不改动 `internal/protocol/vmess.go` 传输层 TLS `security`、不误删 `internal/sub/exporter.go` 订阅格式 `"plain"`；不触碰 `OutboundRelayImportCard.vue`、`inbounds/schema.ts`、`Mux`/`settings.multiplex`、入站 `users`、WS/REALITY/XHTTP 与 `blackhole`。
- **风险与缓释**：
  - **存量库遗留 SS `none`/`plain` 阻塞编译**：因全量重编译涵盖全部入/出站，报错信息明确指出 `<tag>` 引导管理员更换或删除（与 Xray `v26.7.11+` 硬拒绝一致）。
  - **误切协议清空自定义 `vlessEncryption`**：前端尚未为 `vlessEncryption` 提供输入框（留待后续按需补齐），本片在警告文案中明确提示“启用 TLS/REALITY 或在原生 JSON 配置 `encryption`”。
  - **一键导入未加密 `vless`/`trojan` 入站**：`OutboundRelayImportCard.vue` 导入后，表单内联警示与提交拦截会立即在保存前提示补齐 TLS/REALITY（留待下片按需微调导入 Toast）。

## 验证方式
- 后端单测与真机 `v26.12.22` 验证：`XRAY_BIN=<scratch>\xray.exe mise x -- go test -v -count=1 ./internal/xrayrpc/... ./internal/adapter/xray/... && CGO_ENABLED=1 mise x -- go test -race ./internal/xrayrpc/... ./internal/adapter/xray/...`
- 全量门禁与前端校验：`npm --prefix web run build:demo && npm --prefix web run lint && mise run gate && mise x -- go build . && mise x -- go build ./cmd/agent && node .trellis/bin/cli.js diff-tests`

## 关键文件与接力
- **关键文件**：
  - `internal/xrayrpc/protocol_adapter.go`、`internal/xrayrpc/grpc_client.go`（测试：`internal/xrayrpc/grpc_client_test.go`）
  - `internal/adapter/xray/compiler.go`、`internal/adapter/xray/compiler_inbound.go`、`internal/adapter/xray/outbound_normalize.go`、`internal/adapter/xray/compiler_outbound_routing.go`（测试：`internal/adapter/xray/compiler_test.go`）
  - `web/src/utils/outboundEndpoint.ts`、`web/src/views/inbounds/components/InboundProtocolFields.vue`、`web/src/views/inbounds/components/InboundFormDrawer.vue`、`web/src/views/outbounds/components/OutboundProtocolFields.vue`、`web/src/views/outbounds/components/OutboundFormDrawer.vue`、`web/src/views/outbounds/relay.ts`
- **决策与理由**：
  - **全键大小写不敏感校验 + `DecodeAccountMessage` 遇 `CipherType_NONE`/未知直接报错**：经红队独立审查发现 `ResolveShadowsocksMethod` 与 `lookupExactOrFold` 可被 `{"Method":"none"}` / 重复键绕过、`Shadowsocks2022Adapter` 与 `compiler.go` `BuildRemoteNodeUsers` 漏校验，且 `cipherTypeToMethod` 返回 `""` 会被 `user_sync` 伪装为 `"aes-128-gcm"`；全部收口于既有文件不扩作用域。
  - **1:1 复刻 Xray `v26.12.22` `requiresTransportSecurity` 与 `privateDomainMatcher`**：避免误放 CGNAT `100.64.0.0/10` / `0.0.0.0` / `fe80::1%eth0` / `"127.0.0.1."` / 数字开头无点名，同时避免误杀裸 `home.arpa` 与 `::ffff:127.0.0.1` / 全展开 IPv6。
  - **补入 `InboundFormDrawer.vue` 对称拦截 + 遗留 `<option :value="modelValue.*">` 动态绑定**：经红队指出原计划漏了入站提交拦截且大小写变体会导致 `<Select>` 渲染空白；补齐后刚好严守 12 核心文件闸门。
  - **不手改 `internal/xrayrpc/proto/*.pb.go`**：本地无 `protoc`，仅在 Go 适配层彻底阻断 `CipherType_NONE = 9`。
  - **Swarm 全氦编排（全部 `Gemini Helium (XHigh)`，互不重叠文件组）**：
    - `backend`：独占 6 个 Go 源码文件及对应 `*_test.go`；
    - `frontend`：独占 6 个 `web/src/` 文件；
    - `verifier`：独立只读 `tlx-verify`，实跑真机 `Xray v26.12.22`、`build:demo`、`lint`、`mise run gate`、`go build`、`-race` 与 `tlx diff-tests`。
- **下一步**：用户确认修订后的 `plan.md` 后，执行 `node .trellis/bin/cli.js task start cipher-and-outbound-tls-guard` 进入 `building` 态并派发全氦 Swarm 施工。
