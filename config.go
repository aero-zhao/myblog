package main

import (
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Addr           string
	BaseDir        string
	DBPath         string
	StaticDir      string
	UploadDir      string
	ThemesDir      string
	LogDir         string
	BackupDir      string
	Domain         string
	AllowedHosts   []string
	BehindProxy    bool
	Mode           string
	PublicURL      string
	PortFile       string
	PublicPortFile string
	NginxConf      string
	EnvFile        string
	ServiceName    string
	TLSCert        string
	TLSKey         string
	AutoTLS        bool
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	IdleTimeout    time.Duration
	MaxUploadSize  int64
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadConfig() Config {
	base := env("MYBLOG_BASE_DIR", mustAbs("."))
	mode := strings.ToLower(env("MYBLOG_MODE", ""))
	if mode != "direct" && mode != "nginx" {
		if env("MYBLOG_BEHIND_PROXY", "1") == "0" {
			mode = "direct"
		} else {
			mode = "nginx"
		}
	}
	addr := env("MYBLOG_ADDR", "127.0.0.1:8080")
	if mode == "direct" {
		// 纯 Go 版本由后台端口文件控制对外监听；文件优先于环境变量，便于后台改端口。
		if p := readPortFile(filepath.Join(base, "data", "port.conf")); p > 0 {
			addr = fmt.Sprintf("0.0.0.0:%d", p)
		}
	}
	domain := strings.TrimSpace(os.Getenv("MYBLOG_DOMAIN"))
	allowed := splitHosts(os.Getenv("MYBLOG_ALLOWED_HOSTS"))
	if domain != "" {
		allowed = append(allowed, domain, "www."+strings.TrimPrefix(domain, "www."))
	}
	allowed = uniqueHosts(allowed)
	if len(allowed) == 0 && domain == "" {
		// 未配置域名时允许本机/局域网访问，方便开发；生产请务必设置 MYBLOG_DOMAIN。
		allowed = []string{"localhost", "127.0.0.1", "::1"}
	}
	behindProxy := env("MYBLOG_BEHIND_PROXY", map[bool]string{true: "1", false: "0"}[mode == "nginx"]) == "1"
	return Config{
		Addr:           addr,
		BaseDir:        base,
		DBPath:         env("MYBLOG_DB", filepath.Join(base, "data", "blog.db")),
		StaticDir:      env("MYBLOG_STATIC", filepath.Join(base, "static")),
		UploadDir:      env("MYBLOG_UPLOADS", filepath.Join(base, "static", "uploads")),
		ThemesDir:      env("MYBLOG_THEMES", filepath.Join(base, "themes")),
		LogDir:         env("MYBLOG_LOG_DIR", filepath.Join(base, "logs")),
		BackupDir:      env("MYBLOG_BACKUP_DIR", filepath.Join(base, "backup")),
		Domain:         domain,
		AllowedHosts:   allowed,
		BehindProxy:    behindProxy,
		Mode:           mode,
		PublicURL:      strings.TrimRight(env("MYBLOG_PUBLIC_URL", ""), "/"),
		PortFile:       filepath.Join(base, "data", "port.conf"),
		PublicPortFile: filepath.Join(base, "data", "public_port.conf"),
		NginxConf:      env("MYBLOG_NGINX_CONF", "/etc/nginx/conf.d/myblog.conf"),
		EnvFile:        env("MYBLOG_ENV_FILE", filepath.Join(base, ".env")),
		ServiceName:    env("MYBLOG_SERVICE_NAME", "myblog"),
		TLSCert:        strings.TrimSpace(os.Getenv("MYBLOG_TLS_CERT")),
		TLSKey:         strings.TrimSpace(os.Getenv("MYBLOG_TLS_KEY")),
		AutoTLS:        env("MYBLOG_AUTOTLS", "0") == "1",
		ReadTimeout:    30 * time.Second,
		WriteTimeout:   60 * time.Second,
		IdleTimeout:    90 * time.Second,
		MaxUploadSize:  2 * 1024 * 1024,
	}
}

func mustAbs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

func splitHosts(raw string) []string {
	var out []string
	for _, s := range strings.Split(raw, ",") {
		s = strings.TrimSpace(strings.ToLower(s))
		s = strings.TrimSuffix(s, ".")
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func uniqueHosts(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, h := range in {
		h = strings.TrimSpace(strings.ToLower(h))
		h = strings.TrimSuffix(h, ".")
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}

func requestHost(r *http.Request) string {
	raw := r.Host
	if raw == "" {
		raw = r.Header.Get("X-Forwarded-Host")
		if i := strings.Index(raw, ","); i >= 0 {
			raw = raw[:i]
		}
	}
	raw = strings.TrimSpace(strings.ToLower(raw))
	if h, _, err := net.SplitHostPort(raw); err == nil {
		raw = h
	}
	return strings.TrimSuffix(raw, ".")
}

func hostAllowed(cfg Config, r *http.Request) bool {
	if len(cfg.AllowedHosts) == 0 {
		return true
	}
	h := requestHost(r)
	for _, a := range cfg.AllowedHosts {
		if h == a {
			return true
		}
	}
	// 允许健康检查直接访问回环地址，方便 systemd/监控。
	if h == "127.0.0.1" || h == "localhost" || h == "::1" {
		return true
	}
	return false
}

func clientIP(cfg Config, r *http.Request, st Settings) string {
	if cfg.BehindProxy && (st["trust_proxy"] == "1" || cfg.BehindProxy) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if i := strings.Index(xff, ","); i >= 0 {
				return strings.TrimSpace(xff[:i])
			}
			return strings.TrimSpace(xff)
		}
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			return strings.TrimSpace(xr)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func securityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
}

func (a *App) httpServer() *http.Server {
	return &http.Server{
		Addr:              a.Cfg.Addr,
		Handler:           a,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       a.Cfg.ReadTimeout,
		WriteTimeout:      a.Cfg.WriteTimeout,
		IdleTimeout:       a.Cfg.IdleTimeout,
	}
}

func (a *App) serve(srv *http.Server) error {
	if a.Cfg.TLSCert != "" && a.Cfg.TLSKey != "" {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		log.Printf("myblog listening on https://%s (direct TLS)", a.Cfg.Addr)
		return srv.ListenAndServeTLS(a.Cfg.TLSCert, a.Cfg.TLSKey)
	}
	if a.Cfg.AutoTLS {
		return fmt.Errorf("MYBLOG_AUTOTLS 需要配合域名与 80/443 端口；当前推荐 Nginx + acme.sh，详见 deploy/ssl/README.md")
	}
	log.Printf("myblog listening on http://%s, mode=%s, domain=%q, allowed_hosts=%v", a.Cfg.Addr, a.Cfg.Mode, a.Cfg.Domain, a.Cfg.AllowedHosts)
	return srv.ListenAndServe()
}
