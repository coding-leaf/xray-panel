---
covers:
  - internal/delivery/http/**
watch:
  - internal/delivery/http/error_response.go
ignore:
  - "**/*_test.go"
---

# Error Handling & HTTP Contract

## 1. 错误传播与顶层兜底

- 核心 I/O、DB、gRPC 与编译必须 `%w` 显式回传错误（禁静默 `_ =`）；Master/Agent 顶层服务与后台协程统一走 stdlib-only `internal/pkg/safego`（`Recover`/`Go`/`RunErr`）；HTTP `middleware.Recovery()` 仅在 `!c.Writer.Written()` 时返回脱敏 500 JSON。

## 2. HTTP 响应统一契约与兼容例外

- **管理端标准格式**：成功直返实体/DTO 或 `{"message": "..."}`（不套外层信封）；错误统一走 `error_response.go`（`writeJSONError`/`writeDomainError`/`writeInternalError`）输出 `{"error": "...", "code": "<MACHINE_CODE>"}`。
- **500 脱敏红线**：所有 500 必须走 `writeInternalError`（服务端 `slog.ErrorContext` 记明细，响应仅返静态文案，**严禁透出 `err.Error()`**）。
- **必须向后兼容的专用例外（新增管理接口禁止效仿）**：
  - 登录 2FA 失败保留 `"require2fa": true`；`POST /api/config/validate` 失败保留 `"valid": false`；
  - `/api/agent/*`（`handler_agent.go`）保留 `{"status": "ok"}` 与既有状态码，避免老 Agent 断联；
  - `/sub` 公开订阅（`handler_sub.go`）错误直返纯文本供代理客户端读取。

## 3. 三态 Saga 一致性

SQLite DB、Xray gRPC 与 `config.json` 变更失败时必须逆序补偿（创建失败删孤儿防 Email 撞键；更新失败回滚 DB + gRPC 快照；补偿失败打 `slog.Error` 并在错误中如实反映）。
