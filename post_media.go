package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// 文件大小和请求体上限分开计算，Nginx 配置生成时复用这些限制。
const (
	maxPostImage       = 12 << 20
	maxPostVideo       = 300 << 20
	maxMusicUpload     = 20 << 20
	maxPostsImport     = 50 << 20
	uploadFormOverhead = 2 << 20 // multipart 字段和边界单独预留，不计入文件上限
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
	if _, next := loginState(a, r); next != "" {
		if next == "/admin/login" {
			uploadError(w, http.StatusUnauthorized, "登录已过期，请重新登录后再上传")
		} else {
			uploadError(w, http.StatusForbidden, "请先在后台完成改密或双因素验证设置")
		}
		return
	}
	if r.Method != http.MethodPost {
		uploadError(w, http.StatusMethodNotAllowed, "只接受 POST")
		return
	}
	transferDeadline(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxPostVideo+uploadFormOverhead)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			uploadError(w, http.StatusRequestEntityTooLarge, "视频超过 300MB 上限")
		} else {
			uploadError(w, http.StatusBadRequest, "上传内容不完整或格式错误")
		}
		return
	}
	f, h, err := r.FormFile("file")
	if err != nil {
		uploadError(w, http.StatusBadRequest, "请选择要上传的文件")
		return
	}
	defer f.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		uploadError(w, http.StatusBadRequest, "无法读取媒体文件")
		return
	}
	head = head[:n]

	kind, ext := "", ""
	if e := imageExt(head); e != "" {
		kind, ext = "image", e
	} else if e := videoExt(head); e != "" {
		kind, ext = "video", e
	}
	if kind == "" {
		uploadError(w, http.StatusBadRequest, "只支持 PNG / JPG / GIF / WebP 图片与 MP4 / MOV / WebM 视频")
		return
	}
	if kind == "video" && h.Size > maxPostVideo {
		uploadError(w, http.StatusRequestEntityTooLarge, "视频超过 300MB，先压缩或传外链（B 站、YouTube）")
		return
	}
	if kind == "image" && h.Size > maxPostImage {
		uploadError(w, http.StatusRequestEntityTooLarge, "图片超过 12MB，先压缩一下再传")
		return
	}
	name, err := a.storeUpload(f, "post-", ext, h.Size)
	if err != nil {
		uploadError(w, http.StatusInternalServerError, "保存媒体文件失败，请检查存储空间")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":   true,
		"url":  "/static/uploads/" + name,
		"kind": kind,
		"name": h.Filename,
		"size": h.Size,
	})
}

// 文件已读过头部以识别类型，回到开头后统一写入。备份或清理不能读取半成品。
func (a *App) storeUpload(f io.ReadSeeker, prefix, ext string, size int64) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	a.filesMu.RLock()
	defer a.filesMu.RUnlock()
	if err := os.MkdirAll(a.Cfg.UploadDir, 0755); err != nil {
		return "", err
	}
	out, err := os.CreateTemp(a.Cfg.UploadDir, prefix+"*."+ext)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, f)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		_ = os.Remove(out.Name())
		return "", err
	}
	return filepath.Base(out.Name()), nil
}

func uploadError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
}
