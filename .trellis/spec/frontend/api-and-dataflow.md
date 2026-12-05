---
covers:
  - web/src/api/**
  - web/src/mock/**
  - web/src/constants/**
  - web/src/utils/crypto.ts
  - web/src/views/InboundsView.vue
  - web/src/views/OutboundsView.vue
  - web/src/views/UsersView.vue
  - web/src/views/SettingsView.vue
  - web/src/views/inbounds/**
  - web/src/views/outbounds/**
  - web/src/views/users/**
  - web/src/views/settings/**
watch:
  - web/src/api/**
  - web/src/mock/env.ts
  - web/src/mock/index.ts
  - web/src/constants/xray.ts
  - web/src/utils/crypto.ts
---

# API & Dataflow

> 拦截器契约、鉴权续签、Mock 同步与前后端协议参数清洗（源码见 `web/src/api/`、`web/src/mock/`）。

---

## 1. 请求封装、鉴权续签与 Mock 同步契约

- **解包、内存去重/短缓存与错误处理**：页面一律走 `api` 单例；响应拦截器默认直接返回 `response.data`，二进制下载走 `api.getBlob`（`responseType: 'blob'` + `returnFullResponse: true` 返回 `{ blob, contentDisposition }`），错误拦截器兼容解析 JSON 错误 Blob 并优先取 `error`，收到 `401` 自动清缓存与 token 并硬跳转 `/login`（跳过 `/login` 与 `/portal`）。`api.get` 对只读列表/配置端点提供并发去重与短 TTL 内存缓存（返回深拷贝防原地修改污染；任意 `POST`/`PUT`/`DELETE`、手动刷新与 `401` 自动调用 `api.invalidateCache()`；实时速率 `/users/speeds`、`/service/status`、`/logs*`、`/audit-logs*`、`/commands/*`、`/geodata/progress` 与 `/auth/2fa/*` 严禁缓存）。新增领域接口参照 `api/reality.ts` / `api/users.ts` / `api/nodes.ts` / `api/backup.ts` 补齐类型；批量删除必须走 `POST /api/users/batch-delete`（禁前端 `for` 循环逐条 `DELETE`）。
- **凭据变更无感续签与 `SettingsView`/`UsersView` 契约**：后端 `ChangePassword` / `Enable2FA` / `Disable2FA` 递增 `TokenVersion` 并返回新 `token`，前端收到 `res?.token` 必须立即覆写 `localStorage.token`，避免 6 秒轮询触发 401 误踢；`Enable2FA` 仅发 `{ passcode }`（密钥由服务端 `Setup2FA` 托管）。`useSystemSettings` 提交 `POST /settings` 前必须剔除 1A 只读核心路径（`xray_service_name`/`xray_config_path`/`xray_bin_path`/`xray_geodata_dir`）、`legacy_path_keys` 与备份只读遥测键（`backup_last_sent_at`/`backup_last_error`/`backup_last_size`），并对 `backup_tg_*` 与 `ip_limit_*`（`ip_limit_auto_suspend`、`ip_limit_suspend_minutes`、`ip_limit_alert_cooldown_minutes`）做归一化校验；`tg_bot_token` 使用 `type="password"` 输入框，后端已配置时返回 `"********"`，未修改回传由后端与 Mock 保留原值，清空保存可清除。`GET /users` 与 `GET /users/speeds` 均透传 `onlineIpCount`/`onlineIps`（非 `null` 数组）/`suspendedUntil`/`isOnline`（流量活跃或 `onlineIpCount > 0`），手动解除临时限流走 `POST /users/:id/unsuspend`。
- **节点运维指令与出站 RTT 轮询契约（`api/nodes.ts`）**：`POST /admin/nodes/:id/agent-upgrade`（仅远端节点，可选 HTTPS URL 与 64 位十六进制 SHA-256）、`GET /admin/nodes/:id/outbound-rtt` 与 `POST /admin/nodes/:id/probe-rtt`（`id === 0` Master 同步返回、`id > 0` 远端走异步 `NodeCommand` 轮询）统一复用 `useNodeCommandPoll` 与防过期请求序号守卫；`NodeCommandSnapshot` 扩展回传 `previousVersion`/`newVersion`/`appliedSha256`/`restartScheduled`/`probeResults`，`results` 恒为非 `null` 数组且与 `web/src/mock/handlers/nodes.ts` 保持字段级同步。
- **Demo / Mock 按需分包与同步维护**：`web/src/mock/env.ts` 仅保留轻量的 `isMockMode()` 判定（`VITE_MOCK_MODE=true` / `demo` / `?mock=true` / `github.io`），**严禁静态导入 mock 状态或 handlers**；`router.beforeEach` 自动注入 `'demo-mock-jwt-token'`，`web/src/api/index.ts` 仅在 `isMockMode()` 为真时通过动态 `import('../mock')` 按需加载独立 `mock-demo` 分包（确保生产主包零 Mock 体积）。Mock 按域拆分为 `web/src/mock/state/*` 与 `web/src/mock/handlers/*`，`/inbounds` 等接口须支持 `?nodeId=` 隔离过滤；**修改后端 API 响应结构或新增路由时必须同步更新 `web/src/mock/`**。无 `ImportMetaEnv` 声明，读取 env 使用 `(import.meta as any).env?.*`。

---

## 2. Inbound / Outbound 协议参数清洗契约

提交前由纯函数（`sanitizeInboundPayload` / `sanitizeOutboundPayload`）强校验清洗：

- **入站协议隔离**：`socks`/`http`/`dokodemo-door` 必须将 `streamSettings` 清洗为 `""`（锁 `tcp/none`），在 `UserFormDrawer` 默认选中/全选时自动排除；`trojan` 仅输出 `{ password, email, level: 0 }`（禁 `id`）；`vmess`/`socks`/`http` 禁选 `REALITY`；仅 `inb.protocol === 'vless'` 可读取渲染 Flow 徽标。
- **VLESS Flow 与 CSPRNG（`utils/crypto.ts`）**：仅 `vless + tcp + (reality|tls)` 生效；表单关闭或不支持时规范落盘为 `'none'` 以保回显一致，下发 Xray / 导出链接时清洗为省略或 `""`（禁产出 `flow=none`）。前端生成 `SubToken`/`Password`/`UUID` 统一调用 `web/src/utils/crypto.ts`（基于 `crypto.getRandomValues` / `crypto.randomUUID`，禁 `Math.random()`）。
- **出站域名策略与常量 SSOT（`constants/xray.ts`）**：uTLS 指纹、中继支持协议与域名策略选项统一维护于 `web/src/constants/xray.ts`。单栈为 `UseIPv4`/`UseIPv6`，双栈优先回退唯一合法枚举是 **`UseIPv4v6` / `UseIPv6v4`**（写 `PreferIPv4` 触发 Xray Exit 23）；`freedom` 必须保持 `settingsJson: '{}'`、将策略写入 `streamSettings.sockopt.domainStrategy`（读取兼容旧 `settings.domainStrategy`）、隐藏顶层 `targetStrategy` 并将 `"AsIs"` 归一化为 `""`。
- **Mux 与非破坏性 `sockopt` 合并**：仅代理协议开放 `Mux`；`vless + xtls-rprx-vision` 时 UI 与清洗函数必须互斥禁止开启 `mux`；`parseConcurrency` 须精确区分 `0` / `-1` / 空值；关闭 `muxEnabled` 必须显式上送 `mux: "{}"` 通知后端清除旧块。编辑 `acceptProxyProtocol` / `dialerProxy` 时必须将未知 `sockopt` 字段保留至 `rawSockopt` 并在提交时非破坏性合并回 `stream.sockopt`，严禁冲掉 `tcpKeepAliveInterval`/`mark`/`tproxy` 等底层参数。
