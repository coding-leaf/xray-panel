# 实施计划：文档体系更新、瘦身与历史实现复盘

## 执行方式

本任务为纯文档重构、清理与复盘收敛，所有事实证据已在 3 份 `research/*.md` 中核验完毕，适合在主会话或并行写作下直接精准重写（可按文件组高效推进并在结束后执行统一核查与门禁验证）。

## 有序实施清单

1. **任务启动**：经用户审批后执行 `python -X utf8 ./.trellis/scripts/task.py start 11-30-docs-slim-and-retrospective`。
2. **重构 `.trellis/spec/backend/`（6 → 5 文件）**：
   - 合并重写 `backend/index.md`，删除 `backend/directory-structure.md`；
   - 更新瘦身 `backend/database-guidelines.md`、`backend/error-handling.md`、`backend/logging-guidelines.md`、`backend/quality-guidelines.md`。
3. **重构 `.trellis/spec/frontend/`（5 → 4 文件）**：
   - 合并重写 `frontend/index.md`，删除 `frontend/directory-structure.md`；
   - 更新瘦身 `frontend/api-and-dataflow.md`、`frontend/components-and-routing.md`、`frontend/quality-guidelines.md`。
4. **重构 `.trellis/spec/guides/`（4 → 3 文件）**：
   - 合并重写 `guides/index.md`，删除 `guides/review-3pass-guide.md`；
   - 清除污染并重写 `guides/code-reuse-thinking-guide.md`、`guides/cross-layer-thinking-guide.md`。
5. **更新并瘦身核心项目文档**：
   - 先读取工作区当前 `AGENTS.md` 原文，保持 `<!-- TRELLIS:START -->...<!-- TRELLIS:END -->` 原样，修正并精简正文；
   - 读取并更新瘦身 `README.md`；
   - 按 `v2.9.0` 架构真相重写瘦身 `docs/ARCHITECTURE_AND_LOGIC.md`。
6. **清理历史归档与悬空任务**：
   - 删除 `docs/archive/`（27 文件）；
   - 解除 `11-19-multi-node-direct-agent` 对 `11-19-m4-invite-code-onboarding` 的子任务关联，删除 `.trellis/tasks/11-19-m4-invite-code-onboarding/`，并归档 `11-19-multi-node-direct-agent`（`--skip-branch-validation`）。
7. **交叉验收与全套质量门禁**：
   - 执行污染/过期词零命中检查（AC1）、文件数/行数统计与相对链接完整性检查（AC2）、任务列表检查（AC4）；
   - 执行全量后端与前端离线门禁（AC5）；
   - 输出最终变更报告与“过往实现期间本可避免问题”结构化复盘（AC6）。

## 验证命令

```powershell
# AC1: 污染与过时词检查
rg -n "createPinia|cli_adapter|docs-site|giget|ThreadChannelEvent|v2\.6\.5|v2\.8\.2|Layer 3|Layer 4" .trellis/spec AGENTS.md README.md docs/ARCHITECTURE_AND_LOGIC.md

# AC2: 行数统计与任务状态检查
Get-ChildItem -Recurse .trellis/spec -Filter *.md | ForEach-Object { "{0,4}  {1}" -f (Get-Content $_.FullName).Count, $_.FullName }
python -X utf8 ./.trellis/scripts/task.py list

# AC5: 项目质量门禁
mise x -- go test ./...
mise x -- go vet ./...
mise x -- go build .
mise x -- go build ./cmd/agent
cd web && mise x -- npm run typecheck && mise x -- npm run build
```

## 风险点与回滚点

- **风险点 1**：`AGENTS.md` 已有未提交的工作区改动 -> 修改前先 `read_file` 完整比对，保留 `TRELLIS:START..END` 原样；
- **风险点 2**：删除 `docs/archive/` 为大批量文件删除 -> 所有已追踪文件均可随时用 `git checkout -- docs/archive` 恢复；
- **风险点 3**：`11-19-m4-invite-code-onboarding` 为未追踪目录 -> 已获用户明确批准删除（其 18 行内容已在规划对话中说明）。
