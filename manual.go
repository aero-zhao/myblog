package main

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type manualDoc struct {
	Key      string
	File     string
	FileEN   string
	Title    string
	Subtitle string
}

var manualDocs = []manualDoc{
	{Key: "user", File: "MANUAL.md", FileEN: "MANUAL.en.md", Title: "使用手册", Subtitle: "访客、编辑与前台功能"},
	{Key: "admin", File: "ADMIN_MANUAL.md", FileEN: "ADMIN_MANUAL.en.md", Title: "管理手册", Subtitle: "后台操作与内容管理"},
	{Key: "deploy", File: "DEPLOY.md", FileEN: "DEPLOY.en.md", Title: "部署手册", Subtitle: "安装、升级、服务器运维与排障"},
}

func pickManualDoc(key string) manualDoc {
	def := manualDocs[0]
	for _, d := range manualDocs {
		if d.Key == key {
			return d
		}
	}
	return def
}

func manualTabs(lang, current string) string {
	var b strings.Builder
	b.WriteString(`<div class="manual-tabs">`)
	for _, d := range manualDocs {
		on := ""
		if d.Key == current {
			on = " on"
		}
		href := "/admin/manual?doc=" + d.Key
		b.WriteString(`<a class="chip` + on + `" href="` + href + `">` + esc(tr(lang, d.Title, manualTitleEN(d.Key))) + `</a>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

func manualTitleEN(key string) string {
	switch key {
	case "admin":
		return "Admin manual"
	case "deploy":
		return "Deployment manual"
	default:
		return "User manual"
	}
}

func (a *App) readManual(d manualDoc, lang string) (string, bool) {
	file := d.File
	english := false
	if lang == "en" && d.FileEN != "" {
		if _, err := os.Stat(filepath.Join(a.Cfg.BaseDir, d.FileEN)); err == nil {
			file = d.FileEN
			english = true
		}
	}
	data, err := os.ReadFile(filepath.Join(a.Cfg.BaseDir, file))
	if err != nil {
		return "# " + tr(lang, d.Title, manualTitleEN(d.Key)) + "\n\n" + tr(lang, "手册文件未找到，请检查发布包中的 "+file+"。", "Manual file not found. Check "+file+" in the release package."), english
	}
	return stampManualVersion(string(data)), english
}

// reManualVersion 命中手册首行的「适用版本：Go x.y.z」/「Applies to: Go x.y.z」。
// 手册正文由文件提供，但版本号必须跟着程序走，避免升级后手册还写着旧版本。
var reManualVersion = regexp.MustCompile(`(?m)^(适用版本：\*\*Go |Applies to: \*\*Go )\d+(?:\.\d+)+`)

func stampManualVersion(text string) string {
	return reManualVersion.ReplaceAllString(text, "${1}"+appVersion)
}

func (a *App) manualHubHTML(d manualDoc, lang string) string {
	text, english := a.readManual(d, lang)
	content := `<x-manual class="manual-body">` + mdToHTML(text) + `</x-manual>`
	if lang == "en" && !english {
		content = `<p class="manual-lang-note">English version unavailable; showing the Chinese original.</p>` + content
	}
	tabs := manualTabs(lang, d.Key)
	sub := tr(lang, d.Subtitle, manualSubtitleEN(d.Key))
	return `<section class="panel manual-hub"><div class="manual-hub-head"><div><span class="manual-kicker">` + esc(tr(lang, "手册中心", "Manual center")) + `</span><h2>` + esc(tr(lang, d.Title, manualTitleEN(d.Key))) + `</h2><p class="meta">` + esc(sub) + `</p></div></div>` + tabs + `<div class="content manual-content">` + content + `</div></section>`
}

func manualSubtitleEN(key string) string {
	switch key {
	case "admin":
		return "Admin operations and content management"
	case "deploy":
		return "Installation, upgrades, server operations and troubleshooting"
	default:
		return "Visitor, editor and front-end guide"
	}
}

func (a *App) adminManual(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	d := pickManualDoc(r.URL.Query().Get("doc"))
	body := a.manualHubHTML(d, lang)
	a.renderAdmin(w, r, u, tr(lang, "手册中心", "Manual center"), tr(lang, "使用、管理与部署说明", "User, admin and deployment guides"), "manual", body, "")
}
