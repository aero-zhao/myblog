package main

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishedPageAndNeighbors(t *testing.T) {
	a, _ := newCommentTestApp(t)
	_, err := a.DB.Exec("DELETE FROM posts")
	requireNoError(t, err)
	for i := 1; i <= 26; i++ {
		_, err = a.DB.Exec("INSERT INTO posts(id,title,category,summary,content,tags,created_at) VALUES(?,?,?,?,?,?,?)", i, fmt.Sprintf("Doc %d", i), fmt.Sprintf("C%d", i%2), "summary", fmt.Sprintf("Text%d", i), "部署，Go", "2026-07-01 10:00")
		requireNoError(t, err)
	}
	for _, stmt := range []string{"UPDATE posts SET pending_review=1 WHERE id=25", "UPDATE posts SET deleted_at='2026-08-01' WHERE id=24", "UPDATE posts SET published=0 WHERE id=22", "UPDATE posts SET summary='' WHERE id=26"} {
		_, err = a.DB.Exec(stmt)
		requireNoError(t, err)
	}
	list, err := a.publishedPage("", "", nil, 1, 3)
	requireNoError(t, err)
	if list.Total != 23 || list.Pages != 8 || len(list.Rows) != 3 || list.Rows[0].ID != 26 || list.Rows[1].ID != 23 || list.Rows[2].ID != 21 {
		t.Fatalf("首屏排序或过滤不正确: %+v", list)
	}
	if list.Rows[0].Content != "Text26" || list.Rows[1].Content != "" {
		t.Fatal("只应为缺少摘要的文章加载正文")
	}
	last, err := a.publishedPage("C1", "", nil, 500, 5)
	requireNoError(t, err)
	if last.Page != 3 || last.Total != 12 || len(last.Rows) != 2 || last.Rows[1].ID != 1 {
		t.Fatalf("分类末页错误: %+v", last)
	}
	search, err := a.publishedPage("C1", "go", []string{"text2", "DOC"}, 1, 10)
	requireNoError(t, err)
	if search.Total != 2 || len(search.Rows) != 2 || search.Rows[0].ID != 23 || search.Rows[1].ID != 21 {
		t.Fatalf("搜索结果错误: %+v", search)
	}
	empty, err := a.publishedPage("", "missing", nil, 5, 3)
	requireNoError(t, err)
	if empty.Total != 0 || empty.Page != 1 || empty.Pages != 1 || len(empty.Rows) != 0 {
		t.Fatalf("空搜索结果错误: %+v", empty)
	}
	html := a.postNeighbors(&list.Rows[1], "zh")
	if !strings.Contains(html, `href="/post/26"`) || !strings.Contains(html, `href="/post/21"`) || strings.Count(html, "href=") != 2 {
		t.Fatalf("相邻文章错误: %s", html)
	}
	feed := httptest.NewRecorder()
	a.rss(feed, httptest.NewRequest("GET", "/rss.xml", nil))
	if strings.Count(feed.Body.String(), "<item>") != 20 || !strings.Contains(feed.Body.String(), "<description>Text26</description>") {
		t.Fatal("RSS 应返回最近 20 篇文章，并为没有摘要的文章生成摘要")
	}
}

// 首页 12 篇文章的查询与计数，不包含 HTTP、模板渲染、站点日志等成本。
func BenchmarkPublishedPage(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprintf("%d-posts", n), func(b *testing.B) {
			db, err := openDB(filepath.Join(b.TempDir(), "bench.db"))
			requireNoError(b, err)
			defer db.Close()
			_, err = db.Exec(schemaSQL)
			requireNoError(b, err)
			requireNoError(b, migrateDB(db))
			tx, err := db.Begin()
			requireNoError(b, err)
			defer tx.Rollback()
			body := strings.Repeat("x", 8192)
			for i := 0; i < n; i++ {
				_, err = tx.Exec("INSERT INTO posts(title,content,content_md,created_at) VALUES(?,?,?,?)", fmt.Sprint(i), body, body, "2026-01-01 10:00")
				requireNoError(b, err)
			}
			requireNoError(b, tx.Commit())
			a := &App{DB: db}
			_, err = a.publishedPage("", "", nil, 1, 12)
			requireNoError(b, err)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				posts, err := a.publishedPage("", "", nil, 1, 12)
				requireNoError(b, err)
				if len(posts.Rows) != 12 || posts.Total != n {
					b.Fatalf("获取 %d 行，总数 %d，期望 12/%d", len(posts.Rows), posts.Total, n)
				}
			}
		})
	}
}
