package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	cat := strings.TrimSpace(r.URL.Query().Get("cat"))
	if cat != "" {
		ok := false
		for _, n := range catNames(a.DB, false) {
			if n == cat {
				ok = true
				break
			}
		}
		if !ok {
			cat = ""
		}
	}
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	if len([]rune(tag)) > 60 {
		tag = string([]rune(tag)[:60])
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 80 {
		q = string([]rune(q)[:80])
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	size := pageSize(st)
	all, err := a.listPublished()
	if err != nil {
		log.Printf("home list: %v", err)
		a.notFound(w, r)
		return
	}
	terms := strings.Fields(q)
	if len(terms) > 6 {
		terms = terms[:6]
	}
	var rows []Post
	for _, p := range all {
		if cat != "" && p.Category != cat {
			continue
		}
		if tag != "" {
			found := false
			for _, t := range tagList(p.Tags) {
				if tagNorm(t) == tagNorm(tag) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if len(terms) > 0 {
			hay := strings.ToLower(p.Title + " " + p.Summary + " " + p.Content + " " + p.Tags + " " + p.Category)
			for _, t := range terms {
				if !strings.Contains(hay, strings.ToLower(t)) {
					found := false
					_ = found
					goto nextPost
				}
			}
		}
		rows = append(rows, p)
	nextPost:
	}
	total := len(rows)
	pages := (total + size - 1) / size
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		page = pages
	}
	start := (page - 1) * size
	end := start + size
	if end > total {
		end = total
	}
	var pageRows []Post
	if start < total {
		pageRows = rows[start:end]
	}
	sum := siteSummary(a.DB, st)
	var items strings.Builder
	for i, p := range pageRows {
		feat := ""
		if i == 0 && cat == "" && tag == "" && len(terms) == 0 {
			feat = " feat"
		}
		tags := tagList(p.Tags)
		var tagsHTML strings.Builder
		for j, t := range tags {
			if j >= 3 {
				break
			}
			tagsHTML.WriteString(`<a class="ptag" href="/?tag=` + urlq(t) + `">` + esc(t) + `</a>`)
		}
		extra := ""
		if len(tags) > 3 {
			extra = `<span class="ptag more">+` + strconv.Itoa(len(tags)-3) + `</span>`
		}
		items.WriteString(`<article class="pcard` + feat + `"><div class="ptop"><a class="pcat" href="/?cat=` + urlq(p.Category) + `">` + esc(p.Category) + `</a>`)
		if feat != "" {
			items.WriteString(`<span class="pnew">最新</span>`)
		}
		items.WriteString(`</div><h2><a href="/post/` + strconv.FormatInt(p.ID, 10) + `">` + esc(p.Title) + `</a></h2><p class="psum">` + esc(summaryOf(p, 160)) + `</p><div class="pfoot"><span class="pwho">` + esc(p.Author) + `</span><span class="pdot"></span><span class="pdate">` + esc(cutDate(p.CreatedAt)) + `</span><div class="ptags">` + tagsHTML.String() + extra + `</div></div></article>`)
	}
	empty := ""
	if len(pageRows) == 0 {
		if len(terms) > 0 {
			empty = `<p class="empty">没有找到与「` + esc(q) + `」相关的文章。</p>`
		} else if tag != "" {
			empty = `<p class="empty">没有找到包含标签「` + esc(tag) + `」的文章。</p>`
		} else {
			empty = `<p class="empty">这个分类下还没有文章。</p>`
		}
	}
	var filters []string
	if len(terms) > 0 {
		filters = append(filters, "搜索：<b>"+esc(q)+"</b>")
	}
	if cat != "" {
		filters = append(filters, "分类：<b>"+esc(cat)+"</b>")
	}
	if tag != "" {
		filters = append(filters, "标签：<b>#"+esc(tag)+"</b>")
	}
	catbar := ""
	if len(filters) > 0 {
		catbar = `<div class="feed-filter">` + strings.Join(filters, " / ") + ` · ` + strconv.Itoa(total) + ` 篇<a href="/">清除筛选</a></div>`
	}
	clearHTML := ""
	if len(terms) > 0 || tag != "" {
		href := "/"
		if cat != "" {
			href = "/?cat=" + urlq(cat)
		}
		label := "清除搜索"
		if len(terms) == 0 {
			label = "清除标签"
		}
		clearHTML = `<a class="tag-clear" href="` + href + `">` + label + `</a>`
	}
	var acts strings.Builder
	if st["guestbook_on"] == "1" {
		acts.WriteString(`<a class="home-act" href="/guestbook"><i>💬</i><span><b>留言板</b><em>写下问题、建议或想说的话，访客都能看到</em></span><u>→</u></a>`)
	}
	if st["link_apply_on"] == "1" {
		acts.WriteString(`<a class="home-act" href="/apply-link"><i>🤝</i><span><b>友链申请</b><em>交换友链，提交后由站长审核</em></span><u>→</u></a>`)
	}
	interact := ""
	if acts.Len() > 0 {
		interact = `<section class="home-interact">` + acts.String() + `</section>`
	}
	about := ""
	aboutText := strings.TrimSpace(st["site_about"])
	if cat == "" && tag == "" && len(terms) == 0 && page == 1 && aboutText != "" {
		var blocks strings.Builder
		for _, block := range regexpSplitBlank(aboutText) {
			block = strings.TrimSpace(block)
			if block == "" {
				continue
			}
			var lines []string
			for _, line := range strings.Split(block, "\n") {
				lines = append(lines, esc(line))
			}
			blocks.WriteString(`<p class="about-text">` + strings.Join(lines, "<br>") + `</p>`)
		}
		about = `<section class="home-about" aria-label="站长自述"><p class="about-kicker">ABOUT / 站长自述</p>` + blocks.String() + `</section>`
	}
	pager := pagerHTML(cat, page, pages, total, tag, q)
	body := `<section class="feed-head"><p class="eyebrow">NOTES / 运维手记</p><h1>` + esc(st["site_title"]) + `</h1><p class="feed-sub">` + esc(st["site_sub"]) + `</p>` +
		`<p class="feed-meta">` + strconv.Itoa(sum.Total) + ` 篇文章 · ` + strconv.Itoa(sum.CatTotal) + ` 个分类 · 最近更新 ` + esc(sum.Max) + `</p>` +
		`<form class="tag-search" method="get" action="/"><input type="text" name="q" value="` + esc(q) + `" maxlength="80" placeholder="搜索标题、摘要、正文、分类、标签" aria-label="搜索文章"><button type="submit">搜索</button>` + clearHTML + `</form></section>` +
		about + catbar + interact + `<section class="post-grid cols` + listCols(st) + `">` + items.String() + empty + `</section>` + pager
	a.renderFront(w, r, st["site_title"], body, st, lang, "home", cat, tag, false)
}

func regexpSplitBlank(s string) []string {
	// 不引入额外依赖：按两个以上换行切段
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n") {
		out = append(out, p)
	}
	return out
}

func (a *App) listPublished() ([]Post, error) {
	rows, err := a.DB.Query(`SELECT id,title,COALESCE(summary,''),COALESCE(category,'系统'),COALESCE(content,''),COALESCE(content_md,''),COALESCE(content_format,'md'),COALESCE(tags,''),COALESCE(published,1),COALESCE(pending_review,0),COALESCE(created_at,''),COALESCE(updated_at,''),COALESCE(author_id,0),COALESCE(author,'admin') FROM posts WHERE published=1 ORDER BY created_at DESC,id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Title, &p.Summary, &p.Category, &p.Content, &p.ContentMD, &p.ContentFormat, &p.Tags, &p.Published, &p.PendingReview, &p.CreatedAt, &p.UpdatedAt, &p.AuthorID, &p.Author); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func pagerHTML(cat string, page, pages, total int, tag, search string) string {
	if pages <= 1 {
		return ""
	}
	base := "/?"
	var qs []string
	if cat != "" {
		qs = append(qs, "cat="+urlq(cat))
	}
	if tag != "" {
		qs = append(qs, "tag="+urlq(tag))
	}
	if search != "" {
		qs = append(qs, "q="+urlq(search))
	}
	var b strings.Builder
	b.WriteString(`<nav class="pager">`)
	if page > 1 {
		b.WriteString(`<a href="` + base + strings.Join(append(qs, "page="+strconv.Itoa(page-1)), "&") + `">上一页</a>`)
	}
	for p := 1; p <= pages; p++ {
		if pages > 9 && (p < page-2 || p > page+2) && p != 1 && p != pages {
			if p == 2 || p == pages-1 {
				b.WriteString(`<span>…</span>`)
			}
			continue
		}
		cls := ""
		if p == page {
			cls = ` class="on"`
		}
		b.WriteString(`<a` + cls + ` href="` + base + strings.Join(append(qs, "page="+strconv.Itoa(p)), "&") + `">` + strconv.Itoa(p) + `</a>`)
	}
	if page < pages {
		b.WriteString(`<a href="` + base + strings.Join(append(qs, "page="+strconv.Itoa(page+1)), "&") + `">下一页</a>`)
	}
	b.WriteString(`<span class="pager-info">第 ` + strconv.Itoa(page) + ` / ` + strconv.Itoa(pages) + ` 页 · 共 ` + strconv.Itoa(total) + ` 篇</span></nav>`)
	return b.String()
}

func (a *App) postPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	raw := strings.TrimPrefix(r.URL.Path, "/post/")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		a.notFound(w, r)
		return
	}
	p, err := findPost(a.DB, id)
	if err != nil || p.Published != 1 {
		a.notFound(w, r)
		return
	}
	links := postLinks(a.DB, id, true)
	allLinks := postLinks(a.DB, id, false)
	_ = allLinks
	var dl strings.Builder
	if len(links) > 0 {
		dl.WriteString(`<section class="dls"><h3>资源下载 <span class="dls-count">共 ` + strconv.Itoa(len(links)) + ` 个</span></h3>`)
		for _, l := range links {
			dl.WriteString(`<div class="dl"><div class="dl-main"><div class="dl-title"><span class="dl-name">` + esc(l.Name) + `</span>`)
			if l.Provider != "" {
				dl.WriteString(` <span class="dl-provider">` + esc(l.Provider) + `</span>`)
			}
			if l.Code != "" {
				dl.WriteString(` <span class="code">提取码 ` + esc(l.Code) + `</span>`)
			}
			dl.WriteString(`</div><div class="dl-meta">` + esc(firstNonEmpty(l.Note, "点击右侧按钮前往下载")) + `</div></div><a class="btn dl-btn" href="` + esc(normURL(l.URL)) + `" target="_blank" rel="noopener">打开下载</a></div>`)
		}
		dl.WriteString(`</section>`)
	}
	var related strings.Builder
	rel := relatedPosts(a.DB, p, 6)
	if len(rel) > 0 {
		related.WriteString(`<section class="related"><div class="rel-head"><h3>相关文章</h3><span>按标签关联 · 共 ` + strconv.Itoa(len(rel)) + ` 篇</span></div><div class="rel-grid">`)
		for _, x := range rel {
			var shared []string
			own := map[string]bool{}
			for _, t := range tagList(p.Tags) {
				own[tagNorm(t)] = true
			}
			for _, t := range tagList(x.Tags) {
				if own[tagNorm(t)] {
					shared = append(shared, t)
				}
			}
			var ts strings.Builder
			for i, t := range shared {
				if i >= 3 {
					break
				}
				ts.WriteString(`<span class="rtag">#` + esc(t) + `</span>`)
			}
			related.WriteString(`<a class="rel-card" href="/post/` + strconv.FormatInt(x.ID, 10) + `"><span class="rel-cat">` + esc(x.Category) + `</span><b>` + esc(x.Title) + `</b><p>` + esc(summaryOf(x, 90)) + `</p><span class="rel-tags">` + ts.String() + `</span></a>`)
		}
		related.WriteString(`</div></section>`)
	}
	var atags strings.Builder
	for _, t := range tagList(p.Tags) {
		atags.WriteString(`<a class="ptag" href="/?tag=` + urlq(t) + `">` + esc(t) + `</a>`)
	}
	if atags.Len() == 0 {
		atags.WriteString(`<span class="meta">暂无标签</span>`)
	}
	body := `<article class="article-card"><nav class="crumb"><a href="/">首页</a><i>/</i><a href="/?cat=` + urlq(p.Category) + `">` + esc(p.Category) + `</a></nav><header class="ahead"><span class="pcat">` + esc(p.Category) + `</span><h1>` + esc(p.Title) + `</h1><div class="ameta"><span>` + esc(p.Author) + `</span><span class="pdot"></span><span>` + esc(cutDate(p.CreatedAt)) + `</span><span class="pdot"></span><span>约 ` + strconv.Itoa(readMinutes(p.Content)) + ` 分钟读完</span></div><div class="atags"><span class="atags-label">标签</span>` + atags.String() + `</div></header><div class="content">` + postBodyHTML(p) + `</div>` + dl.String() + related.String() + `</article><p class="back"><a href="/?cat=` + urlq(p.Category) + `">&larr; 返回 ` + esc(p.Category) + ` 分类</a>　<a href="/">回到首页</a></p>`
	a.renderFront(w, r, p.Title, body, st, lang, "post", p.Category, "", false)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func (a *App) manual(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	data, err := os.ReadFile(filepath.Join(a.Cfg.BaseDir, "MANUAL.md"))
	if err != nil {
		data = []byte("# 使用手册\n\n手册文件未找到，请查看仓库中的 MANUAL.md。")
	}
	body := `<article class="article-card"><header class="ahead"><span class="pcat">手册</span><h1>使用手册</h1></header><div class="content">` + mdToHTML(string(data)) + `</div></article>`
	a.renderFront(w, r, "使用手册", body, st, lang, "manual", "", "", false)
}

func (a *App) feedbackPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	if st["feedback_on"] != "1" {
		a.notFound(w, r)
		return
	}
	ok := r.URL.Query().Get("ok")
	errv := r.URL.Query().Get("err")
	msg := ""
	if ok == "1" {
		msg = `<p class="ok">反馈已提交，站长会尽快查看。</p>`
	}
	if errv != "" {
		msg = `<p class="err">` + esc(errv) + `</p>`
	}
	body := `<section class="plain-card"><h1>反馈建议</h1><p class="meta">站点是个人维护的，每条我都会看。留下联系方式可以回你。</p>` + msg + `<form method="post" action="/feedback" class="fb-form">` + feedbackFields(lang, "提交反馈") + `</form></section>`
	a.renderFront(w, r, "反馈建议", body, st, lang, "feedback", "", "", true)
}

func (a *App) guestbookPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	if st["guestbook_on"] != "1" {
		a.notFound(w, r)
		return
	}
	rows, _ := a.DB.Query("SELECT id,name,contact,content,created_at FROM guestbook WHERE visible=1 ORDER BY id DESC LIMIT 200")
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var id int64
			var name, contact, content, created string
			if rows.Scan(&id, &name, &contact, &content, &created) == nil {
				list.WriteString(`<div class="gb-item"><div class="gb-head"><b>` + esc(name) + `</b><span>` + esc(cutDate(created)) + `</span></div><p>` + esc(content) + `</p></div>`)
			}
		}
		rows.Close()
	}
	if list.Len() == 0 {
		list.WriteString(`<p class="empty">还没有留言，来做第一个吧。</p>`)
	}
	msg := ""
	if r.URL.Query().Get("ok") == "1" {
		msg = `<p class="ok">留言已提交。</p>`
	}
	if e := r.URL.Query().Get("err"); e != "" {
		msg = `<p class="err">` + esc(e) + `</p>`
	}
	body := `<section class="plain-card"><h1>留言板</h1><p class="meta">写下问题、建议或想说的话，昵称必填，联系方式仅站长可见。</p>` + msg +
		`<form method="post" action="/guestbook" class="stack-form"><input name="name" maxlength="30" required placeholder="昵称"><input name="contact" maxlength="80" placeholder="联系方式（可选）"><textarea name="content" rows="5" maxlength="500" required placeholder="留言内容，3–500 字"></textarea><button class="btn" type="submit">提交留言</button></form></section><section class="plain-card"><h2>最近留言</h2>` + list.String() + `</section>`
	a.renderFront(w, r, "留言板", body, st, lang, "guestbook", "", "", true)
}

func (a *App) applyLinkPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	if st["link_apply_on"] != "1" {
		a.notFound(w, r)
		return
	}
	msg := ""
	if r.URL.Query().Get("ok") == "1" {
		msg = `<p class="ok">申请已提交，站长审核后会显示在友链里。</p>`
	}
	if e := r.URL.Query().Get("err"); e != "" {
		msg = `<p class="err">` + esc(e) + `</p>`
	}
	body := `<section class="plain-card"><h1>友链申请</h1><p class="meta">交换友链，提交后由站长审核；请先在自己站点加上本站链接。</p>` + msg +
		`<form method="post" action="/apply-link" class="stack-form"><input name="name" maxlength="60" required placeholder="网站名称"><input name="url" maxlength="200" required placeholder="网站地址，https:// 或裸域名"><input name="logo" maxlength="200" placeholder="Logo 外链（可选）"><textarea name="note" rows="3" maxlength="300" placeholder="网站简介"></textarea><input name="contact" maxlength="80" placeholder="联系方式"><button class="btn" type="submit">提交申请</button></form></section>`
	a.renderFront(w, r, "友链申请", body, st, lang, "apply", "", "", true)
}

func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	errv := r.URL.Query().Get("err")
	msg := ""
	switch errv {
	case "1":
		msg = `<p class="err">用户名或密码错误</p>`
	case "2":
		msg = `<p class="err">该账号已被禁用</p>`
	case "3":
		msg = `<p class="err">登录失败次数过多，账号已临时锁定，请稍后再试。</p>`
	}
	body := `<div class="login-wrap"><div class="login-card"><p class="eyebrow">ADMIN</p><h1>后台登录</h1><p class="meta">IT 运维笔记 · 管理入口</p>` + msg +
		`<form method="post" action="/admin/login" class="stack-form"><input name="username" value="admin" maxlength="40" required placeholder="用户名"><input name="password" type="password" required placeholder="密码"><button class="btn" type="submit">登录</button></form><p class="meta"><a href="/">返回首页</a></p></div></div>`
	a.renderFront(w, r, "后台登录", body, st, "zh", "", "", "", true)
	w.Header().Set("Cache-Control", "no-store")
}

func (a *App) langSwitch(w http.ResponseWriter, r *http.Request) {
	lang := strings.TrimPrefix(r.URL.Path, "/lang/")
	if lang != "zh" && lang != "en" {
		lang = "zh"
	}
	nxt := r.URL.Query().Get("next")
	if nxt == "" || !strings.HasPrefix(nxt, "/") || strings.HasPrefix(nxt, "//") || strings.Contains(nxt, "\\") {
		nxt = "/"
	}
	http.SetCookie(w, &http.Cookie{Name: "myblog_lang", Value: lang, Path: "/", MaxAge: 31536000, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, nxt, http.StatusSeeOther)
}

func (a *App) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nSitemap: https://%s/sitemap.xml\n", a.Cfg.Domain)
}

func (a *App) sitemap(w http.ResponseWriter, r *http.Request) {
	posts, _ := a.listPublished()
	scheme := "https"
	host := a.Cfg.Domain
	if host == "" {
		host = r.Host
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	b.WriteString(`<url><loc>` + esc(scheme+"://"+host+"/") + `</loc></url>`)
	for _, p := range posts {
		b.WriteString(`<url><loc>` + esc(scheme+"://"+host+"/post/"+strconv.FormatInt(p.ID, 10)) + `</loc><lastmod>` + esc(cutDate(p.UpdatedAt)) + `</lastmod></url>`)
	}
	b.WriteString(`</urlset>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func (a *App) rss(w http.ResponseWriter, r *http.Request) {
	posts, _ := a.listPublished()
	host := a.Cfg.Domain
	if host == "" {
		host = r.Host
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>` + esc(getSettings(a.DB)["site_title"]) + `</title><link>https://` + esc(host) + `/</link><description>` + esc(getSettings(a.DB)["site_sub"]) + `</description>`)
	for i, p := range posts {
		if i >= 20 {
			break
		}
		b.WriteString(`<item><title>` + esc(p.Title) + `</title><link>https://` + esc(host) + `/post/` + strconv.FormatInt(p.ID, 10) + `</link><pubDate>` + esc(p.CreatedAt) + `</pubDate><description>` + esc(summaryOf(p, 200)) + `</description></item>`)
	}
	b.WriteString(`</channel></rss>`)
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func tagMatches(raw, tag string) bool {
	for _, t := range tagList(raw) {
		if tagNorm(t) == tagNorm(tag) {
			return true
		}
	}
	return false
}

func sortPostsDesc(rows []Post) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].CreatedAt != rows[j].CreatedAt {
			return rows[i].CreatedAt > rows[j].CreatedAt
		}
		return rows[i].ID > rows[j].ID
	})
}

var _ = sql.ErrNoRows
var _ = template.HTML("")
var _ = time.Now
