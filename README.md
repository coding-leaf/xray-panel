# Xray Decoupled Panel

<p align="center">
  <img src="https://img.shields.io/badge/Version-v2.11.1-indigo?style=flat-square" alt="Version">
  <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go" alt="Go Version">
  <img src="https://img.shields.io/badge/Vue-3.4+-4FC08D?style=flat-square&logo=vue.js" alt="Vue Version">
  <img src="https://img.shields.io/badge/License-MIT-green.svg?style=flat-square" alt="License">
</p>

<p align="center">
  <b>在线免部署体验 Demo：</b>
  <a href="https://coding-leaf.github.io/xray-panel/" target="_blank">
    <b>https://coding-leaf.github.io/xray-panel/</b>
  </a>
</p>

---

**Xray Decoupled Panel** 是基于 Go 与 Vue 3 构建的轻量级 Xray 多节点运维控制面与订阅管理面板。通过 Xray 原生 gRPC API（`HandlerService` / `StatsService`）实现控制面与数据面解耦，并支持通过极薄 `xray-agent` 纳管多台远端直连/落地节点，单二进制零外部依赖交付。

---

## 核心特性

- **控制面与数据面解耦**：日常用户启停、配额与凭证变更通过 gRPC 毫秒级热生效、长连接零中断；仅结构性配置变更触发 `xray -test` 预检、快照备份与平滑重载。
- **多节点 Agent 纳管与统一工作台**：支持 Master 本机 + 多台远端 `xray-agent` 主动出站轮询（节点零入站控制端口），提供月度节点流量限额与 95% 断网自治熔断、全向跨节点静态中转自动编排、fail-closed `xray-agent` 一键 OTA 自升级、节点/拓扑出站 TCP/TLS RTT 探测，以及统一 `/nodes/:id` 7-Tab 节点工作台。
- **单端口多出口分流与聚合订阅**：基于 VLESS 16-bit `routeId` 与统一两层路由池实现单端口多落地线路及用户白名单隔离；支持 VLESS / VMess / Trojan / Shadowsocks (含 SS2022) / Hysteria2 等协议与 Base64、Clash / Mihomo、Sing-box 订阅聚合导出。
- **可观测性、热备容灾与安全基线**：主机网卡与入站代理流量独立统计、全集群 Xray 原生在线 IP 去重观测与 `IPLimit` 超限告警/可选冷却自动限流、SQLite `VACUUM INTO` 在线热备（一键下载 + 定时推送 Telegram + 只读完整性校验）、零分配 Xray 日志检索、REALITY 域名合规巡检与 Telegram Bot 运维告警；内置 TOTP (2FA)、JWT 版本吊销、带外提件码（Ticket）与 Cloudflare 边缘防探测网关。

> 版本变更记录见 [CHANGELOG.md](CHANGELOG.md)；系统架构与核心设计决策见 [docs/ARCHITECTURE_AND_LOGIC.md](docs/ARCHITECTURE_AND_LOGIC.md)。

---

## 快速开始（Master 控制面）

### 方式一：一键安装脚本（推荐生产环境）

确保宿主机已安装并运行 Xray-core，且已将构建或下载好的 `panel` 二进制置于当前目录 `./panel` 或 `/tmp/panel`：

```bash
git clone https://github.com/coding-leaf/xray-panel.git
cd xray-panel

# 准备 panel 二进制（或从 Release 下载放到 ./panel / /tmp/panel）
# cd web && npm install && npm run build && cd ..
# CGO_ENABLED=0 go build -trimpath -tags "nomsgpack grpcnotrace" -ldflags="-s -w" -o panel .

sudo bash deploy/install.sh
```

脚本会配置 `/usr/local/xray-panel`、以 `0600` 权限生成 `/etc/xray-panel/panel.env`（存放高熵 `PANEL_JWT_SECRET`）并注册 `systemd` 守护进程。首次空库启动时通过 `sudo cat /usr/local/xray-panel/data/initial-password.txt` 查看 `admin` 随机初始密码（首次改密后自动删除）。

### 方式二：手动运行与参数契约

```bash
# 默认仅监听本机回环 127.0.0.1:9000；如需外部直连可指定 -host 0.0.0.0 或 ::
./panel -host 127.0.0.1 -port 9000 -xray-config /usr/local/etc/xray/config.json -xray-grpc 127.0.0.1:8080
```

参数优先级：`CLI 参数 > 环境变量 > 默认值`（支持 `-v` / `-version` 打印版本）。

| 命令行参数 | 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-host` | `PANEL_HOST` | `127.0.0.1` | 面板监听主机（默认仅本机回环；外网直连可设 `0.0.0.0` 或 `::`） |
| `-port` | `PANEL_PORT` | `9000` | 面板监听端口 |
| `-xray-grpc` | `XRAY_GRPC_ADDR` | `127.0.0.1:8080` | 本机 Xray gRPC API 地址 |
| `-xray-config` | `XRAY_CONFIG_PATH` | 自动探测（Linux 优先 `/usr/local/etc/xray/config.json`） | Xray 配置文件路径（运行期只读；旧版升级启动期兼容沿用旧 DB 值并打告警提示迁移） |
| `-xray-bin` | `XRAY_BIN_PATH` | 自动探测（Linux 优先 `/usr/local/bin/xray`） | Xray 二进制路径（运行期只读） |
| `-xray-geodata-dir` | `XRAY_GEODATA_DIR` | 自动探测（Linux 优先 `/usr/local/share/xray`） | `geoip.dat` / `geosite.dat` 存放目录（运行期只读） |
| `-db` | `DB_PATH` | `data/panel.db` | SQLite 数据库文件路径（文件型自动启用 WAL 读写分离只读连接池） |
| `-jwt-secret` | `PANEL_JWT_SECRET`（兼容回退 `JWT_SECRET`） | 首次运行自动生成高熵密钥 | JWT 签名密钥（生产由 `install.sh` 写入 `0600 /etc/xray-panel/panel.env`） |
| *(无)* | `PANEL_INIT_PASSWORD` | 空（生成 20 位随机强密码） | 仅空库初始化 `admin` 时生效；未设时写入 `0600 <db_dir>/initial-password.txt`，改密后自动删除 |
| `-cors-origins` | `PANEL_CORS_ORIGINS` | 空（严格同源） | 允许跨源的精确 Origin 逗号列表（自动剔除 `*`） |
| *(无)* | `PANEL_TRUST_CF_HEADER` | `false` | 仅前置 Cloudflare CDN 反代时设为 `true`，以优先采信 `CF-Connecting-IP`（常规 Nginx/Caddy 保持 `false`） |
| *(无)* | `PANEL_ALLOWED_LOG_DIRS` | 空（默认受控日志目录与配置目录） | 额外允许 `/api/logs` 读取与清空的逗号分隔目录白名单 |
| `-log-level` | `LOG_LEVEL` | `info` | 应用日志级别（`debug` / `info` / `warn` / `error`） |
| `-log-json` | *(无)* | `false` | 是否以 JSON 格式输出应用日志 |
| `-service` | `SERVICE_NAME` | `xray` | Xray systemd 服务名（运行期只读） |
| `-public-url` | `PUBLIC_URL` | `http://127.0.0.1:9000` | 生成订阅链接的面板公网基础 URL |
| `-panel-version` | `PANEL_VERSION` | 编译期注入版本（`v2.11.0`） | 覆盖面板展示版本号 |

---

## 多节点 Agent 部署（`xray-agent`）

### 方式 A：通过 Master 面板一键安装命令（推荐）

1. 在 Master 面板进入 **「节点工作台 → 新增节点」**（或对已有节点执行 **「轮换 Token / 安装脚本」**）；
2. 确认 **Master URL** 为远端节点可达的 HTTPS 地址（避免 `127.0.0.1` 或内网地址）；
3. 复制一键安装命令在目标节点执行（或在弹窗下方展开查看完整 systemd 脚本用于审计）：

```bash
curl -fsSL https://raw.githubusercontent.com/coding-leaf/xray-panel/master/deploy/install-agent.sh | sudo MASTER_URL='https://panel.example.com' AGENT_TOKEN='<YOUR_NODE_TOKEN>' bash
```

脚本自动识别 `amd64`/`arm64` 架构、校验 SHA-256 与 ELF64 烟测，以 `0600` 写入 `/etc/xray-agent/agent.env` 并注册启动 `xray-agent.service`。

### 方式 B：命令行安装、自定义镜像或升级

```bash
# 本地仓库直接安装
sudo MASTER_URL='https://panel.example.com' AGENT_TOKEN='<YOUR_NODE_TOKEN>' bash deploy/install-agent.sh

# 自定义下载镜像与 SHA-256（或 AGENT_CHECKSUMS_URL 指定校验文件；默认 GitHub Releases 地址强制 fail-closed）
sudo AGENT_BIN_URL='https://mirror.example.com/xray-agent-linux-amd64' \
  AGENT_BIN_SHA256='<64-hex-sha256>' \
  MASTER_URL='https://panel.example.com' \
  AGENT_TOKEN='<YOUR_NODE_TOKEN>' \
  bash deploy/install-agent.sh

# 已部署节点原地升级（保留现有 /etc/xray-agent/agent.env）
sudo bash deploy/install-agent.sh
```

### 防火墙与宿主机前提

- **零 Agent 控制入站端口**：`xray-agent` 仅主动出站轮询 Master（`POST /api/agent/sync`），**无需**在云防火墙开放 `8080`/`9000` 等控制端口，只需可出站访问 Master 并按需放行业务代理端口（本机 gRPC 固定走 `127.0.0.1:8080` 回环）。
- **最小宿主机前提**：宿主机已安装可执行 `xray` 与 `xray.service`（依赖 `systemd` / `journalctl`）。

### `xray-agent` 启动参数与环境变量

参数优先级：`CLI 参数 > 环境变量 > 默认值`（支持 `-v` / `-version`）。

| 命令行参数 | 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-master-url` | `MASTER_URL` | `""`（必填） | Master 面板基础访问地址（如 `https://panel.example.com`） |
| `-token` | `AGENT_TOKEN` | `""`（必填） | 节点 Bearer Token（生产建议通过 `0600 agent.env` 注入） |
| `-xray-bin` | `XRAY_BIN` | `xray` | Xray 可执行文件路径 |
| `-xray-config` | `XRAY_CONFIG` | `/usr/local/etc/xray/config.json` | Xray 配置文件路径 |
| `-xray-grpc` | `XRAY_GRPC` | `127.0.0.1:8080` | 本机 Xray gRPC 地址（须与远端编译端口 `8080` 一致） |
| `-xray-service` | `XRAY_SERVICE` | `xray` | Xray systemd 服务名 |
| `-xray-assets-dir` | `XRAY_ASSETS_DIR` | `/usr/local/share/xray` | `geoip.dat` 与 `geosite.dat` 存放目录 |
| `-spool-dir` | `SPOOL_DIR` | `/var/lib/xray-agent` | 流量断点批次、配额熔断与同步状态缓存目录 |
| `-interval` | `SYNC_INTERVAL` | `60s` | 心跳同步周期（运行时可受 Master 下发动态调整） |
| `-log-level` | `LOG_LEVEL` | `info` | 日志级别（`debug` / `info` / `warn` / `error`） |
| `-log-json` | *(无)* | `false` | 是否输出结构化 JSON 日志 |

### 常用 Agent 运维命令

```bash
sudo systemctl status xray-agent
sudo journalctl -u xray-agent -f
sudo systemctl restart xray-agent
```

---

## 本地开发与编译

环境版本由根目录 [mise.toml](mise.toml) 统一管理（Go `1.26`、Node.js `22`，CI 兼容 Node `20+`）：

```bash
# 1. 前端纯 Mock 调试（无需 Xray 内核）
cd web && mise x -- npm install && mise x -- npm run dev:demo

# 2. 运行全套离线质量门禁（go test + go vet + vue-tsc + vite build）
mise run gate

# 3. 跨平台零 CGO 构建单二进制（先确保 web/dist 已构建，生产构建自动输出 .gz 预压缩资源）
CGO_ENABLED=0 mise x -- go build -trimpath -tags "nomsgpack grpcnotrace" -ldflags="-s -w" -o panel .
CGO_ENABLED=0 mise x -- go build -trimpath -tags "grpcnotrace" -ldflags="-s -w" -o xray-agent ./cmd/agent
```

---

## 安全建议

1. **保持默认回环监听 + 反代 TLS**：面板默认监听 `127.0.0.1:9000`，建议通过 Nginx / Caddy 终止 TLS 反代；仅确需公网直连时再显式设置 `PANEL_HOST`。
2. **首登改密与启用 2FA**：及时修改 `initial-password.txt` 中的初始密码（系统会自动清理该文件）并开启 TOTP (2FA)，保持 `/etc/xray-panel/panel.env` 与 `/etc/xray-agent/agent.env` 为 `0600` 权限。
3. **隔离 gRPC 端口**：Xray gRPC API（`127.0.0.1:8080`）严禁暴露至公网。
4. **核心路径只读与代理头信任边界**：`XRAY_CONFIG_PATH` / `XRAY_BIN_PATH` / `SERVICE_NAME` / `XRAY_GEODATA_DIR` 运行期锁定只读（统一在 `/etc/xray-panel/panel.env` 或启动参数管理）；前置 Cloudflare CDN 时显式启用 `PANEL_TRUST_CF_HEADER=true`，常规 Nginx/Caddy 反代保持默认 `false` 防止请求头伪造绕过限流。

---

## 开源许可证

本项目基于 [MIT License](LICENSE) 开源。
