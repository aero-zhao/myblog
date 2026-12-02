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
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxRestoreUpload  = int64(512 << 20)
	maxRestoreExtract = int64(2 << 30)
)

type pendingRestore struct {
	Source     string `json:"source"`
	Archive    string `json:"archive"`
	Dir        string `json:"dir"`
	CreatedAt  string `json:"created_at"`
	HasUploads bool   `json:"has_uploads"`
	HasConfig  bool   `json:"has_config"`
}

type restoreResult struct {
	Status  string `json:"status"`
	At      string `json:"at"`
	Source  string `json:"source"`
	Message string `json:"message"`
}

type stagedRestoreInfo struct {
	Dir        string
	HasUploads bool
	HasConfig  bool
	FileCount  int
	TotalBytes int64
}

func restoreStateDir(cfg Config) string {
	return filepath.Join(cfg.BaseDir, "data", "restore")
}

func restorePendingPath(cfg Config) string {
	return filepath.Join(restoreStateDir(cfg), "pending.json")
}

func restoreResultPath(cfg Config) string {
	return filepath.Join(cfg.BaseDir, "data", "restore-result.json")
}

func readPendingRestore(cfg Config) (pendingRestore, error) {
	var p pendingRestore
	data, err := os.ReadFile(restorePendingPath(cfg))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, err
	}
	if p.Dir == "" {
		return p, errors.New("恢复任务缺少暂存目录")
	}
	return p, nil
}

func writeJSONAtomic(path string, v any, mode os.FileMode) error {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	_ = os.Chmod(tmp, mode)
	_ = os.Remove(path)
	return os.Rename(tmp, path)
}

func readRestoreResult(cfg Config) (restoreResult, bool) {
	var r restoreResult
	data, err := os.ReadFile(restoreResultPath(cfg))
	if err != nil || json.Unmarshal(data, &r) != nil {
		return r, false
	}
	return r, true
}

func safeRestoreName(name string) bool {
	clean := path.Clean(strings.TrimPrefix(strings.TrimSpace(name), "./"))
	if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.Contains(clean, "\\") {
		return false
	}
	switch clean {
	case "backup.json", "data/blog.db", "static/style.css", "static/themes.css", "config/README.txt", "static", "static/uploads", "config":
		return true
	}
	if strings.HasPrefix(clean, "static/uploads/") {
		return true
	}
	switch clean {
	case "config/myblog.env", "config/port.conf", "config/public_port.conf", "config/nginx.conf", "config/myblog.service", "config/tls-cert.pem", "config/tls-key.pem":
		return true
	}
	return false
}

func extractBackupArchive(archivePath, dest string) (stagedRestoreInfo, error) {
	var info stagedRestoreInfo
	info.Dir = dest
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return info, err
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return info, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return info, errors.New("不是有效的 gzip 备份包")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return info, fmt.Errorf("读取备份包失败：%w", err)
		}
		if !safeRestoreName(h.Name) {
			return info, fmt.Errorf("备份包包含不允许的路径：%s", h.Name)
		}
		name := path.Clean(strings.TrimPrefix(strings.TrimSpace(h.Name), "./"))
		if seen[name] {
			return info, fmt.Errorf("备份包包含重复路径：%s", name)
		}
		seen[name] = true
		if h.Size < 0 {
			return info, fmt.Errorf("备份包条目大小异常：%s", name)
		}
		if h.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(filepath.Join(dest, filepath.FromSlash(name)), 0o700); err != nil {
				return info, err
			}
			continue
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			return info, fmt.Errorf("备份包包含不支持的条目类型：%s", name)
		}
		info.TotalBytes += h.Size
		if info.TotalBytes > maxRestoreExtract {
			return info, errors.New("备份包解压后超过 2 GB 限制")
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return info, err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return info, err
		}
		_, copyErr := io.Copy(out, tr)
		closeErr := out.Close()
		if copyErr != nil {
			return info, copyErr
		}
		if closeErr != nil {
			return info, closeErr
		}
		info.FileCount++
	}

	dbPath := filepath.Join(dest, "data", "blog.db")
	if fi, err := os.Stat(dbPath); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return info, errors.New("备份包缺少有效的 data/blog.db")
	}
	if err := validateRestoreDB(dbPath); err != nil {
		return info, err
	}
	if fi, err := os.Stat(filepath.Join(dest, "static", "uploads")); err == nil && fi.IsDir() {
		info.HasUploads = true
	}
	for _, name := range []string{"config/myblog.env", "config/port.conf", "config/public_port.conf", "config/nginx.conf", "config/myblog.service", "config/tls-cert.pem", "config/tls-key.pem"} {
		if fi, err := os.Stat(filepath.Join(dest, filepath.FromSlash(name))); err == nil && fi.Mode().IsRegular() {
			info.HasConfig = true
		}
	}
	return info, nil
}

func validateRestoreDB(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("打开备份数据库失败：%w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		return fmt.Errorf("备份数据库校验失败：%w", err)
	}
	if check != "ok" {
		return fmt.Errorf("备份数据库完整性检查失败：%s", check)
	}
	var tables int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('posts','settings','users')").Scan(&tables); err != nil {
		return fmt.Errorf("备份数据库缺少基础表：%w", err)
	}
	if tables != 3 {
		return errors.New("备份数据库缺少 posts/settings/users 基础表")
	}
	return nil
}

func (a *App) adminRestoreUpload(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRestoreUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复包上传失败：文件过大或格式不正确"), http.StatusSeeOther)
		return
	}
	if !checkPW(u.Password, r.FormValue("password")) {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复失败：管理员密码不正确"), http.StatusSeeOther)
		return
	}
	if _, err := readPendingRestore(a.Cfg); err == nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("已有待执行的恢复任务，请先重启或取消"), http.StatusSeeOther)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("请选择备份包"), http.StatusSeeOther)
		return
	}
	defer file.Close()
	if header.Size <= 0 || header.Size > maxRestoreUpload {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("备份包大小不正确，最大 512 MB"), http.StatusSeeOther)
		return
	}
	if !strings.HasSuffix(strings.ToLower(header.Filename), autoBackupSuffix) {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("只支持 .tar.gz 整站备份包"), http.StatusSeeOther)
		return
	}
	state := restoreStateDir(a.Cfg)
	if err := os.MkdirAll(state, 0o700); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("创建恢复目录失败："+err.Error()), http.StatusSeeOther)
		return
	}
	stamp := time.Now().Format("20060102-150405.000000000")
	archivePath := filepath.Join(state, "upload-"+stamp+autoBackupSuffix)
	out, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("保存恢复包失败："+err.Error()), http.StatusSeeOther)
		return
	}
	_, copyErr := io.Copy(out, file)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(archivePath)
		http.Redirect(w, r, "/admin/backup?msg="+urlq("保存恢复包失败"), http.StatusSeeOther)
		return
	}
	staging := filepath.Join(state, "staging-"+stamp)
	info, err := extractBackupArchive(archivePath, staging)
	if err != nil {
		_ = os.RemoveAll(staging)
		_ = os.Remove(archivePath)
		http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复包校验失败："+err.Error()), http.StatusSeeOther)
		return
	}
	// 恢复前先留下当前状态的自动备份，必要时可以反悔。
	if err := a.runAutoBackup("恢复前"); err != nil {
		_ = os.RemoveAll(staging)
		_ = os.Remove(archivePath)
		http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复前自动备份失败："+err.Error()), http.StatusSeeOther)
		return
	}
	p := pendingRestore{
		Source:     filepath.Base(header.Filename),
		Archive:    archivePath,
		Dir:        staging,
		CreatedAt:  time.Now().Format(autoBackupTimeLayout),
		HasUploads: info.HasUploads,
		HasConfig:  info.HasConfig,
	}
	if err := writeJSONAtomic(restorePendingPath(a.Cfg), p, 0o600); err != nil {
		_ = os.RemoveAll(staging)
		_ = os.Remove(archivePath)
		http.Redirect(w, r, "/admin/backup?msg="+urlq("保存恢复任务失败："+err.Error()), http.StatusSeeOther)
		return
	}
	log.Printf("管理员 %s 上传恢复包 %s，等待重启执行", u.Username, p.Source)
	http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复包校验通过，重启服务后自动执行"), http.StatusSeeOther)
}

func (a *App) adminRestoreApply(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	if _, err := readPendingRestore(a.Cfg); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("没有待执行的恢复任务"), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>正在恢复数据</title><style>body{margin:0;background:#0f141b;color:#dbe5f1;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh}.box{max-width:560px;padding:32px;border:1px solid #2c3a4d;border-radius:12px;background:#151d27;line-height:1.9}h1{font-size:22px;margin:0 0 16px}p{color:#9fb0c5;margin:8px 0}a{color:#8bc4ff}</style></head><body><div class="box"><h1>恢复已开始</h1><p>服务将在约 2 秒后重启，并在启动前恢复数据库、上传文件和主题样式。</p><p>恢复完成后本页不会自动刷新，请稍后打开 <a href="/admin/backup">备份与迁移</a> 查看结果。</p><p>如果服务没有自动启动，请手动重启 myblog 服务。</p></div></body></html>`)
	go func() {
		time.Sleep(2 * time.Second)
		p, _ := os.FindProcess(os.Getpid())
		_ = p.Signal(os.Interrupt)
	}()
}

func (a *App) adminRestoreCancel(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	p, err := readPendingRestore(a.Cfg)
	if err == nil {
		_ = os.RemoveAll(p.Dir)
		_ = os.Remove(p.Archive)
	}
	_ = os.Remove(restorePendingPath(a.Cfg))
	http.Redirect(w, r, "/admin/backup?msg="+urlq("已取消待执行的恢复任务"), http.StatusSeeOther)
}

func applyPendingRestore(cfg Config) error {
	p, err := readPendingRestore(cfg)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	stagedDB := filepath.Join(p.Dir, "data", "blog.db")
	if fi, err := os.Stat(stagedDB); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return finishRestoreFailure(cfg, p, "暂存数据库不存在")
	}
	if err := validateRestoreDB(stagedDB); err != nil {
		return finishRestoreFailure(cfg, p, err.Error())
	}

	stamp := time.Now().Format("20060102-150405.000000000")
	newDB := cfg.DBPath + ".restore-" + stamp
	if err := copyFile(stagedDB, newDB, 0o600); err != nil {
		return finishRestoreFailure(cfg, p, "复制数据库失败："+err.Error())
	}
	oldDB := cfg.DBPath + ".before-restore-" + stamp
	oldUploads := cfg.UploadDir + ".before-restore-" + stamp
	dbMoved := false
	uploadsMoved := false
	if _, err := os.Stat(cfg.DBPath); err == nil {
		if err := os.Rename(cfg.DBPath, oldDB); err != nil {
			_ = os.Remove(newDB)
			return finishRestoreFailure(cfg, p, "替换数据库失败："+err.Error())
		}
		dbMoved = true
		for _, suffix := range []string{"-wal", "-shm"} {
			if _, err := os.Stat(cfg.DBPath + suffix); err == nil {
				_ = os.Rename(cfg.DBPath+suffix, oldDB+suffix)
			}
		}
	}
	if err := os.Rename(newDB, cfg.DBPath); err != nil {
		if dbMoved {
			_ = os.Rename(oldDB, cfg.DBPath)
		}
		_ = os.Remove(newDB)
		return finishRestoreFailure(cfg, p, "启用恢复数据库失败："+err.Error())
	}

	stagedUploads := filepath.Join(p.Dir, "static", "uploads")
	if _, err := os.Stat(stagedUploads); err == nil {
		if _, err := os.Stat(cfg.UploadDir); err == nil {
			if err := os.Rename(cfg.UploadDir, oldUploads); err != nil {
				return finishRestoreFailure(cfg, p, "备份原上传目录失败："+err.Error())
			}
			uploadsMoved = true
		}
		if err := os.Rename(stagedUploads, cfg.UploadDir); err != nil {
			if uploadsMoved {
				_ = os.Rename(oldUploads, cfg.UploadDir)
			}
			return finishRestoreFailure(cfg, p, "恢复上传目录失败："+err.Error())
		}
	} else {
		if _, err := os.Stat(cfg.UploadDir); err == nil {
			if err := os.Rename(cfg.UploadDir, oldUploads); err != nil {
				return finishRestoreFailure(cfg, p, "备份原上传目录失败："+err.Error())
			}
			uploadsMoved = true
		}
		if err := os.MkdirAll(cfg.UploadDir, 0o755); err != nil {
			return finishRestoreFailure(cfg, p, "创建上传目录失败："+err.Error())
		}
	}

	for _, name := range []string{"style.css", "themes.css"} {
		src := filepath.Join(p.Dir, "static", name)
		if _, err := os.Stat(src); err == nil {
			dst := filepath.Join(cfg.BaseDir, "static", name)
			if err := copyFileAtomic(src, dst, 0o644); err != nil {
				return finishRestoreFailure(cfg, p, "恢复 "+name+" 失败："+err.Error())
			}
		}
	}

	if dbMoved {
		_ = os.Remove(oldDB)
		_ = os.Remove(oldDB + "-wal")
		_ = os.Remove(oldDB + "-shm")
	}
	if uploadsMoved {
		_ = os.RemoveAll(oldUploads)
	}
	_ = os.Remove(restorePendingPath(cfg))
	_ = os.RemoveAll(p.Dir)
	_ = os.Remove(p.Archive)
	if err := writeJSONAtomic(restoreResultPath(cfg), restoreResult{
		Status: "success", At: time.Now().Format(autoBackupTimeLayout), Source: p.Source, Message: "恢复完成",
	}, 0o600); err != nil {
		log.Printf("写入恢复结果失败: %v", err)
	}
	log.Printf("已从备份 %s 恢复数据", p.Source)
	return nil
}

func finishRestoreFailure(cfg Config, p pendingRestore, msg string) error {
	_ = writeJSONAtomic(restoreResultPath(cfg), restoreResult{
		Status: "failed", At: time.Now().Format(autoBackupTimeLayout), Source: p.Source, Message: msg,
	}, 0o600)
	_ = os.Remove(restorePendingPath(cfg))
	_ = os.RemoveAll(p.Dir)
	_ = os.Remove(p.Archive)
	return errors.New(msg)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	return os.Chmod(dst, mode)
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".restore-" + time.Now().Format("20060102-150405.000000000")
	if err := copyFile(src, tmp, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (a *App) adminRestoreHTML() string {
	p, hasPending := pendingRestore{}, false
	if x, err := readPendingRestore(a.Cfg); err == nil {
		p, hasPending = x, true
	}
	result, hasResult := readRestoreResult(a.Cfg)
	var body strings.Builder
	body.WriteString(`<section class="panel"><h2>数据恢复 <span class="adm-hint">从整站备份包恢复</span></h2>`)
	if hasPending {
		body.WriteString(`<div class="sec-warn"><b>恢复包已就绪</b><ul><li>文件：` + esc(p.Source) + `</li><li>上传时间：` + esc(p.CreatedAt) + `</li><li>重启后先恢复数据库、上传文件和主题样式；当前服务器的 .env、端口和 Nginx 配置不会被自动覆盖。</li><li>恢复后账号密码和站点设置以备份包内数据库为准。</li></ul></div>`)
		body.WriteString(`<div class="formrow"><form method="post" action="/admin/backup/restore/apply" onsubmit="return confirm('立即重启服务并恢复数据？恢复期间站点会短暂中断。')"><button class="btn" type="submit">重启并恢复</button></form>`)
		body.WriteString(`<form method="post" action="/admin/backup/restore/cancel" onsubmit="return confirm('取消本次恢复？暂存的恢复包会被删除。')"><button class="btn ghost" type="submit">取消恢复</button></form></div>`)
	} else {
		body.WriteString(`<form method="post" action="/admin/backup/restore" enctype="multipart/form-data" class="form">` +
			`<label>整站备份包<input type="file" name="file" accept=".tar.gz,application/gzip" required></label>` +
			`<label>当前管理员密码<input type="password" name="password" autocomplete="current-password" required></label>` +
			`<button class="btn" type="submit">上传并校验恢复包</button></form>`)
	}
	body.WriteString(`<p class="meta">恢复会覆盖数据库、上传文件和主题样式，并在执行前自动备份当前状态。包内数据库中的账号密码、站点设置和自动备份设置也会一并恢复，请确认记得备份包的管理员密码。备份包中的 <b>config/</b> 配置用于迁移时人工核对，不会自动覆盖服务器配置。建议在维护窗口执行。</p>`)
	if hasResult {
		status := "成功"
		if result.Status != "success" {
			status = "失败"
		}
		body.WriteString(`<p class="meta">上次恢复：<b>` + status + `</b> ｜ ` + esc(result.At) + ` ｜ ` + esc(result.Source) + ` ｜ ` + esc(result.Message) + `</p>`)
	}
	body.WriteString(`</section>`)
	return body.String()
}

func (a *App) adminDataInit(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(r.FormValue("confirm")) != "初始化" {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("初始化失败：请输入确认文字“初始化”"), http.StatusSeeOther)
		return
	}
	if !checkPW(u.Password, r.FormValue("password")) {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("初始化失败：管理员密码不正确"), http.StatusSeeOther)
		return
	}
	if _, err := readPendingRestore(a.Cfg); err == nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("存在待执行的恢复任务，不能初始化数据"), http.StatusSeeOther)
		return
	}
	if err := a.runAutoBackup("初始化前"); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("初始化前自动备份失败："+err.Error()), http.StatusSeeOther)
		return
	}
	purgeUploads := r.FormValue("purge_uploads") == "1"
	n, err := a.initializeContentData(purgeUploads)
	if err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("初始化失败："+err.Error()), http.StatusSeeOther)
		return
	}
	log.Printf("管理员 %s 初始化内容数据，清理 %d 篇文章，purge_uploads=%v", u.Username, n, purgeUploads)
	http.Redirect(w, r, "/admin/backup?msg="+urlq(fmt.Sprintf("已初始化内容数据，清理 %d 篇文章；初始化前备份已生成", n)), http.StatusSeeOther)
}

func (a *App) initializeContentData(purgeUploads bool) (int64, error) {
	if purgeUploads {
		if err := clearDir(a.Cfg.UploadDir); err != nil {
			return 0, fmt.Errorf("清理上传文件失败：%w", err)
		}
	}
	var posts int64
	tx, err := a.DB.Begin()
	if err != nil {
		return 0, err
	}
	if err := tx.QueryRow("SELECT COUNT(*) FROM posts").Scan(&posts); err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	tables := []string{"posts", "links", "post_perms", "guestbook", "link_apps", "feedback", "access_log"}
	for _, table := range tables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			_ = tx.Rollback()
			return 0, fmt.Errorf("清理 %s 失败：%w", table, err)
		}
	}
	if _, err := tx.Exec("DELETE FROM sqlite_sequence WHERE name IN ('posts','links','post_perms','guestbook','link_apps','feedback','access_log')"); err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	invalidateSiteSummary(a.DB)
	a.invalidateVisitMapCache()
	return posts, nil
}

func clearDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) adminDataInitHTML() string {
	return `<section class="panel form"><h2>初始化数据 <span class="adm-hint">保留账号与站点设置</span></h2>` +
		`<p class="meta">清空文章（含回收站）、文章下载链接、留言、友链申请、反馈、访问日志；保留管理员/用户、用户组、站点设置、分类、友情链接和 IP 规则。</p>` +
		`<form method="post" action="/admin/backup/init" onsubmit="return confirm('确定初始化内容数据？执行前会自动备份当前状态。')"><label class="chk"><input type="checkbox" name="purge_uploads" value="1">同时清空上传文件</label>` +
		`<div class="formrow"><label>确认文字<input name="confirm" placeholder="输入“初始化”" required></label><label>当前管理员密码<input type="password" name="password" autocomplete="current-password" required></label></div>` +
		`<p class="meta">初始化前会自动生成一份当前状态备份；如果误操作，可从自动备份中恢复。上传文件默认保留，避免误删文章图片。</p>` +
		`<button class="btn danger" type="submit">初始化内容数据</button></form></section>`
}
