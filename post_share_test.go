package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestPostSharingPanelAndVisibility(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "post-share.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO users(id,username,password,realname,role,enabled) VALUES(101,'author','x','作者','editor',1),(102,'editor1','x','编辑一','editor',1),(103,'editor2','x','编辑二','editor',1)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO posts(id,title,author_id,author) VALUES(501,'共享测试',101,'author')"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO post_perms(post_id,user_id,granted_by,created_at) VALUES(501,102,101,'2026-12-03 11:00')"); err != nil {
		t.Fatal(err)
	}

	shared := sharedPostIDs(db, 102)
	if !shared[501] {
		t.Fatalf("editor1 should see the shared post")
	}
	if sharedPostIDs(db, 103)[501] {
		t.Fatalf("editor2 should not see a post shared with editor1")
	}

	author := &User{ID: 101, Username: "author", Role: "editor"}
	post := &Post{ID: 501, AuthorID: 101, Author: "author"}
	page := (&App{DB: db}).postShareHTML(post, author, "en")
	for _, want := range []string{"Shared editing", "editor1", "Revoke", "Add grant", "editor2"} {
		if !strings.Contains(page, want) {
			t.Fatalf("author share panel missing %q: %s", want, page)
		}
	}

	grantee := &User{ID: 102, Username: "editor1", Role: "editor"}
	page = (&App{DB: db}).postShareHTML(post, grantee, "en")
	if strings.Contains(page, "Add grant") || strings.Contains(page, `name="act" value="del"`) {
		t.Fatalf("grantee must not be able to add or revoke grants: %s", page)
	}
	if !strings.Contains(page, "Only the author or an admin") {
		t.Fatalf("grantee should see the read-only notice: %s", page)
	}
}

func TestGrantPostRevokeWorksForDisabledAccount(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "revoke.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := initDB(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO users(id,username,password,role,enabled) VALUES(101,'author','x','editor',1),(102,'editor1','x','editor',0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO posts(id,title,author_id,author) VALUES(501,'共享测试',101,'author')"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO post_perms(post_id,user_id,granted_by) VALUES(501,102,101)"); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"act": {"del"}, "back": {"post"}, "post_id": {"501"}, "user_id": {"102"}}
	r := httptest.NewRequest(http.MethodPost, "/admin/post/grant", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	(&App{DB: db}).grantPost(w, r, &User{ID: 101, Username: "author", Role: "editor"})
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "id=501") {
		t.Fatalf("revoke should return to the post editor: code=%d location=%q", w.Code, w.Header().Get("Location"))
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM post_perms WHERE post_id=501 AND user_id=102").Scan(&count); err != nil || count != 0 {
		t.Fatalf("grant was not revoked: count=%d err=%v", count, err)
	}
}
