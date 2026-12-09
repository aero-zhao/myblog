# 指定域名访问 + SSL 证书

## 目标

- 只允许 `aerozhao.com` / `www.aerozhao.com` 访问（换成你自己的域名）。
- 直接访问公网 IP、未知域名、扫描器 Host 一律拒绝。
- 全站 HTTPS，Let's Encrypt 免费证书，自动续期。
- Go 应用只监听 `127.0.0.1:8080`，由 Nginx 做入口。

## 0. 阿里云上的前置条件

按顺序确认，任何一步没做后面都会白忙：

1. **域名解析**：云解析 DNS 里给 `@` 和 `www` 各加一条 A 记录，指向 ECS 公网 IP（`8.137.112.34`）。
2. **安全组**：入方向必须放行 **80/TCP**（签发证书用）和 **443/TCP**（HTTPS 用）。只放行 80 的表现就是 `https://域名/` 一直转圈超时。
3. **备案**：境内 ECS 上的域名需要完成 ICP 备案，否则 80/443 会被运营商侧阻断。

> 阿里云也卖免费 DV 证书（3 个月一换，需要手工部署），本仓库默认用 Let's Encrypt + acme.sh：免费、90 天有效、剩余约 30 天自动续，不需要阿里云 AccessKey。

## 1. 应用层兜底

Go 程序读取：

```bash
MYBLOG_DOMAIN=aerozhao.com
MYBLOG_ALLOWED_HOSTS=aerozhao.com,www.aerozhao.com
MYBLOG_PUBLIC_URL=https://aerozhao.com
MYBLOG_BEHIND_PROXY=1
MYBLOG_ADDR=127.0.0.1:8080
```

`hostAllowed()` 会校验 `Host` / `X-Forwarded-Host`，不在白名单直接 403。Nginx 是第一道，应用是第二道，二者都要配置；只改 Nginx 不改 `.env`，域名访问会返回 403。

## 2. Nginx 只允许指定域名

`deploy/nginx/myblog-http.conf`（签发证书前，只监听 80）和 `myblog-https.conf`（签发后，80 跳 443）。核心两段：

```nginx
server {
    listen 80 default_server;
    server_name _;
    return 444;
}

server {
    listen 443 ssl http2 default_server;
    ssl_reject_handshake on;
    server_name _;
}
```

`default_server` 让 IP 直连和未知域名连业务 server 都进不去；HTTPS 侧不认识 SNI 直接断开握手。`ssl_reject_handshake` 需要 Nginx ≥ 1.19.0，CentOS 7 请用 nginx.org 官方源装新版。

## 3. 自动申请与续期

```bash
sudo DOMAIN=aerozhao.com EMAIL=you@example.com \
  bash /opt/myblog/deploy/ssl/issue-cert.sh
```

脚本流程：

1. 预检域名解析是否指向本机；
2. 装 `acme.sh`，切到 Let's Encrypt；
3. 写 HTTP 配置，放行 `/.well-known/acme-challenge/`；
4. `acme.sh --issue -d 域名 -d www.域名 -w /var/www/acme --keylength ec-256`；
5. `--install-cert` 写入 `/etc/nginx/ssl/$DOMAIN/{fullchain,privkey}.pem`；
6. 注册 `--reloadcmd "nginx -t && systemctl reload nginx"`，并确保 crontab 里有续期任务；
7. 切 HTTPS 配置并 reload。

**443 还没放行时**，加 `SKIP_HTTPS=1`：证书照签，站点继续用 HTTP 提供服务，等安全组开了 443 再切：

```bash
sudo SKIP_HTTPS=1 DOMAIN=aerozhao.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
# 443 放行后
sed "s/__DOMAIN__/aerozhao.com/g" deploy/nginx/myblog-https.conf > /etc/nginx/conf.d/myblog.conf
nginx -t && systemctl reload nginx
```

`acme.sh` 安装时写入 root crontab，每天检查一次，剩余约 30 天自动续并 reload。验证：

```bash
crontab -l | grep acme.sh
/root/.acme.sh/acme.sh --cron
systemctl status crond
```

## 4. 上线前检查

```bash
nginx -t
curl -I http://8.137.112.34/          # 应 444（连接被关闭）
curl -I http://aerozhao.com/          # 应 301 到 https
curl -Ik --resolve aerozhao.com:443:127.0.0.1 https://aerozhao.com/   # 本机验 443
curl -I https://aerozhao.com/         # 外网应 200
curl -I http://www.aerozhao.com/      # 应 301 到 https://aerozhao.com/
systemctl status myblog nginx
```

## 5. 常见问题

- `ssl_reject_handshake` 不识别：Nginx 版本低，升级或删掉该行。
- 域名访问 403：`.env` 的 `MYBLOG_ALLOWED_HOSTS` 还是旧 IP，改完要 `systemctl restart myblog`。
- 证书签发失败：80 被安全组挡住，或解析没生效；先 `curl http://$DOMAIN/.well-known/acme-challenge/test` 确认能拿到文件。
- `https://` 超时但 `http://` 正常：安全组没放行 443，去 ECS 控制台加入方向规则。
- 备案：境内服务器使用域名必须完成 ICP 备案，否则可能被阻断。
- 不要同时保留旧的 IP 直连入口；Nginx `default_server` 和应用 Host 白名单都要生效。