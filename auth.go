package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type AuthStore struct {
	DB  *sql.DB
	Cfg Config
	mu  sync.Mutex
}

func newAuth(db *sql.DB, cfg Config) *AuthStore {
	return &AuthStore{DB: db, Cfg: cfg}
}

func sessionTTL(st Settings) int {
	n, _ := strconv.Atoi(st["session_ttl"])
	if n < 5 {
		n = 720
	}
	if n > 10080 {
		n = 10080
	}
	return n * 60
}

func sessionIdle(st Settings) int {
	n, _ := strconv.Atoi(st["session_idle"])
	if n < 0 {
		n = 0
	}
	return n * 60
}

func randSID() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *AuthStore) current(r *http.Request) (*User, bool) {
	c, err := r.Cookie("sid")
	if err != nil || c.Value == "" {
		return nil, false
	}
	st := getSettings(a.DB)
	var uid int64
	var created, last float64
	err = a.DB.QueryRow(`SELECT uid,created_at,last_at FROM sessions WHERE sid=?`, c.Value).Scan(&uid, &created, &last)
	if err != nil {
		return nil, false
	}
	now := float64(time.Now().Unix())
	if created+float64(sessionTTL(st)) < now {
		_, _ = a.DB.Exec("DELETE FROM sessions WHERE sid=?", c.Value)
		return nil, false
	}
	if idle := sessionIdle(st); idle > 0 && last+float64(idle) < now {
		_, _ = a.DB.Exec("DELETE FROM sessions WHERE sid=?", c.Value)
		return nil, false
	}
	u, err := getUserByID(a.DB, uid)
	if err != nil || u.Enabled != 1 {
		return nil, false
	}
	_, _ = a.DB.Exec("UPDATE sessions SET last_at=? WHERE sid=?", now, c.Value)
	return u, true
}

func getUserByID(db *sql.DB, id int64) (*User, error) {
	var u User
	err := db.QueryRow(`SELECT id,username,password,COALESCE(realname,''),COALESCE(role,'editor'),COALESCE(enabled,0),COALESCE(need_review,0),COALESCE(group_id,0),COALESCE(created_at,''),COALESCE(last_login,''),COALESCE(failed_count,0),COALESCE(locked_until,0) FROM users WHERE id=?`, id).
		Scan(&u.ID, &u.Username, &u.Password, &u.Realname, &u.Role, &u.Enabled, &u.NeedReview, &u.GroupID, &u.CreatedAt, &u.LastLogin, &u.FailedCount, &u.LockedUntil)
	return &u, err
}

func getUserByName(db *sql.DB, name string) (*User, error) {
	var u User
	err := db.QueryRow(`SELECT id,username,password,COALESCE(realname,''),COALESCE(role,'editor'),COALESCE(enabled,0),COALESCE(need_review,0),COALESCE(group_id,0),COALESCE(created_at,''),COALESCE(last_login,''),COALESCE(failed_count,0),COALESCE(locked_until,0) FROM users WHERE username=?`, name).
		Scan(&u.ID, &u.Username, &u.Password, &u.Realname, &u.Role, &u.Enabled, &u.NeedReview, &u.GroupID, &u.CreatedAt, &u.LastLogin, &u.FailedCount, &u.LockedUntil)
	return &u, err
}

func (a *AuthStore) login(w http.ResponseWriter, r *http.Request, username, password string) (redirect string) {
	st := getSettings(a.DB)
	u, err := getUserByName(a.DB, strings.TrimSpace(username))
	if err != nil {
		return "/admin/login?err=1"
	}
	now := time.Now().Unix()
	if u.LockedUntil > now {
		mins := (u.LockedUntil - now + 59) / 60
		return "/admin/login?err=3&min=" + strconv.FormatInt(mins, 10)
	}
	if u.Enabled != 1 {
		return "/admin/login?err=2"
	}
	if u.Password != hashPW(password) {
		maxFail, _ := strconv.Atoi(st["login_max_fail"])
		if maxFail < 1 {
			maxFail = 5
		}
		lockMin, _ := strconv.Atoi(st["login_lock_minutes"])
		if lockMin < 1 {
			lockMin = 30
		}
		fc := u.FailedCount + 1
		if fc >= maxFail {
			until := now + int64(lockMin*60)
			_, _ = a.DB.Exec("UPDATE users SET failed_count=0,locked_until=? WHERE id=?", until, u.ID)
			return "/admin/login?err=3&min=" + strconv.Itoa(lockMin)
		}
		_, _ = a.DB.Exec("UPDATE users SET failed_count=? WHERE id=?", fc, u.ID)
		return "/admin/login?err=1"
	}
	sid := randSID()
	nowf := float64(now)
	_, _ = a.DB.Exec(`INSERT INTO sessions(sid,uid,username,role,created_at,last_at,ip,ua) VALUES(?,?,?,?,?,?,?,?)`,
		sid, u.ID, u.Username, u.Role, nowf, nowf, r.RemoteAddr, truncate(r.UserAgent(), 120))
	_, _ = a.DB.Exec("UPDATE users SET last_login=?,failed_count=0,locked_until=0 WHERE id=?", nowStr(), u.ID)
	ttl := sessionTTL(st)
	secure := r.TLS != nil || (a.Cfg.BehindProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
	http.SetCookie(w, &http.Cookie{
		Name:     "sid",
		Value:    sid,
		Path:     "/",
		MaxAge:   ttl,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	return "/admin"
}

func (a *AuthStore) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("sid"); err == nil {
		_, _ = a.DB.Exec("DELETE FROM sessions WHERE sid=?", c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "sid", Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

func (a *AuthStore) dropUser(uid int64) {
	_, _ = a.DB.Exec("DELETE FROM sessions WHERE uid=?", uid)
}

func requireLogin(a *App, w http.ResponseWriter, r *http.Request) (*User, bool) {
	u, ok := a.Auth.current(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return nil, false
	}
	return u, true
}

func requireAdmin(a *App, w http.ResponseWriter, r *http.Request) (*User, bool) {
	u, ok := requireLogin(a, w, r)
	if !ok {
		return nil, false
	}
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return nil, false
	}
	return u, true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func (a *App) canEditPost(u *User, p *Post) bool {
	if u == nil || p == nil {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	if p.AuthorID == u.ID {
		return true
	}
	var n int
	_ = a.DB.QueryRow("SELECT COUNT(*) FROM post_perms WHERE post_id=? AND user_id=?", p.ID, u.ID).Scan(&n)
	return n > 0
}
