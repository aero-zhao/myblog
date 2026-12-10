package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestSkinZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := fw.Write([]byte(body)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestParseSkinManifestDefaults(t *testing.T) {
	m, err := parseSkinManifest([]byte(`{"id":"demo-theme","name":"示例"}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Base != "dark" {
		t.Fatalf("base = %q, want dark", m.Base)
	}
	if m.Contact != "inline" || m.Feedback != "drawer" {
		t.Fatalf("contact/feedback = %q/%q, want inline/drawer", m.Contact, m.Feedback)
	}
	if m.Version != "1.0.0" {
		t.Fatalf("version = %q, want 1.0.0", m.Version)
	}
	if m.NameEN != "示例" {
		t.Fatalf("name_en fallback = %q", m.NameEN)
	}
}

func TestParseSkinManifestRejectsBadInput(t *testing.T) {
	cases := map[string]string{
		"bad json":      `{"id":`,
		"bad id":        `{"id":"Demo Theme","name":"x"}`,
		"short id":      `{"id":"a","name":"x"}`,
		"future schema": `{"schema":99,"id":"abc","name":"x"}`,
	}
	for name, raw := range cases {
		if _, err := parseSkinManifest([]byte(raw)); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
}

func TestParseSkinManifestTokenSanitize(t *testing.T) {
	raw := `{"id":"tok","name":"tok","contact":" Cards ","feedback":"dock","background":"scifi","base":"ocean",
	  "tokens":{"accent":"#5eead4","--line":"rgba(94,234,212,.22)","--danger":"red}body{display:none","--unknown":"#fff","--bg":"url(evil)"}}`
	m, err := parseSkinManifest([]byte(raw))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.Contact != "cards" || m.Feedback != "dock" {
		t.Fatalf("enum normalize failed: %q %q", m.Contact, m.Feedback)
	}
	if m.Base != "dark" || m.Background != "scifi" {
		t.Fatalf("base/background = %q/%q (ocean 应归并到 dark)", m.Base, m.Background)
	}
	if m.Tokens["--accent"] != "#5eead4" {
		t.Fatalf("accent token lost: %v", m.Tokens)
	}
	if m.Tokens["--line"] != "rgba(94,234,212,.22)" {
		t.Fatalf("line token lost: %v", m.Tokens)
	}
	if _, ok := m.Tokens["--danger"]; ok {
		t.Fatalf("danger token should be dropped (contains braces)")
	}
	if _, ok := m.Tokens["--unknown"]; ok {
		t.Fatalf("unknown var should be dropped")
	}
	if _, ok := m.Tokens["--bg"]; ok {
		t.Fatalf("url() value should be dropped")
	}
}

func TestReadSkinZipRejectsUnsafePackage(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
	}{
		{"path traversal", map[string]string{"theme.json": `{"id":"abc","name":"x"}`, "../evil.css": "body{}"}},
		{"executable file", map[string]string{"theme.json": `{"id":"abc","name":"x"}`, "run.sh": "rm -rf /"}},
		{"missing manifest", map[string]string{"theme.css": "body{}"}},
		{"bad manifest", map[string]string{"theme.json": `{"id":"BAD ID"}`}},
	}
	for _, c := range cases {
		if _, _, err := readSkinZip(buildTestSkinZip(t, c.files)); err == nil {
			t.Fatalf("%s: expected error", c.name)
		}
	}
}

func TestInstallAndRemoveSkin(t *testing.T) {
	dir := t.TempDir()
	a := &App{Cfg: Config{BaseDir: dir, ThemesDir: filepath.Join(dir, "themes")}}
	zipBytes := buildTestSkinZip(t, map[string]string{
		"theme.json":     `{"id":"demo","name":"示例主题","base":"light","contact":"cards","tokens":{"--accent":"#123456"}}`,
		"theme.css":      "/* demo */ .card{border-radius:16px}",
		"preview.png":    "png-bytes",
		"assets/bg.webp": "webp-bytes",
	})
	sk, err := a.installSkinZip(zipBytes, false)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if sk.ID != "demo" || !sk.HasCSS || !sk.HasPreview {
		t.Fatalf("unexpected skin: %+v", sk)
	}
	if got := a.listSkins(); len(got) != 1 || got[0].ID != "demo" {
		t.Fatalf("listSkins = %+v", got)
	}
	if _, err := a.installSkinZip(zipBytes, false); err == nil {
		t.Fatalf("expected duplicate install to fail without overwrite")
	}
	if _, err := a.installSkinZip(zipBytes, true); err != nil {
		t.Fatalf("overwrite install: %v", err)
	}
	// 越界读取必须失败
	if _, ok := a.skinByID("../etc"); ok {
		t.Fatalf("skinByID should reject traversal id")
	}
	// zipSkinDir 能原样打包回来
	packed, err := zipSkinDir(sk)
	if err != nil {
		t.Fatalf("zipSkinDir: %v", err)
	}
	if _, _, err := readSkinZip(packed); err != nil {
		t.Fatalf("repacked zip invalid: %v", err)
	}
	// 无 DB 时删除会读设置，这里只验证目录删除路径
	if err := os.RemoveAll(filepath.Join(dir, "themes", "demo")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	a.forgetSkin("demo")
	if _, ok := a.skinByID("demo"); ok {
		t.Fatalf("deleted skin still resolvable")
	}
}

func TestSkinPageCtxBuildsHead(t *testing.T) {
	dir := t.TempDir()
	a := &App{Cfg: Config{BaseDir: dir, ThemesDir: filepath.Join(dir, "themes")}}
	if _, err := a.installSkinZip(buildTestSkinZip(t, map[string]string{
		"theme.json": `{"id":"demo","name":"示例","base":"ocean","contact":"stack","feedback":"plain","tokens":{"--accent":"#5eead4"}}`,
		"theme.css":  "body{}",
	}), true); err != nil {
		t.Fatalf("install: %v", err)
	}
	page := a.skinPageCtx(Settings{"theme_skin": "demo"})
	if page.ID != "demo" || page.Contact != "stack" || page.Feedback != "plain" {
		t.Fatalf("skin page = %+v", page)
	}
	head := string(page.Head)
	if !strings.Contains(head, `/themes/demo/theme.css?v=`) {
		t.Fatalf("head missing theme.css: %s", head)
	}
	if !strings.Contains(head, `html[data-theme="dark"]{--accent:#5eead4;}`) {
		t.Fatalf("head missing tokens: %s", head)
	}
	// 未启用时回落到内置默认值
	off := a.skinPageCtx(Settings{})
	if off.ID != "" || off.Contact != "inline" || off.Feedback != "drawer" || off.Head != "" {
		t.Fatalf("inactive skin page = %+v", off)
	}
}

func TestSampleSkinZipIsInstallable(t *testing.T) {
	data, err := sampleSkinZip()
	if err != nil {
		t.Fatalf("sampleSkinZip: %v", err)
	}
	m, _, err := readSkinZip(data)
	if err != nil {
		t.Fatalf("sample zip invalid: %v", err)
	}
	if m.ID != "aurora-glass" {
		t.Fatalf("sample id = %q", m.ID)
	}
}
