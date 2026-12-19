package main

import (
	"path/filepath"
	"testing"
)

func TestEnvironmentOverridesMissingStage(t *testing.T) {
	old := preferences
	defer func() { preferences = old }()
	missing := filepath.Join(t.TempDir(), "gone")
	preferences.Stage = missing
	t.Setenv("DISCFORGE_TEMP", t.TempDir())
	if e := setStage(missing); e != nil || preferences.Stage != missing {
		t.Fatal(e)
	}
	t.Setenv("DISCFORGE_TEMP", "")
	if e := setStage(missing); e == nil {
		t.Fatal("accepted missing directory")
	}
}

func TestHiddenWaitSuppressesDialogs(t *testing.T) {
	prev := hiddenWait
	hiddenWait = true
	defer func() { hiddenWait = prev }()
	if review("preview", "file", true) || review("report", "details", false) || confirm("continue") {
		t.Fatal("accepted after close")
	}
}
