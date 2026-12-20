package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "缓存")
	t.Setenv("DISCFORGE_TEMP", dir)
	got, err := StageDir()
	if err != nil || got != dir {
		t.Fatal(got, err)
	}
	if e := Check(dir, 1); e != nil {
		t.Fatal(e)
	}
	if Check(dir, 1<<62) == nil || Check(dir, -1) == nil {
		t.Fatal("impossible size")
	}
	if !errors.Is(NewPath(dir), os.ErrExist) {
		t.Fatal("existing output")
	}
	other := t.TempDir()
	if PreferredStage(other) != "" {
		t.Fatal("saved preference overrode environment")
	}
	l, e := LeaseDir(other)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if filepath.Dir(l.Dir) != other {
		t.Fatal("explicit directory ignored", l.Dir)
	}
	if CheckPair(dir, 1, other, 2) != nil || CheckPair(dir, 1<<62, other, 1<<62) == nil {
		t.Fatal("same volume size check")
	}
	t.Setenv("DISCFORGE_TEMP", "relative")
	if _, err = StageDir(); err == nil {
		t.Fatal("relative cache path")
	}
}
