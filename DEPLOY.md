# 部署与运维手册（Go 2.2.0）

适用于 CentOS 7 / 2C2G 单机。2.1.0 起服务按 **root** 运行，同一个二进制支持两种部署形态：

| 形态 | 公网入口 | Go 监听 | 说明 |
|---|---|---|---|
| 纯 Go 直连 | Go 直接监听 80/自定义端口 | `0.0.0.0:端口` | 少一层依赖，后台可直接改端口 |
| Nginx 反代 | Nginx 监听 80/443 | `127.0.0.1:8080` | 适合 HTTPS、ACME、多站点 |

> root 运行是为了让后台能执行 `systemctl restart`、`growpart/resize2fs`、改 Nginx `listen` 并 reload。只部署可信代码，后台口令务必改掉。

## 1. 部署前检查

```bash
cat /etc/redhat-release
free -m
ss -lntp | grep -E ':80|:8080|:443'
```

- 先备份：`cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +%F-%H%M).db`。
- 国内服务器使用域名前必须完成 ICP 备案。
- Nginx 版要确认 80/443 不被旧进程占用；直连版要确认目标端口空闲。

## 2. 构建

在开发机交叉编译，服务器不需要装 Go：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w" -o myblog-linux-amd64 .
```

或直接执行：

```bash
bash deploy/build-linux.sh
```

产物约 15MB，静态链接，CentOS 7 可直接运行。

## 3. 安装（二选一）

### 3.1 纯 Go 直连版

```bash
sudo DOMAIN=blog.example.com PUBLIC_PORT=80 bash deploy/install-direct.sh
```

脚本动作：安装 `/opt/myblog/myblog`、静态资源、文档；生成 `MYBLOG_MODE=direct` 的 env；安装 root 的 systemd 单元；如 Nginx 正在运行会停止并禁用它，释放端口；最后启动并打印状态。

后台「系统与服务」可直接修改 Go 监听端口，写入 `data/port.conf`，重启后生效。

### 3.2 Nginx 反代版

```bash
sudo DOMAIN=blog.example.com PUBLIC_PORT=80 APP_PORT=8080 bash deploy/install-nginx.sh
```

脚本动作：安装二进制、静态资源；生成 `MYBLOG_MODE=nginx` 的 env；安装/配置 Nginx（备份已有 `/etc/nginx/conf.d/myblog.conf`）；Go 只监听 `127.0.0.1:8080`；安装 root 的 systemd 单元并启动。

后台「系统与服务」的端口修改会改 Nginx 配置里的第一个 `listen`，执行 `nginx -t` 后 reload；修改前会自动备份 `/etc/nginx/conf.d/myblog.conf`。

### 3.3 已有 2.0 原地升级

```bash
sudo bash deploy/upgrade-2.1.sh
```

脚本会先做 `data/logs/env` 和旧二进制的备份，替换二进制、安装 root 服务、补齐 `MYBLOG_MODE=nginx`、`MYBLOG_SERVICE_NAME`、`MYBLOG_NGINX_CONF` 等变量，然后重启并检查 `/healthz`。数据库不覆盖。

### 3.3.1 已有 2.1 升级到 2.2

```bash
sudo bash deploy/upgrade-2.2.sh
```

只替换二进制与静态样式，保留数据库、`myblog.env`、systemd 和 Nginx 配置；首次启动会自动建索引并去重历史授权，无需手工迁移。脚本会打印回滚命令与备份路径。

### 3.4 从 Python 1.0 迁移

旧脚本 `deploy/migrate-1.0-to-2.0.sh` 仍可把数据迁到 2.x；迁移完成后按 3.3 升级到 2.1，或直接按 3.1/3.2 安装后保留原 `data/blog.db`。**必须带 `DOMAIN`**，否则公网 IP 会被 Host 白名单拒绝。

## 4. 检查

```bash
systemctl --no-pager --full status myblog
curl -fsS http://127.0.0.1:8080/healthz   # Nginx 版
curl -fsS http://127.0.0.1:80/healthz     # 直连版 80
journalctl -u myblog -n 50 --no-pager
```

后台入口 `/admin`，系统面板 `/admin/system`，日志 `/admin/logs`，权限 `/admin/perms`。

## 5. Nginx 与 HTTPS

CentOS 7 自带源没有满足 `ssl_reject_handshake` 的 Nginx，先加官方源：

```bash
sudo yum install -y yum-utils
sudo yum-config-manager --add-repo https://nginx.org/packages/centos/7/x86_64/
sudo yum install -y nginx
sudo systemctl enable nginx
```

首次签发：

```bash
sudo DOMAIN=blog.example.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
```

关键行为：

- `listen 80 default_server; server_name _; return 444;` 拒绝 IP / 未知域名；
- 指定域名只放行 `/.well-known/acme-challenge/`，其他 301 到 HTTPS；
- `listen 443 ssl http2 default_server; ssl_reject_handshake on;` 拒绝未知 SNI；
- `acme.sh --install-cert --reloadcmd "nginx -t && systemctl reload nginx"` 自动续期后重载。

如果 Nginx 版本低于 1.19，删掉 `ssl_reject_handshake`，或用 nginx.org 官方源升级。

> 启用 HTTPS 后请在 `myblog.env` 设置 `MYBLOG_PUBLIC_URL=https://blog.example.com`，否则 sitemap/rss/robots 会按 HTTP 生成。2.1 的 Nginx 端口修改只改第一个 `listen`；如果同一 server 同时有 80 和 443，需要手工确认改哪个。

## 6. 安全组 / 防火墙

只开放实际使用的公网端口（通常 80/443）；Nginx 版的 8080 只监听回环，不要对公网开放。

```bash
firewall-cmd --permanent --add-service=http
firewall-cmd --permanent --add-service=https
firewall-cmd --reload
```

云厂商安全组同样只放 80/443。

## 7. 后台系统面板

`/admin/system` 提供：

- 模式（direct/nginx）、对外地址、应用监听、PID、RSS、运行时长；
- systemd 状态（`systemctl is-active/is-enabled`）；
- 数据库、日志目录、磁盘占用；
- 修改端口（direct 写 `data/port.conf`；nginx 改 `listen` 并 reload）；
- 重启服务（`systemctl restart <MYBLOG_SERVICE_NAME>`）；
- 根分区扩容（`growpart` + `resize2fs`/`xfs_growfs`，需要云盘先在控制台扩容）。

`/admin/logs` 提供日志级别、单文件上限、轮转份数、保留天数、清理间隔、文件列表与最近 300 行。

> 日志级别目前只保存配置，标准库 `log` 输出仍会全部写盘；按级别过滤尚未接入。

## 8. 升级与回滚

升级：

```bash
sudo bash deploy/upgrade-2.1.sh
```

手工回滚二进制：

```bash
systemctl stop myblog
cp -a /opt/myblog/myblog.bak-* /opt/myblog/myblog
systemctl start myblog
```

回滚 Python 1.0：

```bash
systemctl stop myblog
cp -a legacy/app.py /opt/myblog/app.py
# 恢复旧 systemd 单元与 Python 环境后启动
```

两版共用 SQLite；回滚前先备份 `data/blog.db`。

## 9. 备份

- 后台「备份」可下载整站 `tar.gz`（数据库 + 静态资源 + 文档，排除日志/旧备份）；
- 文章支持 JSON 导出/导入：`/admin/export/posts`、`/admin/import`；
- 自动补标签前会用 `VACUUM INTO` 生成 `backup/blog-before-autotag-*.db`；
- 建议每天 cron 备份数据库：

```bash
0 3 * * * cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +\%F).db
```

保留最近 7 天，别把备份目录放在 Web 可访问路径。

## 10. 资源观察（2C2G）

```bash
ps -o pid,rss,cmd -C myblog
ss -lntp | grep -E '8080|:80'
```

Go 单进程通常 RSS 20–40MB 量级；`modernc.org/sqlite` 首次查询会稍高。若同时跑其他服务，优先控制 Nginx worker 数和 Go 的 `GOMAXPROCS`（默认按 CPU，可设 `GOMAXPROCS=1`）。

## 11. 常见问题

- 403 `forbidden host`：`MYBLOG_ALLOWED_HOSTS` 没包含当前域名/IP，或 Nginx 没传 `Host`。
- 502：Go 没启动或没监听 8080，查 `journalctl -u myblog`。
- 直连版 80 起不来：Nginx 还占着 80，执行 `systemctl stop nginx && systemctl disable nginx`。
- 系统页“状态未知/磁盘无法读取”：Windows 本机没有 systemctl/findmnt，属正常；Linux 上才有完整数据。
- 改端口后页面打不开：确认端口没有被防火墙/安全组挡住，Nginx 版再 `nginx -t`。
- 证书签发失败：80 端口被安全组挡住，或域名未解析/未备案。
- 上传失败：`client_max_body_size` 与 `MYBLOG_UPLOADS` 权限；root 运行下一般不会是属主问题。
- 登录后立刻退出：`MYBLOG_BEHIND_PROXY=1` 时确认 Nginx 传了 `X-Forwarded-Proto`；Cookie 为 Secure 时必须是 HTTPS。
