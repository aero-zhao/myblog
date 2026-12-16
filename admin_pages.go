package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (a *App) adminOverview(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	cat := strings.TrimSpace(r.URL.Query().Get("cat"))
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "all"
	}
	lang := langFromRequest(r)
	sharedIDs := sharedPostIDs(a.DB, u.ID)
	pg, _ := strconv.Atoi(r.URL.Query().Get("pg"))
	if pg < 1 {
		pg = 1
	}
	ps := adminListSize(r)
	if raw := strings.TrimSpace(r.URL.Query().Get("ps")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && validAdminPageSize(n) {
			http.SetCookie(w, &http.Cookie{
				Name:     "myblog_admin_ps",
				Value:    strconv.Itoa(n),
				Path:     "/admin",
				MaxAge:   365 * 24 * 60 * 60,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
		}
	}
	all, _ := a.allPosts()
	needle := strings.ToLower(q)
	var preFiltered []Post
	catCounts := map[string]int{}
	visibleAll := 0
	for _, p := range all {
		if u.Role != "admin" && p.AuthorID != u.ID && !sharedIDs[p.ID] {
			continue
		}
		visibleAll++
		if q != "" {
			hay := strings.ToLower(p.Title + " " + p.Summary + " " + p.Tags + " " + p.Category + " " + p.Author + " " + p.Content + " " + p.ContentMD)
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		switch status {
		case "published":
			if p.Published != 1 {
				continue
			}
		case "draft":
			if p.Published == 1 {
				continue
			}
		case "pending":
			if p.PendingReview != 1 {
				continue
			}
		}
		preFiltered = append(preFiltered, p)
		catCounts[p.Category]++
	}
	filtered := preFiltered
	if cat != "" {
		filtered = nil
		for _, p := range preFiltered {
			if p.Category == cat {
				filtered = append(filtered, p)
			}
		}
	}
	size := ps
	pages := (len(filtered) + size - 1) / size
	if pages < 1 {
		pages = 1
	}
	if pg > pages {
		pg = pages
	}
	start := (pg - 1) * size
	end := start + size
	if end > len(filtered) {
		end = len(filtered)
	}
	var rows strings.Builder
	for _, p := range filtered[start:end] {
		state := `<span class="ustate on">已发布</span>`
		if p.Published != 1 {
			state = `<span class="ustate off">草稿</span>`
		}
		if p.PendingReview == 1 {
			state = `<span class="ufail">待审核</span>`
		}
		authorCell := esc(p.Author)
		if p.AuthorID != u.ID && sharedIDs[p.ID] {
			authorCell += ` <a class="status-badge muted" href="/admin/post?id=` + strconv.FormatInt(p.ID, 10) + `#post-share" title="` + esc(tr(lang, "我以共享编辑身份参与维护", "I maintain this post as a shared editor")) + `">` + esc(tr(lang, "共享", "Shared")) + `</a>`
		}
		rows.WriteString(`<tr><td class="pick"><input type="checkbox" name="ids" value="` + strconv.FormatInt(p.ID, 10) + `"></td><td>` + strconv.FormatInt(p.ID, 10) + `</td><td><a href="/admin/post?id=` + strconv.FormatInt(p.ID, 10) + `">` + esc(p.Title) + `</a></td><td>` + esc(p.Category) + `</td><td>` + authorCell + `</td><td>` + state + `</td><td>` + esc(cutDate(p.CreatedAt)) + `</td><td class="ops"><a class="mini" href="/admin/post?id=` + strconv.FormatInt(p.ID, 10) + `">编辑</a><a class="mini" href="/admin/links?post_id=` + strconv.FormatInt(p.ID, 10) + `">资源</a></td></tr>`)
	}
	if rows.Len() == 0 {
		rows.WriteString(`<tr><td colspan="8" class="meta">暂无文章</td></tr>`)
	}
	var statusHTML strings.Builder
	type sf struct{ k, label, count string }
	var pub, draft, pending int
	for _, p := range all {
		if u.Role != "admin" && p.AuthorID != u.ID && !sharedIDs[p.ID] {
			continue
		}
		if p.Published == 1 {
			pub++
		} else {
			draft++
		}
		if p.PendingReview == 1 {
			pending++
		}
	}
	for _, x := range []sf{{"all", "全部", strconv.Itoa(visibleAll)}, {"published", "已发布", strconv.Itoa(pub)}, {"draft", "草稿", strconv.Itoa(draft)}, {"pending", "待审核", strconv.Itoa(pending)}} {
		on := ""
		if status == x.k {
			on = " on"
		}
		statusHTML.WriteString(`<a class="` + strings.TrimSpace(on) + `" href="` + adminListURL("/admin", x.k, q, ps, 1, cat) + `">` + x.label + ` <b>` + x.count + `</b></a>`)
	}
	type catStat struct {
		name  string
		count int
	}
	var catStats []catStat
	seenCat := map[string]bool{}
	for _, c := range catRows(a.DB, false) {
		catStats = append(catStats, catStat{name: c.Name, count: catCounts[c.Name]})
		seenCat[c.Name] = true
	}
	var extraCats []string
	for name := range catCounts {
		if !seenCat[name] {
			extraCats = append(extraCats, name)
		}
	}
	sort.Strings(extraCats)
	for _, name := range extraCats {
		catStats = append(catStats, catStat{name: name, count: catCounts[name]})
	}
	var catOpts, catChips strings.Builder
	catOpts.WriteString(`<option value="">全部分类</option>`)
	catChips.WriteString(`<a class="` + strings.TrimSpace(map[bool]string{true: "on", false: ""}[cat == ""]) + `" href="` + adminListURL("/admin", status, q, ps, 1) + `">全部分类 <b>` + strconv.Itoa(len(preFiltered)) + `</b></a>`)
	for _, c := range catStats {
		selectedAttr := selected(cat == c.name)
		catOpts.WriteString(`<option value="` + esc(c.name) + `"` + selectedAttr + `>` + esc(c.name) + ` (` + strconv.Itoa(c.count) + `)</option>`)
		on := ""
		if cat == c.name {
			on = " on"
		}
		catChips.WriteString(`<a class="` + strings.TrimSpace(on) + `" href="` + adminListURL("/admin", status, q, ps, 1, c.name) + `">` + esc(c.name) + ` <b>` + strconv.Itoa(c.count) + `</b></a>`)
	}
	var grantOpts strings.Builder
	if u.Role == "admin" {
		grantOpts.WriteString(`<option value="">授权目标账号</option>`)
		for _, x := range allUsers(a.DB) {
			grantOpts.WriteString(`<option value="` + strconv.FormatInt(x.ID, 10) + `">` + esc(userLabel(x)) + `</option>`)
		}
	}
	var pageSizeOpts strings.Builder
	for _, n := range adminPageSizes {
		pageSizeOpts.WriteString(`<option value="` + strconv.Itoa(n) + `"` + selected(ps == n) + `>` + strconv.Itoa(n) + `</option>`)
	}
	mode := "Go 直连"
	if a.Cfg.Mode == "nginx" {
		mode = "Nginx 反代"
	}
	var quick strings.Builder
	quick.WriteString(`<section class="panel quick-panel"><div class="quick-head"><h2>快捷操作</h2><span class="quick-ver">v` + appVersion + ` · ` + mode + `</span></div><div class="quick-grid">`)
	for _, x := range []struct{ href, name, note string }{
		{"/admin/post", "写文章", "Markdown / 标签 / 下载资源"},
		{"/admin/settings", "站点设置", "主题、联系与安全策略"},
		{"/admin/backup", "数据备份", "快照、JSON 导入导出"},
		{"/admin/access", "访问统计", "日志、聚合与黑白名单"},
		{"/admin/manual", "手册中心", "使用、管理与部署说明"},
	} {
		quick.WriteString(`<a class="quick-card" href="` + x.href + `"><b>` + x.name + `</b><span>` + x.note + `</span></a>`)
	}
	if u.Role == "admin" {
		quick.WriteString(`<a class="quick-card" href="/admin/perms"><b>权限总览</b><span>授权关系与账号统计</span></a><a class="quick-card" href="/admin/system"><b>系统服务</b><span>端口、重启、磁盘扩容</span></a><a class="quick-card" href="/admin/logs"><b>运行日志</b><span>日志级别与清理</span></a>`)
	}
	quick.WriteString(`</div></section>`)
	var secWarn []string
	if u.Role == "admin" {
		if a.Cfg.Mode == "direct" {
			secWarn = append(secWarn, "当前是 Go 直连模式，应用端口直接对外；公网部署建议改用 Nginx 反代并启用 HTTPS。")
		}
		var weak int
		for _, x := range allUsers(a.DB) {
			if x.Role == "admin" && checkPW(x.Password, "Admin@12345") {
				weak++
			}
		}
		if weak > 0 {
			secWarn = append(secWarn, "检测到管理员账号仍在使用初始密码，请尽快到“账户安全”修改。")
		}
	}
	var warnHTML strings.Builder
	if len(secWarn) > 0 {
		warnHTML.WriteString(`<section class="sec-warn"><b>安全提醒</b><ul>`)
		for _, x := range secWarn {
			warnHTML.WriteString(`<li>` + esc(x) + `</li>`)
		}
		warnHTML.WriteString(`</ul></section>`)
	}
	body := warnHTML.String() + quick.String() + `<div class="adm-stats"><a class="adm-stat" href="/admin?status=published"><span class="k">已发布</span><b>` + strconv.Itoa(pub) + `</b></a><a class="adm-stat" href="/admin?status=draft"><span class="k">草稿</span><b>` + strconv.Itoa(draft) + `</b></a><a class="adm-stat" href="/admin?status=pending"><span class="k">待审核</span><b>` + strconv.Itoa(pending) + `</b></a><a class="adm-stat" href="/admin/access"><span class="k">今日访问</span><b>` + strconv.Itoa(a.todayAccess()) + `</b></a></div>` +
		`<section class="panel"><h2>文章管理<a class="btn" href="/admin/post">写文章</a><form method="post" action="/admin/autotag" style="display:inline;margin-left:6px" onsubmit="return confirm('给没有标签的文章按内容补标签？已有标签不会被覆盖。')"><button class="btn ghost" type="submit">自动补标签</button></form></h2>` +
		`<div class="adm-status">` + statusHTML.String() + `</div>` +
		`<div class="adm-status adm-catfilter">` + catChips.String() + `</div>` +
		`<form class="adm-search" method="get" action="/admin"><input type="hidden" name="status" value="` + esc(status) + `"><input type="hidden" name="ps" value="` + strconv.Itoa(ps) + `"><select name="cat" aria-label="按分类筛选">` + catOpts.String() + `</select><input type="text" name="q" value="` + esc(q) + `" placeholder="搜索标题、摘要、正文、标签；可先选分类">` + func() string {
		if q == "" && cat == "" {
			return ""
		}
		return `<a class="btn ghost" href="` + adminListURL("/admin", status, "", ps, 1) + `">清除</a>`
	}() + `<button class="btn" type="submit">搜索</button></form>` +
		`<div class="adm-listbar"><div class="adm-bulk"><label class="chk"><input type="checkbox" id="bulkAll">全选</label><button class="btn ghost" type="submit" form="postsBatch" name="act" value="publish">批量发布</button><button class="btn ghost" type="submit" form="postsBatch" name="act" value="draft">批量下架</button><button class="btn ghost" type="submit" form="postsBatch" name="act" value="delete" onclick="return confirm('确定将选中的文章移入回收站？')">移入回收站</button>` + func() string {
		if grantOpts.Len() > 0 {
			return `<select class="grant-pick" form="postsBatch" name="grant_user" aria-label="批量授权目标账号">` + grantOpts.String() + `</select><button class="btn ghost" type="submit" form="postsBatch" name="act" value="grant">批量授权</button>`
		}
		return ""
	}() + `<form class="adm-pagesize" method="get" action="/admin"><input type="hidden" name="status" value="` + esc(status) + `"><input type="hidden" name="q" value="` + esc(q) + `"><input type="hidden" name="cat" value="` + esc(cat) + `"><label for="psSel">每页</label><select id="psSel" name="ps" onchange="this.form.submit()">` + pageSizeOpts.String() + `</select><span>篇</span></form></div></div>` + `<form id="postsBatch" method="post" action="/admin/posts/batch"><div class="adm-table"><table class="tbl"><thead><tr><th class="pick">选</th><th>ID</th><th>标题</th><th>分类</th><th>作者</th><th>状态</th><th>日期</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></form>` +
		`<script>(function(){var a=document.getElementById('bulkAll');if(!a)return;var b=function(){return document.querySelectorAll('input[name=ids]')};var s=function(){var x=b(),n=0;x.forEach(function(e){if(e.checked)n++});a.checked=x.length>0&&n===x.length;a.indeterminate=n>0&&n<x.length};a.addEventListener('change',function(){b().forEach(function(e){e.checked=a.checked});s()});b().forEach(function(e){e.addEventListener('change',s)});s()})();</script>` +
		adminPager("/admin", pg, pages, len(filtered), q, status, ps, cat) + `</section>`
	a.renderAdmin(w, r, u, "概览", "文章、访问与站点状态", "overview", body, r.URL.Query().Get("msg"))
}

func trashRemainText(deletedAt string, days int) string {
	if days <= 0 {
		return "不自动清理"
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", deletedAt, time.Local)
	if err != nil {
		return "-"
	}
	expire := t.AddDate(0, 0, days)
	left := time.Until(expire)
	if left <= 0 {
		return "已到期"
	}
	d := int(left.Hours() / 24)
	if d < 1 {
		return "今天"
	}
	return strconv.Itoa(d) + " 天"
}

func (a *App) adminTrash(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	st := getSettings(a.DB)
	days := trashKeepDays(st)
	rows, err := a.DB.Query(`SELECT id,title,COALESCE(category,''),COALESCE(author,''),COALESCE(deleted_at,'') FROM posts WHERE deleted_at<>'' ORDER BY deleted_at DESC,id DESC`)
	var trs strings.Builder
	n := 0
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var title, category, author, deleted string
			if rows.Scan(&id, &title, &category, &author, &deleted) != nil {
				continue
			}
			n++
			trs.WriteString(`<tr><td>` + strconv.FormatInt(id, 10) + `</td><td>` + esc(title) + `</td><td>` + esc(category) + `</td><td>` + esc(author) + `</td><td>` + esc(deleted) + `</td><td>` + esc(trashRemainText(deleted, days)) + `</td><td class="ops"><form method="post" action="/admin/trash/restore"><input type="hidden" name="id" value="` + strconv.FormatInt(id, 10) + `"><button class="mini" type="submit">恢复</button></form><form method="post" action="/admin/trash/delete" onsubmit="return confirm('永久删除后无法恢复，确定？')"><input type="hidden" name="id" value="` + strconv.FormatInt(id, 10) + `"><button class="mini danger" type="submit">永久删除</button></form></td></tr>`)
		}
	}
	if n == 0 {
		trs.WriteString(`<tr><td colspan="7" class="meta">回收站是空的</td></tr>`)
	}
	keepText := "不自动清理"
	if days > 0 {
		keepText = strconv.Itoa(days) + " 天后自动永久删除"
	}
	body := `<div class="adm-stats sm"><div class="adm-stat"><span>回收站文章</span><b>` + strconv.Itoa(n) + `</b></div><div class="adm-stat"><span>保留策略</span><b style="font-size:15px">` + esc(keepText) + `</b></div></div>` +
		`<section class="panel"><h2>回收站 <span class="adm-hint">删除文章先进入这里，可恢复</span></h2>` +
		`<form method="post" action="/admin/trash/keep" class="form trash-keep"><div class="formrow"><label>自定义保留天数（0 表示永久保留，最多 3650 天）<input name="keep_days" type="number" min="0" max="3650" value="` + strconv.Itoa(days) + `" required></label><button class="btn" type="submit">保存保留策略</button></div></form>` +
		`<p class="meta">删除后先进入回收站；到期任务每 30 分钟检查一次，超过保留天数的文章自动永久删除。修改策略不会立即删除现有文章，只影响后续到期判断。</p>` +
		`<div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>标题</th><th>分类</th><th>作者</th><th>删除时间</th><th>剩余</th><th>操作</th></tr></thead><tbody>` + trs.String() + `</tbody></table></div>` +
		`<form method="post" action="/admin/trash/empty" onsubmit="return confirm('确定永久清空回收站？此操作无法恢复。')" style="margin-top:12px"><button class="btn danger" type="submit">清空回收站</button></form></section>`
	a.renderAdmin(w, r, u, "回收站", "已删除文章可恢复；到期自动清理", "trash", body, r.URL.Query().Get("msg"))
}

func (a *App) allPosts() ([]Post, error) {
	rows, err := a.DB.Query(`SELECT id,title,COALESCE(summary,''),COALESCE(category,'系统'),COALESCE(content,''),COALESCE(content_md,''),COALESCE(content_format,'md'),COALESCE(tags,''),COALESCE(published,1),COALESCE(pending_review,0),COALESCE(created_at,''),COALESCE(updated_at,''),COALESCE(author_id,0),COALESCE(author,'admin') FROM posts WHERE deleted_at='' ORDER BY created_at DESC,id DESC`)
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

func adminPager(base string, page, pages, total int, q, status string, ps int, cat ...string) string {
	if pages <= 1 {
		return `<p class="adm-page-meta">共 ` + strconv.Itoa(total) + ` 篇 · 每页 ` + strconv.Itoa(ps) + ` 篇</p>`
	}
	var b strings.Builder
	b.WriteString(`<nav class="adm-pager">`)
	if page > 1 {
		b.WriteString(`<a class="adm-page-step" href="` + adminListURL(base, status, q, ps, page-1, cat...) + `">← 上一页</a>`)
	} else {
		b.WriteString(`<span class="adm-page-step dis">← 上一页</span>`)
	}
	for p := 1; p <= pages; p++ {
		if pages > 9 && (p < page-2 || p > page+2) && p != 1 && p != pages {
			if p == 2 || p == pages-1 {
				b.WriteString(`<span class="adm-page-gap">…</span>`)
			}
			continue
		}
		if p == page {
			b.WriteString(`<span class="adm-page-cur">` + strconv.Itoa(p) + `</span>`)
		} else {
			b.WriteString(`<a href="` + adminListURL(base, status, q, ps, p, cat...) + `">` + strconv.Itoa(p) + `</a>`)
		}
	}
	if page < pages {
		b.WriteString(`<a class="adm-page-step" href="` + adminListURL(base, status, q, ps, page+1, cat...) + `">下一页 →</a>`)
	} else {
		b.WriteString(`<span class="adm-page-step dis">下一页 →</span>`)
	}
	b.WriteString(`</nav><p class="adm-page-meta">共 ` + strconv.Itoa(total) + ` 篇 · 每页 ` + strconv.Itoa(ps) + ` 篇</p>`)
	return b.String()
}

var adminPageSizes = []int{10, 20, 50, 100}

func validAdminPageSize(n int) bool {
	for _, x := range adminPageSizes {
		if x == n {
			return true
		}
	}
	return false
}

func adminListSize(r *http.Request) int {
	if raw := strings.TrimSpace(r.URL.Query().Get("ps")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && validAdminPageSize(n) {
			return n
		}
	}
	if c, err := r.Cookie("myblog_admin_ps"); err == nil {
		if n, err := strconv.Atoi(c.Value); err == nil && validAdminPageSize(n) {
			return n
		}
	}
	return 20
}

func adminListURL(base, status, q string, ps, page int, cat ...string) string {
	v := url.Values{}
	v.Set("status", status)
	if q != "" {
		v.Set("q", q)
	}
	if len(cat) > 0 && strings.TrimSpace(cat[0]) != "" {
		v.Set("cat", strings.TrimSpace(cat[0]))
	}
	v.Set("ps", strconv.Itoa(ps))
	if page > 1 {
		v.Set("pg", strconv.Itoa(page))
	}
	return base + "?" + v.Encode()
}

func postEditorFields(p Post) (string, string) {
	format := p.ContentFormat
	if p.ID == 0 {
		format = "md"
	} else if format != "md" {
		format = "html"
	}
	content := p.Content
	if format == "md" {
		content = p.ContentMD
		if strings.TrimSpace(content) == "" {
			content = p.Content
		}
	}
	return format, content
}

const defaultPostTemplate = "## 背景\n\n" +
	"说明为什么要做这件事，以及涉及的环境、版本或现象。\n\n" +
	"## 操作步骤\n\n" +
	"1. 第一步：...\n" +
	"2. 第二步：...\n\n" +
	"## 配置示例\n\n" +
	"```bash\n" +
	"# 在这里粘贴命令\n" +
	"```\n\n" +
	"## 验证结果\n\n" +
	"- 执行的命令：`...`\n" +
	"- 预期结果：...\n\n" +
	"## 注意事项\n\n" +
	"- ...\n"

const postEditorGuide = `<div class="editor-guide-body">` +
	`<div class="guide-card"><b>Markdown 常用写法</b><dl class="guide-list">` +
	`<dt>标题</dt><dd><code>## 小节标题</code></dd>` +
	`<dt>步骤</dt><dd><code>1. 第一步</code></dd>` +
	`<dt>列表</dt><dd><code>- 要点</code></dd>` +
	`<dt>加粗</dt><dd><code>**重点内容**</code></dd>` +
	`<dt>行内代码</dt><dd><code>&#96;命令&#96;</code></dd>` +
	`<dt>代码块</dt><dd><code>&#96;&#96;&#96;bash<br>systemctl status nginx<br>&#96;&#96;&#96;</code></dd>` +
	`<dt>链接</dt><dd><code>[说明](https://example.com)</code></dd>` +
	`<dt>图片</dt><dd><code>![图片说明](/static/uploads/xxx.png)</code></dd>` +
	`<dt>视频</dt><dd><code>&lt;video controls preload="metadata" src="/static/uploads/xxx.mp4"&gt;&lt;/video&gt;</code></dd>` +
	`<dt>外站视频</dt><dd><code>&lt;iframe src="https://player.bilibili.com/player.html?bvid=BV1xx411c7mD"&gt;&lt;/iframe&gt;</code></dd>` +
	`</dl></div>` +
	`<div class="guide-card"><b>推荐正文结构</b><p class="guide-path">背景 → 操作步骤 → 配置示例 → 验证结果 → 注意事项</p><ul>` +
	`<li>标题从 <code>##</code> 开始，页面标题已由上方「标题」字段生成。</li>` +
	`<li>命令行、配置和报错放进代码块，并标明语言（bash、yaml、json 等）。</li>` +
	`<li>图片和视频不用手写地址：用正文框上方的「插入图片」「上传视频」按钮，选完文件自动插到光标处。</li>` +
	`<li>也可以把图片、视频直接拖进正文框，或复制截图后在框里粘贴。</li>` +
	`<li>B 站视频点「视频地址」贴链接，会自动换成官方播放器；只接受 B 站、YouTube、Vimeo 的嵌入地址。</li>` +
	`<li>切换到 HTML 时只粘贴可信内容，不要包含 <code>&lt;script&gt;</code>。</li>` +
	`</ul></div>` +
	`</div>`

func (a *App) adminPostEdit(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	var p Post
	p.Published = 1
	p.Category = "系统"
	p.CreatedAt = time.Now().Format("2006-01-02 15:04")
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if id > 0 {
		x, err := findPost(a.DB, id)
		if err != nil {
			http.Redirect(w, r, "/admin?msg="+urlq("文章不存在"), http.StatusSeeOther)
			return
		}
		if !a.canEditPost(u, x) {
			http.Redirect(w, r, "/admin?msg="+urlq("无权编辑这篇文章"), http.StatusSeeOther)
			return
		}
		p = *x
	}
	var catOpts strings.Builder
	for _, c := range catRows(a.DB, true) {
		sel := ""
		if c.Name == p.Category {
			sel = " selected"
		}
		catOpts.WriteString(`<option value="` + esc(c.Name) + `"` + sel + `>` + esc(c.Name) + `</option>`)
	}
	links := postLinks(a.DB, p.ID, false)
	st := getSettings(a.DB)
	var dlRows strings.Builder
	if len(links) == 0 {
		links = []Link{{}}
	}
	for i, l := range links {
		dlRows.WriteString(`<div class="dlrow"><div class="dlrow-top"><div class="dlrow-no">下载项 ` + strconv.Itoa(i+1) + `</div><button type="button" class="mini danger dlrow-del">删除本行</button></div><div class="formrow"><label>名称<input name="dl_name" value="` + esc(l.Name) + `"></label><label>网盘` + dlProviderSelect(st, l.Provider) + `</label><label>链接<input name="dl_url" value="` + esc(l.URL) + `"></label><label>提取码<input name="dl_code" value="` + esc(l.Code) + `"></label><label>备注<input name="dl_note" value="` + esc(l.Note) + `"></label><label>排序<input name="dl_sort" type="number" value="` + strconv.Itoa(l.Sort) + `"></label><label class="chk"><input type="checkbox" name="dl_enabled" value="1"` + checked(l.Enabled == 1) + `>启用</label></div></div>`)
	}
	editID := ""
	if p.ID > 0 {
		editID = strconv.FormatInt(p.ID, 10)
	}
	editFormat, editContent := postEditorFields(p)
	if p.ID == 0 && strings.TrimSpace(editContent) == "" {
		editContent = defaultPostTemplate
	}
	guideOpen := ""
	if p.ID == 0 {
		guideOpen = " open"
	}
	// 编辑已有文章时，在保存按钮旁给出共享编辑的入口（面板在页面底部，容易被长正文挡住）。
	shareLink := ""
	if p.ID > 0 {
		shareLink = ` <a class="mini" href="#post-share">` + esc(tr(langFromRequest(r), "共享编辑", "Shared editing")) + `（` + strconv.Itoa(len(postGrants(a.DB, p.ID))) + `）</a>`
	}
	body := `<form method="post" action="/admin/post/save" class="panel form"><input type="hidden" name="id" value="` + editID + `">` +
		`<div class="formrow"><label>标题<input name="title" value="` + esc(p.Title) + `" required maxlength="200"></label><label>分类<select name="category">` + catOpts.String() + `</select></label><label>发布日期<input name="created_at" value="` + esc(p.CreatedAt) + `" placeholder="2026-11-30 10:00"></label></div>` +
		`<label>摘要<textarea name="summary" rows="2" maxlength="300">` + esc(p.Summary) + `</textarea></label>` +
		`<label>标签<input name="tags" value="` + esc(p.Tags) + `" placeholder="用逗号分隔"></label>` +
		`<label>正文格式<select name="content_format"><option value="md"` + selIf(editFormat == "md") + `>Markdown（推荐）</option><option value="html"` + selIf(editFormat == "html") + `>HTML</option></select></label>` +
		`<details class="editor-guide"` + guideOpen + `><summary><span><b>正文格式规范</b><i>Markdown 常用写法与推荐结构</i></span><u>展开 / 收起</u></summary>` + postEditorGuide + `</details>` +
		`<div class="ed-wrap"><div class="ed-tools"><b>正文</b><button type="button" class="ed-btn" data-ed="img">插入图片</button><button type="button" class="ed-btn" data-ed="video">上传视频</button><button type="button" class="ed-btn" data-ed="url">视频地址</button><span class="ed-tip">也可把文件拖进正文框，或粘贴截图</span></div><label><textarea id="edContent" name="content" rows="22" class="code-editor" placeholder="Markdown：## 标题、1. 步骤、代码块、- 列表；新文章已填入默认模板，可直接替换。">` + esc(editContent) + `</textarea></label><p class="ed-msg" id="edMsg" aria-live="polite"></p><input type="file" id="edPickImg" accept="image/png,image/jpeg,image/gif,image/webp" hidden><input type="file" id="edPickVideo" accept="video/mp4,video/quicktime,video/webm" hidden></div>` +
		`<div class="chk"><label><input type="checkbox" name="published" value="1"` + checked(p.Published == 1) + `>发布</label></div>` +
		`<h3>下载资源</h3><div id="dlRows">` + dlRows.String() + `</div><button type="button" class="mini" id="dlAdd">+ 添加下载项</button>` +
		`<div style="margin-top:16px"><button class="btn" type="submit">保存文章</button> <a class="mini" href="/admin">返回列表</a>` + shareLink + `</div></form>` +
		`<script>(function(){var rows=document.getElementById("dlRows"),add=document.getElementById("dlAdd");if(!rows||!add)return;function clr(r){r.querySelectorAll("input").forEach(function(x){if(x.type==="checkbox")x.checked=false;else x.value="";});r.querySelectorAll("select").forEach(function(x){x.selectedIndex=0;});}function ren(){var rs=rows.querySelectorAll(".dlrow");rs.forEach(function(r,i){var no=r.querySelector(".dlrow-no");if(no)no.textContent="下载项 "+(i+1);var del=r.querySelector(".dlrow-del");if(del)del.textContent=rs.length>1?"删除本行":"清空本行";});}add.onclick=function(){var f=rows.querySelector(".dlrow");if(!f)return;var r=f.cloneNode(true);clr(r);rows.appendChild(r);ren();};rows.addEventListener("click",function(e){var b=e.target.closest?e.target.closest(".dlrow-del"):null;if(!b)return;var r=b.closest(".dlrow");if(!r)return;var rs=rows.querySelectorAll(".dlrow");if(rs.length>1){r.remove();}else{clr(r);}ren();});})();</script>`
	body += postEditorMediaScript
	_ = p
	_ = id
	if p.ID > 0 {
		body += a.postShareHTML(&p, u, langFromRequest(r))
	}
	pageTitle, pageSub := "编辑文章", "支持 Markdown、标签与多条下载资源"
	if p.ID == 0 {
		pageTitle, pageSub = "写新文章", "正文已填入默认模板，按格式规范替换即可"
	}
	a.renderAdmin(w, r, u, pageTitle, pageSub, "post", body, r.URL.Query().Get("msg"))
}

func dlProviderSelect(st Settings, current string) string {
	cur := strings.TrimSpace(current)
	var b strings.Builder
	b.WriteString(`<select name="dl_provider"><option value=""`)
	if cur == "" {
		b.WriteString(` selected`)
	}
	b.WriteString(`>请选择网盘</option>`)
	found := false
	for _, name := range providerNames(st) {
		sel := ""
		if name == cur {
			sel = " selected"
			found = true
		}
		b.WriteString(`<option value="` + esc(name) + `"` + sel + `>` + esc(name) + `</option>`)
	}
	if cur != "" && !found {
		b.WriteString(`<option value="` + esc(cur) + `" selected>` + esc(cur) + `</option>`)
	}
	b.WriteString(`</select>`)
	return b.String()
}

func checked(v bool) string {
	if v {
		return " checked"
	}
	return ""
}

func selIf(v bool) string {
	if v {
		return " selected"
	}
	return ""
}

func (a *App) adminLinks(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	postID, _ := strconv.ParseInt(r.URL.Query().Get("post_id"), 10, 64)
	var title string
	if postID > 0 {
		p, err := findPost(a.DB, postID)
		if err == nil {
			if !a.canEditPost(u, p) {
				http.Redirect(w, r, "/admin?msg="+urlq("无权管理这篇文章的资源"), http.StatusSeeOther)
				return
			}
			title = p.Title
		}
	}
	links := postLinks(a.DB, postID, false)
	var rows strings.Builder
	for _, l := range links {
		rows.WriteString(`<tr><td>` + esc(l.Name) + `</td><td>` + esc(l.Provider) + `</td><td class="urlcell">` + esc(l.URL) + `</td><td>` + esc(l.Code) + `</td><td>` + strconv.Itoa(l.Sort) + `</td><td>` + map[bool]string{true: "启用", false: "停用"}[l.Enabled == 1] + `</td><td class="ops"><form method="post" action="/admin/link/toggle"><input type="hidden" name="id" value="` + strconv.FormatInt(l.ID, 10) + `"><input type="hidden" name="post_id" value="` + strconv.FormatInt(postID, 10) + `"><button class="mini" type="submit">切换</button></form><form method="post" action="/admin/link/delete"><input type="hidden" name="id" value="` + strconv.FormatInt(l.ID, 10) + `"><input type="hidden" name="post_id" value="` + strconv.FormatInt(postID, 10) + `"><button class="mini danger" type="submit" onclick="return confirm('删除？')">删除</button></form></td></tr>`)
	}
	if rows.Len() == 0 {
		rows.WriteString(`<tr><td colspan="7" class="meta">暂无下载资源</td></tr>`)
	}
	body := `<section class="panel"><h2>资源列表：` + esc(title) + `</h2><p class="meta">文章 ID ` + strconv.FormatInt(postID, 10) + ` · <a href="/admin/post?id=` + strconv.FormatInt(postID, 10) + `">返回编辑</a></p><div class="adm-table"><table class="tbl"><thead><tr><th>名称</th><th>网盘</th><th>链接</th><th>提取码</th><th>排序</th><th>状态</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>新增资源</h2><form method="post" action="/admin/link/save"><input type="hidden" name="post_id" value="` + strconv.FormatInt(postID, 10) + `"><div class="formrow"><label>名称<input name="name" required></label><label>网盘<input name="provider"></label><label>链接<input name="url"></label><label>提取码<input name="code"></label><label>备注<input name="note"></label><label>排序<input type="number" name="sort" value="1"></label></div><button class="btn" type="submit">新增</button></form></section>`
	a.renderAdmin(w, r, u, "下载资源", "为文章挂载网盘下载项", "links", body, r.URL.Query().Get("msg"))
}

func (a *App) adminCats(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	cats := catRows(a.DB, false)
	all, _ := a.allPosts()
	catCounts := map[string]int{}
	for _, p := range all {
		catCounts[p.Category]++
	}
	ps := adminListSize(r)
	var rows strings.Builder
	for _, c := range cats {
		rows.WriteString(`<tr><td>` + strconv.FormatInt(c.ID, 10) + `</td><td>` + esc(c.Name) + `</td><td><a href="` + adminListURL("/admin", "all", "", ps, 1, c.Name) + `" title="查看该分类全部文章">` + strconv.Itoa(catCounts[c.Name]) + ` 篇</a></td><td>` + esc(c.Desc) + `</td><td>` + strconv.Itoa(c.Sort) + `</td><td>` + map[bool]string{true: "启用", false: "停用"}[c.Enabled == 1] + `</td><td class="ops"><form method="post" action="/admin/cats/save"><input type="hidden" name="id" value="` + strconv.FormatInt(c.ID, 10) + `"><button class="mini" name="act" value="toggle">切换</button></form><form method="post" action="/admin/cats/save"><input type="hidden" name="id" value="` + strconv.FormatInt(c.ID, 10) + `"><button class="mini danger" name="act" value="delete" onclick="return confirm('删除分类？')">删除</button></form></td></tr>`)
	}
	body := `<section class="panel"><h2>分类列表</h2><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>名称</th><th>文章</th><th>描述</th><th>排序</th><th>状态</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>新增 / 编辑分类</h2><form method="post" action="/admin/cats/save"><div class="formrow"><label>名称<input name="name" required></label><label>描述<input name="desc"></label><label>排序<input type="number" name="sort" value="0"></label></div><button class="btn" type="submit">保存</button></form></section>`
	a.renderAdmin(w, r, u, "分类管理", "前台左侧分类与文章归档", "cats", body, r.URL.Query().Get("msg"))
}

func (a *App) adminFriends(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	fs := friendsAll(a.DB, false)
	var rows strings.Builder
	for _, f := range fs {
		rows.WriteString(`<tr><td>` + esc(f.Name) + `</td><td class="urlcell">` + esc(f.URL) + `</td><td>` + esc(f.Note) + `</td><td>` + strconv.Itoa(f.Sort) + `</td><td>` + map[bool]string{true: "显示", false: "隐藏"}[f.Enabled == 1] + `</td><td class="ops"><form method="post" action="/admin/friend/toggle"><input type="hidden" name="id" value="` + strconv.FormatInt(f.ID, 10) + `"><button class="mini" type="submit">切换</button></form><form method="post" action="/admin/friend/delete"><input type="hidden" name="id" value="` + strconv.FormatInt(f.ID, 10) + `"><button class="mini danger" type="submit" onclick="return confirm('删除？')">删除</button></form></td></tr>`)
	}
	body := `<section class="panel"><h2>友情链接</h2><div class="adm-table"><table class="tbl"><thead><tr><th>名称</th><th>网址</th><th>备注</th><th>排序</th><th>状态</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>新增友链</h2><form method="post" action="/admin/friend/save" enctype="multipart/form-data"><div class="formrow"><label>名称<input name="name" required></label><label>网址<input name="url" required></label><label>备注<input name="note"></label><label>排序<input type="number" name="sort" value="0"></label><label>Logo 上传<input type="file" name="logo_file" accept="image/*"></label><label>Logo 外链<input name="logo"></label></div><button class="btn" type="submit">保存</button></form></section>`
	a.renderAdmin(w, r, u, "友链管理", "右上角友链下拉与友链申请", "friends", body, r.URL.Query().Get("msg"))
}

func (a *App) adminFeedback(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	only := r.URL.Query().Get("only")
	q := "SELECT id,kind,content,contact,page,ip,ua,created_at,handled FROM feedback"
	if only == "pending" {
		q += " WHERE handled=0"
	}
	q += " ORDER BY id DESC LIMIT 200"
	rows, _ := a.DB.Query(q)
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var x Feedback
			if rows.Scan(&x.ID, &x.Kind, &x.Content, &x.Contact, &x.Page, &x.IP, &x.UA, &x.CreatedAt, &x.Handled) == nil {
				list.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td>` + esc(x.Kind) + `</td><td class="fbcell">` + esc(x.Content) + `</td><td>` + esc(x.Contact) + `</td><td>` + esc(x.Page) + `</td><td>` + esc(x.IP) + `</td><td>` + esc(cutDate(x.CreatedAt)) + `</td><td class="ops"><form method="post" action="/admin/feedback/handle"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini">` + map[bool]string{true: "标为未处理", false: "标为已处理"}[x.Handled == 1] + `</button></form><form method="post" action="/admin/feedback/delete"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini danger" onclick="return confirm('删除？')">删除</button></form></td></tr>`)
			}
		}
		rows.Close()
	}
	body := `<section class="panel"><h2>反馈建议</h2><div class="adm-status"><a href="/admin/feedback" class="` + map[bool]string{true: "on", false: ""}[only == ""] + `">全部</a><a href="/admin/feedback?only=pending" class="` + map[bool]string{true: "on", false: ""}[only == "pending"] + `">待处理</a></div><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>类型</th><th>内容</th><th>联系方式</th><th>来源</th><th>IP</th><th>时间</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section>`
	a.renderAdmin(w, r, u, "反馈建议", "访客提交的问题与建议", "feedback", body, r.URL.Query().Get("msg"))
}

func (a *App) adminGuestbook(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	only := r.URL.Query().Get("only")
	q := "SELECT id,name,contact,content,ip,ip_region,ua,created_at,visible FROM guestbook"
	if only == "hidden" {
		q += " WHERE visible=0"
	}
	q += " ORDER BY id DESC LIMIT 200"
	rows, _ := a.DB.Query(q)
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var x Guestbook
			if rows.Scan(&x.ID, &x.Name, &x.Contact, &x.Content, &x.IP, &x.IPRegion, &x.UA, &x.CreatedAt, &x.Visible) == nil {
				list.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td>` + esc(x.Name) + `</td><td class="fbcell">` + esc(x.Content) + `</td><td>` + esc(x.Contact) + `</td><td>` + esc(x.IP) + `</td><td class="region-cell">` + esc(adminIPRegionLang(x.IPRegion, lang)) + `</td><td>` + esc(cutDate(x.CreatedAt)) + `</td><td>` + map[bool]string{true: "显示", false: "隐藏"}[x.Visible == 1] + `</td><td class="ops"><form method="post" action="/admin/guestbook/toggle"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini">切换</button></form><form method="post" action="/admin/guestbook/delete"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini danger" onclick="return confirm('删除？')">删除</button></form></td></tr>`)
			}
		}
		rows.Close()
	}
	body := `<section class="panel"><h2>留言板</h2><div class="adm-status"><a href="/admin/guestbook" class="` + map[bool]string{true: "on", false: ""}[only == ""] + `">全部</a><a href="/admin/guestbook?only=hidden" class="` + map[bool]string{true: "on", false: ""}[only == "hidden"] + `">已隐藏</a></div><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>昵称</th><th>内容</th><th>联系方式</th><th>IP</th><th>属地</th><th>时间</th><th>状态</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section>`
	a.renderAdmin(w, r, u, "留言板", "访客留言与联系方式", "guestbook", body, r.URL.Query().Get("msg"))
}

// adminComments 是文章评论的审核页：按状态筛选、逐条通过/驳回/删除，支持批量操作。
func (a *App) adminComments(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	only := r.URL.Query().Get("only")
	where := ""
	args := []any{}
	switch only {
	case "pending", "approved", "spam":
		where = " WHERE c.status=?"
		args = append(args, only)
	}
	q := "SELECT c.id,c.post_id,c.parent_id,c.name,c.email,c.content,c.ip,c.ip_region,c.created_at,c.status,IFNULL(p.title,'') FROM comments c LEFT JOIN posts p ON p.id=c.post_id" + where + " ORDER BY c.id DESC LIMIT 200"
	rows, _ := a.DB.Query(q, args...)
	var list strings.Builder
	n := 0
	if rows != nil {
		for rows.Next() {
			var x Comment
			var title string
			if rows.Scan(&x.ID, &x.PostID, &x.ParentID, &x.Name, &x.Email, &x.Content, &x.IP, &x.IPRegion, &x.CreatedAt, &x.Status, &title) != nil {
				continue
			}
			n++
			reply := ""
			if x.ParentID != 0 {
				reply = ` <span class="mini-tag">` + esc(tr(lang, "回复", "reply")) + ` #` + strconv.FormatInt(x.ParentID, 10) + `</span>`
			}
			postLink := `<a href="/post/` + strconv.FormatInt(x.PostID, 10) + `" target="_blank">` + esc(firstNonEmpty(title, tr(lang, "（文章已删除）", "(deleted post)"))) + `</a>`
			ops := ""
			if x.Status != commentApproved {
				ops += `<form method="post" action="/admin/comments/act"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="approve"><input type="hidden" name="only" value="` + esc(only) + `"><button class="mini">` + esc(tr(lang, "通过", "Approve")) + `</button></form>`
			}
			if x.Status != commentSpam {
				ops += `<form method="post" action="/admin/comments/act"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="spam"><input type="hidden" name="only" value="` + esc(only) + `"><button class="mini">` + esc(tr(lang, "驳回", "Reject")) + `</button></form>`
			}
			ops += `<form method="post" action="/admin/comments/act"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="delete"><input type="hidden" name="only" value="` + esc(only) + `"><button class="mini danger" onclick="return confirm('` + esc(tr(lang, "删除这条评论及其回复？", "Delete this comment and its replies?")) + `')">` + esc(tr(lang, "删除", "Delete")) + `</button></form>`
			list.WriteString(`<tr><td class="pick"><input type="checkbox" name="ids" value="` + strconv.FormatInt(x.ID, 10) + `" form="cmt-bulk"></td><td>` + strconv.FormatInt(x.ID, 10) + `</td><td class="cmt-name"><b>` + esc(x.Name) + `</b><i>` + postLink + `</i></td><td class="cmt-cell">` + commentTextBox(x.Content) + reply + `</td><td class="cmt-ip">` + esc(x.IP) + `<i>` + esc(adminIPRegionLang(x.IPRegion, lang)) + `</i></td><td class="cmt-time">` + esc(cutDate(x.CreatedAt)) + `</td><td><span class="cmt-state ` + x.Status + `">` + esc(commentStatusLabel(lang, x.Status)) + `</span></td><td class="ops">` + ops + `</td></tr>`)
		}
		rows.Close()
	}
	if n == 0 {
		list.WriteString(`<tr><td colspan="8" class="empty-row">` + esc(tr(lang, "没有符合条件的评论", "No comments match this filter")) + `</td></tr>`)
	}
	pending := pendingCommentCount(a.DB)
	tabs := `<div class="adm-status"><a href="/admin/comments" class="` + map[bool]string{true: "on", false: ""}[only == ""] + `">` + esc(tr(lang, "全部", "All")) + `</a><a href="/admin/comments?only=pending" class="` + map[bool]string{true: "on", false: ""}[only == "pending"] + `">` + esc(tr(lang, "待审核", "Pending")) + ` (` + strconv.Itoa(pending) + `)</a><a href="/admin/comments?only=approved" class="` + map[bool]string{true: "on", false: ""}[only == "approved"] + `">` + esc(tr(lang, "已通过", "Approved")) + `</a><a href="/admin/comments?only=spam" class="` + map[bool]string{true: "on", false: ""}[only == "spam"] + `">` + esc(tr(lang, "已驳回", "Rejected")) + `</a></div>`
	toolbar := `<form id="cmt-bulk" method="post" action="/admin/comments/bulk" class="bulk-row"><input type="hidden" name="only" value="` + esc(only) + `"><span class="meta">` + esc(tr(lang, "勾选后批量处理：", "Select rows, then:")) + `</span><button class="mini" name="act" value="approve">` + esc(tr(lang, "批量通过", "Approve selected")) + `</button><button class="mini" name="act" value="spam">` + esc(tr(lang, "批量驳回", "Reject selected")) + `</button><button class="mini danger" name="act" value="delete" onclick="return confirm('` + esc(tr(lang, "删除所选评论及其回复？", "Delete the selected comments and their replies?")) + `')">` + esc(tr(lang, "批量删除", "Delete selected")) + `</button></form>`
	body := `<section class="panel"><h2>` + esc(tr(lang, "评论审核", "Comment review")) + `</h2>` + tabs + toolbar +
		`<div class="adm-table"><table class="tbl cmt-tbl"><thead><tr><th class="pick"></th><th>ID</th><th>` + esc(tr(lang, "昵称 / 文章", "Name / Post")) + `</th><th>` + esc(tr(lang, "评论内容", "Comment")) + `</th><th>IP / ` + esc(tr(lang, "属地", "Region")) + `</th><th>` + esc(tr(lang, "时间", "Time")) + `</th><th>` + esc(tr(lang, "状态", "Status")) + `</th><th>` + esc(tr(lang, "操作", "Actions")) + `</th></tr></thead><tbody>` + list.String() + `</tbody></table></div>` +
		`<p class="meta">` + esc(tr(lang, "「先审后发」在站点设置里控制：开启时新评论默认待审核，关闭时直接显示、事后仍可驳回。删除评论会连带删除它的回复。", "Review-before-publish is a site setting: when on, new comments wait for approval; when off they appear immediately and can still be rejected later. Deleting a comment also removes its replies.")) + `</p></section>`
	a.renderAdmin(w, r, u, "评论审核", "文章评论的通过、驳回与删除", "comments", body, r.URL.Query().Get("msg"))
}

func (a *App) adminLinkApps(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	q := "SELECT id,name,url,logo,note,contact,ip,ua,created_at,status FROM link_apps"
	if status != "" && status != "all" {
		q += " WHERE status=?"
	}
	q += " ORDER BY id DESC LIMIT 200"
	var rows *sql.Rows
	var err error
	if status != "" && status != "all" {
		rows, err = a.DB.Query(q, status)
	} else {
		rows, err = a.DB.Query(q)
	}
	var list strings.Builder
	if err == nil && rows != nil {
		for rows.Next() {
			var x LinkApp
			if rows.Scan(&x.ID, &x.Name, &x.URL, &x.Logo, &x.Note, &x.Contact, &x.IP, &x.UA, &x.CreatedAt, &x.Status) == nil {
				label, class := linkAppStatus(x.Status)
				list.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td>` + esc(x.Name) + `</td><td class="urlcell">` + esc(x.URL) + `</td><td>` + esc(x.Note) + `</td><td>` + esc(x.Contact) + `</td><td><span class="status-badge ` + class + `">` + label + `</span></td><td class="ops">` + linkAppOps(x) + `</td></tr>`)
			}
		}
		rows.Close()
	}
	body := `<section class="panel"><h2>友链申请</h2><div class="adm-status"><a href="/admin/link-apps" class="` + map[bool]string{true: "on", false: ""}[status == "" || status == "all"] + `">全部</a><a href="/admin/link-apps?status=pending" class="` + map[bool]string{true: "on", false: ""}[status == "pending"] + `">待审核</a><a href="/admin/link-apps?status=approved" class="` + map[bool]string{true: "on", false: ""}[status == "approved"] + `">已通过</a><a href="/admin/link-apps?status=rejected" class="` + map[bool]string{true: "on", false: ""}[status == "rejected"] + `">已拒绝</a></div><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>名称</th><th>网址</th><th>简介</th><th>联系方式</th><th>状态</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section>`
	a.renderAdmin(w, r, u, "友链申请", "审核通过的申请会自动加入友链", "linkapps", body, r.URL.Query().Get("msg"))
}

func linkAppStatus(s string) (string, string) {
	switch s {
	case "approved":
		return "已通过", "ok"
	case "rejected":
		return "已拒绝", "bad"
	case "pending":
		return "待审核", "wait"
	default:
		return "未知", "muted"
	}
}

func linkAppOps(x LinkApp) string {
	id := strconv.FormatInt(x.ID, 10)
	var act strings.Builder
	switch x.Status {
	case "pending":
		act.WriteString(`<form method="post" action="/admin/link-app/act"><input type="hidden" name="id" value="` + id + `"><button class="mini" name="act" value="approve">通过</button><button class="mini" name="act" value="reject">拒绝</button></form>`)
	case "approved":
		act.WriteString(`<form method="post" action="/admin/link-app/act"><input type="hidden" name="id" value="` + id + `"><button class="mini" name="act" value="reject" onclick="return confirm('撤回后将从友链中隐藏，确认？')">撤回</button></form>`)
	case "rejected":
		act.WriteString(`<form method="post" action="/admin/link-app/act"><input type="hidden" name="id" value="` + id + `"><button class="mini" name="act" value="approve">重新通过</button></form>`)
	}
	confirmText := "删除这条申请？"
	if x.Status == "approved" {
		confirmText = "删除记录并移除对应友链？"
	}
	act.WriteString(`<form method="post" action="/admin/link-app/delete"><input type="hidden" name="id" value="` + id + `"><button class="mini danger" onclick="return confirm('` + confirmText + `')">删除</button></form>`)
	return act.String()
}

func (a *App) adminUsers(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	rows, _ := a.DB.Query("SELECT id,username,COALESCE(realname,''),COALESCE(role,'editor'),COALESCE(enabled,1),COALESCE(need_review,0),COALESCE(group_id,0),COALESCE(created_at,''),COALESCE(last_login,''),COALESCE(failed_count,0),COALESCE(locked_until,0),COALESCE(must_change_password,0),COALESCE(totp_enabled,0),COALESCE(totp_secret,'') FROM users ORDER BY id")
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var x User
			if rows.Scan(&x.ID, &x.Username, &x.Realname, &x.Role, &x.Enabled, &x.NeedReview, &x.GroupID, &x.CreatedAt, &x.LastLogin, &x.FailedCount, &x.LockedUntil, &x.MustChangePass, &x.TOTPEnabled, &x.TOTPSecret) == nil {
				state := `<span class="ustate on">启用</span>`
				if x.Enabled != 1 {
					state = `<span class="ustate off">禁用</span>`
				}
				tfa := `<span class="ustate off">未绑定</span>`
				reset := ""
				if x.TOTPEnabled == 1 {
					tfa = `<span class="ustate on">已绑定</span>`
				}
				if x.TOTPEnabled == 1 || strings.TrimSpace(x.TOTPSecret) != "" {
					reset = `<form method="post" action="/admin/users/2fa/reset"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini" onclick="return confirm('重置后该账号的 FreeOTP 与恢复码立即失效，需要重新绑定，确定？')">重置2FA</button></form>`
				}
				must := ""
				if x.MustChangePass == 1 {
					must = `<br><span class="meta">待首次改密</span>`
				}
				list.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td><b class="u-name">` + esc(x.Username) + `</b>` + must + `<br><span class="meta">` + esc(x.Realname) + `</span></td><td>` + map[string]string{"admin": "管理员", "editor": "编辑"}[x.Role] + `</td><td>` + state + `</td><td>` + map[bool]string{true: "需要", false: "免审"}[x.NeedReview == 1] + `</td><td>` + tfa + `</td><td>` + esc(x.LastLogin) + `</td><td class="u-actions"><form method="post" action="/admin/users/save"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="toggle"><button class="mini">切换状态</button></form><form method="post" action="/admin/users/save"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="delete"><button class="mini danger" onclick="return confirm('删除用户？')">删除</button></form>` + reset + `</td></tr>`)
			}
		}
		rows.Close()
	}
	groups := groupsAll(a.DB)
	var groupOpts strings.Builder
	groupOpts.WriteString(`<option value="0">未分组</option>`)
	for _, g := range groups {
		groupOpts.WriteString(`<option value="` + strconv.FormatInt(g.ID, 10) + `">` + esc(g.Name) + `</option>`)
	}
	policy := stValue(a, "twofa_policy", "off")
	pwd := loadPasswordPolicy(getSettings(a.DB))
	var policyOpts strings.Builder
	for _, x := range []struct{ v, label string }{{"off", "不强制（账号可自愿绑定）"}, {"admin", "所有管理员必须绑定"}, {"all", "所有后台账号必须绑定"}} {
		sel := ""
		if policy == x.v {
			sel = " selected"
		}
		policyOpts.WriteString(`<option value="` + x.v + `"` + sel + `>` + x.label + `</option>`)
	}
	chk := func(name, label string, on bool) string {
		checked := ""
		if on {
			checked = " checked"
		}
		return `<label class="chk"><input type="checkbox" name="` + name + `" value="1"` + checked + `>` + label + `</label>`
	}
	pwdOpts := chk("pwd_req_upper", "必须包含大写字母", pwd.RequireUpper) +
		chk("pwd_req_lower", "必须包含小写字母", pwd.RequireLower) +
		chk("pwd_req_digit", "必须包含数字", pwd.RequireDigit) +
		chk("pwd_req_special", "必须包含特殊字符", pwd.RequireSpecial) +
		chk("pwd_forbid_name", "禁止包含用户名", pwd.ForbidUsername) +
		chk("pwd_forbid_common", "禁止常见弱密码片段", pwd.ForbidCommonWords)
	body := `<section class="panel"><h2>用户列表</h2><div class="adm-table"><table class="tbl user-tbl"><thead><tr><th>ID</th><th>用户名</th><th>角色</th><th>状态</th><th>审核</th><th>双因素</th><th>最近登录</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>新增 / 编辑用户 <span class="adm-hint">` + esc(pwd.Description()) + `</span></h2><form method="post" action="/admin/users/save"><div class="formrow"><label>用户 ID<input name="id" placeholder="新增留空"></label><label>用户名<input name="username" required></label><label>显示名<input name="realname"></label><label>密码<input name="password" type="password" minlength="` + strconv.Itoa(pwd.MinLen) + `" maxlength="` + strconv.Itoa(passwordPolicyMaxLen) + `" autocomplete="new-password" placeholder="新增必填；编辑留空不改"></label><label>角色<select name="role"><option value="editor">编辑</option><option value="admin">管理员</option></select></label><label>用户组<select name="group_id">` + groupOpts.String() + `</select></label></div><label class="chk"><input type="checkbox" name="enabled" value="1" checked>启用</label><label class="chk"><input type="checkbox" name="need_review" value="1">需要投稿审核</label><p class="meta">新增账号、管理员重置密码后，该账号首次登录必须先修改密码；新密码按当前策略校验，可在下方调整。</p><button class="btn" type="submit">保存用户</button></form></section>` +
		`<section class="panel form"><h2>密码策略 <span class="adm-hint">对新建、重置与自助改密生效</span></h2><form method="post" action="/admin/users/pwd-policy"><div class="formrow"><label>最小长度（8–64 位）<input name="pwd_min_len" type="number" min="8" max="64" value="` + strconv.Itoa(pwd.MinLen) + `" required></label><button class="btn" type="submit">保存密码策略</button></div><div class="pwd-policy-opts">` + pwdOpts + `</div><p class="meta">当前规则：` + esc(pwd.Description()) + `。修改后立即生效，不追溯已有密码。</p></form></section>` +
		`<section class="panel form"><h2>FreeOTP 双因素策略</h2><form method="post" action="/admin/users/twofa" class="formrow"><label>强制范围<select name="twofa_policy">` + policyOpts.String() + `</select></label><button class="btn" type="submit">保存策略</button></form><p class="meta">选择“必须绑定”后，尚未绑定的账号登录成功后会先进入账户安全页绑定 FreeOTP，不能访问其他后台页面。支持 FreeOTP 扫码或手动密钥，算法 TOTP / SHA1 / 6 位 / 30 秒。</p></section>` +
		`<section class="panel form"><h2>登录锁定策略</h2><form method="post" action="/admin/users/lockcfg" class="formrow"><label>失败次数<input name="login_max_fail" type="number" min="1" max="20" value="` + esc(stValue(a, "login_max_fail", "5")) + `"></label><label>锁定时长（分钟）<input name="login_lock_minutes" type="number" min="1" max="1440" value="` + esc(stValue(a, "login_lock_minutes", "30")) + `"></label><button class="btn" type="submit">保存</button></form></section>`
	a.renderAdmin(w, r, u, "用户与权限", "管理员与编辑账号", "users", body, r.URL.Query().Get("msg"))
}

func (a *App) adminGroups(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	groups := groupsAll(a.DB)
	var list strings.Builder
	for _, g := range groups {
		list.WriteString(`<tr><td>` + strconv.FormatInt(g.ID, 10) + `</td><td>` + esc(g.Name) + `</td><td>` + esc(g.Note) + `</td><td>` + strconv.Itoa(g.Sort) + `</td><td>` + map[bool]string{true: "启用", false: "停用"}[g.Enabled == 1] + `</td><td class="ops"><form method="post" action="/admin/groups/toggle"><input type="hidden" name="id" value="` + strconv.FormatInt(g.ID, 10) + `"><button class="mini">切换</button></form><form method="post" action="/admin/groups/delete"><input type="hidden" name="id" value="` + strconv.FormatInt(g.ID, 10) + `"><button class="mini danger" onclick="return confirm('删除？')">删除</button></form></td></tr>`)
	}
	body := `<section class="panel"><h2>用户组</h2><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>名称</th><th>说明</th><th>排序</th><th>状态</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section><section class="panel form"><h2>新增 / 编辑用户组</h2><form method="post" action="/admin/groups/save"><div class="formrow"><label>ID<input name="id"></label><label>名称<input name="name" required></label><label>说明<input name="note"></label><label>排序<input type="number" name="sort" value="0"></label></div><button class="btn" type="submit">保存</button></form></section>`
	a.renderAdmin(w, r, u, "用户组", "按组管理账号", "groups", body, r.URL.Query().Get("msg"))
}

func (a *App) adminSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	st := getSettings(a.DB)
	lang := langFromRequest(r)
	curTheme := normalizeTheme(st["default_theme"])
	if curTheme == "" {
		curTheme = "dark"
	}
	var themeCards strings.Builder
	for _, t := range themeList {
		checked := ""
		if curTheme == t[0] {
			checked = " checked"
		}
		themeCards.WriteString(`<label class="theme-card"><input type="radio" name="default_theme" value="` + t[0] + `"` + checked + `><span class="tname">` + esc(tr(lang, t[1], themeNameEN(t[0]))) + `</span><span class="tdesc">` + esc(tr(lang, t[2], themeDescEN(t[0]))) + `</span></label>`)
	}
	curGlass := normalizeGlass(st["glass"])
	glassOpts := ""
	for _, g := range [][3]string{{"solid", "实底（不透明，信息最清楚）", "Solid (fully opaque)"}, {"glass", "玻璃（默认，照片若隐若现）", "Glass (default)"}, {"clear", "更透（照片更明显，适合看图多的主题）", "Clear (more transparent)"}} {
		sel := ""
		if curGlass == g[0] {
			sel = " selected"
		}
		glassOpts += `<option value="` + g[0] + `"` + sel + `>` + esc(tr(lang, g[1], g[2])) + `</option>`
	}
	curAnim := normalizeAnimSetting(st["anim_style"])
	animOpts := ""
	for _, an := range [][2]string{{"auto", "跟随背景（推荐）"}, {"meteors", "流星划空"}, {"orbs", "柔光浮动"}, {"dust", "暖色浮尘"}, {"scan", "扫描光带"}, {"petals", "樱花飘落"}, {"off", "关闭动效"}} {
		animOpts += `<option value="` + an[0] + `"` + selected(curAnim == an[0]) + `>` + an[1] + `</option>`
	}
	curBG := normalizeBG(st["bg_style"])
	var bgCards strings.Builder
	for _, b := range bgList {
		checked := ""
		if curBG == b[0] {
			checked = " checked"
		}
		animNote := ""
		if a := animForBG(b[0]); a != "off" {
			animNote = `<span class="bg-anim">动效 · ` + esc(animCN(a)) + `</span>`
		}
		bgCards.WriteString(`<label class="bg-card"><span class="bg-swatch sw-` + b[0] + `"></span><input type="radio" name="bg_style" value="` + b[0] + `"` + checked + `><span class="bg-name">` + esc(tr(lang, b[1], bgNameEN(b[0]))) + `</span><span class="bg-desc">` + esc(tr(lang, b[2], bgDescEN(b[0]))) + `</span>` + animNote + `</label>`)
	}
	pageOpts := ""
	for _, n := range []string{"8", "10", "12", "15", "20", "30"} {
		sel := ""
		if st["page_size"] == n {
			sel = " selected"
		}
		pageOpts += `<option value="` + n + `"` + sel + `>` + n + ` 篇</option>`
	}
	unionPreview := `<p class="meta">当前使用的是内置标识图（/static/union-badge.png）。</p>`
	if v := normLogo(st["union_img"]); v != "" {
		unionPreview = `<div class="union-preview"><img src="` + esc(v) + `" alt="当前联盟标识"></div>`
	}
	logoPreview := `<p class="meta">当前未设置图片 Logo，使用站点标题首字作为默认标识。</p>`
	if v := normLogo(st["site_logo"]); v != "" {
		logoPreview = `<div class="site-logo-preview"><img src="` + esc(v) + `" alt="当前 Logo"></div>`
	}
	seoPreview := `<p class="meta">未设置默认分享图；分享时回退站点 Logo，都没有则用纯文字卡片。</p>`
	if v := normLogo(st["seo_og_image"]); v != "" {
		seoPreview = `<div class="site-logo-preview"><img src="` + esc(v) + `" alt="当前默认分享图"></div>`
	}
	qrPanel := qrUploadPanel(st)
	// 设置项太多，按用途分成九组：右上角一行标签切换，一次只显示一组；
	// 所有分组仍在同一张 <form> 里，保存时一次提交全部字段。
	recentVal := strings.TrimSpace(st["recent_count"])
	if recentVal == "" {
		recentVal = "5"
	}
	heroTitleVal := strings.TrimSpace(st["hero_title"])
	if heroTitleVal == "" {
		heroTitleVal = "运维知识库"
	}
	heroKickerVal := strings.TrimSpace(st["hero_kicker"])
	if heroKickerVal == "" {
		heroKickerVal = "OPERATIONS HANDBOOK"
	}
	noticeSecVal := strings.TrimSpace(st["notice_sec"])
	if noticeSecVal == "" {
		noticeSecVal = "8"
	}

	paneBasic := `<div class="formrow"><label>站点标题<input name="site_title" value="` + esc(st["site_title"]) + `"></label><label>副标题<input name="site_sub" value="` + esc(st["site_sub"]) + `"></label><label>建站日期<input name="site_start" value="` + esc(st["site_start"]) + `" placeholder="YYYY-MM-DD"></label></div>` +
		`<p class="meta">站点标题用于左栏品牌和浏览器标题；下面两个字段只控制首页首屏那一块，可以和站点标题不一样（比如站点叫「IT 运维笔记」，首屏写「运维知识库」）。</p>` +
		`<div class="formrow"><label>首页大标题<input name="hero_title" value="` + esc(heroTitleVal) + `" placeholder="运维知识库"></label><label>首页小标题（英文小字）<input name="hero_kicker" value="` + esc(heroKickerVal) + `" placeholder="OPERATIONS HANDBOOK"></label></div>` +
		`<label>首页站长自述<textarea name="site_about" rows="6">` + esc(st["site_about"]) + `</textarea></label>` +
		`<div class="formrow"><label>每页篇数<select name="page_size">` + pageOpts + `</select></label><label>列表版式<select name="list_cols"><option value="2"` + selected(listCols(st) == "2") + `>` + esc(tr(lang, "双列（宽屏）", "Two columns (wide)")) + `</option><option value="1"` + selected(listCols(st) == "1") + `>` + esc(tr(lang, "单列", "Single column")) + `</option></select></label><label>右栏「最近更新」条数<input name="recent_count" type="number" min="1" max="20" value="` + esc(recentVal) + `"></label></div>` +
		`<p class="meta">` + esc(tr(lang, "列表版式只影响首页、分类与标签页的文章卡片：双列在宽屏自动排两栏，单列始终一行一篇；手机端始终单列。", "Layout applies to post cards on index, category and tag pages: two columns on wide screens, single column on mobile.")) + `</p>` +
		`<label>GitHub 仓库地址（留空隐藏右上角入口）<input name="site_github" value="` + esc(st["site_github"]) + `" placeholder="https://github.com/用户名/仓库"></label>`

	paneLook := `<label>默认主题（前台与后台共用）</label><div class="theme-grid">` + themeCards.String() + `</div>` +
		`<label>页面背景（随主题自动配色，切换主题时背景同步变化）</label><div class="bg-grid">` + bgCards.String() + `</div>` +
		`<p class="meta">背景只作用于底层页面，卡片、正文与表格仍是原来的底色，不影响可读性；访问者在前台右上角切换深色/浅色/护眼等主题时，背景会自动换成与该主题相配的色调。</p>` +
		`<div class="formrow"><label>面板通透度（左栏、右栏与顶栏工具条）<select name="glass">` + glassOpts + `</select></label><label>生效范围<input value="` + esc(tr(lang, "PC 端两侧与顶栏", "Desktop sidebars & top bar")) + `" disabled></label></div>` +
		`<p class="meta">` + esc(tr(lang, "实底：两栏与顶栏完全遮住背景，长文阅读最稳。玻璃：默认，照片若隐若现，卡片仍是卡片。更透：照片更明显，适合选了大图背景、又不想遮住画面的情况。手机端不受影响。", "Solid: panels fully cover the background. Glass: default, photo faintly visible. Clear: photo more visible, best for large photo backgrounds. Mobile is unaffected.")) + `</p>` +
		`<div class="formrow"><label>页面动效<select name="anim_style">` + animOpts + `</select></label></div>` +
		`<p class="meta">动效跟「页面背景」走，不跟主题走：换主题只换配色，动效不变；换背景才会换成那套背景自己的动效。轨道站/科幻=流星划空，舱窗/中庭/二次元=柔光浮动，数据流/秀技术=扫描光带，渐变网格/黄昏=暖色浮尘，樱花天空=花瓣飘落，纯色背景不叠动效。访客系统开了「减少动态效果」时整层自动关闭。</p>` +
		`<p class="meta">背景音乐已独立成模块：见左侧导航「运营 → 背景音乐」，歌单与开关都在那边维护，不再跟主题绑定。</p>`

	paneContact := `<div class="formrow"><label>联系邮箱<input name="contact_email" value="` + esc(st["contact_email"]) + `"></label><label>电话<input name="contact_phone" value="` + esc(st["contact_phone"]) + `" placeholder="用于点按拨号"></label><label>QQ 号<input name="contact_qq" value="` + esc(st["contact_qq"]) + `"></label><label>微信号<input name="contact_wechat" value="` + esc(st["contact_wechat"]) + `"></label></div>` +
		`<div class="formrow"><label>其他联系方式<input name="contact_other" value="` + esc(st["contact_other"]) + `" placeholder="如 Telegram、WhatsApp"></label><label>微信二维码地址<input name="contact_wechat_qr" value="` + esc(st["contact_wechat_qr"]) + `" placeholder="也可在下方卡片直接传图"></label><label>QQ 二维码地址<input name="contact_qq_qr" value="` + esc(st["contact_qq_qr"]) + `" placeholder="也可在下方卡片直接传图"></label></div>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="contact_dock" value="1"` + checked(st["contact_dock"] == "1") + `>右侧悬浮联系栏</label><label class="chk"><input type="checkbox" name="contact_feedback" value="1"` + checked(st["contact_feedback"] != "0") + `>右侧反馈入口</label></div>` +
		`<p class="meta">` + esc(tr(lang, "右侧联系栏：宽屏在窗口右侧显示一列图标，悬停或键盘聚焦展开 —— 微信、QQ 有二维码就显示二维码，否则显示号码；电话点按可直接拨号，邮箱点按进入写信。留空的项目自动不显示，全部留空则整栏隐藏；手机与窄屏不显示。二维码图片见页面下方「联系方式二维码」卡片，选完图立即上传生效。", "Right-side contact dock: on wide screens a column of icons sits at the right edge; hover or focus reveals the content — WeChat/QQ show a QR code when set, otherwise the number; phone dials; email opens the composer. Blank items are skipped; mobile and narrow screens hide the dock. Upload QR images in the dedicated card below.")) + `</p>`

	paneSEO := `<label>站点默认描述（首页、分类 / 标签页与无摘要文章回退使用；留空则用站长自述，建议 80–160 字）<textarea name="seo_description" rows="4">` + esc(st["seo_description"]) + `</textarea></label>` +
		`<label>站点关键词（逗号分隔，可选；写入 meta keywords）<input name="seo_keywords" value="` + esc(st["seo_keywords"]) + `" placeholder="Linux, Nginx, 运维, 容器"></label>` +
		`<div class="formrow"><label>默认分享图上传<input type="file" name="seo_og_file" accept="image/*"></label><label>默认分享图地址<input name="seo_og_image" value="` + esc(st["seo_og_image"]) + `" placeholder="https:// 或 /static/..."></label></div>` + seoPreview +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="seo_noindex" value="1"` + checked(st["seo_noindex"] == "1") + `>全站禁止搜索引擎收录（noindex）</label></div>` +
		`<p class="meta">分享图优先级：文章正文首图 → 这里的默认分享图 → 站点 Logo。禁止收录只给调试 / 过渡期用，正常上线保持关闭；页面照常可访问，只是不允许搜索引擎建索引。</p>`

	paneInteract := `<div class="formrow"><label class="chk"><input type="checkbox" name="feedback_on" value="1"` + checked(st["feedback_on"] == "1") + `>反馈入口</label><label class="chk"><input type="checkbox" name="guestbook_on" value="1"` + checked(st["guestbook_on"] == "1") + `>留言板</label><label class="chk"><input type="checkbox" name="guestbook_show_loc" value="1"` + checked(st["guestbook_show_loc"] == "1") + `>留言显示属地</label><label class="chk"><input type="checkbox" name="link_apply_on" value="1"` + checked(st["link_apply_on"] == "1") + `>友链申请</label></div>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="comments_on" value="1"` + checked(st["comments_on"] == "1") + `>文章评论</label><label class="chk"><input type="checkbox" name="comment_review" value="1"` + checked(st["comment_review"] == "1") + `>评论先审后发</label><label class="chk"><input type="checkbox" name="comment_show_loc" value="1"` + checked(st["comment_show_loc"] == "1") + `>评论显示属地</label><label>同 IP 评论间隔（秒，0 不限制）<input name="comment_wait_sec" type="number" min="0" max="3600" value="` + esc(st["comment_wait_sec"]) + `"></label></div>` +
		`<p class="meta">评论对游客开放，昵称必填、邮箱可选且从不公开。勾选「先审后发」后新评论进入后台待审，通过才显示；不勾选则立即显示，仍可在后台驳回。</p>` +
		`<div class="formrow"><label>提交成功后返回首页（秒，0 表示不自动返回）<input name="form_back_sec" type="number" min="0" max="120" value="` + esc(st["form_back_sec"]) + `"></label></div>` +
		`<label>评论说明<textarea name="comment_intro" rows="2">` + esc(st["comment_intro"]) + `</textarea></label>` +
		`<label>留言板说明<textarea name="guestbook_intro" rows="2">` + esc(st["guestbook_intro"]) + `</textarea></label>` +
		`<label>友链申请说明<textarea name="apply_intro" rows="2">` + esc(st["apply_intro"]) + `</textarea></label>` +
		`<label>反馈建议说明<textarea name="feedback_intro" rows="2">` + esc(st["feedback_intro"]) + `</textarea></label>`

	paneNotice := `<div class="formrow"><label class="chk"><input type="checkbox" name="notice_on" value="1"` + checked(st["notice_on"] == "1") + `>开启访问公告弹窗</label><label>自动关闭（秒，0 表示只能手动关）<input name="notice_sec" type="number" min="0" max="120" value="` + esc(noticeSecVal) + `"></label></div>` +
		`<label>弹窗标题<input name="notice_title" value="` + esc(st["notice_title"]) + `" placeholder="站点公告"></label>` +
		`<label>弹窗正文（每行一段，留空则不弹）<textarea name="notice_text" rows="6">` + esc(st["notice_text"]) + `</textarea></label>` +
		`<p class="meta">默认关闭。开启后只在访客第一次访问时弹一次（浏览器本地记已读），之后不再打扰；改了标题、正文或秒数会被当成新公告，重新弹给所有访客。到秒数自动关闭，也可以点右上角 × 或「我知道了」立即关闭。</p>`

	paneFooter := `<div class="formrow"><label>ICP 备案号<input name="icp_no" value="` + esc(st["icp_no"]) + `"></label><label>ICP 链接<input name="icp_url" value="` + esc(st["icp_url"]) + `"></label><label>公安备案号<input name="police_no" value="` + esc(st["police_no"]) + `"></label><label>公安备案链接<input name="police_url" value="` + esc(st["police_url"]) + `"></label></div>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="union_badge" value="1"` + checked(st["union_badge"] == "1") + `>页脚联盟标识</label><label>联盟标识链接<input name="union_url" value="` + esc(st["union_url"]) + `" placeholder="https://"></label><label>联盟标识图片地址<input name="union_img" value="` + esc(st["union_img"]) + `" placeholder="/static/union-badge.png"></label></div>` +
		`<label>上传联盟标识图片<input type="file" name="union_file" accept="image/png,image/jpeg,image/gif,image/webp"></label>` + unionPreview +
		`<p class="meta">联盟标识在页脚底部靠左，与备案号同一行；图片按原比例显示，建议宽度 140px 左右、深色背景也清晰。留空链接时只显示图片不可点击。默认图片内置在程序里，也可用下面的上传框替换（保存到本站 /static/uploads/，不再引用外站图片）。</p>` +
		`<label>站点 Logo 上传<input type="file" name="logo_file" accept="image/*"></label><label>站点 Logo 地址<input name="site_logo" value="` + esc(st["site_logo"]) + `" placeholder="https:// 或 /static/..."></label>` + logoPreview

	paneProtect := `<div class="formrow"><label class="chk"><input type="checkbox" name="ac_on" value="1"` + checked(st["ac_on"] == "1") + `>开启反盗链与防采集</label><label class="chk"><input type="checkbox" name="ac_hotlink" value="1"` + checked(st["ac_hotlink"] == "1") + `>图片 / 音频防盗链</label><label class="chk"><input type="checkbox" name="ac_hotlink_blank" value="1"` + checked(st["ac_hotlink_blank"] == "1") + `>允许空来源（直接打开文件）</label></div>` +
		`<label>额外允许引用本站资源的域名（每行一个，可带 www；本站域名已自动放行）<textarea name="ac_allow_hosts" rows="3" placeholder="blog.example.com&#10;img.example.net">` + esc(st["ac_allow_hosts"]) + `</textarea></label>` +
		`<p class="meta">防盗链只作用于 <code>/static/uploads/</code>、<code>/static/bg/</code>、<code>/static/music/</code> 下的文件：别的网站直接引用你的图或音频时返回 403 文本，本站页面、搜索引擎的图片结果和社交分享卡片不受影响。关掉「允许空来源」后，把图片地址粘到新标签页直接打开也会被拦，一般保持勾选。</p>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="ac_bot" value="1"` + checked(st["ac_bot"] == "1") + `>拦截脚本与采集器 UA</label><label class="chk"><input type="checkbox" name="ac_honeypot" value="1"` + checked(st["ac_honeypot"] == "1") + `>隐藏蜜罐陷阱（踩中封 1 天）</label></div>` +
		`<label>额外拦截的 UA 关键词（每行一个，不区分大小写，2 个字符以上才生效）<textarea name="ac_bot_extra" rows="3" placeholder="采集&#10;spider-pro">` + esc(st["ac_bot_extra"]) + `</textarea></label>` +
		`<p class="meta">UA 拦截默认覆盖 python-requests、scrapy、curl、wget、okhttp、go-http-client、无头浏览器（headless / phantomjs / puppeteer）与常见 SEO 采集器；Googlebot、Bingbot、Baiduspider、360Spider、搜狗、头条、微信 / 浏览器正常访客与社交分享预览都自动放行，不会影响收录。蜜罐是在页面里藏一个访客看不见的链接，只有无视样式、把页面链接全抓一遍的采集器会踩中，踩中直接临时封 IP 一天。</p>` +
		`<div class="formrow"><label>文章页抓取限流（次/分钟/IP，0 表示不限）<input name="ac_crawl_rate" type="number" min="0" max="6000" value="` + esc(st["ac_crawl_rate"]) + `"></label><label>超限封禁（分钟）<input name="ac_crawl_ban" type="number" min="1" max="10080" value="` + esc(st["ac_crawl_ban"]) + `"></label></div>` +
		`<p class="meta">只统计首页和 <code>/post/</code> 文章页，图片、样式等静态资源不计入；正常访客一分钟看不了几十篇，设 60–120 足够。和「安全与访问」里的全站限流互相独立，可只开这一个。</p>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="ac_noarchive" value="1"` + checked(st["ac_noarchive"] == "1") + `>禁止搜索引擎保存网页快照</label><label class="chk"><input type="checkbox" name="ac_sign" value="1"` + checked(st["ac_sign"] == "1") + `>文章末尾标注首发来源</label></div>` +
		`<p class="meta">快照（noarchive）只是不让搜索引擎长期存档整页内容，正常收录与排名不受影响。首发来源是一行小字「本文首发于 站点名，转载请注明出处」，转载站照抄正文时会被一并带走，便于追查。两项都可单独关闭。</p>`

	paneSecurity := `<div class="formrow"><label class="chk"><input type="checkbox" name="access_on" value="1"` + checked(st["access_on"] == "1") + `>访问统计</label><label class="chk"><input type="checkbox" name="sec_on" value="1"` + checked(st["sec_on"] == "1") + `>安全策略</label><label class="chk"><input type="checkbox" name="sec_block_paths" value="1"` + checked(st["sec_block_paths"] == "1") + `>可疑路径拦截</label><label class="chk"><input type="checkbox" name="trust_proxy" value="1"` + checked(st["trust_proxy"] == "1") + `>信任反代 X-Forwarded-For</label></div>` +
		`<div class="formrow"><label>限流（次/分钟/IP）<input name="sec_rate" type="number" value="` + esc(st["sec_rate"]) + `"></label><label>超限封禁（分钟）<input name="sec_ban_min" type="number" value="` + esc(st["sec_ban_min"]) + `"></label><label>访问日志保留天数<input name="access_keep_days" type="number" value="` + esc(st["access_keep_days"]) + `"></label></div>` +
		`<div class="formrow"><label>投稿审核<select name="review_mode"><option value="off"` + selected(st["review_mode"] == "off") + `>关闭</option><option value="all"` + selected(st["review_mode"] == "all") + `>全部编辑</option><option value="specific"` + selected(st["review_mode"] == "specific" || st["review_mode"] == "some") + `>仅指定人员</option></select></label><label>会话有效期（分钟）<input name="session_ttl" type="number" value="` + esc(st["session_ttl"]) + `"></label><label>无操作超时（分钟，0 关闭）<input name="session_idle" type="number" value="` + esc(st["session_idle"]) + `"></label></div>` +
		`<div class="formrow"><label>回收站保留天数（0 表示不自动清理，默认 30 天）<input name="trash_keep_days" type="number" min="0" max="3650" value="` + esc(st["trash_keep_days"]) + `"></label><label class="chk"><input type="checkbox" name="weather_on" value="1"` + checked(st["weather_on"] == "1") + `>右侧天气卡片</label><label>天气城市名<input name="weather_city" value="` + esc(st["weather_city"]) + `" placeholder="北京"></label></div>` +
		`<div class="formrow"><label>纬度<input name="weather_lat" value="` + esc(st["weather_lat"]) + `" placeholder="39.9042"></label><label>经度<input name="weather_lon" value="` + esc(st["weather_lon"]) + `" placeholder="116.4074"></label></div>` +
		`<p class="meta">天气数据来自 Open-Meteo（免密钥），按经纬度取最近 3 天预报，缓存 30 分钟。城市名只影响显示，实际位置以经纬度为准；服务器无法访问外网时该卡片自动隐藏。</p>` +
		`<label>右上角友链补充（每行 名称 | 链接）<textarea name="friend_links" rows="4">` + esc(st["friend_links"]) + `</textarea></label>` +
		`<label>下载网盘选项（每行一个；文章编辑时下拉选择，留空恢复默认）<textarea name="dl_providers" rows="6">` + esc(st["dl_providers"]) + `</textarea></label>`

	setSecs := []struct{ id, label, html string }{
		{"basic", tr(lang, "基本", "Basic"), paneBasic},
		{"look", tr(lang, "外观", "Appearance"), paneLook},
		{"contact", tr(lang, "联系方式", "Contact"), paneContact},
		{"seo", tr(lang, "SEO 优化", "SEO"), paneSEO},
		{"interact", tr(lang, "互动", "Interaction"), paneInteract},
		{"notice", tr(lang, "公告弹窗", "Announcement"), paneNotice},
		{"footer", tr(lang, "页脚与备案", "Footer"), paneFooter},
		{"security", tr(lang, "安全与访问", "Security"), paneSecurity},
		{"protect", tr(lang, "反盗链与防采集", "Anti-scraping"), paneProtect},
	}
	var setTabs, setPanes strings.Builder
	for i, s := range setSecs {
		on := ""
		if i == 0 {
			on = " on"
		}
		setTabs.WriteString(`<button type="button" class="set-tab` + on + `" role="tab" aria-selected="` + map[bool]string{true: "true", false: "false"}[i == 0] + `" data-pane="set-` + s.id + `">` + esc(s.label) + `</button>`)
		setPanes.WriteString(`<section class="set-pane` + on + `" id="set-` + s.id + `" role="tabpanel">` + s.html + `</section>`)
	}
	body := `<form method="post" action="/admin/settings" class="panel form set-form" enctype="multipart/form-data" id="setForm">` +
		`<div class="set-head"><h2>站点设置</h2><div class="set-tabs" role="tablist">` + setTabs.String() + `</div></div>` +
		`<div class="set-panes">` + setPanes.String() + `</div>` +
		`<div class="set-save"><button class="btn" type="submit">保存设置</button><span class="meta">九个分组是同一张表单，切换分组不会丢改动，保存一次全部提交。</span></div>` +
		`</form>` +
		`<script>(function(){var tabs=document.querySelectorAll(".set-tab");if(!tabs.length)return;function show(id){for(var i=0;i<tabs.length;i++){var t=tabs[i],on=t.getAttribute("data-pane")===id;t.classList.toggle("on",on);t.setAttribute("aria-selected",on?"true":"false");}var panes=document.querySelectorAll(".set-pane");for(var j=0;j<panes.length;j++){panes[j].classList.toggle("on",panes[j].id===id);}try{history.replaceState(null,"","#"+id);}catch(e){}}for(var i=0;i<tabs.length;i++){tabs[i].onclick=function(){show(this.getAttribute("data-pane"));};}function fromHash(){var h=(location.hash||"").replace("#","");if(h&&document.getElementById(h)){show(h);}}fromHash();window.addEventListener("hashchange",fromHash);})();</script>`
	body += qrPanel
	a.renderAdmin(w, r, u, "站点设置", "站点信息、主题、安全与开关", "settings", body, r.URL.Query().Get("msg"))
}

// qrUploadPanel 联系方式二维码：单独一块、单独表单，选完图直接提交，不依赖整页保存。
func qrUploadPanel(st Settings) string {
	card := func(kind, label, value, hint string) string {
		img := normLogo(value)
		thumb := `<div class="qr-thumb is-empty"><span>未上传</span></div>`
		state := `<em class="qr-state">未配置</em>`
		clear := ""
		if img != "" {
			thumb = `<div class="qr-thumb"><img src="` + esc(img) + `" alt="` + esc(label) + `二维码"></div>`
			state = `<em class="qr-state is-on">已启用</em>`
			clear = `<form method="post" action="/admin/contact/qr/remove" class="qr-clear" onsubmit="return confirm('清除` + esc(label) + `二维码？右侧联系栏会改为只显示号码。')"><input type="hidden" name="kind" value="` + esc(kind) + `"><button class="mini danger" type="submit">清除</button></form>`
		}
		return `<div class="qr-card">` +
			thumb +
			`<div class="qr-head"><strong>` + esc(label) + `二维码</strong>` + state + `</div>` +
			`<p class="qr-hint">` + esc(hint) + `</p>` +
			`<form method="post" action="/admin/contact/qr" enctype="multipart/form-data" class="qr-form">` +
			`<input type="hidden" name="kind" value="` + esc(kind) + `">` +
			`<label class="qr-pick"><input type="file" name="file" accept="image/png,image/jpeg,image/gif,image/webp" required><span>选择图片</span></label>` +
			`<button class="btn mini" type="submit">上传</button>` +
			`</form>` + clear +
			`</div>`
	}
	return `<div class="panel form" id="contact-qr"><h2>联系方式二维码</h2>` +
		`<p class="meta">直接选一张二维码图片就会自动上传并立刻生效，不用再点整页的「保存设置」；上传后会替换上面填的二维码地址，重复上传会覆盖旧图并删掉旧文件。建议 400×400 以上的正方形 PNG（微信绿底或 QQ 蓝底原图即可），单张不超过 2MB。</p>` +
		`<div class="qr-grid">` +
		card("wechat", "微信", st["contact_wechat_qr"], "访客在右侧联系栏悬停微信图标时展开。") +
		card("qq", "QQ", st["contact_qq_qr"], "没传二维码时联系栏显示 QQ 号，传了就直接展示二维码。") +
		`</div>` +
		`<script>(function(){var fs=document.querySelectorAll('.qr-form input[type=file]');for(var i=0;i<fs.length;i++){(function(f){f.addEventListener('change',function(){if(f.files&&f.files.length){f.form.submit();}});})(fs[i]);}})();</script>` +
		`</div>`
}

func selected(v bool) string {
	if v {
		return " selected"
	}
	return ""
}

func stValue(a *App, k, def string) string {
	if v := getSettings(a.DB)[k]; v != "" {
		return v
	}
	return def
}

func (a *App) adminAccess(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	st := getSettings(a.DB)
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days != 1 && days != 7 && days != 30 {
		days = 7
	}
	view := strings.TrimSpace(r.URL.Query().Get("view"))
	if view != "agg" && view != "raw" {
		view = "raw"
	}
	ipf := truncate(strings.TrimSpace(r.URL.Query().Get("ip")), 64)
	cut := time.Now().AddDate(0, 0, -days).Format("2006-01-02 15:04:05")
	total, uniq, today, blocked := a.accessCounts()
	geo := a.buildVisitMapForDays(days)

	var trend, daysHTML strings.Builder
	maxDay := 1
	var series []struct {
		day string
		n   int
	}
	for i := days - 1; i >= 0; i-- {
		d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		var n int
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM access_log WHERE substr(created_at,1,10)=?", d).Scan(&n)
		series = append(series, struct {
			day string
			n   int
		}{d, n})
		if n > maxDay {
			maxDay = n
		}
	}
	for _, x := range series {
		trend.WriteString(`<div class="bar"><span>` + x.day[5:] + `</span><i style="width:` + strconv.Itoa(x.n*100/maxDay) + `%"></i><b>` + strconv.Itoa(x.n) + `</b></div>`)
	}
	for _, d := range []int{1, 7, 30} {
		on := ""
		if d == days {
			on = " on"
		}
		label := strconv.Itoa(d) + " 天"
		if d == 1 {
			label = "今天"
		}
		daysHTML.WriteString(`<a class="` + strings.TrimSpace(on) + `" href="` + accessPageURL(d, view, ipf, 1) + `">` + label + `</a>`)
	}

	pathExpr := "CASE WHEN instr(path,'?')>0 THEN substr(path,1,instr(path,'?')-1) ELSE path END"
	var tipRows, tpRows, trRows, tuRows strings.Builder
	ipRows, err := a.DB.Query("SELECT ip, COUNT(*) AS n, MAX(created_at) AS last FROM access_log WHERE created_at>=? GROUP BY ip ORDER BY n DESC LIMIT 10", cut)
	if err == nil {
		for ipRows.Next() {
			var ip, last string
			var n int
			if ipRows.Scan(&ip, &n, &last) == nil {
				loc := adminIPRegionCityLang(lookupIPRegion(ip), lang)
				tipRows.WriteString(`<tr><td>` + esc(ip) + `</td><td class="meta adm-ip-region" title="` + esc(loc) + `">` + esc(loc) + `</td><td>` + strconv.Itoa(n) + `</td><td class="meta">` + esc(shortClock(last)) + `</td><td class="ops">` + accessRuleButtons(ip) + `</td></tr>`)
			}
		}
		ipRows.Close()
	}
	if tipRows.Len() == 0 {
		tipRows.WriteString(`<tr><td colspan="5">区间内还没有访问记录</td></tr>`)
	}

	pRows, err := a.DB.Query("SELECT "+pathExpr+" AS p, COUNT(*) AS n FROM access_log WHERE created_at>=? GROUP BY "+pathExpr+" ORDER BY n DESC LIMIT 10", cut)
	if err == nil {
		for pRows.Next() {
			var p string
			var n int
			if pRows.Scan(&p, &n) == nil {
				if p == "" {
					p = "/"
				}
				tpRows.WriteString(`<tr><td class="urlcell">` + esc(truncate(p, 70)) + `</td><td>` + strconv.Itoa(n) + `</td></tr>`)
			}
		}
		pRows.Close()
	}
	if tpRows.Len() == 0 {
		tpRows.WriteString(`<tr><td colspan="2">暂无数据</td></tr>`)
	}

	refRows, err := a.DB.Query("SELECT referer, COUNT(*) AS n FROM access_log WHERE created_at>=? AND referer<>'' GROUP BY referer ORDER BY n DESC LIMIT 8", cut)
	if err == nil {
		for refRows.Next() {
			var ref string
			var n int
			if refRows.Scan(&ref, &n) == nil {
				trRows.WriteString(`<tr><td class="meta">` + esc(shortRef(ref)) + `</td><td>` + strconv.Itoa(n) + `</td></tr>`)
			}
		}
		refRows.Close()
	}
	if trRows.Len() == 0 {
		trRows.WriteString(`<tr><td colspan="2">暂无来源</td></tr>`)
	}

	uaRows, err := a.DB.Query("SELECT ua, COUNT(*) AS n FROM access_log WHERE created_at>=? AND ua<>'' GROUP BY ua ORDER BY n DESC LIMIT 8", cut)
	if err == nil {
		for uaRows.Next() {
			var ua string
			var n int
			if uaRows.Scan(&ua, &n) == nil {
				tuRows.WriteString(`<tr><td class="meta"><span class="ua-label" title="` + esc(ua) + `">` + esc(uaLabel(ua)) + `</span></td><td>` + strconv.Itoa(n) + `</td></tr>`)
			}
		}
		uaRows.Close()
	}
	if tuRows.Len() == 0 {
		tuRows.WriteString(`<tr><td colspan="2">暂无客户端信息</td></tr>`)
	}

	where := "created_at>=?"
	args := []any{cut}
	if ipf != "" {
		where += " AND (ip LIKE ? OR path LIKE ?)"
		args = append(args, "%"+ipf+"%", "%"+ipf+"%")
	}
	var periodN int
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM access_log WHERE "+where, args...).Scan(&periodN)
	groupN := periodN
	if view == "agg" {
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM (SELECT 1 FROM access_log WHERE "+where+" GROUP BY ip,"+pathExpr+",status)", args...).Scan(&groupN)
	}
	pageSize := 20
	unit := "条"
	unitN := periodN
	if view == "agg" {
		unit = "组"
		unitN = groupN
	}
	pages := (unitN + pageSize - 1) / pageSize
	if pages < 1 {
		pages = 1
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("pg"))
	if page < 1 {
		page = 1
	}
	if page > pages {
		page = pages
	}
	offset := (page - 1) * pageSize

	var logRows strings.Builder
	if view == "agg" {
		rows, err := a.DB.Query("SELECT ip,"+pathExpr+" AS p,status,COUNT(*) AS n,MIN(created_at) AS first,MAX(created_at) AS last,COUNT(DISTINCT substr(created_at,1,10)) AS days,MAX(referer) AS referer FROM access_log WHERE "+where+" GROUP BY ip,"+pathExpr+",status ORDER BY last DESC,n DESC LIMIT ? OFFSET ?", append(append([]any{}, args...), pageSize, offset)...)
		if err == nil {
			for rows.Next() {
				var ip, p, first, last, ref string
				var status, n, activeDays int
				if rows.Scan(&ip, &p, &status, &n, &first, &last, &activeDays, &ref) == nil {
					if p == "" {
						p = "/"
					}
					logRows.WriteString(`<tr><td class="meta">` + esc(shortClock(last)) + `<br><span>首次 ` + esc(shortClock(first)) + `</span></td><td>` + esc(ip) + `</td><td class="urlcell">` + esc(truncate(p, 60)) + `</td><td>` + accessStatusBadge(status) + `</td><td><b>` + strconv.Itoa(n) + `</b> 次</td><td class="meta">` + strconv.Itoa(activeDays) + ` 天</td><td class="meta">` + esc(shortRef(ref)) + `</td><td class="ops">` + accessRuleButtons(ip) + `</td></tr>`)
				}
			}
			rows.Close()
		}
	} else {
		rows, err := a.DB.Query("SELECT ip,method,path,status,referer,ua,created_at FROM access_log WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?", append(append([]any{}, args...), pageSize, offset)...)
		if err == nil {
			for rows.Next() {
				var ip, method, path, ref, ua, created string
				var status int
				if rows.Scan(&ip, &method, &path, &status, &ref, &ua, &created) == nil {
					logRows.WriteString(`<tr><td class="meta">` + esc(shortClock(created)) + `</td><td>` + esc(ip) + `</td><td>` + esc(method) + `</td><td class="urlcell">` + esc(truncate(path, 60)) + `</td><td>` + accessStatusBadge(status) + `</td><td class="meta">` + esc(shortRef(ref)) + `</td><td class="ops">` + accessRuleButtons(ip) + `</td></tr>`)
				}
			}
			rows.Close()
		}
	}
	if logRows.Len() == 0 {
		cols := "7"
		if view == "agg" {
			cols = "8"
		}
		logRows.WriteString(`<tr><td colspan="` + cols + `">当前筛选条件下没有记录</td></tr>`)
	}

	hint := fmt.Sprintf("区间内共 %d 条原始记录", periodN)
	if view == "agg" {
		hint += fmt.Sprintf("，按「IP + 路径 + 状态」聚合为 %d 组", groupN)
	}
	hint += fmt.Sprintf("；第 %d / %d 页，每页 %d %s。", page, pages, pageSize, unit)
	logHead := `<tr><th>时间</th><th>IP</th><th>方法</th><th>请求</th><th>状态</th><th>来源</th><th>操作</th></tr>`
	if view == "agg" {
		logHead = `<tr><th>最近 / 首次</th><th>IP</th><th>请求（已去查询串）</th><th>状态</th><th>次数</th><th>活跃天数</th><th>来源</th><th>操作</th></tr>`
	}

	rules := a.ipRules()
	now := nowStr()
	blackN, whiteN, expiredN := 0, 0, 0
	var ruleRows strings.Builder
	for _, rule := range rules {
		expired := rule.ExpiresAt != "" && rule.ExpiresAt < now
		if expired {
			expiredN++
		}
		if rule.Enabled == 1 && !expired {
			if rule.Mode == "white" {
				whiteN++
			} else {
				blackN++
			}
		}
		badge := `<span class="pending">黑</span>`
		if rule.Mode == "white" {
			badge = `<span class="fbk-tag">白</span>`
		}
		expiry := "永久"
		if rule.ExpiresAt != "" {
			if expired {
				expiry = "已过期（临时）"
			} else {
				expiry = "到期 " + shortClock(rule.ExpiresAt)
			}
		}
		state := `<span class="status-badge ok">启用</span>`
		if expired {
			state = `<span class="status-badge wait">已过期</span>`
		} else if rule.Enabled != 1 {
			state = `<span class="status-badge muted">停用</span>`
		}
		toggle := "停用"
		if rule.Enabled != 1 {
			toggle = "启用"
		}
		ruleRows.WriteString(`<tr><td>` + esc(rule.IP) + `</td><td>` + badge + `</td><td class="meta">` + esc(rule.Note) + `</td><td class="meta">` + esc(expiry) + `</td><td>` + state + `</td><td class="ops"><form method="post" action="/admin/access/rule"><input type="hidden" name="act" value="toggle"><input type="hidden" name="id" value="` + strconv.FormatInt(rule.ID, 10) + `"><button class="mini" type="submit">` + toggle + `</button></form><form method="post" action="/admin/access/rule"><input type="hidden" name="act" value="del"><input type="hidden" name="id" value="` + strconv.FormatInt(rule.ID, 10) + `"><button class="mini danger" type="submit">删除</button></form></td></tr>`)
	}
	if ruleRows.Len() == 0 {
		ruleRows.WriteString(`<tr><td colspan="6">还没有任何 IP 规则</td></tr>`)
	}

	curIP := clientIP(a.Cfg, r, st)
	body := `<div class="adm-stats sm"><div class="adm-stat"><span class="k">累计访问</span><b>` + strconv.Itoa(total) + `</b><i>次</i></div><div class="adm-stat"><span class="k">独立 IP</span><b>` + strconv.Itoa(uniq) + `</b><i>个</i></div><div class="adm-stat"><span class="k">今天</span><b>` + strconv.Itoa(today) + `</b><i>次</i></div><div class="adm-stat"><span class="k">被拦截</span><b>` + strconv.Itoa(blocked) + `</b><i>次</i></div><div class="adm-stat"><span class="k">生效规则</span><b>` + strconv.Itoa(blackN) + ` / ` + strconv.Itoa(whiteN) + `</b><i>黑 / 白</i></div></div>` +
		`<section class="panel"><h2>访问趋势</h2><p class="meta">只统计页面与接口请求，不含 <b>/static/</b> 静态文件；被拦截的请求也计入。</p><div class="adm-chips">` + daysHTML.String() + `</div><div class="trend">` + trend.String() + `</div></section>` +
		adminVisitGeoHTML(geo, days, lang) +
		`<section class="panel"><h2>聚合分析</h2><p class="meta">按所选时间区间统计。IP 行可直接拉黑或加白。</p><div class="formrow"><div><h3 style="font-size:14px">访问最多的 IP</h3><div class="adm-table"><table class="tbl ip-tbl"><tr><th>IP</th><th>属地</th><th>次数</th><th>最后访问</th><th>操作</th></tr>` + tipRows.String() + `</table></div></div><div><h3 style="font-size:14px">热门页面</h3><table class="tbl"><tr><th>路径</th><th>次数</th></tr>` + tpRows.String() + `</table></div></div><div class="formrow" style="margin-top:14px"><div><h3 style="font-size:14px">来源站点</h3><table class="tbl"><tr><th>来源</th><th>次数</th></tr>` + trRows.String() + `</table></div><div><h3 style="font-size:14px">客户端</h3><p class="meta">已折叠为系统与浏览器标签；鼠标悬停可看完整 UA。</p><table class="tbl"><tr><th>UA</th><th>次数</th></tr>` + tuRows.String() + `</table></div></div></section>` +
		`<section class="panel"><h2>访问日志</h2><form class="adm-search" method="get" action="/admin/access"><input type="hidden" name="days" value="` + strconv.Itoa(days) + `"><input type="hidden" name="view" value="` + view + `"><input type="text" name="ip" value="` + esc(ipf) + `" placeholder="按 IP 或路径筛选"><button class="btn" type="submit">筛选</button><a class="mini" href="` + accessPageURL(days, view, "", 1) + `">清空</a></form><div class="adm-chips"><a class="` + map[bool]string{true: "on", false: ""}[view == "raw"] + `" href="` + accessPageURL(days, "raw", ipf, 1) + `">原始明细</a><a class="` + map[bool]string{true: "on", false: ""}[view == "agg"] + `" href="` + accessPageURL(days, "agg", ipf, 1) + `">聚合视图</a></div><p class="meta">` + esc(hint) + `</p><div class="adm-table"><table class="tbl">` + logHead + logRows.String() + `</table></div>` + accessPager(days, view, ipf, page, pages, unitN, pageSize, unit) + `<p class="meta">状态 403 = 被黑名单、限流或可疑路径拦截。聚合视图会合并重复请求并去掉 <b>?</b> 查询串；需要逐条核对时切到原始明细。</p><form method="post" action="/admin/access/rule" onsubmit="return confirm('按当前保留策略清理旧日志？')"><input type="hidden" name="act" value="prune"><button class="mini" type="submit">按策略清理旧日志</button></form><form method="post" action="/admin/access/rule" onsubmit="return confirm('清空全部访问日志？不可恢复。')"><input type="hidden" name="act" value="clear"><button class="mini danger" type="submit">清空访问日志</button></form></section>` +
		`<section class="panel"><h2>IP 黑白名单</h2><p class="meta">支持单个 IP、前缀通配（<b>1.2.3.*</b> / <b>1.2.3.</b>）、IPv4 网段（<b>1.2.3.0/24</b>）和 <b>*</b>。<b>白名单优先</b>：命中白名单的 IP 不受黑名单与安全策略影响；可疑路径和限流会自动写入带到期时间的临时黑名单。当前访问 IP：<b>` + esc(curIP) + `</b>，<b>127.0.0.1</b> 始终放行。</p><div class="adm-table"><table class="tbl"><tr><th>IP / 网段</th><th>类型</th><th>备注</th><th>有效期</th><th>状态</th><th>操作</th></tr>` + ruleRows.String() + `</table></div><form method="post" action="/admin/access/rule" class="form"><input type="hidden" name="act" value="add"><div class="formrow"><label>IP / 网段<input name="ip" placeholder="1.2.3.4 / 1.2.3.* / 1.2.3.0/24" required></label><label>类型<select name="mode"><option value="black">拉黑（禁止访问）</option><option value="white">加白（免疫策略）</option></select></label><label>有效小时（0=永久）<input type="number" name="hours" value="0" min="0" max="8760"></label><label>备注<input name="note" maxlength="120" placeholder="例：扫描器 / 公司出口 IP"></label><button class="btn" type="submit">添加规则</button></div></form><form method="post" action="/admin/access/rule"><input type="hidden" name="act" value="add"><input type="hidden" name="mode" value="white"><input type="hidden" name="ip" value="` + esc(curIP) + `"><input type="hidden" name="note" value="后台一键加白"><button class="mini" type="submit">把当前 IP 加入白名单</button></form><form method="post" action="/admin/access/rule" onsubmit="return confirm('清理所有已到期的临时封禁？')"><input type="hidden" name="act" value="clean"><button class="mini" type="submit">清理已过期规则</button></form><p class="meta">当前生效：<b>` + strconv.Itoa(blackN) + `</b> 条黑名单、<b>` + strconv.Itoa(whiteN) + `</b> 条白名单；已过期 <b>` + strconv.Itoa(expiredN) + `</b> 条。</p></section>`
	a.renderAdmin(w, r, u, "访问统计", "访问量、聚合分析、日志与黑白名单", "access", body, r.URL.Query().Get("msg"))
}

func accessPageURL(days int, view, ipf string, page int) string {
	v := url.Values{}
	v.Set("days", strconv.Itoa(days))
	v.Set("view", view)
	if ipf != "" {
		v.Set("ip", ipf)
	}
	if page > 1 {
		v.Set("pg", strconv.Itoa(page))
	}
	return "/admin/access?" + v.Encode()
}

func accessPager(days int, view, ipf string, page, pages, total, pageSize int, unit string) string {
	if pages <= 1 {
		return `<p class="adm-page-meta">共 ` + strconv.Itoa(total) + ` ` + unit + `，当前显示全部</p>`
	}
	var parts []string
	if page > 1 {
		parts = append(parts, `<a class="mini" href="`+accessPageURL(days, view, ipf, page-1)+`">上一页</a>`)
	}
	marks := []int{1, pages}
	for p := maxInt(1, page-2); p <= minInt(pages, page+2); p++ {
		marks = append(marks, p)
	}
	sort.Ints(marks)
	last := 0
	for _, p := range marks {
		if p == last {
			continue
		}
		if p-last > 1 {
			parts = append(parts, `<span class="adm-page-gap">…</span>`)
		}
		if p == page {
			parts = append(parts, `<span class="adm-page-cur">`+strconv.Itoa(p)+`</span>`)
		} else {
			parts = append(parts, `<a class="mini" href="`+accessPageURL(days, view, ipf, p)+`">`+strconv.Itoa(p)+`</a>`)
		}
		last = p
	}
	if page < pages {
		parts = append(parts, `<a class="mini" href="`+accessPageURL(days, view, ipf, page+1)+`">下一页</a>`)
	}
	return `<nav class="adm-pager">` + strings.Join(parts, "") + `</nav><p class="adm-page-meta">第 ` + strconv.Itoa(page) + ` / ` + strconv.Itoa(pages) + ` 页 · 每页 ` + strconv.Itoa(pageSize) + ` ` + unit + ` · 共 ` + strconv.Itoa(total) + ` ` + unit + `</p>`
}

func accessRuleButtons(ip string) string {
	if strings.TrimSpace(ip) == "" {
		return "—"
	}
	v := esc(ip)
	return `<form method="post" action="/admin/access/rule"><input type="hidden" name="act" value="add"><input type="hidden" name="mode" value="black"><input type="hidden" name="ip" value="` + v + `"><button class="mini danger" type="submit">拉黑</button></form><form method="post" action="/admin/access/rule"><input type="hidden" name="act" value="add"><input type="hidden" name="mode" value="white"><input type="hidden" name="ip" value="` + v + `"><button class="mini" type="submit">加白</button></form>`
}

func accessStatusBadge(status int) string {
	if status <= 0 {
		return "—"
	}
	class := "ok"
	if status >= 500 {
		class = "bad"
	} else if status >= 400 {
		class = "wait"
	} else if status >= 300 {
		class = "muted"
	}
	return `<span class="status-badge ` + class + `">` + strconv.Itoa(status) + `</span>`
}

func shortClock(s string) string {
	if len(s) >= 16 {
		return s[5:16]
	}
	return s
}

func shortRef(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "—"
	}
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	return truncate(s, 60)
}

func uaLabel(ua string) string {
	raw := strings.Join(strings.Fields(ua), " ")
	if raw == "" {
		return "未知"
	}
	low := strings.ToLower(raw)
	for _, x := range []struct{ token, label string }{
		{"googlebot", "Googlebot"}, {"bingbot", "Bingbot"}, {"baiduspider", "Baiduspider"},
		{"bytespider", "Bytespider"}, {"ahrefsbot", "AhrefsBot"}, {"semrushbot", "SemrushBot"},
		{"facebookexternalhit", "Facebook"}, {"twitterbot", "Twitterbot"}, {"zgrab", "zgrab"},
		{"masscan", "masscan"}, {"nmap", "nmap"}, {"sqlmap", "sqlmap"}, {"nikto", "nikto"},
	} {
		if strings.Contains(low, x.token) {
			return x.label
		}
	}
	for _, x := range []struct{ token, label string }{
		{"python-urllib", "Python urllib"}, {"python-requests", "Python requests"}, {"curl", "curl"},
		{"wget", "Wget"}, {"go-http-client", "Go HTTP"}, {"okhttp", "OkHttp"}, {"java/", "Java"},
		{"postmanruntime", "Postman"}, {"powershell", "PowerShell"},
	} {
		if strings.Contains(low, x.token) {
			return x.label
		}
	}
	osName := ""
	if strings.Contains(low, "windows") {
		osName = "Windows"
	} else if strings.Contains(low, "iphone") {
		osName = "iPhone"
	} else if strings.Contains(low, "ipad") {
		osName = "iPad"
	} else if strings.Contains(low, "android") {
		osName = "Android"
	} else if strings.Contains(low, "mac os x") || strings.Contains(low, "macintosh") {
		osName = "macOS"
	} else if strings.Contains(low, "linux") || strings.Contains(low, "x11") {
		osName = "Linux"
	}
	browser := ""
	for _, x := range []struct{ token, label string }{
		{"edg/", "Edge"}, {"opr/", "Opera"}, {"vivaldi", "Vivaldi"}, {"chrome/", "Chrome"},
		{"crios/", "Chrome"}, {"firefox/", "Firefox"}, {"fxios/", "Firefox"}, {"msie", "IE"},
		{"trident", "IE"}, {"safari/", "Safari"},
	} {
		if strings.Contains(low, x.token) {
			browser = x.label
			break
		}
	}
	if osName != "" && browser != "" {
		return osName + " · " + browser
	}
	if browser != "" {
		return browser
	}
	if osName != "" {
		return osName + " · 浏览器"
	}
	return truncate(raw, 36)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (a *App) accessCounts() (total, uniq, today, blocked int) {
	_ = a.DB.QueryRow("SELECT COUNT(*),COUNT(DISTINCT ip) FROM access_log").Scan(&total, &uniq)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM access_log WHERE substr(created_at,1,10)=?", time.Now().Format("2006-01-02")).Scan(&today)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM access_log WHERE status=403").Scan(&blocked)
	return
}

func (a *App) todayAccess() int {
	var n int
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM access_log WHERE substr(created_at,1,10)=?", time.Now().Format("2006-01-02")).Scan(&n)
	return n
}

func (a *App) adminBackup(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	st := getSettings(a.DB)
	body := `<section class="panel"><h2>整站备份</h2><p class="meta">下载包含 SQLite 一致性快照、上传文件、主题样式、.env/端口/Nginx/systemd/TLS 配置的迁移包；不含日志。</p><a class="btn" href="/admin/backup/download">下载整站迁移包</a> <a class="btn ghost" href="/admin/export/posts">导出文章 JSON</a></section>` +
		a.adminAutoBackupHTML(st) +
		a.adminRestoreHTML() +
		a.adminDataInitHTML() +
		`<section class="panel form"><h2>导入文章 JSON</h2><form method="post" action="/admin/import-posts" enctype="multipart/form-data"><input type="file" name="file" accept="application/json,.json" required><button class="btn" type="submit">导入</button></form><p class="meta">支持本程序导出的 JSON；按标题与创建时间合并，重复不新增。</p></section>`
	a.renderAdmin(w, r, u, "备份与迁移", "整站包与文章 JSON", "backup", body, r.URL.Query().Get("msg"))
}

func (a *App) adminExportPosts(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	data, err := exportPosts(a.DB)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	name := "myblog-posts-" + time.Now().Format("20060102-1504") + ".json"
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(data)
}

func (a *App) adminImport(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	body := `<section class="panel form"><h2>从 URL 导入文章</h2><form method="post" action="/admin/import"><label>文章 URL（每行一个）<textarea name="urls" rows="6" placeholder="https://example.com/post"></textarea></label><div class="formrow"><label>默认分类<select name="category">` + catOptions(a.DB, "系统") + `</select></label><label class="chk"><input type="checkbox" name="publish" value="1" checked>直接发布</label></div><button class="btn" type="submit">开始导入</button></form><p class="meta">抓取网页正文并转为 Markdown；复杂页面可能只保留主要段落。</p></section>`
	a.renderAdmin(w, r, u, "导入文章", "从外部 URL 抓取", "import", body, r.URL.Query().Get("msg"))
}

// adminMusic 是 2.16.0 起独立出来的「背景音乐」模块：
// 一份歌单、一个开关、一个音量，前台播放器只认这里，跟主题彻底解耦。
func (a *App) adminMusic(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	st := getSettings(a.DB)
	list := musicTracks(st)
	vol := strings.TrimSpace(st["music_volume"])
	if vol == "" {
		vol = "45"
	}
	var rows strings.Builder
	for i, t := range list {
		origin := "站内"
		if strings.HasPrefix(t.URL, "http://") || strings.HasPrefix(t.URL, "https://") {
			origin = "外链"
		}
		rows.WriteString(`<tr><td>` + strconv.Itoa(i+1) + `</td><td>` + esc(t.Name) + `</td><td><code>` + esc(t.URL) + `</code></td><td>` + origin + `</td></tr>`)
	}
	if rows.Len() == 0 {
		rows.WriteString(`<tr><td colspan="4">还没有曲目。粘贴音频地址，或直接在下面上传音频文件。</td></tr>`)
	}
	state := "已关闭，前台不显示播放器"
	if st["music_on"] == "1" {
		state = "已开启，共 " + strconv.Itoa(len(list)) + " 首"
	}
	body := `<section class="panel form"><h2>背景音乐<span class="meta" style="font-weight:400;margin-left:8px">` + esc(state) + `</span></h2>` +
		`<form method="post" action="/admin/music/save">` +
		`<label class="chk"><input type="checkbox" name="music_on" value="1"` + checked(st["music_on"] == "1") + `>在左下角显示播放器</label>` +
		`<div class="formrow"><label>默认音量（0–100）<input name="music_volume" type="number" min="0" max="100" value="` + esc(vol) + `"></label><label class="chk"><input type="checkbox" name="music_autoplay" value="1"` + checked(st["music_autoplay"] == "1") + `>进站尝试自动播放</label></div>` +
		`<label>歌单（每行一首：名称 | 音频地址）<textarea name="music_tracks" rows="8" placeholder="夜航 | /static/music/night.mp3&#10;旧纸 | https://cdn.example.com/sepia.mp3">` + esc(st["music_tracks"]) + `</textarea></label>` +
		`<button class="btn" type="submit">保存</button>` +
		`</form>` +
		`<p class="meta">音乐与主题、背景都无关：访客怎么切主题，播的都是这一份歌单；歌单为空或关掉开关时，前台不出现播放器。地址可写站内路径（如 <code>/static/music/night.mp3</code>，文件放服务器 <code>/opt/myblog/static/music/</code>）或 https 外链。播放器里的音量记在访客本地，不传服务器；「自动播放」多数浏览器会拦截，拦下后访客点一下圆钮即可。</p>` +
		`</section>` +
		`<section class="panel"><h2>当前歌单</h2><div class="adm-table"><table class="tbl"><thead><tr><th>#</th><th>名称</th><th>地址</th><th>来源</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>上传音频</h2><form method="post" action="/admin/music/upload" enctype="multipart/form-data"><input type="file" name="file" accept="audio/*,.mp3,.ogg,.wav,.m4a,.flac" required><button class="btn" type="submit">上传并加入歌单</button></form><p class="meta">支持 MP3 / OGG / WAV / M4A / FLAC，单个不超过 20MB；文件存到本站 <code>/static/uploads/</code>，上传成功会自动追加到歌单末尾并自动开启播放器。</p></section>`
	a.renderAdmin(w, r, u, "背景音乐", "歌单、音量与播放器开关", "music", body, r.URL.Query().Get("msg"))
}

func catOptions(db *sql.DB, cur string) string {
	var b strings.Builder
	for _, c := range catRows(db, true) {
		sel := ""
		if c.Name == cur {
			sel = " selected"
		}
		b.WriteString(`<option value="` + esc(c.Name) + `"` + sel + `>` + esc(c.Name) + `</option>`)
	}
	return b.String()
}

func groupsAll(db *sql.DB) []Group {
	rows, err := db.Query("SELECT id,name,COALESCE(note,''),COALESCE(sort,0),COALESCE(enabled,1) FROM user_groups ORDER BY sort,id")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		if rows.Scan(&g.ID, &g.Name, &g.Note, &g.Sort, &g.Enabled) == nil {
			out = append(out, g)
		}
	}
	return out
}
