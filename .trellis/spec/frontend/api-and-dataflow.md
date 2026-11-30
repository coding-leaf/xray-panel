---
covers:
  - web/src/api/**
  - web/src/mock/**
  - web/src/views/inbounds/**
  - web/src/views/outbounds/**
  - web/src/views/users/**
---

# API & Dataflow

> 拦截器契约、鉴权续签、Mock 同步与前后端协议参数清洗（源码见 `web/src/api/`、`web/src/mock/`）。

---

## 1. 请求封装、鉴权续签与 Mock 同步契约

- **解包与错误处理**：页面一律走 `api` 单例；响应拦截器直接返回 `response.data`，错误优先取 `error.response?.data?.error`，收到 `401` 自动清 token 并硬跳转 `/login`（跳过 `/login` 与 `/portal`）。新增领域接口参照 `api/reality.ts` / `api/users.ts` / `api/nodes.ts` 补齐类型；批量删除必须走 `POST /api/users/batch-delete`（禁前端 `for` 循环逐条 `DELETE`）。
- **凭据变更无感续签（`SettingsView`）**：后端 `ChangePassword` / `Enable2FA` / `Disable2FA` 递增 `TokenVersion` 并返回新 `token`，前端收到 `res?.token` 必须立即覆写 `localStorage.token`，避免 6 秒轮询触发 401 误踢；`Enable2FA` 仅发 `{ passcode }`（密钥由服务端 `Setup2FA` 托管）。
- **Demo / Mock 同步维护**：`VITE_MOCK_MODE=true` / `demo` / `?mock=true` / `github.io` 触发 Mock，`router.beforeEach` 自动注入 `'demo-mock-jwt-token'` 并在 `api/index.ts` 拦截请求。**修改后端 API 响应结构或新增路由时必须同步更新 `web/src/mock/`**，防止 GitHub Pages Demo 崩溃。无 `ImportMetaEnv` 声明，读取 env 使用 `(import.meta as any).env?.*`。

---

## 2. Inbound / Outbound 协议参数清洗契约

提交前由纯函数（`sanitizeInboundPayload` / `sanitizeOutboundPayload`）强校验清洗：

- **入站协议隔离**：`socks`/`http`/`dokodemo-door` 必须将 `streamSettings` 清洗为 `""`（锁 `tcp/none`），在 `UserFormDrawer` 默认选中/全选时自动排除；`trojan` 仅输出 `{ password, email, level: 0 }`（禁 `id`）；`vmess`/`socks`/`http` 禁选 `REALITY`；仅 `inb.protocol === 'vless'` 可读取渲染 Flow 徽标。
- **VLESS Flow 与 CSPRNG**：仅 `vless + tcp + (reality|tls)` 生效；表单关闭或不支持时规范落盘为 `'none'` 以保回显一致，下发 Xray / 导出链接时清洗为省略或 `""`（禁产出 `flow=none`）。前端生成 `SubToken` 必须用 `crypto.getRandomValues(new Uint8Array(16))` 输出 32 位小写 hex（128-bit 满熵，禁 `Math.random()`）；`UUID` 优先 `crypto.randomUUID()`，非 HTTPS 回退 CSPRNG v4。
- **出站域名策略与 Xray 26+ 避坑**：单栈为 `UseIPv4`/`UseIPv6`，双栈优先回退唯一合法枚举是 **`UseIPv4v6` / `UseIPv6v4`**（写 `PreferIPv4` 触发 Xray Exit 23）；`freedom` 必须保持 `settingsJson: '{}'`、将策略写入 `streamSettings.sockopt.domainStrategy`（读取兼容旧 `settings.domainStrategy`）、隐藏顶层 `targetStrategy` 并将 `"AsIs"` 归一化为 `""`。
- **Mux 与非破坏性 `sockopt` 合并**：仅代理协议开放 `Mux`；`vless + xtls-rprx-vision` 时 UI 与清洗函数必须互斥禁止开启 `mux`；`parseConcurrency` 须精确区分 `0` / `-1` / 空值；关闭 `muxEnabled` 必须显式上送 `mux: "{}"` 通知后端清除旧块。编辑 `acceptProxyProtocol` / `dialerProxy` 时必须将未知 `sockopt` 字段保留至 `rawSockopt` 并在提交时非破坏性合并回 `stream.sockopt`，严禁冲掉 `tcpKeepAliveInterval`/`mark`/`tproxy` 等底层参数。
