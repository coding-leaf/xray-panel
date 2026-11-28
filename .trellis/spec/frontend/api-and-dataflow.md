# API & Dataflow

> axios 单例、请求拦截、鉴权跳转、mock 分流与前端数据流

---

## 数据流总览

```
View  ──►  web/src/api/index.ts (axios 单例)  ──┬──►  /api/**  (真实后端, Vite 代理)
                                               └──►  web/src/mock/index.ts (mock 模式)
                              │
                              └──►  toast 单例 (web/src/utils/toast.ts) 提示用户
```

- 页面不直接调用 `axios`，一律经 `api` 单例。
- 后端返回体在拦截器中被解包，调用方拿到的是**业务数据本身**，不是 `AxiosResponse`。

---

## axios 单例（`web/src/api/index.ts`）

- 实例创建（`:4-7`）：`baseURL: '/api'`、`timeout: 30000`。
- **请求拦截器**（`:9-15`）：从 `localStorage` 读取 `token` 并注入
  `Authorization: Bearer <token>`。
- **响应拦截器**（`:17-28`）：
  - 成功时直接返回 `response.data`（`:18`），因此 `api.get('/x')` 的返回值即响应体；
  - 收到 **401** 时清除 token 并硬跳转 `/login`
    （跳过 `/login` 与 `/portal`，`:20-25`）；
  - 其它错误以 `error.response?.data?.error || error.message` 拒绝（`:26`），
    即**优先取后端 `error` 字段**。
- **泛型封装**（`:30-55`）：`api.get<T>` / `api.post<T>` / `api.put<T>` / `api.delete<T>`，
  每个方法在 `isMockMode()` 为真时改走 `handleMockRequest`。
- 默认导出 `api` 并 re-export `./reality`（`:57-58`）。

---

## 类型化接口

- 泛型默认为 `any`（`<T = any>`），多数页面直接以 `ref<any>` 接收
  （例：`web/src/views/DashboardView.vue:278`）。这是当前现状，非强制约定。
- 类型化的领域模块包括 `web/src/api/reality.ts` 与 `web/src/api/users.ts`：
  - `reality.ts`：接口 `RealityDomainStatus` / `RealityCheckItem` / `RealitySummaryStatus`，函数 `getRealityStatus()`、`checkRealityStatus()`；
  - `users.ts`：封装 `batchDeleteUsers(ids: number[])`（对接 `POST /api/users/batch-delete` 批量原子删除与单次重编译，严禁在视图层用 `for` 循环串行发送 `DELETE /users/:id`）。

> **规范**：新增领域接口优先参照 `reality.ts` 补齐类型；
> 不要在页面里对同一后端字段重复做局部强转 —— 收敛到 `api/` 下。

---

## mock 模式（`web/src/mock/`）

- 触发条件（`web/src/mock/index.ts:10-13`）：
  `VITE_MOCK_MODE === 'true'`、`env.MODE === 'demo'`、URL 带 `?mock=true`、或 `github.io` 域名。
- `index.ts` 是请求分发器（`handleMockRequest`），`storage.ts` 以 localStorage 模拟可变状态。
- 独立 env 文件 `web/.env.demo` 仅含 `VITE_MOCK_MODE=true`（`:1`）。
- 项目**没有** `ImportMetaEnv` 类型声明；读取 env 时使用 `(import.meta as any).env?.BASE_URL`
  这类写法（`web/src/router/index.ts:34`）。

---

## 错误处理与提示

- HTTP 层错误由响应拦截器统一 reject，错误文案优先取后端 `error` 字段。
- 用户可见提示统一走 `toast` 单例：`import { toast } from '../utils/toast'`，
  由 `ToastContainer.vue` 渲染 —— 不要在页面内自建弹窗提示。
- 全局 `401` 已由拦截器强制跳登录，页面无需重复处理鉴权失效。
- **凭据变更无感续签与服务端 2FA 托管（`SettingsView.vue`）**：
  - 后端 `ChangePassword`、`Enable2FA`、`Disable2FA` 均会递增 `TokenVersion` 作废旧 JWT 并返回新的 `token` 字段；前端收到成功响应后若存在 `res?.token`，必须立即写入 `localStorage.setItem('token', res.token)`，避免 6 秒轮询触发误踢；
  - `POST /api/auth/2fa/enable` 仅发送 `{ passcode }`，密钥由服务端 `Setup2FA` 托管（前端不依赖客户端回传 `secret` 持久化）。

---

## 入站与出站协议规范与参数清洗 (Inbound & Outbound Protocol Contracts)

为杜绝非法配置导致 Xray-core 启动异常或静默崩溃，前端在提交前必须通过纯函数严格执行协议级参数清洗 (`sanitizeInboundPayload` / `sanitizeOutboundPayload`)：

1. **入站协议 (Inbounds)**:
   - **Socks / HTTP / dokodemo-door**: 属于无传输安全层封装的本地/原生应用协议，`streamSettings` 必须清洗为空字符串 `""`，锁定 `network = 'tcp', security = 'none'`；
   - **Trojan**: 客户端认证凭据必须为 `{ password, email, level: 0 }`，严禁输出 `id`；
   - **Shadowsocks / SS2022**: 必须提供合法加密算法 (`method`)，单用户填密码或结合关联用户生成 Sub-Key clients；
   - **VMess / Socks / HTTP**: 严禁选择 `REALITY` 伪装；
   - **Flow 流控 (xtls-rprx-vision / none)**: 严格限定仅在 `vless` + `tcp` + (`reality` 或 `tls`) 下生效。当用户主动关闭流控或在非支持传输协议下时，前端状态与持久化配置 (`settings.flow`) 显式规范为 `'none'`，确保抽屉回显稳定一致；在向 Xray-core 核心下发配置（入站 `clients[].flow` 与出站 `users[0].flow`）以及导出客户端节点订阅链接时，必须将 `'none'` 清洗过滤为省略或空字符串，杜绝向 Xray 核心注入非法流控参数或在客户端链接中产生 `flow=none` 错误参数；
   - **流控徽标与详情展示协议隔离**: `InboundTable.vue`、`InboundDetailDrawer.vue` 与 `getNodeFlow(inb)` 必须严格校验 `inb.protocol === 'vless'` 后才可读取与渲染 Flow 流控信息，严禁在 `socks`、`http`、`dokodemo-door` 等非 VLESS 协议旁渲染出 `xtls-rprx-vision` 徽标；
   - **新建用户默认入站过滤**: `UserFormDrawer.vue` 在初始化默认选中入站或点击“全选”时，仅可勾选支持多用户分发的代理协议（`vless`、`vmess`、`trojan`、`shadowsocks`、`shadowsocks-2022`），必须自动排除 `socks`、`http`、`dokodemo-door` 等本地或端口转发入站；
   - **前端凭据随机生成 CSPRNG 强约束**: 前端生成随机 `SubToken` 与 `UUID` 时，严禁使用 `Math.random()` 或短字符串取模；`SubToken` 必须使用 `crypto.getRandomValues(new Uint8Array(16))` 转换为 **32 位小写十六进制字符串（128-bit 满熵）**，与后端 `crypto/rand` + `hex.EncodeToString` 严格一致；`UUID` 优先使用 `crypto.randomUUID()`，在非 HTTPS 环境下回退至基于 `crypto.getRandomValues(new Uint8Array(16))` 的 RFC 4122 v4 实现。

2. **出站协议 (Outbounds)**:
   - **freedom / blackhole / wireguard / dns**: 无传输安全层封装（但 `freedom` / `socks` / `http` 若配置了链式前置代理 `sockopt.dialerProxy` 或 `rawSockopt`，必须输出精简的 `{"sockopt":{...}}` 块以驱动 Xray 链式拨号，不得附带 Reality / TLS 等无关层参数）；
   - **vmess / shadowsocks**: 安全协议仅允许选择 `tls` 或 `none`，禁止选择 `reality`；
   - **dns**: 作为系统出站协议，输出空的 settings `{}`，用于 DNS 分流路由规则；
   - **Mux & XUDP 与 VLESS Vision 互斥契约**:
     - 仅代理协议（`vless`, `vmess`, `trojan`, `shadowsocks`, `socks`, `http`）开放 `Mux`；
     - 当 `protocol === 'vless'` 且 `vlessFlow === 'xtls-rprx-vision'` 时，UI 与 `sanitizeOutboundPayload` 必须阻止同时输出启用态 `mux`；
     - `muxConcurrency` 与 `muxXudpConcurrency` 解析必须使用 `parseConcurrency` 精确区分 `0`（XUDP 与 TCP 共享连接 / TCP 默认 8）、`-1`（显式关闭该协议栈复用）与空值；
     - 当用户关闭 `muxEnabled` 时，`sanitizeOutboundPayload` 必须显式上送 `mux: "{}"`，通知后端 `SaveOutbound` 清除磁盘上既有的 `mux` 配置。
   - **非破坏性 `sockopt` 合并契约 (Inbound & Outbound)**:
     - 前端表单编辑入站（`acceptProxyProtocol`）与出站（`dialerProxy`）的 `streamSettings` 时，必须在反序列化阶段保存其余未知 `sockopt` 字段至 `rawSockopt`，并在序列化阶段非破坏性合并回 `stream.sockopt`，严禁因保存表单而冲掉用户配置的 `tcpKeepAliveInterval`、`mark`、`tproxy` 等底层 socket 参数。

