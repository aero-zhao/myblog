package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func shortSHA(s string) string {
	if len(s) <= 16 {
		return s
	}
	return s[:16] + "…"
}

func ipdbField(label, value string) string {
	return `<tr><th>` + esc(label) + `</th><td>` + esc(value) + `</td></tr>`
}

func (a *App) adminIPDB(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	st := getSettings(a.DB)
	info := currentIPDBInfo()
	sourceURL := firstNonEmpty(st["ipdb_source_url"], ipdbDefaultSourceURL)
	hours := parseIntDefault(st["ipdb_check_hours"], ipdbDefaultHours)
	if hours < 6 {
		hours = 6
	}
	if hours > 720 {
		hours = 720
	}
	autoChecked := checked(st["ipdb_auto_enabled"] == "1")

	status := `<table class="tbl"><tbody>` +
		ipdbField("当前来源", info.Source) +
		ipdbField("文件路径", firstNonEmpty(info.Path, "二进制内置（随程序编译）")) +
		ipdbField("文件大小", humanSize(info.Size)) +
		`<tr><th>SHA256</th><td class="breakall">` + esc(info.SHA256) + `</td></tr>` +
		ipdbField("数据日期", firstNonEmpty(st["ipdb_data_date"], "未知")) +
		ipdbField("上游提交", firstNonEmpty(st["ipdb_commit"], "未记录（在线更新或上传）")) +
		ipdbField("加载时间", info.LoadedAt.Format("2006-01-02 15:04")) +
		ipdbField("最近检查", firstNonEmpty(st["ipdb_last_check"], "尚未检查")) +
		ipdbField("最近结果", firstNonEmpty(st["ipdb_last_result"], "无")) +
		`</tbody></table>`

	testBox := ""
	if testIP := strings.TrimSpace(r.URL.Query().Get("test_ip")); testIP != "" {
		raw := lookupIPRegion(testIP)
		result := "查询失败或不是有效 IP"
		if raw != "" {
			result = firstNonEmpty(adminIPRegionLang(raw, lang), tr(lang, "未知", "Unknown")) + "（" + tr(lang, "原始", "raw") + "：" + raw + "）"
		}
		testBox = `<p class="meta">测试 <b>` + esc(testIP) + `</b>：` + esc(result) + `</p>`
	}

	var backupRows strings.Builder
	for _, b := range a.ipdbBackups() {
		backupRows.WriteString(`<tr><td class="breakall">` + esc(b.Name) + `</td><td>` + humanSize(b.Size) + `</td><td>` + esc(b.At.Format("2006-01-02 15:04")) + `</td></tr>`)
	}
	backupTable := `<p class="meta">暂无外部库备份。上传或在线更新成功后会先备份旧文件，最多保留 ` + strconv.Itoa(ipdbMaxBackups) + ` 份。</p>`
	rollbackForm := ""
	if backupRows.Len() > 0 {
		backupTable = `<div class="adm-table"><table class="tbl"><thead><tr><th>备份文件</th><th>大小</th><th>时间</th></tr></thead><tbody>` + backupRows.String() + `</tbody></table></div>`
		rollbackForm = `<form method="post" action="/admin/ipdb/rollback" onsubmit="return confirm('回滚到最近一份备份？')"><button class="btn ghost" type="submit">回滚最近备份</button></form>`
	}

	body := `<section class="panel"><h2>当前 IP 地址库</h2><p class="meta">留言属地与访问地图使用的 IPv4 离线库。内置库随二进制发布；外部库放在 <code>data/ipdb/ip2region_v4.xdb</code>，启动时优先加载，损坏会自动回退内置库。</p>` +
		status + testBox +
		`<form method="get" action="/admin/ipdb" class="form"><div class="formrow"><label>测试 IP<input name="test_ip" placeholder="例如 8.8.8.8 / 114.114.114.114"></label><button class="btn ghost" type="submit">查询归属地</button></div></form></section>` +

		`<form method="post" action="/admin/ipdb/save" class="panel form"><h2>定期获取与更新源</h2>` +
		`<label class="chk"><input type="checkbox" name="ipdb_auto_enabled" value="1"` + autoChecked + `>启用定期检查并自动替换</label>` +
		`<div class="formrow"><label>检查间隔（小时，6–720）<input type="number" name="ipdb_check_hours" min="6" max="720" value="` + strconv.Itoa(hours) + `"></label><label>更新源（HTTPS）<input name="ipdb_source_url" value="` + esc(sourceURL) + `"></label></div>` +
		`<p class="meta">默认通过 jsDelivr 加速源读取 ip2region 官方仓库，国内下载通常更快；也可以换成 GitHub raw 或自建 HTTPS 镜像。只允许 HTTPS，禁止本机、内网 IP 字面地址。自动检查每 30 分钟判断一次是否到期，下载后先校验再原子替换。</p>` +
		`<button class="btn" type="submit">保存更新配置</button></form>` +

		`<section class="panel form"><h2>立即检查并更新</h2><p class="meta">使用上面已保存的更新源。若服务器返回 304 或 SHA256 未变化，不写文件、不重启。</p><form method="post" action="/admin/ipdb/update" onsubmit="return confirm('立即从更新源检查并替换 IP 库？')"><button class="btn" type="submit">检查并更新</button></form></section>` +

		`<form method="post" action="/admin/ipdb/upload" enctype="multipart/form-data" class="panel form"><h2>上传 .xdb</h2><p class="meta">适合内网镜像或手工拿到新库时使用。上传后会校验文件、备份旧库并热替换，不需要重启服务。</p><label>IP 库文件（最大 64 MB）<input type="file" name="xdb_file" accept=".xdb,application/octet-stream" required></label><button class="btn" type="submit">校验并替换</button></form>` +

		`<section class="panel"><h2>回滚与恢复</h2>` + backupTable +
		`<div class="formrow">` + rollbackForm + `<form method="post" action="/admin/ipdb/reset" onsubmit="return confirm('删除外部库并恢复为二进制内置库？')"><button class="btn ghost" type="submit">恢复内置库</button></form></div></section>` +

		`<section class="panel form"><h2>留言属地重算</h2><p class="meta">IP 库更新后，访问地图会自动按新库统计；留言板保存的是提交时的属地，旧留言不会自动变化。需要时可按当前库重算全部历史留言。</p><form method="post" action="/admin/ipdb/backfill" onsubmit="return confirm('按当前 IP 库重算全部历史留言属地？')"><button class="btn ghost" type="submit">重算历史留言属地</button></form></section>`

	a.renderAdmin(w, r, u, "IP 地址库", "离线 IP 库版本、定期更新与回滚", "ipdb", body, r.URL.Query().Get("msg"))
}

func (a *App) saveIPDBConfig(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	sourceURL, err := validateIPDBSourceURL(r.FormValue("ipdb_source_url"))
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq(err.Error()), http.StatusSeeOther)
		return
	}
	hours := parseIntDefault(r.FormValue("ipdb_check_hours"), ipdbDefaultHours)
	if hours < 6 {
		hours = 6
	}
	if hours > 720 {
		hours = 720
	}
	auto := "0"
	if r.FormValue("ipdb_auto_enabled") == "1" {
		auto = "1"
	}
	oldURL := getSettings(a.DB)["ipdb_source_url"]
	_ = setSetting(a.DB, "ipdb_source_url", sourceURL)
	_ = setSetting(a.DB, "ipdb_check_hours", strconv.Itoa(hours))
	_ = setSetting(a.DB, "ipdb_auto_enabled", auto)
	if oldURL != sourceURL {
		_ = setSetting(a.DB, "ipdb_etag", "")
		_ = setSetting(a.DB, "ipdb_etag_url", "")
	}
	http.Redirect(w, r, "/admin/ipdb?msg="+urlq("更新配置已保存"), http.StatusSeeOther)
}

func (a *App) updateIPDBAction(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	msg, err := a.updateIPDBFromURL(firstNonEmpty(getSettings(a.DB)["ipdb_source_url"], ipdbDefaultSourceURL))
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("更新失败："+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/ipdb?msg="+urlq(msg), http.StatusSeeOther)
}

func (a *App) uploadIPDB(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	transferDeadline(w)
	r.Body = http.MaxBytesReader(w, r.Body, ipdbMaxBytes+4<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("上传内容过大或格式错误"), http.StatusSeeOther)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("xdb_file")
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("请选择 .xdb 文件"), http.StatusSeeOther)
		return
	}
	defer file.Close()
	if header.Size > ipdbMaxBytes {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("文件超过 64 MB"), http.StatusSeeOther)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, ipdbMaxBytes+1))
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("读取上传文件失败："+err.Error()), http.StatusSeeOther)
		return
	}
	if len(data) > ipdbMaxBytes {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("文件超过 64 MB"), http.StatusSeeOther)
		return
	}
	info, err := a.installIPDB(data, "上传", "", "", "")
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("替换失败："+err.Error()), http.StatusSeeOther)
		return
	}
	_ = setSetting(a.DB, "ipdb_last_check", nowStr())
	_ = setSetting(a.DB, "ipdb_last_result", "已上传并热替换 "+shortSHA(info.SHA256))
	http.Redirect(w, r, "/admin/ipdb?msg="+urlq("IP 库已校验并热替换"), http.StatusSeeOther)
}

func (a *App) rollbackIPDBAction(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	info, err := a.rollbackIPDB()
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("回滚失败："+err.Error()), http.StatusSeeOther)
		return
	}
	_ = setSetting(a.DB, "ipdb_last_check", nowStr())
	_ = setSetting(a.DB, "ipdb_last_result", "已回滚到 "+shortSHA(info.SHA256))
	http.Redirect(w, r, "/admin/ipdb?msg="+urlq("已回滚到上一份备份"), http.StatusSeeOther)
}

func (a *App) resetIPDBAction(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	info, err := a.resetIPDBToBuiltin()
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("恢复失败："+err.Error()), http.StatusSeeOther)
		return
	}
	_ = setSetting(a.DB, "ipdb_last_check", nowStr())
	_ = setSetting(a.DB, "ipdb_last_result", "已恢复为内置库 "+shortSHA(info.SHA256))
	http.Redirect(w, r, "/admin/ipdb?msg="+urlq("已恢复为内置库"), http.StatusSeeOther)
}

func (a *App) backfillIPDBAction(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	rows, err := a.DB.Query("SELECT id,ip FROM guestbook WHERE ip<>''")
	if err != nil {
		http.Redirect(w, r, "/admin/ipdb?msg="+urlq("查询留言失败："+err.Error()), http.StatusSeeOther)
		return
	}
	type pending struct {
		id     int64
		region string
	}
	var items []pending
	for rows.Next() {
		var id int64
		var ip string
		if rows.Scan(&id, &ip) == nil {
			items = append(items, pending{id: id, region: lookupIPRegion(ip)})
		}
	}
	rows.Close()
	n := 0
	for _, item := range items {
		if item.region == "" {
			continue
		}
		if _, err := a.DB.Exec("UPDATE guestbook SET ip_region=? WHERE id=?", item.region, item.id); err == nil {
			n++
		}
	}
	a.invalidateVisitMapCache()
	http.Redirect(w, r, "/admin/ipdb?msg="+urlq(fmt.Sprintf("已重算 %d 条留言属地", n)), http.StatusSeeOther)
}
