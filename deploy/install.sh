#!/usr/bin/env bash
# Sun Looking Glass · Robust One-Click VPS Installer & Upgrader
# Supports: Debian / Ubuntu (apt), RHEL / CentOS / Rocky / Alma / Fedora (dnf/yum), Alpine (apk)

set -Eeuo pipefail

APP_NAME="sun-looking-glass"
SERVICE_NAME="sun-looking-glass"
BIN_PATH="/usr/local/bin/${APP_NAME}"
CONF_DIR="/etc/${APP_NAME}"
CONF_FILE="${CONF_DIR}/config.yaml"
DATA_DIR="/var/lib/${APP_NAME}/data"
WORK_DIR="/var/lib/${APP_NAME}"
SYS_USER="sunlg"

# Defaults (override via CLI flags or environment variables)
REPO="${SUN_LG_REPO:-YOUR_GITHUB_USER/sun-looking-glass}"
VERSION="${SUN_LG_VERSION:-latest}"
GH_PROXY="${SUN_LG_GH_PROXY:-}"
PORT="${SUN_LG_PORT:-}"
LISTEN_HOST=""
PORT_EXPLICIT="false"
LISTEN_EXPLICIT="false"
NON_INTERACTIVE="${SUN_LG_YES:-false}"
RECONFIGURE="false"

NODE_NAME="${SUN_LG_NODE_NAME:-Sun VPS Node}"
NODE_LOCATION="${SUN_LG_NODE_LOCATION:-}"
NODE_PROVIDER="${SUN_LG_NODE_PROVIDER:-}"
LOCAL_BIN=""
FROM_SOURCE="false"
UNINSTALL="false"

TMP_DIR=""

# Colors
if [[ -t 1 ]]; then
  C_RESET="\033[0m"
  C_GREEN="\033[1;32m"
  C_YELLOW="\033[1;33m"
  C_RED="\033[1;31m"
  C_CYAN="\033[1;36m"
else
  C_RESET="" C_GREEN="" C_YELLOW="" C_RED="" C_CYAN=""
fi

log_info() { echo -e "${C_CYAN}[INFO]${C_RESET} $*"; }
log_ok()   { echo -e "${C_GREEN}[OK]${C_RESET} $*"; }
log_warn() { echo -e "${C_YELLOW}[WARN]${C_RESET} $*" >&2; }
log_err()  { echo -e "${C_RED}[ERROR]${C_RESET} $*" >&2; }

cleanup() {
  if [[ -n "${TMP_DIR}" && -d "${TMP_DIR}" ]]; then
    rm -rf "${TMP_DIR}"
  fi
}
trap cleanup EXIT

usage() {
  cat <<'EOF'
Sun Looking Glass 一键安装与升级脚本

用法:
  bash install.sh [选项]

选项:
  --repo <owner/repo>      GitHub 仓库名 (默认读取 SUN_LG_REPO)
  --version <tag>          指定 Release 版本号，如 v0.1.0 (默认: latest)
  --gh-proxy <url>         GitHub 加速前缀，如 https://ghfast.top/ (可选)
  --local <path>           直接从本地编译好的二进制文件安装
  --from-source            在当前仓库目录中直接编译前端与 Go 后端并安装
  --port <port>            直接指定监听端口 [1-65535] (不指定时交互输入或自动随机 20000+ 空闲端口)
  --public                 监听 0.0.0.0:<port> 允许公网 IP 直接访问
  --local-only             仅监听 127.0.0.1:<port>（供 Nginx 反向代理使用）
  --reconfigure            若配置文件已存在，备份后重新生成配置
  --yes, -y                非交互模式（自动分配 20000+ 空闲端口，默认公网直连）
  --name <name>            节点名称 (首次安装写入 config.yaml)
  --location <loc>         节点位置 (首次安装写入 config.yaml)
  --provider <provider>    服务商名称 (首次安装写入 config.yaml)
  --uninstall              卸载服务与二进制 (保留配置文件需手动删)
  -h, --help               显示帮助
EOF
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --repo)        REPO="${2:-}"; shift 2 ;;
      --version)     VERSION="${2:-}"; shift 2 ;;
      --gh-proxy)    GH_PROXY="${2:-}"; shift 2 ;;
      --local)       LOCAL_BIN="${2:-}"; shift 2 ;;
      --from-source) FROM_SOURCE="true"; shift ;;
      --port)        PORT="${2:-}"; PORT_EXPLICIT="true"; shift 2 ;;
      --public)      LISTEN_HOST="0.0.0.0"; LISTEN_EXPLICIT="true"; shift ;;
      --local-only)  LISTEN_HOST="127.0.0.1"; LISTEN_EXPLICIT="true"; shift ;;
      --reconfigure) RECONFIGURE="true"; shift ;;
      --yes|-y)      NON_INTERACTIVE="true"; shift ;;
      --name)        NODE_NAME="${2:-}"; shift 2 ;;
      --location)    NODE_LOCATION="${2:-}"; shift 2 ;;
      --provider)    NODE_PROVIDER="${2:-}"; shift 2 ;;
      --uninstall)   UNINSTALL="true"; shift ;;
      -h|--help)     usage; exit 0 ;;
      *)
        log_err "未知参数: $1"
        usage
        exit 1
        ;;
    esac
  done
}

require_root() {
  if [[ "$(id -u)" -ne 0 ]]; then
    log_err "请使用 root 权限执行此脚本（例如: sudo bash install.sh ...）"
    exit 1
  fi
}

detect_arch() {
  local raw_arch
  raw_arch="$(uname -m)"
  case "${raw_arch}" in
    x86_64|amd64)   echo "amd64" ;;
    aarch64|arm64)  echo "arm64" ;;
    *)
      log_err "暂不支持的 CPU 架构: ${raw_arch}（仅支持 amd64 / arm64）"
      exit 1
      ;;
  esac
}

detect_os() {
  local os_name
  os_name="$(uname -s | tr '[:upper:]' '[:lower:]')"
  if [[ "${os_name}" != "linux" ]]; then
    log_err "此一键安装脚本用于 Linux VPS 部署，当前系统为: ${os_name}"
    exit 1
  fi
}

is_valid_port() {
  local p="$1"
  [[ "${p}" =~ ^[0-9]+$ ]] && (( p >= 1 && p <= 65535 ))
}

is_port_in_use() {
  local p="$1"
  if command -v ss >/dev/null 2>&1; then
    if ss -Htuln 2>/dev/null | grep -qE ":${p}([[:space:]]|$)"; then
      return 0
    fi
    return 1
  fi
  if command -v netstat >/dev/null 2>&1; then
    if netstat -tuln 2>/dev/null | grep -qE ":${p}([[:space:]]|$)"; then
      return 0
    fi
    return 1
  fi
  # Fallback to /proc/net/tcp & tcp6 hex port scan
  local hex_port
  hex_port="$(printf '%04X' "${p}")"
  if grep -qiE "^[[:space:]]*[0-9]+:[[:space:]]*[0-9A-F]+:${hex_port}[[:space:]]" /proc/net/tcp /proc/net/tcp6 2>/dev/null; then
    return 0
  fi
  return 1
}

is_port_owned_by_self() {
  local p="$1"
  local existing_port="${2:-}"

  if [[ -n "${existing_port}" && "${p}" == "${existing_port}" ]]; then
    if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet "${SERVICE_NAME}" 2>/dev/null; then
      return 0
    fi
  fi

  if command -v ss >/dev/null 2>&1; then
    local matches
    matches="$(ss -Htulnp 2>/dev/null | grep -E ":${p}([[:space:]]|$)" || true)"
    if [[ -n "${matches}" ]] && echo "${matches}" | grep -q "${APP_NAME}" && ! echo "${matches}" | grep -qv "${APP_NAME}"; then
      return 0
    fi
  fi
  return 1
}

is_port_in_use_by_other() {
  local p="$1"
  local existing_port="${2:-}"
  if ! is_port_in_use "${p}"; then
    return 1
  fi
  if is_port_owned_by_self "${p}" "${existing_port}"; then
    return 1
  fi
  return 0
}

pick_free_port() {
  local attempt=0
  local candidate
  while (( attempt < 60 )); do
    if command -v shuf >/dev/null 2>&1; then
      candidate="$(shuf -i 20000-59999 -n 1)"
    else
      candidate=$(( 20000 + (RANDOM % 40000) ))
    fi
    if ! is_port_in_use "${candidate}"; then
      echo "${candidate}"
      return 0
    fi
    attempt=$((attempt + 1))
  done
  echo "28080"
}

has_tty() {
  [[ "${NON_INTERACTIVE}" != "true" && -r /dev/tty && -w /dev/tty ]]
}

read_existing_listen() {
  local out_host=""
  local out_port=""
  if [[ -f "${CONF_FILE}" ]]; then
    local existing_listen
    existing_listen="$(grep -E '^[[:space:]]*listen:' "${CONF_FILE}" | head -n1 | sed -E 's/^[[:space:]]*listen:[[:space:]]*"?([^"#[:space:]]+)"?.*$/\1/' || true)"
    if [[ -n "${existing_listen}" && "${existing_listen}" == *:* ]]; then
      out_port="${existing_listen##*:}"
      out_host="${existing_listen%:*}"
      out_host="${out_host#[}"
      out_host="${out_host%]}"
      [[ -z "${out_host}" ]] && out_host="0.0.0.0"
    fi
  fi
  echo "${out_host}|${out_port}"
}

prompt_network_settings() {
  local existing_pair existing_host existing_port
  existing_pair="$(read_existing_listen)"
  existing_host="${existing_pair%%|*}"
  existing_port="${existing_pair##*|}"

  # If config already exists and user didn't ask to reconfigure, keep existing listen config
  if [[ -f "${CONF_FILE}" && "${RECONFIGURE}" != "true" && -n "${existing_port}" ]]; then
    PORT="${existing_port}"
    LISTEN_HOST="${existing_host}"
    return
  fi

  # 1. Determine Port
  if [[ "${PORT_EXPLICIT}" == "true" ]]; then
    if ! is_valid_port "${PORT}"; then
      log_err "指定的端口号无效: ${PORT}（有效范围 1-65535）"
      exit 1
    fi
    if is_port_in_use_by_other "${PORT}" "${existing_port}"; then
      log_warn "端口 ${PORT} 当前已被其他程序占用，若与现有服务冲突可能会导致启动失败。"
    fi
  elif [[ -n "${PORT}" ]] && is_valid_port "${PORT}"; then
    # From SUN_LG_PORT env
    :
  elif has_tty; then
    echo "" > /dev/tty
    while true; do
      local input_port=""
      if [[ -n "${existing_port}" ]]; then
        printf "${C_CYAN}[配置]${C_RESET} 请输入服务监听端口 [1-65535]（当前为 ${existing_port}，直接回车沿用当前端口，输入 r 重新随机分配 20000+ 端口）: " > /dev/tty
      else
        printf "${C_CYAN}[配置]${C_RESET} 请输入服务监听端口 [1-65535]（直接回车将自动随机分配一个 20000+ 空闲端口）: " > /dev/tty
      fi
      IFS= read -r input_port < /dev/tty || input_port=""
      input_port="$(echo "${input_port}" | tr -d '[:space:]')"

      if [[ -z "${input_port}" ]]; then
        if [[ -n "${existing_port}" ]]; then
          PORT="${existing_port}"
          log_ok "沿用当前端口: ${PORT}"
        else
          PORT="$(pick_free_port)"
          log_ok "已自动分配未使用随机端口: ${PORT}"
        fi
        break
      fi

      if [[ "${input_port}" == "r" || "${input_port}" == "R" ]]; then
        PORT="$(pick_free_port)"
        log_ok "已重新分配未使用随机端口: ${PORT}"
        break
      fi

      if ! is_valid_port "${input_port}"; then
        log_warn "端口格式无效，请输入 1 ~ 65535 之间的数字，或直接回车。" > /dev/tty
        continue
      fi

      if is_port_in_use_by_other "${input_port}" "${existing_port}"; then
        log_warn "检测到端口 ${input_port} 已被其他程序占用，请换一个端口（或直接回车随机生成）。" > /dev/tty
        continue
      fi

      if is_port_owned_by_self "${input_port}" "${existing_port}"; then
        log_ok "端口 ${input_port} 当前正由 ${APP_NAME} 自身占用，将继续沿用该端口。"
      fi

      PORT="${input_port}"
      break
    done
  else
    if [[ -n "${existing_port}" ]]; then
      PORT="${existing_port}"
      log_ok "非交互模式：沿用当前端口 ${PORT}"
    else
      PORT="$(pick_free_port)"
      log_ok "非交互模式：已自动分配未使用随机端口 ${PORT}"
    fi
  fi

  # 2. Determine Listen Host (0.0.0.0 public vs 127.0.0.1 local)
  if [[ "${LISTEN_EXPLICIT}" == "true" ]]; then
    return
  fi

  if has_tty; then
    local ans=""
    printf "${C_CYAN}[配置]${C_RESET} 是否允许通过公网 IP 直接访问该端口？[Y/n]（Y=直接访问 http://IP:${PORT}；n=仅本地监听配合 Nginx 反代，默认 Y）: " > /dev/tty
    IFS= read -r ans < /dev/tty || ans=""
    ans="$(echo "${ans}" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')"
    if [[ "${ans}" == "n" || "${ans}" == "no" ]]; then
      LISTEN_HOST="127.0.0.1"
    else
      LISTEN_HOST="0.0.0.0"
    fi
  else
    LISTEN_HOST="0.0.0.0"
  fi
}

wait_for_apt_lock() {
  local waited=0
  while fuser /var/lib/dpkg/lock-frontend >/dev/null 2>&1 || fuser /var/lib/apt/lists/lock >/dev/null 2>&1; do
    if [[ "${waited}" -ge 60 ]]; then
      log_warn "apt 锁等待超时，继续尝试执行..."
      break
    fi
    log_info "检测到系统后台正在运行 apt 更新，等待释放锁 (${waited}s)..."
    sleep 3
    waited=$((waited + 3))
  done
}

retry_cmd() {
  local max_attempts="$1"
  shift
  local attempt=1
  until "$@"; do
    if [[ "${attempt}" -ge "${max_attempts}" ]]; then
      return 1
    fi
    log_warn "命令执行失败，正在重试 (${attempt}/${max_attempts}): $*"
    attempt=$((attempt + 1))
    sleep 2
  done
}

install_system_deps() {
  log_info "正在检查并安装系统基础依赖 (curl, wget, mtr, traceroute, libcap)..."

  if command -v apt-get >/dev/null 2>&1; then
    export DEBIAN_FRONTEND=noninteractive
    wait_for_apt_lock
    retry_cmd 3 apt-get update -y
    wait_for_apt_lock
    retry_cmd 3 apt-get install -y --no-install-recommends \
      curl wget ca-certificates tar gzip libcap2-bin traceroute

    if ! command -v mtr >/dev/null 2>&1; then
      if ! apt-get install -y --no-install-recommends mtr-tiny; then
        apt-get install -y --no-install-recommends mtr
      fi
    fi
  elif command -v dnf >/dev/null 2>&1; then
    retry_cmd 3 dnf makecache -y
    retry_cmd 3 dnf install -y curl wget ca-certificates tar gzip libcap mtr traceroute
  elif command -v yum >/dev/null 2>&1; then
    retry_cmd 3 yum makecache -y
    retry_cmd 3 yum install -y curl wget ca-certificates tar gzip libcap mtr traceroute
  elif command -v apk >/dev/null 2>&1; then
    retry_cmd 3 apk update
    retry_cmd 3 apk add --no-cache curl wget ca-certificates tar gzip libcap mtr traceroute tzdata
  else
    log_err "未识别的包管理器（需 apt-get / dnf / yum / apk）。"
    exit 1
  fi

  for tool in curl wget mtr traceroute; do
    if command -v "${tool}" >/dev/null 2>&1; then
      log_ok "已就绪命令: ${tool} ($(command -v "${tool}"))"
    else
      log_warn "命令 ${tool} 未找到，可能影响部分诊断功能"
    fi
  done

  if command -v setcap >/dev/null 2>&1; then
    local mtr_packet_bin
    mtr_packet_bin="$(command -v mtr-packet || true)"
    if [[ -n "${mtr_packet_bin}" ]]; then
      setcap cap_net_raw+ep "${mtr_packet_bin}" 2>/dev/null || true
      log_ok "已为 ${mtr_packet_bin} 授权 cap_net_raw+ep（支持非 root 运行 MTR / TCP 模式）"
    fi
  fi
}

ensure_user_and_dirs() {
  if ! id "${SYS_USER}" >/dev/null 2>&1; then
    if command -v useradd >/dev/null 2>&1; then
      useradd --system --no-create-home --shell /usr/sbin/nologin "${SYS_USER}" 2>/dev/null || \
        useradd -r -s /sbin/nologin "${SYS_USER}"
    elif command -v adduser >/dev/null 2>&1; then
      adduser -S -D -H -s /sbin/nologin "${SYS_USER}"
    fi
    log_ok "已创建系统用户: ${SYS_USER}"
  fi

  mkdir -p "${CONF_DIR}" "${DATA_DIR}"
  # Ensure unprivileged service user can always traverse /etc/sun-looking-glass regardless of root umask
  chmod 0755 "${CONF_DIR}"
  chown -R "${SYS_USER}:${SYS_USER}" "${WORK_DIR}"
  chmod 0750 "${WORK_DIR}" "${DATA_DIR}"
}

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    retry_cmd 3 curl -fSL --connect-timeout 15 --max-time 120 -o "${dest}" "${url}"
  elif command -v wget >/dev/null 2>&1; then
    retry_cmd 3 wget -q --timeout=20 --tries=3 -O "${dest}" "${url}"
  else
    log_err "缺少 curl 与 wget，无法下载文件"
    return 1
  fi
}

install_binary() {
  local arch="$1"
  TMP_DIR="$(mktemp -d)"

  if [[ -n "${LOCAL_BIN}" ]]; then
    if [[ ! -f "${LOCAL_BIN}" ]]; then
      log_err "指定的本地二进制文件不存在: ${LOCAL_BIN}"
      exit 1
    fi
    log_info "使用本地二进制安装: ${LOCAL_BIN}"
    install -m 0755 "${LOCAL_BIN}" "${BIN_PATH}"
    return
  fi

  if [[ "${FROM_SOURCE}" == "true" ]]; then
    local script_dir repo_root
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    repo_root="$(cd "${script_dir}/.." && pwd)"
    if [[ ! -f "${repo_root}/backend/go.mod" || ! -f "${repo_root}/frontend/package.json" ]]; then
      log_err "--from-source 需要在项目仓库根目录或 deploy 目录中执行"
      exit 1
    fi
    for cmd in node npm go; do
      if ! command -v "${cmd}" >/dev/null 2>&1; then
        log_err "--from-source 需要提前安装 ${cmd}"
        exit 1
      fi
    done
    log_info "正在从源码编译前端与 Go 后端..."
    (cd "${repo_root}/frontend" && npm ci && npm run build)
    (cd "${repo_root}/backend" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${TMP_DIR}/${APP_NAME}" ./cmd/server)
    install -m 0755 "${TMP_DIR}/${APP_NAME}" "${BIN_PATH}"
    return
  fi

  if [[ "${REPO}" == *"YOUR_GITHUB_USER"* ]]; then
    log_err "请先通过 --repo <你的GitHub用户名/sun-looking-glass> 指定仓库，或使用 --from-source / --local 安装。"
    exit 1
  fi

  local archive_name="sun-looking-glass-linux-${arch}.tar.gz"
  local base_url
  if [[ "${VERSION}" == "latest" ]]; then
    base_url="https://github.com/${REPO}/releases/latest/download"
  else
    base_url="https://github.com/${REPO}/releases/download/${VERSION}"
  fi

  local proxy_prefix=""
  if [[ -n "${GH_PROXY}" ]]; then
    proxy_prefix="${GH_PROXY%/}/"
  fi

  local archive_url="${proxy_prefix}${base_url}/${archive_name}"
  local checksum_url="${proxy_prefix}${base_url}/checksums.txt"

  log_info "正在下载发布包: ${archive_url}"
  download_file "${archive_url}" "${TMP_DIR}/${archive_name}"

  if download_file "${checksum_url}" "${TMP_DIR}/checksums.txt" 2>/dev/null; then
    local expected actual
    expected="$(grep " ${archive_name}$" "${TMP_DIR}/checksums.txt" | awk '{print $1}' || true)"
    if [[ -n "${expected}" ]] && command -v sha256sum >/dev/null 2>&1; then
      actual="$(sha256sum "${TMP_DIR}/${archive_name}" | awk '{print $1}')"
      if [[ "${expected}" != "${actual}" ]]; then
        log_err "SHA256 校验失败! expected=${expected}, actual=${actual}"
        exit 1
      fi
      log_ok "SHA256 完整性校验通过"
    fi
  else
    log_warn "未获取到 checksums.txt，跳过 SHA256 校验"
  fi

  tar -xzf "${TMP_DIR}/${archive_name}" -C "${TMP_DIR}"
  if [[ ! -f "${TMP_DIR}/${APP_NAME}" ]]; then
    log_err "压缩包中未找到 ${APP_NAME} 可执行文件"
    exit 1
  fi

  install -m 0755 "${TMP_DIR}/${APP_NAME}" "${BIN_PATH}"
  log_ok "已安装二进制至 ${BIN_PATH}"
}

generate_secret() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 16
  else
    head -c 16 /dev/urandom | od -An -tx1 | tr -d ' \n'
  fi
}

write_config() {
  if [[ -f "${CONF_FILE}" && "${RECONFIGURE}" != "true" ]]; then
    chmod 0640 "${CONF_FILE}"
    chown root:"${SYS_USER}" "${CONF_FILE}"
    log_warn "保留已有配置文件: ${CONF_FILE}（如需重新生成配置，可附加 --reconfigure 参数）"
    return
  fi

  if [[ -f "${CONF_FILE}" && "${RECONFIGURE}" == "true" ]]; then
    cp "${CONF_FILE}" "${CONF_FILE}.bak.$(date +%s)"
    log_info "已备份原配置文件"
  fi

  local secret
  secret="$(generate_secret)"
  cat > "${CONF_FILE}" <<EOF
server:
  listen: "${LISTEN_HOST}:${PORT}"
  trusted_proxies:
    - "127.0.0.1"
    - "::1"
  data_dir: "${DATA_DIR}"

node:
  name: "${NODE_NAME}"
  location: "${NODE_LOCATION}"
  provider: "${NODE_PROVIDER}"
  ipv4_endpoint: ""
  ipv6_endpoint: ""
  h3_endpoint: ""

security:
  enable_speedtest: true
  enable_static_files: false
  daily_traffic_gb: 50
  monthly_traffic_gb: 300
  per_ip_hourly_gb: 2
  max_concurrent_per_ip: 8
  max_global_concurrent: 24
  ip_requests_per_minute: 60
  max_download_mb_per_req: 64
  max_upload_mb_per_req: 32
  max_egress_mbps: 0
  endurance_seconds: 10
  require_session_ticket: true
  mtr_per_hour: 10
  allow_custom_target: true
  enable_geoip: true
  private_token_only: false
  admin_secret: "${secret}"
  turnstile_site_key: ""
  turnstile_secret_key: ""
  turnstile_hostnames: []
EOF
  chmod 0640 "${CONF_FILE}"
  chown root:"${SYS_USER}" "${CONF_FILE}"
  log_ok "已写入配置文件: ${CONF_FILE}（监听 ${LISTEN_HOST}:${PORT}）"
}

setup_systemd() {
  if ! command -v systemctl >/dev/null 2>&1 || [[ ! -d /run/systemd/system ]]; then
    log_warn "当前环境未运行 systemd，跳过服务注册。可手动启动:"
    echo "  ${BIN_PATH} -config ${CONF_FILE}"
    return
  fi

  cat > "/etc/systemd/system/${SERVICE_NAME}.service" <<EOF
[Unit]
Description=Sun Looking Glass Network Telemetry Service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SYS_USER}
Group=${SYS_USER}
WorkingDirectory=${WORK_DIR}
ExecStart=${BIN_PATH} -config ${CONF_FILE}
Restart=always
RestartSec=3
LimitNOFILE=65536
AmbientCapabilities=CAP_NET_RAW
CapabilityBoundingSet=CAP_NET_RAW CAP_NET_BIND_SERVICE
StandardOutput=journal
StandardError=journal
SyslogIdentifier=${SERVICE_NAME}

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload
  systemctl enable "${SERVICE_NAME}" >/dev/null
  systemctl restart "${SERVICE_NAME}"
  log_ok "Systemd 服务已启动并设置开机自启: ${SERVICE_NAME}"
}

verify_health() {
  if ! command -v systemctl >/dev/null 2>&1 || [[ ! -d /run/systemd/system ]]; then
    return
  fi

  local check_url="http://127.0.0.1:${PORT}/api/info"
  local i=1
  while [[ "${i}" -le 10 ]]; do
    if curl -sf "${check_url}" 2>/dev/null | grep -q '"ok":true'; then
      log_ok "健康检查通过: ${check_url}"
      return
    fi
    sleep 1
    i=$((i + 1))
  done

  log_err "健康检查未通过（服务可能启动异常），以下为最近日志:"
  journalctl -u "${SERVICE_NAME}" -n 20 --no-pager >&2 || true
}

detect_public_ip() {
  local ip=""
  ip="$(curl -fsS --max-time 3 https://api.ipify.org 2>/dev/null || curl -fsS --max-time 3 https://ifconfig.me 2>/dev/null || true)"
  if [[ -z "${ip}" ]] && command -v hostname >/dev/null 2>&1; then
    ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  fi
  echo "${ip:-你的VPS_IP}"
}

do_uninstall() {
  if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
    systemctl stop "${SERVICE_NAME}" 2>/dev/null || true
    systemctl disable "${SERVICE_NAME}" 2>/dev/null || true
    rm -f "/etc/systemd/system/${SERVICE_NAME}.service"
    systemctl daemon-reload || true
  fi
  rm -f "${BIN_PATH}"
  log_ok "已卸载 ${APP_NAME} 服务与程序文件。"
  log_info "配置 (${CONF_DIR}) 与数据 (${DATA_DIR}) 已保留，如需彻底清除请手动删除。"
}

print_summary() {
  local pub_ip
  pub_ip="$(detect_public_ip)"
  echo ""
  echo "=========================================================="
  echo -e "  ${C_GREEN}Sun Looking Glass 部署完成！${C_RESET}"
  echo "=========================================================="
  echo "  程序路径 : ${BIN_PATH}"
  echo "  配置文件 : ${CONF_FILE}"
  echo "  数据目录 : ${DATA_DIR}"
  echo "  监听地址 : ${LISTEN_HOST}:${PORT}"
  if [[ "${LISTEN_HOST}" == "0.0.0.0" || "${LISTEN_HOST}" == "::" ]]; then
    echo -e "  访问地址 : ${C_GREEN}http://${pub_ip}:${PORT}${C_RESET}"
  else
    echo "  访问方式 : 仅监听本地 ${LISTEN_HOST}:${PORT}（请通过 Nginx 反向代理访问）"
  fi
  echo ""
  echo "  如何修改端口或访问方式（直接编辑配置文件即可）："
  echo "    1. 编辑配置 : nano ${CONF_FILE}"
  echo "       修改 server.listen 字段："
  echo "         - 允许公网直接访问 : \"0.0.0.0:新端口\""
  echo "         - 仅本地反代访问   : \"127.0.0.1:新端口\""
  echo "    2. 重启生效 : systemctl restart ${SERVICE_NAME}"
  echo ""
  echo "  常用运维命令:"
  echo "    查看状态 : systemctl status ${SERVICE_NAME}"
  echo "    查看日志 : journalctl -u ${SERVICE_NAME} -f"
  echo "    重启服务 : systemctl restart ${SERVICE_NAME}"
  echo "=========================================================="
}

main() {
  parse_args "$@"
  require_root
  detect_os

  if [[ "${UNINSTALL}" == "true" ]]; then
    do_uninstall
    exit 0
  fi

  local arch
  arch="$(detect_arch)"
  install_system_deps
  ensure_user_and_dirs
  prompt_network_settings
  install_binary "${arch}"
  write_config
  setup_systemd
  verify_health
  print_summary
}

main "$@"
