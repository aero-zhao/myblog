package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html"
	"html/template"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
)

//go:embed templates/*.gohtml
var templateFS embed.FS

type Templates struct {
	layout *template.Template
	admin  *template.Template
	login  *template.Template
	home   *template.Template
	post   *template.Template
	plain  *template.Template
}

type PageCtx struct {
	Title        string
	Body         template.HTML
	Lang         string
	Theme        string
	Background   string
	Glass        string
	ListCols     string
	Anim         string
	AnimAuto     bool
	SkinID       string
	SkinHead     template.HTML
	SkinContact  string
	SkinFeedback string
	BodyClass    string
	MainClass    string
	ShellOpen    template.HTML
	ShellClose   template.HTML
	Sidebar      template.HTML
	Rail         template.HTML
	Foot         template.HTML
	Feedback     template.HTML
	CSSVersion   string
	Favicon      template.HTML
	SiteTitle    string
	Admin        bool
	Plain        bool
	Desc         string
	Canonical    string
	OGImage      string
	JSONLD       template.HTML
	NoIndex      bool
	Article      bool
	TwitterCard  string
	Keywords     string
}

// SeoMeta carries page-level SEO overrides from the route into the layout head.
type SeoMeta struct {
	Desc    string
	OGImage string
	JSONLD  template.HTML
	NoIndex bool
}

func langTag(lang string) string {
	if lang == "en" {
		return "en-US"
	}
	return "zh-CN"
}

func normalizeDesc(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return strings.TrimSpace(s)
}

func truncateRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimRight(string(r[:n]), " ,.;:!?，。；：、！？") + "…"
}

func pageDescription(st Settings, summary string) string {
	for _, s := range []string{summary, st["seo_description"], st["site_about"], st["site_sub"]} {
		if desc := normalizeDesc(s); desc != "" {
			return truncateRunes(desc, 160)
		}
	}
	return ""
}

func canonicalURL(base string, r *http.Request) string {
	if r.URL.Path != "/" {
		return base + r.URL.Path
	}
	q := r.URL.Query()
	var keep []string
	for _, k := range []string{"cat", "tag", "page"} {
		if v := strings.TrimSpace(q.Get(k)); v != "" {
			keep = append(keep, k+"="+url.QueryEscape(v))
		}
	}
	u := base + r.URL.Path
	if len(keep) > 0 {
		u += "?" + strings.Join(keep, "&")
	}
	return u
}

func jsonLD(v any) template.HTML {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return template.HTML(`<script type="application/ld+json">` + string(b) + `</script>`)
}

func websiteJSONLD(base, name, lang string) template.HTML {
	return jsonLD(map[string]any{
		"@context":   "https://schema.org",
		"@type":      "WebSite",
		"name":       name,
		"url":        base + "/",
		"inLanguage": lang,
		"potentialAction": map[string]any{
			"@type": "SearchAction",
			"target": map[string]any{
				"@type":       "EntryPoint",
				"urlTemplate": base + "/?q={search_term_string}",
			},
			"query-input": "required name=search_term_string",
		},
	})
}

type crumb struct {
	Name string
	URL  string
}

func breadcrumbJSONLD(base string, items []crumb) template.HTML {
	els := make([]any, 0, len(items))
	for i, c := range items {
		els = append(els, map[string]any{
			"@type":    "ListItem",
			"position": i + 1,
			"name":     c.Name,
			"item":     base + c.URL,
		})
	}
	return jsonLD(map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": els})
}

func postingJSONLD(base string, p *Post, desc, image string) template.HTML {
	postURL := base + "/post/" + strconv.FormatInt(p.ID, 10)
	m := map[string]any{
		"@context":         "https://schema.org",
		"@type":            "BlogPosting",
		"headline":         p.Title,
		"description":      desc,
		"datePublished":    p.CreatedAt,
		"dateModified":     p.UpdatedAt,
		"articleSection":   p.Category,
		"url":              postURL,
		"mainEntityOfPage": map[string]any{"@type": "WebPage", "@id": postURL},
		"author":           map[string]any{"@type": "Person", "name": p.Author},
	}
	if strings.TrimSpace(p.Tags) != "" {
		m["keywords"] = strings.TrimSpace(p.Tags)
	}
	if image != "" {
		m["image"] = image
	}
	return jsonLD(m)
}

// 只读取真实 img 的 src 属性，按 HTML 规则处理引号、大小写和字符实体。
func firstImageSrc(content string) string {
	z := xhtml.NewTokenizer(strings.NewReader(content))
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return ""
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			tag, more := z.TagName()
			if string(tag) != "img" {
				continue
			}
			for more {
				key, value, next := z.TagAttr()
				if string(key) == "src" && len(value) > 0 {
					return strings.TrimSpace(string(value))
				}
				more = next
			}
		}
	}
}

// 网页分享标签和文章结构化数据使用相同的绝对地址。
func shareImageURL(base string, st Settings, first string) string {
	for _, src := range []string{first, normLogo(st["seo_og_image"]), normLogo(st["site_logo"])} {
		if strings.HasPrefix(src, "//") {
			if site, err := url.Parse(base); err == nil {
				src = site.Scheme + ":" + src
			}
		} else if strings.HasPrefix(src, "/") {
			src = base + src
		}
		u, err := url.Parse(src)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
			return u.String()
		}
	}
	return ""
}

func parseTemplates() (*Templates, error) {
	t, err := template.New("layout").Funcs(template.FuncMap{
		"safe": func(s string) template.HTML { return template.HTML(s) },
	}).ParseFS(templateFS, "templates/*.gohtml")
	if err != nil {
		return nil, err
	}
	return &Templates{
		layout: t.Lookup("layout.gohtml"),
		admin:  t.Lookup("admin.gohtml"),
		login:  t.Lookup("login.gohtml"),
		home:   t.Lookup("home.gohtml"),
		post:   t.Lookup("post.gohtml"),
		plain:  t.Lookup("plain.gohtml"),
	}, nil
}

func esc(s string) string         { return html.EscapeString(s) }
func urlq(s string) string        { return url.QueryEscape(s) }
func safe(s string) template.HTML { return template.HTML(s) }

func tr(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}

func langFromRequest(r *http.Request) string {
	if c, err := r.Cookie("myblog_lang"); err == nil && c.Value == "en" {
		return "en"
	}
	return "zh"
}

func langFromCookie(cookie string) string {
	if strings.Contains(cookie, "myblog_lang=en") {
		return "en"
	}
	return "zh"
}

func themeCN(theme string) string {
	switch theme {
	case "light":
		return "浅色"
	case "paper":
		return "暖白"
	case "sepia":
		return "护眼米色"
	case "night":
		return "纯黑"
	case "ocean":
		return "深海青"
	case "sakura":
		return "樱花"
	default:
		return "深色"
	}
}

// bgList 是后台可选的页面背景风格：id、名称、说明。
// 只留 6 套辨识度够的：网格、黄昏、科幻、二次元、秀技术、纯色（默认网格）。
// 「现代」「商务」两套太平、和网格撞脸，已下线，旧值经 normalizeBG 归并到网格 / 纯色。
var bgList = [][3]string{
	{"orbit", "轨道站", "深空行星边缘光 + 缓慢自转的轨道弧 + 星点，默认"},
	{"station", "舱窗", "环形舱窗与地面对角透视，像站在空间站里往下看"},
	{"atrium", "中庭", "玻璃幕墙与顶部灯带，浅色主题下最干净"},
	{"stream", "数据流", "斜向数据带叠青紫冷光，技术感最强"},
	{"mesh", "渐变网格", "墨青与沙金两色铺底 + 22px 点阵纸纹"},
	{"dusk", "黄昏", "冷紫压到地平线，一条暖色收边，最像真实天色"},
	{"scifi", "科幻", "深空星云 + 多层星点 + 地平线冷光"},
	{"anime", "二次元", "粉蓝柔光、右上放射光与散景圆点"},
	{"sakura", "樱花天空", "樱花枝、逆光与远处城市剪影，配花瓣飘落"},
	{"tech", "秀技术", "主次双网格 + 角落辉光，工程图纸感"},
	{"plain", "纯色", "不加任何背景层，只用主题底色（默认不带动效）"},
}

var bgAlias = map[string]string{
	"aurora": "mesh",
	"biz":    "plain",
}

func normalizeBG(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if a, ok := bgAlias[v]; ok {
		return a
	}
	for _, b := range bgList {
		if b[0] == v {
			return v
		}
	}
	return "mesh"
}

// normalizeGlass 控制左右两栏与顶栏胶囊的通透度：solid 实底 / glass 玻璃（默认）/ clear 更透
func normalizeGlass(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "solid", "flat", "solid-plate":
		return "solid"
	case "clear", "loose", "thin":
		return "clear"
	case "glass":
		return "glass"
	}
	return "glass"
}

// normalizeListCols 首页列表版式："1" 单列 / "2" 双列（默认，宽屏自动两列）
func normalizeListCols(v string) string {
	switch strings.TrimSpace(v) {
	case "1", "single", "one":
		return "1"
	}
	return "2"
}

func bgNameEN(id string) string {
	switch id {
	case "scifi":
		return "Sci-Fi"
	case "anime":
		return "Anime"
	case "sakura":
		return "Sakura sky"
	case "biz":
		return "Business"
	case "tech":
		return "Tech"
	case "mesh":
		return "Gradient mesh"
	case "dusk":
		return "Dusk"
	case "plain":
		return "Solid"
	case "orbit":
		return "Orbit"
	case "station":
		return "Station window"
	case "atrium":
		return "Glass atrium"
	case "stream":
		return "Data stream"
	default:
		return "Modern"
	}
}

// validBG 用于主题包 background 字段：历史值也算合法，避免老主题包升级后被打回默认。
func validBG(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	if _, ok := bgAlias[v]; ok {
		return true
	}
	for _, b := range bgList {
		if b[0] == v {
			return true
		}
	}
	return v == "aurora" || v == "biz"
}

func bgDescEN(id string) string {
	switch id {
	case "scifi":
		return "Deep-space stars, blue-violet glow and a faint scan grid"
	case "anime":
		return "Pink-blue soft light, diagonal beams and bokeh dots"
	case "sakura":
		return "Cherry blossoms, backlight and a faint city skyline"
	case "biz":
		return "Fine vertical lines and a top wash; formal and restrained"
	case "tech":
		return "Coordinate grid, accent glow and one scan line"
	case "mesh":
		return "Ink-teal and sand washes over a 22px dot grid; textured, not blurry"
	case "dusk":
		return "Cool violet down to a warm horizon line, like a real sky at dusk"
	case "plain":
		return "Theme background only, no extra layers"
	case "orbit":
		return "Deep-space rim light, a slowly turning orbit arc and a star field"
	case "station":
		return "Ring windows with a diagonal floor grid, like standing inside a station"
	case "atrium":
		return "Glass curtain wall and ceiling light strip; cleanest in light mode"
	case "stream":
		return "Diagonal data bands with blue-violet glow; the most technical"
	default:
		return "Large soft gradients; steady and versatile (default)"
	}
}

func themeNameEN(id string) string {
	switch id {
	case "light":
		return "Light"
	case "paper":
		return "Warm white"
	case "sepia":
		return "Sepia"
	case "night":
		return "Black"
	case "ocean":
		return "Deep teal"
	case "sakura":
		return "Sakura"
	default:
		return "Dark"
	}
}

func themeDescEN(id string) string {
	switch id {
	case "light":
		return "Clean white, higher information density"
	case "paper":
		return "Ivory paper with ink-green accent, easiest for long reads"
	case "sepia":
		return "Warm beige, gentle on the eyes"
	case "night":
		return "Pure black, saves power on OLED and stays dim at night"
	case "ocean":
		return "Deep teal, cool tone with a technical feel"
	case "sakura":
		return "Pastel sakura light, soft pink-violet with petals"
	default:
		return "Deep blue night; code and tables stay crisp"
	}
}

// themeList 只对外三套：深色、浅色、护眼。paper / night / ocean 的样式仍保留在 themes.css，
// 老站点里的旧值由 normalizeTheme 归到这三套之一，不会一升级就变样。
var themeList = [][3]string{
	{"dark", "深色", "深蓝夜色，代码与表格都清楚"},
	{"light", "浅色", "干净白底，信息密度更高"},
	{"sepia", "护眼米色", "米黄底色，长时间阅读不刺眼"},
}

var themeAlias = map[string]string{
	"paper":  "sepia",
	"night":  "dark",
	"ocean":  "dark",
	"sakura": "light",
}

// normalizeTheme 把历史主题名映射到现有三套，未知值回落深色。
func normalizeTheme(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if a, ok := themeAlias[v]; ok {
		return a
	}
	for _, t := range themeList {
		if t[0] == v {
			return v
		}
	}
	return "dark"
}

func themeSwitch(st Settings, lang string) string {
	cur := normalizeTheme(st["default_theme"])
	items := []struct{ key, zh, en string }{
		{"dark", "深色", "Dark"},
		{"light", "浅色", "Light"},
		{"sepia", "护眼", "Sepia"},
	}
	var b strings.Builder
	b.WriteString(`<div class="theme-seg" role="group" aria-label="` + esc(tr(lang, "主题", "Theme")) + `">`)
	for _, it := range items {
		label := it.zh
		if lang == "en" {
			label = it.en
		}
		on := ""
		if cur == it.key {
			on = " on"
		}
		b.WriteString(`<button type="button" class="theme-opt` + on + `" data-theme-opt="` + it.key + `" aria-pressed="` + strconv.FormatBool(cur == it.key) + `" title="` + esc(label) + `">` + esc(label) + `</button>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func normURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if regexp.MustCompile(`(?i)^https?://\S+$`).MatchString(u) {
		return u
	}
	if regexp.MustCompile(`(?i)^[\w.-]+\.(?:\w{2,}|com|cn|net|org)(?:/\S*)?$`).MatchString(u) {
		return "http://" + u
	}
	return ""
}

func normLogo(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if regexp.MustCompile(`(?i)^https?://\S+$`).MatchString(u) {
		return u
	}
	if strings.HasPrefix(u, "/static/") && !strings.Contains(u, "..") {
		return u
	}
	return ""
}

func friendLogoHTML(f Friend) string {
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = "?"
	}
	colors := []string{"#4a7bd6", "#2f9a86", "#b96b3d", "#8266c8", "#3f93ad", "#b95a86", "#6f8f3a", "#a95a5a"}
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	logo := normLogo(f.Logo)
	img := ""
	if logo != "" {
		img = `<img src="` + esc(logo) + `" alt="" loading="lazy" onerror="this.remove()">`
	}
	return `<span class="flogo"><em style="background:` + colors[sum%len(colors)] + `">` + esc(strings.ToUpper(string([]rune(name)[0]))) + `</em>` + img + `</span>`
}

func friendMenu(st Settings, fs []Friend, lang string) string {
	type item struct{ name, url, note, logo string }
	var items []item
	seen := map[string]bool{}
	add := func(name, rawURL, note, logo string) {
		u := normURL(rawURL)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		if strings.TrimSpace(name) == "" {
			name = u
		}
		items = append(items, item{name, u, strings.TrimSpace(note), logo})
	}
	for _, f := range fs {
		add(f.Name, f.URL, f.Note, friendLogoHTML(f))
	}
	for _, line := range strings.Split(st["friend_links"], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var name, u string
		if strings.Contains(line, "|") {
			parts := strings.SplitN(line, "|", 2)
			name, u = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		} else if regexp.MustCompile(`(?i)^https?://\S+$`).MatchString(line) {
			name, u = line, line
		} else {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			name, u = strings.Join(fields[:len(fields)-1], " "), fields[len(fields)-1]
		}
		nu := normURL(u)
		if nu == "" {
			continue
		}
		sum := 0
		for _, r := range name {
			sum += int(r)
		}
		colors := []string{"#4a7bd6", "#2f9a86", "#b96b3d", "#8266c8", "#3f93ad", "#b95a86", "#6f8f3a", "#a95a5a"}
		mark := "?"
		if name != "" {
			mark = strings.ToUpper(string([]rune(name)[0]))
		}
		add(name, nu, "", `<span class="flogo"><em style="background:`+colors[sum%len(colors)]+`">`+esc(mark)+`</em></span>`)
	}
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<div class="fmenu"><button type="button" class="fmenu-btn" aria-expanded="false"><span class="fmenu-ic">🔗</span>` + esc(tr(lang, "友链", "Friends")) + `<em>` + strconv.Itoa(len(items)) + `</em></button><div class="fmenu-pop"><div class="fmenu-head"><p class="fmenu-title">` + esc(tr(lang, "友情链接", "Friend links")) + `</p><span class="fmenu-count">` + strconv.Itoa(len(items)) + ` ` + esc(tr(lang, "个友站", "sites")) + `</span></div><div class="fmenu-grid">`)
	for _, it := range items {
		note := it.note
		if note == "" {
			if u, err := url.Parse(it.url); err == nil {
				note = u.Host
			}
		}
		b.WriteString(`<a class="flink" href="` + esc(it.url) + `" target="_blank" rel="noopener" title="` + esc(it.name) + `">` + it.logo + `<span class="fmeta"><b>` + esc(it.name) + `</b><i>` + esc(note) + `</i></span></a>`)
	}
	b.WriteString(`</div>`)
	if st["link_apply_on"] == "1" {
		b.WriteString(`<div class="fmenu-foot"><a href="/apply-link">` + esc(tr(lang, "申请友链 →", "Apply for a link →")) + `</a></div>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

func siteTools(st Settings, fs []Friend, lang, path, place string) string {
	nxt := urlq(path)
	var langHTML string
	if lang == "en" {
		langHTML = `<div class="lang-seg" role="group" aria-label="Language"><a class="lang-pill" href="/lang/zh?next=` + nxt + `" title="中文">中</a><span class="lang-pill on" aria-current="true">EN</span></div>`
	} else {
		langHTML = `<div class="lang-seg" role="group" aria-label="Language"><span class="lang-pill on" aria-current="true">中</span><a class="lang-pill" href="/lang/en?next=` + nxt + `" title="English">EN</a></div>`
	}
	ghTitle := tr(lang, "本站代码开源仓库", "Open-source repository")
	ghLink := ""
	if ghURL := normURL(st["site_github"]); ghURL != "" {
		ghLink = `<a class="tool-link gh-link" href="` + esc(ghURL) + `" target="_blank" rel="noopener noreferrer" title="` + esc(ghTitle) + `" aria-label="` + esc(ghTitle) + `"><span class="gh-text">GitHub</span></a>`
	}
	return `<div class="site-tools ` + place + `">` + ghLink + friendMenu(st, fs, lang) + `<a class="tool-link adm-link" href="/admin">` + esc(tr(lang, "后台入口", "Admin")) + `</a><span class="tool-sep"></span>` + langHTML + themeSwitch(st, lang) + `</div>`
}

// noticeModal 站点公告弹窗。默认关闭；开启后每位访客只看一次，
// 标题/正文/秒数变了会当成新公告再弹一次（用内容指纹做本地已读标记）。
func noticeModal(st Settings, lang string) string {
	if st["notice_on"] != "1" {
		return ""
	}
	text := strings.ReplaceAll(strings.TrimSpace(st["notice_text"]), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	title := strings.TrimSpace(st["notice_title"])
	if title == "" {
		title = tr(lang, "站点公告", "Announcement")
	}
	sec, _ := strconv.Atoi(strings.TrimSpace(st["notice_sec"]))
	if sec < 0 {
		sec = 0
	}
	if sec > 120 {
		sec = 120
	}
	fp := fnv.New32a()
	_, _ = fp.Write([]byte(title + "\n" + text + "\n" + strconv.Itoa(sec)))
	var paras strings.Builder
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		paras.WriteString(`<p>` + esc(line) + `</p>`)
	}
	// 有秒数时给一条倒计时提示 + 底部进度条，让访客知道会自己消失
	hint := ""
	bar := ""
	if sec > 0 {
		hint = `<span class="notice-hint" id="noticeHint">` + esc(fmt.Sprintf(tr(lang, "%d 秒后自动关闭", "Closes in %ds"), sec)) + `</span>`
		bar = `<i class="notice-bar" style="animation-duration:` + strconv.Itoa(sec) + `s"></i>`
	}
	return `<div class="notice-mask" id="noticeMask" hidden data-key="myblog_notice_` + strconv.FormatUint(uint64(fp.Sum32()), 16) + `" data-sec="` + strconv.Itoa(sec) + `">` +
		`<div class="notice-card" role="dialog" aria-modal="true" aria-labelledby="noticeTitle">` +
		`<button type="button" class="notice-x" id="noticeClose" aria-label="` + esc(tr(lang, "关闭", "Close")) + `">×</button>` +
		`<h3 id="noticeTitle">` + esc(title) + `</h3>` +
		`<div class="notice-body">` + paras.String() + `</div>` +
		`<div class="notice-foot">` + hint + `<button type="button" class="btn notice-ok" id="noticeOk">` + esc(tr(lang, "我知道了", "Got it")) + `</button></div>` +
		bar + `</div></div>`
}

func visitMapMax(vm visitMapData) int {
	maxN := 0
	for _, n := range vm.Provinces {
		if n > maxN {
			maxN = n
		}
	}
	return maxN
}

func visitMapLevel(n, maxN int) int {
	if n <= 0 || maxN <= 0 {
		return 0
	}
	r := math.Log1p(float64(n)) / math.Log1p(float64(maxN))
	switch {
	case r >= 0.88:
		return 4
	case r >= 0.68:
		return 3
	case r >= 0.42:
		return 2
	default:
		return 1
	}
}

func visitMapSVG(vm visitMapData, lang, class string) string {
	maxN := visitMapMax(vm)
	var svg strings.Builder
	svg.WriteString(`<svg class="vm-svg ` + class + `" viewBox="` + chinaMapViewBox + `" role="img" aria-label="` + esc(tr(lang, "中国各地访问分布地图", "China visitor distribution map")) + `" preserveAspectRatio="xMidYMid meet">`)
	for _, s := range chinaMapShapes {
		if s.Line {
			svg.WriteString(`<path class="vm-line" d="` + s.Path + `"></path>`)
			continue
		}
		n := vm.Provinces[s.Name]
		sep := "："
		if lang == "en" {
			sep = ": "
		}
		title := placeName(lang, s.Name) + sep + strconv.Itoa(n) + " " + tr(lang, "次", "views")
		svg.WriteString(`<path class="vm-p vm-l` + strconv.Itoa(visitMapLevel(n, maxN)) + `" d="` + s.Path + `" data-region="` + esc(s.Name) + `" aria-label="` + esc(title) + `"><title>` + esc(title) + `</title></path>`)
	}
	svg.WriteString(`</svg>`)
	return svg.String()
}

func visitMapRankList(vm visitMapData, lang string, limit int) string {
	maxN := visitMapMax(vm)
	var top strings.Builder
	if limit <= 0 || limit > len(vm.Top) {
		limit = len(vm.Top)
	}
	for i := 0; i < limit; i++ {
		item := vm.Top[i]
		width := 100
		if maxN > 0 {
			width = item.Count * 100 / maxN
			if width < 3 {
				width = 3
			}
		}
		top.WriteString(`<div class="vm-rank"><span>` + esc(placeName(lang, item.Name)) + `</span><div class="vm-bar"><i style="width:` + strconv.Itoa(width) + `%"></i></div><b>` + strconv.Itoa(item.Count) + `</b></div>`)
	}
	return top.String()
}

func visitMapCountryList(countries []visitMapRank, limit int, lang string) string {
	maxN := 0
	for _, item := range countries {
		if item.Count > maxN {
			maxN = item.Count
		}
	}
	if limit <= 0 || limit > len(countries) {
		limit = len(countries)
	}
	var list strings.Builder
	for i := 0; i < limit; i++ {
		item := countries[i]
		width := 100
		if maxN > 0 {
			width = item.Count * 100 / maxN
			if width < 3 {
				width = 3
			}
		}
		list.WriteString(`<div class="vm-rank"><span>` + esc(placeName(lang, item.Name)) + `</span><div class="vm-bar"><i style="width:` + strconv.Itoa(width) + `%"></i></div><b>` + strconv.Itoa(item.Count) + `</b></div>`)
	}
	return list.String()
}

func visitMapCountriesHTML(vm visitMapData, lang string) string {
	if vm.Overseas == 0 {
		return ""
	}
	head := `<div class="vm-regions-head"><div><h2>` + esc(tr(lang, "境外访问来源", "Overseas sources")) + `</h2><p class="meta">` + esc(tr(lang, "按近 30 天访问次数汇总国家/地区；只显示国家，不展示城市和 IP。", "Countries and regions ranked by views in the last 30 days; no cities or IPs are shown.")) + `</p></div><span class="vm-updated">` + strconv.Itoa(len(vm.Countries)) + ` ` + esc(tr(lang, "个国家/地区", "countries/regions")) + `</span></div>`
	body := visitMapCountryList(vm.Countries, 12, lang)
	if len(vm.Countries) == 0 {
		body = `<p class="vm-rank-empty">` + esc(tr(lang, "境外访问暂未识别到具体国家。", "No specific overseas country was recognized.")) + `</p>`
	}
	details := ""
	if len(vm.Countries) > 12 {
		var rest strings.Builder
		for _, item := range vm.Countries[12:] {
			rest.WriteString(`<div><span>` + esc(placeName(lang, item.Name)) + `</span><b>` + strconv.Itoa(item.Count) + `</b></div>`)
		}
		details = `<details class="vm-all vm-country-all"><summary>` + esc(tr(lang, "查看全部国家/地区", "All countries/regions")) + `<em>` + strconv.Itoa(len(vm.Countries)) + `</em></summary><div class="vm-all-list">` + rest.String() + `</div></details>`
	}
	return `<section class="plain-card vm-regions vm-countries">` + head + `<div class="vm-region-grid">` + body + `</div>` + details + `</section>`
}

func visitMapExtra(vm visitMapData, lang string) string {
	var extra []string
	if vm.Overseas > 0 {
		extra = append(extra, esc(tr(lang, "境外", "Overseas"))+" "+strconv.Itoa(vm.Overseas))
	}
	if vm.Internal > 0 {
		extra = append(extra, esc(tr(lang, "内网", "Internal"))+" "+strconv.Itoa(vm.Internal))
	}
	if vm.Unknown > 0 {
		extra = append(extra, esc(tr(lang, "未知", "Unknown"))+" "+strconv.Itoa(vm.Unknown))
	}
	if len(extra) == 0 {
		return ""
	}
	return `<p class="vm-extra">` + strings.Join(extra, " · ") + `</p>`
}

func visitMapHTML(vm visitMapData, lang string, current bool) string {
	var all strings.Builder
	if len(vm.Top) > 5 {
		all.WriteString(`<details class="vm-all"><summary>` + esc(tr(lang, "查看已访问地区", "All visited regions")) + `<em>` + strconv.Itoa(len(vm.Top)) + `</em></summary><div class="vm-all-list">`)
		for _, item := range vm.Top {
			all.WriteString(`<div><span>` + esc(placeName(lang, item.Name)) + `</span><b>` + strconv.Itoa(item.Count) + `</b></div>`)
		}
		all.WriteString(`</div></details>`)
	}
	canvas := `<div class="vm-canvas">` + visitMapSVG(vm, lang, "")
	if vm.Total == 0 {
		canvas += `<p class="vm-empty">` + esc(tr(lang, "暂无访问数据", "No visits yet")) + `</p>`
	}
	canvas += `</div>`
	body := canvas +
		`<div class="vm-sum"><span>` + esc(tr(lang, "近 30 天访问", "Views in 30 days")) + `</span><b>` + strconv.Itoa(vm.Total) + `<small>` + esc(tr(lang, "次", "views")) + `</small></b></div>` +
		visitMapRankList(vm, lang, 5) + all.String() + visitMapExtra(vm, lang)
	openLink := ""
	if !current {
		openLink = `<a class="vm-open" href="/visit-map"><span>` + esc(tr(lang, "查看完整地图", "Open full map")) + `</span><i>→</i></a>`
	}
	body += openLink
	mobileLink := ""
	if !current {
		mobileLink = `<a class="vm-sum-link" href="/visit-map">` + esc(tr(lang, "完整页", "Full page")) + ` →</a>`
	}
	mobileTitle := `<summary><span>` + esc(tr(lang, "访问地图", "Visitor map")) + `</span><b>` + strconv.Itoa(vm.Total) + ` ` + esc(tr(lang, "次", "views")) + ` · ` + esc(tr(lang, "近 30 天", "30 days")) + `</b>` + mobileLink + `</summary>`
	return `<details class="vm-fold" open>` + mobileTitle + `<div class="vm-card">` + body + `</div></details>`
}

func visitMapPageHTML(vm visitMapData, lang string) string {
	maxN := visitMapMax(vm)
	latest := vm.Updated.Format("15:04")
	hero := `<section class="page-hero vm-page-hero">` +
		`<span class="page-hero-icon">◎</span>` +
		`<div class="page-hero-main"><p class="eyebrow">VISITOR MAP</p><h1>` + esc(tr(lang, "全国访问地图", "Visitor map")) + `</h1><p class="page-hero-sub">` + esc(tr(lang, "近 30 天公开页面访问分布。只展示省份汇总，不展示访客 IP、城市或运营商。", "Public page views in the last 30 days. Only provincial totals are shown; visitor IPs, cities and ISPs stay private.")) + `</p></div>` +
		`<div class="page-hero-stat"><b>` + strconv.Itoa(vm.Total) + `</b><span>` + esc(tr(lang, "近 30 天访问", "Views in 30 days")) + `</span></div>` +
		`</section>`

	kpis := `<div class="vm-kpis">` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "覆盖地区", "Regions")) + `</span><b>` + strconv.Itoa(vm.Covered) + `<small>/ 34</small></b></div>` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "国内访问", "Domestic")) + `</span><b>` + strconv.Itoa(vm.Domestic) + `<small>` + esc(tr(lang, "次", "views")) + `</small></b></div>` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "境外", "Overseas")) + `</span><b>` + strconv.Itoa(vm.Overseas) + `<small>` + esc(tr(lang, "次", "views")) + `</small></b></div>` +
		`<div class="vm-kpi"><span>` + esc(tr(lang, "内网", "Internal")) + `</span><b>` + strconv.Itoa(vm.Internal) + `<small>` + esc(tr(lang, "次", "views")) + `</small></b></div>` +
		`</div>`

	regions := `<section class="plain-card vm-regions"><div class="vm-regions-head"><div><h2>` + esc(tr(lang, "各地访问次数", "Views by region")) + `</h2><p class="meta">` + esc(tr(lang, "全部 34 个省级地区，未访问地区保留 0 次。", "All 34 provincial regions; unvisited regions stay at 0.")) + `</p></div><span class="vm-updated">` + esc(tr(lang, "更新于", "Updated")) + ` ` + latest + `</span></div>`

	names := make([]string, 0, len(chinaMapShapes))
	for _, s := range chinaMapShapes {
		if !s.Line {
			names = append(names, s.Name)
		}
	}
	order := make([]int, len(names))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := names[order[i]], names[order[j]]
		na, nb := vm.Provinces[a], vm.Provinces[b]
		if na != nb {
			return na > nb
		}
		return order[i] < order[j]
	})
	var rows strings.Builder
	for _, idx := range order {
		name := names[idx]
		n := vm.Provinces[name]
		width := 0
		if maxN > 0 && n > 0 {
			width = n * 100 / maxN
			if width < 4 {
				width = 4
			}
		}
		zero := ""
		if n == 0 {
			zero = " is-zero"
		}
		rows.WriteString(`<div class="vm-region` + zero + `"><span>` + esc(placeName(lang, name)) + `</span><div class="vm-region-bar"><i style="width:` + strconv.Itoa(width) + `%"></i></div><b>` + strconv.Itoa(n) + `</b></div>`)
	}
	regions += `<div class="vm-region-grid">` + rows.String() + `</div>` + visitMapExtra(vm, lang) + `</section>`

	mapCanvas := `<div class="vm-page-canvas">` + visitMapSVG(vm, lang, "vm-svg-page")
	if vm.Total == 0 {
		mapCanvas += `<p class="vm-empty">` + esc(tr(lang, "暂无访问数据", "No visits yet")) + `</p>`
	}
	mapCanvas += `</div>`
	mapCard := `<section class="plain-card vm-page-map"><div class="vm-page-map-head"><div><h2>` + esc(tr(lang, "访问分布", "Distribution")) + `</h2><p class="meta">` + esc(tr(lang, "颜色越亮，近 30 天访问越多；悬停可看省份和次数。", "Brighter colors mean more views in the last 30 days; hover a region for its total.")) + `</p></div><div class="vm-scale"><span>` + esc(tr(lang, "少", "Less")) + `</span><i class="vm-l0"></i><i class="vm-l1"></i><i class="vm-l2"></i><i class="vm-l3"></i><i class="vm-l4"></i><span>` + esc(tr(lang, "多", "More")) + `</span></div></div>` + mapCanvas + `</section>`

	rankBody := visitMapRankList(vm, lang, 10)
	if len(vm.Top) == 0 {
		rankBody = `<p class="vm-rank-empty">` + esc(tr(lang, "暂无国内访问记录", "No domestic visits yet")) + `</p>`
	}
	ranking := `<section class="plain-card vm-page-top"><div class="vm-regions-head"><div><h2>` + esc(tr(lang, "访问最多的地区", "Top regions")) + `</h2><p class="meta">` + esc(tr(lang, "按近 30 天访问次数排序。", "Ranked by views in the last 30 days.")) + `</p></div><a href="/">` + esc(tr(lang, "返回首页", "Back home")) + `</a></div>` + rankBody + `</section>`

	return hero + mapCard + kpis + visitMapCountriesHTML(vm, lang) + ranking + regions
}

func uiIcon(name string) string {
	paths := map[string]string{
		"house":  `<path d="M219.31,108.68l-80-80a16,16,0,0,0-22.62,0l-80,80A15.87,15.87,0,0,0,32,120v96a8,8,0,0,0,8,8h64a8,8,0,0,0,8-8V160h32v56a8,8,0,0,0,8,8h64a8,8,0,0,0,8-8V120A15.87,15.87,0,0,0,219.31,108.68ZM208,208H160V152a8,8,0,0,0-8-8H104a8,8,0,0,0-8,8v56H48V120l80-80,80,80Z"/>`,
		"map":    `<path d="M228.92,49.69a8,8,0,0,0-6.86-1.45L160.93,63.52,99.58,32.84a8,8,0,0,0-5.52-.6l-64,16A8,8,0,0,0,24,56V200a8,8,0,0,0,9.94,7.76l61.13-15.28,61.35,30.68A8.15,8.15,0,0,0,160,224a8,8,0,0,0,1.94-.24l64-16A8,8,0,0,0,232,200V56A8,8,0,0,0,228.92,49.69ZM104,52.94l48,24V203.06l-48-24ZM40,62.25l48-12v127.5l-48,12Zm176,131.5-48,12V78.25l48-12Z"/>`,
		"chat":   `<path d="M128,24A104,104,0,0,0,36.18,176.88L24.83,210.93a16,16,0,0,0,20.24,20.24l34.05-11.35A104,104,0,1,0,128,24Zm0,192a87.87,87.87,0,0,1-44.06-11.81,8,8,0,0,0-6.54-.67L40,216,52.47,178.6a8,8,0,0,0-.66-6.54A88,88,0,1,1,128,216Z"/>`,
		"link":   `<path d="M240,88.23a54.43,54.43,0,0,1-16,37L189.25,160a54.27,54.27,0,0,1-38.63,16h-.05A54.63,54.63,0,0,1,96,119.84a8,8,0,0,1,16,.45A38.62,38.62,0,0,0,150.58,160h0a38.39,38.39,0,0,0,27.31-11.31l34.75-34.75a38.63,38.63,0,0,0-54.63-54.63l-11,11A8,8,0,0,1,135.7,59l11-11A54.65,54.65,0,0,1,224,48,54.86,54.86,0,0,1,240,88.23ZM109,185.66l-11,11A38.41,38.41,0,0,1,70.6,208h0a38.63,38.63,0,0,1-27.29-65.94L78,107.31A38.63,38.63,0,0,1,144,135.71a8,8,0,0,0,16,.45A54.86,54.86,0,0,0,144,96a54.65,54.65,0,0,0-77.27,0L32,130.75A54.62,54.62,0,0,0,70.56,224h0a54.28,54.28,0,0,0,38.64-16l11-11A8,8,0,0,0,109,185.66Z"/>`,
		"mail":   `<path d="M224,48H32a8,8,0,0,0-8,8V192a16,16,0,0,0,16,16H216a16,16,0,0,0,16-16V56A8,8,0,0,0,224,48Zm-96,85.15L52.57,64H203.43ZM98.71,128,40,181.81V74.19Zm11.84,10.85,12,11.05a8,8,0,0,0,10.82,0l12-11.05,58,53.15H52.57ZM157.29,128,216,74.18V181.82Z"/>`,
		"search": `<path d="M232.49,215.51,185,168a92.12,92.12,0,1,0-17,17l47.53,47.54a12,12,0,0,0,17-17ZM44,112a68,68,0,1,1,68,68A68.07,68.07,0,0,1,44,112Z"/>`,
	}
	return `<svg class="ui-ic" width="18" height="18" aria-hidden="true" focusable="false" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256" fill="currentColor">` + paths[name] + `</svg>`
}

func frontSidebar(st Settings, sum Summary, fs []Friend, lang, active, cat, path string, vm visitMapData) string {
	title := st["site_title"]
	if title == "" {
		title = "IT 运维笔记"
	}
	sub := st["site_sub"]
	if sub == "" {
		sub = "系统 · 网络 · 容器 · 自动化"
	}
	mark := "IT"
	runes := []rune(regexp.MustCompile(`[^\p{L}\p{N}]`).ReplaceAllString(title, ""))
	if len(runes) > 0 {
		mark = strings.ToUpper(string(runes[:min(2, len(runes))]))
	}
	logo := normLogo(st["site_logo"])
	var brandMark string
	if logo != "" {
		brandMark = `<span class="dock-mark has-logo"><img src="` + esc(logo) + `" alt="` + esc(title) + `" loading="lazy"></span>`
	} else {
		brandMark = `<span class="dock-mark">` + esc(mark) + `</span>`
	}
	type navItem struct{ key, href, icon, label, short string }
	nav := []navItem{
		{"home", "/", "house", tr(lang, "首页", "Home"), tr(lang, "首页", "Home")},
		{"visitmap", "/visit-map", "map", tr(lang, "访问地图", "Visitor map"), tr(lang, "地图", "Map")},
	}
	if st["guestbook_on"] == "1" {
		nav = append(nav, navItem{"guestbook", "/guestbook", "chat", tr(lang, "留言板", "Guestbook"), tr(lang, "留言", "Guest")})
	}
	if st["link_apply_on"] == "1" {
		nav = append(nav, navItem{"apply", "/apply-link", "link", tr(lang, "友链申请", "Link request"), tr(lang, "友链", "Links")})
	}
	nav = append(nav, navItem{"feedback", "/feedback", "mail", tr(lang, "反馈建议", "Feedback"), tr(lang, "反馈", "Feedback")})
	var navHTML strings.Builder
	for _, n := range nav {
		on := ""
		if active == n.key {
			on = " on"
		}
		navHTML.WriteString(`<a class="dock-nav-a` + on + `" href="` + n.href + `">` + uiIcon(n.icon) + `<span class="nav-long">` + esc(n.label) + `</span><span class="nav-short">` + esc(n.short) + `</span></a>`)
	}
	var catsHTML strings.Builder
	for _, c := range sum.Cats {
		on := ""
		if cat == c.Name {
			on = " on"
		}
		catsHTML.WriteString(`<a class="dock-cat` + on + `" href="/?cat=` + urlq(c.Name) + `"><span>` + esc(c.Name) + `</span><em>` + strconv.Itoa(c.Count) + `</em></a>`)
	}
	if catsHTML.Len() == 0 {
		catsHTML.WriteString(`<p class="dock-empty">` + esc(tr(lang, "还没有分类", "No categories yet")) + `</p>`)
	}
	mapFull := active != "visitmap"
	mapClass := "dock-map"
	if !mapFull {
		mapClass += " is-current"
	}
	mapHeadLink := `<a class="dock-sec-link" href="/visit-map">` + esc(tr(lang, "近 30 天 · 完整页", "30 days · Full page")) + ` →</a>`
	if !mapFull {
		mapHeadLink = `<span class="dock-sec-link is-current">` + esc(tr(lang, "近 30 天 · 当前页", "30 days · This page")) + `</span>`
	}
	mapSection := `<div class="` + mapClass + `"><div class="dock-sec"><span>` + esc(tr(lang, "访问地图", "Visitor map")) + `</span>` + mapHeadLink + `</div>` + visitMapHTML(vm, lang, !mapFull) + `</div>`
	_ = path
	_ = fs
	// 分类默认单列铺开；数量一多（>12）就自动分两列，避免左栏被拉得过长或被挤进小滚动框。
	catCls := "dock-cats"
	if sum.CatTotal > 12 {
		catCls = "dock-cats cols2"
	}
	return `<aside class="dock"><a class="dock-brand" href="/">` + brandMark + `<span class="dock-name"><b>` + esc(title) + `</b><i>` + esc(sub) + `</i></span></a>` +
		`<nav class="dock-nav">` + navHTML.String() + `</nav>` +
		`<div class="dock-sec"><span>` + esc(tr(lang, "分类", "Categories")) + `</span><b>` + strconv.Itoa(sum.CatTotal) + `</b></div><div class="` + catCls + `">` + catsHTML.String() + `</div>` +
		mapSection + `</aside>`
}

func frontRail(st Settings, sum Summary, fs []Friend, lang, path, weather string, extra ...string) string {
	recentN, _ := strconv.Atoi(strings.TrimSpace(st["recent_count"]))
	if recentN <= 0 || recentN > 20 {
		recentN = 5
	}
	recentList := sum.Recent
	if len(recentList) > recentN {
		recentList = recentList[:recentN]
	}
	var recent strings.Builder
	for _, p := range recentList {
		recent.WriteString(`<a class="wpost" href="/post/` + strconv.FormatInt(p.ID, 10) + `"><b>` + esc(p.Title) + `</b><span>` + esc(cutDate(p.CreatedAt)) + `</span></a>`)
	}
	if recent.Len() == 0 {
		recent.WriteString(`<p class="wempty">` + esc(tr(lang, "暂无文章", "No posts yet")) + `</p>`)
	}
	prefix := ""
	if len(extra) > 0 {
		prefix = extra[0]
	}
	_ = path
	_ = fs
	return `<aside class="rail">` + prefix +
		`<section class="widget"><h3>` + esc(tr(lang, "博客信息", "Blog info")) + `</h3><div class="winfos">` +
		`<div class="winfo"><span>` + esc(tr(lang, "文章数目", "Posts")) + `</span><em class="b">` + strconv.Itoa(sum.Total) + `</em></div>` +
		`<div class="winfo"><span>` + esc(tr(lang, "分类数目", "Categories")) + `</span><em class="g">` + strconv.Itoa(sum.CatTotal) + `</em></div>` +
		`<div class="winfo"><span>` + esc(tr(lang, "标签数目", "Tags")) + `</span><em class="o">` + strconv.Itoa(sum.TagTotal) + `</em></div>` +
		`<div class="winfo"><span>` + esc(tr(lang, "运行天数", "Days online")) + `</span><em class="p">` + strconv.Itoa(sum.Days) + `</em></div>` +
		`</div></section>` +
		`<section class="widget"><h3>` + esc(tr(lang, "最近更新", "Recent posts")) + `</h3><div class="wposts">` + recent.String() + `</div></section>` +
		`<section class="widget"><h3>` + esc(tr(lang, "日历", "Calendar")) + `</h3>` + calendarHTML(lang) + `</section>` +
		weather + `</aside>`
}

func footHTML(st Settings, lang string) string {
	// 2.12.2 起页脚不再重复列联系方式：右侧悬浮栏已经承担这个入口，
	// 底部只留联盟标识与备案信息。
	var beian strings.Builder
	beian.WriteString(`<div class="foot-beian">`)
	wrote := false
	if icp := strings.TrimSpace(st["icp_no"]); icp != "" {
		u := normURL(st["icp_url"])
		if u == "" {
			u = "https://beian.miit.gov.cn/"
		}
		beian.WriteString(`<a href="` + esc(u) + `" target="_blank" rel="noopener noreferrer">` + esc(icp) + `</a>`)
		wrote = true
	}
	if police := strings.TrimSpace(st["police_no"]); police != "" {
		if wrote {
			beian.WriteString(`<span class="foot-sep" aria-hidden="true">·</span>`)
		}
		if u := normURL(st["police_url"]); u != "" {
			beian.WriteString(`<a href="` + esc(u) + `" target="_blank" rel="noopener noreferrer">` + esc(police) + `</a>`)
		} else {
			beian.WriteString(`<span>` + esc(police) + `</span>`)
		}
		wrote = true
	}
	beian.WriteString(`</div>`)

	// 底部一行：联盟标识靠左，备案信息保持页面正中；窄屏改为上下两行，备案在上。
	beianLine := beian.String()
	bottomCls := "foot-bottom is-solo"
	if st["feedback_on"] == "1" {
		bottomCls += " has-fbtab"
	}
	bottom := `<div class="` + bottomCls + `"><div class="foot-bottom-union">` + unionBadge(st, lang) + `</div>` + beianLine + `<span class="foot-bottom-pad" aria-hidden="true"></span></div>`
	return `<div class="foot-main">` + bottom + `</div>` + contactDock(st, lang) + musicDock(st, lang)
}

// unionBadge 是页脚的联盟标识：一张小图 + 外链，可在站点设置里换图、换地址或整体关掉。
func unionBadge(st Settings, lang string) string {
	if st["union_badge"] != "1" {
		return ""
	}
	img := normLogo(st["union_img"])
	if img == "" {
		return ""
	}
	href := normURL(st["union_url"])
	alt := tr(lang, "联盟成员站点", "Member of the webring")
	pic := `<img src="` + esc(img) + `" alt="` + esc(alt) + `" width="140" loading="lazy" decoding="async">`
	if href == "" {
		return `<span class="foot-union">` + pic + `</span>`
	}
	return `<a class="foot-union" href="` + esc(href) + `" target="_blank" rel="noopener noreferrer nofollow" title="` + esc(alt) + `">` + pic + `</a>`
}

func feedbackTab(st Settings, lang string) string {
	if st["feedback_on"] != "1" {
		return ""
	}
	title := tr(lang, "反馈建议", "Feedback")
	return `<a class="fb-tab" id="fbTab" href="/feedback" title="` + esc(title) + `"><span class="fb-ic">💬</span><span class="fb-txt">` + esc(title) + `</span></a>` +
		`<div class="fb-mask" id="fbMask" hidden><div class="fb-card" role="dialog" aria-modal="true" aria-label="` + esc(title) + `"><button type="button" class="fb-x" id="fbClose" aria-label="` + esc(tr(lang, "关闭", "Close")) + `">×</button><div class="fb-head"><span class="fb-head-ic">✉</span><div><h3>` + esc(title) + `</h3><p class="fb-sub">` + esc(tr(lang, "站点是个人维护的，每条我都会看。", "This site is run by one person. I read every message.")) + `</p></div></div><form method="post" action="/feedback" class="fb-form">` + feedbackFields(lang, "") + `</form></div></div>`
}

func feedbackFields(lang, firstLabel string) string {
	type kind struct{ k, cn, en string }
	kinds := []kind{{"suggest", "功能建议", "Feature request"}, {"bug", "问题反馈", "Bug report"}, {"content", "内容纠错", "Content correction"}, {"other", "其他", "Other"}}
	var b strings.Builder
	b.WriteString(`<p class="fb-label">` + esc(tr(lang, "反馈类型", "Type")) + `</p><div class="fb-kinds">`)
	for i, k := range kinds {
		checked := ""
		if i == 0 {
			checked = " checked"
		}
		label := k.cn
		if lang == "en" {
			label = k.en
		}
		b.WriteString(`<label class="fbk"><input type="radio" name="kind" value="` + k.k + `"` + checked + `><span>` + esc(label) + `</span></label>`)
	}
	b.WriteString(`</div><label class="fb-field"><span>` + esc(tr(lang, "具体描述", "Details")) + ` <em>` + esc(tr(lang, "必填", "required")) + `</em></span><textarea name="content" rows="6" maxlength="500" required placeholder="` + esc(tr(lang, "写下你的建议或遇到的问题，500 字以内", "Tell us your suggestion or the issue you hit (max 500 chars)")) + `"></textarea></label><label class="fb-field"><span>` + esc(tr(lang, "联系方式", "Contact")) + ` <em>` + esc(tr(lang, "可选", "optional")) + `</em></span><input name="contact" maxlength="80" placeholder="` + esc(tr(lang, "邮箱 / QQ，便于回复", "Email / QQ, so I can reply")) + `"></label><div class="fb-actions"><button class="btn" type="submit">` + esc(firstLabelOr(firstLabel, tr(lang, "提交反馈", "Submit feedback"))) + `</button><span class="fb-tip">` + esc(tr(lang, "提交后进入站长后台；联系方式不会公开展示。", "Goes straight to the owner; contact details are never shown publicly.")) + `</span></div>`)
	return b.String()
}

func firstLabelOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func cutDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var cssVersionStamp = appVersion + "-" + strconv.FormatInt(time.Now().Unix(), 10)

func cssVersion() string {
	return cssVersionStamp
}

func renderPage(t *Templates, w io.Writer, ctx PageCtx) error {
	if ctx.Theme == "" {
		ctx.Theme = "dark"
	}
	ctx.Background = normalizeBG(ctx.Background)
	ctx.Glass = normalizeGlass(ctx.Glass)
	ctx.ListCols = normalizeListCols(ctx.ListCols)
	if ctx.SkinContact == "" {
		ctx.SkinContact = "inline"
	}
	if ctx.SkinFeedback == "" {
		ctx.SkinFeedback = "drawer"
	}
	if ctx.Lang == "" {
		ctx.Lang = "zh"
	}
	if ctx.Title == "" {
		ctx.Title = ctx.SiteTitle
	}
	if ctx.CSSVersion == "" {
		ctx.CSSVersion = cssVersion()
	}
	return t.layout.Execute(w, ctx)
}

func adminNav(u *User, active string, counts map[string]int, st Settings, lang string) string {
	type item struct {
		key, href, label string
		badge            int
	}
	type navGroup struct {
		name  string
		items []item
	}
	groups := []navGroup{
		{"内容", []item{
			{"overview", "/admin", "文章管理", counts["pend"]},
			{"post", "/admin/post", "写文章", 0},
			{"import", "/admin/import", "导入文章", 0},
			{"cats", "/admin/cats", "分类管理", 0},
			{"trash", "/admin/trash", "回收站", counts["trash"]},
		}},
		{"账号", []item{
			{"users", "/admin/users", "用户管理", 0},
			{"groups", "/admin/groups", "用户组", 0},
			{"perms", "/admin/perms", "权限管理", 0},
			{"security", "/admin/security", "账户安全", 0},
		}},
		{"运营", []item{
			{"feedback", "/admin/feedback", "反馈建议", counts["fb"]},
			{"comments", "/admin/comments", "评论审核", counts["cm"]},
			{"guestbook", "/admin/guestbook", "留言板", 0},
			{"linkapps", "/admin/link-apps", "友链申请", counts["la"]},
			{"friends", "/admin/friends", "友情链接", 0},
			{"access", "/admin/access", "访问统计", 0},
			{"music", "/admin/music", "背景音乐", 0},
		}},
		{"站点", []item{
			{"settings", "/admin/settings", "站点设置", 0},
			{"themes", "/admin/themes", "主题包", 0},
			{"ipdb", "/admin/ipdb", "IP 地址库", 0},
			{"https", "/admin/https", "域名与 HTTPS", 0},
			{"system", "/admin/system", "系统与服务", 0},
			{"logs", "/admin/logs", "运行日志", 0},
			{"backup", "/admin/backup", "备份与迁移", 0},
		}},
		{"帮助", []item{
			{"manual", "/admin/manual", "手册中心", 0},
		}},
	}
	adminOnly := map[string]bool{"trash": true, "users": true, "groups": true, "perms": true, "settings": true, "themes": true, "ipdb": true, "https": true, "system": true, "logs": true, "access": true, "backup": true, "manual": true, "music": true}
	logo := ""
	if v := normLogo(st["site_logo"]); v != "" {
		logo = `<span class="adm-logo"><img src="` + esc(v) + `" alt=""></span>`
	}
	realname := u.Realname
	if realname == "" {
		realname = u.Username
	}
	role := map[string]string{"admin": "管理员", "editor": "编辑"}[u.Role]
	role = uiText(lang, role)
	var b strings.Builder
	b.WriteString(`<aside class="adm-side"><div class="adm-brand"><a href="/admin">` + logo + `<b>` + esc(firstNonEmpty(st["site_title"], "IT 运维笔记")) + `</b><i>` + esc(realname) + ` · ` + esc(role) + `</i></a><a class="adm-site" href="/" target="_blank">` + esc(uiText(lang, "查看前台 ↗")) + `</a></div><nav class="adm-nav">`)
	for _, g := range groups {
		var visible []item
		for _, it := range g.items {
			if u.Role != "admin" && adminOnly[it.key] {
				continue
			}
			visible = append(visible, it)
		}
		if len(visible) == 0 {
			continue
		}
		b.WriteString(`<div class="adm-group">` + esc(uiText(lang, g.name)) + `</div>`)
		for _, it := range visible {
			on := ""
			if active == it.key {
				on = " on"
			}
			badge := ""
			if it.badge > 0 {
				badge = `<em>` + strconv.Itoa(it.badge) + `</em>`
			}
			b.WriteString(`<a class="adm-navitem` + on + `" href="` + it.href + `">` + esc(uiText(lang, it.label)) + badge + `</a>`)
		}
	}
	b.WriteString(`</nav><a class="adm-logout" href="/admin/logout">` + esc(uiText(lang, "退出登录")) + `</a></aside>`)
	return b.String()
}

func adminLangSwitch(lang, next string) string {
	if lang == "en" {
		return `<span class="lang-switch adm-lang"><a class="lang-pill" href="/lang/zh?next=` + esc(next) + `">中文</a><a class="lang-pill on" href="/lang/en?next=` + esc(next) + `">EN</a></span>`
	}
	return `<span class="lang-switch adm-lang"><a class="lang-pill on" href="/lang/zh?next=` + esc(next) + `">中文</a><a class="lang-pill" href="/lang/en?next=` + esc(next) + `">EN</a></span>`
}

func adminShell(t *Templates, u *User, title, sub, active string, body template.HTML, msg string, st Settings, counts map[string]int, lang, next string) template.HTML {
	var b strings.Builder
	b.WriteString(`<div class="adm">` + adminNav(u, active, counts, st, lang) + `<div class="adm-main"><div class="adm-head"><div><h1>` + esc(title) + `</h1>`)
	if sub != "" {
		b.WriteString(`<p class="adm-sub">` + esc(sub) + `</p>`)
	}
	b.WriteString(`</div><div class="adm-actions">` + adminLangSwitch(lang, next) + `<a class="btn ghost" href="/" target="_blank">` + esc(uiText(lang, "看前台")) + `</a></div></div>`)
	if msg != "" {
		b.WriteString(`<div class="flash">` + esc(msg) + `</div>`)
	}
	b.WriteString(string(body) + `</div></div>`)
	return template.HTML(b.String())
}

func pageLayout(t *Templates, w io.Writer, ctx PageCtx) error {
	return renderPage(t, w, ctx)
}

// contactDock 是右侧悬浮联系栏：微信 / QQ / 电话 / 邮箱 / 其他。
// 宽屏在窗口右边显示一列图标，悬停或键盘聚焦展开内容；微信、QQ 有二维码图就显示二维码，
// 没图就显示号码。任何一项留空都不渲染，全空则整栏不出现，手机与窄屏由 CSS 隐藏。
func contactDock(st Settings, lang string) string {
	if st["contact_dock"] != "1" {
		return ""
	}
	type dockItem struct {
		icon  string
		label string
		value string
		href  string
		qr    string
	}
	var items []dockItem
	wxQR := normLogo(st["contact_wechat_qr"])
	if wx := strings.TrimSpace(st["contact_wechat"]); wx != "" || wxQR != "" {
		items = append(items, dockItem{"chat", tr(lang, "微信", "WeChat"), wx, "", wxQR})
	}
	qqQR := normLogo(st["contact_qq_qr"])
	if qq := strings.TrimSpace(st["contact_qq"]); qq != "" || qqQR != "" {
		items = append(items, dockItem{"qq", "QQ", qq, "", qqQR})
	}
	if ph := strings.TrimSpace(st["contact_phone"]); ph != "" {
		items = append(items, dockItem{"phone", tr(lang, "电话", "Phone"), ph, "tel:" + phoneDigits(ph), ""})
	}
	if em := strings.TrimSpace(st["contact_email"]); em != "" {
		items = append(items, dockItem{"mail", tr(lang, "邮箱", "Email"), em, "mailto:" + em, ""})
	}
	if other := strings.TrimSpace(st["contact_other"]); other != "" {
		items = append(items, dockItem{"dots", tr(lang, "其他", "Other"), other, "", ""})
	}
	// 反馈入口固定排在最后，默认开启；站点没开反馈页时后台可以关掉。
	if st["contact_feedback"] != "0" {
		items = append(items, dockItem{"feedback", tr(lang, "反馈建议", "Feedback"), tr(lang, "提建议 / 报问题", "Ideas or issues"), "/feedback", ""})
	}
	if len(items) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString(`<nav class="cdock" aria-label="` + esc(tr(lang, "联系方式", "Contact")) + `">`)
	for _, it := range items {
		pop := `<span class="cdock-pop` + map[bool]string{true: ` has-qr`, false: ``}[it.qr != ""] + `">`
		pop += `<span class="cdock-k">` + esc(it.label) + `</span>`
		if it.value != "" {
			pop += `<span class="cdock-v">` + esc(it.value) + `</span>`
		}
		if it.qr != "" {
			pop += `<img class="cdock-qr" src="` + esc(it.qr) + `" alt="` + esc(it.label+tr(lang, "二维码", " QR code")) + `" loading="lazy" decoding="async">`
		}
		pop += `</span>`
		aria := it.label
		if it.value != "" {
			aria += tr(lang, "：", ": ") + it.value
		}
		cls := "cdock-b"
		txt := ""
		if it.icon == "feedback" {
			cls += " cdock-fb"
			txt = `<span class="cdock-txt">` + esc(tr(lang, "反馈", "Feedback")) + `</span>`
		}
		if it.href != "" {
			b.WriteString(`<a class="` + cls + `" href="` + esc(it.href) + `" aria-label="` + esc(aria) + `">` + cdockIcon(it.icon) + txt + pop + `</a>`)
		} else {
			b.WriteString(`<button class="cdock-b" type="button" aria-label="` + esc(aria) + `">` + cdockIcon(it.icon) + pop + `</button>`)
		}
	}
	b.WriteString(`</nav>`)
	return b.String()
}

// phoneDigits 只留数字与开头的 +，给 tel: 用；全是符号时退回原值。
func phoneDigits(s string) string {
	var b strings.Builder
	for i, r := range strings.TrimSpace(s) {
		if r >= '0' && r <= '9' || (r == '+' && i == 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return strings.TrimSpace(s)
	}
	return b.String()
}

// cdockIcon 是联系栏用的线性图标，24 格、描边跟随文字颜色。
func cdockIcon(name string) string {
	head := `<svg class="cdock-ic" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false" xmlns="http://www.w3.org/2000/svg">`
	var body string
	switch name {
	case "chat":
		body = `<path d="M9.5 4.6c-3.3 0-6 2.1-6 4.7 0 1.5.8 2.8 2.1 3.6l-.6 2 2.3-1.1c.7.2 1.4.3 2.2.3 3.3 0 6-2.1 6-4.8S12.8 4.6 9.5 4.6Z"/><path d="M15.6 9.5c2.7.3 4.9 2.2 4.9 4.6 0 1.2-.6 2.3-1.6 3.1l.5 1.8-2-.9"/>`
	case "qq":
		body = `<circle cx="12" cy="11" r="6.3"/><path d="m14.6 15 3.1 3.4"/>`
	case "phone":
		body = `<path d="M6.4 3.7h2.3l1.7 3.9-2 1.3a11.2 11.2 0 0 0 5.4 5.4l1.3-2 3.9 1.7v2.3a2.3 2.3 0 0 1-2.6 2.3C10.2 18.1 6.9 14.8 4.1 8.2A2.3 2.3 0 0 1 6.4 3.7Z"/>`
	case "feedback":
		body = `<path d="M20.2 11.6c0 3.1-3.4 5.6-7.5 5.6-.7 0-1.4-.1-2-.2l-3.4 1.6.8-2.7c-1-1-1.6-2.3-1.6-3.7 0-3.1 3.4-5.6 7.5-5.6s6.2 2.2 6.2 5Z"/><path d="M9.4 10.4h6.2"/><path d="M9.4 13.2h3.8"/>`
	case "mail":
		body = `<rect x="3.2" y="5.4" width="17.6" height="13.2" rx="2.2"/><path d="m4.4 7.2 7.6 5.2 7.6-5.2"/>`
	default:
		body = `<g fill="currentColor" stroke="none"><circle cx="5.6" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="18.4" cy="12" r="1.5"/></g>`
	}
	return head + body + `</svg>`
}

// ---------- 2.12.0 动效层 + 背景音乐 ----------

// animForBG 是动效与背景的对应关系：动效跟着「页面背景」走，不跟主题走。
// 换主题只换配色，不会把动效换掉；换背景才会换成这套背景自己的动效。
func animForBG(bg string) string {
	switch normalizeBG(bg) {
	case "orbit":
		return "meteors"
	case "scifi":
		return "meteors"
	case "station":
		return "orbs"
	case "atrium":
		return "orbs"
	case "anime":
		return "orbs"
	case "stream":
		return "scan"
	case "tech":
		return "scan"
	case "mesh":
		return "dust"
	case "dusk":
		return "dust"
	case "sakura":
		return "petals"
	}
	return "off"
}

// animCN 给后台显示「这套背景自带哪种动效」用的短名。
func animCN(a string) string {
	switch a {
	case "meteors":
		return "流星划空"
	case "orbs":
		return "柔光浮动"
	case "dust":
		return "暖色浮尘"
	case "scan":
		return "扫描光带"
	case "petals":
		return "花瓣飘落"
	}
	return "无动效"
}

// normalizeAnimSetting 把后台提交的动效值收敛到白名单，非法值回到 auto（跟随背景）。
// 旧的 "stars"（星光闪烁，2.16.1 及以前）保留为别名，老数据不会掉回 auto。
func normalizeAnimSetting(v string) string {
	switch v = strings.ToLower(strings.TrimSpace(v)); v {
	case "stars":
		return "meteors"
	case "off", "petals", "meteors", "orbs", "dust", "scan":
		return v
	}
	return "auto"
}

// animStyle 读后台设置：auto 跟随背景，其余就是访客看到的那一种。
func animStyle(st Settings) (style string, auto bool) {
	switch v := strings.ToLower(strings.TrimSpace(st["anim_style"])); v {
	case "stars":
		return "meteors", false
	case "off", "petals", "meteors", "orbs", "dust", "scan":
		return v, false
	}
	// 纯色背景不叠装饰层：整页只有底色，动效再淡也是噪点。
	if normalizeBG(st["bg_style"]) == "plain" {
		return "off", true
	}
	return animForBG(st["bg_style"]), true
}

type musicTrack struct {
	Name string `json:"n"`
	URL  string `json:"u"`
}

// musicURLok 只放行 http(s) 与站内绝对路径，挡掉 javascript: 之类的写法。
func musicURLok(u string) bool {
	lu := strings.ToLower(u)
	if strings.HasPrefix(lu, "http://") || strings.HasPrefix(lu, "https://") {
		return true
	}
	return strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//")
}

// musicTracks 解析后台「背景音乐」模块的歌单：一行一首「名称 | 地址」，只有地址也能用。
func musicTracks(st Settings) []musicTrack {
	return parseMusicTracks(st["music_tracks"])
}

// parseMusicTracks 是 musicTracks 的实现：一行一首，井号开头当注释。
func parseMusicTracks(text string) []musicTrack {
	var out []musicTrack
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, u := "", line
		if i := strings.LastIndex(line, "|"); i >= 0 {
			name = strings.TrimSpace(line[:i])
			u = strings.TrimSpace(line[i+1:])
		}
		if !musicURLok(u) {
			continue
		}
		if name == "" {
			if i := strings.LastIndex(u, "/"); i >= 0 && i+1 < len(u) {
				name = u[i+1:]
			} else {
				name = u
			}
		}
		out = append(out, musicTrack{Name: name, URL: u})
		if len(out) >= 30 {
			break
		}
	}
	return out
}

// musicDock 是左下角的背景音乐圆钮：点开是一张播放卡。
// 2.16.0 起音乐与主题解耦：只有一份歌单，后台「背景音乐」模块维护，切主题不换曲。
func musicDock(st Settings, lang string) string {
	if st["music_on"] != "1" {
		return ""
	}
	all := musicTracks(st)
	if len(all) == 0 {
		return ""
	}
	vol := 55
	if v, err := strconv.Atoi(strings.TrimSpace(st["music_volume"])); err == nil && v >= 0 && v <= 100 {
		vol = v
	}
	payload := struct {
		All []musicTrack `json:"all,omitempty"`
	}{All: all}
	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	auto := "0"
	if st["music_autoplay"] == "1" {
		auto = "1"
	}
	note := `<svg class="mp-note" width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18V6.4l10-2v11.2"/><circle cx="6.6" cy="18" r="2.6"/><circle cx="16.6" cy="15.6" r="2.6"/></svg>`
	prev := `<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M7 5h2v14H7zM19 5v14l-9-7z"/></svg>`
	next := `<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M15 5h2v14h-2zM5 5l9 7-9 7z"/></svg>`
	playIco := `<svg width="17" height="17" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M8 5.4v13.2L19 12z"/></svg>`
	pauseIco := `<svg width="17" height="17" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M8 5h3v14H8zm5 0h3v14h-3z"/></svg>`

	var b strings.Builder
	b.WriteString(`<div class="mplay" data-vol="` + strconv.Itoa(vol) + `" data-autoplay="` + auto + `">`)
	b.WriteString(`<button class="mplay-btn" type="button" aria-controls="mplayCard" aria-expanded="false" aria-label="` + esc(tr(lang, "背景音乐", "Background music")) + `" title="` + esc(tr(lang, "背景音乐", "Background music")) + `">` + note + `<i class="mp-eq" aria-hidden="true"><i></i><i></i><i></i></i></button>`)
	b.WriteString(`<div class="mplay-card" id="mplayCard" hidden>`)
	b.WriteString(`<div class="mp-head"><span class="mp-k">` + esc(tr(lang, "背景音乐", "Background music")) + `</span><button class="mp-x" type="button" aria-label="` + esc(tr(lang, "收起", "Collapse")) + `">×</button></div>`)
	b.WriteString(`<p class="mp-name">—</p>`)
	b.WriteString(`<div class="mp-ctrl"><button class="mp-prev" type="button" aria-label="` + esc(tr(lang, "上一首", "Previous")) + `">` + prev + `</button>` +
		`<button class="mp-play" type="button" aria-label="` + esc(tr(lang, "播放", "Play")) + `">` + playIco + pauseIco + `</button>` +
		`<button class="mp-next" type="button" aria-label="` + esc(tr(lang, "下一首", "Next")) + `">` + next + `</button></div>`)
	b.WriteString(`<input class="mp-seek" type="range" min="0" max="1000" value="0" step="1" aria-label="` + esc(tr(lang, "播放进度", "Progress")) + `">`)
	b.WriteString(`<div class="mp-foot"><span class="mp-time">0:00</span><input class="mp-vol" type="range" min="0" max="100" step="1" value="` + strconv.Itoa(vol) + `" aria-label="` + esc(tr(lang, "音量", "Volume")) + `"></div>`)
	b.WriteString(`<p class="mp-hint">` + esc(tr(lang, "点左侧圆钮可随时暂停；音量会记住。", "Click the round button to pause anytime; volume is remembered.")) + `</p>`)
	b.WriteString(`</div><audio preload="none"></audio>`)
	b.WriteString(`<script type="application/json" class="mp-data">` + string(data) + `</script>`)
	b.WriteString(`<script>(function(){var s=document.currentScript.parentNode;if(!s||!s.classList||!s.classList.contains("mplay"))return;` +
		`var a=s.querySelector("audio"),dv=s.querySelector(".mp-data"),list=[];` +
		`try{var m=JSON.parse(dv.textContent||"null");if(Array.isArray(m)){list=m;}else if(m){list=m.all||[];}}catch(e){}` +
		`if(!list.length)return;` +
		`var btn=s.querySelector(".mplay-btn"),card=s.querySelector(".mplay-card"),pi=s.querySelector(".mp-play"),nm=s.querySelector(".mp-name"),sk=s.querySelector(".mp-seek"),vl=s.querySelector(".mp-vol"),tm=s.querySelector(".mp-time"),idx=0;` +
		`function vol(){var v=parseInt(s.getAttribute("data-vol")||"55",10);try{var sv=localStorage.getItem("myblog_music_vol");if(sv!==null)v=parseInt(sv,10);}catch(e){}if(isNaN(v)||v<0||v>100)v=55;vl.value=v;a.volume=v/100;}` +
		`vol();` +
		`function fmt(n){if(!isFinite(n)||n<0)n=0;var m=Math.floor(n/60),x=Math.floor(n%60);return m+":"+(x<10?"0":"")+x;}` +
		`function load(k,play){idx=(k%list.length+list.length)%list.length;a.src=list[idx].u;nm.textContent=list[idx].n;sk.value=0;tm.textContent="0:00";if(play){go();}}` +
		`function go(){var p=a.play();if(p&&p.catch)p.catch(function(){s.classList.remove("on");s.classList.add("blocked");});}` +
		`function ui(){var on=!a.paused&&!!a.src;s.classList.toggle("on",on);s.classList.toggle("blocked",false);btn.setAttribute("aria-expanded",card.hidden?"false":"true");pi.setAttribute("aria-label",on?"` + esc(tr(lang, "暂停", "Pause")) + `":"` + esc(tr(lang, "播放", "Play")) + `");}` +
		`function toggle(){if(a.paused){if(!a.src)load(idx,false);go();}else{a.pause();}}` +
		`btn.onclick=function(){if(card.hidden){card.hidden=false;}toggle();};` +
		`s.querySelector(".mp-x").onclick=function(){card.hidden=true;btn.setAttribute("aria-expanded","false");};` +
		`pi.onclick=toggle;s.querySelector(".mp-prev").onclick=function(){load(idx-1,!a.paused);};s.querySelector(".mp-next").onclick=function(){load(idx+1,!a.paused);};` +
		`sk.oninput=function(){if(a.duration)a.currentTime=a.duration*sk.value/1000;};` +
		`vl.oninput=function(){a.volume=vl.value/100;try{localStorage.setItem("myblog_music_vol",vl.value);}catch(e){}};` +
		`a.addEventListener("play",ui);a.addEventListener("pause",ui);a.addEventListener("ended",function(){load(idx+1,true);});` +
		`a.addEventListener("timeupdate",function(){if(a.duration)sk.value=Math.round(a.currentTime/a.duration*1000);tm.textContent=fmt(a.currentTime);});` +
		`a.addEventListener("loadedmetadata",function(){load._t=1;});` +
		`document.addEventListener("keydown",function(e){if(e.key==="Escape"&&!card.hidden){card.hidden=true;}});` +
		`load(0,false);` +
		`if(s.getAttribute("data-autoplay")==="1"){go();}` +
		`})();</script></div>`)
	return b.String()
}
