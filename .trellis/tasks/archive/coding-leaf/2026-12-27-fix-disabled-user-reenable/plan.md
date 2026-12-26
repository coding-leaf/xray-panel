# Plan: fix-disabled-user-reenable

## 本片目标与改动（一个可独立验收的结果）
修复“用户携带已删除/停用入站标签时，停用后无法再次启用（报 `add updated user to xray inbound <tag> failed: resource not found`）”的缺陷，对齐 `Manager.AddUser`/`RemoveUser` 的跳过与错误语义，守住 `CreateUser` 不存在标签的 404 校验契约，并在 `updateUser` 链路自动自愈历史残留的孤立标签（含隐藏的遗留 `InboundTag`）。

### 预期行为与通过条件
1. **Xray `Manager.AddUser` / `RemoveUser` 语义对齐**（`internal/adapter/xray/manager.go`）：
   - `AddUser`：
     - `m.inboundRepo == nil` 返回 `domain.ErrNotFound`（防空指针）；
     - `GetByTag` 返回 `domain.ErrNotFound` 或 `inbound == nil` 时记 `slog.Warn` 并返回 `nil`，不再阻塞启用/编辑/重置流量/重置 Token/解封/月度重置等运行链路；
     - `GetByTag` 返回其他非 `ErrNotFound` 仓储错误时直接返回 `err`（Fail-Closed）；
     - `!inbound.Enabled` 时记 `slog.Debug` 并返回 `nil`（与 `RemoveUser` 及 `CompileToJSON` 对齐，已停用本地入站不误调 gRPC）。
   - `RemoveUser`：
     - 同步收口非 `ErrNotFound` 仓储错误为直接返回 `err`（Fail-Closed），避免仓储异常时错误穿透到本地 gRPC 误操作远端或已停用入站。
2. **守住 `CreateUser` 不存在标签校验契约**（`internal/service/user_mutations.go`）：
   - 因 `Manager.AddUser` 改为跳过 `ErrNotFound`，在 `CreateUser` 落库前（当 `s.inboundRepo != nil`）逐个校验目标 `tags`：遇到 `domain.ErrNotFound`（或 `inbound == nil`）返回 `fmt.Errorf("%w: 入站节点 %s 不存在", domain.ErrNotFound, t)`（保持既有 HTTP 404 契约，避免静默返回 201 创建幽灵用户）；遇到其他仓储错误直接 Fail-Closed 返回。
3. **`updateUser` 自动自愈历史孤立标签（方案 B，严格顺序与遗留字段覆盖）**（`internal/service/user_mutations.go`）：
   - 执行位置：**严格位于**应用 `dto.InboundTags`/`dto.InboundTag`（第 338–349 行）**之后**、`newTags := updatedUser.GetInboundTagList()` **之前**（避免被 `preserveUserUpdateDTO` 带入的旧值覆写还原）。
   - 检查集合：同时覆盖 `updatedUser.GetInboundTagList()` **以及独立的 `strings.TrimSpace(updatedUser.InboundTag)`**（防止 `InboundTags` 非空时遗留 `InboundTag` 隐藏脏标签并在日后复活）。
   - 区分历史脏标签与新增误填标签：
     - 对本就存在于 `oldSnapshot`（`oldTags` 或 `strings.TrimSpace(oldSnapshot.InboundTag)`）且 `GetByTag` 明确返回 `domain.ErrNotFound`（或 `inbound == nil`）的标签，归入 `missingSet`，复用 `domain.FilterDeletedInboundTags` 清理 `updatedUser.InboundTags` / `updatedUser.InboundTag` 并记 `slog.WarnContext` 随本次更新持久化（允许全部孤立时清为空串，与 `DeleteInbound` 语义一致）；
     - 对 `oldSnapshot` 中原本不存在、本次 `dto` **新传入**且 `GetByTag` 返回 `domain.ErrNotFound` 的标签，直接返回 `fmt.Errorf("%w: 入站节点 %s 不存在", domain.ErrNotFound, tag)`（防止直接调 `PUT /api/users/:id` 传错 tag 静默 200 丢失）；
     - 任意非 `ErrNotFound` 仓储错误直接 Fail-Closed 返回，不静默删标签。
4. **行为级测试补齐**：
   - `internal/adapter/xray/manager_test.go`：
     - `AddUser` 覆盖缺失入站（`ErrNotFound` → 跳过且 0 gRPC 调用）、已停用本地入站（`Enabled: false` → 跳过且 0 gRPC 调用）、非 `ErrNotFound` 仓储错误（返回错误且 0 gRPC 调用）、已启用本地入站（到达本地 gRPC 替身）；
     - `RemoveUser` 补充非 `ErrNotFound` 仓储错误 Fail-Closed 断言。
   - `internal/service/user_service_test.go`：
     - `CreateUser` 传入不存在入站标签（`inboundRepo != nil`）仍返回 `domain.ErrNotFound` 且不落库；
     - 真实 `UserService` + `xray.Manager`（连本地 gRPC 替身）链路：
       - 用户含「孤立标签 `tr-direct` + 有效本地标签 `local-vless`」执行 `BatchSetStatus(false)` → `BatchSetStatus(true)` 成功，DB 自动清理 `tr-direct` 仅保留 `local-vless`，有效入站收到真实 `AddUser`；
       - 用户「仅含孤立标签 `tr-direct`」执行 `BatchSetStatus(false)` → `SetUserEnabled(true)` 成功，`InboundTags` 与 `InboundTag` 均清理为 `""`（不被 `preserveUserUpdateDTO` 还原）；
       - 用户「有效 `InboundTags: "local-vless"` + 隐藏孤立遗留 `InboundTag: "tr-direct"`」更新后遗留 `InboundTag` 被正确清理为 `"local-vless"`；
       - `UpdateUser` 传入原本不在 `oldSnapshot` 中的新不存在标签返回 `domain.ErrNotFound`（不静默 200）；
       - 用户含「已停用本地入站 + 有效本地入站」停用再启用成功，已停用入站不触发 gRPC 错误。

- **留待后续切片**：**切片 2（入站改名全链路一致性）**——经对抗审查确认，`ConfigService.UpdateInbound` 改名涉及跨层联动：
  1. `UpdateInbound` 标签校验（`TrimSpace`、空值 `ErrInvalidInput`、重名 `ErrAlreadyExists` 409、传播 `GetByID` 错误）；
  2. 用户标签级联（`domain.RenameInboundTag` + `inboundRepo.Update` 后 / `recompileAndApplyLocked` 前双回滚）；
  3. 路由规则级联（本地 `config.json` 与远端 `node.RoutingJSON` 的 `routing.rules[].inboundTag` 及 `ensureSubRouteRules`）；
  4. 前端 `web/src/views/inbounds/components/InboundFormDrawer.vue` 改名后用过期 `props.usersList` 回写旧标签与漏删解绑用户的问题。
  上述四项构成独立可验收的跨端切片，避免在本片内做半截改名级联引入新缺陷。

## 不动区与风险
- **不动区**：
  - 不修改 `internal/service/config_inbound.go`、`internal/service/config_raw_sync.go`、`internal/domain/user.go`、前端文件、数据库 Schema、HTTP 契约、`cmd/agent` 及工作区既有未提交改动。
- **风险与对策**：
  - **其余不走 `updateUser` 的路径**（`ResetTraffic`/`BatchResetTraffic`/`ResetSubToken`/`UnsuspendUser`/`CheckAndResetMonthlyTrafficAt`/`ip_limit_service`）：在 `Manager.AddUser` 跳过 `ErrNotFound` 与 `!Enabled` 后均不再报错阻塞，但 DB 中的孤立标签待下次 `updateUser` 才自愈（已核实 `SubService`/`CompileToJSON`/`BuildRemoteNodeUsers` 均按现存入站过滤，无功能阻塞）。
  - **既有测试兼容性**：对抗审查已核对全仓传入非空 `inboundRepo` 的 `NewUserService` 测试夹具，均已预置对应入站标签；编码阶段仍全量实跑 `go test ./...` 兜底。

## 验证方式
1. 先跑 Red→Green 目标单测（先复现失败再最小修改转绿）：
   - `mise x -- go test -v ./internal/adapter/xray -run "TestManager_AddUser|TestManager_RemoveUser"`
   - `mise x -- go test -v ./internal/service -run "TestUserService_(CreateUser|BatchSetStatus|SetUserEnabled|UpdateUser)"`
2. 独立只读验收（`tlx-verify`）实跑全量门禁与竞态检查：
   - `mise x -- go test ./... && mise x -- go vet ./...`
   - `CGO_ENABLED=1 mise x -- go test -race ./internal/adapter/xray/... ./internal/service/...`
   - `node .trellis/bin/cli.js diff-tests && node .trellis/bin/cli.js spec check`
   - 已知未测项：真实线上 SQLite 库与真实 Xray-core 进程交互（本片通过本地 gRPC `HandlerServiceServer` 替身验证 gRPC 调用边界）。

## 关键文件与接力
- **关键文件**：
  - `internal/adapter/xray/manager.go`
  - `internal/adapter/xray/manager_test.go`
  - `internal/service/user_mutations.go`
  - `internal/service/user_service_test.go`
- **治理变更**：无
- **并行编排（`/swarm`，模型 `gemini-helium-high`）**：
  - 组 1 `xray-mgr`（`gemini-helium-high`，`workspace: inherit`）：独占 `internal/adapter/xray/manager.go`、`internal/adapter/xray/manager_test.go`；
  - 组 2 `user-svc`（`gemini-helium-high`，`workspace: inherit`）：独占 `internal/service/user_mutations.go`、`internal/service/user_service_test.go`；
  - 共享契约：`Manager.AddUser` 对 `domain.ErrNotFound`/`inbound == nil`/`!inbound.Enabled` 跳过返 `nil`，对其他仓储错误 Fail-Closed 返错；`Manager.RemoveUser` 对非 `ErrNotFound` 仓储错误 Fail-Closed 返错；`CreateUser` 落库前校验 `inboundRepo.GetByTag`；`updateUser` 在赋值后、`newTags` 前自愈 `oldSnapshot` 既有孤立标签（含独立 `InboundTag`）并拒绝 `dto` 新增不存在标签；
  - 独立验收 `verifier`（`gemini-helium-high`，只读，两组完成后派发）：按 `tlx-verify` 独立核查并跑全量验收命令。
- **决策与理由**：
  - **已拍板（选方案 B 弃纯方案 A）**：除对齐 `Manager.AddUser`/`RemoveUser` 外，在 `updateUser` 中自动清理已落库的孤立标签，避免脏标签持续残留在用户记录中。
  - **对抗审查修订 1（守住 `CreateUser` 与新增误填标签校验）**：原先假设 `CreateUser` 可不动，经审查发现它原本依赖 `Manager.AddUser` 拦截不存在标签返回 404，若放空会退化为静默 201 幽灵用户；故补回 `CreateUser` 入库前存在性校验，并在 `updateUser` 中区分“历史残留孤立标签（自愈清理）”与“本次新传不存在标签（404 拒绝）”。
  - **对抗审查修订 2（将入站改名全链路拆为后续切片）**：经审查发现 `UpdateInbound` 改名同时影响本地/远端 `routing.rules[].inboundTag`（含 `ensureSubRouteRules`）以及前端 `InboundFormDrawer.vue` 过期 `props.usersList` 竞态回写（甚至导致解绑用户越权残留）；若在本片仅做用户表级联属于半成品且破坏单切片边界，故拆入后续切片独立完整交付。重评前提：若你希望本片直接合并前后端+路由规则改名全链路，可再调整计划。
  - **待确认默认假设（历史冷数据清理）**：采用“编辑/切换状态时按需自愈”，不在启动期做全表扫描迁移脚本（`Manager.AddUser` 修复后冷数据已不阻塞任何运行链路，且避免启动期误删）。
- **下一步**：待用户确认修订后的 `plan.md` 后，执行 `node .trellis/bin/cli.js task start fix-disabled-user-reenable` 进入 `building` 态，按 `tlx-build` 先写 Red 测试再最小实现转绿，完成后派独立只读子代理执行 `tlx-verify`。
