#!/usr/bin/env bash
set -euo pipefail

# Nginx 反代版：Nginx 监听对外端口，Go 只监听 127.0.0.1:APP_PORT。
# 用法：
#   sudo DOMAIN=blog.example.com PUBLIC_PORT=80 bash deploy/install-nginx.sh
#   sudo PUBLIC_PORT=8089 APP_PORT=18080 bash deploy/install-nginx.sh
DIR="${MYBLOG_DIR:-/opt/myblog}"
DOMAIN="${DOMAIN:-}"
PUBLIC_PORT="${PUBLIC_PORT:-80}"
APP_PORT="${APP_PORT:-8080}"
if [[ -z "$DOMAIN" ]]; then
  DOMAIN="$(hostname -I 2>/dev/null | awk '{print $1}')"
fi
BIN_SRC="${MYBLOG_BIN:-$(cd "$(dirname "$0")/.." && pwd)/myblog-linux-amd64}"
REPO="$(cd "$(dirname "$0")/.." && pwd)"
if [[ ! -x "$BIN_SRC" && -f "$REPO/myblog" ]]; then
  BIN_SRC="$REPO/myblog"
fi

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行：sudo ... bash $0" >&2
  exit 1
fi
if [[ ! -x "$BIN_SRC" ]]; then
  echo "找不到 Linux 二进制：$BIN_SRC" >&2
  exit 1
fi

install -d -m 755 "$DIR" "$DIR/data" "$DIR/logs" "$DIR/backup" "$DIR/static" "$DIR/static/uploads"
install -m 755 "$BIN_SRC" "$DIR/myblog"
install -m 644 "$REPO/static/style.css" "$DIR/static/style.css"
install -m 644 "$REPO/static/themes.css" "$DIR/static/themes.css"
install -m 644 "$REPO/MANUAL.md" "$DIR/MANUAL.md"
install -m 644 "$REPO/DEPLOY.md" "$DIR/DEPLOY.md"
install -m 644 "$REPO/VERSION" "$DIR/VERSION"
install -m 644 "$REPO/README.md" "$DIR/README.md"

cat > "$DIR/myblog.env" <<EOF
MYBLOG_MODE=nginx
MYBLOG_ADDR=127.0.0.1:$APP_PORT
MYBLOG_BASE_DIR=$DIR
MYBLOG_DOMAIN=$DOMAIN
MYBLOG_ALLOWED_HOSTS=$DOMAIN
MYBLOG_BEHIND_PROXY=1
MYBLOG_DB=$DIR/data/blog.db
MYBLOG_STATIC=$DIR/static
MYBLOG_UPLOADS=$DIR/static/uploads
MYBLOG_LOG_DIR=$DIR/logs
MYBLOG_BACKUP_DIR=$DIR/backup
MYBLOG_SERVICE_NAME=myblog
MYBLOG_ENV_FILE=$DIR/myblog.env
MYBLOG_NGINX_CONF=/etc/nginx/conf.d/myblog.conf
EOF
chmod 600 "$DIR/myblog.env"

if ! command -v nginx >/dev/null 2>&1; then
  if command -v yum >/dev/null 2>&1; then
    yum install -y nginx
  elif command -v apt-get >/dev/null 2>&1; then
    apt-get update && apt-get install -y nginx
  else
    echo "未找到 nginx，请先安装" >&2
    exit 1
  fi
fi

if [[ -f /etc/nginx/conf.d/myblog.conf ]]; then
  cp -a /etc/nginx/conf.d/myblog.conf "/etc/nginx/conf.d/myblog.conf.bak-$(date +%Y%m%d-%H%M%S)"
fi
cat > /etc/nginx/conf.d/myblog.conf <<EOF
server {
    listen $PUBLIC_PORT default_server;
    server_name ${DOMAIN:-_};
    client_max_body_size 20m;

    gzip on;
    gzip_vary on;
    gzip_min_length 1024;
    gzip_proxied any;
    gzip_types text/plain text/css text/xml application/json application/javascript application/xml+rss image/svg+xml;

    location / {
        proxy_pass http://127.0.0.1:$APP_PORT;
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto \$scheme;
    }
}
EOF
# 停用 CentOS 自带的默认站点，避免抢 80
if [[ -f /etc/nginx/conf.d/default.conf ]]; then
  mv /etc/nginx/conf.d/default.conf /etc/nginx/conf.d/default.conf.bak 2>/dev/null || true
fi
nginx -t
systemctl enable nginx
systemctl restart nginx

install -m 644 "$REPO/deploy/myblog.service" /etc/systemd/system/myblog.service
systemctl daemon-reload
systemctl enable myblog
systemctl restart myblog
sleep 1
systemctl --no-pager --full status myblog || true
echo "安装完成（Nginx 反代）：$DIR，Nginx 监听 $PUBLIC_PORT，Go 监听 127.0.0.1:$APP_PORT"
echo "后台 /admin/system 可改 Nginx 对外端口、重启、扩容与查看日志"
