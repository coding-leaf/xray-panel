---
covers:
  - web/src/api/**
  - web/src/mock/**
  - web/src/constants/**
  - web/src/utils/crypto.ts
  - web/src/utils/xrayStream.ts
  - web/src/views/InboundsView.vue
  - web/src/views/OutboundsView.vue
  - web/src/views/UsersView.vue
  - web/src/views/SettingsView.vue
  - web/src/views/inbounds/**
  - web/src/views/outbounds/**
  - web/src/views/users/**
  - web/src/views/settings/**
watch:
  - web/src/api/index.ts
  - web/src/mock/env.ts
  - web/src/mock/index.ts
  - web/src/constants/xray.ts
---

# API, Mock Chunk & Protocol Sanitization Contracts

## 1. 类型化 API、缓存与 Mock 分包红线

- **强类型 API 与 `ApiError`**：视图/composables 统一调用 `web/src/api/*.ts`（**禁裸调 `api.get/post/put/delete`**，共享 DTO 归 `api/types.ts`，禁 `api/` 反向引用 `views/`）；错误统一 reject `ApiError` 并经 `getErrorMessage` 消费；`401` 清缓存/token 并跳转 `/login`（跳过 `/login` 与 `/portal`）。
- **只读 `POST` 与禁缓存路径**：变更型 `POST`/`PUT`/`DELETE` 默认清空全站 GET 缓存，**新增只读探测 `POST` 必须加入 `web/src/api/index.ts` 的 `READ_ONLY_POST_PATHS` 并传 `{ invalidateCache: false }`**；实时轮询/日志/进度/2FA 路径（`/users/speeds`、`/service/status`、`/logs*`、`/audit-logs*`、`/commands/*`、`/geodata/progress`、`/auth/2fa/*`）严禁缓存。
- **凭据续签与只读设置键**：`ChangePassword`/`Enable2FA`/`Disable2FA` 返回新 `res?.token` 时必须立即覆写 `localStorage.token` 防 6s 轮询 401 误踢；`useSystemSettings` 提交 `POST /settings` 前必须剔除 1A 只读核心路径、`legacy_path_keys` 与 `backup_last_*` 遥测键；密钥项 `"********"` 脱敏往返。
- **Mock 零静态导入分包边界（`mock-demo` chunk）**：`web/src/mock/env.ts` **严禁静态导入 mock state 或 handlers**（仅由 `api/index.ts` 在 `isMockMode()` 为真时动态 `import('../mock')` 按需加载独立 `mock-demo` 分包）；未匹配路由抛 `404 NOT_FOUND` `ApiError`；**修改或新增后端 API 必须同步更新 `web/src/mock/`**；无 `ImportMetaEnv` 声明，读 env 用 `(import.meta as any).env?.*`。

## 2. Inbound / Outbound 协议参数清洗暗坑

- **入站协议隔离**：`socks`/`http`/`dokodemo-door` 必须清空 `streamSettings`（锁 `tcp/none`）；`trojan` 禁输出 `id`；`vmess`/`socks`/`http` 禁选 `REALITY`；VLESS Flow 仅 `vless + tcp + (reality|tls)` 生效（表单关闭落 `'none'`，下发/导出清洗为空串禁产出 `flow=none`）；随机凭据统一走 `utils/crypto.ts`（禁 `Math.random()`）。
- **入站改名后用户绑定同步（`InboundFormDrawer`）**：`updateInbound`/`createInbound` 成功后 `api.put`/`api.post` 已自动清缓存，同步用户绑定必须先 `await getUsers()` 再比对差异（**严禁**遍历过期的 `props.usersList` 导致回写 `oldTag` 或漏解绑）；`tag` 全程使用 `trimmedTag`，且若入站已落库而后续 `updateUser` 失败仍须 `emit('saved')` 刷新父视图。
- **出站域名策略与非破坏性 `sockopt`**：双栈优先枚举唯一合法值为 **`UseIPv4v6` / `UseIPv6v4`**（写 `PreferIPv4` 触发 Xray Exit 23）；`freedom` 写入 `streamSettings.sockopt.domainStrategy` 并清空 `settingsJson: '{}'`；编辑 `sockopt` 必须保留未知字段到 `rawSockopt` 并无损合并，禁冲掉 `tcpKeepAliveInterval`/`mark`/`tproxy`。
- **Xray v26.12.22 `settings.multiplex` 与旧 `ob.mux` 清理**：仅 `vless`/`vmess`（`isMultiplexProtocol`）开放 Multiplex 且与 `isVisionFlowOutbound` 互斥；`maxInnerConns > 0 && xudpMaxInnerConns === 0` 语义为 **`XUDP 共享主池 (0)`**（禁显示“XUDP 已关闭”，仅 `(0, 0)` 为关闭）。`'multiplex'` 已纳入 `PROXY_MANAGED_SETTING_KEYS`（合并且以托管键优先），未知扩展键经 `rawMultiplex` 无损往返。`parseMuxConfig(ob)` / `parseMuxSummary(ob)` 按协议门控且显式 `multiplex`（含 `null`/`{}`/`(0,0)`）屏蔽旧 `ob.mux`；提交统一发 `mux: "{}"` 清理服务端遗留顶层 `ob.Mux`。
- **Xray v26.12.22 扁平出站双兼容读与零泄露展示**：前端/拓扑/Mock 统一复用零依赖 `web/src/utils/outboundEndpoint.ts`（严格互斥：顶层非空字符串 `address` 走扁平，否则大小写不敏感回退 `vnext`/`servers`）；`outbounds/schema.ts` 统一写出扁平结构、剥离 `vnext`/`servers` 与废弃 VMess `alterId`（多条目置 `legacyMultiEntryWarning`）；代理协议摘要（`formatters.ts`）严禁回退原始 JSON，防泄露 UUID/密码。
- **废弃加密选项与公网明文出站校验**：`outboundEndpoint.ts` 零依赖导出 `isDeprecatedShadowsocksMethod`/`isDeprecatedVmessSecurity`/`isPrivateOrLocalHost`（与后端/Xray `v26.12.22` 1:1 对齐）/`isUnencryptedPublicProxyOutbound`。入站与出站表单移除常规 `none` 选项并保留动态 `:value` 废弃回显防空白 `<Select>`；提交时阻断 SS `none`/`plain`、VMess `none`/`zero` 与无 TLS/REALITY/自定义 VLESS `encryption` 的公网 `vless`/`trojan` 出站；`outbounds/relay.ts` 读取 `method ?? cipher` 并把废弃 SS 加密兜底为 `'2022-blake3-aes-128-gcm'`。
- **传输层、REALITY `target` 与入站规范化（Slice 3B）**：`utils/xrayStream.ts` 导出共用纯函数 `extractTransportHost`（`host` 优先，否则按 `"Host" > "host" > 字典序` 匹配后端 `FirstHeaderHost`）、`extractXhttpExtra`（仅非空 plain object 返回深拷贝）、`extractRealityTarget`（`target > dest`，兼容 string 与 `1..65535` 整数端口）、`resolveShadowsocksMethod`（大小写不敏感 `method > cipher`）、`extractInboundClients`/`extractInboundAccounts`（严格对齐 Xray 非 `null`/`undefined` 主键屏蔽 `users` 且入站侧加动态协议守卫）。`applyTransportSettings` 对 WS 改写顶层 `host`（删旧 `headers.Host`/`headers: undefined`）；入站经 `sanitizeInboundPayload` 显式深拷贝透传 `wsHost`/`xhttpHost`/`xhttpExtra`/`preserveExistingXhttpExtra`（四态无损），出站以 `xhttpExtraProtocol` 防切协议串扰；REALITY 改写 `target`（不动 `fallback.dest`/`destOverride`/`item.dest`）；移除 5 项废弃入站字段并改写 `dokodemo-door` 规范键 `rewriteAddress`/`rewritePort`/`allowedNetwork`（双读旧键，基线 `>= v26.9.9`）；入站凭据仍续写 `clients`/`accounts` 兼容旧 Agent。**`web/src/mock/` 严禁导入 `xrayStream.ts`**（防拉入 `toast` 污染 `mock-demo` 分包）。
