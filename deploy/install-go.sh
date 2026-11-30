#!/usr/bin/env bash
set -euo pipefail

# 安装 Go 版 myblog 到 /opt/myblog（不包含 Nginx/SSL，SSL 见 deploy/ssl）。
# 用法：
#   sudo DOMAIN=blog.example.com bash deploy/install-go.sh
#   sudo MYBLOG_DIR=/data/myblog DOMAIN=blog.example.com bash deploy/install-go.sh
DIR="${MYBLOG_DIR:-/opt/myblog}"
DOMAIN="${DOMAIN:-}"
ALLOWED="${MYBLOG_ALLOWED_HOSTS:-$DOMAIN}"
BIN_SRC="${MYBLOG_BIN:-$(cd "$(dirname "$0")/.." && pwd)/myblog-linux-amd64}"
REPO="$(cd "$(dirname "$0")/.." && pwd)"

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行：sudo DOMAIN=... bash $0" >&2
  exit 1
fi
if [[ ! -x "$BIN_SRC" ]]; then
  echo "找不到 Linux 二进制：$BIN_SRC" >&2
  echo "先在构建机执行：CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o myblog-linux-amd64 ." >&2
  exit 1
fi

id myblog >/dev/null 2>&1 || useradd --system --home "$DIR" --shell /usr/sbin/nologin myblog
install -d -o myblog -g myblog -m 755 "$DIR" "$DIR/data" "$DIR/logs" "$DIR/backup" "$DIR/static" "$DIR/static/uploads"

install -m 755 "$BIN_SRC" "$DIR/myblog"
if [[ "$REPO" != "$DIR" ]]; then
  install -m 644 "$REPO/static/style.css" "$DIR/static/style.css"
  install -m 644 "$REPO/static/themes.css" "$DIR/static/themes.css"
  install -m 644 "$REPO/MANUAL.md" "$DIR/MANUAL.md"
  install -m 644 "$REPO/DEPLOY.md" "$DIR/DEPLOY.md"
  install -m 644 "$REPO/README.md" "$DIR/README.md"
fi

# 从 1.0（root 运行）升级时，已有数据库/日志/资源通常是 root 属主；不改会导致 Go 进程无写权限。
chown -R myblog:myblog "$DIR/data" "$DIR/logs" "$DIR/backup" "$DIR/static" 2>/dev/null || true
chown myblog:myblog "$DIR/MANUAL.md" "$DIR/DEPLOY.md" "$DIR/README.md" 2>/dev/null || true

if [[ ! -f "$DIR/myblog.env" ]]; then
  cat > "$DIR/myblog.env" <<EOF
MYBLOG_ADDR=127.0.0.1:8080
MYBLOG_BASE_DIR=$DIR
MYBLOG_DOMAIN=$DOMAIN
MYBLOG_ALLOWED_HOSTS=$ALLOWED
MYBLOG_BEHIND_PROXY=1
MYBLOG_DB=$DIR/data/blog.db
MYBLOG_STATIC=$DIR/static
MYBLOG_UPLOADS=$DIR/static/uploads
MYBLOG_LOG_DIR=$DIR/logs
MYBLOG_BACKUP_DIR=$DIR/backup
EOF
  chown myblog:myblog "$DIR/myblog.env"
  chmod 600 "$DIR/myblog.env"
fi

install -m 644 "$REPO/deploy/myblog.service" /etc/systemd/system/myblog.service
systemctl daemon-reload
systemctl enable myblog
systemctl restart myblog
sleep 1
systemctl --no-pager --full status myblog || true
echo "安装完成：$DIR，应用监听 127.0.0.1:8080"
echo "下一步：按 deploy/ssl/README.md 配置 Nginx 与 HTTPS"
