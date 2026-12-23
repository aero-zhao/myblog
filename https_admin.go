package main

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAcmeBin    = "/root/.acme.sh/acme.sh"
	defaultAcmeServer = "letsencrypt"
	defaultAcmeRoot   = "/var/www/acme"
	defaultCertDir    = "/etc/nginx/ssl"
)

var (
	sslListenRE     = regexp.MustCompile(`(?m)^\s*listen\s+[^;]*\b443\b[^;]*\bssl\b`)
	forceRedirectRE = regexp.MustCompile(`(?m)^\s*return\s+301\s+https://`)
)

type httpsCertInfo struct {
	Path     string
	KeyPath  string
	Exists   bool
	Subject  string
	Issuer   string
	NotAfter time.Time
	DaysLeft int
	DNS      []string
	Err      string
}

type httpsStatus struct {
	Domain     string
	ConfPath   string
	ConfExists bool
	SSLEnabled bool
	ForceHTTPS bool
	AcmeBin    string
	AcmeOK     bool
	AcmeServer string
	AcmeRoot   string
	CertDir    string
	Cert       httpsCertInfo
	CronOK     bool
	CronLine   string
	Port443    string
	Port80     string
	Upstream   string
}

func certBaseDir(st Settings) string {
	return strings.TrimRight(firstNonEmpty(st["https_cert_dir"], defaultCertDir), "/")
}

func certPaths(st Settings, cfg Config) (certDir, cert, key string) {
	domain := strings.TrimPrefix(cfg.Domain, "www.")
	if domain == "" {
		domain = "localhost"
	}
	dir := path.Join(certBaseDir(st), domain)
	return dir, path.Join(dir, "fullchain.pem"), path.Join(dir, "privkey.pem")
}

func parseLeafCert(path string) (httpsCertInfo, error) {
	info := httpsCertInfo{Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	var lastErr error
	for {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			lastErr = err
			continue
		}
		info.Exists = true
		info.Subject = cert.Subject.CommonName
		info.Issuer = cert.Issuer.CommonName
		info.NotAfter = cert.NotAfter
		info.DNS = cert.DNSNames
		info.DaysLeft = int(time.Until(cert.NotAfter).Hours() / 24)
		return info, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("证书文件里没有可解析的 CERTIFICATE 块")
	}
	info.Err = lastErr.Error()
	return info, lastErr
}

func nginxHasSSL(conf string) bool {
	return sslListenRE.MatchString(conf)
}

func readHTTPSStatus(a *App, st Settings) httpsStatus {
	certDir, certPath, keyPath := certPaths(st, a.Cfg)
	s := httpsStatus{
		Domain:     a.Cfg.Domain,
		ConfPath:   a.Cfg.NginxConf,
		CertDir:    certDir,
		AcmeBin:    firstNonEmpty(st["https_acme_bin"], defaultAcmeBin),
		AcmeServer: firstNonEmpty(st["https_acme_server"], defaultAcmeServer),
		AcmeRoot:   firstNonEmpty(st["https_acme_root"], defaultAcmeRoot),
		Upstream:   a.Cfg.Addr,
	}
	if s.Domain == "" {
		s.Domain = "（未配置）"
	}
	if fi, err := os.Stat(s.AcmeBin); err == nil && !fi.IsDir() {
		s.AcmeOK = true
	}
	if !s.AcmeOK {
		if p, err := lookPathAcme(); err == nil {
			s.AcmeBin, s.AcmeOK = p, true
		}
	}
	if raw, err := os.ReadFile(a.Cfg.NginxConf); err == nil {
		s.ConfExists = true
		text := string(raw)
		s.SSLEnabled = nginxHasSSL(text)
		s.ForceHTTPS = forceRedirectRE.MatchString(text)
	}
	info, _ := parseLeafCert(certPath)
	info.KeyPath = keyPath
	s.Cert = info
	if cron, code, err := runCmd(5*time.Second, "crontab", "-l"); err == nil && code == 0 {
		for _, line := range strings.Split(cron, "\n") {
			if strings.Contains(line, "--cron") && strings.Contains(line, "acme") {
				s.CronOK = true
				s.CronLine = strings.TrimSpace(line)
				break
			}
		}
	}
	if a.Cfg.Domain != "" {
		s.Port443 = probePort(a.Cfg.Domain, 443)
		s.Port80 = probePort(a.Cfg.Domain, 80)
	}
	return s
}

func lookPathAcme() (string, error) {
	for _, p := range []string{"/root/.acme.sh/acme.sh", "/usr/local/bin/acme.sh", "/usr/bin/acme.sh"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("未找到 acme.sh，请先安装：curl https://get.acme.sh | sh")
}

func probePort(host string, port int) string {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := net.DialTimeout("tcp", addr, 4*time.Second)
	if err != nil {
		return "不可达"
	}
	_ = conn.Close()
	return "可连接"
}

// portText 把探测结果按当前语言显示，判定仍以中文常量比较。
func portText(v, lang string) string {
	if v == "可连接" {
		if lang == "en" {
			return "reachable"
		}
		return v
	}
	if lang == "en" {
		return "unreachable"
	}
	return v
}

// 普通页面沿用 server 的 20m 上限，只有对应的上传接口允许更大的请求体。
// 公共代理参数放在 server 层，确保上传与普通请求使用相同的转发头。
func nginxProxyLocations(upstream string, unbuffered bool) string {
	var b strings.Builder
	b.WriteString(`    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-Host $host;
    proxy_read_timeout 60s;
    proxy_send_timeout 60s;
`)
	if unbuffered {
		b.WriteString("    proxy_buffering off;\n")
	}
	for _, upload := range []struct {
		path  string
		limit int64
	}{
		{"/admin/post/upload", maxPostVideo + uploadFormOverhead},
		{"/admin/backup/restore", maxRestoreUpload + uploadFormOverhead},
		{"/admin/music/upload", maxMusicUpload + uploadFormOverhead},
		{"/admin/ipdb/upload", ipdbMaxBytes + 4<<20},
		{"/admin/import-posts", maxPostsImport + uploadFormOverhead},
	} {
		fmt.Fprintf(&b, "\n    location = %s {\n        client_max_body_size %dm;\n        proxy_pass http://%s;\n        proxy_read_timeout 22m;\n    }\n", upload.path, upload.limit>>20, upstream)
	}
	fmt.Fprintf(&b, "\n    location /admin/backup/ {\n        proxy_pass http://%s;\n        proxy_read_timeout 22m;\n    }\n", upstream)
	fmt.Fprintf(&b, "\n    location / {\n        proxy_pass http://%s;\n    }\n", upstream)
	return b.String()
}

// renderHTTPSConf 生成 nginx 站点配置。httpsEnabled 时附带 443 段；force 时 80 段直接 301。
func renderHTTPSConf(domain string, upstreamPort int, certBase string, force, httpsEnabled bool) string {
	domain = strings.TrimSpace(strings.TrimPrefix(domain, "www."))
	certDir := path.Join(strings.TrimRight(certBase, "/"), domain)
	upstream := "127.0.0.1:" + strconv.Itoa(upstreamPort)
	www := "www." + domain

	var b strings.Builder
	b.WriteString("# myblog 站点配置 —— 由后台「域名与 HTTPS」生成，手工改动会在下次保存时被覆盖。\n")
	b.WriteString("# 生成时间：" + time.Now().Format("2006-01-02 15:04:05") + "\n")
	b.WriteString("# IP 直连与未知域名在 80/443 两侧都直接拒绝；ACME 校验目录常开，方便续签。\n\n")

	b.WriteString(`server {
    listen 80 default_server;
    server_name _;
    return 444;
}
`)
	if httpsEnabled {
		b.WriteString(`
server {
    listen 443 ssl http2 default_server;
    ssl_reject_handshake on;
    server_name _;
}
`)
	}

	b.WriteString(`
server {
    listen 80;
    server_name ` + domain + ` ` + www + `;
    access_log /var/log/nginx/myblog_access.log;
    error_log  /var/log/nginx/myblog_error.log;

    location /.well-known/acme-challenge/ {
        root ` + defaultAcmeRoot + `;
        default_type text/plain;
    }
`)
	if httpsEnabled && force {
		b.WriteString(`
    location / {
        return 301 https://` + domain + `$request_uri;
    }
}
`)
	} else {
		b.WriteString(`
    client_max_body_size 20m;

    gzip on;
    gzip_vary on;
    gzip_min_length 1024;
    gzip_proxied any;
    gzip_types text/plain text/css text/xml application/json application/javascript application/xml+rss image/svg+xml;

` + nginxProxyLocations(upstream, httpsEnabled) + `}
`)
	}

	if !httpsEnabled {
		return b.String()
	}

	b.WriteString(`
server {
    listen 443 ssl http2;
    server_name ` + www + `;

    ssl_certificate     ` + certDir + `/fullchain.pem;
    ssl_certificate_key ` + certDir + `/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;

    return 301 https://` + domain + `$request_uri;
}

server {
    listen 443 ssl http2;
    server_name ` + domain + `;
    access_log /var/log/nginx/myblog_access.log;
    error_log  /var/log/nginx/myblog_error.log;

    ssl_certificate     ` + certDir + `/fullchain.pem;
    ssl_certificate_key ` + certDir + `/privkey.pem;

    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384;
    ssl_prefer_server_ciphers off;
    ssl_session_cache shared:SSL:10m;
    ssl_session_timeout 1d;
    ssl_session_tickets off;

    add_header Strict-Transport-Security "max-age=31536000" always;
    add_header X-Content-Type-Options nosniff always;
    add_header X-Frame-Options SAMEORIGIN always;
    add_header Referrer-Policy strict-origin-when-cross-origin always;

    client_max_body_size 20m;

    gzip on;
    gzip_vary on;
    gzip_min_length 1024;
    gzip_proxied any;
    gzip_types text/plain text/css text/xml application/json application/javascript application/xml+rss image/svg+xml;

    server_tokens off;

    location /.well-known/acme-challenge/ {
        root ` + defaultAcmeRoot + `;
        default_type text/plain;
    }

` + nginxProxyLocations(upstream, true) + `}
`)
	return b.String()
}

// writeNginxConf 备份 → 写入 → nginx -t → reload，任一步失败回滚。
func (a *App) writeNginxConf(body string) (string, error) {
	confPath := a.Cfg.NginxConf
	old, err := os.ReadFile(confPath)
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("读取现有配置失败：%w", err)
	}
	if len(old) > 0 {
		backup := confPath + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(backup, old, 0o644); err != nil {
			return "", fmt.Errorf("备份旧配置失败：%w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return "", fmt.Errorf("创建配置目录失败：%w", err)
	}
	if err := os.WriteFile(confPath, []byte(body), 0o644); err != nil {
		return "", fmt.Errorf("写入配置失败：%w", err)
	}
	if out, code, err := runCmd(20*time.Second, "nginx", "-t"); err != nil || code != 0 {
		if len(old) > 0 {
			_ = os.WriteFile(confPath, old, 0o644)
		}
		return "", fmt.Errorf("nginx 配置校验失败，已回滚：%s", firstNonEmpty(out, errstr(err)))
	}
	if out, code, err := runCmd(20*time.Second, "systemctl", "reload", "nginx"); err != nil || code != 0 {
		if len(old) > 0 {
			_ = os.WriteFile(confPath, old, 0o644)
			_, _, _ = runCmd(20*time.Second, "systemctl", "reload", "nginx")
		}
		return "", fmt.Errorf("nginx reload 失败，已回滚：%s", firstNonEmpty(out, errstr(err)))
	}
	return confPath, nil
}

func upstreamPort(a *App) int {
	if p := addrPort(a.Cfg.Addr); p > 0 {
		return p
	}
	return 8080
}

// syncEnvPublicURL 把 .env 里的 MYBLOG_PUBLIC_URL 改成指定值，其它行原样保留。
func syncEnvPublicURL(envFile, value string) error {
	raw, err := os.ReadFile(envFile)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	found := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "MYBLOG_PUBLIC_URL=") {
			lines[i] = "MYBLOG_PUBLIC_URL=" + value
			found = true
		}
	}
	if !found {
		lines = append(lines, "MYBLOG_PUBLIC_URL="+value)
	}
	_ = os.WriteFile(envFile+".bak", raw, 0o600)
	return os.WriteFile(envFile, []byte(strings.Join(lines, "\n")), 0o600)
}

func acmeExtraFlag(bin, domain string) string {
	if fi, err := os.Stat(filepath.Join(filepath.Dir(bin), domain+"_ecc")); err == nil && fi.IsDir() {
		return "--ecc"
	}
	if fi, err := os.Stat(filepath.Join(filepath.Dir(bin), domain)); err == nil && fi.IsDir() {
		// 目录存在但要看是否 ECC 证书
		if _, err := os.Stat(filepath.Join(filepath.Dir(bin), domain, domain+".conf")); err == nil {
			return ""
		}
	}
	return "--ecc"
}

func (a *App) acmeIssue(force bool) (string, error) {
	st := getSettings(a.DB)
	bin := firstNonEmpty(st["https_acme_bin"], defaultAcmeBin)
	server := firstNonEmpty(st["https_acme_server"], defaultAcmeServer)
	root := firstNonEmpty(st["https_acme_root"], defaultAcmeRoot)
	domain := strings.TrimPrefix(a.Cfg.Domain, "www.")
	if domain == "" {
		return "", fmt.Errorf("尚未配置域名（MYBLOG_DOMAIN）")
	}
	if !strings.HasPrefix(root, "/") {
		return "", fmt.Errorf("ACME 目录必须是绝对路径")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("创建 ACME 目录失败：%w", err)
	}
	args := []string{"--issue", "-d", domain, "-d", "www." + domain, "--webroot", root, "--server", server}
	if force {
		args = append(args, "--force")
	}
	out, code, err := runCmd(240*time.Second, bin, args...)
	if code != 0 {
		return out, fmt.Errorf("acme.sh 申请失败（exit %d）：%s", code, firstNonEmpty(lastLines(out, 6), errstr(err)))
	}
	return out, nil
}

func (a *App) acmeInstall() (string, error) {
	st := getSettings(a.DB)
	bin := firstNonEmpty(st["https_acme_bin"], defaultAcmeBin)
	domain := strings.TrimPrefix(a.Cfg.Domain, "www.")
	if domain == "" {
		return "", fmt.Errorf("尚未配置域名（MYBLOG_DOMAIN）")
	}
	certDir, certPath, keyPath := certPaths(st, a.Cfg)
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		return "", fmt.Errorf("创建证书目录失败：%w", err)
	}
	args := []string{"--install-cert", "-d", domain}
	if flag := acmeExtraFlag(bin, domain); flag != "" {
		args = append(args, flag)
	}
	args = append(args,
		"--key-file", keyPath,
		"--fullchain-file", certPath,
		"--reloadcmd", "nginx -t && systemctl reload nginx",
	)
	out, code, err := runCmd(60*time.Second, bin, args...)
	if code != 0 {
		return out, fmt.Errorf("安装证书失败（exit %d）：%s", code, firstNonEmpty(lastLines(out, 6), errstr(err)))
	}
	_, _, _ = runCmd(20*time.Second, "systemctl", "reload", "nginx")
	return out, nil
}

func (a *App) acmeRenew() (string, error) {
	st := getSettings(a.DB)
	bin := firstNonEmpty(st["https_acme_bin"], defaultAcmeBin)
	domain := strings.TrimPrefix(a.Cfg.Domain, "www.")
	args := []string{"--renew", "-d", domain, "--force"}
	if flag := acmeExtraFlag(bin, domain); flag != "" {
		args = append(args, flag)
	}
	out, code, err := runCmd(180*time.Second, bin, args...)
	if code != 0 {
		return out, fmt.Errorf("续签失败（exit %d）：%s", code, firstNonEmpty(lastLines(out, 6), errstr(err)))
	}
	installed, err := a.acmeInstall()
	if err != nil {
		return out + "\n" + installed, err
	}
	return out + "\n" + installed, nil
}

func ensureAcmeCron(bin string) (string, error) {
	out, _, _ := runCmd(5*time.Second, "crontab", "-l")
	line := "35 5,11,17,23 * * * " + bin + " --cron > /dev/null 2>&1"
	if strings.Contains(out, "--cron") {
		return "自动续签任务已存在，无需重复添加", nil
	}
	body := strings.TrimRight(out, "\n")
	if body != "" {
		body += "\n"
	}
	body += line + "\n"
	tmp, err := os.CreateTemp("", "crontab-*.txt")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败：%w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(body); err != nil {
		tmp.Close()
		return "", fmt.Errorf("写入临时文件失败：%w", err)
	}
	tmp.Close()
	if out, code, err := runCmd(10*time.Second, "crontab", tmp.Name()); err != nil || code != 0 {
		return "", fmt.Errorf("写入 crontab 失败：%s", firstNonEmpty(out, errstr(err)))
	}
	return "已添加自动续签任务：" + line, nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

func (a *App) recordHTTPSAction(action, result string, err error) {
	status := "成功"
	if err != nil {
		status = "失败：" + err.Error()
	}
	_ = setSetting(a.DB, "https_last_action", action)
	_ = setSetting(a.DB, "https_last_status", status)
	_ = setSetting(a.DB, "https_last_at", time.Now().Format("2006-01-02 15:04:05"))
	trimmed := result
	if len(trimmed) > 3500 {
		trimmed = "…（仅保留末尾输出）\n" + trimmed[len(trimmed)-3500:]
	}
	_ = setSetting(a.DB, "https_last_output", trimmed)
}

func (a *App) adminHTTPS(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	lang := langFromRequest(r)
	t := func(zh, en string) string { return tr(lang, zh, en) }
	st := getSettings(a.DB)
	s := readHTTPSStatus(a, st)

	confLine := t("未找到配置文件", "Config file not found")
	if s.ConfExists {
		confLine = s.ConfPath
	}
	sslLine := t("未启用（只有 80 端口）", "Disabled (port 80 only)")
	if s.SSLEnabled {
		sslLine = t("已启用 443 监听", "443 listener enabled")
		if s.ForceHTTPS {
			sslLine += t("，80 强制跳转 HTTPS", ", port 80 forced to HTTPS")
		} else {
			sslLine += t("，80 仍可直接访问", ", port 80 still reachable")
		}
	}
	certLine := t("尚未安装证书", "No certificate installed")
	certWarn := ""
	if s.Cert.Exists {
		certLine = fmt.Sprintf(t("%s（%s，到期 %s，剩余 %d 天）", "%s (%s, expires %s, %d days left)"),
			s.Cert.Subject, s.Cert.Issuer, s.Cert.NotAfter.Format("2006-01-02"), s.Cert.DaysLeft)
		if s.Cert.DaysLeft < 0 {
			certWarn = `<p class="err">` + t("证书已过期，请立即续签。", "The certificate has expired; renew it now.") + `</p>`
		} else if s.Cert.DaysLeft < 20 {
			certWarn = `<p class="err">` + fmt.Sprintf(t("证书将在 %d 天后到期，建议检查自动续签。", "The certificate expires in %d days; check auto renewal."), s.Cert.DaysLeft) + `</p>`
		}
	} else if s.Cert.Err != "" {
		certLine = t("读取失败：", "Read failed: ") + s.Cert.Err
	}
	acmeLine := t("未安装", "Not installed")
	if s.AcmeOK {
		acmeLine = s.AcmeBin
	} else {
		acmeLine = t("未找到 acme.sh（需在服务器执行 curl https://get.acme.sh | sh）", "acme.sh not found (run curl https://get.acme.sh | sh on the server)")
	}
	cronLine := t("未检测到自动续签任务", "No auto-renewal job detected")
	if s.CronOK {
		cronLine = t("已启用（", "Enabled (") + s.CronLine + "）"
	}
	portWarn := ""
	if s.Port443 != "可连接" {
		portWarn = `<p class="err">` + t("443 端口探测：", "443 probe: ") + esc(portText(s.Port443, lang)) +
			t("。多为云安全组未放行 443/TCP，请到阿里云控制台给实例加一条入方向 443 规则；放行前请勿开启「强制跳转 HTTPS」，否则站点会打不开。",
				". This is usually the cloud security group blocking 443/TCP. Add an inbound 443 rule in the Alibaba Cloud console. Do not enable forced HTTPS before it is open, or the site will be unreachable.") + `</p>`
	}

	rows := `<table class="tbl"><tbody>` +
		`<tr><th>` + t("站点域名", "Site domain") + `</th><td class="mono">` + esc(s.Domain) + `</td></tr>` +
		`<tr><th>` + t("应用监听", "App listens on") + `</th><td class="mono">` + esc(s.Upstream) + `</td></tr>` +
		`<tr><th>Nginx</th><td class="mono">` + esc(confLine) + `</td></tr>` +
		`<tr><th>` + t("HTTPS 状态", "HTTPS status") + `</th><td>` + esc(sslLine) + `</td></tr>` +
		`<tr><th>` + t("证书", "Certificate") + `</th><td>` + esc(certLine) + `</td></tr>` +
		`<tr><th>` + t("证书文件", "Certificate files") + `</th><td class="mono">` + esc(s.Cert.Path) + `</td></tr>` +
		`<tr><th>acme.sh</th><td class="mono">` + esc(acmeLine) + `</td></tr>` +
		`<tr><th>` + t("签发机构", "Certificate authority") + `</th><td class="mono">` + esc(s.AcmeServer) + `</td></tr>` +
		`<tr><th>` + t("自动续签", "Auto renewal") + `</th><td>` + esc(cronLine) + `</td></tr>` +
		`<tr><th>` + t("443 探测", "443 probe") + `</th><td>` + esc(portText(s.Port443, lang)) + ` ｜ ` + t("80：", "80: ") + esc(portText(s.Port80, lang)) + `</td></tr>` +
		`</tbody></table>` + certWarn + portWarn

	issueBtn := `<form method="post" action="/admin/https/issue" onsubmit="return confirm('` +
		t("调用 acme.sh 向 Let's Encrypt 申请证书？需要 80 端口可被外网访问。", "Run acme.sh to request a Let's Encrypt certificate? Port 80 must be reachable from the internet.") +
		`')"><button class="btn" type="submit">` + t("申请证书", "Issue certificate") + `</button></form>`
	installBtn := `<form method="post" action="/admin/https/install" onsubmit="return confirm('` +
		t("把证书安装到 Nginx 目录并 reload？", "Install the certificate into the Nginx directory and reload?") +
		`')"><button class="btn ghost" type="submit">` + t("安装到 Nginx", "Install to Nginx") + `</button></form>`
	renewBtn := `<form method="post" action="/admin/https/renew" onsubmit="return confirm('` +
		t("立即强制续签并重新加载 Nginx？", "Force a renewal now and reload Nginx?") +
		`')"><button class="btn ghost" type="submit">` + t("立即续签", "Renew now") + `</button></form>`

	enableLabel := t("启用 HTTPS", "Enable HTTPS")
	if s.SSLEnabled {
		enableLabel = t("重新生成 443 配置", "Regenerate 443 config")
	}
	body := `<section class="panel"><h2>` + t("证书与端口状态", "Certificate and port status") + `</h2>` +
		`<p class="meta">` + t("这里的操作直接在服务器上调用 acme.sh 与 Nginx，要求进程有 root 权限；每次写配置都会先备份成", "These actions call acme.sh and Nginx on the server and need root privileges. Every write is backed up to") +
		` <code>.bak-` + t("时间戳", "timestamp") + `</code>` + t("，校验失败自动回滚。", "; a failed check rolls back automatically.") + `</p>` +
		rows + `</section>` +

		`<section class="panel"><h2>` + t("第一步：申请证书", "Step 1: Issue the certificate") + `</h2>` +
		`<p class="meta">` + t("使用 HTTP-01 校验（", "Uses HTTP-01 validation (the ") + `<code>` + esc(s.AcmeRoot) + `</code>` +
		t(" 目录）。第一次申请需要 80 端口放行，且域名已解析到本机；申请成功后 acme.sh 会自动注册续签计划。",
			" directory). The first request needs port 80 open and the domain pointing at this host; acme.sh registers the renewal job automatically.") + `</p>` +
		`<div class="btnrow">` + issueBtn + installBtn + `</div></section>` +

		`<section class="panel"><h2>` + t("第二步：启用 HTTPS", "Step 2: Enable HTTPS") + `</h2>` +
		`<p class="meta">` + t("生成 443 监听 + www 跳主域名 + IP 直连 444 的完整配置并 reload。证书文件缺失时会拒绝执行。",
		"Writes the full config (443 listener, www redirect, IP requests rejected with 444) and reloads Nginx. It refuses to run when the certificate files are missing.") + `</p>` +
		`<form method="post" action="/admin/https/enable" onsubmit="return confirm('` +
		t("写入 HTTPS 版 Nginx 配置并 reload？", "Write the HTTPS Nginx config and reload?") + `')"><div class="btnrow"><button class="btn" type="submit">` + enableLabel + `</button></div></form>` +
		`<form method="post" action="/admin/https/force" class="form"><label class="chk"><input type="checkbox" name="https_force" value="1"` + checked(st["https_force"] == "1") + `>` +
		t("把 80 端口全部 301 跳到 HTTPS（443 未放行时不要勾选）", "Redirect all port 80 traffic to HTTPS (keep unchecked while 443 is blocked)") +
		`</label><label class="chk"><input type="checkbox" name="https_force_anyway" value="1">` +
		t("443 探测不可达时仍强制开启（我已在安全组放行，只是服务器回连不通）", "Force it even when the 443 probe fails (I already opened it in the security group)") +
		`</label><button class="btn ghost" type="submit">` + t("保存跳转设置", "Save redirect setting") + `</button></form>` +
		`<p class="meta">` + t("当前检测到 443：", "Current 443 probe: ") + `<b>` + esc(portText(s.Port443, lang)) + `</b>` +
		t("。云安全组未放行时保持不勾选，HTTP 与 HTTPS 可以同时可用。", ". While the security group blocks it, leave this unchecked so HTTP keeps working.") + `</p></section>` +

		`<section class="panel"><h2>` + t("自动续签", "Auto renewal") + `</h2>` +
		`<p class="meta">` + t("acme.sh 通过 cron 每天多次检查，到期前 30 天自动续签，续签后执行", "acme.sh checks several times a day via cron, renews 30 days before expiry and then runs") +
		` <code>nginx -t &amp;&amp; systemctl reload nginx</code>` + t("。", ".") + `</p>` +
		`<div class="btnrow">` + renewBtn + `<form method="post" action="/admin/https/autorenew" onsubmit="return confirm('` +
		t("检查并补齐自动续签任务？", "Check and repair the auto-renewal job?") + `')"><button class="btn ghost" type="submit">` + t("修复自动续签", "Repair auto renewal") + `</button></form></div></section>` +

		`<section class="panel"><h2>` + t("回退到 HTTP", "Revert to HTTP") + `</h2>` +
		`<p class="meta">` + t("证书保留，只把 Nginx 配置换回仅 80 端口，适合端口被拦截或排障时使用。",
		"Keeps the certificate and switches the Nginx config back to port 80 only, useful when the port is blocked or while troubleshooting.") + `</p>` +
		`<form method="post" action="/admin/https/disable" onsubmit="return confirm('` +
		t("关闭 443 监听并回到仅 HTTP？", "Stop listening on 443 and go back to HTTP only?") + `')"><button class="btn danger" type="submit">` + t("关闭 HTTPS", "Disable HTTPS") + `</button></form></section>` +

		`<form method="post" action="/admin/https/config" class="panel form"><h2>` + t("高级参数", "Advanced settings") + `</h2>` +
		`<p class="meta">` + t("换服务器或换签发机构时在这里改，改完刷新状态即可生效；申请、安装、续签都用这里的值。",
		"Change these when moving servers or switching the authority. Issue, install and renew all use these values.") + `</p>` +
		`<div class="formrow"><label>` + t("acme.sh 路径", "acme.sh path") + `<input name="https_acme_bin" value="` + esc(s.AcmeBin) + `"></label>` +
		`<label>` + t("签发机构", "Certificate authority") + `<input name="https_acme_server" value="` + esc(s.AcmeServer) + `" placeholder="letsencrypt / zerossl"></label></div>` +
		`<div class="formrow"><label>` + t("ACME 校验目录", "ACME challenge directory") + `<input name="https_acme_root" value="` + esc(s.AcmeRoot) + `"></label>` +
		`<label>` + t("证书存放目录", "Certificate directory") + `<input name="https_cert_dir" value="` + esc(certBaseDir(st)) + `"></label></div>` +
		`<p class="meta">` + t("证书实际路径：", "Actual certificate path: ") + `<code>` + esc(s.Cert.Path) + `</code>` +
		t("（目录 + 域名 + fullchain.pem）", " (directory + domain + fullchain.pem)") + `</p>` +
		`<button class="btn ghost" type="submit">` + t("保存高级参数", "Save advanced settings") + `</button></form>`

	if out := strings.TrimSpace(st["https_last_output"]); out != "" {
		body += `<section class="panel"><h2>` + t("最近一次操作", "Last action") + `</h2><p class="meta">` + esc(st["https_last_action"]) + ` ｜ ` +
			esc(firstNonEmpty(st["https_last_status"], t("未知", "unknown"))) + ` ｜ ` + esc(firstNonEmpty(st["https_last_at"], "")) +
			`</p><pre class="adm-log">` + esc(out) + `</pre></section>`
	}

	a.renderAdmin(w, r, u, "域名与 HTTPS", "证书申请、443 启用与自动续签都在这里", "https", body, r.URL.Query().Get("msg"))
}

func (a *App) adminHTTPSAction(w http.ResponseWriter, r *http.Request, u *User, action string) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin/https?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	if a.Cfg.Mode != "nginx" {
		http.Redirect(w, r, "/admin/https?msg="+urlq("当前是纯 Go 直连模式，HTTPS 由 Nginx 托管，请先用 Nginx 反代模式部署"), http.StatusSeeOther)
		return
	}
	if a.Cfg.Domain == "" {
		http.Redirect(w, r, "/admin/https?msg="+urlq("未配置域名（.env 的 MYBLOG_DOMAIN），无法申请证书"), http.StatusSeeOther)
		return
	}

	switch action {
	case "issue":
		out, err := a.acmeIssue(false)
		log.Printf("管理员 %s 申请证书：%v", u.Username, err)
		a.recordHTTPSAction("申请证书", out, err)
		a.redirectHTTPS(w, r, err, "证书申请成功，接着点「安装到 Nginx」")
	case "renew":
		out, err := a.acmeRenew()
		log.Printf("管理员 %s 续签证书：%v", u.Username, err)
		a.recordHTTPSAction("立即续签", out, err)
		a.redirectHTTPS(w, r, err, "续签完成并已 reload Nginx")
	case "install":
		out, err := a.acmeInstall()
		log.Printf("管理员 %s 安装证书：%v", u.Username, err)
		a.recordHTTPSAction("安装证书", out, err)
		a.redirectHTTPS(w, r, err, "证书已安装到 "+func() string { d, _, _ := certPaths(getSettings(a.DB), a.Cfg); return d }())
	case "enable":
		if err := a.applyHTTPSConf(true); err != nil {
			log.Printf("管理员 %s 启用 HTTPS 失败：%v", u.Username, err)
			a.recordHTTPSAction("启用 HTTPS", "", err)
			a.redirectHTTPS(w, r, err, "")
			return
		}
		_ = setSetting(a.DB, "https_enabled", "1")
		log.Printf("管理员 %s 启用 HTTPS", u.Username)
		a.recordHTTPSAction("启用 HTTPS", "配置已写入并 reload", nil)
		a.redirectHTTPS(w, r, nil, "HTTPS 已启用；若 443 未放行，请到云安全组放行 443/TCP")
	case "disable":
		if err := a.applyHTTPSConf(false); err != nil {
			a.recordHTTPSAction("关闭 HTTPS", "", err)
			a.redirectHTTPS(w, r, err, "")
			return
		}
		_ = setSetting(a.DB, "https_enabled", "0")
		_ = setSetting(a.DB, "https_force", "0")
		log.Printf("管理员 %s 关闭 HTTPS", u.Username)
		a.recordHTTPSAction("关闭 HTTPS", "已回退到仅 80 端口", nil)
		a.redirectHTTPS(w, r, nil, "已回退到 HTTP，证书文件保留")
	case "force":
		force := r.FormValue("https_force") == "1"
		// 服务器回连自己的公网 IP 常被安全组拦掉，探测不可达不代表外网不可用，
		// 所以留一个显式确认开关，避免误锁站点也避免永远打不开强制跳转。
		if force && readHTTPSStatus(a, getSettings(a.DB)).Port443 != "可连接" && r.FormValue("https_force_anyway") != "1" {
			a.redirectHTTPS(w, r, fmt.Errorf("443 端口探测不可达：先放行云安全组 443/TCP；若确认已放行，请勾选「探测不可达时仍强制开启」再保存"), "")
			return
		}
		val := "0"
		if force {
			val = "1"
		}
		_ = setSetting(a.DB, "https_force", val)
		if getSettings(a.DB)["https_enabled"] == "1" {
			if err := a.applyHTTPSConf(true); err != nil {
				a.recordHTTPSAction("保存跳转设置", "", err)
				a.redirectHTTPS(w, r, err, "")
				return
			}
		}
		a.recordHTTPSAction("保存跳转设置", "强制跳转："+map[bool]string{true: "开", false: "关"}[force], nil)
		a.redirectHTTPS(w, r, nil, "跳转设置已保存")
	case "autorenew":
		bin := firstNonEmpty(getSettings(a.DB)["https_acme_bin"], defaultAcmeBin)
		msg, err := ensureAcmeCron(bin)
		out := msg
		if err == nil {
			if installOut, ierr := a.acmeInstall(); ierr != nil {
				err = ierr
				out += "\n" + installOut
			} else {
				out += "\n" + installOut
			}
		}
		a.recordHTTPSAction("修复自动续签", out, err)
		a.redirectHTTPS(w, r, err, "自动续签检查完成")
	case "config":
		bin := strings.TrimSpace(r.FormValue("https_acme_bin"))
		server := strings.TrimSpace(r.FormValue("https_acme_server"))
		root := strings.TrimSpace(r.FormValue("https_acme_root"))
		certDir := strings.TrimSpace(r.FormValue("https_cert_dir"))
		for _, p := range []string{bin, root, certDir} {
			if p == "" || !strings.HasPrefix(p, "/") {
				a.redirectHTTPS(w, r, fmt.Errorf("路径必须是绝对路径（以 / 开头）"), "")
				return
			}
		}
		if server != "letsencrypt" && server != "zerossl" && server != "buypass" {
			server = "letsencrypt"
		}
		_ = setSetting(a.DB, "https_acme_bin", bin)
		_ = setSetting(a.DB, "https_acme_server", server)
		_ = setSetting(a.DB, "https_acme_root", root)
		_ = setSetting(a.DB, "https_cert_dir", strings.TrimRight(certDir, "/"))
		a.recordHTTPSAction("保存高级参数", "acme.sh："+bin+"\n签发机构："+server+"\nACME 目录："+root+"\n证书目录："+certDir, nil)
		a.redirectHTTPS(w, r, nil, "高级参数已保存")
	default:
		http.Redirect(w, r, "/admin/https?msg="+urlq("未知操作"), http.StatusSeeOther)
	}
}

func (a *App) redirectHTTPS(w http.ResponseWriter, r *http.Request, err error, okMsg string) {
	if err != nil {
		http.Redirect(w, r, "/admin/https?msg="+urlq(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/https?msg="+urlq(okMsg), http.StatusSeeOther)
}

func (a *App) applyHTTPSConf(enable bool) error {
	st := getSettings(a.DB)
	force := false
	if enable {
		_, certPath, keyPath := certPaths(st, a.Cfg)
		if fi, err := os.Stat(certPath); err != nil || fi.Size() == 0 {
			return fmt.Errorf("证书文件不存在（%s），请先申请并安装证书", certPath)
		}
		if fi, err := os.Stat(keyPath); err != nil || fi.Size() == 0 {
			return fmt.Errorf("私钥文件不存在（%s），请先安装证书", keyPath)
		}
		force = st["https_force"] == "1"
	}
	conf := renderHTTPSConf(a.Cfg.Domain, upstreamPort(a), certBaseDir(st), force, enable)
	if _, err := a.writeNginxConf(conf); err != nil {
		return err
	}
	scheme := "http"
	if enable {
		scheme = "https"
	}
	if err := syncEnvPublicURL(a.Cfg.EnvFile, scheme+"://"+strings.TrimPrefix(a.Cfg.Domain, "www.")); err != nil {
		return fmt.Errorf("Nginx 已切换，但更新 .env 的 MYBLOG_PUBLIC_URL 失败：%w", err)
	}
	a.Cfg.PublicURL = scheme + "://" + strings.TrimPrefix(a.Cfg.Domain, "www.")
	return nil
}
