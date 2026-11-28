# Error Handling Guidelines

> 显式错误传播与 HTTP 交付契约

---

## 核心原则

1. **绝对禁止静默吞错**：
   - 严禁用 `_ = ...` 忽略可能失败的 I/O、数据库操作或 gRPC 调用；
   - 无法处理的错误必须显式返回上层，并包裹上下文。

2. **错误上下文包裹 (`%w`)**：
   使用 `%w` 包装底层错误，保持 `errors.Is` / `errors.As` 链条可用：
   ```go
   if err != nil {
       return nil, fmt.Errorf("open sqlite db failed: %w", err)
   }
   ```
   参考 `internal/adapter/repository/sqlite_db.go:32`。

3. **HTTP 交付层错误映射**：
   - 内部错误不可原样无过滤抛给前端；
   - 以业务可理解的 HTTP Status Code 返回，并统一使用 **`error` 字段**的错误体：
     ```go
     c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
     ```
     参考 `internal/delivery/http/handler_auth.go:41`、`handler_inbound.go:43`。
   - 成功且无数据返回时使用 `message` 字段：
     ```go
     c.JSON(http.StatusOK, gin.H{"message": "inbound deleted"})
     ```
     参考 `internal/delivery/http/handler_inbound.go:101`。
   - 认证失败可附带额外标记字段（如 `require2fa`）——
     `internal/delivery/http/handler_auth.go:38`。

---

## 4. 跨系统三态一致性与 Saga 反向补偿规范 (Saga Compensating Pattern)

系统维护三份异构存储状态：
- **SQLite DB (GORM)**：业务持久化真相源；
- **Xray-core (gRPC)**：进程间运行态内存；
- **config.json (文件系统)**：守护进程冷启动载荷。

### 核心约束：
1. **禁止单纯 return err 制造孤儿数据**：
   - 在 `CreateUser` 等资源创建路径中，若 DB 写入成功，后续 Xray 内存注入或写盘失败时，**严禁仅返回错误**，必须逆序执行 `RemoveUser` 尽力清理已注入的节点，并调用 `userRepo.Delete` 补偿清除已插入的 DB 记录，确保调用方用相同唯一键（Email）重试不会遭遇主键/唯一冲突。
2. **更新操作基于状态快照补偿**：
   - 在变更复杂状态前必须保存前置内存快照（Snapshot）。后续外部服务抛错时，需将已持久化的 DB 记录和 Xray 节点回滚至快照值。
3. **批量操作错误聚合**：
   - 严禁在批量循环中因单项失败直接静默 `continue`；
   - 必须维护错误收集切片，最终通过 `errors.Join(errList...)` 聚合返回，以便交付层感知部分失败明细。
4. **补偿动作的观测性防线**：
   - 逆向补偿步骤本身如果遇到异常（如网络中断），严禁使用 `_ =` 静默吞掉，必须通过结构化日志（`slog.Warn` / `slog.Error`）记录关联实体 ID、节点标签与底层错误，供运维溯源审计。
5. **独立超时补偿上下文 (Decoupled Compensating Context)**：
   - 严禁直接复用外部传入的可能已 Cancel 的 `ctx` 执行补偿动作；
   - 必须通过 `context.WithoutCancel(ctx)` 派生独立的超时 Context（例如 `context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)`），防止因客户端超时或主动掐断连接导致补偿执行中断，留下脏状态。
6. **删除操作持久化顺序与防复活原则 (Deletion Sequence & Anti-Resurrection)**：
   - 删除状态机必须严格遵循：`① Xray 运行态剔除 ➔ ② DB 记录删除 ➔ ③ 文件静态编译落盘 (SyncUserToFile) ➔ ④ 运行时追踪清理`；
   - 绝不能在 DB 删除前执行依赖 DB 查询的全局配置重新编译（`SaveConfigQuietly`），否则被删记录仍会被读取并写回物理文件，在下次冷重启（`SyncFromFile`）时幽灵复活；
   - 若在第 ③ 步落盘阶段发生 I/O 故障，必须触发完整 Saga 反向补偿：使用独立上下文向 DB 重新写回旧快照，并向 Xray 重新注入已剔除节点，返回错误并阻断。
7. **编译器 Clients 零残留原则 (Zero Clients Retention)**：
   - 当入站由面板适配器托管且活跃用户数清零时，编译器输出的 `clients` 必须显式置为空切片（`[]`），严禁回退保留历史 `settingsJson` 中的废弃凭证。
8. **Xray 节点剔除良性错误幂等容错原则 (Idempotent Node Removal Toleration)**：
   - 在变更用户（清理旧关联 Inbound）、停用用户、删除用户、流量同步剔除非活跃用户（`TrafficSyncJob.removeInactiveUserFromXray`）或执行 Saga 逆向补偿阶段从 Xray Inbound 中剔除凭据时，若底层 gRPC 返回包含 `handler not found`、`failed to get handler`、`not found`、`not exist` 等错误，表明该 Inbound 已不在核心运行态或用户本就未注册在该节点（例如 `RemoveUser` 不切断存量长连接，在途连接每 5s 继续上报流量导致的重复剔除）；
   - 此类错误属于良性/幂等状态，必须统一复用导出函数 `service.IsXrayIgnorableRemoveError` 进行容错放行：`UserService` 记录 Info/不触发 Saga 回滚，`TrafficSyncJob` 降级为 `slog.Debug`（仅真实 gRPC 故障如 `unavailable`/超时保留 `slog.Warn`）；同时 `xray.Manager.RemoveUser` 必须对 `!inbound.Enabled` 与 `errors.Is(err, domain.ErrNotFound)` 短路返回 `nil`（保持底层 `GRPCClient.RemoveUser` 严格契约不变）。
9. **非 UserManager 协议动态热拔插短路与容错原则 (Non-UserManager Protocol Bypass)**：
   - Xray-core 的 gRPC `AlterInbound`（`AddUserOperation` / `RemoveUserOperation`）仅对实现了 `proxyman.UserManager` 的多用户代理协议（`vless`、`vmess`、`trojan`、`shadowsocks` / `shadowsocks-2022`）生效；
   - 原生应用层代理与端口转发协议（`socks`、`http`、`dokodemo-door`）在 Xray-core 中**未实现** `UserManager`，调用 `AlterInbound` 必返回 `rpc error: code = Unknown desc = app/proxyman/command: proxy is not a UserManager`；
   - 在 `XrayManager.AddUser` / `RemoveUser` 入口必须先通过 `domain.SupportsDynamicUser(inbound.Protocol)` 检查，对不支持动态用户管理的协议直接静默短路返回 `nil`；同时在 `service.IsXrayIgnorableRemoveError` / `isXrayIgnorableAddUserError` 中将 `not a usermanager` 与 `does not support dynamic account operations` 纳入良性可忽略范畴，严禁因此触发用户保存回滚；
   - 当用户的唯一身份标识（`Email` 或 `UUID`）发生修改时，`UserService.UpdateUser` 必须先以旧快照 `oldSnapshot.Email` 调用 `RemoveUser` 精确卸载旧凭据，再注入新凭据，并同步更新所有入站 `SubRoute.AllowedUsers` 白名单中的邮箱引用。
10. **Agent `UserSyncer` 增删错误边界严禁混用**：
   - `internal/agent/user_sync.go` 必须将 `isIgnorableAddUserError` 与 `isIgnorableRemoveUserError` 严格分离：`RemoveUser` 可幂等忽略 `not found` / `handler not found`，但 `AddUser` **严禁忽略** `handler not found` / `failed to get handler` / `not found`（仅允许幂等忽略 `already exists` 与非 `UserManager` 协议错误），遇到缺失 handler 必须返回 `ErrInboundHandlerMissing` 触发结构恢复，绝不可将失败用户写入 `applied` 或推进 `usersHash`。

---

## 5. HTTP 错误契约边界
  封装，也没有 `code` 常量表。错误契约就是「HTTP 状态码 + `{"error": "..."}`」。
- **唯一的 `{code, msg, data}` 信封是 Reality 专用**：
  `InboundHandler` 的 Reality 状态/检查接口返回
  `{"code": 0, "msg": "success", "data": {...}}`
  （`internal/delivery/http/handler_inbound.go:114-158`，
  由 `handler_reality_test.go:131-179` 锁定）。
  这是**特例**，新增接口不要沿用该信封，除非修改的是 Reality 相关接口。
