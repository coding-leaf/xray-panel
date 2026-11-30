# xray-panel

> 基于 Go（Gin + 纯 Go SQLite + Xray gRPC）与 Vue 3 + Tailwind + Vite（`go:embed` 单二进制）的 Xray 代理管理面板与多节点守护进程。终端实际运行结果与有效源码是唯一事实源（源码 >> 契约与 Spec >> 历史记录），运行环境由 `mise.toml` 统一接管。

## 1. 质量门禁 (Quality Gates)

汇报完成前必须在终端实跑并通过对应门禁（严禁未运行自称通过或削弱已有测试断言）：

```bash
# 快捷全套门禁（test + vet + typecheck + build:frontend），另补二进制构建与 Spec/测试审计
mise run gate
mise x -- go build . && mise x -- go build ./cmd/agent
tlx spec check && tlx diff-tests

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
- 详细边界与隐形坑洞以 `.trellis/spec/` 为准（用 `tlx spec match [paths...]` 反向路由）。

## 3. 核心红线 (Must-Not)

- **契约优先**：修改公共 API、数据库 Schema 或核心持久化格式前须先确认；新增跨模块实体或导航上下文前须先定清作用域边界、级联删除闭环与缓存/`mock/` 同步清单。
- **并发与资源安全**：共享状态须加互斥/原子保护，严禁 goroutine、HTTP Body、Timer 或连接泄漏。
- **生产敏感防线**：严禁将真实公网 IP、生产域名、Token、私钥或密码写入代码、测试、Mock 或日志。
- **显式错误与 KISS**：严禁静默吞掉关键 `error`；严禁为单实现结构拆碎片 interface、空转包装或大爆炸式重构。

## 4. 协同与工作流（TrellisX）

- **事前 Spec 路由**：改动代码或派发子代理/Swarm 前，先运行 `tlx spec match <拟改动路径...>` 获取关联 Spec，并将命中的最小路径直接提供给执行者。
- 涉及多文件修改、复杂排错或方案取舍的任务，遵循 `.trellis/workflow.md`（通过 `tlx` CLI 管理任务、Spec 路由/标脏、测试断言审计与 Skill 同步）。
- 贴合周边代码风格，不顺手重构无关文件；未经明确确认，不执行 `git push`、发版或修改线上资源。
- **上下文读取控制**：定位代码先用 `rg -l`/`rg -n`（或 `git grep`），>200 行文件先定位行号再分段读。
- **Spec 合并替换制**：`.trellis/spec/` 只记录源码单点不易体现的决策、隐形坑洞与外部契约；新增经验原地合并进对应主题，禁止追加发版日记、精确 `:line` 行号或硬编码当前版本号。
