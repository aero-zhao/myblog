package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSQLiteBusyTimeoutOnEveryConnection(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "busy-timeout.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	held := make([]interface{ Close() error }, 0, 8)
	defer func() {
		for _, rows := range held {
			_ = rows.Close()
		}
	}()
	for i := 0; i < 8; i++ {
		rows, err := db.Query("PRAGMA busy_timeout")
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, rows)
		if !rows.Next() {
			t.Fatalf("connection %d returned no busy_timeout", i+1)
		}
		var got int
		if err := rows.Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != 5000 {
			t.Fatalf("connection %d busy_timeout=%d, want 5000", i+1, got)
		}
	}
}

func TestPendingReviewExcludedFromPublicQueries(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if _, err := app.DB.Exec("UPDATE posts SET published=1,pending_review=1 WHERE id=?", postID); err != nil {
		t.Fatal(err)
	}
	posts, err := app.listPublished()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range posts {
		if p.ID == postID {
			t.Fatal("pending review post leaked into public article list")
		}
	}
	st := getSettings(app.DB)
	if sum := siteSummary(app.DB, st); sum.Total != len(posts) {
		t.Fatalf("public summary total=%d, public list=%d", sum.Total, len(posts))
	}
	tpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	app.Tpl = tpl
	w := httptest.NewRecorder()
	app.postPage(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/post/%d", postID), nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("pending review detail status=%d, want 404", w.Code)
	}
	rss := httptest.NewRecorder()
	app.rss(rss, httptest.NewRequest(http.MethodGet, "/rss.xml", nil))
	if strings.Contains(rss.Body.String(), "CentOS 7 上线初始化与安全加固清单") {
		t.Fatal("pending review post leaked into RSS")
	}
}

func TestFreshInstallSeedKeepsContentAndTags(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	var content, contentMD, tags string
	if err := db.QueryRow("SELECT content,content_md,tags FROM posts WHERE title=?", "CentOS 7 上线初始化与安全加固清单").Scan(&content, &contentMD, &tags); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "## 1. 账号与登录") || content != contentMD {
		t.Fatalf("seed content was not preserved: content=%q content_md=%q", content[:min(30, len(content))], contentMD[:min(30, len(contentMD))])
	}
	if tags != "系统初始化,安全加固,CentOS" {
		t.Fatalf("seed tags=%q", tags)
	}
}

func TestCategoryRenameSynchronizesPostsAndDeleteProtection(t *testing.T) {
	app, postID := newCommentTestApp(t)
	var oldName string
	if err := app.DB.QueryRow("SELECT category FROM posts WHERE id=?", postID).Scan(&oldName); err != nil {
		t.Fatal(err)
	}
	var catID int64
	if err := app.DB.QueryRow("SELECT id FROM cats WHERE name=?", oldName).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	newName := oldName + "运维"
	form := url.Values{"id": {strconv.FormatInt(catID, 10)}, "name": {newName}}
	r := httptest.NewRequest(http.MethodPost, "/admin/cat/save", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	app.saveCat(w, r, &User{Role: "admin"})
	var got string
	if err := app.DB.QueryRow("SELECT category FROM posts WHERE id=?", postID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != newName {
		t.Fatalf("post category=%q, want %q", got, newName)
	}

	form = url.Values{"id": {strconv.FormatInt(catID, 10)}, "act": {"delete"}}
	r = httptest.NewRequest(http.MethodPost, "/admin/cat/save", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	app.saveCat(w, r, &User{Role: "admin"})
	var n int
	if err := app.DB.QueryRow("SELECT COUNT(*) FROM cats WHERE id=?", catID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("category with published posts was deleted")
	}
	if !strings.Contains(w.Header().Get("Location"), "%E6%96%87%E7%AB%A0") {
		t.Fatalf("delete protection should explain the article count: %q", w.Header().Get("Location"))
	}
}

func TestCommentVisibilityRequiresApprovedParent(t *testing.T) {
	app, postID := newCommentTestApp(t)
	insert := func(parent int64, name, status string) int64 {
		t.Helper()
		res, err := app.DB.Exec("INSERT INTO comments(post_id,parent_id,name,content,status,created_at) VALUES(?,?,?,?,?,?)", postID, parent, name, "用于验证评论父子状态的一致内容", status, nowStr())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	rootRejected := insert(0, " rejected-root ", commentSpam)
	childApproved := insert(rootRejected, "approved-child", commentApproved)
	rootApproved := insert(0, "approved-root", commentApproved)
	if got := commentCount(app.DB, postID); got != 1 {
		t.Fatalf("public comment count=%d, want 1", got)
	}
	if got := len(approvedComments(app.DB, postID)); got != 1 {
		t.Fatalf("public comments=%d, want 1", got)
	}
	if _, ok := resolveCommentParent(app.DB, postID, rootRejected); ok {
		t.Fatal("rejected root accepted as reply target")
	}
	if _, ok := resolveCommentParent(app.DB, postID, childApproved); ok {
		t.Fatal("child below rejected root accepted as reply target")
	}
	if got, ok := resolveCommentParent(app.DB, postID, rootApproved); !ok || got != rootApproved {
		t.Fatalf("approved root should be a valid reply target: id=%d ok=%v", got, ok)
	}
}

func TestCustomNotFoundUsesHTTP404(t *testing.T) {
	app, _ := newCommentTestApp(t)
	tpl, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	app.Tpl = tpl
	w := httptest.NewRecorder()
	app.notFound(w, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d, want 404", w.Code)
	}
	if !strings.Contains(w.Body.String(), "404") {
		t.Fatal("custom 404 body missing")
	}
}

func TestRSSUsesRFCDateAndStableGUID(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if _, err := app.DB.Exec("UPDATE posts SET created_at='2026-12-01 10:07' WHERE id=?", postID); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	app.rss(w, httptest.NewRequest(http.MethodGet, "http://example.com/rss.xml", nil))
	body := w.Body.String()
	guid := `<guid isPermaLink="true">http://127.0.0.1/post/` + strconv.FormatInt(postID, 10) + `</guid>`
	if !strings.Contains(body, guid) {
		t.Fatalf("RSS missing stable guid: %s", body)
	}
	date := rssDate("2026-12-01 10:07")
	parsed, err := time.Parse(time.RFC1123Z, date)
	if err != nil {
		t.Fatalf("invalid RFC1123Z pubDate %q: %v", date, err)
	}
	if parsed.Hour() != 10 || parsed.Minute() != 7 {
		t.Fatalf("pubDate changed source time: %s", date)
	}
	if !strings.Contains(body, `<pubDate>`+date+`</pubDate>`) {
		t.Fatalf("RSS missing normalized pubDate: %s", body)
	}
}

func TestArticleTOCAndCopyLabels(t *testing.T) {
	body, toc := articleWithTOC(`<h2>安装</h2><p>说明</p><h3 class="x">检查 &amp; 验证</h3><pre>nginx -t</pre>`, "zh")
	for _, want := range []string{`<h2 id="section-1">安装</h2>`, `<h3 class="x" id="section-2">检查 &amp; 验证</h3>`} {
		if !strings.Contains(body, want) {
			t.Fatalf("article heading missing %q: %s", want, body)
		}
	}
	for _, want := range []string{`href="#section-1"`, `href="#section-2"`, "检查 &amp; 验证", "本文目录"} {
		if !strings.Contains(toc, want) {
			t.Fatalf("TOC missing %q: %s", want, toc)
		}
	}
	if _, toc := articleWithTOC(`<h2>只有一个标题</h2>`, "zh"); toc != "" {
		t.Fatal("single heading should not create a redundant TOC")
	}
}

func TestTruncatePreservesUTF8(t *testing.T) {
	if got := truncate("运维知识库", 3); got != "运维知" {
		t.Fatalf("truncate=%q", got)
	}
	if got := truncate("abc", 5); got != "abc" {
		t.Fatalf("short string changed: %q", got)
	}
	if got := truncate("中文", 0); got != "" {
		t.Fatalf("zero limit=%q", got)
	}
}

func TestCleanupRateHits(t *testing.T) {
	app := &App{hits: map[string]*hitBucket{}}
	old := time.Now().Unix()/60 - 121
	app.hits["old"] = &hitBucket{minute: old, count: 10}
	app.hits["current"] = &hitBucket{minute: time.Now().Unix() / 60, count: 1}
	app.cleanupRateHits()
	if _, ok := app.hits["old"]; ok {
		t.Fatal("expired rate-limit bucket was not removed")
	}
	if _, ok := app.hits["current"]; !ok {
		t.Fatal("active rate-limit bucket was removed")
	}
}
