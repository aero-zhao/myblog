package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const appVersion = "2.20.0"

var processStart = time.Now()

func readPortFile(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

func savePortFile(path string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("端口需在 1–65535 之间")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(port)+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func addrPort(addr string) int {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		if n, err := strconv.Atoi(addr[i+1:]); err == nil {
			return n
		}
	}
	return 0
}

func publicPort(a *App) int {
	if a.Cfg.Mode == "nginx" {
		if n := readPortFile(a.Cfg.PublicPortFile); n > 0 {
			return n
		}
		if a.Cfg.PublicURL != "" {
			if u := parseURLPort(a.Cfg.PublicURL); u > 0 {
				return u
			}
		}
		return 80
	}
	if n := readPortFile(a.Cfg.PortFile); n > 0 {
		return n
	}
	if n := addrPort(a.Cfg.Addr); n > 0 {
		return n
	}
	return 80
}

func parseURLPort(raw string) int {
	scheme := "http"
	if strings.HasPrefix(strings.ToLower(raw), "https://") {
		scheme = "https"
	}
	if i := strings.Index(raw, "://"); i >= 0 {
		raw = raw[i+3:]
	}
	if j := strings.IndexAny(raw, "/?#"); j >= 0 {
		raw = raw[:j]
	}
	if i := strings.LastIndex(raw, ":"); i >= 0 {
		if n, err := strconv.Atoi(raw[i+1:]); err == nil {
			return n
		}
	}
	if scheme == "https" {
		return 443
	}
	return 80
}

func publicBase(cfg Config) string {
	if cfg.PublicURL != "" {
		return strings.TrimRight(cfg.PublicURL, "/")
	}
	host := cfg.Domain
	scheme := "http"
	if cfg.TLSCert != "" && cfg.TLSKey != "" {
		scheme = "https"
	}
	if host == "" {
		host = "127.0.0.1"
	}
	port := 80
	if cfg.Mode == "direct" {
		port = addrPort(cfg.Addr)
	} else if n := readPortFile(cfg.PublicPortFile); n > 0 {
		port = n
	}
	if (scheme == "http" && port == 80) || (scheme == "https" && port == 443) || port == 0 {
		return scheme + "://" + host
	}
	return fmt.Sprintf("%s://%s:%d", scheme, host, port)
}

func runCmd(timeout time.Duration, name string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	return strings.TrimSpace(string(out)), code, err
}

func serviceActive(name string) string {
	out, _, err := runCmd(4*time.Second, "systemctl", "is-active", name)
	if err != nil && out == "" {
		return "未知"
	}
	switch out {
	case "active":
		return "运行中"
	case "inactive":
		return "已停止"
	case "failed":
		return "失败"
	default:
		return out
	}
}

func processRSS() string {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return humanSize(int64(ms.Sys))
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					return humanSize(kb * 1024)
				}
			}
		}
	}
	return "未知"
}

func diskUsageDF(path string) (total, used, free int64, ok bool) {
	out, _, err := runCmd(5*time.Second, "df", "-kP", path)
	if err != nil {
		return 0, 0, 0, false
	}
	lines := strings.Split(out, "\n")
	if len(lines) < 2 {
		return 0, 0, 0, false
	}
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 4 {
		return 0, 0, 0, false
	}
	t, _ := strconv.ParseInt(fields[1], 10, 64)
	u, _ := strconv.ParseInt(fields[2], 10, 64)
	f, _ := strconv.ParseInt(fields[3], 10, 64)
	return t * 1024, u * 1024, f * 1024, true
}

type rootDiskInfo struct {
	Root     string
	DiskDev  string
	PartNo   string
	DiskSize int64
	PartSize int64
	Free     int64
	Ready    bool
	FSType   string
	Error    string
}

func rootDisk() rootDiskInfo {
	var info rootDiskInfo
	out, code, err := runCmd(8*time.Second, "findmnt", "-no", "SOURCE", "/")
	if err != nil || code != 0 {
		info.Error = "当前环境缺少 findmnt，无法读取根分区"
		return info
	}
	info.Root = strings.TrimSpace(out)
	if !strings.HasPrefix(info.Root, "/dev/") || strings.HasPrefix(info.Root, "/dev/mapper/") || strings.HasPrefix(info.Root, "/dev/dm-") {
		info.Error = "根分区不是普通块设备，不支持站内自动扩容"
		return info
	}
	fs, _, err := runCmd(8*time.Second, "findmnt", "-no", "FSTYPE", "/")
	if err != nil {
		info.Error = "无法读取根分区文件系统类型"
		return info
	}
	info.FSType = strings.TrimSpace(fs)
	parent, _, err := runCmd(8*time.Second, "lsblk", "-no", "PKNAME", info.Root)
	if err != nil || strings.TrimSpace(parent) == "" {
		info.Error = "无法识别根分区所属磁盘"
		return info
	}
	info.DiskDev = "/dev/" + strings.TrimSpace(parent)
	partno, _, _ := runCmd(8*time.Second, "lsblk", "-no", "PARTN", info.Root)
	info.PartNo = strings.TrimSpace(partno)
	if info.PartNo == "" {
		re := regexp.MustCompile(`(\d+)$`)
		if m := re.FindStringSubmatch(filepath.Base(info.Root)); len(m) > 1 {
			info.PartNo = m[1]
		}
	}
	if info.PartNo == "" {
		info.Error = "无法识别根分区编号"
		return info
	}
	dout, _, err := runCmd(8*time.Second, "blockdev", "--getsize64", info.DiskDev)
	if err != nil {
		info.Error = "当前环境缺少 blockdev，无法读取磁盘容量"
		return info
	}
	pout, _, err := runCmd(8*time.Second, "blockdev", "--getsize64", info.Root)
	if err != nil {
		info.Error = "无法读取分区容量"
		return info
	}
	info.DiskSize, _ = strconv.ParseInt(strings.TrimSpace(dout), 10, 64)
	info.PartSize, _ = strconv.ParseInt(strings.TrimSpace(pout), 10, 64)
	info.Free = info.DiskSize - info.PartSize
	out, _, err = runCmd(15*time.Second, "growpart", "--dry-run", info.DiskDev, info.PartNo)
	info.Ready = err == nil && strings.Contains(strings.ToUpper(out), "CHANGED")
	if !info.Ready {
		info.Free = 0
	}
	return info
}

func expandRootDisk() (string, string) {
	info := rootDisk()
	if info.Error != "" {
		return "error", info.Error
	}
	if !info.Ready || info.Free <= 0 {
		return "no_space", "未检测到可扩展空间，请先在云控制台扩容云盘，再回本页点扩容"
	}
	if info.FSType != "ext4" && info.FSType != "xfs" {
		return "unsupported", "根文件系统是 " + info.FSType + "，暂只支持 ext4 / xfs"
	}
	out, code, err := runCmd(30*time.Second, "growpart", info.DiskDev, info.PartNo)
	if err != nil || code != 0 {
		return "error", "扩展分区失败：" + firstNonEmpty(out, "growpart 返回失败")
	}
	if info.FSType == "ext4" {
		out, code, err = runCmd(60*time.Second, "resize2fs", info.Root)
	} else {
		out, code, err = runCmd(60*time.Second, "xfs_growfs", "/")
	}
	if err != nil || code != 0 {
		return "error", "扩展文件系统失败：" + firstNonEmpty(out, "resize 返回失败")
	}
	return "ok", "扩容完成，根分区容量已更新"
}

func updateNginxPort(confPath string, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("端口需在 1–65535 之间")
	}
	data, err := os.ReadFile(confPath)
	if err != nil {
		return "", fmt.Errorf("读取 Nginx 配置失败：%w", err)
	}
	re := regexp.MustCompile(`(?m)^(\s*listen\s+)(\d+)([^;\n]*;)`)
	loc := re.FindSubmatchIndex(data)
	if loc == nil {
		return "", fmt.Errorf("Nginx 配置里没有找到可修改的 listen 端口")
	}
	old := string(data[loc[4]:loc[5]])
	newData := append([]byte{}, data[:loc[4]]...)
	newData = append(newData, []byte(strconv.Itoa(port))...)
	newData = append(newData, data[loc[5]:]...)
	backup := confPath + ".bak-port"
	_ = os.WriteFile(backup, data, 0o644)
	if err := os.WriteFile(confPath, newData, 0o644); err != nil {
		return "", fmt.Errorf("写入 Nginx 配置失败：%w", err)
	}
	out, code, err := runCmd(15*time.Second, "nginx", "-t")
	if err != nil || code != 0 {
		_ = os.WriteFile(confPath, data, 0o644)
		return "", fmt.Errorf("Nginx 配置校验失败，已回滚：%s", firstNonEmpty(out, errstr(err)))
	}
	out, code, err = runCmd(20*time.Second, "systemctl", "reload", "nginx")
	if err != nil || code != 0 {
		_ = os.WriteFile(confPath, data, 0o644)
		return "", fmt.Errorf("Nginx reload 失败，已回滚：%s", firstNonEmpty(out, errstr(err)))
	}
	return fmt.Sprintf("Nginx 对外端口已从 %s 改为 %d，并已 reload", old, port), nil
}

func errstr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *App) adminSystem(w http.ResponseWriter, r *http.Request) {
	u, ok := requireAdmin(a, w, r)
	if !ok {
		return
	}
	st := getSettings(a.DB)
	modeCN := "纯 Go 直连"
	if a.Cfg.Mode == "nginx" {
		modeCN = "Nginx 反代"
	}
	pubPort := publicPort(a)
	pubURL := publicBase(a.Cfg)
	sysActive := serviceActive(a.Cfg.ServiceName)
	dbSize := int64(0)
	if fi, err := os.Stat(a.Cfg.DBPath); err == nil {
		dbSize = fi.Size()
	}
	diskTotal, diskUsed, diskFree, diskOK := diskUsage(a.Cfg.BaseDir)
	diskLine := "无法读取"
	if diskOK {
		diskLine = fmt.Sprintf("%s 已用 / %s 总，剩余 %s", humanSize(diskUsed), humanSize(diskTotal), humanSize(diskFree))
	}
	info := rootDisk()
	diskNote := ""
	if info.Error != "" {
		diskNote = `<p class="err">` + esc(info.Error) + `</p>`
	} else if info.Ready {
		diskNote = `<p class="meta">检测到根分区可扩展空间：<b>` + humanSize(info.Free) + `</b>；扩容将执行 growpart + resize2fs/xfs_growfs。</p>`
	} else {
		diskNote = `<p class="meta">未检测到可扩展空间。请先在云控制台扩容云盘，再回本页点检测。</p>`
	}
	portForm := `<form method="post" action="/admin/system/port" class="form"><label>访问端口（1–65535）<input type="number" name="port" min="1" max="65535" value="` + strconv.Itoa(pubPort) + `" required></label><button class="btn" type="submit">保存端口</button></form><p class="meta">` +
		map[bool]string{true: "保存后需点重启服务生效；改端口后还要放行云安全组 / 防火墙。", false: "当前由 Nginx 管理对外端口；保存后会自动改 listen 并 reload，应用本身仍监听 " + a.Cfg.Addr + "。"}[a.Cfg.Mode == "direct"] + `</p>`
	logsTotal := logTotalSize(a.Cfg.LogDir)
	logCfg := readLogSettings(a.DB)
	body := `<div class="sys-facts">` +
		`<div class="sys-fact"><span>运行模式</span><b>` + esc(modeCN) + `</b><i>对外端口 ` + strconv.Itoa(pubPort) + `</i></div>` +
		`<div class="sys-fact"><span>对外地址</span><b class="mono"><a href="` + esc(pubURL) + `" target="_blank" rel="noopener">` + esc(pubURL) + `</a></b><i>点击在新窗口打开</i></div>` +
		`<div class="sys-fact"><span>应用监听</span><b class="mono">` + esc(a.Cfg.Addr) + `</b><i>仅本机 / Nginx 转发</i></div>` +
		`<div class="sys-fact"><span>进程 PID</span><b>` + strconv.Itoa(os.Getpid()) + `</b></div>` +
		`<div class="sys-fact"><span>内存 RSS</span><b>` + processRSS() + `</b></div>` +
		`<div class="sys-fact"><span>已运行</span><b>` + humanDuration(time.Since(processStart)) + `</b></div>` +
		`</div>` +
		`<section class="panel"><h2>服务状态</h2><p class="meta">systemd：<b>` + esc(a.Cfg.ServiceName) + `</b> ｜ 状态：<b>` + esc(sysActive) + `</b> ｜ 版本：<b>` + appVersion + `</b></p>` +
		`<p class="meta">数据库：` + esc(a.Cfg.DBPath) + `（` + humanSize(dbSize) + `） ｜ 日志：` + esc(a.Cfg.LogDir) + `（` + humanSize(logsTotal) + `，保留 ` + strconv.Itoa(logCfg.KeepDays) + ` 天）</p>` +
		`<p class="meta">磁盘：` + esc(diskLine) + `</p>` +
		`<form method="post" action="/admin/system/restart"><button class="btn danger" type="submit" onclick="return confirm('重启服务会短暂中断访问，确定重启？')">重启服务</button></form></section>` +
		`<section class="panel"><h2>访问端口与服务</h2><p class="meta">` + esc(modeCN) + ` ｜ 对外端口 <b>` + strconv.Itoa(pubPort) + `</b> ｜ 应用监听 <b>` + esc(a.Cfg.Addr) + `</b></p>` + portForm + `</section>` +
		`<section class="panel"><h2>存储空间 <span class="adm-hint">根分区容量</span></h2><p class="meta">根分区：<b>` + esc(firstNonEmpty(info.Root, "未识别")) + `</b> ｜ 文件系统：<b>` + esc(firstNonEmpty(info.FSType, "未知")) + `</b></p>` + diskNote +
		`<form method="post" action="/admin/system/expand" onsubmit="return confirm('扩容会修改根分区和文件系统，确定执行？')"><button class="btn" type="submit">检测并扩容文件系统</button></form></section>` +
		`<section class="panel"><h2>日志</h2><p class="meta">日志级别 ` + esc(logCfg.Level) + ` ｜ 总占用 ` + humanSize(logsTotal) + ` ｜ 最近清理 ` + esc(firstNonEmpty(st["log_last_clean"], "尚未执行")) + `</p><p><a class="btn ghost" href="/admin/logs">打开运行日志</a></p></section>`
	a.renderAdmin(w, r, u, "系统与服务", "运行状态、端口、重启、扩容与日志", "system", a.metricsHTML()+body, r.URL.Query().Get("msg"))
}

func (a *App) adminSystemPort(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	port, _ := strconv.Atoi(r.FormValue("port"))
	if port < 1 || port > 65535 {
		http.Redirect(w, r, "/admin/system?msg="+urlq("端口需在 1–65535 之间"), http.StatusSeeOther)
		return
	}
	if a.Cfg.Mode == "nginx" {
		msg, err := updateNginxPort(a.Cfg.NginxConf, port)
		if err != nil {
			http.Redirect(w, r, "/admin/system?msg="+urlq(err.Error()), http.StatusSeeOther)
			return
		}
		_ = savePortFile(a.Cfg.PublicPortFile, port)
		log.Printf("管理员 %s 修改 Nginx 对外端口为 %d", u.Username, port)
		http.Redirect(w, r, "/admin/system?msg="+urlq(msg), http.StatusSeeOther)
		return
	}
	if err := savePortFile(a.Cfg.PortFile, port); err != nil {
		http.Redirect(w, r, "/admin/system?msg="+urlq("端口保存失败："+err.Error()), http.StatusSeeOther)
		return
	}
	log.Printf("管理员 %s 把访问端口保存为 %d（待重启生效）", u.Username, port)
	http.Redirect(w, r, "/admin/system?msg="+urlq(fmt.Sprintf("端口已保存为 %d，点重启服务后生效", port)), http.StatusSeeOther)
}

func (a *App) adminSystemRestart(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	pub := publicPort(a)
	url := publicBase(a.Cfg)
	if a.Cfg.Mode == "nginx" {
		url = fmt.Sprintf("http://%s%s/admin/login", firstNonEmpty(a.Cfg.Domain, "127.0.0.1"), map[bool]string{true: "", false: ":" + strconv.Itoa(pub)}[pub == 80])
	}
	body := `<section class="panel"><h2>服务正在重启</h2><p class="meta">已发出重启请求，约 6 秒后 systemd 会重启 ` + esc(a.Cfg.ServiceName) + `。页面会短暂打不开。</p><p class="meta">重启完成后访问：<a href="` + esc(url) + `">` + esc(url) + `</a></p><script>setTimeout(function(){location.href=` + strconv.Quote(url) + `;},6000);</script></section>`
	log.Printf("管理员 %s 请求重启 %s", u.Username, a.Cfg.ServiceName)
	go func() {
		time.Sleep(3 * time.Second)
		_, _, _ = runCmd(10*time.Second, "systemctl", "--no-block", "restart", a.Cfg.ServiceName)
	}()
	a.renderAdmin(w, r, u, "服务正在重启", "约 6 秒后由 systemd 接管", "system", body, "")
}

func (a *App) adminSystemExpand(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "admin" {
		http.Redirect(w, r, "/admin?msg="+urlq("需要管理员权限"), http.StatusSeeOther)
		return
	}
	status, msg := expandRootDisk()
	log.Printf("管理员 %s 请求扩容根分区：%s / %s", u.Username, status, msg)
	http.Redirect(w, r, "/admin/system?msg="+urlq(msg), http.StatusSeeOther)
}

func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d 小时 %d 分", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%d 天 %d 小时", int(d.Hours())/24, int(d.Hours())%24)
}
