package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
)

const (
	ipdbDefaultSourceURL = "https://cdn.jsdelivr.net/gh/lionsoul2014/ip2region@master/data/ip2region_v4.xdb"
	ipdbMaxBytes         = 64 << 20
	ipdbMinBytes         = 2 << 20
	ipdbDefaultHours     = 24
	ipdbMaxBackups       = 8
	ipdbEmbeddedDate     = "2026-11-24"
	ipdbEmbeddedCommit   = "f1781b7"
)

var errIPDBNotModified = errors.New("IP 地址库未更新")

type ipdbRuntimeInfo struct {
	Source   string
	Path     string
	SHA256   string
	Size     int64
	LoadedAt time.Time
}

var ipdbRuntime struct {
	sync.RWMutex
	searcher *xdb.Searcher
	info     ipdbRuntimeInfo
}

var ipdbEmbeddedOnce sync.Once

func newIPDBSearcher(data []byte) (*xdb.Searcher, error) {
	searcher, err := xdb.NewWithBuffer(xdb.IPv4, data)
	if err != nil {
		return nil, err
	}
	for _, ip := range []string{"1.1.1.1", "8.8.8.8"} {
		if _, err := searcher.Search(ip); err != nil {
			searcher.Close()
			return nil, fmt.Errorf("IP 库校验查询失败（%s）：%w", ip, err)
		}
	}
	return searcher, nil
}

func validateIPDB(data []byte) error {
	if len(data) < ipdbMinBytes {
		return fmt.Errorf("IP 库文件过小（%d 字节）", len(data))
	}
	if len(data) > ipdbMaxBytes {
		return fmt.Errorf("IP 库文件过大（%d 字节）", len(data))
	}
	searcher, err := newIPDBSearcher(data)
	if err != nil {
		return err
	}
	searcher.Close()
	return nil
}

func ipdbSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func ensureEmbeddedIPDB() {
	ipdbEmbeddedOnce.Do(func() {
		searcher, err := newIPDBSearcher(ip2regionV4Data)
		if err != nil {
			log.Printf("内置 IP 库加载失败: %v", err)
			return
		}
		ipdbRuntime.Lock()
		ipdbRuntime.searcher = searcher
		ipdbRuntime.info = ipdbRuntimeInfo{
			Source:   "内置库",
			SHA256:   ipdbSHA256(ip2regionV4Data),
			Size:     int64(len(ip2regionV4Data)),
			LoadedAt: time.Now(),
		}
		ipdbRuntime.Unlock()
	})
}

func loadIPDB(data []byte, source, path string) (ipdbRuntimeInfo, error) {
	if err := validateIPDB(data); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	searcher, err := newIPDBSearcher(data)
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	info := ipdbRuntimeInfo{
		Source:   source,
		Path:     path,
		SHA256:   ipdbSHA256(data),
		Size:     int64(len(data)),
		LoadedAt: time.Now(),
	}
	ipdbRuntime.Lock()
	old := ipdbRuntime.searcher
	ipdbRuntime.searcher = searcher
	ipdbRuntime.info = info
	if old != nil {
		old.Close()
	}
	ipdbRuntime.Unlock()
	return info, nil
}

func currentIPDBInfo() ipdbRuntimeInfo {
	ensureEmbeddedIPDB()
	ipdbRuntime.RLock()
	defer ipdbRuntime.RUnlock()
	return ipdbRuntime.info
}

func lookupIPDB(ip string) (string, bool) {
	ensureEmbeddedIPDB()
	ipdbRuntime.RLock()
	defer ipdbRuntime.RUnlock()
	if ipdbRuntime.searcher == nil {
		return "", false
	}
	region, err := ipdbRuntime.searcher.Search(ip)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(region), true
}

func (a *App) ipdbFilePath() string {
	return filepath.Join(a.Cfg.BaseDir, "data", "ipdb", "ip2region_v4.xdb")
}

func (a *App) ipdbBackupDir() string {
	return filepath.Join(a.Cfg.BaseDir, "data", "ipdb", "backup")
}

func (a *App) initIPDB() error {
	path := a.ipdbFilePath()
	if data, err := os.ReadFile(path); err == nil {
		info, loadErr := loadIPDB(data, "外部库", path)
		if loadErr == nil {
			st := getSettings(a.DB)
			a.saveIPDBInfo(info, st["ipdb_source_url"], st["ipdb_etag"], st["ipdb_last_modified"])
			log.Printf("已加载外部 IP 库：%s（%d 字节）", info.SHA256[:16], info.Size)
			return nil
		}
		log.Printf("外部 IP 库无效，回退内置库: %v", loadErr)
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("读取外部 IP 库失败，回退内置库: %v", err)
	}

	loadIPDB(ip2regionV4Data, "内置库", "")
	info := currentIPDBInfo()
	a.saveIPDBInfo(info, getSettings(a.DB)["ipdb_source_url"], "", "")
	if info.SHA256 == "" {
		return errors.New("内置 IP 库未能加载")
	}
	return nil
}

func (a *App) saveIPDBInfo(info ipdbRuntimeInfo, sourceURL, etag, lastModified string) {
	st := getSettings(a.DB)
	loaded := info.LoadedAt.Format("2006-01-02 15:04")
	if info.LoadedAt.IsZero() {
		loaded = nowStr()
	}
	date := ipdbEmbeddedDate
	if info.Source != "内置库" {
		date = info.LoadedAt.Format("2006-01-02")
		if st["ipdb_sha256"] == info.SHA256 && st["ipdb_data_date"] != "" {
			date = st["ipdb_data_date"]
		}
	}
	values := map[string]string{
		"ipdb_source":        info.Source,
		"ipdb_sha256":        info.SHA256,
		"ipdb_size":          strconv.FormatInt(info.Size, 10),
		"ipdb_loaded_at":     loaded,
		"ipdb_data_date":     date,
		"ipdb_commit":        "",
		"ipdb_etag":          etag,
		"ipdb_last_modified": lastModified,
	}
	if info.Source == "内置库" {
		values["ipdb_commit"] = ipdbEmbeddedCommit
	}
	if strings.TrimSpace(sourceURL) != "" {
		values["ipdb_source_url"] = strings.TrimSpace(sourceURL)
	}
	for k, v := range values {
		if st[k] != v {
			_ = setSetting(a.DB, k, v)
		}
	}
}

func (a *App) installIPDB(data []byte, source, sourceURL, etag, lastModified string) (ipdbRuntimeInfo, error) {
	if err := validateIPDB(data); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	path := a.ipdbFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ipdbRuntimeInfo{}, err
	}

	if _, err := os.Stat(path); err == nil {
		if _, err := a.backupIPDBFile(); err != nil {
			return ipdbRuntimeInfo{}, fmt.Errorf("备份旧 IP 库失败：%w", err)
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".ipdb-*.tmp")
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return ipdbRuntimeInfo{}, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return ipdbRuntimeInfo{}, err
	}
	if err := tmp.Close(); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return ipdbRuntimeInfo{}, err
	}

	info, err := loadIPDB(data, source, path)
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	a.saveIPDBInfo(info, sourceURL, etag, lastModified)
	a.invalidateVisitMapCache()
	return info, nil
}

func (a *App) backupIPDBFile() (string, error) {
	src := a.ipdbFilePath()
	if _, err := os.Stat(src); err != nil {
		return "", nil
	}
	if err := os.MkdirAll(a.ipdbBackupDir(), 0o755); err != nil {
		return "", err
	}
	name := "ip2region_v4-" + time.Now().Format("20060102-150405.000000000") + ".xdb"
	dst := filepath.Join(a.ipdbBackupDir(), name)
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	_ = os.Chmod(dst, 0o644)
	a.pruneIPDBBackups()
	return dst, nil
}

func (a *App) pruneIPDBBackups() {
	files := a.ipdbBackupFiles()
	if len(files) <= ipdbMaxBackups {
		return
	}
	for _, f := range files[:len(files)-ipdbMaxBackups] {
		_ = os.Remove(filepath.Join(a.ipdbBackupDir(), f))
	}
}

type ipdbBackup struct {
	Name string
	Size int64
	At   time.Time
}

func (a *App) ipdbBackupFiles() []string {
	entries, err := os.ReadDir(a.ipdbBackupDir())
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".xdb") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func (a *App) ipdbBackups() []ipdbBackup {
	var out []ipdbBackup
	for _, name := range a.ipdbBackupFiles() {
		full := filepath.Join(a.ipdbBackupDir(), name)
		fi, err := os.Stat(full)
		if err != nil {
			continue
		}
		out = append(out, ipdbBackup{Name: name, Size: fi.Size(), At: fi.ModTime()})
	}
	return out
}

func (a *App) rollbackIPDB() (ipdbRuntimeInfo, error) {
	files := a.ipdbBackupFiles()
	if len(files) == 0 {
		return ipdbRuntimeInfo{}, errors.New("没有可回滚的 IP 库备份")
	}
	name := files[len(files)-1]
	full := filepath.Join(a.ipdbBackupDir(), name)
	data, err := os.ReadFile(full)
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	if err := validateIPDB(data); err != nil {
		return ipdbRuntimeInfo{}, fmt.Errorf("备份文件无效：%w", err)
	}
	path := a.ipdbFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ipdb-rollback-*.tmp")
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return ipdbRuntimeInfo{}, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return ipdbRuntimeInfo{}, err
	}
	if err := tmp.Close(); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, path); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	info, err := loadIPDB(data, "回滚备份", path)
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	a.saveIPDBInfo(info, getSettings(a.DB)["ipdb_source_url"], "", "")
	a.invalidateVisitMapCache()
	_ = os.Remove(full)
	return info, nil
}

func (a *App) resetIPDBToBuiltin() (ipdbRuntimeInfo, error) {
	if _, err := a.backupIPDBFile(); err != nil {
		return ipdbRuntimeInfo{}, err
	}
	_ = os.Remove(a.ipdbFilePath())
	info, err := loadIPDB(ip2regionV4Data, "内置库", "")
	if err != nil {
		return ipdbRuntimeInfo{}, err
	}
	a.saveIPDBInfo(info, getSettings(a.DB)["ipdb_source_url"], "", "")
	_ = setSetting(a.DB, "ipdb_etag", "")
	_ = setSetting(a.DB, "ipdb_last_modified", "")
	a.invalidateVisitMapCache()
	return info, nil
}

func (a *App) invalidateVisitMapCache() {
	a.visitMapMu.Lock()
	a.visitMapAt = time.Time{}
	a.visitMapMu.Unlock()
}

func validateIPDBSourceURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ipdbDefaultSourceURL, nil
	}
	if strings.ContainsAny(raw, "\r\n\t ") {
		return "", errors.New("更新源地址不能包含空白字符")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("更新源地址无效：%w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", errors.New("更新源必须使用 HTTPS")
	}
	if u.User != nil {
		return "", errors.New("更新源地址不能包含账号密码")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return "", errors.New("更新源缺少主机名")
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return "", errors.New("更新源不能指向本机地址")
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return "", errors.New("更新源不能指向内网或保留地址")
	}
	return u.String(), nil
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast())
}

func checkIPDBPublicHost(u *url.URL) error {
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return errors.New("更新源不能指向内网或保留地址")
	}
	return nil
}

var ipdbHTTPClient = &http.Client{
	Timeout: 180 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("更新源重定向次数过多")
		}
		if _, err := validateIPDBSourceURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	},
}

func fetchIPDB(sourceURL, etag, lastModified string) ([]byte, string, string, error) {
	sourceURL, err := validateIPDBSourceURL(sourceURL)
	if err != nil {
		return nil, "", "", err
	}
	u, _ := url.Parse(sourceURL)
	if err := checkIPDBPublicHost(u); err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequest(http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("User-Agent", "myblog-ipdb-updater/"+appVersion)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	if lastModified != "" {
		req.Header.Set("If-Modified-Since", lastModified)
	}

	resp, err := ipdbHTTPClient.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, lastModified, errIPDBNotModified
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", "", fmt.Errorf("更新源返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > ipdbMaxBytes {
		return nil, "", "", fmt.Errorf("更新源文件过大（%d 字节）", resp.ContentLength)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, ipdbMaxBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if len(data) > ipdbMaxBytes {
		return nil, "", "", fmt.Errorf("更新源文件超过 %d 字节", ipdbMaxBytes)
	}
	if err := validateIPDB(data); err != nil {
		return nil, "", "", fmt.Errorf("下载的 IP 库无效：%w", err)
	}
	return data, resp.Header.Get("ETag"), resp.Header.Get("Last-Modified"), nil
}

func ipdbDateFromHeader(raw string) string {
	if t, err := http.ParseTime(raw); err == nil {
		return t.Format("2006-01-02")
	}
	return time.Now().Format("2006-01-02")
}

func (a *App) updateIPDBFromURL(sourceURL string) (string, error) {
	a.ipdbUpdateMu.Lock()
	defer a.ipdbUpdateMu.Unlock()

	sourceURL, err := validateIPDBSourceURL(sourceURL)
	if err != nil {
		return "", err
	}
	st := getSettings(a.DB)
	etag := ""
	lastModified := ""
	if strings.TrimSpace(st["ipdb_etag_url"]) == sourceURL {
		etag = st["ipdb_etag"]
		lastModified = st["ipdb_last_modified"]
	}
	data, newETag, newLastModified, err := fetchIPDB(sourceURL, etag, lastModified)
	if errors.Is(err, errIPDBNotModified) {
		_ = setSetting(a.DB, "ipdb_last_check", nowStr())
		_ = setSetting(a.DB, "ipdb_last_result", "已是最新（304）")
		return "已是最新，无需替换", nil
	}
	if err != nil {
		_ = setSetting(a.DB, "ipdb_last_check", nowStr())
		_ = setSetting(a.DB, "ipdb_last_result", "检查失败："+err.Error())
		return "", err
	}

	sha := ipdbSHA256(data)
	if info := currentIPDBInfo(); info.SHA256 == sha {
		_ = setSetting(a.DB, "ipdb_etag", newETag)
		_ = setSetting(a.DB, "ipdb_etag_url", sourceURL)
		_ = setSetting(a.DB, "ipdb_last_modified", newLastModified)
		_ = setSetting(a.DB, "ipdb_last_check", nowStr())
		_ = setSetting(a.DB, "ipdb_last_result", "已是最新，SHA256 未变化")
		return "已是最新，SHA256 未变化", nil
	}

	info, err := a.installIPDB(data, "在线更新", sourceURL, newETag, newLastModified)
	if err != nil {
		_ = setSetting(a.DB, "ipdb_last_check", nowStr())
		_ = setSetting(a.DB, "ipdb_last_result", "替换失败："+err.Error())
		return "", err
	}
	_ = setSetting(a.DB, "ipdb_etag_url", sourceURL)
	_ = setSetting(a.DB, "ipdb_last_check", nowStr())
	_ = setSetting(a.DB, "ipdb_data_date", ipdbDateFromHeader(newLastModified))
	_ = setSetting(a.DB, "ipdb_last_result", "已更新到 "+info.SHA256[:16])
	log.Printf("IP 库已更新：%s（%d 字节，来源 %s）", info.SHA256[:16], info.Size, sourceURL)
	return "已更新到 " + info.SHA256[:16], nil
}

func (a *App) maybeAutoUpdateIPDB() {
	st := getSettings(a.DB)
	if st["ipdb_auto_enabled"] != "1" {
		return
	}
	hours := parseIntDefault(st["ipdb_check_hours"], ipdbDefaultHours)
	if hours < 6 {
		hours = 6
	}
	if hours > 720 {
		hours = 720
	}
	if lastCheck, err := time.ParseInLocation("2006-01-02 15:04", st["ipdb_last_check"], time.Local); err == nil {
		if time.Since(lastCheck) < time.Duration(hours)*time.Hour {
			return
		}
	}
	sourceURL := firstNonEmpty(st["ipdb_source_url"], ipdbDefaultSourceURL)
	msg, err := a.updateIPDBFromURL(sourceURL)
	if err != nil {
		log.Printf("IP 库定期更新失败：%v", err)
		return
	}
	log.Printf("IP 库定期更新：%s", msg)
}

func (a *App) startIPDBUpdater() {
	a.background(func() {
		timer := time.NewTimer(time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-a.stop:
				return
			case <-timer.C:
			}
			a.maybeAutoUpdateIPDB()
			timer.Reset(30 * time.Minute)
		}
	})
}
