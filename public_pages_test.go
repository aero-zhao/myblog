package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newPublicPageTestApp(t *testing.T) (*App, string) {
	t.Helper()
	a, id := newCommentTestApp(t)
	a.Cfg.BaseDir = t.TempDir()
	a.Cfg.PublicURL = "https://blog.example.org"
	a.Cfg.AllowedHosts = []string{"blog.example.org"}
	a.Auth = newAuth(a.DB, a.Cfg)
	var err error
	a.Tpl, err = parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"weather_on": "0", "seo_description": "站点简介", "seo_og_image": "/static/uploads/share.jpg", "site_logo": "/static/uploads/logo.png"} {
		if err := setSetting(a.DB, k, v); err != nil {
			t.Fatal(err)
		}
	}
	return a, fmt.Sprintf("/post/%d", id)
}

func publicPage(t *testing.T, a *App, path string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, a.Cfg.PublicURL+path, nil)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("%s 返回 %d", path, w.Code)
	}
	return w
}

func TestPublicArticleMetadata(t *testing.T) {
	a, path := newPublicPageTestApp(t)
	for _, tc := range []struct{ name, summary, body, description, image string }{
		{"default", "", "<p>内容正文</p>", "站点简介", "https://blog.example.org/static/uploads/share.jpg"},
		{"article", "文章 摘要", `<img alt="x" src='/static/uploads/article.jpg'>`, "文章 摘要", "https://blog.example.org/static/uploads/article.jpg"},
		{"escaped", "文章 摘要", `<img src="https://img.example.org/image.jpg?a=1&amp;b=2">`, "文章 摘要", "https://img.example.org/image.jpg?a=1&b=2"},
		{"markup", "  摘要\n示例 ", `<!-- <img src="/ignored.jpg"> --><IMG data-src="ignored.jpg" SRC=//cdn.example.org/p.png>`, "摘要 示例", "https://cdn.example.org/p.png"},
		{"logo", "", "<p>内容正文</p>", "站点简介", "https://blog.example.org/static/uploads/logo.png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "logo" {
				if err := setSetting(a.DB, "seo_og_image", ""); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := a.DB.Exec("UPDATE posts SET summary=?,content_format='html',content=?", tc.summary, tc.body); err != nil {
				t.Fatal(err)
			}
			w := publicPage(t, a, path+"?page=2&tag=unused")
			body := w.Body.String()
			for _, want := range []string{
				`<meta name="description" content="` + tc.description + `">`,
				`<meta property="og:image" content="` + esc(tc.image) + `">`,
				`<meta name="twitter:image" content="` + esc(tc.image) + `">`,
				`"image":"` + strings.ReplaceAll(tc.image, "&", `\u0026`) + `"`,
				`"description":"` + tc.description + `"`,
				`<link rel="canonical" href="` + a.Cfg.PublicURL + path + `">`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("缺少 %s", want)
				}
			}
		})
	}
}

func TestPageIndexingAndLoginHeaders(t *testing.T) {
	a, _ := newPublicPageTestApp(t)
	for _, tc := range []struct{ path, robots string }{
		{"/", "index,follow"}, {"/?q=linux", "noindex,follow"}, {"/admin/login", "noindex,follow"},
	} {
		w := publicPage(t, a, tc.path)
		if !strings.Contains(w.Body.String(), `name="robots" content="`+tc.robots+`"`) {
			t.Errorf("%s 的 robots 设置错误", tc.path)
		}
		if tc.path == "/admin/login" && w.Result().Header.Get("Cache-Control") != "no-store" {
			t.Error("登录页实际响应缺少 no-store")
		}
	}
	if err := setSetting(a.DB, "seo_noindex", "1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(publicPage(t, a, "/").Body.String(), `content="noindex,follow"`) {
		t.Error("全站禁止收录未生效")
	}
}

func TestCrawlLimitCountsOnlyPageViews(t *testing.T) {
	a, path := newPublicPageTestApp(t)
	st := getSettings(a.DB)
	st["ac_on"] = "1"
	st["ac_crawl_rate"] = "1"
	allow := func(method, url string) bool {
		r := httptest.NewRequest(method, url, nil)
		r.RemoteAddr = "192.0.2.90:5555"
		return a.antiCrawlGate(httptest.NewRecorder(), r, st)
	}
	if !allow("POST", path+"/comment") || !allow("GET", "/rss.xml") || !allow("GET", "/post/invalid") || len(a.hits) != 0 {
		t.Fatal("评论、订阅和无效路径不应计入浏览限额")
	}
	if !allow("GET", path) {
		t.Fatal("首次浏览应放行")
	}
	for _, request := range []struct{ method, url string }{{"GET", "/"}, {"HEAD", path}} {
		prev := a.hits["crawl:192.0.2.90"]
		if prev == nil {
			t.Fatal("未记录页面访问")
		}
		if allow(request.method, request.url) {
			// 限额每个自然分钟重置，跨分钟时再请求一次。
			if time.Now().Unix()/60 == prev.minute || allow(request.method, request.url) {
				t.Fatalf("%s 未按限额拦截", request.url)
			}
		}
	}
	var count int
	if err := a.DB.QueryRow("SELECT COUNT(*) FROM ip_rules WHERE ip='192.0.2.90'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("同一次超限重复写入 %d 条封禁记录", count)
	}
	if _, err := a.DB.Exec("UPDATE ip_rules SET expires_at='2000-01-01 00:00' WHERE ip='192.0.2.90'"); err != nil {
		t.Fatal(err)
	}
	a.addTempBan("192.0.2.90", 10, "文章页抓取超限自动封禁")
	if err := a.DB.QueryRow("SELECT COUNT(*) FROM ip_rules WHERE ip='192.0.2.90'").Scan(&count); err != nil || count != 2 {
		t.Fatalf("旧规则过期后未生成新封禁，记录数 %d，错误 %v", count, err)
	}
}
