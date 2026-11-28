#!/usr/bin/env bash
# ==============================================================================
# Xray Decoupled Panel 一键安装与系统服务托管脚本 (Linux Systemd)
# ==============================================================================

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
BLUE='\033[0;34m'
PLAIN='\033[0m'

INSTALL_DIR="/usr/local/xray-panel"
DATA_DIR="${INSTALL_DIR}/data"
CONF_DIR="/etc/xray-panel"
ENV_FILE="${CONF_DIR}/panel.env"
SERVICE_FILE="/etc/systemd/system/panel.service"

[[ $EUID -ne 0 ]] && echo -e "${RED}错误：必须使用 root 用户执行此安装脚本！${PLAIN}" && exit 1

generate_jwt_secret() {
    local secret=""
    if command -v openssl >/dev/null 2>&1; then
        secret="$(openssl rand -hex 32 2>/dev/null | tr -d '[:space:]' || true)"
    fi
    if [[ ! "${secret}" =~ ^[0-9a-fA-F]{64,}$ ]] && [[ -r /dev/urandom ]] && command -v od >/dev/null 2>&1; then
        secret="$(od -An -tx1 -N32 /dev/urandom 2>/dev/null | tr -d ' \n\r\t' || true)"
    fi
    if [[ ! "${secret}" =~ ^[0-9a-fA-F]{64,}$ ]] && command -v python3 >/dev/null 2>&1; then
        secret="$(python3 -c 'import secrets; print(secrets.token_hex(32))' 2>/dev/null | tr -d '[:space:]' || true)"
    fi
    if [[ ! "${secret}" =~ ^[0-9a-fA-F]{64,}$ ]]; then
        echo -e "${RED}错误：无法使用 CSPRNG (openssl / /dev/urandom+od / python3) 生成 >=64 位十六进制 JWT 密钥，已中止安装！${PLAIN}" >&2
        exit 1
    fi
    printf '%s\n' "${secret}"
}

ensure_env_file_secret() {
    local secret_val="$1"
    mkdir -p "${CONF_DIR}"
    chmod 750 "${CONF_DIR}"

    if [[ ! -f "${ENV_FILE}" ]]; then
        (
            umask 077
            printf 'PANEL_JWT_SECRET=%s\n' "${secret_val}" > "${ENV_FILE}"
        )
        chmod 600 "${ENV_FILE}"
        return 0
    fi

    chmod 600 "${ENV_FILE}"
    if ! grep -Eq '^[[:space:]]*PANEL_JWT_SECRET=' "${ENV_FILE}"; then
        (
            umask 077
            if [[ -s "${ENV_FILE}" ]] && [[ -n "$(tail -c 1 "${ENV_FILE}" 2>/dev/null || true)" ]]; then
                printf '\n' >> "${ENV_FILE}"
            fi
            printf 'PANEL_JWT_SECRET=%s\n' "${secret_val}" >> "${ENV_FILE}"
        )
        chmod 600 "${ENV_FILE}"
    fi
}

extract_inline_jwt_secret() {
    local file="$1"
    local line raw val
    line="$(grep -Em1 '^[[:space:]]*Environment[[:space:]]*=.*PANEL_JWT_SECRET=' "${file}" || true)"
    [[ -z "${line}" ]] && return 0

    raw="${line#*=}"
    raw="${raw#"${raw%%[![:space:]]*}"}"
    raw="${raw%"${raw##*[![:space:]]}"}"
    val="${raw#*PANEL_JWT_SECRET=}"

    if [[ "${raw}" == \"PANEL_JWT_SECRET=*\" ]]; then
        val="${val%\"}"
    elif [[ "${raw}" == \'PANEL_JWT_SECRET=*\' ]]; then
        val="${val%\'}"
    elif [[ "${val}" == \"*\" ]]; then
        val="${val#\"}"
        val="${val%\"}"
    elif [[ "${val}" == \'*\' ]]; then
        val="${val#\'}"
        val="${val%\'}"
    else
        val="${val%%[[:space:]]*}"
        val="${val%\"}"
        val="${val%\'}"
    fi

    printf '%s' "${val}"
}

migrate_existing_service_file() {
    if grep -Eq '^[[:space:]]*Environment[[:space:]]*=.*PANEL_JWT_SECRET=' "${SERVICE_FILE}"; then
        local migrated_secret has_env_file tmp_service
        migrated_secret="$(extract_inline_jwt_secret "${SERVICE_FILE}")"
        if [[ -n "${migrated_secret}" ]]; then
            ensure_env_file_secret "${migrated_secret}"
        elif [[ ! -f "${ENV_FILE}" ]] || ! grep -Eq '^[[:space:]]*PANEL_JWT_SECRET=' "${ENV_FILE}"; then
            migrated_secret="$(generate_jwt_secret)"
            ensure_env_file_secret "${migrated_secret}"
        else
            chmod 600 "${ENV_FILE}"
        fi

        has_env_file=0
        if grep -Eq '^[[:space:]]*EnvironmentFile=-?/etc/xray-panel/panel\.env([[:space:]]|$)' "${SERVICE_FILE}"; then
            has_env_file=1
        fi

        tmp_service="$(mktemp "${SERVICE_FILE}.XXXXXX")"
        if ! awk -v has_env="${has_env_file}" -v env_line="EnvironmentFile=-${ENV_FILE}" '
            /^[[:space:]]*Environment[[:space:]]*=.*PANEL_JWT_SECRET=/ { next }
            {
                print
                if (!has_env && !inserted && $0 ~ /^[[:space:]]*\[Service\][[:space:]]*$/) {
                    print env_line
                    inserted = 1
                }
            }
        ' "${SERVICE_FILE}" > "${tmp_service}"; then
            rm -f "${tmp_service}"
            echo -e "${RED}错误：迁移 ${SERVICE_FILE} 失败！${PLAIN}" >&2
            exit 1
        fi

        chmod 0644 "${tmp_service}"
        mv -f "${tmp_service}" "${SERVICE_FILE}"
        chmod 0644 "${SERVICE_FILE}"
        echo -e "${GREEN}  ✓ 已将旧版内联 PANEL_JWT_SECRET 安全迁移至 ${ENV_FILE} (0600)，并保留其余自定义配置！${PLAIN}"
    fi

    if [[ -d "${CONF_DIR}" ]]; then
        chmod 750 "${CONF_DIR}"
    fi
    if [[ -f "${ENV_FILE}" ]]; then
        chmod 600 "${ENV_FILE}"
    fi
}

echo -e "${BLUE}======================================================${PLAIN}"
echo -e "${GREEN}      开始安装 / 升级 Xray Decoupled Panel 面板       ${PLAIN}"
echo -e "${BLUE}======================================================${PLAIN}"

# 1. 检查并创建工作目录
mkdir -p "${INSTALL_DIR}"
mkdir -p "${DATA_DIR}"
chmod 700 "${DATA_DIR}"

# 2. 寻找并复制二进制执行程序
PANEL_SRC=""
for p in "./panel" "./bin/panel" "../panel" "../bin/panel" "/tmp/panel"; do
    if [[ -f "$p" ]]; then
        PANEL_SRC="$p"
        break
    fi
done

if [[ -n "${PANEL_SRC}" ]]; then
    echo -e "${GREEN}[1/4] 发现并安装执行程序 (${PANEL_SRC}) 到 ${INSTALL_DIR}/panel ...${PLAIN}"
    # 停止旧进程，并使用 install 命令进行原子替换，天然免疫 Linux 'Text file busy' 报错
    systemctl stop panel.service 2>/dev/null || true
    install -m 755 "${PANEL_SRC}" "${INSTALL_DIR}/panel"
else
    echo -e "${RED}错误：未找到 panel 二进制文件！请确认已执行过编译，或将 panel 放置在当前目录 / /tmp/ 下。${PLAIN}"
    exit 1
fi

# 3. 配置 Systemd 服务与 0600 密钥文件（首次安装自动生成 64 位十六进制高熵 JWT 密钥；升级自动迁移旧内联密钥）
echo -e "${GREEN}[2/4] 配置 Systemd 后台服务 ${SERVICE_FILE} ...${PLAIN}"
if [[ ! -f "${SERVICE_FILE}" ]]; then
    mkdir -p "${CONF_DIR}"
    chmod 750 "${CONF_DIR}"
    if [[ ! -f "${ENV_FILE}" ]] || ! grep -Eq '^[[:space:]]*PANEL_JWT_SECRET=' "${ENV_FILE}"; then
        RANDOM_SECRET="$(generate_jwt_secret)"
        ensure_env_file_secret "${RANDOM_SECRET}"
    else
        chmod 600 "${ENV_FILE}"
    fi

    cat << EOF > "${SERVICE_FILE}"
[Unit]
Description=Xray Decoupled Panel Daemon
Documentation=https://github.com/coding-leaf/xray-panel
After=network.target xray.service
Wants=xray.service

[Service]
Type=simple
User=root
WorkingDirectory=/usr/local/xray-panel
ExecStart=/usr/local/xray-panel/panel
Restart=on-failure
RestartSec=5s
LimitNOFILE=65535
EnvironmentFile=-${ENV_FILE}

[Install]
WantedBy=multi-user.target
EOF
    chmod 0644 "${SERVICE_FILE}"
    echo -e "${GREEN}  ✓ 首次安装已自动生成高熵随机 JWT 密钥并写入 ${ENV_FILE} (0600)！${PLAIN}"
else
    migrate_existing_service_file
fi

# 4. 重载与启动服务
echo -e "${GREEN}[3/4] 重载 Systemd 守护进程并启动 panel ...${PLAIN}"
systemctl daemon-reload
systemctl enable panel.service
systemctl restart panel.service

# 5. 检查运行状态
echo -e "${GREEN}[4/4] 检查服务运行状态 ...${PLAIN}"
sleep 1
if systemctl is-active --quiet panel.service; then
    echo -e "${GREEN}======================================================${PLAIN}"
    echo -e "${GREEN}  ✓ Xray Decoupled Panel 面板安装并启动成功！         ${PLAIN}"
    echo -e "${BLUE}  - 默认监听地址: http://127.0.0.1:9000 (仅本机回环)    ${PLAIN}"
    echo -e "${YELLOW}  - 推荐通过 Nginx/Caddy 反向代理访问；如需公网直连，请在 ${SERVICE_FILE} 添加 Environment=\"PANEL_HOST=0.0.0.0\" (或 ::) 并重启服务${PLAIN}"
    echo -e "${BLUE}  - 首次初始化管理员: admin (查看随机初始密码: sudo cat ${DATA_DIR}/initial-password.txt，修改密码后自动删除)${PLAIN}"
    echo -e "${BLUE}  - 亦可首次启动前通过环境变量 PANEL_INIT_PASSWORD 自定义初始密码${PLAIN}"
    echo -e "${BLUE}  - JWT 密钥文件: ${ENV_FILE} (权限 0600)              ${PLAIN}"
    echo -e "${BLUE}  - 数据存储目录: ${DATA_DIR}                         ${PLAIN}"
    echo -e "${BLUE}  - 服务管理命令: systemctl restart panel              ${PLAIN}"
    echo -e "${BLUE}  - 查看运行日志: journalctl -u panel -f               ${PLAIN}"
    echo -e "${YELLOW}  - 可选内核调优 (独立 VPS 启用 BBR 与 QUIC/Hysteria2 UDP 缓冲区基线，容器环境可跳过):${PLAIN}"
    echo -e "${YELLOW}    cp deploy/99-xray-panel-sysctl.conf /etc/sysctl.d/99-xray-panel-sysctl.conf && sysctl --system${PLAIN}"
    echo -e "${GREEN}======================================================${PLAIN}"
else
    echo -e "${RED}警告：panel.service 启动未就绪，请使用 'journalctl -u panel -e' 查看详细日志！${PLAIN}"
fi
