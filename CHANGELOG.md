# 变更记录

## 2.2.1 — 2026-11-30

- 前台右上角新增 GitHub 开源仓库入口，移动端自动收成图标

## 2.2.0 — 2026-11-30

全站审计后的性能、安全、交互与数据一致性优化；功能不减少，只做合并与增强。

- 性能：站点设置与首页汇总增加短 TTL 缓存，写设置/文章后立即失效；访问日志改为内存队列批量落库
- 性能：动态页面启用 gzip；补充文章、授权、链接、反馈等索引；编辑器相关页面不再重复查询下载项
- 数据：`post_perms` 增加 `(post_id,user_id)` 唯一索引，旧库自动去重；删除文章时同步清理授权关系
- 安全：后台所有写操作增加同源校验（Origin/Referer），Cookie 的 SameSite=Lax 保留
- 修复：编辑角色文章列表“全部”数量包含不可见文章；后台搜索补齐正文、分类、作者
- 修复：`/admin/import-posts` 跳转到不存在的备份标签页；清理后台占位死代码
- 交互：后台概览增加快捷操作、当前版本/部署模式、安全提醒；批量操作条固定可见
- 可访问性：补齐键盘焦点样式，支持 `prefers-reduced-motion`
- Nginx 安装模板启用 gzip；静态资源补充缓存头

## 2.1.0 — 2026-11-30

后台功能补齐与双部署形态。

- 服务改为 root 运行，后台恢复“系统与服务”：运行状态、端口修改、重启服务、根分区扩容
- 恢复“运行日志”：`logs/app.log` 落盘、轮转、保留天数、空间上限、手动/自动清理、最近日志查看
- 恢复完整“权限管理”：授权明细、撤销、按账号统计、整账号批量共享/转移署名
- 文章列表恢复批量授权，后台导航恢复分组、徽标、站点 Logo
- 站点设置恢复主题卡片、Logo 预览、`specific` 审核模式兼容旧的 `review_mode`
- 新增自动补标签（186 条规则，仅补空标签文章，更新前自动快照数据库）
- `sitemap.xml`、`rss.xml`、`robots.txt` 按实际部署地址生成，不再硬编码 https
- 新增纯 Go 直连版 `deploy/install-direct.sh` 与 Nginx 版 `deploy/install-nginx.sh`
- 新增 `deploy/upgrade-2.1.sh`，用于 2.0 → 2.1 原地升级

## 2.0.0 — 2026-11-30

Go 重写版，当前仓库主版本（线上 1.0 仍待切换）。

- 单二进制、单进程，SQLite 继续沿用，`CGO_ENABLED=0` 可交叉编译
- 保留原表结构和 `sha256("myblog$"+明文)` 密码算法，旧库可直接启动
- Markdown 落库：`content_md`、`content_format`，goldmark GFM + bluemonday 清洗
- 指定域名访问：应用层 Host 白名单 + Nginx `default_server`
- Nginx + `acme.sh`：Let's Encrypt 证书自动申请与续期
- 新增部署脚本 `deploy/install-go.sh`、systemd 单元、Nginx/SSL 配置
- Python 版移到 `legacy/`，仅作回滚参考

## 1.0.0 — 2026-11-27

Python 3 标准库版本。

- 纯 Python + SQLite，无第三方依赖
- 文章、分类、网盘下载项、友链、留言、反馈、访问统计
- 后台管理、用户与权限、整站迁移包、文章 JSON 导入导出
- `systemd` 服务 `myblog`，直接监听 `0.0.0.0:80`
- 代码与部署脚本归档在 `legacy/`
