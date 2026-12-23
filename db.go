package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type Settings map[string]string

type User struct {
	ID             int64
	Username       string
	Password       string
	Realname       string
	Role           string
	Enabled        int
	NeedReview     int
	GroupID        int64
	CreatedAt      string
	LastLogin      string
	FailedCount    int
	LockedUntil    int64
	MustChangePass int
	TOTPEnabled    int
	TOTPSecret     string
	TOTPRecovery   string
}

type Post struct {
	ID            int64
	Title         string
	Summary       string
	Category      string
	Content       string
	ContentMD     string
	ContentFormat string
	Tags          string
	Published     int
	PendingReview int
	CreatedAt     string
	UpdatedAt     string
	AuthorID      int64
	Author        string
}

type Category struct {
	ID      int64
	Name    string
	Desc    string
	Sort    int
	Enabled int
}

type Link struct {
	ID       int64
	PostID   int64
	Name     string
	Provider string
	URL      string
	Code     string
	Note     string
	Sort     int
	Enabled  int
}

type Friend struct {
	ID      int64
	Name    string
	URL     string
	Logo    string
	Note    string
	Sort    int
	Enabled int
}

type Guestbook struct {
	ID        int64
	Name      string
	Contact   string
	Content   string
	IP        string
	IPRegion  string
	UA        string
	CreatedAt string
	Visible   int
}

// Comment 是文章下的访客评论。ParentID 为 0 表示顶层评论，否则指向同一篇文章下的顶层评论。
type Comment struct {
	ID        int64
	PostID    int64
	ParentID  int64
	Name      string
	Email     string
	Content   string
	IP        string
	IPRegion  string
	UA        string
	Status    string
	CreatedAt string
}

type LinkApp struct {
	ID        int64
	Name      string
	URL       string
	Logo      string
	Note      string
	Contact   string
	IP        string
	UA        string
	CreatedAt string
	Status    string
}

type Feedback struct {
	ID        int64
	Kind      string
	Content   string
	Contact   string
	Page      string
	IP        string
	UA        string
	CreatedAt string
	Handled   int
}

type Group struct {
	ID      int64
	Name    string
	Note    string
	Sort    int
	Enabled int
}

type IPRule struct {
	ID        int64
	IP        string
	Mode      string
	Note      string
	Enabled   int
	ExpiresAt string
	CreatedAt string
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS posts (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 title TEXT NOT NULL,
 summary TEXT DEFAULT '',
 category TEXT DEFAULT '系统',
 content TEXT DEFAULT '',
 content_md TEXT DEFAULT '',
 content_format TEXT DEFAULT 'md',
 tags TEXT DEFAULT '',
 published INTEGER DEFAULT 1,
 pending_review INTEGER DEFAULT 0,
 created_at TEXT DEFAULT '',
 updated_at TEXT DEFAULT '',
 author_id INTEGER DEFAULT 0,
 author TEXT DEFAULT '',
 deleted_at TEXT DEFAULT ''
);
CREATE TABLE IF NOT EXISTS cats (id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT UNIQUE NOT NULL,desc TEXT DEFAULT '',sort INTEGER DEFAULT 0,enabled INTEGER DEFAULT 1);
CREATE TABLE IF NOT EXISTS links (id INTEGER PRIMARY KEY AUTOINCREMENT,post_id INTEGER NOT NULL,name TEXT NOT NULL,provider TEXT DEFAULT '',url TEXT DEFAULT '',code TEXT DEFAULT '',note TEXT DEFAULT '',sort INTEGER DEFAULT 0,enabled INTEGER DEFAULT 1);
CREATE TABLE IF NOT EXISTS friends (id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT NOT NULL,url TEXT DEFAULT '',logo TEXT DEFAULT '',note TEXT DEFAULT '',sort INTEGER DEFAULT 0,enabled INTEGER DEFAULT 1);
CREATE TABLE IF NOT EXISTS guestbook (id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT DEFAULT '',contact TEXT DEFAULT '',content TEXT DEFAULT '',ip TEXT DEFAULT '',ua TEXT DEFAULT '',ip_region TEXT DEFAULT '',created_at TEXT DEFAULT '',visible INTEGER DEFAULT 1);
CREATE TABLE IF NOT EXISTS comments (id INTEGER PRIMARY KEY AUTOINCREMENT,post_id INTEGER NOT NULL,parent_id INTEGER DEFAULT 0,name TEXT DEFAULT '',email TEXT DEFAULT '',content TEXT DEFAULT '',ip TEXT DEFAULT '',ua TEXT DEFAULT '',ip_region TEXT DEFAULT '',status TEXT DEFAULT 'pending',created_at TEXT DEFAULT '');
CREATE INDEX IF NOT EXISTS idx_comments_post ON comments(post_id,status,id);
CREATE INDEX IF NOT EXISTS idx_comments_status ON comments(status,id DESC);
CREATE TABLE IF NOT EXISTS link_apps (id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT DEFAULT '',url TEXT DEFAULT '',logo TEXT DEFAULT '',note TEXT DEFAULT '',contact TEXT DEFAULT '',ip TEXT DEFAULT '',ua TEXT DEFAULT '',created_at TEXT DEFAULT '',status TEXT DEFAULT 'pending');
CREATE TABLE IF NOT EXISTS feedback (id INTEGER PRIMARY KEY AUTOINCREMENT,kind TEXT DEFAULT 'suggest',content TEXT NOT NULL,contact TEXT DEFAULT '',page TEXT DEFAULT '',ip TEXT DEFAULT '',ua TEXT DEFAULT '',created_at TEXT DEFAULT '',handled INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS post_perms (id INTEGER PRIMARY KEY AUTOINCREMENT,post_id INTEGER NOT NULL,user_id INTEGER NOT NULL,granted_by INTEGER DEFAULT 0,created_at TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS access_log (id INTEGER PRIMARY KEY AUTOINCREMENT,ip TEXT DEFAULT '',method TEXT DEFAULT '',path TEXT DEFAULT '',status INTEGER DEFAULT 0,referer TEXT DEFAULT '',ua TEXT DEFAULT '',note TEXT DEFAULT '',created_at TEXT DEFAULT '');
CREATE INDEX IF NOT EXISTS idx_access_ip ON access_log(ip);
CREATE INDEX IF NOT EXISTS idx_access_time ON access_log(created_at);
CREATE INDEX IF NOT EXISTS idx_posts_pub_time ON posts(published,created_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS idx_posts_author ON posts(author_id,id DESC);
CREATE INDEX IF NOT EXISTS idx_links_post ON links(post_id,enabled,sort);
CREATE INDEX IF NOT EXISTS idx_post_perms_post ON post_perms(post_id);
CREATE INDEX IF NOT EXISTS idx_feedback_handled ON feedback(handled,id DESC);
CREATE INDEX IF NOT EXISTS idx_link_apps_status ON link_apps(status,id DESC);
CREATE TABLE IF NOT EXISTS ip_rules (id INTEGER PRIMARY KEY AUTOINCREMENT,ip TEXT NOT NULL,mode TEXT DEFAULT 'black',note TEXT DEFAULT '',enabled INTEGER DEFAULT 1,expires_at TEXT DEFAULT '',created_at TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY,value TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS users (id INTEGER PRIMARY KEY AUTOINCREMENT,username TEXT UNIQUE NOT NULL,password TEXT NOT NULL,realname TEXT DEFAULT '',role TEXT DEFAULT 'editor',enabled INTEGER DEFAULT 1,need_review INTEGER DEFAULT 0,group_id INTEGER DEFAULT 0,created_at TEXT DEFAULT '',last_login TEXT DEFAULT '',failed_count INTEGER DEFAULT 0,locked_until INTEGER DEFAULT 0,must_change_password INTEGER DEFAULT 0,totp_enabled INTEGER DEFAULT 0,totp_secret TEXT DEFAULT '',totp_recovery TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS user_groups (id INTEGER PRIMARY KEY AUTOINCREMENT,name TEXT UNIQUE NOT NULL,note TEXT DEFAULT '',sort INTEGER DEFAULT 0,enabled INTEGER DEFAULT 1,created_at TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS sessions (sid TEXT PRIMARY KEY,uid INTEGER DEFAULT 0,username TEXT DEFAULT '',role TEXT DEFAULT '',created_at REAL DEFAULT 0,last_at REAL DEFAULT 0,ip TEXT DEFAULT '',ua TEXT DEFAULT '');
CREATE INDEX IF NOT EXISTS idx_sessions_uid ON sessions(uid);
CREATE TABLE IF NOT EXISTS login_challenges (token_hash TEXT PRIMARY KEY,uid INTEGER DEFAULT 0,created_at INTEGER DEFAULT 0,expires_at INTEGER DEFAULT 0,attempts INTEGER DEFAULT 0,ip TEXT DEFAULT '',ua TEXT DEFAULT '');
`

var defaultSettings = map[string]string{
	"site_title":         "IT 运维笔记",
	"site_sub":           "系统、网络、容器与自动化实践",
	"hero_kicker":        "OPERATIONS HANDBOOK",
	"hero_title":         "运维知识库",
	"recent_count":       "5",
	"notice_on":          "0",
	"notice_title":       "站点公告",
	"notice_text":        "",
	"notice_sec":         "8",
	"site_about":         "这是一个运维分享站，也是我的个人爱好。资源有限，所以坚持精简：能少一个进程就少一个进程，能少一层依赖就少一层。\n\n内容围绕 Linux、Nginx、备份恢复、监控告警，有自己整理的笔记，也有读到的好文，转载会注明来源。",
	"site_start":         "2026-11-27",
	"site_logo":          "",
	"seo_description":    "",
	"seo_keywords":       "",
	"seo_og_image":       "",
	"seo_noindex":        "0",
	"site_github":        "https://github.com/aero-zhao/myblog",
	"log_level":          "INFO",
	"log_max_mb":         "200",
	"log_rotate_mb":      "10",
	"log_keep_days":      "30",
	"log_clean_interval": "60",
	"log_last_clean":     "",
	"contact_email":      "",
	"contact_qq":         "",
	"contact_wechat":     "",
	"contact_phone":      "",
	"contact_wechat_qr":  "",
	"contact_qq_qr":      "",
	"contact_other":      "",
	"contact_feedback":   "1",
	"contact_dock":       "1",
	"anim_style":         "auto",
	"music_on":           "0",
	"music_tracks":       "",
	"music_dark":         "夜航 | /static/music/dark.wav",
	"music_light":        "晨光 | /static/music/light.wav",
	"music_sepia":        "旧纸 | /static/music/sepia.wav",
	"music_sakura":       "樱花治愈 | /static/music/sakura.wav",
	"music_autoplay":     "0",
	"music_volume":       "55",
	"friend_links":       "",
	"dl_providers": `百度网盘
阿里云盘
夸克网盘
123云盘
115网盘
迅雷云盘
天翼云盘
UC网盘
移动云盘
微云
蓝奏云
直链下载
其他`,
	"trash_keep_days":    "30",
	"weather_on":         "1",
	"weather_city":       "北京",
	"weather_lat":        "39.9042",
	"weather_lon":        "116.4074",
	"icp_no":             "",
	"icp_url":            "https://beian.miit.gov.cn/",
	"police_no":          "",
	"police_url":         "",
	"union_badge":        "1",
	"union_url":          "https://union.xiaoranzj.com",
	"union_img":          "/static/union-badge.png",
	"review_mode":        "off",
	"default_theme":      "dark",
	"bg_style":           "mesh",
	"glass":              "glass",
	"theme_skin":         "",
	"page_size":          "12",
	"list_cols":          "2",
	"feedback_on":        "1",
	"guestbook_on":       "1",
	"guestbook_show_loc": "1",
	"comments_on":        "1",
	"comment_review":     "1",
	"comment_show_loc":   "1",
	"comment_wait_sec":   "30",
	"comment_intro":      "文章相关的疑问、补充或纠错都可以写在这里。昵称会公开展示，邮箱只用来看回复通知，不会出现在页面上。",
	"link_apply_on":      "1",
	"form_back_sec":      "5",
	"guestbook_intro":    "写下问题、建议或想说的话。昵称会公开展示，联系方式只给站长看。",
	"apply_intro":        "交换友链，提交后由站长审核。请先在自己站点加上本站链接，审核通过后会自动出现在友链里。",
	"feedback_intro":     "站点是个人维护的，每条我都会看。留下联系方式，需要时我可以回你。",
	"session_ttl":        "720",
	"session_idle":       "0",
	"access_on":          "1",
	"access_keep_days":   "30",
	"access_max_rows":    "50000",
	"sec_on":             "1",
	"sec_rate":           "120",
	"sec_ban_min":        "10",
	"sec_block_paths":    "1",
	"trust_proxy":        "0",
	"ac_on":              "1",
	"ac_hotlink":         "1",
	"ac_hotlink_blank":   "1",
	"ac_allow_hosts":     "",
	"ac_bot":             "1",
	"ac_bot_extra":       "",
	"ac_honeypot":        "1",
	"ac_crawl_rate":      "0",
	"ac_crawl_ban":       "10",
	"ac_noarchive":       "1",
	"ac_sign":            "1",
	"login_max_fail":     "5",
	"login_lock_minutes": "30",
	"twofa_policy":       "off",
	"pwd_min_len":        "12",
	"pwd_req_upper":      "1",
	"pwd_req_lower":      "1",
	"pwd_req_digit":      "1",
	"pwd_req_special":    "1",
	"pwd_forbid_name":    "1",
	"pwd_forbid_common":  "1",
	"ipdb_source_url":    ipdbDefaultSourceURL,
	"ipdb_auto_enabled":  "1",
	"ipdb_check_hours":   "24",
	"https_enabled":      "0",
	"https_force":        "0",
	"https_acme_bin":     "/root/.acme.sh/acme.sh",
	"https_acme_server":  "letsencrypt",
	"https_acme_root":    "/var/www/acme",
	"https_cert_dir":     "/etc/nginx/ssl",
	"ipdb_last_check":    "",
	"ipdb_last_result":   "",
	"ipdb_source":        "内置库",
	"ipdb_sha256":        "",
	"ipdb_size":          "0",
	"ipdb_loaded_at":     "",
	"ipdb_data_date":     ipdbEmbeddedDate,
	"ipdb_commit":        ipdbEmbeddedCommit,
	"ipdb_etag":          "",
	"ipdb_etag_url":      "",
	"ipdb_last_modified": "",
}

func splitProviderNames(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '，' || r == ';' || r == '；'
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func normalizeProviderList(raw string) string {
	names := splitProviderNames(raw)
	if len(names) == 0 {
		names = splitProviderNames(defaultSettings["dl_providers"])
	}
	return strings.Join(names, "\n")
}

func providerNames(st Settings) []string {
	raw := st["dl_providers"]
	if strings.TrimSpace(raw) == "" {
		raw = defaultSettings["dl_providers"]
	}
	return splitProviderNames(raw)
}

func trashKeepDays(st Settings) int {
	v := strings.TrimSpace(st["trash_keep_days"])
	if v == "" {
		v = defaultSettings["trash_keep_days"]
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		n = 30
	}
	if n < 0 {
		n = 30
	}
	if n > 3650 {
		n = 3650
	}
	return n
}

type App struct {
	requestShutdown func()
	Cfg             Config
	DB              *sql.DB
	Tpl             *Templates
	Auth            *AuthStore
	mu              sync.Mutex
	hits            map[string]*hitBucket

	logCh   chan accessLogRow
	logStop chan struct{}
	logWG   sync.WaitGroup
	stop    chan struct{}
	workers sync.WaitGroup

	visitMapMu    sync.Mutex
	visitMapAt    time.Time
	visitMapCache visitMapData

	ipdbUpdateMu sync.Mutex
	autoBackupMu sync.Mutex
	restoreMu    sync.Mutex
	filesMu      sync.RWMutex
	ruleMu       sync.Mutex
	ruleCache    []IPRule
	ruleExpiry   time.Time
	metrics      siteMetrics
}

type hitBucket struct {
	minute int64
	count  int
}

func nowStr() string {
	return time.Now().Format("2006-01-02 15:04")
}

func hashPW(pw string) string {
	// bcrypt 只处理前 72 字节；先做 SHA-256，既支持长密码也保留 bcrypt 的慢哈希。
	digest := sha256.Sum256([]byte(pw))
	if h, err := bcrypt.GenerateFromPassword(digest[:], bcrypt.DefaultCost); err == nil {
		return string(h)
	}
	return legacyHashPW(pw)
}

func legacyHashPW(pw string) string {
	h := sha256.Sum256([]byte("myblog$" + pw))
	return hex.EncodeToString(h[:])
}

func checkPW(stored, pw string) bool {
	if strings.HasPrefix(stored, "$2") {
		digest := sha256.Sum256([]byte(pw))
		return bcrypt.CompareHashAndPassword([]byte(stored), digest[:]) == nil
	}
	return stored != "" && stored == legacyHashPW(pw)
}

func openDB(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	// busy_timeout 是连接级设置，必须放在 DSN 里让每个池连接都生效；
	// 只在 pool 上 Exec 一次 PRAGMA 会只配置其中一个连接。
	dsn := path
	if strings.Contains(path, "?") {
		dsn += "&_pragma=busy_timeout(5000)"
	} else {
		dsn += "?_pragma=busy_timeout(5000)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(time.Hour)
	for _, p := range []string{"PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=OFF"} {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

func initDB(db *sql.DB) error {
	if _, err := db.Exec(schemaSQL); err != nil {
		return err
	}
	if err := migrateDB(db); err != nil {
		return err
	}
	return seedDB(db)
}

func migrateDB(db *sql.DB) error {
	cols := tableCols(db, "posts")
	if !cols["author_id"] {
		if _, err := db.Exec("ALTER TABLE posts ADD COLUMN author_id INTEGER DEFAULT 0"); err != nil {
			return err
		}
	}
	if !cols["author"] {
		if _, err := db.Exec("ALTER TABLE posts ADD COLUMN author TEXT DEFAULT ''"); err != nil {
			return err
		}
	}
	if !cols["pending_review"] {
		if _, err := db.Exec("ALTER TABLE posts ADD COLUMN pending_review INTEGER DEFAULT 0"); err != nil {
			return err
		}
	}
	if !cols["content_md"] {
		if _, err := db.Exec("ALTER TABLE posts ADD COLUMN content_md TEXT DEFAULT ''"); err != nil {
			return err
		}
	}
	if !cols["content_format"] {
		if _, err := db.Exec("ALTER TABLE posts ADD COLUMN content_format TEXT DEFAULT 'md'"); err != nil {
			return err
		}
	}
	if !cols["deleted_at"] {
		if _, err := db.Exec("ALTER TABLE posts ADD COLUMN deleted_at TEXT DEFAULT ''"); err != nil {
			return err
		}
	}
	ucols := tableCols(db, "users")
	for k, ddl := range map[string]string{
		"need_review":          "ALTER TABLE users ADD COLUMN need_review INTEGER DEFAULT 0",
		"failed_count":         "ALTER TABLE users ADD COLUMN failed_count INTEGER DEFAULT 0",
		"locked_until":         "ALTER TABLE users ADD COLUMN locked_until INTEGER DEFAULT 0",
		"group_id":             "ALTER TABLE users ADD COLUMN group_id INTEGER DEFAULT 0",
		"must_change_password": "ALTER TABLE users ADD COLUMN must_change_password INTEGER DEFAULT 0",
		"totp_enabled":         "ALTER TABLE users ADD COLUMN totp_enabled INTEGER DEFAULT 0",
		"totp_secret":          "ALTER TABLE users ADD COLUMN totp_secret TEXT DEFAULT ''",
		"totp_recovery":        "ALTER TABLE users ADD COLUMN totp_recovery TEXT DEFAULT ''",
	} {
		if !ucols[k] {
			if _, err := db.Exec(ddl); err != nil {
				return err
			}
		}
	}
	// 仍在使用公开初始密码的管理员，下次登录必须先改密。
	var rows *sql.Rows
	rows, err := db.Query("SELECT id,password FROM users WHERE role='admin'")
	if err != nil {
		return err
	}
	var weakIDs []int64
	for rows.Next() {
		var id int64
		var pw string
		if err := rows.Scan(&id, &pw); err == nil && checkPW(pw, "Admin@12345") {
			weakIDs = append(weakIDs, id)
		}
	}
	rows.Close()
	for _, id := range weakIDs {
		if _, err := db.Exec("UPDATE users SET must_change_password=1 WHERE id=?", id); err != nil {
			return err
		}
	}
	lcols := tableCols(db, "links")
	if !lcols["enabled"] {
		if _, err := db.Exec("ALTER TABLE links ADD COLUMN enabled INTEGER DEFAULT 1"); err != nil {
			return err
		}
	}
	gcols := tableCols(db, "guestbook")
	if !gcols["ip_region"] {
		if _, err := db.Exec("ALTER TABLE guestbook ADD COLUMN ip_region TEXT DEFAULT ''"); err != nil {
			return err
		}
	}
	// 必须等老库补齐 pending_review 和 deleted_at 后再建索引。
	if _, err := db.Exec("CREATE INDEX IF NOT EXISTS idx_visible_time ON posts(created_at DESC,id DESC) WHERE " + visiblePost); err != nil {
		return err
	}
	if _, err := db.Exec("CREATE INDEX IF NOT EXISTS idx_visible_category ON posts(category,created_at DESC,id DESC) WHERE " + visiblePost); err != nil {
		return err
	}
	// 旧库可能因早期批量授权产生重复关系；先保留最新一条，再加唯一索引。
	if _, err := db.Exec("DELETE FROM post_perms WHERE id NOT IN (SELECT MAX(id) FROM post_perms GROUP BY post_id,user_id)"); err != nil {
		return err
	}
	if _, err := db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_post_perms_unique ON post_perms(post_id,user_id)"); err != nil {
		return err
	}
	if _, err := db.Exec("CREATE INDEX IF NOT EXISTS idx_post_perms_user ON post_perms(user_id,post_id)"); err != nil {
		return err
	}
	if _, err := db.Exec("CREATE INDEX IF NOT EXISTS idx_active_posts_time ON posts(created_at DESC,id DESC) WHERE deleted_at=''"); err != nil {
		return err
	}
	// 2.8.3：联盟标识图改为本地提供，把老库里指向远端的默认值一次性迁到本地路径。
	if _, err := db.Exec("UPDATE settings SET value=? WHERE key=? AND value=?", "/static/union-badge.png", "union_img", "https://union.xiaoranzj.com/img/footer-img.png"); err != nil {
		return err
	}
	return nil
}

func tableCols(db *sql.DB, table string) map[string]bool {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return map[string]bool{}
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err == nil {
			out[name] = true
		}
	}
	return out
}

func seedDB(db *sql.DB) error {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM settings WHERE key='seed_v'").Scan(&n); err == nil && n == 0 {
		for k, v := range defaultSettings {
			if _, err := db.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)", k, v); err != nil {
				return err
			}
		}
	}
	// 分类
	var catN int
	_ = db.QueryRow("SELECT COUNT(*) FROM cats").Scan(&catN)
	if catN == 0 {
		for i, c := range defaultCategories {
			if _, err := db.Exec("INSERT OR IGNORE INTO cats(name,desc,sort,enabled) VALUES(?,?,?,1)", c[0], c[1], i); err != nil {
				return err
			}
		}
	}
	// 用户
	var userN int
	_ = db.QueryRow("SELECT COUNT(*) FROM users").Scan(&userN)
	if userN == 0 {
		hash := hashPW("Admin@12345")
		if _, err := db.Exec("INSERT INTO users(username,password,realname,role,enabled,created_at,must_change_password) VALUES(?,?,?,?,1,?,1)", "admin", hash, "站长", "admin", nowStr()); err != nil {
			return err
		}
	}
	// 示例文章
	var postN int
	_ = db.QueryRow("SELECT COUNT(*) FROM posts").Scan(&postN)
	if postN == 0 {
		for _, p := range seedPosts {
			if _, err := db.Exec("INSERT INTO posts(title,summary,category,content,content_md,content_format,tags,published,created_at,updated_at,author_id,author) VALUES(?,?,?,?,?, 'md',?,1,?,?,?,?)",
				p[0], p[1], p[2], p[4], p[4], p[3], nowStr(), nowStr(), 1, "admin"); err != nil {
				return err
			}
		}
	}
	// 标记只写一次，兼容已有库；不覆盖用户设置
	if _, err := db.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES('seed_v','3')"); err != nil {
		return err
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES('cats_seeded','1')"); err != nil {
		return err
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES('friends_seeded','1')"); err != nil {
		return err
	}
	return nil
}

var defaultCategories = [][2]string{
	{"桌面", "PC、终端、办公环境与桌面运维"},
	{"IDC", "机房、服务器上架、带外管理与硬件"},
	{"网络", "交换路由、防火墙、链路与抓包排障"},
	{"系统", "Linux/Windows 系统、性能与安全加固"},
	{"应用", "中间件、数据库、业务部署与调优"},
	{"架构", "集群、高可用、容量与方案设计"},
	{"代码", "脚本、自动化、开发与配置管理"},
	{"容器", "Docker、Kubernetes、镜像与编排"},
	{"AI", "大模型部署、RAG、Agent 与推理调优"},
	{"安全", "基线、审计、漏洞与应急响应"},
}

var seedPosts = [][5]string{
	{"CentOS 7 上线初始化与安全加固清单", "新机器交付后必做的 10 件事：账号、时间同步、防火墙、内核参数、日志留存。", "系统", "系统初始化,安全加固,CentOS", "## 1. 账号与登录\n\n- 禁用 root 直接登录，建立个人账号并加入 wheel 组\n- 强制密钥登录：`PasswordAuthentication no`\n\n## 2. 时间与基础环境\n\n```\nyum install -y chrony && systemctl enable --now chronyd\ntimedatectl set-timezone Asia/Shanghai\n```\n\n## 3. 防火墙与端口\n\n```\nfirewall-cmd --permanent --add-service=ssh\nfirewall-cmd --permanent --add-service=http\nfirewall-cmd --reload\n```"},
	{"Nginx 反向代理与 HTTPS 配置速查", "从零配置 nginx 反向代理、gzip、缓存头与 Let's Encrypt 证书自动续期。", "网络", "Nginx,HTTPS,反向代理", "## 基础反代模板\n\n```\nserver {\n    listen 80;\n    server_name example.com;\n    location / { proxy_pass http://127.0.0.1:8080; }\n}\n```\n\n## 证书\n\n使用 `acme.sh` 申请并配置自动续期，续期后 reload nginx。"},
	{"Docker 常用运维命令与故障排查", "容器生命周期、日志、网络、存储与常见故障的处理顺序。", "容器", "Docker,容器,排障", "## 常用命令\n\n```\ndocker ps -a\ndocker logs -f --tail=100 <name>\ndocker stats --no-stream\n```\n\n## 排查顺序\n\n1. 看容器状态与退出码\n2. 看日志\n3. 看网络与挂载\n4. 看资源限制"},
}

type cachedSettings struct {
	data Settings
	at   time.Time
}

var settingsCache sync.Map // *sql.DB -> cachedSettings

func cloneSettings(in Settings) Settings {
	out := make(Settings, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func invalidateSettingsCache(db *sql.DB) {
	settingsCache.Delete(db)
}

func getSettings(db *sql.DB) Settings {
	if raw, ok := settingsCache.Load(db); ok {
		if c, ok := raw.(cachedSettings); ok && time.Since(c.at) < 15*time.Second {
			return cloneSettings(c.data)
		}
	}
	st := Settings{}
	rows, err := db.Query("SELECT key,value FROM settings")
	if err != nil {
		return st
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			st[k] = v
		}
	}
	for k, v := range defaultSettings {
		if _, ok := st[k]; !ok {
			st[k] = v
		}
	}
	settingsCache.Store(db, cachedSettings{data: cloneSettings(st), at: time.Now()})
	return st
}

func setSetting(db *sql.DB, k, v string) error {
	_, err := db.Exec("INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", k, v)
	invalidateSettingsCache(db)
	invalidateSiteSummary(db)
	return err
}

func pageSize(st Settings) int {
	n, _ := strconv.Atoi(st["page_size"])
	switch n {
	case 8, 10, 12, 15, 20, 30:
		return n
	default:
		return 12
	}
}

func listCols(st Settings) string {
	if st["list_cols"] == "1" {
		return "1"
	}
	return "2"
}

func siteDays(st Settings) int {
	start := st["site_start"]
	if start == "" {
		start = "2026-11-27"
	}
	t, err := time.Parse("2006-01-02", start)
	if err != nil {
		t = time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local)
	}
	d := int(time.Since(t).Hours()/24) + 1
	if d < 1 {
		d = 1
	}
	return d
}

func catRows(db *sql.DB, enabledOnly bool) []Category {
	q := "SELECT id,name,COALESCE(desc,''),sort,enabled FROM cats"
	if enabledOnly {
		q += " WHERE enabled=1"
	}
	q += " ORDER BY sort,id"
	rows, err := db.Query(q)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if rows.Scan(&c.ID, &c.Name, &c.Desc, &c.Sort, &c.Enabled) == nil {
			out = append(out, c)
		}
	}
	return out
}

func catNames(db *sql.DB, enabledOnly bool) []string {
	var out []string
	for _, c := range catRows(db, enabledOnly) {
		out = append(out, c.Name)
	}
	return out
}

func findPost(db *sql.DB, id int64) (*Post, error) {
	var p Post
	err := db.QueryRow(`SELECT id,title,COALESCE(summary,''),COALESCE(category,'系统'),COALESCE(content,''),COALESCE(content_md,''),COALESCE(content_format,'md'),COALESCE(tags,''),COALESCE(published,1),COALESCE(pending_review,0),COALESCE(created_at,''),COALESCE(updated_at,''),COALESCE(author_id,0),COALESCE(author,'admin') FROM posts WHERE id=? AND deleted_at=''`, id).
		Scan(&p.ID, &p.Title, &p.Summary, &p.Category, &p.Content, &p.ContentMD, &p.ContentFormat, &p.Tags, &p.Published, &p.PendingReview, &p.CreatedAt, &p.UpdatedAt, &p.AuthorID, &p.Author)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func postLinks(db *sql.DB, postID int64, onlyEnabled bool) []Link {
	q := `SELECT id,post_id,name,COALESCE(provider,''),COALESCE(url,''),COALESCE(code,''),COALESCE(note,''),COALESCE(sort,0),COALESCE(enabled,1) FROM links WHERE post_id=?`
	if onlyEnabled {
		q += " AND enabled=1"
	}
	q += " ORDER BY sort,id"
	rows, err := db.Query(q, postID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Link
	for rows.Next() {
		var l Link
		if rows.Scan(&l.ID, &l.PostID, &l.Name, &l.Provider, &l.URL, &l.Code, &l.Note, &l.Sort, &l.Enabled) == nil {
			out = append(out, l)
		}
	}
	return out
}

func friendsAll(db *sql.DB, onlyEnabled bool) []Friend {
	q := "SELECT id,name,COALESCE(url,''),COALESCE(logo,''),COALESCE(note,''),COALESCE(sort,0),COALESCE(enabled,1) FROM friends"
	if onlyEnabled {
		q += " WHERE enabled=1"
	}
	q += " ORDER BY sort,id"
	rows, err := db.Query(q)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Friend
	for rows.Next() {
		var f Friend
		if rows.Scan(&f.ID, &f.Name, &f.URL, &f.Logo, &f.Note, &f.Sort, &f.Enabled) == nil {
			out = append(out, f)
		}
	}
	return out
}

type Summary struct {
	Total int
	Cats  []struct {
		Name  string
		Count int
	}
	Tags     map[string]int
	CatTotal int
	TagTotal int
	Days     int
	Start    string
	Min      string
	Max      string
	Recent   []Post
}

type cachedSummary struct {
	data Summary
	at   time.Time
}

var summaryCache sync.Map // *sql.DB -> cachedSummary

func invalidateSiteSummary(db *sql.DB) {
	summaryCache.Delete(db)
}

func cloneSummary(in Summary) Summary {
	out := in
	out.Cats = append([]struct {
		Name  string
		Count int
	}{}, in.Cats...)
	out.Recent = append([]Post{}, in.Recent...)
	out.Tags = make(map[string]int, len(in.Tags))
	for k, v := range in.Tags {
		out.Tags[k] = v
	}
	return out
}

func siteSummary(db *sql.DB, st Settings) Summary {
	if raw, ok := summaryCache.Load(db); ok {
		if c, ok := raw.(cachedSummary); ok && time.Since(c.at) < 30*time.Second {
			return cloneSummary(c.data)
		}
	}
	s := Summary{Start: st["site_start"], Tags: map[string]int{}}
	_ = db.QueryRow("SELECT COUNT(*) FROM posts WHERE published=1 AND pending_review=0 AND deleted_at=''").Scan(&s.Total)
	rows, _ := db.Query("SELECT category,COUNT(*) FROM posts WHERE published=1 AND pending_review=0 AND deleted_at='' GROUP BY category ORDER BY COUNT(*) DESC")
	if rows != nil {
		for rows.Next() {
			var name string
			var n int
			if rows.Scan(&name, &n) == nil {
				s.Cats = append(s.Cats, struct {
					Name  string
					Count int
				}{name, n})
			}
		}
		rows.Close()
	}
	s.CatTotal = len(s.Cats)
	rows2, _ := db.Query("SELECT tags FROM posts WHERE published=1 AND pending_review=0 AND deleted_at=''")
	if rows2 != nil {
		for rows2.Next() {
			var raw string
			if rows2.Scan(&raw) == nil {
				for _, t := range tagList(raw) {
					s.Tags[t]++
				}
			}
		}
		rows2.Close()
	}
	s.TagTotal = len(s.Tags)
	_ = db.QueryRow("SELECT COALESCE(MIN(created_at),''),COALESCE(MAX(created_at),'') FROM posts WHERE published=1 AND pending_review=0 AND deleted_at=''").Scan(&s.Min, &s.Max)
	rows3, _ := db.Query("SELECT id,title,summary,tags,category,created_at,author FROM posts WHERE published=1 AND pending_review=0 AND deleted_at='' ORDER BY created_at DESC,id DESC LIMIT 20")
	if rows3 != nil {
		for rows3.Next() {
			var p Post
			if rows3.Scan(&p.ID, &p.Title, &p.Summary, &p.Tags, &p.Category, &p.CreatedAt, &p.Author) == nil {
				s.Recent = append(s.Recent, p)
			}
		}
		rows3.Close()
	}
	s.Days = siteDays(st)
	summaryCache.Store(db, cachedSummary{data: cloneSummary(s), at: time.Now()})
	return s
}

func tagList(raw string) []string {
	f := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	var out []string
	for _, s := range f {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func tagNorm(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func relatedPosts(db *sql.DB, p *Post, limit int) []Post {
	own := map[string]bool{}
	for _, t := range tagList(p.Tags) {
		own[tagNorm(t)] = true
	}
	rows, err := db.Query("SELECT id,title,summary,tags,category,created_at,author FROM posts WHERE published=1 AND pending_review=0 AND deleted_at='' AND id<>? ORDER BY created_at DESC,id DESC LIMIT 80", p.ID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	type rel struct {
		p      Post
		shared int
	}
	var all []rel
	for rows.Next() {
		var x Post
		if rows.Scan(&x.ID, &x.Title, &x.Summary, &x.Tags, &x.Category, &x.CreatedAt, &x.Author) != nil {
			continue
		}
		n := 0
		for _, t := range tagList(x.Tags) {
			if own[tagNorm(t)] {
				n++
			}
		}
		if n > 0 || x.Category == p.Category {
			all = append(all, rel{x, n})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].shared != all[j].shared {
			return all[i].shared > all[j].shared
		}
		return all[i].p.CreatedAt > all[j].p.CreatedAt
	})
	var out []Post
	for i := 0; i < len(all) && i < limit; i++ {
		out = append(out, all[i].p)
	}
	return out
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	val := float64(n)
	for _, u := range units {
		val /= 1024
		if val < 1024 || u == "TB" {
			return fmt.Sprintf("%.1f %s", val, u)
		}
	}
	return fmt.Sprintf("%d B", n)
}

func logf(level, format string, args ...any) {
	log.Printf("[%s] %s", level, fmt.Sprintf(format, args...))
}
