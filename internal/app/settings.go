package app

import (
	"discforge/internal/storage"
	"encoding/json"
	"os"
	"path/filepath"
)

type Preferences struct {
	AllowAutoSpeed, QuickVerify bool
	Rate, Sort                  int
	Reverse, Verify, Eject      bool
	Width, Height               int
	Stage                       string
}

func defaults() Preferences { return Preferences{Verify: true, Eject: true} }
func settingsPath() (string, error) {
	d, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(d, "discforge", "preferences.json"), nil
}
func LoadPreferences() Preferences {
	p, e := settingsPath()
	if e != nil {
		return defaults()
	}
	st, e := os.Lstat(p)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return defaults()
	}
	data, e := os.ReadFile(p)
	v := defaults()
	if e != nil || json.Unmarshal(data, &v) != nil || v.Rate < 0 || v.Rate > 6 || v.Sort < 0 || v.Sort > 3 {
		return defaults()
	}
	if v.Width < 875 || v.Width > 16384 || v.Height < 540 || v.Height > 16384 {
		v.Width, v.Height = 0, 0
	}
	if !filepath.IsAbs(v.Stage) {
		v.Stage = ""
	}
	return v
}
func (v Preferences) Save() error {
	p, e := settingsPath()
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(p), ".settings-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if e = json.NewEncoder(f).Encode(v); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return storage.Replace(f.Name(), p)
}
