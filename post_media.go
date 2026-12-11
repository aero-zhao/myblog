package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// 正文媒体上传：图片与视频分开限流，视频给到 300MB，够放一段两三分钟的录屏。
const (
	maxPostImage = 12 << 20
	maxPostVideo = 300 << 20
)

// videoExt 只看文件头，不信任扩展名：mp4/mov 的 ftyp、webm 的 EBML 头。
func videoExt(data []byte) string {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		if string(data[8:12]) == "qt  " {
			return "mov"
		}
		return "mp4"
	}
	if len(data) >= 4 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3 {
		return "webm"
	}
	return ""
}

// adminPostUpload 供正文编辑器的小工具条调用：收一个 file 字段，落盘到 uploads，回 JSON。
func (a *App) adminPostUpload(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireLogin(a, w, r); !ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"ok":false,"error":"登录已过期，请重新登录后再上传"}`)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusMethodNotAllowed)
		io.WriteString(w, `{"ok":false,"error":"只接受 POST"}`)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPostVideo+(2<<20))
	f, h, err := r.FormFile("file")
	if err != nil {
		writeJSONError(w, "没有拿到文件，或文件超过 300MB 上限")
		return
	}
	defer f.Close()

	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	head = head[:n]

	kind, ext := "", ""
	if e := imageExt(head); e != "" {
		kind, ext = "image", e
	} else if e := videoExt(head); e != "" {
		kind, ext = "video", e
	}
	if kind == "" {
		writeJSONError(w, "只支持 PNG / JPG / GIF / WebP 图片与 MP4 / MOV / WebM 视频")
		return
	}
	limit := int64(maxPostImage)
	if kind == "video" {
		limit = maxPostVideo
	}
	if h.Size > limit {
		if kind == "video" {
			writeJSONError(w, "视频超过 300MB，先压缩或传外链（B 站、YouTube）")
		} else {
			writeJSONError(w, "图片超过 12MB，先压缩一下再传")
		}
		return
	}
	if err := os.MkdirAll(a.Cfg.UploadDir, 0o755); err != nil {
		writeJSONError(w, "上传目录不可写")
		return
	}
	now := time.Now()
	name := fmt.Sprintf("post-%s-%d.%s", now.Format("20060102-150405"), now.UnixNano()%10000, ext)
	full := filepath.Join(a.Cfg.UploadDir, name)
	out, err := os.Create(full)
	if err != nil {
		writeJSONError(w, "写入文件失败")
		return
	}
	if _, err := out.Write(head); err != nil {
		out.Close()
		os.Remove(full)
		writeJSONError(w, "写入文件失败")
		return
	}
	written, err := io.Copy(out, f)
	cerr := out.Close()
	if err != nil || cerr != nil {
		os.Remove(full)
		writeJSONError(w, "保存文件中断，请重试")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":   true,
		"url":  "/static/uploads/" + name,
		"kind": kind,
		"name": h.Filename,
		"size": written + int64(n),
	})
}

func writeJSONError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
}
