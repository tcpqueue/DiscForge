package storage

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsVolumeKey(t *testing.T) {
	const id = "aabbccdd-0000-1111-2222-333344445555"
	for path, want := range map[string]string{
		`\\?\Volume{` + id + `}\dir\folder`: "guid:" + id,
		`\\?\UNC\Host\Share\test`:           `unc:host\share`,
		`\\?\UNC\Host\different`:            `unc:host\different`,
		`\\?\Z:\a`:                          "", `\\?\UNC\host`: "", `\\?\Volume{}\test`: "",
	} {
		if got := volumeKey(path); got != want {
			t.Fatal(path, got, want)
		}
	}
	dir := t.TempDir()
	a, e := volumeID(dir)
	if e != nil {
		t.Fatal(e)
	}
	b, e := volumeID(filepath.Dir(dir))
	if e != nil {
		t.Fatal(e)
	}
	if strings.HasPrefix(a, "guid:") && a != b {
		t.Fatal("same local volume not identified")
	}
	t.Log("GUID lookup", strings.HasPrefix(a, "guid:"))
}

func TestWindowsFallbackVolumeCase(t *testing.T) {
	a, err := fallbackVolumeID(`C:\Data\Stage`)
	if err != nil {
		t.Fatal(err)
	}
	b, err := fallbackVolumeID(`c:\DATA\stage`)
	if err != nil || a != b {
		t.Fatal(a, b, err)
	}
	other, err := fallbackVolumeID(`C:\Data\Backup`)
	if err != nil || a == other {
		t.Fatal("different directories merged", a, other, err)
	}
	var sizes []int64
	err = checkPair("first", 2, "second", 3, a, b, func(_ string, n int64) error { sizes = append(sizes, n); return nil })
	if err != nil || len(sizes) != 2 || sizes[0] != 5 || sizes[1] != 3 {
		t.Fatal(sizes, err)
	}
}
