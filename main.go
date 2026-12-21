// DiscForge uses IUP native controls. Both platforms use the same widget tree.
package main

import (
	"discforge/disc"
	"discforge/internal/cli"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"discforge/mmc"
	"errors"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type H = iup.Ihandle

const title = "映刻 - DiscForge"

var (
	win, body, drive, format, label, files, crumb, summary, footer, bar H
	vol                                                                 = blank()
	stack                                                               = []*disc.Node{vol.Root}
	medium                                                              mmc.Status
	dev                                                                 string
	reader                                                              io.Closer
	changed, busy                                                       bool
	jobs                                                                = make(chan func(), 100)
	last                                                                time.Time
)

func at() *disc.Node { return stack[len(stack)-1] }

// Native dialogs run a nested event loop. Hold queued drive notifications
// until the caller has handled the response for the original project.
var modalDepth int

func dialogKeys(d, enter, esc H) {
	d.SetAttribute("PARENTDIALOG", "main")
	if enter != 0 {
		iup.SetAttributeHandle(d, "DEFAULTENTER", enter)
	}
	if esc != 0 {
		iup.SetAttributeHandle(d, "DEFAULTESC", esc)
	}
}
func cancelButton() H {
	return iup.Button("取消").SetCallback("ACTION", iup.ActionFunc(func(H) int { return iup.CLOSE }))
}
func popup(d H, x, y int) {
	if hiddenWait {
		return
	}
	modalDepth++
	defer func() { modalDepth-- }()
	iup.Popup(d, x, y)
}
func alarm(caption, msg, a, b, c string) int {
	if hiddenWait {
		return 0
	}
	modalDepth++
	defer func() { modalDepth-- }()
	return iup.Alarm(caption, msg, a, b, c)
}
func message(s string) {
	if hiddenWait {
		return
	}
	modalDepth++
	defer func() { modalDepth-- }()
	iup.Message(title, s)
}
func confirm(s string) bool { return alarm(title, s, "继续", "取消", "") == 1 }
func notify(s string) {
	if logFile != nil {
		fmt.Fprintln(logFile, time.Now().Format(time.RFC3339), s)
	}
	footer.SetAttribute("FGCOLOR", muted)
	if strings.Contains(s, "\n") {
		journal.WriteString(s + "\n")
		s = strings.Split(s, "\n")[0]
	}
	if !busy && (s == "操作完成" || s == medium.String()) {
		footer.SetAttribute("TITLE", "")
	} else {
		footer.SetAttribute("TITLE", s)
	}
	journal.WriteString(time.Now().Format("15:04:05") + "   " + s + "\n")
	footer.SetAttribute("TIP", s)
	last = time.Now()
}
func post(s string) { reportProgress(s, 0, 0) }
func task(status string, fn func() error, done func()) {
	taskWithFailure(status, fn, done, nil)
}

func workerError(x any) error {
	if e, ok := x.(error); ok {
		return fmt.Errorf("任务已停止：%w", e)
	}
	return fmt.Errorf("任务已停止：%v", x)
}
func taskWithFailure(status string, fn func() error, done, failed func()) {
	if busy {
		return
	}
	beginTask(status)
	go func() {
		var e error
		defer func() {
			if x := recover(); x != nil {
				e = workerError(x)
			}
			jobs <- func() {
				endTask()
				defer finishClose()
				if e != nil {
					if failed != nil {
						failed()
					}
					notify("操作未完成\n" + e.Error())
					message(e.Error())
				} else {
					notify("操作完成")
					done()
				}
				if !busy {
					refresh()
				}
			}
		}()
		e = fn()
	}()
}
func btn(name string, action func()) H {
	return iup.Button(name).SetAttributes(layout("PADDING=10x5")).SetCallback("ACTION", iup.ActionFunc(func(H) int {
		if !busy {
			action()
		}
		return iup.DEFAULT
	}))
}
func row(h ...H) H { return scaled(iup.Hbox(h...), "MARGIN=0x0,GAP=7,ALIGNMENT=ACENTER") }
func combo(names ...string) H {
	q := iup.List().SetAttributes("DROPDOWN=YES,VISIBLECOLUMNS=8")
	for i, a := range names {
		q.SetAttribute(strconv.Itoa(i+1), a)
	}
	q.SetAttribute("VALUE", "1")
	return q
}
func val(q H) string { return q.GetAttribute("VALUE") }
func pathDialog(kind, name string) string {
	f := iup.FileDlg().SetAttribute("DIALOGTYPE", kind).SetAttribute("TITLE", name)
	defer f.Destroy()
	f.SetAttribute("PARENTDIALOG", "main")
	popup(f, iup.CENTERPARENT, iup.CENTERPARENT)
	if f.GetInt("STATUS") < 0 {
		return ""
	}
	return val(f)
}

const imageChoice = "保存为镜像文件"

func pick() string {
	i := drive.GetInt("VALUE") - 1
	if i >= 0 && i < len(known) {
		return known[i]
	}
	return ""
}

var updatingDrives bool

var known []string
var models = map[string]string{}

func driveText(i int, p string) string {
	t := fmt.Sprintf("光驱 %d    %s", i+1, p)
	if m := models[p]; m != "" {
		t += "   " + m
	}
	if p == dev && medium.State != 0 && baselineLabel != "" {
		t += "   ·   " + baselineLabel
	}
	return t
}
func refreshDriveText() {
	if drive == 0 || updatingDrives {
		return
	}
	updatingDrives = true
	defer func() { updatingDrives = false }()
	index := drive.GetInt("VALUE")
	for i, p := range known {
		drive.SetAttribute(strconv.Itoa(i+1), driveText(i, p))
	}
	if index > 0 {
		drive.SetAttribute("VALUE", index)
	}
}

func setDrives(a []string) {
	updatingDrives = true
	defer func() { updatingDrives = false }()
	old := pick()
	keepImage := drive.GetAttribute("VALUESTRING") == imageChoice
	for name := range models {
		if !drivePresent(a, name) {
			delete(models, name)
		}
	}
	for p := range askedBackground {
		if !drivePresent(a, p) {
			delete(askedBackground, p)
		}
	}
	known = a
	sel := 1
	if old != "" {
		sel = len(a) + 1
	}
	drive.SetAttribute("REMOVEITEM", "ALL")
	for i, p := range a {
		drive.SetAttribute(strconv.Itoa(i+1), driveText(i, p))
		if p == old {
			sel = i + 1
		}
	}
	drive.SetAttribute(strconv.Itoa(len(a)+1), imageChoice)
	if keepImage {
		sel = len(a) + 1
	}
	drive.SetAttribute("VALUE", sel)
	if win != 0 {
		fitForm()
	}
}

// Shared by manual refresh and automatic device discovery. Prefer the
// existing drive. A sole newly connected drive can take over an unbound
// project, never edits tied to another medium.
func updateDriveChoices(paths []string) {
	initial := len(known) == 0
	releaseMissingDrive(paths)
	setDrives(paths)
	if len(paths) == 0 || pick() != "" {
		return
	}
	if offlineSource != "" {
		for i, path := range paths {
			if path == offlineSource || len(paths) == 1 {
				drive.SetAttribute("VALUE", i+1)
				return
			}
		}
		return
	}
	if (len(paths) == 1 && canAttachDisc()) || (initial && !dirtyProject()) {
		drive.SetAttribute("VALUE", 1)
	}
}

func replace(q *disc.Volume, r io.Closer, path, name string, s mmc.Status) {
	if reader != nil {
		reader.Close()
	}
	previousFailed = ""
	edits.Clear()
	offlineSource = ""
	imagePath = ""
	vol = q
	vol.Context = nil
	reader = r
	dev = path
	medium = s
	stack = []*disc.Node{q.Root}
	prefs.seal = false
	advancedBD = false
	sourceName = name
	label.SetAttribute("VALUE", q.Label)
	showFormats(q)
	changed = false
	baselineLabel, baselineRevision = q.Label, q.UDFRevision()
	refreshDriveText()
	refresh()
}

var baselineLabel, baselineRevision = vol.Label, vol.UDFRevision()

func dirtyProject() bool {
	if changed || val(label) != baselineLabel {
		return true
	}
	return vol.End == 0 && selectedRevision() != baselineRevision
}
func resetOK() bool {
	return !dirtyProject() || confirm("当前有未保存的修改。要放弃这些修改吗？")
}

func size(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1<<20 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	if n >= 1<<30 {
		return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
}
func refresh() {
	path := "根目录"
	for _, n := range stack[1:] {
		path += "  /  " + n.Name
	}
	crumb.SetAttribute("TITLE", path)
	renderFiles()
	count, total, pending := 0, 0, 0
	vol.Root.Walk(func(n *disc.Node) {
		if !n.Dir {
			count++
			total += n.Size
			if n.Source != "" && !n.Mounted {
				pending += n.Size
			}
		}
	})
	updateWorkspace(count, total, pending)
}

func openImage(p string) {
	if p == "" {
		return
	}
	var q *disc.Volume
	var f *imageSource
	task("读取镜像目录…", func() error {
		var e error
		q, f, e = loadImageContext(vol.Context, p)
		return e
	}, func() {
		replace(q, f, "", "镜像   "+p, mmc.Status{})
		imagePath = p
		mode = imagesMode
		watching = false
		drive.SetAttribute("VALUE", len(known)+1)
	})
}
func readViews(d *mmc.Drive, s mmc.Status) (*disc.Volume, error) {
	return d.ReadProject(s)
}
func ensureSource() error {
	if offlineSource != "" {
		return fmt.Errorf("原光盘已断开，请重新连接光驱并放入原盘。")
	}
	if f, ok := vol.R.(*imageSource); ok {
		return f.check()
	}
	if d, ok := vol.R.(*mmc.Drive); ok {
		s, e := d.Probe()
		if e != nil {
			return e
		}
		if !matchesSource(s) {
			return fmt.Errorf("盘片已经更换。请重新读取光盘。")
		}
	}
	return nil
}

// A title edit, a format choice or an empty undoable project is still local.
// Edits backed by another disc or image must stay with their original reader.
func canAttachDisc() bool {
	return mode != imagesMode && imagePath == "" && vol.End == 0 && vol.R == nil &&
		!vol.Mixed && !vol.Partial && medium.State == 0
}

func readDrive() {
	p := pick()
	if p == "" {
		message("没有检测到光驱。请连接设备后刷新。")
		return
	}
	if offlineSource == "" && !canAttachDisc() && !resetOK() {
		return
	}
	watching = true
	loadDrive(p, nil, mmc.Status{})
}

// A successful automatic probe transfers the handle to this task.
// Manual reads and pre-write checks always obtain a fresh status.
func loadDrive(p string, d *mmc.Drive, m mmc.Status) {
	loadTarget(p, d, m, nil)
}

// A click before the background scan finishes must probe the medium before
// displaying a confirmation. Never burn an existing directory on this click.
func loadTarget(p string, d *mmc.Drive, m mmc.Status, onBlank func()) {
	attach := canAttachDisc()
	reconnect := offlineSource != ""
	askedKey := askedBackground[p]
	var offer bool
	var q, original *disc.Volume
	var notReady, emptyTray bool
	var model string
	var renamed int
	task("正在读取介质和轨道…", func() error {
		var e error
		if d == nil {
			d, e = backend.Open(p, false)
			if e != nil {
				return e
			}
			d.Context = vol.Context
			m, e = d.Probe()
			if e != nil {
				// A refresh just after tray closure can beat spin-up. Keep
				// the UI responsive and the scanner armed until it is ready.
				emptyTray = errors.Is(e, mmc.ErrNoMedia)
				notReady = (attach || reconnect) && d.Ready() != nil
				d.Close()
				if notReady {
					return nil
				}
				return e
			}
		}
		d.Context = vol.Context
		defer func() { d.Context = nil }()
		model = d.ModelName()
		// Offer after probing but before reading the directory or merging
		// pending files. Release the probe before the modal decision.
		if shouldOfferBackground(m, askedKey, reconnect) {
			offer = true
			return errors.Join(d.ScanErr(), d.Close())
		}
		if reconnect {
			return nil
		}
		post("正在读取光盘目录…")
		if m.State == 0 {
			q = blank()
		} else {
			q, e = readViews(d, m)
			if e != nil {
				d.Close()
				return fmt.Errorf("%s\n%w\n请使用光驱工具检查诊断结果、读取挂载目录或修复未关闭会话。", m.Report(), e)
			}
			if attach && len(vol.Root.Kids) > 0 {
				original = q
				q, renamed, e = original.WithPending(vol)
				if e != nil {
					d.Close()
					return e
				}
			}
		}
		return nil
	}, func() {
		if emptyTray {
			delete(askedBackground, p)
		}
		if notReady {
			waitForDisc(p)
			return
		}
		models[p] = model
		if offer {
			if closing || hiddenWait || pick() != p {
				return
			}
			if askBackground(p, m) {
				resumeBackground(p, m)
			} else if !closing && pick() == p {
				// Re-probe after the question in case the disc was changed.
				loadDrive(p, nil, mmc.Status{})
			}
			return
		}
		if !m.CanResumeBackground() {
			delete(askedBackground, p)
		}
		if reconnect {
			if e := reconnectDrive(p, d, m); e != nil {
				d.Close()
				notify(e.Error())
			}
			return
		}
		acceptDisc(p, d, m, q, original, renamed, attach)
		refreshDriveText()
		if !closing && onBlank != nil && attach && pick() == p && dev == p && m.State == 0 && m.Writable() == nil {
			onBlank()
		}
	})
}

func acceptDisc(p string, r io.Closer, m mmc.Status, q, original *disc.Volume, renamed int, attach bool) {
	previousFailed = ""
	nextPoll = time.Now().Add(discPollInterval)
	name := p + "   " + m.String()
	if attach && m.State == 0 {
		// Apply the BD recommendation only to an untouched empty project.
		if dev != p || medium.Key != m.Key {
			advancedBD = false
		}
		if m.BluRay() && len(vol.Root.Kids) == 0 && !dirtyProject() && baselineRevision == 0 {
			if vol.SetUDFRevision(0x250) == nil {
				showFormats(vol)
				baselineRevision = 0x250
			}
		}
		if reader != nil {
			reader.Close()
		}
		dev, reader, medium, sourceName = p, r, m, name
		refresh()
		notify(m.Report())
		return
	}
	custom := val(label)
	keepLabel := attach && custom != baselineLabel
	if original == nil && !keepLabel && m.State != 0 && !m.BackgroundFormatting() && (m.Writable() != nil || !q.Writable()) {
		mode = copyMode
	} else if mode == imagesMode {
		mode = dataMode
	}
	if m.State == 0 && m.BluRay() && q.End == 0 && len(q.Root.Kids) == 0 {
		_ = q.SetUDFRevision(0x250)
	}
	replace(q, r, p, name, m)
	if keepLabel {
		label.SetAttribute("VALUE", custom)
	}
	notify(m.Report())
	if original != nil {
		remember(snapshot{v: original})
		text := "已读取光盘，保留待刻录文件。"
		if renamed > 0 {
			text += fmt.Sprintf("已为 %d 个同名项添加序号。", renamed)
		}
		notify(text)
	}
}

func syncInput() {
	vol.Label = strings.TrimSpace(val(label))
	if vol.End == 0 {
		rev := selectedRevision()
		if rev == 0 {
			vol.Format = "ISO"
		} else if err := vol.SetUDFRevision(rev); err != nil {
			vol.Format = ""
		}
	}
}
func save() {
	if offlineSource != "" {
		message("请先重新连接原光盘。")
		return
	}
	syncInput()
	if !checkChanges() {
		return
	}
	if imagePath != "" && dirtyProject() && vol.Format == "ISO" {
		switch alarm(title, "追加到当前镜像前，将在同目录保留一份原镜像备份。", "追加到原镜像", "另存为", "取消") {
		case 1:
			updateImage()
			return
		case 2:
		default:
			return
		}
	}
	p := pathDialog("SAVE", "另存为新镜像（保留原文件）")
	if p == "" {
		return
	}
	if filepath.Ext(p) == "" {
		p += ".iso"
	}
	if err := storage.NewPath(p); err != nil {
		message(err.Error())
		return
	}
	saveImage(p)
}
func export(all, toDisc bool) {
	if vol.Partial && all && !confirm("有文件系统尚未读出。本次仅复制列表中的可见内容，确定继续吗？") {
		return
	}
	var list []*disc.Node
	if all {
		list = vol.Root.Kids
	} else {
		list = selectedNodes()
	}
	if len(list) == 0 {
		return
	}
	dst := pathDialog("DIR", "选择导出位置，将新建子目录")
	if dst == "" {
		return
	}
	var dir string
	var ejectError error
	q := blank()
	task("正在导出到新目录…", func() error {
		if e := running.Enter(transfer.Exporting); e != nil {
			return e
		}
		var e error
		if e := ensureSource(); e != nil {
			return e
		}
		if e := storage.Check(dst, exportBytes(list)); e != nil {
			return e
		}
		dir, e = os.MkdirTemp(dst, "光盘导出-")
		if e != nil {
			return e
		}
		meter := exportMeter(list)
		for _, n := range list {
			if e = n.ExportContext(vol.Context, vol.R, dir, meter); e != nil {
				return fmt.Errorf("已导出部分内容至 %s\n%w", dir, e)
			}
			if toDisc {
				if _, e = q.Root.AddContext(vol.Context, filepath.Join(dir, n.Name)); e != nil {
					return e
				}
			}
		}
		if toDisc && dev != "" {
			if d, ok := reader.(*mmc.Drive); ok {
				post("正在弹出光盘…")
				if err := backend.Release(dev); err != nil {
					ejectError = err
				} else if err := d.Eject(); err != nil {
					ejectError = err
				}
			}
		}
		return nil
	}, func() {
		if toDisc {
			if ejectError != nil {
				notify(ejectError.Error())
			}
			mode = dataMode
			watching = false
			replace(q, nil, "", "转存副本   "+dir, mmc.Status{})
			changed = true
			message("已转存至 " + dir + "。请换受支持的空白盘，选择目标光驱后点击“开始刻录”。")
		}
		notify("已导出至 " + dir)
		if !toDisc {
			openFolder(dir)
		}
	})
}
func recoverNames() {
	if vol.Format != "ISO" {
		message("历史名称恢复仅适用于 ISO9660 光盘。")
		return
	}
	if vol.R == nil {
		message("请先打开 ISO 镜像或读取光盘。")
		return
	}
	rr := true
	if dev != "" && len(medium.Starts) > 1 {
		choice := alarm(title, "选择名称来源。只匹配扇区和长度一致的文件，确认预览后才应用。", "优先 Rock Ridge", "历史轨道", "取消")
		if choice != 1 && choice != 2 {
			return
		}
		rr = choice == 1
	}
	before := snapshotNow()
	var preview []string
	count := 0
	task("按文件扇区和长度匹配名称…", func() error {
		if e := ensureSource(); e != nil {
			return e
		}
		var old []*disc.Volume
		if rr {
			q, e := disc.OpenRockRidgeAt(vol.R, vol.Start, vol.End)
			if e != nil {
				return e
			}
			old = append(old, q)
		} else {
			for i, l := range medium.Starts[:len(medium.Starts)-1] {
				if q, e := disc.OpenISOAt(vol.R, l, medium.Starts[i+1]); e == nil {
					old = append(old, q)
				}
			}
		}
		names := map[*disc.Node]string{}
		vol.Root.Walk(func(n *disc.Node) { names[n] = n.Name })
		if vol.Context.Err() != nil {
			return vol.Context.Err()
		}
		if rr {
			count = vol.RecoverRockRidge(old[0])
		} else {
			count = vol.Recover(old)
		}
		vol.Root.Walk(func(n *disc.Node) {
			if n.Name != names[n] {
				preview = append(preview, names[n]+" → "+n.Name)
			}
		})
		return nil
	}, func() {
		if count > 0 {
			if closing || !review("名称恢复预览", strings.Join(preview, "\n"), true) {
				restoreSnapshot(before)
				return
			}
			remember(before)
		}
		message(fmt.Sprintf("恢复了 %d 个名称。写入前可以继续检查。", count))
	})
}
func burn() { burnMode(false) }
func burnMode(trial bool) {
	if trial && (dev == "" || dev != pick() || !medium.TrialProfile() || mode != dataMode) {
		message("试写前请在数据刻录中读取 CD-R/RW、DVD-R 或顺序 DVD-RW。")
		return
	}
	if offlineSource != "" {
		message("请先重新连接原光盘。")
		return
	}
	if dev == "" && canAttachDisc() && pick() != "" && !polling && len(vol.Root.Kids) > 0 {
		watching = true
		loadTarget(pick(), nil, mmc.Status{}, burn)
		return
	}
	syncInput()
	if !checkChanges() {
		return
	}
	if vol.Mixed || vol.Partial {
		message("合并或不完整目录请先转存到新盘。")
		return
	}
	p := pick()
	if p == "" && drive.GetAttribute("VALUESTRING") == imageChoice {
		save()
		return
	}
	if p == "" {
		message("请先选择光驱")
		return
	}
	if polling {
		message("光驱正在刷新，请稍后重试。")
		return
	}
	if dev != p || reader == nil {
		message("请先转存为新项目，或选择原光驱。")
		return
	}
	if len(vol.Root.Kids) == 0 && (vol.End == 0 || !changed) {
		message("请添加文件")
		return
	}
	final, check := effectiveOptions(medium)
	if trial {
		final, check = false, false
	}
	backgroundActive := medium.BackgroundFormatting()
	after := prefs.eject && !backgroundActive
	quick := medium.Random() && !medium.ForeignUDF() && preferences.QuickVerify
	fellBack := false
	rate := []int{0, -1, -2, 2, 4, 8, 16}[prefs.rate]
	verifyText := "关闭"
	if check {
		verifyText = "开启"
		if quick {
			verifyText = "快速"
		}
	}
	msg := fmt.Sprintf("目标 %s     格式 %s     卷标 %s\n\n%s\n速度 %s     回读校验 %s\n\n请确认已备份重要数据。写入不可撤销，隐藏文件不会释放空间。", p, recordingFormat(), vol.Label, summary.GetAttribute("TITLE"), rates[prefs.rate], verifyText)
	if medium.CheckBlank {
		msg += "\n光驱报告已有记录，写入前将全盘检查。遇到非零或不可读扇区会停止。"
	}
	if medium.BackgroundFormatting() {
		msg += "\n后台格式化仍在运行，本次不会自动退盘。请勿断电。"
	}
	if preferences.AllowAutoSpeed && rate != 0 {
		msg += "\n指定速度不受支持时，将使用光驱默认速度。"
	}
	if medium.ForeignUDF() {
		msg += "\n首次追加会在复核空闲区后写入映刻管理的 UDF 目录，原文件内容保留。其他软件可能无法再追加。请先备份。"
	}
	if vol.BridgeAppend() {
		msg += "\n原 ISO 与 UDF 目录一致，本次仅新增 ISO 会话。仍使用旧 UDF 目录的设备可能看不到新增文件。"
	} else if vol.HistoryTrack() > 0 {
		msg += fmt.Sprintf("\n\n混合盘将沿用第 %d 条轨道的 %s，仅保留当前列表中的文件。早期其他格式的独有文件留在原轨道，不会自动合并。", vol.HistoryTrack(), vol.FormatName())
	}
	if dev != "" && vol.Format == "UDF" {
		if e := checkFormat(medium, vol.UDFRevision(), final); e != nil {
			message(e.Error())
			return
		}
		if medium.NonStandardBD(vol.UDFRevision()) {
			msg += "\n\n兼容性提示：此蓝光盘推荐 UDF 2.50。所选版本在其他设备上可能无法读取，也不会启用蓝光伪覆写。"
		}
		if medium.Random() {
			msg += "\n新数据和目录副本通过校验后才会切换目录。已隐藏或替换的文件仍占用空间。"
		}
	}
	if vol.MasteredSession() {
		msg += "\n将新建独立的 " + vol.FormatName() + " 会话，原会话保持只读。"
	}
	if dev != "" && medium.Random() {
		if quick {
			msg += "\n快速校验会回读全部目录和小文件，超过 1 MiB 的文件抽检首尾及每 MiB 数据，无法发现所有错误。"
		} else {
			msg += "\n可随机写入的盘片将完整回读校验，不封盘。"
		}
	} else if final {
		msg += "\n\n已选择封盘，之后不能再追加。"
	} else {
		msg += "\n\n仅关闭本次会话，保留追加能力。"
	}
	if trial {
		msg = fmt.Sprintf("模拟刻录（Test Write）   %s   %s\n%s\n\n将在确认试写位已生效后传输数据，不请求关闭会话或弹出。硬件行为未经实盘验证，请先备份重要数据。", p, medium.String(), recordingFormat())
	}
	if !confirm(msg) {
		return
	}
	released := false
	taskWithFailure("检查目标盘…", func() error {
		s := medium
		if e := s.Writable(); e != nil {
			return e
		}
		if !vol.Writable() {
			return fmt.Errorf("该 UDF 盘受保护或分区不支持追加，请转存")
		}
		if s.State != 0 {
			if e := ensureSource(); e != nil {
				return e
			}
			d, ok := vol.R.(*mmc.Drive)
			if !ok {
				return fmt.Errorf("请重新读取目标光驱")
			}
			if e := vol.CheckMedium(s.Starts, s.End, func(i, x int) (int, error) { return d.RecordedEnd(i+1, x) }); e != nil {
				return e
			}
		}
		if d, ok := reader.(*mmc.Drive); ok {
			if trial {
				if e := d.CheckTrial(s); e != nil {
					return e
				}
			}
			if e := d.CheckRecordingMode(s); e != nil {
				return e
			}
		} else {
			return fmt.Errorf("请重新读取目标光驱")
		}
		lease, e := storage.LeaseDir(storage.PreferredStage(preferences.Stage))
		if e != nil {
			return e
		}
		defer lease.Close()
		f, e := os.CreateTemp(lease.Dir, "discforge-*")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		defer f.Close()
		post("生成刻录数据并校验…")
		if e = running.Enter(transfer.Staging); e != nil {
			return e
		}
		recording, e := s.PrepareRecording(vol, f, final)
		if e != nil {
			return e
		}
		if runtime.GOOS == "linux" {
			post("正在检查并卸载目标光盘…")
		}
		if e = backend.PrepareWrite(vol.Context, p); e != nil {
			return e
		}
		released = true
		if e = reader.Close(); e != nil {
			return e
		}
		if e = vol.Context.Err(); e != nil {
			return e
		}
		d, e := backend.Open(p, true)
		if e != nil {
			return fmt.Errorf("无法独占光驱 %s，请关闭占用该盘的程序后重试：%w", p, e)
		}
		defer d.Close()
		bindWrite(d)
		d.QuickVerify = quick
		d.AllowAutoSpeed = preferences.AllowAutoSpeed
		d.SpeedFallback = func() { fellBack = true; post("光驱不支持指定速度，已改用光驱默认速度") }
		post("正在复查光盘和写入位置…")
		if trial {
			return d.TrialRecording(recording, rate, post)
		}
		if e = d.WriteRecording(recording, rate, check, post); e != nil {
			return e
		}
		if after {
			post("正在弹出光盘…")
			if e = d.Eject(); e != nil {
				post("写入完成，自动弹出失败")
				after = false
			}
		}
		return nil
	}, func() {
		if trial {
			releaseProjectDrive(p, true)
			watching = true
			nextPoll = time.Time{}
			message("试写流程完成，盘片状态复查一致。已保留当前项目。")
			// Reopen through the authorized read path. Quiet polling cannot
			// prompt UDisks, and reconnectDrive checks the original medium.
			if !closing && offlineSource == p {
				loadDrive(p, nil, mmc.Status{})
			}
			return
		}
		replace(blank(), nil, "", "新建项目", mmc.Status{})
		watching = true
		previousFailed = ""
		text := "写入完成。"
		if fellBack {
			text += "已使用光驱默认速度。"
		}
		if quick {
			text += "快速校验通过。"
		} else if check {
			text += "逐扇区回读校验通过。"
		}
		if !after {
			if backgroundActive {
				text += "\n后台格式化完成前请勿断电或退盘。"
			} else {
				text += "\n系统文件管理器可能仍显示旧目录，请弹出后重新放入。"
			}
			jobs <- readDrive
		}
		message(text)
	}, func() {
		if released {
			// A failed write can change a disc. Only the UI thread may
			// restore a reader, after a fresh probe of the original medium.
			releaseProjectDrive(p, trial)
			watching = true
			nextPoll = time.Time{}
		}
	})
}
func diagnose() {
	t := sourceName + "\n" + vol.FormatName() + "   " + vol.Label
	if dev != "" {
		t += "\n" + medium.Report()
		if e := medium.Writable(); e != nil {
			t += "\n" + e.Error()
		}
	}
	if !vol.Writable() {
		t += "\nUDF 只读或布局不支持追加，可导出或转存"
	}
	review("项目信息", t, false)
}

func main() {
	if !acceptanceRequested() {
		if code, handled := cli.Run(os.Args[1:], os.Stdout, os.Stderr); handled {
			os.Exit(code)
		}
	}
	started := time.Now()
	// The SP1 GTK file chooser looks up XDG_CURRENT_DESKTOP unconditionally.
	// Keep real desktop identities, and set a neutral fallback for bare X sessions.
	if runtime.GOOS == "linux" {
		if _, ok := os.LookupEnv("XDG_CURRENT_DESKTOP"); !ok {
			os.Setenv("XDG_CURRENT_DESKTOP", "X-Generic")
		}
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") != "" && os.Getenv("GDK_BACKEND") == "" {
		os.Setenv("GDK_BACKEND", "x11")
	}
	runtime.LockOSThread()
	if iup.Open() != 0 {
		log.Fatal("无法初始化原生界面")
	}
	defer iup.Close()
	defer releaseMounted()
	iup.SetGlobal("UTF8MODE", "YES")
	iup.SetGlobal("UTF8MODE_FILE", "YES")
	if runtime.GOOS == "windows" {
		iup.SetGlobal("DEFAULTFONT", "Microsoft YaHei UI, 10")
	} else {
		iup.SetGlobal("DEFAULTFONT", "Sans, 10")
	}
	initDPI()
	initLog()
	loadPreferences()
	if logFile != nil {
		defer logFile.Close()
	}
	watching = len(os.Args) == 1
	buildUI()
	iup.ShowXY(win, iup.CENTER, iup.CENTER)
	themeFrame()
	if !acceptanceRequested() {
		go storage.CleanStale()
	}
	iup.SetFocus(files)
	refresh()
	iup.BindFileDrag(files, dragFile, finishDrag)
	defer closeDrops()
	timer := iup.Timer()
	defer timer.Destroy()
	timer.SetAttribute("TIME", "60")
	timer.SetCallback("ACTION_CB", iup.TimerActionFunc(func(H) int {
		if modalDepth != 0 {
			return iup.DEFAULT
		}
		if !dragging {
			cleanDrops(time.Now(), false)
			if closing && !busy {
				finishClose()
				return iup.DEFAULT
			}
		}
		monitorDPI()
		dispatchJobs()
		return iup.DEFAULT
	}))
	timer.SetAttribute("RUN", "YES")
	if watching {
		notify("正在查找光驱…")
		poll()
	}
	if len(os.Args) > 1 {
		if runAcceptance(started) {
			return
		}
		go func() {
			paths := backend.List()
			jobs <- func() {
				if len(known) == 0 {
					setDrives(paths)
				}
			}
		}()
		if strings.EqualFold(filepath.Ext(os.Args[1]), ".dfproj") {
			openProject(os.Args[1])
		} else {
			openImage(os.Args[1])
		}
	}
	iup.MainLoop()
	if e := storePreferences(); e != nil && logFile != nil {
		fmt.Fprintln(logFile, e)
	}
	if reader != nil {
		reader.Close()
	}
}
