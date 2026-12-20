package main

import (
	"discforge/mmc"
	"fmt"
)

// A disconnected project keeps its directory edits and medium fingerprint,
// but never an open device. All transitions run on the UI thread.
var offlineSource string

func drivePresent(paths []string, p string) bool {
	for _, path := range paths {
		if p == path {
			return true
		}
	}
	return false
}

func liveDrive() string {
	if d, ok := reader.(*mmc.Drive); ok {
		return d.Path
	}
	return ""
}

func releaseMissingDrive(paths []string) {
	if p := liveDrive(); p != "" && !drivePresent(paths, p) {
		disconnectDrive(p)
	}
}

func disconnectDrive(p string) {
	if p == "" || liveDrive() != p {
		return
	}
	reader.Close()
	finishDisconnect(p)
}

func finishDisconnect(p string) { releaseProjectDrive(p, false) }
func releaseProjectDrive(p string, preserve bool) {
	advancedBD = false
	reader = nil
	previousFailed = ""
	if medium.State == 0 && vol.End == 0 && vol.R == nil {
		// An empty disc contributed no files, so this is still a local project.
		dev, medium, sourceName = "", mmc.Status{}, "新建项目"
		refresh()
	} else if preserve || dirtyProject() {
		offlineSource = p
		sourceName = "原光盘已断开"
		refresh()
		notify("原光盘已断开，修改已保留。请重新连接光驱并放入原盘。")
		return
	} else {
		replace(blank(), nil, "", "等待光盘", mmc.Status{})
	}
	notify("光驱或光盘已断开，正在等待重新连接。")
}

func matchesSource(m mmc.Status) bool {
	return medium.Key != [32]byte{} && m.Key == medium.Key && m.Profile == medium.Profile &&
		m.State == medium.State && m.End == medium.End
}

func reconnectDrive(p string, d *mmc.Drive, m mmc.Status) error {
	if offlineSource == "" || d == nil || !matchesSource(m) {
		return fmt.Errorf("光盘与原项目不匹配，修改已保留。请放入原盘。")
	}
	// Keep history views read-only (dev == ""). Undo must never restore
	// the closed reader, even if the OS assigned a different device name.
	if dev != "" {
		dev = p
	}
	reader, vol.R, medium = d, d, m
	edits.Each(func(snap snapshot) {
		if _, ok := snap.v.R.(*mmc.Drive); ok {
			snap.v.R = d
		}
	})
	offlineSource, previousFailed = "", ""
	sourceName = p + "   " + m.String()
	refresh()
	notify("已重新连接原光盘，保留了待写入的修改。")
	return nil
}
