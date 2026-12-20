package main

import (
	"discforge/disc"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Simulate a filesystem that lets the chosen path be replaced while open.
// The production opener and its sharing flags are unchanged.
func TestAuditSharedPathWindows(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "old.iso")
	dst := filepath.Join(dir, "other.iso")
	if e := disc.New("ISO", "old").Save(p); e != nil {
		t.Fatal(e)
	}
	ptr, e := syscall.UTF16PtrFromString(p)
	if e != nil {
		t.Fatal(e)
	}
	h, e := syscall.CreateFile(ptr, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	file := os.NewFile(uintptr(h), p)
	defer file.Close()
	st, e := file.Stat()
	if e != nil {
		t.Fatal(e)
	}
	src := &imageSource{File: file, info: st}
	v, e := disc.Open(src, 0, int(st.Size()/disc.B))
	if e != nil {
		t.Fatal(e)
	}
	if e = src.check(); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(p, p+".bak"); e != nil {
		t.Fatal(e)
	}
	if e = disc.New("ISO", "new").Save(p); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(p, st.ModTime(), st.ModTime()); e != nil {
		t.Fatal(e)
	}
	n, e := os.Stat(p)
	if e != nil || n.Size() != st.Size() || !n.ModTime().Equal(st.ModTime()) {
		t.Fatal("invalid shared test", e)
	}
	if e = v.WithSourceCheck(src.check).Save(dst); e == nil {
		t.Fatal("published from detached source")
	}
	if _, e = os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("output left behind")
	}
}
