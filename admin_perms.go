package main

import (
	"database/sql"
	"log"
	"net/http"
	"strconv"
	"strings"
)

func shortTime(s string) string {
	if len(s) >= 16 {
		return s[:16]
	}
	return s
}

func allUsers(db *sql.DB) []User {
	rows, err := db.Query("SELECT id,username,COALESCE(password,''),COALESCE(realname,''),COALESCE(role,'editor'),COALESCE(enabled,1),COALESCE(need_review,0),COALESCE(group_id,0),COALESCE(created_at,''),COALESCE(last_login,''),COALESCE(failed_count,0),COALESCE(locked_until,0),COALESCE(must_change_password,0),COALESCE(totp_enabled,0),COALESCE(totp_secret,''),COALESCE(totp_recovery,'') FROM users ORDER BY role,id")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if rows.Scan(&u.ID, &u.Username, &u.Password, &u.Realname, &u.Role, &u.Enabled, &u.NeedReview, &u.GroupID, &u.CreatedAt, &u.LastLogin, &u.FailedCount, &u.LockedUntil, &u.MustChangePass, &u.TOTPEnabled, &u.TOTPSecret, &u.TOTPRecovery) == nil {
			out = append(out, u)
		}
	}
	return out
}

func roleCN(role string) string {
	if role == "admin" {
		return "管理员"
	}
	return "编辑"
}

func userLabel(u User) string {
	if u.Realname != "" {
		return u.Username + "（" + u.Realname + "）"
	}
	return u.Username
}

func (a *App) adminPerms(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	var totalPosts, sharedPosts, grants, editors int
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE deleted_at=''").Scan(&totalPosts)
	_ = a.DB.QueryRow("SELECT COUNT(DISTINCT pp.post_id) FROM post_perms pp JOIN posts p ON p.id=pp.post_id WHERE p.deleted_at=''").Scan(&sharedPosts)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM post_perms").Scan(&grants)
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM users WHERE role='editor' AND enabled=1").Scan(&editors)
	rows, err := a.DB.Query(`SELECT pp.post_id,pp.user_id,COALESCE(pp.created_at,''),COALESCE(p.title,''),COALESCE(p.author,''),COALESCE(u.username,''),COALESCE(u.realname,''),COALESCE(b.username,'') FROM post_perms pp LEFT JOIN posts p ON p.id=pp.post_id LEFT JOIN users u ON u.id=pp.user_id LEFT JOIN users b ON b.id=pp.granted_by WHERE COALESCE(p.deleted_at,'')='' ORDER BY pp.created_at DESC,pp.id DESC LIMIT 300`)
	var trs strings.Builder
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var pid, uid int64
			var created, title, pauthor, uname, realname, byname string
			if rows.Scan(&pid, &uid, &created, &title, &pauthor, &uname, &realname, &byname) != nil {
				continue
			}
			if title == "" {
				title = "（文章已删除）"
			}
			if realname != "" {
				uname += "（" + realname + "）"
			}
			if uname == "" {
				uname = "（账号已删除）"
			}
			if byname == "" {
				byname = "admin"
			}
			trs.WriteString(`<tr><td><a href="/admin/post?id=` + strconv.FormatInt(pid, 10) + `">` + esc(title) + `</a></td><td>` + esc(pauthor) + `</td><td>` + esc(uname) + `</td><td>` + esc(byname) + `</td><td>` + esc(shortTime(created)) + `</td><td class="ops"><form method="post" action="/admin/post/grant" onsubmit="return confirm('撤销这条授权？')"><input type="hidden" name="act" value="del"><input type="hidden" name="post_id" value="` + strconv.FormatInt(pid, 10) + `"><input type="hidden" name="user_id" value="` + strconv.FormatInt(uid, 10) + `"><button class="mini danger" type="submit">撤销</button></form></td></tr>`)
		}
	}
	if trs.Len() == 0 {
		trs.WriteString(`<tr><td colspan="6">暂无授权记录</td></tr>`)
	}
	users := allUsers(a.DB)
	var urows strings.Builder
	for _, x := range users {
		var own, shared int
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE author_id=? AND deleted_at=''", x.ID).Scan(&own)
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM post_perms WHERE user_id=?", x.ID).Scan(&shared)
		urows.WriteString(`<tr><td>` + esc(userLabel(x)) + `</td><td>` + esc(roleCN(x.Role)) + `</td><td>` + strconv.Itoa(own) + `</td><td>` + strconv.Itoa(shared) + `</td></tr>`)
	}
	body := `<div class="adm-stats sm"><div class="adm-stat"><span>文章总数</span><b>` + strconv.Itoa(totalPosts) + `</b></div><div class="adm-stat"><span>已被授权文章</span><b>` + strconv.Itoa(sharedPosts) + `</b></div><div class="adm-stat"><span>授权关系</span><b>` + strconv.Itoa(grants) + `</b></div><div class="adm-stat"><span>编辑账号</span><b>` + strconv.Itoa(editors) + `</b></div></div>` +
		`<section class="panel"><h2>批量授权</h2><p class="meta">把某个账号名下的全部文章一次性共享给另一个人，或连同署名一起转移。</p><a class="btn" href="/admin/grant">打开批量授权</a></section>` +
		`<section class="panel"><h2>授权明细 <span class="adm-hint">最近 300 条</span></h2><div class="adm-table"><table class="tbl"><thead><tr><th>文章</th><th>作者</th><th>被授权人</th><th>授权人</th><th>时间</th><th>操作</th></tr></thead><tbody>` + trs.String() + `</tbody></table></div></section>` +
		`<section class="panel form"><h2>新增单篇授权</h2><form method="post" action="/admin/post/grant" class="formrow"><label>文章 ID<input name="post_id" type="number" required></label><label>用户 ID<input name="user_id" type="number" required></label><button class="btn" type="submit">添加授权</button></form><p class="meta">只增加对方的编辑权，不改变文章署名。</p></section>` +
		`<section class="panel"><h2>按账号统计</h2><div class="adm-table"><table class="tbl"><thead><tr><th>账号</th><th>角色</th><th>自己文章</th><th>被授权文章</th></tr></thead><tbody>` + urows.String() + `</tbody></table></div></section>`
	a.renderAdmin(w, r, u, "权限管理", "文章共享授权、撤销、统计与批量交接", "perms", body, r.URL.Query().Get("msg"))
}

func (a *App) adminGrant(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	users := allUsers(a.DB)
	cnt := map[int64]int{}
	gc := map[int64]int{}
	if rows, err := a.DB.Query("SELECT author_id,COUNT(*) FROM posts WHERE deleted_at='' GROUP BY author_id"); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var n int
			if rows.Scan(&id, &n) == nil {
				cnt[id] = n
			}
		}
	}
	if rows, err := a.DB.Query("SELECT user_id,COUNT(*) FROM post_perms GROUP BY user_id"); err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			var n int
			if rows.Scan(&id, &n) == nil {
				gc[id] = n
			}
		}
	}
	var rowsHTML, opts strings.Builder
	for _, x := range users {
		rowsHTML.WriteString(`<tr><td>` + strconv.FormatInt(x.ID, 10) + `</td><td><b>` + esc(x.Username) + `</b></td><td>` + esc(x.Realname) + `</td><td>` + esc(roleCN(x.Role)) + `</td><td>` + strconv.Itoa(cnt[x.ID]) + ` 篇</td><td>` + strconv.Itoa(gc[x.ID]) + ` 篇</td></tr>`)
		opts.WriteString(`<option value="` + strconv.FormatInt(x.ID, 10) + `">` + esc(userLabel(x)) + `（` + strconv.Itoa(cnt[x.ID]) + ` 篇）</option>`)
	}
	body := `<section class="panel"><h2>批量授权 <span class="adm-hint">整账号交接</span></h2><p class="meta"><b>按指定文章授权：</b>去 <a href="/admin">文章列表</a> 勾选文章，在批量工具栏选择目标账号后点「批量授权」。</p><div class="adm-table"><table class="tbl"><thead><tr><th>ID</th><th>账号</th><th>姓名</th><th>角色</th><th>名下文章</th><th>被授权文章</th></tr></thead><tbody>` + rowsHTML.String() + `</tbody></table></div>` +
		`<form method="post" action="/admin/grant/run" class="form"><div class="formrow"><label>源账号<select name="from_user">` + opts.String() + `</select></label><label>目标账号<select name="to_user">` + opts.String() + `</select></label></div><label class="chk"><input type="checkbox" name="move_author" value="1"> 同时转移署名（作者改成目标账号）</label><button class="btn" type="submit">执行批量授权</button></form><p class="meta">共享授权不改变署名；转移署名会把文章归属直接改给对方。</p></section>`
	a.renderAdmin(w, r, u, "批量授权", "一个账号名下的文章，一次性交接给另一个人", "grant", body, r.URL.Query().Get("msg"))
}

func (a *App) runBulkGrant(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	from, _ := strconv.ParseInt(r.FormValue("from_user"), 10, 64)
	to, _ := strconv.ParseInt(r.FormValue("to_user"), 10, 64)
	if from <= 0 || to <= 0 || from == to {
		http.Redirect(w, r, "/admin/grant?msg="+urlq("请选择两个不同的账号"), http.StatusSeeOther)
		return
	}
	var fromName, toName string
	if err := a.DB.QueryRow("SELECT username FROM users WHERE id=?", from).Scan(&fromName); err != nil {
		http.Redirect(w, r, "/admin/grant?msg="+urlq("源账号不存在"), http.StatusSeeOther)
		return
	}
	var toReal, toUser string
	if err := a.DB.QueryRow("SELECT username,COALESCE(realname,'') FROM users WHERE id=?", to).Scan(&toUser, &toReal); err != nil {
		http.Redirect(w, r, "/admin/grant?msg="+urlq("目标账号不存在"), http.StatusSeeOther)
		return
	}
	toName = firstNonEmpty(toReal, toUser)
	move := r.FormValue("move_author") == "1"
	rows, err := a.DB.Query("SELECT id FROM posts WHERE author_id=? AND deleted_at=''", from)
	if err != nil {
		http.Redirect(w, r, "/admin/grant?msg="+urlq("读取文章失败"), http.StatusSeeOther)
		return
	}
	var pids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			pids = append(pids, id)
		}
	}
	rows.Close()
	tx, err := a.DB.Begin()
	if err != nil {
		http.Redirect(w, r, "/admin/grant?msg="+urlq("事务启动失败"), http.StatusSeeOther)
		return
	}
	n := 0
	for _, pid := range pids {
		if move {
			if _, err := tx.Exec("UPDATE posts SET author_id=?,author=? WHERE id=?", to, toName, pid); err == nil {
				_, _ = tx.Exec("DELETE FROM post_perms WHERE post_id=? AND user_id=?", pid, to)
				n++
			}
			continue
		}
		res, err := tx.Exec("INSERT OR IGNORE INTO post_perms(post_id,user_id,granted_by,created_at) VALUES(?,?,?,?)", pid, to, u.ID, nowStr())
		if err == nil {
			if rows, _ := res.RowsAffected(); rows > 0 {
				n++
			}
		}
	}
	if err := tx.Commit(); err != nil {
		http.Redirect(w, r, "/admin/grant?msg="+urlq("提交失败："+err.Error()), http.StatusSeeOther)
		return
	}
	invalidateSiteSummary(a.DB)
	action := "共享授权给"
	if move {
		action = "转移署名给"
	}
	log.Printf("管理员 %s 把 %s 的 %d 篇文章%s %s", u.Username, fromName, n, action, toUser)
	http.Redirect(w, r, "/admin/grant?msg="+urlq("已把 "+strconv.Itoa(n)+" 篇文章"+action+" "+toName), http.StatusSeeOther)
}
