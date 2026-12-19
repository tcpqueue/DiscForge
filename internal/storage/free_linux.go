package storage

import (
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"syscall"
)

func available(dir string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return uint64(s.Bavail) * uint64(s.Bsize), nil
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
