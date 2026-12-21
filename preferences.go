package main

import (
	"context"
	"discforge/internal/app"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

type nativeMounts struct{}

func (nativeMounts) Mount(p string, b bool) (string, error)                { return mount(p, b) }
func (nativeMounts) Session(ctx context.Context, p string) (string, error) { return sessionUDF(ctx, p) }
func (nativeMounts) Release(p string) error                                { return releaseForDevice(p) }

func (nativeMounts) PrepareWrite(ctx context.Context, p string) error { return prepareWrite(ctx, p) }

var backend = app.Controller{Devices: app.Native{}, Mounts: nativeMounts{}}
var preferences app.Preferences

func loadPreferences() {
	if acceptanceRequested() {
		return
	}
	preferences = app.LoadPreferences()
	sorting, reverse = preferences.Sort, preferences.Reverse
	prefs.rate, prefs.eject, prefs.verify = preferences.Rate, preferences.Eject, preferences.Verify
}
func storePreferences() error {
	if acceptanceRequested() {
		return nil
	}
	v := &preferences
	v.Rate, v.Verify, v.Eject = prefs.rate, prefs.verify, prefs.eject
	v.Sort, v.Reverse = sorting, reverse
	var w, h int
	if win != 0 && win.GetInt("MAXIMIZED") == 0 {
		fmt.Sscanf(win.GetAttribute("RASTERSIZE"), "%dx%d", &w, &h)
		if w >= px(875) && h >= px(540) {
			v.Width, v.Height = int(math.Round(float64(w)/uiScale)), int(math.Round(float64(h)/uiScale))
		}
	}
	return v.Save()
}
func setStage(dir string) error {
	// The setting is disabled under an environment override. A missing
	// saved location must not prevent changing unrelated preferences.
	if os.Getenv("DISCFORGE_TEMP") != "" {
		return nil
	}
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("请选择绝对路径")
		}
		st, e := os.Stat(dir)
		if e != nil {
			return e
		}
		if !st.IsDir() {
			return fmt.Errorf("请选择文件夹")
		}
	}
	preferences.Stage = dir
	return nil
}
