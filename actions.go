package main

import (
	"archive/tar"
	"bytes"
	"database/sql"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func (a *App) handlePost(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/post/") && strings.HasSuffix(path, "/comment") {
		a.postComment(w, r)
		return
	}
	switch path {
	case "/feedback":
		a.postFeedback(w, r)
	case "/guestbook":
		a.postGuestbook(w, r)
	case "/apply-link":
		a.postApplyLink(w, r)
	case "/admin/login":
		if !sameOriginPost(r) {
			http.Error(w, "403 跨站请求已拒绝", http.StatusForbidden)
			return
		}
		_ = r.ParseForm()
		target := a.Auth.login(w, r, r.FormValue("username"), r.FormValue("password"))
		http.Redirect(w, r, target, http.StatusSeeOther)
	case "/admin/2fa":
		if !sameOriginPost(r) {
			http.Error(w, "403 跨站请求已拒绝", http.StatusForbidden)
			return
		}
		_ = r.ParseForm()
		a.verifyTwoFALogin(w, r)
	case "/admin/logout":
		a.Auth.logout(w, r)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
	default:
		a.handleAdminPost(w, r)
	}
}

func (a *App) tooSoon(table, ip string, sec int) bool {
	var created string
	q := "SELECT created_at FROM " + table + " WHERE ip=? ORDER BY id DESC LIMIT 1"
	if err := a.DB.QueryRow(q, ip).Scan(&created); err != nil {
		return false
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", created, time.Local)
	if err != nil {
		return false
	}
	return time.Since(t) < time.Duration(sec)*time.Second
}

func (a *App) postFeedback(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	if st["feedback_on"] != "1" {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	ip := clientIP(a.Cfg, r, st)
	if a.tooSoon("feedback", ip, 30) {
		http.Redirect(w, r, "/feedback?err="+urlq("提交过于频繁，请稍后再试"), http.StatusSeeOther)
		return
	}
	content := strings.TrimSpace(r.FormValue("content"))
	if len([]rune(content)) < 3 || len([]rune(content)) > 500 {
		http.Redirect(w, r, "/feedback?err="+urlq("内容长度需在 3–500 字之间"), http.StatusSeeOther)
		return
	}
	_, err := a.DB.Exec("INSERT INTO feedback(kind,content,contact,page,ip,ua,created_at) VALUES(?,?,?,?,?,?,?)",
		firstNonEmpty(r.FormValue("kind"), "suggest"), content, truncate(r.FormValue("contact"), 80), truncate(r.Referer(), 300), ip, truncate(r.UserAgent(), 300), nowStr())
	if err != nil {
		http.Redirect(w, r, "/feedback?err="+urlq("保存失败"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/submitted?kind=feedback", http.StatusSeeOther)
}

func (a *App) postGuestbook(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	if st["guestbook_on"] != "1" {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	ip := clientIP(a.Cfg, r, st)
	if a.tooSoon("guestbook", ip, 60) {
		http.Redirect(w, r, "/guestbook?err="+urlq("同一 IP 60 秒内只能留言一次"), http.StatusSeeOther)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	content := strings.TrimSpace(r.FormValue("content"))
	if len([]rune(name)) < 1 || len([]rune(content)) < 3 || len([]rune(content)) > 500 {
		http.Redirect(w, r, "/guestbook?err="+urlq("昵称必填，内容 3–500 字"), http.StatusSeeOther)
		return
	}
	_, err := a.DB.Exec("INSERT INTO guestbook(name,contact,content,ip,ua,ip_region,created_at,visible) VALUES(?,?,?,?,?,?,?,1)",
		truncate(name, 30), truncate(r.FormValue("contact"), 80), content, ip, truncate(r.UserAgent(), 300), lookupIPRegion(ip), nowStr())
	if err != nil {
		http.Redirect(w, r, "/guestbook?err="+urlq("保存失败"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/submitted?kind=guestbook", http.StatusSeeOther)
}

// postComment 处理文章评论提交。游客可直接评论：昵称必填、邮箱可选且不公开，
// 是否先审后发由站点设置决定；带蜜罐字段的提交按垃圾保存，不提示成功。
func (a *App) postComment(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	raw := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/post/"), "/comment")
	postID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || st["comments_on"] != "1" {
		http.NotFound(w, r)
		return
	}
	p, err := findPost(a.DB, postID)
	if err != nil || p.Published != 1 {
		http.NotFound(w, r)
		return
	}
	back := "/post/" + strconv.FormatInt(postID, 10)
	fail := func(msg string) {
		http.Redirect(w, r, back+"?cerr="+urlq(msg)+"#comments", http.StatusSeeOther)
	}
	_ = r.ParseForm()
	ip := clientIP(a.Cfg, r, st)
	wait, _ := strconv.Atoi(st["comment_wait_sec"])
	if wait < 0 {
		wait = 30
	}
	if wait > 3600 {
		wait = 3600
	}
	if wait > 0 && a.tooSoon("comments", ip, wait) {
		fail(fmt.Sprintf("同一 IP %d 秒内只能评论一次，请稍后再试", wait))
		return
	}
	name := truncate(strings.TrimSpace(r.FormValue("name")), 30)
	email := truncate(strings.TrimSpace(r.FormValue("email")), 80)
	content := commentTextPlain(r.FormValue("content"))
	if len([]rune(name)) < 1 {
		fail("昵称必填")
		return
	}
	if n := len([]rune(content)); n < 3 || n > 800 {
		fail("评论内容需在 3–800 字之间")
		return
	}
	if email != "" && (!strings.Contains(email, "@") || !strings.Contains(email, ".")) {
		fail("邮箱格式不正确，或留空")
		return
	}
	parent, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("parent")), 10, 64)
	parent, okParent := resolveCommentParent(a.DB, postID, parent)
	if !okParent {
		fail("回复的评论不存在")
		return
	}
	status := commentApproved
	if st["comment_review"] == "1" {
		status = commentPending
	}
	if strings.TrimSpace(r.FormValue("website")) != "" {
		status = commentSpam
	}
	if _, err := a.DB.Exec("INSERT INTO comments(post_id,parent_id,name,email,content,ip,ua,ip_region,status,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)",
		postID, parent, name, email, content, ip, truncate(r.UserAgent(), 300), lookupIPRegion(ip), status, nowStr()); err != nil {
		fail("保存失败，请稍后重试")
		return
	}
	if status == commentApproved {
		http.Redirect(w, r, back+"?cok=1#comments", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, back+"?cwait=1#comments", http.StatusSeeOther)
}

func (a *App) postApplyLink(w http.ResponseWriter, r *http.Request) {
	st := getSettings(a.DB)
	if st["link_apply_on"] != "1" {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	ip := clientIP(a.Cfg, r, st)
	if a.tooSoon("link_apps", ip, 60) {
		http.Redirect(w, r, "/apply-link?err="+urlq("同一 IP 60 秒内只能提交一次"), http.StatusSeeOther)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	u := normURL(r.FormValue("url"))
	if name == "" || u == "" {
		http.Redirect(w, r, "/apply-link?err="+urlq("网站名称和网址必填，网址只收 http/https 或裸域名"), http.StatusSeeOther)
		return
	}
	_, err := a.DB.Exec("INSERT INTO link_apps(name,url,logo,note,contact,ip,ua,created_at,status) VALUES(?,?,?,?,?,?,?,?, 'pending')",
		truncate(name, 60), truncate(u, 200), normLogo(r.FormValue("logo")), truncate(r.FormValue("note"), 300), truncate(r.FormValue("contact"), 80), ip, truncate(r.UserAgent(), 300), nowStr())
	if err != nil {
		http.Redirect(w, r, "/apply-link?err="+urlq("保存失败"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/submitted?kind=apply", http.StatusSeeOther)
}

// sameOriginPost 为后台写操作补一层同源校验。
// Cookie 已设置 SameSite=Lax；这里再拒绝带外站 Origin/Referer 的表单提交。
func sameOriginPost(r *http.Request) bool {
	src := r.Header.Get("Origin")
	if src == "" {
		src = r.Header.Get("Referer")
	}
	if src == "" {
		return true
	}
	u, err := url.Parse(src)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (a *App) handleAdminPost(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if !sameOriginPost(r) {
		http.Error(w, "403 跨站请求已拒绝", http.StatusForbidden)
		return
	}
	u, ok := requireLogin(a, w, r)
	if !ok {
		return
	}
	if path == "/admin/ipdb/upload" {
		a.uploadIPDB(w, r, u)
		return
	}
	if path == "/admin/post/upload" {
		// 正文媒体上传自己管 body 上限（视频可到 300MB），不要走下面 8MB 的表单解析。
		a.adminPostUpload(w, r)
		return
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		_ = r.ParseForm()
	}
	switch path {
	case "/admin/music/save":
		a.saveMusic(w, r, u)
	case "/admin/music/upload":
		a.adminMusicUpload(w, r, u)
	case "/admin/settings":
		a.saveSettings(w, r, u)
	case "/admin/contact/qr":
		a.adminContactQR(w, r, u)
	case "/admin/contact/qr/remove":
		a.adminContactQRRemove(w, r, u)
	case "/admin/themes/upload":
		a.saveSkinUpload(w, r, u)
	case "/admin/themes/action":
		a.skinAction(w, r, u)
	case "/admin/post/save":
		a.savePost(w, r, u)
	case "/admin/posts/batch":
		a.batchPosts(w, r, u)
	case "/admin/post/review":
		a.reviewPost(w, r, u)
	case "/admin/post/delete":
		a.deletePost(w, r, u)
	case "/admin/trash/restore":
		a.adminTrashRestore(w, r, u)
	case "/admin/trash/delete":
		a.adminTrashDelete(w, r, u)
	case "/admin/trash/keep":
		a.adminTrashKeep(w, r, u)
	case "/admin/trash/empty":
		a.adminTrashEmpty(w, r, u)
	case "/admin/post/grant":
		a.grantPost(w, r, u)
	case "/admin/system/port":
		a.adminSystemPort(w, r, u)
	case "/admin/system/restart":
		a.adminSystemRestart(w, r, u)
	case "/admin/system/expand":
		a.adminSystemExpand(w, r, u)
	case "/admin/ipdb/save":
		a.saveIPDBConfig(w, r, u)
	case "/admin/https/issue":
		a.adminHTTPSAction(w, r, u, "issue")
	case "/admin/https/install":
		a.adminHTTPSAction(w, r, u, "install")
	case "/admin/https/enable":
		a.adminHTTPSAction(w, r, u, "enable")
	case "/admin/https/disable":
		a.adminHTTPSAction(w, r, u, "disable")
	case "/admin/https/force":
		a.adminHTTPSAction(w, r, u, "force")
	case "/admin/https/renew":
		a.adminHTTPSAction(w, r, u, "renew")
	case "/admin/https/autorenew":
		a.adminHTTPSAction(w, r, u, "autorenew")
	case "/admin/https/config":
		a.adminHTTPSAction(w, r, u, "config")
	case "/admin/ipdb/update":
		a.updateIPDBAction(w, r, u)
	case "/admin/ipdb/rollback":
		a.rollbackIPDBAction(w, r, u)
	case "/admin/ipdb/reset":
		a.resetIPDBAction(w, r, u)
	case "/admin/ipdb/backfill":
		a.backfillIPDBAction(w, r, u)
	case "/admin/logs/save":
		a.saveLogConfig(w, r, u)
	case "/admin/logs/clean":
		a.cleanLogsAction(w, r, u)
	case "/admin/autotag":
		a.adminAutotag(w, r, u)
	case "/admin/grant/run":
		a.runBulkGrant(w, r, u)
	case "/admin/link/save":
		a.saveLink(w, r, u)
	case "/admin/link/toggle":
		a.toggleLink(w, r, u)
	case "/admin/link/delete":
		a.deleteLink(w, r, u)
	case "/admin/friend/save":
		a.saveFriend(w, r, u)
	case "/admin/friend/toggle":
		a.toggleFriend(w, r, u)
	case "/admin/friend/delete":
		a.deleteFriend(w, r, u)
	case "/admin/cats/save":
		a.saveCat(w, r, u)
	case "/admin/users/save":
		a.saveUser(w, r, u)
	case "/admin/users/pwd-policy":
		a.savePasswordPolicy(w, r, u)
	case "/admin/users/lockcfg":
		a.saveLockCfg(w, r, u)
	case "/admin/groups/save":
		a.saveGroup(w, r, u)
	case "/admin/groups/toggle":
		a.toggleGroup(w, r, u)
	case "/admin/groups/delete":
		a.deleteGroup(w, r, u)
	case "/admin/feedback/handle":
		a.handleFeedback(w, r, u)
	case "/admin/feedback/delete":
		a.deleteFeedback(w, r, u)
	case "/admin/guestbook/toggle":
		a.toggleGuestbook(w, r, u)
	case "/admin/guestbook/delete":
		a.deleteGuestbook(w, r, u)
	case "/admin/comments/act":
		a.commentAct(w, r, u)
	case "/admin/comments/bulk":
		a.commentBulk(w, r, u)
	case "/admin/link-app/act":
		a.actLinkApp(w, r, u)
	case "/admin/link-app/delete":
		a.deleteLinkApp(w, r, u)
	case "/admin/access/rule":
		a.addAccessRule(w, r, u)
	case "/admin/access/secu":
		a.saveSecurity(w, r, u)
	case "/admin/backup/auto":
		a.adminAutoBackupSave(w, r)
	case "/admin/backup/auto/run":
		a.adminAutoBackupRun(w, r)
	case "/admin/backup/auto/delete":
		a.adminAutoBackupDelete(w, r)
	case "/admin/backup/auto/delete-all":
		a.adminAutoBackupDeleteAll(w, r)
	case "/admin/backup/restore":
		a.adminRestoreUpload(w, r)
	case "/admin/backup/restore/apply":
		a.adminRestoreApply(w, r)
	case "/admin/backup/restore/cancel":
		a.adminRestoreCancel(w, r)
	case "/admin/backup/init":
		a.adminDataInit(w, r)
	case "/admin/import-posts":
		a.importPostsJSON(w, r, u)
	case "/admin/import":
		a.importURLs(w, r, u)
	case "/admin/password":
		a.changePassword(w, r, u)
	case "/admin/security/totp/enable":
		a.adminTOTPEnable(w, r)
	case "/admin/security/totp/disable":
		a.adminTOTPDisable(w, r)
	case "/admin/security/totp/recovery":
		a.adminTOTPRecovery(w, r)
	case "/admin/users/twofa":
		a.saveTwoFAPolicy(w, r, u)
	case "/admin/users/2fa/reset":
		a.resetUserTOTP(w, r, u)
	default:
		http.NotFound(w, r)
	}
}

func (a *App) adminAllowed(u *User) bool {
	return u != nil && (u.Role == "admin" || u.Role == "editor")
}

func (a *App) saveSettings(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	keys := []string{"site_title", "site_sub", "site_about", "site_start", "site_github", "seo_description", "seo_keywords", "seo_og_image", "dl_providers", "trash_keep_days", "default_theme", "bg_style", "glass", "page_size", "list_cols", "anim_style", "contact_email", "contact_qq", "contact_wechat", "contact_phone", "contact_wechat_qr", "contact_qq_qr", "contact_other", "icp_no", "icp_url", "police_no", "police_url", "union_url", "union_img", "friend_links", "review_mode", "session_ttl", "session_idle", "sec_rate", "sec_ban_min", "access_keep_days", "form_back_sec", "guestbook_intro", "apply_intro", "feedback_intro", "weather_city", "weather_lat", "weather_lon", "comment_wait_sec", "comment_intro", "hero_title", "hero_kicker", "recent_count", "notice_title", "notice_text", "notice_sec", "ac_allow_hosts", "ac_bot_extra", "ac_crawl_rate", "ac_crawl_ban"}
	for _, k := range keys {
		if _, present := r.Form[k]; !present {
			continue
		}
		v := strings.TrimSpace(r.FormValue(k))
		if k == "site_title" && v == "" {
			v = "IT 运维笔记"
		}
		if k == "site_github" && v != "" {
			v = normURL(v)
			if v == "" {
				continue
			}
		}
		if k == "union_url" {
			if v = normURL(v); v == "" {
				continue
			}
		}
		if k == "union_img" {
			if v = normLogo(v); v == "" {
				continue
			}
		}
		if k == "seo_og_image" {
			if v = normLogo(v); v == "" {
				continue
			}
		}
		if k == "dl_providers" {
			v = normalizeProviderList(v)
		}
		if k == "bg_style" {
			v = normalizeBG(v)
		}
		if k == "list_cols" {
			v = normalizeListCols(v)
		}
		if k == "glass" {
			v = normalizeGlass(v)
		}
		if k == "anim_style" {
			v = normalizeAnimSetting(v)
		}
		if k == "music_volume" {
			if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 100 {
				v = "55"
			}
		}
		if k == "trash_keep_days" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				n = 30
			}
			if n > 3650 {
				n = 3650
			}
			v = strconv.Itoa(n)
		}
		if k == "form_back_sec" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				n = 5
			}
			if n > 120 {
				n = 120
			}
			v = strconv.Itoa(n)
		}
		if k == "comment_wait_sec" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				n = 30
			}
			if n > 3600 {
				n = 3600
			}
			v = strconv.Itoa(n)
		}
		if k == "recent_count" {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				n = 5
			}
			if n > 20 {
				n = 20
			}
			v = strconv.Itoa(n)
		}
		if k == "notice_sec" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				n = 0
			}
			if n > 120 {
				n = 120
			}
			v = strconv.Itoa(n)
		}
		if k == "weather_lat" || k == "weather_lon" {
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				continue
			}
		}
		if k == "review_mode" {
			if v == "some" {
				v = "specific"
			}
			if v != "all" && v != "specific" {
				v = "off"
			}
		}
		if k == "ac_crawl_rate" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				n = 0
			}
			if n > 6000 {
				n = 6000
			}
			v = strconv.Itoa(n)
		}
		if k == "ac_crawl_ban" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				n = 10
			}
			if n > 10080 {
				n = 10080
			}
			v = strconv.Itoa(n)
		}
		if k == "ac_allow_hosts" {
			v = normHostList(v)
		}
		if k == "ac_bot_extra" {
			v = strings.Join(settingLines(v), "\n")
		}
		_ = setSetting(a.DB, k, v)
	}
	for _, k := range []string{"feedback_on", "guestbook_on", "guestbook_show_loc", "link_apply_on", "access_on", "sec_on", "sec_block_paths", "trust_proxy", "weather_on", "comments_on", "comment_review", "comment_show_loc", "union_badge", "contact_feedback", "contact_dock", "notice_on", "seo_noindex", "ac_on", "ac_hotlink", "ac_hotlink_blank", "ac_bot", "ac_honeypot", "ac_noarchive", "ac_sign"} {
		v := "0"
		if r.FormValue(k) == "1" {
			v = "1"
		}
		_ = setSetting(a.DB, k, v)
	}
	if path, err := a.saveUpload(r, "logo_file"); err == nil && path != "" {
		_ = setSetting(a.DB, "site_logo", path)
	} else if v := strings.TrimSpace(r.FormValue("site_logo")); v != "" {
		_ = setSetting(a.DB, "site_logo", normLogo(v))
	}
	// 微信 / QQ 二维码改由「联系方式二维码」卡片单独上传（/admin/contact/qr），
	// 选完图立即保存生效，不再依赖这整张表单的保存按钮。
	// 联盟标识图上传到本站 uploads，覆盖上面填写的图片地址
	if path, err := a.saveUpload(r, "union_file"); err == nil && path != "" {
		_ = setSetting(a.DB, "union_img", path)
	}
	// 默认分享图上传到本站 uploads，覆盖上面填写的图片地址
	if path, err := a.saveUpload(r, "seo_og_file"); err == nil && path != "" {
		_ = setSetting(a.DB, "seo_og_image", path)
	} else if v := strings.TrimSpace(r.FormValue("seo_og_image")); v != "" {
		_ = setSetting(a.DB, "seo_og_image", normLogo(v))
	}
	http.Redirect(w, r, "/admin/settings?msg="+urlq("设置已保存"), http.StatusSeeOther)
}

// qrSettingKey 把上传卡片的 kind 映射到设置项，避免前端随便传键名改到别的设置。
func qrSettingKey(kind string) (key, label string) {
	switch kind {
	case "wechat":
		return "contact_wechat_qr", "微信"
	case "qq":
		return "contact_qq_qr", "QQ"
	}
	return "", ""
}

// uploadStillUsed 判断某张已上传图片是否还被别的设置引用（Logo、联盟标识、另一个二维码）。
func (a *App) uploadStillUsed(path, exceptKey string) bool {
	st := getSettings(a.DB)
	for _, k := range []string{"site_logo", "union_img", "contact_wechat_qr", "contact_qq_qr"} {
		if k == exceptKey {
			continue
		}
		if normLogo(st[k]) == path {
			return true
		}
	}
	return false
}

// removeUploadedFile 只删本站 uploads 下自己的文件，外链地址一律不动。
func (a *App) removeUploadedFile(path, exceptKey string) {
	if !strings.HasPrefix(path, "/static/uploads/") || strings.Contains(path, "..") {
		return
	}
	if a.uploadStillUsed(path, exceptKey) {
		return
	}
	name := filepath.Base(path)
	full := filepath.Join(a.Cfg.UploadDir, name)
	if filepath.Dir(full) != filepath.Clean(a.Cfg.UploadDir) {
		return
	}
	_ = os.Remove(full)
}

// adminContactQR 后台直接上传微信 / QQ 二维码，选完图立即写库生效。
func (a *App) adminContactQR(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	key, label := qrSettingKey(strings.TrimSpace(r.FormValue("kind")))
	if key == "" {
		http.Redirect(w, r, "/admin/settings?msg="+urlq("上传类型不正确")+"#contact-qr", http.StatusSeeOther)
		return
	}
	path, err := a.saveUpload(r, "file")
	if err != nil || path == "" {
		reason := "请选择要上传的图片"
		if err != nil {
			reason = uploadErrText(err)
		}
		http.Redirect(w, r, "/admin/settings?msg="+urlq(label+"二维码上传失败："+reason)+"#contact-qr", http.StatusSeeOther)
		return
	}
	old := normLogo(getSettings(a.DB)[key])
	_ = setSetting(a.DB, key, path)
	if old != "" && old != path {
		a.removeUploadedFile(old, key)
	}
	http.Redirect(w, r, "/admin/settings?msg="+urlq(label+"二维码已更新，前台右侧联系栏立即生效")+"#contact-qr", http.StatusSeeOther)
}

// adminContactQRRemove 清空二维码，回到只显示号码的状态。
func (a *App) adminContactQRRemove(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	key, label := qrSettingKey(strings.TrimSpace(r.FormValue("kind")))
	if key == "" {
		http.Redirect(w, r, "/admin/settings?msg="+urlq("类型不正确")+"#contact-qr", http.StatusSeeOther)
		return
	}
	old := normLogo(getSettings(a.DB)[key])
	_ = setSetting(a.DB, key, "")
	if old != "" {
		a.removeUploadedFile(old, key)
	}
	http.Redirect(w, r, "/admin/settings?msg="+urlq("已清除"+label+"二维码")+"#contact-qr", http.StatusSeeOther)
}

// uploadErrText 把 saveUpload 的英文错误换成后台能直接看懂的中文提示。
func uploadErrText(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "超过"):
		return msg
	case strings.Contains(msg, "只支持"):
		return "只支持 PNG / JPG / GIF / WebP 图片"
	case strings.Contains(msg, "no such file"):
		return "没有收到文件，请重新选择图片"
	}
	return "文件读取失败，请换一张图片重试"
}

func (a *App) savePost(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		http.Redirect(w, r, "/admin/post?msg="+urlq("标题不能为空"), http.StatusSeeOther)
		return
	}
	category := firstNonEmpty(r.FormValue("category"), "系统")
	summary := strings.TrimSpace(r.FormValue("summary"))
	tags := strings.TrimSpace(r.FormValue("tags"))
	content := r.FormValue("content")
	contentFormat := strings.TrimSpace(r.FormValue("content_format"))
	if contentFormat != "md" {
		contentFormat = "html"
	}
	contentMD := ""
	contentHTML := content
	if contentFormat == "md" {
		contentMD = content
		contentHTML = mdToHTML(content)
	}
	created := strings.TrimSpace(r.FormValue("created_at"))
	if created == "" {
		created = time.Now().Format("2006-01-02 15:04")
	}
	if _, err := time.ParseInLocation("2006-01-02 15:04", created, time.Local); err != nil {
		if _, err2 := time.ParseInLocation("2006-01-02", created, time.Local); err2 == nil {
			created += " 00:00"
		} else {
			created = time.Now().Format("2006-01-02 15:04")
		}
	}
	published := 0
	if r.FormValue("published") == "1" {
		published = 1
	}
	pending := 0
	st := getSettings(a.DB)
	if published == 1 && u.Role == "editor" && (st["review_mode"] == "all" || ((st["review_mode"] == "specific" || st["review_mode"] == "some") && u.NeedReview == 1)) {
		pending = 1
	}
	if id > 0 {
		p, err := findPost(a.DB, id)
		if err != nil {
			http.Redirect(w, r, "/admin?msg="+urlq("文章不存在"), http.StatusSeeOther)
			return
		}
		if !a.canEditPost(u, p) {
			http.Redirect(w, r, "/admin?msg="+urlq("无权编辑这篇文章"), http.StatusSeeOther)
			return
		}
		_, err = a.DB.Exec("UPDATE posts SET title=?,summary=?,category=?,content=?,content_md=?,content_format=?,tags=?,published=?,pending_review=?,created_at=?,updated_at=? WHERE id=?",
			title, summary, category, contentHTML, contentMD, contentFormat, tags, published, pending, created, nowStr(), id)
		if err != nil {
			http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(id, 10)+"&msg="+urlq("保存失败"), http.StatusSeeOther)
			return
		}
		a.replaceLinks(id, r)
		invalidateSiteSummary(a.DB)
		http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(id, 10)+"&msg="+urlq("已保存"), http.StatusSeeOther)
		return
	}
	res, err := a.DB.Exec("INSERT INTO posts(title,summary,category,content,content_md,content_format,tags,published,pending_review,created_at,updated_at,author_id,author) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
		title, summary, category, contentHTML, contentMD, contentFormat, tags, published, pending, created, nowStr(), u.ID, u.Username)
	if err != nil {
		http.Redirect(w, r, "/admin/post?msg="+urlq("保存失败"), http.StatusSeeOther)
		return
	}
	nid, _ := res.LastInsertId()
	a.replaceLinks(nid, r)
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(nid, 10)+"&msg="+urlq("已创建"), http.StatusSeeOther)
}

func (a *App) replaceLinks(postID int64, r *http.Request) {
	names := r.Form["dl_name"]
	providers := r.Form["dl_provider"]
	urls := r.Form["dl_url"]
	codes := r.Form["dl_code"]
	notes := r.Form["dl_note"]
	sorts := r.Form["dl_sort"]
	enableds := r.Form["dl_enabled"]
	_, _ = a.DB.Exec("DELETE FROM links WHERE post_id=?", postID)
	for i, name := range names {
		if strings.TrimSpace(name) == "" {
			continue
		}
		provider := at(providers, i)
		u := at(urls, i)
		code := at(codes, i)
		note := at(notes, i)
		sortv := 0
		if n, err := strconv.Atoi(at(sorts, i)); err == nil {
			sortv = n
		}
		en := 1
		if len(enableds) > 0 && i < len(enableds) && enableds[i] != "1" {
			en = 0
		}
		_, _ = a.DB.Exec("INSERT INTO links(post_id,name,provider,url,code,note,sort,enabled) VALUES(?,?,?,?,?,?,?,?)", postID, strings.TrimSpace(name), provider, u, code, note, sortv, en)
	}
}

func at(s []string, i int) string {
	if i >= 0 && i < len(s) {
		return s[i]
	}
	return ""
}

func (a *App) batchPosts(w http.ResponseWriter, r *http.Request, u *User) {
	act := r.FormValue("act")
	ids := r.Form["ids"]
	grantUser, _ := strconv.ParseInt(r.FormValue("grant_user"), 10, 64)
	if act == "grant" && (u.Role != "admin" || grantUser <= 0) {
		http.Redirect(w, r, "/admin?msg="+urlq("批量授权需要管理员并选择目标账号"), http.StatusSeeOther)
		return
	}
	for _, raw := range ids {
		id, _ := strconv.ParseInt(raw, 10, 64)
		p, err := findPost(a.DB, id)
		if err != nil {
			continue
		}
		if !a.canEditPost(u, p) {
			continue
		}
		switch act {
		case "publish":
			_, _ = a.DB.Exec("UPDATE posts SET published=1,pending_review=0 WHERE id=?", id)
		case "draft":
			_, _ = a.DB.Exec("UPDATE posts SET published=0 WHERE id=?", id)
		case "delete":
			if u.Role != "admin" && p.AuthorID != u.ID {
				continue
			}
			a.softDeletePost(id)
		case "grant":
			_, _ = a.DB.Exec("INSERT OR IGNORE INTO post_perms(post_id,user_id,granted_by,created_at) VALUES(?,?,?,?)", id, grantUser, u.ID, nowStr())
		}
	}
	msg := "批量操作完成"
	if act == "grant" {
		msg = "批量授权完成"
	}
	if act == "delete" {
		msg = "已移入回收站"
	}
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin?msg="+urlq(msg), http.StatusSeeOther)
}

func (a *App) reviewPost(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以审核"), http.StatusSeeOther)
		return
	}
	if r.FormValue("act") == "approve" {
		_, _ = a.DB.Exec("UPDATE posts SET published=1,pending_review=0 WHERE id=?", id)
	} else {
		_, _ = a.DB.Exec("UPDATE posts SET pending_review=0 WHERE id=?", id)
	}
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin?msg="+urlq("审核状态已更新"), http.StatusSeeOther)
}

func (a *App) deletePost(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	p, err := findPost(a.DB, id)
	if err != nil || (u.Role != "admin" && p.AuthorID != u.ID) {
		http.Redirect(w, r, "/admin?msg="+urlq("无权删除"), http.StatusSeeOther)
		return
	}
	a.softDeletePost(id)
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin?msg="+urlq("已移入回收站"), http.StatusSeeOther)
}

func (a *App) softDeletePost(id int64) {
	now := nowStr()
	_, _ = a.DB.Exec("UPDATE posts SET deleted_at=?, updated_at=? WHERE id=? AND deleted_at=''", now, now, id)
}

func (a *App) restorePost(id int64) {
	_, _ = a.DB.Exec("UPDATE posts SET deleted_at='', updated_at=? WHERE id=? AND deleted_at<>''", nowStr(), id)
}

func (a *App) purgePost(id int64) {
	_, _ = a.DB.Exec("DELETE FROM links WHERE post_id=?", id)
	_, _ = a.DB.Exec("DELETE FROM post_perms WHERE post_id=?", id)
	_, _ = a.DB.Exec("DELETE FROM posts WHERE id=? AND deleted_at<>''", id)
}

func (a *App) purgeExpiredTrash() int {
	days := trashKeepDays(getSettings(a.DB))
	if days <= 0 {
		return 0
	}
	cutoff := time.Now().AddDate(0, 0, -days).Format("2006-01-02 15:04")
	rows, err := a.DB.Query("SELECT id FROM posts WHERE deleted_at<>'' AND deleted_at<?", cutoff)
	if err != nil {
		return 0
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		a.purgePost(id)
	}
	if len(ids) > 0 {
		invalidateSiteSummary(a.DB)
	}
	return len(ids)
}

func (a *App) adminTrashRestore(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if id > 0 {
		a.restorePost(id)
		invalidateSiteSummary(a.DB)
	}
	http.Redirect(w, r, "/admin/trash?msg="+urlq("已恢复到文章列表"), http.StatusSeeOther)
}

func (a *App) adminTrashDelete(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if id > 0 {
		a.purgePost(id)
		invalidateSiteSummary(a.DB)
	}
	http.Redirect(w, r, "/admin/trash?msg="+urlq("已永久删除"), http.StatusSeeOther)
}

func (a *App) adminTrashKeep(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/trash?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	raw := strings.TrimSpace(r.FormValue("keep_days"))
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 3650 {
		http.Redirect(w, r, "/admin/trash?msg="+urlq("保留天数需为 0–3650 的整数"), http.StatusSeeOther)
		return
	}
	if err := setSetting(a.DB, "trash_keep_days", strconv.Itoa(n)); err != nil {
		http.Redirect(w, r, "/admin/trash?msg="+urlq("保存失败："+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/trash?msg="+urlq("回收站保留策略已更新"), http.StatusSeeOther)
}

func (a *App) adminTrashEmpty(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	rows, err := a.DB.Query("SELECT id FROM posts WHERE deleted_at<>''")
	var ids []int64
	if err == nil {
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	for _, id := range ids {
		a.purgePost(id)
	}
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin/trash?msg="+urlq("回收站已清空"), http.StatusSeeOther)
}

func (a *App) grantPost(w http.ResponseWriter, r *http.Request, u *User) {
	pid, _ := strconv.ParseInt(r.FormValue("post_id"), 10, 64)
	uid, _ := strconv.ParseInt(r.FormValue("user_id"), 10, 64)
	p, err := findPost(a.DB, pid)
	if err != nil {
		http.Redirect(w, r, "/admin?msg="+urlq("文章不存在"), http.StatusSeeOther)
		return
	}
	if u.Role != "admin" && p.AuthorID != u.ID {
		http.Redirect(w, r, "/admin?msg="+urlq("只有作者本人或管理员可以授权"), http.StatusSeeOther)
		return
	}
	back := "perms"
	if r.FormValue("back") == "post" {
		back = "post"
	}
	if uid <= 0 {
		http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(pid, 10)+"&msg="+urlq("请选择账号"), http.StatusSeeOther)
		return
	}
	if r.FormValue("act") == "del" {
		_, _ = a.DB.Exec("DELETE FROM post_perms WHERE post_id=? AND user_id=?", pid, uid)
		if back == "post" {
			http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(pid, 10)+"&msg="+urlq("已撤销授权"), http.StatusSeeOther)
		} else {
			http.Redirect(w, r, "/admin/perms?msg="+urlq("已撤销授权"), http.StatusSeeOther)
		}
		return
	}
	if uid == p.AuthorID {
		http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(pid, 10)+"&msg="+urlq("不能给作者本人授权"), http.StatusSeeOther)
		return
	}
	var enabled int
	if err := a.DB.QueryRow("SELECT COALESCE(enabled,0) FROM users WHERE id=?", uid).Scan(&enabled); err != nil || enabled != 1 {
		http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(pid, 10)+"&msg="+urlq("目标账号不存在或已停用"), http.StatusSeeOther)
		return
	}
	_, _ = a.DB.Exec("INSERT OR IGNORE INTO post_perms(post_id,user_id,granted_by,created_at) VALUES(?,?,?,?)", pid, uid, u.ID, nowStr())
	if back == "post" {
		http.Redirect(w, r, "/admin/post?id="+strconv.FormatInt(pid, 10)+"&msg="+urlq("已授权"), http.StatusSeeOther)
	} else {
		http.Redirect(w, r, "/admin/perms?msg="+urlq("已授权"), http.StatusSeeOther)
	}
}

func (a *App) saveLink(w http.ResponseWriter, r *http.Request, u *User) {
	postID, _ := strconv.ParseInt(r.FormValue("post_id"), 10, 64)
	p, err := findPost(a.DB, postID)
	if err != nil || !a.canEditPost(u, p) {
		http.Redirect(w, r, "/admin?msg="+urlq("无权管理这篇文章的资源"), http.StatusSeeOther)
		return
	}
	_, err = a.DB.Exec("INSERT INTO links(post_id,name,provider,url,code,note,sort,enabled) VALUES(?,?,?,?,?,?,?,1)",
		postID, r.FormValue("name"), r.FormValue("provider"), r.FormValue("url"), r.FormValue("code"), r.FormValue("note"), parseIntDefault(r.FormValue("sort"), 0))
	if err != nil {
		http.Redirect(w, r, "/admin/links?post_id="+strconv.FormatInt(postID, 10)+"&msg="+urlq("保存失败"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/links?post_id="+strconv.FormatInt(postID, 10)+"&msg="+urlq("已新增"), http.StatusSeeOther)
}

func parseIntDefault(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

func (a *App) canManageLink(u *User, linkID int64) bool {
	var postID int64
	if err := a.DB.QueryRow("SELECT post_id FROM links WHERE id=?", linkID).Scan(&postID); err != nil {
		return false
	}
	p, err := findPost(a.DB, postID)
	return err == nil && a.canEditPost(u, p)
}

func (a *App) toggleLink(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if !a.canManageLink(u, id) {
		http.Redirect(w, r, "/admin?msg="+urlq("无权管理这篇文章的资源"), http.StatusSeeOther)
		return
	}
	_, _ = a.DB.Exec("UPDATE links SET enabled=CASE WHEN enabled=1 THEN 0 ELSE 1 END WHERE id=?", id)
	http.Redirect(w, r, "/admin/links?post_id="+r.FormValue("post_id")+"&msg="+urlq("已切换"), http.StatusSeeOther)
}

func (a *App) deleteLink(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if !a.canManageLink(u, id) {
		http.Redirect(w, r, "/admin?msg="+urlq("无权管理这篇文章的资源"), http.StatusSeeOther)
		return
	}
	_, _ = a.DB.Exec("DELETE FROM links WHERE id=?", id)
	http.Redirect(w, r, "/admin/links?post_id="+r.FormValue("post_id")+"&msg="+urlq("已删除"), http.StatusSeeOther)
}

func (a *App) saveFriend(w http.ResponseWriter, r *http.Request, u *User) {
	name := strings.TrimSpace(r.FormValue("name"))
	uurl := normURL(r.FormValue("url"))
	if name == "" || uurl == "" {
		http.Redirect(w, r, "/admin/friends?msg="+urlq("名称和网址必填"), http.StatusSeeOther)
		return
	}
	logo := normLogo(r.FormValue("logo"))
	if path, err := a.saveUpload(r, "logo_file"); err == nil && path != "" {
		logo = path
	}
	_, err := a.DB.Exec("INSERT INTO friends(name,url,logo,note,sort,enabled) VALUES(?,?,?,?,?,1)",
		name, uurl, logo, r.FormValue("note"), parseIntDefault(r.FormValue("sort"), 0))
	if err != nil {
		http.Redirect(w, r, "/admin/friends?msg="+urlq("保存失败"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/friends?msg="+urlq("已新增"), http.StatusSeeOther)
}

func (a *App) toggleFriend(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("UPDATE friends SET enabled=CASE WHEN enabled=1 THEN 0 ELSE 1 END WHERE id=?", id)
	http.Redirect(w, r, "/admin/friends?msg="+urlq("已切换"), http.StatusSeeOther)
}

func (a *App) deleteFriend(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("DELETE FROM friends WHERE id=?", id)
	http.Redirect(w, r, "/admin/friends?msg="+urlq("已删除"), http.StatusSeeOther)
}

func (a *App) saveCat(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以管理分类"), http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	act := r.FormValue("act")
	if act == "delete" {
		var oldName string
		_ = a.DB.QueryRow("SELECT name FROM cats WHERE id=?", id).Scan(&oldName)
		var used int
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM posts WHERE category=? AND deleted_at=''", oldName).Scan(&used)
		if used > 0 {
			http.Redirect(w, r, "/admin/cats?msg="+urlq("该分类下还有 "+strconv.Itoa(used)+" 篇文章，请先转移分类"), http.StatusSeeOther)
			return
		}
		_, _ = a.DB.Exec("DELETE FROM cats WHERE id=?", id)
		invalidateSiteSummary(a.DB)
		http.Redirect(w, r, "/admin/cats?msg="+urlq("已删除"), http.StatusSeeOther)
		return
	}
	if act == "toggle" {
		_, _ = a.DB.Exec("UPDATE cats SET enabled=CASE WHEN enabled=1 THEN 0 ELSE 1 END WHERE id=?", id)
		http.Redirect(w, r, "/admin/cats?msg="+urlq("已切换"), http.StatusSeeOther)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Redirect(w, r, "/admin/cats?msg="+urlq("名称必填"), http.StatusSeeOther)
		return
	}
	if id > 0 {
		var oldName string
		if err := a.DB.QueryRow("SELECT name FROM cats WHERE id=?", id).Scan(&oldName); err != nil {
			http.Redirect(w, r, "/admin/cats?msg="+urlq("分类不存在"), http.StatusSeeOther)
			return
		}
		tx, err := a.DB.Begin()
		if err != nil {
			http.Redirect(w, r, "/admin/cats?msg="+urlq("保存失败"), http.StatusSeeOther)
			return
		}
		if _, err = tx.Exec("UPDATE cats SET name=?,desc=?,sort=?,enabled=1 WHERE id=?", name, r.FormValue("desc"), parseIntDefault(r.FormValue("sort"), 0), id); err == nil && oldName != name {
			_, err = tx.Exec("UPDATE posts SET category=? WHERE category=?", name, oldName)
		}
		if err != nil {
			_ = tx.Rollback()
			http.Redirect(w, r, "/admin/cats?msg="+urlq("保存失败：分类名可能已存在"), http.StatusSeeOther)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Redirect(w, r, "/admin/cats?msg="+urlq("保存失败"), http.StatusSeeOther)
			return
		}
	} else {
		_, _ = a.DB.Exec("INSERT OR IGNORE INTO cats(name,desc,sort,enabled) VALUES(?,?,?,1)", name, r.FormValue("desc"), parseIntDefault(r.FormValue("sort"), 0))
	}
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin/cats?msg="+urlq("已保存"), http.StatusSeeOther)
}

func (a *App) saveUser(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以管理用户"), http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	act := r.FormValue("act")
	if id == u.ID && (act == "delete" || act == "toggle") {
		http.Redirect(w, r, "/admin/users?msg="+urlq("不能操作当前登录账号"), http.StatusSeeOther)
		return
	}
	if act == "delete" {
		_, _ = a.DB.Exec("DELETE FROM users WHERE id=?", id)
		a.Auth.dropUser(id)
		http.Redirect(w, r, "/admin/users?msg="+urlq("已删除用户，其文章保留"), http.StatusSeeOther)
		return
	}
	if act == "toggle" {
		_, _ = a.DB.Exec("UPDATE users SET enabled=CASE WHEN enabled=1 THEN 0 ELSE 1 END, failed_count=0, locked_until=0 WHERE id=?", id)
		var en int
		_ = a.DB.QueryRow("SELECT COALESCE(enabled,0) FROM users WHERE id=?", id).Scan(&en)
		if en == 0 {
			a.Auth.dropUser(id)
		}
		http.Redirect(w, r, "/admin/users?msg="+urlq("已切换账号状态"), http.StatusSeeOther)
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	if username == "" {
		http.Redirect(w, r, "/admin/users?msg="+urlq("用户名必填"), http.StatusSeeOther)
		return
	}
	role := r.FormValue("role")
	if role != "admin" {
		role = "editor"
	}
	enabled := 0
	if r.FormValue("enabled") == "1" {
		enabled = 1
	}
	needReview := 0
	if r.FormValue("need_review") == "1" {
		needReview = 1
	}
	groupID, _ := strconv.ParseInt(r.FormValue("group_id"), 10, 64)
	pw := r.FormValue("password")
	if pw != "" {
		if msg := loadPasswordPolicy(getSettings(a.DB)).Validate(username, pw); msg != "" {
			http.Redirect(w, r, "/admin/users?msg="+urlq("密码不符合当前策略："+msg), http.StatusSeeOther)
			return
		}
	}
	if id > 0 {
		if pw != "" {
			_, _ = a.DB.Exec("UPDATE users SET username=?,realname=?,password=?,role=?,enabled=?,need_review=?,group_id=?,must_change_password=1 WHERE id=?", username, r.FormValue("realname"), hashPW(pw), role, enabled, needReview, groupID, id)
		} else {
			_, _ = a.DB.Exec("UPDATE users SET username=?,realname=?,role=?,enabled=?,need_review=?,group_id=? WHERE id=?", username, r.FormValue("realname"), role, enabled, needReview, groupID, id)
		}
	} else {
		if pw == "" {
			http.Redirect(w, r, "/admin/users?msg="+urlq("新增用户必须填写密码"), http.StatusSeeOther)
			return
		}
		_, err := a.DB.Exec("INSERT INTO users(username,password,realname,role,enabled,need_review,group_id,created_at,must_change_password) VALUES(?,?,?,?,?,?,?,?,1)", username, hashPW(pw), r.FormValue("realname"), role, enabled, needReview, groupID, nowStr())
		if err != nil {
			http.Redirect(w, r, "/admin/users?msg="+urlq("保存失败：用户名可能已存在"), http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, "/admin/users?msg="+urlq("已保存；新增账号或重置密码后，首次登录必须改密"), http.StatusSeeOther)
}

func (a *App) saveLockCfg(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以修改"), http.StatusSeeOther)
		return
	}
	_ = setSetting(a.DB, "login_max_fail", strconv.Itoa(parseIntDefault(r.FormValue("login_max_fail"), 5)))
	_ = setSetting(a.DB, "login_lock_minutes", strconv.Itoa(parseIntDefault(r.FormValue("login_lock_minutes"), 30)))
	http.Redirect(w, r, "/admin/users?msg="+urlq("锁定策略已保存"), http.StatusSeeOther)
}

func (a *App) saveGroup(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以管理用户组"), http.StatusSeeOther)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Redirect(w, r, "/admin/groups?msg="+urlq("名称必填"), http.StatusSeeOther)
		return
	}
	if id > 0 {
		_, _ = a.DB.Exec("UPDATE user_groups SET name=?,note=?,sort=?,enabled=1 WHERE id=?", name, r.FormValue("note"), parseIntDefault(r.FormValue("sort"), 0), id)
	} else {
		_, _ = a.DB.Exec("INSERT OR IGNORE INTO user_groups(name,note,sort,enabled,created_at) VALUES(?,?,?,1,?)", name, r.FormValue("note"), parseIntDefault(r.FormValue("sort"), 0), nowStr())
	}
	http.Redirect(w, r, "/admin/groups?msg="+urlq("已保存"), http.StatusSeeOther)
}

func (a *App) toggleGroup(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("UPDATE user_groups SET enabled=CASE WHEN enabled=1 THEN 0 ELSE 1 END WHERE id=?", id)
	http.Redirect(w, r, "/admin/groups?msg="+urlq("已切换"), http.StatusSeeOther)
}

func (a *App) deleteGroup(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("DELETE FROM user_groups WHERE id=?", id)
	http.Redirect(w, r, "/admin/groups?msg="+urlq("已删除"), http.StatusSeeOther)
}

func (a *App) handleFeedback(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("UPDATE feedback SET handled=CASE WHEN handled=1 THEN 0 ELSE 1 END WHERE id=?", id)
	http.Redirect(w, r, "/admin/feedback?msg="+urlq("已更新"), http.StatusSeeOther)
}

func (a *App) deleteFeedback(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("DELETE FROM feedback WHERE id=?", id)
	http.Redirect(w, r, "/admin/feedback?msg="+urlq("已删除"), http.StatusSeeOther)
}

func (a *App) toggleGuestbook(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("UPDATE guestbook SET visible=CASE WHEN visible=1 THEN 0 ELSE 1 END WHERE id=?", id)
	http.Redirect(w, r, "/admin/guestbook?msg="+urlq("已切换"), http.StatusSeeOther)
}

func (a *App) deleteGuestbook(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	_, _ = a.DB.Exec("DELETE FROM guestbook WHERE id=?", id)
	http.Redirect(w, r, "/admin/guestbook?msg="+urlq("已删除"), http.StatusSeeOther)
}

// commentBack 回到评论审核页，保留原来的筛选条件。
func commentBack(w http.ResponseWriter, r *http.Request, only, msg string) {
	target := "/admin/comments?msg=" + urlq(msg)
	if only != "" && only != "all" {
		target += "&only=" + urlq(only)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (a *App) commentAct(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.adminAllowed(u) {
		http.Redirect(w, r, "/admin?msg="+urlq("需要登录权限"), http.StatusSeeOther)
		return
	}
	_ = r.ParseForm()
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	only := r.FormValue("only")
	switch r.FormValue("act") {
	case "approve":
		_, _ = a.DB.Exec("UPDATE comments SET status='approved' WHERE id=?", id)
		commentBack(w, r, only, "已通过，前台已显示")
	case "spam":
		_, _ = a.DB.Exec("UPDATE comments SET status='spam' WHERE id=?", id)
		commentBack(w, r, only, "已驳回，前台不再显示")
	case "delete":
		var parentID int64
		_ = a.DB.QueryRow("SELECT parent_id FROM comments WHERE id=?", id).Scan(&parentID)
		_, _ = a.DB.Exec("DELETE FROM comments WHERE id=? OR parent_id=?", id, id)
		commentBack(w, r, only, "已删除")
	default:
		commentBack(w, r, only, "未知操作")
	}
}

func (a *App) commentBulk(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.adminAllowed(u) {
		http.Redirect(w, r, "/admin?msg="+urlq("需要登录权限"), http.StatusSeeOther)
		return
	}
	_ = r.ParseForm()
	only := r.FormValue("only")
	act := r.FormValue("act")
	ids := r.Form["ids"]
	n := 0
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		switch act {
		case "approve":
			if _, err := a.DB.Exec("UPDATE comments SET status='approved' WHERE id=?", id); err == nil {
				n++
			}
		case "spam":
			if _, err := a.DB.Exec("UPDATE comments SET status='spam' WHERE id=?", id); err == nil {
				n++
			}
		case "delete":
			if _, err := a.DB.Exec("DELETE FROM comments WHERE id=? OR parent_id=?", id, id); err == nil {
				n++
			}
		}
	}
	label := map[string]string{"approve": "已通过", "spam": "已驳回", "delete": "已删除"}[act]
	if label == "" {
		label = "已处理"
	}
	commentBack(w, r, only, label+" "+strconv.Itoa(n)+" 条")
}

func (a *App) actLinkApp(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	act := r.FormValue("act")
	var name, uurl, logo, note string
	err := a.DB.QueryRow("SELECT name,url,logo,note FROM link_apps WHERE id=?", id).Scan(&name, &uurl, &logo, &note)
	if err != nil {
		http.Redirect(w, r, "/admin/link-apps?msg="+urlq("记录不存在"), http.StatusSeeOther)
		return
	}
	if act == "approve" {
		_, _ = a.DB.Exec("UPDATE link_apps SET status='approved' WHERE id=?", id)
		var exists int
		_ = a.DB.QueryRow("SELECT COUNT(*) FROM friends WHERE url=?", uurl).Scan(&exists)
		if exists == 0 {
			_, _ = a.DB.Exec("INSERT INTO friends(name,url,logo,note,sort,enabled) VALUES(?,?,?,?,0,1)", name, uurl, logo, note)
		} else {
			_, _ = a.DB.Exec("UPDATE friends SET enabled=1 WHERE url=?", uurl)
		}
	} else if act == "reject" {
		_, _ = a.DB.Exec("UPDATE link_apps SET status='rejected' WHERE id=?", id)
		_, _ = a.DB.Exec("UPDATE friends SET enabled=0 WHERE url=?", uurl)
	} else {
		http.Redirect(w, r, "/admin/link-apps?msg="+urlq("未知操作"), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/link-apps?msg="+urlq("已更新"), http.StatusSeeOther)
}

func (a *App) deleteLinkApp(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	var status, linkURL string
	if err := a.DB.QueryRow("SELECT status,url FROM link_apps WHERE id=?", id).Scan(&status, &linkURL); err == nil && status == "approved" {
		_, _ = a.DB.Exec("UPDATE friends SET enabled=0 WHERE url=?", linkURL)
	}
	_, _ = a.DB.Exec("DELETE FROM link_apps WHERE id=?", id)
	http.Redirect(w, r, "/admin/link-apps?msg="+urlq("已删除"), http.StatusSeeOther)
}

func (a *App) addAccessRule(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以配置 IP 规则"), http.StatusSeeOther)
		return
	}
	act := strings.TrimSpace(r.FormValue("act"))
	if act == "" {
		act = "add"
	}
	switch act {
	case "toggle":
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		res, err := a.DB.Exec("UPDATE ip_rules SET enabled=CASE WHEN enabled=1 THEN 0 ELSE 1 END WHERE id=?", id)
		if err != nil {
			http.Redirect(w, r, "/admin/access?msg="+urlq("规则状态更新失败"), http.StatusSeeOther)
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			http.Redirect(w, r, "/admin/access?msg="+urlq("规则不存在"), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/admin/access?msg="+urlq("规则状态已更新"), http.StatusSeeOther)
		return
	case "del":
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		res, err := a.DB.Exec("DELETE FROM ip_rules WHERE id=?", id)
		if err != nil {
			http.Redirect(w, r, "/admin/access?msg="+urlq("规则删除失败"), http.StatusSeeOther)
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			http.Redirect(w, r, "/admin/access?msg="+urlq("规则不存在"), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/admin/access?msg="+urlq("规则已删除"), http.StatusSeeOther)
		return
	case "clean":
		res, err := a.DB.Exec("DELETE FROM ip_rules WHERE expires_at<>'' AND expires_at<?", nowStr())
		if err != nil {
			http.Redirect(w, r, "/admin/access?msg="+urlq("过期规则清理失败"), http.StatusSeeOther)
			return
		}
		n, _ := res.RowsAffected()
		http.Redirect(w, r, "/admin/access?msg="+urlq("已清理 "+strconv.FormatInt(n, 10)+" 条过期规则"), http.StatusSeeOther)
		return
	case "prune":
		keep, _ := strconv.Atoi(getSettings(a.DB)["access_keep_days"])
		if keep <= 0 {
			keep = 30
		}
		cut := time.Now().AddDate(0, 0, -keep).Format("2006-01-02 15:04:05")
		res, err := a.DB.Exec("DELETE FROM access_log WHERE created_at<?", cut)
		if err != nil {
			http.Redirect(w, r, "/admin/access?msg="+urlq("旧日志清理失败"), http.StatusSeeOther)
			return
		}
		n, _ := res.RowsAffected()
		http.Redirect(w, r, "/admin/access?msg="+urlq("已清理 "+strconv.FormatInt(n, 10)+" 条旧日志"), http.StatusSeeOther)
		return
	case "clear":
		res, err := a.DB.Exec("DELETE FROM access_log")
		if err != nil {
			http.Redirect(w, r, "/admin/access?msg="+urlq("访问日志清空失败"), http.StatusSeeOther)
			return
		}
		n, _ := res.RowsAffected()
		http.Redirect(w, r, "/admin/access?msg="+urlq("已清空 "+strconv.FormatInt(n, 10)+" 条访问日志"), http.StatusSeeOther)
		return
	case "add":
	default:
		http.Redirect(w, r, "/admin/access?msg="+urlq("未知操作"), http.StatusSeeOther)
		return
	}
	ip := truncate(strings.TrimSpace(r.FormValue("ip")), 80)
	if ip == "" || !validIPPattern(ip) {
		http.Redirect(w, r, "/admin/access?msg="+urlq("IP / 网段格式不正确，支持 IP、1.2.3.*、1.2.3.0/24 或 *"), http.StatusSeeOther)
		return
	}
	mode := r.FormValue("mode")
	if mode != "white" {
		mode = "black"
	}
	exp := strings.TrimSpace(r.FormValue("expires_at"))
	if hours, _ := strconv.Atoi(r.FormValue("hours")); hours > 0 {
		if hours > 8760 {
			hours = 8760
		}
		exp = time.Now().Add(time.Duration(hours) * time.Hour).Format("2006-01-02 15:04")
	}
	note := truncate(strings.TrimSpace(r.FormValue("note")), 120)
	var existing int64
	var err error
	_ = a.DB.QueryRow("SELECT id FROM ip_rules WHERE ip=? AND mode=? ORDER BY id DESC LIMIT 1", ip, mode).Scan(&existing)
	if existing > 0 {
		_, err = a.DB.Exec("UPDATE ip_rules SET note=?,enabled=1,expires_at=? WHERE id=?", note, exp, existing)
	} else {
		_, err = a.DB.Exec("INSERT INTO ip_rules(ip,mode,note,enabled,expires_at,created_at) VALUES(?,?,?,1,?,?)", ip, mode, note, exp, nowStr())
	}
	if err != nil {
		http.Redirect(w, r, "/admin/access?msg="+urlq("规则保存失败"), http.StatusSeeOther)
		return
	}
	msg := "黑名单已添加"
	if mode == "white" {
		msg = "白名单已添加"
	}
	if existing > 0 {
		msg = strings.Replace(msg, "已添加", "已更新", 1)
	}
	http.Redirect(w, r, "/admin/access?msg="+urlq(msg), http.StatusSeeOther)
}

func (a *App) saveSecurity(w http.ResponseWriter, r *http.Request, u *User) {
	for _, k := range []string{"sec_on", "sec_block_paths", "access_on", "trust_proxy"} {
		v := "0"
		if r.FormValue(k) == "1" {
			v = "1"
		}
		_ = setSetting(a.DB, k, v)
	}
	_ = setSetting(a.DB, "sec_rate", strconv.Itoa(parseIntDefault(r.FormValue("sec_rate"), 120)))
	_ = setSetting(a.DB, "sec_ban_min", strconv.Itoa(parseIntDefault(r.FormValue("sec_ban_min"), 10)))
	http.Redirect(w, r, "/admin/access?msg="+urlq("安全设置已保存"), http.StatusSeeOther)
}

func (a *App) changePassword(w http.ResponseWriter, r *http.Request, u *User) {
	current := r.FormValue("current_password")
	pw := r.FormValue("password")
	confirm := r.FormValue("confirm_password")
	back := "/admin/password"
	sep := "?err="
	if u.MustChangePass == 1 {
		back += "?forced=1"
		sep = "&err="
	}
	if !checkPW(u.Password, current) {
		http.Redirect(w, r, back+sep+"current", http.StatusSeeOther)
		return
	}
	if pw == current {
		http.Redirect(w, r, back+sep+"same", http.StatusSeeOther)
		return
	}
	if pw != confirm {
		http.Redirect(w, r, back+sep+"confirm", http.StatusSeeOther)
		return
	}
	if msg := loadPasswordPolicy(getSettings(a.DB)).Validate(u.Username, pw); msg != "" {
		http.Redirect(w, r, back+sep+urlq(msg), http.StatusSeeOther)
		return
	}
	if _, err := a.DB.Exec("UPDATE users SET password=?,must_change_password=0 WHERE id=?", hashPW(pw), u.ID); err != nil {
		http.Redirect(w, r, back+sep+"save", http.StatusSeeOther)
		return
	}
	if c, err := r.Cookie("sid"); err == nil && c.Value != "" {
		_, _ = a.DB.Exec("DELETE FROM sessions WHERE uid=? AND sid<>?", u.ID, c.Value)
	} else {
		a.Auth.dropUser(u.ID)
	}
	http.Redirect(w, r, "/admin?msg="+urlq("密码已修改"), http.StatusSeeOther)
}

// saveMusic 保存「背景音乐」模块：开关、音量、自动播放与歌单。
// 2.16.0 起音乐是一份独立歌单，不再有按主题的曲目表。
func (a *App) saveMusic(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	_ = r.ParseForm()
	on, auto := "0", "0"
	if r.FormValue("music_on") == "1" {
		on = "1"
	}
	if r.FormValue("music_autoplay") == "1" {
		auto = "1"
	}
	vol := strings.TrimSpace(r.FormValue("music_volume"))
	if n, err := strconv.Atoi(vol); err != nil || n < 0 || n > 100 {
		vol = "45"
	}
	// 歌单重新按「名称 | 地址」序列化：顺带丢掉非法地址、去掉纯注释行，并限制在 30 首内
	var lines []string
	for _, t := range parseMusicTracks(r.FormValue("music_tracks")) {
		lines = append(lines, t.Name+" | "+t.URL)
	}
	for k, v := range map[string]string{
		"music_on": on, "music_autoplay": auto, "music_volume": vol,
		"music_tracks": strings.Join(lines, "\n"),
		// 旧版按主题配的曲目表全部作废，避免以后有人误以为它还在生效
		"music_dark": "", "music_light": "", "music_sepia": "", "music_sakura": "",
	} {
		_ = setSetting(a.DB, k, v)
	}
	msg := "音乐设置已保存"
	if on == "1" && len(lines) == 0 {
		msg = "已保存，但歌单是空的，前台不会显示播放器"
	}
	http.Redirect(w, r, "/admin/music?msg="+urlq(msg), http.StatusSeeOther)
}

// adminMusicUpload 上传一段音频到本站 uploads，并追加到歌单末尾。
func (a *App) adminMusicUpload(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	if err := r.ParseMultipartForm(24 << 20); err != nil {
		http.Redirect(w, r, "/admin/music?msg="+urlq("上传失败：文件太大或表单解析失败"), http.StatusSeeOther)
		return
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		http.Redirect(w, r, "/admin/music?msg="+urlq("请选择一个音频文件"), http.StatusSeeOther)
		return
	}
	defer f.Close()
	if h.Size <= 0 || h.Size > 20<<20 {
		http.Redirect(w, r, "/admin/music?msg="+urlq("音频需小于 20MB"), http.StatusSeeOther)
		return
	}
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	ext := audioExt(buf[:n])
	if ext == "" {
		http.Redirect(w, r, "/admin/music?msg="+urlq("只支持 MP3 / OGG / WAV / M4A / FLAC"), http.StatusSeeOther)
		return
	}
	name := fmt.Sprintf("%d-%d.%s", time.Now().Unix(), time.Now().UnixNano()%100000, ext)
	if err := os.MkdirAll(a.Cfg.UploadDir, 0o755); err != nil {
		http.Redirect(w, r, "/admin/music?msg="+urlq("上传失败：目录不可写"), http.StatusSeeOther)
		return
	}
	full := filepath.Join(a.Cfg.UploadDir, name)
	out, err := os.Create(full)
	if err == nil {
		_, werr := out.Write(buf[:n])
		if werr == nil {
			_, werr = io.Copy(out, f)
		}
		out.Close()
		if werr != nil {
			_ = os.Remove(full)
			err = werr
		}
	}
	if err != nil {
		http.Redirect(w, r, "/admin/music?msg="+urlq("上传失败："+err.Error()), http.StatusSeeOther)
		return
	}
	title := strings.TrimSpace(strings.TrimSuffix(filepath.Base(h.Filename), filepath.Ext(h.Filename)))
	if title == "" {
		title = name
	}
	st := getSettings(a.DB)
	var lines []string
	for _, t := range parseMusicTracks(st["music_tracks"]) {
		lines = append(lines, t.Name+" | "+t.URL)
	}
	lines = append(lines, title+" | /static/uploads/"+name)
	if len(lines) > 30 {
		lines = lines[len(lines)-30:]
	}
	_ = setSetting(a.DB, "music_tracks", strings.Join(lines, "\n"))
	_ = setSetting(a.DB, "music_on", "1")
	http.Redirect(w, r, "/admin/music?msg="+urlq("已上传《"+title+"》并加入歌单"), http.StatusSeeOther)
}

// audioExt 只靠文件头判断音频类型，不信任客户端给的扩展名。
func audioExt(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("ID3")):
		return "mp3"
	case len(data) > 2 && data[0] == 0xFF && (data[1]&0xF6) == 0xF0:
		return "mp3"
	case bytes.HasPrefix(data, []byte("OggS")):
		return "ogg"
	case len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WAVE":
		return "wav"
	case bytes.HasPrefix(data, []byte("fLaC")):
		return "flac"
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		return "m4a"
	}
	return ""
}

func (a *App) saveUpload(r *http.Request, field string) (string, error) {
	f, h, err := r.FormFile(field)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if h.Size > a.Cfg.MaxUploadSize {
		return "", fmt.Errorf("文件超过 2MB")
	}
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	ext := imageExt(buf[:n])
	if ext == "" {
		return "", fmt.Errorf("只支持 PNG/JPG/GIF/WebP")
	}
	name := fmt.Sprintf("%d-%d.%s", time.Now().Unix(), time.Now().UnixNano()%100000, ext)
	full := filepath.Join(a.Cfg.UploadDir, name)
	out, err := os.Create(full)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := out.Write(buf[:n]); err != nil {
		return "", err
	}
	if _, err := io.Copy(out, f); err != nil {
		return "", err
	}
	return "/static/uploads/" + name, nil
}

func imageExt(data []byte) string {
	if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return "png"
	}
	if bytes.HasPrefix(data, []byte("\xff\xd8")) {
		return "jpg"
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return "gif"
	}
	if len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && string(data[8:12]) == "WEBP" {
		return "webp"
	}
	return ""
}

func (a *App) importPostsJSON(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("只有管理员可以导入"), http.StatusSeeOther)
		return
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("请选择 JSON 文件"), http.StatusSeeOther)
		return
	}
	defer f.Close()
	if h.Size > 50<<20 {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("文件过大"), http.StatusSeeOther)
		return
	}
	data, _ := io.ReadAll(f)
	if err := importPostsData(a.DB, data, u.ID, u.Username); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("导入失败："+err.Error()), http.StatusSeeOther)
		return
	}
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin/backup?msg="+urlq("导入完成"), http.StatusSeeOther)
}

func (a *App) importURLs(w http.ResponseWriter, r *http.Request, u *User) {
	_ = r.ParseForm()
	urls := strings.Split(r.FormValue("urls"), "\n")
	category := firstNonEmpty(r.FormValue("category"), "系统")
	publish := 0
	if r.FormValue("publish") == "1" {
		publish = 1
	}
	n := 0
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" || !strings.HasPrefix(raw, "http") {
			continue
		}
		title, content, err := fetchArticle(raw)
		if err != nil || title == "" {
			continue
		}
		contentMD := content
		contentHTML := mdToHTML(content)
		_, err = a.DB.Exec("INSERT INTO posts(title,summary,category,content,content_md,content_format,tags,published,created_at,updated_at,author_id,author) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",
			title, truncate(plainText(content), 200), category, contentHTML, contentMD, "md", "", publish, nowStr(), nowStr(), u.ID, u.Username)
		if err != nil {
			continue
		}
		n++
	}
	invalidateSiteSummary(a.DB)
	http.Redirect(w, r, "/admin?msg="+urlq(fmt.Sprintf("已导入 %d 篇", n)), http.StatusSeeOther)
}

func fetchArticle(u string) (string, string, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "myblog-go/1.0")
	client := &http.Client{Timeout: 25 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", "", fmt.Errorf("status %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "", "", err
	}
	htmlText := string(body)
	titleRe := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	title := ""
	if m := titleRe.FindStringSubmatch(htmlText); len(m) > 1 {
		title = strings.TrimSpace(reTags.ReplaceAllString(m[1], ""))
	}
	// 去掉脚本、样式、标签，保留段落；转成 Markdown 段落。
	htmlText = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`).ReplaceAllString(htmlText, "")
	htmlText = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`).ReplaceAllString(htmlText, "")
	htmlText = regexp.MustCompile(`(?is)<(br|/p|/div|/h[1-6]|/li)>`).ReplaceAllString(htmlText, "\n")
	htmlText = reTags.ReplaceAllString(htmlText, "")
	htmlText = regexp.MustCompile(`\n{3,}`).ReplaceAllString(htmlText, "\n\n")
	htmlText = strings.TrimSpace(html.UnescapeString(htmlText))
	if title == "" {
		title = firstLine(htmlText)
	}
	return title, htmlText + "\n\n---\n\n原文：" + u, nil
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			return truncate(strings.TrimSpace(l), 80)
		}
	}
	return "未命名文章"
}

func (a *App) backupArchive(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	var buf bytes.Buffer
	if err := a.writeBackupArchive(&buf); err != nil {
		http.Error(w, "生成备份失败："+err.Error(), http.StatusInternalServerError)
		return
	}
	name := "myblog-backup-" + time.Now().Format("20060102-1504") + ".tar.gz"
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(buf.Bytes())
}

func addFile(tw *tar.Writer, path, name string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return
	}
	hdr, _ := tar.FileInfoHeader(fi, "")
	hdr.Name = name
	_ = tw.WriteHeader(hdr)
	_, _ = io.Copy(tw, f)
}

var _ = sql.ErrNoRows
var _ = multipart.ErrMessageTooLarge
