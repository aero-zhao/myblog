package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func newCommentTestApp(t *testing.T) (*App, int64) {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "comments-test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	var postID int64
	if err := db.QueryRow("SELECT id FROM posts ORDER BY id LIMIT 1").Scan(&postID); err != nil {
		t.Fatalf("需要一篇种子文章：%v", err)
	}
	app := &App{Cfg: Config{}, DB: db, hits: map[string]*hitBucket{}}
	return app, postID
}

func postCommentForm(app *App, postID int64, form url.Values, ip string) *httptest.ResponseRecorder {
	path := "http://example.com/post/" + itoa(postID) + "/comment"
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = ip + ":54321"
	w := httptest.NewRecorder()
	app.postComment(w, r)
	return w
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf []byte
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}

func TestPostCommentGuestHappyPath(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if err := setSetting(app.DB, "comment_review", "0"); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"name": {"张三"}, "email": {"zhang@example.com"}, "content": {"遇到同样的问题，改完 nginx 配置后正常了。"}}
	w := postCommentForm(app, postID, form, "203.0.113.9")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d body=%s", w.Code, w.Body.String())
	}
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "cok=1") || !strings.Contains(loc, "#comments") {
		t.Fatalf("location = %q", loc)
	}
	var status, name, email, region string
	var parent int64
	err := app.DB.QueryRow("SELECT status,name,email,parent_id,ip_region FROM comments ORDER BY id DESC LIMIT 1").Scan(&status, &name, &email, &parent, &region)
	if err != nil {
		t.Fatal(err)
	}
	if status != commentApproved {
		t.Fatalf("status = %q, want approved", status)
	}
	if name != "张三" || email != "zhang@example.com" || parent != 0 {
		t.Fatalf("row = %q %q %d", name, email, parent)
	}
	if region == "" {
		t.Fatal("属地未写入")
	}
	if n := commentCount(app.DB, postID); n != 1 {
		t.Fatalf("commentCount = %d", n)
	}
}

func TestPostCommentReviewQueue(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if err := setSetting(app.DB, "comment_review", "1"); err != nil {
		t.Fatal(err)
	}
	w := postCommentForm(app, postID, url.Values{"name": {"访客"}, "content": {"这条需要先审核。"}}, "198.51.100.7")
	if !strings.Contains(w.Header().Get("Location"), "cwait=1") {
		t.Fatalf("location = %q", w.Header().Get("Location"))
	}
	var status string
	if err := app.DB.QueryRow("SELECT status FROM comments ORDER BY id DESC LIMIT 1").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != commentPending {
		t.Fatalf("status = %q, want pending", status)
	}
	if n := commentCount(app.DB, postID); n != 0 {
		t.Fatalf("待审评论不应计入公开数量，got %d", n)
	}
	if n := pendingCommentCount(app.DB); n != 1 {
		t.Fatalf("pendingCommentCount = %d", n)
	}
}

func TestPostCommentRateLimit(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if err := setSetting(app.DB, "comment_wait_sec", "60"); err != nil {
		t.Fatal(err)
	}
	first := postCommentForm(app, postID, url.Values{"name": {"同一个人"}, "content": {"第一条评论内容。"}}, "203.0.113.20")
	if first.Code != http.StatusSeeOther {
		t.Fatalf("first status = %d", first.Code)
	}
	second := postCommentForm(app, postID, url.Values{"name": {"同一个人"}, "content": {"第二条评论内容。"}}, "203.0.113.20")
	loc := second.Header().Get("Location")
	if !strings.Contains(loc, "cerr=") {
		t.Fatalf("second location = %q", loc)
	}
	var n int
	if err := app.DB.QueryRow("SELECT COUNT(*) FROM comments").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("comments = %d, want 1", n)
	}
}

func TestPostCommentValidation(t *testing.T) {
	app, postID := newCommentTestApp(t)
	cases := []struct {
		name string
		form url.Values
	}{
		{"空昵称", url.Values{"name": {" "}, "content": {"内容足够长的一条评论。"}}},
		{"内容过短", url.Values{"name": {"张三"}, "content": {"短"}}},
		{"邮箱格式", url.Values{"name": {"张三"}, "email": {"not-an-email"}, "content": {"内容足够长的一条评论。"}}},
	}
	for i, c := range cases {
		w := postCommentForm(app, postID, c.form, "203.0.113."+itoa(int64(30+i)))
		if !strings.Contains(w.Header().Get("Location"), "cerr=") {
			t.Fatalf("%s: location = %q", c.name, w.Header().Get("Location"))
		}
	}
	var n int
	if err := app.DB.QueryRow("SELECT COUNT(*) FROM comments").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("非法提交不应入库，got %d", n)
	}
}

func TestPostCommentHoneypotMarkedSpam(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if err := setSetting(app.DB, "comment_review", "0"); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"name": {"bot"}, "content": {"买流量找我们，价格最低。"}, "website": {"http://spam.example"}}
	postCommentForm(app, postID, form, "203.0.113.40")
	var status string
	if err := app.DB.QueryRow("SELECT status FROM comments ORDER BY id DESC LIMIT 1").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != commentSpam {
		t.Fatalf("status = %q, want spam", status)
	}
	if n := commentCount(app.DB, postID); n != 0 {
		t.Fatalf("垃圾评论不应公开，got %d", n)
	}
}

func TestPostCommentReplyStaysOneLevel(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if err := setSetting(app.DB, "comment_review", "0"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.Exec("INSERT INTO comments(post_id,parent_id,name,content,status,created_at) VALUES(?,0,'楼主','顶层评论。','approved',?)", postID, nowStr()); err != nil {
		t.Fatal(err)
	}
	var topID int64
	if err := app.DB.QueryRow("SELECT id FROM comments ORDER BY id DESC LIMIT 1").Scan(&topID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.Exec("INSERT INTO comments(post_id,parent_id,name,content,status,created_at) VALUES(?,?,'回复者','二级回复。','approved',?)", postID, topID, nowStr()); err != nil {
		t.Fatal(err)
	}
	var childID int64
	if err := app.DB.QueryRow("SELECT id FROM comments ORDER BY id DESC LIMIT 1").Scan(&childID); err != nil {
		t.Fatal(err)
	}
	// 回复二级评论时应归到顶层，避免三层嵌套。
	got, ok := resolveCommentParent(app.DB, postID, childID)
	if !ok || got != topID {
		t.Fatalf("resolve = %d %v, want %d true", got, ok, topID)
	}
	// 跨文章回复应被拒绝。
	var otherPost int64
	if _, err := app.DB.Exec("INSERT INTO posts(title,category,content,published,created_at,updated_at,author_id,author) VALUES('另一篇','系统','正文',1,?,?,1,'admin')", nowStr(), nowStr()); err != nil {
		t.Fatal(err)
	}
	if err := app.DB.QueryRow("SELECT id FROM posts ORDER BY id DESC LIMIT 1").Scan(&otherPost); err != nil {
		t.Fatal(err)
	}
	if _, ok := resolveCommentParent(app.DB, otherPost, topID); ok {
		t.Fatal("跨文章回复不应通过")
	}
}

func TestCommentTextPlainAndEscaping(t *testing.T) {
	raw := "第一行\r\n\r\n\r\n\r\n第二行\x00 带控制字符\t结束"
	got := commentTextPlain(raw)
	if strings.Contains(got, "\x00") || strings.Contains(got, "\t") {
		t.Fatalf("控制字符未清理：%q", got)
	}
	if strings.Contains(got, "\n\n\n") {
		t.Fatalf("空行未压缩：%q", got)
	}
	if !strings.Contains(got, "第一行\n\n第二行") {
		t.Fatalf("换行处理异常：%q", got)
	}
	box := commentTextBox(`<script>alert(1)</script>` + "\n" + "下一行")
	if strings.Contains(box, "<script>") {
		t.Fatalf("脚本未转义：%q", box)
	}
	if !strings.Contains(box, "<br>") {
		t.Fatalf("换行未转成 br：%q", box)
	}
}

func TestCommentsHTMLHidesPending(t *testing.T) {
	app, postID := newCommentTestApp(t)
	if _, err := app.DB.Exec("INSERT INTO comments(post_id,parent_id,name,content,status,created_at) VALUES(?,0,'公开','已通过的评论。','approved',?)", postID, nowStr()); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.Exec("INSERT INTO comments(post_id,parent_id,name,content,status,created_at) VALUES(?,0,'待审','还在审核的评论。','pending',?)", postID, nowStr()); err != nil {
		t.Fatal(err)
	}
	p, err := findPost(app.DB, postID)
	if err != nil {
		t.Fatal(err)
	}
	st := getSettings(app.DB)
	r := httptest.NewRequest("GET", "http://example.com/post/1", nil)
	html := app.commentsHTML(r, st, "zh", *p, commentCount(app.DB, postID))
	if !strings.Contains(html, "已通过的评论。") {
		t.Fatal("已通过评论未渲染")
	}
	if strings.Contains(html, "还在审核的评论。") {
		t.Fatal("待审评论不应出现在前台")
	}
}
