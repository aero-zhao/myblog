package main

import (
	"database/sql"
	"strconv"
	"strings"
)

type postGrant struct {
	UserID   int64
	Username string
	Realname string
	Grantor  string
	Created  string
}

func sharedPostIDs(db *sql.DB, userID int64) map[int64]bool {
	out := map[int64]bool{}
	if db == nil || userID <= 0 {
		return out
	}
	rows, err := db.Query("SELECT post_id FROM post_perms WHERE user_id=?", userID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func postGrants(db *sql.DB, postID int64) []postGrant {
	if db == nil || postID <= 0 {
		return nil
	}
	rows, err := db.Query(`SELECT pp.user_id,COALESCE(x.username,''),COALESCE(x.realname,''),COALESCE(b.username,''),COALESCE(pp.created_at,'')
		FROM post_perms pp
		LEFT JOIN users x ON x.id=pp.user_id
		LEFT JOIN users b ON b.id=pp.granted_by
		WHERE pp.post_id=? ORDER BY pp.id`, postID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []postGrant
	for rows.Next() {
		var g postGrant
		if rows.Scan(&g.UserID, &g.Username, &g.Realname, &g.Grantor, &g.Created) == nil {
			out = append(out, g)
		}
	}
	return out
}

func (a *App) postShareHTML(p *Post, u *User, lang string) string {
	if p == nil || u == nil || p.ID <= 0 {
		return ""
	}
	manage := u.Role == "admin" || p.AuthorID == u.ID
	grants := postGrants(a.DB, p.ID)
	var trs strings.Builder
	for _, g := range grants {
		name := g.Username
		if g.Realname != "" && lang != "en" {
			name += "（" + g.Realname + "）"
		}
		by := g.Grantor
		if by == "" {
			by = "-"
		}
		op := "-"
		if manage {
			op = `<form method="post" action="/admin/post/grant" onsubmit="return confirm('` + esc(tr(lang, "撤销这条授权？", "Revoke this grant?")) + `')"><input type="hidden" name="act" value="del"><input type="hidden" name="back" value="post"><input type="hidden" name="post_id" value="` + strconv.FormatInt(p.ID, 10) + `"><input type="hidden" name="user_id" value="` + strconv.FormatInt(g.UserID, 10) + `"><button class="mini danger" type="submit">` + esc(tr(lang, "撤销", "Revoke")) + `</button></form>`
		}
		trs.WriteString(`<tr><td>` + esc(name) + `</td><td>` + esc(by) + `</td><td>` + esc(shortTime(g.Created)) + `</td><td class="ops">` + op + `</td></tr>`)
	}
	if trs.Len() == 0 {
		trs.WriteString(`<tr><td colspan="4" class="meta">` + esc(tr(lang, "尚未授权其他账号。", "No shared editors yet.")) + `</td></tr>`)
	}
	var add string
	if manage {
		granted := map[int64]bool{}
		for _, g := range grants {
			granted[g.UserID] = true
		}
		var opts strings.Builder
		for _, x := range allUsers(a.DB) {
			if x.ID == p.AuthorID || x.ID == u.ID || x.Enabled != 1 || granted[x.ID] {
				continue
			}
			opts.WriteString(`<option value="` + strconv.FormatInt(x.ID, 10) + `">` + esc(userLabel(x)) + `</option>`)
		}
		if opts.Len() > 0 {
			add = `<form method="post" action="/admin/post/grant" class="formrow post-share-add"><input type="hidden" name="back" value="post"><input type="hidden" name="post_id" value="` + strconv.FormatInt(p.ID, 10) + `"><label>` + esc(tr(lang, "选择账号", "Account")) + `<select name="user_id" required><option value="">` + esc(tr(lang, "请选择账号", "Select an account")) + `</option>` + opts.String() + `</select></label><button class="btn" type="submit">` + esc(tr(lang, "添加授权", "Add grant")) + `</button></form>`
		} else {
			add = `<p class="meta">` + esc(tr(lang, "没有可授权的启用账号。先到 ", "No enabled accounts available to grant. Create one in ")) + `<a href="/admin/users">` + esc(tr(lang, "用户管理", "Users")) + `</a>` + esc(tr(lang, " 添加，再回来授权。", " first, then come back.")) + `</p>`
		}
	} else {
		add = `<p class="meta">` + esc(tr(lang, "只有作者本人或管理员可以新增或撤销授权。", "Only the author or an admin can add or revoke grants.")) + `</p>`
	}
	return `<section class="panel form post-share" id="post-share"><h2>` + esc(tr(lang, "共享编辑权限", "Shared editing")) + ` <span class="adm-hint">` + esc(tr(lang, "只增加编辑权，不改变文章署名", "Adds edit permission without changing authorship")) + `</span></h2>` +
		`<p class="meta">` + esc(tr(lang, "被授权账号可以修改正文、分类和下载资源，不能删除文章或继续授权。", "Granted accounts can edit the body, category and downloads, but cannot delete the post or grant others.")) + `</p>` +
		`<div class="adm-table"><table class="tbl"><thead><tr><th>` + esc(tr(lang, "账号", "Account")) + `</th><th>` + esc(tr(lang, "授权人", "Grantor")) + `</th><th>` + esc(tr(lang, "时间", "Date")) + `</th><th>` + esc(tr(lang, "操作", "Action")) + `</th></tr></thead><tbody>` + trs.String() + `</tbody></table></div>` + add + `</section>`
}
