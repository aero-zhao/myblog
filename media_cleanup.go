package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 仅操作上传目录第一层的普通媒体文件。正文中的草稿、待审核文章及回收站也保留引用。
var mediaFilename = regexp.MustCompile(`(?i)[a-z0-9_-][a-z0-9._-]*\.(?:png|jpe?g|gif|webp|mp4|mov|webm|mp3|wav|flac|m4a|ogg)\b`)

func managedMedia(name string) bool {
	return name != "" && filepath.IsLocal(name) && filepath.Base(name) == name && !strings.Contains(name, "..") && mediaFilename.FindString(name) == name
}

func mediaReferences(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `
 SELECT content FROM posts UNION ALL SELECT content_md FROM posts UNION ALL SELECT summary FROM posts
 UNION ALL SELECT value FROM settings UNION ALL SELECT url FROM links UNION ALL SELECT note FROM links
 UNION ALL SELECT logo FROM friends UNION ALL SELECT url FROM friends UNION ALL SELECT logo FROM link_apps
 UNION ALL SELECT url FROM link_apps UNION ALL SELECT content FROM guestbook UNION ALL SELECT content FROM feedback
 UNION ALL SELECT content FROM comments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := map[string]bool{}
	for rows.Next() {
		var text sql.NullString
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		s := html.UnescapeString(text.String)
		if strings.Contains(s, "%") {
			if decoded, err := url.PathUnescape(s); err == nil {
				s = decoded
			}
		}
		for _, name := range mediaFilename.FindAllString(s, -1) {
			refs[strings.ToLower(name)] = true
		}
	}
	return refs, rows.Err()
}

func (a *App) mediaTrash() string { return filepath.Join(a.Cfg.BaseDir, "data", "media-trash") }

func (a *App) adminMediaFiles(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	refs, err := mediaReferences(r.Context(), a.DB)
	if err != nil {
		http.Error(w, "引用检测失败", 500)
		return
	}
	var b strings.Builder
	b.WriteString(`<section class="panel"><h2>上传文件清理</h2><p class="meta">扫描已保存文章（含草稿和回收站）、设置、链接和互动内容。浏览器草稿、外部链接和自定义样式可能仍在使用这些文件，请核对后选择。移入回收站后原地址将无法访问，恢复可重新启用。永久删除后释放空间。</p><a href="/admin/backup">返回备份与迁移</a></section>`)
	for i, dir := range []string{a.Cfg.UploadDir, a.mediaTrash()} {
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			http.Error(w, "读取媒体目录失败", 500)
			return
		}
		title := "未检测到站内引用"
		if i == 1 {
			title = "媒体回收站"
		}
		var total int64
		count := 0
		b.WriteString(`<section class="panel"><h2>` + title + `</h2><form method="post" action="/admin/media" class="form"><div style="max-height:24rem;overflow:auto">`)
		for _, e := range entries {
			name := e.Name()
			if !managedMedia(name) || !e.Type().IsRegular() {
				continue
			}
			used := refs[strings.ToLower(name)]
			if i == 0 && used {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			total += info.Size()
			count++
			label := esc(name)
			if i == 0 {
				label = `<a href="/static/uploads/` + esc(name) + `" target="_blank" rel="noopener">` + label + `</a>`
			} else if used {
				label += "（已重新引用，建议恢复）"
			}
			fmt.Fprintf(&b, `<label class="chk"><input type="checkbox" name="file" value="%s">%s · %s · %s</label>`, esc(name), label, humanSize(info.Size()), info.ModTime().Format("2006-01-02"))
		}
		fmt.Fprintf(&b, `</div><p class="meta">%d 个文件 · %s</p>`, count, humanSize(total))
		if count > 0 && i == 0 {
			b.WriteString(`<button class="btn" name="action" value="trash" onclick="return confirm('确认移入媒体回收站？')">移入回收站</button>`)
		}
		if count > 0 && i == 1 {
			b.WriteString(`<div class="formrow"><button class="btn" name="action" value="restore">恢复所选</button><button class="btn danger" name="action" value="purge" onclick="return confirm('永久删除选中的文件？操作无法撤销。')">永久删除所选</button></div>`)
		}
		b.WriteString(`</form></section>`)
	}
	a.renderAdmin(w, r, u, "上传文件清理", "检测未使用的图片、音频和视频", "backup", b.String(), r.URL.Query().Get("msg"))
}

func (a *App) changeMedia(ctx context.Context, action string, names []string) (int, error) {
	if len(names) == 0 {
		return 0, errors.New("请先选择文件")
	}
	a.filesMu.Lock()
	defer a.filesMu.Unlock()
	src, dst := a.Cfg.UploadDir, a.mediaTrash()
	if action == "restore" || action == "purge" {
		src, dst = dst, src
	} else if action != "trash" {
		return 0, errors.New("不支持的操作")
	}
	if a.Cfg.BaseDir == "" || a.Cfg.UploadDir == "" || filepath.Clean(src) == filepath.Clean(dst) {
		return 0, errors.New("目录配置无效")
	}
	if action != "purge" {
		if err := os.MkdirAll(dst, 0700); err != nil {
			return 0, err
		}
	}
	refs, err := mediaReferences(ctx, a.DB)
	if err != nil {
		return 0, errors.New("无法复核引用，已停止清理")
	}
	done := 0
	for _, name := range names {
		if !managedMedia(name) || action != "restore" && refs[strings.ToLower(name)] {
			continue
		}
		file := filepath.Join(src, name)
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if action == "purge" {
			err = os.Remove(file)
		} else {
			to := filepath.Join(dst, name)
			if _, statErr := os.Lstat(to); !os.IsNotExist(statErr) {
				continue
			}
			err = os.Rename(file, to)
		}
		if err != nil {
			return done, fmt.Errorf("无法处理 %s", name)
		}
		done++
	}
	return done, nil
}
func (a *App) mediaAction(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Error(w, "需要管理员权限", 403)
		return
	}
	names := r.PostForm["file"]
	n, err := a.changeMedia(r.Context(), r.PostForm.Get("action"), names)
	msg := fmt.Sprintf("已处理 %d 个，跳过 %d 个", n, len(names)-n)
	if err != nil {
		msg += "，" + err.Error()
	}
	http.Redirect(w, r, "/admin/media?msg="+urlq(msg), http.StatusSeeOther)
}
