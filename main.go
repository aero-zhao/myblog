package main

import (
	"compress/gzip"
	"context"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var badPathRE = regexp.MustCompile(`(?i)(/\.env|/wp-admin|/wp-login|/phpmyadmin|/\.git|/config\.php|/xmlrpc\.php|\.\./|/etc/passwd|/shell|/cgi-bin)`)

// registerAudioMime 让 /static/uploads 下上传的音频以正确的 MIME 输出，
// 否则部分系统类型表里没有 mp3，浏览器会拿到 application/octet-stream。
func registerAudioMime() {
	for ext, typ := range map[string]string{
		".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".wav": "audio/wav",
		".m4a": "audio/mp4", ".flac": "audio/flac",
	} {
		_ = mime.AddExtensionType(ext, typ)
	}
}

func main() {
	registerAudioMime()
	cfg := loadConfig()
	if err := os.MkdirAll(filepath.Join(cfg.BaseDir, "data"), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(cfg.UploadDir, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(cfg.BackupDir, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(cfg.LogDir, 0o755); err != nil {
		log.Fatal(err)
	}
	configRestored, err := applyPendingRestore(cfg)
	if err != nil {
		log.Printf("执行待恢复任务失败，继续使用当前数据: %v", err)
	}
	if configRestored {
		if runtime.GOOS == "linux" && os.Getenv("INVOCATION_ID") != "" && systemdRestartEnabled(cfg) {
			log.Printf("服务器配置已恢复，2 秒后再次重启以加载新的 .env")
			time.Sleep(2 * time.Second)
			os.Exit(0)
		}
		log.Printf("服务器配置已恢复，请手动重启服务以加载新的 .env")
	}
	db, err := openDB(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	if err := initDB(db); err != nil {
		log.Fatal(err)
	}
	if err := startFileLogging(cfg, db); err != nil {
		log.Printf("文件日志启动失败，继续只写 journald: %v", err)
	}
	tpl, err := parseTemplates()
	if err != nil {
		log.Fatal(err)
	}
	app := &App{Cfg: cfg, DB: db, Tpl: tpl, Auth: newAuth(db, cfg), hits: map[string]*hitBucket{}}
	if err := app.initIPDB(); err != nil {
		log.Printf("IP 地址库初始化失败，继续使用内置库: %v", err)
	}
	app.backfillGuestbookRegions()
	app.stop = make(chan struct{})
	app.loadMetrics()
	app.startAccessLogger()
	app.startIPDBUpdater()
	app.startAutoBackup()
	app.background(app.cleanupLoop)
	app.background(app.metricsLoop)
	srv := app.httpServer()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app.requestShutdown = stop
	done := make(chan error, 1)
	go func() { done <- app.serve(srv) }()
	select {
	case err := <-done:
		if err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	case <-ctx.Done():
		log.Print("等待正在处理的请求完成")
	}
	close(app.stop)
	shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Printf("等待请求结束超时 %v", err)
		_ = srv.Close()
		return
	}
	app.workers.Wait()
	app.stopAccessLogger()
	app.persistMetrics()
	_ = db.Close()
}

func (a *App) background(fn func()) {
	a.workers.Add(1)
	go func() { defer a.workers.Done(); fn() }()
}

func (a *App) cleanupLoop() {
	a.purgeExpiredTrash()
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-a.stop:
			return
		case <-t.C:
		}
		_, _ = a.DB.Exec("DELETE FROM sessions WHERE created_at < ?", time.Now().Add(-30*24*time.Hour).Unix())
		st := getSettings(a.DB)
		if keep, _ := strconv.Atoi(st["access_keep_days"]); keep > 0 {
			_, _ = a.DB.Exec("DELETE FROM access_log WHERE created_at < ?", time.Now().AddDate(0, 0, -keep).Format("2006-01-02 15:04"))
		}
		a.purgeExpiredTrash()
		a.cleanupRateHits()
	}
}

func (a *App) cleanupRateHits() {
	a.mu.Lock()
	defer a.mu.Unlock()
	oldest := time.Now().Unix()/60 - 120
	for ip, b := range a.hits {
		if b == nil || b.minute < oldest {
			delete(a.hits, ip)
		}
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (g gzipRW) Unwrap() http.ResponseWriter        { return g.ResponseWriter }

// 仅给已授权的大文件传输延长读写期限，普通页面保持原来超时。
func transferDeadline(w http.ResponseWriter) {
	c := http.NewResponseController(w)
	deadline := time.Now().Add(20 * time.Minute)
	_ = c.SetReadDeadline(deadline)
	_ = c.SetWriteDeadline(deadline.Add(2 * time.Minute))
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

// 让静态媒体和备份下载继续使用底层响应的文件传输优化。
func (w *statusWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := io.Copy(w.ResponseWriter, r)
	w.bytes += int(n)
	return n, err
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sw := &statusWriter{ResponseWriter: w}
	started := time.Now()
	defer func() { a.metrics.request(time.Since(started), sw.status) }()
	securityHeaders(sw)
	if !hostAllowed(a.Cfg, r) {
		// 应用层兜底：Nginx 已用 default_server 拒绝 IP/未知域名，这里再拒一次。
		http.Error(sw, "403 只允许通过指定域名访问", http.StatusForbidden)
		return
	}
	path := r.URL.Path
	if path == "/admin" || strings.HasPrefix(path, "/admin/") {
		sw.Header().Set("Cache-Control", "no-store")
	}
	st := getSettings(a.DB)
	// 静态资源单独走防盗链：外站直接引用站内图片 / 音频时返回 403 文本，
	// 这里不读数据库以外的配置，走的是同一个 15 秒缓存。
	if strings.HasPrefix(path, "/static/") {
		if !a.hotlinkOK(sw, r, st) {
			a.logAccess(r, sw.status, st)
			return
		}
		a.route(sw, r)
		return
	}
	if path == "/healthz" || path == "/favicon.ico" || path == "/robots.txt" {
		a.route(sw, r)
		return
	}
	// 反采集：蜜罐、脚本 UA、文章页抓取限流，跑在访问统计之前。
	if !a.antiCrawlGate(sw, r, st) {
		a.logAccess(r, sw.status, st)
		return
	}
	if !a.accessGate(sw, r, st) {
		a.logAccess(r, sw.status, st)
		return
	}
	out := http.ResponseWriter(sw)
	var gz *gzip.Writer
	if shouldGzip(r) {
		sw.Header().Set("Content-Encoding", "gzip")
		sw.Header().Add("Vary", "Accept-Encoding")
		sw.Header().Del("Content-Length")
		gz = gzip.NewWriter(sw)
		out = gzipRW{ResponseWriter: sw, gz: gz}
	}
	a.route(out, r)
	if gz != nil {
		_ = gz.Close()
	}
	if path != "/healthz" {
		a.logAccess(r, sw.status, st)
	}
}

type gzipRW struct {
	http.ResponseWriter
	gz *gzip.Writer
}

func (g gzipRW) Write(b []byte) (int, error) { return g.gz.Write(b) }

func (g gzipRW) Flush() {
	_ = g.gz.Flush()
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func shouldGzip(r *http.Request) bool {
	if r.Method == http.MethodHead || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		return false
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/static/") || p == "/healthz" || p == "/favicon.ico" {
		return false
	}
	if strings.HasPrefix(p, "/admin/backup/download") || strings.HasPrefix(p, "/admin/backup/auto/download") || strings.Contains(p, "/export/") || p == "/admin/backup/posts" || strings.HasPrefix(p, "/admin/themes/") {
		return false
	}
	return true
}

func (a *App) route(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/static/") {
		a.serveStatic(w, r, path)
		return
	}
	if strings.HasPrefix(path, "/themes/") {
		a.serveThemeAsset(w, r)
		return
	}
	if path == "/healthz" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, "ok")
		return
	}
	if path == "/favicon.ico" {
		http.NotFound(w, r)
		return
	}
	if path == "/robots.txt" {
		a.robots(w, r)
		return
	}
	if path == "/sitemap.xml" {
		a.sitemap(w, r)
		return
	}
	if path == "/rss.xml" {
		a.rss(w, r)
		return
	}
	if strings.HasPrefix(path, "/lang/") {
		a.langSwitch(w, r)
		return
	}
	if r.Method == http.MethodPost {
		a.handlePost(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "405", http.StatusMethodNotAllowed)
		return
	}
	switch {
	case path == "/":
		a.home(w, r)
	case path == "/manual":
		http.Redirect(w, r, "/", http.StatusMovedPermanently)
	case path == "/visit-map":
		a.visitMapPage(w, r)
	case path == "/feedback":
		a.feedbackPage(w, r)
	case path == "/submitted":
		a.submittedPage(w, r)
	case path == "/guestbook":
		a.guestbookPage(w, r)
	case path == "/apply-link":
		a.applyLinkPage(w, r)
	case strings.HasPrefix(path, "/post/"):
		a.postPage(w, r)
	case path == "/admin/login":
		a.loginPage(w, r)
	case path == "/admin/2fa":
		a.verifyTwoFAPage(w, r)
	case path == "/admin/logout":
		a.Auth.logout(w, r)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	case path == "/admin":
		a.adminOverview(w, r)
	case path == "/admin/password":
		a.adminPasswordPage(w, r)
	case path == "/admin/security":
		a.adminSecurity(w, r)
	case path == "/admin/post":
		a.adminPostEdit(w, r)
	case path == "/admin/trash":
		a.adminTrash(w, r)
	case path == "/admin/links":
		a.adminLinks(w, r)
	case path == "/admin/cats":
		a.adminCats(w, r)
	case path == "/admin/friends":
		a.adminFriends(w, r)
	case path == "/admin/feedback":
		a.adminFeedback(w, r)
	case path == "/admin/guestbook":
		a.adminGuestbook(w, r)
	case path == "/admin/comments":
		a.adminComments(w, r)
	case path == "/admin/link-apps":
		a.adminLinkApps(w, r)
	case path == "/admin/users":
		a.adminUsers(w, r)
	case path == "/admin/groups":
		a.adminGroups(w, r)
	case path == "/admin/perms":
		a.adminPerms(w, r)
	case path == "/admin/settings":
		a.adminSettings(w, r)
	case path == "/admin/system":
		a.adminSystem(w, r)
	case path == "/admin/ipdb":
		a.adminIPDB(w, r)
	case path == "/admin/https":
		a.adminHTTPS(w, r)
	case path == "/admin/themes":
		a.adminThemes(w, r)
	case path == "/admin/themes/download":
		u, ok := requireAdmin(a, w, r)
		if !ok {
			return
		}
		a.adminSkinDownload(w, r, u)
	case path == "/admin/themes/sample.zip":
		u, ok := requireAdmin(a, w, r)
		if !ok {
			return
		}
		a.adminSkinSample(w, r, u)
	case path == "/admin/logs":
		a.adminLogs(w, r)
	case path == "/admin/access":
		a.adminAccess(w, r)
	case path == "/admin/music":
		a.adminMusic(w, r)
	case path == "/admin/media":
		a.adminMediaFiles(w, r)
	case path == "/admin/backup":
		a.adminBackup(w, r)
	case path == "/admin/backup/download":
		a.backupArchive(w, r)
	case path == "/admin/backup/auto/download":
		a.adminAutoBackupDownload(w, r)
	case path == "/admin/export/posts" || path == "/admin/backup/posts":
		a.adminExportPosts(w, r)
	case path == "/admin/import-posts":
		http.Redirect(w, r, "/admin/backup", http.StatusSeeOther)
	case path == "/admin/manual":
		a.adminManual(w, r)
	case path == "/admin/grant":
		a.adminGrant(w, r)
	case path == "/admin/import":
		a.adminImport(w, r)
	default:
		a.notFound(w, r)
	}
}

func (a *App) serveStatic(w http.ResponseWriter, r *http.Request, path string) {
	name := strings.TrimPrefix(path, "/static/")
	if name == "" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".css") {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	} else if strings.HasPrefix(name, "uploads/") {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	full := filepath.Join(a.Cfg.StaticDir, filepath.FromSlash(name))
	if strings.HasPrefix(name, "uploads/") {
		base := strings.TrimPrefix(name, "uploads/")
		if !filepath.IsLocal(base) {
			http.NotFound(w, r)
			return
		}
		if a.Cfg.UploadDir != "" {
			full = filepath.Join(a.Cfg.UploadDir, filepath.FromSlash(base))
		}
		if r.URL.Query().Get("thumb") == "640" && validThumbName(base) {
			if small := a.thumbnail(full); small != "" {
				full = small
			}
		}
	}
	if fi, err := os.Stat(full); err != nil || fi.IsDir() {
		// 内置图片（联盟标识）在没有磁盘文件时由二进制直接输出
		if name == unionBadgeName {
			serveUnionBadge(w)
			return
		}
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, full)
}

func (a *App) accessGate(w http.ResponseWriter, r *http.Request, st Settings) bool {
	ip := clientIP(a.Cfg, r, st)
	if ip == "127.0.0.1" || ip == "::1" || ip == "localhost" {
		return true
	}
	rules := a.cachedRules()
	white, black := false, false
	for _, rule := range rules {
		if rule.Enabled != 1 {
			continue
		}
		if rule.ExpiresAt != "" && rule.ExpiresAt < nowStr() {
			continue
		}
		if matchIP(rule.IP, ip) {
			if rule.Mode == "white" {
				white = true
			}
			if rule.Mode == "black" {
				black = true
			}
		}
	}
	if white {
		return true
	}
	if black {
		a.forbidden(w, "这个 IP 已被站长列入黑名单，无法访问本站。")
		return false
	}
	if st["sec_on"] == "1" {
		if st["sec_block_paths"] == "1" && badPathRE.MatchString(r.URL.Path) {
			a.addTempBan(ip, 60, "扫描可疑路径自动封禁")
			a.forbidden(w, "检测到疑似扫描行为，已被拦截并临时封禁。")
			return false
		}
		limit, _ := strconv.Atoi(st["sec_rate"])
		if limit > 0 && a.rateHit(ip, limit) {
			ban, _ := strconv.Atoi(st["sec_ban_min"])
			if ban <= 0 {
				ban = 10
			}
			a.addTempBan(ip, ban, "限流自动封禁")
			a.forbidden(w, "请求过于频繁，已被限流拦截，请稍后再试。")
			return false
		}
	}
	return true
}

func (a *App) rateHit(ip string, limit int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().Unix() / 60
	b := a.hits[ip]
	if b == nil || b.minute != now {
		a.hits[ip] = &hitBucket{minute: now, count: 1}
		return false
	}
	b.count++
	return b.count > limit
}

func (a *App) invalidateRules() {
	a.ruleMu.Lock()
	a.ruleExpiry = time.Time{}
	a.ruleMu.Unlock()
}
func (a *App) cachedRules() []IPRule {
	a.ruleMu.Lock()
	defer a.ruleMu.Unlock()
	if time.Now().After(a.ruleExpiry) {
		a.ruleCache = a.ipRules()
		a.ruleExpiry = time.Now().Add(5 * time.Second)
	}
	return a.ruleCache
}
func (a *App) ipRules() []IPRule {
	defer a.metrics.query("IP 规则", time.Now())
	rows, err := a.DB.Query("SELECT id,ip,COALESCE(mode,'black'),COALESCE(note,''),COALESCE(enabled,1),COALESCE(expires_at,''),COALESCE(created_at,'') FROM ip_rules ORDER BY id DESC")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []IPRule
	for rows.Next() {
		var x IPRule
		if rows.Scan(&x.ID, &x.IP, &x.Mode, &x.Note, &x.Enabled, &x.ExpiresAt, &x.CreatedAt) == nil {
			out = append(out, x)
		}
	}
	return out
}

func matchIP(pattern, ip string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "*" || pattern == ip {
		return true
	}
	if strings.Contains(pattern, "/") {
		// 简易 CIDR：支持 IPv4
		parts := strings.Split(pattern, "/")
		bits, _ := strconv.Atoi(parts[1])
		a := strings.Split(parts[0], ".")
		b := strings.Split(ip, ".")
		if len(a) != 4 || len(b) != 4 || bits < 0 || bits > 32 {
			return false
		}
		var x, y uint32
		for i := 0; i < 4; i++ {
			n1, _ := strconv.Atoi(a[i])
			n2, _ := strconv.Atoi(b[i])
			x = (x << 8) | uint32(n1)
			y = (y << 8) | uint32(n2)
		}
		mask := uint32(0xffffffff) << (32 - bits)
		if bits == 0 {
			mask = 0
		}
		return x&mask == y&mask
	}
	if strings.HasSuffix(pattern, ".*") {
		return strings.HasPrefix(ip, strings.TrimSuffix(pattern, "*"))
	}
	if strings.HasSuffix(pattern, ".") {
		return strings.HasPrefix(ip, pattern)
	}
	return false
}

func validIPv4(s string) bool {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) != 4 {
		return false
	}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 || p == "" {
			return false
		}
	}
	return true
}

func validIPv4Prefix(s string) bool {
	parts := strings.Split(strings.Trim(strings.TrimSpace(s), "."), ".")
	if len(parts) < 1 || len(parts) > 3 {
		return false
	}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 || p == "" {
			return false
		}
	}
	return true
}

func validIPPattern(s string) bool {
	s = strings.TrimSpace(s)
	if s == "*" {
		return true
	}
	if strings.Contains(s, "/") {
		parts := strings.SplitN(s, "/", 2)
		bits, err := strconv.Atoi(parts[1])
		return err == nil && bits >= 0 && bits <= 32 && validIPv4(parts[0])
	}
	if strings.HasSuffix(s, "*") {
		return validIPv4Prefix(strings.TrimSuffix(s, "*"))
	}
	if strings.HasSuffix(s, ".") {
		return validIPv4Prefix(s)
	}
	return net.ParseIP(s) != nil
}

func (a *App) addTempBan(ip string, minutes int, note string) {
	if minutes <= 0 {
		minutes = 10
	}
	exp := time.Now().Add(time.Duration(minutes) * time.Minute).Format("2006-01-02 15:04")
	now := nowStr()
	// 反采集检查早于黑名单检查，同一次封禁期间只写入一条规则。
	defer a.invalidateRules()
	_, _ = a.DB.Exec(`INSERT INTO ip_rules(ip,mode,note,enabled,expires_at,created_at)
		SELECT ?, 'black', ?, 1, ?, ?
		WHERE NOT EXISTS (
			SELECT 1 FROM ip_rules WHERE ip=? AND mode='black' AND enabled=1 AND note=? AND expires_at>=?
		)`, ip, note, exp, now, ip, note, now)
}

type accessLogRow struct {
	ip        string
	method    string
	path      string
	status    int
	referer   string
	ua        string
	createdAt string
}

func (a *App) startAccessLogger() {
	if a.DB == nil {
		return
	}
	a.logCh = make(chan accessLogRow, 1024)
	a.logStop = make(chan struct{})
	a.logWG.Add(1)
	go func() {
		defer a.logWG.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		batch := make([]accessLogRow, 0, 64)
		flush := func() {
			if len(batch) == 0 {
				return
			}
			tx, err := a.DB.Begin()
			if err != nil {
				log.Printf("access log begin: %v", err)
				batch = batch[:0]
				return
			}
			stmt, err := tx.Prepare("INSERT INTO access_log(ip,method,path,status,referer,ua,created_at) VALUES(?,?,?,?,?,?,?)")
			if err != nil {
				_ = tx.Rollback()
				log.Printf("access log prepare: %v", err)
				batch = batch[:0]
				return
			}
			for _, row := range batch {
				_, _ = stmt.Exec(row.ip, row.method, row.path, row.status, row.referer, row.ua, row.createdAt)
			}
			_ = stmt.Close()
			if err := tx.Commit(); err != nil {
				log.Printf("access log commit: %v", err)
			}
			batch = batch[:0]
		}
		for {
			select {
			case row := <-a.logCh:
				batch = append(batch, row)
				if len(batch) >= 50 {
					flush()
				}
			case <-ticker.C:
				flush()
			case <-a.logStop:
				for {
					select {
					case row := <-a.logCh:
						batch = append(batch, row)
					default:
						flush()
						return
					}
				}
			}
		}
	}()
}

func (a *App) stopAccessLogger() {
	if a.logStop == nil {
		return
	}
	close(a.logStop)
	a.logWG.Wait()
	a.logStop = nil
}

func (a *App) insertAccessRow(row accessLogRow) {
	_, _ = a.DB.Exec("INSERT INTO access_log(ip,method,path,status,referer,ua,created_at) VALUES(?,?,?,?,?,?,?)",
		row.ip, row.method, row.path, row.status, row.referer, row.ua, row.createdAt)
}

func (a *App) logAccess(r *http.Request, status int, st Settings) {
	if st["access_on"] != "1" {
		return
	}
	row := accessLogRow{
		ip:        clientIP(a.Cfg, r, st),
		method:    r.Method,
		path:      truncate(r.URL.Path, 300),
		status:    status,
		referer:   truncate(r.Referer(), 300),
		ua:        truncate(r.UserAgent(), 200),
		createdAt: nowStr(),
	}
	if a.logCh == nil {
		a.insertAccessRow(row)
		return
	}
	select {
	case a.logCh <- row:
	default:
		// 队列满时退化为同步写入，宁可慢也不丢访问记录。
		a.insertAccessRow(row)
	}
}

func (a *App) forbidden(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>403 访问受限</title></head><body style="font-family:-apple-system,Segoe UI,system-ui,sans-serif;padding:48px 24px;max-width:640px;margin:0 auto;line-height:1.9"><h2>403 访问受限</h2><p>%s</p><p style="color:#888;font-size:13px">如果是误判，请联系站长说明情况。</p></body></html>`, esc(msg))
}

func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	a.renderFront(w, r, "404", `<h2>404</h2><p>`+esc(tr(lang, "页面不存在，", "Page not found. "))+`<a href="/">`+esc(tr(lang, "返回首页", "Back home"))+`</a></p>`, st, lang, "", "", "", true, nil)
}

func (a *App) renderFront(w http.ResponseWriter, r *http.Request, title, body string, st Settings, lang, active, cat, tag string, plain bool, meta *SeoMeta, railExtra ...string) {
	body = protectHoneypot(body, st, plain)
	fs := friendsAll(a.DB, true)
	skin := a.skinPageCtx(st)
	anim, animAuto := animStyle(st)
	base := publicBase(a.Cfg)
	desc := pageDescription(st, "")
	keywords := strings.TrimSpace(st["seo_keywords"])
	canonical := canonicalURL(base, r)
	noindex := plain || st["seo_noindex"] == "1"
	article := active == "post"
	var ogImage string
	var ld template.HTML
	twitterCard := "summary"
	if meta != nil {
		if strings.TrimSpace(meta.Desc) != "" {
			desc = meta.Desc
		}
		if meta.OGImage != "" {
			ogImage = meta.OGImage
		}
		ld = meta.JSONLD
		if meta.NoIndex {
			noindex = true
		}
	}
	if ogImage == "" && !plain {
		ogImage = shareImageURL(base, st, "")
	}
	if ogImage != "" {
		twitterCard = "summary_large_image"
	}
	ctx := PageCtx{
		Title:        title,
		Body:         template.HTML(body),
		Lang:         "zh-CN",
		Theme:        normalizeTheme(st["default_theme"]),
		Background:   normalizeBG(st["bg_style"]),
		Glass:        normalizeGlass(st["glass"]),
		ListCols:     listCols(st),
		Anim:         anim,
		AnimAuto:     animAuto,
		SkinID:       skin.ID,
		SkinHead:     skin.Head,
		SkinContact:  skin.Contact,
		SkinFeedback: skin.Feedback,
		BodyClass:    "",
		MainClass:    "site-main",
		ShellOpen:    `<div class="site-shell">`,
		ShellClose:   `</div>`,
		Foot:         template.HTML(footHTML(st, lang)),
		Feedback:     template.HTML(feedbackTab(st, lang)),
		SiteTitle:    st["site_title"],
		CSSVersion:   cssVersion(),
		Plain:        plain,
		Desc:         desc,
		Canonical:    canonical,
		OGImage:      ogImage,
		JSONLD:       ld,
		NoIndex:      noindex,
		Article:      article,
		TwitterCard:  twitterCard,
		Keywords:     keywords,
	}
	if lang == "en" {
		ctx.Lang = "en"
	}
	logo := normLogo(st["site_logo"])
	if logo != "" {
		ctx.Favicon = template.HTML(`<link rel="icon" href="` + esc(logo) + `">`)
	}
	sum := siteSummary(a.DB, st)
	if plain {
		ctx.ShellOpen = ""
		ctx.ShellClose = ""
		ctx.MainClass = "plain-main"
		ctx.BodyClass = "plain-mode"
	} else {
		ctx.Sidebar = template.HTML(frontSidebar(st, sum, fs, lang, active, cat, r.URL.RequestURI(), a.visitMapSnapshot()))
		ctx.Rail = template.HTML(frontRail(st, sum, fs, lang, r.URL.RequestURI(), a.weatherHTML(st, lang), railExtra...))
		// 顶栏只保留工具条：左上角那串「KB + 知识索引」跟左下角品牌重复，去掉。
		mast := `<header class="mast">` +
			siteTools(st, fs, lang, r.URL.RequestURI(), "mast-tools") + `</header>`
		ctx.Body = template.HTML(mast + body)
		if notice := noticeModal(st, lang); notice != "" {
			ctx.Body = template.HTML(string(ctx.Body) + notice)
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.Tpl.layout.Execute(w, ctx); err != nil {
		log.Printf("render: %v", err)
	}
}

func (a *App) renderAdmin(w http.ResponseWriter, r *http.Request, u *User, title, sub, active, body, msg string) {
	st := getSettings(a.DB)
	counts := map[string]int{}
	var pend, fb, la, trash int
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE pending_review=1 AND deleted_at=''").Scan(&pend)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM feedback WHERE handled=0").Scan(&fb)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM link_apps WHERE status='pending'").Scan(&la)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE deleted_at<>''").Scan(&trash)
	counts["pend"], counts["fb"], counts["la"], counts["trash"] = pend, fb, la, trash
	counts["cm"] = pendingCommentCount(a.DB)
	lang := langFromRequest(r)
	title = localizeText(lang, title)
	sub = localizeText(lang, sub)
	msg = localizeText(lang, msg)
	body = localizeHTML(lang, body)
	pageLang := "zh-CN"
	if lang == "en" {
		pageLang = "en"
	}
	skin := a.skinPageCtx(st)
	ctx := PageCtx{
		Title:        title,
		Body:         adminShell(a.Tpl, u, title, sub, active, template.HTML(body), msg, st, counts, lang, r.URL.RequestURI()),
		Lang:         pageLang,
		Theme:        normalizeTheme(st["default_theme"]),
		Background:   normalizeBG(st["bg_style"]),
		Glass:        normalizeGlass(st["glass"]),
		ListCols:     listCols(st),
		Anim:         "off",
		AnimAuto:     false,
		SkinID:       skin.ID,
		SkinHead:     skin.Head,
		SkinContact:  skin.Contact,
		SkinFeedback: skin.Feedback,
		BodyClass:    "admin-mode",
		MainClass:    "plain-main",
		Foot:         "",
		Admin:        true,
		NoIndex:      true,
		SiteTitle:    st["site_title"],
		CSSVersion:   cssVersion(),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.Tpl.layout.Execute(w, ctx); err != nil {
		log.Printf("admin render: %v", err)
	}
}
