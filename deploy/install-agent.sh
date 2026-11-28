#!/usr/bin/env bash
# ==============================================================================
# Xray Panel Thin Agent (xray-agent) 一键安装与升级脚本 (Linux Systemd)
# ==============================================================================

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
BLUE='\033[0;34m'
PLAIN='\033[0m'

BIN_PATH="/usr/local/bin/xray-agent"
CONF_DIR="/etc/xray-agent"
SPOOL_DIR="/var/lib/xray-agent"
ENV_FILE="${CONF_DIR}/agent.env"
SERVICE_FILE="/etc/systemd/system/xray-agent.service"

if [[ "$(id -u)" -ne 0 ]]; then
  echo -e "${RED}错误：必须使用 root 用户执行此安装脚本（如非 root 请使用 sudo bash deploy/install-agent.sh）！${PLAIN}" >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "${ARCH_RAW}" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo -e "${RED}错误：不支持的 CPU 架构: ${ARCH_RAW}（仅支持 amd64 / arm64）${PLAIN}" >&2
    exit 1
    ;;
esac

MASTER_URL_INPUT="${MASTER_URL:-}"
AGENT_TOKEN_INPUT="${AGENT_TOKEN:-}"
WRITE_ENV=0

if [[ ! -f "${ENV_FILE}" ]]; then
  if [[ -z "${MASTER_URL_INPUT}" || -z "${AGENT_TOKEN_INPUT}" ]]; then
    echo -e "${RED}错误：首次安装必须同时提供 MASTER_URL 与 AGENT_TOKEN 环境变量！${PLAIN}" >&2
    echo -e "${YELLOW}示例：sudo MASTER_URL=\"https://panel.example.com\" AGENT_TOKEN=\"<YOUR_NODE_TOKEN>\" bash deploy/install-agent.sh${PLAIN}" >&2
    exit 1
  fi
  WRITE_ENV=1
else
  if [[ -n "${MASTER_URL_INPUT}" && -n "${AGENT_TOKEN_INPUT}" ]]; then
    WRITE_ENV=1
  elif [[ -n "${MASTER_URL_INPUT}" || -n "${AGENT_TOKEN_INPUT}" ]]; then
    echo -e "${RED}错误：检测到已有 ${ENV_FILE}。升级重跑时请同时传入 MASTER_URL 和 AGENT_TOKEN 以覆盖凭据，或两者均不传以保留现有凭据。${PLAIN}" >&2
    exit 1
  fi
fi

if [[ "${WRITE_ENV}" -eq 1 ]] && [[ ! "${MASTER_URL_INPUT}" =~ ^https?://[^[:space:]]+$ ]]; then
  echo -e "${RED}错误：MASTER_URL 必须为合法的 http:// 或 https:// 地址（例如 https://panel.example.com）。${PLAIN}" >&2
  exit 1
fi

if [[ "${WRITE_ENV}" -eq 1 ]] && [[ "${AGENT_TOKEN_INPUT}" == "<YOUR_NODE_TOKEN>" ]]; then
  echo -e "${RED}错误：请将 AGENT_TOKEN 替换为节点实际的明文 Token，不能直接使用占位符 <YOUR_NODE_TOKEN>。${PLAIN}" >&2
  exit 1
fi

echo -e "${BLUE}======================================================${PLAIN}"
echo -e "${GREEN}      开始安装 / 升级 Xray Panel Thin Agent           ${PLAIN}"
echo -e "${BLUE}======================================================${PLAIN}"

if ! command -v xray >/dev/null 2>&1 && [[ ! -x /usr/local/bin/xray ]]; then
  echo -e "${YELLOW}[WARN] 未检测到 xray 可执行文件（PATH 或 /usr/local/bin/xray）。请确保宿主机已安装 xray 与 xray.service 以承接配置下发。${PLAIN}" >&2
fi

DEFAULT_ASSET_NAME="xray-agent-linux-${ARCH}"
DEFAULT_AGENT_BIN_URL="https://github.com/coding-leaf/xray-panel/releases/latest/download/xray-agent-linux-${ARCH}"
AGENT_BIN_URL="${AGENT_BIN_URL:-${DEFAULT_AGENT_BIN_URL}}"
AGENT_BIN_SHA256="${AGENT_BIN_SHA256:-}"
AGENT_CHECKSUMS_URL="${AGENT_CHECKSUMS_URL:-}"

URL_NO_QUERY="${AGENT_BIN_URL%%\?*}"
URL_NO_QUERY="${URL_NO_QUERY%%#*}"
URL_BASENAME="${URL_NO_QUERY##*/}"
ASSET_NAME="${URL_BASENAME:-${DEFAULT_ASSET_NAME}}"

TMP_BIN="$(mktemp /tmp/xray-agent.XXXXXX)"
TMP_SUMS="$(mktemp /tmp/xray-agent-sums.XXXXXX)"
BACKUP_BIN=""
cleanup() {
  rm -f "${TMP_BIN}" "${TMP_SUMS}"
  if [[ -n "${BACKUP_BIN}" ]]; then
    rm -f "${BACKUP_BIN}"
  fi
}
trap cleanup EXIT

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --connect-timeout 15 "${url}" -o "${dest}"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "${dest}" "${url}"
  else
    return 127
  fi
}

compute_sha256() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${file}" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${file}" | awk '{print tolower($1)}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "${file}" | awk '{print tolower($NF)}'
  else
    return 1
  fi
}

extract_checksum_from_file() {
  local sums_file="$1"
  local target_name="$2"
  awk -v a="${target_name}" '
    { sub(/\r$/, "") }
    length($1) == 64 && $1 ~ /^[0-9A-Fa-f]+$/ && ($2 == a || $2 == ("*" a) || $2 == ("./" a)) {
      print tolower($1)
      exit
    }
  ' "${sums_file}"
}

verify_sha256_match() {
  local file="$1"
  local expected="$2"
  local actual
  if ! actual="$(compute_sha256 "${file}")" || [[ -z "${actual}" ]]; then
    echo -e "${RED}错误：系统缺少 sha256sum / shasum / openssl，无法完成 SHA-256 校验。${PLAIN}" >&2
    return 1
  fi
  if [[ "${actual}" != "${expected}" ]]; then
    echo -e "${RED}错误：SHA-256 校验不匹配！expected=${expected} actual=${actual}${PLAIN}" >&2
    return 1
  fi
}

verify_elf64_arch() {
  local file="$1"
  local arch="$2"
  local expected_machine=""
  case "${arch}" in
    amd64) expected_machine="3e00" ;;
    arm64) expected_machine="b700" ;;
    *) return 1 ;;
  esac
  if ! command -v od >/dev/null 2>&1; then
    echo -e "${RED}错误：缺少 od 命令，无法校验 ELF64 文件头。${PLAIN}" >&2
    return 1
  fi
  local hdr
  if ! hdr="$(od -An -tx1 -N20 "${file}" | tr -d ' \t\r\n' | tr '[:upper:]' '[:lower:]')"; then
    echo -e "${RED}错误：无法读取下载文件的 ELF64 文件头。${PLAIN}" >&2
    return 1
  fi
  if [[ "${#hdr}" -lt 40 ]]; then
    echo -e "${RED}错误：下载文件过小，不是有效的 ELF64 可执行文件。${PLAIN}" >&2
    return 1
  fi
  if [[ "${hdr:0:8}" != "7f454c46" ]]; then
    echo -e "${RED}错误：下载文件不是有效的 ELF 二进制（magic=${hdr:0:8}，可能下载到了错误页面）。${PLAIN}" >&2
    return 1
  fi
  if [[ "${hdr:8:2}" != "02" ]]; then
    echo -e "${RED}错误：下载文件不是 64 位 ELF64 二进制（ei_class=${hdr:8:2}）。${PLAIN}" >&2
    return 1
  fi
  if [[ "${hdr:36:4}" != "${expected_machine}" ]]; then
    echo -e "${RED}错误：下载的二进制架构不匹配（${arch} 期望 e_machine=${expected_machine}，实际为 ${hdr:36:4}）。${PLAIN}" >&2
    return 1
  fi
}

rollback_agent() {
  if [[ -n "${BACKUP_BIN}" && -f "${BACKUP_BIN}" ]]; then
    echo -e "${YELLOW}[WARN] 正在从备份回滚 ${BIN_PATH} ...${PLAIN}" >&2
    if install -m 0755 "${BACKUP_BIN}" "${BIN_PATH}"; then
      systemctl restart xray-agent.service >/dev/null 2>&1 || systemctl restart xray-agent >/dev/null 2>&1 || true
    else
      echo -e "${RED}错误：回滚恢复 ${BIN_PATH} 失败！${PLAIN}" >&2
    fi
  fi
}

if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
  echo -e "${RED}错误：未找到 curl 或 wget，无法下载 xray-agent。${PLAIN}" >&2
  exit 1
fi

echo -e "${GREEN}[1/4] 下载并校验 xray-agent (${ARCH}) 从 ${AGENT_BIN_URL} ...${PLAIN}"
download_file "${AGENT_BIN_URL}" "${TMP_BIN}"

if [[ ! -s "${TMP_BIN}" ]]; then
  echo -e "${RED}错误：下载的 xray-agent 二进制文件为空。${PLAIN}" >&2
  exit 1
fi

AGENT_BIN_SHA256="$(printf '%s' "${AGENT_BIN_SHA256}" | tr '[:upper:]' '[:lower:]')"
if [[ -n "${AGENT_BIN_SHA256}" ]]; then
  if [[ ! "${AGENT_BIN_SHA256}" =~ ^[0-9a-f]{64}$ ]]; then
    echo -e "${RED}错误：AGENT_BIN_SHA256 必须为 64 位十六进制 SHA-256 摘要。${PLAIN}" >&2
    exit 1
  fi
  verify_sha256_match "${TMP_BIN}" "${AGENT_BIN_SHA256}"
  echo -e "${GREEN}  ✓ SHA-256 校验通过（AGENT_BIN_SHA256）${PLAIN}"
elif [[ "${AGENT_BIN_URL}" == "${DEFAULT_AGENT_BIN_URL}" || -n "${AGENT_CHECKSUMS_URL}" ]]; then
  CHECKSUMS_URL="${AGENT_CHECKSUMS_URL:-${URL_NO_QUERY%/*}/checksums-sha256.txt}"
  if ! download_file "${CHECKSUMS_URL}" "${TMP_SUMS}" || [[ ! -s "${TMP_SUMS}" ]]; then
    echo -e "${RED}错误：无法下载校验文件 ${CHECKSUMS_URL}（已阻断安装，fail-closed）。${PLAIN}" >&2
    exit 1
  fi
  EXPECTED_SHA256="$(extract_checksum_from_file "${TMP_SUMS}" "${ASSET_NAME}")"
  if [[ -z "${EXPECTED_SHA256}" && "${ASSET_NAME}" != "${DEFAULT_ASSET_NAME}" ]]; then
    EXPECTED_SHA256="$(extract_checksum_from_file "${TMP_SUMS}" "${DEFAULT_ASSET_NAME}")"
  fi
  if [[ -z "${EXPECTED_SHA256}" ]]; then
    echo -e "${RED}错误：校验文件 ${CHECKSUMS_URL} 中未找到 ${ASSET_NAME} 条目（已阻断安装，fail-closed）。${PLAIN}" >&2
    exit 1
  fi
  verify_sha256_match "${TMP_BIN}" "${EXPECTED_SHA256}"
  echo -e "${GREEN}  ✓ SHA-256 校验通过（${CHECKSUMS_URL}）${PLAIN}"
else
  SIBLING_CHECKSUMS_URL="${URL_NO_QUERY%/*}/checksums-sha256.txt"
  if download_file "${SIBLING_CHECKSUMS_URL}" "${TMP_SUMS}" 2>/dev/null && [[ -s "${TMP_SUMS}" ]]; then
    EXPECTED_SHA256="$(extract_checksum_from_file "${TMP_SUMS}" "${ASSET_NAME}")"
    if [[ -z "${EXPECTED_SHA256}" && "${ASSET_NAME}" != "${DEFAULT_ASSET_NAME}" ]]; then
      EXPECTED_SHA256="$(extract_checksum_from_file "${TMP_SUMS}" "${DEFAULT_ASSET_NAME}")"
    fi
    if [[ -n "${EXPECTED_SHA256}" ]]; then
      verify_sha256_match "${TMP_BIN}" "${EXPECTED_SHA256}"
      echo -e "${GREEN}  ✓ SHA-256 校验通过（${SIBLING_CHECKSUMS_URL}）${PLAIN}"
    else
      echo -e "${YELLOW}[WARN] 同目录 ${SIBLING_CHECKSUMS_URL} 中未包含 ${ASSET_NAME} 条目，已跳过自定义 AGENT_BIN_URL 的 SHA-256 校验。强烈建议设置 AGENT_BIN_SHA256 进行强校验。${PLAIN}" >&2
    fi
  else
    echo -e "${YELLOW}[WARN] 无法获取自定义 AGENT_BIN_URL 同目录校验文件 ${SIBLING_CHECKSUMS_URL}，已跳过 SHA-256 校验。强烈建议设置 AGENT_BIN_SHA256 进行强校验。${PLAIN}" >&2
  fi
fi

verify_elf64_arch "${TMP_BIN}" "${ARCH}"
chmod 0755 "${TMP_BIN}"
if ! "${TMP_BIN}" --version >/dev/null 2>&1 && ! "${TMP_BIN}" --help >/dev/null 2>&1; then
  echo -e "${RED}错误：下载的 xray-agent 未通过停服前冒烟测试（--version / --help）。${PLAIN}" >&2
  exit 1
fi
echo -e "${GREEN}  ✓ ELF64 架构与停服前冒烟检查通过${PLAIN}"

if [[ -f "${BIN_PATH}" ]]; then
  BACKUP_BIN="$(mktemp /tmp/xray-agent-backup.XXXXXX)"
  cp -p "${BIN_PATH}" "${BACKUP_BIN}"
fi

if systemctl is-active --quiet xray-agent 2>/dev/null; then
  systemctl stop xray-agent
fi
if ! install -m 0755 "${TMP_BIN}" "${BIN_PATH}"; then
  echo -e "${RED}错误：替换 ${BIN_PATH} 失败，尝试回滚。${PLAIN}" >&2
  rollback_agent
  exit 1
fi

echo -e "${GREEN}[2/4] 配置运行目录与节点凭据 ${ENV_FILE} ...${PLAIN}"
install -d -m 0750 "${CONF_DIR}" "${SPOOL_DIR}"
if [[ "${WRITE_ENV}" -eq 1 ]]; then
  (
    umask 077
    cat >"${ENV_FILE}" <<XRAY_AGENT_ENV_EOF
MASTER_URL=${MASTER_URL_INPUT%/}
AGENT_TOKEN=${AGENT_TOKEN_INPUT}
XRAY_AGENT_ENV_EOF
  )
  chmod 0600 "${ENV_FILE}"
  echo -e "${GREEN}  ✓ 已写入权限为 0600 的节点凭据文件 ${ENV_FILE}${PLAIN}"
else
  chmod 0600 "${ENV_FILE}"
  echo -e "${YELLOW}  ✓ 保留现有节点凭据文件 ${ENV_FILE}${PLAIN}"
fi

echo -e "${GREEN}[3/4] 配置 Systemd 后台服务 ${SERVICE_FILE} ...${PLAIN}"
cat >"${SERVICE_FILE}" <<XRAY_AGENT_SERVICE_EOF
[Unit]
Description=Xray Panel Thin Agent
After=network-online.target xray.service
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} --spool-dir ${SPOOL_DIR} --interval 60s
Restart=always
RestartSec=5s

[Install]
WantedBy=multi-user.target
XRAY_AGENT_SERVICE_EOF
chmod 0644 "${SERVICE_FILE}"

systemctl daemon-reload
systemctl enable xray-agent.service
if ! systemctl restart xray-agent.service; then
  rollback_agent
  echo -e "${RED}错误：xray-agent.service 重启失败，已执行回滚（如有备份）。${PLAIN}" >&2
  exit 1
fi

echo -e "${GREEN}[4/4] 检查服务运行状态 ...${PLAIN}"
sleep 1
if systemctl is-active --quiet xray-agent.service; then
  echo -e "${GREEN}======================================================${PLAIN}"
  echo -e "${GREEN}  ✓ xray-agent 安装并启动成功！                       ${PLAIN}"
  echo -e "${BLUE}  - 二进制路径: ${BIN_PATH}                           ${PLAIN}"
  echo -e "${BLUE}  - 凭据文件:   ${ENV_FILE} (0600)                    ${PLAIN}"
  echo -e "${BLUE}  - 状态目录:   ${SPOOL_DIR}                          ${PLAIN}"
  echo -e "${BLUE}  - 查看状态:   systemctl status xray-agent           ${PLAIN}"
  echo -e "${BLUE}  - 查看日志:   journalctl -u xray-agent -f           ${PLAIN}"
  echo -e "${GREEN}======================================================${PLAIN}"
else
  rollback_agent
  echo -e "${RED}警告：xray-agent.service 启动未就绪，已执行回滚（如有备份），请使用 'systemctl status xray-agent' 与 'journalctl -u xray-agent -e' 查看详细日志！${PLAIN}" >&2
  exit 1
fi
