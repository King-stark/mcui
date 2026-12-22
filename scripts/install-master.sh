#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

REPO=https://github.com/hurried9326/mcui
BASE=/opt/mcui
CONFIG=/etc/mcui
DATA=/var/lib/mcui
ACME=/var/lib/mcui-acme
CADDY_DIR=/etc/caddy
CADDYFILE=/etc/caddy/Caddyfile
CADDY_CONF_DIR=/etc/caddy/conf.d
CADDY_SITE=/etc/caddy/conf.d/mcui.caddy
CADDY_DOMAIN_FILE=$CONFIG/caddy-domain

if [[ -t 1 ]]; then
  RED=$'\033[0;31m'
  GREEN=$'\033[0;32m'
  YELLOW=$'\033[0;33m'
  BLUE=$'\033[0;34m'
  CYAN=$'\033[0;36m'
  BOLD=$'\033[1m'
  DIM=$'\033[2m'
  PLAIN=$'\033[0m'
else
  RED='' GREEN='' YELLOW='' BLUE='' CYAN='' BOLD='' DIM='' PLAIN=''
fi

info() { printf '%b[信息]%b %s\n' "$CYAN" "$PLAIN" "$*"; }
ok()   { printf '%b[成功]%b %s\n' "$GREEN" "$PLAIN" "$*"; }
warn() { printf '%b[警告]%b %s\n' "$YELLOW" "$PLAIN" "$*" >&2; }
fail() { printf '%b[错误]%b %s\n' "$RED" "$PLAIN" "$*" >&2; exit 1; }
step() { printf '\n%b==> [%s]%b %b%s%b\n' "$BLUE" "$1" "$PLAIN" "$BOLD" "$2" "$PLAIN"; }
hr()   { printf '%b──────────────────────────────────────────────────%b\n' "$DIM" "$PLAIN"; }

ask() {
  local answer
  printf '%b?%b %s' "$CYAN" "$PLAIN" "$1" >/dev/tty
  read -r answer </dev/tty
  REPLY=${answer:-$2}
}

secret() {
  printf '%b?%b %s' "$CYAN" "$PLAIN" "$1" >/dev/tty
  read -r -s REPLY </dev/tty
  printf '\n' >/dev/tty
}

require_root() { [[ $(id -u) == 0 ]] || fail '请以 root 权限运行此脚本'; }

normalize_port() {
  local p=$1
  [[ $p =~ ^[0-9]+$ ]] || return 1
  p=${p#"${p%%[!0]*}"}
  [[ -n $p && ${#p} -le 5 ]] || return 1
  (( 10#$p >= 1 && 10#$p <= 65535 )) || return 1
  printf '%s\n' "$p"
}

port_in_use() {
  local port=$1
  if command -v ss >/dev/null 2>&1; then
    ss -H -ltn "sport = :$port" 2>/dev/null | grep -q .
    return
  fi
  if command -v netstat >/dev/null 2>&1; then
    netstat -lnt 2>/dev/null | awk -v p=":$port$" '$4 ~ p {found=1} END {exit !found}'
    return
  fi
  return 1
}

port_owned_by_caddy() {
  local port=$1 out
  if command -v ss >/dev/null 2>&1; then
    out=$(ss -H -ltnp "sport = :$port" 2>/dev/null) || return 1
    [[ -n $out ]] || return 1
    grep -q '"caddy"' <<<"$out" && ! grep -vq '"caddy"' <<<"$out"
    return
  fi
  if command -v netstat >/dev/null 2>&1; then
    out=$(netstat -lntp 2>/dev/null | awk -v p=":$port$" '$4 ~ p') || return 1
    [[ -n $out ]] || return 1
    grep -q '/caddy' <<<"$out" && ! grep -vq '/caddy' <<<"$out"
    return
  fi
  return 1
}

validate_domain() {
  local host=$1
  [[ -n $host && ${#host} -le 253 && $host =~ ^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$ ]]
}

validate_ip() {
  local ip=$1
  if [[ $ip =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]]; then
    local IFS='.' o
    local -a octets=()
    read -r -a octets <<< "$ip"
    for o in "${octets[@]}"; do
      [[ $o == 0 || $o != 0* ]] || return 1
      (( 10#$o >= 0 && 10#$o <= 255 )) || return 1
    done
    return 0
  fi
  if [[ $ip == *:* && $ip =~ ^[0-9A-Fa-f:]+$ ]]; then
    [[ $ip != *:::* ]] || return 1
    local dbl=${ip//::/}
    (( ${#ip} - ${#dbl} <= 2 )) || return 1
    [[ $ip != :[^:]* && $ip != *[^:]: ]] || return 1
    return 0
  fi
  return 1
}

check_caddy_ports() {
  local port
  for port in 80 443; do
    if port_in_use "$port" && ! port_owned_by_caddy "$port"; then
      fail "端口 $port 已被其他程序占用，Caddy 自动反向代理需要占用 80 和 443 端口"
    fi
  done
}

caddy_domain_exists() {
  local host=$1 adapted
  [[ -f $CADDYFILE ]] || return 1

  if command -v caddy >/dev/null 2>&1; then
    if adapted=$(caddy adapt --config "$CADDYFILE" --adapter caddyfile 2>/dev/null); then
      if jq -e --arg host "$host" '[.. | objects | .host? // empty | .[]?] | index($host) != null' <<<"$adapted" >/dev/null 2>&1; then
        return 0
      fi
      return 1
    fi
  fi

  local file files=("$CADDYFILE")
  shopt -s nullglob
  for file in "$CADDY_CONF_DIR"/*.caddy; do
    files+=("$file")
  done
  shopt -u nullglob

  awk -v target="$host" '
    {
      sub(/#.*$/, "")
      if ($0 ~ /\{/) {
        sub(/\{.*/, "")
        n = split($0, parts, /[[:space:],]+/)
        for (i = 1; i <= n; i++) {
          h = parts[i]
          sub(/^https?:\/\//, "", h)
          sub(/:(80|443)$/, "", h)
          if (h == target) {
            found = 1
            exit 0
          }
        }
      }
    }
    END { exit !found }
  ' "${files[@]}"
}

ensure_caddy_service() {
  if systemctl list-unit-files caddy.service 2>/dev/null | grep -q '^caddy\.service'; then
    return 0
  fi
  if [[ -f /etc/systemd/system/caddy.service || -f /lib/systemd/system/caddy.service || -f /usr/lib/systemd/system/caddy.service ]]; then
    systemctl daemon-reload
    return 0
  fi

  local caddy_bin
  caddy_bin=$(command -v caddy) || fail '未找到 caddy 可执行文件'
  getent group caddy >/dev/null 2>&1 || groupadd --system caddy
  id caddy >/dev/null 2>&1 || useradd --system --gid caddy --create-home --home-dir /var/lib/caddy --shell /usr/sbin/nologin --comment 'Caddy web server' caddy

  cat > /etc/systemd/system/caddy.service <<EOF
[Unit]
Description=Caddy
Documentation=https://caddyserver.com/docs/
After=network.target network-online.target
Requires=network-online.target

[Service]
Type=notify
User=caddy
Group=caddy
ExecStart=$caddy_bin run --environ --config $CADDYFILE
ExecReload=$caddy_bin reload --config $CADDYFILE --force
TimeoutStopSec=5s
LimitNOFILE=1048576
PrivateTmp=true
ProtectSystem=full
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE

[Install]
WantedBy=multi-user.target
EOF
  chmod 644 /etc/systemd/system/caddy.service
  systemctl daemon-reload
  ok '已创建 caddy.service 系统服务单元'
}

install_caddy() {
  if command -v caddy >/dev/null 2>&1; then
    local caddy_ver
    caddy_ver=$(caddy version 2>/dev/null | awk 'NR==1 {print $1}') || caddy_ver=''
    ok "检测到本地已安装 Caddy${caddy_ver:+ ($caddy_ver)}，将复用现有实例"
    ensure_caddy_service
    return
  fi

  info '正在安装 Caddy...'
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq debian-keyring debian-archive-keyring apt-transport-https gnupg >/dev/null 2>&1 || true
    install -d -m 755 /usr/share/keyrings /etc/apt/sources.list.d
    if curl -1fsSL 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor --yes -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg \
      && curl -1fsSL 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' -o /etc/apt/sources.list.d/caddy-stable.list; then
      chmod 644 /usr/share/keyrings/caddy-stable-archive-keyring.gpg /etc/apt/sources.list.d/caddy-stable.list
      apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq caddy
    else
      warn '配置 Caddy 官方 apt 源失败，尝试使用系统软件源安装...'
      rm -f /usr/share/keyrings/caddy-stable-archive-keyring.gpg /etc/apt/sources.list.d/caddy-stable.list
      apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq caddy
    fi
  elif command -v dnf >/dev/null 2>&1; then
    if dnf install -y -q 'dnf-command(copr)' >/dev/null 2>&1 && dnf copr enable -y @caddy/caddy >/dev/null 2>&1; then
      dnf install -y -q caddy
    else
      dnf install -y -q caddy
    fi
  elif command -v yum >/dev/null 2>&1; then
    if yum install -y -q yum-plugin-copr >/dev/null 2>&1 && yum copr enable -y @caddy/caddy >/dev/null 2>&1; then
      yum install -y -q caddy
    else
      yum install -y -q caddy
    fi
  elif command -v pacman >/dev/null 2>&1; then
    pacman -Sy --noconfirm caddy
  else
    fail '当前包管理器暂不支持自动安装 Caddy，请先手动安装 Caddy 后重试'
  fi

  command -v caddy >/dev/null 2>&1 || fail 'Caddy 安装失败，请手动安装后重试'
  ensure_caddy_service
  ok 'Caddy 安装完成'
}

render_caddy_site() {
  printf '%s {\n\treverse_proxy 127.0.0.1:%s\n}\n' "$1" "$2"
}

write_caddy_site() {
  render_caddy_site "$1" "$2" > "$3"
  chmod 644 "$3"
}

remove_caddy_proxy() {
  [[ -f $CADDY_DOMAIN_FILE && -f $CADDY_SITE ]] || return 0
  local host port backup
  host=$(cat "$CADDY_DOMAIN_FILE")
  port=$(sed -nE 's/^MCUI_ADDR=127\.0\.0\.1:([0-9]+)$/\1/p' "$CONFIG/master.env" 2>/dev/null || true)
  if [[ -z $host || -z $port || -L $CADDY_SITE ]] || ! render_caddy_site "$host" "$port" | cmp -s - "$CADDY_SITE"; then
    warn "站点内容与安装记录不一致，已保留 $CADDY_SITE，请手动检查并重载 Caddy"
    return 0
  fi

  # Keep the original outside conf.d so wildcard imports cannot load it.
  backup=$(mktemp "$CADDY_DIR/.mcui-site.XXXXXX")
  mv "$CADDY_SITE" "$backup"
  if ! caddy validate --config "$CADDYFILE" --adapter caddyfile ||
     { systemctl is-active --quiet caddy && ! systemctl reload caddy; }; then
    mv "$backup" "$CADDY_SITE"
    fail '移除 MCUI 站点后 Caddy 校验或重载失败，已恢复站点并取消卸载'
  fi
  rm -f "$backup"
  ok '已移除 MCUI 自动创建的 Caddy 站点'
}

setup_caddy_proxy() {
  local host=$1 port=$2
  check_caddy_ports
  [[ ! -e $CADDY_SITE ]] || fail "检测到已存在 $CADDY_SITE，请先备份并清理后再运行安装"

  install_caddy

  if caddy_domain_exists "$host"; then
    fail "现有 Caddy 配置中已存在域名 $host，请先处理冲突站点或更换域名"
  fi

  local created_caddyfile=0 caddyfile_backup='' validate_out=''
  install -d -m 755 "$CADDY_DIR" "$CADDY_CONF_DIR"

  if [[ -f $CADDYFILE ]]; then
    caddyfile_backup=$(mktemp)
    cp -p "$CADDYFILE" "$caddyfile_backup"
    if ! grep -Eq "^[[:space:]]*import[[:space:]]+[\"']?(${CADDY_CONF_DIR}/|/etc/caddy/conf\\.d/|conf\\.d/)\\*(\\.caddy)?[\"']?([[:space:]]|#|\$)" "$CADDYFILE"; then
      printf '\nimport %s/*.caddy\n' "$CADDY_CONF_DIR" >> "$CADDYFILE"
    fi
  else
    created_caddyfile=1
    printf 'import %s/*.caddy\n' "$CADDY_CONF_DIR" > "$CADDYFILE"
    chmod 644 "$CADDYFILE"
  fi

  write_caddy_site "$host" "$port" "$CADDY_SITE"

  rollback_caddy() {
    rm -f "$CADDY_SITE"
    if ((created_caddyfile == 1)); then
      rm -f "$CADDYFILE"
    elif [[ -n $caddyfile_backup && -f $caddyfile_backup ]]; then
      cp -p "$caddyfile_backup" "$CADDYFILE"
    fi
    rm -f "${caddyfile_backup:-}"
  }

  if ! validate_out=$(caddy validate --config "$CADDYFILE" --adapter caddyfile 2>&1); then
    printf '%s\n' "$validate_out" >&2
    rollback_caddy
    fail 'Caddy 配置校验失败，已自动回滚修改'
  fi

  if systemctl is-active --quiet caddy; then
    if ! systemctl reload caddy >/dev/null 2>&1 && ! systemctl restart caddy >/dev/null 2>&1; then
      journalctl -u caddy -n 30 --no-pager >&2 || true
      rollback_caddy
      systemctl reload caddy >/dev/null 2>&1 || true
      fail '重载 Caddy 服务失败，已自动回滚修改'
    fi
  else
    if ! systemctl enable --now caddy >/dev/null 2>&1; then
      journalctl -u caddy -n 30 --no-pager >&2 || true
      rollback_caddy
      fail '启动 Caddy 服务失败，已自动回滚修改'
    fi
  fi

  rm -f "${caddyfile_backup:-}"
  printf '%s\n' "$host" > "$CADDY_DOMAIN_FILE"
  chmod 644 "$CADDY_DOMAIN_FILE"
  ok "Caddy 反向代理配置完成 ($host -> 127.0.0.1:$port)"
}

wait_caddy_https() {
  local host=$1 i
  info "正在等待 Caddy 为 $host 签发 HTTPS 证书..."
  for ((i=0; i<15; i++)); do
    if curl --noproxy '*' -fsS --max-time 3 "https://$host/" -o /dev/null 2>/dev/null; then
      ok "Caddy HTTPS 已就绪 (https://$host)"
      return 0
    fi
    sleep 2
  done
  warn "在 30 秒内未探测到 https://$host/ 就绪（可能是 DNS 尚未生效或证书仍在签发），将继续尝试后续步骤"
  return 0
}

detect_public_ip() {
  local family=$1 ip='' endpoint
  if [[ $family == 4 ]]; then
    for endpoint in https://api4.ipify.org https://ipv4.icanhazip.com https://ifconfig.me/ip; do
      ip=$(curl -4 -fsS --max-time 4 "$endpoint" 2>/dev/null | tr -d '[:space:]') || ip=''
      [[ $ip =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] && { printf '%s\n' "$ip"; return 0; }
    done
  else
    for endpoint in https://api6.ipify.org https://ipv6.icanhazip.com https://ifconfig.me/ip; do
      ip=$(curl -6 -fsS --max-time 4 "$endpoint" 2>/dev/null | tr -d '[:space:]') || ip=''
      [[ $ip == *:* && $ip =~ ^[0-9A-Fa-f:]+$ ]] && { printf '%s\n' "$ip"; return 0; }
    done
  fi
  return 1
}

acme_listen_flags() {
  local mode=$1 targets=$2 has_v4=0 has_v6=0 item
  if [[ $mode == ip ]]; then
    for item in $targets; do
      if [[ $item == *:* ]]; then
        has_v6=1
      else
        has_v4=1
      fi
    done
    if ((has_v4 == 1 && has_v6 == 1)); then
      printf '%s\n' '--listen-v4 --listen-v6'
      return
    elif ((has_v6 == 1)); then
      printf '%s\n' '--listen-v6'
      return
    else
      printf '%s\n' '--listen-v4'
      return
    fi
  fi
  if ip -4 addr show scope global 2>/dev/null | grep -q 'inet '; then
    printf '\n'
  else
    printf '%s\n' '--listen-v6'
  fi
}

detect_arch() {
  case $(uname -m) in
    x86_64|amd64) printf 'amd64\n' ;;
    aarch64|arm64) printf 'arm64\n' ;;
    *) fail "不支持的 CPU 架构：$(uname -m)" ;;
  esac
}

latest_version() {
  local ver
  ver=$(curl -fsSL "$REPO/releases/latest" -o /dev/null -w '%{url_effective}' | sed 's@.*/@@') || fail '获取最新版本失败，请检查网络连接'
  [[ $ver =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || fail "无法解析最新版本号（得到：$ver），请检查仓库 Release 或手动指定版本"
  printf '%s\n' "$ver"
}

dependencies() {
  local missing=() cmd
  for cmd in curl jq openssl sha256sum socat tar; do
    command -v "$cmd" >/dev/null 2>&1 || missing+=("$cmd")
  done
  if ((${#missing[@]} == 0)); then
    ok '所需系统依赖均已就绪'
    return
  fi
  info "正在安装缺少的依赖：${missing[*]}"
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl jq openssl ca-certificates coreutils socat tar
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y -q curl jq openssl ca-certificates coreutils socat tar
  elif command -v yum >/dev/null 2>&1; then
    yum install -y -q curl jq openssl ca-certificates coreutils socat tar
  elif command -v pacman >/dev/null 2>&1; then
    pacman -Sy --noconfirm curl jq openssl ca-certificates coreutils socat tar
  else
    fail "请先手动安装缺少的依赖：${missing[*]}"
  fi
  ok '系统依赖安装完成'
}

download_release() {
  local version=$1 arch=$2 dir=$3 name
  [[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][a-zA-Z0-9.-]+)?$ ]] || fail "无效的版本号：$version"
  info "正在下载 $version 校验清单..."
  curl -fsSL "$REPO/releases/download/$version/SHA256SUMS" -o "$dir/SHA256SUMS" || fail "下载 SHA256SUMS 失败，请确认版本 $version 存在"
  for name in "mcui-master-linux-$arch" mcui-agent-linux-amd64 mcui-agent-linux-arm64; do
    info "正在下载 $name..."
    curl -fsSL "$REPO/releases/download/$version/$name" -o "$dir/$name" || fail "下载 $name 失败"
    (cd "$dir" && awk -v name="$name" '$2 == name || $2 == "*" name { print }' SHA256SUMS | grep -q .) || fail "缺少 $name 的校验值"
    (cd "$dir" && awk -v name="$name" '$2 == name || $2 == "*" name { print }' SHA256SUMS | sha256sum -c --status -) || fail "$name 校验失败"
    ok "校验通过：$name"
  done
}

write_service() {
  cat > /etc/systemd/system/mcui-master.service <<EOF
[Unit]
Description=MCUI Master
After=network-online.target
Wants=network-online.target

[Service]
User=mcui
Group=mcui
WorkingDirectory=$BASE
EnvironmentFile=$CONFIG/master.env
ExecStart=$BASE/mcui-master -addr \${MCUI_ADDR} -db $DATA/mcui.db -bin-dir $BASE/bin \$MCUI_TLS_ARGS
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF
  chmod 644 /etc/systemd/system/mcui-master.service
  systemctl daemon-reload
}

check_service() {
  local i port scheme curl_error=''
  port=$(sed -nE 's/^MCUI_ADDR=.*:([0-9]+)$/\1/p' "$CONFIG/master.env")
  scheme=http
  grep -q '^MCUI_TLS_ARGS="-tls-cert ' "$CONFIG/master.env" && scheme=https
  for ((i=0; i<30; i++)); do
    if systemctl is-active --quiet mcui-master && curl_error=$(curl --noproxy '*' -kfsS --max-time 2 "$scheme://127.0.0.1:$port/install-agent.sh" -o /dev/null 2>&1); then
      return 0
    fi
    sleep 1
  done
  [[ -z $curl_error ]] || printf '最近一次健康检查失败：%s\n' "$curl_error" >&2
  journalctl -u mcui-master -n 30 --no-pager >&2
  return 1
}

issue_cert() {
  local mode=$1 hosts_str=$2 validation=$3 listen_flags primary_host item
  local -a hosts_arr=()
  read -r -a hosts_arr <<< "$hosts_str"
  ((${#hosts_arr[@]} > 0)) || fail '证书域名或 IP 不能为空'
  primary_host=${hosts_arr[0]}

  if [[ $validation == http ]] && port_in_use 80; then
    fail '80 端口已被占用，无法使用 HTTP-01 验证，请释放 80 端口或改用 Cloudflare DNS-01'
  fi

  local acme_sh_version="3.1.7"
  local acme_sh_tarball_sha256="1b674f31aab8844e0ed770d4a5907a777d259f58b476c5f9334cc846832081e7"

  if [[ ! -x $ACME/acme.sh ]]; then
    local acme_tar acme_dir acme_log actual_sha
    acme_tar=$(mktemp)
    acme_dir=$(mktemp -d)
    acme_log=$(mktemp)
    info "正在下载并校验 acme.sh v${acme_sh_version} 证书客户端..."
    if ! curl -fsSL "https://github.com/acmesh-official/acme.sh/archive/refs/tags/${acme_sh_version}.tar.gz" -o "$acme_tar"; then
      rm -rf "$acme_tar" "$acme_dir" "$acme_log"
      fail '下载 acme.sh 失败，请检查网络连接'
    fi
    actual_sha=$(sha256sum "$acme_tar" | awk '{print $1}')
    if [[ "$actual_sha" != "$acme_sh_tarball_sha256" ]]; then
      rm -rf "$acme_tar" "$acme_dir" "$acme_log"
      fail "acme.sh 校验和不匹配 (got ${actual_sha}, want ${acme_sh_tarball_sha256})"
    fi
    if ! tar -xzf "$acme_tar" -C "$acme_dir" || \
       ! (cd "${acme_dir}/acme.sh-${acme_sh_version}" && sh ./acme.sh --install --home "$ACME" --nocron --no-profile >"$acme_log" 2>&1) || \
       [[ ! -x $ACME/acme.sh ]]; then
      cat "$acme_log" >&2
      rm -rf "$acme_tar" "$acme_dir" "$acme_log"
      fail 'acme.sh 安装失败'
    fi
    rm -rf "$acme_tar" "$acme_dir" "$acme_log"
    ok "acme.sh v${acme_sh_version} 安装完成"
  fi

  local args=(--issue --force --server letsencrypt --home "$ACME")
  for item in "${hosts_arr[@]}"; do
    args+=(-d "$item")
  done
  if [[ $validation == dns ]]; then
    secret '请输入 Cloudflare API Token: '
    [[ -n $REPLY ]] || fail 'Cloudflare API Token 不能为空'
    export CF_Token=$REPLY
    args+=(--dns dns_cf)
  else
    args+=(--standalone --httpport 80)
    listen_flags=$(acme_listen_flags "$mode" "$hosts_str")
    if [[ -n $listen_flags ]]; then
      local -a lf_arr=()
      read -r -a lf_arr <<< "$listen_flags"
      args+=("${lf_arr[@]}")
    fi
  fi
  [[ $mode != ip ]] || args+=(--certificate-profile shortlived --days 6)

  info "正在向 Let's Encrypt 申请证书（${hosts_arr[*]}）..."
  "$ACME/acme.sh" "${args[@]}" || fail '证书申请失败，请检查域名解析、80 端口（含双栈 IPv4/IPv6）连通性或验证凭据后重试'

  mkdir -p "$CONFIG/tls"
  chmod 755 "$CONFIG/tls"
  touch "$CONFIG/tls/fullchain.pem" "$CONFIG/tls/privkey.pem"
  chown mcui:mcui "$CONFIG/tls/privkey.pem"
  chmod 600 "$CONFIG/tls/privkey.pem"
  chmod 644 "$CONFIG/tls/fullchain.pem"

  "$ACME/acme.sh" --install-cert --home "$ACME" -d "$primary_host" \
    --fullchain-file "$CONFIG/tls/fullchain.pem" \
    --key-file "$CONFIG/tls/privkey.pem" \
    --reloadcmd 'if systemctl is-active --quiet mcui-master.service; then systemctl restart mcui-master.service; fi' \
    >/dev/null

  printf '%s\n' "${hosts_arr[*]}" > "$CONFIG/acme-domain"
  cat > /etc/systemd/system/mcui-acme-renew.service <<EOF
[Unit]
Description=Renew MCUI panel certificate

[Service]
Type=oneshot
ExecStart=$ACME/acme.sh --cron --home $ACME
EOF
  cat > /etc/systemd/system/mcui-acme-renew.timer <<'EOF'
[Unit]
Description=Check MCUI panel certificate renewal

[Timer]
OnBootSec=10min
OnUnitActiveSec=12h
Persistent=true

[Install]
WantedBy=timers.target
EOF
  chmod 644 /etc/systemd/system/mcui-acme-renew.service /etc/systemd/system/mcui-acme-renew.timer
  systemctl daemon-reload
  systemctl enable --now mcui-acme-renew.timer >/dev/null 2>&1
  ok "证书签发并部署完成（已启用每 12 小时自动续期定时器）"
}

install_agent() (
  local url=$1 user=$2 pass=$3 login token response node enroll i online auth_cfg
  if [[ -e /etc/mcui-agent/agent.json ]]; then
    warn '检测到现有本机 Agent，已保留其配置'
    return
  fi
  info '正在注册并安装本机 Agent...'
  login=$(jq -n --arg username "$user" --arg password "$pass" '{username:$username,password:$password}')
  token=$(printf '%s' "$login" | curl --noproxy '*' -fsS -H 'Content-Type: application/json' -d @- "$url/api/auth/login" | jq -er '.obj.token') || {
    warn '本机 Agent 登录主控失败，请稍后在面板手动添加节点'
    return
  }
  auth_cfg=$(mktemp)
  chmod 600 "$auth_cfg"
  trap 'rm -f "$auth_cfg"' EXIT
  printf 'header = "Authorization: Bearer %s"\n' "$token" > "$auth_cfg"
  response=$(curl --noproxy '*' -fsS --config "$auth_cfg" -H 'Content-Type: application/json' -d '{"name":"本机"}' "$url/api/nodes") || {
    warn '创建本机节点失败，请稍后在面板手动添加节点'
    return
  }
  node=$(jq -er '.obj.node.id' <<<"$response")
  enroll=$(jq -er '.obj.enrollToken' <<<"$response")
  if ! curl --noproxy '*' -fsS "$url/install-agent.sh" -o "$CONFIG/install-agent.sh" || ! MCUI_ENROLL_TOKEN="$enroll" sh "$CONFIG/install-agent.sh" install; then
    rm -f "$CONFIG/install-agent.sh"
    warn "本机 Agent 安装失败，请在面板检查节点 $node 并使用节点操作命令重试"
    return
  fi
  rm -f "$CONFIG/install-agent.sh"
  for ((i=0; i<30; i++)); do
    online=$(curl --noproxy '*' -fsS --config "$auth_cfg" "$url/api/nodes/$node" | jq -r '.obj.online') || online=false
    if [[ $online == true ]]; then
      ok '本机 Agent 已成功上线'
      return
    fi
    sleep 1
  done
  warn '本机 Agent 已安装但尚未上线，请查看：journalctl -u mcui-agent'
)

print_install_banner() {
  printf '%b' "$CYAN"
  cat <<'EOF'
╔════════════════════════════════════════════════╗
║             MCUI 主控一键安装向导              ║
╚════════════════════════════════════════════════╝
EOF
  printf '%b' "$PLAIN"
}

print_install_summary() {
  local url=$1 user=$2 pass=$3 cert_desc=$4 version=$5
  printf '\n%b╔══════════════════════════════════════════════════╗%b\n' "$GREEN" "$PLAIN"
  printf '%b║%b  %bMCUI 主控安装完成并已启动%b                       %b║%b\n' "$GREEN" "$PLAIN" "$BOLD" "$PLAIN" "$GREEN" "$PLAIN"
  printf '%b╚══════════════════════════════════════════════════╝%b\n' "$GREEN" "$PLAIN"
  printf '  %b版本：%b %s\n' "$BOLD" "$PLAIN" "$version"
  printf '  %b地址：%b %b%s%b\n' "$BOLD" "$PLAIN" "$CYAN" "$url" "$PLAIN"
  printf '  %b用户：%b %b%s%b\n' "$BOLD" "$PLAIN" "$YELLOW" "$user" "$PLAIN"
  printf '  %b密码：%b %b%s%b\n' "$BOLD" "$PLAIN" "$YELLOW" "$pass" "$PLAIN"
  printf '  %b证书：%b %s\n' "$BOLD" "$PLAIN" "$cert_desc"
  hr
  printf '  %b常用命令：%b\n' "$BOLD" "$PLAIN"
  printf '    %bmcui%b          打开交互管理菜单\n' "$GREEN" "$PLAIN"
  printf '    %bmcui status%b   查看主控运行状态\n' "$GREEN" "$PLAIN"
  printf '    %bmcui log%b      查看主控实时日志\n' "$GREEN" "$PLAIN"
  printf '    %bmcui upgrade%b  一键升级到最新版本\n' "$GREEN" "$PLAIN"
  hr
}

install_master() {
  require_root
  [[ -d /run/systemd/system ]] || fail '当前系统不支持 systemd'
  [[ ! -e $CONFIG/master.env ]] || fail '检测到已有安装，请运行 mcui 打开管理菜单进行升级或维护'
  [[ ! -e $DATA/mcui.db ]] || fail '检测到已有数据库文件，请先备份并处理现有安装'

  print_install_banner

  local arch version port raw_port mode host validation cert key user pass tls_args addr url dir install_local cert_desc
  arch=$(detect_arch)

  printf '\n%b请配置主控安装参数：%b\n' "$BOLD" "$PLAIN"
  hr

  ask '面板端口 [默认 2053]: ' 2053
  raw_port=$REPLY
  port=$(normalize_port "$raw_port") || fail "无效的端口：$raw_port（范围 1-65535）"
  port_in_use "$port" && fail "端口 $port 已被占用，请更换其他端口"

  printf '\n%b证书方式：%b\n' "$BOLD" "$PLAIN"
  printf '  %b1.%b 域名自动签发 %b(Let'\''s Encrypt)%b\n' "$GREEN" "$PLAIN" "$DIM" "$PLAIN"
  printf '  %b2.%b 公网 IP 自动签发 %b(支持 IPv4 / IPv6 双栈短期证书)%b\n' "$GREEN" "$PLAIN" "$DIM" "$PLAIN"
  printf '  %b3.%b 使用已有证书文件\n' "$GREEN" "$PLAIN"
  printf '  %b4.%b 反向代理模式 %b(仅监听 127.0.0.1)%b\n' "$GREEN" "$PLAIN" "$DIM" "$PLAIN"
  printf '  %b5.%b 自动 Caddy 反向代理 %b(复用或新装 Caddy 并自动管理证书)%b\n' "$GREEN" "$PLAIN" "$DIM" "$PLAIN"
  ask '请选择证书方式 [默认 1]: ' 1
  mode=$REPLY

  tls_args=''
  addr=":$port"
  validation=http
  case $mode in
    1)
      ask '面板域名: ' ''
      host=$REPLY
      validate_domain "$host" || fail '域名格式无效'
      printf '\n%b验证方式：%b\n' "$BOLD" "$PLAIN"
      printf '  %b1.%b HTTP-01 %b(需要公网 80 端口空闲)%b\n' "$GREEN" "$PLAIN" "$DIM" "$PLAIN"
      printf '  %b2.%b Cloudflare DNS-01 %b(需要 Cloudflare API Token)%b\n' "$GREEN" "$PLAIN" "$DIM" "$PLAIN"
      ask '请选择验证方式 [默认 1]: ' 1
      case $REPLY in
        1) validation=http; cert_desc="域名自动签发 ($host, HTTP-01)" ;;
        2) validation=dns;  cert_desc="域名自动签发 ($host, Cloudflare DNS-01)" ;;
        *) fail '无效的验证方式' ;;
      esac
      ;;
    2)
      local detected_v4='' detected_v6='' default_ips='' item
      detected_v4=$(detect_public_ip 4 || true)
      detected_v6=$(detect_public_ip 6 || true)
      if [[ -n $detected_v4 && -n $detected_v6 ]]; then
        default_ips="$detected_v4 $detected_v6"
        info "已自动检测到双栈公网 IP：IPv4=$detected_v4, IPv6=$detected_v6"
      elif [[ -n $detected_v4 ]]; then
        default_ips="$detected_v4"
        info "已自动检测到公网 IPv4：$detected_v4"
      elif [[ -n $detected_v6 ]]; then
        default_ips="$detected_v6"
        info "已自动检测到公网 IPv6：$detected_v6"
      fi
      ask "公网 IP 地址（支持空格分隔填写 IPv4 与 IPv6 双栈）${default_ips:+ [默认 $default_ips]}: " "$default_ips"
      host=$REPLY
      local -a ip_list=()
      read -r -a ip_list <<< "${host//,/ }"
      ((${#ip_list[@]} > 0)) || fail '公网 IP 地址不能为空'
      for item in "${ip_list[@]}"; do
        validate_ip "$item" || fail "IP 地址格式无效：$item"
      done
      host="${ip_list[*]}"
      cert_desc="公网 IP 自动签发 (${ip_list[*]})"
      ;;
    3)
      ask '证书完整链绝对路径 (fullchain): ' ''
      cert=$REPLY
      ask '私钥绝对路径 (privkey): ' ''
      key=$REPLY
      [[ -f $cert && -f $key ]] || fail '指定的证书或私钥文件不存在'
      ask '面板域名或公网 IP: ' ''
      host=$REPLY
      validate_domain "$host" || validate_ip "$host" || fail '域名或 IP 格式无效'
      cert_desc="已有证书 ($host)"
      ;;
    4)
      addr="127.0.0.1:$port"
      host=127.0.0.1
      cert_desc='反向代理模式 (本地 HTTP)'
      ;;
    5)
      [[ $port != 80 && $port != 443 ]] || fail 'Caddy 反向代理模式需占用 80 和 443 端口，请为面板内部服务选择其他端口（如默认 2053）'
      ask '面板域名: ' ''
      host=$REPLY
      validate_domain "$host" || fail '域名格式无效'
      check_caddy_ports
      addr="127.0.0.1:$port"
      cert_desc="Caddy 自动反代 ($host, 自动申请并续期证书)"
      ;;
    *)
      fail '无效的证书方式'
      ;;
  esac

  printf '\n'
  ask '是否同时安装本机 Agent？[y/N]: ' n
  install_local=$REPLY

  ask '管理员用户名（留空自动生成）: ' ''
  user=$REPLY
  if [[ -n $user ]]; then
    secret '管理员密码（留空自动生成）: '
    pass=$REPLY
  else
    pass=''
  fi

  step '1/6' '检查并安装系统依赖'
  dependencies

  [[ -n $user ]] || user=$(openssl rand -hex 6)
  [[ -n $pass ]] || pass=$(openssl rand -hex 12)
  [[ $user =~ ^[a-zA-Z0-9_.@-]+$ && $pass =~ ^[a-zA-Z0-9_.@-]+$ && ${#pass} -le 72 ]] || fail '账号和密码仅支持字母、数字及 _ . @ -，密码最多 72 字节'

  version=${1:-$(latest_version)}
  step '2/6' "下载并校验发行版 ($version / linux-$arch)"
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' RETURN
  download_release "$version" "$arch" "$dir"

  step '3/6' '初始化运行用户与程序目录'
  id mcui >/dev/null 2>&1 || useradd --system --home-dir "$DATA" --shell /usr/sbin/nologin mcui
  install -d -m 755 "$BASE/bin" "$CONFIG"
  install -d -m 700 -o mcui -g mcui "$DATA"
  install -m 755 "$dir/mcui-master-linux-$arch" "$BASE/mcui-master"
  install -m 755 "$dir/mcui-agent-linux-amd64" "$dir/mcui-agent-linux-arm64" "$BASE/bin/"
  ok '程序文件部署完成'

  step '4/6' '配置 TLS 证书与反向代理'
  case $mode in
    1) issue_cert domain "$host" "$validation" ;;
    2) issue_cert ip "$host" http ;;
    3)
      install -d -m 755 "$CONFIG/tls"
      install -m 644 "$cert" "$CONFIG/tls/fullchain.pem"
      install -o mcui -g mcui -m 600 "$key" "$CONFIG/tls/privkey.pem"
      ok '已有证书已复制到配置目录'
      ;;
    4) ok '反向代理模式，跳过本地证书配置' ;;
    5) setup_caddy_proxy "$host" "$port" ;;
  esac
  [[ $mode == 4 || $mode == 5 ]] || tls_args="-tls-cert $CONFIG/tls/fullchain.pem -tls-key $CONFIG/tls/privkey.pem"

  step '5/6' '启动并验证 MCUI 主控服务'
  # Credentials are passed only for initial database creation and stripped on exit or completion.
  cleanup_master_env() {
    if [[ -f $CONFIG/master.env ]]; then
      printf 'MCUI_ADDR=%s\nMCUI_TLS_ARGS="%s"\n' "$addr" "$tls_args" > "$CONFIG/master.env"
      chmod 600 "$CONFIG/master.env"
    fi
  }
  trap 'cleanup_master_env; rm -rf "$dir"' RETURN
  {
    printf 'MCUI_ADDR=%s\nMCUI_TLS_ARGS="%s"\n' "$addr" "$tls_args"
    printf 'MCUI_ADMIN_USER=%s\nMCUI_ADMIN_PASS=%s\n' "$user" "$pass"
  } > "$CONFIG/master.env"
  chmod 600 "$CONFIG/master.env"
  write_service
  systemctl enable --now mcui-master >/dev/null 2>&1
  if ! check_service; then
    cleanup_master_env
    fail '主控启动失败，请根据上方日志排查'
  fi
  cleanup_master_env
  ok '主控服务已就绪'

  step '6/6' '安装管理命令与后续收尾'
  if [[ -f ${BASH_SOURCE[0]:-} && -s ${BASH_SOURCE[0]:-} ]]; then
    install -m 755 "${BASH_SOURCE[0]}" /usr/local/bin/mcui
    ok '已安装管理命令 /usr/local/bin/mcui'
  elif curl -fsSL "https://raw.githubusercontent.com/hurried9326/mcui/${version}/scripts/install-master.sh" -o /usr/local/bin/mcui; then
    chmod 755 /usr/local/bin/mcui
    ok '已安装管理命令 /usr/local/bin/mcui'
  else
    warn '当前通过管道安装且无法下载管理脚本，请稍后手动下载 install-master.sh 至 /usr/local/bin/mcui'
  fi

  if [[ $mode == 4 ]]; then
    url="http://127.0.0.1:$port"
  elif [[ $mode == 5 ]]; then
    url="https://$host"
  else
    local primary_access_host=${host%% *}
    [[ $primary_access_host != *:* ]] || primary_access_host="[$primary_access_host]"
    url="https://$primary_access_host:$port"
  fi

  if [[ $install_local =~ ^[Yy]([Ee][Ss])?$ ]]; then
    [[ $mode != 5 ]] || wait_caddy_https "$host"
    install_agent "$url" "$user" "$pass"
  fi

  print_install_summary "$url" "$user" "$pass" "$cert_desc" "$version"
}

show_cert_status() {
  if [[ -f $CADDY_DOMAIN_FILE ]]; then
    local domain caddy_state
    domain=$(cat "$CADDY_DOMAIN_FILE")
    if systemctl is-active --quiet caddy; then
      caddy_state="${GREEN}运行中${PLAIN}"
    else
      caddy_state="${RED}已停止${PLAIN}"
    fi
    hr
    printf '  %b管理方式：%b Caddy 自动反代与自动续期\n' "$BOLD" "$PLAIN"
    printf '  %b绑定域名：%b %s\n' "$BOLD" "$PLAIN" "$domain"
    printf '  %b反代配置：%b %s\n' "$BOLD" "$PLAIN" "$CADDY_SITE"
    printf '  %bCaddy 状态：%b %b\n' "$BOLD" "$PLAIN" "$caddy_state"
    hr
    return
  fi
  if [[ ! -f $CONFIG/tls/fullchain.pem ]]; then
    info '当前为反向代理模式，未配置本地 TLS 证书'
    return
  fi
  local subject not_before not_after
  subject=$(openssl x509 -in "$CONFIG/tls/fullchain.pem" -noout -subject | sed 's/^subject=//')
  not_before=$(openssl x509 -in "$CONFIG/tls/fullchain.pem" -noout -startdate | sed 's/^notBefore=//')
  not_after=$(openssl x509 -in "$CONFIG/tls/fullchain.pem" -noout -enddate | sed 's/^notAfter=//')
  hr
  printf '  %b证书主题：%b %s\n' "$BOLD" "$PLAIN" "$subject"
  printf '  %b生效时间：%b %s\n' "$BOLD" "$PLAIN" "$not_before"
  printf '  %b过期时间：%b %s\n' "$BOLD" "$PLAIN" "$not_after"
  if [[ -f $CONFIG/acme-domain ]]; then
    printf '  %b管理方式：%b acme.sh 自动续期 (%s)\n' "$BOLD" "$PLAIN" "$(cat "$CONFIG/acme-domain")"
  else
    printf '  %b管理方式：%b 用户手动维护\n' "$BOLD" "$PLAIN"
  fi
  hr
}

renew_cert() {
  if [[ -f $CADDY_DOMAIN_FILE ]]; then
    info '当前使用 Caddy 自动管理并续期 HTTPS 证书，无需手动执行续期；如需排查请查看：journalctl -u caddy'
    return
  fi
  [[ -f $CONFIG/acme-domain ]] || fail '当前证书由用户手动维护或使用反向代理，无法通过 acme.sh 续期'
  local domains_line primary_domain
  domains_line=$(cat "$CONFIG/acme-domain")
  primary_domain=${domains_line%% *}
  info "正在强制续期证书：$domains_line..."
  "$ACME/acme.sh" --renew --home "$ACME" -d "$primary_domain" --force
  ok '证书续期完成'
}

upgrade() {
  local arch version dir a
  arch=$(detect_arch)
  version=$(latest_version)
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' RETURN
  download_release "$version" "$arch" "$dir"
  info '正在备份数据库并替换二进制文件...'
  systemctl stop mcui-master
  cp -a "$DATA/mcui.db" "$DATA/mcui.db.backup"
  cp -a "$BASE/mcui-master" "$dir/previous-master"
  for a in amd64 arm64; do
    if [[ -f $BASE/bin/mcui-agent-linux-$a ]]; then
      cp -a "$BASE/bin/mcui-agent-linux-$a" "$dir/previous-agent-$a"
    fi
  done
  install -m 755 "$dir/mcui-master-linux-$arch" "$BASE/mcui-master"
  install -m 755 "$dir/mcui-agent-linux-amd64" "$dir/mcui-agent-linux-arm64" "$BASE/bin/"
  systemctl start mcui-master
  if ! check_service; then
    install -m 755 "$dir/previous-master" "$BASE/mcui-master"
    for a in amd64 arm64; do
      if [[ -f $dir/previous-agent-$a ]]; then
        install -m 755 "$dir/previous-agent-$a" "$BASE/bin/mcui-agent-linux-$a"
      fi
    done
    systemctl restart mcui-master || true
    fail "升级失败，旧程序已恢复。数据库备份位于 $DATA/mcui.db.backup"
  fi
  ok "已成功升级至 $version"
}

change_port() {
  local raw_port port old old_caddy=''
  ask '请输入新面板端口 (1-65535): ' ''
  raw_port=$REPLY
  port=$(normalize_port "$raw_port") || fail "无效的端口：$raw_port"
  port_in_use "$port" && fail "端口 $port 已被占用"
  if [[ -f $CADDY_DOMAIN_FILE ]] && [[ $port == 80 || $port == 443 ]]; then
    fail 'Caddy 反向代理模式需占用 80 和 443 端口，请为面板内部服务选择其他端口'
  fi
  old=$(cat "$CONFIG/master.env")
  sed -i -E "s/^(MCUI_ADDR=.*:)[0-9]+$/\1$port/" "$CONFIG/master.env"

  if [[ -f $CADDY_DOMAIN_FILE && -f $CADDY_SITE ]]; then
    local domain
    domain=$(cat "$CADDY_DOMAIN_FILE")
    old_caddy=$(cat "$CADDY_SITE")
    write_caddy_site "$domain" "$port" "$CADDY_SITE"
    if ! caddy validate --config "$CADDYFILE" --adapter caddyfile >/dev/null 2>&1; then
      printf '%s\n' "$old" > "$CONFIG/master.env"
      printf '%s\n' "$old_caddy" > "$CADDY_SITE"
      chmod 644 "$CADDY_SITE"
      fail 'Caddy 配置校验失败，已自动恢复原配置'
    fi
  fi

  if ! systemctl restart mcui-master || ! check_service; then
    printf '%s\n' "$old" > "$CONFIG/master.env"
    if [[ -n $old_caddy ]]; then
      printf '%s\n' "$old_caddy" > "$CADDY_SITE"
      chmod 644 "$CADDY_SITE"
    fi
    systemctl restart mcui-master || true
    fail '端口更改失败，已自动恢复原配置'
  fi

  if [[ -f $CADDY_DOMAIN_FILE && -f $CADDY_SITE ]]; then
    if ! systemctl reload caddy >/dev/null 2>&1 && ! systemctl restart caddy >/dev/null 2>&1; then
      printf '%s\n' "$old" > "$CONFIG/master.env"
      printf '%s\n' "$old_caddy" > "$CADDY_SITE"
      chmod 644 "$CADDY_SITE"
      systemctl restart mcui-master || true
      systemctl reload caddy >/dev/null 2>&1 || true
      fail 'Caddy 重载失败，已自动恢复原配置'
    fi
    ok "面板内部端口已修改为 $port，并已同步更新 Caddy 反向代理配置"
    return
  fi

  ok "端口已修改为 $port，请同步更新防火墙、反向代理与 Agent 连接地址"
}

show_status_bar() {
  local state_text addr tls_text end_date caddy_domain caddy_state
  if systemctl is-active --quiet mcui-master; then
    state_text="${GREEN}运行中${PLAIN}"
  else
    state_text="${RED}已停止${PLAIN}"
  fi
  addr=$(sed -nE 's/^MCUI_ADDR=(.*)$/\1/p' "$CONFIG/master.env" 2>/dev/null || printf '未知')
  if [[ -f $CONFIG/tls/fullchain.pem ]]; then
    end_date=$(openssl x509 -in "$CONFIG/tls/fullchain.pem" -noout -enddate 2>/dev/null | sed 's/^notAfter=//')
    if [[ -f $CONFIG/acme-domain ]]; then
      tls_text="ACME ($(cat "$CONFIG/acme-domain")) · 到期: ${end_date:-未知}"
    else
      tls_text="自定义证书 · 到期: ${end_date:-未知}"
    fi
  elif [[ -f $CADDY_DOMAIN_FILE ]]; then
    caddy_domain=$(cat "$CADDY_DOMAIN_FILE")
    if systemctl is-active --quiet caddy; then
      caddy_state='Caddy 运行中'
    else
      caddy_state='Caddy 未运行'
    fi
    tls_text="Caddy 自动反代 ($caddy_domain · $caddy_state)"
  else
    tls_text='反向代理模式 (本地 HTTP)'
  fi
  printf '  %b服务状态：%b %b\n' "$BOLD" "$PLAIN" "$state_text"
  printf '  %b监听地址：%b %s\n' "$BOLD" "$PLAIN" "$addr"
  printf '  %b证书状态：%b %s\n' "$BOLD" "$PLAIN" "$tls_text"
}

reset_2fa() {
  local target_user=${1:-}
  if [[ -z $target_user ]]; then
    ask '请输入要重置 2FA 的管理员用户名: ' ''
    target_user=$REPLY
  fi
  [[ -n $target_user ]] || fail '用户名不能为空'
  if id mcui >/dev/null 2>&1; then
    su -s /bin/sh mcui -c "$(printf '%q -db %q -reset-totp-user %q' "$BASE/mcui-master" "$DATA/mcui.db" "$target_user")"
  else
    "$BASE/mcui-master" -db "$DATA/mcui.db" -reset-totp-user "$target_user"
  fi
  ok "已关闭用户 $target_user 的两步验证并吊销现有会话"
}

uninstall_master() {
  local confirm purge
  ask '确认卸载 MCUI 主控服务及程序文件？[y/N]: ' n
  confirm=$REPLY
  [[ $confirm =~ ^[Yy]([Ee][Ss])?$ ]] || { info '已取消卸载'; return 0; }
  remove_caddy_proxy
  systemctl disable --now mcui-master >/dev/null 2>&1 || true
  systemctl disable --now mcui-acme-renew.timer >/dev/null 2>&1 || true
  rm -f /etc/systemd/system/mcui-master.service /etc/systemd/system/mcui-acme-renew.service /etc/systemd/system/mcui-acme-renew.timer
  systemctl daemon-reload
  rm -rf "$BASE" "$CONFIG" /usr/local/bin/mcui
  ask "是否同时删除数据库与证书目录 ($DATA, $ACME)？[y/N]: " n
  purge=$REPLY
  if [[ $purge =~ ^[Yy]([Ee][Ss])?$ ]]; then
    rm -rf "$DATA" "$ACME"
    ok 'MCUI 主控及全部数据已卸载'
  else
    ok "MCUI 主控已卸载（已保留数据目录 $DATA 与 $ACME）"
  fi
}

pause_menu() {
  printf '\n%b按回车键返回主菜单...%b' "$YELLOW" "$PLAIN" >/dev/tty
  read -r _ </dev/tty
}

menu() {
  require_root
  [[ -f $CONFIG/master.env ]] || fail '未检测到 MCUI 安装，请先运行 install 命令'
  while true; do
    printf '\n%b╔══════════════════════════════════════════════╗%b\n' "$CYAN" "$PLAIN"
    printf '%b║%b             %bMCUI 主控管理菜单%b                %b║%b\n' "$CYAN" "$PLAIN" "$BOLD" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b╠══════════════════════════════════════════════╣%b\n' "$CYAN" "$PLAIN"
    printf '%b║%b  %b0.%b 退出脚本                                 %b║%b\n' "$CYAN" "$PLAIN" "$GREEN" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b╟──────────────────────────────────────────────╢%b\n' "$CYAN" "$PLAIN"
    printf '%b║%b  %b1.%b 查看服务状态      %b2.%b 启动主控服务        %b║%b\n' "$CYAN" "$PLAIN" "$GREEN" "$PLAIN" "$GREEN" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b║%b  %b3.%b 停止主控服务      %b4.%b 重启主控服务        %b║%b\n' "$CYAN" "$PLAIN" "$GREEN" "$PLAIN" "$GREEN" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b║%b  %b5.%b 查看运行日志      %b6.%b 升级主控版本        %b║%b\n' "$CYAN" "$PLAIN" "$GREEN" "$PLAIN" "$GREEN" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b╟──────────────────────────────────────────────╢%b\n' "$CYAN" "$PLAIN"
    printf '%b║%b  %b7.%b 修改面板端口      %b8.%b 查看证书状态        %b║%b\n' "$CYAN" "$PLAIN" "$GREEN" "$PLAIN" "$GREEN" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b║%b  %b9.%b 手动续期证书      %b10.%b 应急重置 2FA       %b║%b\n' "$CYAN" "$PLAIN" "$GREEN" "$PLAIN" "$GREEN" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b║%b  %b11.%b 卸载 MCUI 主控                           %b║%b\n' "$CYAN" "$PLAIN" "$RED" "$PLAIN" "$CYAN" "$PLAIN"
    printf '%b╚══════════════════════════════════════════════╝%b\n' "$CYAN" "$PLAIN"
    show_status_bar
    printf '\n'
    ask '请输入选项 [0-11]: ' ''
    case $REPLY in
      0) exit 0 ;;
      1) systemctl status mcui-master --no-pager || true ;;
      2) systemctl start mcui-master && ok '主控服务已启动' ;;
      3) systemctl stop mcui-master && ok '主控服务已停止' ;;
      4) systemctl restart mcui-master && ok '主控服务已重启' ;;
      5) journalctl -u mcui-master -n 100 --no-pager ;;
      6) upgrade ;;
      7) change_port ;;
      8) show_cert_status ;;
      9) renew_cert ;;
      10) reset_2fa ;;
      11) uninstall_master; exit 0 ;;
      *) warn '无效选项，请输入 0-11' ;;
    esac
    pause_menu
  done
}

case ${1:-menu} in
  install)   shift; install_master "${1:-}" ;;
  menu)      menu ;;
  status)    require_root; systemctl status mcui-master --no-pager || true ;;
  start)     require_root; systemctl start mcui-master && ok '主控服务已启动' ;;
  stop)      require_root; systemctl stop mcui-master && ok '主控服务已停止' ;;
  restart)   require_root; systemctl restart mcui-master && ok '主控服务已重启' ;;
  log)       require_root; journalctl -u mcui-master -n 100 --no-pager ;;
  upgrade)   require_root; [[ -f $CONFIG/master.env ]] || fail '未检测到 MCUI 安装'; upgrade ;;
  port)      require_root; [[ -f $CONFIG/master.env ]] || fail '未检测到 MCUI 安装'; change_port ;;
  cert)      require_root; [[ -f $CONFIG/master.env ]] || fail '未检测到 MCUI 安装'; show_cert_status ;;
  renew)     require_root; [[ -f $CONFIG/master.env ]] || fail '未检测到 MCUI 安装'; renew_cert ;;
  reset-2fa) shift; require_root; [[ -f $DATA/mcui.db ]] || fail '未检测到数据库'; reset_2fa "${1:-}" ;;
  uninstall) require_root; uninstall_master ;;
  *)
    printf '用法：\n' >&2
    printf '  install-master.sh install [版本]   安装 MCUI 主控\n' >&2
    printf '  mcui [menu|status|start|stop|restart|log|upgrade|port|cert|renew|reset-2fa|uninstall]\n' >&2
    exit 1
    ;;
esac
