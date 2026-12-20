package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func NewOutput(path string) error {
	if e := NewPath(path); e != nil {
		return e
	}
	return checkPublish(filepath.Dir(path))
}

func CheckPair(a string, sizeA int64, b string, sizeB int64) error {
	first, e := volumeID(a)
	if e != nil {
		return e
	}
	second, e := volumeID(b)
	if e != nil {
		return e
	}
	return checkPair(a, sizeA, b, sizeB, first, second, Check)
}

// Even a shared filesystem can enforce different quotas per directory.
// Check the second destination independently of the combined budget.
func checkPair(a string, sizeA int64, b string, sizeB int64, first, second string, check func(string, int64) error) error {
	if sizeA < 0 || sizeB < 0 {
		return fmt.Errorf("所需空间超出范围")
	}
	if first != "" && first == second {
		sizeA += sizeB
	}
	if e := check(a, sizeA); e != nil {
		return e
	}
	return check(b, sizeB)
}

// NewPath is advisory only. Actual output files always use O_EXCL.
func NewPath(path string) error {
	_, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return fmt.Errorf("%s 已存在，请另选文件名：%w", path, os.ErrExist)
}

func Check(dir string, size int64) error {
	if size < 0 {
		return fmt.Errorf("所需空间超出范围")
	}
	free, err := available(dir)
	if err != nil {
		return fmt.Errorf("无法检查 %s 可用空间：%w", dir, err)
	}
	if uint64(size) > free {
		return fmt.Errorf("%s 空间不足，至少需要 %.1f MiB，当前可用 %.1f MiB", dir, float64(size)/(1<<20), float64(free)/(1<<20))
	}
	return nil
}

// Prefer a disk-backed user cache over /tmp on Linux. Callers create
// exclusive files or private per-job directories underneath this path.
func StageDir() (string, error) {
	dir := os.Getenv("DISCFORGE_TEMP")
	if dir == "" {
		if runtime.GOOS == "windows" {
			dir = os.TempDir()
		} else {
			base, e := os.UserCacheDir()
			if e != nil {
				return "", e
			}
			dir = filepath.Join(base, "discforge", "staging")
		}
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("DISCFORGE_TEMP 需要指定绝对路径")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return "", e
	}
	return dir, nil
}
