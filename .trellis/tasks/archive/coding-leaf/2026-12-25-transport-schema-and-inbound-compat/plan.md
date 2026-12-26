# Plan: 传输层规范化、XHTTP Extra 透传与入站兼容（切片 3A）

## 本片目标与改动（仅 1 个可独立验证的最小闭环）

针对 Xray-core `v26.9.9 ~ v26.12.22`（全区间已原生支持 `wsSettings.host`、REALITY `target`、入站 `users`、`dokodemo-door` `rewriteAddress`/`rewritePort`/`allowedNetwork`，且已移除 `http.timeout`/`dokodemo-door.timeout`/`shadowsocks.ivCheck`/`vmess.disableInsecureEncryption`/`vmess.default.alterId`），本片落地后端 11 个核心文件的传输层无损透传与消 Warning/Exit 23、REALITY `target` 规范化、严格对齐 Xray 优先级的入站 `clients`/`accounts`/`users` 双读、废弃入站字段清理及 SS 明文订阅跳过防护。

- **传输层无损透传、WS/HTTPUpgrade/XHTTP `headers.Host` 确定性迁移与 `XHTTPSettings.Extra` 边界清洗**（`internal/adapter/xray/schema.go`、`internal/adapter/xray/compiler_inbound.go`、`internal/adapter/xray/compiler_outbound_routing.go`、`internal/xrayrpc/stream_accessor.go` + 测试 `internal/adapter/xray/compiler_test.go`、`internal/adapter/xray/stream_accessor_test.go`）：
  - `schema.go`：
    - `XrayWSSettings` 补齐 `Host`、`AcceptProxyProtocol`、`HeartbeatPeriod`；`XrayHTTPUpgradeSettings` 补齐 `AcceptProxyProtocol`（防止强类型反序列化静默丢弃反代/保活配置）。
    - 将 `XrayStreamSettings.XHTTPSettings` 改为 `json.RawMessage`（与同结构体 `TCPSettings`/`RAWSettings`/`SplitHTTPSettings` 一致），通过轻量 `map[string]json.RawMessage` 归一化实现 XHTTP 顶层 25+ 官方字段（`headers`/`xPaddingBytes`/`xmux`/`downloadSettings`/`h2Params` 等）与 `extra` 100% 无损透传。
  - `stream_accessor.go`：导出单一确定性函数 `FirstHeaderHost(headers map[string]string) string`（优先级 `"Host"` > `"host"` > 其余 `strings.EqualFold(k, "host")` 键经 `sort.Strings` 排序后取首个 `TrimSpace` 非空值，彻底杜绝 Go `map` 随机迭代引发远端 `configHash` 抖动与无限 Reload 风暴）；`GetWSHost()` 改为 `ws.Host` 优先、回退 `FirstHeaderHost(ws.Headers)`；为 `RealitySettingsDTO` 补齐兼容 JSON string 与 `uint16` 数字端口的 `Target`/`Dest` 解码并新增 `(*StreamAccessor).GetRealityTarget() string`（`Target` 优先、回退 `Dest`，均 `TrimSpace`）。
  - 在 `compiler_inbound.go` 实现 `normalizeStreamSettings(ss *XrayStreamSettings) error`（不新开额外文件），同时接入 `compiler_inbound.go` 与 `compiler_outbound_routing.go`：
    - **WS / HTTPUpgrade / XHTTP**：先对顶层 `host` 做 `TrimSpace`，空时用 `FirstHeaderHost` 迁入；随后无条件删除 `headers` 中全部 `strings.EqualFold(k, "host")` 键（含空值），空 `headers` 置空省略（同时消除 WS Warning 与 HTTPUpgrade/XHTTP 的 Exit 23 硬报错）。
    - **XHTTP `extra` 清洗**：大小写不敏感扫描 `extra`，`null` / 空串 `""` / 空对象 `{}` 一律删除省略（避免 `"extra": null` 触发 Xray `c = &extra` 清零外层字段）；非 JSON object（如数组/数字/非空标量）直接返回 `domain.ErrInvalidInput` fail-fast。
- **REALITY `dest` → `target` 全链路对齐与数字端口容错**（`internal/adapter/xray/schema.go`、`internal/adapter/xray/compiler_inbound.go`、`internal/domain/reality_evaluator.go` + 测试 `internal/domain/reality_evaluator_test.go`）：
  - `XrayRealitySettings` 的 `Dest`/`Target` 使用兼容 JSON string 与 `uint16` 数字端口（如 `443`）的自定义编解码类型（非 string/number 返回明确错误），杜绝手写数字端口炸穿整个 `StreamSettings`。
  - `compiler_inbound.go` 将 REALITY 服务端归一化翻转为 **`Target` 优先、回退 `Dest` 并清空 `Dest`**（均先 `TrimSpace` 判空），报错文案对齐 `reality target`（保持 `domain.ErrInvalidInput` 包装）。
  - `reality_evaluator.go`：`ExtractRealityTargets` 同步翻转为 **`target` 优先、回退 `dest`**（先 `TrimSpace` 且兼容 `float64` 整数端口），与编译器/Xray 探测目标完全一致。
- **入站废弃字段清理 & 大小写不敏感 `flow` 剥离**（`internal/xrayrpc/protocol_adapter.go`、`internal/adapter/xray/compiler_inbound.go` + 测试 `internal/adapter/xray/account_builder_test.go`）：
  - `protocol_adapter.go`：`HTTPAdapter.DecorateSettings` 与 `DokodemoDoorAdapter.DecorateSettings` 停止注入 `v26.9.9+` 已删除的 `"timeout": 300`；`VLESSAdapter.DecorateSettings` 改为大小写不敏感删除顶层 `flow`（防 `"Flow": "none"` 穿透）。
  - `compiler_inbound.go`：在 `DecorateSettings` 之后按协议大小写不敏感剥离已废除入站字段：`http.timeout`、`dokodemo-door.timeout`、全部 5 个 SS 别名（`shadowsocks`/`shadowsocks-2022`/`ss`/`ss-2022`/`ss2022`）的 `ivCheck`、`vmess.disableInsecureEncryption` 与嵌套 `vmess.default.alterId`（安全断言 `default` 为 map，非 map 跳过不 panic，保留 `level` 等有效键，仅当剥空后删除 `default`）。
- **入站 `clients`/`accounts`/`users` 严格对齐 Xray 优先级的双读与单源输出 + `dokodemo-door` 规范化 + SS 订阅跳过**（`internal/adapter/xray/compiler_inbound.go`、`internal/adapter/xray/compiler.go`、`internal/service/config_raw_sync.go`、`internal/service/config_inbound.go`、`internal/agent/config_manager.go`、`internal/protocol/node_converter.go` + 测试 `internal/service/config_service_test.go`、`internal/agent/config_manager_test.go`、`internal/protocol/node_converter_test.go`）：
  - **`compiler_inbound.go` 单源输出**：写入 `settingsMap["clients"] = clients` 前，**大小写不敏感删除全部残留 `"users"` 与 `"clients"` 键**，杜绝已删/禁用用户凭据在残留 `"users"` 中泄露，同时继续输出 `"clients"` 保护未升级远端 `xray-agent`。
  - **`config_raw_sync.go`（两处统一 + 协议守卫）**：抽出大小写不敏感 helper `extractRawInboundCredList`（**严格对齐 Xray 优先级：`clients` 存在且非 `null` 时以 `clients` 为准含 `[]`，仅当 `clients` 缺省/`null` 时回退 `users`**），同时接入 VLESS `flow` 推断与用户反向同步两处读点，并在用户反向同步增加 `domain.SupportsDynamicUser(protocol)` 守卫（防 `socks`/`http` `users` 误建 `domain.User`）。
  - **`agent/config_manager.go`**：`InspectConfigInbounds` 严格遵循 **`clients` 非 `nil` 优先、否则回退 `users`**（绝不盲目合并导致已删中转邮箱永驻保护集），并对 `StaticEmails` 去重；`api` `dokodemo-door` 入站（`compiler.go` 与 `agent/config_manager.go`）切为 `v26.9.9+` 原生 `rewriteAddress: "127.0.0.1"`（遵守 `cmd/agent` 零重依赖红线）。
  - **`config_inbound.go`**：`isPureUDPInbound` 对 `dokodemo-door` 补齐 `allowedNetwork` 双读（`network` 非空优先，回退 `allowedNetwork`，对齐 Xray `dokodemo` 优先级）。
  - **`protocol/node_converter.go`**：复用 `xrayrpc.FirstHeaderHost`（`ws.Host` 优先）；`socks`/`http` 严格对齐 Xray 优先级（`accounts` 非 `nil` 优先，否则回退 `users`，大小写不敏感）；SS 导出在 **`InboundToNodeConfigWithDefaultFP` 入口校验 `xrayrpc.ValidateShadowsocksSettingsMethod(inbound.SettingsJSON) != nil || xrayrpc.IsDeprecatedShadowsocksMethod(method)`，命中时记录脱敏 `slog.Warn` 并返回 `nil`**（与 `dokodemo-door` 同跳过契约，严禁在 Formatter 抛错导致整页订阅 HTTP 500）。

- **留待后续切片**：
  - **切片 3B（紧随本片，前端 + Mock + Changelog 收官，11 核心文件）**：`web/src/utils/xrayStream.ts` 改写 `wsSettings.host`、`web/src/views/outbounds/schema.ts` 双读 `wsSettings.host || headers.Host` 并保留 `xhttpSettings.extra`、`web/src/views/inbounds/{types,schema}.ts` 与 `InboundProtocolFields.vue`/`InboundDetailDrawer.vue`/`useInboundList.ts`/`outbounds/relay.ts` 完成 REALITY `target`、入站 `clients`/`accounts` 优先 + `users` 回退双读、移除 5 个废弃入站输入、保留自定义 `xhttpSettings.extra`、`dokodemo-door` 双读、标记 SS 废弃算法展示、`web/src/mock/` 种子更新，以及汇总切片 2A/2B/3A/3B 写入 `CHANGELOG.md`。
  - **`blackhole` 暂不迁移**：待全集群 Master 与 Agent 均升至 `>= v26.12.22` 后再迁移至 `freedom + firewall`。

## 不动区与风险
- **不动区**：本片不修改 `web/src/`、`CHANGELOG.md`、`internal/xrayrpc/proto/*.pb.go`、`internal/sub/`、`blackhole` 出站、Mux 逻辑与数据库 Schema；不新开额外核心 `.go` 文件以严守 `<= 12` 闸门；`compiler_inbound.go` 继续输出 `"clients"` 保护未升级远端 Agent；`xhttpSettings.extra.downloadSettings` 嵌套子流不做递归清洗（在注释中明示）。
- **风险与缓释**：
  - **3A 与 3B 衔接窗口**：3A 落盘 `wsSettings.host` 与 REALITY `target` 后，前端双读与展示紧接在 3B 补齐，两片同版本发布，不单独发版 3A。
  - **既有单测等价迁移（2 处必改）**：
    1. `internal/adapter/xray/compiler_test.go:429-430`（`TestCompiler_RealityDestAndDynamicGRPCPort` 改为断言 `Target == "gateway.icloud.com:443"` 且 `Dest == ""`）；
    2. `internal/adapter/xray/account_builder_test.go:309-310, 328-329`（`TestHTTPAndDokodemoDoorAdapters` 改为断言 `timeout` 键不存在）。

## 验证方式
- 真机 `v26.12.22` 验证：`XRAY_BIN=<scratch>\xray.exe mise x -- go test -v -count=1 ./internal/adapter/xray/... ./internal/xrayrpc/... ./internal/domain/... ./internal/protocol/... ./internal/agent/... ./internal/service/...`
- 全量门禁、构建与竞态：`mise run gate && mise x -- go build . && mise x -- go build ./cmd/agent && CGO_ENABLED=1 mise x -- go test -race ./internal/adapter/xray/... ./internal/xrayrpc/... ./internal/domain/... ./internal/protocol/... ./internal/agent/... ./internal/service/... && node .trellis/bin/cli.js diff-tests`

## 关键文件与接力
- **关键文件**：
  - `internal/adapter/xray/schema.go`、`internal/adapter/xray/compiler.go`、`internal/adapter/xray/compiler_inbound.go`、`internal/adapter/xray/compiler_outbound_routing.go`
  - `internal/xrayrpc/stream_accessor.go`、`internal/xrayrpc/protocol_adapter.go`
  - `internal/domain/reality_evaluator.go`
  - `internal/service/config_raw_sync.go`、`internal/service/config_inbound.go`
  - `internal/agent/config_manager.go`
  - `internal/protocol/node_converter.go`
- **决策与理由**：
  - **经 Gemini Neon (XHigh) 独立红队对抗修正的关键事实**：
    - 修正 `clients`/`accounts` vs `users` 优先级为 **100% 对齐 Xray-core（`clients`/`accounts` 非 `nil` 覆盖 `users`）**，且 `compiler_inbound.go` 写 `"clients"` 前必清残留 `"users"`，彻底阻断已删用户凭据泄露、重启幽灵复活与远端 Agent 中转邮箱永驻保护集三重连环故障；
    - 补齐 `XrayWSSettings`/`XrayHTTPUpgradeSettings` 缺失字段并将 `XrayStreamSettings.XHTTPSettings` 改为 `json.RawMessage`，避免静默丢失 `acceptProxyProtocol`/`heartbeatPeriod`/25+ XHTTP 顶层字段，并拦截 `"extra": null`/非对象及 HTTPUpgrade/XHTTP `headers.Host` Exit 23；
    - 锁定 SS 明文订阅跳过在 `InboundToNodeConfigWithDefaultFP` 返回 `nil`（复用 `ValidateShadowsocksSettingsMethod` 防大小写/重复键绕过），严禁在 Formatter 抛错引发整页订阅 HTTP 500；
    - 补入 `reality_evaluator.go`（`target` > `dest` + 数字端口兼容）、`config_inbound.go`（`allowedNetwork` 双读）、确定性 `FirstHeaderHost`（防 Go map 随机序致远端 Reload 风暴）、`GetRealityTarget()` 及 `config_raw_sync.go` 两处读点 + `SupportsDynamicUser` 守卫。
  - **Swarm 全氦编码编排（全部 `Gemini Helium (XHigh)`，互不重叠文件组）**：
    - `backend`：独占 11 个核心 Go 文件及对应 `*_test.go`（按包高内聚一次落地，避免跨包共享符号 `FirstHeaderHost`/`GetRealityTarget` 并发冲突）；
    - `ops-docs`：在 `backend` 完成后同步更新并签收 `.trellis/spec/backend/xray-and-protocol.md`（及 `multi-node-agent.md` 如有变动）；
    - `verifier`：独立只读 `tlx-verify`，实跑真机 `Xray v26.12.22`、`mise run gate`、`go build`、`-race` 与 `tlx diff-tests`。
- **下一步**：用户审阅修订后的 `plan.md` 后，执行 `node .trellis/bin/cli.js task start transport-schema-and-inbound-compat` 进入 `building` 态并派发全氦 Swarm 施工。
