package main

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

//go:embed templates/editor.js
var editorJS string

func editorExtras(uid int64, lang string) string {
	return `<div id="edExtra" data-owner="` + strconv.FormatInt(uid, 10) + `">
 <div class="ed-tools" id="edActions">
 <button class="ed-btn" type="button" id="edPreview" aria-pressed="false">` + tr(lang, "实时预览", "Live preview") + `</button>
 <button class="ed-btn" type="button" id="edCancel" hidden>` + tr(lang, "取消上传", "Cancel upload") + `</button>
 <button class="ed-btn" type="button" id="edRetry" hidden>` + tr(lang, "重试", "Retry") + `</button>
 <span id="edState" class="meta" role="status"></span>
 <button type="button" class="mini" id="edLoad" hidden>` + tr(lang, "恢复草稿", "Restore draft") + `</button>
 <button type="button" class="mini" id="edForget" hidden>` + tr(lang, "丢弃草稿", "Discard draft") + `</button>
 </div>
 <div id="edOutput" hidden><span class="meta" id="edHint" role="status"></span>
 <iframe title="Markdown" id="edFrame" sandbox="" referrerpolicy="no-referrer"></iframe></div>
 </div><script>` + editorJS + `</script>`
}

func (a *App) previewMarkdown(w http.ResponseWriter, r *http.Request) {
	if _, next := loginState(a, r); next != "" {
		uploadError(w, http.StatusUnauthorized, "请先登录并完成账号验证")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	src, err := io.ReadAll(r.Body)
	if err != nil {
		uploadError(w, http.StatusRequestEntityTooLarge, "预览内容不能超过 2 MiB")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]string{"html": mdToHTML(string(src))})
}
