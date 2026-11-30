package main

import (
	"net/http/httptest"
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
