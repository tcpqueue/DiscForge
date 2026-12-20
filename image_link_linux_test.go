package main

import (
	"discforge/disc"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendRefusesLinkBeforeStaging(t *testing.T) {
	dir := t.TempDir()
	p, link := filepath.Join(dir, "source.iso"), filepath.Join(dir, "link.iso")
	if e := disc.New("ISO", "test").Save(p); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(p, link); e != nil {
		t.Fatal(e)
	}
	v, f, e := loadImage(link)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	// This nonexistent staged file would fail during construction.
	v.Root.Kids = append(v.Root.Kids, &disc.Node{Name: "missing", Source: filepath.Join(dir, "missing"), Size: 1})
	backup, e := appendImage(v, link)
	if backup != "" || e == nil || !strings.Contains(e.Error(), "符号链接") {
		t.Fatal(backup, e)
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 2 {
		t.Fatal(entries, e)
	}
}
