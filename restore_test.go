package main

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupArchiveIncludesConfigAndManifest(t *testing.T) {
	base := t.TempDir()
	cfg := Config{
		BaseDir:   base,
		DBPath:    filepath.Join(base, "data", "blog.db"),
		UploadDir: filepath.Join(base, "static", "uploads"),
		BackupDir: filepath.Join(base, "backup"),
		EnvFile:   filepath.Join(base, ".env"),
		PortFile:  filepath.Join(base, "data", "port.conf"),
		NginxConf: filepath.Join(base, "nginx.conf"),
	}
	for _, dir := range []string{filepath.Dir(cfg.DBPath), cfg.UploadDir, cfg.BackupDir, filepath.Join(base, "static")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := openDB(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		cfg.EnvFile:   "MYBLOG_DOMAIN=example.com\n",
		cfg.PortFile:  "8080\n",
		cfg.NginxConf: "server { listen 80; }\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cfg.UploadDir, "hello.txt"), []byte("upload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "static", "style.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{Cfg: cfg, DB: db}
	if err := app.runAutoBackup("测试配置"); err != nil {
		t.Fatal(err)
	}
	files := app.autoBackupFiles()
	if len(files) != 1 {
		t.Fatalf("backup files = %d", len(files))
	}
	f, err := os.Open(filepath.Join(cfg.BackupDir, files[0].Name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	contents := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		contents[h.Name] = data
	}
	for _, name := range []string{"backup.json", "config/myblog.env", "config/port.conf", "config/nginx.conf", "config/README.txt"} {
		if len(contents[name]) == 0 {
			t.Fatalf("archive missing %s", name)
		}
	}
	var manifest backupManifest
	if err := json.Unmarshal(contents["backup.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != backupFormat || !manifest.IncludesConfig || len(manifest.ConfigFiles) < 3 {
		t.Fatalf("manifest = %+v", manifest)
	}
	if !strings.Contains(string(contents["config/myblog.env"]), "MYBLOG_DOMAIN") {
		t.Fatal("env config not archived")
	}
}

func TestRestoreArchiveApply(t *testing.T) {
	source := t.TempDir()
	sourceCfg := Config{
		BaseDir:   source,
		DBPath:    filepath.Join(source, "data", "blog.db"),
		UploadDir: filepath.Join(source, "static", "uploads"),
		BackupDir: filepath.Join(source, "backup"),
	}
	for _, dir := range []string{filepath.Dir(sourceCfg.DBPath), sourceCfg.UploadDir, sourceCfg.BackupDir, filepath.Join(source, "static")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sourceDB, err := openDB(sourceCfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := initDB(sourceDB); err != nil {
		t.Fatal(err)
	}
	if _, err := sourceDB.Exec("UPDATE posts SET title='恢复后的文章' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceCfg.UploadDir, "restored.txt"), []byte("restored-upload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "static", "style.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	sourceApp := &App{Cfg: sourceCfg, DB: sourceDB}
	if err := sourceApp.runAutoBackup("恢复测试"); err != nil {
		t.Fatal(err)
	}
	sourceFiles := sourceApp.autoBackupFiles()
	archivePath := filepath.Join(sourceCfg.BackupDir, sourceFiles[0].Name)
	sourceDB.Close()
	defer os.Remove(archivePath)

	target := t.TempDir()
	targetCfg := Config{
		BaseDir:   target,
		DBPath:    filepath.Join(target, "data", "blog.db"),
		UploadDir: filepath.Join(target, "static", "uploads"),
		BackupDir: filepath.Join(target, "backup"),
	}
	for _, dir := range []string{filepath.Dir(targetCfg.DBPath), targetCfg.UploadDir, targetCfg.BackupDir, filepath.Join(target, "static")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	targetDB, err := openDB(targetCfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := initDB(targetDB); err != nil {
		t.Fatal(err)
	}
	if _, err := targetDB.Exec("UPDATE posts SET title='旧文章' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetCfg.UploadDir, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "static", "style.css"), []byte("body{color:blue}"), 0o644); err != nil {
		t.Fatal(err)
	}
	targetDB.Close()

	staging := filepath.Join(restoreStateDir(targetCfg), "staging-test")
	info, err := extractBackupArchive(archivePath, staging)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasUploads {
		t.Fatal("restore archive should include uploads")
	}
	if err := writeJSONAtomic(restorePendingPath(targetCfg), pendingRestore{
		Source: "test-backup.tar.gz", Dir: staging, CreatedAt: time.Now().Format(autoBackupTimeLayout), Confirmed: true,
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := applyPendingRestore(targetCfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(restorePendingPath(targetCfg)); !os.IsNotExist(err) {
		t.Fatal("pending marker should be removed")
	}
	db, err := openDB(targetCfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var title string
	if err := db.QueryRow("SELECT title FROM posts WHERE id=1").Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "恢复后的文章" {
		t.Fatalf("restored title = %q", title)
	}
	if _, err := os.Stat(filepath.Join(targetCfg.UploadDir, "restored.txt")); err != nil {
		t.Fatal("restored upload missing")
	}
	if _, err := os.Stat(filepath.Join(targetCfg.UploadDir, "old.txt")); !os.IsNotExist(err) {
		t.Fatal("old upload should be replaced")
	}
	css, err := os.ReadFile(filepath.Join(target, "static", "style.css"))
	if err != nil || !strings.Contains(string(css), "red") {
		t.Fatalf("css = %q err=%v", css, err)
	}
	result, ok := readRestoreResult(targetCfg)
	if !ok || result.Status != "success" {
		t.Fatalf("restore result = %+v ok=%v", result, ok)
	}
}

func TestRestoreConfigSwitch(t *testing.T) {
	source := t.TempDir()
	sourceCfg := Config{
		BaseDir:   source,
		DBPath:    filepath.Join(source, "data", "blog.db"),
		UploadDir: filepath.Join(source, "static", "uploads"),
		BackupDir: filepath.Join(source, "backup"),
		EnvFile:   filepath.Join(source, ".env"),
		PortFile:  filepath.Join(source, "data", "port.conf"),
		NginxConf: filepath.Join(source, "nginx.conf"),
	}
	for _, dir := range []string{filepath.Dir(sourceCfg.DBPath), sourceCfg.UploadDir, sourceCfg.BackupDir, filepath.Join(source, "static")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sourceDB, err := openDB(sourceCfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := initDB(sourceDB); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		sourceCfg.EnvFile:   "MYBLOG_DOMAIN=example.com\n",
		sourceCfg.PortFile:  "8080\n",
		sourceCfg.NginxConf: "server { listen 80; }\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sourceApp := &App{Cfg: sourceCfg, DB: sourceDB}
	if err := sourceApp.runAutoBackup("配置恢复测试"); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(sourceCfg.BackupDir, sourceApp.autoBackupFiles()[0].Name)
	sourceDB.Close()

	target := t.TempDir()
	targetCfg := Config{
		BaseDir:   target,
		DBPath:    filepath.Join(target, "data", "blog.db"),
		UploadDir: filepath.Join(target, "static", "uploads"),
		BackupDir: filepath.Join(target, "backup"),
		EnvFile:   filepath.Join(target, ".env"),
		PortFile:  filepath.Join(target, "data", "port.conf"),
		NginxConf: filepath.Join(target, "nginx.conf"),
	}
	for _, dir := range []string{filepath.Dir(targetCfg.DBPath), targetCfg.UploadDir, targetCfg.BackupDir, filepath.Join(target, "static")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	targetDB, err := openDB(targetCfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := initDB(targetDB); err != nil {
		t.Fatal(err)
	}
	targetDB.Close()
	for path, text := range map[string]string{
		targetCfg.EnvFile:   "MYBLOG_DOMAIN=old.example\n",
		targetCfg.PortFile:  "9999\n",
		targetCfg.NginxConf: "server { listen 9999; }\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	staging := filepath.Join(restoreStateDir(targetCfg), "staging-config")
	if _, err := extractBackupArchive(archivePath, staging); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(restorePendingPath(targetCfg), pendingRestore{
		Source: "config-test.tar.gz", Dir: staging, CreatedAt: time.Now().Format(autoBackupTimeLayout), RestoreConfig: true, Confirmed: true,
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	oldRunner := systemCommandRunner
	systemCommandRunner = func(name string, args ...string) error { return nil }
	defer func() { systemCommandRunner = oldRunner }()
	restored, err := applyPendingRestore(targetCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !restored {
		t.Fatal("config restore flag not reported")
	}
	env, _ := os.ReadFile(targetCfg.EnvFile)
	if !strings.Contains(string(env), "example.com") {
		t.Fatalf("env not restored: %s", env)
	}
	port, _ := os.ReadFile(targetCfg.PortFile)
	if strings.TrimSpace(string(port)) != "8080" {
		t.Fatalf("port not restored: %s", port)
	}
	nginx, _ := os.ReadFile(targetCfg.NginxConf)
	if !strings.Contains(string(nginx), "listen 80") {
		t.Fatalf("nginx not restored: %s", nginx)
	}
}

func TestRestoreConfigRejectsPathChange(t *testing.T) {
	cfg := Config{BaseDir: "/opt/myblog", EnvFile: "/opt/myblog/.env", NginxConf: "/etc/nginx/conf.d/myblog.conf", ServiceName: "myblog"}
	env := []byte("MYBLOG_BASE_DIR=/srv/other\n")
	if err := validateRestoredConfig("env", env, cfg); err == nil {
		t.Fatal("env with different base dir should be rejected")
	}
}

func TestExtractBackupRejectsUnsafeNames(t *testing.T) {
	for _, name := range []string{"../evil.txt", "/etc/passwd", "static/uploads/../../x", "config/../../x", "data/blog.db.bak"} {
		if safeRestoreName(name) {
			t.Fatalf("unsafe name accepted: %q", name)
		}
	}
	for _, name := range []string{"data/blog.db", "static/uploads/a.png", "static/kb.css", "config/myblog.env", "backup.json"} {
		if !safeRestoreName(name) {
			t.Fatalf("safe name rejected: %q", name)
		}
	}
}

func TestInitializeContentData(t *testing.T) {
	base := t.TempDir()
	cfg := Config{
		BaseDir:   base,
		DBPath:    filepath.Join(base, "data", "blog.db"),
		UploadDir: filepath.Join(base, "static", "uploads"),
		BackupDir: filepath.Join(base, "backup"),
	}
	for _, dir := range []string{filepath.Dir(cfg.DBPath), cfg.UploadDir, cfg.BackupDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := openDB(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO guestbook(name,content,created_at) VALUES('访客','留言',?)", nowStr()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.UploadDir, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{Cfg: cfg, DB: db}
	n, err := app.initializeContentData(true)
	if err != nil {
		t.Fatal(err)
	}
	if n < 3 {
		t.Fatalf("posts cleared = %d", n)
	}
	for _, table := range []string{"posts", "guestbook", "feedback", "access_log"} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s count=%d err=%v", table, count, err)
		}
	}
	var users, settings int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&users); err != nil || users == 0 {
		t.Fatalf("users=%d err=%v", users, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM settings WHERE key='site_title'").Scan(&settings); err != nil || settings == 0 {
		t.Fatal("site settings should be preserved")
	}
	entries, err := os.ReadDir(cfg.UploadDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("uploads not cleared: %v %v", entries, err)
	}
}

func TestValidateRestoreDBRequiresCoreTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE random(id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := validateRestoreDB(path); err == nil {
		t.Fatal("db without core tables should be rejected")
	}
}

func TestUnconfirmedAndInterruptedRestore(t *testing.T) {
	cfg := Config{BaseDir: t.TempDir()}
	stage := filepath.Join(restoreStateDir(cfg), "sample")
	requireNoError(t, os.MkdirAll(stage, 0o700))
	p := pendingRestore{Source: "sample", Dir: stage}
	requireNoError(t, writeJSONAtomic(restorePendingPath(cfg), p, 0o600))
	_, err := applyPendingRestore(cfg)
	requireNoError(t, err)
	if _, err := readPendingRestore(cfg); err != nil {
		t.Fatalf("未确认的任务必须保留：%v", err)
	}
	p.Confirmed = true
	p.InProgress = true
	requireNoError(t, writeJSONAtomic(restorePendingPath(cfg), p, 0o600))
	if _, err := applyPendingRestore(cfg); !errors.Is(err, errRestoreRollback) {
		t.Fatalf("中断后不应重复覆盖，得到 %v", err)
	}
	if _, err := os.Stat(stage); err != nil {
		t.Fatalf("中断的暂存区已被清理：%v", err)
	}
}

func TestInitializedSiteStaysEmptyOnRestart(t *testing.T) {
	a, _ := newCommentTestApp(t)
	_, err := a.initializeContentData(false)
	requireNoError(t, err)
	posts, err := a.listPublished()
	requireNoError(t, err)
	if len(posts) != 0 {
		t.Fatal("初始化后文章未清空")
	}
	requireNoError(t, initDB(a.DB))
	posts, err = a.listPublished()
	requireNoError(t, err)
	if len(posts) != 0 {
		t.Errorf("再次执行启动初始化后，公开文章由 0 变为 %d", len(posts))
	}
}

func TestRestoreRollsBackFilesAndDatabase(t *testing.T) {
	base := t.TempDir()
	cfg := Config{BaseDir: base, DBPath: filepath.Join(base, "data", "blog.db"), UploadDir: filepath.Join(base, "static", "uploads")}
	stage := filepath.Join(restoreStateDir(cfg), "sample")
	for _, root := range []string{base, stage} {
		marker := "original"
		if root == stage {
			marker = "restored"
		}
		db, err := openDB(filepath.Join(root, "data", "blog.db"))
		requireNoError(t, err)
		requireNoError(t, initDB(db))
		_, err = db.Exec("UPDATE posts SET title=? WHERE id=1", marker)
		requireNoError(t, err)
		requireNoError(t, db.Close())
		uploads := filepath.Join(root, "static", "uploads")
		requireNoError(t, os.MkdirAll(uploads, 0o700))
		requireNoError(t, os.WriteFile(filepath.Join(uploads, "example.txt"), []byte(marker), 0o600))
	}
	// 模拟 CSS 目标不可写。旧库及上传文件均应保持原状。
	requireNoError(t, os.WriteFile(filepath.Join(base, "static", "style.css"), []byte("original"), 0o600))
	requireNoError(t, os.WriteFile(filepath.Join(stage, "static", "style.css"), []byte("body{}"), 0o600))
	requireNoError(t, os.WriteFile(filepath.Join(stage, "static", "themes.css"), []byte("body{}"), 0o600))
	requireNoError(t, os.MkdirAll(filepath.Join(base, "static", "themes.css"), 0o700))
	requireNoError(t, writeJSONAtomic(restorePendingPath(cfg), pendingRestore{Source: "test", Dir: stage, HasUploads: true, Confirmed: true}, 0o600))
	_, applyErr := applyPendingRestore(cfg)
	if applyErr == nil {
		t.Fatal("模拟的样式替换失败未生效")
	}
	db, err := openDB(cfg.DBPath)
	requireNoError(t, err)
	defer db.Close()
	var title string
	requireNoError(t, db.QueryRow("SELECT title FROM posts WHERE id=1").Scan(&title))
	upload, err := os.ReadFile(filepath.Join(cfg.UploadDir, "example.txt"))
	requireNoError(t, err)
	css, err := os.ReadFile(filepath.Join(base, "static", "style.css"))
	requireNoError(t, err)
	if string(css) != "original" {
		t.Fatalf("style.css 未回滚: %s", css)
	}
	if title != "original" || string(upload) != "original" {
		t.Errorf("恢复返回失败，当前数据库=%q，上传文件=%q，均应是 original。错误 %v", title, upload, applyErr)
	}
}
