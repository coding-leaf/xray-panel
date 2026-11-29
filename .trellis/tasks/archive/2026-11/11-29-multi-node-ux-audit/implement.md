# M1 Swarm 原生实施与编排方案

> 本实施计划专为原生 **Swarm 多代理并行协作** 设计：按「**零文件重叠的独占切片** + **模型分级（Neon 攻坚 / Hydrogen 繁杂）** + **`workspace:"share"` 隔离提交** + **独立 Verifier 交叉验收** + **`monitor` 防卡死** + **`plan.json` 可视化总览**」编排。

---

## 1. 模型分级策略（严格遵循用户指定）

| 分级 | 模型 ID | 适用角色与任务类型 |
| :--- | :--- | :--- |
| **难度攻坚** | `gemini-4-neon-high` (Gemini 4 Neon High) | 核心事务与并发安全、跨层 API 契约、复杂交互弹窗/抽屉重构、独立跨层质检 Verifier |
| **繁杂/多点适配** | `gemini-4-hydrogen-high` (Gemini 4 Hydrogen High) | 多页面筛选器改造、大文件局部适配、多页提示条补齐、Mock 数据对齐、Swarm 防卡死巡检 Monitor |

---

## 2. 零冲突文件所有权矩阵（Wave 1 四路完全并行）

每个 Author 使用 `workspace:"share"` 在独立工作副本中编码、构建、自测并**向自己的 share 分支 commit**；4 个 Author 之间**无任何共享写入文件**，从设计上根除合并冲突。

| Worker 名称 | 模型 | Workspace | 独占可写文件清单 | 核心交付与本地自验门禁 |
| :--- | :--- | :--- | :--- | :--- |
| **`be-core`** | `gemini-4-neon-high` | `share` | `internal/domain/node.go`<br>`internal/domain/repository.go`<br>`internal/adapter/repository/node_repo.go`<br>`internal/adapter/repository/node_repo_test.go`<br>`internal/service/node_service.go`<br>`internal/service/node_service_test.go`<br>`internal/delivery/http/handler_node.go`<br>`internal/delivery/http/router.go`<br>`internal/delivery/http/handler_agent_test.go` | R1 全部后端契约（摘要字段、`GET /admin/nodes/:id/dependencies`、`DeleteCascade` 单事务精确剔除 `users.inbound_tags`/`inbound_tag`、`DELETE ?action=cascade` + 无参 409 兼容）与单测/HTTP 集成测试；跑通 `mise x -- go test ./...` & `go vet ./...` 后 commit 并回报 SHA 与 JSON 契约摘要。 |
| **`fe-nodes-hub`** | `gemini-4-neon-high` | `share` | `web/src/api/nodes.ts`<br>`web/src/views/nodes/components/NodeDeleteModal.vue` *(新建)*<br>`web/src/views/nodes/composables/useNodes.ts`<br>`web/src/views/NodesView.vue`<br>`web/src/views/nodes/components/NodeOpsDrawer.vue` | R2 删节点智能依赖弹窗（依赖明细、中转断流预警、独立配置提示、跳转 `/inbounds?nodeId=`、勾选二次确认后一键级联删除）+ R4 节点列表入站数/独立配置徽标、`NodeOpsDrawer`「关联入站」Tab 与消除跳日志 `setActiveNode` 污染；跑通 `cd web && mise x -- npm run build` 后 commit。 |
| **`fe-inbounds-logs`** | `gemini-4-hydrogen-high` | `share` | `web/src/views/inbounds/composables/useInboundList.ts`<br>`web/src/views/InboundsView.vue`<br>`web/src/views/LogsView.vue`<br>`web/src/views/OutboundsView.vue`<br>`web/src/views/RoutingView.vue`<br>`web/src/views/DNSView.vue` | R3 入站网关默认全节点平铺（`nodeFilter='all'`、显式节点下拉含计数、支持 `?nodeId=` 初始化、移除切顶栏重置）+ R5 `LogsView` 局部 `effectiveNodeId` 与远端模式下保留「面板审计日志」Tab + 远端出站/路由/DNS 独立不继承提示条；跑通 `cd web && mise x -- npm run build` 后 commit。 |
| **`fe-mock`** | `gemini-4-hydrogen-high` | `share` | `web/src/mock/index.ts` | R1.3 前端 Mock 对齐：动态计算节点 `inboundCount`/`hasCustom*`、实现 `GET /admin/nodes/:id/dependencies` Mock、扩展 `DELETE /admin/nodes/:id?action=cascade`（清理关联入站与 mock 用户标签）及无参 409 冲突 Tag；跑通 `cd web && mise x -- npm run build` 后 commit。 |

> **契约同步防线**：`be-core`、`fe-nodes-hub`、`fe-mock` 统一严格以 [design.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-audit/design.md) §2.1 & §3.1 冻结字段名为准（`inboundCount`、`hasCustomOutbounds`、`hasCustomRouting`、`hasCustomDNS`、`boundInbounds`、`referencingOutbounds`、`canDelete`、`deletedInboundTags`、`?action=cascade`），实现四路 0 阻塞立即开工。若 `be-core` 因技术细节微调字段，须立即在板面 `@fe-nodes-hub @fe-mock` 广播。

---

## 3. Swarm 协作流、合流顺序与质检闭环（Wave 2）

```
Wave 1 (并行开发，各自 workspace:"share" 提交)
  ├── be-core          [Neon]     ──┐
  ├── fe-nodes-hub     [Neon]     ──┼──► Coordinator 按序 merge/cherry-pick 进主工作区
  ├── fe-inbounds-logs [Hydrogen] ──┤     (顺序: be-core -> fe-nodes-hub -> fe-inbounds-logs -> fe-mock)
  └── fe-mock          [Hydrogen] ──┘
                                         │
Wave 2 (合流后独立验收)                   ▼
  └── verifier [Neon, workspace:"inherit"]
        ├── 对照 check.jsonl + prd.md AC1~AC6 + design.md 审阅完整 git diff
        ├── 逐字段核对 Go JSON tag ↔ TS interface ↔ Mock 响应一致性
        ├── 跑全套离线门禁 (go test / go vet / go build / npm run build)
        └── 若发现问题 -> 直接 @对应作者 退回修复 -> 重新合流复验 -> [done]

常驻护航：monitor [Hydrogen] (加载 swarm_monitor，防全员静默卡死)
```

### Swarm UI Overview (`plan.json`) 线程规划
启动 Swarm 时同步写入 `<appData>/brain/<conversation-id>/.system_generated/swarm/plan.json`：
- **Thread 1 — 后端依赖预检与级联清理**：`["be-core"]`
- **Thread 2 — 节点管理与智能删节点闭环**：`["fe-nodes-hub"]`
- **Thread 3 — 入站全览、日志审计与远端提示**：`["fe-inbounds-logs", "fe-mock"]`
- **Thread 4 — 跨层契约审阅与全套门禁**：`["verifier"]`

### 板上通信约定（防止无效唤醒）
- 所有 Author 严禁修改 `.trellis/**`，严禁 `git push`，仅在自己的 `share` 工作区提交并在最终完成消息以 `@coordinator [done] <commit_sha> <摘要>` 汇报；
- 质检发现问题时，`@verifier` 直接 `@对应作者`（无需 CC `@coordinator`），修复并重新验证全部通过后再由 `@verifier` 发 `@coordinator [done]`；
- 最终交付汇报前，由 Coordinator 清理已完成的 share workers（合流确认无误后再 `kill`），并向板面发 `[done]` 收尾让 `monitor` 静默。

---

## 4. 全套离线质量门禁命令（Wave 2 `verifier` 必须实跑全绿）

```powershell
mise x -- go test ./...
mise x -- go vet ./...
mise x -- go build .
cd web; mise x -- npm run build
```

## 5. 高风险检查点（`verifier` 必查项）

1. `internal/adapter/repository/node_repo.go`：`DeleteCascade` 事务中清理 `users.inbound_tags` / `inbound_tag` 必须按逗号精确拆集合过滤，严禁 `LIKE` 子串替换误伤同名包含前缀的 Tag（如删 `jp` 误伤 `jp-2`）。
2. `internal/service/node_service.go`：`ListNodes` 无 N+1 查询；无参 `DeleteNode` 保持 `errors.Is(err, domain.ErrNodeHasInbounds)` 与既有 HTTP 测试兼容。
3. `web/src/views/LogsView.vue`：1600+ 行大文件仅做精准最小修改，不得破坏本机结构化筛选与远端命令轮询。
4. `web/src/views/nodes/components/NodeOpsDrawer.vue`：跳 `/logs?nodeId=` 不得再调用 `setActiveNode()` 污染全局状态。
5. 所有改动合并回主工作区后，严禁遗留未合流改动在已被 `kill` 的 `share` 工作区中。
