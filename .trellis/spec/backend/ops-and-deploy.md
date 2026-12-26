---
covers:
  - internal/pkg/fileperm/**
  - internal/pkg/geodata/**
  - internal/service/node_install_script.go
  - internal/service/templates/**
  - deploy/**
  - scripts/**
  - .github/workflows/**
watch: []
ignore:
  - "**/*_test.go"
  - deploy/*.test.js
---

# Ops, Deploy & Cross-Platform Gotchas

- **配置文件最小权限（`fileperm`）**：`.bak`/临时文件恒 `0600`；Linux `root` 下按 `systemctl show -p User -p Group` 解析 `xray.service` 属主——非 root 必须写 `0640 root:<gid>`（盲写 `0600 root:root` 会导致非 root `xray.service` 启不来）。
- **Shell 安装脚本兼容（`deploy/install*.sh` / `agent-install.sh.tmpl`）**：
  - 必须 **LF 换行**；Token 走 `0600` `*.env` + systemd `EnvironmentFile=`（禁 `ExecStart` 明文 `--token`；保留 `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` 供前端替换）；
  - `awk` 提取 SHA-256 必须写 `length($1) == 64 && $1 ~ /^[0-9A-Fa-f]+$/`，**严禁 `{64}` 量词**（Debian/Ubuntu 默认 `mawk 1.3.4` 不支持）。
- **Cloudflare 边缘单源**：Pages Portal 唯一源文件为 `deploy/cloudflare-pages/portal/index.html`，回归由 `deploy/gateway.test.js` 锁定。
- **Windows vs Linux**：非 Linux 下 `xray/supervisor.go` 返回伪造 `running (dev-mode)`；Agent 远端日志硬依赖 `journalctl`（不兼容 Alpine/OpenRC）。
