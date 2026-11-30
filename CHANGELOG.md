# 变更记录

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
