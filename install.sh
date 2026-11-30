#!/usr/bin/env bash
# 个人博客一键部署 / 迁移脚本
# 用法：bash install.sh
# 可选环境变量：
#   MYBLOG_DIR=/opt/myblog       安装目录（默认脚本所在目录）
#   MYBLOG_PORT=80               监听端口（默认 80）
#   MYBLOG_SERVICE=myblog        systemd 服务名
#   MYBLOG_SITE_TITLE=xxx        迁移后改站点标题（不填则保留原站标题）
#   MYBLOG_NO_SERVICE=1          容器内测试用：不注册 systemd，直接后台启动
set -euo pipefail

SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP_DIR="${MYBLOG_DIR:-$SRC}"
PORT="${MYBLOG_PORT:-80}"
SERVICE="${MYBLOG_SERVICE:-myblog}"
NO_SERVICE="${MYBLOG_NO_SERVICE:-0}"
PY="${MYBLOG_PYTHON:-}"

log() { printf '\033[1;32m[myblog]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[myblog]\033[0m %s\n' "$*"; }
die() { printf '\033[1;31m[myblog]\033[0m %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "请用 root 运行：sudo bash install.sh"
case "$PORT" in ''|*[!0-9]*) die "MYBLOG_PORT 必须是数字：$PORT" ;; esac
[ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] || die "端口超出范围：$PORT"

PM=""
if command -v apt-get >/dev/null 2>&1; then PM="apt"
elif command -v dnf >/dev/null 2>&1; then PM="dnf"
elif command -v yum >/dev/null 2>&1; then PM="yum"
elif command -v microdnf >/dev/null 2>&1; then PM="microdnf"
elif command -v apk >/dev/null 2>&1; then PM="apk"
fi

pkg_install() {
  [ $# -gt 0 ] || return 0
  log "联网安装系统依赖：$*"
  case "$PM" in
    apt)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -y >/dev/null 2>&1 || true
      apt-get install -y "$@" >/dev/null 2>&1
      ;;
    dnf) dnf install -y "$@" >/dev/null 2>&1 ;;
    yum) yum install -y "$@" >/dev/null 2>&1 ;;
    microdnf) microdnf install -y "$@" >/dev/null 2>&1 ;;
    apk) apk add --no-cache "$@" >/dev/null 2>&1 ;;
    *) return 1 ;;
  esac
}

ensure_cmd() {
  command -v "$1" >/dev/null 2>&1 && return 0
  pkg_install "$1" || true
  command -v "$1" >/dev/null 2>&1
}

python_ok() {
  [ -n "${1:-}" ] && [ -x "$1" ] || return 1
  "$1" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3, 6) else 1)' >/dev/null 2>&1
}

if [ -z "$PY" ] && command -v python3 >/dev/null 2>&1; then
  PY="$(command -v python3)"
fi
if ! python_ok "$PY"; then
  case "$PM" in
    apt) pkg_install python3 ;;
    dnf) pkg_install python3 ;;
    yum) pkg_install python3 || pkg_install python36 || pkg_install rh-python36 ;;
    microdnf) pkg_install python3 ;;
    apk) pkg_install python3 ;;
  esac
  if command -v python3 >/dev/null 2>&1; then
    PY="$(command -v python3)"
  fi
fi
if ! python_ok "$PY"; then
  warn "系统包管理器没有可用的 Python3，改用 uv 联网下载独立 Python"
  ensure_cmd curl || die "没有 curl，无法下载 Python"
  curl -LsSf https://astral.sh/uv/install.sh | sh || die "uv 安装失败，请检查外网"
  UV="$(command -v uv || true)"
  [ -n "$UV" ] || UV="$HOME/.local/bin/uv"
  [ -x "$UV" ] || die "uv 安装后找不到可执行文件"
  "$UV" python install 3.11 >/dev/null 2>&1 || die "uv 下载 Python 3.11 失败"
  PY="$("$UV" python find 3.11 2>/dev/null | head -n 1)"
  python_ok "$PY" || die "独立 Python 仍不可用"
fi
log "Python: $PY ($($PY --version 2>&1))"

ensure_cmd tar || die "tar 不可用，无法继续"
ensure_cmd curl || warn "curl 不可用，部署后无法自动健康检查"

# 非默认目录：复制程序（保留目标已有的数据库）
if [ "$SRC" != "$APP_DIR" ]; then
  log "复制程序到 $APP_DIR"
  mkdir -p "$APP_DIR/data" "$APP_DIR/logs" "$APP_DIR/backup"
  if [ -f "$APP_DIR/data/blog.db" ]; then
    cp -f "$APP_DIR/data/blog.db" "$APP_DIR/data/blog.db.keep" || true
  fi
  cp -a "$SRC"/. "$APP_DIR"/
  if [ -f "$APP_DIR/data/blog.db.keep" ]; then
    mv -f "$APP_DIR/data/blog.db.keep" "$APP_DIR/data/blog.db"
    rm -f "$APP_DIR/data/blog.db.keep"
  fi
fi

cd "$APP_DIR"
mkdir -p data logs backup
chmod 700 data
chmod 755 app.py install.sh deploy.sh 2>/dev/null || true

if [ -n "${MYBLOG_SITE_TITLE:-}" ]; then
  "$PY" - "$APP_DIR" "$MYBLOG_SITE_TITLE" <<'PY'
import os, sqlite3, sys
base, title = sys.argv[1], sys.argv[2].strip()
db = os.path.join(base, "data", "blog.db")
if title and os.path.exists(db):
    c = sqlite3.connect(db)
    row = c.execute("SELECT 1 FROM settings WHERE key='site_title'").fetchone()
    if row:
        c.execute("UPDATE settings SET value=? WHERE key='site_title'", (title,))
    else:
        c.execute("INSERT INTO settings (key,value) VALUES ('site_title',?)", (title,))
    c.commit(); c.close()
    print("站点标题已设为：%s" % title)
PY
fi

if [ "$NO_SERVICE" = "1" ] || ! command -v systemctl >/dev/null 2>&1; then
  warn "未使用 systemd，改为 nohup 后台启动"
  pkill -f "$APP_DIR/app.py" 2>/dev/null || true
  MYBLOG_HOST=0.0.0.0 MYBLOG_PORT="$PORT" nohup "$PY" "$APP_DIR/app.py" >> "$APP_DIR/logs/stderr.log" 2>&1 &
  echo $! > "$APP_DIR/myblog.pid"
else
  log "注册 systemd 服务：$SERVICE"
  cat > "/etc/systemd/system/${SERVICE}.service" <<EOF
[Unit]
Description=My IT Ops Blog (python stdlib)
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=${APP_DIR}
Environment=MYBLOG_HOST=0.0.0.0
Environment=MYBLOG_PORT=${PORT}
ExecStart=/bin/sh -c "exec '${PY}' '${APP_DIR}/app.py' >> '${APP_DIR}/logs/stderr.log' 2>&1"
Restart=always
RestartSec=3
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable "$SERVICE" >/dev/null 2>&1 || true
  systemctl restart "$SERVICE"
fi

# 防火墙放行
if command -v firewall-cmd >/dev/null 2>&1 && systemctl is-active firewalld >/dev/null 2>&1; then
  firewall-cmd --permanent --add-port="${PORT}/tcp" >/dev/null 2>&1 || true
  if [ "$PORT" != "80" ] && [ "$PORT" != "443" ]; then
    firewall-cmd --permanent --add-service=http >/dev/null 2>&1 || true
  else
    firewall-cmd --permanent --add-service=http >/dev/null 2>&1 || true
  fi
  firewall-cmd --reload >/dev/null 2>&1 || true
  log "firewalld 已放行 ${PORT}/tcp"
elif command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -qi active; then
  ufw allow "${PORT}/tcp" >/dev/null 2>&1 || true
  log "ufw 已放行 ${PORT}/tcp"
else
  warn "未检测到已启用的 firewalld/ufw；云厂商安全组仍需放行 ${PORT}/tcp"
fi

# 自定义端口给 SELinux 放行
if command -v selinuxenabled >/dev/null 2>&1 && selinuxenabled 2>/dev/null; then
  if [ "$PORT" != "80" ] && [ "$PORT" != "443" ] && command -v semanage >/dev/null 2>&1; then
    semanage port -a -t http_port_t -p tcp "$PORT" >/dev/null 2>&1 || \
      semanage port -m -t http_port_t -p tcp "$PORT" >/dev/null 2>&1 || true
  fi
fi

# 健康检查
ok=0
i=0
while [ "$i" -lt 20 ]; do
  if command -v curl >/dev/null 2>&1 && curl -fsS -o /dev/null "http://127.0.0.1:${PORT}/admin/login"; then
    ok=1
    break
  fi
  i=$((i + 1))
  sleep 1
done

if [ "$ok" != "1" ]; then
  warn "健康检查失败，最近日志："
  tail -n 30 "$APP_DIR/logs/stderr.log" 2>/dev/null || true
  tail -n 30 "$APP_DIR/logs/app.log" 2>/dev/null || true
  exit 1
fi

IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
[ -n "${IP:-}" ] || IP="服务器IP"
log "部署完成"
log "前台：http://${IP}:${PORT}/"
log "后台：http://${IP}:${PORT}/admin"
log "数据库：${APP_DIR}/data/blog.db（已保留原文章与管理员密码）"
