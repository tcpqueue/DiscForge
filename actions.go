package main

import (
	"discforge/disc"
	"discforge/mmc"
	"errors"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"runtime"
	"strings"
	"time"
)

func manage() {
	p := pick()
	if p == "" {
		message("请先选择光驱。")
		return
	}
	var dlg H
	var result string
	action := func(name string) H {
		return iup.Button(name).SetAttribute("PADDING", pixels(12, 6)).SetCallback("ACTION", iup.ActionFunc(func(H) int { result = name; return iup.CLOSE }))
	}
	sessionButton := action("按首个 UDF 会话挂载…")
	if runtime.GOOS != "linux" {
		sessionButton.SetAttributes("FLOATING=YES,VISIBLE=NO")
	}
	combined := action("合并查看各格式（只读）")
	if vol.HistoryTrack() == 0 {
		combined.SetAttributes("FLOATING=YES,VISIBLE=NO")
	}
	cancel := action("取消")
	box := iup.Vbox(iup.Label("当前设备  "+p), action("诊断当前盘片"), action("校验、试写与维护…"), action("浏览其他轨道"), combined, action("恢复长文件名"), action("只读挂载 UDF"), sessionButton, action("读出挂载目录并合并"), action("卸载文件系统"), action("修复未关闭会话"), action(maintenanceLabel(p)), cancel).SetAttributes(layout("GAP=7,MARGIN=18x14,NORMALIZESIZE=HORIZONTAL"))
	dlg = iup.Dialog(box)
	dialogKeys(dlg, cancel, cancel)
	dlg.SetAttribute("TITLE", "光驱工具")
	defer dlg.Destroy()
	popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	if (result == "浏览其他轨道" || result == "恢复长文件名" || result == "合并查看各格式（只读）") && p != dev {
		message("请先读取当前选中的光驱。")
		return
	}
	switch result {
	case "", "取消":
		return
	case "校验、试写与维护…":
		archiveTools()
		return
	case "合并查看各格式（只读）":
		if !resetOK() || p != dev {
			return
		}
		d, ok := vol.R.(*mmc.Drive)
		if !ok {
			return
		}
		var q *disc.Volume
		task("读取各格式目录…", func() error {
			if e := ensureSource(); e != nil {
				return e
			}
			var e error
			q, e = disc.ReadDirectory(d, medium.Starts, medium.End, func(i, x int) (int, error) { return d.RecordedEnd(i+1, x) }, false)
			return e
		}, func() {
			reader = nil
			mode = copyMode
			replace(q, d, p, "合并只读目录", medium)
			watching = false
		})
		return
	case "读出挂载目录并合并":
		importMounted(p)
		return
	case "按首个 UDF 会话挂载…":
		var q string
		task("等待系统授权并只读挂载首个 UDF 会话…", func() error { var e error; q, e = backend.Session(vol.Context, p); return e }, func() { openFolder(q); notify("已挂载，可选择读出挂载目录并合并") })
		return
	case "恢复长文件名":
		recoverNames()
		return
	case "浏览其他轨道":
		history()
		return
	case "只读挂载 UDF", "卸载文件系统":
		var txt string
		task(result, func() error { var e error; txt, e = backend.Mount(p, result == "卸载文件系统"); return e }, func() {
			if result == "只读挂载 UDF" {
				openFolder(txt)
			} else {
				message(txt)
			}
		})
		return
	}
	var status mmc.Status
	var report string
	task("检查 "+p, func() error {
		d, e := backend.Open(p, false)
		if e != nil {
			return e
		}
		defer d.Close()
		d.Context = vol.Context
		if result == "诊断当前盘片" {
			report = diagnosis(d)
			return d.ScanErr()
		}
		status, e = d.Probe()
		if err := d.ScanErr(); err != nil {
			return err
		}
		return e
	}, func() {
		if result == "诊断当前盘片" {
			notify("光盘诊断\n" + report)
			review("光盘诊断 · "+p, report, false)
			return
		}
		// Recheck the real media after a menu has been open. A stale
		// resume button can never turn into an erase confirmation.
		if result == resumeAction || result == runningAction || result == eraseAction && status.BackgroundFormatting() {
			switch {
			case status.CanResumeBackground():
				if (dev == p && medium.BackgroundFormatting() && medium.Key != status.Key) || (offlineSource != "" && !matchesSource(status)) {
					message("盘片已变化，请刷新后重试。")
					return
				}
				if askBackground(p, status) {
					resumeBackground(p, status)
				}
			case status.BackgroundFormatting() && status.Background == mmc.BackgroundRunning:
				message("DVD+RW 正在后台格式化。请等待完成，不要退盘或断电。")
			default:
				message("当前光盘没有可继续的后台格式化任务，请刷新检查。")
			}
			return
		}
		erase := result == eraseAction
		warn := "关闭末次轨道和会话会永久改变盘片，请先保存数据。"
		if erase {
			warn = "快速擦除会使所有目录失效，请先备份。"
			if status.Random() {
				warn = "这将覆盖整盘数据或初始化未格式化盘。操作不可恢复，耗时可能很长。"
			}
		}
		if dirtyProject() {
			message("当前有未保存的修改，请先保存并新建项目。")
			return
		}
		if !confirm(p + "   " + status.String() + "\n" + warn + "\n是否继续" + result + "？") {
			return
		}
		replace(blank(), nil, "", "新建项目", mmc.Status{})
		task(result, func() error {
			d, e := backend.Exclusive(vol.Context, p)
			if e != nil {
				return e
			}
			defer d.Close()
			if erase && status.Random() {
				bindWrite(d)
				return d.Initialize(status, post)
			}
			bindWrite(d)
			return d.MaintenanceProgress(status, erase, post)
		}, func() {
			previousFailed = ""
			nextPoll = time.Time{}
			watching = true
			message("操作完成，正在重新检测盘片。")
		})
	})
}
func history() {
	if dev == "" || len(medium.Starts) == 0 {
		message("请先读取光盘。")
		return
	}
	if !resetOK() {
		return
	}
	opts := combo()
	for i, x := range medium.Starts {
		opts.SetAttribute(fmt.Sprint(i+1), fmt.Sprintf("轨道 %d   ·   扇区 %d", i+1, x))
	}
	opts.SetAttributes("VALUE=1,VISIBLECOLUMNS=26")
	ok := false
	goBtn := iup.Button("浏览").SetCallback("ACTION", iup.ActionFunc(func(H) int { ok = true; return iup.CLOSE }))
	cancel := cancelButton()
	dlg := iup.Dialog(iup.Vbox(opts, row(iup.Fill(), cancel, goBtn)).SetAttributes(layout("GAP=10,MARGIN=16x16"))).SetAttribute("TITLE", "只读历史目录")
	dialogKeys(dlg, goBtn, cancel)
	defer dlg.Destroy()
	popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	if !ok {
		return
	}
	i := opts.GetInt("VALUE") - 1
	if i < 0 || i >= len(medium.Starts) {
		return
	}
	x := medium.Starts[i]
	var q *disc.Volume
	task("载入历史目录…", func() error {
		if err := ensureSource(); err != nil {
			return err
		}
		end := medium.End
		if i+1 < len(medium.Starts) {
			d, ok := vol.R.(*mmc.Drive)
			if !ok {
				return fmt.Errorf("需要光驱")
			}
			next := medium.Starts[i+1]
			recorded, err := d.RecordedEnd(i+1, x)
			if err != nil {
				// An ISO descriptor gives its own endpoint. Do not guess a VAT endpoint.
				var isoErr error
				q, isoErr = disc.OpenISOAt(vol.R, x, next)
				if isoErr != nil {
					return err
				}
				return ensureSource()
			}
			if recorded > next {
				return fmt.Errorf("所选轨道跨越下一条轨道")
			}
			end = recorded
		}
		var e error
		q, e = disc.OpenHistory(vol.R, medium.Starts[:i+1], end)
		if e == nil {
			e = ensureSource()
		}
		return e
	}, func() {
		watching = false
		r := reader
		reader = nil
		replace(q, r, "", fmt.Sprintf("历史目录   轨道 %d  ·  请使用导出或转存", i+1), medium)
	})
}
func askName() string {
	input := iup.Text().SetAttributes("VISIBLECOLUMNS=35").SetAttribute("VALUE", time.Now().Format("2006-01-02"))
	value := ""
	ok := iup.Button("确定").SetCallback("ACTION", iup.ActionFunc(func(H) int { value = val(input); return iup.CLOSE }))
	cancel := cancelButton()
	dlg := iup.Dialog(iup.Vbox(input, row(iup.Fill(), cancel, ok)).SetAttributes(layout("GAP=8,MARGIN=12x12"))).SetAttribute("TITLE", "新建目录")
	dialogKeys(dlg, ok, cancel)
	defer dlg.Destroy()
	popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	return value
}
func mountWarning() string {
	if runtime.GOOS == "windows" {
		return "\n\nWindows 虚拟光驱挂载未通过稳定性验收，测试中曾出现系统蓝屏。请在映刻中直接打开镜像。"
	}
	return ""
}
func saveImage(p string) {
	if (vol.Mixed || vol.Partial || vol.Recovered()) && !vol.CanMasterUDF() {
		message("混合、恢复或不完整目录请先转存为新项目。")
		return
	}
	if vol.Format != "UDF" {
		task("生成 ISO9660 镜像并校验…", func() error {
			if e := ensureSource(); e != nil {
				return e
			}
			return vol.WithSourceCheck(ensureSource).Save(p)
		}, func() { savedImage(p) })
		return
	}
	if !vol.HasVAT() || vol.HistoryTrack() > 0 || !vol.Writable() {
		if !confirm("将当前可见内容保存为独立的 " + disc.RevisionName(vol.UDFRevision()) + " 只读镜像，保留原文件和原盘。" + mountWarning()) {
			return
		}
		task("正在另存只读 UDF 镜像…", func() error {
			if e := ensureSource(); e != nil {
				return e
			}
			return vol.WithSourceCheck(ensureSource).MasterUDF(p)
		}, func() { savedImage(p) })
		return
	}
	prompt := disc.RevisionName(vol.UDFRevision()) + " 只读镜像适合分发。VAT 镜像可在映刻中继续追加。" + mountWarning()
	option := alarm(title, prompt, "只读镜像", "VAT 镜像", "取消")
	if option != 1 && option != 2 {
		return
	}
	task("正在生成 UDF 镜像并校验…", func() error {
		if option == 1 {
			if e := ensureSource(); e != nil {
				return e
			}
			return vol.WithSourceCheck(ensureSource).MasterUDF(p)
		}
		if e := ensureSource(); e != nil {
			return e
		}
		return vol.WithSourceCheck(ensureSource).Save(p)
	}, func() { savedImage(p) })
}

func savedImage(p string) {
	notify("已保存 " + p)
	if dev == "" {
		jobs <- func() { openImage(p) }
	}
}

const (
	discPollInterval   = 4 * time.Second
	emptyDriveInterval = 1500 * time.Millisecond
)

var nextPoll time.Time
var polling bool
var previousFailed string
var scannedDrives bool

// Consume a coalesced device notification only when the worker can run.
// When the drive is still spinning up, polling will keep trying even if
// another notification never arrives.
func scanDue(now time.Time) bool {
	if busy || polling || modalDepth != 0 {
		return false
	}
	if !watching || mode == imagesMode {
		return liveDrive() != "" && !now.Before(nextPoll)
	}
	if runtime.GOOS == "windows" && win.GetInt("DF_MEDIA_PENDING") != 0 {
		win.SetAttribute("DF_MEDIA_PENDING", 0)
		return true
	}
	return !now.Before(nextPoll)
}

func waitForDisc(p string) {
	nextPoll = time.Now().Add(emptyDriveInterval)
	if previousFailed != p {
		if offlineSource != "" {
			notify("修改已保留，等待原光盘就绪。")
			previousFailed = p
			return
		}
		notify("等待光盘就绪，放入后将自动读取。若未读出，请刷新检查光驱权限。")
		previousFailed = p
	}
}

func poll() {
	if !scanDue(time.Now()) {
		return
	}
	p := pick()
	pathsOnly := !watching || mode == imagesMode
	source := liveDrive()
	id := taskID
	old := dev
	key := medium.Key
	polling = true
	go func() {
		a, d, s, err := backend.Scan(p, pathsOnly)
		jobs <- func() {
			defer func() {
				if d != nil {
					d.Close()
				}
			}()
			polling = false
			if busy || taskID != id || p != pick() || old != dev || source != liveDrive() || key != medium.Key {
				return
			}
			nextPoll = time.Now().Add(discPollInterval)
			if pathsOnly || mode == imagesMode || !watching {
				// An open disc can outlive the selected target. Only enumerate
				// device names here, never probe or select another drive.
				releaseMissingDrive(a)
				return
			}
			if !scannedDrives && len(a) == 0 {
				notify("未检测到光驱，可创建或打开镜像。")
			}
			scannedDrives = true
			if strings.Join(a, "|") != strings.Join(known, "|") {
				updateDriveChoices(a)
				if pick() != "" && p != pick() {
					notify("正在检测光盘…")
				}
				updatePrimary()
				nextPoll = time.Time{}
				return
			}
			if p == "" || !drivePresent(a, p) {
				return
			}
			if err != nil {
				// Permission to open a new descriptor can differ from the
				// already authorized reader. Only drop a live source when
				// the device is gone or an opened drive reports no medium.
				if errors.Is(err, mmc.ErrNoMedia) {
					delete(askedBackground, p)
				}
				if source == p && d != nil {
					disconnectDrive(p)
				}
				waitForDisc(p)
				return
			}
			if !s.CanResumeBackground() {
				delete(askedBackground, p)
			}
			if dev == p && key != s.Key && dirtyProject() && !canAttachDisc() {
				disconnectDrive(p)
			}
			if offlineSource != "" {
				if e := reconnectDrive(p, d, s); e == nil {
					d = nil
				} else if previousFailed != e.Error() {
					notify(e.Error())
					previousFailed = e.Error()
				}
				return
			}
			if p == dev && key == s.Key {
				if medium.Background != s.Background {
					medium = s
					refresh()
				}
				return
			}
			if dirtyProject() && !canAttachDisc() {
				if blocked := fmt.Sprint("protected ", s.Key); previousFailed != blocked {
					notify("检测到光盘，已保留待写入的修改。")
					previousFailed = blocked
				}
				return
			}
			if previousFailed == fmt.Sprint(s.Key) {
				return
			}
			previousFailed = fmt.Sprint(s.Key)
			ready := d
			d = nil
			loadDrive(p, ready, s)
		}
	}()
}
