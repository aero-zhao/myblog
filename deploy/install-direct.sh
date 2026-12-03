#!/usr/bin/env bash
set -euo pipefail

# 纯 Go 直连版：Go 直接监听对外端口，不依赖 Nginx。
# 用法：
#   cp .env.example .env && vi .env
#   sudo bash deploy/install-direct.sh
# 也兼容旧用法：sudo PUBLIC_PORT=8089 bash deploy/install-direct.sh
REPO="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=env.sh
source "$REPO/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$REPO/.env}"

DIR="${MYBLOG_DIR:-/opt/myblog}"
DOMAIN="${MYBLOG_DOMAIN:-${DOMAIN:-}}"
PUBLIC_PORT="${MYBLOG_PUBLIC_PORT:-${PUBLIC_PORT:-80}}"
if [[ -z "$DOMAIN" ]]; then
  DOMAIN="$(hostname -I 2>/dev/null | awk '{print $1}')"
fi
BIN_SRC="${MYBLOG_BIN:-$REPO/myblog-linux-amd64}"
if [[ ! -x "$BIN_SRC" && -f "$REPO/myblog" ]]; then
  BIN_SRC="$REPO/myblog"
fi

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行：sudo ... bash $0" >&2
  exit 1
fi
if [[ ! -x "$BIN_SRC" ]]; then
  echo "找不到 Linux 二进制：$BIN_SRC" >&2
  echo "先执行：CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o myblog-linux-amd64 ." >&2
  exit 1
fi

install -d -m 755 "$DIR" "$DIR/data" "$DIR/logs" "$DIR/backup" "$DIR/static" "$DIR/static/uploads"
install -m 755 "$BIN_SRC" "$DIR/myblog"
install -m 644 "$REPO/static/style.css" "$DIR/static/style.css"
install -m 644 "$REPO/static/themes.css" "$DIR/static/themes.css"
install -m 644 "$REPO/MANUAL.md" "$DIR/MANUAL.md"
install -m 644 "$REPO/MANUAL.en.md" "$DIR/MANUAL.en.md"
install -m 644 "$REPO/ADMIN_MANUAL.md" "$DIR/ADMIN_MANUAL.md"
install -m 644 "$REPO/ADMIN_MANUAL.en.md" "$DIR/ADMIN_MANUAL.en.md"
install -m 644 "$REPO/DEPLOY.md" "$DIR/DEPLOY.md"
install -m 644 "$REPO/DEPLOY.en.md" "$DIR/DEPLOY.en.md"
install -m 644 "$REPO/VERSION" "$DIR/VERSION"

cat > "$DIR/.env" <<EOF
MYBLOG_MODE=direct
MYBLOG_ADDR=0.0.0.0:$PUBLIC_PORT
MYBLOG_BASE_DIR=$DIR
MYBLOG_DOMAIN=$DOMAIN
MYBLOG_ALLOWED_HOSTS=${MYBLOG_ALLOWED_HOSTS:-$DOMAIN}
MYBLOG_BEHIND_PROXY=0
MYBLOG_DB=$DIR/data/blog.db
MYBLOG_STATIC=$DIR/static
MYBLOG_UPLOADS=$DIR/static/uploads
MYBLOG_LOG_DIR=$DIR/logs
MYBLOG_BACKUP_DIR=$DIR/backup
MYBLOG_SERVICE_NAME=${MYBLOG_SERVICE_NAME:-myblog}
MYBLOG_ENV_FILE=$DIR/.env
MYBLOG_PUBLIC_URL=${MYBLOG_PUBLIC_URL:-}
EOF
chmod 600 "$DIR/.env"
link_legacy_env "$DIR"
point_env_file "$DIR"

install -m 644 "$REPO/deploy/myblog.service" /etc/systemd/system/myblog.service
systemctl daemon-reload
systemctl enable myblog

if systemctl is-active --quiet nginx 2>/dev/null; then
  echo "检测到 Nginx 正在运行，直连版需要释放端口，先停止并禁用 Nginx"
  systemctl stop nginx || true
  systemctl disable nginx || true
fi

systemctl restart myblog
sleep 1
systemctl --no-pager --full status myblog || true
echo "安装完成（纯 Go 直连）：$DIR，监听 0.0.0.0:$PUBLIC_PORT"
echo "后台 /admin/system 可改端口、重启、扩容与查看日志"
