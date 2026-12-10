package main

import (
	"database/sql"
	"strconv"
	"strings"
)

// 评论状态：待审核、已通过、垃圾（驳回但保留记录，便于误判时找回）。
const (
	commentPending  = "pending"
	commentApproved = "approved"
	commentSpam     = "spam"
)

func normalizeCommentStatus(s string) string {
	switch s {
	case commentApproved, commentSpam, commentPending:
		return s
	}
	return commentPending
}

func commentStatusLabel(lang, s string) string {
	switch normalizeCommentStatus(s) {
	case commentApproved:
		return tr(lang, "已通过", "Approved")
	case commentSpam:
		return tr(lang, "已驳回", "Rejected")
	}
	return tr(lang, "待审核", "Pending")
}

// commentCount 返回一篇文章已通过的评论数。
func commentCount(db *sql.DB, postID int64) int {
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM comments WHERE post_id=? AND status='approved' AND (parent_id=0 OR EXISTS (SELECT 1 FROM comments root WHERE root.id=comments.parent_id AND root.post_id=comments.post_id AND root.status='approved'))", postID).Scan(&n)
	return n
}

// commentCountMap 一次取多篇文章的评论数，用于列表页角标。
func commentCountMap(db *sql.DB, ids []int64) map[int64]int {
	out := map[int64]int{}
	if len(ids) == 0 {
		return out
	}
	var b strings.Builder
	b.WriteString("SELECT post_id,COUNT(*) FROM comments WHERE status='approved' AND (parent_id=0 OR EXISTS (SELECT 1 FROM comments root WHERE root.id=comments.parent_id AND root.post_id=comments.post_id AND root.status='approved')) AND post_id IN (")
	for i, id := range ids {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	b.WriteString(") GROUP BY post_id")
	rows, err := db.Query(b.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var n int
		if rows.Scan(&pid, &n) == nil {
			out[pid] = n
		}
	}
	return out
}

func pendingCommentCount(db *sql.DB) int {
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM comments WHERE status='pending'").Scan(&n)
	return n
}

// approvedComments 取一篇已发布文章下所有通过的评论，按时间正序，便于组装一层回复。
func approvedComments(db *sql.DB, postID int64) []Comment {
	rows, err := db.Query("SELECT id,post_id,parent_id,name,content,ip_region,created_at FROM comments WHERE post_id=? AND status='approved' AND (parent_id=0 OR EXISTS (SELECT 1 FROM comments root WHERE root.id=comments.parent_id AND root.post_id=comments.post_id AND root.status='approved')) ORDER BY id ASC LIMIT 500", postID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Comment
	for rows.Next() {
		var c Comment
		if rows.Scan(&c.ID, &c.PostID, &c.ParentID, &c.Name, &c.Content, &c.IPRegion, &c.CreatedAt) == nil {
			out = append(out, c)
		}
	}
	return out
}

// resolveCommentParent 校验回复目标并归一到顶层评论（只支持一层嵌套）。
// 目标不存在或不属于这篇文章时返回 false。
func resolveCommentParent(db *sql.DB, postID, parentID int64) (int64, bool) {
	if parentID <= 0 {
		return 0, true
	}
	var pid, ppid int64
	var status string
	if err := db.QueryRow("SELECT post_id,parent_id,status FROM comments WHERE id=?", parentID).Scan(&pid, &ppid, &status); err != nil {
		return 0, false
	}
	if pid != postID || status != commentApproved {
		return 0, false
	}
	if ppid != 0 {
		// 二级回复归到顶层时，顶层本身也必须是这篇文章的已通过评论。
		var rootPost int64
		var rootStatus string
		if err := db.QueryRow("SELECT post_id,status FROM comments WHERE id=?", ppid).Scan(&rootPost, &rootStatus); err != nil || rootPost != postID || rootStatus != commentApproved {
			return 0, false
		}
		return ppid, true
	}
	return parentID, true
}

// commentTextPlain 去掉控制字符与超长空行，正文按纯文本保存，输出时统一转义。
func commentTextPlain(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	blank := 0
	for _, r := range s {
		if r == '\n' {
			blank++
			if blank > 2 {
				continue
			}
		} else {
			blank = 0
		}
		if r == '\t' {
			r = ' '
		}
		if r < 32 && r != '\n' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
