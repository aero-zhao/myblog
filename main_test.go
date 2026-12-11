package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSameOriginPost(t *testing.T) {
	cases := []struct {
		name   string
		host   string
		origin string
		ref    string
		want   bool
	}{
		{"no header", "blog.example.com", "", "", true},
		{"same origin", "blog.example.com", "https://blog.example.com", "", true},
		{"same referer", "blog.example.com", "", "https://blog.example.com/admin", true},
		{"cross origin", "blog.example.com", "https://evil.example.com", "", false},
		{"malformed", "blog.example.com", "://bad", "", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "https://"+c.host+"/admin/settings", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.ref != "" {
			r.Header.Set("Referer", c.ref)
		}
		if got := sameOriginPost(r); got != c.want {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestShouldGzip(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		accept string
		want   bool
	}{
		{"home", "GET", "/", "gzip, deflate", true},
		{"no gzip", "GET", "/", "", false},
		{"head", "HEAD", "/", "gzip", false},
		{"static", "GET", "/static/style.css", "gzip", false},
		{"backup download", "GET", "/admin/backup/download", "gzip", false},
		{"export", "GET", "/admin/export/posts", "gzip", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, "http://example.com"+c.path, nil)
		if c.accept != "" {
			r.Header.Set("Accept-Encoding", c.accept)
		}
		if got := shouldGzip(r); got != c.want {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestSiteToolsGitHubSetting(t *testing.T) {
	st := Settings{"site_github": "github.com/example/repo", "site_title": "Test"}
	page := siteTools(st, nil, "zh", "/", "rail-tools")
	if !strings.Contains(page, `href="http://github.com/example/repo"`) {
		t.Fatalf("missing configured GitHub link: %s", page)
	}
	st["site_github"] = ""
	page = siteTools(st, nil, "zh", "/", "rail-tools")
	if strings.Contains(page, "gh-link") {
		t.Fatalf("empty setting should hide GitHub link: %s", page)
	}
}

func TestVisitMapAggregation(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "visit-map-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	ts := nowStr()
	insert := func(ip, method, path string, status int) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO access_log(ip,method,path,status,created_at) VALUES(?,?,?,?,?)", ip, method, path, status, ts); err != nil {
			t.Fatal(err)
		}
	}
	insert("114.114.114.114", "GET", "/", 200)
	insert("114.114.114.114", "GET", "/post/1", 200)
	insert("223.5.5.5", "GET", "/guestbook", 200)
	insert("8.8.8.8", "GET", "/", 200)
	insert("127.0.0.1", "GET", "/", 200)
	insert("8.8.8.8", "GET", "/admin", 200)
	insert("8.8.8.8", "GET", "/admin/settings", 200)
	insert("114.114.114.114", "POST", "/guestbook", 200)

	vm := (&App{DB: db}).buildVisitMap()
	if vm.Total != 5 || vm.Domestic != 3 || vm.Overseas != 1 || vm.Internal != 1 || vm.Unknown != 0 {
		t.Fatalf("unexpected totals: %+v", vm)
	}
	if vm.Covered != 2 || vm.Provinces["江苏"] != 2 || vm.Provinces["浙江"] != 1 {
		t.Fatalf("unexpected provinces: %+v", vm.Provinces)
	}
	if len(vm.Top) != 2 || vm.Top[0].Name != "江苏" || vm.Top[0].Count != 2 {
		t.Fatalf("unexpected top: %+v", vm.Top)
	}
	if len(vm.Countries) != 1 || vm.Countries[0].Count != 1 || vm.Countries[0].Name == "" {
		t.Fatalf("unexpected countries: %+v", vm.Countries)
	}
	html := visitMapHTML(vm, "zh", false)
	for _, want := range []string{`中国各地访问分布地图`, `data-region="江苏"`, `江苏：2 次`, `近 30 天访问`, `境外 1`, `内网 1`} {
		if !strings.Contains(html, want) {
			t.Fatalf("map html missing %q", want)
		}
	}
	page := visitMapPageHTML(vm, "zh")
	if !strings.Contains(page, "境外访问来源") || !strings.Contains(page, vm.Countries[0].Name) {
		t.Fatalf("full map should list overseas countries: %s", page)
	}
	admin := adminVisitGeoHTML(vm, 30)
	for _, want := range []string{"地域分布", "境外访问来源", "国内访问地区", "江苏", vm.Countries[0].Name, "vm-svg-admin"} {
		if !strings.Contains(admin, want) {
			t.Fatalf("admin geo html missing %q", want)
		}
	}
}

func TestVisitMapDaysFilter(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "visit-map-days.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	insert := func(ip, ts string) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO access_log(ip,method,path,status,created_at) VALUES(?,?,?,?,?)", ip, "GET", "/", 200, ts); err != nil {
			t.Fatal(err)
		}
	}
	insert("114.114.114.114", now.Format("2006-01-02 15:04:05"))
	insert("114.114.114.114", now.AddDate(0, 0, -10).Format("2006-01-02 15:04:05"))
	app := &App{DB: db}
	if got := app.buildVisitMapForDays(7); got.Total != 1 {
		t.Fatalf("7-day total = %d, want 1", got.Total)
	}
	if got := app.buildVisitMapForDays(30); got.Total != 2 || got.Days != 30 {
		t.Fatalf("30-day total = %d days=%d, want 2/30", got.Total, got.Days)
	}
}

func TestChinaMapCoversAllProvinces(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range chinaMapShapes {
		seen[s.Name] = true
	}
	for name := range visitMapProvinceSet {
		if !seen[name] {
			t.Fatalf("map path missing province %q", name)
		}
	}
	if !seen["南海诸岛"] {
		t.Fatalf("map path missing South China Sea feature")
	}
}

func TestChinaProvinceName(t *testing.T) {
	cases := map[string]string{
		"中国|江苏省|南京市|南京新锋信息|CN":                      "江苏",
		"中国|北京市|北京市|联通|CN":                          "北京",
		"中国|广西壮族自治区|南宁市|电信|CN":                      "广西",
		"中国|香港|香港|HKT|CN":                           "香港",
		"美国|California|Mountain View|Google LLC|US": "",
		"内网": "",
	}
	for raw, want := range cases {
		if got := chinaProvinceName(raw); got != want {
			t.Fatalf("chinaProvinceName(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestFeedbackRedirectsToSubmittedPage(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "feedback-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db}
	form := url.Values{"kind": {"suggest"}, "content": {"测试反馈内容"}, "contact": {"test@example.com"}}
	r := httptest.NewRequest("POST", "http://example.com/feedback", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.postFeedback(w, r)
	if got := w.Header().Get("Location"); got != "/submitted?kind=feedback" {
		t.Fatalf("redirect = %q, want /submitted?kind=feedback", got)
	}
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM feedback").Scan(&n)
	if n != 1 {
		t.Fatalf("feedback rows = %d, want 1", n)
	}
}

func TestFormBackSeconds(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"", 5}, {"5", 5}, {"0", 0}, {"3", 3}, {"-1", 5}, {"abc", 5}, {"200", 120},
	}
	for _, c := range cases {
		if got := formBackSeconds(Settings{"form_back_sec": c.raw}); got != c.want {
			t.Fatalf("formBackSeconds(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}

func TestLinkAppStatusActions(t *testing.T) {
	pending := linkAppOps(LinkApp{ID: 1, Status: "pending"})
	if !strings.Contains(pending, `value="approve"`) || !strings.Contains(pending, `value="reject"`) {
		t.Fatalf("pending ops missing approve/reject: %s", pending)
	}
	approved := linkAppOps(LinkApp{ID: 1, Status: "approved"})
	if strings.Contains(approved, `value="approve"`) || strings.Contains(approved, ">拒绝</button>") {
		t.Fatalf("approved ops still expose approve/reject: %s", approved)
	}
	if !strings.Contains(approved, "撤回") {
		t.Fatalf("approved ops missing withdraw: %s", approved)
	}
	rejected := linkAppOps(LinkApp{ID: 1, Status: "rejected"})
	if !strings.Contains(rejected, "重新通过") || strings.Contains(rejected, ">拒绝</button>") {
		t.Fatalf("rejected ops unexpected: %s", rejected)
	}
}

func TestLinkAppApproveRejectKeepsFriendInSync(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "link-app-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db}
	u := &User{Role: "admin"}
	linkURL := "https://link-test.example.com/"
	res, err := db.Exec("INSERT INTO link_apps(name,url,note,status) VALUES(?,?,?, 'pending')", "测试友站", linkURL, "测试")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	act := func(action string) {
		form := url.Values{"id": {strconv.FormatInt(id, 10)}, "act": {action}}
		r := httptest.NewRequest("POST", "http://example.com/admin/link-app/act", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		a.actLinkApp(httptest.NewRecorder(), r, u)
	}
	status := func() string {
		var s string
		_ = db.QueryRow("SELECT status FROM link_apps WHERE id=?", id).Scan(&s)
		return s
	}
	enabled := func() int {
		var n int
		_ = db.QueryRow("SELECT enabled FROM friends WHERE url=?", linkURL).Scan(&n)
		return n
	}
	act("approve")
	if status() != "approved" || enabled() != 1 {
		t.Fatalf("after approve: status=%s enabled=%d", status(), enabled())
	}
	act("reject")
	if status() != "rejected" || enabled() != 0 {
		t.Fatalf("after reject: status=%s enabled=%d", status(), enabled())
	}
	act("approve")
	var friendCount int
	_ = db.QueryRow("SELECT COUNT(*) FROM friends WHERE url=?", linkURL).Scan(&friendCount)
	if status() != "approved" || enabled() != 1 || friendCount != 1 {
		t.Fatalf("after re-approve: status=%s enabled=%d friends=%d", status(), enabled(), friendCount)
	}
}

func TestTrashSoftDeleteRestoreAndPurge(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "trash-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db}
	p, err := findPost(db, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO links(post_id,name) VALUES(?,?)", p.ID, "测试资源"); err != nil {
		t.Fatal(err)
	}
	a.softDeletePost(p.ID)
	if _, err := findPost(db, p.ID); err == nil {
		t.Fatal("soft-deleted post should be hidden from findPost")
	}
	a.restorePost(p.ID)
	if _, err := findPost(db, p.ID); err != nil {
		t.Fatalf("restored post should be visible: %v", err)
	}
	a.softDeletePost(p.ID)
	if _, err := db.Exec("UPDATE posts SET deleted_at=? WHERE id=?", "2000-01-01 00:00", p.ID); err != nil {
		t.Fatal(err)
	}
	if err := setSetting(db, "trash_keep_days", "1"); err != nil {
		t.Fatal(err)
	}
	if n := a.purgeExpiredTrash(); n != 1 {
		t.Fatalf("purge count = %d, want 1", n)
	}
	if _, err := findPost(db, p.ID); err == nil {
		t.Fatal("expired trash post should be purged")
	}
	var links int
	_ = db.QueryRow("SELECT COUNT(*) FROM links WHERE post_id=?", p.ID).Scan(&links)
	if links != 0 {
		t.Fatalf("links not cleaned: %d", links)
	}
}

func TestProviderListAndSelect(t *testing.T) {
	st := Settings{"dl_providers": "百度网盘\n阿里云盘，夸克网盘\n\n百度网盘"}
	names := providerNames(st)
	if len(names) != 3 || names[0] != "百度网盘" || names[2] != "夸克网盘" {
		t.Fatalf("unexpected provider names: %#v", names)
	}
	if got := normalizeProviderList(""); got != defaultSettings["dl_providers"] {
		t.Fatalf("empty list should fall back to defaults, got %q", got)
	}
	page := dlProviderSelect(st, "115网盘")
	for _, want := range []string{`name="dl_provider"`, `<option value="115网盘" selected>115网盘</option>`, `百度网盘`} {
		if !strings.Contains(page, want) {
			t.Fatalf("provider select missing %q: %s", want, page)
		}
	}
}

func TestAccessRuleAddUpdateToggleDelete(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "access-rule-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db}
	u := &User{ID: 1, Role: "admin"}
	post := func(v url.Values) {
		r := httptest.NewRequest("POST", "http://example.com/admin/access/rule", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		a.addAccessRule(httptest.NewRecorder(), r, u)
	}
	post(url.Values{"act": {"add"}, "ip": {"203.0.113.7"}, "mode": {"white"}, "hours": {"2"}, "note": {"first"}})
	var id int64
	var mode, note string
	var enabled int
	_ = db.QueryRow("SELECT id,mode,note,enabled FROM ip_rules WHERE ip='203.0.113.7'").Scan(&id, &mode, &note, &enabled)
	if id == 0 || mode != "white" || note != "first" || enabled != 1 {
		t.Fatalf("rule add failed: id=%d mode=%q note=%q enabled=%d", id, mode, note, enabled)
	}
	post(url.Values{"act": {"add"}, "ip": {"203.0.113.7"}, "mode": {"white"}, "hours": {"0"}, "note": {"second"}})
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM ip_rules WHERE ip='203.0.113.7' AND mode='white'").Scan(&n)
	if n != 1 {
		t.Fatalf("duplicate rule inserted: %d", n)
	}
	_ = db.QueryRow("SELECT note FROM ip_rules WHERE id=?", id).Scan(&note)
	if note != "second" {
		t.Fatalf("rule not updated: %q", note)
	}
	post(url.Values{"act": {"toggle"}, "id": {strconv.FormatInt(id, 10)}})
	_ = db.QueryRow("SELECT enabled FROM ip_rules WHERE id=?", id).Scan(&enabled)
	if enabled != 0 {
		t.Fatalf("rule toggle failed: enabled=%d", enabled)
	}
	post(url.Values{"act": {"del"}, "id": {strconv.FormatInt(id, 10)}})
	_ = db.QueryRow("SELECT COUNT(*) FROM ip_rules WHERE id=?", id).Scan(&n)
	if n != 0 {
		t.Fatalf("rule delete failed: %d", n)
	}
}

func TestAccessPagerAndLabels(t *testing.T) {
	if got := accessPageURL(7, "agg", "1.2.3.4", 2); !strings.Contains(got, "pg=2") || !strings.Contains(got, "ip=1.2.3.4") {
		t.Fatalf("accessPageURL = %q", got)
	}
	if got := uaLabel("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36"); got != "Windows · Chrome" {
		t.Fatalf("uaLabel = %q", got)
	}
	if got := accessStatusBadge(403); !strings.Contains(got, "wait") || !strings.Contains(got, "403") {
		t.Fatalf("403 badge = %q", got)
	}
	if got := accessRuleButtons("1.2.3.4"); !strings.Contains(got, `value="black"`) || !strings.Contains(got, `value="white"`) {
		t.Fatalf("rule buttons = %q", got)
	}
}

func TestValidIPPattern(t *testing.T) {
	for _, s := range []string{"1.2.3.4", "1.2.3.*", "1.2.3.", "1.2.3.0/24", "2001:db8::1", "*"} {
		if !validIPPattern(s) {
			t.Fatalf("validIPPattern(%q) = false", s)
		}
	}
	for _, s := range []string{"", "abc", "999.2.3.4", "1.2.3.4/33", "1.2.3.4*", "1.2.3"} {
		if validIPPattern(s) {
			t.Fatalf("validIPPattern(%q) = true", s)
		}
	}
}

func TestAdminListSizeAndURL(t *testing.T) {
	cases := []struct {
		url    string
		cookie string
		want   int
	}{
		{"/admin", "", 20},
		{"/admin?ps=50", "", 50},
		{"/admin?ps=100", "myblog_admin_ps=10", 100},
		{"/admin?ps=7", "myblog_admin_ps=50", 50},
		{"/admin", "myblog_admin_ps=abc", 20},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", c.url, nil)
		if c.cookie != "" {
			r.Header.Set("Cookie", c.cookie)
		}
		if got := adminListSize(r); got != c.want {
			t.Fatalf("adminListSize(%s, %s) = %d, want %d", c.url, c.cookie, got, c.want)
		}
	}
	got := adminListURL("/admin", "draft", "go lang", 50, 3)
	want := "/admin?pg=3&ps=50&q=go+lang&status=draft"
	if got != want {
		t.Fatalf("adminListURL = %q, want %q", got, want)
	}
	gotCat := adminListURL("/admin", "all", "go lang", 50, 1, "技术 / Go")
	wantCat := "/admin?cat=%E6%8A%80%E6%9C%AF+%2F+Go&ps=50&q=go+lang&status=all"
	if gotCat != wantCat {
		t.Fatalf("adminListURL with cat = %q, want %q", gotCat, wantCat)
	}
}

func TestAdminTrashKeepCustomDays(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "trash-keep-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db}
	u := &User{ID: 1, Role: "admin"}
	post := func(v string) {
		form := url.Values{"keep_days": {v}}
		r := httptest.NewRequest("POST", "http://example.com/admin/trash/keep", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		a.adminTrashKeep(httptest.NewRecorder(), r, u)
	}
	post("45")
	if got := getSettings(db)["trash_keep_days"]; got != "45" {
		t.Fatalf("custom keep days = %q, want 45", got)
	}
	post("0")
	if got := getSettings(db)["trash_keep_days"]; got != "0" {
		t.Fatalf("permanent keep days = %q, want 0", got)
	}
	post("9999")
	if got := getSettings(db)["trash_keep_days"]; got != "0" {
		t.Fatalf("invalid value should not change setting: %q", got)
	}
}

func TestAdminPagerPrevNext(t *testing.T) {
	first := adminPager("/admin", 1, 12, 224, "", "all", 20)
	if !strings.Contains(first, `adm-page-step dis">← 上一页`) {
		t.Fatalf("first page should disable previous: %s", first)
	}
	if !strings.Contains(first, `href="/admin?pg=2&ps=20&status=all"`) {
		t.Fatalf("first page should link next: %s", first)
	}
	mid := adminPager("/admin", 3, 12, 224, "", "all", 20)
	if !strings.Contains(mid, `href="/admin?pg=2&ps=20&status=all">← 上一页`) ||
		!strings.Contains(mid, `href="/admin?pg=4&ps=20&status=all">下一页 →`) {
		t.Fatalf("middle page needs both steps: %s", mid)
	}
	last := adminPager("/admin", 12, 12, 224, "", "all", 20)
	if !strings.Contains(last, `adm-page-step dis">下一页 →`) {
		t.Fatalf("last page should disable next: %s", last)
	}
	catPager := adminPager("/admin", 1, 12, 224, "", "all", 20, "技术")
	if !strings.Contains(catPager, `href="/admin?cat=%E6%8A%80%E6%9C%AF&pg=2&ps=20&status=all"`) {
		t.Fatalf("pager should keep category: %s", catPager)
	}
}

func TestRailInfoOmitsBuildNote(t *testing.T) {
	st := Settings{"default_theme": "dark"}
	sum := Summary{Total: 224, CatTotal: 10, TagTotal: 218, Days: 5, Start: "2026-11-27", Max: "2026-11-26 14:54:42"}
	rail := frontRail(st, sum, nil, "zh", "/", "")
	if strings.Contains(rail, "建于") || strings.Contains(rail, "最近更新 2026-11-26") {
		t.Fatalf("build note should be removed from blog info: %s", rail)
	}
	if !strings.Contains(rail, "运行天数") || !strings.Contains(rail, ">5<") {
		t.Fatalf("days online should remain: %s", rail)
	}
}

func TestPostEditorFieldsFallbackContent(t *testing.T) {
	p := Post{ID: 167, ContentFormat: "md", Content: "## 旧文章正文\n\n正文还在 content 字段", ContentMD: ""}
	format, content := postEditorFields(p)
	if format != "md" || !strings.Contains(content, "旧文章正文") {
		t.Fatalf("legacy markdown in content should load into editor: format=%q content=%q", format, content)
	}
	p.ContentMD = "## 新的 Markdown"
	if _, content = postEditorFields(p); content != "## 新的 Markdown" {
		t.Fatalf("content_md should win when present: %q", content)
	}
	p = Post{ID: 1, ContentFormat: "html", Content: "<p>HTML 正文</p>", ContentMD: "## 不应使用"}
	if format, content = postEditorFields(p); format != "html" || content != "<p>HTML 正文</p>" {
		t.Fatalf("html posts should edit raw html: format=%q content=%q", format, content)
	}
}

func TestMarkdownTableRenders(t *testing.T) {
	html := mdToHTML("| 字段 | 说明 |\n| --- | --- |\n| wssa | sas |")
	for _, want := range []string{`<table class="mdtable">`, `<thead>`, `<th>字段</th>`, `<td>wssa</td>`, `<td>sas</td>`} {
		if !strings.Contains(html, want) {
			t.Fatalf("markdown table missing %q: %s", want, html)
		}
	}
	if strings.Contains(html, "| wssa") {
		t.Fatalf("table source should not leak as plain text: %s", html)
	}
	html = mdToHTML("| 名称 | 内容 |\n| --- | --- |\n| 测试 | <script>alert(1)</script> |")
	if strings.Contains(html, "<script") {
		t.Fatalf("table cell script must be sanitized: %s", html)
	}
}

func TestDockOnlyVisitMapAndFullPageLink(t *testing.T) {
	st := Settings{"site_title": "IT 运维笔记", "site_sub": "系统 · 网络 · 容器", "default_theme": "dark"}
	sum := Summary{Total: 224, Max: "2026-11-26 14:54", CatTotal: 10}
	vm := visitMapData{
		Days: 30, Total: 12, Domestic: 12, Covered: 1,
		Provinces: map[string]int{"北京": 12},
		Top:       []visitMapRank{{Name: "北京", Count: 12}},
	}
	page := frontSidebar(st, sum, nil, "zh", "home", "", "/", vm)
	for _, want := range []string{`访问地图`, `北京`, `/visit-map`, `查看完整地图`, `完整页`} {
		if !strings.Contains(page, want) {
			t.Fatalf("dock missing %q: %s", want, page)
		}
	}
	for _, bad := range []string{`热门文章`, `最新文章`, `dock-hot-list`, `/post/18`} {
		if strings.Contains(page, bad) {
			t.Fatalf("popular posts should be removed, found %q: %s", bad, page)
		}
	}
}

func TestCountryDisplayNames(t *testing.T) {
	cases := map[string]string{
		"BE": "比利时", "IR": "伊朗", "AR": "阿根廷", "IL": "以色列",
		"MN": "蒙古", "SC": "塞舌尔", "NL": "荷兰", "US": "美国", "LT": "立陶宛",
	}
	for code, want := range cases {
		if got := countryDisplay(ipRegionParts{ISOCode: code, Country: "fallback"}); got != want {
			t.Fatalf("countryDisplay(%s) = %q, want %q", code, got, want)
		}
	}
}

func TestVisitMapCountriesCollapse(t *testing.T) {
	countries := make([]visitMapRank, 0, 15)
	for i := 15; i >= 1; i-- {
		countries = append(countries, visitMapRank{Name: "国家" + strconv.Itoa(i), Count: i})
	}
	html := visitMapCountriesHTML(visitMapData{Countries: countries, Overseas: 120}, "zh")
	for _, want := range []string{"境外访问来源", "国家1", "国家12", "查看全部国家/地区", "国家15", "vm-country-all"} {
		if !strings.Contains(html, want) {
			t.Fatalf("country section missing %q", want)
		}
	}
	if !strings.Contains(html, `</div><details class="vm-all vm-country-all">`) {
		t.Fatalf("country details should sit outside the grid: %s", html)
	}
}

func TestVisitMapPageKeepsDockPreview(t *testing.T) {
	st := Settings{"site_title": "IT 运维笔记", "site_sub": "系统 · 网络 · 容器", "default_theme": "dark"}
	sum := Summary{Total: 224, Max: "2026-11-26 14:54", CatTotal: 10}
	vm := visitMapData{
		Days: 30, Total: 12, Domestic: 12, Covered: 1,
		Provinces: map[string]int{"北京": 12},
		Top:       []visitMapRank{{Name: "北京", Count: 12}},
	}
	page := frontSidebar(st, sum, nil, "zh", "visitmap", "", "/visit-map", vm)
	for _, want := range []string{`vm-card`, `vm-svg`, `当前页`, `北京`} {
		if !strings.Contains(page, want) {
			t.Fatalf("visit map dock missing %q: %s", want, page)
		}
	}
	if strings.Contains(page, `vm-open`) || strings.Contains(page, `vm-sum-link`) {
		t.Fatalf("visit map dock should not link to itself: %s", page)
	}
}

func TestVisitMapFullPageListsAllProvinces(t *testing.T) {
	vm := visitMapData{
		Days: 30, Total: 20, Domestic: 20, Covered: 2, Updated: time.Now(),
		Provinces: map[string]int{"北京": 15, "广东": 5},
		Top:       []visitMapRank{{Name: "北京", Count: 15}, {Name: "广东", Count: 5}},
	}
	page := visitMapPageHTML(vm, "zh")
	for _, want := range []string{`全国访问地图`, `各地访问次数`, `全部 34 个省级地区`, `北京`, `广东`, `台湾`, `新疆`, `>0<`} {
		if !strings.Contains(page, want) {
			t.Fatalf("full map page missing %q: %s", want, page)
		}
	}
	if n := strings.Count(page, `<div class="vm-region"`) + strings.Count(page, `<div class="vm-region is-zero"`); n != 34 {
		t.Fatalf("full map page should list 34 provinces, got %d", n)
	}
}

func TestFriendMenuLayoutAndApplyLink(t *testing.T) {
	st := Settings{"friend_links": "", "link_apply_on": "1"}
	page := friendMenu(st, []Friend{{Name: "筏然的小窝", URL: "jf.xiaoranj.com", Note: "技术笔记"}}, "zh")
	for _, want := range []string{
		`<div class="fmenu-head">`,
		`<span class="fmenu-count">1 个友站</span>`,
		`<span class="flogo">`,
		`<span class="fmeta"><b>筏然的小窝</b><i>技术笔记</i></span>`,
		`/apply-link`,
		`申请友链`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("friend menu missing %q: %s", want, page)
		}
	}
	st["link_apply_on"] = "0"
	if page := friendMenu(st, nil, "zh"); strings.Contains(page, "/apply-link") {
		t.Fatalf("apply link should be hidden: %s", page)
	}
}

func TestNewPostTemplateAndGuide(t *testing.T) {
	for _, want := range []string{"## 背景", "## 操作步骤", "## 配置示例", "## 验证结果", "## 注意事项", "```bash"} {
		if !strings.Contains(defaultPostTemplate, want) {
			t.Fatalf("default template missing %q", want)
		}
	}
	for _, want := range []string{"## 小节标题", "systemctl status nginx", "/static/uploads/", "&lt;script&gt;"} {
		if !strings.Contains(postEditorGuide, want) {
			t.Fatalf("editor guide missing %q", want)
		}
	}
	if strings.Contains(postEditorGuide, "<script>") {
		t.Fatal("editor guide must not contain a literal script tag")
	}
}

func TestStrongPasswordPolicy(t *testing.T) {
	cases := []struct {
		name, username, pw string
		ok                 bool
	}{
		{"strong", "newuser", "N3w!SecurePass#26", true},
		{"too short", "newuser", "Ab1!short", false},
		{"missing upper", "newuser", "n3w!securepass#26", false},
		{"missing lower", "newuser", "N3W!SECUREPASS#26", false},
		{"missing digit", "newuser", "New!SecurePass#", false},
		{"missing special", "newuser", "NewSecurePass2026", false},
		{"contains username", "newuser", "Newuser!Secure#26", false},
		{"contains space", "newuser", "N3w! SecurePass#26", false},
	}
	for _, c := range cases {
		got := passwordPolicyError(c.username, c.pw) == ""
		if got != c.ok {
			t.Fatalf("%s: policy ok=%v want %v (%q)", c.name, got, c.ok, passwordPolicyError(c.username, c.pw))
		}
	}
}

func TestCustomPasswordPolicy(t *testing.T) {
	defaults := loadPasswordPolicy(Settings{})
	if defaults.MinLen != 12 || !defaults.RequireUpper || !defaults.RequireLower || !defaults.RequireDigit || !defaults.RequireSpecial {
		t.Fatalf("unexpected default policy: %+v", defaults)
	}
	if !strings.Contains(defaults.Description(), "必须包含大写字母、小写字母、数字、特殊字符") {
		t.Fatalf("default description = %q", defaults.Description())
	}
	custom := loadPasswordPolicy(Settings{
		"pwd_min_len":       "8",
		"pwd_req_upper":     "0",
		"pwd_req_lower":     "0",
		"pwd_req_digit":     "0",
		"pwd_req_special":   "0",
		"pwd_forbid_name":   "0",
		"pwd_forbid_common": "0",
	})
	if custom.MinLen != 8 {
		t.Fatalf("custom min = %d", custom.MinLen)
	}
	if msg := custom.Validate("editor", "abc12345"); msg != "" {
		t.Fatalf("custom policy should allow lowercase+digits only, got %q", msg)
	}
	if msg := custom.Validate("editor", "abc1234"); msg == "" {
		t.Fatal("custom minimum length should reject 7 chars")
	}
	custom.RequireUpper = true
	if msg := custom.Validate("editor", "abc12345"); msg == "" {
		t.Fatal("custom uppercase requirement should reject lowercase-only")
	}
	if p := loadPasswordPolicy(Settings{"pwd_min_len": "5"}); p.MinLen != 8 {
		t.Fatalf("minimum must clamp to 8, got %d", p.MinLen)
	}
}

func TestTOTPAndRecoveryCodes(t *testing.T) {
	// RFC 6238 SHA1 测试向量：Unix 59 秒对应 6 位尾码 287082。
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	code, ok := totpCodeAt(secret, time.Unix(59, 0))
	if !ok || code != "287082" {
		t.Fatalf("TOTP vector = %q ok=%v, want 287082", code, ok)
	}
	if !verifyTOTP(secret, "287082", time.Unix(59, 0)) {
		t.Fatal("valid TOTP should verify")
	}
	if verifyTOTP(secret, "000000", time.Unix(59, 0)) {
		t.Fatal("wrong TOTP must not verify")
	}
	codes, stored := generateRecoveryCodes(2)
	if len(codes) != 2 || recoveryCount(stored) != 2 {
		t.Fatalf("recovery codes: %v stored=%q", codes, stored)
	}
	remaining, used := consumeRecoveryCode(stored, codes[0])
	if !used || recoveryCount(remaining) != 1 {
		t.Fatalf("first recovery code should be consumed: used=%v remaining=%q", used, remaining)
	}
	if _, used := consumeRecoveryCode(remaining, codes[0]); used {
		t.Fatal("recovery code must be one-time")
	}
}

func TestTwoFAPolicy(t *testing.T) {
	st := Settings{"twofa_policy": "off"}
	admin := &User{Role: "admin"}
	editor := &User{Role: "editor"}
	if twofaRequired(st, admin) || twofaRequired(st, editor) {
		t.Fatal("off policy should not require 2FA")
	}
	st["twofa_policy"] = "admin"
	if !twofaRequired(st, admin) || twofaRequired(st, editor) {
		t.Fatal("admin policy should require only admins")
	}
	st["twofa_policy"] = "all"
	if !twofaRequired(st, admin) || !twofaRequired(st, editor) {
		t.Fatal("all policy should require every user")
	}
}

func TestNewUserMustChangeAndStrongPassword(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "security-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db, Auth: newAuth(db, Config{})}
	admin := &User{ID: 1, Role: "admin", Username: "admin"}
	save := func(username, pw string) *httptest.ResponseRecorder {
		form := url.Values{"username": {username}, "password": {pw}, "role": {"editor"}, "enabled": {"1"}}
		r := httptest.NewRequest("POST", "http://example.com/admin/users/save", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		a.saveUser(w, r, admin)
		return w
	}
	weak := save("newuser", "Ab1!short")
	if loc := weak.Header().Get("Location"); !strings.Contains(loc, "msg=") || strings.Contains(loc, "%E5%B7%B2%E4%BF%9D%E5%AD%98") {
		t.Fatalf("weak password should be rejected: %q", loc)
	} else if parsed, _ := url.Parse(loc); !strings.Contains(parsed.Query().Get("msg"), "密码不符合当前策略") {
		t.Fatalf("weak password message = %q", parsed.Query().Get("msg"))
	}
	strong := save("newuser", "N3w!SecurePass#26")
	if loc := strong.Header().Get("Location"); !strings.Contains(loc, "%E5%B7%B2%E4%BF%9D%E5%AD%98") {
		t.Fatalf("strong password should save: %q", loc)
	}
	var must int
	var hash string
	if err := db.QueryRow("SELECT must_change_password,password FROM users WHERE username='newuser'").Scan(&must, &hash); err != nil {
		t.Fatal(err)
	}
	if must != 1 {
		t.Fatalf("new user must change password, got %d", must)
	}
	if !checkPW(hash, "N3w!SecurePass#26") {
		t.Fatal("stored password should verify with bcrypt")
	}
}

func TestRequireLoginEnforcesPasswordAndTwoFA(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "require-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db, Auth: newAuth(db, Config{})}
	if _, err := db.Exec("UPDATE users SET must_change_password=1 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	sid := "sec-test-sid"
	now := float64(time.Now().Unix())
	if _, err := db.Exec("INSERT INTO sessions(sid,uid,username,role,created_at,last_at) VALUES(?,1,'admin','admin',?,?)", sid, now, now); err != nil {
		t.Fatal(err)
	}
	req := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://example.com"+path, nil)
		r.AddCookie(&http.Cookie{Name: "sid", Value: sid})
		w := httptest.NewRecorder()
		_, ok := requireLogin(a, w, r)
		if ok {
			t.Fatalf("%s should be redirected", path)
		}
		return w
	}
	if loc := req("/admin").Header().Get("Location"); loc != "/admin/password?forced=1" {
		t.Fatalf("forced password redirect = %q", loc)
	}
	if _, err := db.Exec("UPDATE users SET must_change_password=0 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	_ = setSetting(db, "twofa_policy", "admin")
	if loc := req("/admin").Header().Get("Location"); loc != "/admin/security?enroll=1" {
		t.Fatalf("forced 2FA redirect = %q", loc)
	}
	_ = setSetting(db, "twofa_policy", "all")
	r := httptest.NewRequest("GET", "http://example.com/admin/password", nil)
	r.AddCookie(&http.Cookie{Name: "sid", Value: sid})
	w := httptest.NewRecorder()
	if _, ok := requireLogin(a, w, r); !ok {
		t.Fatalf("password change must stay reachable under 2FA policy, got %s", w.Header().Get("Location"))
	}
}

func TestIPRegionFormatting(t *testing.T) {
	cases := []struct {
		raw        string
		wantPublic string
		wantAdmin  string
		wantCity   string
	}{
		{"中国|北京|北京市|中国联通|CN", "北京", "北京 · 中国联通", "北京"},
		{"中国|广东省|深圳市|电信|CN", "广东", "广东 · 深圳 · 电信", "广东 · 深圳"},
		{"美国|加利福尼亚州|洛杉矶|Comcast|US", "美国", "美国 · 加利福尼亚州 · 洛杉矶 · Comcast", "美国 · 加利福尼亚州 · 洛杉矶"},
		{"中国|0|北京市|北京市|联通", "北京", "北京 · 联通", "北京"},
		{"内网", "内网", "内网", "内网"},
		{"", "", "未知", "未知"},
	}
	for _, c := range cases {
		if got := publicIPRegion(c.raw); got != c.wantPublic {
			t.Fatalf("publicIPRegion(%q) = %q, want %q", c.raw, got, c.wantPublic)
		}
		if got := adminIPRegion(c.raw); got != c.wantAdmin {
			t.Fatalf("adminIPRegion(%q) = %q, want %q", c.raw, got, c.wantAdmin)
		}
		if got := adminIPRegionCity(c.raw); got != c.wantCity {
			t.Fatalf("adminIPRegionCity(%q) = %q, want %q", c.raw, got, c.wantCity)
		}
	}
}

func TestIPRegionLookup(t *testing.T) {
	cases := []string{"114.114.114.114", "223.5.5.5", "8.8.8.8", "127.0.0.1", "::1"}
	for _, ip := range cases {
		raw := lookupIPRegion(ip)
		t.Logf("%s -> raw=%q public=%q admin=%q", ip, raw, publicIPRegion(raw), adminIPRegion(raw))
		if ip == "127.0.0.1" || ip == "::1" {
			if raw != "内网" {
				t.Fatalf("%s: private/loopback region = %q", ip, raw)
			}
		}
	}
}

func TestGuestbookStoresIPRegion(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "guestbook-geo-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	if err := setSetting(db, "trust_proxy", "1"); err != nil {
		t.Fatal(err)
	}
	app := &App{Cfg: Config{BehindProxy: true}, DB: db, hits: map[string]*hitBucket{}}
	form := url.Values{"name": {"测试访客"}, "content": {"这条留言用于验证 IP 属地。"}}
	r := httptest.NewRequest("POST", "http://example.com/guestbook", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-Forwarded-For", "114.114.114.114")
	r.RemoteAddr = "127.0.0.1:12345"
	w := httptest.NewRecorder()
	app.postGuestbook(w, r)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	var ip, region string
	if err := db.QueryRow("SELECT ip,ip_region FROM guestbook ORDER BY id DESC LIMIT 1").Scan(&ip, &region); err != nil {
		t.Fatal(err)
	}
	if ip != "114.114.114.114" {
		t.Fatalf("stored ip = %q", ip)
	}
	if !strings.Contains(region, "江苏省") || publicIPRegion(region) != "江苏" {
		t.Fatalf("stored region = %q, public = %q", region, publicIPRegion(region))
	}
}

func TestListColsSetting(t *testing.T) {
	if got := listCols(defaultSettings); got != "2" {
		t.Fatalf("default list cols = %q, want 2", got)
	}
	if got := listCols(Settings{"list_cols": "1"}); got != "1" {
		t.Fatalf("single list cols = %q, want 1", got)
	}
	if got := listCols(Settings{"list_cols": "bogus"}); got != "2" {
		t.Fatalf("bogus list cols = %q, want 2", got)
	}
	for in, want := range map[string]string{"1": "1", "single": "1", "one": "1", "2": "2", "": "2", "wide": "2"} {
		if got := normalizeListCols(in); got != want {
			t.Fatalf("normalizeListCols(%q) = %q, want %q", in, got, want)
		}
	}
	if ctx := (PageCtx{ListCols: "single"}); ctx.ListCols != "single" {
		t.Fatal("unreachable")
	}
}

func TestContactDock(t *testing.T) {
	st := Settings{
		"contact_dock":      "1",
		"contact_email":     "a@b.com",
		"contact_qq":        "123456",
		"contact_phone":     "+86 138 0000 1234",
		"contact_wechat":    "wx_aero",
		"contact_wechat_qr": "/static/q.png",
	}
	h := contactDock(st, "zh")
	for _, want := range []string{`class="cdock"`, `href="mailto:a@b.com"`, `href="tel:+8613800001234"`, `src="/static/q.png"`, `aria-label="QQ：123456"`, `wx_aero`} {
		if !strings.Contains(h, want) {
			t.Fatalf("contact dock missing %q: %s", want, h)
		}
	}
	if got := contactDock(Settings{"contact_dock": "0", "contact_email": "a@b.com"}, "zh"); got != "" {
		t.Fatalf("dock should be hidden when switched off, got %s", got)
	}
	// 反馈入口默认开启，所以只剩它时整栏仍然渲染
	onlyFB := contactDock(Settings{"contact_dock": "1"}, "zh")
	if !strings.Contains(onlyFB, `href="/feedback"`) || strings.Contains(onlyFB, "mailto:") {
		t.Fatalf("dock should keep only the feedback entry, got %s", onlyFB)
	}
	if got := contactDock(Settings{"contact_dock": "1", "contact_feedback": "0"}, "zh"); got != "" {
		t.Fatalf("dock should be hidden when feedback is off and nothing else is set, got %s", got)
	}
	if got := phoneDigits("(010) 8888-6666"); got != "01088886666" {
		t.Fatalf("phoneDigits = %q", got)
	}
}

func TestAnimStyle(t *testing.T) {
	cases := []struct {
		setting string
		bg      string
		want    string
		auto    bool
	}{
		{"", "orbit", "meteors", true},
		{"auto", "sakura", "petals", true},
		{"auto", "station", "orbs", true},
		{"", "mesh", "dust", true},
		{"auto", "tech", "scan", true},
		{"auto", "anime", "orbs", true},
		{"auto", "plain", "off", true},
		{"off", "orbit", "off", false},
		{"stars", "plain", "meteors", false},
		{"petals", "mesh", "petals", false},
		{"scan", "orbit", "scan", false},
		{"bogus", "orbit", "meteors", true},
	}
	for _, c := range cases {
		got, auto := animStyle(Settings{"anim_style": c.setting, "bg_style": c.bg})
		if got != c.want || auto != c.auto {
			t.Fatalf("animStyle(%q,%q) = %q,%v want %q,%v", c.setting, c.bg, got, auto, c.want, c.auto)
		}
	}
	for in, want := range map[string]string{"off": "off", "petals": "petals", "STARS": "meteors", "dust": "dust", "scan": "scan", "": "auto", "nope": "auto"} {
		if got := normalizeAnimSetting(in); got != want {
			t.Fatalf("normalizeAnimSetting(%q) = %q want %q", in, got, want)
		}
	}
}

func TestAnimFollowsBackgroundNotTheme(t *testing.T) {
	want := map[string]string{
		"orbit": "meteors", "scifi": "meteors", "station": "orbs", "atrium": "orbs",
		"anime": "orbs", "stream": "scan", "tech": "scan", "mesh": "dust",
		"dusk": "dust", "sakura": "petals", "plain": "off",
	}
	for bg, exp := range want {
		if got := animForBG(bg); got != exp {
			t.Fatalf("animForBG(%q) = %q want %q", bg, got, exp)
		}
	}
	// 三套主题都取同一种动效，证明动效不再随主题变化
	for _, theme := range []string{"dark", "light", "sepia"} {
		got, _ := animStyle(Settings{"anim_style": "auto", "bg_style": "tech", "default_theme": theme})
		if got != "scan" {
			t.Fatalf("theme %q should keep the background effect, got %q", theme, got)
		}
	}
}

func TestThemesReducedToThree(t *testing.T) {
	if len(themeList) != 3 {
		t.Fatalf("themeList should carry exactly three themes, got %d", len(themeList))
	}
	for _, th := range themeList {
		switch th[0] {
		case "dark", "light", "sepia":
		default:
			t.Fatalf("unexpected theme %q", th[0])
		}
	}
	if got := normalizeTheme("sakura"); got != "light" {
		t.Fatalf("legacy sakura should map to light, got %q", got)
	}
	if strings.Contains(themeSwitch(Settings{"default_theme": "dark"}, "zh"), "樱花") {
		t.Fatal("theme switcher should no longer offer sakura")
	}
}

func TestMusicDock(t *testing.T) {
	st := Settings{
		"music_on":     "1",
		"music_volume": "48",
		"music_tracks": "夜航 | /static/music/night.mp3\nhttps://cdn.example.com/a.mp3\njavascript:alert(1) | javascript:alert(1)",
	}
	h := musicDock(st, "zh")
	for _, want := range []string{`class="mplay"`, `data-vol="48"`, `夜航`, `/static/music/night.mp3`, `https://cdn.example.com/a.mp3`} {
		if !strings.Contains(h, want) {
			t.Fatalf("music dock missing %q: %s", want, h)
		}
	}
	if strings.Contains(h, "javascript:") {
		t.Fatalf("unsafe url leaked: %s", h)
	}
	if got := musicDock(Settings{"music_on": "0", "music_tracks": "/static/music/night.mp3"}, "zh"); got != "" {
		t.Fatalf("music should hide when switched off, got %s", got)
	}
	if got := musicDock(Settings{"music_on": "1", "music_tracks": "  "}, "zh"); got != "" {
		t.Fatalf("music should hide without tracks, got %s", got)
	}
}

func TestSakuraThemeRetired(t *testing.T) {
	// 樱花主题在 2.15.0 下线：旧值归到浅色，但「樱花天空」背景仍然保留
	if got := normalizeTheme("sakura"); got != "light" {
		t.Fatalf("normalizeTheme(sakura) = %q", got)
	}
	if got := normalizeBG("sakura"); got != "sakura" {
		t.Fatalf("normalizeBG(sakura) = %q", got)
	}
	if got := animForBG("sakura"); got != "petals" {
		t.Fatalf("sakura background should keep petals, got %q", got)
	}
}

func TestMusicTracksParse(t *testing.T) {
	st := Settings{"music_tracks": "a | /m/1.mp3\n\n/m/2.mp3\n# 注释 | /m/3.mp3"}
	list := musicTracks(st)
	if len(list) != 2 {
		t.Fatalf("want 2 tracks, got %d: %+v", len(list), list)
	}
	if list[0].Name != "a" || list[0].URL != "/m/1.mp3" {
		t.Fatalf("bad first track: %+v", list[0])
	}
	if list[1].Name != "2.mp3" {
		t.Fatalf("name should fall back to filename, got %+v", list[1])
	}
}

func TestFooterOmitsContactBlock(t *testing.T) {
	st := Settings{
		"contact_dock":   "1",
		"contact_email":  "a@b.com",
		"contact_qq":     "123456",
		"contact_wechat": "wx_aero",
		"contact_phone":  "13800001234",
	}
	h := footHTML(st, "zh")
	foot, _, _ := strings.Cut(h, `<nav class="cdock"`)
	for _, bad := range []string{"foot-block", "foot-h", "mailto:a@b.com", "123456", "wx_aero"} {
		if strings.Contains(foot, bad) {
			t.Fatalf("footer should not repeat contact info, found %q: %s", bad, foot)
		}
	}
	if !strings.Contains(foot, "foot-bottom is-solo") {
		t.Fatalf("footer bottom should drop the divider line, got %s", foot)
	}
	if !strings.Contains(h, "cdock") {
		t.Fatalf("footer should still render the right dock: %s", h)
	}
}

func TestAutoBackupDeleteGuards(t *testing.T) {
	for _, bad := range []string{"", "..", "../myblog-auto-x.tar.gz", "/etc/passwd", "myblog-auto-x.tar.gz.part", "other.tar.gz", "http://evil/myblog-auto-1.tar.gz"} {
		if validAutoBackupName(bad) {
			t.Fatalf("name %q must be rejected", bad)
		}
	}
	if !validAutoBackupName("myblog-auto-20261210-101500.000000000.tar.gz") {
		t.Fatal("legit backup name rejected")
	}
}

func TestAutoBackupListHasDeleteAndCleansParts(t *testing.T) {
	dir := t.TempDir()
	a := &App{Cfg: Config{BackupDir: dir}}
	good := filepath.Join(dir, "myblog-auto-20261210-101500.000000000.tar.gz")
	part := filepath.Join(dir, "myblog-auto-20261210-111500.000000000.tar.gz.part")
	other := filepath.Join(dir, "deploy-v2.12.2-2026-12-10-1200")
	for _, p := range []string{good, part, other} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	html := a.adminAutoBackupHTML(Settings{})
	if !strings.Contains(html, "/admin/backup/auto/delete") || !strings.Contains(html, "清空全部自动备份") {
		t.Fatalf("backup list missing manual delete entries: %s", html)
	}
	if strings.Contains(html, "deploy-v2.12.2") {
		t.Fatalf("list should only show auto backups: %s", html)
	}
	a.cleanStaleBackupParts()
	if _, err := os.Stat(part); err == nil {
		t.Fatal("stale .part file should be removed")
	}
	for _, p := range []string{good, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s should be kept: %v", p, err)
		}
	}
}

func TestBackupConfigSourcesSkipsMissing(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	nginx := filepath.Join(dir, "myblog.conf")
	if err := os.WriteFile(envFile, []byte("A=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nginx, []byte("server{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{Cfg: Config{
		EnvFile:     envFile,
		NginxConf:   nginx,
		PortFile:    filepath.Join(dir, "no-port.conf"),
		ServiceName: "myblog-nonexistent-for-test",
	}}
	srcs := a.backupConfigSources()
	got := map[string]string{}
	for _, s := range srcs {
		got[s.Name] = s.Path
	}
	if got["config/myblog.env"] != envFile || got["config/nginx.conf"] != nginx {
		t.Fatalf("existing config files should be packed: %+v", got)
	}
	for _, name := range []string{"config/port.conf", "config/myblog.service", "config/tls-cert.pem"} {
		if _, ok := got[name]; ok {
			t.Fatalf("%s should be skipped when missing: %+v", name, got)
		}
	}
	if names := a.backupConfigFiles(); len(names) != len(srcs) {
		t.Fatalf("backupConfigFiles out of sync: %v vs %v", names, srcs)
	}
}

func TestMusicPlaylistIndependentOfTheme(t *testing.T) {
	st := Settings{
		"music_on":     "1",
		"music_volume": "40",
		"music_dark":   "夜航 | /static/music/dark.wav",
		"music_sepia":  "旧纸 | /static/music/sepia.wav",
		"music_tracks": "通用 | /static/music/all.wav\nhttps://cdn.example.com/x.mp3",
	}
	h := musicDock(st, "zh")
	for _, want := range []string{`"all"`, `/static/music/all.wav`, `https://cdn.example.com/x.mp3`} {
		if !strings.Contains(h, want) {
			t.Fatalf("dock missing %q: %s", want, h)
		}
	}
	// 2.16.0：歌单不再跟主题绑定，旧的主题曲目键不参与渲染
	for _, unwanted := range []string{`"themes"`, `/static/music/dark.wav`, `/static/music/sepia.wav`, `MutationObserver`} {
		if strings.Contains(h, unwanted) {
			t.Fatalf("music must not follow theme, found %q: %s", unwanted, h)
		}
	}
	if got := musicDock(Settings{"music_on": "1", "music_dark": "/static/music/dark.wav"}, "zh"); got != "" {
		t.Fatalf("legacy per-theme tracks must be ignored: %s", got)
	}
	if got := musicDock(Settings{"music_on": "1", "music_tracks": "javascript:alert(1)"}, "zh"); got != "" {
		t.Fatalf("unsafe url should be dropped: %s", got)
	}
	if got := musicDock(Settings{"music_tracks": "/static/music/a.mp3"}, "zh"); got != "" {
		t.Fatalf("music off must hide the dock: %s", got)
	}
}
func TestPlainBackgroundDropsAnim(t *testing.T) {
	if s, auto := animStyle(Settings{"anim_style": "auto", "bg_style": "plain"}); s != "off" || !auto {
		t.Fatalf("plain bg should turn anim off in auto mode, got %q %v", s, auto)
	}
	if s, _ := animStyle(Settings{"anim_style": "auto", "bg_style": "station"}); s != "orbs" {
		t.Fatalf("station bg should use orbs, got %q", s)
	}
	if s, _ := animStyle(Settings{"anim_style": "stars", "bg_style": "plain"}); s != "meteors" {
		t.Fatalf("legacy stars value should resolve to meteors, got %q", s)
	}
}

func TestQRSettingKeyMapping(t *testing.T) {
	cases := map[string]string{"wechat": "contact_wechat_qr", "qq": "contact_qq_qr", "": "", "site_title": "", "contact_dock": ""}
	for kind, want := range cases {
		if got, _ := qrSettingKey(kind); got != want {
			t.Fatalf("qrSettingKey(%q) = %q, want %q", kind, got, want)
		}
	}
}

func TestQRUploadPanelRendersDedicatedForms(t *testing.T) {
	off := qrUploadPanel(Settings{})
	for _, want := range []string{"/admin/contact/qr", `name="kind" value="wechat"`, `name="kind" value="qq"`, "未上传", "联系方式二维码", "contact-qr"} {
		if !strings.Contains(off, want) {
			t.Fatalf("qr panel missing %q: %s", want, off)
		}
	}
	if strings.Contains(off, "/admin/contact/qr/remove") {
		t.Fatalf("empty panel should not offer a clear button: %s", off)
	}
	on := qrUploadPanel(Settings{"contact_wechat_qr": "/static/uploads/wx.png", "contact_qq_qr": "https://cdn.example.com/qq.png"})
	if !strings.Contains(on, `src="/static/uploads/wx.png"`) || !strings.Contains(on, `src="https://cdn.example.com/qq.png"`) {
		t.Fatalf("panel should preview current QR images: %s", on)
	}
	if !strings.Contains(on, "/admin/contact/qr/remove") || !strings.Contains(on, "已启用") {
		t.Fatalf("panel should offer clear action when set: %s", on)
	}
}

func TestAdminContactQRUploadReplacesAndRemovesFile(t *testing.T) {
	dir := t.TempDir()
	uploads := filepath.Join(dir, "uploads")
	if err := os.MkdirAll(uploads, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(filepath.Join(dir, "qr-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	a := &App{DB: db, Cfg: Config{UploadDir: uploads, MaxUploadSize: 2 << 20}}
	admin := &User{ID: 1, Role: "admin"}

	post := func(kind string, payload []byte) *httptest.ResponseRecorder {
		body := &bytes.Buffer{}
		mw := multipart.NewWriter(body)
		_ = mw.WriteField("kind", kind)
		fw, err := mw.CreateFormFile("file", "qr.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(payload); err != nil {
			t.Fatal(err)
		}
		_ = mw.Close()
		r := httptest.NewRequest("POST", "http://example.com/admin/contact/qr", body)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		a.adminContactQR(w, r, admin)
		return w
	}

	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 64)...)
	if w := post("wechat", png); w.Code != http.StatusSeeOther {
		t.Fatalf("upload status = %d", w.Code)
	}
	first := getSettings(db)["contact_wechat_qr"]
	if !strings.HasPrefix(first, "/static/uploads/") {
		t.Fatalf("wechat qr setting = %q", first)
	}
	firstFile := filepath.Join(uploads, filepath.Base(first))
	if _, err := os.Stat(firstFile); err != nil {
		t.Fatalf("uploaded file missing: %v", err)
	}

	post("wechat", png)
	second := getSettings(db)["contact_wechat_qr"]
	if second == first {
		t.Fatal("re-upload should point the setting at the new file")
	}
	if _, err := os.Stat(firstFile); err == nil {
		t.Fatal("previous QR file should be deleted after replacement")
	}

	// 外链二维码不允许被本地清理逻辑误删
	_ = setSetting(db, "contact_qq_qr", "https://cdn.example.com/qq.png")
	r := httptest.NewRequest("POST", "http://example.com/admin/contact/qr/remove", strings.NewReader("kind=qq"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.adminContactQRRemove(w, r, admin)
	if v := getSettings(db)["contact_qq_qr"]; v != "" {
		t.Fatalf("qq qr should be cleared, got %q", v)
	}

	// 只有管理员能改
	r2 := httptest.NewRequest("POST", "http://example.com/admin/contact/qr/remove", strings.NewReader("kind=wechat"))
	r2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w2 := httptest.NewRecorder()
	a.adminContactQRRemove(w2, r2, &User{ID: 2, Role: "editor"})
	if v := getSettings(db)["contact_wechat_qr"]; v == "" {
		t.Fatal("editor must not clear admin-only contact QR")
	}
}

func TestAdminSettingsPageHasQRUploadCard(t *testing.T) {
	src, err := os.ReadFile("admin_pages.go")
	if err != nil {
		t.Fatal(err)
	}
	code := string(src)
	if strings.Contains(code, `name="contact_wechat_file"`) || strings.Contains(code, `name="contact_qq_file"`) {
		t.Fatal("legacy QR file inputs inside the main settings form should be gone")
	}
	if !strings.Contains(code, "qrUploadPanel(st)") {
		t.Fatal("settings page should append the dedicated QR upload panel")
	}
	html := qrUploadPanel(Settings{})
	if !strings.Contains(html, `id="contact-qr"`) || !strings.Contains(html, `action="/admin/contact/qr"`) {
		t.Fatalf("QR panel should post to its own endpoint: %s", html)
	}
	if !strings.Contains(html, "f.form.submit()") {
		t.Fatal("QR panel should upload as soon as a file is chosen")
	}
}
