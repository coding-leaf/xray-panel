# Research: Issue 2 — Panel 缺少 `PANEL_HOST` 监听地址绑定

## 1. Executive Summary

- **现状根因**：面板启动配置（`internal/config/config.go:11-27,47`）仅定义了 `ListenPort`（`-port` / `PANEL_PORT`，默认 `"9000"`），**完全缺少监听主机字段、环境变量和 CLI 参数**；HTTP 服务构造器（`internal/delivery/http/server.go:37-41`）将监听地址硬编码为 `fmt.Sprintf(":%s", port)`，在 Linux 上等价于绑定全部网卡（`0.0.0.0:9000` / `[::]:9000` 泛监听）。
- **仓库检索结论**：除当前任务目录（`.trellis/tasks/11-28-fix-runtime-warn-host-domain-strategy/{prd.md,task.json}`）外，**全仓（Go 源码、测试、deploy 模板、脚本、文档、历史任务）均不存在 `PANEL_HOST`、`-host` 或 `ListenHost` 的任何定义或引用**；仓库中亦无 `Dockerfile`、`docker-compose*` 或根 `.env*` 文件（仅存在前端演示文件 `web/.env.demo`）。
- **运维安全矛盾**：生产反代样例（`deploy/nginx-sample.conf:70-73`）、Gin 受信代理白名单（`internal/delivery/http/router.go:36`）、前端开发代理（`web/vite.config.ts:21`）均假设面板由本机 `127.0.0.1:9000` 承接，而巡检脚本（`scripts/vps_audit.sh:224-230`）明确将 `0.0.0.0` / `*:` 监听列为高危公网暴露端口。缺失 `PANEL_HOST` 导致即便前面套了 Nginx HTTPS 反代，明文 HTTP 9000 端口仍强制暴露在全网卡上。
- **核心设计决策**：添加 `Config.ListenHost` + `-host` + `PANEL_HOST` 并通过 `net.JoinHostPort` 构造监听地址，需由协调者/用户明确**默认监听地址策略**（向后兼容 `""` 泛监听 vs 安全默认 `127.0.0.1` 仅回环监听）。

---

## 2. 当前 HTTP 监听配置与绑定全链路证据

### 2.1 配置装载层 (`internal/config/config.go`)

- **结构体定义**（`internal/config/config.go:11-27`）：
  - 第 12 行：`ListenPort string`（唯一与面板监听地址相关的字段，无 `ListenHost` / `ListenAddr`）。
- **参数与环境变量解析**（`internal/config/config.go:35-67`）：
  - 第 47 行：`fs.StringVar(&cfg.ListenPort, "port", getEnv("PANEL_PORT", "9000"), "Panel listen port")`
  - 优先级约定：`CLI Flag > Environment Variable > Default`（由 `internal/config/config_test.go:9-69` 针对 `PANEL_VERSION` 锁定，亦记录于 `CHANGELOG.md:165`）。
  - `getEnv` 实现（`internal/config/config.go:107-112`）：
    ```go
    func getEnv(key, defaultVal string) string {
        if val := os.Getenv(key); val != "" {
            return val
        }
        return defaultVal
    }
    ```
    注意两点：
    1. 未做 `strings.TrimSpace`（对比 `cmd/agent/main.go:21-26` 的 `envOrDefault` 有 `strings.TrimSpace`）；
    2. 空字符串环境变量会被视为未设置并回退到 `defaultVal`（若默认值为 `"127.0.0.1"`，设 `PANEL_HOST=""` 会回落 `"127.0.0.1"` 而非泛监听，需注意文档说明或显式使用 `0.0.0.0` / `::`）。
- **全量现有 CLI 参数 / 环境变量命名规范**（`internal/config/config.go:44-57`）：

| Struct 字段 | CLI Flag | 环境变量 | 默认值 |
| :--- | :--- | :--- | :--- |
| *(局部 bool)* | `-v` / `-version` | *(无)* | `false` |
| `ListenPort` | `-port` | `PANEL_PORT` | `"9000"` |
| `XrayGRPCAddr` | `-xray-grpc` | `XRAY_GRPC_ADDR` | `"127.0.0.1:8080"` |
| `XrayConfigPath` | `-xray-config` | `XRAY_CONFIG_PATH` | 自动探测 |
| `XrayBinPath` | `-xray-bin` | `XRAY_BIN_PATH` | 自动探测 |
| `DBPath` | `-db` | `DB_PATH` | `"data/panel.db"` |
| `JWTSecret` | `-jwt-secret` | `PANEL_JWT_SECRET` (回退 `JWT_SECRET`) | `""` |
| `LogLevel` | `-log-level` | `LOG_LEVEL` | `"info"` |
| `LogJSON` | `-log-json` | *(无)* | `false` |
| `ServiceName` | `-service` | `SERVICE_NAME` | `"xray"` |
| `PublicURL` | `-public-url` | `PUBLIC_URL` | `"http://127.0.0.1:9000"` |
| `PanelVersion` | `-panel-version` | `PANEL_VERSION` | 编译期注入版本 |

可见面板专属环境变量统一采用 `PANEL_*` 前缀（`PANEL_PORT`、`PANEL_JWT_SECRET`、`PANEL_VERSION`），对应 CLI 参数与 `ListenPort` -> `-port` 对称，因此 **`ListenHost` + `-host` + `PANEL_HOST`** 完全契合既有规范。

### 2.2 应用入口与启动日志 (`main.go`)

- **启动加载与日志**（`main.go:39-47`）：
  ```go
  cfg := config.Load(Version, Commit, BuildTime)
  logger.Init(cfg.LogLevel, cfg.LogJSON)

  slog.Info("Starting Xray Decoupled Panel",
      slog.String("version", cfg.PanelVersion),
      slog.String("port", cfg.ListenPort),
      slog.String("xray_grpc", cfg.XrayGRPCAddr),
      slog.String("db_path", cfg.DBPath),
  )
  ```
  当前仅记录 `port`，未记录监听 `host` 或完整 `addr`。
- **HTTP 服务装配**（`main.go:201`）：
  ```go
  httpSvc := deliveryHTTP.NewServer(cfg.ListenPort, router, deliveryHTTP.WithShutdownTimeout(5*time.Second))
  ```
  此处为生产代码中**唯一**调用 `deliveryHTTP.NewServer` 的位置。
- **失败快速退出机制**（`main.go:219-248,273-275`）：通过 `errgroup.WithContext(rootCtx)` 编排，若 `httpSvc.Start(gCtx)` 绑定端口/地址失败，会级联取消所有服务并以退出码 `1` 终止进程。

### 2.3 HTTP 服务封装 (`internal/delivery/http/server.go` & `router.go`)

- **硬编码泛监听**（`internal/delivery/http/server.go:37-49`）：
  ```go
  func NewServer(port string, handler http.Handler, opts ...ServerOption) *Server {
      addr := fmt.Sprintf(":%s", port)
      s := &Server{
          httpServer: &http.Server{
              Addr:              addr,
              ...
  ```
- **监听日志与启动**（`internal/delivery/http/server.go:93-95`）：
  - 第 93 行：`slog.Info("Panel HTTP server listening", slog.String("addr", s.httpServer.Addr))`（目前仅打印 `":9000"`，支持 host 后会自动打印如 `"127.0.0.1:9000"` / `"[::1]:9000"`）。
  - 第 94 行：`s.httpServer.ListenAndServe()`（依赖底层 `net.Listen("tcp", addr)`，非法 host/port 会直接返回绑定错误并由 `errgroup` 向上传播）。
- **反向代理与健康检查现状**（`internal/delivery/http/router.go:33-80`）：
  - 第 36 行：`_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})`，路由层已预设本机回环反代信任边界。
  - 路由表中无独立 `/health` 或 `/api/health` 健康探测端点。

### 2.4 部署模板、脚本、反代与文档现状

| 文件 | 行号 | 现状与关联影响 |
| :--- | :--- | :--- |
| `deploy/panel.service` | `L11, L17-L22` | `ExecStart=/usr/local/xray-panel/panel`；注释示例仅列出 `# Environment="PANEL_PORT=9000"` 等，缺少 `PANEL_HOST`。 |
| `deploy/install.sh` | `L50-L73, L84, L87` | 仅首次安装（`! -f /etc/systemd/system/panel.service`）时生成 service 文件，仅写入 `PANEL_JWT_SECRET`；**升级时不会覆盖已有 unit**。L84 用 `systemctl is-active` 检查状态（不直接 curl 端口）。L87 提示 `面板访问地址: http://<你的服务器IP>:9000`。 |
| `deploy.sh` / `deploy.ps1` | `deploy.sh:25-26`, `deploy.ps1:16-20` | 仅负责编译 `panel` 并 SCP + 远端执行 `deploy/install.sh`，不涉及 `PANEL_HOST`/`PANEL_PORT` 配置。 |
| `deploy/nginx-sample.conf` | `L70-L73, L111-L135` | 上游明确指向 `server 127.0.0.1:9000;`（`keepalive 32`），与 `PANEL_HOST=127.0.0.1` 天然契合。 |
| `scripts/vps_audit.sh` | `L224-L230` | 安全基线检查显式排查 `0.0.0.0` / `*:` 泛监听端口；当前 `:9000` 会直接命中该告警项。 |
| `web/vite.config.ts` | `L21` | 开发态代理目标 `target: 'http://127.0.0.1:9000'`，同时兼容 `127.0.0.1` 与 `""`/`0.0.0.0` 绑定。 |
| `README.md` | `L73, L78-L90, L195-L198` | 启动参数表缺少 `-host` / `PANEL_HOST`；安全建议提到配置 Nginx/Caddy 反代和隔离 gRPC `127.0.0.1:8080`，但未提及收紧面板监听地址到 `127.0.0.1`。 |
| `Dockerfile` / `docker-compose*` / `.env*` | *(不存在)* | 全仓无 Docker/Compose 文件及根 `.env*`（仅有前端 mock 用 `web/.env.demo`）。 |

### 2.5 受影响的测试与所有调用点清单

全仓引用 `ListenPort` 或 `deliveryHTTP.NewServer` 的所有位置（经精确检索确认无遗漏）：

1. `internal/config/config.go:12,47` — 定义与解析
2. `internal/config/config_test.go:1-94` — 当前仅测 `PanelVersion` 与 `-v`，缺少 `ListenHost`/`ListenPort` 覆盖
3. `main.go:44` — 启动日志字段
4. `main.go:201` — 唯一生产调用 `deliveryHTTP.NewServer(...)`
5. `internal/delivery/http/server.go:37-41` — `NewServer` 定义与 `Addr` 拼接
6. `internal/delivery/http/server_test.go:36,90,130,222,253` — 5 处 `deliveryHTTP.NewServer(port, ...)` 测试调用；另 L79-L98 `TestServer_BindError` 用 `net.Listen("tcp", ":0")` 制造冲突端口

---

## 3. 修复方案与权衡分析

### 3.1 核心决策 1：默认值选择（`PANEL_HOST` / `-host`）

| 方案 | 默认值 | 实际绑定 (`net.JoinHostPort`) | 优点 | 缺点 / 风险 |
| :--- | :--- | :--- | :--- | :--- |
| **Option A（推荐：向后兼容默认，按需加固）** | `""`（空字符串，等效全网卡双栈） | `":9000"` | **零破坏性升级**：既有通过 `http://<VPS-IP>:9000` 直连或未改 `panel.service` 的存量实例无缝升级；保留 IPv4+IPv6 双栈（优于 `"0.0.0.0"` 仅 IPv4）；反代生产环境在 `panel.service` 配置 `Environment="PANEL_HOST=127.0.0.1"` 即刻收敛。 | 未显式配置 `PANEL_HOST=127.0.0.1` 的实例仍监听 `* :9000`（会被 `vps_audit.sh` 报出）。 |
| **Option B（安全优先：默认仅回环）** | `"127.0.0.1"` | `"127.0.0.1:9000"` | **开箱即安全**：无需改现有 `/etc/systemd/system/panel.service`，升级二进制后自动只监听 `127.0.0.1:9000`，天然消除 `vps_audit.sh` 告警，并与 `deploy/nginx-sample.conf:71`、`router.go:36`、`vite.config.ts:21` 完全一致。 | **行为破坏性变更**：任何未配 Nginx/Caddy、直接访问 `http://<VPS-IP>:9000` 的用户升级后会立刻失联，必须手工设置 `PANEL_HOST=0.0.0.0`（或 `-host 0.0.0.0`）；且 `deploy/install.sh:87` 提示文案必须同步改为回环/反代说明。另外若用户传 `PANEL_HOST=""`，`getEnv` 会回退为 `"127.0.0.1"`（需文档明确指定泛监听用 `0.0.0.0` 或 `::`）。 |
| **Option C（折中：二进制默认 `""` + `install.sh` 支持/提示 `PANEL_HOST`）** | 二进制 `""`；`panel.service` 模板注释给出 `127.0.0.1`（或 `install.sh` 支持透传 `PANEL_HOST` 环境变量） | 取决于部署配置 | 兼顾存量二进制升级零破坏 + 新装一键通过 `PANEL_HOST=127.0.0.1 bash deploy/install.sh` 写入 systemd unit。 | 存量未配 `PANEL_HOST` 的 VPS 仍需在 `panel.service` 加一行 `Environment="PANEL_HOST=127.0.0.1"` 才能收敛监听面。 |

> **说明**：不要将默认值设为 `"0.0.0.0"`（相比 `""`，`"0.0.0.0"` 在双栈 Linux 上会丢弃 IPv6 监听能力；若需要全网卡兼容应选 `""`，若需要安全收敛应选 `"127.0.0.1"`）。

### 3.2 核心决策 2：地址拼接、IPv6 处理与 `NewServer` 接口

1. **禁止 `fmt.Sprintf("%s:%s", host, port)`**（遇到 `::1` 会拼出非法地址 `::1:9000`），必须使用标准库 **`net.JoinHostPort(host, port)`**：
   - `("", "9000")` -> `":9000"`
   - `("127.0.0.1", "9000")` -> `"127.0.0.1:9000"`
   - `("0.0.0.0", "9000")` -> `"0.0.0.0:9000"`
   - `("::1", "9000")` -> `"[::1]:9000"`
   - `("::", "9000")` -> `"[::]:9000"`
2. **输入规范化**（防踩坑）：
   - 对 `host` 与 `port` 执行 `strings.TrimSpace`（防止 systemd `Environment=` 尾部空格导致监听失败）；
   - 若 `host` 被方括号包裹（如 `"[::1]"`），先剥离外层 `[` `]` 再传入 `net.JoinHostPort`，避免拼出 `"[[::1]]:9000"`；
   - **不要**用 `net.ParseIP(host) == nil` 硬拒非 IP 字符串，否则会破坏 `-host localhost`；让 `net.JoinHostPort` 规范拼接并由 `http.Server.ListenAndServe()`（`net.Listen`）在启动期返回底层错误并经 `errgroup` 快速失败（KISS，且 `TestServer_BindError` 机制已覆盖）。
3. **`Config` 与 `deliveryHTTP.NewServer` 签名对比**：
   - **推荐（方案 1）**：在 `internal/config/config.go` 增加 `ListenHost string` 和方法 `(c *Config) ListenAddr() string`（内部规范化 + `net.JoinHostPort`），并将 `deliveryHTTP.NewServer` 改为 `NewServer(host, port string, handler http.Handler, opts ...ServerOption)` 或 `NewServer(addr string, handler http.Handler, opts ...ServerOption)`：
     - 若选 `NewServer(host, port string, ...)`: 内部直接调用 `net.JoinHostPort`（带 trim/去方括号），语义最明确、杜绝调用方传裸 port 歧义；需同步更新 `main.go:201`（1 处）及 `server_test.go`（5 处）。
     - 若选 `NewServer(addr string, ...)` + `cfg.ListenAddr()`: 与 `http.Server.Addr` 概念 1:1 对齐；若传入无冒号的裸端口可兼容或统一传 `host:port`。
     - 两者均为 `internal/` 内部包（无外部 Go 模块消费者），变更面极小（仅 2 个文件）。

### 3.3 一致性联动更新清单

实施时应同步保持以下位置一致：
1. `internal/config/config.go`：新增 `ListenHost string`、`-host` / `PANEL_HOST`、`ListenAddr() string`（含 trim & IPv6 方括号容错）。
2. `internal/delivery/http/server.go`：支持 `host` 绑定（使用 `net.JoinHostPort`），移除硬编码 `fmt.Sprintf(":%s", port)`。
3. `main.go`：
   - L42-L47 启动日志增加 `slog.String("host", cfg.ListenHost)` 或 `slog.String("addr", cfg.ListenAddr())`（保留 `port` 或清晰记录实际监听地址，遵循 `.trellis/spec/backend/logging-guidelines.md` 英文结构化字段规范）；
   - L201 将 `cfg.ListenHost`（或 `cfg.ListenAddr()`）传入 `deliveryHTTP.NewServer`。
4. `deploy/panel.service`：在 L17 `PANEL_PORT` 旁补充 `# Environment="PANEL_HOST=127.0.0.1"`（或与选定默认值一致的注释）。
5. `deploy/install.sh`：
   - 若选择 Option B（默认 `127.0.0.1`），L87 提示文案须从 `http://<你的服务器IP>:9000` 调整为 `http://127.0.0.1:9000` 并提示配置反向代理或 `PANEL_HOST=0.0.0.0`；
   - 若选择 Option A/C，可在生成 unit 时支持可选 `${PANEL_HOST}` 注入或补充注释说明。
6. `README.md`：L73 示例、L78-L90 参数表补充 `-host` / `PANEL_HOST`；L195 安全建议补充通过 `PANEL_HOST=127.0.0.1` 收敛本地回环监听。
7. **单元测试（Fail-Repro First）**：
   - `internal/config/config_test.go`：覆盖 `PANEL_HOST` 默认值、环境变量覆盖、`-host` CLI Flag 覆盖（验证 `Flag > ENV > Default`）、`ListenAddr()` 对 `""` / `"127.0.0.1"` / `"0.0.0.0"` / `"::1"` / `"[::1]"` / 带前后空格输入的处理。
   - `internal/delivery/http/server_test.go`：验证绑定 `"127.0.0.1"` 仅监听回环、验证 `srv.Addr()` 输出符合预期（含 IPv6 `[::1]:port`）、验证无效/被占地址返回 bind error。

---

## 4. 发现的相关 `.trellis/spec/` 规范索引

供后续整理 `implement.jsonl` / `check.jsonl` 使用：

- `D:/code/Workspace/xray-panel/.trellis/spec/backend/index.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/directory-structure.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/error-handling.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/logging-guidelines.md`（若调整 `main.go:42-47` 启动日志字段，Phase 3 需同步沉淀）
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/quality-guidelines.md`
