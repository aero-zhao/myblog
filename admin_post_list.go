package main

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// 状态统计基于账号的可见范围，分类统计叠加搜索和状态，最后才筛选所选分类。
type adminPostPage struct {
	postPageResult
	ByCategory                           map[string]int
	Visible, Published, Pending, Matches int
}

type categoryQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func countCategories(ctx context.Context, q categoryQuerier, where string, args ...any) (map[string]int, error) {
	rows, err := q.QueryContext(ctx, "SELECT COALESCE(category,'系统'),COUNT(*) FROM posts WHERE "+where+" GROUP BY COALESCE(category,'系统')", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]int{}
	for rows.Next() {
		var cat string
		var n int
		if err := rows.Scan(&cat, &n); err != nil {
			return nil, err
		}
		result[cat] = n
	}
	return result, rows.Err()
}

func (a *App) adminPostList(ctx context.Context, u *User, query, cat, status string, page, size int) (adminPostPage, error) {
	defer a.metrics.query("后台文章列表", time.Now())
	var out adminPostPage
	tx, err := a.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	where := "deleted_at=''"
	var args []any
	if u.Role != "admin" {
		where += " AND (author_id=? OR id IN (SELECT post_id FROM post_perms WHERE user_id=?))"
		args = append(args, u.ID, u.ID)
	}
	err = tx.QueryRowContext(ctx, "SELECT COUNT(*),COUNT(CASE WHEN COALESCE(published,1)=1 THEN 1 END),COUNT(CASE WHEN pending_review=1 THEN 1 END) FROM posts WHERE "+where, args...).Scan(&out.Visible, &out.Published, &out.Pending)
	if err != nil {
		return out, err
	}
	switch status {
	case "published":
		where += " AND COALESCE(published,1)=1"
	case "draft":
		where += " AND COALESCE(published,1)<>1"
	case "pending":
		where += " AND pending_review=1"
	}
	if query != "" {
		// 后台保留整句匹配，同时检索作者、原始 Markdown 和 HTML。
		where += ` AND instr(` + searchLower(query) + `(title||' '||COALESCE(summary,'')||' '||COALESCE(tags,'')||' '||COALESCE(category,'系统')||' '||COALESCE(author,'admin')||' '||COALESCE(content,'')||' '||COALESCE(content_md,'')),?)>0`
		args = append(args, strings.ToLower(query))
	}
	out.ByCategory, err = countCategories(ctx, tx, where, args...)
	if err != nil {
		return out, err
	}
	for _, n := range out.ByCategory {
		out.Matches += n
	}
	out.Total = out.Matches
	if cat != "" {
		where += " AND COALESCE(category,'系统')=?"
		args = append(args, cat)
		out.Total = out.ByCategory[cat]
	}
	out.Pages = max(1, (out.Total+size-1)/size)
	out.Page = max(1, min(out.Pages, page))
	rows, err := tx.QueryContext(ctx, `SELECT id,title,COALESCE(category,'系统'),COALESCE(published,1),COALESCE(pending_review,0),COALESCE(created_at,''),COALESCE(author_id,0),COALESCE(author,'admin') FROM posts WHERE `+where+postOrder+" LIMIT ? OFFSET ?", append(args, size, (out.Page-1)*size)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Title, &p.Category, &p.Published, &p.PendingReview, &p.CreatedAt, &p.AuthorID, &p.Author); err != nil {
			return out, err
		}
		out.Posts = append(out.Posts, p)
	}
	return out, rows.Err()
}
