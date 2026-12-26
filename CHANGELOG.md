# Changelog (更新日志)

本项目遵循规范记录所有重要版本的功能迭代、性能重构与缺陷修复。

---

## v2.12.0 (2026-12) - 全面兼容 Xray-core v26.12.22、用户停用再启用与孤立标签自愈及入站改名全链路一致性

- **代理出站扁平化与 CI 基线升级（切片 1A/1B：`internal/adapter/xray/outbound_normalize.go`, `internal/adapter/xray/compiler_outbound_routing.go`, `internal/service/node_relay.go`, `web/src/utils/outboundEndpoint.ts`, `web/src/views/outbounds/`, `web/src/views/topology/`, `web/src/mock/`）**：
  - 适配 `Xray-core v26.12.22` 扁平出站契约，覆盖 `vless`、`vmess`、`trojan`、`shadowsocks`、`socks`、`http` 六类代理协议：编译器在 VLESS `flow` 清洗与 Mux Vision 互斥判定（改按归一化后 JSON `flow` 字段解析）之前执行 `normalizeProxyOutboundSettings`，大小写不敏感剥离全部 `vnext`/`servers`（含 `null`/`[]`）及已移除协议字段（VMess `alterId`、Trojan `flow`、SS `ivCheck`/`uot`/`UoTVersion`/`ota`、`socks`/`http` `users`），将旧嵌套 `[0]`/`users[0]` 自动展开为扁平结构（VLESS 存在 `users[0]` 且缺省 `encryption` 时补 `"none"` 并保留自定义后量子串，`http` 保留 `headers`）；
  - `node_relay` 与前端/拓扑/Mock 统一走扁平优先、旧 `vnext`/`servers` 互斥回退的双兼容读取；前端写路径统一输出扁平结构、移除已废除的 VMess `AlterID` 并提示多条目截断，代理协议展示摘要禁用原始 JSON 回退以防凭据泄露；
  - `.github/workflows/ci.yml` 与 `.github/workflows/release.yml` 集成测试内核升至 `Xray-core v26.12.22`，`ci.yml` 下载命令对齐为 `curl -fsSL` 防止 404 静默跳过。
- **废弃明文加密移除与公网明文出站门禁（切片 2A：`internal/xrayrpc/protocol_adapter.go`, `internal/xrayrpc/grpc_client.go`, `internal/adapter/xray/`, `web/src/utils/outboundEndpoint.ts`, `web/src/views/inbounds/`, `web/src/views/outbounds/`）**：
  - 移除已废弃的 Shadowsocks `none`/`plain` 与 VMess `none`/`zero` 加密选项；`xrayrpc` 对全量大小写变体及重复 `method`/`cipher` 键硬拒 SS `none`/`plain`，并移除 gRPC `CipherType_NONE = 9` 映射（`DecodeAccountMessage` 遇到 `NONE`/未知加密直接返错，不再静默掩盖为 `""`）；
  - 旧版 VMess 出站 `security: "none"|"zero"`（含大小写与重复键）由编译器自动归一化为 `"auto"` 并输出脱敏 `slog.Warn`；
  - 前后端同步实现与 `Xray-core v26.12.22` 1:1 对齐的私网/本地主机判定（排除 CGNAT `100.64.0.0/10`、`0.0.0.0`、`::`、zone ID 及带尾点 IP），对未启用 TLS/REALITY（及非自定义 VLESS `encryption`）的公网 `vless`/`trojan` 出站追加前端提交阻断与编译期脱敏告警；入/出站旧值保留动态 `:value` 废弃回显，`relay.ts` 兼容 `cipher` 别名并兜底为 `'2022-blake3-aes-128-gcm'`。
- **Multiplex 迁移至 `settings.multiplex`（切片 2B：`internal/adapter/xray/schema.go`, `internal/adapter/xray/outbound_normalize.go`, `internal/service/config_outbound_dns.go`, `web/src/views/outbounds/`）**：
  - 编译输出不再生成顶层 `outbound.mux`（恒为 `nil`），仅对 `vless`/`vmess` 开放 `settings.multiplex`（`maxInnerConns`/`xudpMaxInnerConns` `0..32767`、`maxReuseTimes`/`xudpMaxReuseTimes` `0..2147483647`、小写 `xudpProxyUDP443`）；`settings.multiplex` 仅在 `>= v26.12.22` 生效，`v26.9.9 ~ v26.11.9` 节点会安全忽略；
  - 修正 **`XUDP 共享主池 (0)`** 语义（`maxInnerConns > 0 && xudpMaxInnerConns === 0` 时 UDP 复用共享主池，仅 `(0, 0)` 为关闭），显式 `settings.multiplex`（含 `null`/`{}`/`(0,0)`）屏蔽旧 `ob.Mux` 回退并保留未知扩展键；修复 `upsertOutboundItem` 幽灵 `ob.Mux` 复活及非 `vless`/`vmess` 协议幽灵 `MUX` 徽标（非支持协议剥离合法旧 `ob.Mux` 与游离 `multiplex`，保留畸形 JSON 错误拦截）。
- **传输层、REALITY、XHTTP `extra` 与入站规范化收官（切片 3A/3B：`internal/xrayrpc/stream_accessor.go`, `internal/adapter/xray/`, `internal/domain/reality_evaluator.go`, `internal/service/config_raw_sync.go`, `internal/agent/config_manager.go`, `internal/protocol/node_converter.go`, `web/src/utils/xrayStream.ts`, `web/src/views/inbounds/`, `web/src/views/outbounds/`, `web/src/mock/`）**：
  - WS/HTTPUpgrade/XHTTP 确定性迁移 `headers.Host → host`（复用 `FirstHeaderHost` / `extractTransportHost`，无条件剥离 `EqualFold("host")`），补齐 WS `acceptProxyProtocol`/`heartbeatPeriod` 与 HTTPUpgrade `acceptProxyProtocol` 透传；`XHTTPSettings` 改用 `json.RawMessage` 无损保留 25+ 顶层字段及 `extra`（前端经 `preserveExistingXhttpExtra` 与 `xhttpExtraProtocol` 隔离四态无损往返）；
  - REALITY 统一规范为 `target` 优先于 `dest`（兼容字符串与 `1..65535` 整数端口，保留 `fallback.dest`、`destOverride` 与后端 DTO `item.dest`）；
  - 全栈入站凭据按 Xray 优先级双读（非 nil `clients`/`accounts` 含 `[]` 优先于 `users`，加动态协议守卫防 `socks`/`http` 污染），编译与前端写路径继续输出 `clients`/`accounts` 兼容未升级远端 Agent；
  - 移除 5 项已在 `v26.9.9+` 废除的入站字段与 UI 控件（`http.timeout`、`dokodemo-door.timeout`、`shadowsocks.ivCheck`、`vmess.default.alterId`、`vmess.disableInsecureEncryption`），`VLESSAdapter` 大小写不敏感删顶层 `flow`；
  - `dokodemo-door` 切换规范键 `rewriteAddress`/`rewritePort`/`allowedNetwork`（`api` 入站同步改写 `rewriteAddress: "127.0.0.1"`，**要求 `Xray-core >= v26.9.9`**），`isPureUDPInbound` 双读兼容；订阅导出 `node_converter` 遇已废弃 SS `none`/`plain` 入站记脱敏 `slog.Warn` 并安全跳过（返回 `nil`，不触发 500）；
  - `web/src/mock/handlers/inbounds.ts` 内联提取 `target || dest`（不导入 `xrayStream.ts`，保持 `mock-demo` 分包隔离），`seedInfra.ts` 同步更新为 `wsSettings.host` 与 REALITY `target`。
- **用户停用后无法启用修复、孤立标签自愈与入站改名全链路一致性 (`internal/adapter/xray/manager.go`, `internal/domain/user.go`, `internal/service/user_mutations.go`, `internal/service/config_inbound.go`, `internal/service/config_routing.go`, `web/src/views/inbounds/components/InboundFormDrawer.vue`, `web/src/mock/`)**：
  - 修复用户携带已删除或已停用入站标签时停用后无法再次启用（`add updated user to xray inbound <tag> failed: resource not found`）：对齐 `Manager.AddUser`/`RemoveUser` 跳过已删（`ErrNotFound`/`nil`）与已停用（`!Enabled`）入站、对其他仓储错误统一 Fail-Closed；在 `CreateUser` 落库前补齐入站存在性 404 校验；在 `updateUser` 中自动清理用户历史残留的孤立标签（含隐藏的遗留 `InboundTag`）同时拒绝本次新传入的不存在标签；
  - 补齐 `CreateInbound`/`UpdateInbound` 的 `Tag` 裁剪、空值与保留字 `"api"` 拦截（400）、`UpdateInbound` 缺失 `ID` 拦截（400/404）与重名校验（409）；新增 `domain.RenameInboundTag` 与 `renameInboundTagInRouting`，在 `UpdateInbound` 锁内按序原子级联用户标签、归属不变的远端 `node.RoutingJSON` 与本机 `routing.rules[].inboundTag`（在 `normalizeRoutingConfig`/`ensureSubRouteRules` 之前原位重写保留优先级）并支持逆序 Saga 回滚；
  - 修复前端 `InboundFormDrawer.vue` 改名后使用过期 `props.usersList` 回写旧标签与漏解绑用户的竞态缺陷（保存后重拉 `getUsers()` 按差异更新，部分失败仍触发 `saved` 刷新父视图），并同步对齐 `web/src/mock/` 校验与级联逻辑。
- **废弃警告 (Deprecation Warning)**：
  - 旧版嵌套 `settings.vnext` / `settings.servers` 出站格式及顶层 `outbound.mux` 已**标记废弃**。当前版本通过编译期兼容层自动迁移并输出脱敏 `slog.Warn`（仅记录标签、协议、字段名与条目数，不含密钥/IP；若旧数组长度 `> 1` 将额外告警并截断保留 `[0]`）。**后续面板版本将移除兼容层**，请管理员尽快重新保存或迁移存量旧格式出站。
- **最低内核、混跑与回滚说明**：
  - 最低支持内核基线为 **`Xray-core >= v26.9.9`**（`X25519MLKEM768` 基线与 `dokodemo-door` 规范键依赖）；Master 与多台 Agent 在 `v26.9.9 ~ v26.12.22` 混跑下兼容（**暂保留 `blackhole` 出站**，待全集群升至 `>= v26.12.22` 后再另行迁移）。
  - **回滚注意**：本版本不批量改写存量远端节点 DB 记录（未编辑记录保持原样）；但升级后凡经界面重新保存或编译落盘的扁平出站、`settings.multiplex`、`dokodemo-door` 规范键，以及含旧 `vnext`/`servers` 的历史原生配置快照（`ConfigSnapshot.RawConfig` / `/api/config/raw` 在 `v26.12.22` 下直传内核会被拒），降级面板版本或回滚配置前需先恢复升级前 DB 备份/配置快照。

---

## v2.11.1 (2026-12) - 全栈网页加载与瞬切性能优化、全局暗色确认弹窗及节点感知入站运行态

- **前端瞬切、路由预取、内存 SWR 缓存与高行数表格渲染提速 (`web/src/App.vue`, `web/src/router/prefetch.ts`, `web/src/api/index.ts`, `web/src/composables/useMasterDashboard.ts`, `web/src/views/`)**：
  - 移除 `App.vue` 的 `mode="out-in"` 300ms 串行切页阻塞，对 6 个一级核心页与 `NodeWorkbenchView` 同节点 Tab（排除 `LogsView`）接入受控 `<keep-alive>`，并为全部缓存视图及 `useSvgBezier` 补齐 `onActivated`/`onDeactivated` 生命周期（切走暂停轮询与全局监听、切回瞬显并后台静默刷新，登出自动清空实例）；
  - 新增 `web/src/router/prefetch.ts`，在侧边栏/移动端导航与工作台 Tab 悬停或聚焦时去重预取目标 chunk，首屏空闲后温和预热高频路由（自动避让省流量与慢速网络）；`index.html` 内联关键暗色背景、`main.ts` 立即挂载 `#app` 壳层消除首屏白闪；
  - `api` 单例新增只读接口并发去重与短 TTL 内存缓存（深拷贝防污染，写操作/手动刷新/`401` 自动失效，实时速率/日志/状态/命令轮询接口永不缓存），`useMasterDashboard` 升级为模块级共享 `shallowRef` 快照；
  - `InboundTable` 与 `OutboundTable` 升级为 `useDesktopMedia` 单分支 DOM 挂载、`shallowRef` 与 `Map`/`computed` 预解析展示行（消除双倍 DOM 与热路径重复 `JSON.parse` / `O(N×M)` 扫描），长列表屏外行/卡片接入 `content-visibility: auto`。
- **后端 HTTP 传输与本机入站探测加速 (`internal/delivery/http/middleware/gzip.go`, `internal/delivery/http/router.go`, `internal/service/config_inbound.go`, `internal/service/config_service.go`)**：
  - 新增纯标准库 `middleware.GzipAPI()`（`sync.Pool` + `gzip.BestSpeed`）挂载至 `/api` 路由组，对 `>= 512B` 可压缩文本/JSON 透明压缩并自动跳过二进制下载与 `gzip;q=0`；
  - `serveStaticOrGzip` 增加按路由实例缓存的弱 `ETag` 与 `If-None-Match` → `304 Not Modified` 协商缓存，消除重复刷新 `index.html` 与静态资源的冗余传输；
  - `ConfigService.ListInbounds` 对本机 TCP 端口探测按归一化地址去重并增加 2s TTL 并发安全缓存（入站增删改、配置保存/回滚与核心重启立即失效）。
- **控制台交互细节与入站状态观测完善 (`web/src/components/ConfirmDialog.vue`, `web/src/utils/confirm.ts`, `web/src/utils/overlayStack.ts`, `web/src/views/inbounds/`)**：
  - 全站原生 `confirm()` 统一替换为基于 `Modal.vue` 的暗色 `ConfirmDialog` 异步确认弹窗队列，补齐 `overlayStack` 嵌套遮罩栈与 `Modal`/`Drawer` 过渡体验及纯本地系统字体基线；
  - 入站总览「端口状态」列升级为节点感知运行态（区分本机监听状态与远端节点在线/离线/同步/熔断/排水状态），便于跨节点精准排障。

---

## v2.11.0 (2026-12) - SQLite 在线热备与定时容灾、全集群在线 IP 观测与 IPLimit 闭环及 Agent OTA/链路测速

- **SQLite 在线热备、定时推送 Telegram 与只读恢复校验 (`internal/domain/backup.go`, `internal/adapter/repository/sqlite_backup.go`, `internal/adapter/telegram/notifier.go`, `internal/service/backup_service.go`, `internal/delivery/cron/backup_sync.go`, `internal/delivery/http/handler_backup.go`, `web/src/views/settings/`)**：
  - 基于 SQLite 原生 `VACUUM INTO ?` 生成无 WAL 撕裂的一致快照（`0700` 临时目录、`0600` 文件、结束必清理，兼容文件库与 `:memory:`），新增 JWT 保护的 `/api/backup/{status,download,telegram,verify}`（响应 `Cache-Control: no-store`、`TryLock` 并发防重入返 `409`、全量写入审计日志）；
  - 为 Telegram `BotAdapter` 新增并发安全的 `SendDocument`（浅拷贝 `BotAPI` + 60s 超时客户端 + 50MB 上限 + HTML 转义）与 `BackupSyncJob` 10 分钟周期巡检，按 `backup_tg_enabled` / `backup_tg_interval_hours`（`1..720`）自动推送 `.db.gz` 热备并持久化只读状态键 `backup_last_*`；
  - 新增上传备份完整性只读校验（支持 `.db`/`.db.gz`、10MB 请求上限 + 64MB 解压防 gzip 炸弹、魔数与 `mode=ro&_pragma=query_only(1)`、`PRAGMA integrity_check(1)` 及 6 核心表统计），并在设置页新增「数据库热备与恢复校验」卡片及一键复制安全停服替换指引（Demo Mock 全量同步）。
- **全集群在线 IP 观测与 `IPLimit` 超限治理闭环 (`internal/xrayrpc/proto/stats_online.go`, `internal/xrayrpc/grpc_client.go`, `internal/adapter/xray/compiler.go`, `internal/domain/user_online_ip.go`, `internal/agent/`, `internal/service/ip_limit_service.go`, `web/src/views/users/`, `web/src/views/settings/`)**：
  - 在 `XrayCompiler` 默认开启 `policy.levels["0"].statsUserOnline: true`，零重依赖补齐 Xray 原生 `StatsService.GetStatsOnlineIpList` 线协议（`NotFound` 归空集、跳过 `relay-auto:*`）；远端 Agent 心跳 best-effort 上报 `onlineUsers`（向后兼容旧版 Agent），Master 侧按当前节点启用入站归属严格隔离，拦截越权/伪造邮箱；
  - 新增多节点去重 `UserOnlineIPTracker`（带 TTL 过期与删节点清理）与 `IPLimitService`：默认仅发送 HTML 转义的 Telegram 超限告警（可配告警冷却防刷屏）；开启可选自动限流后写入独立 `users.suspended_until` 列（不覆写管理员 `enabled`），立即踢出 Master gRPC 并失效远端缓存，15s 独立巡检（无本地 Xray 的纯控制面同样生效）在冷却到期自动恢复，提供 `POST /api/users/:id/unsuspend` 一键解除；
  - 用户表与详情抽屉实时展示 `N / limit IP` 徽标、可复制活跃 IP 列表、限流冷却倒计时与「解除限流」按钮，设置页新增「IP 并发超限治理策略」卡片（Demo Mock 使用 RFC 5737 网段全量同步）。
- **远端 `xray-agent` OTA 安全自升级与节点/拓扑出站 TCP/TLS RTT 探测 (`internal/agent/self_updater.go`, `internal/agent/rtt_prober.go`, `internal/service/node_command_service.go`, `internal/delivery/http/handler_node.go`, `web/src/views/nodes/`, `web/src/views/topology/`)**：
  - 扩展 `agent_upgrade` 异步命令与纯标准库 `SelfUpdater`：强制 HTTPS（含重定向）、fail-closed SHA-256（`expectedSha256` 或 `checksums.txt`）、64MB 上限、同目录临时文件、ELF64+架构校验、`-version` 5s 烟测、`.bak` 原子替换与失败回滚，严守**先回报 Master 成功回执再延迟 1s 触发 `SIGTERM` 平滑重启**；
  - 新增共享零依赖 `RTTProber`（拦截 `169.254.0.0/16`、`fd00:ec2::254`、`fe80::/10`、`0.0.0.0/8`、`::/128` 云元数据/未指定地址，并发 4、单目标 5s、最多 32 条），挂载 `POST /api/admin/nodes/:id/agent-upgrade`（含审计）、`GET /api/admin/nodes/:id/outbound-rtt` 与 `POST /api/admin/nodes/:id/probe-rtt`（Master `id=0` 同步直探，远端节点异步入队并缓存，删节点同步清理）；
  - 节点工作台概览接入 Agent OTA 升级与出站 RTT 测速卡片，拓扑页顶栏新增「测速」按钮并在出站卡片展示分色 TCP/TLS 延迟胶囊（`go.mod` 零新增第三方依赖，`cmd/agent` 维持极薄隔离，Demo Mock 全量同步）。

---

## v2.10.0 (2026-12) - 安全纵深加固、全栈包体瘦身、并发与 Agent 低功耗优化及前后端巨石模块化拆解

- **安全基线纵深加固与生产缺陷修复 (`internal/config`, `internal/service`, `internal/adapter`, `internal/delivery/http`, `web/src/views/settings/`)**：
  - **跨节点 Agent 流量归属隔离**：`ApplyNodeTrafficBatch` 仅累加归属于当前 `nodeID` 启用入站的授权用户流量，忽略越权/未知 `email` 并记录告警，阻断受损边缘节点触发全局用户配额断网（DoS）；
  - **1A 核心路径运行期只读锁定（平滑兼容旧版直接升级）**：新增 `-xray-geodata-dir` / `XRAY_GEODATA_DIR` 与显式覆盖追踪；启动期兼容加载旧版 DB 遗留路径并规范化相对路径、输出 `slog.Warn` 迁移提示；运行期 `POST /api/settings` 忽略 `xray_config_path`/`xray_bin_path`/`xray_service_name`/`xray_geodata_dir` 写入，前端设置页改为只读展示与迁移提示条；`GeoDataService` 锁定启动期不可变目录；`LogService` 按配置目录解析相对日志路径、阻断 `..` 穿越与符号链接越界，限定受控目录（支持 `PANEL_ALLOWED_LOG_DIRS` 追加）；
  - **代理头、响应头、Reality SSRF 与脱敏加固**：`GetRealClientIP` 默认优先 `X-Real-IP`/`X-Forwarded-For`（仅 `PANEL_TRUST_CF_HEADER=true` 优先 `CF-Connecting-IP`），抽共享 `ResolveRequestOrigin` 仅对受信代理采信转发头并统一审计 IP 口径；`SetupRouter` 全局注入 `CSP` / `X-Frame-Options: DENY` / `X-Content-Type-Options: nosniff` / `Referrer-Policy`；`DefaultRealityProber` 拨号钩子阻断私网/环回/云元数据 SSRF，编译与探测拒绝 `dest`/`serverNames` CRLF 与空白；`GET /api/settings` 对 `tg_bot_token` 脱敏返回 `********` 且前端改 `password` 输入框；后端改密强制 `8..72` 字节返 `400`；`/sub/:token` 与 500 内部错误统一脱敏；
  - **高危业务缺陷与测试修复**：修复 Telegram 内联按钮 `user:toggle` 零值覆写清零用户配额/到期时间/重置日/IP 限制（新增 `UserService.SetUserEnabled` 与真实 SQLite 联调单测）；为本机入站 CRUD 补齐独立超时上下文 Saga 回滚与 `DeleteInbound` 级联清理用户 `InboundTags` 及僵尸 `VlessRoute` 规则；修复 `GormConfigSnapshotRepository.GetByID` 映射 `domain.ErrNotFound` 使缺失快照回滚正确返 `404`；修复 `router_protection_test.go` 10MB 请求体防护假阳性断言与 `SettingService.UpdateSettings` 静默吞错。
- **全栈包体瘦身与静态传输优化 (`.github/workflows/`, `web/vite.config.ts`, `web/src/mock/`, `internal/delivery/http/router.go`)**：
  - 全链路构建参数补齐 `-trimpath -tags "nomsgpack grpcnotrace" -ldflags="-s -w"`（`agent` 配 `-tags "grpcnotrace"`），Linux amd64 `panel` 由 `31.58 MiB` 降至 **`24.92 MiB`（-21.1%）**、`cmd/agent` 由 `11.90 MiB` 降至 **`9.62 MiB`（-19.2%）**；
  - 抽离轻量 `web/src/mock/env.ts`，业务代码改为按需动态 `import('../mock')` 独立 `mock-demo` 异步分包（生产主入口 JS 原始体积 **-65.5%**，gzip 后仅 **8.98 KB**），并补齐 Mock `/outbounds`/`/routing`/`/dns` 的 `?nodeId=` 隔离；
  - `web/vite.config.ts` 新增零依赖内联 `.gz` 预压缩插件（仅生产模式生效，`build:demo` 保留原文件兼容 GitHub Pages），`router.go` 实现预压缩 `.gz` 透明流式响应与解压兜底，嵌入 `web/dist` 体积由 `1,068 KB` 降至 **`329 KB`（-69.2%）**；移除 `App.vue` 冗余导入 `package.json` 并删除 1,420 行零引用孤儿文件 `NodeOpsDrawer.vue`。
- **SQLite 并发读、后端锁控、Agent 零无谓落盘与前端运行时性能优化 (`internal/adapter/repository`, `internal/service`, `internal/agent`, `internal/adapter/xray`, `web/src/`)**：
  - 新增 `InitSQLitePool` / `OpenSQLiteReadOnly` 文件型 WAL 并发只读池（`query_only(1)`，`MaxOpenConns=4`，`:memory:` 强守单池），补充 3 组复合索引，Dashboard/告警/月度重置改 SQL 聚合与过滤查询，`ApplyNodeTrafficBatch`/`BatchSyncTraffic` 改每批 200 条 `CASE` 批量更新，`CheckNodeQuotasAt` 改为批量查节点日流量消除 N+1；
  - `MonitorService.GetDashboardData`、`SystemdSupervisor.GetStatus`、`NodeService.AuthenticateAgent` 接入 `singleflight`；`ConfigService.mu` 升级 `sync.RWMutex` 且端口探测/Reality 巡检改有界并发池；纯远端用户变更跳过 Master 本地重编译；`GeoDataService` 接入根 `ctx` 与 `Shutdown` 优雅退出；`log_reader.go` 修复极长单行 `O(N²)` 内存分配并设 1MB 单行上限、新增 `testing.AllocsPerRun == 0` 门禁单测；
  - Agent 稳态心跳为 `QuotaStore` 与 `SyncStateStore` 增加脏检查消除每日无谓 `fsync`，`ConfigManager` 基于 `(ModTime, Size)` 缓存配置哈希与入站元数据，稳态跳过整片深拷贝与无哈希变更漂移 ACK，`/proc/*` 指标扫描改复用 `bufio.Reader` 0-alloc 解析，`agent.Client` 配独立 `http.Transport`；
  - 前端新增 `useDesktopMedia` 将 `UserTable`/`NodesView`/`RoutingView` 改为单分支 `v-if` 挂载（DOM 减半），`useUserList` 改用 `computed Map` 预解析入站与子路由并引入 `shallowRef` + `Set`，`DashboardView` 并发拉取并降频 `/reality/status` 至 60s，清理 `App.vue` 残留定时器与重叠轮询。
- **前后端巨石模块化拆解、依赖隔离与测试补强 (`web/src/`, `internal/xrayrpc/`, `internal/domain/`, `internal/service/`, `internal/adapter/`, `internal/delivery/http/`)**：
  - 下沉 `CreateUserDTO` / `RealityProber` 至 `internal/domain`，抽出轻量 `internal/xrayrpc` 彻底剥离 `cmd/agent` 对 `adapter/xray`、`x/crypto`、`jsonc` 的依赖；同包拆分 7 大后端巨石（`node_service`、`config_service`、`user_service`、`telegram/bot`、`agent/runner`、`xray/compiler`、`xray/log_reader`，安装脚本迁出为 `//go:embed` 模板），全仓非测试 Go 文件全部 ≤ 680 行；
  - 拆分前端 8 大超千行巨石（`LogsView`、`InboundFormDrawer`、`mock/`、`RoutingView`、`NodeWorkbenchView`、`SettingsView`、`OutboundFormDrawer`、`NodesView`），下沉 `useNodeCommandPoll`、`useMasterDashboard`、`components/xray/*`、`utils/crypto.ts`、`constants/xray.ts` 并统一弹窗至 `Modal.vue`，全仓 `web/src` 零文件 > 900 行；
  - 补齐 11 个新单测文件（含 6 个原零单测核心 HTTP Handler、`domain`、`xrayrpc`、`agent/client` 与确定性月末重置测试），同步对齐全量 `.trellis/spec/**` 文档。

---

## v2.9.0 (2026-11) - 多节点工作台化重构、删节点依赖级联闭环与跨节点快捷中转互联

- **节点工作台化与 6 入口极简导航收敛 (`web/src/App.vue`, `web/src/router/index.ts`, `web/src/views/NodeWorkbenchView.vue`, `web/src/views/NodesView.vue`)**：
  - 侧边栏由 11 个平级菜单收敛为 6 个核心入口（`运行监控`、`节点工作台`、`入站总览`、`用户与订阅`、`线路与拓扑`、`系统与审计`），移动底栏同步精简为 4 项；彻底移除易导致上下文迷路的顶栏全局 `activeNodeId` 切换器及 `localStorage` 持久化；
  - 将 **本机 Master (`#0`)** 与所有远端托管节点统一纳入 `/nodes` 节点矩阵与全页 7-Tab 节点工作台（`/nodes/:id`，内聚 `概览运维 / 入站 / 出站 / 路由 / DNS / 配置与快照 / 运行日志` 及顶部快速切节点下拉框），下线冗余的 `NodeOpsDrawer`；
  - 旧路由 `/outbounds`、`/routing`、`/dns`、`/config`、`/logs` 自动平滑重定向至 `/nodes/:nodeId?tab=...`（`/logs?type=audit` 重定向至 `/settings?tab=audit`）并透传其余 query 参数，零死链兼容旧书签；
  - 从 `LogsView.vue` 无损抽离独立组件 `AuditLogsPanel.vue` 挂入 `SettingsView.vue` 的「操作审计日志」Tab；`DashboardView.vue` 新增全集群（Master + 远端）节点健康与流量摘要卡片；`TopologyView.vue` 改用页内节点选择器并透传至拓扑子组件。
- **删节点依赖预检闭环与入站全节点默认平铺 (`internal/domain`, `internal/adapter/repository`, `internal/service`, `internal/delivery/http`, `web/src/views/nodes/`, `web/src/views/inbounds/`)**：
  - `GET /admin/nodes` 与 `GET /admin/nodes/:id` 增量补充 `inboundCount` 与 `hasCustomOutbounds/Routing/DNS` 摘要字段（单次预加载无 N+1、温缓存零退化）；
  - 新增 `GET /admin/nodes/:id/dependencies`（返回关联入站明细、Master 与其他远端节点指向该节点的中转出站断流预警及来源节点名、以及独立配置标记）与 `DELETE /admin/nodes/:id?action=cascade`（单 SQLite 事务内防 `id==0`、原子删除节点与绑定入站并按逗号精确拆集合剔除 `users.inbound_tags`/`inbound_tag` 残留标签，无参删除保持 `409` 向后兼容）；
  - 新增 `NodeDeleteModal.vue` 替代原生 `confirm`，展示依赖明细、中转断流预警并支持直达节点入站 Tab 或二次勾选确认后一键级联删除；
  - `InboundsView.vue` 默认全节点平铺（`nodeFilter = 'all'`）并升级为带入站计数的显式节点筛选下拉，彻底消除非当前节点入站被隐式隐藏的盲区，点击节点徽标可直达对应节点工作台。
- **全向跨节点静态中转互联、出站快捷导入与空入站路由 Bug 修复 (`internal/service`, `web/src/views/outbounds/`, `web/src/views/RoutingView.vue`, `web/src/views/inbounds/`, `web/src/views/topology/`)**：
  - 根治新装 0 入站远端节点路由添加崩溃：后端 `normalizeRoutingWithInbounds` / `ensureSubRouteRules` / 路由读写保证 `RoutingConfig.Rules` 恒序列化为 `[]`（不再输出 `null`），前端 `RoutingView.vue` 同步加数组兜底、0 入站提示条及保存前未知 `outboundTag` 确认弹窗；
  - 泛化 `extractStaticRelayClientsFromSources` 支持 **Master → 远端** 与 **远端 A → 远端 B** 全向自动静态凭据注入（兼容 `node.Host` 与 `inb.ExternalHost` 及 IPv6 方括号归一，远端邮箱采用 `relay-auto:n<sourceNodeID>:<tag>@internal` 防碰撞并匹配 Agent 动态同步保护契约），远端出站变更与删节点同步触发全节点缓存失效；
  - `GET /api/inbounds` 对 REALITY 入站实时派生透出只读 `realityPublicKey`（不落库、不污染编译配置），`InboundDetailDrawer.vue` 补齐 `Public Key (pbk)` 展示与一键复制；
  - `OutboundFormDrawer.vue` 新增「从托管节点入站快捷导入（中转互联）」生成器（自动填充协议/地址/端口/传输层/REALITY `pbk`/TLS/Flow 并用 CSPRNG 生成随机 UUID/密码），同步补齐随机凭据按钮、gRPC `serviceName` 输入框、修复默认 `xhttp + vision` 误报 Mux 互斥告警与远端节点拓扑「`→ 托管节点`」中转徽章。

---

## v2.8.2 (2026-11) - 安全基线加固、供应链校验、ListNodes 并发优化与发版 CI 门禁

- **认证安全加固 (`internal/service/auth_service.go`, `internal/pkg/jwt`, `internal/pkg/totp`, `web/src/views/SettingsView.vue`)**：
  - `AdminUser` 新增 `TokenVersion` 与 `LastTOTPStep`（默认 `0` 零停机兼容存量 JWT）；修改密码、启用或关闭 2FA 均递增 `TokenVersion` 立即吊销所有旧 JWT（走内存写穿缓存），并向当前操作会话无感签发新 JWT；
  - `totp.ValidateWithStep` 配合持久化单调步进拦截 90s 窗口内 TOTP 重放与并发竞态；
  - `Setup2FA` 改由服务端 10 分钟 TTL 托管待绑定密钥，`Enable2FA` 拒绝客户端伪造/不匹配密钥，且已开启 2FA 时 `Setup2FA`/`Enable2FA` 一律返回 `400` 防覆盖接管。
- **密钥隔离、随机初始密码、Agent 限流、配置权限与 CORS 收敛 (`deploy/install.sh`, `internal/adapter/repository`, `internal/delivery/http`, `internal/pkg/fileperm`)**：
  - `deploy/install.sh` 改用 fail-closed CSPRNG（≥64 位十六进制，移除短截断与 `date|md5sum` 弱回退）将 `PANEL_JWT_SECRET` 写入 `0600 /etc/xray-panel/panel.env`，升级既有 `panel.service` 时自动安全抽离行内密钥并保留其余自定义 `Environment=`；
  - 空库初始化移除写死 `admin123`，改为支持 `PANEL_INIT_PASSWORD` 或生成 20 位 CSPRNG 随机密码落盘 `0600 <db_dir>/initial-password.txt`（日志零明文，首次改密后自动删除）；
  - `/api/agent/*` 前置 `120-M` IP 限流器，并在 `NodeService.AuthenticateAgent` 增加独立叶锁 30s TTL 有效 Token 快照缓存（写操作即时失效），伪造随机 Bearer 洪泛 0 次 SQLite 查询；
  - 新增 `internal/pkg/fileperm/`：Master 与 Agent 的 `.bak`/临时校验文件恒为 `0600`，正式 `config.json` 自动按 `xray.service` 属组收敛至 `0640 root:<xray-group>`（root 运行态 `0600`），避免非 root `xray` 断网同时拦截本机低权用户读私钥与 UUID；
  - 移除全局 `Access-Control-Allow-Origin: *`，默认严格同源，新增可选 `-cors-origins` / `PANEL_CORS_ORIGINS` 精确白名单。
- **Agent 供应链安装校验、`ListNodes` 编译性能优化与发版 CI 门禁 (`cmd/agent`, `deploy/install-agent.sh`, `internal/service/node_service.go`, `.github/workflows/`)**：
  - `cmd/agent` 新增 `-v` / `-version` 参数；`deploy/install-agent.sh` 与 `RenderInstallScript` 统一新增 SHA-256 校验（含 Debian/Ubuntu `mawk` 兼容 POSIX `awk`）、POSIX `od` ELF64+架构检查、停服前烟测（`--version || --help`）与失败自动回滚；
  - `NodeService` 拆分 `structuralHashes` 与 `InvalidateUsers()`，用户变更后 `ListNodes` 保持 0 重编译；冷缓存未命中时单次预加载 + `errgroup.SetLimit` + epoch-keyed `singleflight` 消除 N+1 与惊群；
  - `.github/workflows/release.yml` 与 `ci.yml` 全面移除硬编码版本回退，统一锁定 `go-version-file: go.mod`，发版前强制执行 `npm run typecheck`、`go vet ./...` 与 `go test -race ./...`（含 `Xray-core` 集成校验）。

---

## v2.8.1 (2026-11) - 流量同步日志降噪、PANEL_HOST 回环默认绑定与 freedom.domainStrategy 迁移

- **流量同步 `RemoveUser` 重复 WARN 刷屏修复 (`internal/delivery/cron`, `internal/service`, `internal/adapter/xray`)**：
  - 导出并复用 `service.IsXrayIgnorableRemoveError`，在 `TrafficSyncJob.removeInactiveUserFromXray` 中将已移除用户长连接排水期触发的 `not found` / `handler not found` 等幂等错误降级为 `slog.Debug`，仅真实 gRPC 故障保留 `slog.Warn`；
  - `xray.Manager.RemoveUser` 对已禁用（`!inbound.Enabled`）与已删除（`domain.ErrNotFound`）本地入站直接短路返回 `nil`，保持底层 `GRPCClient.RemoveUser` 严格契约不变。
- **Panel 默认回环监听与 `PANEL_HOST` / `-host` 绑定 (`internal/config`, `internal/delivery/http`, `main.go`, `deploy/`)**：
  - 新增 `Config.ListenHost`（`-host` / `PANEL_HOST`，优先级 `Flag > ENV > Default`，**默认 `"127.0.0.1"`**）与 `ListenAddr()`（空白裁剪 + IPv6 `[::1]` 规范化 + `net.JoinHostPort`），消除反代部署下 `*:9000` 公网暴露（公网直连场景显式设置 `PANEL_HOST=0.0.0.0` 或 `::`）；
  - 启动日志新增 `host` 与 `addr` 字段，同步更新 `deploy/panel.service`、`deploy/install.sh` 与 `README.md`。
- **全网 `freedom` 出站域名解析策略迁移 (`internal/adapter/xray/compiler.go`, `web/src/views/outbounds/`)**：
  - `XrayCompiler.compileOutbound` 针对 `freedom` 出站透明将旧 `settings.domainStrategy` 与顶层 `outbound.targetStrategy` 迁移至 `streamSettings.sockopt.domainStrategy`（保留 `settings` 其他字段如 `redirect`），自动自愈存量 Master `config.json` 与远端节点 `nodes.outbounds_json`，实测 Xray 26.x 0 条弃用/迁移 Warning 且兼容 CI `v25.1.30`；
  - 前端出站表单、详情抽屉与演示 Mock 同步迁移至 `streamSettings.sockopt.domainStrategy`（兼容读取旧字段），非 `freedom` 的 `targetStrategy`、`routing.domainStrategy` 与 `dns.queryStrategy` 保持不变。

---

## v2.8.0 (2026-11) - 双层订阅暴露控制、所见即所得命名引擎与节点配置收束

- **双层正交订阅暴露开关 (`internal/domain`, `internal/adapter/repository`, `internal/service`)**：
  - `Node` 新增 `DirectSubEnabled *bool`（`directSubEnabled`，默认 `true` 兼容历史数据），支持将 GCP 等中转落地节点整机锁死为「仅中转落地」，彻底屏蔽于 `/sub`、单节点分享与 Portal 提取之外，且完全不影响 Agent 心跳、中转配置编译（`extractStaticRelayClients`）与 95% 自动流量熔断保护；
  - `Inbound` 新增 `SubExposed *bool`（`subExposed`，默认 `true` 兼容历史数据），支持单条入站细粒度设为「仅内部中转」，规避 GORM `default:true` 零值覆盖问题。
- **所见即所得命名引擎与导出统一 (`internal/service/sub_service.go`, `internal/protocol`, `internal/sub`)**：
  - 彻底移除后端对远端节点硬编码强塞 `[Region || Name] ` 前缀的逻辑，消除 `[**]直连` 混乱命名；`ExportUserSubscription` 与 `GetUserShareInfo` 收口共用 `buildUserNodeConfigs` 统一管线；
  - 保持默认模板 `{remark}` 所见即所得，新增 `{region}`、`{node}`、`{route}`、`{outbound}` 占位符与空括号/多余分隔符自动归一化，并在导出前新增重名消歧（防 Clash/Sing-box 重名冲突）及 URI Query 元数据防泄露过滤。
- **全站称呼统一、表单防误触收束与模板预览 (`web/`)**：
  - 全站统一称呼为「托管节点 / 节点标识（仅后台管理）」与「订阅显示名称」；`InboundTable` 直接展示订阅显示名称与「公开订阅 / 仅内部中转」徽章；
  - 移除新建 VLESS 入站默认预填的冗余 `🇯🇵 日本原生直连` SubRoute；`InboundFormDrawer` 在 `subExposed === false` 时自动收起外网/分流/用户授权区且保存绝不写入用户表；`UserFormDrawer` 自动剔除内部中转入站；
  - `SettingsView` 新增 `{region}/{node}/{route}/{outbound}` 占位符变量芯片、快捷预设模板与实时预览。

---

## v2.7.5 (2026-11) - 节点安装弹窗单行一键命令体验升级与 heredoc 防冲突加固

- **首次用户单行一键安装体验 (`web/src/views/nodes/components/NodeTokenModal.vue`)**：
  - 节点凭据弹窗首屏默认主推单行可粘贴执行的 `curl -fsSL ... | sudo MASTER_URL='...' AGENT_TOKEN='...' bash` 安装命令（自动进行 Shell 单引号安全转义，随 `Master URL` 与一次性 Token 实时更新），底部主按钮改为一键复制单行命令；
  - 原 70 行完整 systemd 脚本收进默认折叠的「查看完整 systemd 脚本（高级 / 审计）」区域，彻底消除 Windows SSH 终端粘贴多行截断、`exit 1` 踢断会话及嵌套 `EOF` 冲突。
- **脚本防坑与占位符拦截 (`deploy/install-agent.sh`, `internal/service`)**：
  - `deploy/install-agent.sh` 新增对 `<YOUR_NODE_TOKEN>` 占位符的显式拦截，避免误写 `/etc/xray-agent/agent.env`；
  - `RenderInstallScript` 与 `deploy/install-agent.sh` 统一将内部 heredoc 分隔符替换为 `XRAY_AGENT_ENV_EOF` / `XRAY_AGENT_SERVICE_EOF`，同步更新 `README.md` 与单测防回归。

---

## v2.7.4 (2026-11) - Agent 独立安装脚本、非 root 执行加固与双模式部署文档完善

- **Master 内置安装模板与前端防坑加固 (`internal/service`, `web/`)**：
  - `NodeService.RenderInstallScript` 新增 root 权限前置校验（非 root 执行时明确报错提示使用 `sudo bash`），并保持纯净的 GitHub Releases（`AGENT_BIN_URL`）拉取与 `0600` `/etc/xray-agent/agent.env` 安全契约；
  - `NodeTokenModal.vue` 优化 `Master URL` 公网有效 HTTPS 入口提示，并在脚本展示区补充 GCP 等非 root 宿主机使用 `sudo bash install-agent.sh` 执行说明。
- **独立 Agent 部署脚本与双模式文档补全 (`deploy/install-agent.sh`, `README.md`)**：
  - 新增 `deploy/install-agent.sh`（UTF-8 纯 LF），支持 root 校验、`amd64`/`arm64` 自动识别、GitHub Releases 拉取原子安装以及升级时幂等保留既有 `/etc/xray-agent/agent.env` 凭据；
  - 完善 `README.md`，补齐 Master `panel` 二进制前置构建说明，新增「多节点 Agent 部署（`xray-agent`）」章节（Master 一键脚本、独立脚本、云主机零 Agent 入站端口说明、全部启动参数表与排障命令）及 `xray-agent` 编译命令。

---

## v2.7.3 (2026-11) - 远端 Agent 唯一权威配置源、零断流落盘与运行态自愈

- **Master 唯一权威配置源与按需落盘下发 (`internal/domain`, `internal/service`, `internal/agent`)**：
  - 确立 Master SQLite DB 经 `XrayCompiler` 编译的 `cachedNodeSnapshot` 为全集群唯一权威配置源；新增 `FullConfigHash`（完整 `config.json` SHA-256）与可选心跳字段 `diskConfigHash`，当仅发生用户变更或远端磁盘 `config.json` 发生漂移/缺失时由 Master 直接下发完整 `ConfigJSON`，杜绝 Agent 本地拼改 JSON 导致的静态客户端误删风险，并与旧版 Agent / 旧版 Master 保持 100% 双向滚动兼容。
- **Agent 零断流校验落盘与重启免重载 (`internal/agent`, `cmd/agent`)**：
  - `ConfigManager.Persist` 在互斥锁保护下执行 `xray run -test` 校验、`.bak` 备份与原子替换且**不重启 Xray**，彻底修复 gRPC 热更新用户后 `xray.service` 独立重启（或 `geodata_update` 触发重载）导致用户回退丢失的问题。
  - 新增原子持久化 `{spoolDir}/sync_state.json`，`xray-agent` 自身重启时若磁盘配置与 Xray 运行态均已与 Master 一致，不再触发无意义 Xray 重载。
- **跨平台 Xray gRPC 运行态实测与自动自愈 (`internal/adapter/xray`, `internal/agent`)**：
  - 按上游 `XTLS/Xray-core` 线协议扩展 `HandlerService.GetInboundUsers` 与 `StatsService.GetSysStats`（`Uptime`）及 5 种协议账户解码，每轮心跳直接核对 Xray 运行态真实用户与进程 `Uptime`，1 个周期内自动自愈缺失/僵尸/凭证漂移用户并保护 `relay-auto:*@internal`、`*@trojan.local` 静态客户端；遇到旧版 Xray `Unimplemented` 自动优雅降级。
  - 修复 `UserSyncer.AddUser` 误吞 `handler not found` 错误并污染 `applied` 状态的隐患，缺失 handler 时立即触发重载与结构恢复。

---

## v2.7.2 (2026-11) - Agent 安装脚本自动拉取与 Release 多架构二进制发布

- **GitHub Release 补齐 `xray-agent` 产物 (`.github/workflows/release.yml`)**：
  - Release 流水线新增 `xray-agent-linux-amd64` 与 `xray-agent-linux-arm64` 纯 Go 构建任务，自动纳入 `checksums-sha256.txt` 与 GitHub Release 资产列表。
- **Agent 部署脚本自动拉取与预检 (`internal/service`)**：
  - `RenderInstallScript` 新增 `uname -m` 架构自动识别（`amd64`/`arm64`）、缺失 `xray` 核心时的清晰告警提示、以及默认从 GitHub Release（支持环境变量 `AGENT_BIN_URL` 自定义覆盖）通过 `curl`/`wget` 自动下载并原子安装至 `/usr/local/bin/xray-agent`（`0755`），保留 `0600` `/etc/xray-agent/agent.env` + `EnvironmentFile=` 与 `60s` 间隔安全规范。

---

## v2.7.1 (2026-11) - 修复 Xray 26.11+ 下 Clash/Mihomo REALITY ML-KEM 握手超时与订阅模板卫生

- **Clash / Mihomo REALITY 混合后量子握手修复 (`internal/protocol`)**：
  - 在 `AttachClashTLS` 中为所有 REALITY 节点注入 `reality-opts.support-x25519mlkem768: true`，修复 Xray `26.9.8+` / `26.11.9` 强制校验 `X25519MLKEM768` 而 Mihomo 默认将其剥离导致 Clash Verge 订阅全节点 `Timeout` 的问题（兼容旧版 Mihomo，且不改动标准 `vless://` Base64 URI）。
- **Clash 订阅模板卫生改进 (`internal/sub`)**：
  - `AUTO`（`url-test`）测速组自动排除 `127.0.0.1:10000` 虚拟信息节点（公告 / 剩余流量 / 到期时间仅保留在 `PROXIES` `select` 组展示，无真实节点时安全回落 `DIRECT`）；
  - 仅输出 `mixed-port`，移除重复的 `port` 与 `socks-port` 声明，避免原生 Mihomo CLI 启动端口冲突。

---

## v2.7.0 (2026-11) - 多节点托管控制面、异步指令通道、节点运维工作台与全栈稳定性加固

- **多节点控制面与轻量 `xray-agent` 架构 (`internal/agent`, `cmd/agent`, `internal/service`)**：
  - **一主控管多节点**：新增多节点数据模型、SHA-256 Bearer 鉴权同步控制面（`POST /api/agent/sync`）及零重型依赖（无 `gin`/`gorm`/`sqlite`/`telegram`）的独立轻量 `xray-agent` 二进制；支持远端入站、出站、路由、DNS 全量配置编译下发、配置同步状态徽章（`synced`/`pending`/`error`）与自动静态中继凭据注入；
  - **直连节点订阅聚合**：支持在 `/sub` 多格式订阅中按节点聚合远端直连入站、按 UA/Clash 回退导出，并修复远端直连未填 `ExternalPort` 时错落回主控 `443` 的缺陷（改回退至入站自身 `Port`）；
  - **月度双口径配额、分级告警与自动/离线熔断**：引入节点月度流量配额统计（Xray 精确流量 + 离线物理网卡兜底增量）、Telegram 分级预警（预警 / 自动摘流 / 熔断）与 `/nodedrain`、`/noderestore` 指令，以及重启断网时的本地 Spool 幂等补传；
  - **默认心跳与安装安全加固**：统一默认心跳间隔为 `60s`、在线窗口为 `180s`；Agent 安装脚本改用 `0600` 权限 `/etc/xray-agent/agent.env` + systemd `EnvironmentFile=`，消除命令行 `--token` 明文暴露。
- **统一异步 `NodeCommand` 指令通道与稳定性止血 (`internal/service`, `internal/adapter/xray`, `internal/delivery`)**：
  - **异步节点指令状态机**：合并远端按需日志拉取与远端 GeoData 更新为统一 `NodeCommand` 内存 TTL（`180s`）状态机，支持同节点同目标并发去重、跨节点归属 `404` 隔离、HTTP 立即返回（远端 GeoData 返回 `202 Accepted` 彻底脱离 `WriteTimeout=60s`）及前端自动 `2s` 轮询；Agent 改由受控后台协程异步执行并通过 `POST /api/agent/commands/:id/result` 即时上报（失败暂存有界队列随下次心跳补传），零阻塞主心跳循环；
  - **本机 vs 远端 gRPC 硬隔离**：`xray.Manager.AddUser`/`RemoveUser` 拦截 `!inbound.IsLocal()`，彻底根治启用远端入站后主控用户增删改/重置流量及 TG `/adduser` 误调本机 gRPC 触发 Saga 回滚的 P0 故障；
  - **配置一致性与热加载修复**：统一 `NodeService` 快照与 `ConfigView` 预览的 `ensureSubRouteRules` 规范化管道；Raw 保存与快照回滚后自动失效远端缓存，且阻断 Raw 编辑覆盖远端同名 `tag`；远端 Shadowsocks / SS-2022 增量热加载透传 `Method` 修复协议失配；
  - **存储自裁剪与级联清理**：`GORMNodeRepository.Delete` 事务级联删除 `node_traffic_batches` 与 `node_traffic_dailies`；`TrafficSyncJob` 在独立于 `xrayManager` 的后台维护协程每日自动清理 7 天前旧流量批次；节点写接口统一补齐 `RefreshSyncStatus`。
- **控制台交互收敛、节点运维工作台与冗余清理 (`web/`, `deploy/`, `internal/pkg/geodata`)**：
  - **作用域感知全局切换器与防误重启**：全路由显式标注 `meta.nodeScoped`，Global 页隐藏易误导的节点切换下拉，远端节点上下文禁用顶栏/侧栏「重启核心」并切换展示远端状态胶囊；移除 `InboundsView` 冗余本地节点下拉改用轻量「全部节点」开关；`TopologyView` 跳转 `/logs` 携带 `nodeId` 并自动预填远端关键词；
  - **4-Tab 节点运维抽屉 & 单一节点状态源**：合并 `useActiveNode` 与 `useNodes` 消除缓存分叉与重复轮询；在 `NodesView` 新增 `NodeOpsDrawer`（聚合「状态与配额 / 100 行快速日志 / 编译预览 / 远端 GeoData 与部署」），修正心跳文案为 `180s 内` 并补充离线物理网卡流量口径提示；
  - **功能精简与去重**：彻底移除拓扑页「1步发布落地线路」向导；将 GeoData 从 `RoutingView` 剥离（本机维护迁至 `SettingsView` ① 区，远端归入节点运维抽屉）；收敛 3 份字节一致的静态 Portal HTML 为单源 `deploy/cloudflare-pages/portal/index.html`（`_worker.js` 统一改写 4 条 `/portal*` 路径）；收敛后端 `domain.NodeRepository` 与 `RemoteNodeCompiler` 消除运行时类型断言，抽取纯标准库 `internal/pkg/geodata` 共享下载校验原语，并补全前端 Demo Mock `/admin/nodes` 全套路由。

---

## v2.6.10 (2026-11) - 对齐 Xray REALITY 协议机制的域名探测与选站校验强化

- **REALITY 域名探测硬校验补齐 (`internal/adapter/reality` & `internal/domain`)**：
  - **密钥交换曲线硬性校验**：采集 TLS 协商曲线 `CurveID`，强制要求目标站点返回 `X25519` 或 `X25519MLKEM768`，对仅支持 `P-256` 等曲线的目标直接判定为 `error (KEY_EXCHANGE_UNSUPPORTED)`，消除面板报 `ok` 但 REALITY 实际无法握手的假阴性盲区；
  - **系统根证书信任链校验**：利用对端 `PeerCertificates`（含中间证书池）执行 `x509.Verify` 校验证书链，自签名或不可信 CA 证书判定为 `error (CERT_UNTRUSTED)`；
  - **HTTP 重定向与 H2 ALPN 精准识别**：轻量 HTTP 探测保留 `StatusCode` 与 `Location`，检出 `301`/`302`/`303`/`307`/`308` 跳转时给出 `warning (HTTP_REDIRECT)`；区分无 ALPN（`ALPN_MISSING`）与仅支持 `http/1.1`（`ALPN_H2_MISSING`）；
  - **修复裸 IPv6 `dest` 端口拼接**：`BuildRealityCheckItem` 改用 `net.SplitHostPort` + `net.JoinHostPort`，修复裸 IPv6 目标漏拼端口问题。
- **抗探测分级语义与配置防呆 (`internal/adapter/xray` & `web/`)**：
  - **CDN 与高风险域名分级优化**：将 `CDN_DETECTED` 从 `error` 降级为 `warning`（区分“协议不可用”与“ASN 割裂/易触发 WAF 不推荐”），并扩展 CloudFront、Akamai、Fastly 识别；对 `apple`/`icloud` 域名新增 `warning (HIGH_RISK_DOMAIN)`；
  - **禁止 `serverNames` 通配符与表单引导**：配置编译阶段拦截含 `*` 通配符的 `serverNames`；前端入站表单移除 `gateway.icloud.com` 示例，替换为中性示例并补充选站建议（同地区/相近 ASN、非公共 CDN、无跳转、支持 TLS 1.3 + X25519 + H2）。

---

## v2.6.9 (2026-11) - 根治 VLESS Vision 重启覆盖顽疾、流控优先级与启动同步无损统一、前端工程化与无障碍语义增强

- **VLESS Vision 重启覆盖根治与配置同步加固 (VLESS Flow & Config Sync Hardening)**：
  - **剥离编译态顶层 `inbounds[].settings.flow`**：修复重载 `config.json` 时 Xray-core `VLessInboundConfig.Build()` 将顶层 `settings.flow` 自动回填至省略 `flow` 字段（`flow = "none"`）客户端，导致每次重部署或重启面板后用户流控被静默覆盖为 `xtls-rprx-vision` 的顽疾，流控字段严格下沉至 `clients[].flow` 逐客户端编译；
  - **全链路流控优先级契约统一**：统一编译器、gRPC 动态热更新与客户端订阅导出三端的生效优先级为「传输层能力门控 (`VLESS + TCP + TLS/REALITY`) -> 用户显式指定 (`none` / `xtls-rprx-vision` / `xtls-rprx-vision-udp443`) -> 入站默认兜底」，解除入站默认设为 `none` 时无法单用户显式开启 Vision 的限制；
  - **启动同步 (`SyncFromFile`) 无损保留**：修复 `syncFromRawJSONLocked` 在顶层无 `flow` 时反向篡改数据库入站默认流控的缺陷，并在合并磁盘 `streamSettings` 时无损保留面板专属客户端元数据（`realitySettings.{publicKey,fingerprint,spiderX}` 与 `tlsSettings.fingerprint`），防止重启冲刷订阅分享参数；
  - **前端流控回显与提交对齐**：修正入站列表徽标 `getNodeFlow`、入站抽屉 `isTcp` 运算符优先级与 `sanitizeInboundPayload` 默认流控逻辑，与后端契约严格一致。
- **前端工程化、无障碍语义与控制台文案规范 (Web Tooling, A11y & Copy Polish)**：
  - 引入 Prettier + ESLint 扁平配置开发期工具链（`lint` / `format`），统一全量 44 个 Vue SFC 与 20 个 TypeScript 模块的代码风格与块顺序，零运行时依赖增加；
  - 保守增强 UI 原语无障碍与表单语义：为 `Modal` / `Drawer` / `ToastContainer` 补齐 `role="dialog"`、`aria-modal`、`aria-labelledby` 与 `aria-live`，为 `FormField` 建立唯一 ID 的 `for`/`id` 与 `aria-describedby` 关联，补全登录与 2FA 表单 `autocomplete` / `inputmode="numeric"`，并引入标准 `scrollbar-color` 与 `prefers-reduced-motion` 渐进增强；
  - 统一全站克制中文控制台提示语、全角冒号、中英文间距与专有名词写法（保留中性防探测标题外壳），并更新面板 `favicon.svg` 图标。

---

## v2.6.8 (2026-11) - 全栈架构并发清零、批量操作与 SQLite 性能飞跃、网络防线加固与前端瘦身

- **高并发架构一致性与竞态清零 (Concurrency & State Hardening)**：
  - **Xray gRPC 与进程守护零竞态**：重构 `GRPCClient.getClients` 在读锁内原子拷贝客户端句柄，迁移至现代 `grpc.NewClient` 并注入 `keepalive` 心跳保活，彻底根治高并发下 `Close()` 重连时的空指针 Panic 与竞态；收敛 `SystemdSupervisor` 为单一 `RWMutex` 且将外部 `systemctl`/`xray -version` 调用全部移出锁外；
  - **配置双源读写串行化与禁吞错**：为 `ConfigService` 引入业务级互斥锁与 `*Locked` 无死锁内部管线，杜绝并发增删用户与修改出站/路由/DNS 时的更新丢失及重启“已删用户幽灵复活”，并显式传播全部仓储/同步错误；
  - **无状态 uTLS 默认指纹传递**：新增 `InboundToNodeConfigWithDefaultFP` 等无状态转换入口，消除并发拉取订阅时包级全局默认指纹互相污染；
  - **Telegram 客户端竞态消除与限流**：为 Bot 配置 45s 超时客户端，长轮询浅拷贝独立 `pollBot` 挂载上下文取消传输层，并引入容量 8 的消息处理并发信号量。
- **后端、SQLite 与高频操作性能飞跃 (Backend & Storage Performance)**：
  - **批量用户操作提速 10~50 倍**：重构批量续期、批量重置流量、批量启停并新增 `POST /api/users/batch-delete` 批量删除接口，循环内仅同步 DB + gRPC 内存态，末尾统一执行 **1 次** 配置重编译写盘与 `xray -test` 校验，告别 1C1G 小内存机器上的进程 Fork 风暴；
  - **配置单次读盘与日志路径缓存**：单次保存配置从重复读取解析 `config.json` 5 次压缩至 **1 次** 并直接复用原始字节写快照；`ConfigManager` 内存缓存日志文件路径（写配置时自动刷新），消除日志页高频轮询的重复磁盘解析；
  - **订阅接口 SQL 缩减 85% 与按需编码**：`/sub` 单次请求由串行 11~12 次单键查库合并为 1 次 `GetAll` 批量读取，并按客户端请求的 `clash` / `sing-box` / `v2ray` 格式单次编码；
  - **入站 200ms 并发探测与 Hysteria2 修正**：`ListInbounds` 跳过停用节点并改为并发 TCP 探测（支持 `:: -> ::1`），对 `hysteria2` 及纯 UDP `dokodemo-door` 免除无效 TCP 拨号，彻底解决纯 UDP 节点在列表恒显示“离线”的误报；
  - **SQLite 批量原子 UPSERT 与历史表自裁剪**：每日流量同步采用 `clause.OnConflict` 200 条分批原子累加 UPSERT，DSN 启用 `temp_store(MEMORY)` 与 `cache_size(-8000)`；新增 `config_snapshots`（保留最新 100 条）与 `traffic_logs`（自动清理 180 天前记录）容量自裁剪，删除用户时级联清理关联提件码与历史流量日志。
- **网络防线、边缘网关与静态缓存基线 (Network & Edge Security)**：
  - **防伪造头绕过限流与防 OOM**：`GetRealClientIP` 仅在直连对端属于受信代理（回环或配置白名单网段）时才解析转发头，公网直连强制取真实 socket IP，且每个限流分片设 4096 容量硬上限自动淘汰旧桶；
  - **Nginx 四层真实访客 IP 透传与长连接基线**：重构 `deploy/nginx-sample.conf`，为面板分流启用 `proxy_protocol` 还原真实客户端 IP（避免全员坍缩为 `127.0.0.1` 引发连坐误封），同时对 REALITY 分支剥离协议头保持零破坏兼容，补齐 `upstream keepalive 32`、`gzip` 及 Linux BBR/QUIC 缓冲区调优模板 `deploy/99-xray-panel-sysctl.conf`；
  - **REALITY 原生 HTTP/2 探测与边缘流释放**：`DefaultRealityProber` 在协商出 ALPN `h2` 时改用 `x/net/http2` 发送原生二进制请求采集真实响应头，精准识别 Cloudflare CDN 伪装目标；`http.Server` 补齐防 Slowloris 超时基线；Cloudflare Worker/Pages 多源站漫游非命中时立即 `cancel()` 响应流；SPA 静态资源分离 `/assets/*` 永久强缓存（`immutable`）与 `index.html` 协商缓存（`no-cache`），杜绝升级面板后浏览器旧缓存白屏。
- **前端轮询减负与依赖瘦身 (Web Console Polish)**：
  - 卸载未使用的 `pinia` 依赖与冗余 `pnpm-lock.yaml`，精简首屏核心包体积；
  - 修复 `RoutingView` 更新 GeoData 时卸载未清理定时器的泄漏，为仪表盘、日志、用户列表等全部轮询加上 `inFlight` 防重入锁，消除弱网下请求堆积卡顿；
  - `LogsView` 改用响应式视口断点条件渲染（仅挂载桌面表格或移动卡片中的一套）与稳定行 Key，最多减少一半日志 DOM 节点开销。

---

## v2.6.7 (2026-11) - 用户与订阅高可定制化、全链路动态版本号、三栏脉冲连线可视化拓扑与陈年隐患根治

- **三栏动态脉冲连线可视化拓扑中心 (Visual Pipeline Topology Canvas)**：
  - 将 `TopologyView` 重构为对标现代可观测性管线的**左（接入网关）➔ 中（分流通道/路由策略）➔ 右（落地出口）**三栏动态 SVG 贝塞尔连线画布，并保留一键切换回「传统分组池」的双模视图；
  - **全协议路由流向推导引擎 (`useTopologyGraph`)**：同时联动 `/inbounds`、`/outbounds` 与 `/routing`，自动推导 VLESS `SubRoute` 单端口多出口、指定 `inboundTag` 专属路由规则、全局分流规则以及 `Default Fallback` 默认直通兜底链路，让 `socks`、`trojan`、`shadowsocks` 等普通入站也能清晰展现完整流向，实现零孤岛入站与闲置出口智能识别；
  - **动态脉冲粒子与双向悬停溯源 (`useSvgBezier`)**：启用链路呈现虚线导轨 + 从左向右流动的发光脉冲圆点，支持鼠标悬停任意节点时双向 BFS 高亮整条上下游关联链路，并支持原位启停/删除线路、编辑网关/出口及闲置出口「⚡ 1步挂载为线路」；移动端自动降级为紧凑三级流式链路卡片。
- **用户全字段自由定制与热重载安全同步 (User Full Customizability & Hot-Reload Sync)**：
  - 解除编辑用户时的 `Email` 只读限制，支持直接修改用户标识、自定义或一键随机生成 `UUID` 与 `SubToken`；前端随机生成统一采用 128-bit CSPRNG（`crypto.getRandomValues` 生成 32 位十六进制 `SubToken` 与符合 RFC 4122 v4 的安全 `UUID`），与后端 `crypto/rand` 熵强度严格对齐；
  - 当用户的 `Email` 或 `UUID` 变更时，`UserService.UpdateUser` 先以旧快照调用 `RemoveUser(oldEmail)` 精确卸载 Xray 内存态旧凭据，再注入新凭据，并自动联动刷新所有 Inbound `SubRoute.AllowedUsers` 白名单，实现零孤儿凭据残留；
  - 新增 `domain.SupportsDynamicUser` 协议能力判定与 `proxy is not a UserManager` 容错保护：对 `socks`、`http`、`dokodemo-door` 等不支持 Xray gRPC 动态用户管理的入站协议自动旁路放行，彻底解决绑定本地 `socks` 入站时保存或修改用户报错回滚的问题；
  - 新增用户级 `Flow` 策略（`""` 跟随节点默认、`xtls-rprx-vision` 强制开启、`none` 显式禁用流控）及用户备注 (`Remark`) 字段，支持列表徽标展示与关键字搜索；
  - 到期时间支持「设为永不过期」、「按相对天数顺延 (+30/+90/+365天)」与「指定绝对到期日期」三种模式。
- **客户端订阅节点排序、置顶公告与导出参数定制 (Subscription Display & Export Controls)**：
  - `domain.Inbound` 与 `domain.SubRoute` 新增 `SortOrder` 排序权重（数值越小越靠前），确保客户端拉取订阅时节点顺序严格按权重确定性排列；
  - 支持在订阅列表最顶端自动注入虚拟状态提示节点（`📢 公告`、`📊 剩余流量`、`⏳ 到期时间`），支持在「系统设置」中一键开关或配置自定义置顶公告；
  - 支持自定义节点命名模板（`{remark}`, `{tag}`, `{protocol}`, `{port}`, `{index}`）、订阅显示名称 (`Profile-Title`)、更新间隔、全局默认 TLS 指纹、Clash 端口 (`mixed-port`) 与 `allow-lan` 开关；
  - 修复单节点分享链接 (`GetUserShareInfo`) 绕过系统默认 uTLS 指纹 (`sub_default_fingerprint`) 导致手机客户端（如 v2rayNG）始终写死 `fp=chrome` 的问题，并在入站 REALITY / TLS 配置中新增节点级「客户端 uTLS 指纹」覆盖选择器；
  - 修复全协议分享链接 `#` 锚点后缀（URI Fragment）使用 `url.QueryEscape` 将空格编码为 `+` 号导致 v2rayNG / NekoBox 等客户端显示加号的问题，统一改为符合 RFC 3986 的 `%20` 百分号编码。
- **面板版本号全链路动态绑定 (Dynamic Panel Version)**：
  - 新增 `-panel-version` 命令行参数、`PANEL_VERSION` 环境变量及 `-v` / `-version` 版本打印指令，优先级为 `CLI Flag > ENV > ldflags/默认版本`；
  - `/api/service/status` 响应新增 `panelVersion`、`commit`、`buildTime` 字段，移除前端顶栏 `v2.6` 硬编码，桌面端侧边栏与移动端抽屉实时绑定后端版本号。
- **前后端配置失配修复与全协议参数补齐 (Config Compiler & Multi-Protocol Enhancements)**：
  - **修复重启面板后空 Flow (`none`) 自动死灰复燃为 `xtls-rprx-vision` 的陈年缺陷**：修复 `syncFromRawJSON` 在启动同步 `config.json` 时抹除数据库 `inbound.SettingsJSON` 中的 `"flow": "none"` 标记及覆盖 `existingUser.Flow` 策略的问题；并限定仅 `vless` 协议展示流控徽标，消除 `socks` 节点误显 Vision 的问题；
  - **修复删除或改号后 `vlessRoute` 僵尸规则残留问题**：重构 `ensureSubRouteRules`，自动清理已删除/停用/改号的旧 `vlessRoute` 兜底规则，并就地同步最新的 `OutboundTag` 与 `AllowedUsers`；
  - **补齐入站全协议专属设置**：新增 VMess 专属配置卡片（`alterId`、`disableInsecureEncryption`）、Trojan 独立密码支持、Shadowsocks 转发网络 (`tcp,udp`/`tcp`/`udp`) 与 `ivCheck`、Socks UDP 绑定本地 IP (`ip`)、HTTP `allowTransparent` 与 `timeout`、以及 Dokodemo-door 透明代理核心参数 `followRedirect` 与 `timeout`，并在后端注册 `HTTPAdapter` 与 `DokodemoDoorAdapter`；
  - **补齐传输层/出站/路由/DNS 缺失配置**：入站抽屉补齐嗅探 `仅限路由 (RouteOnly)` 开关与 `destOverride` 多选框、`httpupgrade` / `mkcp` 传输层表单、TLS `alpn` 与 Fallback `alpn/path`；出站抽屉补齐 TLS `Fingerprint`、Reality `spiderX`、WireGuard `MTU` / `noKernelTun`；路由抽屉补齐按用户 (`User`) 分流与规则标识 (`Tag`)；
  - **修复 DNS 与 GeoData 配置丢失**：补齐 `XrayDNSConfig` 的 `clientIp`、`disableCache`、`disableFallback`、`hosts` 编译映射；`GeoDataService` 动态读取系统设置中的 `xray_geodata_dir`；
  - **Xray 真实二进制契约验收**：引入官方 Xray-core 真实二进制执行矩阵，验证全协议、传输层、DNS、路由与 gRPC 动态热操作 100% 零报错通过。

---

## v2.6.6 (2026-10) - 修复用户保存异常与虚拟节点转化规范、新增出站日志过滤与核心日志等级、移动端全量响应式适配

- **用户保存与失效 Inbound 移除容错治理 (Idempotent Node Removal)**：
  - 提炼 `isXrayIgnorableRemoveError` 判定，精准识别 `handler not found`、`failed to get handler`、`not found`、`not exist` 等错误；
  - 在用户更新旧标签清理、用户停用时从入站移除、物理删除用户以及 Saga 逆向补偿等链路中，将失效节点或凭据已清理的良性错误作为非致命状态放行并记录 Info 日志，彻底消除了历史失效节点残留导致用户保存报 500 回滚死锁的缺陷；
  - 修复 `UserSubscriptionService.getNodeTags` 空匹配时危险回退全选所有可用节点的隐患，杜绝自动给用户绑定全量入站。
- **单端口多出口 (SubRoute / 虚拟节点) 规范化转换**：
  - 严格限制 SubRoute（虚拟节点）展开仅对 `vless` 协议生效，消灭对 VMess/Trojan 等不支持 UUID 路由隐写的协议生成无效虚假节点的问题；
  - 规范未命名分流线路 fallback 为 `<InboundRemark/Tag> - 线路 #<RouteID>` 确定性命名，消除客户端导入同名冲突；
  - 订阅服务与节点转换器支持按 `route`（RouteID）过滤，并在前端 `SingleSub` 中准确注入 `?tag=<inboundTag>&route=<routeId>` 独立定向订阅链接；
  - 用户表格与抽屉的线路统计统一收敛至服务层，并联动 `CanAccess(user.Email)` 进行真实权限过滤。
- **出站日志过滤与 Xray 核心运行日志等级全栈能力 (Logs & Outbound Filtering)**：
  - 扩展 `domain.LogFilter` 与 `/logs` 接口，支持接收 `outbound` 出口标签与 `level` 日志级别过滤；
  - 在 `log_reader.go` 中实现零堆内存分配（`0 B/op, 0 allocs/op`）的 `matchOutboundTagBytes` 与 `matchLevelBytes` 逆向分块扫描算法；
  - 前端 `LogsView.vue` 访问模式新增“出站 (Outbound)”下拉选择器与点击徽章联动过滤；错误模式切换级别透传至后端加速扫描；
  - 赋予 `XrayCompiler` 并发安全的 `SetLogLevel` / `GetLogLevel`，并在生成 Xray 根配置时动态渲染 `log.loglevel`（支持 warning/info/debug/error/none）；
  - `SettingService` 持久化 `xray_log_level` 并驱动重新编译平滑热更新，启动时自动预载入；前端 `SettingsView.vue` 新增对应配置项。
- **移动端“桌面表格 + 移动卡片流”全量响应式适配 (Mobile UX & Safe Area)**：
  - `UserTable.vue` 新增移动端专用卡片流，支持整卡点击检视、多选复选框防冒泡、实时传输测速、配额进度条、到期状态与快捷操作栏自适应折行；
  - `InboundTable.vue` 新增入站移动端卡片流，直观呈现 Tag、端口、协议流控、REALITY 健康巡检状态与操作组；
  - `OutboundTable.vue` 修复桌面端横向截断问题（改为 `overflow-x-auto`），并补齐移动端出站卡片流；
  - `DashboardView.vue` 与 `UserTrafficModal.vue` 修复小屏溢出，增加自适应水平滚动；
  - `Drawer.vue` 与 `Modal.vue` 的 Footer 底部操作栏引入 CSS `env(safe-area-inset-bottom)`，彻底杜绝 iOS/Android 全面屏手势条遮挡按键。

---

## v2.6.5 (2026-10) - 路由单一事实源重构、跨机节点防截流、把手拖拽与移动端卡片流响应式

- **消灭路由阴阳两套规则与单一事实源重构 (Single Source of Truth)**：
  - 彻底拔除 `compiler.go` 底层遍历入站分流线路隐式追加 Layer 3 规则的历史逻辑；
  - 路由规则除系统核心 `api -> api` 通信保障外，100% 由用户在面板编排的统一规则池唯一决定（所见即所得）；
  - 彻底切断由于 `GetRoutingConfig` 回显编译产物导致前端保存时规则反复回吞、成倍翻倍复制的历史循环死锁；
  - 编译器与服务层均引入连续相同规则的幂等去重保护，自动清洗历史回环累积的堆叠冗余项；
  - 新建入站分流线路默认显式追加至规则表尾部（Tail），保证用户拥有完整的可见性与拖拽优先级编排权。
- **跨机节点隧道分流与防截流治理 (Cross-Node Tunnel Protection)**：
  - 移除 Layer 2 中对 `vlessRoute` 的粗暴静默过滤，忠实编译节点级协议分流；
  - 客户端显式指定跨机节点出口（如 US 出口 `vlessRoute: 2/3`）的流量在入口网关优先匹配直通落地机，彻底避免在 JP 被 `geosite:cn -> warp-out` 提前截胡导致 Google 会话出口分裂、ASN 不一致及风控问题。
- **路由面板交互与移动端卡片流响应式 (UI & Responsive Experience)**：
  - 引入 `GripVertical`（`⋮⋮`）拖拽把手，支持 HTML5 原生拖拽自由重排规则；
  - 规则优先级 `#序号` 徽标支持点击直接弹窗输入目标位次秒级直达调序；
  - 操作区加回尺寸适宜（`h-8 w-8`、图标 `w-4 h-4`）、高反差显色边框（`bg-neutral-800 border border-neutral-600 text-neutral-100`）的上下移动箭头按钮，杜绝小屏挤压；
  - 窄屏设备（`< sm / 640px`）自适应切换为紧凑优雅的卡片流（Card Stack）布局，杜绝横向滚动溢出。

---

## v2.6.4 (2026-10) - 修复入站出站 VLESS TCP 流控关闭持久化、回显及 Xray 内核协议对齐
- **流控状态持久化与回显准确性**：
  - 入站抽屉流控选项规范化为 `none`，彻底移除表单数据清洗中将空流控强制短路覆盖为 `xtls-rprx-vision` 的历史兜底逻辑；
  - 修复重新打开抽屉与协议/传输层联动（`onNetworkChange`、`onSecurityChange`）时丢失关闭状态并意外开启 Vision 的缺陷；
  - 出站表单（`populateOutboundForm`、`buildSettingsJSON`）同步对齐支持稳定关闭与持久化；
- **Xray-core 原生协议规范严格对齐与报错防御**：
  - 修复关闭流控时将内部标识 `"none"` 泄露至 Xray 导致 `VLESS "settings.flow" doesn't support "none"` 的核心校验拦截问题；
  - 严格遵循官方规范：在生成 Xray 核心入站/出站配置时，自动剥离非 Vision 的非法流控字段；
  - 订阅转换与客户端节点导出（`node_converter.go`）严格对齐，关闭流控时不生成 `flow` 参数，不被用户默认 flow 意外覆盖；
- **部署脚本增强**：
  - Windows 原生部署脚本 `deploy.ps1` 与通用脚本 `deploy.sh` 升级支持 3 台节点集群部署（`vps-jp`, `vps-us`, `vps-us2`）。

---

## v2.6.3 (2026-10) - 用户生命周期三态一致性与Saga反向补偿、启动容灾与质量门禁加固
- **用户 CRUD 三态一致性与 Saga 反向补偿机制 (Saga Compensation)**：
  - 彻底清除 `UserService` 中对 `xrayManager` 与 `configSvc` 的静默吞错（`_ =`），异常显式向上层暴露并包裹精准阶段上下文（`%w`）；
  - `CreateUser` 引入反向补偿事务：一旦 Xray 节点注入超时或配置文件落盘失败，立即逆序剔除已挂载节点并调用 `userRepo.Delete` 回滚删除 SQLite 记录，杜绝孤儿账号残留，允许同名邮箱安全重试；
  - `UpdateUser` 引入快照回滚机制：保存修改前只读快照，若运行态刷新或写盘失败，精确恢复 Xray 节点与数据库至快照状态；
  - `ResetSubToken` 引入凭证原子回滚：失败时写回原 UUID 与 SubToken，防止凭证半更新导致客户端断网且无法恢复；
  - 重构 `DeleteUser` 执行顺序为“Xray 热剔除 ➔ 物理文件清除 ➔ 数据库最后提交删除”，保障防撕裂数据安全；
  - 批量操作（`BatchRenew`、`BatchResetTraffic`、`BatchSetStatus`）消除静默 `continue`，使用 `errors.Join` 聚合上报失败项明细。
- **服务启动容灾日志与错误治理**：
  - 消除 `main.go` 启动时 `SyncFromFile` 与 `RecompileAndApply` 的静默吞错，捕获异常并输出结构化 `slog.Error` 关键告警日志，防止服务携带脏配置盲跑。
- **单元测试解耦与故障注入覆盖**：
  - 抽象定义 `ConfigFileSynchronizer` 细粒度接口，解除 `UserService` 对物理配置服务的具体指针强耦合；
  - 构建 Mock Xray 管理器与配置同步器，新增覆盖 Xray 超时、写盘失败与状态回滚断言的 15 项故障注入自动化测试。
- **CI 质量门禁加固与文档精简**：
  - `.github/workflows/ci.yml` 引入 `npm run typecheck`（`vue-tsc --noEmit`）门禁，阻断深层 TypeScript 类型错误；
  - CI 集成测试流程中自动下载安装官方 Linux Xray-core 二进制，激活原本被跳过的真实内核 gRPC 集成测试；
  - 精简 `README.md`，剥离历史更新日志至独立的 `CHANGELOG.md`。

---

## v2.6.2 (2026-10) - 日志解析引擎重构：淘汰全局硬正则与实现零堆分配扫描器
- **淘汰全局硬编码正则表达式**：
  - 移除 `internal/adapter/xray/log_reader.go` 中的重量级 `accessLogRe` 与 `errorLogRe` 正则引擎，消除正则状态机回溯与中间切片分配；
- **高性能纯字节零拷贝解析 (Zero-Allocation Tokenizer / Scanner)**：
  - 重构 `ParseLogLineFast`，直接在 `[]byte` 切片上定位时间戳、来源 IP 与目标地址，消除此前 `string(trimmed)` 完整行拷贝，大幅提升日志逆向检索与过滤吞吐量；
  - 实现基于确定性状态机与游标定位的 `ParseAccessLogLine` 与 `ParseErrorLogLine`，访问日志解析吞吐提升 13.2x，错误日志解析吞吐提升 5.6x；
- **全边缘场景向下兼容**：
  - 完整兼容带/不带毫秒时间戳（`YYYY/MM/DD HH:MM:SS.ms`）、`from ` 客户端前缀、IPv6 方括号端口（`[::1]:port`）、`tcp:` / `udp:` 协议剥离；
  - 完整支持 `[inbound -> outbound]`、`[inbound >> outbound]`（Fallback 兜底）及单 Tag 路由；
  - 错误日志支持日志级别规范化映射（`WARNING` -> `WARN`）、进程 `[PID]` 过滤、SmartTip 智能诊断规则以及特殊 DNS 日志回退。
- **基准测试与性能门禁**：
  - 新增 `BenchmarkParseAccessLogLine`、`BenchmarkParseErrorLogLine` 与 `BenchmarkParseLogLineFast` 基准测试，单次访问日志解析堆分配降至仅保留目标结构体单一对象（1 allocs/op）。

---

## v2.6.1 (2026-10) - 本机免认证代理可观测性重构、日志解析协议升级与时序修复
- **本机免认证代理流量核算与双计防御**：
  - 解耦入站流量与用户归属，移除单租户入站流量强制复制到用户的旧机制，实现原生用户与入站各自独立原子核算，杜绝同轮次双重计算；
  - 遗留 `BoundUserEmail` 标记为 deprecated 仅作向后兼容，移除绑定用户存在性硬校验，避免历史绑定阻塞入站维护；
  - 仪表盘 `totalUp/totalDown` 修正为现存业务入站（含禁用入站，排除管理 `api`）累计总和，彻底拆分主机物理网卡流量与代理流量展示。
- **Xray-core 原生日志解析与分流兼容性增强**：
  - 支持 Xray-core 规则命中（`->`）与默认出口兜底（`>>` Fallback）双重路由标记识别；
  - 兼容现网 Xray-core v26+ 输出的 `from tcp:` / `from udp:` 客户端协议前缀，解决结构化访问记录解析为 0 的缺陷；
  - 支持单标签路由（`[tag]`）与未注册动态 Tag 回显候选。
- **前端控制台时序与状态治理**：
  - 修复 `LogsView.vue` 路由参数 `immediate: true` 监听器在挂载期解构未定义旧状态导致的运行时崩溃；
  - 为 `UserTrafficModal` 补齐即时加载时序与 `Loader2` 骨架状态，解决首次打开弹窗显示空白、需手动切换天数 Tab 的问题；
  - 入站管理视图新增累计上下行流量直观展示，支持一键带参跳转至日志溯源。

---

## v2.6.0 (2026-09) - 架构整理、通用类抽取与 Xray-core 特性扩展性升级
- **统一流配置强类型访问器 (InboundStreamAccessor)**：
  - 抽取 `xray.InboundStreamAccessor`，统一消除配置编译（`compiler`）与 gRPC 动态下发中的重复手写解包；
  - 强类型收敛 Vision Flow 与 Shadowsocks Cipher 提取逻辑，防止非 TCP 传输产生 flow 参数污染；
- **gRPC 账户构建策略中心 (AccountBuilder Registry)**：
  - 抽象策略模式与并发安全注册中心，剥离 `grpc_client.go` 单体大 switch；
  - 支持多协议零侵入注册与独立隔离单测，无缝应对未来 Xray 协议扩展；
- **底层通用密码学基础设施下沉 (internal/pkg/crypto)**：
  - 下沉 Curve25519 密钥生成、公钥推导与 VLESS UUID 路由掩码替换至通用基础设施包，理顺 clean architecture 依赖层级；
- **订阅协议通用原语抽取与瘦身**：
  - 抽取 `ValidateBaseNode`、`AttachClashTLS`、`AttachSingBoxTLS`、`BuildNodeQueryParams` 等通用原语，各协议实现代码量精简 50%+；
- **前端冗余死代码清洗**：
  - 移除前端 `subscription.ts` 中脱节的 `generateNodeLink` 代码，统一以后端分享契约为唯一事实源。

---

## v2.6.0-beta.1 (2026-09) - 控制台现代化重塑、巨石视图解耦与 TypeScript 质量加固
- **前端控制台体系升级与视觉重塑 (Console Redesign)**：
  - 核心设计语言全面转向高密度现代控制台风格，收敛中性语义令牌，剔除冗余渐变；
  - 视图结构重构为“Table-First + 侧边巡检/配置抽屉”模式，提升信息密度与交互效率；
  - 凭据提取 Gateway 与登录视图支持端侧主题自适应与平滑交互。
- **巨石视图拆解与性能按需加载 (Architecture & Performance)**：
  - 沉淀通用 UI 原语组件（`FormField`、`SectionCard`、`Modal`），消除跨视图重复代码；
  - 拆解千行巨石视图 `InboundsView.vue` 与 `UsersView.vue`，转化为清晰的事件/状态调度器；
  - 将重型表单抽屉及弹窗重构为 `defineAsyncComponent` 异步按需加载，隔离第三方重量库，降低首屏 Chunk 体积。
- **用户领域层模型与安全参数清洗**：
  - 抽取 `UserSubscriptionService` 统一收敛 VLESS/VMess/Trojan/Shadowsocks 订阅拼接逻辑；
  - 实现纯函数领域清洗器，严格过滤无意义监控与异构协议参数，杜绝前端浅拷贝提交脏数据。
- **TypeScript 严格约束与 LSP 规范治理**：
  - 前端工程开启 `noUnusedLocals`、`noUnusedParameters` 等严格检查；
  - 修复存量未用变量与类型穿透问题，实现 `npm run typecheck` 零告警、零错误门禁。
- **Cloudflare 多机漫游寻呼网关与多 VPS 弹性调度**：
  - 支持 Cloudflare Worker / Pages 作为统一凭据漫游寻呼网关，穿透真实客户端 IP 并放宽多机漫游兑换限流。

---

## v2.5.0 (2026-09) - SubRoute 节点分流线路细粒度用户权限隔离
- **领域模型与强隔离数据契约**：
  - `domain.SubRoute` 扩展 `AllowedUsers` 字段，实现纯方法 `CanAccess(email)`，缺省/空数组全员开放向后兼容；
  - `XrayRoutingRule` 扩展 `User` 属性，编译器在接入规则中精准注入白名单，物理阻断伪造 `routeId` 越权。
- **展示层双重过滤与授权状态动态联动**：
  - 订阅生成与节点转换依据用户邮箱严格过滤分流线路，全未命中严格下发 0 个节点；
  - 入站管理视图重构授权用户统计逻辑，与当前活跃用户集合实时联动响应；
  - 分流线路管理抽屉支持可视化用户选择、一键全选与全员开放重置。

---

## v2.4.2 (2026-09) - Telegram Bot 交互体验与运维管控能力增强
- 支持 InlineKeyboard 原地无缝刷新、用户启停/重置与快捷开号；
- 优化提示词与缓存前缀配置，提升运维响应速度与操作体验。

---

## v2.4.1 (2026-09) - Reality 伪装域名网络合规性巡检与告警体系
- 支持 TCP 连通性、TLS 1.3 协商、ALPN (h2/http1.1) 支持度自动核验；
- 排查公共 CDN 拦截特征与回落风险，实现证书域名匹配校验与临期 (<7天) 预警；
- 后台 12 小时自适应轻量轮询调度与读写锁缓存，支持面板 API 手动即时触发并联动 Telegram 告警。

---

## v2.4.0 (2026-09) - 架构分层解耦、后端高并发性能加固与前端分包优化
- 前端路由视图全面采用标准 ES 动态懒加载，配置 Rollup 细粒度分包；
- 限流中间件升级为 16 分段哈希互斥锁，降低高频请求锁竞争；
- 日志分页检索引入 `sync.Pool` 缓冲区池化复用；系统看板聚合引入 2 秒 TTL 双检缓存；
- Service 层全面定义消费端 Caller-scoped 接口，解耦具体 Adapter 依赖。

---

## v2.3.1 (2026-09) - 网卡回环过滤、节点流量防清零与移动端历史图表重构
- 重构网卡 I/O 采集算法，过滤回环网卡（lo、loopback）及虚拟/容器网卡；
- 修复入站节点在保存修改基本属性时，因已有计数缺失导致流量被误置零的问题；
- 修复移动端下用户流量历史弹窗超出屏幕与图表重叠错位问题。

---

## v2.3.0 (2026-09) - 纯契约协议解耦、核心依赖精简与 SQLite 存储性能优化
- 自研轻量级 Protobuf/gRPC 协议契约包（`internal/adapter/xray/proto`），剥离 xray-core 运行时依赖树；
- 纯 Go 标准库实现 RFC 6238 TOTP 认证器，替换第三方外部依赖；
- 启用 SQLite WAL 与 synchronous=NORMAL，流量采集同步支持单原子事务批量落盘。
