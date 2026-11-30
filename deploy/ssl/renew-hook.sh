#!/usr/bin/env bash
set -euo pipefail
# acme.sh 续期后由 install-cert 的 --reloadcmd 自动调用；也可手动执行。
# 用法：DOMAIN=blog.example.com bash deploy/ssl/renew-hook.sh
DOMAIN="${DOMAIN:?请设置 DOMAIN}"
nginx -t
systemctl reload nginx
echo "[$(date '+%F %T')] nginx reloaded for $DOMAIN" >> /var/log/myblog-ssl-renew.log
