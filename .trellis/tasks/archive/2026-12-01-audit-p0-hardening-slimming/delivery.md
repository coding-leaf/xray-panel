# Delivery: Phase 0 安全止血、生产缺陷修复与零风险包体瘦身 (`audit-p0-hardening-slimming`)

> 验收角色：独立只读质量验收官（`verifier`）
> 验收日期：2026-12-01
> 总体结论：**PASS（Blocker: 0 / Warning: 3）**

---

## 一、实跑质量门禁与体积实测证据

| 检查项 | 执行命令 | 实测结果 |
|---|---|---|
| 全套工程门禁 | `mise run gate` | **PASS**（`go vet ./...` 8.89s、`go test ./...` 24.46s、`npm run typecheck` 24.55s、`npm run build` 26.31s，全量退出码 0） |
| 竞态检查 | `$env:CGO_ENABLED="1"; mise x -- go test -race ./...` | **PASS**（46.79s，全部有测试包通过，零数据竞态） |
| 前端 Lint / Demo / Prod 构建 | `cd web && mise x -- npm run lint && mise x -- npm run build:demo && mise x -- npm run build` | **PASS**（`LINT=0`、`BUILD_DEMO=0`、`BUILD=0`；最终 `web/dist` 为生产构建） |
| `panel` (Linux amd64) | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 mise x -- go build -trimpath -tags "nomsgpack grpcnotrace" -ldflags="-s -w" -o $env:TEMP\verify-panel-linux .` | **PASS**：`26,763,426 B`（`25.52 MiB`，较基线 `33,112,226 B` / `31.58 MiB` 减少 **-6.35 MB / -19.2%**；临时产物已删除） |
| `cmd/agent` (Linux amd64) | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 mise x -- go build -trimpath -tags "grpcnotrace" -ldflags="-s -w" -o $env:TEMP\verify-agent-linux ./cmd/agent` | **PASS**：`10,068,130 B`（`9.60 MiB`，较基线 `12,476,578 B` / `11.90 MiB` 减少 **-2.41 MB / -19.3%**；临时产物已删除） |
| 前端主包 Mock 剥离 | 实测 `web/dist/assets/js/index-*.js` & `mock-demo-*.js` | **PASS**：主入口 `index-DoVAG5xI.js` 为 `26,014 B`（`25.48 kB` / gzip `8.89 kB`，较基线 `74,863 B` 降 **65.3%**）；`DEFAULT_RAW_STATE\|xray_panel_demo_state` 匹配数 **0**，Mock 逻辑全部隔离至异步分包 `mock-demo-uK5TOw7R.js`（`52,506 B` / `51.72 kB`） |
| Spec 与测试审计 | `tlx spec check` & `tlx diff-tests` | **执行完成**：7 个 scoped Spec 正常标脏待同步；4 个修改的既有测试文件经人工复核均无断言削弱 |

---

## 二、对照 `plan.md` 逐项走查结果

### A. 安全与信任边界止血
1. **High-1 + Perf P0-1 (`ApplyNodeTrafficBatch` & `BatchSyncTraffic`) — PASS**
   - `internal/adapter/repository/node_repo.go` 事务内一次性查询 `nodeID` 所属入站，仅放行归属于 `nodeID` 启用入站授权用户的流量增量，忽略越权/未知 `email` 并记录 `slog.Warn`；
   - `internal/adapter/repository/traffic_batch_helper.go` 抽取共享 `batchIncrementTraffic` 与 `findUsersByEmailsChunked`（每批 200 条 `CASE ... WHEN ... WHERE ... IN (...)`），同步优化 `node_repo.go` 与 `user_repo.go`（`BatchSyncTraffic`）。
2. **High-2 1A 核心路径只读锁定（含旧版直接升级与相对路径兼容）— PASS**
   - `internal/config/config.go` 新增 `-xray-geodata-dir` / `XRAY_GEODATA_DIR` 及 4 项显式覆盖标志位；`ApplyLegacyCorePaths` 在启动期优先采用显式 CLI/Env，未显式传入时读取旧版 DB 非空值做控制字符/systemd 服务名合法性校验与 `filepath.Clean` 归一化并打印 `slog.Warn`；
   - `main.go` 启动期注入不可变路径与 `LegacyPathKeys`；`internal/service/setting_service.go` 运行期静默忽略 `jwt_secret` 及 4 项路径键（兼容旧表单提交），显式返回 `settingRepo.Set` 持久化错误，并对 `tg_bot_token` 返回 `********` 脱敏占位且支持回传原样保留/清空；
   - `internal/service/geodata_service.go` 锁定启动期 `geoDataDir`；
   - `internal/service/log_service.go` 基于 `filepath.Dir(configPath)` 解析相对日志路径，拒绝控制字符、`..` 路径穿越与符号链接越界，限定白名单根目录及可选 `PANEL_ALLOWED_LOG_DIRS`；
   - `web/src/views/SettingsView.vue` 将 4 项路径改为 `readonly` 展示并提示对应环境变量、展示 `legacy_path_keys` 迁移告警条、保存时过滤只读键、`tg_bot_token` 改 `type="password"` 且新密码校验对齐 `8~72` 字节。
3. **Med-3 / Med-4 / Med-5 & Low-6 / Low-7 — PASS**
   - `internal/pkg/clientip/clientip.go` 与 `internal/delivery/http/middleware/limiter.go`：`GetRealClientIP` 默认优先 `X-Real-IP` -> `X-Forwarded-For`，仅 `PANEL_TRUST_CF_HEADER=true` 时优先 `CF-Connecting-IP`；抽共享 `ResolveRequestOrigin` 仅对受信代理采信转发头并校验 Host 安全性；`handler_auth.go` 审计 IP 统一改用 `middleware.GetRealClientIP(c)`；
   - `internal/delivery/http/router.go` 全局注入 `X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 及兼容 SPA/Tailwind/二维码的 `Content-Security-Policy`；
   - `internal/adapter/reality/prober.go` 与 `internal/adapter/xray/compiler.go`：拨号 `Control` 钩子阻断私网/环回/链路本地/CGNAT/未指定 IP（保留 `AllowPrivate` 字段供本地 `httptest` 单测），拒绝 `dest`/`serverNames` 空白与 CRLF；
   - `internal/service/auth_service.go` 强制 `8 <= len(newPassword) <= 72` 返回 `400`；`internal/delivery/http/error_response.go`、`handler_sub.go` 及各管理端 Handler 500 分支记录 `slog.ErrorContext` 并脱敏返回（`RollbackSnapshot`/`DeleteInbound` 补齐 `404` 映射）。

### B. 生产缺陷与测试止血 — PASS
1. **Telegram `user:toggle` 清零配额修复**：`internal/service/user_service.go` 新增 `SetUserEnabled` 复用 `preserveUserUpdateDTO` 保留原字段，`internal/adapter/telegram/bot.go` 改调 `SetUserEnabled`，`bot_test.go` 补充真实 SQLite + `UserService` 联调单测 `TestBotHandler_UserToggle_PreservesQuotaAndMetadata_RealUserService`。
2. **本机入站 CRUD Saga 回滚 + `DeleteInbound` 级联清理**：`internal/domain/user.go` 抽取 `FilterDeletedInboundTags`；`internal/service/config_service.go` 为 `CreateInbound`/`UpdateInbound`/`DeleteInbound` 补齐 `createCompensatingContext` 反向回滚；`DeleteInbound` 同步清理关联用户 `InboundTags`/`InboundTag`；`ensureSubRouteRules` 修复清理已删入站残留僵尸 `VlessRoute` 规则。
3. **`router_protection_test.go` 假阳性修复**：注入真实 `AuthHandler` 并改用 `t.Fatalf` 硬断言 `400`。

### C. 零风险包体瘦身与前端止血 — PASS
1. **构建流水线**：`.github/workflows/ci.yml`、`.github/workflows/release.yml`、`deploy.sh`、`deploy.ps1`、`mise.toml` 均已补齐 `-trimpath` 与对应 `-tags nomsgpack grpcnotrace` / `grpcnotrace`。
2. **Mock 动态懒加载与隔离**：新增 `web/src/mock/env.ts`；`api/index.ts`、`router/index.ts`、`App.vue`、`LoginView.vue` 移除静态 `../mock` 导入改为按需动态 `import`；`mock/index.ts` 补齐 `/outbounds`/`/routing`/`/dns` 的 `?nodeId=` 隔离与脱敏/只读/改密规则对齐。
3. **死代码与版本冗余清理**：删除零引用 `web/src/views/nodes/components/NodeOpsDrawer.vue`（-1420 行）；`web/src/App.vue` 移除 `package.json` 导入。

---

## 三、测试断言审计（`tlx diff-tests`）

`tlx diff-tests` 标出 4 个既有测试文件存在删改行，逐一核对确认**无任何断言削弱**：
1. `internal/adapter/repository/user_repo_test.go`：仅在 `TestUserRepo_BatchSyncTraffic_MultiBatchUpsert` 扩展补充 `inDeltas` 批量入站更新断言，原有用户断言完整保留。
2. `internal/delivery/http/middleware/limiter_test.go`：将原 `CF-Connecting-IP` 无条件优先测试拆分为“默认优先 `X-Real-IP`”与“`PANEL_TRUST_CF_HEADER=true` 优先 `CF-Connecting-IP`”双用例，并新增 `TestResolveRequestOrigin`。
3. `internal/delivery/http/router_protection_test.go`：移除原 `t.Logf` 伪断言改为 `t.Fatalf` 硬断言并注入 `AuthHandler`，同时新增 `TestRouter_SecurityResponseHeaders`。
4. `internal/service/setting_service_test.go`：按 1A 策略将 `TestSettingService_UpdateSettings_ReloadsComponents` 的“允许运行时重载路径”旧断言更新为“禁止运行时覆写/重载 4 项核心路径”，并新增 `TestSettingService_MasksBotTokenAndReturnsPersistErrors`。

---

## 四、Spec 标脏摘要（`tlx spec check`）

`tlx spec check` 报告以下 7 个 scoped Spec 因关联实现变更标脏，待收尾阶段通过 `tlx-sync-spec` 同步：
- `.trellis/spec/backend/database-guidelines.md`（`traffic_batch_helper.go`、`node_repo.go`、`user_repo.go`）
- `.trellis/spec/backend/index.md`（`config.go`、`main.go`、`domain/user.go`、`router.go`、`limiter.go`、`error_response.go`、`handler_*.go`）
- `.trellis/spec/backend/quality-guidelines.md`（`clientip.go`、`prober.go`、`bot.go`、`compiler.go`、`config_parser.go`、`*_service.go`）
- `.trellis/spec/frontend/api-and-dataflow.md`（`api/index.ts`、`mock/env.ts`、`mock/index.ts`、`mock/storage.ts`）
- `.trellis/spec/frontend/components-and-routing.md`（`router/index.ts`、删除 `NodeOpsDrawer.vue`）
- `.trellis/spec/frontend/index.md`（`App.vue`、`vite.config.ts`）
- `.trellis/spec/frontend/quality-guidelines.md`（`LoginView.vue`、`SettingsView.vue`）

---

## 五、非阻塞 Warning 与 0.1% 风险自白

1. **[Warning 1] `LogService` 白名单包含 `os.TempDir()`**：`internal/service/log_service.go` 的 `buildAllowedLogRoots` 为兼容单元测试使用 `t.TempDir()` 将 `os.TempDir()` 列入允许根目录；若 Linux 宿主机 `/tmp` 存在未受控敏感临时文件且已认证管理员将 `config.json` 日志路径指向 `/tmp/*`，仍可被面板读取/截断（已阻断 `/etc` 等系统目录与任意路径穿越，风险可控；后续可改为仅在测试中通过 `PANEL_ALLOWED_LOG_DIRS` 或导出 helper 注入临时目录）。
2. **[Warning 2] `web/` 全量 `npm run format:check` 未在本轮全库清零**：`fe-slim-fixer` 仅对本次修改文件做 Prettier 检查，仓库内既有未触碰文件仍有历史格式差异（不影响 `lint`/`typecheck`/`build`/`mise run gate`）。
3. **[Warning 3 / 0.1% 风险自白] UI 真实浏览器交互与部分边缘场景**：
   - 本轮未在无头/真实浏览器中点击渲染 `SettingsView.vue` 及 `?mock=true` 节点切换页面（CSP 头兼容性、前端只读提示与 Demo 模式节点隔离仅基于静态源码走查、`vue-tsc`/`eslint`/`vite build`/`vite build --mode demo` 与后端 `TestRouter_SecurityResponseHeaders` 验证）。
   - `DeleteInbound` 清理关联用户标签逐条 `userRepo.Update`（若规模较大且中途单条失败，依赖逐条补偿恢复）；`go test ./...` 与 `go test -race ./...` 在无改动包上复用了 Go 构建缓存。
