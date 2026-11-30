# 部署与运维手册（Go 2.0）

适用于 CentOS 7 / 2C2G 单机。目标：Go 单二进制 + SQLite + Nginx + Let's Encrypt，公网只允许指定域名访问。Python 1.0 的部署方式已归档到 `legacy/`，不再作为线上主路径。

## 1. 部署前检查

```bash
cat /etc/redhat-release
free -m
ss -lntp | grep -E ':80|:8080|:443'
```

- 80/443 不能被旧进程占用；Go 版只监听 `127.0.0.1:8080`。
- 先备份：`cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +%F-%H%M).db`。
- 国内服务器使用域名前必须完成 ICP 备案。

## 2. 构建

在开发机交叉编译，服务器不需要装 Go：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w" -o myblog-linux-amd64 .
```

产物约 15MB，静态链接，CentOS 7 可直接运行。

## 3. 安装

新服务器：

```bash
sudo DOMAIN=blog.example.com bash deploy/install-go.sh
```

自定义目录：

```bash
sudo MYBLOG_DIR=/data/myblog DOMAIN=blog.example.com bash deploy/install-go.sh
```

已有 Python 1.0（`/opt/myblog/app.py`）升级到 Go 2.0：

```bash
sudo DOMAIN=blog.example.com bash deploy/migrate-1.0-to-2.0.sh
```

迁移脚本会先备份数据库和旧 `app.py`，停旧服务，安装 Go 二进制，把 Python 入口移到 `legacy/`，修正 `myblog` 用户对 `data/logs/backup/static` 的权限，再启动并做健康检查。**必须带 `DOMAIN`**，否则切 Go 后公网 IP 会被 Host 白名单拒绝。

脚本动作：

1. 创建系统用户 `myblog`；
2. 安装二进制到 `/opt/myblog/myblog`；
3. 创建 `data/logs/backup/static/uploads`；
4. 首次生成 `/opt/myblog/myblog.env`；
5. 注册 `myblog.service` 并启动。

检查：

```bash
systemctl --no-pager --full status myblog
curl -H 'Host: blog.example.com' http://127.0.0.1:8080/healthz
journalctl -u myblog -n 50 --no-pager
```

## 4. Nginx 与 HTTPS

CentOS 7 自带源没有满足 `ssl_reject_handshake` 的 Nginx，先加官方源：

```bash
sudo yum install -y yum-utils
sudo yum-config-manager --add-repo https://nginx.org/packages/centos/7/x86_64/
sudo yum install -y nginx
sudo systemctl enable nginx
```

安装后先不要启动（80 仍被 Python 1.0 占用）。迁移脚本跑完后再启动：

```bash
sudo systemctl start nginx
```

首次签发前用 HTTP 配置，签发后切 HTTPS：

```bash
sudo DOMAIN=blog.example.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
```

关键行为：

- `listen 80 default_server; server_name _; return 444;` 拒绝 IP / 未知域名；
- 指定域名只放行 `/.well-known/acme-challenge/`，其他 301 到 HTTPS；
- `listen 443 ssl http2 default_server; ssl_reject_handshake on;` 拒绝未知 SNI；
- `acme.sh --install-cert --reloadcmd "nginx -t && systemctl reload nginx"` 自动续期后重载。

如果 Nginx 版本低于 1.19，删掉 `ssl_reject_handshake`，或用 nginx.org 官方源升级。

## 5. 安全组 / 防火墙

只开放 80/443；8080 只监听回环，不要对公网开放。

```bash
firewall-cmd --permanent --add-service=http
firewall-cmd --permanent --add-service=https
firewall-cmd --reload
```

云厂商安全组同样只放 80/443。

## 6. 升级

```bash
systemctl stop myblog
cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +%F-%H%M).db
install -m 755 myblog-linux-amd64 /opt/myblog/myblog
systemctl start myblog
curl -H 'Host: blog.example.com' http://127.0.0.1:8080/healthz
```

数据库结构由程序启动时自动迁移；升级前仍建议备份。

## 7. 备份

- 后台「备份」可下载整站 `tar.gz`（数据库 + 静态资源 + 文档，排除日志/旧备份）；
- 文章支持 JSON 导出/导入：`/admin/export/posts`、`/admin/import`；
- 建议每天 cron 备份数据库：

```bash
0 3 * * * cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +\%F).db
```

保留最近 7 天，别把备份目录放在 Web 可访问路径。

## 8. 资源观察（2C2G）

```bash
ps -o pid,rss,cmd -C myblog
ss -lntp | grep 8080
```

Go 单进程通常 RSS 20–40MB 量级；`modernc.org/sqlite` 首次查询会稍高。若同时跑其他服务，优先控制 Nginx worker 数和 Go 的 `GOMAXPROCS`（默认按 CPU，可设 `GOMAXPROCS=1`）。

## 9. 回滚到 Python 版

```bash
systemctl stop myblog
cp -a legacy/app.py /opt/myblog/app.py
# 恢复旧 systemd 单元与 Python 环境后启动
```

两版共用 SQLite；回滚前先备份 `data/blog.db`。旧版代码在 `legacy/`，不参与新部署链路。

## 10. 常见问题

- 403 `forbidden host`：`MYBLOG_ALLOWED_HOSTS` 没包含当前域名，或 Nginx 没传 `Host`。
- 502：Go 没启动或没监听 8080，查 `journalctl -u myblog`。
- 证书签发失败：80 端口被安全组挡住，或域名未解析/未备案。
- 上传失败：`client_max_body_size` 与 `MYBLOG_UPLOADS` 权限；确认 `static/uploads` 属主是 `myblog`。
- 登录后立刻退出：`MYBLOG_BEHIND_PROXY=1` 时确认 Nginx 传了 `X-Forwarded-Proto`；Cookie 为 Secure 时必须是 HTTPS。
