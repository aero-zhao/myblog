package main

import (
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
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
