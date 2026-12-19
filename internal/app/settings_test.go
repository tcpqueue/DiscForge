package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreferences(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("AppData", d)
	path, e := settingsPath()
	if e != nil || filepath.Dir(filepath.Dir(path)) != d {
		t.Skip("No isolated user settings")
	}
	p := Preferences{Rate: 2, Sort: 3, Reverse: true, Eject: true, Width: 1100, Height: 765, Stage: d}
	if e = p.Save(); e != nil || LoadPreferences() != p {
		t.Fatal(e, LoadPreferences())
	}
	if e = os.WriteFile(path, []byte("{\"Rate\":8}"), 0600); e != nil || LoadPreferences() != defaults() {
		t.Fatal(e, LoadPreferences())
	}
}
