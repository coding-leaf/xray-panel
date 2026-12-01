---
covers:
  - internal/service/**
  - internal/adapter/xray/**
  - internal/xrayrpc/**
  - internal/adapter/reality/**
  - internal/adapter/telegram/**
  - internal/adapter/monitor/**
  - internal/protocol/**
  - internal/sub/**
  - internal/agent/**
  - internal/pkg/**
  - deploy/install*.sh
  - deploy/cloudflare-pages/**
ignore:
  - "**/*_test.go"
  - deploy/*.test.js
---

# Quality, Concurrency & Hidden Invariants

> 本文件仅收录**从单处源码不易直接看出、踩过会致命**的并发锁序、外部内核/协议契约、已知源码隐患与物理防线。实行**合并替换制**，严禁在末尾追加发版日记。

---

## 1. 并发、锁序与缓存契约

- **固定锁序与读写分离**：`ConfigService` 的 `Read → Modify → Compile → Write` 由 `ConfigService.mu`（`sync.RWMutex`：只读路径持 `RLock`，写路径持 `Lock`，内部互调走 `*Locked` 防自死锁）保护，且 `CreateInbound`/`UpdateInbound`/`DeleteInbound` 遵循 Saga 补偿（`DeleteInbound` 级联清理受影响用户标签后再编译）；跨服务锁序固定为 **`ConfigService.mu → NodeService.mu`（叶锁）**，严禁反向持锁，严禁持有 `NodeService.mu` / `Runner.mu` 期间执行 HTTP/gRPC/磁盘阻塞 I/O 或调用 `singleflight`。
- **防惊群 `RLock + singleflight + epoch` 范式**：`MonitorService.GetDashboardData`（2s TTL）、`SystemdSupervisor.GetStatus`（3s 节流缓存）、`NodeService.AuthenticateAgent`（30s `authCacheMu`）与 `NodeService.ListNodes` 冷缓存均在读锁快路径未命中后，于锁外通过 `singleflight` 合并回源（`context.WithoutCancel` 有界超时）并校验 `epoch` 防旧写覆新；`ListNodes` 保持单次预加载 + 有界 `errgroup`，单节点损坏降级空哈希而非整表 500。
- **无竞态句柄读取与优雅停机**：`GRPCClient` 必须在锁内原子拷贝客户端句柄后解锁调用；`Telegram.Start` 通过 `pollBot := *bot` 浅拷贝替换长轮询 `Client`，避免与并发 `SendMessage` 竞争；`GeoDataService` 绑定根生命周期上下文（`WithLifecycleContext`）并在停机阶段执行有界 `Shutdown(ctx)` 等待 `workerWG` 收敛。修改并发逻辑后须过 `CGO_ENABLED=1 mise x -- go test -race ./...`。
- **批量操作与纯远端用户跳过本机编译**：`UserService` 批量写操作在循环内仅同步 DB + gRPC，循环末尾统一执行 **1 次** `SaveConfigQuietly`；纯远端用户（`!needsMasterConfigSync`）写操作跳过 Master 本机 `config.json` 重编译。
- **双层缓存失效（`NodeService`）**：
  - 用户类变更及流量超额调 `InvalidateUsers()` 仅清 `snapshots`，保留 `structuralHashes` 使 `ListNodes` 零重编译；但 `UpdateUser` 改邮箱级联修改远端 `SubRoutesJson` 时须先对受影响节点调 `InvalidateNode` 再调 `InvalidateUsers()`；
  - 任意节点（含远端）执行 `SaveOutboundByNode`、`DeleteOutboundByNode`、`DeleteNodeWithAction`、`saveAndApplyRawConfigLocked`（含 `RollbackSnapshot`）后均须触发 `invalidateAllNodeCaches()`。

---

## 2. Xray-core 外部内核与编译器隐形坑洞

- **VLESS 逐客户端编译（严禁输出顶层 `settings.flow`）**：Xray-core `VLessInboundConfig.Build()` 会把顶层 `inbounds[].settings.flow` 回填给所有省略 `flow`（`""`）的 `clients[]`，导致 `none` 用户失效。因此 `VLESSAdapter.DecorateSettings` 必须无条件 `delete(settingsMap, "flow")`（DB `Inbound.SettingsJSON` 保留默认值）；全链路（编译 = gRPC = 订阅 = 前端）统一优先级：**传输门禁 `TCP + (TLS|REALITY)` > `user.Flow`（`"none"`→`""`）> 入站默认（空→`"xtls-rprx-vision"`）**。
- **启动反向同步无损契约（`main.go` `SyncFromFile → RecompileAndApply`）**：`syncFromRawJSONLocked` 遇到已存 DB 的入站且 `rawFlow == ""` 时，**严禁**按客户端是否有 flow 反向覆写 DB 入站默认策略；同时必须合并保留编译期剥离的面板客户端字段（`tlsSettings.fingerprint` 及 `privateKey` 未轮换时的 `realitySettings.{publicKey,fingerprint,spiderX}`）。
- **Xray 26+ Schema 迁移与废弃字段**：
  - `freedom` 出站策略必须经 `normalizeFreedomDomainStrategy` 归一化至 `streamSettings.sockopt.domainStrategy`，同时删除 `settings.domainStrategy` 与顶层 `targetStrategy`（仅作用于 `freedom`，不影响代理出站与默认极简 `direct`）；
  - 严禁输出 Xray 26+ 已移除导致 Exit 23 的 `outbound.proxySettings`（链式代理改用 `sockopt.dialerProxy`）及已废弃的 `tlsSettings.allowInsecure`；
  - `ListOutbounds` 须完整保留 `sendThrough`/`targetStrategy`/`mux`；`SaveOutbound` 区分省略 `Mux`（保留旧值）与显式 `"{}"`/`"null"`/`enabled:false`（`cleanMux` 清空）；VLESS+Vision 启用时编译期自动抑制互斥的 `mux`。
- **配置真实性与探测防 SSRF**：REALITY 严禁假域名兜底或 `dest ↔ serverNames` 互推，缺必填项直接返错；`DefaultRealityProber` 入口过滤控制字符/空白防 CRLF 注入，默认（`!AllowPrivate`）通过 `net.Dialer.Control` 阻断回环、私网、链路本地与 CGNAT（`100.64.0.0/10`）等非公网 IP，且 ALPN 协商为 `h2` 时必须走原生 `http2.Transport` 禁发 HTTP/1.1 明文；SS2022 多用户仅允许 `aes-128/256-gcm`（禁 `chacha20`）；`ListInbounds` 对纯 UDP 协议跳过 TCP Dial 复用核心状态。
- **路由两层单一事实源**：`XrayCompiler` 仅生成 `Layer 1`（`api`）+ `Layer 2`（用户统一规则池，按原序编译，绝不硬编码业务阻断，且静默丢弃无匹配条件的规则）；`ensureSubRouteRules` 负责同步新增/变更及清理已删/改号的僵尸纯兜底规则（`NodeService.getOrBuildSnapshot`、Raw 预览与 Routing UI 必须共用同一 `normalizeNodeRouting` 管道）。
- **隐式默认值与校验后缀**：`CompileRemoteNodeFull` 硬编码远端 `remoteAPIPort = 8080`（`cmd/agent` 必须匹配默认 `--xray-grpc 127.0.0.1:8080`）；缺省自动补入 `direct`/`block` 出站；`xray run -test` 临时配置文件**必须带 `.json` 扩展名**。

---

## 3. 协议、订阅与跨节点中转契约

- **SubRoute UUID 黑魔法**：单入站多出口在导出订阅时由 `crypto.ApplyVlessRouteToUUID` 将 16-bit `routeId`（`1..65535`）以 `%04x` **覆写进用户 UUID 第 3 段**；改动 UUID 校验或订阅导出时不可破坏该编码。
- **全向跨节点静态中转**：`extractStaticRelayClientsFromSources` 收集 Master 与所有非自身远端出站，同时匹配 `targetNode.Host` 与 `inb.ExternalHost`（去 IPv6 方括号、忽略大小写）；注入的静态邮箱必须满足 `HasPrefix("relay-auto:") && HasSuffix("@internal")`（Master 用 `relay-auto:<tag>@internal`，远端来源用 `relay-auto:n<sourceNodeID>:<tag>@internal` 防撞名）。
- **订阅导出红线**：分享链接 `#remark` 统一走 `protocol.EscapeRemark`（RFC 3986 `%20`，禁 `url.QueryEscape` 变 `+`）；uTLS `fp` 优先级 `入站显式 > sub_default_fingerprint > "chrome"`，通过无状态函数参数透传禁改包级全局；自动跳过 `dokodemo-door`；远端直连入站 `ExternalPort <= 0` 回落自身 `Port`（仅 Master 本机回落 `public_port`）；`Inbound.RealityPublicKey` 仅列表态由私钥派生，不落库。
- **Clash / Mihomo 兼容**：REALITY 必须输出 `reality-opts.support-x25519mlkem768: true`（防 Xray 26+ 握手全超时，且不得污染 `vless://` URI）；虚拟信息节点严禁进 `AUTO`（`url-test`）组；仅输出 `mixed-port` 避免原生 Mihomo 端口冲突。

---

## 4. 多节点 Agent SSOT、异步指令与超时契约

- **本机 vs 远端硬隔离**：`xray.Manager.AddUser/RemoveUser` 入口必检 `inbound.IsLocal()`；Master Raw JSON 写入（`validateRawInboundsOwnershipLocked`）必拦截与远端入站碰撞的 `tag`；远端 SS/SS2022 增量热更须通过 `AgentSyncUser.Method` 透传套件并纳入 `UserSyncer` 比对。
- **Master SSOT 与零断流落盘**：Master `cachedNodeSnapshot`（`ConfigHash` 控 reload，`FullConfigHash` 比对 `req.DiskConfigHash` 控落盘）是唯一配置权威，**严禁 Agent 本地 Patch `config.json`**。仅用户变更时 Agent 必须先 `ConfigManager.Persist`（临时文件 → `xray -test` → `.bak` → 原子 `Rename`，不重启 Xray）再 gRPC `ReconcileWithRuntime`；跳过 `relay-auto:*@internal`、`*@trojan.local` 与磁盘静态客户端；上游 gRPC 线协议严格对齐 `HandlerService.GetInboundUsers` 与 `StatsService.GetSysStats`（`Uptime=10`，`Unimplemented` 时降级 `GetSysStats` 重启检测）。
- **Agent 状态持久化（`spoolDir` 三文件）与稳态零无谓 `fsync`**：`pending_batch.json`（单未确认流量批次，损坏隔离为 `.corrupt`，`Ack` 校验 `BatchID`）、`quota_state.json`（离线配额与 95% 本地硬熔断标记，复用 `domain.CalcTrafficByMode`/`ReachedQuotaThreshold`）、`sync_state.json`（与磁盘 SHA-256 比对避免 Agent 健康重启触发 Xray reload）。稳态下 `SyncStateStore.Save`（对比 `syncStateEqual` 且文件存在）与 `QuotaStore.UpdatePolicy`（策略/熔断/待计字节无变化）均跳过写盘与 `f.Sync()`，实现零无谓 `fsync`。
- **`ConfigManager` stat 缓存与 ACK 节流红线**：`ConfigManager` 对 `HashCurrentConfig` 与 `InspectConfigInbounds` 按 `(size, modTime)` 缓存哈希与入站元数据（写盘或回滚后立即失效），消除稳态心跳重复读盘；`reconcileSyncResponse` 仅在配置落盘或用户列表变更（`!resp.UsersUnchanged || persisted`）时返回 `applied=true` 触发 1 次轻量确认 `sendConfigAck`（`HostMetrics: nil, TrafficBatch: nil`），纯本机漂移自愈严禁额外发 ACK，且 Master 对 `ConfigUnchanged && UsersUnchanged` 的响应不得触发递归 ACK。
- **60s `WriteTimeout` 与异步 `NodeCommand`**：`http.Server.WriteTimeout = 60s` 且默认心跳 `60s`（在线判定窗口 `180s`），因此**严禁 HTTP Handler 同步等待 Agent**。耗时 >5s 或跨节点动作一律走 `NodeCommand`（`180s` TTL、同目标去重复用、客户端取消禁删队列、跨节点归属校验 `404`、Agent 后台 `cmdWG` 非阻塞执行并即时 POST 回报/失败入 32 条补传队列）；节点写接口返回前均须 `RefreshComputed` + `RefreshSyncStatus`。

---

## 5. 流量口径、安全基线与已知源码隐患

- **流量统计唯一口径**：`/dashboard` `totalUp`/`totalDown` 为全部现存入站（含禁用、排除 `api`）历史累计，严禁与用户累计相加或回落，严禁与主机物理网卡流量混用。
- **认证、核心路径锁定与网络边界**：
  - `PANEL_HOST` 默认 `127.0.0.1`（`CLI > ENV > Default`，用 `net.JoinHostPort` 去 IPv6 方括号）；改密强制 **`8..72` 字节**校验，改密/开关 2FA 递增 `TokenVersion`（写穿缓存防压 SQLite），登录/关 2FA 校验单调 `LastTOTPStep`，`Setup2FA` 密钥仅服务端 10m 托管；`/api/agent/*` 在 `AgentAuth` 前挂 `120-M` 限流 + 30s `authCacheMu` 0-DB 抗洪泛；CORS 默认同源无 `ACAO` 头，白名单剔除 `*`；Cloudflare Pages Portal 唯一源文件为 `deploy/cloudflare-pages/portal/index.html`（由 `deploy/gateway.test.js` 锁定路由改写）。
  - **1A 核心路径只读锁定**：`xray_bin_path`、`xray_config_path`、`xray_service_name` 与 `-xray-geodata-dir` / `XRAY_GEODATA_DIR`（`ResolveGeoDataDir` 解析）仅由 CLI/Env 决定；启动期 `config.ApplyLegacyCorePaths` 一次性兼容旧版 DB `settings` 遗留路径并打 `Warn` 告警及经 `legacy_path_keys` 透传前端迁移条；运行期 `SettingService` 静默忽略该 4 项与 `jwt_secret` 写入，并对非空 `tg_bot_token` 做 `"********"` 脱敏往返。
  - **安全响应头与反代 IP 边界**：`router.go` 全局注入 `X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 与 `Content-Security-Policy`；`clientip.GetRealClientIP` 默认仅信任直连受信代理的 `X-Real-IP` / `X-Forwarded-For`，`CF-Connecting-IP` 仅在显式设置 `PANEL_TRUST_CF_HEADER=true` 时才优先采信；`clientip.ResolveRequestOrigin` 仅对受信代理采信 `X-Forwarded-Proto` / `X-Forwarded-Host` 并校验 Host 合法性（`handler_ticket.go` 已接入消除 Host 投毒风险）。
- **已知源码隐患（尚未修复，改动或部署时务必留意）**：
  1. **可配置信任代理未接线**：`clientip.SetTrustedProxyCIDRs` 目前仍无生产启动配置入口（默认仅信任 `127.0.0.1/8` 与 `::1/128`），非本机反代部署时会共享限流桶；`RemoteAddr == ""`（测试/特殊传输）仍放行转发头。
  2. **Telegram HTML 未全量转义**：`internal/adapter/telegram/notifier.go` 固定 `ParseMode = "HTML"`，但告警模板直接拼接 `Email`/`Description`/`SubState`/`DomainName` 未调 `html.EscapeString`（`alert_service.go` 与 `bot_commands.go` 节点相关路径已转义，但 `notifier.go` 仍有未转义路径）。

---

## 6. 运维脚本、CI 与 Windows/Linux 跨平台差异

- **配置文件最小权限（`internal/pkg/fileperm`）**：`.bak` 与临时文件恒为 `0600`；正式 `config.json` 在 Linux `root` 下按 `systemctl show -p User -p Group` 的 `Key=Value` 解析 `xray.service` 属主——非 root（如 `xray`/`nobody`）写 `0640 root:<gid>`，root 或非 Linux 写 `0600`（盲写 `0600 root:root` 会导致非 root `xray.service` 启动失败）。
- **安装脚本兼容红线（`deploy/install*.sh` & `RenderInstallScript`）**：
  - 必须保持 **LF 换行**；凭证写入 `0600` `panel.env` / `agent.env` 由 systemd `EnvironmentFile=` 注入（严禁 `ExecStart` 明文 `--token`；保留 `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` 供前端替换）；
  - `awk` 提取 SHA-256 必须写 `length($1) == 64 && $1 ~ /^[0-9A-Fa-f]+$/`，**严禁 `{64}` 区间量词**（Debian/Ubuntu 默认 `mawk 1.3.4` 不支持）；停服前须完成 `od` ELF64+架构校验与 `--version || --help` 烟测并支持失败回滚。
- **CI 门禁**：Go Job 统一 `go-version-file: go.mod`；`release.yml` 严禁硬编码回退版本，由 `test` Job 动态推导版本经 `env:` 传递并同步发布 `xray-agent-linux-{amd64,arm64}`。
- **Windows vs Linux 差异**：非 Linux 下 `xray/supervisor.go` 返回伪造 `running (dev-mode)` 且不操作真实进程；Linux 下若 `/usr/local/share/xray` 存在则优先作为 GeoData 目录（Windows 用 `xray.exe` 同级目录）；Agent 非 Linux 主机指标归零且远端日志采集硬依赖 `journalctl`（不兼容 Alpine/OpenRC）。

---

## 7. 物理防呆与回归测试红线（历史复盘沉淀）

能靠代码结构、类型与自动化测试守住的约束，不依赖人工记忆：
- **面向前端的 JSON 切片禁序列化为 `null`**：`RoutingConfig.Rules`、`NodeDependencies.*` 等在边界归一化显式 `make([]T, 0)` 并配单测断言 `"[]"`；
- **关键协作者勿用可忽略 `.With...` 或允许 `nil` 掩盖路径**：核心 E2E（如 `agent_e2e_test.go`）必须注入非空 `xrayManager` 覆盖本机+远端共存；
- **三态与 Xray 内核回归**：重大协议/编译变更须配真 SQLite 重启闭环（`Create/Update/Delete → Compile → WriteFile → SyncFromFile → RecompileAndApply`）及真 `xray run -test` 验证。
