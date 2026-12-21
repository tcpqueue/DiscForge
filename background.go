package main

import (
	"discforge/mmc"
	"errors"
	"time"

	"github.com/gen2brain/iup-go/iup"
)

const (
	eraseAction   = "擦除 / 格式化可擦写盘"
	resumeAction  = "继续后台格式化"
	runningAction = "查看后台格式化状态"
)

// Only accessed on the UI thread. A manual refresh of the same disc is
// not a new insertion. A confirmed empty tray or removal re-arms the prompt.
var askedBackground = map[string][32]byte{}

func shouldOfferBackground(m mmc.Status, asked [32]byte, reconnecting bool) bool {
	return !reconnecting && m.CanResumeBackground() && asked != m.Key
}

func maintenanceLabel(p string) string {
	if p == dev && medium.BackgroundFormatting() {
		if medium.CanResumeBackground() {
			return resumeAction
		}
		return runningAction
	}
	if _, ok := askedBackground[p]; ok {
		return resumeAction
	}
	return eraseAction
}

func backgroundDialog(p string, accepted *bool) H {
	*accepted = false
	later := iup.Button("暂不继续").SetAttribute("PADDING", pixels(12, 6)).SetCallback("ACTION", iup.ActionFunc(func(H) int { return iup.CLOSE }))
	resume := iup.Button(resumeAction).SetAttribute("PADDING", pixels(12, 6)).SetCallback("ACTION", iup.ActionFunc(func(H) int { *accepted = true; return iup.CLOSE }))
	heading := iup.Label("光驱 "+p+" 中的 DVD+RW 已暂停后台格式化。").SetAttribute("FONTSTYLE", "Bold")
	detail := iup.Label("是否从上次停下的位置继续？光盘上的已有文件会保留。\n请先备份重要文件，完成前不要退盘、拔出光驱或断电。")
	choices := row(iup.Fill(), later, resume)
	dlg := iup.Dialog(iup.Vbox(heading, detail, choices).SetAttributes(layout("GAP=14,MARGIN=20x18"))).SetAttribute("TITLE", "DVD+RW 后台格式化已暂停")
	dialogKeys(dlg, later, later)
	iup.SetAttributeHandle(dlg, "STARTFOCUS", later)
	return dlg
}

func askBackground(p string, s mmc.Status) bool {
	if closing || hiddenWait || busy || p == "" || pick() != p || !s.CanResumeBackground() {
		return false
	}
	askedBackground[p] = s.Key
	var accepted bool
	dlg := backgroundDialog(p, &accepted)
	defer dlg.Destroy()
	popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	return accepted && !closing && !busy && pick() == p
}

// The same confirmation is used for insertion and the dedicated tool.
// Never enter the erase flow. Release only this drive's reader. A dirty
// local project remains intact until the fresh directory is attached.
func resumeBackground(p string, s mmc.Status) {
	if !s.CanResumeBackground() || p != pick() || closing || busy {
		return
	}
	if liveDrive() == p {
		// Disconnect without claiming a hardware failure while the user is
		// intentionally switching from a reader to an exclusive writer.
		if e := reader.Close(); e != nil {
			finishDisconnect(p)
			message(e.Error())
			return
		}
		finishDisconnect(p)
	}
	var result mmc.Status
	waitingBackground = true
	finish := func() {
		waitingBackground = false
		previousFailed = ""
		nextPoll = time.Time{}
		watching = true
	}
	taskWithFailure("正在核对 DVD+RW 和后台格式化状态…", func() (err error) {
		d, e := backend.Exclusive(vol.Context, p)
		if e != nil {
			return e
		}
		defer func() { err = errors.Join(err, d.Close()) }()
		bindWrite(d)
		result, e = d.ResumeBackground(s, post)
		return e
	}, func() {
		finish()
		delete(askedBackground, p)
		// The key includes BG Format Status. Switch to the verified new key
		// only for the exact project whose medium was just resumed.
		if offlineSource == p && matchesSource(s) {
			medium = result
		}
		if result.Background == mmc.BackgroundRunning {
			notify("后台格式化已恢复，光驱已就绪。请勿退盘或断电。")
		} else {
			notify("DVD+RW 后台格式化已完成。")
		}
		if !closing && pick() == p && (offlineSource == p || !dirtyProject() || canAttachDisc()) {
			loadDrive(p, nil, mmc.Status{})
		}
	}, finish)
}

var waitingBackground bool
