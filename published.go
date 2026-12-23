package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"time"
	"unicode"

	"modernc.org/sqlite"
)

const visiblePost = "published=1 AND pending_review=0 AND deleted_at=''"
const postOrder = " ORDER BY created_at DESC,id DESC"
const cardColumns = `id,title,COALESCE(summary,''),COALESCE(category,'系统'),
 CASE WHEN trim(COALESCE(summary,''))='' THEN COALESCE(content,'') ELSE '' END,
 COALESCE(tags,''),COALESCE(created_at,''),COALESCE(author,'admin')`

func init() {
	// 沿用编辑器的分隔符和精确标签规则，避免「go」匹配「golang」。
	sqlite.MustRegisterDeterministicScalarFunction("blog_tag", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		raw, _ := args[0].(string)
		tag, _ := args[1].(string)
		if tagMatches(raw, tag) {
			return int64(1), nil
		}
		return int64(0), nil
	})
	sqlite.MustRegisterDeterministicScalarFunction("blog_lower", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		raw, _ := args[0].(string)
		return strings.ToLower(raw), nil
	})
}

type postPageResult struct {
	Posts              []Post
	Total, Page, Pages int
}

func searchLower(term string) string {
	if strings.IndexFunc(term, func(r rune) bool { return r > 127 && unicode.ToUpper(r) != unicode.ToLower(r) }) != -1 {
		return "blog_lower"
	}
	return "lower"
}

func postFilter(cat, tag string, terms []string) (string, []any) {
	where := visiblePost
	var args []any
	if cat != "" {
		where += " AND category=?"
		args = append(args, cat)
	}
	if tag != "" {
		where += " AND blog_tag(tags,?)=1"
		args = append(args, tagNorm(tag))
	}
	for _, term := range terms {
		// 用 instr 保留百分号和下划线的字面含义。非 ASCII 大小写由 Go 处理。
		lower := searchLower(term)
		where += " AND (instr(" + lower + "(title||' '||COALESCE(summary,'')||' '||COALESCE(tags,'')||' '||COALESCE(category,'')),?)>0 OR instr(" + lower + "(content),?)>0)"
		t := strings.ToLower(term)
		args = append(args, t, t)
	}
	return where, args
}

func queryCards(ctx context.Context, tx *sql.Tx, where string, args []any, limit, offset int) ([]Post, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+cardColumns+" FROM posts WHERE "+where+postOrder+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.Title, &p.Summary, &p.Category, &p.Content, &p.Tags, &p.CreatedAt, &p.Author); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (a *App) publishedPage(ctx context.Context, cat, tag string, terms []string, page, size int) (postPageResult, error) {
	label := "首页分页"
	if len(terms) > 0 {
		label = "文章搜索"
	} else if tag != "" {
		label = "标签筛选"
	} else if cat != "" {
		label = "分类筛选"
	}
	defer a.metrics.query(label, time.Now())
	var out postPageResult
	tx, err := a.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	where, args := postFilter(cat, tag, terms)
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM posts WHERE "+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	out.Pages = max(1, (out.Total+size-1)/size)
	out.Page = max(1, min(page, out.Pages))
	out.Posts, err = queryCards(ctx, tx, where, args, size, (out.Page-1)*size)
	return out, err
}

func (a *App) recentFeed(ctx context.Context) ([]Post, error) {
	defer a.metrics.query("RSS", time.Now())
	tx, err := a.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return queryCards(ctx, tx, visiblePost, nil, 20, 0)
}

func (a *App) neighborLinks(ctx context.Context, p *Post, lang string) string {
	defer a.metrics.query("相邻文章", time.Now())
	var adjacent []Post
	for i, clause := range []string{"> (?,?) ORDER BY created_at ASC,id ASC", "< (?,?)" + postOrder} {
		if i == 1 {
			adjacent = append(adjacent, Post{ID: p.ID})
		}
		var next Post
		if err := a.DB.QueryRowContext(ctx, "SELECT id,title FROM posts WHERE "+visiblePost+" AND (created_at,id) "+clause+" LIMIT 1", p.CreatedAt, p.ID).Scan(&next.ID, &next.Title); err == nil {
			adjacent = append(adjacent, next)
		}
	}
	return postNeighbors(adjacent, p.ID, lang)
}
