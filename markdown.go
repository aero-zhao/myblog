package main

import (
	"bytes"
	"regexp"
	"strings"
	"sync"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var (
	mdOnce sync.Once
	mdEng  goldmark.Markdown
	mdSan  *bluemonday.Policy
	reTags = regexp.MustCompile(`<[^>]*>`)
	// reMediaEmbed 限制 iframe 只跑 B 站与 YouTube 的播放页，其它站点一律丢弃。
	reMediaEmbed = regexp.MustCompile(`^https://(player\.bilibili\.com/player\.html|www\.youtube(-nocookie)?\.com/embed/|player\.vimeo\.com/video/)`)
)

func mdToHTML(src string) string {
	mdOnce.Do(func() {
		mdEng = goldmark.New(
			goldmark.WithExtensions(extension.GFM, extension.Table, extension.Strikethrough, extension.TaskList),
			goldmark.WithRendererOptions(html.WithHardWraps(), html.WithUnsafe()),
		)
		mdSan = bluemonday.UGCPolicy()
		mdSan.AllowTables()
		mdSan.AllowAttrs("class").Matching(regexp.MustCompile(`^mdtable$`)).OnElements("table")
		mdSan.AllowAttrs("class").OnElements("code", "pre")
		mdSan.AllowAttrs("target").OnElements("a")
		// 正文媒体：本站上传的 video/audio 直接放行；外站播放器只放开 B 站与 YouTube 的嵌入地址。
		mdSan.AllowElements("video", "audio", "source", "figure", "figcaption", "iframe")
		mdSan.AllowAttrs("src", "controls", "preload", "poster", "width", "height", "loop", "muted", "playsinline", "class").OnElements("video")
		mdSan.AllowAttrs("src", "controls", "preload", "loop", "class").OnElements("audio")
		mdSan.AllowAttrs("src", "type").OnElements("source")
		mdSan.AllowAttrs("src").Matching(reMediaEmbed).OnElements("iframe")
		mdSan.AllowAttrs("width", "height", "frameborder", "allowfullscreen", "scrolling", "loading", "class").OnElements("iframe")
		mdSan.AllowAttrs("class").OnElements("figure", "figcaption")
	})
	var buf bytes.Buffer
	if err := mdEng.Convert([]byte(src), &buf); err != nil {
		return `<p>` + esc(src) + `</p>`
	}
	html := strings.ReplaceAll(buf.String(), "<table>", `<table class="mdtable">`)
	return mdSan.Sanitize(html)
}

func postBodyHTML(p *Post) string {
	if p == nil {
		return ""
	}
	if p.ContentFormat == "html" {
		return p.Content
	}
	if strings.TrimSpace(p.ContentMD) != "" {
		return mdToHTML(p.ContentMD)
	}
	return mdToHTML(p.Content)
}

func plainText(src string) string {
	s := reTags.ReplaceAllString(mdToHTML(src), "")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	return strings.TrimSpace(s)
}

func summaryOf(p Post, n int) string {
	if strings.TrimSpace(p.Summary) != "" {
		return p.Summary
	}
	t := plainText(p.Content)
	r := []rune(t)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return t
}

func readMinutes(src string) int {
	plain := plainText(src)
	n := len([]rune(strings.ReplaceAll(plain, " ", "")))
	m := n/420 + 1
	if m < 1 {
		m = 1
	}
	return m
}
