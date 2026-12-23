package main

// 仅在临时数据库上检查文章状态，不依赖站点数据。
import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func requireNoError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func postFormRequest(path string, fields url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fields.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func editorUnderReview(t *testing.T, a *App) *User {
	t.Helper()
	requireNoError(t, setSetting(a.DB, "review_mode", "all"))
	return &User{ID: 8, Role: "editor", Username: "review-test", NeedReview: 1}
}

func submitPendingPost(t *testing.T, a *App, u *User) int64 {
	t.Helper()
	w := httptest.NewRecorder()
	a.savePost(w, postFormRequest("/admin/post/save", url.Values{
		"title": {"review-test-post"}, "published": {"1"}, "content_format": {"md"}, "content": {"example"},
	}), u)
	var id int64
	requireNoError(t, a.DB.QueryRow("SELECT id FROM posts WHERE title=? AND pending_review=1", "review-test-post").Scan(&id))
	return id
}

func assertPostHidden(t *testing.T, a *App, id int64) {
	t.Helper()
	posts, err := a.listPublished()
	requireNoError(t, err)
	for _, p := range posts {
		if p.ID == id {
			t.Errorf("前台列表出现未获通过的文章 %q (published=%d, pending_review=%d)", p.Title, p.Published, p.PendingReview)
		}
	}
}

func TestEditorBatchPublishRequiresReview(t *testing.T) {
	a, _ := newCommentTestApp(t)
	u := editorUnderReview(t, a)
	id := submitPendingPost(t, a, u)
	a.batchPosts(httptest.NewRecorder(), postFormRequest("/admin/posts/batch", url.Values{"act": {"publish"}, "ids": {itoa(id)}}), u)
	assertPostHidden(t, a, id)
}

func TestRejectPostReturnsToDraft(t *testing.T) {
	a, _ := newCommentTestApp(t)
	id := submitPendingPost(t, a, editorUnderReview(t, a))
	a.reviewPost(httptest.NewRecorder(), postFormRequest("/admin/post/review", url.Values{"id": {itoa(id)}, "act": {"reject"}}), &User{ID: 1, Role: "admin"})
	assertPostHidden(t, a, id)
	p, err := findPost(a.DB, id)
	requireNoError(t, err)
	if p.Published != 0 || p.PendingReview != 0 {
		t.Errorf("退回后应为草稿，实际 published=%d, pending_review=%d", p.Published, p.PendingReview)
	}
}

func TestPostJSONPreservesPendingReview(t *testing.T) {
	a, _ := newCommentTestApp(t)
	sourceID := submitPendingPost(t, a, editorUnderReview(t, a))
	a.DB.SetMaxOpenConns(1)
	_, err := a.DB.Exec("INSERT INTO links(post_id,name,enabled,sort) VALUES(?, 'disabled',0,2),(?, 'active',1,1)", sourceID, sourceID)
	requireNoError(t, err)
	raw, err := exportPosts(a.DB)
	requireNoError(t, err)
	dest, _ := newCommentTestApp(t)
	requireNoError(t, importPostsData(dest.DB, raw, 1, "admin"))
	var id int64
	requireNoError(t, dest.DB.QueryRow("SELECT id FROM posts WHERE title=?", "review-test-post").Scan(&id))
	assertPostHidden(t, dest, id)
	links, err := readPostLinks(dest.DB, id, false)
	requireNoError(t, err)
	if len(links) != 2 || links[0].Name != "active" || links[0].Enabled != 1 || links[1].Name != "disabled" || links[1].Enabled != 0 {
		t.Fatalf("迁移后下载资源排序或状态错误：%+v", links)
	}
}

func TestURLImportRequiresReview(t *testing.T) {
	a, _ := newCommentTestApp(t)
	u := editorUnderReview(t, a)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<title>imported sample</title><p>Example</p>")
	}))
	defer srv.Close()
	a.importURLs(httptest.NewRecorder(), postFormRequest("/admin/import", url.Values{"urls": {srv.URL}, "publish": {"1"}}), u)
	var id int64
	requireNoError(t, a.DB.QueryRow("SELECT id FROM posts WHERE title='imported sample'").Scan(&id))
	assertPostHidden(t, a, id)
}

func TestSavePostLinkCheckboxes(t *testing.T) {
	a, id := newCommentTestApp(t)
	// 第一行未勾选，第二行勾选。浏览器只发送索引 1。
	a.savePost(httptest.NewRecorder(), postFormRequest("/admin/post/save", url.Values{
		"id": {itoa(id)}, "title": {"Two links"}, "published": {"1"}, "dl_name": {"inactive", "active"}, "dl_enabled": {"1"},
	}), &User{ID: 1, Role: "admin"})
	links := postLinks(a.DB, id, true)
	if len(links) != 1 || links[0].Name != "active" {
		t.Errorf("应只有第二条资源启用，实际启用 %d 条", len(links))
	}
}

func TestSavePostLinkFailureRollsBack(t *testing.T) {
	a, id := newCommentTestApp(t)
	p, err := findPost(a.DB, id)
	requireNoError(t, err)
	_, err = a.DB.Exec("INSERT INTO links(post_id,name) VALUES(?,'original')", id)
	requireNoError(t, err)
	_, err = a.DB.Exec("CREATE TRIGGER simulate_error BEFORE INSERT ON links BEGIN SELECT RAISE(ABORT,'test write error'); END")
	requireNoError(t, err)
	w := httptest.NewRecorder()
	a.savePost(w, postFormRequest("/admin/post/save", url.Values{
		"id": {itoa(id)}, "title": {"changed"}, "dl_name": {"replacement"}, "dl_enabled": {"1"},
	}), &User{ID: 1, Role: "admin"})
	after, err := findPost(a.DB, id)
	requireNoError(t, err)
	links := postLinks(a.DB, id, false)
	if after.Title != p.Title || len(links) != 1 || links[0].Name != "original" {
		loc, _ := url.QueryUnescape(w.Header().Get("Location"))
		t.Errorf("资源写入失败，文章变更=%t，剩余资源=%d，响应=%s", after.Title != p.Title, len(links), loc)
	}
}

func TestBatchDraftAndApprove(t *testing.T) {
	a, _ := newCommentTestApp(t)
	u := editorUnderReview(t, a)
	id := submitPendingPost(t, a, u)
	state := func(published, pending int) {
		t.Helper()
		p, err := findPost(a.DB, id)
		requireNoError(t, err)
		if p.Published != published || p.PendingReview != pending {
			t.Fatalf("状态为 %d/%d，期望 %d/%d", p.Published, p.PendingReview, published, pending)
		}
	}
	batch := func(act string) {
		a.batchPosts(httptest.NewRecorder(), postFormRequest("/admin/posts/batch", url.Values{"act": {act}, "ids": {itoa(id)}}), u)
	}
	review := func(user *User, act string) {
		a.reviewPost(httptest.NewRecorder(), postFormRequest("/admin/post/review", url.Values{"act": {act}, "id": {itoa(id)}}), user)
	}
	batch("draft")
	state(0, 0)
	batch("publish")
	state(1, 1)
	review(u, "approve")
	state(1, 1)
	admin := &User{ID: 1, Role: "admin"}
	review(admin, "unknown")
	state(1, 1)
	if w := postCommentForm(a, id, url.Values{"name": {"访客"}, "content": {"第一条评论"}}, "192.0.2.1"); w.Code != http.StatusNotFound {
		t.Fatal("待审核的文章不应接受评论")
	}
	review(admin, "approve")
	state(1, 0)
	review(admin, "reject")
	state(1, 0)
}

func TestPostReviewPolicy(t *testing.T) {
	editor := &User{Role: "editor", NeedReview: 1}
	for _, mode := range []string{"off", "some", "specific", "all"} {
		st := Settings{"review_mode": mode}
		if pendingReview(st, editor, 0) != 0 || pendingReview(st, &User{Role: "admin"}, 1) != 0 {
			t.Errorf("%s 模式下草稿和管理员不应送审", mode)
		}
		if (pendingReview(st, editor, 1) == 1) != (mode != "off") {
			t.Errorf("需审核编辑的状态有误：%s", mode)
		}
		if (pendingReview(st, &User{Role: "editor"}, 1) == 1) != (mode == "all") {
			t.Errorf("免审编辑的状态有误：%s", mode)
		}
	}
}

func TestPostJSONImportRollbackAndLegacyFormat(t *testing.T) {
	a, _ := newCommentTestApp(t)
	legacy := []byte(`[{"title":"legacy","published":1,"created_at":"2026-03-01 10:00"}]`)
	for i := 0; i < 2; i++ {
		requireNoError(t, importPostsData(a.DB, legacy, 1, "admin"))
	}
	var count int
	requireNoError(t, a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE title='legacy' AND published=1 AND pending_review=0").Scan(&count))
	if count != 1 {
		t.Fatalf("旧格式合并得到 %d 篇文章", count)
	}
	_, err := a.DB.Exec("CREATE TRIGGER reject_link BEFORE INSERT ON links BEGIN SELECT RAISE(ABORT,'test error'); END")
	requireNoError(t, err)
	data := []byte(`{"posts":[{"title":"a1"},{"title":"a2","links":[{"name":"link"}]}]}`)
	if err := importPostsData(a.DB, data, 1, "admin"); err == nil {
		t.Fatal("资源写入失败时应返回错误")
	}
	requireNoError(t, a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE title IN ('a1','a2')").Scan(&count))
	if count != 0 {
		t.Fatal("导入失败后留下了部分文章")
	}
}
