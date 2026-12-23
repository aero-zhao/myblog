适用版本：**Go 2.20.0**（2026-12-23）　｜　站点：https://aerozhao.com

面向站长和运维人员。适用于 CentOS 7 / 2C2G 单机，也适用于其它能运行静态 Go 二进制的 Linux。访客、编辑和前台功能见《使用手册》，后台账号、权限、审核、备份见《管理手册》。

2.1.0 起服务按 **root** 运行，同一个二进制支持两种部署形态：

| 形态 | 公网入口 | Go 监听 | 适用场景 |
|---|---|---|---|
| 纯 Go 直连 | Go 直接监听 80 或自定义端口 | `0.0.0.0:端口` | 少一层依赖，后台可直接改端口 |
| Nginx 反代 | Nginx 监听 80/443 | `127.0.0.1:8080` | HTTPS、ACME、多站点 |

> root 运行是为了让后台执行 `systemctl restart`、`growpart/resize2fs`、修改 Nginx `listen` 并 reload。只部署可信代码，并尽快修改初始管理员密码。

## 目录

1. 部署前检查
2. 构建发布包
3. 首次安装
4. 升级、回滚与手册更新
5. 上线检查
6. Nginx 与 HTTPS
7. 安全组与防火墙
8. 后台系统与运行日志
9. 备份与恢复
10. 常见故障

## 1. 部署前检查

```bash
cat /etc/redhat-release
free -m
ss -lntp | grep -E ':80|:443|:8080'
```

- 先备份数据库：`cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +%F-%H%M).db`。
- 国内服务器使用域名前必须完成 ICP 备案。
- Nginx 版确认 80/443 没被旧进程占用；直连版确认目标端口空闲。
- 服务器需要能访问发布包下载地址；安装后不再需要 Go 工具链。

## 2. 构建发布包

在开发机交叉编译，服务器不装 Go。推荐先把部署参数集中到仓库根目录 `.env`：

```bash
cp .env.example .env
vi .env
```

`.env` 同时保存 GitHub 仓库、服务器地址、SSH 私钥和运行时配置。它已被 `.gitignore` 忽略，不要提交。

直接构建并发布到 GitHub Release：

```bash
bash deploy/publish-release.sh
```

脚本会读取 `.env` 和 `VERSION`，生成 Linux 包、`.sha256` 校验文件，并创建/更新对应 tag 的 Release。推送 `v*` tag 时，GitHub Actions 也会自动执行同样的构建和上传，见 `.github/workflows/release.yml`。

只构建本地包：

```bash
bash deploy/package-linux.sh dist
```

产物：

```text
dist/
  myblog-2.3.0-linux.tar.gz
  myblog-2.3.0-linux.tar.gz.sha256
```

压缩包内固定包含：

```text
myblog-linux-amd64
static/style.css
static/themes.css
static/uploads/.gitkeep
MANUAL.md
MANUAL.en.md
ADMIN_MANUAL.md
ADMIN_MANUAL.en.md
DEPLOY.md
DEPLOY.en.md
VERSION
.env.example
deploy/env.sh
deploy/install-go.sh
deploy/install-nginx.sh
deploy/install-direct.sh
deploy/upgrade-2.2.sh
deploy/myblog.service
```

`MANUAL.md` / `MANUAL.en.md`、`ADMIN_MANUAL.md` / `ADMIN_MANUAL.en.md`、`DEPLOY.md` / `DEPLOY.en.md` 分别提供使用手册、管理手册和部署手册的中英文版本，统一在后台 `/admin/manual` 的“手册中心”中读取；前台不提供手册入口，访问 `/manual` 会跳回首页。发布包必须同时带这六个文件，否则对应手册会停留在旧版本或回退中文。

## 3. 首次安装

先在仓库根目录准备 `.env`，安装脚本会自动读取，不再需要把参数逐个写在命令行：

```bash
cp .env.example .env
vi .env
sudo bash deploy/install-nginx.sh
```

关键变量：

| 变量 | 说明 |
|---|---|
| `MYBLOG_DIR` | 安装目录，默认 `/opt/myblog` |
| `MYBLOG_DOMAIN` | 对外域名或 IP，写入 Host 白名单 |
| `MYBLOG_PUBLIC_PORT` | Nginx 或直连版对外端口 |
| `MYBLOG_APP_PORT` | Nginx 版 Go 监听端口 |
| `MYBLOG_MODE` / `MYBLOG_INSTALL_MODE` | `nginx` 或 `direct` |

### 3.1 纯 Go 直连版

```bash
sudo bash deploy/install-direct.sh
```

脚本动作：安装 `/opt/myblog/myblog`、静态资源、三份手册和 `VERSION`；生成 `/opt/myblog/.env`；安装 root 的 systemd 单元；如 Nginx 正在运行会停止并禁用，释放端口；最后启动并打印状态。

后台「系统与服务」可直接修改 Go 监听端口，写入 `data/port.conf`，重启后生效。

### 3.2 Nginx 反代版

```bash
sudo bash deploy/install-nginx.sh
```

脚本动作：安装二进制、静态资源、手册；生成 `/opt/myblog/.env`；安装/配置 Nginx（备份已有 `/etc/nginx/conf.d/myblog.conf`）；Go 只监听 `127.0.0.1:8080`；安装 root 的 systemd 单元并启动。

后台「系统与服务」的端口修改会改 Nginx 配置里的第一个 `listen`，执行 `nginx -t` 后 reload；修改前自动备份 `/etc/nginx/conf.d/myblog.conf`。

### 3.3 从 Python 1.0 迁移

`deploy/migrate-1.0-to-2.0.sh` 可把旧数据迁到 2.x。迁移后按第 4 节升级到当前版本，或按 3.1/3.2 安装后保留原 `data/blog.db`。

**必须带 `DOMAIN`**，否则公网 IP 会被 Host 白名单拒绝。

## 4. 升级、回滚与手册更新

### 4.1 通用升级步骤

适用于 2.2.x 之间的原地升级：

```bash
set -e
TS=$(date +%Y%m%d-%H%M%S)
systemctl stop myblog
mkdir -p /opt/myblog/backup/$TS
cp -a /opt/myblog/myblog /opt/myblog/backup/$TS/myblog
cp -a /opt/myblog/static /opt/myblog/backup/$TS/static
cp -a /opt/myblog/MANUAL.md /opt/myblog/backup/$TS/MANUAL.md
cp -a /opt/myblog/ADMIN_MANUAL.md /opt/myblog/backup/$TS/ADMIN_MANUAL.md
cp -a /opt/myblog/DEPLOY.md /opt/myblog/backup/$TS/DEPLOY.md
cp -a /opt/myblog/VERSION /opt/myblog/backup/$TS/VERSION
cp -a /tmp/myblog-2.4.3-stage/myblog-linux-amd64 /opt/myblog/myblog
cp -a /tmp/myblog-2.4.3-stage/static/. /opt/myblog/static/
cp -a /tmp/myblog-2.4.3-stage/MANUAL.md /opt/myblog/MANUAL.md
cp -a /tmp/myblog-2.4.3-stage/ADMIN_MANUAL.md /opt/myblog/ADMIN_MANUAL.md
cp -a /tmp/myblog-2.4.3-stage/DEPLOY.md /opt/myblog/DEPLOY.md
cp -a /tmp/myblog-2.4.3-stage/VERSION /opt/myblog/VERSION
systemctl start myblog
curl -fsS http://127.0.0.1:8080/healthz
```

数据库、`/opt/myblog/.env`、systemd 单元和 Nginx 配置不在升级包内，升级时不要覆盖。

### 4.2 从 GitHub Release 一键部署

服务器已有旧版时，推荐用发布脚本统一完成“下载、校验、备份、替换、健康检查、失败回滚”：

```bash
# 部署 .env 中 MYBLOG_RELEASE_TAG 指定的版本
bash deploy/deploy-release.sh

# 先看将下载哪个包、连哪台服务器
bash deploy/deploy-release.sh --dry-run

# 临时指定版本
bash deploy/deploy-release.sh --tag v2.3.0
```

脚本行为：

- 从 `https://github.com/<仓库>/releases/download/<tag>/myblog-<版本>-linux.tar.gz` 下载包和 `.sha256`；
- 校验 SHA256、检查 tar 可读后上传；
- 远端先备份二进制、`.env`、数据库、手册，再替换；
- 启动失败自动恢复上一版二进制；
- 服务器运行时配置固定为 `/opt/myblog/.env`，旧的 `myblog.env` 自动迁移并保留为指向 `.env` 的符号链接；
- 默认保留服务器已有 `.env`；需要按本地 `.env` 覆盖时设 `MYBLOG_REPLACE_ENV=1`。

### 4.3 仓库升级脚本

- `deploy/upgrade-2.1.sh`：2.0 → 2.1。
- `deploy/upgrade-2.2.sh`：2.1 → 2.2，补齐新环境变量并保留数据库、`.env`、systemd 和 Nginx 配置。
- 2.2.x 小版本之间没有专用迁移脚本时，用 4.1 的通用步骤即可。

### 4.4 只更新手册

手册是运行时读取的 Markdown 文件，不依赖重新编译：

```bash
install -m 644 MANUAL.md /opt/myblog/MANUAL.md
install -m 644 ADMIN_MANUAL.md /opt/myblog/ADMIN_MANUAL.md
install -m 644 DEPLOY.md /opt/myblog/DEPLOY.md
```

后台 `/admin/manual` 刷新即生效；不需要重启服务。手册中心只在后台提供，前台不显示手册入口，旧 `/manual` 地址会跳回首页。若同时换了版本号，记得同步 `VERSION` 和二进制。

### 4.5 回滚

```bash
systemctl stop myblog
cp -a /opt/myblog/backup/<时间戳>/myblog /opt/myblog/myblog
systemctl start myblog
```

回滚前先备份 `data/blog.db`；两版共用同一个 SQLite 库。旧版可能不认识新表或新字段，跨大版本回滚前先做数据库副本。

## 5. 上线检查

```bash
systemctl --no-pager --full status myblog
curl -fsS http://127.0.0.1:8080/healthz   # Nginx 版
curl -fsS http://127.0.0.1/healthz       # 直连版 80
journalctl -u myblog -n 50 --no-pager
```

后台入口 `/admin`，系统面板 `/admin/system`，日志 `/admin/logs`，访问统计 `/admin/access`，权限 `/admin/perms`。

再核对：

```bash
sha256sum /opt/myblog/myblog /opt/myblog/static/style.css /opt/myblog/static/themes.css
cat /opt/myblog/VERSION
curl -s http://127.0.0.1/ | grep -o 'style.css?v=[^" ]*' | head -1
```

`style.css?v=` 后的版本串应随新版变化；如果仍是旧串，检查静态文件是否替换、Nginx 是否缓存。

## 6. Nginx 与 HTTPS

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

443 端口还没在安全组放行时，先用 `SKIP_HTTPS=1` 把证书签下来，站点继续用 HTTP 提供服务；等放行后再切 HTTPS 配置：

```bash
sudo SKIP_HTTPS=1 DOMAIN=blog.example.com EMAIL=you@example.com bash deploy/ssl/issue-cert.sh
# 安全组放行 443/TCP 后
sed "s/__DOMAIN__/blog.example.com/g" deploy/nginx/myblog-https.conf > /etc/nginx/conf.d/myblog.conf
nginx -t && systemctl reload nginx
```

只改 Nginx 不改 `.env` 会出现「域名访问 403、IP 访问正常」：`MYBLOG_ALLOWED_HOSTS` 还是旧 IP。改完 `.env` 要 `systemctl restart myblog`。

启用 HTTPS 后在 `/opt/myblog/.env` 设置：

```bash
MYBLOG_PUBLIC_URL=https://blog.example.com
MYBLOG_BEHIND_PROXY=1
```

否则 sitemap、rss、robots 会按 HTTP 生成，会话 Cookie 的 Secure 判断也会不准。Nginx 版改端口只改第一个 `listen`；同一 server 同时有 80 和 443 时要手工确认改哪个。

## 7. 安全组与防火墙

只开放实际使用的公网端口（通常 80/443）；Nginx 版的 8080 只监听回环，不要对公网开放。

```bash
firewall-cmd --permanent --add-service=http
firewall-cmd --permanent --add-service=https
firewall-cmd --reload
```

云厂商安全组同样只放 80/443。

## 8. 后台系统与运行日志

`/admin/system` 提供：

- 模式（direct/nginx）、对外地址、应用监听、PID、RSS、运行时长；
- systemd 状态（`systemctl is-active/is-enabled`）；
- 数据库、日志目录、磁盘占用；
- 修改端口（direct 写 `data/port.conf`；nginx 改 `listen` 并 reload）；
- 重启服务（`systemctl restart <MYBLOG_SERVICE_NAME>`）；
- 根分区扩容（`growpart` + `resize2fs`/`xfs_growfs`，需要先在云控制台扩容云盘）。

`/admin/logs` 提供日志级别、单文件上限、轮转份数、保留天数、清理间隔、文件列表与最近 300 行。

> 日志级别目前只保存配置，标准库 `log` 输出仍会全部写盘；按级别过滤尚未接入。

### 8.1 IP 地址库更新

2.2.27 起 IP 库支持后台热更新，线上路径：

| 用途 | 路径 |
|---|---|
| 外部库（优先加载） | `/opt/myblog/data/ipdb/ip2region_v4.xdb` |
| 替换前备份 | `/opt/myblog/data/ipdb/backup/`，最多 8 份 |
| 内置兜底库 | 编进二进制，不落盘；后台「恢复内置库」会删除外部库并切回 |

后台「站点 → IP 地址库」可以配置 HTTPS 更新源、启用定期检查、立即检查、上传 `.xdb`、回滚和恢复内置库。默认 24 小时检查一次，进程启动 1 分钟后首查；在线更新会先下载到临时文件，校验可解析并试查 IPv4，再备份旧库并原子重命名，最后热切换查询器，不需要重启服务。

检查命令：

```bash
ls -lh /opt/myblog/data/ipdb /opt/myblog/data/ipdb/backup
curl -s http://127.0.0.1:8080/healthz
journalctl -u myblog -n 50 --no-pager | grep -i ipdb
```

注意事项：

- 更新源只允许 HTTPS，不能带 URL 账号密码，不能填本机/内网 IP 字面地址；域名解析结果不做拦截，避免代理或 CDN 环境误杀。
- 在线下载失败、校验失败或磁盘写入失败时保留旧库，线上查询不中断；失败原因显示在后台「最近结果」。
- 外部库和备份目录需要对服务进程可写；以 root 运行时 `data/ipdb` 会自动创建。
- 发布包仍内置 `data/ip2region_v4.xdb` 作为兜底，不要从仓库删除；首次安装不需要额外下载。
- 手工替换也可以先停服务，把新库放到 `data/ipdb/ip2region_v4.xdb`，再启动并检查 `/admin/ipdb` 的来源、SHA256 和「测试 IP」；不建议直接覆盖正在使用的文件，避免读到半包。

## 9. 备份与恢复

后台「备份与迁移」：

- 「下载整站迁移包」打包 SQLite 一致性快照、上传文件、主题样式、`.env`、端口文件、Nginx、systemd 和 TLS 配置，数据库快照含访问记录，运行日志文件和旧备份不打包。`backup.json` 记录版本、生成时间、配置清单和逐文件校验值。
- 「自动备份」默认关闭，可设每天/每 3 天/每周和保留 3/7/14/30 份；超出后只清理本程序生成的 `myblog-auto-*.tar.gz`。
- 「数据恢复」先检查路径、gzip 完整性、数据库 `quick_check` 和基础表。新备份还会核对逐文件校验清单。上传只暂存，点击「重启并恢复」才会备份当前站点、安排重启并执行替换。未确认的任务会保留到手工确认或取消。请在维护窗口操作，避免恢复期间继续写入。
- 自动备份在备份目录生成数据库快照，手动下载在系统临时目录生成快照和压缩包。请检查这两个分区的可用空间。监控历史写入 `data/metrics.json`，缩略图缓存在 `data/thumbs`，媒体回收站位于 `data/media-trash`。需要保留已移入回收站的媒体时请单独备份。
- 默认不覆盖服务器配置。需要在待恢复页面显式勾选「同时恢复服务器配置」，才会覆盖 `.env`、端口文件、Nginx、systemd 和 TLS；配置会先校验路径一致、端口范围、`nginx -t`、systemd `Restart=always` 和证书私钥匹配，失败自动回滚。
- 配置恢复成功后服务会再重启一次以加载新的 `.env`；若当前 systemd 单元不是 `Restart=always`，不会自动重启，页面会提示手动重启。
- 恢复后账号密码、站点设置和自动备份设置以备份包内数据库为准；执行前确认记得包内管理员密码。
- 恢复包内 `config/` 配置只用于迁移和灾难恢复时人工核对，**不会自动覆盖**当前服务器的 `.env`、端口、Nginx、systemd 或 TLS 文件。
- 「初始化数据」清空文章（含回收站）、下载链接、留言、友链申请、反馈和访问日志，保留管理员/用户、用户组、站点设置、分类、友情链接和 IP 规则；可选同时清空上传文件，默认不勾选。初始化前会自动生成一份「初始化前」备份。
- 「导出文章 JSON」用于文章级迁移或留档；「导入文章 JSON」按标题和创建时间合并，重复不新增。

生产建议每天备份数据库：

```bash
0 3 * * * cp -a /opt/myblog/data/blog.db /opt/myblog/backup/blog-$(date +\%F).db
```

保留最近 7 天，备份目录不要放在 Web 可访问路径。

手工恢复整站时，把迁移包解压到临时目录，停服务后替换 `data/blog.db`、`static/uploads` 和必要配置，再启动并检查 `/healthz`。恢复前先备份当前数据库。后台恢复功能要求 systemd 配置为 `Restart=always`，否则「重启并恢复」退出后不会自动拉起。

## 10. 常见故障

升级时同步更新二进制和 `static/style.css`。后台编辑脚本和模板已编入二进制。服务收到退出信号后最多等待 120 秒完成现有 HTTP 请求，然后停止后台工作并刷新日志。使用 systemd 时建议合并 `deploy/myblog.service` 的 `TimeoutStopSec=150s`，更新单元后执行 `systemctl daemon-reload`。

通过身份检查的大文件传输会延长请求读取时限至 20 分钟、响应写入时限至 22 分钟。新 Nginx 模板为上传和备份操作设置 `proxy_read_timeout 22m`。普通请求维持原有时限。

如果上传时收到 **HTTP 413**，先核对文件大小。正文图片上限为 12 MiB，视频为 300 MiB，整站恢复包为 512 MiB，音乐为 20 MiB，IP 库为 64 MiB，文章 JSON 为 50 MiB。

Nginx 模板保留普通请求的 `20m` 上限，单独为这五个上传接口设置请求体上限，包含表单开销。正文图片与视频共用一个接口。已有部署只替换 Go 程序不会更新代理配置。可在后台「域名与 HTTPS」重新生成配置，或将 `deploy/nginx/` 对应模板中的公共代理参数和上传规则合并到现有站点，保留实际端口和自定义配置。手工修改后先执行 `nginx -t`，通过后再执行 `systemctl reload nginx`。

| 现象 | 排查 |
|---|---|
| 403 `forbidden host` | `MYBLOG_ALLOWED_HOSTS` 没包含当前域名/IP，或 Nginx 没传 `Host` |
| 502 | Go 没启动或没监听 8080，查 `journalctl -u myblog` |
| 直连版 80 起不来 | Nginx 还占着 80，执行 `systemctl stop nginx && systemctl disable nginx` |
| 系统页“状态未知/磁盘无法读取” | Windows 本机没有 systemctl/findmnt，属正常；Linux 上才有完整数据 |
| 改端口后打不开 | 端口被防火墙/安全组挡住；Nginx 版再执行 `nginx -t` |
| 证书签发失败 | 80 端口被安全组挡住，或域名未解析/未备案 |
| 上传失败 | 检查 `client_max_body_size` 和 `MYBLOG_UPLOADS` 权限 |
| 登录后立刻退出 | `MYBLOG_BEHIND_PROXY=1` 时要传 `X-Forwarded-Proto`；Secure Cookie 必须走 HTTPS |
| 手册还是旧内容 | `/opt/myblog/MANUAL.md`、`MANUAL.en.md`、`ADMIN_MANUAL.md`、`ADMIN_MANUAL.en.md`、`DEPLOY.md`、`DEPLOY.en.md` 没替换，或浏览器缓存；前台 Ctrl+F5 |
| 访问统计空白 | 「站点设置 → 访问统计」未开启，或日志保留天数过短 |
