package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type exportLink struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Code     string `json:"code"`
	Note     string `json:"note"`
	Sort     int    `json:"sort"`
	Enabled  int    `json:"enabled"`
}

type exportPost struct {
	Title         string       `json:"title"`
	Summary       string       `json:"summary"`
	Category      string       `json:"category"`
	Content       string       `json:"content"`
	ContentMD     string       `json:"content_md,omitempty"`
	ContentFormat string       `json:"content_format,omitempty"`
	Tags          string       `json:"tags"`
	Published     int          `json:"published"`
	PendingReview int          `json:"pending_review,omitempty"`
	CreatedAt     string       `json:"created_at"`
	UpdatedAt     string       `json:"updated_at"`
	Author        string       `json:"author"`
	Links         []exportLink `json:"links"`
}

type exportDoc struct {
	Version  string       `json:"version"`
	Exported string       `json:"exported_at"`
	Posts    []exportPost `json:"posts"`
}

func exportPosts(db *sql.DB) ([]byte, error) {
	// 两次查询共享同一份快照，不在遍历文章时为每篇再占用一个连接。
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id,title,COALESCE(summary,''),COALESCE(category,'系统'),COALESCE(content,''),COALESCE(content_md,''),COALESCE(content_format,'md'),COALESCE(tags,''),COALESCE(published,1),COALESCE(pending_review,0),COALESCE(created_at,''),COALESCE(updated_at,''),COALESCE(author,'admin') FROM posts WHERE deleted_at='' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []exportPost
	byID := make(map[int64]int)
	for rows.Next() {
		var id int64
		var p exportPost
		if err := rows.Scan(&id, &p.Title, &p.Summary, &p.Category, &p.Content, &p.ContentMD, &p.ContentFormat, &p.Tags, &p.Published, &p.PendingReview, &p.CreatedAt, &p.UpdatedAt, &p.Author); err != nil {
			return nil, err
		}
		byID[id] = len(posts)
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	links, err := tx.Query(`SELECT post_id,name,COALESCE(provider,''),COALESCE(url,''),COALESCE(code,''),COALESCE(note,''),COALESCE(sort,0),COALESCE(enabled,1) FROM links ORDER BY post_id,sort,id`)
	if err != nil {
		return nil, err
	}
	defer links.Close()
	for links.Next() {
		var id int64
		var link exportLink
		if err := links.Scan(&id, &link.Name, &link.Provider, &link.URL, &link.Code, &link.Note, &link.Sort, &link.Enabled); err != nil {
			return nil, err
		}
		if i, ok := byID[id]; ok {
			posts[i].Links = append(posts[i].Links, link)
		}
	}
	if err := links.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	doc := exportDoc{Version: appVersion, Exported: time.Now().Format("2006-01-02 15:04:05"), Posts: posts}
	return json.MarshalIndent(doc, "", " ")
}

func importPostsData(db *sql.DB, data []byte, uid int64, author string) error {
	var doc exportDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		// 兼容直接是数组的旧格式
		var arr []exportPost
		if err2 := json.Unmarshal(data, &arr); err2 != nil {
			return err
		}
		doc.Posts = arr
	}
	if len(doc.Posts) == 0 {
		return errors.New("没有可导入的文章")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range doc.Posts {
		if p.Title == "" {
			continue
		}
		if p.CreatedAt == "" {
			p.CreatedAt = nowStr()
		}
		var exists int
		if err := tx.QueryRow("SELECT COUNT(*) FROM posts WHERE title=? AND created_at=? AND deleted_at=''", p.Title, p.CreatedAt).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		if p.Category == "" {
			p.Category = "系统"
		}
		contentHTML := p.Content
		contentMD := p.ContentMD
		format := p.ContentFormat
		if format != "html" {
			format = "md"
		}
		if format == "md" {
			if contentMD == "" {
				contentMD = p.Content
			}
			contentHTML = mdToHTML(contentMD)
		}
		res, err := tx.Exec("INSERT INTO posts(title,summary,category,content,content_md,content_format,tags,published,pending_review,created_at,updated_at,author_id,author) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)",
			p.Title, p.Summary, p.Category, contentHTML, contentMD, format, p.Tags, p.Published, p.PendingReview, p.CreatedAt, firstNonEmpty(p.UpdatedAt, p.CreatedAt), uid, author)
		if err != nil {
			return err
		}
		pid, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, l := range p.Links {
			if _, err := tx.Exec("INSERT INTO links(post_id,name,provider,url,code,note,sort,enabled) VALUES(?,?,?,?,?,?,?,?)",
				pid, l.Name, l.Provider, l.URL, l.Code, l.Note, l.Sort, l.Enabled); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
