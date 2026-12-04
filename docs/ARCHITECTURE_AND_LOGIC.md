# Xray Decoupled Panel 系统架构与设计决策

> 架构快照基准：`v2.11.0`。源码是唯一权威来源；本文仅沉淀跨模块拓扑全景、关键设计取舍与单点源码不易看出的系统不变量。

---

## 1. 系统整体拓扑（Master + 远端 Agent + 边缘网关）

系统采用**中心控制面（Master）+ 极薄远端节点守护进程（`xray-agent`）+ 双轨运行时 + 可选 Cloudflare 边缘反探测网关**架构：

```mermaid
flowchart LR
    subgraph Edge["Cloudflare 边缘层 (可选)"]
        CF["CF Pages _worker.js / Worker 代理"]
        Portal["单源静态门户 portal/index.html"]
    end

    subgraph Master["Master 控制面 (Node #0, 单二进制)"]
        Web["Vue 3 控制台 (go:embed)"]
        API["HTTP API (JWT / AgentAuth)"]
        Svc["Service 编排 + XrayCompiler"]
        DB[("纯 Go SQLite WAL")]
        LocalXray["本机 Xray-core (gRPC 127.0.0.1:8080)"]
    end

    subgraph Remote["远端托管节点 (Node #N, 零控制入站端口)"]
        Agent["xray-agent (主动 HTTPS 短轮询 60s)"]
        Spool[("spoolDir 3 状态文件")]
        RemXray["远端 Xray-core (gRPC 127.0.0.1:8080)"]
    end

    CF --> Portal
    CF -->|POST /api/portal/claim /sub| API
    Web --> API --> Svc <--> DB
    Svc -->|热增删 gRPC / 原子编译 config.json| LocalXray
    Agent -->|POST /api/agent/sync & /commands/:id/result| API
    Agent <--> Spool
    Agent -->|零断流 Persist / gRPC 自愈 / 95% 熔断| RemXray
```

---

## 2. 核心设计决策

### 2.1 双轨运行时与三态一致性
- **动静解耦**：日常用户增删、停用与超额下线直接调用 Xray gRPC `HandlerService` 毫秒级生效、存量长连接不中断；入站/出站/路由/DNS 等结构性变更才走 `XrayCompiler` 全量编译 → `xray run -test`（临时文件须带 `.json` 后缀）→ 版本快照 → 原子落盘并平滑重载。
- **三态 Saga 补偿**：系统同时存在 SQLite DB（业务真相）、Xray gRPC（运行态）与 `config.json`（冷启动载荷）。删除必须严守 `gRPC 剔除 → DB 删除 → 文件落盘 → 运行态清理` 顺序，防冷重启 `SyncFromFile` 导致已删用户复活；补偿动作使用 `context.WithoutCancel` 派生独立超时上下文，避免客户端断连中断回滚。
- **两阶段优雅退出**：`errgroup` 停止全部后台服务后，先关闭外部 Xray gRPC 连接，再关闭 SQLite 释放文件锁。

### 2.2 路由两层单一事实源（自 `v2.6.5` 收敛）
`XrayCompiler` 不再隐式生成额外路由层，仅输出**两层**有序规则：
1. **`Layer 1`（系统管理保留）**：唯一固定规则 `inboundTag: ["api"] → outboundTag: "api"`，编译器严禁硬编码业务阻断（广告/BT/25 端口等全部下放为前端一键向导）。
2. **`Layer 2`（统一分流规则池，First-Match）**：所见即所得的单一事实源；入站 `SubRoute` 规则由业务层 `ensureSubRouteRules` 对账写入并维护生命周期（含僵尸纯兜底规则自动清理），消除早年“读出→编译→翻倍”的阴阳两套规则问题。

### 2.3 单端口多出口、跨节点静态中转与正交订阅隔离
- **VLESS 16-bit `RouteID`**：服务端导出订阅时将 16 位 `routeId`（`1..65535`）以 `%04x` 覆写进用户 UUID 第 3 段，配合 `Layer 2` `vlessRoute` 规则与 `SubRoute.AllowedUsers` 白名单，实现单入口端口多落地线路及展示层 + 内核层双层权限隔离。
- **全向跨节点静态中转**：支持 Master → 远端及远端 A → 远端 B 的中转出站自动识别（同时匹配目标节点 `Host` 与入站 `ExternalHost`），在落地节点编译期自动注入受保护静态凭据（Master 用 `relay-auto:<tag>@internal`，远端来源用 `relay-auto:n<sourceNodeID>:<tag>@internal` 防碰撞），无需人工手写落地用户。
- **双层正交订阅开关**：直连订阅导出同时受 `Node.DirectSubEnabled`（节点总闸）与 `Inbound.SubExposed`（单入站开关）控制，解耦“仅中转落地”与“直连暴露”。

### 2.4 多节点 `xray-agent` SSOT、零断流自愈与断网自治
- **零入站端口与 Master SSOT**：Agent 主动出站短轮询 `POST /api/agent/sync`（默认 `60s`，离线判定 `180s`），远端服务器无需开放控制入站端口；Master 编译产出的 `cachedNodeSnapshot` 是唯一权威配置源（`ConfigHash` 控 Xray reload，`FullConfigHash` 比对 Agent 实测 `diskConfigHash` 控落盘），**严禁 Agent 本地 Patch `config.json`**。
- **零断流落盘与运行态自愈**：仅用户变更时，Agent 先校验并原子 `Persist` 完整 `config.json`（不重启 Xray），再基于 `HandlerService.GetInboundUsers`（不支持时降级 `GetSysStats` `Uptime` 重启检测）执行 gRPC 差量收敛，同时跳过 `relay-auto:*@internal` 与 `*@trojan.local` 静态客户端，确保 Xray 或 Agent 独立重启均不丢用户、不误重载。
- **断网自治与异步指令**：Agent 在 `spoolDir` 维护 `pending_batch.json`（`(node_id, batch_id)` 幂等重传）、`quota_state.json`（按月配额 95% 断网本地硬熔断，直接复用 `domain` 计费公式）与 `sync_state.json`；因 Master `http.Server.WriteTimeout = 60s`，远端日志拉取（`log_tail`）、GeoData 更新（`geodata_update`）、`xray-agent` fail-closed 安全 OTA 升级（`agent_upgrade`，HTTPS + SHA-256 + ELF64 + `-version` 烟测 + 先回报再平滑重启）与出站 TCP/TLS 延迟探测（`probe_rtt`，防云元数据 SSRF）全部经 `NodeCommand` 异步队列非阻塞执行并即时回报；同时心跳 best-effort 上报活跃用户 `onlineUsers`，由 Master 按节点入站归属隔离后聚合并执行 `IPLimit` 告警与可选冷却临时限流（持久化 `users.suspended_until`）。

### 2.5 带外提件码与 Cloudflare 边缘网关
- **提件码四维自毁**：6 位 Crockford Base32 高熵码（单用户仅最新 1 个有效），通过 SQLite CAS 先抢占后发、次数归零即异步物理删除、客户端锁屏超时清空内存与 DOM、响应强制 `Cache-Control: no-store`。
- **双形态边缘反探测**：提供 CF Pages（`deploy/cloudflare-pages/_worker.js` + 单源静态提取页 `portal/index.html`）与独立 CF Worker 订阅代理（`deploy/cloudflare-worker-sub-proxy.js`）两种部署形态；识别常见爬虫返回 `200 OK` 中立页降噪，执行最多 3 轮定点 URL 解码拦截路径穿越，并支持多源站漫游寻呼（`2.5s` 超时）。

---

## 3. 核心持久化与安全不变量

- **SQLite 读写分离并发模型与在线热备**：选用纯 Go `glebarez/sqlite`（零 CGO），开启 `WAL` + `busy_timeout=5000`；写连接池锁定 `MaxOpenConns=1` 消除锁竞争，文件型 DB 额外提供 `InitSQLitePool` / `OpenSQLiteReadOnly` 并发只读池（`mode=ro&_pragma=query_only(1)`，`MaxOpenConns=4`）释放 WAL 无锁快照读（`:memory:` 测试路径强守单池）；在线热备经 `VACUUM INTO ?` 产出无 WAL 撕裂快照（`0700` 目录/`0600` 文件、`TryLock` 防重入），支持面板下载、定时推送 Telegram 与只读完整性校验（64MB 防 gzip 炸弹 + `PRAGMA integrity_check(1)`）；流量上报与同步经 `batchIncrementTraffic` 按每批 200 条 `CASE` 批量更新，远端上报仅放行归属当前 `nodeID` 启用入站的授权用户；用户流量重置后享有 **6 秒防冲正窗口**（`IsUserRecentlyReset`）丢弃在途采样。
- **并发防穿透与低功耗约束**：`MonitorService.GetDashboardData`、`SystemdSupervisor.GetStatus` 与 `NodeService.AuthenticateAgent` 采用 `singleflight` 锁外聚合；`ConfigService` 使用 `sync.RWMutex` 且纯远端用户变更跳过无意义的 Master 本机编译；`GeoDataService` 绑定生命周期优雅停机；`cmd/agent` 经轻量 `internal/xrayrpc` 与服务端编译器解耦，稳态心跳对 `QuotaStore` / `SyncState` 做脏检查消除无谓 `fsync`，`ConfigManager` 基于 `(ModTime, Size)` 缓存配置哈希与入站元数据，`/proc/*` 指标扫描维持低/零分配。
- **权限与认证基线**：面板默认绑定 `127.0.0.1`、默认严格同源 CORS 并全局注入 `CSP` / `X-Frame-Options: DENY` / `nosniff` / `Referrer-Policy`；空库以 CSPRNG 生成 20 位初始密码写入 `0600 initial-password.txt`（改密自删，后端强制 `8..72` 字节）；`AdminUser.TokenVersion` 支持改密/改 2FA 全端即时吊销旧 JWT，`LastTOTPStep` 防止 TOTP 重放，`Setup2FA` 待绑定密钥仅服务端 10 分钟托管；4 项核心路径（`xray_config_path`/`xray_bin_path`/`xray_service_name`/`xray_geodata_dir`）运行期锁定只读（启动期平滑兼容旧 DB 升级并告警迁移），`tg_bot_token` API 脱敏往返，`LogService` 校验相对路径、符号链接与目录白名单，`DefaultRealityProber` 拨号钩子阻断私网 SSRF 与 CRLF，`GetRealClientIP` 仅在 `PANEL_TRUST_CF_HEADER=true` 时优先 `CF-Connecting-IP`；`/api/agent/*` 挂独立 `120-M` 限流与 30s 内存 Token 缓存抗洪泛；`config.json` 按 `xray.service` 属主自动收敛为 `0640 root:<gid>` 或 `0600`（`.bak` 恒为 `0600`）。

---

## 4. 前端控制台架构（`web/`）

- **统一节点工作台**：一级导航收敛为 6 项（监控、节点、入站、用户、拓扑、系统与审计），废除易误操作的全局顶栏节点下拉切换；点击任意节点（含 Master `#0`）进入 `/nodes/:id` 7-Tab 工作台，旧路由（`/outbounds`/`/routing`/`/dns`/`/config`/`/logs`）自动重定向至 `/nodes/:id?tab=...`。
- **轻量无 Store、模块化与极速交付**：基于 Vue 3.4 + Vite 5 + Tailwind CSS 3，无 Pinia/Vuex，全站通过 `useActiveNode` / `useDesktopMedia` / `useNodeCommandPoll` / `useMasterDashboard` 与 `components/xray/`、`utils/crypto.ts` 共享抽象，大表格采用单分支断点挂载、`Map` 预解析与 `shallowRef` 降低重渲染开销；`web/src/mock/env.ts` 与动态 `import('../mock')` 将 Demo Mock 完全隔离为独立异步分包；生产构建自动预压缩 `.gz` 并经 `embedded.go`（`//go:embed all:web/dist`）与 `router.go` 透明 gzip 响应下发（`build:demo` 保留未压缩原文件供 GitHub Pages）。
