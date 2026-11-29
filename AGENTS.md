<!-- TRELLIS:START -->
# Trellis Instructions

These instructions are for AI assistants working in this project.

This project is managed by Trellis. The working knowledge you need lives under `.trellis/`:

- `.trellis/workflow.md` — development phases, when to create tasks, skill routing
- `.trellis/spec/` — package- and layer-scoped coding guidelines (read before writing code in a given layer)
- `.trellis/workspace/` — per-developer journals and session traces
- `.trellis/tasks/` — active and archived tasks (PRDs, research, jsonl context)

If a Trellis command is available on your platform (e.g. `/trellis:finish-work`, `/trellis:continue`), prefer it over manual steps. Not every platform exposes every command.

If you're using Codex, OpenCode, Claude Code, or another agent-capable tool, additional project-scoped helpers live in:
- `.agents/skills/` — reusable Trellis skills (`trellis-brainstorm`, `trellis-check`, `trellis-before-dev`, etc.)
- `.opencode/agents/` / `.codex/agents/` / `.claude/agents/` — Trellis subagents (`trellis-implement`, `trellis-check`, `trellis-research`)

Managed by Trellis. Edits outside this block are preserved; edits inside may be overwritten by a future `trellis update`.

<!-- TRELLIS:END -->

# xray-panel 全局工程协议与门禁

终端实际运行结果与有效源码是唯一事实源（源码 >> 契约与 Spec >> 历史记录）。运行环境由 `mise.toml` 统一接管。

## 1. 质量门禁 (Quality Gates)

汇报完成前必须在终端实跑并通过对应门禁（严禁未运行自称通过或削弱断言）：

```bash
# 快捷全套门禁（test + vet + typecheck + build:frontend），另补二进制构建
mise run gate
mise x -- go build . && mise x -- go build ./cmd/agent

# 或分步执行 / 前端额外检查
mise x -- go test ./... && mise x -- go vet ./...
cd web && mise x -- npm run format:check && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build
```

> 涉及并发改动时加跑竞态检查：`CGO_ENABLED=1 mise x -- go test -race ./...`。

## 2. 分层架构速览

- `internal/domain`：纯领域模型与无副作用规则；`internal/service`：用例编排、事务与锁控；
- `internal/adapter`：外部系统适配（SQLite/GORM、Xray gRPC/Compiler、Telegram、Reality、Monitor）；
- `internal/delivery/{http,cron}`：HTTP API/中间件与定时任务；`internal/{protocol,sub,app,config,pkg}`：协议、订阅与基础库；
- `cmd/agent` & `internal/agent`：独立低内存远端节点守护进程（零重依赖）；`web/`：Vue 3 + Tailwind + Vite 控制台（`go:embed`）。
- 详细边界与隐形坑洞以 `.trellis/spec/` 对应分层文档为准。

## 3. 核心红线 (Must-Not)

- **契约优先**：修改公共 API、数据库 Schema 或核心持久化格式前须先确认；新增跨模块实体或导航上下文前须先定清作用域边界、级联删除闭环与缓存/`mock/` 同步清单。
- **并发与资源安全**：共享状态须加互斥/原子保护，严禁 goroutine、HTTP Body、Timer 或连接泄漏。
- **生产敏感防线**：严禁将真实公网 IP、生产域名、Token、私钥或密码写入代码、测试、Mock 或日志。
- **显式错误与 KISS**：严禁静默吞掉关键 `error`；严禁为单实现结构拆碎片 interface、空转包装或大爆炸式重构。

## 4. 本地实操与文档维护约定

- **Windows 宿主**：运行 Trellis Python 脚本统一用 `python -X utf8 ./.trellis/scripts/...`，避免调用缺失的 Linux 专属命令；主分支直改归档任务时加 `--skip-branch-validation`。
- **上下文读取控制**：定位代码先用 `rg -l`/`rg -n`（或 `git grep`），禁止猜测性批量并行 `read_file`（单轮不确定文件 ≤ 3 个；任务工件与精简 Spec 除外）；>200 行文件先定位行号再分段读（≤ 200 行/次）。
- **Spec 合并替换制**：文档只记录源码单点不易体现的决策、隐形坑洞与外部契约；新增经验原地合并进对应主题，禁止追加发版日记、精确 `:line` 行号或硬编码当前版本号。
