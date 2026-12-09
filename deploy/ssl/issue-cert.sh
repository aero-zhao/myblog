#!/usr/bin/env bash
set -euo pipefail

# 用 acme.sh + Let's Encrypt 给域名申请免费证书，并自动续期。
#
# 用法：
#   DOMAIN=aerozhao.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
#
# 可选环境变量：
#   ACME_SH=/root/.acme.sh/acme.sh   acme.sh 路径
#   WEBROOT=/var/www/acme            HTTP-01 校验目录
#   NGINX_CONF_DIR=/etc/nginx/conf.d 站点配置目录
#   SSL_DIR=/etc/nginx/ssl           证书落盘目录
#   SKIP_HTTPS=1                     只签发证书、仍用 HTTP 配置提供服务
#                                    （适合 443 端口还没放行时先拿证书）
#   FORCE=1                          强制重新签发（比如证书快过期或配置改过）

DOMAIN="${DOMAIN:?请设置 DOMAIN，例如 aerozhao.com}"
EMAIL="${EMAIL:?请设置 EMAIL，用于 Let's Encrypt 到期提醒}"
WEBROOT="${WEBROOT:-/var/www/acme}"
NGINX_CONF_DIR="${NGINX_CONF_DIR:-/etc/nginx/conf.d}"
SSL_DIR="${SSL_DIR:-/etc/nginx/ssl}"
ACME_SH="${ACME_SH:-$HOME/.acme.sh/acme.sh}"
SKIP_HTTPS="${SKIP_HTTPS:-0}"
FORCE="${FORCE:-0}"
REPO_DIR="$(cd "$(dirname "$0")/../.." && pwd)"

if [[ $EUID -ne 0 ]]; then
  echo "请用 root 执行：sudo DOMAIN=$DOMAIN EMAIL=$EMAIL bash $0" >&2
  exit 1
fi

mkdir -p "$WEBROOT" "$SSL_DIR/$DOMAIN" "$NGINX_CONF_DIR"

echo "[1/6] 预检：域名解析"
SERVER_IP="$(curl -fsS --max-time 5 https://api.ipify.org || true)"
for host in "$DOMAIN" "www.$DOMAIN"; do
  got="$(getent hosts "$host" | awk '{print $1}' | head -n1 || true)"
  if [[ -z "$got" ]]; then
    echo "  ! $host 解析不到记录，请先加 A 记录指向本机公网 IP" >&2
  elif [[ -n "$SERVER_IP" && "$got" != "$SERVER_IP" ]]; then
    echo "  ! $host 解析到 $got，本机公网 IP 是 $SERVER_IP，HTTP-01 可能失败" >&2
  else
    echo "  ok $host -> $got"
  fi
done

echo "[2/6] 安装 acme.sh"
if [[ ! -x "$ACME_SH" ]]; then
  curl -fsSL https://get.acme.sh | sh -s email="$EMAIL"
  ACME_SH="$HOME/.acme.sh/acme.sh"
fi
"$ACME_SH" --set-default-ca --server letsencrypt >/dev/null

echo "[3/6] 写入 HTTP 配置并放行 ACME 校验"
sed "s/__DOMAIN__/$DOMAIN/g" "$REPO_DIR/deploy/nginx/myblog-http.conf" > "$NGINX_CONF_DIR/myblog.conf"
nginx -t
systemctl reload nginx
echo "  自检：$(curl -fsS -o /dev/null -w '%{http_code}' -H "Host: $DOMAIN" http://127.0.0.1/ || true) （预期 200/301/302）"

echo "[4/6] 申请证书（HTTP-01 webroot）"
ISSUE_ARGS=(--issue -d "$DOMAIN" -d "www.$DOMAIN" -w "$WEBROOT" --keylength ec-256)
[[ "$FORCE" == "1" ]] && ISSUE_ARGS+=(--force)
"$ACME_SH" "${ISSUE_ARGS[@]}"

echo "[5/6] 安装证书并设置续期后自动 reload"
"$ACME_SH" --install-cert -d "$DOMAIN" --ecc \
  --key-file "$SSL_DIR/$DOMAIN/privkey.pem" \
  --fullchain-file "$SSL_DIR/$DOMAIN/fullchain.pem" \
  --reloadcmd "nginx -t && systemctl reload nginx"

# acme.sh 安装时会写 root crontab；若被清理过则补回来
if ! crontab -l 2>/dev/null | grep -q "acme.sh"; then
  "$ACME_SH" --install-cronjob
fi

echo "[6/6] 切换站点配置"
if [[ "$SKIP_HTTPS" == "1" ]]; then
  echo "  SKIP_HTTPS=1，继续用 HTTP 配置提供服务；443 放行后改成 HTTPS："
  echo "  sed \"s/__DOMAIN__/$DOMAIN/g\" $REPO_DIR/deploy/nginx/myblog-https.conf > $NGINX_CONF_DIR/myblog.conf && nginx -t && systemctl reload nginx"
else
  sed "s/__DOMAIN__/$DOMAIN/g" "$REPO_DIR/deploy/nginx/myblog-https.conf" > "$NGINX_CONF_DIR/myblog.conf"
  nginx -t
  systemctl reload nginx
fi

echo
echo "证书路径：$SSL_DIR/$DOMAIN/{fullchain,privkey}.pem"
ls -1 "$SSL_DIR/$DOMAIN"
echo
echo "到期时间：$("$ACME_SH" --list | grep -F "$DOMAIN" || true)"
echo "续期检查：crontab -l | grep acme.sh ；手动演练：$ACME_SH --cron"
echo "本机验证：curl -Ik --resolve $DOMAIN:443:127.0.0.1 https://$DOMAIN/"