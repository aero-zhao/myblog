package main

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	autoBackupPrefix      = "myblog-auto-"
	autoBackupSuffix      = ".tar.gz"
	autoBackupTimeLayout  = "2006-01-02 15:04:05"
	autoBackupFileLayout  = "20060102-150405.000000000"
	autoBackupDefaultKeep = 7
	backupFormat          = "myblog-backup-v1"
)

type backupManifest struct {
	Format         string   `json:"format"`
	App            string   `json:"app"`
	Version        string   `json:"version"`
	CreatedAt      string   `json:"created_at"`
	IncludesConfig bool     `json:"includes_config"`
	ConfigFiles    []string `json:"config_files"`
	HasUploads     bool     `json:"has_uploads"`
}

var errAutoBackupBusy = errors.New("已有备份任务正在执行")

type autoBackupFile struct {
	Name string
	Size int64
	At   time.Time
}

func (a *App) startAutoBackup() {
	go func() {
		a.maybeAutoBackup()
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for range t.C {
			a.maybeAutoBackup()
		}
	}()
}

func (a *App) maybeAutoBackup() {
	st := getSettings(a.DB)
	if !autoBackupDue(st, time.Now()) {
		return
	}
	if err := a.runAutoBackup("定时"); err != nil && !errors.Is(err, errAutoBackupBusy) {
		log.Printf("自动备份失败: %v", err)
	}
}

func autoBackupEveryHours(st Settings) int {
	switch strings.TrimSpace(st["auto_backup_every"]) {
	case "3":
		return 3 * 24
	case "7":
		return 7 * 24
	default:
		return 24
	}
}

func autoBackupKeepCount(st Settings) int {
	n, _ := strconv.Atoi(strings.TrimSpace(st["auto_backup_keep"]))
	switch n {
	case 3, 7, 14, 30:
		return n
	default:
		return autoBackupDefaultKeep
	}
}

func autoBackupDue(st Settings, now time.Time) bool {
	if strings.TrimSpace(st["auto_backup_enabled"]) != "1" {
		return false
	}
	last, err := time.ParseInLocation(autoBackupTimeLayout, strings.TrimSpace(st["auto_backup_last_at"]), time.Local)
	if err != nil || last.IsZero() {
		return true
	}
	return !now.Before(last.Add(time.Duration(autoBackupEveryHours(st)) * time.Hour))
}

// writeBackupArchive 生成整站迁移包。数据库先 VACUUM INTO 生成一致性快照，
// 再和上传文件、主题样式、运行配置一起写入 tar.gz；不包含访问日志和运行日志。
func (a *App) writeBackupArchive(w io.Writer) error {
	dir, err := os.MkdirTemp("", "myblog-backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	snapshot := filepath.Join(dir, "blog.db")
	if _, err := a.DB.Exec("VACUUM INTO ?", snapshot); err != nil {
		return fmt.Errorf("数据库快照失败：%w", err)
	}
	// 访问日志也在 SQLite 内。仅操作临时副本，清空后压缩以移除空闲页。
	if err := omitBackupAccessLog(snapshot); err != nil {
		return fmt.Errorf("处理备份访问日志失败：%w", err)
	}

	configFiles, err := a.backupConfigFiles()
	if err != nil {
		return err
	}
	manifest := backupManifest{
		Format: backupFormat, App: "myblog", Version: appVersion,
		CreatedAt:      time.Now().Format(autoBackupTimeLayout),
		IncludesConfig: len(configFiles) > 0, HasUploads: a.Cfg.UploadDir != "",
	}
	for _, file := range configFiles {
		manifest.ConfigFiles = append(manifest.ConfigFiles, file.name)
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", " ")
	if err != nil {
		return err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := addBytes(tw, "backup.json", manifestJSON, 0o644); err != nil {
		return err
	}
	if err := addFile(tw, snapshot, "data/blog.db"); err != nil {
		return err
	}
	if manifest.HasUploads {
		err := filepath.Walk(a.Cfg.UploadDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if path == a.Cfg.UploadDir && !info.IsDir() {
				return fmt.Errorf("上传路径不是目录：%s", path)
			}
			if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("上传内容不是普通文件：%s", path)
			}
			rel, err := filepath.Rel(a.Cfg.UploadDir, path)
			if err != nil {
				return err
			}
			return addFile(tw, path, "static/uploads/"+filepath.ToSlash(rel))
		})
		if err != nil {
			return fmt.Errorf("备份上传目录失败：%w", err)
		}
	}
	for _, name := range []string{"style.css", "themes.css", "backgrounds.css", "skins.css", "kb.css"} {
		path := filepath.Join(a.Cfg.BaseDir, "static", name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := addFile(tw, path, "static/"+name); err != nil {
			return err
		}
	}
	for _, file := range configFiles {
		if err := addFile(tw, file.path, file.name); err != nil {
			return err
		}
	}
	const note = "本目录保存备份时的运行配置，可能包含 TLS 私钥等敏感信息。请妥善保管备份包。\n默认只恢复数据库、上传文件和主题样式。勾选“同时恢复服务器配置”后才会恢复运行配置。\n"
	if err := addBytes(tw, "config/README.txt", []byte(note), 0o644); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func omitBackupAccessLog(snapshot string) error {
	db, err := sql.Open("sqlite", snapshot)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA journal_mode=DELETE"); err != nil {
		return err
	}
	res, err := db.Exec("DELETE FROM access_log")
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	_, err = db.Exec("VACUUM")
	return err
}

type backupFile struct{ path, name string }

func (a *App) backupConfigFiles() ([]backupFile, error) {
	candidates := []backupFile{
		{a.Cfg.EnvFile, "config/myblog.env"},
		{a.Cfg.PortFile, "config/port.conf"},
		{a.Cfg.PublicPortFile, "config/public_port.conf"},
		{a.Cfg.NginxConf, "config/nginx.conf"},
		{filepath.Join("/etc/systemd/system", a.Cfg.ServiceName+".service"), "config/myblog.service"},
		{a.Cfg.TLSCert, "config/tls-cert.pem"},
		{a.Cfg.TLSKey, "config/tls-key.pem"},
	}
	var out []backupFile
	for _, c := range candidates {
		if c.path == "" {
			continue
		}
		if _, err := os.Stat(c.path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func addBytes(tw *tar.Writer, name string, data []byte, mode int64) error {
	hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Now(), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func addFile(tw *tar.Writer, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("无法备份非普通文件：%s", path)
	}
	hdr, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	hdr.Name = name
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

func (a *App) runAutoBackup(trigger string) error {
	if !a.autoBackupMu.TryLock() {
		return errAutoBackupBusy
	}
	defer a.autoBackupMu.Unlock()

	if err := os.MkdirAll(a.Cfg.BackupDir, 0o755); err != nil {
		a.recordAutoBackup(trigger, "", 0, err)
		return err
	}
	name := autoBackupPrefix + time.Now().Format(autoBackupFileLayout) + autoBackupSuffix
	full := filepath.Join(a.Cfg.BackupDir, name)
	partial := full + ".part"
	f, err := os.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		a.recordAutoBackup(trigger, "", 0, err)
		return err
	}
	err = a.writeBackupArchive(f)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(partial, full)
	}
	if err != nil {
		_ = os.Remove(partial)
		_ = os.Remove(full)
		a.recordAutoBackup(trigger, "", 0, err)
		return err
	}
	fi, statErr := os.Stat(full)
	if statErr != nil {
		_ = os.Remove(full)
		a.recordAutoBackup(trigger, "", 0, statErr)
		return statErr
	}
	a.pruneAutoBackups(autoBackupKeepCount(getSettings(a.DB)))
	a.recordAutoBackup(trigger, name, fi.Size(), nil)
	log.Printf("自动备份完成：%s（%s）", name, humanSize(fi.Size()))
	return nil
}

func (a *App) recordAutoBackup(trigger, name string, size int64, err error) {
	_ = setSetting(a.DB, "auto_backup_last_at", time.Now().Format(autoBackupTimeLayout))
	if err != nil {
		_ = setSetting(a.DB, "auto_backup_last_result", truncate("失败（"+trigger+"）："+err.Error(), 220))
		return
	}
	_ = setSetting(a.DB, "auto_backup_last_result", truncate(fmt.Sprintf("成功（%s）：%s，%s", trigger, name, humanSize(size)), 220))
}

func (a *App) autoBackupNames() []string {
	entries, err := os.ReadDir(a.Cfg.BackupDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, autoBackupPrefix) && strings.HasSuffix(name, autoBackupSuffix) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (a *App) autoBackupFiles() []autoBackupFile {
	names := a.autoBackupNames()
	out := make([]autoBackupFile, 0, len(names))
	for _, name := range names {
		fi, err := os.Stat(filepath.Join(a.Cfg.BackupDir, name))
		if err != nil {
			continue
		}
		out = append(out, autoBackupFile{Name: name, Size: fi.Size(), At: fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

func (a *App) pruneAutoBackups(keep int) {
	names := a.autoBackupNames()
	if keep < 1 {
		keep = autoBackupDefaultKeep
	}
	if len(names) <= keep {
		return
	}
	for _, name := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(a.Cfg.BackupDir, name))
	}
}

func validAutoBackupName(name string) bool {
	return filepath.Base(name) == name &&
		strings.HasPrefix(name, autoBackupPrefix) &&
		strings.HasSuffix(name, autoBackupSuffix)
}

func (a *App) adminAutoBackupSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	enabled := "0"
	if r.FormValue("enabled") == "1" {
		enabled = "1"
	}
	every := strings.TrimSpace(r.FormValue("every"))
	switch every {
	case "1", "3", "7":
	default:
		every = "1"
	}
	keep := strings.TrimSpace(r.FormValue("keep"))
	switch keep {
	case "3", "7", "14", "30":
	default:
		keep = "7"
	}
	_ = setSetting(a.DB, "auto_backup_enabled", enabled)
	_ = setSetting(a.DB, "auto_backup_every", every)
	_ = setSetting(a.DB, "auto_backup_keep", keep)
	if enabled == "1" {
		go a.maybeAutoBackup()
	}
	msg := "自动备份设置已保存"
	if enabled == "1" {
		msg = "已开启定期自动备份，首次备份将在后台执行"
	}
	http.Redirect(w, r, "/admin/backup?msg="+urlq(msg), http.StatusSeeOther)
}

func (a *App) adminAutoBackupRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	if err := a.runAutoBackup("手动"); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("备份失败："+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/backup?msg="+urlq("备份完成"), http.StatusSeeOther)
}

func (a *App) adminAutoBackupDownload(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if !validAutoBackupName(name) {
		http.Error(w, "备份文件不存在", http.StatusNotFound)
		return
	}
	full := filepath.Join(a.Cfg.BackupDir, name)
	fi, err := os.Stat(full)
	if err != nil || fi.IsDir() {
		http.Error(w, "备份文件不存在", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, full)
}

func (a *App) adminAutoBackupHTML(st Settings) string {
	enabled := strings.TrimSpace(st["auto_backup_enabled"]) == "1"
	checked := ""
	if enabled {
		checked = " checked"
	}
	everyOpt := func(v, label string) string {
		sel := ""
		if strings.TrimSpace(st["auto_backup_every"]) == v || (strings.TrimSpace(st["auto_backup_every"]) == "" && v == "1") {
			sel = " selected"
		}
		return `<option value="` + v + `"` + sel + `>` + label + `</option>`
	}
	keepOpt := func(v, label string) string {
		sel := ""
		if strings.TrimSpace(st["auto_backup_keep"]) == v || (strings.TrimSpace(st["auto_backup_keep"]) == "" && v == "7") {
			sel = " selected"
		}
		return `<option value="` + v + `"` + sel + `>` + label + `</option>`
	}

	lastAt := strings.TrimSpace(st["auto_backup_last_at"])
	lastResult := strings.TrimSpace(st["auto_backup_last_result"])
	if lastAt == "" {
		lastAt = "尚未执行"
	}
	if lastResult == "" {
		lastResult = "尚未执行"
	}
	next := "首次开启后立即执行"
	if enabled {
		if last, err := time.ParseInLocation(autoBackupTimeLayout, strings.TrimSpace(st["auto_backup_last_at"]), time.Local); err == nil {
			next = last.Add(time.Duration(autoBackupEveryHours(st)) * time.Hour).Format("2006-01-02 15:04")
		}
	}

	var rows strings.Builder
	for _, f := range a.autoBackupFiles() {
		rows.WriteString(`<tr><td class="breakall">` + esc(f.Name) + `</td><td>` + humanSize(f.Size) + `</td><td class="meta">` + esc(f.At.Format("2006-01-02 15:04")) + `</td><td class="ops"><a class="mini" href="/admin/backup/auto/download?name=` + url.QueryEscape(f.Name) + `">下载</a></td></tr>`)
	}
	files := `<p class="meta">暂无自动备份文件。可在关闭定时任务时使用“立即备份一次”。</p>`
	if rows.Len() > 0 {
		files = `<div class="adm-table"><table class="tbl"><thead><tr><th>备份文件</th><th>大小</th><th>时间</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div>`
	}

	return `<section class="panel"><h2>自动备份 <span class="adm-hint">管理员可控，默认关闭</span></h2>` +
		`<form method="post" action="/admin/backup/auto" class="form">` +
		`<label class="chk"><input type="checkbox" name="enabled" value="1"` + checked + `>开启定期自动备份</label>` +
		`<div class="formrow"><label>执行频率<select name="every">` + everyOpt("1", "每天") + everyOpt("3", "每 3 天") + everyOpt("7", "每周") + `</select></label>` +
		`<label>本地保留份数<select name="keep">` + keepOpt("3", "3 份") + keepOpt("7", "7 份") + keepOpt("14", "14 份") + keepOpt("30", "30 份") + `</select></label></div>` +
		`<p><button class="btn" type="submit">保存自动备份设置</button></p></form>` +
		`<p class="meta">备份包含 SQLite 一致性快照、上传文件、主题样式与运行配置，不含访问日志和运行日志。开启后保存在服务器 <b>` + esc(a.Cfg.BackupDir) + `</b>，首次执行最长约 5 分钟。</p>` +
		`<p class="meta">上次备份：<b>` + esc(lastAt) + `</b> ｜ 结果：<b>` + esc(lastResult) + `</b> ｜ 下次约：<b>` + esc(next) + `</b></p>` +
		`<form method="post" action="/admin/backup/auto/run"><button class="btn ghost" type="submit">立即备份一次</button></form>` +
		files + `</section>`
}
