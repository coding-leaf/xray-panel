# Plan: inbound-tag-rename-cascade

## 本片目标与改动（一个可独立验收的结果）
补齐入站节点 `Tag` 改名时的全链路一致性与前后端校验契约：在后端 `ConfigService.UpdateInbound` 补全 `Tag`/`ID` 合法性与唯一性校验，并在单次锁内按严格顺序级联更新用户标签、本机/远端路由规则（保留规则优先级且支持全链路 Saga 回滚）；在前端 `InboundFormDrawer.vue` 消除改名后使用过期 `props.usersList` 回写旧标签与漏删解绑用户的竞态缺陷，并同步补齐 `web/src/mock/` 演示层契约。

### 预期行为与通过条件
1. **领域纯函数 `domain.RenameInboundTag`**（`internal/domain/user.go`）：
   - 紧邻 `FilterDeletedInboundTags` 新增 `RenameInboundTag(rawTags, rawLegacyTag, oldTag, newTag string) (string, string, bool)`；
   - 对 `oldTag`/`newTag` 做 `TrimSpace`；空值或同值或未命中时返回 `(rawTags, rawLegacyTag, false)` 不改写无关格式；
   - 精确大小写匹配替换 `rawTags`（命中时保序去重，如 `"a,old,new,b"` → `"a,new,b"`），并独立处理遗留 `rawLegacyTag`（命中则替换为 `newTag`，未命中不动）。
2. **后端 `CreateInbound` / `UpdateInbound` 校验与级联回滚**（`internal/service/config_inbound.go`、`internal/service/config_routing.go`、`internal/service/config_service.go`、`internal/service/config_outbound_dns.go`）：
   - **Tag 与 ID 校验**：
     - `CreateInbound` 与 `UpdateInbound` 统一对 `inbound.Tag` 就地 `TrimSpace`；为空返 `domain.ErrInvalidInput`（400）；为保留字 `strings.EqualFold(tag, "api")` 返 `domain.ErrInvalidInput`（400）；
     - `UpdateInbound` 拒绝 `inbound.ID == 0`（返 `domain.ErrInvalidInput` 400，堵住 GORM `Save` 静默 upsert 漏洞，并同步更新 `config_service_test.go:43-70,132`）；
     - `UpdateInbound` 不再吞掉 `inboundRepo.GetByID` 错误（`ErrNotFound` 返 404，其他 DB 错直接返错）；
     - 当 `tagChanged`（`oldTag != "" && oldTag != newTag`）时，通过 `inboundRepo.GetByTag(ctx, newTag)` 预检重名（存在且 `other.ID != inbound.ID` 返 `domain.ErrAlreadyExists` 409；其他非 `ErrNotFound` 错直接返错）。
   - **路由规则重命名纯函数**（`internal/service/config_routing.go`）：
     - 新增 `renameInboundTagInRouting(cfg *domain.RoutingConfig, oldTag, newTag string) bool`：遍历 `cfg.Rules` 替换 `r.InboundTag` 中精确/去空白匹配的 `oldTag` 为 `newTag`，并在同条规则内保序去重（同时覆盖自定义规则与 SubRoute 回退规则）。
   - **严格执行顺序与全链路 Saga 回滚（`ConfigService.mu.Lock()` 内，严守 `ConfigService.mu -> NodeService.mu` 锁序）**：
     1. 落库前预读计算：若 `tagChanged && s.userRepo != nil` 预拉用户并算出 `[]userTagPatch`；若 `tagChanged && prevNodeID != 0 && prevNodeID == inbound.NodeID && s.nodeRepo != nil` 预读 `prevNode` 并预解析/重写非空 `prevNode.RoutingJSON`（畸形 JSON 在落库前即拦截失败）。
     2. `inboundRepo.Update(ctx, inbound)` 落库。
     3. 批量更新受影响用户标签（记录 `updatedUserSnapshots`）；失败则使用 `createCompensatingContext(ctx, 15*time.Second)` 回滚已改用户与 `existingSnapshot`。
     4. 若远端路由发生变化，调 `s.nodeRepo.UpdateNodeConfig(ctx, prevNodeID, prevNode.OutboundsJSON, rewrittenRoutingJSON, prevNode.DNSJSON)`；失败则逆序回滚用户与入站。
     5. 失效受影响节点缓存（`prevNodeID`、`inbound.NodeID`）。
     6. 本机配置受影响（`inbound.NodeID == 0 || prevNodeID == 0`）时，通过向 `recompileLocalConfigLocked` / `readParsedSectionsLocked` 传入可选 `preNormalizeRouting` 钩子：在 `tagChanged && prevNodeID == 0 && inbound.NodeID == 0` 时，于 `normalizeRoutingConfig` / `ensureSubRouteRules` **之前**执行 `renameInboundTagInRouting`（防止 `ensureSubRouteRules` 删除旧回退规则后追加到底部丢失优先级，并同步迁移自定义规则）；失败时逆序回滚远端路由（如有）、已改用户、入站快照并重新失效节点缓存。
3. **前端 `InboundFormDrawer.vue` 竞态修复**（`web/src/views/inbounds/components/InboundFormDrawer.vue`）：
   - 全程统一使用 `const trimmedTag = (form.value.tag || '').trim()` 替代未裁剪的 `form.value.tag`；
   - 维护 `inboundSaved` 标记：在 `updateInbound`/`createInbound` 成功后置 `true`，并**重新调用 `await getUsers()` 拉取已失效缓存后的最新用户列表**（而非遍历过期的 `props.usersList`）；
   - 使用 `splitDelimitedList` + 保序去重比对绑定差异（并在改名时兜底剔除残余 `oldTag`），仅对 `shouldHave !== has` 的用户发起 `updateUser`；
   - 若 `inboundSaved` 已为 `true` 但后续某次 `updateUser` 失败，仍在 `finally`/错误处理路径触发 `emit('saved')` 刷新父视图，避免列表和抽屉停留在旧状态。
4. **Mock 演示层同步**（`web/src/mock/state/nodeHelpers.ts`、`web/src/mock/handlers/inbounds.ts`）：
   - 严守零静态污染红线（**严禁**导入 `web/src/utils/xrayStream.ts`）；
   - 在 `nodeHelpers.ts` 新增 `renameInboundTagInMockUsers` 与 `renameInboundTagInMockRouting`；
   - 在 `handlers/inbounds.ts` 的 `POST /inbounds` 与 `PUT /inbounds/:id` 补齐 `tag` 裁剪、空值/保留字 `"api"` 返 `mockInvalidInput`、重名返 `mockConflict`（409）、缺失 ID 返 `mockNotFound`（404），以及 `PUT` 改名时级联更新 `state.users` 与对应节点路由（`nodeId === 0` 更新 `state.routing`，`nodeId !== 0` 且归属节点未变时更新 `state.nodes[].routingJson`）。
5. **行为级测试补齐**：
   - `internal/domain/user_test.go`：`RenameInboundTag` 表驱动边界测试（多标签、保序去重、前缀安全 `jp` vs `jp-2`、仅遗留 `InboundTag`、无关遗留字段、空/同值/未命中无变更）；
   - `internal/service/config_service_test.go`：
     - 迁移 `mockInboundRepoForConfig` 及 L132 补齐 `ID > 0` 与 `GetByID`；
     - 校验单测（空白 tag / `"api"` / `"API"` → `ErrInvalidInput`，`ID == 0` → `ErrInvalidInput`，不存在 ID → `ErrNotFound`，重名 → `ErrAlreadyExists`）；
     - 本地入站改名级联：验证用户 `InboundTags`/`InboundTag`、自定义 `routing.rules[].inboundTag` 及 SubRoute 回退规则**均原位保留顺序**更新为 `newTag`；
     - 远端节点入站改名级联：验证用户标签 + `node.RoutingJSON` 更新 + `NodeService` 缓存失效；
     - Saga 回滚：验证用户更新失败、远端路由更新失败、本地重编译失败均完整回滚入站、用户与远端路由。
   - `internal/delivery/http/handler_inbound_test.go`：HTTP 端到端状态码断言（空/空白 tag 400、`"api"` 400、不存在 ID 404、重名 409、合法改名 200）。

- **留待后续切片**：无（本片完整覆盖入站改名的后端校验、用户/路由级联回滚、前端抽屉竞态修复与 Mock 对齐）。

## 不动区与风险
- **不动区**：
  - 不修改数据库 Schema、`cmd/agent`、`internal/service/config_raw_sync.go`、`web/src/views/InboundsView.vue` / `UsersView.vue` / `RoutingView.vue` / `TopologyView.vue`（已核实经 `api.put` 全站缓存失效与 `useKeepAliveRefresh` 自动刷新），不触碰工作区既有未提交无关文件。
- **风险与对策**：
  - **`web/src/mock/` 分包污染**：严禁引入 `xrayStream.ts`，通过 `cd web && mise x -- npm run build:demo` 实测验证 `mock-demo` 分包隔离；
  - **`supervisor.Reload` 失败的磁盘回滚**：沿用既有 `recompileAndApplyLocked` 约定（回滚 DB 与缓存，不改写既有磁盘回滚机制），列为已知残余风险；
  - **前端自动化单测缺口**：`web/` 无前端单测框架，通过 `typecheck` + `format:check` + `lint` + `build:demo` + `mise run gate` 验证静态与构建完整性，并将交互式 UI 实测列为已知未测项。

## 验证方式
1. Red→Green 后端目标单测：
   - `mise x -- go test -v ./internal/domain -run "TestRenameInboundTag|TestFilterDeletedInboundTags"`
   - `mise x -- go test -v ./internal/service -run "TestConfigService_(UpdateInbound|CreateInbound|SagaRollback|LegacyBoundUser)"`
   - `mise x -- go test -v ./internal/delivery/http -run "TestInboundHandler"`
2. 前端与 Mock 门禁：
   - `cd web && mise x -- npm run typecheck && mise x -- npm run format:check && mise x -- npm run lint && mise x -- npm run build:demo`
3. 独立只读验收（`tlx-verify`）全量门禁与竞态检查：
   - `mise run gate`
   - `CGO_ENABLED=1 mise x -- go test -race ./internal/domain/... ./internal/service/... ./internal/delivery/http/...`
   - `mise x -- go build . && mise x -- go build ./cmd/agent`
   - `node .trellis/bin/cli.js diff-tests && node .trellis/bin/cli.js spec check`
   - 已知未测项：前端无自动单测框架，Demo/实机浏览器交互（勾选/取消绑定用户同时改名、409 冲突提示、含首尾空格改名）需手工抽验。

## 关键文件与接力
- **关键文件**：
  - `internal/domain/user.go`、`internal/domain/user_test.go`
  - `internal/service/config_inbound.go`、`internal/service/config_routing.go`、`internal/service/config_service.go`、`internal/service/config_outbound_dns.go`、`internal/service/config_service_test.go`
  - `internal/delivery/http/handler_inbound_test.go`
  - `web/src/views/inbounds/components/InboundFormDrawer.vue`
  - `web/src/mock/state/nodeHelpers.ts`、`web/src/mock/handlers/inbounds.ts`
- **治理变更**：`.trellis/spec/backend/xray-and-protocol.md`（若用户确认同步落盘切片 1 的 `tlx-distill` 契约草稿；若暂不落盘则本片保持不动）
- **并行编排（`/swarm`，模型 `gemini-helium-high`）**：
  - 组 1 `be-rename`（`gemini-helium-high`，`workspace: inherit`）：独占上述全部后端 `.go` 与 `_test.go` 文件；
  - 组 2 `fe-rename`（`gemini-helium-high`，`workspace: inherit`）：独占 `InboundFormDrawer.vue`、`web/src/mock/state/nodeHelpers.ts`、`web/src/mock/handlers/inbounds.ts`；
  - 共享契约：`PUT /inbounds/:id` 裁剪 `tag`、空/保留字 `"api"` 返 400、重名返 409、不存在 ID 返 404；成功改名后后端原子级联用户与归属节点路由规则，前端 `InboundFormDrawer.vue` 改用 `await getUsers()` 同步绑定变更；
  - 独立验收 `verifier`（`gemini-helium-high`，只读，两组完成后派发）：按 `tlx-verify` 全量验收。
- **决策与理由**：
  - **在 `normalizeRoutingConfig` / `ensureSubRouteRules` 之前重写 `oldTag -> newTag`**：避免因 DB 已改名导致 `ensureSubRouteRules` 先删旧回退规则再追加到底部丢失优先级，同时避免自定义规则成为死规则。
  - **前端改用 `await getUsers()` 而非本地拼凑 `props.usersList`**：`api.put` 已自动清全站 GET 缓存，重拉一次保证与后端级联后的真实状态一致且不覆盖并发编辑。
  - **待确认默认假设 1（跨节点移动同时改名）**：当 `prevNodeID != inbound.NodeID` 时，默认不自动重写原节点自定义路由规则（仅归属节点未变时重写；本机旧 SubRoute 回退规则由 `ensureSubRouteRules` 自动清理）。
  - **待确认默认假设 2（保留字 `"api"` 大小写）**：默认大小写不敏感拦截（`strings.EqualFold(tag, "api")` → 400）。
  - **待确认默认假设 3（`UpdateInbound` 传 `ID == 0`）**：默认在服务层直接返 400 `ErrInvalidInput` 并同步更新 `config_service_test.go:132`，堵住 GORM `Save` 静默 upsert 漏洞。
- **下一步**：待用户确认（1）切片 1 `tlx-distill` 草稿与（2）本 `plan.md` 及上述默认假设后，先执行 `node .trellis/bin/cli.js task start inbound-tag-rename-cascade` 进入 `building` 态，再按并行编排拉起 Helium Swarm 开工。
