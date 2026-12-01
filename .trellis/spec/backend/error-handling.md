# Error Handling & Three-State Consistency

> 显式错误传播、HTTP 交付响应契约与三态 Saga 反向补偿铁律。

---

## 1. 错误传播红线

- **严禁静默吞错**：核心 I/O、数据库写入、gRPC 调用与配置编译必须显式返回错误并用 `%w` 包装上下文（保留 `errors.Is` / `errors.As` 链）；严禁对关键失败路径使用 `_ = ...`。
- **可接受的 best-effort 例外**：仅限非关键异步收尾（如 `audit_log_repo` 裁剪、`UserService` 删后孤儿清理、Telegram 异步提示发送）可降级处理，且应尽量记录 `slog.Warn` 供排障而非静默丢弃。

---

## 2. HTTP 响应与错误契约

面板主 API **没有**全局统一业务包装信封或 `code` 常量表，标准契约为：
- **错误响应**：业务语义 HTTP 状态码 + `{"error": "<message>"}`（禁止将内部堆栈或敏感底层错误原样暴露；登录需二次验证时可附带 `require2fa`）。所有 500 内部错误统一经 `writeInternalError`（`error_response.go`）在服务端记录 `slog.ErrorContext` 后仅返回脱敏静态提示 `{"error": "<publicMsg>"}`，严禁透出底层 `err.Error()`；
- **无数据成功响应**：`200 OK` + `{"message": "..."}`（部分接口可附带扩展结果字段，如删节点返回 `deletedInboundTags`）。

**源码中已存在的历史/专用例外（修改对应端点时须保持向后兼容，新增管理接口禁止效仿）**：
- **Reality 探测/状态接口**（`handler_inbound.go`）：成功 `{"code": 0, "msg": "success", "data": {...}}`，失败 `{"code": -1, "error": "..."}`；
- **清空日志**（`handler_log.go`）：`{"success": true}`；
- **Agent 指令上报**（`handler_agent.go`）：`{"status": "ok"}`；
- **订阅导出**（`handler_sub.go`）：失败直接返回纯文本 `400`/`403`（供代理客户端读取）。

---

## 3. 跨系统三态一致性与 Saga 反向补偿铁律

系统同时维护 **SQLite DB（业务真相）**、**Xray gRPC（运行态内存）** 与 **`config.json`（冷启动载荷）** 三份异构状态，所有变更路径必须遵守：

1. **创建失败禁留孤儿**：DB 插入后若 Xray 注入或写盘失败，必须逆序 `RemoveUser` 并删除 DB 记录，确保同 Email 重试无唯一键冲突。
2. **更新须快照回滚**：变更复杂状态前保存前置快照，下游抛错时同时回滚 DB 与 Xray 运行态。
3. **批量操作聚合错误**：循环中禁止单项失败静默 `continue`，须收集并通过 `errors.Join` 返回明细。
4. **补偿动作禁静默吞错**：反向补偿失败必须用 `slog.Warn`/`Error` 记录实体 ID、节点 Tag 与底层错误。
5. **独立超时补偿上下文**：补偿必须基于 `context.WithTimeout(context.WithoutCancel(ctx), ...)` 执行，严禁复用可能已被客户端取消的请求 `ctx`。
6. **删除顺序防冷重启复活与入站 Saga 回滚**：用户删除必须严格遵循 `① Xray 剔除 → ② DB 删除 → ③ 静态编译落盘 → ④ 运行态追踪清理`，绝不可在 DB 删除前执行依赖 DB 的配置重编译，否则被删记录会写回 `config.json` 并在下次启动 `SyncFromFile` 时复活，第 ③ 步失败须完整反向补偿 DB 与 Xray。`ConfigService` 入站 CRUD（`CreateInbound`/`UpdateInbound`/`DeleteInbound`）同样遵循 Saga 补偿：本机编译/重载失败时逆序回滚 DB 入站快照与受影响用户标签；`DeleteInbound` 先预查受影响用户并级联清理 `InboundTags`/`InboundTag` 后再编译落盘，失败时完整恢复入站与用户标签。
7. **零用户清空 `clients`**：面板托管入站活跃用户清零时，编译输出必须为 `clients: []`，严禁回退保留旧 `SettingsJSON` 凭证。
8. **Xray 剔除良性错误幂等容错**：`AlterInbound(RemoveUserOperation)` 不中断存量连接，停用用户连接排空期间每 5s 上报流量会触发重复剔除与 `not found` / `handler not found`。须统一复用 `service.IsXrayIgnorableRemoveError` 容错放行（`UserService` 不回滚，`TrafficSyncJob` 降级 `Debug`，真实 `unavailable`/超时保留 `Warn`）；`xray.Manager.RemoveUser` 对 `!inbound.Enabled` 与 `domain.ErrNotFound` 短路返回 `nil`（保持底层 `GRPCClient.RemoveUser` 严格契约）。
9. **非 `UserManager` 协议短路与改号同步**：`socks`/`http`/`dokodemo-door` 在 Xray 中未实现 `UserManager`，`XrayManager.AddUser`/`RemoveUser` 入口必须以 `domain.SupportsDynamicUser` 短路返回 `nil`，并将 `not a usermanager` 纳入良性容错。修改用户 `Email`/`UUID` 时，须先用旧快照 `Email` 卸载旧凭据再注入新凭据，并同步更新所有入站 `SubRoute.AllowedUsers`。
10. **Agent `UserSyncer` 增删容错严格分离**：`RemoveUser` 可忽略 `not found`/`handler not found`；但 **`AddUser` 严禁忽略 `handler not found`/`failed to get handler`/`not found`**（仅可忽略 `already exists` 与非 `UserManager`），缺失 handler 必须返回 `ErrInboundHandlerMissing` 触发结构恢复，绝不可写入 `applied` 或推进 `usersHash`。
