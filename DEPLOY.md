# 部署与运维手册

> 本手册含默认管理员账号、权限配置与服务器命令，**只对管理员开放**：登录后访问 `/admin/manual`。
> 访客和编辑请看《使用手册》`/manual`。

## 一、部署

### 1. 目录结构

```
/opt/myblog/
├── app.py                 # 主程序：HTTP 服务 + 页面 + 接口
├── install.sh             # 一键部署/迁移：自动装 Python、注册 systemd、防火墙、健康检查
├── deploy.sh              # 兼容入口，调用 install.sh
├── VERSION
├── requirements.txt       # 无第三方依赖
├── static/style.css       # 布局与组件（颜色全部走 CSS 变量）
├── static/themes.css      # 6 套主题色板
├── data/blog.db           # SQLite：文章 / 下载项 / 用户 / 配置 / 友链 / 反馈
├── logs/app.log           # 运行日志（自动轮转）
├── logs/stderr.log        # 进程级异常输出
├── tools/import_tool.py   # 命令行批量导入
├── tools/pack_site.sh     # 整站打包
├── tools/dates_backfill.json
├── backup/                # 迁移包 / 导入前数据库快照
├── MANUAL.md              # 使用手册（/manual 同源）
├── DEPLOY.md              # 本手册（/admin/manual 同源）
├── README_RESTORE.md      # 还原说明
├── README.md
└── deploy.sh
```

### 2. 依赖与运行方式

- 只需要 `python3`（CentOS 7 自带 3.6.8 足够），**没有任何第三方库**
- root 直接监听 80，未用 Nginx；环境变量 `MYBLOG_HOST`（默认 `0.0.0.0`）、`MYBLOG_PORT`（默认 `80`）
- 端口读取顺序：`MYBLOG_PORT` → `data/port.conf` → `80`。后台「系统与服务」可以写 `data/port.conf`，保存后点「重启服务」才生效；`MYBLOG_PORT` 优先级更高，存在时会覆盖端口文件
- 前台/后台/手册共用同一套代码；登录会话写 `sessions` 表，默认单进程多线程运行，可在后台切换为多进程 + 多线程（2–8 个 worker）

### 3. systemd 单元

`/etc/systemd/system/myblog.service`：

```ini
[Unit]
Description=myblog (python stdlib)
After=network.target

[Service]
Type=simple
WorkingDirectory=/opt/myblog
ExecStart=/bin/sh -c "exec /usr/bin/python3 /opt/myblog/app.py >> /opt/myblog/logs/stderr.log 2>&1"
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

```bash
systemctl daemon-reload
systemctl enable --now myblog
systemctl status myblog
```

`bash /opt/myblog/deploy.sh` 已把这些步骤串好（装单元 + 启动 + 自检）。

### 4. 首次安装与升级

```bash
tar xzPf myblog.tar.gz -C /opt              # 覆盖代码
python3 -m py_compile /opt/myblog/app.py    # 语法自检，失败就别重启
systemctl restart myblog
```

- 升级不会动 `data/` 与 `logs/`，文章、账号、配置都保留
- 首次启动自动建表并跑一次性迁移，标记在 `settings`：`seed_v`、`dates_backfilled`、`dates_spread`、`friends_seeded`、`import_tags_clean`
- 迁移都是「跑一次就置标记」，别随手清标记（清了会重置对应数据，例如日期会被重新铺开）

### 5. 端口与防火墙

```bash
firewall-cmd --permanent --add-service=http && firewall-cmd --reload   # firewalld 已启用时
iptables -I INPUT -p tcp --dport 80 -j ACCEPT                          # 只在用 iptables 时
ss -lntp | grep :80
```

云主机还要在控制台安全组放行 80，否则本地 `curl` 通、公网打不开。

后台「系统与服务」也可直接改端口：保存会写 `data/port.conf`，点「重启服务」后 systemd 按新端口启动。改完必须同步放行云安全组和服务器防火墙对应 TCP 端口；要回到 80，删除该文件或写回 `80` 后重启即可。

### 6. 域名 + HTTPS（可选）

把端口改成 8080（`MYBLOG_PORT=8080` 或改 `app.py` 的 `PORT`），前面用 Nginx 反代：

```nginx
server {
    listen 80;
    server_name example.com;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
    }
}
```

证书用 `certbot --nginx` 即可。站点本身不绑定域名，换 IP、换域名都不改代码。

## 二、默认管理员与账号体系

### 1. 默认账号

| 项 | 值 |
|---|---|
| 用户名 | `admin` |
| 初始密码 | `Admin@12345` |
| 姓名 | 站长 |
| 角色 | `admin`（最高权限） |

**第一次登录后立刻改**：后台「账号安全」→ 当前密码 + 新密码（≥8 位）+ 确认，修改成功后该账号其它会话立即失效。
这个初始密码只应存在于你和本手册里，不要贴到公开页面、群聊、工单或截图。

### 2. 密码存储

`sha256("myblog$" + 明文)` 写入 `users.password`，库里没有明文；用户表在 `data/blog.db`，随整站备份一起迁移。

### 3. 角色与权限边界

| 角色 | 能做什么 | 不能做什么 |
|---|---|---|
| `admin` | 全部文章增删改、用户管理、站点设置、日志、反馈、友链、整站备份、文章批量授权 | —— |
| `editor` | 新增 / 修改 / 删除**自己署名**的文章及其下载项、导入文章；修改**被授权共享**的文章 | 看不到别人的文章列表；进不了设置 / 日志 / 备份 / 用户 / 友链 / 反馈 / 批量授权 |

后端用 `require_login()` 与 `require_admin()` 两级校验，配合 `can_manage_post()`（内容/下载项）、`can_own_post()`（授权名单/删除）对文章逐接口判权；越权请求写 `WARNING` 日志并跳回后台。

### 4. 忘记密码 / 管理员被锁定怎么办

优先用服务器侧 CLI（不在网页暴露管理员紧急重置入口）：

```bash
# 重置或创建管理员：密码、admin 角色、启用状态、失败计数与锁定时长一次恢复
python3 /opt/myblog/app.py reset-admin --username admin --password '新密码'

# 只解除登录失败锁定，不改密码和启用状态
python3 /opt/myblog/app.py unlock-admin --username admin
```

CLI 直接写数据库，**不需要重启服务**；如果浏览器还停在旧登录页，刷新后再登录即可。密码至少 8 位，命令里的单引号要保留，避免 shell 解释特殊字符。

方式二（还有别的管理员账号，且网页能登录）：让对方在 `/admin/users` 的「编辑用户」面板给你重置密码 / 解锁 / 恢复启用。

### 5. 登录失败自动锁定

- 默认：同一账号连续登录失败 **5 次**，临时锁定 **30 分钟**
- 管理员可在 `/admin/users` →「登录保护」修改次数（1–20）和时长（1–1440 分钟）
- 登录成功会清零失败计数和锁定时间；锁定只拦登录，不会踢掉已经登录的会话；「停用」才会立刻踢会话
- 管理员账号被锁死、网页进不去时，用上面的 `unlock-admin` 或 `reset-admin` 恢复

### 6. 安全建议

- 改掉默认密码，别用 `admin/admin`
- 别把 `/manual` 当成隐私页：它是公开的，管理员内容都在本手册（需要登录）
- 编辑账号按需开，离职或不用了就禁用（禁用会立刻踢掉该账号的会话）
- 想更严：可以在 Nginx 层只允许特定 IP 访问 `/admin`

## 三、用户与权限（`/admin/users`）

入口：后台「用户与权限」→「管理用户」，仅管理员可进。

1. 顶部「编辑用户」先下拉选择指定用户，再统一改姓名、密码（留空不动）、角色、用户组、启用/停用、投稿审核；锁定中的账号可勾选「清除登录失败锁定」
2. 「新增用户」填用户名（登录用，英文/数字）、姓名（会显示成文章作者）、初始密码（≥8 位）、角色、用户组、初始状态、是否需审核
3. 点「创建用户」，把用户名/密码给对方
4. 列表只保留状态展示和「编辑 / 启用 / 停用 / 解锁 / 删除」快捷操作，改密码和角色不再挤在每一行
5. 「登录保护」配置连续失败次数与锁定时长（默认 5 次 / 30 分钟）

规则：

- 删除用户**不删文章**（作者署名保留）
- 禁用会立刻让该账号已登录的会话失效
- 不能禁用 / 删除当前登录的自己，也不能把自己降级成编辑
- 老库升级：启动时给 `posts` 补 `author_id/author`，历史文章归到 `admin`，并用原 `settings.admin_pass` 哈希创建 `admin` 账号，原密码继续有效；同时给 `users` 补 `group_id`（默认 0 未分组），自动建 `user_groups` 表

### 7. 用户组（同组共享）

入口：`/admin/groups`（后台「账号」→「用户组」，仅管理员）。

- 用户组独立于 `admin/editor` 角色：组只负责「同组文章互相可见、可编辑」，不会把人升级成管理员
- 建组：填组名、备注、排序，保存后在用户管理的「编辑用户 / 新增用户」下拉里给账号选组
- 同组权限：同一**启用**组的成员，后台文章列表能看到组内所有成员署名的文章（作者名后标「同组」），能打开编辑页、改正文和下载项
- 不给所有权级操作：同组只能编辑，不能删除他人文章、不能改作者、不能管理「共享编辑授权」名单；这些仍只归作者本人 / 管理员
- 停用组：组内共享权限立即失效，成员关系和文章归属不变；重新启用后恢复
- 删除组：组内还有人时直接拒绝，提示先移出成员或设为「未分组」；组删掉后成员自动变未分组，文章不受影响
- 管理员拥有全站权限，不受用户组限制；单篇 `post_perms` 共享授权仍然可用，优先于用户组判断
- 运维查询：

```bash
# 看分组和人数
sqlite3 /opt/myblog/data/blog.db \
  "SELECT g.id,g.name,g.enabled,COUNT(u.id) FROM user_groups g \
   LEFT JOIN users u ON u.group_id=g.id GROUP BY g.id ORDER BY g.sort,g.id;"

# 把某人移出用户组
sqlite3 /opt/myblog/data/blog.db "UPDATE users SET group_id=0 WHERE username='alice';"
```

### 8. 文章级共享授权与批量授权

三档能力，全部落在同一张 `post_perms(post_id, user_id, granted_by, created_at)` 上：

| 场景 | 入口 | 谁可用 |
|---|---|---|
| 把**单篇**文章授权给别人一起编辑 | 文章编辑页底部「共享编辑权限」 | 作者本人、管理员 |
| 撤销单篇授权 | 同一区块表格里的「撤销」 | 作者本人、管理员 |
| 把**勾选的任意多篇**文章授权给指定账号 | 文章列表勾选后，在批量工具栏选「授权给」并点「批量授权」 | 仅管理员 |
| 把**某人的全部文章**批量授权 / 转移给别人 | `/admin/grant` | 仅管理员 |

按文章选择授权只增加 `post_perms` 编辑权，不改署名；已授权、作者本人、已删除的文章会自动跳过。整账号表单另支持转移署名。

`/admin/grant` 两种模式：

- **共享授权**（默认）：`author_id` 不变，给目标账号在这批文章上各插一条 `post_perms`，`granted_by` 记当前管理员；已有的不重复插
- **转移署名**（勾 `move_author`）：直接 `UPDATE posts SET author_id, author` 到目标账号，并删掉目标账号在这批文章上的 `post_perms`（已经是作者就不需要额外授权）；原作者的编辑权随之消失

权限判定：

- `can_manage_post(s, pid)`：admin 全通 → 作者 → 有 `post_perms` 记录 → 当前用户所在**启用**用户组与作者同组；控制编辑页、保存、下载项
- `can_own_post(s, pid)`：admin 或作者本人；控制「共享编辑权限」区块、`/admin/post/grant`、删除文章。同组关系不授予删除 / 改作者 / 管理授权名单

联动清理：删文章时 `DELETE FROM post_perms WHERE post_id=?`；删账号时按 `user_id` 与 `granted_by` 两列各清一次（他名下的文章保留）。

常见运维：

```bash
# 看某篇文章都授权给了谁
sqlite3 /opt/myblog/data/blog.db \
  "SELECT p.id,p.title,u.username,g.created_at FROM post_perms g \
   JOIN posts p ON p.id=g.post_id LEFT JOIN users u ON u.id=g.user_id ORDER BY p.id;"

# 某账号一共被授权了多少篇
sqlite3 /opt/myblog/data/blog.db \
  "SELECT user_id, COUNT(*) FROM post_perms GROUP BY user_id;"

# 紧急情况：清空全部共享授权（不动文章）
sqlite3 /opt/myblog/data/blog.db "DELETE FROM post_perms;" && systemctl restart myblog
```

注意：编辑被授权共享的文章时，署名保持原作者不变（保存逻辑取库里当前 `author_id`），不会因为编辑动作把作者抢走；被授权者受投稿审核约束（若该账号开了审核，他改完同样进「待审核」）。

## 四、投稿审核（草稿 → 管理员放行）

默认「编辑保存即发布」。开启后编辑保存的文章先变「待审核」，管理员处理后才上前台。

后台「站点设置」→ 投稿审核，三选一（存 `settings.review_mode`）：

| 模式 | 效果 |
|---|---|
| `off` 关闭（默认） | 编辑保存即发布 |
| `all` 全部审核 | 所有 `editor` 投稿都要审 |
| `specific` 仅指定人员 | 只有被勾了「需审核」的人要审 |

指定人员：`/admin/users` 每行有「设为需审核 / 设为免审核」按钮（字段 `users.need_review`），新增用户时也能勾。

流程：

1. 编辑保存（或导入）→ 列表显示黄色「待审核」，前台不可见
2. 文章列表该行点「通过」→ 立即发布；点「退回」→ 变回草稿
3. 管理员自己的文章不受审核限制
4. 顶部会提示「有 N 篇待审核文章」

### 文章列表分页与搜索

- 列表默认每页 20 篇（`ADMIN_PAGE_SIZE`），底部上一页 / 页码 / 下一页；越界与非法页码自动回落
- 搜索参数 `q`，同时匹配标题、摘要、正文、标签、分类、作者；`pg` 为页码，二者都保留在 URL
- 编辑角色的搜索和分页只在「自己的 + 被授权共享」的文章集合内进行
- 实现：`page_admin()` 先在权限范围内过滤关键词，再切片分页；`admin_pager_html()` 生成带 `q` 的分页条

### 多下载项批量录入与卡片展示

- 文章编辑页「下载项（可选）」改为可复制多行，`POST /admin/post/save` 用 `body_multi()` 读取重复的 `dl_name/dl_provider/dl_url/dl_code/dl_note`
- 保存时按行顺序追加到 `links`，名称为空跳过，单次最多 20 行；编辑已有文章同样走追加，旧记录不受影响
- 前台 `/post/<id>` 资源区改为卡片列表：显示「共 N 个」、网盘来源徽标、提取码、备注与下载按钮
- 新增 CSS：`.dlrows/.dlrow/.dlrow-top/.dlrow-no/.dlrow-del/.dladd`（后台），`.dls-count/.dl-main/.dl-title/.dl-provider/.dl-btn`（前台）

## 五、站点设置总览

`/admin` →「站点设置」（`POST /admin/settings`）。所有字段都会即时生效，保存后写日志。

| 字段 | 后台位置 | 作用 |
|---|---|---|
| `site_title` / `site_sub` | 站点设置 | 站名与副标题（左侧导航、页脚、`<title>`） |
| `contact_email / qq / wechat / other` | 站点设置 | 页脚联系方式，空的不显示，邮箱渲染成 `mailto:` |
| `friend_links` | 站点设置 | 页脚**补充**的纯文字友链（每行 `名称 | 链接`），可留空 |
| `page_size` | 分页与版式 | 每页文章数 8/10/12/15/20/30，默认 12 |
| `list_cols` | 分页与版式 | 列表版式 2 列 / 1 列，默认 2 |
| `default_theme` | 网站默认主题 | 访客首次打开的配色，`dark/light/sepia/night/ocean` |
| `feedback_on` | 反馈入口 | 是否显示反馈入口，`1/0` |
| `review_mode` | 投稿审核 | `off/all/specific` |

友链的**主配置**在独立页面 `/admin/friends`（见下一节）。

## 六、友链管理（`/admin/friends`）

入口：「站点设置」标题右侧「友链管理」按钮。

| 字段 | 说明 |
|---|---|
| 网站名称 | 必填，显示在 Logo 右侧 |
| 网址 | `https://…` 或裸域名 `example.com`（自动补 `http://`）；`javascript:` 等协议拒绝 |
| Logo 图片地址 | 可直接在下方选择图片上传（PNG/JPG/GIF/WebP，≤2MB），也可填图片外链 `https://…/logo.png` 或本站 `/static/xxx.png`；留空或加载失败自动退化成「首字母色块」 |
| 备注 | 名称下小字，留空显示域名 |
| 排序 | 小者靠前 |
| 在前台显示 | 取消勾选即从页脚消失，配置保留 |

- 数据表 `friends(id,name,url,logo,note,sort,enabled)`
- 页脚一行文字版友链，来自同一批数据
- 自己传 Logo：在「友情链接」表单里直接选择图片上传，自动保存到 `/static/uploads/`，不需要登录服务器；也可继续填外链或 `/static/` 路径
- 新增与更新写 `INFO` 日志，删除写 `WARNING`

## 七、反馈管理（`/admin/feedback`）

- 访客从左侧导航「反馈建议」或 `/feedback` 提交，字段：类型（suggest/bug/content/other）、内容（3–500 字）、联系方式（选填）
- 系统自动记录来源页面、时间、IP、UA；同 IP 30 秒限流
- 列表可按「全部 / 待处理」筛选，每条可「标记已处理 / 未处理」、删除
- 后台首页显示「待处理 N 条」
- 数据表 `feedback(id,kind,content,contact,page,ip,ua,created_at,handled)`
- 关闭入口只隐藏前台表单，已收数据保留

## 八、日志管理

后台「日志管理」面板可配置（settings 键）：

| 配置 | 键 | 默认 |
|---|---|---|
| 日志级别 | `log_level` | `INFO`（DEBUG/INFO/WARNING/ERROR） |
| 空间上限 | `log_max_mb` | 200 MB（整个 logs 目录） |
| 单文件轮转阈值 | `log_rotate_mb` | 10 MB（`app.log.1 ~ .9`） |
| 历史保留天数 | `log_keep_days` | 30 天 |
| 自动清理间隔 | `log_clean_interval` | 60 分钟 |

清理规则：先按天数删旧文件 → 再按总占用从旧到新删 → 仍超限则当前 `app.log` 只留最近一半。也可点「立即清理一次」。

`logs/stderr.log` 是进程级异常（含 systemd 重定向输出），排查启动失败先看它。

## 九、备份与迁移

### 1. 后台一键下载

「备份与迁移」提供三类操作：

| 操作 | 地址 | 产物 |
|---|---|---|
| 整站一键迁移包 | `GET /admin/backup` | `myblog-migrate-YYYYMMDD-HHMM.tar.gz`，程序 + 数据 + 安装脚本 |
| 导出全部文章 | `GET /admin/export/posts` | `myblog-posts-YYYYMMDD-HHMM.json`，文章 + 下载项 + 分类 |
| 导入文章 | `POST /admin/import-posts` | 上传 / 粘贴 JSON，合并 / 覆盖 / 追加 |

整站包内含 `app.py`、`static/`、`tools/`、`install.sh`、`deploy.sh`、`README*.md`、`VERSION`、`requirements.txt`、`data/blog.db`、`backup-manifest.json`、`迁移说明.txt`。

数据库用「`BEGIN IMMEDIATE` 拿写锁 → 复制文件 → `ROLLBACK`」做一致性快照，**不停服务**。

### 2. 命令行打包

```bash
bash /opt/myblog/tools/pack_site.sh
ls -lh /opt/myblog/backup/
```

### 3. 迁移到新服务器

```bash
tar xzPf myblog-migrate-20261127-1130.tar.gz -C /opt
bash /opt/myblog/install.sh
```

`install.sh` 自动检测并联网安装缺失的 Python3 / curl / tar / 防火墙，注册 systemd、放行端口、健康检查；容器环境可用 `MYBLOG_NO_SERVICE=1 MYBLOG_PORT=8080`。支持 `MYBLOG_DIR`、`MYBLOG_PORT`、`MYBLOG_SITE_TITLE` 覆盖。

文章、账号、配置、友链、反馈全在数据库里，随包带走；站点不依赖域名，管理员密码沿用原库。

### 4. 只恢复数据库

```bash
systemctl stop myblog
cp /opt/myblog/data/blog.db /opt/myblog/data/blog.db.bak
tar xzOf myblog-migrate-20261127-1130.tar.gz myblog/data/blog.db > /opt/myblog/data/blog.db
systemctl start myblog
```

### 5. 只搬文章

后台「导出全部文章 JSON」→ 新站「导入文章」：

- 合并：跳过同标题同日期的已有文章
- 覆盖同篇：更新同标题同日期文章及其下载项
- 追加：全部新增

导入前自动快照到 `backup/blog-before-import-时间.db`（保留 5 份）；事务失败回滚。

## 十、日常维护与排障

```bash
systemctl status myblog
systemctl restart myblog            # 重启服务；数据库里的登录会话按有效期保留
tail -f /opt/myblog/logs/app.log
du -sh /opt/myblog/data /opt/myblog/logs
ss -lntp | grep :80
systemctl list-units --failed
```

排查顺序：

1. `systemctl is-active myblog` —— 进程在不在
2. `tail -20 logs/stderr.log` —— 启动时崩没崩（语法错误、端口占用）
3. `ss -lntp | grep :80` —— 端口是否被别的程序占了
4. `grep -a ERROR logs/app.log | tail -5` —— 业务异常（注意 `-a`，日志里有控制字符时 grep 会当二进制）
5. 公网打不开但本机 `curl` 通 —— 安全组 / 防火墙

## 十一、数据库表结构

| 表 | 内容 |
|---|---|
| `posts` | 文章：标题、摘要、分类、正文、标签、`published`、`pending_review`、`created_at`、`author_id`、`author` |
| `links` | 下载项：`post_id`、名称、网盘、链接、提取码、备注、`sort`、`enabled` |
| `users` | 账号：用户名、密码哈希、姓名、`role`、`group_id`、`enabled`、`need_review`、`created_at`、`last_login`、`failed_count`、`locked_until`（epoch 秒） |
| `user_groups` | 用户组：`id`、`name`、`note`、`sort`、`enabled`、`created_at`；`users.group_id` 指向它，0 表示未分组 |
| `settings` | 键值配置（站点、日志、主题、分页、审核、反馈开关、一次性迁移标记） |
| `friends` | 友链：`name`、`url`、`logo`、`note`、`sort`、`enabled` |
| `feedback` | 反馈：`kind`、`content`、`contact`、`page`、`ip`、`ua`、`created_at`、`handled` |
| `post_perms` | 文章共享编辑授权：`post_id`、`user_id`、`granted_by`、`created_at`；`(post_id,user_id)` 唯一语义（插入前会查重） |
| `access_log` | 访问日志：`ip`、`method`、`path`、`status`、`referer`、`ua`、`note`、`created_at`；`ip` 与 `created_at` 有索引 |
| `ip_rules` | 黑白名单：`ip`（IP/通配/CIDR）、`mode`（`black`/`white`）、`note`、`enabled`、`expires_at`（空=永久）、`created_at` |
| `guestbook` | 留言：`name`、`contact`、`content`、`ip`、`ua`、`created_at`、`visible` |
| `link_apps` | 友链申请：`name`、`url`、`logo`、`note`、`contact`、`ip`、`ua`、`created_at`、`status` |
| `sessions` | 登录会话：`sid`、`uid`、`username`、`role`、`created_at`、`last_at`、`ip`、`ua` |

一次性迁移标记（都在 `settings`）：`seed_v`（示例文章版本）、`dates_backfilled`（原站日期补录）、`dates_spread`（日期打散）、`friends_seeded`（默认友链示例）、`import_tags_clean`（清除历史导入标签）。

## 十二、访问统计与安全策略（`/admin/access`）

入口：后台首页「访问统计与安全策略」→「打开访问统计」，仅管理员可进。

### 1. 记录了什么

每个页面 / 接口请求记一条 `access_log`：`ip`、`method`、`path`（含查询串，截 300 字）、`status`、`referer`、`ua`、`note`（拦截原因或「白名单 / 本机」）、`created_at`。

- **不记** `/static/` 下的 CSS 等静态文件，避免把一次浏览算成多次
- 统计页展示：累计访问、独立 IP、今日访问、被拦截次数、白名单放行次数；按天趋势条；Top10 IP（可一键拉黑/加白）、Top 路径（去掉查询串）、Top Referer、Top UA；访问日志默认聚合（IP + 路径 + 状态），显示次数、首次/最近和活跃天数，可切原始明细；两个视图均支持按 IP 或路径筛选，列表每页 20 条（聚合视图为 20 组）并可翻页
- 保留策略：默认 30 天 / 最多 50000 行，启动时裁剪一次、之后每 500 次访问裁剪一次；页面也可手动「按策略清理」或「清空」

### 2. 黑白名单

`ip_rules` 表，规则写法：

| 写法 | 含义 |
|---|---|
| `1.2.3.4` | 单个 IP |
| `1.2.3.*` 或 `1.2.3.` | 整个 /24 前缀 |
| `1.2.3.0/24` | CIDR 网段 |
| `2001:db8::/32` | IPv6 网段 |
| `*` | 全部（一般只用于临时全站封禁） |

优先级：**白名单 > 黑名单 > 安全策略**。

- 命中黑名单：直接 403（不进入任何页面逻辑），日志写 `黑名单拦截`
- 命中白名单：完全免疫黑名单与限流/路径拦截，只记一条访问（`note=白名单`）
- `127.0.0.1` / `::1` 永远放行并记 `本机`，方便在服务器上 `curl` 自测
- 规则可带「有效小时」，0 为永久；到期的临时规则不会再生效，可在页面「清理已过期规则」批量删

### 3. 安全策略

| 策略 | 默认 | 行为 |
|---|---|---|
| 可疑路径拦截 | 开 | 命中 `/.env`、`/.git`、`/wp-admin`、`/phpmyadmin`、`../`、`/actuator`、`/solr/`、`/jmx-console` 等扫描特征 → 403，并自动临时封禁该 IP 60 分钟 |
| 限流 | 120 次/分钟/IP | 60 秒滑动窗口超阈值 → 403，并按「超限自动封禁（分钟，默认 10）」写一条临时黑名单 |

两个开关、阈值、封禁时长、保留天数都在同一页「安全策略」里改，存 `settings`：`access_on`、`sec_on`、`sec_block_paths`、`sec_rate`、`sec_ban_min`、`access_keep_days`、`access_max_rows`、`trust_proxy`。

`trust_proxy` 默认关：只有前面挂了 Nginx 且 `proxy_set_header X-Forwarded-For` 时才开，否则客户端可以伪造该头绕过限流。反代场景下 `client_address` 全是 127.0.0.1，不开这个开关就统计不到真实 IP。

实现要点（改代码时注意）：

- 关口在 `Handler.access_gate()`，`do_GET` / `do_POST` 第一行调用；返回 False 就不再进路由
- 规则缓存 15 秒（`ip_rules_cached`），增删改后主动失效，所以后台改完最多 15 秒生效
- 限流计数在内存 `RATE_HITS`（进程内，重启清零），只保留最近 60 秒
- 拦截页是独立极简 HTML（`forbidden()`），不加载主题与导航，避免给扫描器更多信息

### 4. 常用运维

```bash
# 某 IP 最近都访问了什么
sqlite3 /opt/myblog/data/blog.db \
  "SELECT created_at,path,status,note FROM access_log WHERE ip='1.2.3.4' ORDER BY id DESC LIMIT 20;"

# 当前所有生效规则
sqlite3 /opt/myblog/data/blog.db \
  "SELECT ip,mode,note,expires_at FROM ip_rules WHERE enabled=1 ORDER BY id;"

# 命令行直接拉黑 / 解封（后台页面同样能做）
sqlite3 /opt/myblog/data/blog.db \
  "INSERT INTO ip_rules (ip,mode,note,enabled,expires_at,created_at) VALUES ('1.2.3.4','black','手工封禁',1,'','2026-01-01 00:00:00');"
sqlite3 /opt/myblog/data/blog.db "DELETE FROM ip_rules WHERE ip='1.2.3.4';"

# 统计每天访问量
sqlite3 /opt/myblog/data/blog.db \
  "SELECT substr(created_at,1,10) d, COUNT(*) FROM access_log GROUP BY d ORDER BY d DESC LIMIT 14;"
```

注意：**别把自己常用的出口 IP 拉黑**（否则连后台都进不去）；确实锁死了，用服务器命令行删规则即可，页面与命令都改同一张表。

## 十三、已知坑（踩过并修好的）

- **中文跳转**：`redirect()` 的 `Location` 头带中文会 `UnicodeEncodeError`，统一用 `quote()` 编码
- **CentOS 7 的 sqlite 老**：不支持 `INSERT ... ON CONFLICT`，配置一律「先 SELECT 再 UPDATE/INSERT」
- **python3.6 没有 `Connection.backup()`**：一致性快照改成「拿写锁 + 复制文件」
- **多进程下不能把会话只放内存**：已改成 `sessions` 表 + 每进程缓存；限流计数仍按 worker 各自维护，极端并发下同一 IP 的实际额度会按 worker 数放宽
- **设置保存只生效一半**：曾因 `/admin/settings` 处理器漏接 `require_admin()` 返回值却用了未定义变量，触发 `UnboundLocalError`；已修。若再出现「保存后部分不生效」，先看日志末尾有没有这条异常
- **日期全堆同一天**：导入文章默认用导入时间，靠 `dates_backfilled` + `dates_spread` 两次一次性迁移修正；想让某篇回真实日期，改编辑页「发布日期」即可（不需要动标记）

