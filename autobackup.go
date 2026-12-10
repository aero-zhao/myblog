package main

import (
	"archive/tar"
	"compress/gzip"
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

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	add := func(path, name string) {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 {
			return
		}
		if fi.IsDir() {
			_ = filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
				if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return nil
				}
				rel, relErr := filepath.Rel(path, p)
				if relErr != nil {
					return nil
				}
				addFile(tw, p, strings.TrimSuffix(name, "/")+"/"+filepath.ToSlash(rel))
				return nil
			})
			return
		}
		if fi.Mode().IsRegular() {
			addFile(tw, path, name)
		}
	}

	configSources := a.backupConfigSources()
	configFiles := make([]string, 0, len(configSources))
	for _, src := range configSources {
		configFiles = append(configFiles, src.Name)
	}
	_, uploadErr := os.Stat(a.Cfg.UploadDir)
	manifest := backupManifest{
		Format:         backupFormat,
		App:            "myblog",
		Version:        appVersion,
		CreatedAt:      time.Now().Format(autoBackupTimeLayout),
		IncludesConfig: len(configFiles) > 0,
		ConfigFiles:    configFiles,
		HasUploads:     uploadErr == nil,
	}
	manifestJSON, _ := json.MarshalIndent(manifest, "", " ")
	addBytes(tw, "backup.json", manifestJSON, 0o644)

	add(snapshot, "data/blog.db")
	add(a.Cfg.UploadDir, "static/uploads")
	add(filepath.Join(a.Cfg.BaseDir, "static", "style.css"), "static/style.css")
	add(filepath.Join(a.Cfg.BaseDir, "static", "themes.css"), "static/themes.css")
	add(filepath.Join(a.Cfg.BaseDir, "static", "backgrounds.css"), "static/backgrounds.css")
	add(filepath.Join(a.Cfg.BaseDir, "static", "skins.css"), "static/skins.css")
	add(filepath.Join(a.Cfg.BaseDir, "static", "kb.css"), "static/kb.css")
	for _, src := range configSources {
		add(src.Path, src.Name)
	}
	addBytes(tw, "config/README.txt", []byte("本目录保存备份时的运行配置（.env、端口、Nginx、systemd、TLS 证书和私钥），供迁移或灾难恢复时人工核对。\n恢复功能只恢复数据库、上传文件和主题样式，不会自动覆盖当前服务器的 .env、端口、Nginx、systemd 或 TLS 文件。\n"), 0o644)
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return err
	}
	return gz.Close()
}

// backupConfigSource 是一条可打包的运行配置：备份内统一叫 Name，来源是机器上的 Path。
type backupConfigSource struct {
	Name string
	Path string
}

// backupConfigSources 列出当前机器上真实存在的配置文件。
// Nginx + acme.sh 部署时不会设置 MYBLOG_TLS_CERT（否则程序会自己起 TLS），
// 证书只在 Nginx 目录里，所以这里额外探测常见路径，保证迁移包带上证书和私钥。
func (a *App) backupConfigSources() []backupConfigSource {
	cands := []backupConfigSource{
		{"config/myblog.env", a.Cfg.EnvFile},
		{"config/port.conf", a.Cfg.PortFile},
		{"config/public_port.conf", a.Cfg.PublicPortFile},
		{"config/nginx.conf", a.Cfg.NginxConf},
		{"config/myblog.service", filepath.Join("/etc/systemd/system", a.Cfg.ServiceName+".service")},
		{"config/tls-cert.pem", a.Cfg.TLSCert},
		{"config/tls-key.pem", a.Cfg.TLSKey},
	}
	if a.Cfg.TLSCert == "" || a.Cfg.TLSKey == "" {
		if domain := strings.TrimSpace(a.Cfg.Domain); domain != "" {
			for _, dir := range []string{
				filepath.Join("/etc/nginx/ssl", domain),
				filepath.Join("/etc/letsencrypt/live", domain),
			} {
				cert := filepath.Join(dir, "fullchain.pem")
				key := filepath.Join(dir, "privkey.pem")
				if a.Cfg.TLSCert == "" && fileIsRegular(cert) {
					cands[5].Path = cert
				}
				if a.Cfg.TLSKey == "" && fileIsRegular(key) {
					cands[6].Path = key
				}
				if cands[5].Path != "" && cands[6].Path != "" {
					break
				}
			}
		}
	}
	var out []backupConfigSource
	for _, c := range cands {
		if c.Path == "" {
			continue
		}
		if fileIsRegular(c.Path) {
			out = append(out, c)
		}
	}
	return out
}

func fileIsRegular(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

func (a *App) backupConfigFiles() []string {
	sources := a.backupConfigSources()
	out := make([]string, 0, len(sources))
	for _, s := range sources {
		out = append(out, s.Name)
	}
	return out
}

func addBytes(tw *tar.Writer, name string, data []byte, mode int64) {
	hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Now(), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		return
	}
	_, _ = tw.Write(data)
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
	a.cleanStaleBackupParts()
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

// cleanStaleBackupParts 删掉上次中断留下的 .part，否则新备份会一直撞 O_EXCL 失败。
func (a *App) cleanStaleBackupParts() {
	entries, err := os.ReadDir(a.Cfg.BackupDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".part") {
			continue
		}
		if strings.HasPrefix(name, autoBackupPrefix) {
			_ = os.Remove(filepath.Join(a.Cfg.BackupDir, name))
		}
	}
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

// adminAutoBackupDelete 删除单个自动备份文件；名字先过白名单，避免越权删别的路径。
func (a *App) adminAutoBackupDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if !validAutoBackupName(name) {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("备份文件不存在"), http.StatusSeeOther)
		return
	}
	full := filepath.Join(a.Cfg.BackupDir, name)
	if fi, err := os.Stat(full); err != nil || fi.IsDir() {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("备份文件不存在"), http.StatusSeeOther)
		return
	}
	if err := os.Remove(full); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("删除失败："+err.Error()), http.StatusSeeOther)
		return
	}
	log.Printf("已手动删除备份：%s", name)
	http.Redirect(w, r, "/admin/backup?msg="+urlq("已删除 "+name), http.StatusSeeOther)
}

// adminAutoBackupDeleteAll 清空全部自动备份，只动 autoBackupPrefix 前缀的文件。
func (a *App) adminAutoBackupDeleteAll(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	names := a.autoBackupNames()
	removed := 0
	for _, name := range names {
		if err := os.Remove(filepath.Join(a.Cfg.BackupDir, name)); err == nil {
			removed++
		}
	}
	log.Printf("已清空自动备份：%d 份", removed)
	http.Redirect(w, r, "/admin/backup?msg="+urlq(fmt.Sprintf("已删除 %d 份自动备份", removed)), http.StatusSeeOther)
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
	var totalSize int64
	backupList := a.autoBackupFiles()
	for _, f := range backupList {
		totalSize += f.Size
		rows.WriteString(`<tr><td class="breakall">` + esc(f.Name) + `</td><td>` + humanSize(f.Size) + `</td><td class="meta">` + esc(f.At.Format("2006-01-02 15:04")) + `</td><td class="ops"><a class="mini" href="/admin/backup/auto/download?name=` + url.QueryEscape(f.Name) + `">下载</a>` +
			`<form method="post" action="/admin/backup/auto/delete" class="inline-form" onsubmit="return confirm('删除这份备份？删除后无法恢复。')"><input type="hidden" name="name" value="` + esc(f.Name) + `"><button class="mini danger" type="submit">删除</button></form></td></tr>`)
	}
	files := `<p class="meta">暂无自动备份文件。可在关闭定时任务时使用“立即备份一次”。</p>`
	if rows.Len() > 0 {
		files = `<p class="meta">当前共 <b>` + strconv.Itoa(len(backupList)) + `</b> 份，占用 <b>` + humanSize(totalSize) + `</b>。删除只删服务器 <b>` + esc(a.Cfg.BackupDir) + `</b> 下的文件，不影响站点数据。</p>` +
			`<div class="adm-table"><table class="tbl"><thead><tr><th>备份文件</th><th>大小</th><th>时间</th><th>操作</th></tr></thead><tbody>` + rows.String() + `</tbody></table></div>` +
			`<form method="post" action="/admin/backup/auto/delete-all" onsubmit="return confirm('清空全部自动备份？删除后无法恢复。')"><button class="mini danger" type="submit">清空全部自动备份</button></form>`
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
