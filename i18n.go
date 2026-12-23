package main

import (
	"regexp"
	"strings"
)

// uiEN contains exact Chinese interface labels used by both the public site and
// the admin area. Article text, site settings and other user data are never
// matched wholesale; only interface strings listed here are translated.
var uiEN = map[string]string{
	// Admin navigation and groups
	"内容": "Content", "账号": "Account", "运营": "Operations", "站点": "Site", "帮助": "Help",
	"文章管理": "Posts", "写文章": "New post", "导入文章": "Import posts", "分类管理": "Categories",
	"回收站": "Trash", "用户管理": "Users", "用户组": "Groups", "权限管理": "Permissions",
	"账户安全": "Account security", "反馈建议": "Feedback", "留言板": "Guestbook",
	"评论审核": "Comment review", "文章评论": "Post comments", "评论先审后发": "Review comments first",
	"评论显示属地": "Show comment region", "评论说明": "Comment description",
	"同 IP 评论间隔（秒，0 不限制）": "Interval per IP (seconds, 0 = off)",
	"文章评论的通过、驳回与删除":      "Approve, reject and delete post comments",
	"友链申请": "Link requests", "友情链接": "Friend links", "访问统计": "Analytics",
	"站点设置": "Site settings", "IP 地址库": "IP database", "系统与服务": "System & services",
	"域名与 HTTPS": "Domain & HTTPS", "主题包": "Themes",
	"运行日志": "Logs", "备份与迁移": "Backup & migration", "部署手册": "Deployment guide",
	"查看前台 ↗": "View site ↗", "看前台": "View site", "退出登录": "Sign out",
	"管理员": "Administrator", "编辑": "Editor", "站长 · 管理员": "Owner · Administrator",
	"admin（站长）": "admin (owner)", "概览": "Overview", "系统服务": "System services",

	// Admin page titles and subtitles
	"文章、访问与站点状态":      "Posts, traffic and site status",
	"已删除文章可恢复；到期自动清理": "Deleted posts can be restored; expired items are purged automatically",
	"下载资源": "Downloads", "为文章挂载网盘下载项": "Attach cloud-drive downloads to posts",
	"前台左侧分类与文章归档": "Front sidebar categories and post archives",
	"友链管理":        "Friend links", "右上角友链下拉与友链申请": "Friend links dropdown and applications",
	"访客提交的问题与建议":     "Questions and suggestions from visitors",
	"访客留言与联系方式":      "Visitor messages and contact details",
	"审核通过的申请会自动加入友链": "Approved applications are added automatically",
	"用户与权限":          "Users & permissions", "管理员与编辑账号": "Administrator and editor accounts",
	"按组管理账号":               "Manage accounts by group",
	"站点信息、主题、安全与开关":        "Site info, theme, security and toggles",
	"上传、启停与预览第三方主题":        "Upload, activate and preview third-party themes",
	"访问量、聚合分析、日志与黑白名单":     "Traffic, aggregates, logs and IP rules",
	"整站包与文章 JSON":          "Full-site archive and post JSON",
	"生产部署、Nginx、SSL 与排障":   "Production, Nginx, SSL and troubleshooting",
	"从外部 URL 抓取":           "Fetch from an external URL",
	"日志级别、轮转、保留与清理":        "Log levels, rotation, retention and cleanup",
	"文章共享授权、撤销、统计与批量交接":    "Post sharing, revocation, statistics and bulk handover",
	"一个账号名下的文章，一次性交接给另一个人": "Move all posts from one account to another in one step",
	"修改密码": "Change password", "首次登录或管理员重置后必须修改": "Required after first login or an admin reset",
	"密码强度、FreeOTP 双因素与恢复码": "Password strength, FreeOTP 2FA and recovery codes",
	"运行状态、端口、重启、扩容与日志":     "Runtime status, ports, restart, disk expansion and logs",
	"服务正在重启":               "Service restarting", "约 6 秒后由 systemd 接管": "systemd takes over in about 6 seconds",
	"编辑文章": "Edit post", "一次性恢复码": "Recovery codes",

	// Shared buttons and actions
	"保存": "Save", "保存设置": "Save settings", "保存文章": "Save post", "保存用户": "Save user",
	"保存策略": "Save policy", "保存端口": "Save port", "保存密码策略": "Save password policy",
	"保存日志配置": "Save log settings", "保存自动备份设置": "Save backup settings",
	"保存更新配置": "Save update settings", "保存保留策略": "Save retention policy",
	"删除": "Delete", "返回": "Back", "返回列表": "Back to list", "返回首页": "Back home",
	"取消": "Cancel", "关闭": "Close", "搜索": "Search", "筛选": "Filter", "重置": "Reset",
	"清空": "Clear", "全选": "Select all", "全部": "All", "全部分类": "All categories",
	"批量发布": "Publish selected", "批量下架": "Unpublish selected", "移入回收站": "Move to trash",
	"批量授权": "Bulk grant", "批量授权目标账号": "Bulk grant target", "授权目标账号": "Grant target",
	"打开批量授权": "Open bulk grant", "立即备份一次": "Back up now", "添加": "Add",
	"新建": "New", "新建分类": "New category", "导入": "Import", "导出": "Export",
	"下载": "Download", "登录": "Sign in", "提交": "Submit", "提交反馈": "Submit feedback",
	"提交留言": "Submit message", "提交申请": "Submit request", "恢复": "Restore",
	"彻底删除": "Delete permanently", "查看": "View", "详情": "Details", "确认": "Confirm",
	"操作": "Actions", "开启": "Enable", "启用": "Enable",

	// Tables and fields
	"标题": "Title", "分类": "Category", "作者": "Author", "状态": "Status", "日期": "Date",
	"时间": "Time", "大小": "Size", "名称": "Name", "类型": "Type", "角色": "Role",
	"备注": "Notes", "来源": "Source", "属地": "Region", "次数": "Views", "用户 ID": "User ID",
	"网址": "URL", "邮箱": "Email", "昵称": "Nickname", "联系方式": "Contact",
	"标签": "Tags", "代码": "Code", "方法": "Method", "路径": "Path",
	"请求": "Request", "客户端": "Client", "最后访问": "Last visit", "累计访问": "Total views",
	"独立 IP": "Unique IPs", "热门页面": "Top pages", "访问趋势": "Traffic trend",
	"聚合分析": "Aggregated", "原始明细": "Raw details", "生效规则": "Active rules",
	"添加规则": "Add rule", "清理已过期规则": "Clean expired", "清空访问日志": "Clear access logs",
	"拉黑": "Block", "加白": "Allow", "拉黑（禁止访问）": "Block (deny access)",
	"加白（免疫策略）": "Allow (bypass)", "把当前 IP 加入白名单": "Add current IP to allowlist",
	"测试 IP": "Test IP", "查询归属地": "Look up region",
	"有效小时（0=永久）": "Valid hours (0 = permanent)", "有效期": "Expires",
	"黑 / 白": "Block / Allow", "IP 黑白名单": "IP allow/blocklist",
	"按 IP 或路径筛选": "Filter by IP or path",
	"按所选时间区间统计。IP 行可直接拉黑或加白。": "Stats for the selected range. Block or allow an IP directly from its row.",
	"白名单优先": "Allowlist takes priority", "始终放行。": "Always allowed.",
	"当前区间没有公开页面访问记录。": "No public page visits in this range.",
	"7 天": "7 days", "30 天": "30 days", "今天": "Today", "内网": "Internal",
	"被拦截": "Blocked", "暂无来源": "Unknown source", "来源站点": "Referrer",
	"访客留言": "Visitor messages", "留言": "Message", "反馈": "Feedback", "申请": "Request",
	"用户": "User", "组": "Group", "权限": "Permissions", "角色权限": "Roles & permissions",
	"当前密码": "Current password", "新密码": "New password", "确认新密码": "Confirm new password",
	"用户名": "Username", "密码": "Password", "当前管理员密码": "Current admin password",
	"可选": "Optional", "必填": "Required", "备注（可选）": "Notes (optional)",

	// Status and common empty states
	"已发布": "Published", "草稿": "Draft", "待审核": "Pending", "待处理": "Pending",
	"已处理": "Handled", "已通过": "Approved", "已拒绝": "Rejected",
	"暂无文章": "No posts", "暂无数据": "No data", "暂无记录": "No records",
	"暂无标签": "No tags", "暂无分类": "No categories", "还没有任何 IP 规则": "No IP rules yet",
	"没有找到匹配的记录": "No matching records", "已启用": "Enabled", "已关闭": "Disabled",
	"成功": "Success", "失败": "Failed", "未知": "Unknown",

	// Admin overview
	"今日访问": "Views today", "主题、联系与安全策略": "Theme, contact and security",
	"快照、JSON 导入导出": "Snapshots, JSON import and export",
	"后台操作说明":       "Admin guide", "安全提醒": "Security notice",
	"检测到管理员账号仍在使用初始密码，请尽快到“账户安全”修改。":                   "The admin account is still using its initial password. Change it in Account security.",
	"当前是 Go 直连模式，应用端口直接对外；公网部署建议改用 Nginx 反代并启用 HTTPS。": "The app is exposed directly in Go mode. Use an Nginx reverse proxy with HTTPS for public deployments.",
	"快捷操作": "Quick actions", "数据备份": "Data backup", "日志级别与清理": "Log levels and cleanup",
	"端口、重启、磁盘扩容": "Ports, restart and disk expansion",
	"授权关系与账号统计":  "Grant relationships and account stats", "权限总览": "Permissions overview",
	"日志、聚合与黑白名单": "Logs, aggregates and IP rules",
	"自动补标签":      "Auto-tag",

	// Backup and restore
	"整站备份": "Full-site backup", "整站备份包": "Full-site archive",
	"下载整站迁移包": "Download full-site archive", "导出文章 JSON": "Export posts JSON",
	"上传并校验恢复包": "Upload and validate archive", "数据恢复": "Data restore",
	"从整站备份包恢复": "Restore from a full-site archive", "初始化数据": "Initialize data",
	"恢复包校验通过，请确认后执行恢复": "Archive validated. Confirm to start the restore.",
	"已有恢复包，请先确认或取消":    "Confirm or cancel the existing restore first.",
	"初始化内容数据":          "Initialize content", "保留账号与站点设置": "Keep accounts and site settings",
	"同时清空上传文件": "Also clear uploaded files", "确认文字": "Confirmation text",
	"备份文件": "Backup file", "本地保留份数": "Local copies to keep", "执行频率": "Frequency",
	"每天": "Daily", "每周": "Weekly", "每 3 天": "Every 3 days",
	"开启定期自动备份": "Enable scheduled backups", "管理员可控，默认关闭": "Admin-controlled, off by default",
	"首次开启后立即执行": "Runs immediately after first enabling", "自动备份": "Automatic backup",
	"上次备份：": "Last backup:", "｜ 下次约：": "｜ Next: ", "｜ 结果：": "｜ Result: ",
	"下载包含 SQLite 一致性快照、上传文件、主题样式、.env/端口/Nginx/systemd/TLS 配置的迁移包；不含日志。": "Includes a consistent SQLite snapshot, uploads, theme styles and .env/port/Nginx/systemd/TLS config; logs are excluded.",
	"备份包含 SQLite 一致性快照、上传文件、主题样式与运行配置，不含访问日志和运行日志。开启后保存在服务器":             "Includes a consistent SQLite snapshot, uploads, theme styles and runtime config. Access and runtime logs are excluded. Stored on the server under ",
	"，首次执行最长约 5 分钟。": ", the first run may take up to 5 minutes.",
	"初始化前会自动生成一份当前状态备份；如果误操作，可从自动备份中恢复。上传文件默认保留，避免误删文章图片。":                                "A backup is created before initialization. Uploaded files are kept by default to avoid deleting post images.",
	"清空文章（含回收站）、文章下载链接、留言、友链申请、反馈、访问日志；保留管理员/用户、用户组、站点设置、分类、友情链接和 IP 规则。":                 "Clears posts (including trash), download links, messages, link requests, feedback and access logs. Admin/users, groups, site settings, categories, friend links and IP rules are kept.",
	"支持本程序导出的 JSON；按标题与创建时间合并，重复不新增。":                                                     "Accepts JSON exported by this app; merged by title and creation time, duplicates are skipped.",
	"恢复会覆盖数据库、上传文件和主题样式，并在执行前自动备份当前状态。包内数据库中的账号密码、站点设置和自动备份设置也会一并恢复，请确认记得备份包的管理员密码。备份包中的": "Restore replaces the database, uploads and theme styles, and backs up the current state first. Accounts, site settings and backup settings from the archive are restored too. Make sure you know the archive's admin password. Files under ",
	"默认只用于人工核对；只有在上方显式勾选“同时恢复服务器配置”时才会自动覆盖。建议在维护窗口执行。":                                    "are for manual review by default; server config is overwritten only when the option above is checked. Run this during a maintenance window.",
	"同时恢复服务器配置（.env、端口、Nginx、systemd、TLS）":                                                "Also restore server config (.env, ports, Nginx, systemd, TLS)",
	"包内服务器配置：": "Server config in archive: ", "有": "Yes", "无": "No",
	"重启并恢复": "Restart and restore", "取消恢复": "Cancel restore",

	// Settings and security
	"站点信息": "Site information", "站点标题": "Site title", "站点副标题": "Site subtitle",
	"站点简介": "Site description", "站点 Logo": "Site logo", "默认主题": "Default theme",
	"每页文章数": "Posts per page", "页脚信息": "Footer", "备案号": "ICP number",
	"公安备案号": "Police registration", "反馈入口": "Feedback access", "留言板开关": "Guestbook",
	"友链申请开关": "Link requests", "访问地图开关": "Visitor map", "站内搜索": "Site search",
	"安全策略": "Security policy", "登录锁定策略": "Login lockout policy",
	"失败次数": "Failed attempts", "锁定时长": "Lockout duration", "会话时长": "Session lifetime",
	"密码策略": "Password policy", "最小长度": "Minimum length",
	"必须包含大写字母": "Must contain uppercase", "必须包含小写字母": "Must contain lowercase",
	"必须包含数字": "Must contain a number", "必须包含特殊字符": "Must contain a symbol",
	"不强制（账号可自愿绑定）":  "Optional (users may opt in)",
	"强制绑定（未绑定不能登录）": "Required (must bind before login)",
	"双因素": "Two-factor", "恢复码": "Recovery codes", "未绑定": "Not bound", "已绑定": "Bound",
	"当前规则：12–128 位，必须包含大写字母、小写字母、数字、特殊字符，不能包含空格，不能包含用户名，不能使用常见弱密码。修改后立即生效，不追溯已有密码。": "Current policy: 12–128 characters with upper/lowercase letters, digits and a symbol; no spaces, username or common weak passwords. Changes apply immediately and are not retroactive.",
	"12–128 位，必须包含大写字母、小写字母、数字、特殊字符，不能包含空格，不能包含用户名，不能使用常见弱密码":                       "12–128 characters with upper/lowercase letters, digits and a symbol; no spaces, username or common weak passwords",
	"对新建、重置与自助改密生效": "Applies to new, reset and self-service passwords",

	// System
	"运行状态": "Runtime status", "服务状态": "Service status", "版本": "Version",
	"运行时长": "Uptime", "监听地址": "Listen address", "启动时间": "Started at",
	"数据目录": "Data directory", "重启服务": "Restart service", "磁盘扩容": "Expand disk",
	"检查更新": "Check for updates", "更新配置": "Update settings", "保存后需点重启服务生效；改端口后还要放行云安全组 / 防火墙。": "Save, then restart the service. If the port changes, allow it in the cloud security group / firewall.",
	"应用监听": "App listens on", "对外端口": "Public port", "访问端口（1–65535）": "Access port (1–65535)",
	"纯 Go 直连": "Direct Go", "纯 Go 直连 ｜ 对外端口": "Direct Go ｜ public port",
	"二进制内置（随程序编译）": "Embedded in binary", "定期获取与更新源": "Update source",
	"当前 IP 地址库": "Current IP database", "当前环境缺少 findmnt，无法读取根分区": "findmnt is unavailable; cannot read the root partition",
	"磁盘：无法读取": "Disk: unavailable", "当前占用": "Used",
	"存储空间": "Storage", "文件系统": "Filesystem", "状态：": "Status: ",
	"当前生效：": "Active: ", "当前来源": "Current source",

	// Admin editor and download links
	"写新文章": "Write new post", "正文已填入默认模板，按格式规范替换即可": "The body is pre-filled with the default template; replace it using the format guide",
	"支持 Markdown、标签与多条下载资源": "Markdown, tags and multiple download resources",
	"发布日期": "Publish date", "摘要": "Summary", "正文格式": "Body format",
	"Markdown（推荐）": "Markdown (recommended)", "正文格式规范": "Body format guide",
	"Markdown 常用写法与推荐结构": "Common Markdown and recommended structure", "展开 / 收起": "Expand / collapse",
	"Markdown 常用写法": "Common Markdown", "步骤": "Steps", "1. 第一步": "1. First step",
	"列表": "List", "- 要点": "- Key point", "加粗": "Bold", "**重点内容**": "**Important**",
	"行内代码": "Inline code", "`命令`": "`command`", "代码块": "Code block", "链接": "Link", "图片": "Image",
	"推荐正文结构": "Recommended structure", "背景 → 操作步骤 → 配置示例 → 验证结果 → 注意事项": "Context → Steps → Configuration → Verification → Notes",
	"标题从": "The title starts at", "开始，页面标题已由上方「标题」字段生成。": "the page title comes from the Title field above.",
	"命令行、配置和报错放进代码块，并标明语言（bash、yaml、json 等）。": "Put commands, configuration and errors in code blocks and label the language (bash, yaml, json, etc.).",
	"图片先上传到本站，再用": "Upload images to the site first, then use", "引用。": "to embed them.",
	"切换到 HTML 时只粘贴可信内容，不要包含": "When switching to HTML, paste trusted content only; do not include", "正文": "Body",
	"下载项 1": "Download 1", "删除本行": "Remove row", "网盘": "Cloud drive", "请选择网盘": "Select a cloud drive",
	"百度网盘": "Baidu Netdisk", "阿里云盘": "Aliyun Drive", "夸克网盘": "Quark Drive", "123云盘": "123 Drive",
	"115网盘": "115 Drive", "迅雷云盘": "Thunder Drive", "天翼云盘": "Tianyi Drive", "UC网盘": "UC Drive",
	"移动云盘": "Mobile Cloud", "微云": "Weiyun", "蓝奏云": "Lanzou Cloud", "直链下载": "Direct link", "其他": "Other",
	"尚未执行": "not yet", "日志": "Logs", "已是最新，SHA256 未变化": "Already up to date; SHA256 unchanged",
	"按分类筛选": "Filter by category", "搜索标题、摘要、正文、标签；可先选分类": "Search title, summary, body or tags; optionally pick a category first",
	"主题": "Theme", "资源": "Files",
	"用逗号分隔": "Comma-separated", "查看该分类全部文章": "View all posts in this category",
	"新增留空": "Leave blank when adding", "新增必填；编辑留空不改": "Required when adding; leave blank to keep unchanged",
	"https://github.com/用户名/仓库": "https://github.com/user/repo", "https:// 或 /static/...": "https:// or /static/...",
	"FreeOTP 绑定二维码": "FreeOTP binding QR code", "输入“初始化”": "Type “initialize”",
	"例：扫描器 / 公司出口 IP": "e.g. scanner / office egress IP", "例如 8.8.8.8 / 114.114.114.114": "e.g. 8.8.8.8 / 114.114.114.114",
	"Markdown：## 标题、1. 步骤、代码块、- 列表；新文章已填入默认模板，可直接替换。": "Markdown: ## headings, 1. steps, code blocks, - lists. New posts start with a default template you can replace.",
	"提取码": "Access code", "排序": "Order", "+ 添加下载项": "+ Add download",

	// Admin users and security
	"用户列表": "Users", "审核": "Review", "最近登录": "Last login", "站长": "Owner", "免审": "Auto-approved",
	"切换状态": "Toggle status", "新增 / 编辑用户": "New / edit user", "显示名": "Display name", "未分组": "Ungrouped",
	"需要投稿审核": "Requires post review",
	"新增账号、管理员重置密码后，该账号首次登录必须先修改密码；新密码按当前策略校验，可在下方调整。": "New accounts and accounts whose password was reset must change it at first login. New passwords follow the policy below.",
	"最小长度（8–64 位）": "Minimum length (8–64)", "禁止包含用户名": "Reject username in password",
	"禁止常见弱密码片段": "Reject common weak password fragments", "FreeOTP 双因素策略": "FreeOTP two-factor policy",
	"强制范围": "Enforcement scope", "所有管理员必须绑定": "All administrators must bind",
	"所有后台账号必须绑定": "All admin accounts must bind",
	"选择“必须绑定”后，尚未绑定的账号登录成功后会先进入账户安全页绑定 FreeOTP，不能访问其他后台页面。支持 FreeOTP 扫码或手动密钥，算法 TOTP / SHA1 / 6 位 / 30 秒。": "When required, unbound accounts are sent to Account security to bind FreeOTP before accessing any other admin page. FreeOTP QR or manual keys are supported: TOTP / SHA1 / 6 digits / 30 seconds.",
	"锁定时长（分钟）": "Lockout duration (minutes)", "管理员策略": "Administrator policy",
	"未强制，可自愿绑定": "Optional, users may bind voluntarily", "修改登录密码": "Change login password",
	"FreeOTP 双因素": "FreeOTP two-factor", "TOTP / SHA1 / 6 位 / 30 秒": "TOTP / SHA1 / 6 digits / 30 seconds",
	"用 FreeOTP 扫描二维码": "Scan the QR code with FreeOTP", "手动输入密钥": "Enter the key manually",
	"FreeOTP 操作：添加账户 → 扫描二维码；无法扫码时选择手动输入，粘贴上面的密钥。": "In FreeOTP: add an account → scan the QR code, or choose manual entry and paste the key above.",
	"输入 FreeOTP 当前 6 位动态码完成绑定":                     "Enter the current 6-digit FreeOTP code to finish binding",
	"验证并启用": "Verify and enable", "账号：": "Account: ", "类型：基于时间": "Type: time-based",

	// Admin settings
	"副标题": "Subtitle", "建站日期": "Site launch date", "首页站长自述": "Owner introduction on the home page",
	"默认主题（前台与后台共用）": "Default theme (shared by site and admin)", "深色": "Dark",
	"页面背景（随主题自动配色，切换主题时背景同步变化）": "Page background (auto-tinted by theme; follows theme switching)",
	"背景只作用于底层页面，卡片、正文与表格仍是原来的底色，不影响可读性；访问者在前台右上角切换深色/浅色/护眼等主题时，背景会自动换成与该主题相配的色调。": "The background only paints the bottom layer; cards, text and tables keep their own colors, so readability is unaffected. When a visitor switches theme (dark / light / sepia…) in the top-right, the background re-tints to match.",
	"深蓝夜色，代码与表格都清楚": "Deep blue night; code and tables stay clear",
	"浅色": "Light", "干净白底，信息密度更高": "Clean white background with higher density",
	"暖白": "Warm white", "米白纸面 + 墨绿强调，长时间阅读最舒服": "Warm paper with green accents; comfortable for long reading",
	"护眼米色": "Eye-care beige", "米黄底色，长时间阅读不刺眼": "Beige background; easy on the eyes",
	"纯黑": "Pure black", "纯黑底，OLED 屏省电、夜里不晃眼": "Pure black; saves OLED power and is easy at night",
	"深海青": "Deep teal", "深青底色，冷色调，偏技术风": "Deep teal, cool and technical",
	"每页篇数": "Posts per page", "列表版式": "List layout", "双列": "Two columns", "单列": "Single column",
	"联系邮箱": "Contact email", "微信": "WeChat", "其他联系方式": "Other contact",
	"ICP 备案号": "ICP number", "ICP 链接": "ICP link", "公安备案链接": "Police registration link",
	"GitHub 仓库地址（留空隐藏右上角入口）": "GitHub repository URL (leave blank to hide the header link)",
	"页脚联盟标识": "Footer webring badge", "联盟标识链接": "Webring badge link", "联盟标识图片": "Webring badge image",
	"联盟标识图片地址": "Webring badge image URL",
	"上传联盟标识图片": "Upload webring badge",
	"当前使用的是内置标识图（/static/union-badge.png）。": "Using the built-in badge image (/static/union-badge.png).",
	"联盟标识在页脚底部靠左，与备案号同一行；图片按原比例显示，建议宽度 140px 左右、深色背景也清晰。留空链接时只显示图片不可点击。默认图片内置在程序里，也可用下面的上传框替换（保存到本站 /static/uploads/，不再引用外站图片）。": "The webring badge sits at the bottom left of the footer, on the same line as the ICP filing number, and keeps the image aspect ratio; roughly 140px wide reads best on a dark background. Leave the link empty to show the image only. A default image is built into the binary; use the upload field below to replace it (stored under /static/uploads/ on your own site, no external image).",
	"右上角友链补充（每行 名称 | 链接）":           "Extra friend links (one per line: name | URL)",
	"下载网盘选项（每行一个；文章编辑时下拉选择，留空恢复默认）": "Download drive options (one per line; leave blank for defaults)",
	"回收站保留天数（0 表示不自动清理，默认 30 天）":    "Trash retention days (0 = never auto-delete; default 30)",
	"投稿审核": "Post review", "全部编辑": "All editors", "仅指定人员": "Selected users only",
	"会话有效期（分钟）": "Session lifetime (minutes)", "无操作超时（分钟，0 关闭）": "Idle timeout (minutes; 0 = off)",
	"留言显示属地": "Show region on messages",
	"提交成功后返回首页（秒，0 表示不自动返回）": "Return home after submit (seconds; 0 = stay)",
	"留言板说明": "Guestbook description", "友链申请说明": "Link request description",
	"反馈建议说明": "Feedback description", "可疑路径拦截": "Block suspicious paths",
	"信任反代 X-Forwarded-For": "Trust proxy X-Forwarded-For", "限流（次/分钟/IP）": "Rate limit (requests/min/IP)",
	"超限封禁（分钟）": "Block duration after limit (minutes)", "访问日志保留天数": "Access log retention days",
	"站点 Logo 上传": "Site logo upload", "站点 Logo 地址": "Site logo URL",
	"当前未设置图片 Logo，使用站点标题首字作为默认标识。": "No image logo is set; the first character of the site title is used instead.",

	// Admin system, logs, categories, permissions, trash
	"运行模式": "Run mode", "对外地址": "Public address", "点击在新窗口打开": "Open in a new window",
	"仅本机 / Nginx 转发": "Localhost / Nginx proxy", "进程 PID": "Process PID", "内存 RSS": "RSS memory",
	"已运行": "Uptime", "数据库：": "Database: ", "日志：": "Logs: ", "访问端口与服务": "Access port and service",
	"根分区容量": "Root partition", "根分区：": "Root partition: ", "未识别": "Not detected",
	"检测并扩容文件系统": "Detect and expand filesystem", "日志级别 INFO": "Log level INFO",
	"最近清理 尚未执行": "Last cleanup: not yet", "打开运行日志": "Open logs",
	"日志配置": "Log configuration", "日志级别": "Log level", "空间上限（MB）": "Space limit (MB)",
	"单文件轮转阈值（MB）": "Rotation threshold (MB)", "历史保留天数": "Retention days",
	"自动清理间隔（分钟）": "Auto-clean interval (minutes)", "立即清理一次": "Clean up now",
	"超过空间上限时先删最旧的历史文件；仍超限则对当前 app.log 只保留末尾一半内容。": "When over the limit, delete the oldest log files first; if still over, keep only the second half of app.log.",
	"日志文件": "Log files", "文件": "File", "最后修改": "Last modified", "最近 300 行": "Last 300 lines",
	"分类列表": "Categories", "文章": "Posts", "描述": "Description", "切换": "Toggle",
	"新增 / 编辑分类": "New / edit category", "新增友链": "New friend link", "Logo 外链": "External logo URL",
	"文章总数": "Total posts", "已被授权文章": "Shared posts", "授权关系": "Grants", "编辑账号": "Editor accounts",
	"把某个账号名下的全部文章一次性共享给另一个人，或连同署名一起转移。": "Share all posts from one account with another person, or transfer them together with authorship.",
	"授权明细": "Grant details", "最近 300 条": "Latest 300", "授权人": "Grantor", "被授权人": "Grantee",
	"暂无授权记录": "No grants yet", "新增单篇授权": "Grant a single post", "文章 ID": "Post ID",
	"添加授权": "Add grant", "只增加对方的编辑权，不改变文章署名。": "Adds edit permission only; authorship is unchanged.",
	"按账号统计": "By account", "自己文章": "Own posts", "已隐藏": "Hidden",
	"从 URL 导入文章": "Import posts from URL", "文章 URL（每行一个）": "Post URLs (one per line)",
	"默认分类": "Default category", "直接发布": "Publish immediately", "开始导入": "Start import",
	"抓取网页正文并转为 Markdown；复杂页面可能只保留主要段落。": "Fetch page content and convert it to Markdown; complex pages may keep only the main paragraphs.",
	"回收站文章": "Trashed posts", "删除文章先进入这里，可恢复": "Deleted posts arrive here and can be restored",
	"自定义保留天数（0 表示永久保留，最多 3650 天）": "Retention days (0 = keep forever; max 3650)",
	"删除后先进入回收站；到期任务每 30 分钟检查一次，超过保留天数的文章自动永久删除。修改策略不会立即删除现有文章，只影响后续到期判断。": "Deleted posts enter Trash. A cleanup job runs every 30 minutes and permanently deletes expired posts. Policy changes affect future expiry checks only.",
	"删除时间": "Deleted at", "剩余": "Remaining", "回收站是空的": "Trash is empty", "清空回收站": "Empty trash",
	"离线 IP 库版本、定期更新与回滚": "Offline IP database version, updates and rollback",
	"内置库": "Built-in database", "文件路径": "File path", "文件大小": "File size", "数据日期": "Data date",
	"上游提交": "Upstream commit", "加载时间": "Loaded at", "最近检查": "Last checked", "尚未检查": "Not checked yet",
	"最近结果": "Last result", "启用定期检查并自动替换": "Enable scheduled checks and automatic replacement",
	"检查间隔（小时，6–720）": "Check interval (hours, 6–720)", "更新源（HTTPS）": "Update source (HTTPS)",
	"立即检查并更新": "Check and update now", "检查并更新": "Check and update", "上传 .xdb": "Upload .xdb",
	"IP 库文件（最大 64 MB）": "IP database file (max 64 MB)", "校验并替换": "Validate and replace",
	"回滚与恢复": "Rollback and recovery", "恢复内置库": "Restore built-in database",
	"留言属地重算": "Recompute message regions", "重算历史留言属地": "Recompute historical message regions",

	// Remaining admin labels
	"发布": "Publish", "重置2FA": "Reset 2FA", "导入文章 JSON": "Import posts JSON",
	"12–128 位，必须包含大写字母、小写字母、数字、特殊字符，不能包含空格，不能包含用户名，不能使用常见弱密码。": "12–128 characters with uppercase, lowercase, digits and symbols; no spaces, no username, and no common weak passwords.",
	"使用手册": "User manual", "管理手册": "Admin manual", "手册中心": "Manual center", "手册": "Manuals",
	"使用、管理与部署说明": "User, admin and deployment guides", "后台操作与内容管理": "Admin operations and content management", "访客、编辑与前台功能": "Visitor, editor and front-end guide", "安装、升级、服务器运维与排障": "Installation, upgrades, server operations and troubleshooting",
	"Go 直连": "Direct Go", "Markdown / 标签 / 下载资源": "Markdown / tags / downloads",
	"每页": "Per page", "篇": "posts", "选": "Sel.",
	"保留策略": "Retention policy", "被授权文章": "Shared posts", "简介": "Description",
	"Logo 上传": "Logo upload", "说明": "Description", "新增 / 编辑用户组": "New / edit group",
	"留言属地与访问地图使用的 IPv4 离线库。内置库随二进制发布；外部库放在": "IPv4 database used by message regions and the visitor map. The built-in database ships with the binary; an external database is read from",
	"，启动时优先加载，损坏会自动回退内置库。":                  "and loaded first at startup; a corrupt file falls back to the built-in database.",
	"默认通过 jsDelivr 加速源读取 ip2region 官方仓库，国内下载通常更快；也可以换成 GitHub raw 或自建 HTTPS 镜像。只允许 HTTPS，禁止本机、内网 IP 字面地址。自动检查每 30 分钟判断一次是否到期，下载后先校验再原子替换。": "By default it reads the official ip2region repository through jsDelivr, which is usually faster in China. GitHub raw or a self-hosted HTTPS mirror also works. Only HTTPS is allowed; localhost and private IP literals are rejected. Expiry is checked every 30 minutes, and downloads are validated before atomic replacement.",
	"使用上面已保存的更新源。若服务器返回 304 或 SHA256 未变化，不写文件、不重启。":                  "Uses the saved update source. If the server returns 304 or the SHA256 is unchanged, no file is written and the service is not restarted.",
	"适合内网镜像或手工拿到新库时使用。上传后会校验文件、备份旧库并热替换，不需要重启服务。":                    "Use this for an internal mirror or a manually obtained database. The file is validated, the old database backed up and replaced hot without restarting.",
	"暂无外部库备份。上传或在线更新成功后会先备份旧文件，最多保留 8 份。":                            "No external database backups yet. Successful uploads or online updates back up the old file and keep up to 8 copies.",
	"IP 库更新后，访问地图会自动按新库统计；留言板保存的是提交时的属地，旧留言不会自动变化。需要时可按当前库重算全部历史留言。": "After an update, the visitor map uses the new database automatically. Guestbook entries keep the region recorded at submission; recompute historical entries if needed.",
	"次": "views", "个": "", "只统计页面与接口请求，不含": "Counts page and API requests only, excluding",
	"静态文件；被拦截的请求也计入。": "static files; blocked requests are also counted.",
	"地域分布": "Regions", "和": "and", "查看前台地图": "View visitor map",
	"访问最多的 IP": "Top IPs", "已折叠为系统与浏览器标签；鼠标悬停可看完整 UA。": "Collapsed to OS and browser labels; hover to see the full UA.",
	"访问日志": "Access logs", "聚合视图": "Aggregated view", "下一页": "Next page",
	"状态 403 = 被黑名单、限流或可疑路径拦截。聚合视图会合并重复请求并去掉": "Status 403 = blocked by the allow/blocklist, rate limit or a suspicious path. Aggregated view merges duplicate requests and removes",
	"查询串；需要逐条核对时切到原始明细。":                     "query strings; switch to raw details for entry-by-entry checks.",
	"按策略清理旧日志": "Clean old logs by policy", "IP / 网段": "IP / subnet",
	"支持单个 IP、前缀通配（": "Supports a single IP, prefix wildcard (", "）、IPv4 网段（": "), IPv4 subnet (",
	"）和": ") and", "条黑名单、": " blocklisted, ", "条白名单；已过期": " allowed; expired ",
	"条。": " entries.", "：命中白名单的 IP 不受黑名单与安全策略影响；可疑路径和限流会自动写入带到期时间的临时黑名单。当前访问 IP：": ": allowlisted IPs bypass the blocklist and security policy; suspicious paths and rate limits create temporary blocklist entries with an expiry. Current IP:",
	"上次恢复：": "Last restore: ", "恢复完成": "Restore completed",
	"成功（手动）：": "Success (manual): ", "｜ 状态：": "｜ Status: ", "｜ 版本：": "｜ Version: ",
	"｜ 应用监听": "｜ app listens on", "｜ 文件系统：": "｜ filesystem: ",

	// Domain & HTTPS page
	"证书申请、443 启用与自动续签都在这里": "Issue certificates, enable 443 and manage renewal here",
	"证书与端口状态":              "Certificate and port status", "站点域名": "Site domain",
	"HTTPS 状态": "HTTPS status", "证书": "Certificate", "证书文件": "Certificate files",
	"签发机构": "Certificate authority", "自动续签": "Auto renewal", "443 探测": "443 probe",
	"第一步：申请证书": "Step 1: Issue the certificate", "第二步：启用 HTTPS": "Step 2: Enable HTTPS",
	"申请证书": "Issue certificate", "安装到 Nginx": "Install to Nginx", "立即续签": "Renew now",
	"启用 HTTPS": "Enable HTTPS", "重新生成 443 配置": "Regenerate 443 config",
	"关闭 HTTPS": "Disable HTTPS", "修复自动续签": "Repair auto renewal",
	"回退到 HTTP": "Revert to HTTP", "最近一次操作": "Last action",
	"未启用（只有 80 端口）": "Disabled (port 80 only)", "已启用 443 监听": "443 listener enabled",
	"尚未安装证书": "No certificate installed", "未安装": "Not installed",
	"未找到 acme.sh（需在服务器执行 curl https://get.acme.sh | sh）": "acme.sh not found (run curl https://get.acme.sh | sh on the server)",
	"未检测到自动续签任务":                                         "No auto-renewal job detected",
	"未找到配置文件":                                            "Config file not found", "可连接": "reachable", "不可达": "unreachable",
	"把 80 端口全部 301 跳到 HTTPS": "Redirect all port 80 traffic to HTTPS",

	// Front-end form errors and notices
	"需要管理员权限": "Administrator permission required", "设置已保存": "Settings saved",
	"标题不能为空": "Title is required", "文章不存在": "Post not found", "无权编辑这篇文章": "You cannot edit this post",
	"已保存": "Saved", "已创建": "Created", "批量授权需要管理员并选择目标账号": "Administrator permission and a target account are required for bulk grants",
	"只有管理员可以审核": "Only administrators can review", "审核状态已更新": "Review status updated",
	"已提交审核": "Submitted for review", "文章已不在待审核列表": "This post is no longer pending review",
	"部分操作失败，请刷新后重试": "Some operations failed. Refresh and try again.", "读取 JSON 文件失败": "Could not read the JSON file",
	"批量操作完成": "Bulk action complete", "批量授权完成": "Bulk permissions granted",
	"无权删除": "You cannot delete this", "已移入回收站": "Moved to Trash", "已恢复到文章列表": "Restored to posts",
	"已永久删除": "Permanently deleted", "回收站保留策略已更新": "Trash retention updated", "回收站已清空": "Trash emptied",
	"已撤销授权": "Grant revoked", "已授权": "Granted", "已新增": "Added", "已删除": "Deleted", "已切换": "Toggled",
	"名称和网址必填": "Name and URL are required", "名称必填": "Name is required",
	"已删除用户，其文章保留": "User deleted; posts kept", "已切换账号状态": "Account status updated",
	"用户名必填": "Username required", "锁定策略已保存": "Lockout policy saved", "已更新": "Updated",
	"记录不存在": "Record not found", "未知操作": "Unknown action", "规则状态更新失败": "Could not update rule status",
	"规则不存在": "Rule not found", "规则状态已更新": "Rule status updated", "规则删除失败": "Could not delete rule",
	"规则已删除": "Rule deleted", "过期规则清理失败": "Could not clean expired rules",
	"新增用户必须填写密码": "A password is required for a new user", "不能操作当前登录账号": "You cannot modify the signed-in account",
	"保存失败：用户名可能已存在":           "Could not save: the username may already exist",
	"已保存；新增账号或重置密码后，首次登录必须改密": "Saved; new accounts and reset passwords must change on first sign-in",
	"只有管理员可以管理分类":             "Only administrators can manage categories", "只有管理员可以管理用户": "Only administrators can manage users",
	"只有管理员可以管理用户组": "Only administrators can manage groups", "只有管理员可以修改": "Only administrators can make this change",
	"只有管理员可以授权": "Only administrators can grant access", "只有管理员可以配置 IP 规则": "Only administrators can configure IP rules",
	"提交过于频繁，请稍后再试":                   "Too many submissions. Please try again later.",
	"内容长度需在 3–500 字之间":               "Content must be between 3 and 500 characters.",
	"保存失败":                           "Could not save. Please try again.",
	"同一 IP 60 秒内只能留言一次":              "You can leave one message per minute from the same IP.",
	"昵称必填，内容 3–500 字":                "Nickname is required; content must be 3–500 characters.",
	"同一 IP 60 秒内只能提交一次":              "You can submit once per minute from the same IP.",
	"网站名称和网址必填，网址只收 http/https 或裸域名": "Site name and URL are required; only http/https URLs or bare domains are accepted.",
	"用户名或密码错误":                       "Incorrect username or password",
	"请输入用户名和密码":                      "Enter your username and password",
	"账号或 IP 已被临时锁定，请稍后再试":            "Account or IP temporarily locked. Try again later.",
	"登录已失效，请重新登录":                    "Your session expired. Please sign in again.",
	"账号已被禁用":                         "This account is disabled.",
	"请先完成首次密码修改":                     "Please complete the first-time password change.",
	"密码不符合策略要求":                      "Password does not meet the policy requirements.",
	"两次输入的密码不一致":                     "The two passwords do not match.",
	"新密码不能与旧密码相同":                    "The new password must differ from the old one.",
	"验证码已过期，请刷新页面重试":                 "The code expired. Refresh and try again.",
	"动态码不正确，请确认手机时间自动同步后重试":          "Incorrect code. Make sure your phone time is set automatically, then try again.",
	"启用失败，请重试":                       "Could not enable. Please try again.",
	"请先启用 FreeOTP":                   "Enable FreeOTP first.",
	"生成失败，请重试":                       "Could not generate. Please try again.",
	"管理员策略要求当前账号必须启用 FreeOTP，不能自行解绑": "Administrator policy requires FreeOTP on this account; you cannot unbind it yourself.",
	"操作失败，请重试":                       "Operation failed. Please try again.",
	"没有权限":                           "Permission denied",
	"参数错误":                           "Invalid request",
	"未找到":                            "Not found",
}

var uiENPatterns = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`^共 (\d+) 篇$`), `$1 posts`},
	{regexp.MustCompile(`^共 (\d+) 篇 · 每页 (\d+) 篇$`), `$1 posts · $2 per page`},
	{regexp.MustCompile(`^共 (\d+) 条$`), `$1 entries`},
	{regexp.MustCompile(`^共 (\d+) 个$`), `$1 items`},
	{regexp.MustCompile(`^(\d+) 篇$`), `$1 posts`},
	{regexp.MustCompile(`^(\d+) 份$`), `$1 files`},
	{regexp.MustCompile(`^(\d+) 条$`), `$1 entries`},
	{regexp.MustCompile(`^(\d+) 个$`), `$1`},
	{regexp.MustCompile(`^(\d+) 次$`), `$1 views`},
	{regexp.MustCompile(`^(\d+) 次 · 近 30 天$`), `$1 views · 30 days`},
	{regexp.MustCompile(`^(\d+) 篇文章 · (\d+) 个分类 · 最近更新 (.+)$`), `$1 posts · $2 categories · updated $3`},
	{regexp.MustCompile(`^第 (\d+) / (\d+) 页 · 每页 (\d+) 篇$`), `Page $1 / $2 · $3 per page`},
	{regexp.MustCompile(`^第 (\d+) / (\d+) 页 · 每页 (\d+) 条 · 共 (\d+) 条$`), `Page $1 / $2 · $3 per page · $4 entries`},
	{regexp.MustCompile(`^约 (\d+) 分钟读完$`), `About $1 min read`},
	{regexp.MustCompile(`^(\d+) 秒后自动返回首页$`), `Returning home in $1 seconds`},
	{regexp.MustCompile(`^(\d+) 个已收录友站$`), `$1 sites`},
	{regexp.MustCompile(`^(\d+) 条公开留言$`), `$1 public messages`},
	{regexp.MustCompile(`^(\d+) 篇文章$`), `$1 posts`},
	{regexp.MustCompile(`^(\d+) 个分类$`), `$1 categories`},
	{regexp.MustCompile(`^(\d+) 天$`), `$1 days`},
	{regexp.MustCompile(`^(\d+) 分钟$`), `$1 min`},
	{regexp.MustCompile(`^(\d+) 个友站$`), `$1 sites`},
	{regexp.MustCompile(`^(\d+) 条白名单；已过期`), `$1 allow entries; expired`},
	{regexp.MustCompile(`^第 (\d+) / (\d+) 页$`), `Page $1 / $2`},
	{regexp.MustCompile(`^(\d+) 天后自动永久删除$`), `Auto-deleted after $1 days`},
	{regexp.MustCompile(`^对外端口 (.+)$`), `Public port $1`},
	{regexp.MustCompile(`^(\d+) 秒$`), `$1 sec`},
	{regexp.MustCompile(`^第 (\d+) / (\d+) 页 · 每页 (\d+) 条$`), `Page $1 / $2 · $3 per page`},
	{regexp.MustCompile(`^区间内共 (\d+) 条原始记录；第 (\d+) / (\d+) 页，每页 (\d+) 条。$`), `$1 raw entries; page $2 / $3, $4 per page.`},
	{regexp.MustCompile(`^数据库：(.+) ｜ 日志：(.+)（(.+)，保留 (\d+) 天）$`), `Database: $1 ｜ Logs: $2 ($3, kept $4 days)`},
	{regexp.MustCompile(`^日志级别 (.+) ｜ 总占用 (.+) ｜ 最近清理 尚未执行$`), `Log level $1 ｜ using $2 ｜ last cleanup: not yet`},
	{regexp.MustCompile(`^当前占用 (.+) ｜ 文件 (\d+) 个 ｜ 最近清理 尚未执行$`), `Using $1 ｜ $2 files ｜ last cleanup: not yet`},
	{regexp.MustCompile(`^日志级别 (.+) ｜ 总占用 (.+) ｜ 最近清理 (.+)$`), `Log level $1 ｜ using $2 ｜ last cleanup: $3`},
	{regexp.MustCompile(`^(.+ ｜ .+ ｜ )恢复完成$`), `${1}Restore completed`},
	{regexp.MustCompile(`^密码不符合当前策略：(.+)$`), `Password does not meet the current policy: $1`},
	{regexp.MustCompile(`^已从备份 (.+) 恢复数据，配置恢复=(true|false)$`), `Restored from backup $1; config restored=$2`},
	{regexp.MustCompile(`^自动备份完成：(.+)$`), `Automatic backup completed: $1`},
	{regexp.MustCompile(`^账号：(.+) 类型：基于时间 TOTP 算法 (.+) (\d+) 位 (\d+) 秒$`), `Account: $1 · TOTP ($2) · $3 digits · $4 seconds`},
	{regexp.MustCompile(`^账号：(.+)[\p{Zs}\s]*类型：基于时间 TOTP[\p{Zs}\s]*算法 (.+)[\p{Zs}\s]*(\d+) 位[\p{Zs}\s]*(\d+) 秒$`), `Account: $1 · TOTP ($2) · $3 digits · $4 seconds`},
	{regexp.MustCompile(`^v([\w.\-]+) · Go 直连$`), `v$1 · Direct Go`},
	{regexp.MustCompile(`^(Log level .+ ｜ using .+ ｜ last cleanup: )尚未执行$`), `${1}not yet`},
	{regexp.MustCompile(`^(Using .+ ｜ \d+ files ｜ last cleanup: )尚未执行$`), `${1}not yet`},
	{regexp.MustCompile(`^(.*last cleanup: )尚未执行$`), `${1}not yet`},
	{regexp.MustCompile(`^共 (\d+) 条，当前显示全部$`), `$1 entries, all shown`},
	{regexp.MustCompile(`^当前占用 (.+) ｜ 文件 (\d+) 个 ｜ 最近清理 (.+)$`), `Using $1 ｜ $2 files ｜ last cleanup: $3`},
	{regexp.MustCompile(`^成功（手动）：(.+)$`), `Success (manual): $1`},
	{regexp.MustCompile(`^成功（恢复前）：(.+)$`), `Success (pre-restore): $1`},
	{regexp.MustCompile(`^上次恢复：(.+)$`), `Last restore: $1`},
	{regexp.MustCompile(`^(\d+) 条黑名单、$`), `$1 blocklisted, `},
}

var placeEN = map[string]string{
	"北京": "Beijing", "天津": "Tianjin", "河北": "Hebei", "山西": "Shanxi", "内蒙古": "Inner Mongolia",
	"辽宁": "Liaoning", "吉林": "Jilin", "黑龙江": "Heilongjiang", "上海": "Shanghai", "江苏": "Jiangsu",
	"浙江": "Zhejiang", "安徽": "Anhui", "福建": "Fujian", "江西": "Jiangxi", "山东": "Shandong",
	"河南": "Henan", "湖北": "Hubei", "湖南": "Hunan", "广东": "Guangdong", "广西": "Guangxi",
	"海南": "Hainan", "重庆": "Chongqing", "四川": "Sichuan", "贵州": "Guizhou", "云南": "Yunnan",
	"西藏": "Tibet", "陕西": "Shaanxi", "甘肃": "Gansu", "青海": "Qinghai", "宁夏": "Ningxia",
	"新疆": "Xinjiang", "台湾": "Taiwan", "香港": "Hong Kong", "澳门": "Macao",
	"未识别": "Unknown", "内网": "Internal", "未知": "Unknown", "中国": "China",

	"美国": "United States", "日本": "Japan", "韩国": "South Korea", "新加坡": "Singapore",
	"英国": "United Kingdom", "德国": "Germany", "法国": "France", "加拿大": "Canada",
	"澳大利亚": "Australia", "俄罗斯": "Russia", "印度": "India", "巴西": "Brazil",
	"荷兰": "Netherlands", "瑞士": "Switzerland", "瑞典": "Sweden", "马来西亚": "Malaysia",
	"泰国": "Thailand", "越南": "Vietnam", "菲律宾": "Philippines", "印度尼西亚": "Indonesia",
	"比利时": "Belgium", "伊朗": "Iran", "阿根廷": "Argentina", "以色列": "Israel",
	"蒙古": "Mongolia", "塞舌尔": "Seychelles", "阿联酋": "United Arab Emirates",
	"沙特阿拉伯": "Saudi Arabia", "土耳其": "Türkiye", "南非": "South Africa", "埃及": "Egypt",
	"墨西哥": "Mexico", "智利": "Chile", "秘鲁": "Peru", "哥伦比亚": "Colombia",
	"波兰": "Poland", "奥地利": "Austria", "爱尔兰": "Ireland", "丹麦": "Denmark",
	"挪威": "Norway", "芬兰": "Finland", "葡萄牙": "Portugal", "希腊": "Greece",
	"捷克": "Czechia", "匈牙利": "Hungary", "罗马尼亚": "Romania", "乌克兰": "Ukraine",
	"巴基斯坦": "Pakistan", "孟加拉国": "Bangladesh", "斯里兰卡": "Sri Lanka", "尼泊尔": "Nepal",
	"柬埔寨": "Cambodia", "缅甸": "Myanmar", "老挝": "Laos", "文莱": "Brunei",
	"立陶宛": "Lithuania", "爱沙尼亚": "Estonia", "拉脱维亚": "Latvia", "白俄罗斯": "Belarus",
	"摩尔多瓦": "Moldova", "塞尔维亚": "Serbia", "克罗地亚": "Croatia", "斯洛文尼亚": "Slovenia",
	"斯洛伐克": "Slovakia", "保加利亚": "Bulgaria", "格鲁吉亚": "Georgia", "亚美尼亚": "Armenia",
	"阿塞拜疆": "Azerbaijan", "哈萨克斯坦": "Kazakhstan", "乌兹别克斯坦": "Uzbekistan",

	"意大利": "Italy", "西班牙": "Spain", "新西兰": "New Zealand", "中国香港": "Hong Kong",
	"中国台湾": "Taiwan", "中国澳门": "Macao", "中华人民共和国": "China",
	"电信": "Telecom", "联通": "Unicom", "移动": "Mobile", "铁通": "Tietong",
	"教育网": "CERNET", "鹏博士": "Dr. Peng", "长城宽带": "Great Wall Broadband",
	"广电网": "Cable Network", "阿里云": "Alibaba Cloud", "腾讯云": "Tencent Cloud",
	"华为云": "Huawei Cloud", "亚马逊云": "AWS", "谷歌云": "Google Cloud", "微软云": "Azure",
}

func placeName(lang, name string) string {
	if lang != "en" {
		return name
	}
	if en, ok := placeEN[name]; ok {
		return en
	}
	return name
}

func hasHan(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

func uiText(lang, zh string) string {
	if lang != "en" {
		return zh
	}
	if en, ok := uiEN[zh]; ok {
		return en
	}
	for _, p := range uiENPatterns {
		if m := p.re.FindStringSubmatch(zh); m != nil {
			out := p.re.ReplaceAllString(zh, p.repl)
			if out != zh {
				return out
			}
		}
	}
	return zh
}

func localizeText(lang, s string) string {
	if lang != "en" || s == "" {
		return s
	}
	lead := s[:len(s)-len(strings.TrimLeft(s, " \t\r\n"))]
	trail := s[len(strings.TrimRight(s, " \t\r\n")):]
	core := strings.TrimSpace(s)
	if core == "" {
		return s
	}
	if en, ok := uiEN[core]; ok {
		return lead + en + trail
	}
	for _, p := range uiENPatterns {
		if p.re.MatchString(core) {
			out := p.re.ReplaceAllString(core, p.repl)
			if out != core {
				return lead + out + trail
			}
		}
	}
	return s
}

var skipLocalizeTags = map[string]bool{
	"textarea": true, "script": true, "style": true, "pre": true, "code": true, "x-manual": true,
}

var localizeAttrRe = regexp.MustCompile(`(placeholder|title|aria-label|alt)="([^"]*)"`)

func localizeTagAttrs(lang, tag string) string {
	return localizeAttrRe.ReplaceAllStringFunc(tag, func(m string) string {
		sub := localizeAttrRe.FindStringSubmatch(m)
		val := localizeText(lang, sub[2])
		return sub[1] + `="` + val + `"`
	})
}

// localizeHTML translates exact interface text nodes and common aria/placeholder
// attributes. Textarea, script, style, pre, code and manual bodies are kept
// verbatim so article content, code samples, settings values and manual prose
// are never rewritten.
func localizeHTML(lang, s string) string {
	if lang != "en" || s == "" {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		lt := strings.IndexByte(s[i:], '<')
		if lt < 0 {
			b.WriteString(localizeText(lang, s[i:]))
			break
		}
		lt += i
		if lt > i {
			b.WriteString(localizeText(lang, s[i:lt]))
		}
		if strings.HasPrefix(s[lt:], "<!--") {
			end := strings.Index(s[lt:], "-->")
			if end < 0 {
				b.WriteString(s[lt:])
				break
			}
			b.WriteString(s[lt : lt+end+3])
			i = lt + end + 3
			continue
		}
		gt := strings.IndexByte(s[lt:], '>')
		if gt < 0 {
			b.WriteString(s[lt:])
			break
		}
		gt += lt
		tag := s[lt : gt+1]
		b.WriteString(localizeTagAttrs(lang, tag))
		name := tagName(tag)
		if skipLocalizeTags[name] && !strings.HasPrefix(tag, "</") && !strings.HasSuffix(tag, "/>") {
			closeTag := "</" + name + ">"
			end := strings.Index(strings.ToLower(s[gt+1:]), closeTag)
			if end < 0 {
				b.WriteString(s[gt+1:])
				break
			}
			end += gt + 1
			b.WriteString(s[gt+1 : end])
			b.WriteString(s[end : end+len(closeTag)])
			i = end + len(closeTag)
			continue
		}
		i = gt + 1
	}
	return b.String()
}

func tagName(tag string) string {
	t := strings.TrimLeft(tag, "<")
	t = strings.TrimPrefix(t, "/")
	if i := strings.IndexAny(t, " \t\r\n/>"); i >= 0 {
		t = t[:i]
	}
	return strings.ToLower(t)
}
