package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	maxRestoreUpload  = int64(512 << 20)
	maxRestoreExtract = int64(2 << 30)
)

type pendingRestore struct {
	Source        string `json:"source"`
	Archive       string `json:"archive"`
	Dir           string `json:"dir"`
	CreatedAt     string `json:"created_at"`
	HasUploads    bool   `json:"has_uploads"`
	HasConfig     bool   `json:"has_config"`
	RestoreConfig bool   `json:"restore_config"`
	Confirmed     bool   `json:"confirmed"`
	InProgress    bool   `json:"in_progress,omitempty"`
}

type restoreResult struct {
	Status         string `json:"status"`
	At             string `json:"at"`
	Source         string `json:"source"`
	Message        string `json:"message"`
	ConfigRestored bool   `json:"config_restored,omitempty"`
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
	return writeBytesAtomic(path, data, mode)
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
	case "backup.json", "data/blog.db", "static/style.css", "static/themes.css", "static/backgrounds.css", "static/skins.css", "static/kb.css", "config/README.txt", "static", "static/uploads", "config":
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
		http.Redirect(w, r, "/admin/backup?msg="+urlq("已有恢复包，请先确认或取消"), http.StatusSeeOther)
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
	log.Printf("管理员 %s 上传恢复包 %s，等待确认", u.Username, p.Source)
	http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复包校验通过，请确认后执行恢复"), http.StatusSeeOther)
}

func (a *App) adminRestoreApply(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(a, w, r); !ok {
		return
	}
	p, err := readPendingRestore(a.Cfg)
	if err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("没有待执行的恢复任务"), http.StatusSeeOther)
		return
	}
	wantConfig := r.FormValue("restore_config") == "1"
	if wantConfig && !p.HasConfig {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复失败：备份包内没有可恢复的服务器配置"), http.StatusSeeOther)
		return
	}
	// 仅在明确确认后生成恢复前快照并安排执行，上传后意外重启不能覆盖当前数据。
	if err := a.runAutoBackup("恢复前"); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("恢复前自动备份失败："+err.Error()), http.StatusSeeOther)
		return
	}
	p.Confirmed = true
	p.RestoreConfig = wantConfig
	if err := writeJSONAtomic(restorePendingPath(a.Cfg), p, 0o600); err != nil {
		http.Redirect(w, r, "/admin/backup?msg="+urlq("保存恢复选项失败："+err.Error()), http.StatusSeeOther)
		return
	}
	configNote := ""
	if wantConfig {
		configNote = "服务器配置也会一并恢复，配置应用后会再重启一次以加载新的 .env。"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>正在恢复数据</title><style>body{margin:0;background:#0f141b;color:#dbe5f1;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;display:flex;align-items:center;justify-content:center;min-height:100vh}.box{max-width:560px;padding:32px;border:1px solid #2c3a4d;border-radius:12px;background:#151d27;line-height:1.9}h1{font-size:22px;margin:0 0 16px}p{color:#9fb0c5;margin:8px 0}a{color:#8bc4ff}</style></head><body><div class="box"><h1>恢复已开始</h1><p>服务将在约 2 秒后重启，并在启动前恢复数据库、上传文件和主题样式。`+configNote+`</p><p>恢复完成后本页不会自动刷新，请稍后打开 <a href="/admin/backup">备份与迁移</a> 查看结果。</p><p>如果服务没有自动启动，请手动重启 myblog 服务。</p></div></body></html>`)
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

type restoreConfigItem struct {
	Archive string
	Target  string
	Kind    string
	Mode    os.FileMode
}

type savedConfigFile struct {
	Path    string
	Data    []byte
	Mode    os.FileMode
	Existed bool
}

type restoreConfigSnapshot struct {
	Saved          []savedConfigFile
	NginxChanged   bool
	ServiceChanged bool
}

func applyRestoreConfig(cfg Config, p pendingRestore) (*restoreConfigSnapshot, error) {
	items := []restoreConfigItem{
		{Archive: "config/myblog.env", Target: cfg.EnvFile, Kind: "env", Mode: 0o600},
		{Archive: "config/port.conf", Target: cfg.PortFile, Kind: "port", Mode: 0o644},
		{Archive: "config/public_port.conf", Target: cfg.PublicPortFile, Kind: "port", Mode: 0o644},
		{Archive: "config/nginx.conf", Target: cfg.NginxConf, Kind: "nginx", Mode: 0o644},
		{Archive: "config/myblog.service", Target: filepath.Join("/etc/systemd/system", cfg.ServiceName+".service"), Kind: "service", Mode: 0o644},
		{Archive: "config/tls-cert.pem", Target: cfg.TLSCert, Kind: "tls-cert", Mode: 0o644},
		{Archive: "config/tls-key.pem", Target: cfg.TLSKey, Kind: "tls-key", Mode: 0o600},
	}
	type pendingConfig struct {
		item restoreConfigItem
		data []byte
	}
	var pendingFiles []pendingConfig
	var certPEM, keyPEM []byte
	for _, item := range items {
		src := filepath.Join(p.Dir, filepath.FromSlash(item.Archive))
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		if item.Target == "" {
			return nil, fmt.Errorf("当前配置没有 %s 的目标路径", item.Archive)
		}
		if fi, err := os.Lstat(item.Target); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s 是符号链接，无法安全自动覆盖，请人工恢复", item.Target)
			}
			if !fi.Mode().IsRegular() {
				return nil, fmt.Errorf("%s 不是普通文件，无法自动覆盖", item.Target)
			}
		}
		if err := validateRestoredConfig(item.Kind, data, cfg); err != nil {
			return nil, fmt.Errorf("%s 校验失败：%w", item.Archive, err)
		}
		if item.Kind == "tls-cert" {
			certPEM = data
		}
		if item.Kind == "tls-key" {
			keyPEM = data
		}
		pendingFiles = append(pendingFiles, pendingConfig{item: item, data: data})
	}
	if len(pendingFiles) == 0 {
		return nil, errors.New("备份包内没有可自动恢复的配置")
	}
	if certPEM != nil && keyPEM != nil {
		if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
			return nil, fmt.Errorf("TLS 证书和私钥不匹配：%w", err)
		}
	}

	snapshot := &restoreConfigSnapshot{}
	for _, f := range pendingFiles {
		old, err := os.ReadFile(f.item.Target)
		if err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("读取原配置失败：%w", err)
		}
		fi, statErr := os.Lstat(f.item.Target)
		if statErr != nil && !os.IsNotExist(statErr) {
			return nil, statErr
		}
		if (err == nil) != (statErr == nil) {
			return nil, fmt.Errorf("备份期间配置文件发生变化：%s", f.item.Target)
		}
		existed := err == nil && statErr == nil
		mode := f.item.Mode
		if existed {
			mode = fi.Mode().Perm()
			if mode == 0 {
				mode = f.item.Mode
			}
		}
		snapshot.Saved = append(snapshot.Saved, savedConfigFile{Path: f.item.Target, Data: old, Mode: mode, Existed: existed})
	}
	fail := func(cause error) (*restoreConfigSnapshot, error) {
		if err := snapshot.Rollback(); err != nil {
			return nil, fmt.Errorf("%w：%v：%v", errRestoreRollback, cause, err)
		}
		return nil, cause
	}
	for i, f := range pendingFiles {
		if err := writeBytesAtomic(f.item.Target, f.data, f.item.Mode); err != nil {
			snapshot.Saved = snapshot.Saved[:i]
			return fail(fmt.Errorf("写入 %s 失败：%w", f.item.Target, err))
		}
		switch f.item.Kind {
		case "nginx":
			snapshot.NginxChanged = true
		case "service":
			snapshot.ServiceChanged = true
		}
	}

	if runtime.GOOS == "linux" {
		if snapshot.ServiceChanged {
			if err := systemCommandRunner("systemctl", "daemon-reload"); err != nil {
				return fail(fmt.Errorf("systemd 重新加载失败：%w", err))
			}
		}
		if snapshot.NginxChanged {
			if err := systemCommandRunner("nginx", "-t"); err != nil {
				return fail(fmt.Errorf("Nginx 配置检查失败：%w", err))
			}
			if err := systemCommandRunner("nginx", "-s", "reload"); err != nil {
				return fail(fmt.Errorf("Nginx 重载失败：%w", err))
			}
		}
	}
	return snapshot, nil
}

func (s *restoreConfigSnapshot) Rollback() error {
	if s == nil {
		return nil
	}
	var errs []error
	for _, f := range s.Saved {
		if f.Existed {
			if err := writeBytesAtomic(f.Path, f.Data, f.Mode); err != nil {
				errs = append(errs, fmt.Errorf("回滚配置 %s 失败：%w", f.Path, err))
			}
		} else if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	if runtime.GOOS != "linux" || len(errs) > 0 {
		return errors.Join(errs...)
	}
	if s.ServiceChanged {
		if err := systemCommandRunner("systemctl", "daemon-reload"); err != nil {
			errs = append(errs, fmt.Errorf("回滚 systemd 配置失败：%w", err))
		}
	}
	if s.NginxChanged {
		if err := systemCommandRunner("nginx", "-t"); err != nil {
			errs = append(errs, fmt.Errorf("回滚后 Nginx 检查失败：%w", err))
		} else if err := systemCommandRunner("nginx", "-s", "reload"); err != nil {
			errs = append(errs, fmt.Errorf("回滚后 Nginx 重载失败：%w", err))
		}
	}
	return errors.Join(errs...)
}

func validateRestoredConfig(kind string, data []byte, cfg Config) error {
	if len(data) == 0 {
		return errors.New("文件为空")
	}
	switch kind {
	case "env":
		values := parseEnvConfig(data)
		if len(values) == 0 {
			return errors.New("不是有效的 .env 文件")
		}
		checks := map[string]string{
			"MYBLOG_BASE_DIR":     cfg.BaseDir,
			"MYBLOG_ENV_FILE":     cfg.EnvFile,
			"MYBLOG_NGINX_CONF":   cfg.NginxConf,
			"MYBLOG_SERVICE_NAME": cfg.ServiceName,
		}
		for key, current := range checks {
			if current == "" {
				continue
			}
			if v := strings.TrimSpace(values[key]); v != "" && filepath.Clean(v) != filepath.Clean(current) {
				return fmt.Errorf("%s=%s 与当前服务器 %s 不一致，禁止自动覆盖", key, v, current)
			}
		}
	case "port":
		v := strings.TrimSpace(string(data))
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("端口不是 1-65535 的整数")
		}
	case "nginx":
		text := string(data)
		if !strings.Contains(text, "server") || !strings.Contains(text, "listen") {
			return errors.New("缺少 server/listen 配置")
		}
	case "service":
		text := string(data)
		if !strings.Contains(text, "[Service]") || !strings.Contains(text, "ExecStart=") {
			return errors.New("缺少 [Service] 或 ExecStart")
		}
		if !strings.Contains(text, "Restart=always") {
			return errors.New("systemd 单元不是 Restart=always，无法保证恢复后自动重启")
		}
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "ExecStart=") {
				fields := strings.Fields(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "ExecStart=")))
				if len(fields) == 0 || !filepath.IsAbs(fields[0]) {
					return errors.New("ExecStart 缺少绝对路径")
				}
				if runtime.GOOS == "linux" {
					if fi, err := os.Stat(fields[0]); err != nil || fi.IsDir() {
						return fmt.Errorf("ExecStart 指向的程序不存在：%s", fields[0])
					}
				}
			}
		}
	case "tls-cert":
		if !strings.Contains(string(data), "BEGIN CERTIFICATE") {
			return errors.New("不是 PEM 证书")
		}
	case "tls-key":
		if !strings.Contains(string(data), "PRIVATE KEY") {
			return errors.New("不是 PEM 私钥")
		}
	}
	return nil
}

func parseEnvConfig(data []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out
}

func writeBytesAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".restore-" + time.Now().Format("20060102-150405.000000000")
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	_ = os.Chmod(tmp, mode)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

var systemCommandRunner = runSystemCommand

func runSystemCommand(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(truncate(msg, 220))
	}
	return nil
}

func systemdRestartEnabled(cfg Config) bool {
	if cfg.ServiceName == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join("/etc/systemd/system", cfg.ServiceName+".service"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "Restart=always" {
			return true
		}
	}
	return false
}

var errRestoreRollback = errors.New("恢复回滚未完成，请检查备份文件")

// 每一步先在同一目录保留原件，再安装新文件。previous 为空表示原来不存在。
type restoreChange struct {
	target, previous string
	directory        bool
}

type restoreChanges struct {
	stamp string
	items []restoreChange
}

func (s *restoreChanges) saveOld(target string, directory bool) error {
	item := restoreChange{target: target, directory: directory}
	fi, err := os.Lstat(target)
	if err == nil {
		if (directory && !fi.IsDir()) || (!directory && !fi.Mode().IsRegular()) {
			return fmt.Errorf("恢复目标类型不匹配：%s", target)
		}
		item.previous = target + ".before-restore-" + s.stamp
		if err := os.Rename(target, item.previous); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	s.items = append(s.items, item)
	return nil
}

func (s *restoreChanges) rollback(stagedUploads string) error {
	var errs []error
	for i := len(s.items) - 1; i >= 0; i-- {
		item := s.items[i]
		// 新上传目录先放回暂存区，所有回滚步骤成功后才一起清理。
		var err error
		if item.directory {
			err = os.Rename(item.target, stagedUploads)
		} else {
			err = os.Remove(item.target)
		}
		if err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
			continue
		}
		if item.previous != "" {
			if err := os.Rename(item.previous, item.target); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (s *restoreChanges) commit() {
	for _, item := range s.items {
		if item.previous != "" {
			if err := os.RemoveAll(item.previous); err != nil {
				log.Printf("清理恢复前副本失败：%v", err)
			}
		}
	}
}

func applyPendingRestore(cfg Config) (bool, error) {
	p, err := readPendingRestore(cfg)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	// 上一次进程中断或回滚失败时，保留所有原件，不自动重复覆盖。
	if p.InProgress {
		return false, errRestoreRollback
	}
	if !p.Confirmed {
		return false, nil
	}
	stagedDB := filepath.Join(p.Dir, "data", "blog.db")
	if fi, err := os.Stat(stagedDB); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return false, finishRestoreFailure(cfg, p, "暂存数据库不存在")
	}
	if err := validateRestoreDB(stagedDB); err != nil {
		return false, finishRestoreFailure(cfg, p, err.Error())
	}

	p.InProgress = true
	if err := writeJSONAtomic(restorePendingPath(cfg), p, 0o600); err != nil {
		return false, fmt.Errorf("无法记录恢复进度：%w", err)
	}
	var configSnapshot *restoreConfigSnapshot
	if p.RestoreConfig {
		snapshot, err := applyRestoreConfig(cfg, p)
		if errors.Is(err, errRestoreRollback) {
			return false, err
		}
		if err != nil {
			return false, finishRestoreFailure(cfg, p, "恢复服务器配置失败："+err.Error())
		}
		configSnapshot = snapshot
	}
	changes := restoreChanges{stamp: time.Now().Format("20060102-150405.000000000")}
	stagedUploads := filepath.Join(p.Dir, "static", "uploads")
	fail := func(msg string) error {
		rollbackErr := errors.Join(changes.rollback(stagedUploads), configSnapshot.Rollback())
		if rollbackErr != nil {
			// 保留现场供人工恢复，避免启动时继续使用混合状态的数据库。
			return fmt.Errorf("%w：%s：%v", errRestoreRollback, msg, rollbackErr)
		}
		return finishRestoreFailure(cfg, p, msg)
	}

	// 先把同一 SQLite 数据库的所有旧文件一起移开，直到最后一个样式文件成功才清理。
	for _, suffix := range []string{"-wal", "-shm", "-journal", ""} {
		if err := changes.saveOld(cfg.DBPath+suffix, false); err != nil {
			return false, fail("备份原数据库失败：" + err.Error())
		}
	}
	if err := copyFileAtomic(stagedDB, cfg.DBPath, 0o600); err != nil {
		return false, fail("启用恢复数据库失败：" + err.Error())
	}

	if err := os.MkdirAll(stagedUploads, 0o755); err != nil {
		return false, fail("准备上传目录失败：" + err.Error())
	}
	if err := changes.saveOld(cfg.UploadDir, true); err != nil {
		return false, fail("备份原上传目录失败：" + err.Error())
	}
	if err := os.Rename(stagedUploads, cfg.UploadDir); err != nil {
		return false, fail("恢复上传目录失败：" + err.Error())
	}

	for _, name := range []string{"style.css", "themes.css", "backgrounds.css", "skins.css", "kb.css"} {
		src := filepath.Join(p.Dir, "static", name)
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return false, fail("读取 " + name + " 失败：" + err.Error())
		}
		dst := filepath.Join(cfg.BaseDir, "static", name)
		if err := changes.saveOld(dst, false); err != nil {
			return false, fail("备份原 " + name + " 失败：" + err.Error())
		}
		if err := copyFileAtomic(src, dst, 0o644); err != nil {
			return false, fail("恢复 " + name + " 失败：" + err.Error())
		}
	}

	if err := os.Remove(restorePendingPath(cfg)); err != nil {
		return false, fail("清理恢复任务失败：" + err.Error())
	}
	changes.commit()
	_ = os.RemoveAll(p.Dir)
	_ = os.Remove(p.Archive)
	msg := "恢复完成"
	configRestored := configSnapshot != nil
	if configRestored {
		if runtime.GOOS == "linux" && systemdRestartEnabled(cfg) {
			msg = "恢复完成（含服务器配置），配置已写入，服务将再重启一次"
		} else {
			msg = "恢复完成（含服务器配置），配置已写入；请手动重启服务以加载新配置"
		}
	}
	if err := writeJSONAtomic(restoreResultPath(cfg), restoreResult{
		Status: "success", At: time.Now().Format(autoBackupTimeLayout), Source: p.Source, Message: msg, ConfigRestored: configRestored,
	}, 0o600); err != nil {
		log.Printf("写入恢复结果失败: %v", err)
	}
	log.Printf("已从备份 %s 恢复数据，配置恢复=%v", p.Source, configRestored)
	return configRestored, nil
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
		body.WriteString(`<div class="sec-warn"><b>恢复包已就绪</b><ul><li>文件：` + esc(p.Source) + `</li><li>上传时间：` + esc(p.CreatedAt) + `</li><li>包内服务器配置：` + map[bool]string{true: "有", false: "无"}[p.HasConfig] + `</li><li>重启后先恢复数据库、上传文件和主题样式；未勾选下方选项时，不覆盖当前服务器的 .env、端口和 Nginx 配置。</li><li>恢复后账号密码和站点设置以备份包内数据库为准。</li></ul></div>`)
		confirmText := `return confirm('将恢复数据库、上传文件、主题样式，服务会重启，确认继续？')`
		if p.HasConfig {
			confirmText = `return confirm(document.getElementById('restore-config').checked ? '将同时恢复服务器配置，服务会连续重启两次，配置不兼容可能导致站点不可访问，确认继续？' : '将恢复数据库、上传文件、主题样式，服务会重启，确认继续？')`
		}
		body.WriteString(`<form method="post" action="/admin/backup/restore/apply" class="form" onsubmit="` + confirmText + `">`)
		if p.HasConfig {
			checked := ""
			if p.RestoreConfig {
				checked = " checked"
			}
			body.WriteString(`<label class="chk"><input id="restore-config" type="checkbox" name="restore_config" value="1"` + checked + `>同时恢复服务器配置（.env、端口、Nginx、systemd、TLS）</label>`)
			body.WriteString(`<p class="meta">勾选后才会覆盖当前服务器配置；默认只恢复数据，配置文件仍保留在备份包内供人工核对。自动应用要求 systemd 单元为 <b>Restart=always</b>，Nginx 配置需通过 <b>nginx -t</b>。</p>`)
		}
		body.WriteString(`<div class="formrow"><button class="btn" type="submit">重启并恢复</button><a class="btn ghost" href="/admin/backup">返回</a></div></form>`)
		body.WriteString(`<form method="post" action="/admin/backup/restore/cancel" onsubmit="return confirm('取消本次恢复？暂存的恢复包会被删除。')"><button class="btn ghost" type="submit">取消恢复</button></form>`)
	} else {
		body.WriteString(`<form method="post" action="/admin/backup/restore" enctype="multipart/form-data" class="form">` +
			`<label>整站备份包<input type="file" name="file" accept=".tar.gz,application/gzip" required></label>` +
			`<label>当前管理员密码<input type="password" name="password" autocomplete="current-password" required></label>` +
			`<button class="btn" type="submit">上传并校验恢复包</button></form>`)
	}
	body.WriteString(`<p class="meta">恢复会覆盖数据库、上传文件和主题样式，并在执行前自动备份当前状态。包内数据库中的账号密码、站点设置和自动备份设置也会一并恢复，请确认记得备份包的管理员密码。备份包中的 <b>config/</b> 默认只用于人工核对；只有在上方显式勾选“同时恢复服务器配置”时才会自动覆盖。建议在维护窗口执行。</p>`)
	if hasResult {
		status := "成功"
		if result.Status != "success" {
			status = "失败"
		} else if result.ConfigRestored {
			status = "成功（含配置）"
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
	tables := []string{"posts", "links", "post_perms", "guestbook", "comments", "link_apps", "feedback", "access_log"}
	for _, table := range tables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			_ = tx.Rollback()
			return 0, fmt.Errorf("清理 %s 失败：%w", table, err)
		}
	}
	if _, err := tx.Exec("DELETE FROM sqlite_sequence WHERE name IN ('posts','links','post_perms','guestbook','comments','link_apps','feedback','access_log')"); err != nil {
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
