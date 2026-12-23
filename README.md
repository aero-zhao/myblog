# IT 运维笔记（个人博客）

版本：**2.20.0（Go）** ｜ 历史版本：**1.0.0（Python）**，保留在 `legacy/`

🔗 在线站点：https://aerozhao.com（IT 运维笔记，本站即运行此代码）

轻量个人技术博客，**Go 1.24+** 实现，单二进制部署，内嵌 HTML 模板与静态资源，SQLite 存储。包含文章、网盘资源、完整后台管理、访问统计、全国访问地图、友链、留言、文章评论、反馈、自动备份、整站恢复、数据初始化与文章导入导出。

> 2.1.0 起服务按 **root** 运行，后台可重启服务、扩容根分区、修改访问端口和清理日志；请只部署可信代码。
> 仓库只保留代码、部署脚本、离线 IP 归属地数据和文档，不包含 `data/blog.db`、文章导出、运行日志、上传文件和历史备份。默认管理员口令仅用于新装环境，部署后请立即修改。

## 版本

- `2.20.0`：编辑器草稿自动保存与 Markdown 实时预览、阅读进度记忆与缩略图懒加载、列表按页查询、媒体回收站、备份逐文件校验、恢复暂存确认与回滚、大文件上传时限与 Nginx 模板、资源监控
- `2.19.5`：新增反盗链与防采集——图片 / 音频防盗链、脚本 UA 拦截、蜜罐陷阱、文章页抓取限流、禁止网页快照、正文首发来源标注
- `2.19.4`：后台站点设置新增「SEO 优化」分组——默认描述、关键词、默认分享图（可上传/外链）、全站 noindex 开关
- `2.19.3`：站内 SEO 补全——每页 description / canonical / Open Graph / Twitter Card / 结构化数据（WebSite + SearchAction、BlogPosting、BreadcrumbList），文章标题带站点名，纯页面 noindex，robots 禁抓 `/admin/`
- `2.19.0`：写文章正文框上方新增媒体工具条——插入图片、上传视频（MP4/MOV/WebM，单个 300MB，带上传进度）、视频地址（B 站 / YouTube / Vimeo 自动换成官方播放器），支持拖拽文件与粘贴截图；Markdown 渲染放行 `video`/`audio`/`figure` 与三家播放器 iframe，其它来源仍被过滤
- `2.18.0`–`2.18.2`：站点设置拆成七组、标签吸顶在卡片右上角，首页大标题与小标题可配、右栏「最近更新」条数可配，新增访问公告弹窗（默认关闭、按内容指纹只弹一次、可定时或手动关），列表文章卡的标签改为无 `#` 胶囊
- `2.10`–`2.17`：首页与侧栏改文档索引式双列、主题收敛为深色 / 浅色 / 护眼三套、动效改为跟页面背景绑定（流星、花瓣、扫描等，纯色不叠）、背景音乐独立成模块、右侧悬浮联系栏与微信 QQ 二维码上传、反馈入口回归右侧、外部文章导入与标签胶囊化
- `2.9.0`：前后台统一为「运维知识库」，首页改为文档索引，文章页新增目录、阅读进度、代码复制与上一篇/下一篇；集中修复投稿审核、评论父子状态、分类同步、SQLite 等待、真实 404、RSS 与旧主题兼容问题
- `1.0.0`：Python 3 标准库版本，代码与部署脚本在 `legacy/`
- `2.0.0`：Go 重写版，功能精简，Nginx + Go
- `2.1.0`：Go 完整版，补齐 1.0 的系统管理、运行日志、权限管理、批量授权、自动标签，并提供 **纯 Go 直连** 与 **Nginx 反代** 两套部署
- `2.2.0`：全站审计优化，缓存、异步访问日志、gzip、索引与唯一约束、同源校验、后台快捷面板与可访问性
- `2.2.7`–`2.2.20`：回收站、互动页与成功页、友链审核状态、主题可读性与右上角主题切换、访问日志分页与聚合分析、IP 黑白名单、两份手册重写、文章列表每页篇数与批量工具栏上移、友链弹层重排、写文章正文模板与格式规范、左栏近 30 天热门文章、旧文章编辑正文回填、右栏博客信息去底部日期说明、后台文章分页上一页/下一页、系统状态卡片重排、回收站保留策略自定义
- `2.2.21`：账号安全加固，首次登录强制改密、强密码策略、bcrypt 存储、FreeOTP 兼容 TOTP 双因素、一次性恢复码与 `off/admin/all` 管理员策略
- `2.2.22`：密码策略可在用户管理页自定义，支持最小长度、字符种类、用户名/弱密码片段禁用开关，改密页和账户安全页同步展示当前规则
- `2.2.23`：留言板自动识别 IP 属地，前台按省份/国家展示、后台显示城市和运营商；使用内嵌 IPv4 离线库，不调用外部接口，历史留言启动时自动回填
- `2.2.24`：左侧栏新增全国访问地图，按省份展示近 30 天公开页面访问次数，支持热力着色、Top 5、已访问地区明细和移动端折叠
- `2.2.25`：修复正文 Markdown 表格被安全过滤清洗的问题；左栏移除热门文章，只保留访问地图，并新增 `/visit-map` 独立大屏页面，列出全部 34 个省级地区访问次数
- `2.2.26`：独立访问地图页恢复左侧小地图预览，标记“当前页”且不再重复跳转；移动端完整页仍隐藏小地图，避免同一屏出现两份地图
- `2.2.27`：离线 IP 库支持后台配置更新源、定期检查、在线替换、上传、回滚与恢复内置库；外部库优先加载，损坏自动回退内置库，更新无需重新编译发布
- `2.2.28`：默认更新源切到 jsDelivr 加速的 ip2region 官方文件，解决国内服务器直连 GitHub raw 下载 11 MB 文件超时；下载超时放宽到 180 秒
- `2.3.2`：后台文章列表支持按分类筛选，分类管理显示各分类文章数
- `2.3.5`：访问地图支持国家/地区维度，桌面端可展开查看境外访问来源
- `2.3.6`：后台访问统计新增地域分布面板，按省份和国家汇总近 30 天访问
- `2.3.7`：新增定期自动备份，默认关闭，支持每天/每 3 天/每周和保留 3/7/14/30 份，含数据库一致性快照、上传文件与主题样式
- `2.3.8`：备份包包含 `.env`、端口、Nginx、systemd、TLS 等完整运行配置；新增整站恢复（上传校验、恢复前自动备份、重启后应用）和数据初始化（清空业务内容、保留账号与站点设置）
- `2.3.9`：整站恢复新增显式“同时恢复服务器配置”开关；配置写入前校验路径、端口、Nginx、systemd 和 TLS，应用失败自动回滚，成功后再次重启加载新的 `.env`
- `2.4.5`：恢复单篇文章“共享编辑权限”，作者或管理员可在编辑页添加/撤销授权；被授权者文章列表显示“共享”标记，可改正文、分类和下载资源，不能删除或继续授权
- `2.4.6`：页面底部信息重排为左联系 / 右备案版权两栏；文章编辑页新增「共享编辑（N）」跳转入口；NGINX 模板默认拒绝 IP 与未知域名，证书脚本支持预检、续期自检与 `SKIP_HTTPS=1` 先签后切
- `2.6.0`：后台可切「页面背景」（现代/科幻/二次元/商务/秀技术/纯色），与 6 套主题自动联动，纯 CSS 实现不加载图片
- `2.7.0`：新增「主题包」——后台上传 zip 安装第三方主题，可启用/停用/下载/删除；主题包只改外观（38 个 CSS 变量、附加样式），并可指定背景、联系方式与反馈入口版式，不碰模板不跑脚本，附带示例包与开发规范 [THEME.md](THEME.md)
- `2.8.2`：页脚新增联盟标识（默认筱站联盟），与备案号同行靠左，可在站点设置里开关、换图换链接，懒加载不影响首屏
- `2.8.3`：联盟标识图改为本站托管（默认图内置在程序里，可在后台上传替换），不再热链对方域名
- `2.8.0`：新增文章评论——游客免注册直接评论，昵称必填、邮箱选填且不公开；正文按纯文本存储与转义，支持一层回复、IP 属地展示、蜜罐与同 IP 限流；后台「运营 → 评论审核」可逐条或批量通过、驳回、删除，可选先审后发
- `2.5.1`：强制跳转增加「探测不可达仍开启」确认项，避免安全组回连失败时无法切换
- `2.5.0`：后台新增「域名与 HTTPS」，证书申请、443 启用、强制跳转与自动续签全部网页化，写配置自动备份回滚
- `2.4.8`：页脚重排——联系方式加大加粗更醒目，ICP/公安备案号另起一行居中，去掉重复的站点名版权行
- `2.4.7`：右侧栏「时间进度」改为当月日历、`标签云` 改为天气卡片（Open-Meteo 免密钥、缓存 30 分钟，城市与经纬度在站点设置里改）
- `2.4.4`：手册统一收进后台「帮助 → 手册中心」，前台导航和页面不再显示手册入口，旧 `/manual` 地址跳回首页；后台仍可切换使用、管理与部署三份手册及中英文
- `2.4.3`：补齐英文界面下的国家/地区名称映射，访问统计“境外访问来源”、留言属地、后台热门 IP 国家省市与运营商不再残留中文
- `2.4.2`：新增《使用手册》《管理手册》《部署手册》英文版，英文界面自动读取 `*.en.md`；中文版缺失英文文件时回退中文并提示
- `2.4.1`：新增《管理手册》，使用手册更新到 2.4.x；后台统一为“手册中心”，可看使用/管理/部署三份
- `2.4.0`：中英文切换补完，新增服务端界面翻译层，覆盖后台导航、菜单、表单、状态、提示和前台公共页面；文章正文、分类名、站点设置值等内容数据保持原文，不随语言切换翻译
- 变更记录见 [CHANGELOG.md](CHANGELOG.md)

## 两种部署形态

| 形态 | 公网入口 | Go 监听 | 适用 |
|---|---|---|---|
| 纯 Go 直连 | Go 直接监听 80/自定义端口 | `0.0.0.0:端口` | 单机、少一层依赖、后台可直接改端口 |
| Nginx 反代 | Nginx 监听 80/443 | `127.0.0.1:8080` | 需要 HTTPS、ACME、统一入口、后续多站点 |

两套都按 root 运行，后台 `/admin/system` 都能重启服务、扩容、查看日志；Nginx 版的“访问端口”会同步修改 Nginx `listen` 并 reload。

## 技术栈

- Go 1.24+，标准库 `net/http` + `html/template`
- SQLite：`modernc.org/sqlite`（纯 Go，CGO 关闭也能编译）
- Markdown：`github.com/yuin/goldmark`（GFM）+ `bluemonday` 清洗
- 单进程、单二进制；2C2G 足够。纯 Go 版直接监听对外端口，Nginx 版监听 `127.0.0.1:8080`
- 样式由 `static/style.css` 与 `static/themes.css`（深色 / 浅色 / 护眼米色三套主题）、`static/backgrounds.css`（11 套页面背景，含浅色适配）、`static/skins.css`（主题包版式）和 `static/kb.css`（运维知识库整站组件 + 背景动效层：动效跟背景走，不跟主题走）与 `static/bg/`（4 张压暗后的场景底图）组成；第三方主题包放在 `themes/<id>/`

## 目录结构

```
myblog-repo/
├── main.go              # 路由、静态资源、访问门禁、限流、访问日志
├── config.go            # 环境变量、Host 白名单、安全头、HTTP/HTTPS 启动
├── db.go                # SQLite schema/迁移/数据访问
├── auth.go              # 会话、登录、权限
├── render.go            # 模板与布局
├── front.go             # 前台页面、robots/sitemap/rss、文章评论区
├── comments.go          # 评论模型：状态、计数、单层回复归一、纯文本清洗
├── markdown.go          # GFM 渲染与摘要
├── admin_pages.go       # 后台页面
├── ipdb.go              # IP 库加载、校验、下载、备份、热替换与定期更新
├── admin_ipdb.go        # 后台 IP 地址库页面与更新/上传/回滚操作
├── actions.go           # 前后台写操作、上传、抓取、整站 tar.gz 备份
├── backup.go            # 文章 JSON 导入导出
├── templates/           # HTML 外壳（Go html/template）
├── skin.go              # 主题包引擎：清单解析、zip 安全安装、后台页、示例包
├── static/              # style.css / themes.css / backgrounds.css / skins.css / kb.css / uploads
├── data/                # 内置 IP 库、省级地图数据；运行时外部库在 data/ipdb/
├── deploy/
│   ├── env.sh           # 统一读取仓库根目录 .env
│   ├── install-go.sh    # 旧版合并安装入口
│   ├── install-direct.sh # 纯 Go 直连安装
│   ├── install-nginx.sh # Nginx 反代安装
│   ├── package-linux.sh # 生成含两份手册的发布包
│   ├── publish-release.sh # 构建并发布 GitHub Release
│   ├── deploy-release.sh  # 从 GitHub Release 下载并部署
│   ├── myblog.service   # systemd 单元
│   ├── myblog.env.example # 旧版运行时模板（兼容保留）
│   ├── build-linux.sh   # 交叉编译
│   ├── nginx/           # 指定域名 + 只允许域名访问
│   └── ssl/             # acme.sh 自动申请/续期
├── .env.example         # 部署 + 运行时配置模板
├── docs/                # 架构与迁移方案
├── legacy/              # 原 Python 版，仅作回滚参考
├── MANUAL.md            # 使用手册
├── MANUAL.en.md         # 使用手册英文版
├── ADMIN_MANUAL.md      # 管理手册
├── ADMIN_MANUAL.en.md   # 管理手册英文版
├── DEPLOY.md            # 部署运维手册
├── DEPLOY.en.md         # 部署手册英文版
├── THEME.md             # 主题包开发规范（上传格式、变量白名单、版式与校验）
├── THEME.en.md          # 主题包开发规范英文版
└── VERSION
```

## 本地构建

```bash
go mod tidy
go build ./...
```

Windows 本机运行：

```powershell
$env:MYBLOG_BASE_DIR = "D:\APPS\beimi\myblog-repo"
$env:MYBLOG_ADDR = "127.0.0.1:18080"
.\myblog.exe
```

Linux 静态二进制：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w" -o myblog-linux-amd64 .
```

## 部署

完整步骤、Nginx/HTTPS、升级回滚和排障见 [DEPLOY.md](DEPLOY.md)。

```bash
# 0. 本地部署配置（已被 .gitignore 忽略）
cp .env.example .env
vi .env

# 1. 构建并发布到 GitHub Release（也可直接推送 v* tag 交给 Actions）
bash deploy/publish-release.sh

# 2. 新装（二选一，读取 .env）
sudo bash deploy/install-direct.sh
sudo bash deploy/install-nginx.sh

# 3. 已有站点从 GitHub Release 一键升级
bash deploy/deploy-release.sh
```

安装脚本会创建 `/opt/myblog/{data,logs,backup,static/uploads}`，写入 `/opt/myblog/.env`，注册 root 的 `myblog.service`。Nginx 版应用监听 `127.0.0.1:8080`；直连版监听对外端口。已有 Python 1.0 数据可用 `deploy/migrate-1.0-to-2.0.sh` 迁移。

常用：

```bash
systemctl status myblog
systemctl restart myblog
journalctl -u myblog -f
tail -f /opt/myblog/logs/app.log
```

## 环境变量

| 变量 | 说明 |
| --- | --- |
| `MYBLOG_ADDR` | 监听地址，生产 `127.0.0.1:8080` |
| `MYBLOG_BASE_DIR` | 站点根目录，默认二进制所在目录 |
| `MYBLOG_DOMAIN` | 主域名，用于生成绝对链接、Host 校验 |
| `MYBLOG_ALLOWED_HOSTS` | 允许的 Host 列表，逗号分隔；为空时只允许回环 |
| `MYBLOG_BEHIND_PROXY` | `1` 表示信任 `X-Forwarded-*`，Nginx 后设为 1 |
| `MYBLOG_DB` / `MYBLOG_STATIC` / `MYBLOG_UPLOADS` | 数据库/静态/上传目录 |
| `MYBLOG_LOG_DIR` / `MYBLOG_BACKUP_DIR` | 日志/备份目录 |
| `MYBLOG_TLS_CERT` / `MYBLOG_TLS_KEY` | 可选，Go 直接终止 TLS 时使用 |
| `MYBLOG_AUTOTLS` | 预留开关；生产推荐 Nginx + acme.sh |
| `MYBLOG_DEPLOY_HOST` / `MYBLOG_DEPLOY_USER` / `MYBLOG_SSH_KEY` | GitHub Release 部署脚本使用的服务器、账号和私钥 |
| `MYBLOG_GITHUB_REPO` / `MYBLOG_RELEASE_TAG` | 发布/下载使用的 GitHub 仓库与版本 |
| `MYBLOG_REPLACE_ENV` | `1` 表示部署时用本地 `.env` 覆盖服务器 `.env` |

## 域名与 SSL

完整步骤见 [deploy/ssl/README.md](deploy/ssl/README.md)：

1. Nginx `default_server` 拒绝 IP / 未知域名；
2. 指定域名 HTTP 只放行 `/.well-known/acme-challenge/`，其余 301 到 HTTPS；
3. `acme.sh` 申请 Let's Encrypt ECC 证书；
4. `--install-cert` 注册 `nginx -t && systemctl reload nginx`，自动续期；
5. Go 应用层用 `MYBLOG_ALLOWED_HOSTS` 做第二道 Host 校验。

## 数据兼容

- 沿用原表名/字段：`posts/cats/links/friends/guestbook/link_apps/feedback/post_perms/access_log/ip_rules/settings/users/user_groups/sessions`，2.8.0 新增 `comments`（启动时自动建表，旧库无需手工迁移）
- 密码算法保持 `sha256("myblog$" + 明文)`，旧库可直接登录
- 启动时自动建表、补默认设置/分类/管理员/示例文章；已有设置不覆盖
- 文章正文同时支持 HTML 与 Markdown：`content_format=md` 时用 goldmark 渲染并清洗

## 默认账号

新库默认 `admin` / `Admin@12345`。**部署后立即在后台修改**；仓库公开前务必确认已改。

## 回滚

原 Python 版保留在 `legacy/`。回滚时停 `myblog`，把 `legacy/app.py` 放回 `/opt/myblog/app.py`，恢复 Python 的 systemd 单元与 `data/blog.db` 备份。两版共用同一个 SQLite 文件，切换前先备份。

## License

个人使用；第三方依赖遵循各自许可证。
