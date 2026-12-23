package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// trapPath 是蜜罐陷阱地址：页面里藏一个访客看不见的链接，正常浏览器不会去请求，
// 只有不加判断直接抓页面里全部链接的采集器会踩中，踩中即临时封 IP。
// 每次进程启动随机生成，重启后自动更换，采集器没法预先加白名单。
var trapPath = func() string {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return "/__p/fallback.html"
	}
	return "/__p/" + hex.EncodeToString(b) + ".html"
}()

// searchBotRE 搜索引擎与社交分享预览：即使开着爬虫拦截也一律放行，
// 否则会把收录和文章分享卡片一起打掉，得不偿失。
var searchBotRE = regexp.MustCompile(`(?i)(googlebot|google-inspectiontool|adsbot|mediapartners-google|bingbot|bingpreview|msnbot|baiduspider|360spider|haosouspider|sogou (web )?spider|yisouspider|sogouspider|bytespider|petalbot|applebot|duckduckbot|yandex|slurp|exabot|ia_archiver|facebookexternalhit|facebookcatalog|twitterbot|linkedinbot|telegrambot|whatsapp|slackbot|discordbot|embedly|pinterest|skypeuripreview|mastodon|google-pagespeed|chrome-lighthouse|pingdom|lighthouse)`)

// scraperUARE 常见脚本客户端、命令行下载器、无头浏览器与采集框架的 UA 特征。
// 命中直接 403，不用等限流，也不会误伤带 MicroMessenger / MQQBrowser 的正常浏览器。
var scraperUARE = regexp.MustCompile(`(?i)(python-requests|python-urllib|python-httpx|aiohttp|scrapy|curl/|wget/|libwww-perl|lwp-|java/1\.|okhttp/|go-http-client|node-fetch|axios/|undici|ruby/|php/|perl/|httpclient|headlesschrome|phantomjs|selenium|puppeteer|playwright|mechanicalsoup|beautifulsoup|scrapinghub|dataforseo|semrushbot|ahrefsbot|mj12bot|dotbot|zoominfobot|serpstatbot|masscan|zgrab|nikto|sqlmap|nmap|nuclei|censys)`)

// antiCrawlGate 处理与页面内容相关的反采集检查：蜜罐、脚本 UA 拦截、文章页抓取限流。
// 返回 false 表示已经写过响应，调用方直接结束。
func (a *App) antiCrawlGate(w http.ResponseWriter, r *http.Request, st Settings) bool {
	if st["ac_on"] != "1" {
		return true
	}
	ua := r.UserAgent()
	ip := clientIP(a.Cfg, r, st)
	loopback := ip == "127.0.0.1" || ip == "::1" || ip == "localhost"

	// 蜜罐：正常访客的浏览器不会请求这个地址。
	if st["ac_honeypot"] == "1" && strings.HasPrefix(r.URL.Path, "/__p/") {
		if searchBotRE.MatchString(ua) {
			// 搜索引擎自己不会点隐藏链接；真来了多半是跟着 Sitemap 误抓，放行且不封禁。
			http.NotFound(w, r)
			return false
		}
		if !loopback {
			a.addTempBan(ip, 1440, "触发反采集蜜罐")
		}
		a.forbidden(w, "检测到自动采集行为：正文受版权保护，本站不提供批量抓取。")
		return false
	}

	// 脚本 / 采集器 UA 拦截。
	if st["ac_bot"] == "1" && ua != "" && !loopback && !searchBotRE.MatchString(ua) {
		hit := scraperUARE.MatchString(ua)
		if !hit {
			lower := strings.ToLower(ua)
			for _, kw := range settingLines(st["ac_bot_extra"]) {
				if len(kw) >= 2 && strings.Contains(lower, strings.ToLower(kw)) {
					hit = true
					break
				}
			}
		}
		if hit {
			a.forbidden(w, "本站不欢迎自动化采集。如需引用正文，请先联系站长获得授权。")
			return false
		}
	}

	// 只统计首页与文章浏览，提交评论等操作不占用浏览额度。
	if !loopback && isCrawlPage(r) {
		n, _ := strconv.Atoi(strings.TrimSpace(st["ac_crawl_rate"]))
		if n > 0 && a.rateHit("crawl:"+ip, n) {
			ban, _ := strconv.Atoi(strings.TrimSpace(st["ac_crawl_ban"]))
			a.addTempBan(ip, ban, "文章页抓取超限自动封禁")
			a.forbidden(w, "抓取频率过高，已临时限制访问，请稍后再试。")
			return false
		}
	}
	return true
}

func isCrawlPage(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	raw, ok := strings.CutPrefix(r.URL.Path, "/post/")
	if !ok {
		return r.URL.Path == "/"
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	return err == nil && id > 0
}

// hotlinkOK 图片 / 音频防盗链：只校验本站自己的静态资源，
// 命中外站引用或（可选）空 Referer 时返回 403 文本，不返回页面。
func (a *App) hotlinkOK(w http.ResponseWriter, r *http.Request, st Settings) bool {
	if st["ac_on"] != "1" || st["ac_hotlink"] != "1" {
		return true
	}
	name := strings.TrimPrefix(r.URL.Path, "/static/")
	if !strings.HasPrefix(name, "uploads/") && !strings.HasPrefix(name, "bg/") && !strings.HasPrefix(name, "music/") {
		return true
	}
	ip := clientIP(a.Cfg, r, st)
	if ip == "127.0.0.1" || ip == "::1" || ip == "localhost" {
		return true
	}
	allowBlank := st["ac_hotlink_blank"] == "1"
	ref := strings.TrimSpace(r.Referer())
	allow := false
	if ref == "" {
		// 直接打开文件、从收藏夹进入都没有 Referer。
		allow = allowBlank
	} else if u, err := url.Parse(ref); err != nil || u.Host == "" {
		allow = allowBlank
	} else {
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		for _, h := range hotlinkHosts(a.Cfg, st) {
			if host == h || strings.HasSuffix(host, "."+h) {
				allow = true
				break
			}
		}
	}
	if allow {
		return true
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Blocked-By", "hotlink-protection")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprint(w, "403 该资源仅限本站使用")
	return false
}

// hotlinkHosts 允许引用本站资源的域名：站点域名、AllowedHosts 与后台额外填写的域名。
func hotlinkHosts(cfg Config, st Settings) []string {
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		h := strings.TrimSpace(strings.ToLower(raw))
		if h == "" {
			return
		}
		h = strings.SplitN(h, "/", 2)[0]
		if i := strings.Index(h, ":"); i >= 0 {
			h = h[:i]
		}
		h = strings.TrimPrefix(h, "www.")
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		out = append(out, h)
	}
	add(cfg.Domain)
	for _, h := range cfg.AllowedHosts {
		add(h)
	}
	for _, h := range settingLines(normHostList(st["ac_allow_hosts"])) {
		add(h)
	}
	return out
}

// normHostList 把后台填写的域名列表整理成裸主机名（去掉协议、路径、端口、www 前缀）。
func normHostList(raw string) string {
	seen := map[string]bool{}
	var out []string
	for _, line := range settingLines(raw) {
		h := strings.ToLower(strings.TrimSpace(line))
		if i := strings.Index(h, "://"); i >= 0 {
			h = h[i+3:]
		}
		if i := strings.Index(h, "/"); i >= 0 {
			h = h[:i]
		}
		if i := strings.Index(h, ":"); i >= 0 {
			h = h[:i]
		}
		h = strings.TrimPrefix(h, "www.")
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return strings.Join(out, "\n")
}

// settingLines 把多行文本设置拆成非空行，顺手去掉常见分隔符，域名列表与 UA 关键词共用。
func settingLines(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "，", "\n")
	raw = strings.ReplaceAll(raw, ",", "\n")
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// protectHoneypot 在前台页面插入隐形陷阱链接，只有无视 CSS 直接抓链接的采集器会踩中。
func protectHoneypot(body string, st Settings, plain bool) string {
	if plain || st["ac_on"] != "1" || st["ac_honeypot"] != "1" {
		return body
	}
	return body + `<a class="hp-trap" href="` + trapPath + `" rel="nofollow" tabindex="-1" aria-hidden="true" style="position:absolute;left:-9999px;top:auto;width:1px;height:1px;overflow:hidden">本站文章受版权保护，禁止采集转载</a>`
}
