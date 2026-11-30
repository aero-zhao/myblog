# 指定域名访问 + SSL 证书

## 目标

- 只允许 `blog.example.com` / `www.blog.example.com` 访问。
- 直接访问公网 IP、未知域名、扫描器 Host 一律拒绝。
- 全站 HTTPS，Let's Encrypt 免费证书，自动续期。
- Go 应用只监听 `127.0.0.1:8080`，由 Nginx 做入口。

## 1. 应用层兜底

Go 程序读取：

```bash
MYBLOG_DOMAIN=blog.example.com
MYBLOG_ALLOWED_HOSTS=blog.example.com,www.blog.example.com
MYBLOG_BEHIND_PROXY=1
MYBLOG_ADDR=127.0.0.1:8080
```

`hostAllowed()` 会校验 `Host` / `X-Forwarded-Host`，不在白名单直接 403。Nginx 是第一道，应用是第二道，二者都要配置。

## 2. Nginx 只允许指定域名

首次签发证书前用 `deploy/nginx/myblog-http.conf`，签发后用 `myblog-https.conf`。关键点：

```nginx
server {
    listen 80 default_server;
    server_name _;
    return 444;
}
```

`default_server` 会拦截 IP 直连和未知域名；指定域名才进入业务 server。HTTPS 侧使用：

```nginx
server {
    listen 443 ssl http2 default_server;
    ssl_reject_handshake on;
    server_name _;
}
```

`ssl_reject_handshake on` 需要 Nginx ≥ 1.19.0；CentOS 7 请使用 nginx.org 官方源安装较新版本。

## 3. 自动申请与续期

```bash
sudo DOMAIN=blog.example.com EMAIL=you@example.com \
  bash /opt/myblog/deploy/ssl/issue-cert.sh
```

脚本流程：

1. 安装 `acme.sh`；
2. 切到 Let's Encrypt；
3. 写入 HTTP 配置，放行 `/.well-known/acme-challenge/`；
4. `acme.sh --issue` 申请 ECC 证书；
5. `--install-cert` 写入 `/etc/nginx/ssl/$DOMAIN/`；
6. 注册 `--reloadcmd "nginx -t && systemctl reload nginx"`；
7. 切换到 HTTPS 配置并 reload。

`acme.sh` 安装时会写入 root crontab，默认每天检查续期；证书剩余 30 天左右自动续。可用下面命令验证：

```bash
/root/.acme.sh/acme.sh --cron
systemctl status cron crond 2>/dev/null || true
```

## 4. 上线前检查

```bash
curl -I http://8.137.112.34/          # 应 444 / 连接被拒
curl -I https://blog.example.com/     # 应 200
curl -I http://blog.example.com/      # 应 301 到 https
nginx -t
systemctl status myblog nginx
```

## 5. 常见问题

- `ssl_reject_handshake` 不识别：Nginx 版本低，升级或删除该行。
- 证书签发失败：确认 80 端口没有被安全组/防火墙挡住，`curl http://$DOMAIN/.well-known/acme-challenge/test` 可访问。
- 备案：国内服务器使用域名必须完成 ICP 备案，否则运营商侧可能阻断。
- 不要同时保留旧的 IP 直连入口；Nginx `default_server` 和应用 Host 白名单都要生效。
