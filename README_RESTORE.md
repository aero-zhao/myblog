# 一键迁移 / 还原说明

迁移包文件名形如 `myblog-migrate-20261127-1630.tar.gz`，内容包括：

- `app.py`：完整博客程序
- `static/`：前台与后台样式
- `tools/`：外部文章导入、日期补录、打包脚本
- `data/blog.db`：在线一致性快照，含文章、下载项、分类、用户、站点配置与管理员密码
- `install.sh` / `deploy.sh`：一键安装脚本
- `VERSION`、`requirements.txt`、`README.md`、`MANUAL.md`、`DEPLOY.md`
- `backup-manifest.json`、`迁移说明.txt`

## 新服务器还原

要求：root、能访问外网、云安全组放行目标端口。

```bash
# 1. 上传迁移包到服务器，例如 /root/myblog-migrate.tar.gz
# 2. 解压到 /opt（会得到 /opt/myblog）
tar xzPf /root/myblog-migrate.tar.gz -C /opt

# 3. 一键安装
bash /opt/myblog/install.sh
```

安装脚本会自动：

1. 检查并联网安装 Python 3（apt / dnf / yum / microdnf / apk；都没有时用 uv 下载独立 Python）
2. 检查 `tar`、`curl`
3. 创建 `data/`、`logs/`、`backup/` 并修正权限
4. 注册 systemd 服务（容器无 systemd 时退回 nohup 后台启动）
5. 放行 firewalld / ufw 端口，处理自定义端口的 SELinux
6. 启动并循环健康检查，失败时打印最近日志
7. 输出前台与后台地址

默认端口 80：

```bash
bash /opt/myblog/install.sh
# http://服务器IP/
# http://服务器IP/admin
```

换端口：

```bash
MYBLOG_PORT=8080 bash /opt/myblog/install.sh
```

换目录：

```bash
MYBLOG_DIR=/data/myblog MYBLOG_PORT=8080 bash /opt/myblog/install.sh
```

新站换标题（其余数据保留）：

```bash
MYBLOG_SITE_TITLE="新的运维博客" bash /opt/myblog/install.sh
```

## 容器 / 无 systemd 环境

```bash
MYBLOG_NO_SERVICE=1 MYBLOG_PORT=8080 bash /opt/myblog/install.sh
```

停止：`kill $(cat /opt/myblog/myblog.pid)`

## 只迁移文章

后台「备份与迁移」→「导出全部文章 JSON」，在新站同页面上传 JSON 导入。

- 合并：跳过同标题同日期的已有文章（推荐）
- 覆盖同篇：更新同标题同日期文章，并替换其下载项
- 追加：全部作为新文章导入

导入前会自动保存数据库快照到 `backup/blog-before-import-时间.db`，保留最近 5 份。

## 迁移后检查

```bash
systemctl status myblog
curl -I http://127.0.0.1/
tail -n 30 /opt/myblog/logs/app.log
```

- 管理员密码沿用原数据库；忘记可在新服务器按 `DEPLOY.md` 重置。
- 若首页能开但外网打不开，检查云厂商安全组和本机防火墙。
- 若 80 端口被 Nginx/Apache 占用，先停占用服务，或改用 `MYBLOG_PORT=8080` 并在 Nginx 反代。
