package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pet-vocab/internal/logging"
)

const (
	appDataFolderName = "PetVocab"
	dbFileName        = "pet-vocab.db"
)

// appDataDir 返回当前用户的 PetVocab 数据目录（Windows 上是 %APPDATA%\PetVocab）。
func appDataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("获取用户配置目录失败: %w", err)
	}
	dir := filepath.Join(base, appDataFolderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建应用数据目录 %s 失败: %w", dir, err)
	}
	return dir, nil
}

// appDatabasePath 返回用户数据目录下的数据库路径。
// 旧版本把数据库写在程序所在目录（安装到 Program Files 后普通用户无法写入）；
// 如果新位置还没有数据库，会优先从最近的旧位置复制一份，保留已有的学习进度。
func appDatabasePath() (string, error) {
	dir, err := appDataDir()
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, dbFileName)
	if _, err := os.Stat(target); err == nil {
		return target, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("检查数据库 %s 失败: %w", target, err)
	}

	for _, legacy := range legacyDatabaseCandidates() {
		if filepath.Clean(legacy) == filepath.Clean(target) {
			continue
		}
		info, err := os.Stat(legacy)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := copyFileAtomic(legacy, target); err != nil {
			logging.Warnf("迁移旧数据库失败（%s -> %s）: %v", legacy, target, err)
			continue
		}
		logging.Infof("已迁移旧数据库: %s -> %s", legacy, target)
		break
	}
	return target, nil
}

// legacyDatabaseCandidates 返回旧版本可能写入的数据库位置，按修改时间从新到旧排序。
func legacyDatabaseCandidates() []string {
	seen := make(map[string]bool)
	candidates := make([]string, 0, 2)
	add := func(dir string) {
		if dir == "" {
			return
		}
		path := filepath.Join(filepath.Clean(dir), dbFileName)
		key := strings.ToLower(path)
		if seen[key] {
			return
		}
		seen[key] = true
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			candidates = append(candidates, path)
		}
	}

	if exe, err := os.Executable(); err == nil {
		add(filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		add(wd)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		infoI, errI := os.Stat(candidates[i])
		infoJ, errJ := os.Stat(candidates[j])
		if errI != nil || errJ != nil {
			return false
		}
		return infoI.ModTime().After(infoJ.ModTime())
	})
	return candidates
}

// copyFileAtomic 先写临时文件再改名，避免迁移中途失败留下半个数据库。
func copyFileAtomic(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".pet-vocab-migrate-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	logging.Debugf("复制旧数据库 %s -> %s（%d 字节）", src, dst, info.Size())
	return nil
}
