package main

import (
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var logLevels = []string{"DEBUG", "INFO", "WARNING", "ERROR"}

type logSettings struct {
	Level    string
	MaxMB    int
	RotateMB int
	KeepDays int
	Interval int
}

func readLogSettings(db *sql.DB) logSettings {
	st := getSettings(db)
	cfg := logSettings{Level: "INFO", MaxMB: 200, RotateMB: 10, KeepDays: 30, Interval: 60}
	if v, ok := map[string]bool{"DEBUG": true, "INFO": true, "WARNING": true, "ERROR": true}[st["log_level"]]; ok && v {
		cfg.Level = st["log_level"]
	}
	num := func(key string, def, lo, hi int) int {
		n, err := strconv.Atoi(strings.TrimSpace(st[key]))
		if err != nil {
			n = def
		}
		if n < lo {
			n = lo
		}
		if n > hi {
			n = hi
		}
		return n
	}
	cfg.MaxMB = num("log_max_mb", 200, 5, 10240)
	cfg.RotateMB = num("log_rotate_mb", 10, 1, 1024)
	cfg.KeepDays = num("log_keep_days", 30, 1, 3650)
	cfg.Interval = num("log_clean_interval", 60, 5, 1440)
	if cfg.RotateMB > cfg.MaxMB {
		cfg.RotateMB = cfg.MaxMB
	}
	return cfg
}

type fileLogState struct {
	mu    sync.Mutex
	file  *os.File
	path  string
	db    *sql.DB
	cfg   logSettings
	cfgAt time.Time
}

var fileLog fileLogState

func startFileLogging(cfg Config, db *sql.DB) error {
	if err := os.MkdirAll(cfg.LogDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(cfg.LogDir, "app.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	fileLog.mu.Lock()
	if fileLog.file != nil {
		_ = fileLog.file.Close()
	}
	fileLog.file = f
	fileLog.path = path
	fileLog.db = db
	fileLog.cfg = readLogSettings(db)
	fileLog.cfgAt = time.Now()
	fileLog.mu.Unlock()
	log.SetOutput(io.MultiWriter(os.Stderr, &fileLogWriter{}))
	log.SetFlags(log.LstdFlags)
	go logCleanerLoop(db)
	return nil
}

func (s *fileLogState) settingsLocked() logSettings {
	if time.Since(s.cfgAt) > 10*time.Second {
		s.cfg = readLogSettings(s.db)
		s.cfgAt = time.Now()
	}
	return s.cfg
}

type fileLogWriter struct{}

func (fileLogWriter) Write(p []byte) (int, error) {
	fileLog.mu.Lock()
	defer fileLog.mu.Unlock()
	if fileLog.file == nil {
		return len(p), nil
	}
	cfg := fileLog.settingsLocked()
	limit := int64(cfg.RotateMB) * 1024 * 1024
	if fi, err := fileLog.file.Stat(); err == nil && fi.Size() >= limit {
		fileLog.rotateLocked()
	}
	if _, err := fileLog.file.Write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *fileLogState) rotateLocked() {
	if s.file == nil {
		return
	}
	_ = s.file.Close()
	for i := 8; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", s.path, i)
		dst := fmt.Sprintf("%s.%d", s.path, i+1)
		if _, err := os.Stat(src); err == nil {
			if i == 8 {
				_ = os.Remove(src)
			} else {
				_ = os.Rename(src, dst)
			}
		}
	}
	_ = os.Rename(s.path, s.path+".1")
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		s.file = f
	}
}

type logFileInfo struct {
	Name  string
	Path  string
	Size  int64
	Mtime time.Time
}

func logFiles(dir string) []logFileInfo {
	var out []logFileInfo
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, logFileInfo{Name: e.Name(), Path: filepath.Join(dir, e.Name()), Size: info.Size(), Mtime: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mtime.Before(out[j].Mtime) })
	return out
}

func logTotalSize(dir string) int64 {
	var total int64
	for _, f := range logFiles(dir) {
		total += f.Size
	}
	return total
}

func cleanupLogs(cfg Config, db *sql.DB, tag string) string {
	settings := readLogSettings(db)
	dir := cfg.LogDir
	files := logFiles(dir)
	if len(files) == 0 {
		return "没有日志文件"
	}
	cutoff := time.Now().Add(-time.Duration(settings.KeepDays) * 24 * time.Hour)
	var removed, freed, trimmed int64
	current := filepath.Join(dir, "app.log")
	for _, f := range files {
		if f.Path == current {
			continue
		}
		if f.Mtime.Before(cutoff) {
			if err := os.Remove(f.Path); err == nil {
				removed++
				freed += f.Size
			}
		}
	}
	capBytes := int64(settings.MaxMB) * 1024 * 1024
	total := logTotalSize(dir)
	for _, f := range logFiles(dir) {
		if total <= capBytes {
			break
		}
		if f.Path == current {
			continue
		}
		if err := os.Remove(f.Path); err == nil {
			removed++
			freed += f.Size
			total -= f.Size
		}
	}
	if total > capBytes {
		fileLog.mu.Lock()
		if fileLog.file != nil {
			_ = fileLog.file.Close()
			if size := trimFileTail(current, max64(capBytes/2, 64*1024)); size > 0 {
				trimmed += size
			}
			f, err := os.OpenFile(current, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err == nil {
				fileLog.file = f
			}
		}
		fileLog.mu.Unlock()
	}
	_ = setSetting(db, "log_last_clean", nowStr())
	msg := fmt.Sprintf("%s清理：删除 %d 个文件，释放 %s，瘦身 %s，现占用 %s", tag, removed, humanSize(freed), humanSize(trimmed), humanSize(logTotalSize(dir)))
	log.Printf("%s", msg)
	return msg
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func trimFileTail(path string, keep int64) int64 {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= keep {
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	if _, err := f.Seek(-keep, io.SeekEnd); err != nil {
		return 0
	}
	tail, err := io.ReadAll(f)
	if err != nil {
		return 0
	}
	if nl := strings.IndexByte(string(tail), '\n'); nl >= 0 && nl+1 < len(tail) {
		tail = tail[nl+1:]
	}
	if err := os.WriteFile(path, tail, 0o644); err != nil {
		return 0
	}
	return fi.Size() - int64(len(tail))
}

func logCleanerLoop(db *sql.DB) {
	last := time.Now()
	for {
		time.Sleep(15 * time.Second)
		cfg := readLogSettings(db)
		if time.Since(last) < time.Duration(cfg.Interval)*time.Minute {
			continue
		}
		last = time.Now()
		cleanupLogs(loadConfig(), db, "自动")
	}
}

func tailLog(path string, maxLines int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	const maxBytes = 256 * 1024
	start := fi.Size() - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}
