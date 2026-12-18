package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"discforge/disc"
)

func TestRejectChangedImage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sample.iso")
	base := disc.New("ISO", "ISO")
	if err := base.Root.Folder("before"); err != nil {
		t.Fatal(err)
	}
	if err := base.Save(p); err != nil {
		t.Fatal(err)
	}
	v, f, err := loadImage(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = v.Root.Folder("new"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	modified := info.ModTime().Add(-time.Hour)
	if err = os.Chtimes(p, modified, modified); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if backup, err := appendImage(v, p); err == nil || backup != "" {
		t.Fatal("unexpected replacement of changed image", backup, err)
	}
	after, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed source", err)
	}
}

func TestAppendImageKeepsUndoReader(t *testing.T) {
	dir := t.TempDir()
	src, p := filepath.Join(dir, "sample.txt"), filepath.Join(dir, "sample.iso")
	if err := os.WriteFile(src, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	base := disc.New("ISO", "test")
	if _, err := base.Root.Add(src); err != nil {
		t.Fatal(err)
	}
	if err := base.Save(p); err != nil {
		t.Fatal(err)
	}
	v, f, err := loadImage(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	undo := v.Clone()
	if err = v.Root.Folder("new"); err != nil {
		t.Fatal(err)
	}
	backup, err := appendImage(v, p)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = undo.Root.Find("sample.txt").Stream(undo.R, &out); err != nil || out.String() != "original" {
		t.Fatal(err, out.String())
	}
	if f.Name() != backup {
		t.Fatal("undo is not reading from backup")
	}
	for path, added := range map[string]bool{p: true, backup: false} {
		q, file, err := loadImage(path)
		if err != nil {
			t.Fatal(err)
		}
		file.Close()
		if (q.Root.Find("new") != nil) != added {
			t.Fatal(path, added)
		}
	}
}
