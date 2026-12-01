# Plan: Phase 0: 安全止血、生产缺陷修复与零风险包体瘦身

## 给人看（确认后再动工）

### 1. 改动链路图

```mermaid
flowchart LR
    subgraph Security["安全与信任边界止血"]
        A1["Agent /sync 流量上报"] --> B1["节点授权用户归属过滤 + 分批 CASE UPDATE"]
        A2["POST /api/settings & /config/save"] --> B2["锁定核心路径只读 + 受控日志目录校验"]
        A3["HTTP 入口 / Reality 探测"] --> B3["安全响应头 + 代理头可信校验 + SSRF/CRLF 阻断"]
    end

    subgraph Bugs["生产缺陷与测试止血"]
        C1["Telegram user:toggle"] --> D1["保留用户配额/到期时间等原字段（局部更新）"]
        C2["本机入站 CRUD"] --> D2["Saga 反向补偿回滚 + 删入站级联清标签与僵尸 VlessRoute"]
        C3["router_protection_test"] --> D3["注入完整 AuthHandler + 硬断言 10MB 拒收"]
    end

    subgraph Slim["零风险包体瘦身与死代码清理"]
        E1["CI/Release/构建脚本"] --> F1["统一 -tags nomsgpack,grpcnotrace (-6.13 / -2.30 MiB)"]
        E2["web/src/mock 静态导入"] --> F2["抽 mock/env.ts + 动态懒加载 (主包 -67%) + 补 nodeId 隔离"]
        E3["孤儿文件 NodeOpsDrawer.vue"] --> F3["零引用移除 (-1420 行)"]
    end
```

### 2. 行为变化表

#### A. 安全与信任边界
| 场景 | 改动前 | 改动后 |
| :--- | :--- | :--- |
| 远端 Agent 上报用户流量 | 按 `email` 无条件累加全网任意用户流量，受损单节点可触发全网用户配额断网 | 仅累加归属于当前 `nodeID` 启用入站的授权用户流量，越权 `email` 丢弃并记录告警；同事务改为分批 `CASE` 批量更新 |
| 管理员通过 Web 设置修改 Xray 二进制/配置/服务名/GeoData 路径 | `/api/settings` 允许任意写入并直接传入 `exec.Command` / `ReadRawConfig` / `systemctl` | **已拍板 1A（含旧版本直接升级兼容）**：运行时 `/api/settings` 彻底禁止写入 `xray_bin_path`、`xray_config_path`、`xray_service_name`、`xray_geodata_dir`（前端只读展示并提示环境变量/启动参数）；启动阶段支持平滑兼容旧版升级（显式 CLI/Env 优先，否则沿用启动前已落库的旧版配置并归一化相对路径且打 `slog.Warn` 迁移提示）；`/api/logs` 与 `/api/logs/clear` 校验路径边界并拒绝符号链接与路径穿越 |
| 反代部署下的限流、审计 IP 与订阅/脚本 Host 拼接 | 无条件优先信任 `CF-Connecting-IP`（单头可绕过登录/取件限流）及 `X-Forwarded-Host`；审计 IP 与限流口径不一致 | 默认优先反代覆写的 `X-Real-IP` / `X-Forwarded-For`（仅显式启用 CDN 模式时采信 `CF-Connecting-IP`）；仅对受信任代理采信转发 Host/Proto；审计统一使用 `GetRealClientIP` |
| 面板浏览器访问响应头 | 无 `CSP` / `X-Frame-Options` / `nosniff` / `Referrer-Policy` | 全局注入基础安全响应头（防点击劫持与 MIME 嗅探，兼容现有 SPA 与静态资源） |
| Reality 伪装域名探测 | 允许拨号环回/内网/云元数据 IP；`serverName` 未过滤 `\r`/`\n` | 拨号钩子阻断私有/环回/链路本地网段；编译与探测严格拒绝 `serverName`/`dest` 中的 CRLF 与空白 |
| Telegram Token 回显、改密长度校验与错误响应 | `GET /api/settings` 明文返回 `tg_bot_token`；改密无长度限制（>72B 返 500）；`/sub/:token` 及多处 500 直出 `err.Error()` | `tg_bot_token` 脱敏占位返回且前端改 `password` 输入框；后端强制 `8 <= len <= 72` 返 400；未知/内部 500 错误统一日志记录并脱敏返回 |

#### B. 生产缺陷与测试止血
| 场景 | 改动前 | 改动后 |
| :--- | :--- | :--- |
| Telegram 内联按钮禁用/启用用户 | 调用 `UpdateUser` 时非指针零值覆写，导致用户流量配额、到期时间、重置日与 IP 限制全部清零 | 保留用户原有全部非变更字段，仅翻转 `Enabled` 状态，并补充真实 `UserService` 联调单测防回归 |
| 本机入站创建/更新/删除编译或校验失败 | 先落库后重编译且无补偿，失败后 DB 残留脏记录/误删记录致后续操作连环报错 | 遵循三态 Saga 铁律：失败时使用独立超时上下文反向回滚 DB，并记录补偿告警 |
| 删除本机入站 | 用户的 `InboundTags` 残留旧 tag；被删入站的 `VlessRoute` 兜底路由规则永久滞留 | 删除入站时同步清理关联用户的 `InboundTags`/`InboundTag` 并清除已删除入站的僵尸 `VlessRoute` 规则 |
| 10MB 请求体上限防护单测 | `AuthHandler` 为 `nil` 且失败分支仅 `t.Logf`，测试永不失败 | 注入真实 `AuthHandler` 并在超限未拒收时 `t.Fatalf` 硬失败 |
| `SettingService.UpdateSettings` 写库/刷新 Bot 失败 | `_ = ...` 静默丢弃错误并返回 200 | 显式返回持久化错误；Bot 热刷新失败明确返回或记录 `slog.Warn` |

#### C. 零风险包体瘦身与前端止血
| 场景 | 改动前 | 改动后 |
| :--- | :--- | :--- |
| CI/Release 与本地脚本构建 Go 二进制 | `release.yml`/`ci.yml` 缺 `nomsgpack`，全链路缺 `grpcnotrace`（`panel` 31.58 MiB，`agent` 11.90 MiB） | 全链路统一 `-tags "nomsgpack grpcnotrace"`（`panel` 降至 ~25.45 MiB / `-19.4%`，`agent` 降至 ~9.60 MiB / `-19.3%`） |
| 生产模式加载前端主包 | `web/src/mock/` 静态打入主入口 `index-*.js`（占 67% / ~50 KB），且 Mock `/outbounds`/`/routing`/`/dns` 缺 `?nodeId=` 隔离 | 抽离轻量 `mock/env.ts`，仅在 Mock/Demo 激活时动态 `import('../mock')`（主包首屏 JS 降 ~67%），补齐 Mock 节点作用域隔离；保留 `?mock=true` 与 `demo` 构建完整可用 |
| 孤儿组件与版本导入 | 1,420 行零引用 `NodeOpsDrawer.vue` 滞留仓库；`App.vue` 冗余导入 `package.json` | 删除 `NodeOpsDrawer.vue`；`App.vue` 统一改用 `import.meta.env.VITE_APP_VERSION` |

### 3. 不动区与能力边界、风险与取舍
- **不动区与能力边界**：
  - 本任务（Task 1）**不实施** SQLite 读写分离池、`ConfigService`/`MonitorService` 锁重构、Agent 稳态 `fsync` 优化（归入 Task 2）；**不实施**前端 8 大千行巨石拆解（归入 Task 3）；**不实施**后端 7 大巨石拆文件与 `go:embed` 预压缩（归入 Task 4）；**不替换** `gin` 框架与 `modernc.org/sqlite`。
  - 保持全部既有 HTTP API 路径、成功响应结构及历史专用响应例外（Reality `code/msg/data`、`/logs/clear` `success`、`/agent` `status: ok`、`/sub/:token` 纯文本）向后兼容。
- **1A 旧版本直接升级与相对路径兼容设计（已核对 `main.go`/`config.go`/`setting_service.go`/`geodata_service.go`）**：
  - **新增启动配置**：`internal/config/config.go` 补齐 `-xray-geodata-dir` / `XRAY_GEODATA_DIR`，并追踪 `xray_config_path`/`xray_bin_path`/`xray_service_name`/`xray_geodata_dir` 是否由 CLI/Env 显式指定。
  - **启动期平滑兼容旧版 DB**：未显式传入 CLI/Env 时，若数据库 `settings` 表已存有旧版本留下的 `xray_geodata_dir`（及非空旧版路径项），仅在**启动初始化阶段**读取一次、通过基础合法性校验（拒绝控制字符、服务名限定合法 systemd 字符集）并规范化相对路径后继续生效，同时打印 `slog.Warn` 提示运维迁移至环境变量/启动参数，避免老用户升级后 GeoData 或路径突然失效。
  - **运行期彻底只读**：`POST /api/settings` 忽略这 4 个只读键的写入请求（既不落库也不调用 `configMgr/supervisor.UpdateConfig`，且不对仍提交全量表单的旧版前端/缓存页面报 400 破坏其他设置保存）；`GET /api/settings` 始终返回启动期生效的真实值；`GeoDataService` 改用启动期不可变目录。
  - **相对路径与日志目录兼容**：保留默认/便携式相对路径（如 `config.json`、`logs/access.log`）可用性；`LogService` 将 `log.access`/`log.error` 相对路径按配置文件所在目录解析并校验白名单根目录（`/var/log/xray`、`/var/log`、配置目录、`logs/` 及可选 `PANEL_ALLOWED_LOG_DIRS`），同时阻断 `..` 穿越与符号链接越界，防止 `/etc/shadow` 等任意文件读取/截断。
- **自检（会破坏什么 / 最高风险 / 是否过度设计）**：
  - **潜在破坏点**：① 依赖 Web 界面现场修改路径的老用户升级后将无法在网页端改路径（但启动期沿用旧 DB 配置不断服）；② `CSP` 策略须放行 `style-src 'self' 'unsafe-inline'` 与 `img-src 'self' data: blob:` 以免破坏 Tailwind/Vue 样式与二维码；③ `DeleteInbound` 级联清理用户标签需配合前置快照，防止编译失败回滚时丢失用户原标签。
  - **最高风险步骤**：1A 启动期旧版 DB 兼容 + `LogService` 路径白名单（须确保现有相对路径部署与全部单测零回归），以及 `DeleteInbound` 级联清理 + Saga 补偿。
  - **是否过度设计**：否。全部项均为已证实漏洞、真实数据破坏 Bug、假阳性测试或低成本瘦身，无提前抽象。

### 4. 验收证据（Proof）
- **命令验证**：
  - `mise run gate`（Go test + vet + 前端 typecheck + build）全部通过；
  - `CGO_ENABLED=1 mise x -- go test -race ./...` 零竞态通过；
  - 实测 `-tags "nomsgpack grpcnotrace" -ldflags="-s -w" -trimpath` 构建 `panel` 与 `cmd/agent` 体积，确认较基线分别减少 ~6.1 MiB / ~2.3 MiB；
  - 核查 `web/dist/assets/js/index-*.js` 不再包含 `DEFAULT_RAW_STATE`/`handleMockRequest`，且 `cd web && mise x -- npm run build:demo`、`npm run format:check`、`npm run lint` 全部通过；
  - `tlx spec check && tlx diff-tests` 零未确认标脏 Spec、零已有断言削弱。
- **视觉/交互验证**：
  - 检查设置页（`SettingsView.vue`）系统路径只读提示与 `tg_bot_token` 密码掩码交互无异常；
  - 验证生产模式与 `?mock=true` Demo 模式均可正常登录与按节点切换 `/outbounds`、`/routing`、`/dns`。

---

## 给 AI 看（执行、关联与接力）

### 改动清单与顺序
1. **缺陷修复与测试先行（先写复现失败测试）**：
   - `internal/adapter/telegram/bot.go`、`internal/service/user_service.go`、`internal/adapter/telegram/bot_test.go` — 修复 `user:toggle` 零值覆写配额/到期时间（增加局部开关方法或先读后改/指针化字段，并用真实 `UserService` 验证）。
   - `internal/service/config_service.go`、`internal/service/config_service_test.go` — 为 `CreateInbound`/`UpdateInbound`/`DeleteInbound` 补充 Saga 补偿回滚；`DeleteInbound` 级联清理用户 `InboundTags` 与被删入站僵尸 `VlessRoute` 规则。
   - `internal/delivery/http/router_protection_test.go` — 注入 `AuthHandler` 并将 10MB 拒收改为硬断言。
2. **安全止血 + 批量流量 UPDATE 合并改造**：
   - `internal/adapter/repository/node_repo.go`、`internal/adapter/repository/user_repo.go`、`internal/service/node_service.go` — `ApplyNodeTrafficBatch` 校验 `email` 归属当前 `nodeID` 授权入站，并改为分批 `CASE` 批量 `UPDATE`（同步批量化 `BatchSyncTraffic`）。
   - `internal/service/setting_service.go`、`internal/service/log_service.go`、`internal/delivery/http/handler_setting.go`、`web/src/views/SettingsView.vue` — 按用户拍板策略加固 `xray_bin_path`/`xray_config_path`/`xray_service_name`/`xray_geodata_dir` 与日志路径校验，`tg_bot_token` 脱敏返回，消除 `setting_service.go` 静默吞错。
   - `internal/delivery/http/middleware/limiter.go`、`internal/delivery/http/handler_{auth,node,ticket,sub,inbound,config,user}.go`、`internal/delivery/http/router.go`、`internal/service/auth_service.go` — 修复 `CF-Connecting-IP` 优先级与受信任代理 Host/Proto 提取；审计 IP 统一 `GetRealClientIP`；全局注入安全响应头；后端改密长度校验 `8..72`；错误响应脱敏与状态码修正。
   - `internal/adapter/reality/prober.go`、`internal/adapter/xray/compiler.go` — 拨号 `Control` 钩子阻断私网/环回/元数据 SSRF；拒绝 `serverName`/`dest` 中 CRLF/空白。
3. **零风险包体瘦身与前端止血**：
   - `.github/workflows/release.yml`、`.github/workflows/ci.yml`、`deploy.sh`、`deploy.ps1`、`mise.toml` — 统一补齐 `-tags "nomsgpack grpcnotrace"`。
   - `web/src/mock/env.ts`（新建）、`web/src/api/index.ts`、`web/src/router/index.ts`、`web/src/App.vue`、`web/src/views/LoginView.vue`、`web/src/mock/index.ts` — 抽离 `isMockMode()`，动态按需 `import('../mock')`，补齐 `/outbounds`/`/routing`/`/dns` 的 `?nodeId=` 隔离；`App.vue` 移除 `package.json` 导入。
   - `web/src/views/nodes/components/NodeOpsDrawer.vue` — 删除零引用死代码。

### 关联 Spec / Skill / Research
- Spec（`tlx spec match` 命中 + 全局横切）：
  - `.trellis/spec/backend/database-guidelines.md`
  - `.trellis/spec/backend/index.md`
  - `.trellis/spec/backend/quality-guidelines.md`
  - `.trellis/spec/backend/error-handling.md`
  - `.trellis/spec/backend/logging-guidelines.md`
  - `.trellis/spec/frontend/api-and-dataflow.md`
  - `.trellis/spec/frontend/quality-guidelines.md`
  - `.trellis/spec/guides/cross-layer-thinking-guide.md`
  - `.trellis/spec/guides/code-reuse-thinking-guide.md`
- Skill：`.agents/skills/tlx-plan/SKILL.md`、`.agents/skills/tlx-verify/SKILL.md`、`.agents/skills/tlx-sync-spec/SKILL.md`
- 调研记录：主会话 Artifact `xray_panel_audit_report.md`（6 路 Gemini 4 Hydrogen 只读审查与核验结论）

### Handoff 快照
- **当前环节**：`building`（编码与独立只读 `tlx-verify` 已全部 PASS，等待用户审阅 `delivery.md`、同步标脏 Spec、提交并归档）
- **已确认决策**：1A（运行时核心路径只读锁定 + 启动期兼容旧版 DB/相对路径平滑升级）；2A（4 期拆分，当前仅完成 Task 1）；3A（Swarm 并行编码 + 独立核验）
- **关键文件**：`.trellis/tasks/2026-12-01-audit-p0-hardening-slimming/plan.md`、`.trellis/tasks/2026-12-01-audit-p0-hardening-slimming/delivery.md`
- **下一步**：新会话运行 `tlx task use audit-p0-hardening-slimming` → 如需同步 7 个标脏 Spec 执行 `tlx-sync-spec` → 提交业务代码并 `tlx task archive audit-p0-hardening-slimming` → 按需开启 Task 2 (`perf-concurrency-and-agent-io`)
