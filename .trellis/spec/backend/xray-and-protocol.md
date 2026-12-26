---
covers:
  - internal/adapter/xray/**
  - internal/adapter/reality/**
  - internal/protocol/**
  - internal/sub/**
  - internal/service/config_*.go
  - internal/service/user_mutations.go
  - internal/service/sub_service.go
  - internal/service/node_relay.go
  - internal/service/reality_monitor_service.go
  - internal/pkg/crypto/**
watch:
  - internal/adapter/xray/compiler.go
  - internal/xrayrpc/protocol_adapter.go
  - internal/service/config_raw_sync.go
  - internal/sub/clash.go
ignore:
  - "**/*_test.go"
  - internal/adapter/xray/log_*.go
---

# Xray Compiler, Protocols & Subscription Gotchas

## 1. Xray-core 内核与编译器隐形坑洞

- **VLESS 禁输出顶层 `settings.flow`**：Xray-core `VLessInboundConfig.Build()` 会把顶层 `flow` 回填给所有省略 `flow` 的客户端导致 `none` 失效，`VLESSAdapter.DecorateSettings` 必须 `delete(settingsMap, "flow")`；全链路统一优先级：`TCP + (TLS|REALITY)` > `user.Flow`（`"none"`→`""`）> 入站默认（空→`"xtls-rprx-vision"`）。
- **`internal/xrayrpc` 单一协议源**：`adapter/xray` 与 `protocol` 直接复用 `internal/xrayrpc`（`ProtocolAdapter`/`StreamSettingsDTO`/`proto`），禁重复复制。
- **启动反向同步无损（`SyncFromFile`）**：已存 DB 入站且 `rawFlow == ""` 时**严禁**反向覆写 DB 默认 flow；须保留编译期剥离的客户端字段（`fingerprint`、未轮换私钥时的 `realitySettings.{publicKey,fingerprint,spiderX}`）。
- **Xray 26+ 破坏性变更**：`freedom` 出站策略必须写入 `streamSettings.sockopt.domainStrategy` 并删 `settings.domainStrategy`/顶层 `targetStrategy`；**严禁**输出 `outbound.proxySettings`（改 `sockopt.dialerProxy`，否则 Exit 23）与废弃的 `tlsSettings.allowInsecure`；VLESS+Vision（按扁平后 JSON `flow` 判定）时编译期抑制互斥 `mux`；`xray run -test` 临时文件**必须带 `.json` 后缀**；远端 `CompileRemoteNodeFull` 硬编码 `remoteAPIPort = 8080` 且启用 `statsUserOnline: true`。
- **Xray v26.12.22 扁平出站与基线（`>= v26.9.9`）**：6 类代理出站（`vless`/`vmess`/`trojan`/`shadowsocks`/`socks`/`http`）采用顶层 `address`/`port` 扁平格式；编译器在 VLESS `flow` 清洗与 Mux 判定前调用 `normalizeProxyOutboundSettings`，扁平/旧分支严格互斥且均**大小写不敏感剥离全部 `vnext`/`servers`（含 `null`/`[]`，防 `PrintRemovedFeatureError`）**及废弃键（`vmess.alterId`、`trojan.flow`、SS `ivCheck`/`uot`/`UoTVersion`/`ota`、`socks`/`http` `users`），旧配置按 `[0]`/`users[0]` 自愈并输出脱敏 `slog.Warn`（不含凭据/IP，多条目额外告警截断；VLESS 有 `users[0]` 且缺 `encryption` 时补 `"none"`，保留 `http.headers`/扩展键）。`node_relay.go` 与编译层保持双兼容读；最低支持基线 **`Xray-core >= v26.9.9`**（`X25519MLKEM768` 基线，混跑至 `v26.12.22` 安全）。
- **废弃明文加密与公网明文出站门禁**：`xrayrpc` 提供 `IsDeprecatedShadowsocksMethod`/`ValidateShadowsocksSettingsMethod`（token 扫描全量大小写不敏感及重复 `method`/`cipher` 键，硬拒 `none`/`plain`），在 `Shadowsocks(2022)Adapter.BuildAccount`、入站/出站编译及 `BuildRemoteNodeUsers` 统一拦截；gRPC `cipherTypeToMethod` 移除 `CipherType_NONE`，`DecodeAccountMessage` 对 `NONE`/未知加密直接返错。VMess 出站经 `normalizeVmessOutboundSecurity` 将 `none`/`zero`（含重复/大小写变体）归一化为 `"auto"` 并记脱敏 `slog.Warn`。`isPrivateOrLocalOutboundHost` 与 Xray `v26.12.22` 1:1 对齐（排除 CGNAT/`0.0.0.0`/`::`/zone ID/带尾点 IP；放行私网/回环/链路本地、9 个私有域后缀及单标签主机名），`warnIfPublicUnencryptedProxyOutbound` 对公网非 TLS/REALITY 的 `vless`/`trojan` 出站（自定义 VLESS `encryption` 豁免）记脱敏 `slog.Warn`。
- **`settings.multiplex` 迁移与幽灵 `Mux` 阻断**：编译输出 `XrayOutbound.Mux` 恒为 `nil`；`normalizeOutboundMultiplex` 对全协议前置强校验非空 `ob.Mux`（畸形 JSON/错类型返 `domain.ErrInvalidInput`）。仅 `vless`/`vmess` 支持 `XrayMultiplexConfig`（`maxInnerConns`/`xudpMaxInnerConns` 严格 `int16` `0..32767`、`maxReuseTimes`/`xudpMaxReuseTimes` `int32` `0..2147483647`、小写 `xudpProxyUDP443`）；显式 `settings.multiplex`（含 `null`/`{}`/`(0,0)`，全键大小写不敏感扫描）屏蔽旧 `ob.Mux` 回退并保留未知扩展键；无显式 `multiplex` 时旧 `ob.Mux` 迁移（`<0→0`、`concurrency==0→8`、`xudpConcurrency<=0→0` 共享主池并记脱敏 `udp_pool_fallback="shared"`）；Vision 与非 `vless`/`vmess` 剥离全部 `multiplex` 键及合法旧 `ob.Mux`。`upsertOutboundItem` 仅对无显式 `multiplex` 的 `vless`/`vmess` 继承旧 `ob.Mux`，防幽灵复活。
- **传输层、REALITY 与入站兼容（Slice 3A）**：`normalizeStreamSettings`（入/出站共用，不递归处理 `xhttpSettings.extra.downloadSettings`）确定性迁移 WS/HTTPUpgrade/XHTTP `headers.Host → host`（复用 `xrayrpc.FirstHeaderHost`：`"Host"` > `"host"` > 字典序其余变体，无条件删除 `EqualFold("host")` 并清空 `headers`），保留 WS `acceptProxyProtocol`/`heartbeatPeriod` 与 HTTPUpgrade `acceptProxyProtocol`；`XHTTPSettings` 为 `json.RawMessage` 无损透传全字段，校验 `extra`（`null`/`""`/`{}` 省略，非对象/冲突重复键返 `ErrInvalidInput`）。REALITY 使用 `xrayrpc.RealityTarget`（兼容 string 与 `uint16` 端口），服务端编译、`GetRealityTarget` 与 `ExtractRealityTargets` 统一 `target > dest`。入站侧停注 `http`/`dokodemo-door` `"timeout": 300`，`VLESSAdapter` 大小写不敏感删顶层 `flow`，`stripDeprecatedInboundFields` 剥离 `http.timeout`/`dokodemo-door.timeout`/SS `ivCheck`/`vmess.disableInsecureEncryption`/嵌套 `vmess.default.alterId`；写入单源 `"clients"` 前先清全部 `EqualFold("users"|"clients")`。双向读严格遵循 Xray 优先级（非 nil `clients` 含 `[]` 优先于 `users`，`config_raw_sync` 用户回写须经 `domain.SupportsDynamicUser`）；`api` `dokodemo-door` 输出 `rewriteAddress: "127.0.0.1"`，`isPureUDPInbound` 兼容 `network`/`allowedNetwork`。
- **SSRF & 协议约束**：REALITY 缺必填项直接返错（禁假域名）；`DefaultRealityProber` 靠 `net.Dialer.Control` 拦截非公网/CGNAT IP，`h2` ALPN 走原生 `http2.Transport`；SS2022 多用户仅允许 `aes-128/256-gcm`（禁 `chacha20`）。
- **动态用户增删与孤立标签契约（`Manager.AddUser`/`RemoveUser` vs `UserService`）**：`xray.Manager.AddUser` 仅在入站不存在（`ErrNotFound`/`nil`）或已停用（`!Enabled`）时记录日志并返回 `nil`（`AddUser`/`RemoveUser` 对其他非 `ErrNotFound` 仓储错误统一 Fail-Closed），防止历史孤立标签或停用入站阻塞启用/重置流量等运行链路；因此入站存在性 404 校验归口在 `UserService` 入口——`CreateUser` 落库前逐一 `GetByTag` 拦截不存在标签，`updateUser` 在应用 `dto` 后、`newTags` 计算前区分 `oldSnapshot` 历史残留标签（含独立遗留 `InboundTag`，复用 `domain.FilterDeletedInboundTags` 自愈清理）与 `dto` 新增不存在标签（返 404）。

## 2. 订阅、SubRoute 与 Clash 契约

- **SubRoute UUID 黑魔法**：`crypto.ApplyVlessRouteToUUID` 将 16-bit `routeId`（`1..65535`）以 `%04x` **覆写进 UUID 第 3 段**，改 UUID 校验/订阅导出不可破坏。
- **静态中转邮箱约定**：注入客户端恒为 `relay-auto:<tag>@internal`（Master）或 `relay-auto:n<sourceNodeID>:<tag>@internal`（远端防撞名）。
- **导出红线**：`#remark` 走 `protocol.EscapeRemark`（`%20` 禁 `+`）；自动跳过 `dokodemo-door` 及已废弃明文 SS（`none`/`plain`，`node_converter` 记脱敏 `slog.Warn` 并返 `nil`，禁 500）；WS 导出优先 `ws.Host` 再回落 `xrayrpc.FirstHeaderHost`；`socks`/`http` 优先非 nil `accounts` 再回落 `users`；远端直连入站 `ExternalPort <= 0` 回落自身 `Port`；Clash REALITY **必须输出 `reality-opts.support-x25519mlkem768: true`**（防 Xray 26+ 握手全超时，禁污染 `vless://` URI），虚拟信息节点禁进 `AUTO` 组。
