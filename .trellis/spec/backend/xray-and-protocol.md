---
covers:
  - internal/adapter/xray/**
  - internal/adapter/reality/**
  - internal/protocol/**
  - internal/sub/**
  - internal/service/config_*.go
  - internal/service/sub_service.go
  - internal/service/node_relay.go
  - internal/service/reality_monitor_service.go
  - internal/pkg/crypto/**
watch:
  - internal/adapter/xray/compiler.go
  - internal/xrayrpc/protocol_adapter.go
  - internal/adapter/xray/manager.go
  - internal/service/config_raw_sync.go
  - internal/service/node_relay.go
  - internal/sub/clash.go
  - internal/protocol/helpers.go
ignore:
  - "**/*_test.go"
  - internal/adapter/xray/log_*.go
---

# Xray Compiler, Protocols & Subscription Contracts

> Xray-core 外部内核约束、启动反向同步、协议/订阅导出与跨节点静态中转不变量（实行合并替换制）。

---

## 1. Xray-core 外部内核与编译器隐形坑洞

- **VLESS 逐客户端编译（严禁输出顶层 `settings.flow`）**：Xray-core `VLessInboundConfig.Build()` 会把顶层 `inbounds[].settings.flow` 回填给所有省略 `flow`（`""`）的 `clients[]`，导致 `none` 用户失效。因此 `VLESSAdapter.DecorateSettings` 必须无条件 `delete(settingsMap, "flow")`（DB `Inbound.SettingsJSON` 保留默认值）；全链路（编译 = gRPC = 订阅 = 前端）统一优先级：**传输门禁 `TCP + (TLS|REALITY)` > `user.Flow`（`"none"`→`""`）> 入站默认（空→`"xtls-rprx-vision"`）**。
- **`internal/xrayrpc` 单一协议与流解析源**：`internal/adapter/xray` 与 `internal/protocol` 直接复用 `internal/xrayrpc`（`ProtocolAdapter`、`StreamSettingsDTO`/`StreamAccessor`、`xrayrpc/proto`），严禁在 `adapter/xray` 或 `protocol` 内复制协议适配器、proto 别名或 `StreamSettings` 解码结构。
- **启动反向同步无损契约（`main.go` `SyncFromFile → RecompileAndApply`）**：`syncFromRawJSONLocked` 遇到已存 DB 的入站且 `rawFlow == ""` 时，**严禁**按客户端是否有 flow 反向覆写 DB 入站默认策略；同时必须合并保留编译期剥离的面板客户端字段（`tlsSettings.fingerprint` 及 `privateKey` 未轮换时的 `realitySettings.{publicKey,fingerprint,spiderX}`）。
- **Xray 26+ Schema 迁移与废弃字段**：
  - `freedom` 出站策略必须经 `normalizeFreedomDomainStrategy` 归一化至 `streamSettings.sockopt.domainStrategy`，同时删除 `settings.domainStrategy` 与顶层 `targetStrategy`（仅作用于 `freedom`，不影响代理出站与默认极简 `direct`）；
  - 严禁输出 Xray 26+ 已移除导致 Exit 23 的 `outbound.proxySettings`（链式代理改用 `sockopt.dialerProxy`）及已废弃的 `tlsSettings.allowInsecure`；
  - `ListOutbounds` 须完整保留 `sendThrough`/`targetStrategy`/`mux`；`SaveOutbound` 区分省略 `Mux`（保留旧值）与显式 `"{}"`/`"null"`/`enabled:false`（`cleanMux` 清空）；VLESS+Vision 启用时编译期自动抑制互斥的 `mux`。
- **配置真实性与探测防 SSRF**：REALITY 严禁假域名兜底或 `dest ↔ serverNames` 互推，缺必填项直接返错；`DefaultRealityProber` 入口过滤控制字符/空白防 CRLF 注入，默认（`!AllowPrivate`）通过 `net.Dialer.Control` 阻断回环、私网、链路本地与 CGNAT（`100.64.0.0/10`）等非公网 IP，且 ALPN 协商为 `h2` 时必须走原生 `http2.Transport` 禁发 HTTP/1.1 明文；SS2022 多用户仅允许 `aes-128/256-gcm`（禁 `chacha20`）；`ListInbounds` 对纯 UDP 协议跳过 TCP Dial 复用核心状态。
- **路由两层单一事实源**：`XrayCompiler` 仅生成 `Layer 1`（`api`）+ `Layer 2`（用户统一规则池，按原序编译，绝不硬编码业务阻断，且静默丢弃无匹配条件的规则）；`ensureSubRouteRules` 负责同步新增/变更及清理已删/改号的僵尸纯兜底规则（`NodeService.getOrBuildSnapshot`、Raw 预览与 Routing UI 必须共用同一 `normalizeNodeRouting` 管道）。
- **隐式默认值与校验后缀**：`newBaseXrayConfig` 为 Master 与远端节点统一启用 `policy.levels["0"].statsUserOnline: true`（支撑 `GetStatsOnlineIpList`）；`CompileRemoteNodeFull` 硬编码远端 `remoteAPIPort = 8080`（`cmd/agent` 必须匹配默认 `--xray-grpc 127.0.0.1:8080`）；缺省自动补入 `direct`/`block` 出站；`xray run -test` 临时配置文件**必须带 `.json` 扩展名**。

---

## 2. 协议、订阅与跨节点中转契约

- **SubRoute UUID 黑魔法**：单入站多出口在导出订阅时由 `crypto.ApplyVlessRouteToUUID` 将 16-bit `routeId`（`1..65535`）以 `%04x` **覆写进用户 UUID 第 3 段**；改动 UUID 校验或订阅导出时不可破坏该编码。
- **全向跨节点静态中转与出站探测目标提取**：`extractStaticRelayClientsFromSources` 收集 Master 与所有非自身远端出站，同时匹配 `targetNode.Host` 与 `inb.ExternalHost`（去 IPv6 方括号、忽略大小写）；注入的静态邮箱必须满足 `HasPrefix("relay-auto:") && HasSuffix("@internal")`（Master 用 `relay-auto:<tag>@internal`，远端来源用 `relay-auto:n<sourceNodeID>:<tag>@internal` 防撞名）。同文件 `ExtractOutboundProbeTargets` 复用代理出站解析逻辑（跳过 `freedom`/`blackhole`/`dns` 与无效地址端口，提取 `tls`/`reality` 加密类型与 SNI）供 Master 与远端节点出站 RTT 探测共用。
- **订阅导出红线**：分享链接 `#remark` 统一走 `protocol.EscapeRemark`（RFC 3986 `%20`，禁 `url.QueryEscape` 变 `+`）；uTLS `fp` 优先级 `入站显式 > sub_default_fingerprint > "chrome"`，通过无状态函数参数透传禁改包级全局；自动跳过 `dokodemo-door`；远端直连入站 `ExternalPort <= 0` 回落自身 `Port`（仅 Master 本机回落 `public_port`）；`Inbound.RealityPublicKey` 仅列表态由私钥派生，不落库。
- **Clash / Mihomo 兼容**：REALITY 必须输出 `reality-opts.support-x25519mlkem768: true`（防 Xray 26+ 握手全超时，且不得污染 `vless://` URI）；虚拟信息节点严禁进 `AUTO`（`url-test`）组；仅输出 `mixed-port` 避免原生 Mihomo 端口冲突。

---

## 3. 回归验证红线

- **三态与 Xray 内核回归**：重大协议/编译变更须配真 SQLite 重启闭环（`Create/Update/Delete → Compile → WriteFile → SyncFromFile → RecompileAndApply`）及真 `xray run -test` 验证。
