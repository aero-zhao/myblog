package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalizeHTMLKeepsContentAndTranslatesUI(t *testing.T) {
	in := `<label title="主题">主题</label><textarea>正文保持中文</textarea><p>共 3 篇 · 每页 20 篇</p><code>docker ps</code><input placeholder="用逗号分隔">`
	out := localizeHTML("en", in)
	for _, want := range []string{`title="Theme"`, ">Theme<", "3 posts · 20 per page", `placeholder="Comma-separated"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("localizeHTML missing %q in %q", want, out)
		}
	}
	for _, keep := range []string{"正文保持中文", "docker ps"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("localizeHTML should keep %q in %q", keep, out)
		}
	}
}

func TestLocalizeHTMLSkipsManualBody(t *testing.T) {
	in := `<div><a class="chip on">使用手册</a><x-manual><h2>使用手册</h2><p>后台操作与内容管理，共 3 篇。</p></x-manual></div>`
	out := localizeHTML("en", in)
	if !strings.Contains(out, `>User manual<`) {
		t.Fatalf("manual tab should translate: %q", out)
	}
	for _, keep := range []string{"<h2>使用手册</h2>", "后台操作与内容管理，共 3 篇。"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("manual body should stay verbatim %q in %q", keep, out)
		}
	}
}

func TestManualDocVisibility(t *testing.T) {
	if d := pickManualDoc("deploy", false); d.Key != "user" {
		t.Fatalf("front should not expose deploy manual, got %q", d.Key)
	}
	if d := pickManualDoc("deploy", true); d.Key != "deploy" {
		t.Fatalf("admin should expose deploy manual, got %q", d.Key)
	}
	if d := pickManualDoc("admin", false); d.Key != "admin" {
		t.Fatalf("front should expose admin manual, got %q", d.Key)
	}
	if d := pickManualDoc("", true); d.Key != "user" {
		t.Fatalf("default manual = %q", d.Key)
	}
}

func TestAdminIPRegionEnglish(t *testing.T) {
	if got := adminIPRegionLang("比利时|0|0|0|BE", "en"); got != "Belgium" {
		t.Fatalf("adminIPRegionLang Belgium = %q", got)
	}
	if got := adminIPRegionLang("中国|江苏|南京|电信|CN", "en"); got != "Jiangsu · Telecom" {
		t.Fatalf("adminIPRegionLang China = %q", got)
	}
	if got := adminIPRegionLang("伊朗|0|0|0|IR", "zh"); got != "伊朗" {
		t.Fatalf("adminIPRegionLang zh = %q", got)
	}
}

func TestManualHubVisibilityAndLanguage(t *testing.T) {
	app := &App{Cfg: Config{BaseDir: "."}}
	front := app.manualHubHTML(manualDocs[0], "zh", false)
	if strings.Contains(front, "doc=deploy") {
		t.Fatalf("front manual hub should not expose deployment manual")
	}
	if !strings.Contains(front, "doc=admin") || !strings.Contains(front, "管理手册") {
		t.Fatalf("front manual hub should expose admin manual")
	}
	if !strings.Contains(front, "适用版本") {
		t.Fatalf("zh manual body should be Chinese")
	}
	en := app.manualHubHTML(manualDocs[1], "en", true)
	if !strings.Contains(en, "Admin manual") {
		t.Fatalf("admin manual tab should be English in en mode")
	}
	if strings.Contains(en, "适用版本") {
		t.Fatalf("en manual body should not contain the Chinese preamble")
	}
	if !strings.Contains(en, "This manual is for administrators and editors") {
		t.Fatalf("en manual body should come from ADMIN_MANUAL.en.md")
	}
}

func TestManualEnglishFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "MANUAL.md"), []byte("# 中文手册\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{Cfg: Config{BaseDir: dir}}
	page := app.manualHubHTML(manualDocs[0], "en", false)
	if !strings.Contains(page, "English version unavailable") {
		t.Fatalf("missing English manual should show a fallback notice")
	}
	if !strings.Contains(page, "中文手册") {
		t.Fatalf("missing English manual should fall back to Chinese")
	}
}

func TestPlaceName(t *testing.T) {
	if got := placeName("en", "北京"); got != "Beijing" {
		t.Fatalf("placeName = %q", got)
	}
	if got := placeName("zh", "北京"); got != "北京" {
		t.Fatalf("placeName zh = %q", got)
	}
	for zh, want := range map[string]string{"比利时": "Belgium", "伊朗": "Iran", "蒙古": "Mongolia", "意大利": "Italy"} {
		if got := placeName("en", zh); got != want {
			t.Fatalf("placeName(%q) = %q, want %q", zh, got, want)
		}
	}
}
