# Plan: 代理出站扁平化（切片 1B：编译期自愈兼容层、CI 升 v26.12.22 与废弃日志）

## 本片目标与改动（仅 1 个可独立验证的最小闭环）

接续已归档的切片 1A（前端与 `node_relay` 双兼容读 + 前端扁平写），本片完成 P0 闭环的后端编译自愈兼容层、CI 升级至 `Xray-core v26.12.22` 真机验证及 `CHANGELOG.md` 废弃警告，确保 Master 与多台 Agent（`Xray-core >= v26.9.9` 至 `v26.12.22`）面对存量旧 `vnext`/`servers` 配置均可在编译期无损自愈并通过 `v26.12.22` `xray run -test` 实测。

- **新增编译期可回滚兼容层**（新增 `internal/adapter/xray/outbound_normalize.go`、修改 `internal/adapter/xray/compiler_outbound_routing.go`）：
  - 在 `compileOutbound` 执行 VLESS `flow` 清洗与 Mux Vision 互斥判定**之前**调用 `normalizeProxyOutboundSettings(tag, protocol, settingsStr)`，覆盖 6 种代理协议（`vless`/`vmess`/`trojan`/`shadowsocks`/`socks`/`http`）。
  - **严格互斥扁平与旧嵌套分支 + 大小写不敏感剥离**：
    - 以顶层非空字符串 `address` 判定是否已为扁平格式；无论扁平还是嵌套，**大小写不敏感**删除全部 `vnext`/`servers` 键（含 `null` / `[]`，防止 Go `json.RawMessage` 在 `v26.12.22` 触发 `PrintRemovedFeatureError`）。
    - 检测到旧 `vnext`/`servers` 时，自动提取 `[0]`（及 `users[0]`）展开为 `v26.12.22` 规范扁平字段，并记录脱敏 `slog.Warn`（仅输出 `outbound_tag`、`protocol`、`legacy_field`、`entry_count`，严禁日志泄露密码/UUID/IP）；若旧数组长度 `>1`（`vnext`/`servers`/`users`），额外输出截断告警并保留 `[0]` 防升级启服炸裂。
    - 按 6 协议精确对齐 `v26.12.22` 结构体：
      - `vless`：提取 `address`/`port`/`id`/`encryption`（有 `users[0]` 但缺省 `encryption` 时兜底 `"none"`，避免 `parseVLESSEncryption` 报错，保留自定义后量子串）、`flow`（嵌套 `users[0].flow` 为空时兼容继承顶层非空 `flow`，再交由下游清洗 `"none"`），保留 `level`/`email`/`seed`/`reverse`/`testpre`/`testseed`/`multiplex` 等扩展键；
      - `vmess`：提取 `address`/`port`/`id`/`security`，保留 `level`/`email`/`experiments`/`multiplex`，删除已废除的 `alterId`；
      - `trojan`：提取 `address`/`port`/`password`，保留 `level`/`email`，删除 `#7505` 移除的 `flow`；
      - `shadowsocks`：提取 `address`/`port`/`method`/`password`，保留 `level`/`email`，清理已移除旧键（`ivCheck`/`uot`/`UoTVersion`/`ota`）；
      - `socks` / `http`：提取 `address`/`port`，仅当 `users[0].user`（或顶层 `user`）非空时写入 `user`/`pass` 并保留 `level`/`email`，`http` 保留顶层 `headers`；删除嵌套 `users`。
  - 改进 `compileOutbound` 中的 VLESS Vision 判定，改为解析扁平后 JSON 的 `flow` 字段（替代脆弱子串匹配），同时不改写非合法 JSON 时的既有错误边界。
- **CI / Release 升至 `Xray-core v26.12.22`**（`.github/workflows/ci.yml`、`.github/workflows/release.yml`）：
  - 将 `XRAY_VER` 从 `v26.11.9` 升至 `v26.12.22`；将 `ci.yml` 下载命令 `curl -sSL` 对齐 `release.yml` 改为 `curl -fsSL` 防 404 静默跳过。
- **变更日志与 Spec 同步**（`CHANGELOG.md`、`.trellis/spec/backend/xray-and-protocol.md`、`.trellis/spec/frontend/api-and-dataflow.md`）：
  - 在 `CHANGELOG.md` 顶部增加 `## Unreleased (2026-12)` 条目，明确记录：代理出站扁平化兼容 `Xray-core v26.12.22`、**旧嵌套 `vnext`/`servers` 格式已标记废弃（Deprecation Warning，后续版本将移除兼容层，请尽快保存迁移）**、最低支持内核基线 **`Xray-core >= v26.9.9`**（`X25519MLKEM768` 基线，Master/Agent 混跑安全）以及升级回滚快照/DB 备份注意事项。
  - 同步更新 `.trellis/spec/backend/xray-and-protocol.md` 与 `.trellis/spec/frontend/api-and-dataflow.md` 的 Xray 26.12+ 扁平出站契约。
- **测试夹具同步与双格式回归**（`internal/adapter/xray/compiler_test.go`、`internal/service/config_service_test.go`、`internal/delivery/http/handler_outbound_test.go`、`internal/delivery/http/agent_e2e_test.go`）：
  - 新增 `normalizeProxyOutboundSettings` 完整单元测试（6 协议扁平化、大小写 `Vnext`/`Servers` 与 `null` 剥离、多条目截断告警、Trojan `flow`/VMess `alterId`/SS 旧键清理、VLESS 自定义 `encryption` 与 `http` `headers` 保留、`slog.Warn` 金丝雀脱敏校验）。
  - 保留既有兼容回归测试并补充断言编译产物不含 `vnext`/`servers`；将纯策略/Mux/对齐测试夹具更新为扁平格式（不弱化任何既有断言）。

- **留待后续切片**：
  - **切片 2**：清理 `shadowsocks`/`vmess` `none` 选项与 gRPC `CipherType_NONE` 及公网未加密 `vless`/`trojan` 校验提示；将 Mux 迁至 `vless`/`vmess` `settings.multiplex`（`maxInnerConns`/`xudpMaxInnerConns`，禁负值、`0` 为关闭、收口 `upsertOutboundItem` 防旧 `ob.Mux` 复活，注：仅 `>= v26.12.22` 生效）。
  - **切片 3**：`wsSettings.headers.Host` → `wsSettings.host`、REALITY 归一化 `target`、入站读写兼容 `users`（含 Agent）、清理 `v26.12.22` 未知入站字段（含入站 `vmess.default.alterId`）、补齐 `XrayXHTTPSettings.Extra` 透传；暂保留 `blackhole` 保 `v26.9.9 ~ v26.11.9` 混跑安全。

## 不动区与风险
- **不动区**：本片不修改 SQLite Schema 或批量改写存量 DB `nodes.outbounds_json`，不修改前端 `web/src/`（已在 1A 完结），不改动 Mux 位置/键名、加密算法选项、`blackhole` 与入站配置逻辑。
- **风险与缓释**：
  - **历史快照/原生 JSON 编辑**：`ConfigSnapshot.RawConfig` 与 `/api/config/raw` 直接交 `xray -test` 不走编译器，升级 `v26.12.22` 后回滚含旧 `vnext`/`servers` 的历史原生快照会被内核拒绝，需在 `CHANGELOG.md` 中提示。
  - **本地 `temp/xray.exe` 版本滞后（`v26.10.31`）**：验收阶段由独立 `verifier` 在 scratch 临时目录拉取官方 `Xray-core v26.12.22` Windows 二进制并通过 `XRAY_BIN` 实跑 `internal/adapter/xray` 真机测试（不提交进仓库），确保不等远程 CI 即可拿到 100% 真机 `v26.12.22` 验收证据。

## 验证方式
- 真机 `v26.12.22` 编译器回归：`XRAY_BIN=<scratch>/xray.exe mise x -- go test -v ./internal/adapter/xray/...`（预期含旧 `vnext`/`servers` 兼容自愈与扁平出站的全部 `xray run -test` 验收矩阵 100% PASS）。
- 全量门禁与竞态：`mise run gate && mise x -- go build . && mise x -- go build ./cmd/agent && CGO_ENABLED=1 mise x -- go test -race ./internal/adapter/xray/... ./internal/service/... && node .trellis/bin/cli.js diff-tests`。

## 关键文件与接力
- **关键文件**：
  - `internal/adapter/xray/outbound_normalize.go`、`internal/adapter/xray/compiler_outbound_routing.go`（测试：`internal/adapter/xray/compiler_test.go`、`internal/service/config_service_test.go`、`internal/delivery/http/handler_outbound_test.go`、`internal/delivery/http/agent_e2e_test.go`）
  - `.github/workflows/ci.yml`、`.github/workflows/release.yml`
  - `CHANGELOG.md`
- **决策与理由**：
  - **多条目旧 `vnext`/`servers`/`users`（`>1`）采用 `slog.Warn` 截断保留 `[0]` 而非编译期直接报错**：Xray `v26.12.22` 单出站已无法表达多端点；告警并保留 `[0]` 可避免存量罕见多条目配置升级后整机拒启，同时在日志暴露明确迁移提示（若用户偏好直接报错阻断可调整）。
  - **VLESS 存在 `users[0]` 但缺省 `encryption` 时自动补 `"none"`**：实证 `v26.12.22/infra/conf/vless.go` `parseVLESSEncryption` 对空串直接返错，仅补 `"none"` 不覆盖已有后量子串可保障平滑升级；无 `users` 占位夹具仍按原样扁平化不崩溃。
  - **Swarm 全氦编排（复用现有 `Gemini Helium (XHigh)` 团队，互不重叠文件组）**：
    - `backend`（`gemini-helium-xhigh`）：独占 `internal/adapter/xray/outbound_normalize.go`、`internal/adapter/xray/compiler_outbound_routing.go` 及 4 个受影响 `*_test.go`；
    - `ops-docs`（`gemini-helium-xhigh`，复用现有 `topo-mock` 或新工位）：独占 `.github/workflows/ci.yml`、`.github/workflows/release.yml`、`CHANGELOG.md`、`.trellis/spec/backend/xray-and-protocol.md`、`.trellis/spec/frontend/api-and-dataflow.md`；
    - `verifier`（`gemini-helium-xhigh`）：独立只读 `tlx-verify`，拉取临时 `v26.12.22` 二进制实跑 `XRAY_BIN` 真机测试 + `mise run gate` + `go test -race` + `tlx diff-tests`。
- **下一步**：用户确认本 `plan.md` 后，执行 `node .trellis/bin/cli.js task start outbound-flat-compiler-and-ci` 进入 `building` 态，立即在全氦 Swarm 中派工落地并做真机 `v26.12.22` 验收。
