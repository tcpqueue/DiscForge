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
