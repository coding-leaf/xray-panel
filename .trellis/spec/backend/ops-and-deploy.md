---
covers:
  - internal/pkg/fileperm/**
  - internal/pkg/geodata/**
  - internal/service/node_install_script.go
  - internal/service/templates/**
  - deploy/**
  - scripts/**
  - .github/workflows/**
watch:
  - internal/pkg/fileperm/fileperm_linux.go
  - internal/service/templates/agent-install.sh.tmpl
  - deploy/install*.sh
  - deploy/cloudflare-pages/portal/index.html
  - deploy/cloudflare-worker-sub-proxy.js
  - .github/workflows/release.yml
ignore:
  - "**/*_test.go"
  - deploy/*.test.js
---

# Ops, Deployment, Edge Gateway & Cross-Platform Contracts

> 配置文件权限、安装脚本兼容红线、Cloudflare 边缘网关单源、CI 门禁与 Windows/Linux 运行差异（实行合并替换制）。

---

## 1. 配置文件最小权限与安装脚本红线

- **配置文件最小权限（`internal/pkg/fileperm`）**：`.bak` 与临时文件恒为 `0600`；正式 `config.json` 在 Linux `root` 下按 `systemctl show -p User -p Group` 的 `Key=Value` 解析 `xray.service` 属主——非 root（如 `xray`/`nobody`）写 `0640 root:<gid>`，root 或非 Linux 写 `0600`（盲写 `0600 root:root` 会导致非 root `xray.service` 启动失败）。
- **安装脚本兼容红线（`deploy/install*.sh` & `RenderInstallScript` / `agent-install.sh.tmpl`）**：
  - 必须保持 **LF 换行**；凭证写入 `0600` `panel.env` / `agent.env` 由 systemd `EnvironmentFile=` 注入（严禁 `ExecStart` 明文 `--token`；保留 `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` 供前端替换）；
  - `awk` 提取 SHA-256 必须写 `length($1) == 64 && $1 ~ /^[0-9A-Fa-f]+$/`，**严禁 `{64}` 区间量词**（Debian/Ubuntu 默认 `mawk 1.3.4` 不支持）；停服前须完成 `od` ELF64+架构校验与 `--version || --help` 烟测并支持失败回滚。

---

## 2. 边缘网关、CI 门禁与跨平台差异

- **Cloudflare 边缘网关单源**：Cloudflare Pages Portal 唯一源文件为 `deploy/cloudflare-pages/portal/index.html`，与 `deploy/cloudflare-pages/_worker.js` 及独立订阅代理 `deploy/cloudflare-worker-sub-proxy.js` 的路由改写与反探测行为由 `deploy/gateway.test.js` 锁定回归。
- **CI 门禁**：Go Job 统一 `go-version-file: go.mod`；`release.yml` 严禁硬编码回退版本，由 `test` Job 动态推导版本经 `env:` 传递并同步发布 `xray-agent-linux-{amd64,arm64}`。
- **Windows vs Linux 差异**：非 Linux 下 `xray/supervisor.go` 返回伪造 `running (dev-mode)` 且不操作真实进程；Linux 下若 `/usr/local/share/xray` 存在则优先作为 GeoData 目录（Windows 用 `xray.exe` 同级目录）；Agent 非 Linux 主机指标归零且远端日志采集硬依赖 `journalctl`（不兼容 Alpine/OpenRC）。
