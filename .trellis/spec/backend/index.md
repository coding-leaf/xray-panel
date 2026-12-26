---
covers:
  - main.go
  - cmd/agent/main.go
  - embedded.go
  - internal/domain/**
  - internal/app/**
  - internal/config/**
  - internal/delivery/http/**
watch: []
ignore:
  - "**/*_test.go"
---

# Backend Architecture & Release Redlines

> 仅记跨模块依赖红线与外部契约；常规目录与代码结构直接读源码。

## 1. 依赖与边界红线

- **零重依赖边界**：`go list -deps ./cmd/agent` **严禁**引入 `gin`、`gorm`、`glebarez/sqlite`、`telegram` 或 `web/dist`；供 Agent 复用的 `internal/pkg/safego` 与 `internal/pkg/geodata` 仅允许标准库。
- **鉴权与单机隔离**：`/api/agent/*` 独立使用节点级 SHA-256 Bearer 中间件（仅注入 `node_id`），严禁与管理员 `JWTAuth` 混用；`Inbound.NodeID == 0` 固定为 Master 本机，本机编译/gRPC/巡检必经 `Inbound.IsLocal()` 隔离远端入站。
- **静态嵌入边界**：`embedded.go` 仅嵌入 `web/dist`（`docs/` 不参与），`router.go` 的 `serveStaticOrGzip` 透明服务 `.gz` 预压缩与 `ETag`。

## 2. 版本发布 5 处同步契约

发版改版本号时必须同步 5 处（禁止硬编码版本号到 Spec）：
1. `README.md` 徽章 + `CHANGELOG.md` 首条
2. `main.go` 的 `Version`（**禁止重命名 `main.Version`**，CI `-X 'main.Version=...'` 注入契约）
3. `cmd/agent/main.go` 的 `Version`（同由 `release.yml` `-X` 注入）
4. `web/package.json` + `web/package-lock.json`（无前导 `v`）
