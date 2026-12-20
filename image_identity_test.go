package main

import (
	"discforge/disc"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditReplacedSourcePath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "source.iso")
	dst := filepath.Join(dir, "output.iso")
	if e := disc.New("ISO", "old").Save(p); e != nil {
		t.Fatal(e)
	}
	v, f, e := loadImage(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = os.Rename(p, p+".old"); e != nil {
		t.Skip("platform locks the original path", e)
	}
	if e = disc.New("ISO", "new").Save(p); e != nil {
		t.Fatal(e)
	}
	if e = v.WithSourceCheck(f.check).Save(dst); e == nil {
		t.Error("published from detached source file")
	}
	if _, e = os.Stat(dst); !os.IsNotExist(e) {
		t.Fatal("output left behind")
	}
}
func TestAuditPartialSector(t *testing.T) {
	p := filepath.Join(t.TempDir(), "short.iso")
	if e := disc.New("ISO", "test").Save(p); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(p)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Truncate(p, st.Size()+1); e != nil {
		t.Fatal(e)
	}
	if _, f, e := loadImage(p); e == nil {
		f.Close()
		t.Fatal("GUI accepted a partial sector")
	}
}
