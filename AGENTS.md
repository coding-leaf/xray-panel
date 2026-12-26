# xray-panel

> Go（Gin + 纯 Go SQLite + Xray gRPC）+ Vue 3 / Tailwind / Vite（`go:embed` 单二进制）代理管理面板与远端守护进程（`cmd/agent`），运行环境由 `mise.toml` 统一接管。

## 验收命令（改完代码按影响面实跑）

- 全套门禁（test + vet + typecheck + 前端构建 + strict spec）：`mise run gate`
- 二进制构建：`mise x -- go build . && mise x -- go build ./cmd/agent`
- 并发改动竞态检查：`CGO_ENABLED=1 mise x -- go test -race ./...`
- Spec 与测试断言审计：`tlx spec check --strict && tlx diff-tests`

## 真实暗坑与安全边界

- 工具链统一通过 `mise` 执行（`mise run ...` / `mise x -- ...`），避免与本机全局 Go/Node 版本不一致。
- `cmd/agent` / `internal/agent` 是独立低内存远端守护进程，保持零重依赖。
- 不要将真实公网 IP、生产域名、Token、私钥或密码写入代码、测试、Mock 或日志。
- 涉及公共 API、数据库 Schema、核心持久化格式变更，或新增跨模块实体/导航前先与用户确认（同步核对级联删除与缓存/`mock/`）。

## 协同约定

- 贴合周边风格与注释密度，围绕当前切片真实需求保持结构简洁；同仓既有校验、契约与工具逻辑统一收口复用；当目标文件体量较大或承载多子域职责时，将新增子域拆分为独立子模块/子组件挂接；修改范围聚焦本片关联链路，涉及 `git push`、发版或线上资源变更前先经用户确认。
- 遇到真实业务歧义先用大白话对齐，意图明确即直接推进；完成后开头用 3 行大白话说明改了什么、如何实测、残余风险（无则写无）。
- 轻量改动直接改 → 跑验收命令 → 简短汇报；复杂任务走 `tlx-plan` 与 `node .trellis/bin/cli.js task create <slug>`（可按需 `spec match <paths...>`，切会话用 `task use <slug>`）→ 确认后 `task start` 按 `tlx-build` 编码 → 独立只读 `tlx-verify` → 提交后 `task archive`；重复踩坑或纠偏走 `tlx-distill`。
