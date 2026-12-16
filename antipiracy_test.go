package main

import "testing"

func TestNormHostList(t *testing.T) {
	in := "Blog.Example.com, https://cdn.example.org/x\nimg.example.net:8443\nwww.same.cn\nsame.cn\n\n#注释\n"
	got := normHostList(in)
	want := "blog.example.com\ncdn.example.org\nimg.example.net\nsame.cn"
	if got != want {
		t.Fatalf("normHostList = %q, want %q", got, want)
	}
}

func TestHotlinkHostsIncludesSiteDomain(t *testing.T) {
	cfg := Config{Domain: "aerozhao.com", AllowedHosts: []string{"www.aerozhao.com"}}
	st := Settings{"ac_allow_hosts": "cdn.example.org"}
	got := hotlinkHosts(cfg, st)
	want := map[string]bool{"aerozhao.com": true, "cdn.example.org": true}
	if len(got) != 2 {
		t.Fatalf("hotlinkHosts = %v", got)
	}
	for _, h := range got {
		if !want[h] {
			t.Fatalf("unexpected host %q", h)
		}
	}
}

func TestSettingLinesSkipsComments(t *testing.T) {
	got := settingLines("a\n#b\n\nc,d，e")
	want := []string{"a", "c", "d", "e"}
	if len(got) != len(want) {
		t.Fatalf("settingLines = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("settingLines = %v, want %v", got, want)
		}
	}
}

func TestBotPatterns(t *testing.T) {
	blocked := []string{
		"python-requests/2.31.0",
		"Scrapy/2.11 (+https://scrapy.org)",
		"curl/8.4.0",
		"Go-http-client/1.1",
		"okhttp/4.12.0",
		"Mozilla/5.0 (X11) HeadlessChrome/120.0",
	}
	for _, ua := range blocked {
		if !scraperUARE.MatchString(ua) || searchBotRE.MatchString(ua) {
			t.Fatalf("should block: %s", ua)
		}
	}
	allowed := []string{
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)",
		"Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 MicroMessenger/8.0.42 MQQBrowser/14.0",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) AppleWebKit/605.1.15 Mobile/15E148",
	}
	for _, ua := range allowed {
		if searchBotRE.MatchString(ua) {
			continue // 搜索引擎放行
		}
		if scraperUARE.MatchString(ua) {
			t.Fatalf("should allow: %s", ua)
		}
	}
}

func TestProtectHoneypot(t *testing.T) {
	st := Settings{"ac_on": "1", "ac_honeypot": "1"}
	body := protectHoneypot("<p>x</p>", st, false)
	if body == "<p>x</p>" || !containsAll(body, "hp-trap", trapPath, "rel=\"nofollow\"") {
		t.Fatalf("honeypot not injected: %s", body)
	}
	if got := protectHoneypot("<p>x</p>", st, true); got != "<p>x</p>" {
		t.Fatalf("plain page should not get honeypot: %s", got)
	}
	off := Settings{"ac_on": "0", "ac_honeypot": "1"}
	if got := protectHoneypot("<p>x</p>", off, false); got != "<p>x</p>" {
		t.Fatalf("disabled should not inject: %s", got)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		found := false
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
