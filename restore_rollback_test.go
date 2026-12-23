package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestoreWaitsForConfirmationAndRollsBack(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	cfg := Config{BaseDir: root, DBPath: filepath.Join(root, "data", "blog.db"), StaticDir: filepath.Join(root, "static"), UploadDir: filepath.Join(root, "static", "uploads"), BackupDir: filepath.Join(root, "backups"), ServiceName: "myblog-ephemeral-nonexistent-service"}
	must(os.MkdirAll(cfg.UploadDir, 0700))
	db, err := openDB(cfg.DBPath)
	must(err)
	must(initDB(db))
	a := &App{DB: db, Cfg: cfg, Auth: newAuth(db, cfg), hits: map[string]*hitBucket{}}
	_, err = db.Exec("UPDATE users SET must_change_password=0,password=? WHERE id=1", hashPW("ephemeral-test"))
	must(err)
	u, err := getUserByID(db, 1)
	must(err)
	sid := a.Auth.issueSession(httptest.NewRecorder(), httptest.NewRequest("GET", "/admin", nil), u)
	css := filepath.Join(cfg.StaticDir, "style.css")
	media := filepath.Join(cfg.UploadDir, "sample.txt")
	must(os.WriteFile(filepath.Join(cfg.StaticDir, "themes.css"), []byte("themes-archive"), 0600))
	must(setSetting(db, "marker", "from-archive"))
	must(os.WriteFile(css, []byte("style-archive"), 0600))
	must(os.WriteFile(media, []byte("media-archive"), 0600))
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	must(mw.WriteField("password", "ephemeral-test"))
	f, err := mw.CreateFormFile("file", "restore-test.tar.gz")
	must(err)
	must(a.writeBackupArchive(f))
	must(mw.Close())
	must(setSetting(db, "marker", "current"))
	must(os.WriteFile(media, []byte("media-current"), 0600))
	must(os.WriteFile(css, []byte("style-current"), 0600))
	req := httptest.NewRequest("POST", "/admin/backup/restore", &form)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "sid", Value: sid})
	w := httptest.NewRecorder()
	a.ServeHTTP(w, req)
	if req.MultipartForm != nil {
		must(req.MultipartForm.RemoveAll())
	}
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	pending, err := readPendingRestore(cfg)
	must(err)
	if pending.Confirmed {
		t.Fatal("upload cannot confirm a restore")
	}
	must(db.Close())

	checkCurrent := func() {
		t.Helper()
		db, err := openDB(cfg.DBPath)
		must(err)
		var marker string
		must(db.QueryRow("SELECT value FROM settings WHERE key='marker'").Scan(&marker))
		must(db.Close())
		data, err := os.ReadFile(media)
		must(err)
		style, err := os.ReadFile(css)
		must(err)
		if marker != "current" || string(data) != "media-current" || string(style) != "style-current" {
			t.Fatalf("unexpected replacement: db=%s media=%s css=%s", marker, data, style)
		}
	}
	if _, err := applyPendingRestore(cfg); err != nil {
		t.Fatal(err)
	}
	checkCurrent()
	pending, err = readPendingRestore(cfg)
	must(err)
	db, err = openDB(cfg.DBPath)
	must(err)
	a.DB = db
	a.Auth = newAuth(db, cfg)
	confirm := func(task string) int {
		req := httptest.NewRequest("POST", "/admin/backup/restore/apply", strings.NewReader(url.Values{"task": {task}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "sid", Value: sid})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		return w.Code
	}
	if confirm("old-form") != http.StatusConflict {
		t.Fatal("stale confirmation must be rejected")
	}
	if confirm(filepath.Base(pending.Dir)) != http.StatusOK {
		t.Fatal("confirmation failed")
	}
	pending, err = readPendingRestore(cfg)
	must(err)
	if !pending.Confirmed || len(a.autoBackupFiles()) != 1 {
		t.Fatal("confirmation must back up the current site")
	}
	must(db.Close())
	// 让第二份样式安装失败，前面的数据库、上传文件和第一份样式必须全部回退。
	must(os.Remove(filepath.Join(cfg.StaticDir, "themes.css")))
	must(os.Mkdir(filepath.Join(cfg.StaticDir, "themes.css"), 0700))
	if _, err := applyPendingRestore(cfg); err == nil || !strings.Contains(err.Error(), "themes.css") {
		t.Fatalf("expected style install error, got %v", err)
	}
	checkCurrent()
	result, ok := readRestoreResult(cfg)
	if !ok || result.Status != "failed" {
		t.Fatal("missing failure state")
	}
	if _, err := os.Stat(restorePendingPath(cfg)); !os.IsNotExist(err) {
		t.Fatal("failure must not replay on the next boot")
	}
}
