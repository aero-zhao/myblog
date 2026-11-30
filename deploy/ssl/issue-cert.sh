#!/usr/bin/env bash
set -euo pipefail

# 申请 Let's Encrypt 免费证书（acme.sh），签发成功后切换到 HTTPS 配置。
# 用法：
#   DOMAIN=blog.example.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
# 可选：
#   ACME_SH=/root/.acme.sh/acme.sh
#   WEBROOT=/var/www/acme
#   NGINX_CONF_DIR=/etc/nginx/conf.d
#   SSL_DIR=/etc/nginx/ssl

DOMAIN="${DOMAIN:?请设置 DOMAIN，例如 blog.example.com}"
EMAIL="${EMAIL:?请设置 EMAIL，用于 Lets Encrypt 到期提醒}"
WEBROOT="${WEBROOT:-/var/www/acme}"
NGINX_CONF_DIR="${NGINX_CONF_DIR:-/etc/nginx/conf.d}"
SSL_DIR="${SSL_DIR:-/etc/nginx/ssl}"
ACME_SH="${ACME_SH:-$HOME/.acme.sh/acme.sh}"
REPO_DIR="$(cd "$(dirname "$0")/../.." && pwd)"

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行：sudo DOMAIN=$DOMAIN EMAIL=$EMAIL bash $0" >&2
  exit 1
fi

mkdir -p "$WEBROOT" "$SSL_DIR/$DOMAIN" "$NGINX_CONF_DIR"

if [[ ! -x "$ACME_SH" ]]; then
  echo "[1/5] 安装 acme.sh"
  curl -fsSL https://get.acme.sh | sh -s email="$EMAIL"
  ACME_SH="$HOME/.acme.sh/acme.sh"
fi

echo "[2/5] 使用 Let's Encrypt，并先放行 ACME 校验"
"$ACME_SH" --set-default-ca --server letsencrypt
sed "s/__DOMAIN__/$DOMAIN/g" "$REPO_DIR/deploy/nginx/myblog-http.conf" > "$NGINX_CONF_DIR/myblog.conf"
nginx -t
systemctl reload nginx

echo "[3/5] 申请证书（HTTP-01 webroot）"
"$ACME_SH" --issue -d "$DOMAIN" -d "www.$DOMAIN" -w "$WEBROOT" --keylength ec-256

echo "[4/5] 安装证书并设置续期后自动 reload"
"$ACME_SH" --install-cert -d "$DOMAIN" --ecc \
  --key-file "$SSL_DIR/$DOMAIN/privkey.pem" \
  --fullchain-file "$SSL_DIR/$DOMAIN/fullchain.pem" \
  --reloadcmd "nginx -t && systemctl reload nginx"

echo "[5/5] 切换到 HTTPS 配置"
sed "s/__DOMAIN__/$DOMAIN/g" "$REPO_DIR/deploy/nginx/myblog-https.conf" > "$NGINX_CONF_DIR/myblog.conf"
nginx -t
systemctl reload nginx

echo "完成：https://$DOMAIN/"
echo "acme.sh 已写入 root 的 crontab，默认每天检查并自动续期；验证：$ACME_SH --cron"
