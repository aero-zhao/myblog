package main

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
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
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "all"
	}
	pg, _ := strconv.Atoi(r.URL.Query().Get("pg"))
	if pg < 1 {
		pg = 1
	}
	all, _ := a.allPosts()
	needle := strings.ToLower(q)
	var filtered []Post
	visibleAll := 0
	for _, p := range all {
		if u.Role != "admin" && p.AuthorID != u.ID {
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
		filtered = append(filtered, p)
	}
	size := 20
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
		rows.WriteString(`<tr><td class="pick"><input type="checkbox" name="ids" value="` + strconv.FormatInt(p.ID, 10) + `"></td><td>` + strconv.FormatInt(p.ID, 10) + `</td><td><a href="/admin/post?id=` + strconv.FormatInt(p.ID, 10) + `">` + esc(p.Title) + `</a></td><td>` + esc(p.Category) + `</td><td>` + esc(p.Author) + `</td><td>` + state + `</td><td>` + esc(cutDate(p.CreatedAt)) + `</td><td class="ops"><a class="mini" href="/admin/post?id=` + strconv.FormatInt(p.ID, 10) + `">编辑</a><a class="mini" href="/admin/links?post_id=` + strconv.FormatInt(p.ID, 10) + `">资源</a></td></tr>`)
	}
	if rows.Len() == 0 {
		rows.WriteString(`<tr><td colspan="8" class="meta">暂无文章</td></tr>`)
	}
	var statusHTML strings.Builder
	type sf struct{ k, label, count string }
	var pub, draft, pending int
	for _, p := range all {
		if u.Role != "admin" && p.AuthorID != u.ID {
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
		statusHTML.WriteString(`<a class="` + strings.TrimSpace(on) + `" href="/admin?status=` + x.k + `&q=` + urlq(q) + `">` + x.label + ` <b>` + x.count + `</b></a>`)
	}
	var grantOpts strings.Builder
	if u.Role == "admin" {
		grantOpts.WriteString(`<option value="">授权目标账号</option>`)
		for _, x := range allUsers(a.DB) {
			grantOpts.WriteString(`<option value="` + strconv.FormatInt(x.ID, 10) + `">` + esc(userLabel(x)) + `</option>`)
		}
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
		{"/admin/access", "访问统计", "来源、路径与趋势"},
		{"/admin/manual", "使用手册", "后台操作说明"},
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
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM users WHERE role='admin' AND password=?", hashPW("Admin@12345")).Scan(&weak)
		if weak > 0 {
			secWarn = append(secWarn, "检测到管理员账号仍在使用初始密码，请尽快到“用户与权限”修改。")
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
		`<form class="adm-search" method="get" action="/admin"><input type="hidden" name="status" value="` + esc(status) + `"><input type="text" name="q" value="` + esc(q) + `" placeholder="搜索标题、摘要、正文、标签"><button class="btn" type="submit">搜索</button></form>` +
		`<form method="post" action="/admin/posts/batch"><div class="adm-table"><table class="tbl"><thead><tr><th class="pick">选</th><th>ID</th><th>标题</th><th>分类</th><th>作者</th><th>状态</th><th>日期</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div><div class="adm-batch"><label class="chk"><input type="checkbox" onclick="var c=this;document.querySelectorAll('input[name=ids]').forEach(function(x){x.checked=c.checked})">全选</label><button class="btn ghost" name="act" value="publish">批量发布</button><button class="btn ghost" name="act" value="draft">批量下架</button><button class="btn ghost" name="act" value="delete" onclick="return confirm('确定将选中的文章移入回收站？')">移入回收站</button>` + func() string {
		if grantOpts.Len() > 0 {
			return `<select name="grant_user" aria-label="批量授权目标账号">` + grantOpts.String() + `</select><button class="btn ghost" name="act" value="grant">批量授权</button>`
		}
		return ""
	}() + `</div></form>` +
		adminPager("/admin", pg, pages, len(filtered), q, status) + `</section>`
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
		`<section class="panel"><h2>回收站 <span class="adm-hint">删除文章先进入这里，可恢复</span></h2><p class="meta">保留天数在「站点设置 → 回收站保留天数」中调整，设为 0 表示不自动清理。到期任务由后台每 30 分钟检查一次。</p>` +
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

func adminPager(base string, page, pages, total int, q, status string) string {
	if pages <= 1 {
		return `<p class="adm-page-meta">共 ` + strconv.Itoa(total) + ` 篇</p>`
	}
	var b strings.Builder
	b.WriteString(`<nav class="adm-pager">`)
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
			b.WriteString(`<a href="` + base + `?status=` + urlq(status) + `&q=` + urlq(q) + `&pg=` + strconv.Itoa(p) + `">` + strconv.Itoa(p) + `</a>`)
		}
	}
	b.WriteString(`</nav><p class="adm-page-meta">共 ` + strconv.Itoa(total) + ` 篇</p>`)
	return b.String()
}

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
	editFormat := p.ContentFormat
	if p.ID == 0 {
		editFormat = "md"
	} else if editFormat != "md" {
		editFormat = "html"
	}
	editContent := p.Content
	if editFormat == "md" {
		editContent = p.ContentMD
	}
	body := `<form method="post" action="/admin/post/save" class="panel form"><input type="hidden" name="id" value="` + editID + `">` +
		`<div class="formrow"><label>标题<input name="title" value="` + esc(p.Title) + `" required maxlength="200"></label><label>分类<select name="category">` + catOpts.String() + `</select></label><label>发布日期<input name="created_at" value="` + esc(p.CreatedAt) + `" placeholder="2026-11-30 10:00"></label></div>` +
		`<label>摘要<textarea name="summary" rows="2" maxlength="300">` + esc(p.Summary) + `</textarea></label>` +
		`<label>标签<input name="tags" value="` + esc(p.Tags) + `" placeholder="用逗号分隔"></label>` +
		`<label>正文格式<select name="content_format"><option value="md"` + selIf(editFormat == "md") + `>Markdown（推荐）</option><option value="html"` + selIf(editFormat == "html") + `>HTML</option></select></label>` +
		`<label>正文<textarea name="content" rows="22" class="code-editor">` + esc(editContent) + `</textarea></label>` +
		`<div class="chk"><label><input type="checkbox" name="published" value="1"` + checked(p.Published == 1) + `>发布</label></div>` +
		`<h3>下载资源</h3><div id="dlRows">` + dlRows.String() + `</div><button type="button" class="mini" id="dlAdd">+ 添加下载项</button>` +
		`<div style="margin-top:16px"><button class="btn" type="submit">保存文章</button> <a class="mini" href="/admin">返回列表</a></div></form>` +
		`<script>(function(){var rows=document.getElementById("dlRows"),add=document.getElementById("dlAdd");if(!rows||!add)return;function clr(r){r.querySelectorAll("input").forEach(function(x){if(x.type==="checkbox")x.checked=false;else x.value="";});r.querySelectorAll("select").forEach(function(x){x.selectedIndex=0;});}function ren(){var rs=rows.querySelectorAll(".dlrow");rs.forEach(function(r,i){var no=r.querySelector(".dlrow-no");if(no)no.textContent="下载项 "+(i+1);var del=r.querySelector(".dlrow-del");if(del)del.textContent=rs.length>1?"删除本行":"清空本行";});}add.onclick=function(){var f=rows.querySelector(".dlrow");if(!f)return;var r=f.cloneNode(true);clr(r);rows.appendChild(r);ren();};rows.addEventListener("click",function(e){var b=e.target.closest?e.target.closest(".dlrow-del"):null;if(!b)return;var r=b.closest(".dlrow");if(!r)return;var rs=rows.querySelectorAll(".dlrow");if(rs.length>1){r.remove();}else{clr(r);}ren();});})();</script>`
	_ = p
	_ = id
	a.renderAdmin(w, r, u, "编辑文章", "支持 Markdown、标签与多条下载资源", "post", body, r.URL.Query().Get("msg"))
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
	var rows strings.Builder
	for _, c := range cats {
		rows.WriteString(`<tr><td>` + strconv.FormatInt(c.ID, 10) + `</td><td>` + esc(c.Name) + `</td><td>` + esc(c.Desc) + `</td><td>` + strconv.Itoa(c.Sort) + `</td><td>` + map[bool]string{true: "启用", false: "停用"}[c.Enabled == 1] + `</td><td class="ops"><form method="post" action="/admin/cats/save"><input type="hidden" name="id" value="` + strconv.FormatInt(c.ID, 10) + `"><button class="mini" name="act" value="toggle">切换</button></form><form method="post" action="/admin/cats/save"><input type="hidden" name="id" value="` + strconv.FormatInt(c.ID, 10) + `"><button class="mini danger" name="act" value="delete" onclick="return confirm('删除分类？')">删除</button></form></td></tr>`)
	}
	body := `<section class="panel"><h2>分类列表</h2><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>名称</th><th>描述</th><th>排序</th><th>状态</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></section>` +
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
	only := r.URL.Query().Get("only")
	q := "SELECT id,name,contact,content,ip,ua,created_at,visible FROM guestbook"
	if only == "hidden" {
		q += " WHERE visible=0"
	}
	q += " ORDER BY id DESC LIMIT 200"
	rows, _ := a.DB.Query(q)
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var x Guestbook
			if rows.Scan(&x.ID, &x.Name, &x.Contact, &x.Content, &x.IP, &x.UA, &x.CreatedAt, &x.Visible) == nil {
				list.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td>` + esc(x.Name) + `</td><td class="fbcell">` + esc(x.Content) + `</td><td>` + esc(x.Contact) + `</td><td>` + esc(x.IP) + `</td><td>` + esc(cutDate(x.CreatedAt)) + `</td><td>` + map[bool]string{true: "显示", false: "隐藏"}[x.Visible == 1] + `</td><td class="ops"><form method="post" action="/admin/guestbook/toggle"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini">切换</button></form><form method="post" action="/admin/guestbook/delete"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><button class="mini danger" onclick="return confirm('删除？')">删除</button></form></td></tr>`)
			}
		}
		rows.Close()
	}
	body := `<section class="panel"><h2>留言板</h2><div class="adm-status"><a href="/admin/guestbook" class="` + map[bool]string{true: "on", false: ""}[only == ""] + `">全部</a><a href="/admin/guestbook?only=hidden" class="` + map[bool]string{true: "on", false: ""}[only == "hidden"] + `">已隐藏</a></div><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>昵称</th><th>内容</th><th>联系方式</th><th>IP</th><th>时间</th><th>状态</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section>`
	a.renderAdmin(w, r, u, "留言板", "访客留言与联系方式", "guestbook", body, r.URL.Query().Get("msg"))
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
	rows, _ := a.DB.Query("SELECT id,username,COALESCE(realname,''),COALESCE(role,'editor'),COALESCE(enabled,1),COALESCE(need_review,0),COALESCE(group_id,0),COALESCE(created_at,''),COALESCE(last_login,''),COALESCE(failed_count,0),COALESCE(locked_until,0) FROM users ORDER BY id")
	var list strings.Builder
	if rows != nil {
		for rows.Next() {
			var x User
			if rows.Scan(&x.ID, &x.Username, &x.Realname, &x.Role, &x.Enabled, &x.NeedReview, &x.GroupID, &x.CreatedAt, &x.LastLogin, &x.FailedCount, &x.LockedUntil) == nil {
				state := `<span class="ustate on">启用</span>`
				if x.Enabled != 1 {
					state = `<span class="ustate off">禁用</span>`
				}
				list.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td><b class="u-name">` + esc(x.Username) + `</b><br><span class="meta">` + esc(x.Realname) + `</span></td><td>` + map[string]string{"admin": "管理员", "editor": "编辑"}[x.Role] + `</td><td>` + state + `</td><td>` + map[bool]string{true: "需要", false: "免审"}[x.NeedReview == 1] + `</td><td>` + esc(x.LastLogin) + `</td><td class="u-actions"><form method="post" action="/admin/users/save"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="toggle"><button class="mini">切换状态</button></form><form method="post" action="/admin/users/save"><input type="hidden" name="id" value="` + strconv.FormatInt(x.ID, 10) + `"><input type="hidden" name="act" value="delete"><button class="mini danger" onclick="return confirm('删除用户？')">删除</button></form></td></tr>`)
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
	body := `<section class="panel"><h2>用户列表</h2><div class="adm-table"><table class="tbl user-tbl"><thead><tr><th>ID</th><th>用户名</th><th>角色</th><th>状态</th><th>审核</th><th>最近登录</th><th>操作</th></tr></thead><tbody>` + list.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>新增 / 编辑用户</h2><form method="post" action="/admin/users/save"><div class="formrow"><label>用户 ID<input name="id" placeholder="新增留空"></label><label>用户名<input name="username" required></label><label>显示名<input name="realname"></label><label>密码<input name="password" type="password" placeholder="编辑时留空不改"></label><label>角色<select name="role"><option value="editor">编辑</option><option value="admin">管理员</option></select></label><label>用户组<select name="group_id">` + groupOpts.String() + `</select></label></div><label class="chk"><input type="checkbox" name="enabled" value="1" checked>启用</label><label class="chk"><input type="checkbox" name="need_review" value="1">需要投稿审核</label><button class="btn" type="submit">保存用户</button></form></section>` +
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
	curTheme := st["default_theme"]
	if curTheme == "" {
		curTheme = "dark"
	}
	var themeCards strings.Builder
	for _, t := range themeList {
		checked := ""
		if curTheme == t[0] {
			checked = " checked"
		}
		themeCards.WriteString(`<label class="theme-card"><input type="radio" name="default_theme" value="` + t[0] + `"` + checked + `><span class="tname">` + esc(t[1]) + `</span><span class="tdesc">` + esc(t[2]) + `</span></label>`)
	}
	pageOpts := ""
	for _, n := range []string{"8", "10", "12", "15", "20", "30"} {
		sel := ""
		if st["page_size"] == n {
			sel = " selected"
		}
		pageOpts += `<option value="` + n + `"` + sel + `>` + n + ` 篇</option>`
	}
	logoPreview := `<p class="meta">当前未设置图片 Logo，使用站点标题首字作为默认标识。</p>`
	if v := normLogo(st["site_logo"]); v != "" {
		logoPreview = `<div class="site-logo-preview"><img src="` + esc(v) + `" alt="当前 Logo"></div>`
	}
	body := `<form method="post" action="/admin/settings" class="panel form" enctype="multipart/form-data"><h2>站点设置</h2>` +
		`<div class="formrow"><label>站点标题<input name="site_title" value="` + esc(st["site_title"]) + `"></label><label>副标题<input name="site_sub" value="` + esc(st["site_sub"]) + `"></label><label>建站日期<input name="site_start" value="` + esc(st["site_start"]) + `" placeholder="YYYY-MM-DD"></label></div>` +
		`<label>首页站长自述<textarea name="site_about" rows="6">` + esc(st["site_about"]) + `</textarea></label>` +
		`<label>默认主题（前台与后台共用）</label><div class="theme-grid">` + themeCards.String() + `</div>` +
		`<div class="formrow"><label>每页篇数<select name="page_size">` + pageOpts + `</select></label><label>列表版式<select name="list_cols"><option value="2"` + selected(st["list_cols"] == "2") + `>双列</option><option value="1"` + selected(st["list_cols"] == "1") + `>单列</option></select></label></div>` +
		`<div class="formrow"><label>联系邮箱<input name="contact_email" value="` + esc(st["contact_email"]) + `"></label><label>QQ<input name="contact_qq" value="` + esc(st["contact_qq"]) + `"></label><label>微信<input name="contact_wechat" value="` + esc(st["contact_wechat"]) + `"></label><label>其他联系方式<input name="contact_other" value="` + esc(st["contact_other"]) + `"></label></div>` +
		`<div class="formrow"><label>ICP 备案号<input name="icp_no" value="` + esc(st["icp_no"]) + `"></label><label>ICP 链接<input name="icp_url" value="` + esc(st["icp_url"]) + `"></label><label>公安备案号<input name="police_no" value="` + esc(st["police_no"]) + `"></label><label>公安备案链接<input name="police_url" value="` + esc(st["police_url"]) + `"></label></div>` +
		`<label>GitHub 仓库地址（留空隐藏右上角入口）<input name="site_github" value="` + esc(st["site_github"]) + `" placeholder="https://github.com/用户名/仓库"></label>` +
		`<label>右上角友链补充（每行 名称 | 链接）<textarea name="friend_links" rows="4">` + esc(st["friend_links"]) + `</textarea></label>` +
		`<label>下载网盘选项（每行一个；文章编辑时下拉选择，留空恢复默认）<textarea name="dl_providers" rows="6">` + esc(st["dl_providers"]) + `</textarea></label>` +
		`<label>回收站保留天数（0 表示不自动清理，默认 30 天）<input name="trash_keep_days" type="number" min="0" max="3650" value="` + esc(st["trash_keep_days"]) + `"></label>` +
		`<div class="formrow"><label>投稿审核<select name="review_mode"><option value="off"` + selected(st["review_mode"] == "off") + `>关闭</option><option value="all"` + selected(st["review_mode"] == "all") + `>全部编辑</option><option value="specific"` + selected(st["review_mode"] == "specific" || st["review_mode"] == "some") + `>仅指定人员</option></select></label><label>会话有效期（分钟）<input name="session_ttl" type="number" value="` + esc(st["session_ttl"]) + `"></label><label>无操作超时（分钟，0 关闭）<input name="session_idle" type="number" value="` + esc(st["session_idle"]) + `"></label></div>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="feedback_on" value="1"` + checked(st["feedback_on"] == "1") + `>反馈入口</label><label class="chk"><input type="checkbox" name="guestbook_on" value="1"` + checked(st["guestbook_on"] == "1") + `>留言板</label><label class="chk"><input type="checkbox" name="link_apply_on" value="1"` + checked(st["link_apply_on"] == "1") + `>友链申请</label></div>` +
		`<div class="formrow"><label>提交成功后返回首页（秒，0 表示不自动返回）<input name="form_back_sec" type="number" min="0" max="120" value="` + esc(st["form_back_sec"]) + `"></label></div>` +
		`<label>留言板说明<textarea name="guestbook_intro" rows="2">` + esc(st["guestbook_intro"]) + `</textarea></label>` +
		`<label>友链申请说明<textarea name="apply_intro" rows="2">` + esc(st["apply_intro"]) + `</textarea></label>` +
		`<label>反馈建议说明<textarea name="feedback_intro" rows="2">` + esc(st["feedback_intro"]) + `</textarea></label>` +
		`<div class="formrow"><label class="chk"><input type="checkbox" name="access_on" value="1"` + checked(st["access_on"] == "1") + `>访问统计</label><label class="chk"><input type="checkbox" name="sec_on" value="1"` + checked(st["sec_on"] == "1") + `>安全策略</label><label class="chk"><input type="checkbox" name="sec_block_paths" value="1"` + checked(st["sec_block_paths"] == "1") + `>可疑路径拦截</label><label class="chk"><input type="checkbox" name="trust_proxy" value="1"` + checked(st["trust_proxy"] == "1") + `>信任反代 X-Forwarded-For</label></div>` +
		`<div class="formrow"><label>限流（次/分钟/IP）<input name="sec_rate" type="number" value="` + esc(st["sec_rate"]) + `"></label><label>超限封禁（分钟）<input name="sec_ban_min" type="number" value="` + esc(st["sec_ban_min"]) + `"></label><label>访问日志保留天数<input name="access_keep_days" type="number" value="` + esc(st["access_keep_days"]) + `"></label></div>` +
		`<label>站点 Logo 上传<input type="file" name="logo_file" accept="image/*"></label><label>站点 Logo 地址<input name="site_logo" value="` + esc(st["site_logo"]) + `" placeholder="https:// 或 /static/..."></label>` + logoPreview +
		`<button class="btn" type="submit">保存设置</button></form>`
	a.renderAdmin(w, r, u, "站点设置", "站点信息、主题、安全与开关", "settings", body, r.URL.Query().Get("msg"))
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
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days < 1 || days > 90 {
		days = 7
	}
	ipf := strings.TrimSpace(r.URL.Query().Get("ip"))
	total, uniq, today, blocked := a.accessCounts()
	var trend strings.Builder
	for i := days - 1; i >= 0; i-- {
		d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
		var n int
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM access_log WHERE substr(created_at,1,10)=?", d).Scan(&n)
		trend.WriteString(`<div class="bar"><span>` + d[5:] + `</span><i style="width:` + strconv.Itoa(n*100/maxInt(total, 1)) + `%"></i><b>` + strconv.Itoa(n) + `</b></div>`)
	}
	q := "SELECT ip,path,status,created_at FROM access_log"
	var args []any
	if ipf != "" {
		q += " WHERE ip LIKE ? OR path LIKE ?"
		args = append(args, "%"+ipf+"%", "%"+ipf+"%")
	}
	q += " ORDER BY id DESC LIMIT 100"
	rows, _ := a.DB.Query(q, args...)
	var logs strings.Builder
	if rows != nil {
		for rows.Next() {
			var ip, path, created string
			var status int
			if rows.Scan(&ip, &path, &status, &created) == nil {
				logs.WriteString(`<tr><td>` + esc(ip) + `</td><td class="urlcell">` + esc(path) + `</td><td>` + strconv.Itoa(status) + `</td><td>` + esc(created) + `</td></tr>`)
			}
		}
		rows.Close()
	}
	body := `<div class="adm-stats"><div class="adm-stat"><span class="k">累计访问</span><b>` + strconv.Itoa(total) + `</b></div><div class="adm-stat"><span class="k">独立 IP</span><b>` + strconv.Itoa(uniq) + `</b></div><div class="adm-stat"><span class="k">今日</span><b>` + strconv.Itoa(today) + `</b></div><div class="adm-stat"><span class="k">拦截</span><b>` + strconv.Itoa(blocked) + `</b></div></div>` +
		`<section class="panel"><h2>按天趋势</h2><div class="trend">` + trend.String() + `</div></section>` +
		`<section class="panel"><h2>访问日志</h2><form class="adm-search" method="get"><input type="text" name="ip" value="` + esc(ipf) + `" placeholder="按 IP 或路径筛选"><button class="btn">筛选</button></form><div class="adm-table"><table class="tbl"><thead><tr><th>IP</th><th>路径</th><th>状态</th><th>时间</th></tr></thead><tbody>` + logs.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>IP 规则</h2><form method="post" action="/admin/access/rule" class="formrow"><label>IP / CIDR / 前缀<input name="ip" required placeholder="1.2.3.4 或 1.2.3.0/24"></label><label>类型<select name="mode"><option value="black">黑名单</option><option value="white">白名单</option></select></label><label>备注<input name="note"></label><label>有效期<input name="expires_at" placeholder="YYYY-MM-DD HH:MM，可空"></label><button class="btn" type="submit">添加</button></form></section>`
	a.renderAdmin(w, r, u, "访问统计", "访问量、来源与安全拦截", "access", body, r.URL.Query().Get("msg"))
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
	body := `<section class="panel"><h2>整站备份</h2><p class="meta">下载包含 SQLite 数据库、上传文件和静态资源的迁移包；不含日志。</p><a class="btn" href="/admin/backup/download">下载整站迁移包</a> <a class="btn ghost" href="/admin/export/posts">导出文章 JSON</a></section>` +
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

func (a *App) adminManual(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	data, _ := os.ReadFile(filepath.Join(a.Cfg.BaseDir, "DEPLOY.md"))
	body := `<article class="panel"><div class="content">` + mdToHTML(string(data)) + `</div></article>`
	a.renderAdmin(w, r, u, "部署手册", "生产部署、Nginx、SSL 与排障", "manual", body, "")
}

func (a *App) adminImport(w http.ResponseWriter, r *http.Request) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	body := `<section class="panel form"><h2>从 URL 导入文章</h2><form method="post" action="/admin/import"><label>文章 URL（每行一个）<textarea name="urls" rows="6" placeholder="https://example.com/post"></textarea></label><div class="formrow"><label>默认分类<select name="category">` + catOptions(a.DB, "系统") + `</select></label><label class="chk"><input type="checkbox" name="publish" value="1" checked>直接发布</label></div><button class="btn" type="submit">开始导入</button></form><p class="meta">抓取网页正文并转为 Markdown；复杂页面可能只保留主要段落。</p></section>`
	a.renderAdmin(w, r, u, "导入文章", "从外部 URL 抓取", "import", body, r.URL.Query().Get("msg"))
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
