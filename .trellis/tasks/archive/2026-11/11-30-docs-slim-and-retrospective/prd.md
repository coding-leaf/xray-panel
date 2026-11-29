# 文档体系更新、瘦身与历史实现复盘

## Goal

以**源码为唯一权威来源**，全面更新并瘦身项目文档体系（`.trellis/spec/**`、`AGENTS.md`、`README.md`、`docs/ARCHITECTURE_AND_LOGIC.md`），清理零引用的历史归档与悬空任务目录，剔除源码翻译、外部模板污染与过时信息，只保留源码单点难以体现的**架构决策、隐形坑洞、跨层/外部契约与不可违反的工程门禁**；同时系统复盘过往实现期间本可避免的返工与过度设计，并将可落地的防线沉淀进精简后的规范。

## Background & Verified Evidence

所有改动严格基于当前 `v2.9.0` 源码与 Git/任务历史证据（详细逐文件证据与 commit 追溯见 3 份调研报告）：
- `.trellis/tasks/11-30-docs-slim-and-retrospective/research/spec-audit.md`（`.trellis/spec/` 15 文件 / 2,130 行核查）
- `.trellis/tasks/11-30-docs-slim-and-retrospective/research/docs-audit.md`（`AGENTS.md` / `README.md` / `docs/**` / `.trellis/tasks/` 核查）
- `.trellis/tasks/11-30-docs-slim-and-retrospective/research/retro-audit.md`（全库 287 条提交与 69 个归档任务的演化复盘）

核心问题基线：
1. **外部模板污染与重复**：`.trellis/spec/guides/code-reuse-thinking-guide.md:147-223` 与 `cross-layer-thinking-guide.md:126-288,302-327` 混入 `@mindfoldhq/trellis` CLI 自身仓模板，且后者重复粘贴两遍。
2. **源码事实冲突**：
   - `AGENTS.md:53` 将 HTTP 交付层错归 `internal/adapter`（实为 `internal/delivery/{http,cron}`）；§5 与 `.trellis/workflow.md` / `.agent/hooks/` 自动注入内容高度重复；
   - `docs/ARCHITECTURE_AND_LOGIC.md` 停留在 `v2.6.0`，§3 仍写已废除的 `Layer 1~4` 隐式路由（源码 `internal/adapter/xray/compiler.go:186-264` 自 `v2.6.5` 已收敛为两层单源模型），缺失 `v2.7–v2.9` 多节点 `xray-agent`、跨节点静态中转与 `/nodes/:id` 工作台，前端误写 `strict: true` / Volar 接管模式（`web/tsconfig.json:7` 实为 `"strict": false`）；
   - `README.md:92` `-panel-version` 默认值仍写 `v2.8.2`（与 `main.go:32` / `cmd/agent/main.go:22` / `web/package.json:3` 的 `v2.9.0` 矛盾），缺失 `-log-json`、`JWT_SECRET` 回退、`mise.toml` 入口与 `CGO_ENABLED=0`；
   - `.trellis/spec/backend/index.md:36` 停留在 `v2.6.5` 且版本同步清单漏 `cmd/agent/main.go`；`backend/error-handling.md:79` 句子截断且响应信封遗漏多个现有路由；`backend/logging-guidelines.md` 统计与行号全部失效；`backend/quality-guidelines.md:91-660` 占比 86% 为追加式发版日记；`frontend/directory-structure.md:18` 与 `frontend/quality-guidelines.md:110` 仍残留已卸载的 `pinia`/`createPinia` 与已拆分视图的幽灵行号。
3. **Spec 漏记的源码级隐形坑洞**：
   - VLESS 16-bit `routeId` 以 `%04x` 覆写 UUID 第 3 段（`internal/pkg/crypto/reality.go:70-81`）；
   - `traffic_logs` 180 天裁剪挂在 `syncOnce` 末尾（`internal/delivery/cron/traffic_sync.go:334`），纯控制面模式下会永不裁剪；
   - `SetTrustedProxyCIDRs` 生产零调用、空 `RemoteAddr` 自动放行转发头（`internal/delivery/http/middleware/limiter.go:75,261`）与 Portal 链接无条件信 `X-Forwarded-Host`（`handler_ticket.go:49-55,92-98`）；
   - Telegram `SendMessage` 固定 HTML 模式但通知模板未全量 `html.EscapeString`（`internal/adapter/telegram/notifier.go:131-200`）；
   - 远端 `remoteAPIPort = 8080` 硬编码（`compiler.go:349,407`）及 Windows vs Linux 跨平台运行差异（`supervisor.go`、`fileperm_*.go`、`geodata_service.go`、`agent/metrics_other.go`、`agent/log_collector.go`）。

## Requirements

- **R1 — `.trellis/spec/` 更新与大幅瘦身**：
  - 将 15 个文件 / 2,130 行重构瘦身至 **12 个文件 / ~550–650 行**（合并 `backend/directory-structure.md` → `backend/index.md`、`frontend/directory-structure.md` → `frontend/index.md`、`guides/review-3pass-guide.md` → `guides/index.md`；保留 `guides/code-reuse-thinking-guide.md` 与 `cross-layer-thinking-guide.md` 文件名以兼容 `trellis-break-loop`）；
  - 彻底清除 `@mindfoldhq/trellis` 外部模板污染、过期行号锚点、版本号/Pinia 矛盾与 7 段式发版日记；
  - 补全所有已核实的隐形坑洞、跨层契约、外部系统（Xray/Clash/CF/Linux/Windows）不变量与历史复盘防线，并确立“Spec 合并替换制（禁追加日记、禁写死易漂移行号/具体版本号）”。
- **R2 — `AGENTS.md` 修正与瘦身**：
  - 保持 `<!-- TRELLIS:START --> ... <!-- TRELLIS:END -->` 托管块原样；
  - 修正 §2 架构分层错误并去重；对齐 §1 质量门禁至 `mise.toml`（含 `cmd/agent` 与 `npm run typecheck`）；剔除与 `.trellis/workflow.md` / `.agent/hooks/` 重复的 Phase 流程说明，仅保留核心红线、Windows Python 路径、上下文读取上限与 Spec 维护铁律（目标 ~50–60 行）。
- **R3 — `README.md` 与 `docs/ARCHITECTURE_AND_LOGIC.md` 更新瘦身**：
  - `README.md`：修复 `v2.8.2` → `v2.9.0` 矛盾，补全 `-log-json`、`JWT_SECRET` 回退、`mise.toml` 与 `CGO_ENABLED=0` 构建说明，精简顶部特性为 `v2.9.0` 多节点视角，完整保留 `xray-agent` 外部参数契约；
  - `docs/ARCHITECTURE_AND_LOGIC.md`：重写更新至 `v2.9.0`（目标 ~140–170 行），修正 §3 路由两层模型与前端 TS `strict: false`，补齐多节点 Agent SSOT/断网熔断/跨节点中转/6 入口 7-Tab 工作台/安全基线，删去协议枚举、Service 列表、`manualChunks` 等源码文字翻译。
- **R4 — 历史遗留清理与悬空任务收口**：
  - 删除 `docs/archive/` 整个目录（27 个 `.md` / 3,023 行，Git 历史完整留存）；
  - 归档已交付 M1~M3 的父任务 `.trellis/tasks/11-19-multi-node-direct-agent/`，并移除未开工的 `.trellis/tasks/11-19-m4-invite-code-onboarding/` 草案目录。
- **R5 — 历史实现复盘交付**：
  - 基于 `retro-audit.md` 证据，将可落地的工程防线（作用域/级联删除/缓存失效先定后写、物理防呆优于文档口头约束、Spec 合并替换制）直接编码进 `.trellis/spec/` 与 `AGENTS.md`，并在最终回复中给出结构化复盘（不新建额外冗余文档）。

## Key Decisions

1. **删除 `docs/archive/`**：用户已确认删除，依靠 Git 历史追溯旧 SDLC 与 `v2.0.0` 快照。
2. **收口 `11-19` 悬空任务（选项 A）**：用户已确认归档 `11-19-multi-node-direct-agent/` 并删除未开工的 `11-19-m4-invite-code-onboarding/` 草案。
3. **保留 `CHANGELOG.md` 历史与 `guides/` 核心文件名**：不篡改已发布的 `CHANGELOG.md` 历史版本记录；保留 `code-reuse-thinking-guide.md` 与 `cross-layer-thinking-guide.md` 文件名以免破坏 `.agent/skills/trellis-break-loop/SKILL.md` 引用。
4. **复盘不新增独立永久文档**：遵从瘦身原则，复盘防线直接融入 `.trellis/spec/` 与 `AGENTS.md`，完整证据链保存在本任务 `research/retro-audit.md` 并在交付时汇总呈现。

## Out of Scope

- 不修改任何 Go/TS 业务源码（仅做文档体系更新、瘦身、归档清理与复盘；审计发现的源码隐患如 `traffic_logs` 纯控制面裁剪盲区、Telegram HTML 未转义、`SetTrustedProxyCIDRs` 未接线等，如实记录为 Spec“已知隐形坑洞”，留作后续独立 Bugfix 任务）。
- 不修改 `<!-- TRELLIS:START --> ... <!-- TRELLIS:END -->` 托管块内部内容及 `.agent/**`、`.trellis/workflow.md`（工作区现有未提交的工具链变更保持原样不干扰）。
- 不修改 `CHANGELOG.md` 既有发布条目，不触碰 `.trellis/tasks/archive/` 已归档任务与 `.gitignore` 本地文件（如 `.serena/memories/`、`temp/README.md`）。

## Acceptance Criteria

- [x] **AC1（零污染零矛盾）**：`rg -n "createPinia|cli_adapter|docs-site|giget|ThreadChannelEvent|v2\.6\.5|v2\.8\.2|Layer 3|Layer 4" .trellis/spec AGENTS.md README.md docs/ARCHITECTURE_AND_LOGIC.md` 返回 0 命中（历史兼容备注除外，无过时宣称）。
- [x] **AC2（无断链与行数显著瘦身）**：`.trellis/spec/` 收敛为 12 个文件且总行数 ≤ 700 行（较 2,130 行瘦身 ≥ 67%）；`AGENTS.md` ≤ 65 行且修正 `internal/delivery/{http,cron}` 归属；`docs/ARCHITECTURE_AND_LOGIC.md` ≤ 180 行且准确反映 `v2.9.0` 架构；所有内部相对链接指向真实存在文件。
- [x] **AC3（隐形坑洞与外部契约全覆盖）**：已验证的隐形坑洞（`routeId` UUID 第 3 段、`traffic_logs` 裁剪盲区、反代头与 Portal Host 信任现状、TG HTML 未转义、`remoteAPIPort=8080`、Windows/Linux 差异、VLESS `flow` 顶层回填、`freedom` `sockopt`、Agent `spoolDir` 3 状态文件、`WriteTimeout=60s`、`mawk` 兼容、Clash ML-KEM）与外部部署/CLI 契约均准确落位且无易失效行号锚点。
- [x] **AC4（归档与悬空任务清理完成）**：`docs/archive/` 已移除；`11-19-multi-node-direct-agent` 已归档；`11-19-m4-invite-code-onboarding` 已删除；`python -X utf8 ./.trellis/scripts/task.py list` 仅剩本次活跃任务。
- [x] **AC5（离线质量门禁全绿）**：执行 `mise x -- go test ./...`、`mise x -- go vet ./...`、`mise x -- go build .`、`mise x -- go build ./cmd/agent`、`cd web && mise x -- npm run typecheck && mise x -- npm run build` 全量通过（验证未意外破坏任何构建或嵌入依赖）。
- [x] **AC6（复盘交付）**：防复发准则已写入对应 Spec/`AGENTS.md`，且最终交付包含面向用户的“过往实现期间本可避免问题”结构化复盘。

## Risks & Deferred Items

- **风险**：仓库当前 `git status` 存在 14 处 `.agent/` / `.trellis/workflow.md` / `AGENTS.md` 未提交变更。编辑 `AGENTS.md` 前需先读取其当前最新工作区内容并仅对托管块外正文做精准瘦身，切勿回退用户工作区已有的 `.agent/` 工具链改造。
- **延后项（留待独立代码任务）**：调研暴露的 3 处真实源码隐患——(1) `traffic_sync.go:334` `pruneOldTrafficLogsIfNeeded` 在无本地 Xray 时跳过、(2) `telegram/notifier.go` HTML 告警未转义、(3) `SetTrustedProxyCIDRs` 生产零调用与 `handler_ticket.go` 无条件信 `X-Forwarded-Host`——本次仅作为已知坑洞写入 Spec，不在文档任务中顺带改业务代码。
