package main

import (
	"bytes"
	"discforge/disc"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageDragCleanup(t *testing.T) {
	prev := vol
	defer func() { vol = prev }()
	vol = disc.New("ISO", "test")
	base := t.TempDir()
	t.Setenv("DISCFORGE_TEMP", base)
	good := &disc.Node{Name: "test", Inline: []byte("data"), Size: 4}
	missing := &disc.Node{Name: "missing", Source: filepath.Join(base, "does-not-exist"), Size: 4}
	if _, e := stageDrag([]*disc.Node{good, missing}); e == nil {
		t.Fatal("failed file accepted")
	}
	files, e := os.ReadDir(base)
	if e != nil || len(files) != 0 {
		t.Fatal("not cleaned", files, e)
	}
	hugeSize := int64(1) << 57
	if int64(int(hugeSize)) != hugeSize {
		t.Skip("requires 64-bit sizes")
	}
	huge := &disc.Node{Name: "huge", Source: missing.Source, Size: int(hugeSize)}
	if _, e = stageDrag([]*disc.Node{huge}); e == nil || !strings.Contains(e.Error(), "空间不足") {
		t.Fatal(e)
	}
	files, e = os.ReadDir(base)
	if e != nil || len(files) != 0 {
		t.Fatal(files, e)
	}
	p, e := stageDrag([]*disc.Node{good})
	if e != nil || filepath.Dir(p) != base {
		t.Fatal(p, e)
	}
	b, e := os.ReadFile(filepath.Join(p, "test"))
	if e != nil || string(b) != "data" {
		t.Fatal(e)
	}
}
func TestLongImageBackup(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, strings.Repeat("b", 249)+".iso")
	base := disc.New("ISO", "sample")
	if e := base.Save(p); e != nil {
		t.Fatal(e)
	}
	initial, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	base.Root.Kids = []*disc.Node{{Name: "Missing", Source: filepath.Join(dir, "missing"), Size: 100}}
	if e = base.Save(p); !errors.Is(e, os.ErrExist) {
		t.Fatal(e)
	}
	v, f, e := loadImage(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = v.Root.Folder("new"); e != nil {
		t.Fatal(e)
	}
	backup, e := appendImage(v, p)
	if e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(backup)
	if e != nil || !bytes.Equal(b, initial) {
		t.Fatal("lost backup", e)
	}
	q, src, e := loadImage(p)
	if e != nil {
		t.Fatal(e)
	}
	defer src.Close()
	if q.Root.Find("new") == nil {
		t.Fatal("missing addition")
	}
}
func TestRandomCapacityPreflight(t *testing.T) {
	for _, rev := range []int{0x102, 0x150, 0x200, 0x201, 0x250, 0x260} {
		v := disc.New("UDF", "check")
		if e := v.SetUDFRevision(rev); e != nil {
			t.Fatal(e)
		}
		v.Root.Kids = []*disc.Node{{Name: "Missing", Source: "no-payload", Size: 470 * disc.B}}
		f, e := os.CreateTemp(t.TempDir(), "rand")
		if e != nil {
			t.Fatal(e)
		}
		_, e = v.PrepareRandomUDF(f, 0, 768)
		st, err := f.Stat()
		f.Close()
		if e == nil || err != nil || st.Size() != 0 || strings.Contains(e.Error(), "no-payload") {
			t.Fatal(rev, e, err)
		}
		t.Logf("%x refused before accessing payload: %v", rev, e)
	}
}
