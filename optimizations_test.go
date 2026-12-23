package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublishedFiltersAndNeighbors(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	if _, err := a.DB.Exec("DELETE FROM posts"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 29; i++ {
		cat, tags := "系统", "Go；教程、LINUX"
		if i%2 == 0 {
			cat = "其他"
			tags = "Golang"
		}
		_, err := a.DB.Exec("INSERT INTO posts(id,title,category,summary,content,content_md,created_at,tags) VALUES (?,?,?,?,?,?,?,?)", i, fmt.Sprintf("Title %d", i), cat, "简介", "ÄBC 100%_test", "not needed", "2026-01-01", tags)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DB.Exec("UPDATE posts SET pending_review=(id=28), published=(id!=29), deleted_at=CASE WHEN id=27 THEN '2026' ELSE '' END"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		cat, tag, query          string
		page, total, first, size int
	}{
		{"", "", "", 1, 26, 26, 10}, {"", "", "", 9, 26, 6, 6}, {"系统", "go", "title äbc %_", 1, 13, 25, 10},
		{"其他", "Go", "", 1, 0, 0, 0}, {"", "linux", "", 2, 13, 5, 3}, {"", "", "%_none", 1, 0, 0, 0},
	} {
		got, err := a.publishedPage(ctx, tc.cat, tc.tag, strings.Fields(tc.query), tc.page, 10)
		if err != nil || got.Total != tc.total || len(got.Posts) != tc.size {
			t.Fatalf("%+v => %d/%d %v", tc, got.Total, len(got.Posts), err)
		}
		if len(got.Posts) > 0 {
			p := got.Posts[0]
			if p.ID != int64(tc.first) || p.Content != "" || p.ContentMD != "" {
				t.Fatalf("unexpected card %+v", p)
			}
		}
	}
	p, err := findPost(a.DB, 25)
	if err != nil {
		t.Fatal(err)
	}
	links := a.neighborLinks(ctx, p, "zh")
	if !strings.Contains(links, "/post/26") || !strings.Contains(links, "/post/24") {
		t.Fatal(links)
	}
	feed, err := a.recentFeed(ctx)
	if err != nil || len(feed) != 20 || feed[0].ID != 26 || feed[19].ID != 7 {
		t.Fatalf("feed len %d %v", len(feed), err)
	}
}

func TestAdminPaginationPermissions(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	_, err := a.DB.Exec(`DELETE FROM post_perms;
	DELETE FROM posts;
	INSERT INTO posts(id,title,category,author_id,published,pending_review,content_md,deleted_at) VALUES
	(1,'own','A',12,1,0,'My own TEXT',''),
	(2,'shared','B',24,0,1,'My shared TEXT',''),
	(3,'private','B',24,1,0,'My private TEXT',''),
	(4,'trash','C',12,1,0,'My old TEXT','2026');
	INSERT INTO post_perms(post_id,user_id) VALUES(2,12)`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		role, query, cat, status          string
		page, visible, matches, total, id int
	}{
		{"admin", "", "", "all", 1, 3, 3, 3, 3},
		{"editor", "", "", "all", 1, 2, 2, 2, 2},
		{"editor", "", "", "all", 2, 2, 2, 2, 1},
		{"editor", "", "B", "pending", 1, 2, 1, 1, 2},
		{"editor", "TeXt", "A", "all", 1, 2, 2, 1, 1},
		{"editor", "private", "", "all", 1, 2, 0, 0, 0},
		{"editor", "my shared", "", "draft", 1, 2, 1, 1, 2},
		{"editor", "", "B", "published", 1, 2, 1, 0, 0},
		{"editor", "trash", "", "all", 1, 2, 0, 0, 0},
	} {
		result, err := a.adminPostList(context.Background(), &User{ID: 12, Role: tc.role}, tc.query, tc.cat, tc.status, tc.page, 1)
		if err != nil || result.Total != tc.total || result.Visible != tc.visible || result.Matches != tc.matches || len(result.Posts) != min(1, tc.total) {
			t.Fatalf("case %+v result %+v error %v", tc, result, err)
		}
		if tc.total != 0 && (int(result.Posts[0].ID) != tc.id || result.Posts[0].ContentMD != "") {
			t.Fatalf("case %+v posts %+v", tc, result.Posts)
		}
	}
}

func TestAccessLoggingAndBlockRulesIndependent(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	if err := setSetting(a.DB, "access_on", "0"); err != nil {
		t.Fatal(err)
	}
	a.startAccessLogger()
	r := httptest.NewRequest("GET", a.Cfg.PublicURL+"/", nil)
	r.RemoteAddr = "192.0.2.77:1234"
	visit := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("HTTP %d, want %d", w.Code, want)
		}
	}
	visit(200)
	a.addTempBan("192.0.2.77", 10, "test")
	visit(403)
	if err := setSetting(a.DB, "access_on", "1"); err != nil {
		t.Fatal(err)
	}
	visit(403)
	a.stopAccessLogger()
	var count, status int
	if err := a.DB.QueryRow("SELECT COUNT(*),max(status) FROM access_log").Scan(&count, &status); err != nil || count != 1 || status != 403 {
		t.Fatalf("access logs %d status %d err %v", count, status, err)
	}
}

func TestBackupArchiveChecksums(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	a.Cfg.UploadDir = filepath.Join(a.Cfg.BaseDir, "uploads")
	if err := os.MkdirAll(a.Cfg.UploadDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Cfg.UploadDir, "sample.png"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := a.writeBackupArchive(&archive); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	gz.Close()
	check := func(data []byte, want string) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "test.tar.gz")
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err := extractBackupArchive(file, t.TempDir())
		if want == "" {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("wanted %q, got %v", want, err)
		}
	}
	check(archive.Bytes(), "")
	check(archive.Bytes()[:archive.Len()-4], "结尾损坏")
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	tw := tar.NewWriter(z)
	tr := tar.NewReader(bytes.NewReader(raw))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == "static/uploads/sample.png" {
			data[0] ^= 1
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	check(out.Bytes(), "校验失败")
}

func TestMediaReferencesAndCleanup(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	a.Cfg.UploadDir = t.TempDir()
	ctx := context.Background()
	for _, name := range []string{"article.jpg", "logo.png", "test.mp4"} {
		if err := os.WriteFile(filepath.Join(a.Cfg.UploadDir, name), []byte("example"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.DB.Exec("UPDATE posts SET deleted_at='2025', content_md='![](/static/uploads/article.jpg)'"); err != nil {
		t.Fatal(err)
	}
	if err := setSetting(a.DB, "test_image", "/static/uploads/logo.png?x=3"); err != nil {
		t.Fatal(err)
	}
	check := func(action string, want int, names ...string) {
		t.Helper()
		n, err := a.changeMedia(ctx, action, names)
		if n != want || err != nil {
			t.Fatalf("action %s count %d want %d error %v", action, n, want, err)
		}
	}
	check("trash", 1, "article.jpg", "logo.png", "test.mp4", "../test.mp4", "unknown.txt")
	check("restore", 1, "test.mp4")
	check("trash", 1, "test.mp4")
	if err := setSetting(a.DB, "media", "test.mp4"); err != nil {
		t.Fatal(err)
	}
	check("purge", 0, "test.mp4")
	if err := setSetting(a.DB, "media", ""); err != nil {
		t.Fatal(err)
	}
	check("purge", 1, "test.mp4")
	if _, err := os.Stat(filepath.Join(a.mediaTrash(), "test.mp4")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestResponsiveMedia(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	a.Cfg.UploadDir = t.TempDir()
	src := filepath.Join(a.Cfg.UploadDir, "sample.png")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 900, 450))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	body := a.articleImages(`<img src="/static/uploads/sample.png"><img src="https://example.org/2.jpg">`)
	if strings.Count(body, `loading="lazy"`) != 1 || !strings.Contains(body, "thumb=640 640w") || firstImageSrc(body) != "/static/uploads/sample.png" {
		t.Fatal(body)
	}
	res := publicPage(t, a, "/static/uploads/sample.png?thumb=640")
	cfg, err := png.DecodeConfig(res.Body)
	if err != nil || cfg.Width != 640 || cfg.Height != 320 {
		t.Fatalf("thumbnail dimensions %+v %v", cfg, err)
	}
	original := publicPage(t, a, "/static/uploads/sample.png")
	cfg, err = png.DecodeConfig(original.Body)
	if err != nil || cfg.Width != 900 {
		t.Fatal("original missing")
	}
}

func TestOpsMetrics(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	a.sampleResources()
	a.metrics.query("test", time.Now().Add(-time.Second))
	a.metrics.request(time.Second, 500)
	a.recordBackupEvent("定时", fmt.Errorf("temporary failure"))
	a.recordBackupEvent("下载", nil)
	b := &App{Cfg: a.Cfg}
	b.loadMetrics()
	if len(b.metrics.history.Samples) != 1 || b.metrics.history.Samples[0].DB == 0 || !strings.Contains(b.backupHealth(false), "50.0%") || !strings.Contains(b.backupHealth(true), "temporary failure") {
		t.Fatal("monitoring history not saved")
	}
	if !strings.Contains(a.metricsHTML(), "test") || a.metrics.queries["test"].Slow != 1 || a.metrics.requests.Errors != 1 {
		t.Fatal("slow query and errors not counted")
	}
}

func TestEditorPreview(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	if _, err := a.DB.Exec("UPDATE users SET must_change_password=0 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	u, err := getUserByID(a.DB, 1)
	if err != nil {
		t.Fatal(err)
	}
	sid := a.Auth.issueSession(httptest.NewRecorder(), httptest.NewRequest("GET", "/admin", nil), u)
	for _, tc := range []struct {
		cookie, origin string
		status         int
	}{{"", "", 401}, {sid, "https://other.invalid", 403}, {sid, a.Cfg.PublicURL, 200}} {
		r := httptest.NewRequest("POST", a.Cfg.PublicURL+"/admin/post/preview", strings.NewReader("**body**\n\n<script>bad()</script>"))
		r.Header.Set("Origin", tc.origin)
		r.AddCookie(&http.Cookie{Name: "sid", Value: tc.cookie})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("expected %d, got %d", tc.status, w.Code)
		}
		if w.Code == 200 {
			var data struct{ HTML string }
			if json.Unmarshal(w.Body.Bytes(), &data) != nil || strings.Contains(data.HTML, "<script") || !strings.Contains(data.HTML, "<strong>body</strong>") {
				t.Fatal(data)
			}
		}
	}
}
