package storage

import (
	"fmt"
	"golang.org/x/sys/unix"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

func available(dir string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	unit := s.Frsize
	if unit == 0 {
		unit = s.Bsize
	}
	if unit <= 0 || uint64(s.Bavail) > math.MaxUint64/uint64(unit) {
		return 0, fmt.Errorf("文件系统容量异常")
	}
	return uint64(s.Bavail) * uint64(unit), nil
}
func volumeID(dir string) (string, error) {
	var s syscall.Stat_t
	e := syscall.Stat(dir, &s)
	return strconv.FormatUint(uint64(s.Dev), 10), e
}

// Probe both exclusive installation mechanisms before reading a large
// source. Never fall back to a check followed by a replacing rename.
func checkPublish(dir string) error {
	sub, e := os.MkdirTemp(dir, ".discforge-probe-*")
	if e != nil {
		return e
	}
	defer os.Remove(sub)
	src, dst := filepath.Join(sub, "from"), filepath.Join(sub, "to")
	if e = os.WriteFile(src, nil, 0600); e != nil {
		return e
	}
	defer os.Remove(src)
	defer os.Remove(dst)
	if e = Publish(src, dst); e != nil {
		return fmt.Errorf("目标文件系统不支持安全保存，请更换目录：%w", e)
	}
	return nil
}
func SyncDir(dir string) error {
	f, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func Replace(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(to))
}

// Publish installs a checked file without racing a competing creator.
func Publish(from, to string) error {
	e := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if e == unix.ENOSYS || e == unix.EINVAL || e == unix.EOPNOTSUPP {
		// A link is also exclusive. The caller removes its temporary name.
		if err := os.Link(from, to); err != nil {
			return err
		}
	} else if e != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: e}
	}
	return SyncDir(filepath.Dir(to))
}
