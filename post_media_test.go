package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditorUploadResponses(t *testing.T) {
	a, _ := newCommentTestApp(t)
	a.Cfg.UploadDir = t.TempDir()
	a.Auth = newAuth(a.DB, a.Cfg)
	upload := func(cookie *http.Cookie, data []byte) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		f, err := form.CreateFormFile("file", "example.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/admin/post/upload", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if r.MultipartForm != nil {
			if err := r.MultipartForm.RemoveAll(); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	data := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 801)...)
	checkError := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		var reply struct{ Error string }
		if w.Code != status || w.Header().Get("Location") != "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Error == "" {
			t.Errorf("期望 JSON 错误 %d，实际 %d，重定向到 %q", status, w.Code, w.Header().Get("Location"))
		}
	}
	checkError(upload(nil, data), http.StatusUnauthorized)
	cross := httptest.NewRequest(http.MethodPost, "/admin/post/upload", nil)
	cross.Header.Set("Origin", "https://other.example.org")
	denied := httptest.NewRecorder()
	a.ServeHTTP(denied, cross)
	checkError(denied, http.StatusForbidden)
	user, err := getUserByID(a.DB, 1)
	if err != nil {
		t.Fatal(err)
	}
	sid := a.Auth.issueSession(httptest.NewRecorder(), httptest.NewRequest("GET", "/admin", nil), user)
	cookie := &http.Cookie{Name: "sid", Value: sid}
	checkError(upload(cookie, data), http.StatusForbidden)
	if _, err := a.DB.Exec("UPDATE users SET must_change_password=0 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	checkError(upload(cookie, []byte("invalid")), http.StatusBadRequest)
	large := make([]byte, (12<<20)+1)
	copy(large, data)
	checkError(upload(cookie, large), http.StatusRequestEntityTooLarge)
	if files, err := os.ReadDir(a.Cfg.UploadDir); err != nil || len(files) != 0 {
		t.Fatalf("失败的上传不应生成文件 %v %v", files, err)
	}
	seen := map[string]bool{}
	for _, payload := range [][]byte{data, data, []byte("\x00\x00\x00\x18ftypisom")} {
		w := upload(cookie, payload)
		var reply struct {
			OK        bool
			URL, Kind string
			Size      int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || !reply.OK || !strings.HasPrefix(reply.URL, "/static/uploads/") {
			t.Fatalf("上传失败 %d %s", w.Code, w.Body.String())
		}
		if seen[reply.URL] {
			t.Fatal("重复上传覆盖了已有文件")
		}
		seen[reply.URL] = true
		if (reply.Kind == "image") != bytes.Equal(data, payload) {
			t.Fatalf("媒体类型错误 %s", reply.Kind)
		}
		stored, err := os.ReadFile(filepath.Join(a.Cfg.UploadDir, filepath.Base(reply.URL)))
		if err != nil || !bytes.Equal(stored, payload) || reply.Size != len(payload) {
			t.Fatalf("文件内容或大小不符 %v", err)
		}
	}
}

func TestUploadLimitInProxyConfigs(t *testing.T) {
	confs := map[string]string{
		"http":  renderHTTPSConf("example.org", 9001, "/test", false, false),
		"both":  renderHTTPSConf("example.org", 9001, "/test", false, true),
		"https": renderHTTPSConf("example.org", 9001, "/test", true, true),
	}
	for _, file := range []string{"deploy/install-nginx.sh", "deploy/nginx/myblog-http.conf", "deploy/nginx/myblog-https.conf"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		confs[file] = string(data)
	}
	for name, conf := range confs {
		conf = strings.ReplaceAll(conf, "\r\n", "\n")
		servers := 1
		if name == "both" {
			servers = 2
		}
		port := "9001"
		if name == "deploy/install-nginx.sh" {
			port = "$APP_PORT"
		} else if strings.HasPrefix(name, "deploy/nginx/") {
			port = "8080"
		}
		proxy := "proxy_pass http://127.0.0.1:" + port + ";"
		if strings.Count(conf, "location /admin/backup/ {\n        "+proxy+"\n        proxy_read_timeout 22m;") != servers {
			t.Errorf("%s 缺少备份操作超时配置", name)
		}
		if strings.Count(conf, "client_max_body_size 20m;") != servers {
			t.Errorf("%s 普通请求上限错误", name)
		}
		if strings.Count(conf, "location / {\n        "+proxy) != servers || strings.Count(conf, "\n    proxy_set_header Host ") != servers {
			t.Errorf("%s 代理端口或公共转发头错误", name)
		}
		limits := map[string]string{
			"/admin/post/upload":    "302m",
			"/admin/backup/restore": "514m",
			"/admin/music/upload":   "22m",
			"/admin/ipdb/upload":    "68m",
			"/admin/import-posts":   "52m",
		}
		for path, limit := range limits {
			want := "location = " + path + " {\n        client_max_body_size " + limit + ";\n        " + proxy + "\n        proxy_read_timeout 22m;"
			if strings.Count(conf, want) != servers {
				t.Errorf("%s 缺少 %s 独立请求上限 %s 或未正确反代", name, path, limit)
			}
		}
	}
}
