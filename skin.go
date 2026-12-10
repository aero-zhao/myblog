package main

// 主题包（theme plugin）：站长上传一个 zip，里面是 theme.json + 可选 theme.css / preview.png。
// 主题包只通过「CSS 变量 + 附加样式 + 版式枚举」影响前台，
// 不执行任何脚本、不覆盖模板，所以既能自由 DIY，又不会把站点弄崩。
// 规范见 THEME.md。

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	skinSchemaVersion = 1
	skinMaxZip        = 3 << 20 // 上传 zip 上限 3MB
	skinMaxFile       = 2 << 20 // 单个文件解压后上限 2MB
	skinMaxFiles      = 60      // 包内文件数上限
	skinMaxUnzipped   = 6 << 20 // 解压总量上限
)

var skinIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// 主题包允许覆盖的 CSS 变量白名单：与 themes.css / backgrounds.css 里声明的一致。
// 不在表里的变量会被忽略，避免主题包顺手改掉布局尺寸。
var skinTokenAllow = map[string]bool{
	"--bg": true, "--bg2": true, "--panel": true, "--panel2": true,
	"--line": true, "--line2": true, "--text": true, "--title": true, "--muted": true,
	"--accent": true, "--accent-ink": true, "--accent2": true,
	"--chip-bg": true, "--chip-bd": true, "--tag-bg": true, "--tag-bd": true,
	"--code-bg": true, "--quote-bg": true,
	"--ok": true, "--warn": true, "--warn-bg": true, "--warn-bd": true, "--danger": true,
	"--shadow": true,
	"--dock":   true, "--dock-panel": true, "--dock-text": true, "--dock-muted": true, "--dock-line": true,
	"--glow1": true, "--glow2": true, "--glow3": true,
	"--b1": true, "--b2": true, "--b3": true, "--b4": true,
	"--grid": true, "--grid2": true, "--wash": true, "--topwash": true, "--vignette": true,
}

// 变量值只允许颜色/尺寸这类安全字符，禁止 { } ; " ' < > 与 url()，杜绝拼出额外的 CSS 规则。
var skinTokenValueRe = regexp.MustCompile(`^[#a-zA-Z0-9 .,%/()+-]+$`)

var skinContactStyles = [][3]string{
	{"inline", "行内一行", "Inline row"},
	{"cards", "卡片", "Cards"},
	{"stack", "两列清单", "Stacked list"},
}

var skinFeedbackStyles = [][3]string{
	{"drawer", "右侧抽屉页签", "Side drawer"},
	{"dock", "左下角圆角按钮", "Bottom-left pill"},
	{"plain", "只保留导航入口", "Navigation only"},
}

// SkinManifest 对应 theme.json。
type SkinManifest struct {
	Schema        int               `json:"schema"`
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	NameEN        string            `json:"name_en"`
	Version       string            `json:"version"`
	Author        string            `json:"author"`
	Homepage      string            `json:"homepage"`
	Description   string            `json:"description"`
	DescriptionEN string            `json:"description_en"`
	Base          string            `json:"base"`
	Background    string            `json:"background"`
	Contact       string            `json:"contact"`
	Feedback      string            `json:"feedback"`
	Tokens        map[string]string `json:"tokens"`
}

// Skin 是运行期看到的一个已安装主题包。
type Skin struct {
	SkinManifest
	Dir        string
	HasCSS     bool
	HasPreview bool
	Bytes      int64
	ModTime    time.Time
}

type skinMemoEntry struct {
	mod  time.Time
	size int64
	skin Skin
}

var (
	skinMu   sync.RWMutex
	skinMemo = map[string]skinMemoEntry{}
)

func (a *App) themesDir() string {
	if d := strings.TrimSpace(a.Cfg.ThemesDir); d != "" {
		return d
	}
	return filepath.Join(a.Cfg.BaseDir, "themes")
}

func normalizeSkinBase(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, t := range themeList {
		if t[0] == v {
			return v
		}
	}
	return "dark"
}

func normalizeSkinChoice(v string, allowed [][3]string, def string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, x := range allowed {
		if x[0] == v {
			return v
		}
	}
	return def
}

func skinContactLabel(lang, id string) string {
	for _, x := range skinContactStyles {
		if x[0] == id {
			return tr(lang, x[1], x[2])
		}
	}
	return id
}

func skinFeedbackLabel(lang, id string) string {
	for _, x := range skinFeedbackStyles {
		if x[0] == id {
			return tr(lang, x[1], x[2])
		}
	}
	return id
}

// parseSkinManifest 解析并校验 theme.json，非法字段一律回落到安全默认值。
func parseSkinManifest(data []byte) (SkinManifest, error) {
	var m SkinManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("theme.json 不是合法 JSON：%v", err)
	}
	if m.Schema > skinSchemaVersion {
		return m, fmt.Errorf("theme.json schema=%d 高于当前支持的 %d，请升级程序", m.Schema, skinSchemaVersion)
	}
	m.ID = strings.ToLower(strings.TrimSpace(m.ID))
	if !skinIDRe.MatchString(m.ID) {
		return m, fmt.Errorf("id 不合法（需小写字母开头，仅含小写字母、数字和连字符，2–32 位）")
	}
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" {
		m.Name = m.ID
	}
	m.NameEN = strings.TrimSpace(m.NameEN)
	if m.NameEN == "" {
		m.NameEN = m.Name
	}
	m.Version = strings.TrimSpace(m.Version)
	if m.Version == "" {
		m.Version = "1.0.0"
	}
	m.Author = truncate(strings.TrimSpace(m.Author), 60)
	m.Homepage = truncate(strings.TrimSpace(m.Homepage), 200)
	m.Description = truncate(strings.TrimSpace(m.Description), 200)
	m.DescriptionEN = truncate(strings.TrimSpace(m.DescriptionEN), 200)
	m.Name = truncate(m.Name, 40)
	m.NameEN = truncate(m.NameEN, 40)

	m.Base = normalizeSkinBase(m.Base)
	m.Background = strings.ToLower(strings.TrimSpace(m.Background))
	if m.Background != "" {
		m.Background = normalizeBG(m.Background)
	}
	m.Contact = normalizeSkinChoice(m.Contact, skinContactStyles, "inline")
	m.Feedback = normalizeSkinChoice(m.Feedback, skinFeedbackStyles, "drawer")

	clean := map[string]string{}
	for k, v := range m.Tokens {
		k = strings.ToLower(strings.TrimSpace(k))
		if !strings.HasPrefix(k, "--") {
			k = "--" + k
		}
		if !skinTokenAllow[k] {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" || len(v) > 80 || !skinTokenValueRe.MatchString(v) {
			continue
		}
		// 变量值只用来填颜色/尺寸，不允许引用外部资源或脚本。
		lower := strings.ToLower(v)
		if strings.Contains(lower, "url(") || strings.Contains(lower, "expression") || strings.Contains(lower, "javascript") {
			continue
		}
		clean[k] = v
		if len(clean) >= 60 {
			break
		}
	}
	m.Tokens = clean
	return m, nil
}

func skinPathOK(n string) bool {
	if n == "" || strings.HasPrefix(n, "/") || strings.Contains(n, "\\") || strings.ContainsRune(n, 0) {
		return false
	}
	for _, seg := range strings.Split(n, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func skinFileAllowed(n string) bool {
	switch strings.ToLower(n) {
	case "theme.json", "theme.css", "preview.png", "preview.jpg", "preview.webp":
		return true
	}
	if strings.HasPrefix(n, "assets/") {
		switch strings.ToLower(path.Ext(n)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".svg", ".woff", ".woff2", ".css":
			return true
		}
	}
	return false
}

// readSkinZip 读出包内文件（已做路径与体积校验）。
func readSkinZip(data []byte) (SkinManifest, map[string][]byte, error) {
	var manifest SkinManifest
	if int64(len(data)) > skinMaxZip {
		return manifest, nil, fmt.Errorf("压缩包超过 %d MB", skinMaxZip>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return manifest, nil, fmt.Errorf("不是有效的 zip：%v", err)
	}
	files := map[string][]byte{}
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./")
		if !skinPathOK(name) {
			return manifest, nil, fmt.Errorf("包内含非法路径：%s", f.Name)
		}
		if !skinFileAllowed(name) {
			return manifest, nil, fmt.Errorf("包内不允许的文件：%s（只支持 theme.json、theme.css、preview.png 与 assets/ 下的图片字体）", f.Name)
		}
		if f.UncompressedSize64 > skinMaxFile {
			return manifest, nil, fmt.Errorf("%s 解压后超过 %d MB", name, skinMaxFile>>20)
		}
		rc, err := f.Open()
		if err != nil {
			return manifest, nil, fmt.Errorf("读取 %s 失败：%v", name, err)
		}
		body, err := io.ReadAll(io.LimitReader(rc, skinMaxFile+1))
		rc.Close()
		if err != nil {
			return manifest, nil, fmt.Errorf("读取 %s 失败：%v", name, err)
		}
		if len(body) > skinMaxFile {
			return manifest, nil, fmt.Errorf("%s 解压后超过 %d MB", name, skinMaxFile>>20)
		}
		total += int64(len(body))
		if total > skinMaxUnzipped {
			return manifest, nil, fmt.Errorf("解压总量超过 %d MB", skinMaxUnzipped>>20)
		}
		if len(files) >= skinMaxFiles {
			return manifest, nil, fmt.Errorf("包内文件超过 %d 个", skinMaxFiles)
		}
		files[name] = body
	}
	raw, ok := files["theme.json"]
	if !ok {
		return manifest, nil, fmt.Errorf("缺少 theme.json")
	}
	m, err := parseSkinManifest(raw)
	if err != nil {
		return manifest, nil, err
	}
	return m, files, nil
}

// installSkinZip 安装（或覆盖）一个主题包，返回装好的主题。
func (a *App) installSkinZip(data []byte, overwrite bool) (Skin, error) {
	m, files, err := readSkinZip(data)
	if err != nil {
		return Skin{}, err
	}
	base := a.themesDir()
	if err := os.MkdirAll(base, 0o755); err != nil {
		return Skin{}, fmt.Errorf("创建主题目录失败：%v", err)
	}
	final := filepath.Join(base, m.ID)
	if fi, err := os.Stat(final); err == nil && fi.IsDir() {
		if !overwrite {
			return Skin{}, fmt.Errorf("已存在同 id 的主题包 %s；如需替换请勾选「覆盖安装」", m.ID)
		}
	}
	tmp, err := os.MkdirTemp(base, ".install-")
	if err != nil {
		return Skin{}, fmt.Errorf("创建临时目录失败：%v", err)
	}
	defer os.RemoveAll(tmp)
	for name, body := range files {
		p := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return Skin{}, fmt.Errorf("写入 %s 失败：%v", name, err)
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			return Skin{}, fmt.Errorf("写入 %s 失败：%v", name, err)
		}
	}
	old := ""
	if _, err := os.Stat(final); err == nil {
		old = final + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(final, old); err != nil {
			return Skin{}, fmt.Errorf("替换旧主题失败：%v", err)
		}
	}
	if err := os.Rename(tmp, final); err != nil {
		if old != "" {
			_ = os.Rename(old, final)
		}
		return Skin{}, fmt.Errorf("安装主题失败：%v", err)
	}
	if old != "" {
		_ = os.RemoveAll(old)
	}
	a.forgetSkin(m.ID)
	sk, ok := a.skinByID(m.ID)
	if !ok {
		return Skin{}, fmt.Errorf("安装后读取失败")
	}
	return sk, nil
}

func (a *App) forgetSkin(id string) {
	skinMu.Lock()
	delete(skinMemo, id)
	skinMu.Unlock()
}

// skinByID 读一个已安装主题包；theme.json 的 modtime/size 变了就重新解析。
func (a *App) skinByID(id string) (Skin, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	if !skinIDRe.MatchString(id) {
		return Skin{}, false
	}
	dir := filepath.Join(a.themesDir(), id)
	full := filepath.Join(dir, "theme.json")
	fi, err := os.Stat(full)
	if err != nil || fi.IsDir() {
		skinMu.Lock()
		delete(skinMemo, id)
		skinMu.Unlock()
		return Skin{}, false
	}
	skinMu.RLock()
	cached, ok := skinMemo[id]
	skinMu.RUnlock()
	if ok && cached.mod.Equal(fi.ModTime()) && cached.size == fi.Size() {
		return cached.skin, true
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return Skin{}, false
	}
	m, err := parseSkinManifest(raw)
	if err != nil || m.ID != id {
		return Skin{}, false
	}
	sk := Skin{SkinManifest: m, Dir: dir, ModTime: fi.ModTime()}
	if st, err := os.Stat(filepath.Join(dir, "theme.css")); err == nil && !st.IsDir() {
		sk.HasCSS = true
	}
	for _, p := range []string{"preview.png", "preview.jpg", "preview.webp"} {
		if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err == nil && !st.IsDir() {
			sk.HasPreview = true
			break
		}
	}
	sk.Bytes = skinDirSize(dir)
	skinMu.Lock()
	skinMemo[id] = skinMemoEntry{mod: fi.ModTime(), size: fi.Size(), skin: sk}
	skinMu.Unlock()
	return sk, true
}

func skinDirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			n += info.Size()
		}
		return nil
	})
	return n
}

// listSkins 列出全部已安装主题包，按名称排序。
func (a *App) listSkins() []Skin {
	entries, err := os.ReadDir(a.themesDir())
	if err != nil {
		return nil
	}
	var out []Skin
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if sk, ok := a.skinByID(e.Name()); ok {
			out = append(out, sk)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func (a *App) deleteSkin(id string) error {
	if !skinIDRe.MatchString(id) {
		return fmt.Errorf("主题 id 不合法")
	}
	if getSettings(a.DB)["theme_skin"] == id {
		return fmt.Errorf("该主题正在启用中，请先停用再删除")
	}
	dir := filepath.Join(a.themesDir(), id)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("主题不存在")
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("删除失败：%v", err)
	}
	a.forgetSkin(id)
	return nil
}

// activateSkin 启用主题包：同时把默认主题切到它的 base，并按清单设置背景。
func (a *App) activateSkin(id string) error {
	sk, ok := a.skinByID(id)
	if !ok {
		return fmt.Errorf("主题不存在或 theme.json 无效")
	}
	_ = setSetting(a.DB, "theme_skin", sk.ID)
	_ = setSetting(a.DB, "default_theme", sk.Base)
	if sk.Background != "" {
		_ = setSetting(a.DB, "bg_style", normalizeBG(sk.Background))
	}
	return nil
}

func (a *App) deactivateSkin() {
	_ = setSetting(a.DB, "theme_skin", "")
}

// skinPage 是前台/后台渲染时用到的那一份主题信息。
type skinPage struct {
	ID       string
	Contact  string
	Feedback string
	Head     template.HTML
}

func (a *App) skinPageCtx(st Settings) skinPage {
	id := strings.ToLower(strings.TrimSpace(st["theme_skin"]))
	if id == "" {
		return skinPage{Contact: "inline", Feedback: "drawer"}
	}
	sk, ok := a.skinByID(id)
	if !ok {
		return skinPage{Contact: "inline", Feedback: "drawer"}
	}
	var b strings.Builder
	v := strconv.FormatInt(sk.ModTime.Unix(), 10)
	if sk.HasCSS {
		b.WriteString(`<link rel="stylesheet" href="/themes/` + sk.ID + `/theme.css?v=` + v + `">`)
	}
	if len(sk.Tokens) > 0 {
		keys := make([]string, 0, len(sk.Tokens))
		for k := range sk.Tokens {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString(`<style>html[data-theme="` + sk.Base + `"]{`)
		for _, k := range keys {
			b.WriteString(k + ":" + sk.Tokens[k] + ";")
		}
		b.WriteString(`}</style>`)
	}
	return skinPage{ID: sk.ID, Contact: sk.Contact, Feedback: sk.Feedback, Head: template.HTML(b.String())}
}

// ---------- 静态资源 ----------

func (a *App) serveThemeAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/themes/")
	parts := strings.SplitN(name, "/", 2)
	if len(parts) != 2 || !skinIDRe.MatchString(parts[0]) || !skinPathOK(parts[1]) {
		http.NotFound(w, r)
		return
	}
	switch strings.ToLower(path.Ext(parts[1])) {
	case ".css", ".png", ".jpg", ".jpeg", ".webp", ".svg", ".woff", ".woff2":
	default:
		http.NotFound(w, r)
		return
	}
	dir := filepath.Join(a.themesDir(), parts[0])
	full := filepath.Join(dir, filepath.FromSlash(parts[1]))
	if rel, err := filepath.Rel(dir, full); err != nil || strings.HasPrefix(rel, "..") {
		http.NotFound(w, r)
		return
	}
	if fi, err := os.Stat(full); err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=600")
	http.ServeFile(w, r, full)
}

// ---------- 后台页面 ----------

func (a *App) adminThemes(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	st := getSettings(a.DB)
	active := strings.ToLower(strings.TrimSpace(st["theme_skin"]))
	skins := a.listSkins()

	var cards strings.Builder
	for _, s := range skins {
		isActive := s.ID == active
		badge := `<span class="skin-badge">` + esc(tr(lang, "未启用", "Inactive")) + `</span>`
		if isActive {
			badge = `<span class="skin-badge on">` + esc(tr(lang, "使用中", "Active")) + `</span>`
		}
		preview := `<div class="skin-prev skin-prev-empty">` + esc(tr(lang, "无预览图", "No preview")) + `</div>`
		if s.HasPreview {
			ext := "png"
			for _, p := range []string{"preview.png", "preview.jpg", "preview.webp"} {
				if _, err := os.Stat(filepath.Join(s.Dir, p)); err == nil {
					ext = strings.TrimPrefix(path.Ext(p), ".")
					break
				}
			}
			preview = `<div class="skin-prev"><img src="/themes/` + s.ID + `/preview.` + ext + `?v=` + strconv.FormatInt(s.ModTime.Unix(), 10) + `" alt="` + esc(tr(lang, s.Name, s.NameEN)) + `" loading="lazy"></div>`
		}
		actions := `<div class="skin-ops">`
		if isActive {
			actions += `<form method="post" action="/admin/themes/action"><input type="hidden" name="id" value="` + s.ID + `"><button class="btn ghost" type="submit" name="act" value="off">` + esc(tr(lang, "停用", "Turn off")) + `</button></form>`
		} else {
			actions += `<form method="post" action="/admin/themes/action"><input type="hidden" name="id" value="` + s.ID + `"><button class="btn" type="submit" name="act" value="on">` + esc(tr(lang, "启用", "Activate")) + `</button></form>`
		}
		actions += `<a class="btn ghost" href="/admin/themes/download?id=` + s.ID + `">` + esc(tr(lang, "下载", "Download")) + `</a>`
		if !isActive {
			actions += `<form method="post" action="/admin/themes/action" onsubmit="return confirm('` + esc(tr(lang, "删除后需要重新上传，确定删除？", "Delete permanently? You will need to upload it again.")) + `')"><input type="hidden" name="id" value="` + s.ID + `"><button class="btn ghost danger" type="submit" name="act" value="del">` + esc(tr(lang, "删除", "Delete")) + `</button></form>`
		}
		actions += `</div>`
		meta := `<div class="skin-meta"><span>` + esc(tr(lang, "基础主题", "Base")) + `：` + esc(tr(lang, themeCN(s.Base), themeNameEN(s.Base))) + `</span>` +
			`<span>` + esc(tr(lang, "背景", "Background")) + `：` + func() string {
			if s.Background == "" {
				return esc(tr(lang, "沿用站点设置", "Use site setting"))
			}
			return esc(tr(lang, bgNameCN(s.Background), bgNameEN(s.Background)))
		}() + `</span>` +
			`<span>` + esc(tr(lang, "联系方式", "Contact")) + `：` + esc(skinContactLabel(lang, s.Contact)) + `</span>` +
			`<span>` + esc(tr(lang, "反馈入口", "Feedback")) + `：` + esc(skinFeedbackLabel(lang, s.Feedback)) + `</span>` +
			`<span>v` + esc(s.Version) + `</span>` +
			`<span>` + strconv.FormatInt(s.Bytes/1024, 10) + ` KB</span></div>`
		desc := tr(lang, s.Description, s.DescriptionEN)
		author := s.Author
		if author == "" {
			author = "-"
		}
		cards.WriteString(`<article class="skin-card` + map[bool]string{true: " on", false: ""}[isActive] + `">` + preview +
			`<div class="skin-body"><div class="skin-head"><b>` + esc(tr(lang, s.Name, s.NameEN)) + `</b>` + badge + `</div>` +
			`<p class="skin-id">` + esc(s.ID) + ` · ` + esc(author) + `</p>` +
			func() string {
				if desc == "" {
					return ""
				}
				return `<p class="skin-desc">` + esc(desc) + `</p>`
			}() + meta + actions + `</div></article>`)
	}
	if cards.Len() == 0 {
		cards.WriteString(`<p class="meta">` + esc(tr(lang, "还没有上传任何主题包，当前使用内置主题。", "No theme package installed yet; the built-in themes are in use.")) + `</p>`)
	}

	sample, _ := json.MarshalIndent(SkinManifest{
		Schema:        skinSchemaVersion,
		ID:            "aurora-glass",
		Name:          "极光玻璃",
		NameEN:        "Aurora Glass",
		Version:       "1.0.0",
		Author:        "your-name",
		Homepage:      "https://aerozhao.com",
		Description:   "半透明玻璃卡片 + 青紫极光，适合技术博客",
		DescriptionEN: "Translucent glass panels with a teal-violet aurora",
		Base:          "ocean",
		Background:    "scifi",
		Contact:       "cards",
		Feedback:      "dock",
		Tokens: map[string]string{
			"--accent": "#5eead4", "--accent2": "#7c9cff",
			"--panel": "rgba(18,26,40,.72)", "--line": "rgba(94,234,212,.22)",
			"--glow1": "rgba(94,234,212,.26)", "--glow2": "rgba(124,156,255,.22)",
		},
	}, "", "  ")

	spec := `<details class="skin-spec"><summary>` + esc(tr(lang, "主题包规范（点开查看）", "Package spec (click to expand)")) + `</summary>` +
		`<div class="skin-spec-body"><p>` + esc(tr(lang,
		"主题包是一个 zip，根目录必须有 theme.json；可选 theme.css（附加样式）、preview.png（后台预览图，建议 16:9）、assets/（图片与字体，theme.css 里用 /themes/<id>/assets/xxx 引用）。只允许覆盖白名单内的 CSS 变量，不允许脚本与模板。",
		"A theme package is a zip with a mandatory theme.json at its root, plus optional theme.css (extra styles), preview.png (admin thumbnail, 16:9 recommended) and assets/ (images/fonts, referenced as /themes/<id>/assets/xxx). Only whitelisted CSS variables can be overridden; no scripts, no template overrides.")) + `</p>` +
		`<pre class="skin-code">` + esc(string(sample)) + `</pre>` +
		`<p class="meta">` + esc(tr(lang,
		"字段：id（唯一，小写字母/数字/连字符）、base（dark/light/paper/sepia/night/ocean，决定变量覆盖生效的主题）、background（可选，启用时顺带切换背景）、contact（inline/cards/stack）、feedback（drawer/dock/plain）。完整规范见手册中心《主题开发规范》或仓库 THEME.md。",
		"Fields: id (unique, lowercase letters/digits/hyphen), base (dark/light/paper/sepia/night/ocean — which theme the token overrides apply to), background (optional, also switches the background on activation), contact (inline/cards/stack), feedback (drawer/dock/plain). Full spec: THEME.md in the repo.")) + `</p></div></details>`

	upload := `<section class="panel"><h2>` + esc(tr(lang, "上传主题包", "Upload theme package")) + `</h2>` +
		`<form method="post" action="/admin/themes/upload" enctype="multipart/form-data" class="skin-upload">` +
		`<input type="file" name="skin_file" accept=".zip,application/zip" required>` +
		`<label class="chk"><input type="checkbox" name="overwrite" value="1">` + esc(tr(lang, "覆盖同 id 主题", "Overwrite same id")) + `</label>` +
		`<button class="btn" type="submit">` + esc(tr(lang, "上传并安装", "Upload & install")) + `</button>` +
		`<a class="btn ghost" href="/admin/themes/sample.zip">` + esc(tr(lang, "下载示例主题包", "Download sample package")) + `</a></form>` +
		`<p class="meta">` + esc(tr(lang, "上传后不会自动启用；确认预览与说明无误，再点「启用」。", "Uploading does not activate the theme; check the preview, then click Activate.")) + `</p>` + spec + `</section>`

	head := `<section class="panel"><h2>` + esc(tr(lang, "已安装主题包", "Installed packages")) + `</h2>` +
		`<p class="meta">` + esc(tr(lang,
		"当前生效：", "Active: ")) + func() string {
		if active == "" {
			return esc(tr(lang, "内置主题（跟随站点设置）", "Built-in theme (from site settings)"))
		}
		if sk, ok := a.skinByID(active); ok {
			return esc(tr(lang, sk.Name, sk.NameEN)) + ` <code>` + esc(sk.ID) + `</code>`
		}
		return esc(active)
	}() + `</p><div class="skin-grid">` + cards.String() + `</div></section>`

	a.renderAdmin(w, r, u, "主题包", "上传、启停与预览第三方主题", "themes", upload+head, r.URL.Query().Get("msg"))
}

func bgNameCN(id string) string {
	for _, b := range bgList {
		if b[0] == id {
			return b[1]
		}
	}
	return id
}

func (a *App) saveSkinUpload(w http.ResponseWriter, r *http.Request, u *User) {
	lang := langFromRequest(r)
	back := "/admin/themes?msg="
	if u.Role != "admin" {
		http.Redirect(w, r, back+urlq(tr(lang, "需要管理员权限", "Admin only")), http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, skinMaxZip+1<<20)
	if err := r.ParseMultipartForm(skinMaxZip + 1<<20); err != nil {
		http.Redirect(w, r, back+urlq(tr(lang, "上传失败：文件过大或表单无效", "Upload failed: file too large")), http.StatusSeeOther)
		return
	}
	f, hdr, err := r.FormFile("skin_file")
	if err != nil {
		http.Redirect(w, r, back+urlq(tr(lang, "请选择 zip 主题包", "Choose a zip package")), http.StatusSeeOther)
		return
	}
	defer f.Close()
	if !strings.HasSuffix(strings.ToLower(hdr.Filename), ".zip") {
		http.Redirect(w, r, back+urlq(tr(lang, "只接受 .zip 文件", "Only .zip is accepted")), http.StatusSeeOther)
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, skinMaxZip+1))
	if err != nil {
		http.Redirect(w, r, back+urlq(tr(lang, "读取上传文件失败", "Cannot read the upload")), http.StatusSeeOther)
		return
	}
	overwrite := r.FormValue("overwrite") == "1"
	sk, err := a.installSkinZip(data, overwrite)
	if err != nil {
		http.Redirect(w, r, back+urlq(tr(lang, "安装失败：", "Install failed: ")+err.Error()), http.StatusSeeOther)
		return
	}
	log.Printf("theme install: id=%s by=%s", sk.ID, u.Username)
	http.Redirect(w, r, back+urlq(tr(lang, "已安装主题包 ", "Installed ")+sk.ID), http.StatusSeeOther)
}

func (a *App) skinAction(w http.ResponseWriter, r *http.Request, u *User) {
	lang := langFromRequest(r)
	back := "/admin/themes?msg="
	if u.Role != "admin" {
		http.Redirect(w, r, back+urlq(tr(lang, "需要管理员权限", "Admin only")), http.StatusSeeOther)
		return
	}
	id := strings.ToLower(strings.TrimSpace(r.FormValue("id")))
	act := r.FormValue("act")
	var msg string
	switch act {
	case "on":
		if err := a.activateSkin(id); err != nil {
			msg = tr(lang, "启用失败：", "Activate failed: ") + err.Error()
		} else {
			msg = tr(lang, "已启用 ", "Activated ") + id
			log.Printf("theme activate: id=%s by=%s", id, u.Username)
		}
	case "off":
		a.deactivateSkin()
		msg = tr(lang, "已停用主题包，恢复内置主题", "Theme package disabled; back to built-in")
		log.Printf("theme deactivate: by=%s", u.Username)
	case "del":
		if err := a.deleteSkin(id); err != nil {
			msg = tr(lang, "删除失败：", "Delete failed: ") + err.Error()
		} else {
			msg = tr(lang, "已删除 ", "Deleted ") + id
			log.Printf("theme delete: id=%s by=%s", id, u.Username)
		}
	default:
		msg = tr(lang, "未知操作", "Unknown action")
	}
	http.Redirect(w, r, back+urlq(msg), http.StatusSeeOther)
}

func (a *App) adminSkinDownload(w http.ResponseWriter, r *http.Request, u *User) {
	lang := langFromRequest(r)
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/themes?msg="+urlq(tr(lang, "需要管理员权限", "Admin only")), http.StatusSeeOther)
		return
	}
	id := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("id")))
	sk, ok := a.skinByID(id)
	if !ok {
		http.Redirect(w, r, "/admin/themes?msg="+urlq(tr(lang, "主题不存在", "Theme not found")), http.StatusSeeOther)
		return
	}
	data, err := zipSkinDir(sk)
	if err != nil {
		http.Redirect(w, r, "/admin/themes?msg="+urlq(tr(lang, "打包失败：", "Zip failed: ")+err.Error()), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+sk.ID+`.zip"`)

	_, _ = w.Write(data)
}

func zipSkinDir(sk Skin) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := filepath.WalkDir(sk.Dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(sk.Dir, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if strings.Contains(name, ".old-") || strings.HasPrefix(name, ".") {
			return nil
		}
		fw, err := zw.Create(name)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = fw.Write(body)
		return err
	})
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	return buf.Bytes(), err
}

const skinSampleManifest = `{
  "schema": 1,
  "id": "aurora-glass",
  "name": "极光玻璃",
  "name_en": "Aurora Glass",
  "version": "1.0.0",
  "author": "your-name",
  "homepage": "https://aerozhao.com",
  "description": "示例主题包：半透明玻璃卡片 + 青紫极光，联系方式卡片化",
  "description_en": "Sample package: translucent glass panels with teal-violet aurora",
  "base": "ocean",
  "background": "scifi",
  "contact": "cards",
  "feedback": "dock",
  "tokens": {
    "--accent": "#5eead4",
    "--accent2": "#7c9cff",
    "--panel": "rgba(18,26,40,.72)",
    "--panel2": "rgba(10,16,26,.66)",
    "--line": "rgba(94,234,212,.22)",
    "--glow1": "rgba(94,234,212,.26)",
    "--glow2": "rgba(124,156,255,.22)"
  }
}
`

const skinSampleCSS = `/* 示例主题包样式：在 style.css / themes.css / backgrounds.css 之后加载。
   想改卡片质感就写在这里；颜色尽量用 var(--xxx)，才能跟随主题切换。 */

.card,
.panel,
.widget,
.dock-panel {
  backdrop-filter: blur(10px) saturate(120%);
  -webkit-backdrop-filter: blur(10px) saturate(120%);
}

.card:hover {
  border-color: var(--accent);
  box-shadow: 0 10px 30px rgba(0, 0, 0, .35);
}

/* 页脚：联系方式卡片（manifest 里 contact=cards 时生效） */
html[data-skin-contact="cards"] .foot-item b {
  font-size: 14px;
  letter-spacing: .02em;
}

/* 反馈入口：左下角圆角按钮（manifest 里 feedback=dock 时生效） */
html[data-skin-feedback="dock"] .fb-tab {
  background: linear-gradient(135deg, var(--accent), var(--accent2));
  color: var(--accent-ink);
  border: 0;
}
`

// sampleSkinZip 生成可下载的示例主题包（便于站长照着改）。
func sampleSkinZip() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"theme.json": skinSampleManifest,
		"theme.css":  skinSampleCSS,
	} {
		fw, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write([]byte(body)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (a *App) adminSkinSample(w http.ResponseWriter, r *http.Request, u *User) {
	lang := langFromRequest(r)
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/themes?msg="+urlq(tr(lang, "需要管理员权限", "Admin only")), http.StatusSeeOther)
		return
	}
	data, err := sampleSkinZip()
	if err != nil {
		http.Redirect(w, r, "/admin/themes?msg="+urlq(tr(lang, "生成示例包失败", "Cannot build the sample")), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="theme-sample.zip"`)

	_, _ = w.Write(data)
}
