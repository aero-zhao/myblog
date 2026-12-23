package main

import (
	"database/sql"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/http"
	"regexp"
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
	terms := strings.Fields(q)
	if len(terms) > 6 {
		terms = terms[:6]
	}
	list, err := a.publishedPage(cat, tag, terms, page, size)
	if err != nil {
		log.Printf("home list: %v", err)
		http.Error(w, "500", http.StatusInternalServerError)
		return
	}
	page, pages, total, pageRows := list.Page, list.Pages, list.Total, list.Rows
	sum := siteSummary(a.DB, st)
	cmtN := map[int64]int{}
	if st["comments_on"] == "1" {
		ids := make([]int64, 0, len(pageRows))
		for _, p := range pageRows {
			ids = append(ids, p.ID)
		}
		cmtN = commentCountMap(a.DB, ids)
	}
	var items strings.Builder
	for i, p := range pageRows {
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
		items.WriteString(`<article class="pcard" style="--row:` + strconv.Itoa(i) + `"><div class="ptop"><span class="pcode">KB-` + fmt.Sprintf("%03d", p.ID) + `</span><a class="pcat" href="/?cat=` + urlq(p.Category) + `">` + esc(p.Category) + `</a></div><h2><a href="/post/` + strconv.FormatInt(p.ID, 10) + `">` + esc(p.Title) + `</a></h2><p class="psum">` + esc(summaryOf(p, 160)) + `</p><div class="pfoot"><span class="pwho">` + esc(p.Author) + `</span><span class="pdot"></span><span class="pdate">` + esc(cutDate(p.CreatedAt)) + `</span>` + func() string {
			if n := cmtN[p.ID]; n > 0 {
				return `<span class="pdot"></span><span class="pcmt">` + strconv.Itoa(n) + ` ` + esc(tr(lang, "条评论", "comments")) + `</span>`
			}
			return ""
		}() + `<div class="ptags">` + tagsHTML.String() + extra + `</div></div></article>`)
	}
	empty := ""
	if len(pageRows) == 0 {
		if len(terms) > 0 {
			empty = `<p class="empty">` + esc(fmt.Sprintf(tr(lang, "没有找到与「%s」相关的文章。", "No posts found for “%s”."), q)) + `</p>`
		} else if tag != "" {
			empty = `<p class="empty">` + esc(fmt.Sprintf(tr(lang, "没有找到包含标签「%s」的文章。", "No posts found with the tag “%s”."), tag)) + `</p>`
		} else {
			empty = `<p class="empty">` + esc(tr(lang, "这个分类下还没有文章。", "No posts in this category yet.")) + `</p>`
		}
	}
	var filters []string
	if len(terms) > 0 {
		filters = append(filters, esc(tr(lang, "搜索：", "Search: "))+"<b>"+esc(q)+"</b>")
	}
	if cat != "" {
		filters = append(filters, esc(tr(lang, "分类：", "Category: "))+"<b>"+esc(cat)+"</b>")
	}
	if tag != "" {
		filters = append(filters, esc(tr(lang, "标签：", "Tag: "))+"<b>#"+esc(tag)+"</b>")
	}
	catbar := ""
	if len(filters) > 0 {
		catbar = `<div class="feed-filter">` + strings.Join(filters, " / ") + ` · ` + strconv.Itoa(total) + ` ` + esc(tr(lang, "篇", "posts")) + `<a href="/">` + esc(tr(lang, "清除筛选", "Clear filters")) + `</a></div>`
	}
	clearHTML := ""
	if len(terms) > 0 || tag != "" {
		href := "/"
		if cat != "" {
			href = "/?cat=" + urlq(cat)
		}
		label := tr(lang, "清除搜索", "Clear search")
		if len(terms) == 0 {
			label = tr(lang, "清除标签", "Clear tag")
		}
		clearHTML = `<a class="tag-clear" href="` + href + `">` + esc(label) + `</a>`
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
		about = `<section class="home-about" aria-label="` + esc(tr(lang, "站长自述", "About the owner")) + `"><p class="about-kicker">` + esc(tr(lang, "ABOUT / 站长自述", "ABOUT / THE OWNER")) + `</p>` + blocks.String() + `</section>`
	}
	var chips strings.Builder
	allOn := ""
	if cat == "" {
		allOn = " on"
	}
	chips.WriteString(`<a class="ichip` + allOn + `" href="/">` + esc(tr(lang, "全部", "All")) + `<i>` + strconv.Itoa(sum.Total) + `</i></a>`)
	for _, c := range sum.Cats {
		on := ""
		if cat == c.Name {
			on = " on"
		}
		chips.WriteString(`<a class="ichip` + on + `" href="/?cat=` + urlq(c.Name) + `">` + esc(c.Name) + `<i>` + strconv.Itoa(c.Count) + `</i></a>`)
	}
	pager := pagerHTML(cat, page, pages, total, tag, q, lang)
	body := `<section class="index-hero"><p class="eyebrow">` + esc(tr(lang, "OPERATIONS HANDBOOK", "OPERATIONS HANDBOOK")) + `</p><h1>` + esc(tr(lang, "运维知识库", "Operations knowledge base")) + `</h1><p class="feed-sub">` + esc(st["site_sub"]) + `</p>` +
		`<form class="idx-search" method="get" action="/" role="search">` + uiIcon("search") + `<input type="text" name="q" value="` + esc(q) + `" maxlength="80" placeholder="` + esc(tr(lang, "搜索标题、正文、标签", "Search title, body or tag")) + `" aria-label="` + esc(tr(lang, "搜索文章", "Search posts")) + `"><button type="submit">` + esc(tr(lang, "搜索", "Search")) + `</button>` + clearHTML + `</form>` +
		`<div class="idx-chips">` + chips.String() + `</div>` +
		`<p class="idx-meta">` + strconv.Itoa(sum.Total) + ` ` + esc(tr(lang, "篇文章", "posts")) + ` · ` + strconv.Itoa(sum.CatTotal) + ` ` + esc(tr(lang, "个分类", "categories")) + ` · ` + esc(tr(lang, "最近更新", "updated")) + ` ` + esc(sum.Max) + `</p>` +
		`</section>` +
		about + catbar + `<div class="idx-head" aria-hidden="true"><span>` + esc(tr(lang, "编号", "No.")) + `</span><span>` + esc(tr(lang, "文档标题与摘要", "Title & summary")) + `</span><span>` + esc(tr(lang, "标签", "Tags")) + `</span></div><section class="post-grid">` + items.String() + empty + `</section>` + pager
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

const publicPostWhere = "published=1 AND pending_review=0 AND deleted_at=''"

type postListing struct {
	Rows               []Post
	Total, Page, Pages int
}

func (l *postListing) paginate(total, page, size int) int {
	l.Total = total
	l.Pages = max(1, (total+size-1)/size)
	l.Page = min(max(1, page), l.Pages)
	return (l.Page - 1) * size
}

func (a *App) publishedPage(cat, tag string, terms []string, page, size int) (postListing, error) {
	var result postListing
	if tag == "" && len(terms) == 0 {
		// 普通首页和分类页只读当前页，避免把所有文章的两份正文都装入内存。
		count := "SELECT COUNT(*) FROM posts WHERE " + publicPostWhere
		var args []any
		if cat != "" {
			count += " AND category=?"
			args = append(args, cat)
		}
		var total int
		if err := a.DB.QueryRow(count, args...).Scan(&total); err != nil {
			return result, err
		}
		offset := result.paginate(total, page, size)
		rows, err := a.postCards(cat, size, offset, false)
		result.Rows = rows
		return result, err
	}

	// 标签支持中文分隔符，搜索按 Unicode 忽略大小写，保留原来的匹配语义。
	posts, err := a.postCards(cat, -1, 0, len(terms) > 0)
	if err != nil {
		return result, err
	}
	var matches []Post
nextPost:
	for _, p := range posts {
		if tag != "" && !tagMatches(p.Tags, tag) {
			continue
		}
		if len(terms) > 0 {
			hay := strings.ToLower(p.Title + " " + p.Summary + " " + p.Content + " " + p.Tags + " " + p.Category)
			for _, term := range terms {
				if !strings.Contains(hay, strings.ToLower(term)) {
					continue nextPost
				}
			}
		}
		matches = append(matches, p)
	}
	start := result.paginate(len(matches), page, size)
	result.Rows = matches[start:min(start+size, len(matches))]
	return result, nil
}

// 首页和 RSS 已有摘要时无需读取正文。全文搜索仍使用与原来一致的 content 列。
func (a *App) postCards(cat string, limit, offset int, search bool) ([]Post, error) {
	q := `SELECT id,title,COALESCE(summary,''),COALESCE(category,'系统'),
		CASE WHEN ? OR trim(COALESCE(summary,''))='' THEN COALESCE(content,'') ELSE '' END,
		COALESCE(tags,''),COALESCE(created_at,''),COALESCE(author,'admin')
		FROM posts WHERE ` + publicPostWhere
	args := []any{search}
	if cat != "" {
		q += " AND category=?"
		args = append(args, cat)
	}
	q += " ORDER BY created_at DESC,id DESC LIMIT ? OFFSET ?"
	rows, err := a.DB.Query(q, append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Post
	for rows.Next() {
		p := Post{Published: 1}
		if err := rows.Scan(&p.ID, &p.Title, &p.Summary, &p.Category, &p.Content, &p.Tags, &p.CreatedAt, &p.Author); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// 站点地图仅需文章 ID 和更新时间。
func (a *App) listPublished() ([]Post, error) {
	rows, err := a.DB.Query("SELECT id,COALESCE(updated_at,'') FROM posts WHERE " + publicPostWhere + " ORDER BY created_at DESC,id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Post
	for rows.Next() {
		p := Post{Published: 1}
		if err := rows.Scan(&p.ID, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func pagerHTML(cat string, page, pages, total int, tag, search, lang string) string {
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
		b.WriteString(`<a href="` + base + strings.Join(append(qs, "page="+strconv.Itoa(page-1)), "&") + `">` + esc(tr(lang, "上一页", "Previous")) + `</a>`)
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
		b.WriteString(`<a href="` + base + strings.Join(append(qs, "page="+strconv.Itoa(page+1)), "&") + `">` + esc(tr(lang, "下一页", "Next")) + `</a>`)
	}
	b.WriteString(`<span class="pager-info">` + esc(tr(lang, "第 ", "Page ")) + strconv.Itoa(page) + ` / ` + strconv.Itoa(pages) + esc(tr(lang, " 页 · 共 ", " · ")) + strconv.Itoa(total) + ` ` + esc(tr(lang, "篇", "posts")) + `</span></nav>`)
	return b.String()
}

var articleHeadingRe = regexp.MustCompile(`(?is)<h([23])([^>]*)>(.*?)</h[23]>`)
var articleHeadingIDRe = regexp.MustCompile(`(?i)\bid\s*=\s*["']([^"']+)["']`)

// articleWithTOC 给正文标题补锚点，并生成文章右侧目录；已有 id 和 class 会保留。
func articleWithTOC(content, lang string) (string, string) {
	n := 0
	var links strings.Builder
	out := articleHeadingRe.ReplaceAllStringFunc(content, func(h string) string {
		m := articleHeadingRe.FindStringSubmatch(h)
		if len(m) != 4 {
			return h
		}
		n++
		id := "section-" + strconv.Itoa(n)
		existingID := articleHeadingIDRe.FindStringSubmatch(m[2])
		if len(existingID) == 2 && existingID[1] != "" {
			id = existingID[1]
		}
		title := strings.TrimSpace(html.UnescapeString(reTags.ReplaceAllString(m[3], "")))
		if title != "" {
			links.WriteString(`<a href="#` + esc(id) + `" class="toc-l` + m[1] + `"><span>` + fmt.Sprintf("%02d", n) + `</span>` + esc(title) + `</a>`)
		}
		if len(existingID) == 2 {
			return h
		}
		return `<h` + m[1] + m[2] + ` id="` + id + `">` + m[3] + `</h` + m[1] + `>`
	})
	if n < 2 {
		return out, ""
	}
	toc := `<details class="doc-toc" open><summary>` + esc(tr(lang, "本文目录", "On this page")) + `</summary><nav>` + links.String() + `</nav></details>`
	return out, toc
}

// 同一分钟内的多篇文章以 ID 排序，与首页顺序一致。
func (a *App) postNeighbors(p *Post, lang string) string {
	var b strings.Builder
	for _, side := range []struct{ order, class, label string }{
		{"(created_at,id) > (?,?) ORDER BY created_at,id", "newer", tr(lang, "上一篇 · 更新", "Newer post")},
		{"(created_at,id) < (?,?) ORDER BY created_at DESC,id DESC", "older", tr(lang, "下一篇 · 更早", "Older post")},
	} {
		var id int64
		var title string
		err := a.DB.QueryRow("SELECT id,title FROM posts WHERE "+publicPostWhere+" AND "+side.order+" LIMIT 1", p.CreatedAt, p.ID).Scan(&id, &title)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			log.Printf("相邻文章查询失败：%v", err)
			continue
		}
		b.WriteString(`<a class="post-neighbor ` + side.class + `" href="/post/` + strconv.FormatInt(id, 10) + `"><span>` + esc(side.label) + `</span><b>` + esc(title) + `</b></a>`)
	}
	if b.Len() == 0 {
		return ""
	}
	return `<nav class="post-neighbors">` + b.String() + `</nav>`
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
	if err != nil || p.Published != 1 || p.PendingReview != 0 {
		a.notFound(w, r)
		return
	}
	links := postLinks(a.DB, id, true)
	var dl strings.Builder
	if len(links) > 0 {
		dl.WriteString(`<section class="dls"><h3>` + esc(tr(lang, "资源下载", "Downloads")) + ` <span class="dls-count">` + esc(tr(lang, "共 ", "Total ")) + strconv.Itoa(len(links)) + ` ` + esc(tr(lang, "个", "files")) + `</span></h3>`)
		for _, l := range links {
			dl.WriteString(`<div class="dl"><div class="dl-main"><div class="dl-title"><span class="dl-name">` + esc(l.Name) + `</span>`)
			if l.Provider != "" {
				dl.WriteString(` <span class="dl-provider">` + esc(l.Provider) + `</span>`)
			}
			if l.Code != "" {
				dl.WriteString(` <span class="code">` + esc(tr(lang, "提取码 ", "Code ")) + esc(l.Code) + `</span>`)
			}
			dl.WriteString(`</div><div class="dl-meta">` + esc(firstNonEmpty(l.Note, tr(lang, "点击右侧按钮前往下载", "Use the button on the right to download"))) + `</div></div><a class="btn dl-btn" href="` + esc(normURL(l.URL)) + `" target="_blank" rel="noopener">` + esc(tr(lang, "打开下载", "Open download")) + `</a></div>`)
		}
		dl.WriteString(`</section>`)
	}
	var related strings.Builder
	rel := relatedPosts(a.DB, p, 6)
	if len(rel) > 0 {
		related.WriteString(`<section class="related"><div class="rel-head"><h3>` + esc(tr(lang, "相关文章", "Related posts")) + `</h3><span>` + esc(tr(lang, "按标签关联 · 共 ", "Related by tag · ")) + strconv.Itoa(len(rel)) + ` ` + esc(tr(lang, "篇", "posts")) + `</span></div><div class="rel-grid">`)
		own := map[string]bool{}
		for _, t := range tagList(p.Tags) {
			own[tagNorm(t)] = true
		}
		for _, x := range rel {
			var shared []string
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
		atags.WriteString(`<span class="meta">` + esc(tr(lang, "暂无标签", "No tags")) + `</span>`)
	}
	cmtCount := 0
	cmtSection := ""
	if st["comments_on"] == "1" {
		cmtCount = commentCount(a.DB, id)
		cmtSection = a.commentsHTML(r, st, lang, *p, cmtCount)
	}
	cmtMeta := ""
	if st["comments_on"] == "1" {
		cmtMeta = `<span class="pdot"></span><a class="ameta-cmt" href="#comments">` + esc(fmt.Sprintf(tr(lang, "%d 条评论", "%d comments"), cmtCount)) + `</a>`
	}
	contentHTML, toc := articleWithTOC(postBodyHTML(p), lang)
	neighbors := a.postNeighbors(p, lang)
	body := `<div class="read-progress" aria-hidden="true"><i></i></div><article class="article-card" data-copy="` + esc(tr(lang, "复制", "Copy")) + `" data-copied="` + esc(tr(lang, "已复制", "Copied")) + `" data-copy-error="` + esc(tr(lang, "复制失败", "Copy failed")) + `"><nav class="crumb"><a href="/">` + esc(tr(lang, "首页", "Home")) + `</a><i>/</i><a href="/?cat=` + urlq(p.Category) + `">` + esc(p.Category) + `</a><i>/</i><span>KB-` + fmt.Sprintf("%03d", p.ID) + `</span></nav><header class="ahead"><span class="pcat">` + esc(p.Category) + `</span><h1>` + esc(p.Title) + `</h1><div class="ameta"><span>` + esc(p.Author) + `</span><span class="pdot"></span><span>` + esc(cutDate(p.CreatedAt)) + `</span><span class="pdot"></span><span>` + esc(fmt.Sprintf(tr(lang, "约 %d 分钟读完", "About %d min read"), readMinutes(p.Content))) + `</span>` + cmtMeta + `</div><div class="atags"><span class="atags-label">` + esc(tr(lang, "标签", "Tags")) + `</span>` + atags.String() + `</div></header><div class="doc-toc-mobile">` + toc + `</div><div class="content">` + contentHTML + `</div>` + dl.String() + neighbors + related.String() + `</article>` + cmtSection + `<p class="back"><a href="/?cat=` + urlq(p.Category) + `">&larr; ` + esc(fmt.Sprintf(tr(lang, "返回 %s 分类", "Back to %s"), p.Category)) + `</a>　<a href="/">` + esc(tr(lang, "回到首页", "Back home")) + `</a></p>`
	body += `<script>(function(){
var bar=document.querySelector('.read-progress i');
function progress(){if(!bar)return;var d=document.documentElement;var max=d.scrollHeight-innerHeight;bar.style.transform='scaleX('+(max>0?Math.min(1,scrollY/max):0)+')';}
addEventListener('scroll',progress,{passive:true});progress();
if(matchMedia('(max-width:1100px)').matches)document.querySelectorAll('.doc-toc').forEach(function(toc){toc.removeAttribute('open');});
var article=document.querySelector('.article-card');
var copyLabel=article.dataset.copy,copiedLabel=article.dataset.copied,copyError=article.dataset.copyError;
document.querySelectorAll('.content pre').forEach(function(pre){
if(pre.parentNode.classList.contains('code-wrap'))return;
var wrap=document.createElement('div');wrap.className='code-wrap';pre.parentNode.insertBefore(wrap,pre);wrap.appendChild(pre);
var btn=document.createElement('button');btn.type='button';btn.className='code-copy';btn.textContent=copyLabel;
btn.onclick=function(){
var done=function(){btn.textContent=copiedLabel;setTimeout(function(){btn.textContent=copyLabel;},1600);};
var failed=function(){btn.textContent=copyError;};
var fallback=function(){var ta=document.createElement('textarea');ta.value=pre.innerText;ta.setAttribute('readonly','');ta.style.position='fixed';ta.style.opacity='0';document.body.appendChild(ta);ta.select();var ok=false;try{ok=document.execCommand('copy');}catch(e){}ta.remove();return ok;};
if(navigator.clipboard&&navigator.clipboard.writeText){navigator.clipboard.writeText(pre.innerText).then(done).catch(function(){if(fallback())done();else failed();});}else if(fallback())done();else failed();
};
wrap.appendChild(btn);
});
})();</script>`
	a.renderFront(w, r, p.Title, body, st, lang, "post", p.Category, "", false, toc)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// commentTextBox 把纯文本评论转成安全 HTML：先转义，再把换行变成 <br>。
func commentTextBox(s string) string {
	return strings.ReplaceAll(esc(s), "\n", "<br>")
}

// commentItemHTML 渲染一条评论的正文部分（昵称、属地、时间、内容、回复入口），
// 外层负责包 .cmt-main 与子回复。
func commentItemHTML(c Comment, lang string, showLoc bool) string {
	meta := `<time>` + esc(c.CreatedAt) + `</time>`
	if showLoc {
		if loc := publicIPRegion(c.IPRegion); loc != "" {
			meta = `<span class="cmt-loc">📍 ` + esc(placeName(lang, loc)) + `</span>` + meta
		}
	}
	return `<div class="cmt-top"><b>` + esc(c.Name) + `</b><div class="cmt-meta">` + meta + `</div></div>` +
		`<p class="cmt-text">` + commentTextBox(c.Content) + `</p>` +
		`<div class="cmt-ops"><a class="cmt-reply" href="#cmtform" data-id="` + strconv.FormatInt(c.ID, 10) + `" data-name="` + esc(c.Name) + `">` + esc(tr(lang, "回复", "Reply")) + `</a></div>`
}

// commentsHTML 渲染文章页评论区：已通过的评论按“一层回复”展示，表单支持游客直接提交。
func (a *App) commentsHTML(r *http.Request, st Settings, lang string, p Post, count int) string {
	var b strings.Builder
	badge := tr(lang, "即时显示", "Shown instantly")
	if st["comment_review"] == "1" {
		badge = tr(lang, "先审后发", "Reviewed first")
	}
	b.WriteString(`<section class="cmts" id="comments"><div class="cmts-head"><div><h2>` + esc(tr(lang, "评论", "Comments")) + ` <span class="cmts-n">` + strconv.Itoa(count) + `</span></h2><p class="meta">` + esc(st["comment_intro"]) + `</p></div><span class="card-badge">` + esc(badge) + `</span></div>`)

	if r.URL.Query().Get("cok") == "1" {
		b.WriteString(`<p class="form-flash ok">` + esc(tr(lang, "评论已发布，感谢补充。", "Your comment is live. Thanks for adding to the post.")) + `</p>`)
	}
	if r.URL.Query().Get("cwait") == "1" {
		b.WriteString(`<p class="form-flash ok">` + esc(tr(lang, "评论已提交，审核通过后显示。", "Comment submitted; it will appear after review.")) + `</p>`)
	}
	if e := r.URL.Query().Get("cerr"); e != "" {
		b.WriteString(`<p class="form-flash bad">` + esc(uiText(lang, e)) + `</p>`)
	}

	b.WriteString(`<form method="post" action="/post/` + strconv.FormatInt(p.ID, 10) + `/comment" class="cmt-form" id="cmtform">`)
	b.WriteString(`<input type="hidden" name="parent" id="cmt-parent" value="0">`)
	b.WriteString(`<p class="cmt-reply-tip" id="cmt-reply-tip" hidden>` + esc(tr(lang, "正在回复", "Replying to")) + ` <b id="cmt-reply-name"></b><button type="button" class="cmt-cancel" id="cmt-reply-cancel">` + esc(tr(lang, "取消回复", "Cancel reply")) + `</button></p>`)
	b.WriteString(`<div class="field-grid"><label class="field"><span>` + esc(tr(lang, "昵称", "Name")) + ` <em>` + esc(tr(lang, "必填", "required")) + `</em></span><input name="name" maxlength="30" required placeholder="` + esc(tr(lang, "怎么称呼你", "What should we call you?")) + `"></label>`)
	b.WriteString(`<label class="field"><span>` + esc(tr(lang, "邮箱", "Email")) + ` <em>` + esc(tr(lang, "可选，不公开", "optional, never shown")) + `</em></span><input name="email" type="email" maxlength="80" placeholder="` + esc(tr(lang, "用于回复时@你，不会展示", "Used only to reach you, never shown")) + `"></label></div>`)
	b.WriteString(`<div class="cmt-hp" aria-hidden="true"><label>` + esc(tr(lang, "网址", "Website")) + `<input name="website" tabindex="-1" autocomplete="off"></label></div>`)
	b.WriteString(`<label class="field"><span>` + esc(tr(lang, "评论内容", "Comment")) + ` <em>` + esc(tr(lang, "3–800 字", "3–800 characters")) + `</em></span><textarea name="content" rows="5" maxlength="800" required placeholder="` + esc(tr(lang, "写下你的疑问、补充或纠错，尽量带上环境与版本信息", "Share a question, addition or correction — include your environment and versions")) + `"></textarea></label>`)
	b.WriteString(`<div class="form-foot"><span class="form-hint">` + esc(tr(lang, "支持纯文本，换行会保留；请勿发布广告或无关内容。", "Plain text only, line breaks are kept. No ads or unrelated content.")) + `</span><button class="btn" type="submit">` + esc(tr(lang, "发表评论", "Post comment")) + `</button></div></form>`)

	items := approvedComments(a.DB, p.ID)
	showLoc := st["comment_show_loc"] == "1"
	var tops []Comment
	children := map[int64][]Comment{}
	for _, c := range items {
		if c.ParentID == 0 {
			tops = append(tops, c)
			continue
		}
		children[c.ParentID] = append(children[c.ParentID], c)
	}
	b.WriteString(`<div class="cmt-list">`)
	if len(tops) == 0 {
		b.WriteString(`<div class="empty-state"><span>💬</span><b>` + esc(tr(lang, "还没有评论", "No comments yet")) + `</b><p>` + esc(tr(lang, "第一个留言的人，通常也是第一个踩坑的人。", "Be the first to comment — you are probably the first to hit this issue too.")) + `</p></div>`)
	}
	for i := len(tops) - 1; i >= 0; i-- {
		c := tops[i]
		b.WriteString(`<article class="cmt" id="c` + strconv.FormatInt(c.ID, 10) + `"><span class="cmt-ava">` + esc(firstGlyph(c.Name)) + `</span><div class="cmt-main">` + commentItemHTML(c, lang, showLoc))
		if kids := children[c.ID]; len(kids) > 0 {
			b.WriteString(`<div class="cmt-replies">`)
			for _, k := range kids {
				b.WriteString(`<div class="cmt cmt-sub" id="c` + strconv.FormatInt(k.ID, 10) + `"><span class="cmt-ava sub">` + esc(firstGlyph(k.Name)) + `</span><div class="cmt-main">` + commentItemHTML(k, lang, showLoc) + `</div></div>`)
			}
			b.WriteString(`</div>`)
		}
		b.WriteString(`</div></article>`)
	}
	b.WriteString(`</div></section>`)
	b.WriteString(`<script>(function(){var f=document.getElementById("cmtform");if(!f)return;var p=f.querySelector("#cmt-parent"),tip=document.getElementById("cmt-reply-tip"),nm=document.getElementById("cmt-reply-name"),ta=f.querySelector("textarea");var links=document.querySelectorAll(".cmt-reply");for(var i=0;i<links.length;i++){links[i].addEventListener("click",function(e){e.preventDefault();p.value=this.getAttribute("data-id");nm.textContent="@" + this.getAttribute("data-name");tip.hidden=false;if(ta){ta.focus();if(ta.scrollIntoView)ta.scrollIntoView({block:"center",behavior:"smooth"});}});}var c=document.getElementById("cmt-reply-cancel");if(c){c.addEventListener("click",function(){p.value="0";tip.hidden=true;nm.textContent="";});}})();</script>`)
	return b.String()
}

func (a *App) visitMapPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	body := visitMapPageHTML(a.visitMapSnapshot(), lang)
	a.renderFront(w, r, tr(lang, "全国访问地图", "Visitor map"), body, st, lang, "visitmap", "", "", false)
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
		msg = `<p class="form-flash ok">` + esc(tr(lang, "反馈已提交，站长会尽快查看。", "Feedback received. The owner will review it soon.")) + `</p>`
	}
	if errv != "" {
		msg = `<p class="form-flash bad">` + esc(uiText(lang, errv)) + `</p>`
	}
	body := `<section class="page-hero">` +
		`<span class="page-hero-icon">✉</span>` +
		`<div class="page-hero-main"><p class="eyebrow">FEEDBACK</p><h1>` + esc(tr(lang, "反馈建议", "Feedback")) + `</h1><p class="page-hero-sub">` + esc(st["feedback_intro"]) + `</p></div>` +
		`<div class="page-hero-stat"><b>1–3</b><span>` + esc(tr(lang, "天通常回复", "days to reply")) + `</span></div>` +
		`</section>` +
		`<div class="interact-grid"><section class="plain-card interact-card"><div class="card-head"><div><h2>` + esc(tr(lang, "写反馈", "Write feedback")) + `</h2><p class="meta">` + esc(tr(lang, "先选类型，再把问题说清楚；有截图可以附链接。", "Choose a type and describe the issue; add a link if you have a screenshot.")) + `</p></div><span class="card-badge">` + esc(tr(lang, "500 字以内", "Up to 500 characters")) + `</span></div>` + msg +
		`<form method="post" action="/feedback" class="fb-form page-fb-form">` + feedbackFields(lang, tr(lang, "提交反馈", "Submit feedback")) + `</form></section>` +
		`<aside class="plain-card interact-side"><h3>` + esc(tr(lang, "处理流程", "How it is handled")) + `</h3><ol class="step-list"><li><b>` + esc(tr(lang, "提交", "Submit")) + `</b><span>` + esc(tr(lang, "内容直接进入站长后台，不公开展示。", "Goes straight to the owner and is not shown publicly.")) + `</span></li><li><b>` + esc(tr(lang, "查看", "Review")) + `</b><span>` + esc(tr(lang, "站长会逐条阅读，判断是建议、故障还是内容纠错。", "The owner reads each item and classifies it as a suggestion, bug or correction.")) + `</span></li><li><b>` + esc(tr(lang, "回复", "Reply")) + `</b><span>` + esc(tr(lang, "留了联系方式的话，需要时会联系你。", "If you leave contact details, the owner can reach you when needed.")) + `</span></li></ol><div class="side-callout"><b>` + esc(tr(lang, "隐私说明", "Privacy")) + `</b><span>` + esc(tr(lang, "联系方式只用于回复，不会出现在前台页面。", "Contact details are used for replies only and never appear on the site.")) + `</span></div><p class="side-links">` + esc(tr(lang, "也可以去 ", "You can also visit the ")) + `<a href="/guestbook">` + esc(tr(lang, "留言板", "guestbook")) + `</a> ` + esc(tr(lang, "或 ", "or ")) + `<a href="/apply-link">` + esc(tr(lang, "友链申请", "link request")) + `</a>。</p></aside></div>`
	a.renderFront(w, r, tr(lang, "反馈建议", "Feedback"), body, st, lang, "feedback", "", "", false)
}

func (a *App) guestbookPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	if st["guestbook_on"] != "1" {
		a.notFound(w, r)
		return
	}
	var count int
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM guestbook WHERE visible=1").Scan(&count)
	rows, _ := a.DB.Query("SELECT id,name,contact,content,ip_region,created_at FROM guestbook WHERE visible=1 ORDER BY id DESC LIMIT 200")
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var id int64
			var name, contact, content, region, created string
			if rows.Scan(&id, &name, &contact, &content, &region, &created) == nil {
				meta := `<time>` + esc(created) + `</time>`
				if st["guestbook_show_loc"] == "1" {
					if loc := publicIPRegion(region); loc != "" {
						meta = `<span class="gb-loc">📍 ` + esc(placeName(lang, loc)) + `</span>` + meta
					}
				}
				list.WriteString(`<div class="gb-item"><span class="gb-ava">` + esc(firstGlyph(name)) + `</span><div class="gb-main"><div class="gb-top"><b>` + esc(name) + `</b><div class="gb-meta">` + meta + `</div></div><p class="gb-text">` + esc(content) + `</p></div></div>`)
			}
		}
		rows.Close()
	}
	if list.Len() == 0 {
		list.WriteString(`<div class="empty-state"><span>💬</span><b>` + esc(tr(lang, "还没有留言", "No messages yet")) + `</b><p>` + esc(tr(lang, "来做第一个留言的人吧。", "Be the first to leave a message.")) + `</p></div>`)
	}
	msg := ""
	if r.URL.Query().Get("ok") == "1" {
		msg = `<p class="form-flash ok">` + esc(tr(lang, "留言已提交。", "Message submitted.")) + `</p>`
	}
	if e := r.URL.Query().Get("err"); e != "" {
		msg = `<p class="form-flash bad">` + esc(uiText(lang, e)) + `</p>`
	}
	locTip := ""
	if st["guestbook_show_loc"] == "1" {
		locTip = `<li>` + esc(tr(lang, "属地只显示到省份或国家，完整 IP 仅站长可见。", "Region is shown only at province or country level; the full IP is visible to the owner only.")) + `</li>`
	}
	body := `<section class="page-hero">` +
		`<span class="page-hero-icon">💬</span>` +
		`<div class="page-hero-main"><p class="eyebrow">GUESTBOOK</p><h1>` + esc(tr(lang, "留言板", "Guestbook")) + `</h1><p class="page-hero-sub">` + esc(st["guestbook_intro"]) + `</p></div>` +
		`<div class="page-hero-stat"><b>` + strconv.Itoa(count) + `</b><span>` + esc(tr(lang, "条公开留言", "public messages")) + `</span></div>` +
		`</section>` +
		`<div class="interact-grid"><section class="plain-card interact-card"><div class="card-head"><div><h2>` + esc(tr(lang, "写留言", "Write a message")) + `</h2><p class="meta">` + esc(tr(lang, "昵称会公开显示，联系方式仅站长可见。", "Your name is public; contact details are visible to the owner only.")) + `</p></div><span class="card-badge">` + esc(tr(lang, "3–500 字", "3–500 characters")) + `</span></div>` + msg +
		`<form method="post" action="/guestbook" class="stack-form">` +
		`<div class="field-grid"><label class="field"><span>` + esc(tr(lang, "昵称", "Name")) + ` <em>` + esc(tr(lang, "必填", "required")) + `</em></span><input name="name" maxlength="30" required placeholder="` + esc(tr(lang, "怎么称呼你", "What should we call you?")) + `"></label><label class="field"><span>` + esc(tr(lang, "联系方式", "Contact")) + ` <em>` + esc(tr(lang, "可选", "optional")) + `</em></span><input name="contact" maxlength="80" placeholder="` + esc(tr(lang, "邮箱 / QQ（仅站长可见）", "Email / QQ (owner only)")) + `"></label></div>` +
		`<label class="field"><span>` + esc(tr(lang, "留言内容", "Message")) + ` <em>` + esc(tr(lang, "必填", "required")) + `</em></span><textarea name="content" rows="6" maxlength="500" required placeholder="` + esc(tr(lang, "写下问题、建议或想说的话，3–500 字", "Leave a question, suggestion or note (3–500 characters)")) + `"></textarea></label>` +
		`<div class="form-foot"><span class="form-hint">` + esc(tr(lang, "请勿发布广告、攻击性内容；站长可隐藏不合规留言。", "No ads or abusive content; the owner may hide messages that break the rules.")) + `</span><button class="btn" type="submit">` + esc(tr(lang, "提交留言", "Submit message")) + `</button></div></form></section>` +
		`<aside class="plain-card interact-side"><h3>` + esc(tr(lang, "留言须知", "Before posting")) + `</h3><ul class="tip-list"><li>` + esc(tr(lang, "昵称和留言内容会公开展示。", "Your name and message are public.")) + `</li>` + locTip + `<li>` + esc(tr(lang, "联系方式只给站长看，不会出现在留言列表。", "Contact details are visible to the owner only and never appear in the list.")) + `</li><li>` + esc(tr(lang, "同一 IP 60 秒内只能提交一次。", "One submission per IP every 60 seconds.")) + `</li><li>` + esc(tr(lang, "提交成功后会自动返回首页。", "You will be returned home after submitting.")) + `</li></ul><div class="side-callout"><b>` + esc(tr(lang, "想私下联系？", "Need a private reply?")) + `</b><span>` + esc(tr(lang, "可以走 ", "Use the ")) + `<a href="/feedback">` + esc(tr(lang, "反馈建议", "feedback form")) + `</a>` + esc(tr(lang, "，留下联系方式。", " and leave your contact details.")) + `</span></div></aside></div>` +
		`<section class="plain-card interact-card"><div class="card-head"><div><h2>` + esc(tr(lang, "最近留言", "Recent messages")) + `</h2><p class="meta">` + esc(tr(lang, "按时间倒序，最多显示 200 条。", "Newest first, up to 200 messages.")) + `</p></div><span class="card-badge">` + esc(tr(lang, "共 ", "Total ")) + strconv.Itoa(count) + ` ` + esc(tr(lang, "条", "messages")) + `</span></div><div class="gb-list">` + list.String() + `</div></section>`
	a.renderFront(w, r, tr(lang, "留言板", "Guestbook"), body, st, lang, "guestbook", "", "", false)
}

func (a *App) applyLinkPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	if st["link_apply_on"] != "1" {
		a.notFound(w, r)
		return
	}
	friends := friendsAll(a.DB, true)
	var friendList strings.Builder
	for i, f := range friends {
		if i >= 8 {
			break
		}
		friendList.WriteString(`<a class="friend-mini" href="` + esc(f.URL) + `" target="_blank" rel="noopener"><span>` + esc(firstGlyph(f.Name)) + `</span><b>` + esc(f.Name) + `</b></a>`)
	}
	if friendList.Len() == 0 {
		friendList.WriteString(`<p class="empty">` + esc(tr(lang, "还没有收录友站。", "No friend sites yet.")) + `</p>`)
	}
	msg := ""
	if r.URL.Query().Get("ok") == "1" {
		msg = `<p class="form-flash ok">` + esc(tr(lang, "申请已提交，站长审核后会显示在友链里。", "Request submitted; it will appear once approved.")) + `</p>`
	}
	if e := r.URL.Query().Get("err"); e != "" {
		msg = `<p class="form-flash bad">` + esc(uiText(lang, e)) + `</p>`
	}
	siteURL := publicBase(a.Cfg)
	body := `<section class="page-hero">` +
		`<span class="page-hero-icon">🤝</span>` +
		`<div class="page-hero-main"><p class="eyebrow">LINK REQUEST</p><h1>` + esc(tr(lang, "友链申请", "Link request")) + `</h1><p class="page-hero-sub">` + esc(st["apply_intro"]) + `</p></div>` +
		`<div class="page-hero-stat"><b>` + strconv.Itoa(len(friends)) + `</b><span>` + esc(tr(lang, "个已收录友站", "sites listed")) + `</span></div>` +
		`</section>` +
		`<div class="interact-grid"><section class="plain-card interact-card"><div class="card-head"><div><h2>` + esc(tr(lang, "提交申请", "Submit request")) + `</h2><p class="meta">` + esc(tr(lang, "标注「必填」的字段不能留空，审核通过后自动加入友链。", "Required fields cannot be empty; approved sites are added automatically.")) + `</p></div><span class="card-badge">` + esc(tr(lang, "人工审核", "Manual review")) + `</span></div>` + msg +
		`<form method="post" action="/apply-link" class="stack-form">` +
		`<div class="field-grid"><label class="field"><span>` + esc(tr(lang, "网站名称", "Site name")) + ` <em>` + esc(tr(lang, "必填", "required")) + `</em></span><input name="name" maxlength="60" required placeholder="` + esc(tr(lang, "例如：运维笔记", "e.g. Tech Notes")) + `"></label><label class="field"><span>` + esc(tr(lang, "网站地址", "Site URL")) + ` <em>` + esc(tr(lang, "必填", "required")) + `</em></span><input name="url" maxlength="200" required placeholder="https://example.com"></label></div>` +
		`<div class="field-grid"><label class="field"><span>` + esc(tr(lang, "Logo 外链", "Logo URL")) + ` <em>` + esc(tr(lang, "可选", "optional")) + `</em></span><input name="logo" maxlength="200" placeholder="https://example.com/logo.png"></label><label class="field"><span>` + esc(tr(lang, "联系方式", "Contact")) + ` <em>` + esc(tr(lang, "可选", "optional")) + `</em></span><input name="contact" maxlength="80" placeholder="` + esc(tr(lang, "邮箱 / QQ", "Email / QQ")) + `"></label></div>` +
		`<label class="field"><span>` + esc(tr(lang, "网站简介", "Site description")) + ` <em>` + esc(tr(lang, "可选", "optional")) + `</em></span><textarea name="note" rows="4" maxlength="300" placeholder="` + esc(tr(lang, "一句话介绍你的站点，最多 300 字", "One sentence about your site (max 300 characters)")) + `"></textarea></label>` +
		`<div class="form-foot"><span class="form-hint">` + esc(tr(lang, "提交前请先在自己站点加上本站链接。", "Please add this site's link before submitting.")) + `</span><button class="btn" type="submit">` + esc(tr(lang, "提交申请", "Submit request")) + `</button></div></form></section>` +
		`<aside class="plain-card interact-side"><h3>` + esc(tr(lang, "申请条件", "Requirements")) + `</h3><ul class="tip-list"><li>` + esc(tr(lang, "站点能正常访问，内容以原创或技术分享为主。", "The site is reachable and focuses on original or technical content.")) + `</li><li>` + esc(tr(lang, "已在本站友链或页面显眼位置加上本站链接。", "This site's link is already in your friend links or another prominent place.")) + `</li><li>` + esc(tr(lang, "不接受纯采集、广告站和违法内容站点。", "Scraped, ad-only and illegal-content sites are not accepted.")) + `</li><li>` + esc(tr(lang, "审核通过后会自动显示在友链列表。", "Approved sites appear in the friend-link list automatically.")) + `</li></ul><div class="side-callout"><b>` + esc(tr(lang, "本站信息", "This site")) + `</b><span>` + esc(st["site_title"]) + `</span><code>` + esc(siteURL) + `</code></div><h3>` + esc(tr(lang, "已收录友站", "Listed sites")) + `</h3><div class="friend-mini-list">` + friendList.String() + `</div></aside></div>`
	a.renderFront(w, r, tr(lang, "友链申请", "Link request"), body, st, lang, "apply", "", "", false)
}

func (a *App) submittedPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	kind := r.URL.Query().Get("kind")
	icon, kicker, title, sub, again, againLabel := "✅", "DONE", tr(lang, "提交成功", "Submitted"), tr(lang, "已经收到，谢谢。", "Received. Thank you."), "/", tr(lang, "返回首页", "Back home")
	switch kind {
	case "guestbook":
		icon, kicker, title, sub = "💬", "GUESTBOOK", tr(lang, "留言已提交", "Message submitted"), tr(lang, "谢谢留言，已经展示在留言板。", "Thanks — your message is now on the guestbook.")
		again, againLabel = "/guestbook", tr(lang, "再写一条", "Write another")
	case "apply":
		icon, kicker, title, sub = "🤝", "LINK REQUEST", tr(lang, "友链申请已提交", "Link request submitted"), tr(lang, "站长审核通过后，会自动加入友链。", "It will be added after the owner approves it.")
		again, againLabel = "/apply-link", tr(lang, "再提交一个", "Submit another")
	case "feedback":
		icon, kicker, title, sub = "✉", "FEEDBACK", tr(lang, "反馈已收到", "Feedback received"), tr(lang, "谢谢你的建议，站长会尽快查看。", "Thanks — the owner will review it soon.")
		again, againLabel = "/feedback", tr(lang, "继续反馈", "Send more feedback")
	}
	sec := formBackSeconds(st)
	body := `<section class="done-card"><span class="done-icon">` + icon + `</span><p class="eyebrow">` + kicker + `</p><h1>` + esc(title) + `</h1><p class="done-sub">` + esc(sub) + `</p>`
	if sec > 0 {
		body += `<p class="done-count"><b id="doneCd">` + strconv.Itoa(sec) + `</b> ` + esc(tr(lang, "秒后自动返回首页", "seconds until returning home")) + `</p><div class="done-progress"><i style="animation-duration:` + strconv.Itoa(sec) + `s"></i></div>`
	} else {
		body += `<p class="done-count">` + esc(tr(lang, "不会自动跳转，可点击下方按钮返回", "No automatic redirect; use the button below")) + `</p>`
	}
	body += `<div class="done-actions"><a class="btn" href="/">` + esc(tr(lang, "返回首页", "Back home")) + `</a><a class="btn ghost" href="` + again + `">` + esc(againLabel) + `</a></div></section>`
	if sec > 0 {
		body += `<script>(function(){var n=` + strconv.Itoa(sec) + `;var el=document.getElementById("doneCd");var t=setInterval(function(){n--;if(n<=0){clearInterval(t);location.replace("/");return;}if(el)el.textContent=n;},1000);})();</script>`
	}
	a.renderFront(w, r, title, body, st, lang, "", "", "", true)
}

func formBackSeconds(st Settings) int {
	n, err := strconv.Atoi(strings.TrimSpace(st["form_back_sec"]))
	if err != nil || n < 0 {
		return 5
	}
	if n > 120 {
		return 120
	}
	return n
}

func firstGlyph(s string) string {
	for _, r := range strings.TrimSpace(s) {
		return strings.ToUpper(string(r))
	}
	return "·"
}

func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	errv := r.URL.Query().Get("err")
	msg := ""
	switch errv {
	case "1":
		msg = `<p class="err">` + esc(tr(lang, "用户名或密码错误", "Incorrect username or password")) + `</p>`
	case "2":
		msg = `<p class="err">` + esc(tr(lang, "该账号已被禁用", "This account is disabled")) + `</p>`
	case "3":
		msg = `<p class="err">` + esc(tr(lang, "登录失败次数过多，账号已临时锁定，请稍后再试。", "Too many failed attempts; the account is temporarily locked. Try again later.")) + `</p>`
	case "4":
		msg = `<p class="err">` + esc(tr(lang, "两步验证会话已过期，请重新登录。", "The two-step verification session expired. Please sign in again.")) + `</p>`
	case "5":
		msg = `<p class="err">` + esc(tr(lang, "动态码/恢复码错误次数过多，请重新登录。", "Too many incorrect codes. Please sign in again.")) + `</p>`
	}
	body := `<div class="login-wrap"><div class="login-card"><p class="eyebrow">ADMIN</p><h1>` + esc(tr(lang, "后台登录", "Admin sign in")) + `</h1><p class="meta">` + esc(tr(lang, "IT 运维笔记 · 管理入口", "IT Operations Notes · admin access")) + `</p>` + msg +
		`<form method="post" action="/admin/login" class="stack-form"><input name="username" value="admin" maxlength="40" required placeholder="` + esc(tr(lang, "用户名", "Username")) + `"><input name="password" type="password" required placeholder="` + esc(tr(lang, "密码", "Password")) + `"><button class="btn" type="submit">` + esc(tr(lang, "登录", "Sign in")) + `</button></form><p class="meta"><a href="/">` + esc(tr(lang, "返回首页", "Back home")) + `</a></p>` + adminLangSwitch(lang, "/admin") + `</div></div>`
	a.renderFront(w, r, tr(lang, "后台登录", "Admin sign in"), body, st, lang, "", "", "", true)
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
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nSitemap: %s/sitemap.xml\n", publicBase(a.Cfg))
}

func (a *App) sitemap(w http.ResponseWriter, r *http.Request) {
	posts, err := a.listPublished()
	if err != nil {
		http.Error(w, "500", http.StatusInternalServerError)
		return
	}
	base := publicBase(a.Cfg)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
	b.WriteString(`<url><loc>` + esc(base+"/") + `</loc></url>`)
	for _, p := range posts {
		b.WriteString(`<url><loc>` + esc(base+"/post/"+strconv.FormatInt(p.ID, 10)) + `</loc><lastmod>` + esc(cutDate(p.UpdatedAt)) + `</lastmod></url>`)
	}
	b.WriteString(`</urlset>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func rssDate(v string) string {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, strings.TrimSpace(v), time.Local); err == nil {
			return t.Format(time.RFC1123Z)
		}
	}
	return time.Now().Format(time.RFC1123Z)
}

func (a *App) rss(w http.ResponseWriter, r *http.Request) {
	posts, err := a.postCards("", 20, 0, false)
	if err != nil {
		http.Error(w, "500", http.StatusInternalServerError)
		return
	}
	base := publicBase(a.Cfg)
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>` + esc(getSettings(a.DB)["site_title"]) + `</title><link>` + esc(base+"/") + `</link><description>` + esc(getSettings(a.DB)["site_sub"]) + `</description>`)
	for _, p := range posts {
		link := base + "/post/" + strconv.FormatInt(p.ID, 10)
		b.WriteString(`<item><title>` + esc(p.Title) + `</title><link>` + esc(link) + `</link><guid isPermaLink="true">` + esc(link) + `</guid><pubDate>` + esc(rssDate(p.CreatedAt)) + `</pubDate><description>` + esc(summaryOf(p, 200)) + `</description></item>`)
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

var _ = template.HTML("")
var _ = time.Now
