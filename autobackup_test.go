package main

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutoBackupArchive(t *testing.T) {
	base := t.TempDir()
	cfg := Config{
		BaseDir:   base,
		DBPath:    filepath.Join(base, "data", "blog.db"),
		UploadDir: filepath.Join(base, "static", "uploads"),
		BackupDir: filepath.Join(base, "backup"),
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
	if err := os.WriteFile(filepath.Join(cfg.UploadDir, "hello.txt"), []byte("upload"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"style.css", "kb.css"} {
		if err := os.WriteFile(filepath.Join(base, "static", name), []byte("body{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{Cfg: cfg, DB: db}
	if _, err := db.Exec("INSERT INTO access_log(path) VALUES('/sample-visit')"); err != nil {
		t.Fatal(err)
	}
	if err := app.runAutoBackup("测试"); err != nil {
		t.Fatal(err)
	}
	files := app.autoBackupFiles()
	if len(files) != 1 {
		t.Fatalf("backup files = %d, want 1", len(files))
	}

	stage := t.TempDir()
	_, err = extractBackupArchive(filepath.Join(cfg.BackupDir, files[0].Name), stage)
	requireNoError(t, err)
	copyDB, err := openDB(filepath.Join(stage, "data", "blog.db"))
	requireNoError(t, err)
	defer copyDB.Close()
	var original, copied int
	requireNoError(t, db.QueryRow("SELECT COUNT(*) FROM access_log").Scan(&original))
	requireNoError(t, copyDB.QueryRow("SELECT COUNT(*) FROM access_log").Scan(&copied))
	if original != 1 || copied != 0 {
		t.Fatalf("访问日志应仅保留在原库，原库 %d，备份 %d", original, copied)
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
	seen := map[string]int64{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[h.Name] = h.Size
	}
	for _, name := range []string{"data/blog.db", "static/uploads/hello.txt", "static/style.css", "static/kb.css"} {
		if seen[name] == 0 {
			t.Fatalf("archive missing %q: %+v", name, seen)
		}
	}
	if st := getSettings(db); st["auto_backup_last_at"] == "" || !stHasPrefix(st["auto_backup_last_result"], "成功") {
		t.Fatalf("last backup state not recorded: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(cfg.BackupDir, files[0].Name+".part")); !os.IsNotExist(err) {
		t.Fatalf("partial backup file should be renamed: %v", err)
	}
}

func TestAutoBackupSettingsHTML(t *testing.T) {
	st := Settings{
		"auto_backup_enabled": "1",
		"auto_backup_every":   "3",
		"auto_backup_keep":    "14",
	}
	html := (&App{Cfg: Config{BackupDir: `C:\backup`}}).adminAutoBackupHTML(st)
	for _, want := range []string{`label class="chk"><input type="checkbox" name="enabled" value="1" checked`, `value="3" selected`, `value="14" selected`, "立即备份一次"} {
		if !strings.Contains(html, want) {
			t.Fatalf("settings html missing %q", want)
		}
	}
	off := (&App{Cfg: Config{BackupDir: `/backup`}}).adminAutoBackupHTML(Settings{})
	for _, want := range []string{`value="1" selected`, `value="7" selected`, "首次开启后立即执行"} {
		if !strings.Contains(off, want) {
			t.Fatalf("default settings html missing %q", want)
		}
	}
}

func TestAutoBackupDue(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local)
	st := Settings{"auto_backup_enabled": "1", "auto_backup_every": "1"}
	if !autoBackupDue(st, now) {
		t.Fatal("first run should be due")
	}
	st["auto_backup_last_at"] = now.Add(-23 * time.Hour).Format(autoBackupTimeLayout)
	if autoBackupDue(st, now) {
		t.Fatal("23h should not be due for daily backup")
	}
	st["auto_backup_last_at"] = now.Add(-24 * time.Hour).Format(autoBackupTimeLayout)
	if !autoBackupDue(st, now) {
		t.Fatal("24h should be due for daily backup")
	}
	st["auto_backup_enabled"] = "0"
	if autoBackupDue(st, now) {
		t.Fatal("disabled backup should not be due")
	}
}

func TestAutoBackupRetentionAndNames(t *testing.T) {
	backupDir := t.TempDir()
	app := &App{Cfg: Config{BackupDir: backupDir}}
	for i := 0; i < 5; i++ {
		name := autoBackupPrefix + time.Date(2026, 12, 1, i, 0, 0, 0, time.Local).Format(autoBackupFileLayout) + autoBackupSuffix
		if err := os.WriteFile(filepath.Join(backupDir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app.pruneAutoBackups(3)
	if got := len(app.autoBackupNames()); got != 3 {
		t.Fatalf("retained files = %d, want 3", got)
	}
	if !validAutoBackupName(autoBackupPrefix + "20261201-000000.000000000" + autoBackupSuffix) {
		t.Fatal("valid backup name rejected")
	}
	for _, name := range []string{"../x.tar.gz", "myblog-auto-x.tar.gz/../a", "other.tar.gz"} {
		if validAutoBackupName(name) {
			t.Fatalf("invalid backup name accepted: %q", name)
		}
	}
}

func stHasPrefix(v, prefix string) bool {
	return len(v) >= len(prefix) && v[:len(prefix)] == prefix
}
