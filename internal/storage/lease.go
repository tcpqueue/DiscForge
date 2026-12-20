package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Keep the lock outside the staging tree. A volume can be removable or shared.
// We only reclaim a private tree if a matching per-user journal and marker
// survived a crash. We do not sweep files by extension, age or prefix alone.
type Lease struct {
	Dir    string
	file   *os.File
	record string
}

func ledger() (string, error) {
	dir, e := os.UserCacheDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "discforge", "leases"), nil
}

// PreferredStage resolves a saved setting. Explicit command-line paths
// bypass this step and take precedence over the environment.
func PreferredStage(saved string) string {
	if os.Getenv("DISCFORGE_TEMP") != "" {
		return ""
	}
	return saved
}
func LeaseDir(preferred string) (*Lease, error) {
	if preferred == "" {
		var e error
		preferred, e = StageDir()
		if e != nil {
			return nil, e
		}
	}
	journal, e := ledger()
	if e != nil {
		return nil, e
	}
	return leaseAt(journal, preferred)
}
func leaseAt(journal, base string) (*Lease, error) {
	if !filepath.IsAbs(base) {
		return nil, errors.New("暂存目录必须为绝对路径")
	}
	base, e := filepath.EvalSymlinks(base)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(journal, 0700); e != nil {
		return nil, e
	}
	var key [32]byte
	if _, e = rand.Read(key[:]); e != nil {
		return nil, e
	}
	id, secret := hex.EncodeToString(key[:16]), hex.EncodeToString(key[16:])
	path := filepath.Join(base, "discforge.work-"+id)
	// Cleaners only enumerate 32-digit records. Keep the same handle
	// locked across publication, so cleanAt can never win the first lock.
	record := filepath.Join(journal, id)
	f, e := openRecord(record+".pending", true)
	if e != nil {
		return nil, e
	}
	ready := false
	defer func() {
		if !ready {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if e = lock(f); e != nil {
		return nil, e
	}
	if _, e = f.WriteString(secret + "\n" + path); e != nil {
		return nil, e
	}
	if e = f.Sync(); e != nil {
		return nil, e
	}
	if e = Publish(f.Name(), record); e != nil {
		return nil, e
	}
	// Publish can use an exclusive hard link on older Linux kernels.
	_ = os.Remove(f.Name())
	if e = os.Mkdir(path, 0700); e != nil {
		_ = os.Remove(record)
		return nil, e
	}
	if e = os.WriteFile(filepath.Join(path, ".owner"), []byte(secret), 0600); e != nil {
		_ = os.Remove(filepath.Join(path, ".owner"))
		_ = os.Remove(path)
		_ = os.Remove(record)
		return nil, e
	}
	ready = true
	return &Lease{Dir: path, file: f, record: record}, nil
}
func (l *Lease) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	e := reclaim(f, filepath.Base(l.record))
	// Unpublish before dropping the lock. A concurrent cleaner may
	// have opened this record but must not take it over on release.
	if e == nil {
		e = os.Remove(l.record)
	}
	return errors.Join(e, f.Close())
}
func reclaim(f *os.File, id string) error {
	buf, err := io.ReadAll(io.LimitReader(io.NewSectionReader(f, 0, 1<<16), 1<<16))
	if err != nil {
		return err
	}
	secret, path, ok := strings.Cut(string(buf), "\n")
	if !ok || len(secret) != 32 || len(id) != 32 || !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Base(path) != "discforge.work-"+id {
		return fmt.Errorf("暂存目录记录无效")
	}
	if _, e := hex.DecodeString(secret + id); e != nil {
		return e
	}
	resolved, e := filepath.EvalSymlinks(path)
	if e != nil {
		return e
	}
	if resolved != path {
		return errors.New("暂存路径已重定向")
	}
	marker := filepath.Join(path, ".owner")
	info, e := os.Lstat(marker)
	if e != nil || !info.Mode().IsRegular() || info.Size() != 32 {
		return errors.New("暂存目录标识无效")
	}
	b, e := os.ReadFile(marker)
	if e != nil || string(b) != secret {
		return errors.New("暂存目录标识不匹配")
	}
	return os.RemoveAll(path)
}
func CleanStale() {
	dir, e := ledger()
	if e == nil {
		cleanAt(dir)
	}
}
func cleanAt(dir string) {
	files, _ := os.ReadDir(dir)
	for _, entry := range files {
		name := entry.Name()
		if !entry.Type().IsRegular() || len(name) != 32 {
			continue
		}
		if _, e := hex.DecodeString(name); e != nil {
			continue
		}
		f, e := openRecord(filepath.Join(dir, name), false)
		if e != nil {
			continue
		}
		if lock(f) != nil {
			f.Close()
			continue
		}
		l := Lease{file: f, record: f.Name()}
		_ = l.Close()
	}
}
