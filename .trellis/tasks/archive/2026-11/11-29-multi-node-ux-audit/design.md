# M1 技术设计方案：多节点 UX 止血闭环

## 1. 架构边界与改动分层

严格遵循 `internal/domain -> internal/service -> internal/adapter/repository -> internal/delivery/http` 与 `web/src/` 分层边界，保持 100% API 向后兼容与零新增第三方依赖（不引入 Pinia/Store）。

---

## 2. 后端设计 (Go)

### 2.1 领域模型扩展 (`internal/domain/node.go`, `internal/domain/repository.go`)

1. **`domain.Node` 新增非持久化摘要字段**（`gorm:"-"`，由 Service 层装配，不改数据库 Schema）：
   ```go
   InboundCount       int  `gorm:"-" json:"inboundCount"`
   HasCustomOutbounds bool `gorm:"-" json:"hasCustomOutbounds"`
   HasCustomRouting   bool `gorm:"-" json:"hasCustomRouting"`
   HasCustomDNS       bool `gorm:"-" json:"hasCustomDNS"`
   ```
   - 辅助方法 `(n *Node) PopulateConfigFlags()`：判断 `strings.TrimSpace(n.OutboundsJSON)` / `RoutingJSON` / `DNSJSON` 是否为有效非空配置（过滤 `""`、`"[]"`、`"{}"`、`"null"`）。

2. **新增依赖预检响应模型**（`internal/domain/node.go`）：
   ```go
   type NodeBoundInboundSummary struct {
       ID         uint   `json:"id"`
       Tag        string `json:"tag"`
       Remark     string `json:"remark"`
       Protocol   string `json:"protocol"`
       Port       int    `json:"port"`
       Enabled    bool   `json:"enabled"`
       SubExposed bool   `json:"subExposed"`
   }

   type NodeReferencingOutboundSummary struct {
       Tag           string `json:"tag"`
       Protocol      string `json:"protocol"`
       TargetAddress string `json:"targetAddress"`
       TargetPort    int    `json:"targetPort"`
   }

   type NodeDependencies struct {
       NodeID               uint                             `json:"nodeId"`
       NodeName             string                           `json:"nodeName"`
       CanDelete            bool                             `json:"canDelete"`
       BoundInbounds        []NodeBoundInboundSummary        `json:"boundInbounds"`
       ReferencingOutbounds []NodeReferencingOutboundSummary `json:"referencingOutbounds"`
       HasCustomOutbounds   bool                             `json:"hasCustomOutbounds"`
       HasCustomRouting     bool                             `json:"hasCustomRouting"`
       HasCustomDNS         bool                             `json:"hasCustomDNS"`
   }
   ```

3. **仓储接口扩展**（`internal/domain/repository.go` & `internal/adapter/repository/node_repo.go`）：
   - 新增 `DeleteCascade(ctx context.Context, id uint) ([]string, error)`：
     在单个 SQLite GORM 事务（`r.db.WithContext(ctx).Transaction(...)`）内完成：
     1. 查询归属该节点的全部 `inbounds`（`Where("node_id = ?", id)`），收集被删入站 `tags`；
     2. 若 `len(tags) > 0`，删除 `inbounds` 中 `node_id = ?` 的记录，并扫描 `users` 表中引用了这些 tag 的记录（精确匹配 `inbound_tag` 或按逗号拆分精确匹配 `inbound_tags`，避免 `LIKE` 误伤子串），剔除已删 tag 后回写 `inbound_tags` 与兼容列 `inbound_tag`（若原 `inbound_tag` 在被删集合中，重置为剩余首个 tag 或空串）；
     3. 删除 `node_traffic_batches`、`node_traffic_dailies` 及 `nodes` 表该记录（`RowsAffected == 0` 返回 `domain.ErrNotFound`）；
     4. 返回被删 `deletedTags` 供 Service 层记录审计日志或触发后续状态刷新。

### 2.2 Service 层编排 (`internal/service/node_service.go`)

1. **`ListNodes` / `GetNode` 填充摘要字段**：
   - `GetNode`：调用 `node.PopulateConfigFlags()`，若 `s.inboundRepo != nil` 则调用 `s.nodeRepo.CountInbounds` 填充 `InboundCount`；
   - `ListNodes`：复用已有的 `inboundRepo.ListAll(ctx)` 计数（若跳过哈希预加载路径也统一执行一次轻量 `COUNT(*) GROUP BY node_id` 或 `ListAll` 统计），为每个节点填充 `InboundCount` 与 `PopulateConfigFlags()`，避免 N+1 查询。

2. **`GetNodeDependencies(ctx context.Context, id uint) (*domain.NodeDependencies, error)`**：
   - 先校验 `node, err := s.nodeRepo.GetByID(ctx, id)`（不存在返回 `domain.ErrNotFound`）；
   - 查询 `inbounds, err := s.inboundRepo.FindByNodeID(ctx, id)`，映射为 `BoundInbounds`（空切片序列化为 `[]` 而非 `null`）；
   - 若 `s.localOutboundsProvider != nil` 且 `strings.TrimSpace(node.Host) != ""`，复用或提取 `extractOutboundTargetEndpoints(ob)`（与现有 `extractStaticRelayClients` 同源解析逻辑，避免重复造轮子），找出目标地址与 `node.Host` 匹配的本机出站，组装 `ReferencingOutbounds`；
   - 填充 `CanDelete: len(boundInbounds) == 0` 及 3 个 `HasCustom*` 标记。

3. **`DeleteNode` & `DeleteNodeWithAction(ctx context.Context, id uint, action string) ([]string, error)`**：
   - `action == ""`：保持原 `DeleteNode` 逻辑；当 `count > 0` 时若 `s.inboundRepo != nil` 附带冲突入站 Tag 摘要（如 `node 2 still has 1 bound inbound(s): [vps-jp]`），依然包裹 `domain.ErrNodeHasInbounds`；
   - `action == "cascade"`：校验节点存在 -> 调用 `s.nodeRepo.DeleteCascade(ctx, id)` -> 调用 `s.invalidateAuthCache()`、`s.purgeNodeMemoryState(id)`；
   - 其他 `action` 值：返回 `fmt.Errorf("%w: unsupported delete action %q", domain.ErrInvalidInput, action)`。

### 2.3 HTTP 路由与 Handler (`internal/delivery/http/router.go`, `internal/delivery/http/handler_node.go`)

- 在 `adminNodes := authGroup.Group("/admin/nodes")` 下新增：
  - `adminNodes.GET("/:id/dependencies", nodeHandler.Dependencies)`
- `NodeHandler.Delete`：
  - 读取 `action := strings.TrimSpace(c.Query("action"))`；
  - 调用 `h.nodeSvc.DeleteNodeWithAction(c.Request.Context(), id, action)`；
  - 错误映射：`ErrNotFound -> 404`、`ErrInvalidInput -> 400`、`ErrNodeHasInbounds -> 409`、其他 `-> 500`；
  - 审计日志明确记录是否为级联删除及同步清理的入站 Tag 列表；
  - 返回 `200 OK`：`{"message": "node deleted", "deletedInboundTags": [...]}`（无删入站时 `deletedInboundTags` 可省略或为空数组，保持兼容）。

---

## 3. 前端设计 (Vue 3 + TypeScript + Tailwind)

### 3.1 API 与类型 (`web/src/api/nodes.ts`, `web/src/mock/index.ts`)
- `NodeItem` 补充可选字段：`inboundCount?: number`, `hasCustomOutbounds?: boolean`, `hasCustomRouting?: boolean`, `hasCustomDNS?: boolean`。
- 新增类型 `NodeBoundInboundSummary`, `NodeReferencingOutboundSummary`, `NodeDependencies`。
- 新增 `getNodeDependencies(id: number)`，扩展 `deleteNode(id: number, action?: 'cascade')`（传入 `'cascade'` 时请求 `DELETE /admin/nodes/${id}?action=cascade`）。
- 同步在 `web/src/mock/index.ts` 实现依赖预检、级联删除与节点摘要字段，确保 Mock 模式无回归。

### 3.2 删节点智能确认弹窗 (`web/src/views/nodes/components/NodeDeleteModal.vue` + `useNodes.ts`)
- 新增独立组件 `NodeDeleteModal.vue`（替代 `useNodes.ts:219` 的 `window.confirm`）：
  - 打开时加载 `getNodeDependencies(node.id)`（展示 loading 态与错误重试）；
  - 分区渲染：
    1. **关联入站清单**（如有）：列出每条入站的 Remark/Tag、协议、端口、公开/仅中转徽标；附「前往处理入站」按钮（`router.push({ path: '/inbounds', query: { nodeId: String(node.id) } })`）；
    2. **中转断流预警**（如有 `referencingOutbounds`）：琥珀色警示框列出受影响的本机中转出站 Tag；
    3. **节点独立配置提示**（如有任一 `hasCustom*`）：提示删除节点会清空其独立出站/路由/DNS；
    4. **二次确认与执行**：若存在关联入站，要求勾选确认框后启用红色「级联删除节点与 N 条入站」按钮（调用 `deleteNode(node.id, 'cascade')`）；若无关联入站，直接启用「确认删除节点」按钮（调用 `deleteNode(node.id)`）。

### 3.3 入站网关默认全节点平铺 (`web/src/views/inbounds/composables/useInboundList.ts`, `web/src/views/InboundsView.vue`)
- 将 `showAllNodes: ref(false)` 替换为显式筛选状态 `nodeFilter: ref<'all' | number>('all')`（默认 `'all'`，即全站所有节点入站默认可见）；
- 初始化与路由联动：若 `route.query.nodeId` 存在且合法，自动设为对应 `Number(nodeId)`；否则默认 `'all'`；
- 移除 `watch(activeNodeId)` 强行重置全节点视图的逻辑，避免切换顶栏导致入站突然消失；
- 筛选栏将「查看全部节点」按钮替换为清晰的**节点下拉筛选器**（`全部节点 (总计)`、`本机 Master (N)`、各托管节点 `名称 (N)`），并在新建入站抽屉中传入合理的 `defaultNodeId`（若 `nodeFilter` 为具体节点则用它，否则沿用 `activeNodeId`）。

### 3.4 节点管理摘要与 `NodeOpsDrawer` 关联入站 Tab (`NodesView.vue`, `NodeOpsDrawer.vue`)
- `NodesView.vue`：在节点列表中新增「关联入站与配置」摘要信息（显示 `N 条入站` 可点击徽标 + `独立出站`/`独立路由`/`独立DNS` 迷你标记），点击入站徽标直接打开该节点 `NodeOpsDrawer` 并定位至「关联入站」Tab；
- `NodeOpsDrawer.vue`：
  - 新增 `inbounds` Tab（默认可切换：`概览` / `关联入站` / `实时日志` / `编译配置` / `GeoData`）；
  - 在「关联入站」Tab 中调用 `GET /inbounds?nodeId=<node.id>`，展示该节点所有入站，支持原地打开 `InboundFormDrawer`（`default-node-id="node.id"`）新建/编辑，以及删除入站并触发 `emit('inbounds-changed')` 刷新节点列表摘要；
  - 消除全局状态污染：点击「前往完整日志页」时直接 `router.push({ path: '/logs', query: { nodeId: String(node.id) } })`，**不再调用 `setActiveNode(node.id)`**；点击「前往编辑」跳转 `/config` 时仅在 Master 时跳转，远端节点不静默改全局状态。

### 3.5 日志页审计防蒸发与远端独立配置提示 (`LogsView.vue`, `OutboundsView.vue`, `RoutingView.vue`, `DNSView.vue`)
- `LogsView.vue`：
  - 引入局部 `effectiveNodeId`（若 `route.query.nodeId` 存在则优先展示该节点，**不调用 `setActiveNode`** 污染全局 `localStorage`）；
  - 将「审计日志 (Audit)」抽离为全模式始终可见的顶部 Tab（`节点运行日志` / `面板审计日志`），彻底解决切到远端节点后审计日志入口消失的问题；
- `OutboundsView.vue`、`RoutingView.vue`、`DNSView.vue`：
  - 当 `isRemoteNode` 为真时，在页面顶部状态条增加清晰提示：「当前为远端节点独立配置，**不继承主控 Master**（留空将使用 Xray 默认回退行为）」。

---

## 4. 兼容性、并发与回滚考量

- **向后兼容**：无参 `DELETE /admin/nodes/:id` 与原 409 契约保持完全兼容；`GET /admin/nodes` 仅增量新增 JSON 字段；所有既有测试无需改接口语义即可通过。
- **并发与事务安全**：`DeleteCascade` 在单个 SQLite 事务内完成入站删除、用户标签清理与节点删除，避免部分删除导致孤儿数据；不持锁执行外部 I/O。
- **回滚方案**：纯增量 API + 前端视图改动，无不可逆数据库 Schema 变更，git revert 即可无损回滚。
