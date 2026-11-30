package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type tagRule struct {
	Tag     string
	Pattern string
}

var (
	autoTagOnce sync.Once
	autoTagComp []struct {
		tag string
		re  *regexp.Regexp
	}
)

func compiledAutoTagRules() []struct {
	tag string
	re  *regexp.Regexp
} {
	autoTagOnce.Do(func() {
		for _, r := range autoTagRules {
			re, err := regexp.Compile("(?i)" + r.Pattern)
			if err == nil {
				autoTagComp = append(autoTagComp, struct {
					tag string
					re  *regexp.Regexp
				}{r.Tag, re})
			}
		}
	})
	return autoTagComp
}

func suggestTags(title, summary, content, category string, limit int) []string {
	if limit < 1 {
		limit = 4
	}
	body := content
	if len([]rune(body)) > 9000 {
		body = string([]rune(body)[:9000])
	}
	type scoredTag struct {
		tag   string
		score int
		nt    int
	}
	var scored []scoredTag
	seen := map[string]bool{}
	for _, r := range compiledAutoTagRules() {
		key := tagNorm(r.tag)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		nt := len(r.re.FindAllString(title, -1))
		ns := 0
		if summary != "" {
			ns = len(r.re.FindAllString(summary, -1))
		}
		nb := 0
		if body != "" {
			nb = len(r.re.FindAllString(body, -1))
			if nb > 2 {
				nb = 2
			}
		}
		if nt == 0 && ns == 0 {
			continue
		}
		score := nt*10 + ns*2
		if nt == 0 {
			score += nb
		}
		scored = append(scored, scoredTag{r.tag, score, nt})
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].nt != scored[j].nt {
			return scored[i].nt > scored[j].nt
		}
		if len(scored[i].tag) != len(scored[j].tag) {
			return len(scored[i].tag) > len(scored[j].tag)
		}
		return scored[i].tag < scored[j].tag
	})
	var out []string
	for _, s := range scored {
		if len(out) >= limit {
			break
		}
		dup := false
		for _, x := range out {
			if tagNorm(x) == tagNorm(s.tag) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, s.tag)
		}
	}
	if len(out) < 2 && category != "" {
		dup := false
		for _, x := range out {
			if tagNorm(x) == tagNorm(category) {
				dup = true
			}
		}
		if !dup {
			out = append(out, category)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func autoTagPosts(a *App, apply bool, target int) (int, int, string, error) {
	rows, err := a.DB.Query("SELECT id,title,COALESCE(summary,''),COALESCE(content,''),COALESCE(category,''),COALESCE(tags,'') FROM posts WHERE deleted_at='' ORDER BY id")
	if err != nil {
		return 0, 0, "", err
	}
	defer rows.Close()
	type change struct {
		id   int64
		tags []string
	}
	var changes []change
	for rows.Next() {
		var id int64
		var title, summary, content, category, tags string
		if err := rows.Scan(&id, &title, &summary, &content, &category, &tags); err != nil {
			continue
		}
		if len(tagList(tags)) > 0 {
			continue
		}
		add := suggestTags(title, summary, content, category, target)
		if len(add) > 0 {
			changes = append(changes, change{id, add})
		}
	}
	if !apply || len(changes) == 0 {
		added := 0
		for _, c := range changes {
			added += len(c.tags)
		}
		return len(changes), added, "", nil
	}
	if err := os.MkdirAll(a.Cfg.BackupDir, 0o755); err != nil {
		return 0, 0, "", err
	}
	snap := filepath.Join(a.Cfg.BackupDir, "blog-before-autotag-"+time.Now().Format("20060102-150405")+".db")
	if _, err := a.DB.Exec("VACUUM INTO ?", snap); err != nil {
		return 0, 0, "", fmt.Errorf("自动标签快照失败：%w", err)
	}
	tx, err := a.DB.Begin()
	if err != nil {
		return 0, 0, "", err
	}
	added := 0
	for _, c := range changes {
		if _, err := tx.Exec("UPDATE posts SET tags=? WHERE id=?", strings.Join(c.tags, ","), c.id); err != nil {
			_ = tx.Rollback()
			return 0, 0, "", err
		}
		added += len(c.tags)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, "", err
	}
	invalidateSiteSummary(a.DB)
	return len(changes), added, filepath.Base(snap), nil
}

func (a *App) adminAutotag(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	changed, added, snap, err := autoTagPosts(a, true, 4)
	if err != nil {
		log.Printf("自动标签失败：%v", err)
		http.Redirect(w, r, "/admin?msg="+urlq("自动标签失败："+err.Error()), http.StatusSeeOther)
		return
	}
	msg := "没有需要补标签的文章（已有标签文章不覆盖）"
	if changed > 0 {
		msg = fmt.Sprintf("按内容补标签完成：%d 篇有更新，新增 %d 个标签，快照 %s", changed, added, snap)
	}
	log.Printf("自动补标签：%s", msg)
	http.Redirect(w, r, "/admin?msg="+urlq(msg), http.StatusSeeOther)
}
