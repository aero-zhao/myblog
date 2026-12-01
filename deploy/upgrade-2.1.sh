#!/usr/bin/env bash
set -euo pipefail

# 2.0 -> 2.1 升级：保留数据和现有 Nginx 配置，只替换二进制、改为 root 服务、补齐新环境变量。
# 用法：sudo bash deploy/upgrade-2.1.sh
REPO="$(cd "$(dirname "$0")/.." && pwd)"
# shellcheck source=env.sh
source "$REPO/deploy/env.sh"
load_env_file "${MYBLOG_LOCAL_ENV:-$REPO/.env}"

DIR="${MYBLOG_DIR:-/opt/myblog}"
BIN_SRC="${MYBLOG_BIN:-$REPO/myblog-linux-amd64}"
if [[ ! -x "$BIN_SRC" && -f "$REPO/myblog" ]]; then
  BIN_SRC="$REPO/myblog"
fi

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行" >&2
  exit 1
fi
if [[ ! -x "$BIN_SRC" ]]; then
  echo "找不到 Linux 二进制：$BIN_SRC" >&2
  exit 1
fi
if [[ ! -f "$DIR/data/blog.db" ]]; then
  echo "找不到数据库：$DIR/data/blog.db" >&2
  exit 1
fi

STAMP="$(date +%Y-%m-%d-%H%M%S)"
install -d -m 755 "$DIR/backup"
if [[ ! -f "$DIR/.env" && -f "$DIR/myblog.env" ]]; then
  cp -a "$DIR/myblog.env" "$DIR/.env"
fi
tar czf "$DIR/backup/myblog-before-2.1.0-$STAMP.tar.gz" -C "$DIR" data logs .env myblog.env 2>/dev/null || true
cp -a "$DIR/myblog" "$DIR/myblog.bak-$STAMP" 2>/dev/null || true

install -m 755 "$BIN_SRC" "$DIR/myblog"
install -m 644 "$REPO/static/style.css" "$DIR/static/style.css"
install -m 644 "$REPO/static/themes.css" "$DIR/static/themes.css"
install -m 644 "$REPO/deploy/myblog.service" /etc/systemd/system/myblog.service

ENVF="$DIR/.env"
touch "$ENVF"
grep -q '^MYBLOG_MODE=' "$ENVF" || echo 'MYBLOG_MODE=nginx' >> "$ENVF"
grep -q '^MYBLOG_SERVICE_NAME=' "$ENVF" || echo 'MYBLOG_SERVICE_NAME=myblog' >> "$ENVF"
grep -q '^MYBLOG_ENV_FILE=' "$ENVF" || echo "MYBLOG_ENV_FILE=$ENVF" >> "$ENVF"
grep -q '^MYBLOG_NGINX_CONF=' "$ENVF" || echo 'MYBLOG_NGINX_CONF=/etc/nginx/conf.d/myblog.conf' >> "$ENVF"
grep -q '^MYBLOG_PUBLIC_URL=' "$ENVF" || echo 'MYBLOG_PUBLIC_URL=' >> "$ENVF"
chmod 600 "$ENVF"
link_legacy_env "$DIR"
point_env_file "$DIR"

systemctl daemon-reload
systemctl enable myblog
systemctl restart myblog
if systemctl is-active --quiet nginx; then
  systemctl reload nginx || true
fi
sleep 2
systemctl --no-pager --full status myblog || true
curl -fsS http://127.0.0.1:8080/healthz >/dev/null && echo "健康检查通过：/healthz"
echo "升级完成：$DIR；服务已改为 root 运行；备份在 $DIR/backup/myblog-before-2.1.0-$STAMP.tar.gz"
