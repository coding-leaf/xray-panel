# Logging Guidelines

> 面板结构化日志边界、脱敏红线与 Xray 核心日志零分配扫描契约。

---

## 1. 面板应用日志 (`log/slog`)

- **唯一实现与输出**：全仓统一使用标准库 `log/slog`（`internal/pkg/logger`），始终输出至 `os.Stdout`（无内置文件 sink、无轮转、无 ANSI 着色，由 systemd/Docker 接管采集）。
- **配置入口**（`internal/config/config.go`）：`-log-level` / `LOG_LEVEL`（`debug`/`info`/`warn`/`error`，默认 `info`），`-log-json`（默认 `false`，无环境变量覆盖）。注意勿与 Xray/Clash 配置体中的 `LogLevel` 混淆。
- **`request_id` 透传现状**：HTTP 中间件将 `request_id` 注入 `ctx`，`logger.FromContext(ctx)` 目前仅在部分告警与解析路径使用，其余直接调用包级 `slog.*` / `slog.*Context`（修改已有路径按上下文决定，无需为形式强行全量改写）。

---

## 2. 敏感信息与脱敏边界

- **无全局脱敏中间件**：代码未内置 `redact/mask` helper，防泄漏依赖调用点自律与 API 层裁剪：
  - **严禁写入日志**：密码（含 `initial-password.txt` 明文）、JWT、JWT Secret、Telegram Bot Token、Agent Token、提件码；
  - **API 隔离**：`SettingService` 在 `GetAllSettings` 返回前剥离 `jwt_secret` 并在 `UpdateSettings` 跳过该键；
  - **刻意明文项（非 Bug）**：`client_ip` 与用户 `email` 用于运维排障与审计溯源，允许正常输出。

---

## 3. Xray 核心日志配置与零分配扫描 (`log_reader.go`)

- **`xray_log_level`**：通过 `SettingService` 持久化（`debug`/`info`/`warning`/`error`/`none`，默认 `warning`，`warn` 归一化为 `warning`），变更时驱动 `XrayCompiler` 热重载。
- **零分配扫描铁律**：`ReadLastLinesFiltered` 使用 64KB 逆向 Chunk Buffer 扫描，内部过滤与 `ParseLogLineFast` 必须直接操作 `[]byte` 确定性游标，保证 **0 B/op, 0 allocs/op**，严禁在扫描热循环使用 `regexp` 或构造临时字符串。
- **格式兼容要求**：必须同时兼容 `->`（命中规则）、`>>`（默认出口回落）、单 tag `[inbound]`、IPv6 `[::1]:port`、`from tcp:/udp:`、有无毫秒时间戳、可选 PID `[12345]` 及 `WARNING -> WARN` 归一化。
