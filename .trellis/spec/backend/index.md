---
covers:
  - main.go
  - cmd/agent/main.go
  - embedded.go
  - internal/domain/**
  - internal/app/**
  - internal/config/**
  - internal/delivery/http/**
ignore:
  - "**/*_test.go"
---

# Backend Development Guidelines

> 源码是唯一权威来源。本目录只记录源码单点难以体现的分层红线、隐形坑洞与跨层/外部契约。

---

## 1. 分层职责与依赖红线

| 层级 | 目录 | 职责与不可违反的边界 |
|---|---|---|
| **Domain** | `internal/domain` | 纯领域模型、请求/创建 DTO（如 `CreateUserDTO`）与无副作用规则/端口契约（如 `RealityProber` 接口），100% 可单测；**严禁**引入网络 I/O 实现、数据库驱动或外部协议/Xray 具体配置解析（流解析收敛在 `internal/adapter/xray` 与 `internal/xrayrpc`） |
| **Service** | `internal/service` | 跨领域用例编排、事务、锁控与动态生效；只依赖仓储/编译/探测接口（KISS：禁止为单实现结构拆碎片子接口或做运行时 `type assertion`） |
| **Adapter** | `internal/adapter/{repository,xray,reality,telegram,monitor}` | 外部系统适配与错误隔离；所有 Xray 协议编译与 gRPC 账户构建统一经 `ProtocolAdapter` 派发，严禁散落协议 `switch` |
| **Delivery** | `internal/delivery/{http,cron}` | HTTP Handler 负责校验与映射，禁写复杂业务；`/api/agent/*` 必须独立使用节点级 SHA-256 Bearer 中间件（仅注入 `node_id`），严禁与管理员 `JWTAuth` 混用；静态 SPA 由 `embedded.go` 嵌入并经 `router.go` 的 `serveStaticOrGzip` 透明提供 `.gz` 预压缩与非 gzip 解压回退 |
| **Agent** | `cmd/agent`, `internal/agent`, `internal/xrayrpc` | 独立低内存节点守护进程（`go build ./cmd/agent`），主动 HTTPS 短轮询 Master；`internal/xrayrpc` 隔离承载轻量 Xray gRPC/Proto 与动态协议适配器供 Agent 与 Master 共用；**依赖红线**：`go list -deps ./cmd/agent` **严禁**引入 `gin`、`gorm`、`glebarez/sqlite`、`telegram` 或 `web/dist` |
| **共享与基础** | `internal/{protocol,sub,app,config,pkg}` | 多格式订阅协议注册、应用优雅停机、配置装载与纯工具库；`internal/pkg/clientip` 统一封装受信代理 CIDR、真实 IP 与安全 Origin 解析；`internal/pkg/geodata` 严禁引入任何非 stdlib 依赖以供 `cmd/agent` 复用 |

- **单机兼容硬语义**：`Inbound.NodeID == 0` 固定表示 Master 本机；所有本机编译、gRPC 操作与巡检必须经 `Inbound.IsLocal()` 门禁隔离远端入站。
- **命名与拆文件约定**：文件小写下划线（`user_repo.go`、`handler_node.go`），测试同包同目录（`*_test.go`）；7 大复杂模块按职责同包拆文件组织（禁止跨包碎片化）：`internal/service/{config_*,user_*,node_*}.go`、`internal/adapter/telegram/bot*.go`、`internal/adapter/xray/{compiler*,log_*}.go`、`internal/agent/runner*.go`。

---

## 2. 版本发布五处同步契约

以 `main.go`、`README.md` 与 `CHANGELOG.md` 为当前版本事实源（不在此硬编码具体版本号以防漂移），发版改版本号时必须 **5 处同步**：

| 位置 | 角色与约束 |
|---|---|
| `README.md` 徽章 + `CHANGELOG.md` 首条 | 对外发布线表述 |
| `main.go` 的 `Version` | Master 本地构建兜底值；**禁止重命名 `main.Version`**（CI `-X 'main.Version=...'` 注入契约） |
| `cmd/agent/main.go` 的 `Version` | Agent 本地构建兜底值；同样由 `release.yml` 通过 `-X 'main.Version=...'` 注入 |
| `web/package.json` + `web/package-lock.json` | 前端 npm semver（无前导 `v`） |

> `docs/` 不参与 `go:embed`（仅嵌入 `web/dist`），文档增删不影响后端编译。

---

## 3. Spec 维护铁律

- **合并替换制**：新增经验/坑洞必须原地并入对应主题条款，**严禁**在文档末尾追加 `## Scenario` 发版日记、函数签名表或测试名枚举。
- **零易漂移锚点**：引用源码只写路径与符号名（如 `XrayCompiler.CompileRemoteNodeFull`），严禁硬编码易失效的 `:line` 行号与调用次数统计。

---

## 4. 子文档索引

| 文档 | 内容 |
|---|---|
| [Database Guidelines](./database-guidelines.md) | SQLite WAL 单写池、初始密码、流量保护、CAS、裁剪与级联删除契约 |
| [Error Handling](./error-handling.md) | 错误传播、HTTP 响应契约与三态一致性 Saga 铁律 |
| [Logging Guidelines](./logging-guidelines.md) | `log/slog` 边界、脱敏红线与 `log_reader.go` 零分配约束 |
| [Quality Guidelines](./quality-guidelines.md) | 并发锁序、Xray/协议/Agent 隐形坑洞、安全基线与跨平台差异 |
