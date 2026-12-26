---
covers:
  - internal/pkg/logger/**
  - internal/service/log_service.go
  - internal/adapter/xray/log_*.go
watch:
  - internal/adapter/xray/log_scanner_bytes.go
  - internal/service/log_service.go
ignore:
  - "**/*_test.go"
---

# Logging & Zero-Alloc Scanner Redlines

- **无全局脱敏中间件**：调用点自律——严禁写入日志：密码（含初始密码）、JWT/Secret、TG Bot Token、Agent Token、提件码、含敏感 query/userinfo 的 URL；`client_ip` 与 `email` 为刻意明文项（用于审计排障）。
- **路径安全白名单（`log_service.go`）**：读取/清空日志必经 `resolveAndValidateLogPath`（拒控制字符、`..` 与符号链接逃逸至白名单目录外）。
- **零分配扫描硬门禁（`log_scanner_bytes.go`）**：`ReadLastLinesFiltered` 维持 64KB 池化分块 + 10MB/30,000 行预算 + **1MB 单行截断 `maxLineBytes`**；字节过滤热路径**严禁 `regexp`、`string(b)` 或 `strings.Split`**，受 `TestLogScannerBytes_ZeroAllocations`（**`0 allocs/op`**）硬守卫。
- **格式兼容**：同时兼容 `->`、`>>`、单 tag `[local]`、IPv6 `[::1]:port`、`from tcp:/udp:`、有无毫秒时间戳与 `WARNING -> WARN`。
