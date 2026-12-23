package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

// 暂存和实际恢复可能相隔多天。替换任何文件前，重新核对暂存目录。
func verifyPendingFiles(p pendingRestore) error {
	if p.ManifestDigest == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(p.Dir, "backup.json"))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != p.ManifestDigest {
		return errors.New("备份清单发生变化")
	}
	var manifest backupManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	err = filepath.WalkDir(p.Dir, func(file string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(p.Dir, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !d.Type().IsRegular() {
			return fmt.Errorf("文件类型异常 %s", name)
		}
		if name == "backup.json" {
			return nil
		}
		expected, ok := manifest.Checksums[name]
		if !ok {
			return fmt.Errorf("多出文件 %s", name)
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != expected {
			return fmt.Errorf("文件内容变化 %s", name)
		}
		delete(manifest.Checksums, name)
		return nil
	})
	if err != nil {
		return err
	}
	if len(manifest.Checksums) > 0 {
		return errors.New("缺少备份文件")
	}
	return nil
}

// 在整个替换过程成功前保留所有原件。回滚按相反顺序进行，包括 SQLite 旁文件。
type restoreMove struct {
	target, saved string
	installed     bool
}

func replaceRestoreFiles(cfg Config, staging, stamp string) (result error) {
	var moves []restoreMove
	defer func() {
		for i := len(moves) - 1; i >= 0; i-- {
			m := moves[i]
			if result == nil {
				if m.saved != "" {
					if err := os.RemoveAll(m.saved); err != nil {
						log.Printf("清理恢复前文件失败 %v", err)
					}
				}
				continue
			}
			if m.installed {
				if err := os.RemoveAll(m.target); err != nil {
					result = errors.Join(result, err)
					continue
				}
			}
			if m.saved != "" {
				if err := os.Rename(m.saved, m.target); err != nil {
					result = errors.Join(result, fmt.Errorf("回滚失败，原件保留在 %s: %w", m.saved, err))
				}
			}
		}
	}()
	install := func(target, source string, isDir bool) error {
		m := restoreMove{target: target}
		if fi, err := os.Lstat(target); err == nil {
			if (isDir && !fi.IsDir()) || (!isDir && !fi.Mode().IsRegular()) {
				return fmt.Errorf("目标类型不匹配 %s", target)
			}
			m.saved = target + ".before-restore-" + stamp
			if _, err := os.Lstat(m.saved); !os.IsNotExist(err) {
				return fmt.Errorf("无法保留原件 %s", target)
			}
			if err := os.Rename(target, m.saved); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		moves = append(moves, m)
		if source == "" {
			return nil
		}
		if err := os.Rename(source, target); err != nil {
			return err
		}
		moves[len(moves)-1].installed = true
		return nil
	}
	placeFile := func(dst, src string, mode os.FileMode) error {
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		temp := dst + ".restore-" + stamp
		if err := copyFile(src, temp, mode); err != nil {
			return err
		}
		defer os.Remove(temp)
		return install(dst, temp, false)
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := install(cfg.DBPath+suffix, "", false); err != nil {
			return err
		}
	}
	if err := placeFile(cfg.DBPath, filepath.Join(staging, "data", "blog.db"), 0600); err != nil {
		return err
	}
	src := filepath.Join(staging, "static", "uploads")
	if err := os.MkdirAll(src, 0755); err != nil {
		return err
	}
	if err := install(cfg.UploadDir, src, true); err != nil {
		return err
	}
	for _, name := range backupStyles {
		from := filepath.Join(staging, "static", name)
		if _, err := os.Stat(from); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := placeFile(filepath.Join(cfg.BaseDir, "static", name), from, 0644); err != nil {
			return err
		}
	}
	return nil
}
