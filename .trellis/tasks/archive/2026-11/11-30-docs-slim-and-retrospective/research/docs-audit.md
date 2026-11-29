# 项目非 Spec 文档全景审计报告 (Docs Audit)

> **审计基准**：当前真实源码（`main.go`, `cmd/agent/main.go`, `go.mod`, `internal/`, `web/package.json`, `web/tsconfig.json`, `web/vite.config.ts`, `web/src/`, `mise.toml`, `deploy/`, `.github/workflows/`）。
> **核心原则**：源码是唯一权威来源；文档只保留源码不易直接体现的**架构决策、隐形坑洞、外部/跨层契约、部署与使用入口、工程门禁红线**，剔除“源码的文字翻译”、跨文档重复与过时描述。

---

## 0. 发现的 `.trellis/spec/` 路径清单（供 `implement.jsonl` / `check.jsonl` 编排复用）

- `.trellis/spec/backend/index.md`（44L / 57 physical lines）
- `.trellis/spec/backend/directory-structure.md`
- `.trellis/spec/backend/database-guidelines.md`
- `.trellis/spec/backend/error-handling.md`
- `.trellis/spec/backend/logging-guidelines.md`
- `.trellis/spec/backend/quality-guidelines.md`
- `.trellis/spec/frontend/index.md`
- `.trellis/spec/frontend/directory-structure.md`
- `.trellis/spec/frontend/api-and-dataflow.md`
- `.trellis/spec/frontend/components-and-routing.md`
- `.trellis/spec/frontend/quality-guidelines.md`
- `.trellis/spec/guides/index.md`
- `.trellis/spec/guides/code-reuse-thinking-guide.md`
- `.trellis/spec/guides/cross-layer-thinking-guide.md`
- `.trellis/spec/guides/review-3pass-guide.md`

---

## 1. 文档资产盘点、体量与交叉重复矩阵

> 行数均以 UTF-8 `splitlines()` 统计（含空行，与 `read_file` 一致）。

### 1.1 仓库核心文档与档案

| 文件/目录 | 体量（行数） | Git 追踪 | 当前定位 | 主要交叉重复对象 | 建议动作 |
|---|---:|---|---|---|---|
| `AGENTS.md` | 83 | 已追踪 | 全局工程协议、质量门禁与 AI 协同入口 | `.trellis/workflow.md`（§5）、`.trellis/spec/backend/index.md`（§2）、`.agent/hooks/trellis_agy_hook.py` | **瘦身保留（约 45–55 行）** + 修正分层错误 |
| `README.md` | 215 | 已追踪 | 面向用户/运维的项目入口、安装部署与 CLI/环境变量契约 | `CHANGELOG.md`（特性长句）、`docs/ARCHITECTURE_AND_LOGIC.md`、`deploy/panel.service` | **更新契约 + 精简特性** |
| `docs/ARCHITECTURE_AND_LOGIC.md` | 253 | 已追踪 | 系统架构与核心机制说明（停留在 `v2.6.0`） | `README.md`、`.trellis/spec/backend/quality-guidelines.md`、`main.go` | **重写更新至 `v2.9.0`**，删源码翻译 |
| `CHANGELOG.md` | 418 | 已追踪 | 版本迭代与变更历史（最新至 `v2.9.0`） | `docs/ARCHITECTURE_AND_LOGIC.md`、`.trellis/workspace/coding-leaf/journal-1.md` | **保留现状**（后续条目建议收敛为用户可感知变更与契约变化） |
| `docs/archive/README.md` | 27 | 已追踪 | 历史档案区只读说明 | — | 保留（若清空 `archive/` 则可一并移除） |
| `docs/archive/ARCHITECTURE_AND_LOGIC.v2.0.0.md` | 189 | 已追踪 | `v2.0.0` 旧架构图解封存快照 | `docs/ARCHITECTURE_AND_LOGIC.md` | 冷归档可留存或随历史清理移除 |
| `docs/archive/sdlc/**`（25 个 `.md`） | 2,807 | 已追踪 | 已停用的旧 SDLC 机制（`ARCHIVE.md` 17L + `_template/` 3 个 108L + 7 个历史任务） | `.trellis/tasks/archive/` | 零活跃引用；`docs/archive/README.md` 已标注停用，建议**删除或保留冷归档**（Git 历史可追溯） |

### 1.2 `.trellis/` 工作流、任务与日记资产

| 文件/目录 | 体量 | Git 追踪 | 当前定位 | 发现问题 | 建议动作 |
|---|---:|---|---|---|---|
| `.trellis/workflow.md` | 794L | 已追踪 | Trellis 全平台状态机与 `<workflow-state>` 注入真相源 | 由 `.agent/hooks/trellis_agy_hook.py` 读取，与 `AGENTS.md` §5 高度重复 | 保持为工作流唯一真相源（模板托管，不删） |
| `.trellis/tasks/`（活跃 3 项，4 `.md`） | 约 120L | 未追踪/新建 | `11-19-multi-node-direct-agent`（父）、`11-19-m4-invite-code-onboarding`（子）、`11-30-docs-slim-and-retrospective`（当前） | **状态漂移**：M1/M2/M3 均已落地并归档，但父任务与 M4 stub 仍停留在 `planning` | 核对并收口/归档 `11-19-multi-node-direct-agent` 与 `m4` |
| `.trellis/tasks/archive/`（69 个任务，221 `.md`） | 18,035L | 已追踪 | 2026-09 ~ 2026-11 已归档任务（含 `prd`/`design`/`implement`/`research`） | 体量极大（1.8 万行），仅作为历史追溯证据，不参与构建/嵌入 | 保持归档不动或按月度外部归档（勿混入活跃上下文） |
| `.trellis/workspace/coding-leaf/journal-1.md` + `index.md` + `workspace/index.md` | 1,410L | 已追踪 | 会话日志（52 条记录，1,195L） | 接近 2000L 轮转上限（`.trellis/config.yaml:15`） | 正常由 `add_session.py` 维护 |

### 1.3 部署脚本、CI 与本地隐藏/临时文件

| 文件/目录 | 体量 | Git 追踪 | 定位与发现 |
|---|---:|---|---|
| `mise.toml` | 29L | 已追踪 | 运行时版本（`go = "1.26"`, `node = "22"`）与门禁任务（`test`, `vet`, `build:backend`, `build:frontend`, `typecheck`, `gate`） |
| `.github/workflows/{ci,release,deploy-demo}.yml` | 384L | 已追踪 | CI/发版/Demo 部署流水线；注意 `ci.yml:65`/`release.yml:88` 使用 `node-version: 20`（与 `mise.toml` Node 22 有差异）且集成测试固定拉取 Xray `v25.1.30` |
| `deploy/install.sh`、`install-agent.sh`、`panel.service`、`nginx-sample.conf`、`99-xray-panel-sysctl.conf` | 756L | 已追踪 | 生产部署脚本与配置样例（可执行外部契约，**非冗余文档**）；`panel.service` 注释了常用环境变量（与 `README.md` 交叉） |
| `deploy/cloudflare-pages/_worker.js`、`cloudflare-worker-sub-proxy.js`、`gateway.test.js` | 1,348L | 已追踪 | CF Pages / Worker 双形态反探测边缘网关脚本与测试（两者头部注释与正则逻辑高度相似，Worker 为纯代理、Pages 含 `/portal/index.html` 静态页） |
| `scripts/vps_audit.sh` | 261L | 已追踪 | 独立 VPS 体检脚本 |
| `.serena/memories/*.md`（6 个 `.md`） | 103L | **已忽略**（`.gitignore:71`） | 本地 Serena IDE 记忆，严重过时（`tech_stack.md:15` 仍写 `Pinia 2.1`，`core.md` 缺 `internal/agent` / `cmd/agent` / `internal/sub`） |
| `temp/README.md` | 249L | **已忽略**（`.gitignore:48`） | 临时下载的上游 `XTLS/Xray-core` README 副本，可本地删除 |
| `deploy.sh` | 100L | **已忽略**（`.gitignore:63`） | 本地私有部署脚本 |

---

## 2. `AGENTS.md`（83 行）逐段审计

### 2.1 重复与事实错误诊断

1. **Trellis 托管块（`AGENTS.md:1-21`）**：由 `trellis update` 自动管理（`AGENTS.md:19` 声明 `<!-- TRELLIS:START --> ... <!-- TRELLIS:END -->` 内部修改会被覆盖）。尽管提及 `.opencode/agents/`、`.codex/agents/` 等通用目录，**应保持托管块原样，不要手动改写区块内部**。
2. **§2 架构分层边界存在事实错误 + 与 Spec 重复（`AGENTS.md:50-54`）**：
   - `AGENTS.md:53` 写为：`internal/adapter：外部系统（Xray-core gRPC、SQLite/GORM 仓储、Telegram Bot、HTTP 交付层）`。
   - **源码事实**：HTTP 交付层和定时任务位于 `internal/delivery/http` 与 `internal/delivery/cron`（`main.go:25-26`、`internal/delivery/http/router.go:1`、`internal/delivery/cron/traffic_sync.go:1`），并不在 `internal/adapter` 下；且漏掉了 `internal/agent` / `cmd/agent` / `internal/protocol` / `internal/sub` / `internal/app`。该目录摘要同时与 `.trellis/spec/backend/index.md:11-30` 重复。
3. **§4 典型错误防御与 §3 部分重复（`AGENTS.md:68-73`）**：
   - `line 70`（并发竞态）与 `line 62`（并发与资源安全）语义重复；
   - `line 71`（伪造测试）属于质量门禁补充，可合并进 §1；
   - `line 73`（Windows 宿主下运行 Python 脚本统一使用 `python .trellis/scripts/...`）为真实平台避坑经验，**应保留**。
4. **§5 Trellis + Antigravity 协同规范高度重复（`AGENTS.md:77-83`）**：
   - `line 79`（`no_task` 调查约束与一次模型确认）重复 `.trellis/workflow.md:185-190`（`[workflow-state:no_task-antigravity]`）；
   - `line 80`（Phase 1 适度委派调研与文档约束）重复 `.trellis/workflow.md:230-235`（`[workflow-state:planning-antigravity]`）及 `workflow.md:406-410`；
   - `line 82`（Phase 2 自由编排与上下文自动注入）重复 `.trellis/workflow.md:268-273`（`[workflow-state:in_progress-antigravity]`）、`workflow.md:578-591`，且上述 `<workflow-state>` 面包屑及 `jsonl` 注入已由 `.agent/hooks.json` -> `.agent/hooks/trellis_agy_hook.py`（`handle_pre_invocation` lines 702+、`handle_pre_tool_use` lines 990+）在每轮与每次派发时**自动注入**；
   - `line 83`（Phase 3 质量门禁与文档沉淀）重复 `AGENTS.md` §1 与 `.trellis/workflow.md:272, 664-727`。
   - **唯一未在 `workflow.md` 中强化的高价值规则**：`line 81`（**上下文控制**：`rg -n` 先定位后读取；单轮不确定 `read_file` ≤ 3；>200 行文件分段 `StartLine`/`EndLine` 读取）。

### 2.2 不可删除的核心门禁与红线（Must-Keep）

- **§1 核心质量门禁（`AGENTS.md:29-44`）**：`mise x -- go test ./...`、`mise x -- go vet ./...`、`mise x -- go build .`（建议补充 `go build ./cmd/agent` 或直接使用 `mise run gate` + `mise run build:backend`）、`cd web && mise x -- npm run build`（建议显式加上 `npm run typecheck` 或对齐 `mise.toml:27-29` 的 `gate` 任务），以及 Windows 下 `CGO_ENABLED=1 mise x -- go test -race ./...` 提示。
- **§2 事实源优先级（`AGENTS.md:49`）**：“终端测试运行结果与有效源码 >> 架构契约与 Spec >> 历史记录”，以及跨层边界原则（`domain` 无副作用、`service` 编排、`adapter`/`delivery` 适配，指向 `.trellis/spec/backend/index.md` 而非手写重复目录）。
- **§3 五条核心红线（`AGENTS.md:58-65`）**：契约优先（改公共 API/Schema/持久化前先确认）、并发与资源安全、生产敏感信息防线（零真实 IP/域名/Token/私钥）、杜绝静默吞错、KISS 极简规范。
- **平台与上下文实操红线**：Windows 下使用 `python .trellis/scripts/...`（`line 73`）、先搜后读与分段读上限（`line 81`）、防伪造测试与禁大爆炸重构（`lines 71-72`）。

---

## 3. `README.md`、`docs/ARCHITECTURE_AND_LOGIC.md`、`CHANGELOG.md` 审计

### 3.1 `README.md`（215 行）

#### A. 与真实源码矛盾 / 过时之处
1. **版本号自相矛盾**：
   - `README.md:4` 徽章为 `Version-v2.9.0`，与 `main.go:32`（`Version = "v2.9.0"`）、`cmd/agent/main.go:22`（`Version = "v2.9.0"`）、`web/package.json:3`（`"version": "2.9.0"`）一致；
   - 但 `README.md:92` 参数表 `-panel-version` 默认值仍写为 `编译期注入版本 (v2.8.2)`。
2. **CLI 参数与环境变量表不完整（`README.md:78-92` vs `internal/config/config.go:49-71`）**：
   - 漏掉 `-log-json`（`config.go:65`，默认 `false`，与 `xray-agent` 表格第 164 行风格不一致）；
   - `PANEL_JWT_SECRET` 未说明代码实际兼容回退读取 `JWT_SECRET`（`config.go:63`）；
   - `-v` / `-version` 仅在 `-panel-version` 备注里顺带一提。
3. **开发工具链版本与构建命令未对齐 `mise.toml`**：
   - `README.md:185` 写 `Node.js 20+ & npm`（CI `.github/workflows/ci.yml:65` 用 Node 20，而 `mise.toml:3` 锁定 `node = "22"`）；
   - `README.md:187-200` 未提及根目录 `mise.toml` 提供的统一命令（`mise run gate` / `mise x -- ...`），且 `go build` 未标注 `CGO_ENABLED=0`（虽纯 Go SQLite 可无 CGO，但 Windows/跨平台构建 `panel` 与 `xray-agent` 均在 CI/脚本中显式使用 `CGO_ENABLED=0`）。
4. **“核心特性”仍停留在单机视角（`README.md:25-32`）**：
   - 正文已补充了第 96–177 行的 `xray-agent` 部署文档，但顶部“核心特性”7 条几乎全是单机叙述，未概括 v2.7–v2.9 已成为一等能力的多节点 Agent 纳管、节点月流量三态熔断、跨节点静态中转自动编排及统一 `/nodes/:id` 工作台。

#### B. 应该保留/更新 vs 应当删减
- **必须保留并更新（外部契约与使用入口）**：
  - Master 一键安装（`deploy/install.sh`、`initial-password.txt` `0600` 与 `panel.env`）、`panel` 启动参数与环境变量全表（补齐 `-log-json`、修正 `v2.9.0`）；
  - `xray-agent` 部署方式 A/B、云主机零 Agent 入站端口契约、最小宿主机前提（已装 `xray` 与 `xray.service`）、`xray-agent` 全量参数与环境变量表（经核对 `README.md:152-164` 与 `cmd/agent/main.go:66-78` **100% 一致**）、`systemctl`/`journalctl` 排障命令；
  - 本地开发编译指令（补充 `mise.toml` 入口）、安全建议（回环默认绑定 `127.0.0.1:9000`、`0600` 文件权限、gRPC 隔离）与 License。
- **建议删减/精简（源码翻译与营销式重复）**：
  - `核心特性`（`lines 23-32`）和 `架构概览`（`lines 37-42`）无需展开内部包细节（如 `RouteID` 位宽、Saga 细节、具体协议名枚举），精简为 4–5 条高概括能力清单，架构细节交由 `docs/ARCHITECTURE_AND_LOGIC.md`。

---

### 3.2 `docs/ARCHITECTURE_AND_LOGIC.md`（253 行）

#### A. 严重过时与源码直接冲突清单
1. **文档版本停留在 `v2.6.0`（`line 1`、`line 103`）**，落后当前真实版本 `v2.9.0`（`main.go:32`）三个大版本。
2. **核心矛盾 — §3 路由分层编排描述已失效（`lines 79-99` vs `internal/adapter/xray/compiler.go:186-264`）**：
   - 文档声称 `XrayCompiler.Compile` 自动生成 `Layer 1 ~ Layer 4`，其中 `Layer 3` 为编译器隐式注入的 `接入网关专属通道 Scoped Rules`（含 `vlessRoute` + `User` 白名单），`Layer 4` 为默认兜底 `direct`。
   - **源码事实**（自 v2.6.5 起）：`compileRoutingConfig`（`compiler.go:186-264`）**仅有两层**：`Layer 1`（内置 `inboundTag: ["api"] -> outboundTag: "api"`）和 `Layer 2`（统一分流规则池，按 `routing.Rules` 原序编译并幂等去重）。SubRoute 的分流规则与用户白名单由业务层写入用户可编辑的统一规则池（所见即所得），编译器不再隐式生成 Layer 3/Layer 4。
3. **完全缺失 v2.7.0 ~ v2.9.0 多节点与控制面演进**：
   - 未体现 Master (`NodeID == 0`) 与远端托管节点 (`Node` 模型、`NodeTrafficBatch`、`NodeTrafficDaily`) 的统一架构；
   - 未体现 `cmd/agent` / `internal/agent` 极薄守护进程：`POST /api/agent/sync` 与 `POST /api/agent/commands/:id/result`（`internal/delivery/http/router.go:114-121`、`internal/agent/protocol.go:17-114`）、Master SSOT 权威编译与 `diskConfigHash` 漂移全量自愈、`ConfigManager.Persist` 校验落盘不重启 Xray、gRPC 运行态用户自愈（保护 `relay-auto:*@internal` 与 `*@trojan.local`）、Spool 断点去重与 `QuotaStore` 断网自治硬熔断（95%）、180s TTL `NodeCommand` 异步指令状态机；
   - 未体现全向跨节点静态中转互联（Master→远端、远端 A→远端 B，自动注入 `relay-auto:n<sourceNodeID>:<tag>@internal`）与双层正交订阅暴露开关（`Node.DirectSubEnabled`、`Inbound.SubExposed`）。
4. **前端章节多处失真（`lines 234-242`）**：
   - `line 238` 仍描述旧扁平视图体系，未体现 v2.9.0 收敛后的 6 入口导航（`web/src/App.vue`）、`/nodes` 节点矩阵与 `/nodes/:id` 7-Tab 统一节点工作台（`web/src/views/NodeWorkbenchView.vue`）、旧路由（`/outbounds` `/routing` `/dns` `/config` `/logs`）自动重定向至 `/nodes/:nodeId?tab=...`（`web/src/router/index.ts:40-56`）；
   - `line 241` 声称“开启 `noUnusedLocals` / `noUnusedParameters` ... **严格 TypeScript 检查**，接入 Volar 接管模式”，但 `web/tsconfig.json:7` 实际为 `"strict": false`（仅开启了上述三个未使用/switch 检查），且 Vue 3.4 + TS 5.4 已不再依赖 Volar Takeover Mode。
5. **其他轻微过时/未提点**：
   - `line 161` 仅提 SQLite WAL + `MaxOpenConns=1`，未提 `fileperm`（`0640 root:<xray-group>` for `config.json`，`0600` for `.bak`/env）及认证安全契约（`AdminUser.TokenVersion` JWT 吊销、`LastTOTPStep` TOTP 防重放、10 分钟服务端托管 `Setup2FA`、默认 `127.0.0.1` 回环监听与严格同源 CORS）。

#### B. 源码翻译（应删减） vs 架构决策与不可见契约（应保留并更新）
- **应当删除/大幅压缩（直接看源码即可得出）**：
  - `4.8` 多协议注册表具体协议枚举（`internal/protocol/registry.go` 与各文件 `init()` 一目了然）；
  - `4.9` `GeoDataService`、`4.10` `AuditLogService`、`4.11` `AlertService`、`4.12` `app.Service` 列表（纯属 `main.go:165-225` 的文字转述，只需保留“两阶段有序退出：先关 gRPC 再关 SQLite 释放文件锁”这一顺序约束）；
  - `5` 前端 `manualChunks` chunk 名单与 UI 原语列表（直接见 `web/vite.config.ts:32-50` 与 `web/src/components/ui/`）。
- **必须保留并更新（源码单点难以看出全貌）**：
  1. **系统整体拓扑**：Master + 远端 `xray-agent` 主动出站轮询（零 Agent 入站端口）、双轨运行时（gRPC 热增删用户 vs `config.json` 原子编译+`xray -test`+快照回滚）；
  2. **单端口多出口（VLESS 16-bit RouteID）与跨节点静态中转协议**（`relay-auto:n<sourceNodeID>:<tag>@internal` 命名与保护约定，以及路由“Layer 1 系统 api + Layer 2 用户统一规则池”单一事实源决策）；
  3. **带外提件码四维自毁 + Cloudflare Pages 边缘漫游/反爬网关**（多机漫游 2.5s 超时、固定点防多重编码穿越、Bot 返回 200 OK 降噪策略、单源 `deploy/cloudflare-pages/portal/index.html`）；
  4. **隐形不变量**：SQLite `MaxOpenConns=1` 写串行 + 6 秒重置防冲正窗口（`IsUserRecentlyReset`）+ `Node.DirectSubEnabled` / `Inbound.SubExposed` 正交订阅隔离 + 远端节点 95% 断网自治熔断。

---

### 3.3 `CHANGELOG.md`（418 行）

- **时效性**：**最新**（首条为 `v2.9.0 (2026-11)`，与 `main.go:32`、`web/package.json:3`、`git log -n 1` commit `8e211b9` 完全一致）。
- **问题分析**：篇幅达 418 行，近期条目（v2.6.8 ~ v2.9.0）写法偏向“提交级实现详单”，包含大量内部函数名（如 `extractStaticRelayClientsFromSources`、`BatchUpdateUserRuntimeSpeeds`、`syncFromRawJSONLocked`）、CSS 细节与任务内部代号（`M1`/`M2`），与 `.trellis/workspace/coding-leaf/journal-1.md` 及 `.trellis/tasks/archive/` 内容高度重叠。
- **建议**：历史已发布版本（`v2.3.0 ~ v2.9.0`）建议**保留不破坏发布追溯**；后续新版本条目收敛为“面向用户/运维的功能变化、破坏性变更与部署/契约影响”，内部函数级细节留给 Git commit 与 `.trellis/spec/`。

---

## 4. `docs/archive/` 与 `.trellis/tasks/` 现状梳理

### 4.1 `docs/archive/`（共 27 个 `.md`，3,023 行）

| 子项 | 内容 | 引用检查结果 | 处理建议 |
|---|---|---|---|
| `docs/archive/README.md` | 封存规范（原样迁移、只读） | 无其他活跃文档引用 | 若保留 `archive/` 则维持现状 |
| `docs/archive/ARCHITECTURE_AND_LOGIC.v2.0.0.md` | v2.0.0 旧版架构图解（189L） | 仅在 `docs/archive/README.md` 列出 | 已过时封存；可保留只读，或清理以减少仓库文档噪音 |
| `docs/archive/sdlc/`（`ARCHIVE.md` + `_template/` + 7 个 `2026-09` 任务，2,807L） | 旧 SDLC 阶段留存的 `intent.md`/`plan.md`/`spec.md` | `git grep` 确认**零活跃代码、零活跃任务、零 spec 引用**（仅 `.trellis/spec/backend/index.md:45` 声明 `docs/` 不参与 `go:embed`） | 已在 `docs/archive/README.md:18-25` 明确“已停用”。若追求极致仓库瘦身，**可直接删除 `docs/archive/sdlc/`（尤其 `_template/`）及 v2.0.0 快照**（Git 历史完整保留）；否则保持只读勿动 |

### 4.2 `.trellis/tasks/` 现状与积压梳理

1. **已归档任务（`.trellis/tasks/archive/`）**：共 **69 个任务**（`2026-09`: 12 个；`2026-10`: 18 个；`2026-11`: 39 个），累计 221 个 `.md` 文件、18,035 行。这是历史演进的核心审计资料（供 `retro-auditor` 复盘用），日常开发通过 `task.py list` 不会加载。
2. **活跃目录（`.trellis/tasks/`）存在 2 个悬挂未收口的旧任务**：
   - `11-19-multi-node-direct-agent/`（`status: "planning"`，父任务，声明 `children: [m1, m2, m3, m4]`）：
     - 其中 `11-19-m1-node-model-and-agent-sync`、`11-19-m2-direct-sub-aggregation-and-node-ui`、`11-19-m3-node-quota-alert-and-circuit-breaker` **全部已实现并归档**在 `.trellis/tasks/archive/2026-11/` 中。
   - `11-19-m4-invite-code-onboarding/`（`status: "planning"`，18 行 `prd.md` 草案，P2 可选增强）：
     - 经 `rg -n "invite|Invite" internal/ web/src/` 核查，**源码中完全未实现**（0 处命中）。
   - **建议**：在后续收尾或任务清理时与用户确认——若 M4 暂不排期，将 `11-19-m4-invite-code-onboarding` 移入 backlog 备注或关闭，并将 `11-19-multi-node-direct-agent` 归档，避免 `task.py list` 长期挂着已交付父任务。

### 4.3 其他散落文件/目录建议

- **`deploy/cloudflare-pages/_worker.js`（390L） vs `deploy/cloudflare-worker-sub-proxy.js`（371L）**：两者实现几乎相同的多源站漫游与防爬虫逻辑（前者为 CF Pages `_worker.js` 带静态 Portal，后者为独立 CF Worker 代理）；属于部署侧资产，建议在 `docs/ARCHITECTURE_AND_LOGIC.md` 或 `README.md` 简要指明两者适用场景差异即可（勿当冗余文档误删）。
- **`.serena/memories/*.md`（未追踪，103L）与 `temp/README.md`（未追踪，249L）**：均在 `.gitignore` 中，建议在本地清理 `temp/README.md` 并刷新或移除过时的 `.serena/memories/`（避免本地启用 Serena MCP 时误导 AI 读取到“Pinia 2.1”等过时技术栈）。

---

## 5. 瘦身与更新优先级建议（供 Phase 1 收敛决策）

1. **P0（消除与源码的硬冲突）**：
   - 重写/精简 `docs/ARCHITECTURE_AND_LOGIC.md`：升级至 `v2.9.0`，修正 §3“Layer 1~4 隐式路由”错误为“Layer 1 + Layer 2 单一事实源”，补齐多节点 `xray-agent`、跨节点静态中转、节点工作台（6 入口 + 7-Tab）与权限安全基线，删去 4.8–4.12 与 §5 中的源码文字翻译（目标体量控制在 **120–160 行**）。
   - 修复 `AGENTS.md` §2 中 `HTTP 交付层` 错归 `internal/adapter` 的描述，合并 §3/§4 重复红线，剔除 §5 中与 `.trellis/workflow.md` / `.agent/hooks/` 重复的流程说明（目标体量精简至 **45–55 行**）。
2. **P1（补齐外部契约真相）**：
   - 更新 `README.md`：修正第 92 行 `v2.8.2` -> `v2.9.0`，补全 `-log-json`、`JWT_SECRET` 回退、`mise` 命令与 `CGO_ENABLED=0` 构建说明，精简顶部营销式长句。
3. **P2（历史包袱收口，需用户拍板）**：
   - 确认 `docs/archive/sdlc/**`（2,807L）与 `ARCHITECTURE_AND_LOGIC.v2.0.0.md` 是保留只读还是清理删除；
   - 确认 `.trellis/tasks/11-19-multi-node-direct-agent/` 与 `11-19-m4-invite-code-onboarding/` 的收口/归档处理。
