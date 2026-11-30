package main

import (
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

func (a *App) adminLogs(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	cfg := readLogSettings(a.DB)
	var levelOpts strings.Builder
	for _, l := range logLevels {
		sel := ""
		if cfg.Level == l {
			sel = " selected"
		}
		levelOpts.WriteString(`<option value="` + l + `"` + sel + `>` + l + `</option>`)
	}
	files := logFiles(a.Cfg.LogDir)
	var rows strings.Builder
	for i := len(files) - 1; i >= 0 && i >= len(files)-20; i-- {
		f := files[i]
		rows.WriteString(`<tr><td>` + esc(f.Name) + `</td><td>` + humanSize(f.Size) + `</td><td>` + esc(f.Mtime.Format("2006-01-02 15:04")) + `</td></tr>`)
	}
	if rows.Len() == 0 {
		rows.WriteString(`<tr><td colspan="3">暂无日志文件</td></tr>`)
	}
	tail := tailLog(filepath.Join(a.Cfg.LogDir, "app.log"), 300)
	lastClean := firstNonEmpty(getSettings(a.DB)["log_last_clean"], "尚未执行")
	body := `<section class="panel"><h2>日志配置</h2><p class="meta">当前占用 ` + humanSize(logTotalSize(a.Cfg.LogDir)) + ` ｜ 文件 ` + strconv.Itoa(len(files)) + ` 个 ｜ 最近清理 ` + esc(lastClean) + `</p>` +
		`<form method="post" action="/admin/logs/save" class="form"><div class="formrow"><label>日志级别<select name="log_level">` + levelOpts.String() + `</select></label><label>空间上限（MB）<input type="number" name="log_max_mb" min="5" max="10240" value="` + strconv.Itoa(cfg.MaxMB) + `"></label><label>单文件轮转阈值（MB）<input type="number" name="log_rotate_mb" min="1" max="1024" value="` + strconv.Itoa(cfg.RotateMB) + `"></label><label>历史保留天数<input type="number" name="log_keep_days" min="1" max="3650" value="` + strconv.Itoa(cfg.KeepDays) + `"></label><label>自动清理间隔（分钟）<input type="number" name="log_clean_interval" min="5" max="1440" value="` + strconv.Itoa(cfg.Interval) + `"></label></div><button class="btn" type="submit">保存日志配置</button></form>` +
		`<form method="post" action="/admin/logs/clean" onsubmit="return confirm('按当前配置立即清理日志？')"><button class="btn ghost" type="submit">立即清理一次</button></form>` +
		`<p class="meta">超过空间上限时先删最旧的历史文件；仍超限则对当前 app.log 只保留末尾一半内容。</p></section>` +
		`<section class="panel"><h2>日志文件</h2><div class="adm-table"><table class="tbl"><thead><tr><th>文件</th><th>大小</th><th>最后修改</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div></section>` +
		`<section class="panel"><h2>最近 300 行</h2><pre class="logtail">` + esc(firstNonEmpty(tail, "暂无日志内容")) + `</pre></section>`
	a.renderAdmin(w, r, u, "运行日志", "日志级别、轮转、保留与清理", "logs", body, r.URL.Query().Get("msg"))
}

func (a *App) saveLogConfig(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	lvl := strings.TrimSpace(r.FormValue("log_level"))
	valid := false
	for _, l := range logLevels {
		if lvl == l {
			valid = true
		}
	}
	if !valid {
		lvl = "INFO"
	}
	num := func(key string, def, lo, hi int) int {
		n, err := strconv.Atoi(strings.TrimSpace(r.FormValue(key)))
		if err != nil {
			n = def
		}
		if n < lo {
			n = lo
		}
		if n > hi {
			n = hi
		}
		return n
	}
	_ = setSetting(a.DB, "log_level", lvl)
	_ = setSetting(a.DB, "log_max_mb", strconv.Itoa(num("log_max_mb", 200, 5, 10240)))
	_ = setSetting(a.DB, "log_rotate_mb", strconv.Itoa(num("log_rotate_mb", 10, 1, 1024)))
	_ = setSetting(a.DB, "log_keep_days", strconv.Itoa(num("log_keep_days", 30, 1, 3650)))
	_ = setSetting(a.DB, "log_clean_interval", strconv.Itoa(num("log_clean_interval", 60, 5, 1440)))
	log.Printf("管理员 %s 保存日志配置", u.Username)
	http.Redirect(w, r, "/admin/logs?msg="+urlq("日志配置已保存"), http.StatusSeeOther)
}

func (a *App) cleanLogsAction(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	msg := cleanupLogs(a.Cfg, a.DB, "手动")
	http.Redirect(w, r, "/admin/logs?msg="+urlq(msg), http.StatusSeeOther)
}
