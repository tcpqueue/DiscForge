package main

import (
	"discforge/mmc"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/gen2brain/iup-go/iup"
)

// Simulate an expired timer on a real footer, without sleeping or opening a drive.
func checkStalledMaintenance(t *testing.T) {
	t.Helper()
	beginTask("准备维护")
	defer endTask()
	for _, tc := range []struct {
		stage       string
		done, total int64
	}{
		{"正在后台格式化 DVD+RW，请勿断电", 0, 0},
		{"正在擦除，等待光驱就绪", 0, 0},
		{"正在格式化", 0, 65536},
		{"正在格式化", 1234, 65536},
	} {
		reportProgress(tc.stage, tc.done, tc.total)
		updateActivity()
		start := time.Now().Add(-92 * time.Second)
		last = start
		for i := 0; i < 2; i++ {
			pendingProgress.Lock()
			now := start.Add(time.Duration(91+i) * time.Second)
			pendingProgress.state.update(now, tc.stage, tc.done, tc.total, 0)
			if i == 1 {
				// Even a fresh sampler with identical counters must preserve the warning.
				pendingProgress.state.rate.Update(now, tc.done, true)
			}
			pendingProgress.Unlock()
			updateActivity()
			if !strings.Contains(footer.GetAttribute("TITLE"), "超过 90 秒") {
				t.Errorf("missing stall warning on poll %d for %s %d/%d", i, tc.stage, tc.done, tc.total)
			}
		}
		reportProgress(tc.stage, tc.done+1, 65536)
		updateActivity()
		if footer.GetAttribute("TITLE") != "" {
			t.Error("stall warning persisted after progress")
		}
	}
}

// Run this only in a Windows desktop session. The test never opens a drive.
func TestWindowDPI(t *testing.T) {
	if os.Getenv("DF_DESKTOP_TEST") != "1" {
		t.Skip("requires interactive desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if iup.Open() != 0 {
		t.Fatal("IUP")
	}
	defer iup.Close()
	iup.SetGlobal("UTF8MODE", "YES")
	iup.SetGlobal("DEFAULTFONT", "Microsoft YaHei UI, 10")
	initDPI()
	buildUI()
	name := fmt.Sprintf("DF-DPI-QA-%d", os.Getpid())
	win.SetAttribute("TITLE", name)
	iup.ShowXY(win, iup.CENTER, iup.CENTER)
	defer win.Destroy()
	checkFirstInsert(t)
	checkDriveRemoval(t)
	checkBDChoices(t)
	checkBackgroundUI(t)
	u := syscall.NewLazyDLL("user32.dll")
	titlePtr, _ := syscall.UTF16PtrFromString(name)
	hwnd, _, _ := u.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd == 0 {
		t.Fatal("no window")
	}
	send := u.NewProc("SendMessageW")
	checkMediaWakeup(t, hwnd, send)
	for i := 0; i < 32; i++ {
		if e := vol.Root.Folder(fmt.Sprintf("目录%02d", i)); e != nil {
			t.Fatal(e)
		}
	}
	refresh()
	chooseRow(1, false, false)
	chooseRow(3, true, false)
	label.SetAttribute("VALUE", "缩放测试")
	for _, dpi := range []int{96, 120, 144, 168, 192, 216, 240, 144, 96, 192} {
		w, h := int32(980*dpi/96), int32(660*dpi/96)
		rc := [4]int32{20, 20, 20 + w, 20 + h}
		send.Call(hwnd, 0x02e0, uintptr(dpi|dpi<<16), uintptr(unsafe.Pointer(&rc[0])))
		monitorDPI()
		iup.Flush()
		var rect [4]int32
		u.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&rect[0])))
		bounds := func(h H) [4]int32 {
			var r [4]int32
			if ok, _, _ := u.NewProc("GetWindowRect").Call(h.GetPtr("WID"), uintptr(unsafe.Pointer(&r[0]))); ok == 0 {
				t.Fatal("missing form control")
			}
			return r
		}
		d, f, edit, caption, button := bounds(drive), bounds(format), bounds(label), bounds(formLabel), bounds(primary)
		frame := bounds(iup.GetParent(iup.GetParent(label)))
		dy := edit[1] + edit[3] - f[1] - f[3]
		if d[1] != caption[1] || d[3] != caption[3] || d[0] != frame[0] || frame[1] != f[1] || frame[3] != f[3] || dy < -1 || dy > 1 || f[3] >= rect[3] || button[2] > rect[2] || f[2] >= button[0] || f[3]-f[1] != int32(px(fieldHeight)) {
			t.Fatalf("DPI=%d cropped or misaligned form: %v %v %v %v %v %v", dpi, d, f, edit, frame, caption, button)
		}
		t.Logf("DPI=%d scale=%.2f size=%dx%d nav=%s row=%d font=%s", dpi, uiScale, rect[2]-rect[0], rect[3]-rect[1], nav[0].GetAttribute("RASTERSIZE"), itemH, files.GetAttribute("FONT"))
		if uiScale != float64(dpi)/96 || rect[2]-rect[0] != w || rect[3]-rect[1] != h || nav[0].GetAttribute("RASTERSIZE") != pixels(160, 40) || rowAt(headH+itemH+itemH/2) != 1 || len(selectedNodes()) != 2 || val(label) != "缩放测试" {
			t.Fatal("layout or state mismatch")
		}
	}
	iup.SetFocus(files)
	for i := 0; i < 4; i++ {
		sortBy(i)()
		sortBy(i)()
		if len(selectedNodes()) != 2 {
			t.Fatal("sort lost selection")
		}
	}
	chooseRow(1, false, false)
	chooseRow(5, false, true)
	if len(selectedNodes()) != 5 {
		t.Fatal("shift range")
	}
	selectAll()
	if len(selectedNodes()) != 32 {
		t.Fatal("select all")
	}
	checkStalledMaintenance(t)
	gate := make(chan struct{})
	finished := false
	task("读取测试", func() error {
		reportWriteProgress("正在写入光盘", 0, 5000000000, 1385000)
		time.Sleep(400 * time.Millisecond)
		reportWriteProgress("正在写入光盘", 7800000, 5000000000, 1385000)
		<-gate
		return nil
	}, func() { finished = true })
	skipped := true
	task("冲突操作", func() error { return nil }, func() { skipped = false })
	iup.Flush()
	send.Call(files.GetPtr("WID"), 0x020a, uintptr(0xff88)<<16, 0) // WM_MOUSEWHEEL, -120
	iup.Flush()
	if offset == 0 || files.GetInt("ACTIVE") == 0 || label.GetInt("ACTIVE") != 0 || drive.GetInt("ACTIVE") != 0 || format.GetInt("ACTIVE") != 0 {
		close(gate)
		t.Fatalf("busy UI did not scroll or edits remained enabled: offset %d", offset)
	}
	until := time.Now().Add(5 * time.Second)
	for current.done != 7800000 && time.Now().Before(until) {
		updateActivity()
		iup.LoopStep()
		time.Sleep(time.Millisecond)
	}
	updateActivity()
	iup.Flush()
	if current.oneX != 1385000 {
		close(gate)
		t.Fatal("missing DVD progress")
	}
	iup.DrawBegin(activity)
	width, _ := iup.DrawGetSize(activity)
	detail := current.fittingDetail(activity, width, "")
	iup.DrawEnd(activity)
	close(gate)
	if !strings.Contains(detail, "MB/s") || !strings.Contains(detail, "X") {
		t.Fatalf("write speed missing at width %d: %q", width, detail)
	}
	t.Log("write speed fits", width, detail)
	deadline := time.Now().Add(3 * time.Second)
	for !finished && time.Now().Before(deadline) {
		dispatchJobs()
		iup.LoopStep()
		time.Sleep(time.Millisecond)
	}
	if !finished || !skipped || busy || label.GetInt("ACTIVE") == 0 {
		t.Fatal("did not restore controls")
	}
	t.Log("worker active, wheel scroll, edit lock, duplicate task guard and restore OK")
	chooseRow(0, false, false)
	dir := dest()
	activateRow(0)
	if at() != dir || !empty() {
		t.Fatal("navigation failed")
	}
	up()
	if at() != vol.Root {
		t.Fatal("parent navigation failed")
	}
	for _, k := range []int{copyMode, imagesMode, dataMode} {
		changeMode(k)
		if mode != k || len(vol.Root.Kids) != 32 {
			t.Fatal("lost project")
		}
	}
	if !dirtyProject() {
		t.Fatal("label edit not protected")
	}
	label.SetAttribute("VALUE", baselineLabel)
	if dirtyProject() {
		t.Fatal("restored label still dirty")
	}
	for i, rev := range formatRevisions[1:] {
		format.SetAttribute("VALUE", i+2)
		if !dirtyProject() {
			t.Fatal("format edit not protected")
		}
		syncInput()
		if vol.Format != "UDF" || vol.UDFRevision() != rev {
			t.Fatalf("wrong selected format %x", rev)
		}
	}
	iup.SetFocus(format)
	send.Call(format.GetPtr("WID"), 0x14f, 1, 0) // CB_SHOWDROPDOWN
	iup.Flush()
	if open, _, _ := send.Call(format.GetPtr("WID"), 0x157, 0, 0); open == 0 {
		t.Fatal("dropdown did not open")
	}
	send.Call(format.GetPtr("WID"), 0x14f, 0, 0)
	iup.SetFocus(files)
	format.SetAttribute("VALUE", 1)
	newProject()
	if vol.Format != "ISO" || len(vol.Root.Kids) != 0 || !empty() || !inZone(viewW/2, viewH/2) {
		t.Fatal("reset or drop target")
	}
	t.Log("sort, range selection, select-all, navigation, modes, format, reset and drop target OK")
	// Stage through the real asynchronous UI, then simulate an empty drive
	// receiving media. No drive is opened and no image is mounted.
	if dir := os.Getenv("DF_TIME_SAMPLES"); dir != "" {
		for _, name := range []string{"date-ISO.iso", "date-VAT.iso", "date-Master.iso"} {
			replace(blank(), nil, "", "新建项目", mmc.Status{})
			setDrives(nil)
			path := filepath.Join(t.TempDir(), "待写入.txt")
			if err := os.WriteFile(path, []byte("pending"), 0600); err != nil {
				t.Fatal(err)
			}
			addPaths(vol.Root, []string{path})
			deadline := time.Now().Add(3 * time.Second)
			for busy && time.Now().Before(deadline) {
				dispatchJobs()
				iup.LoopStep()
				time.Sleep(time.Millisecond)
			}
			if busy || !canAttachDisc() || !dirtyProject() {
				t.Fatal("project not ready after drop")
			}
			label.SetAttribute("VALUE", "自定名称")
			format.SetAttribute("VALUE", 4)
			read := 0
			refreshDriveList([]string{"test-drive"}, func() {
				read++
				if pick() != "test-drive" {
					t.Fatal("lost drive selection")
				}
				acceptDisc(pick(), nil, mmc.Status{}, blank(), nil, 0, true)
			})
			if read != 1 || len(edits.Past) != 1 || selectedRevision() != 0x200 || val(label) != "自定名称" || len(rows) != 1 {
				t.Fatal("blank disc lost staged data")
			}
			refreshDriveList([]string{"test-drive"}, func() {
				read++
				base, f, err := loadImage(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				out, n, err := base.WithPending(vol)
				if err != nil {
					f.Close()
					t.Fatal(err)
				}
				m := mmc.Status{State: 1, Profile: 0x1b, Track: 2, Valid: true, Free: 10000, End: base.End, Next: (base.End + 15) / 16 * 16}
				if name == "date-Master.iso" {
					m.ReadOnly = true
					m.State = 2
				}
				acceptDisc(pick(), f, m, out, base, n, true)
				refresh()
			})
			if read != 2 || mode != dataMode || !dirtyProject() || val(label) != "自定名称" || len(entries) != 2 || vol.Root.Find("待写入.txt") == nil || vol.Root.Find("时间.txt") == nil || canAttachDisc() {
				t.Fatalf("insertion did not merge %s %+v", name, entries)
			}
			if name == "date-Master.iso" && primary.GetAttribute("TITLE") != "转存新盘" {
				t.Fatal("read-only disc allowed burn")
			}
			refreshDriveList([]string{"test-drive"}, func() { t.Fatal("duplicate merge") })
			undoEdit()
			if len(entries) != 1 || vol.Root.Find("时间.txt") == nil || vol.Root.Pending() {
				t.Fatal("undo lost recorded files")
			}
			t.Logf("staged files + refresh + blank disc + %s + refresh again + undo OK", name)
		}
		replace(blank(), nil, "", "", mmc.Status{})
		setDrives(nil)
	}
	// Optional synthetic images from TestReopenedModification. Open files
	// directly in the desktop list without attaching any system volume.
	if dir := os.Getenv("DF_TIME_SAMPLES"); dir != "" {
		want := time.Date(2024, 2, 29, 16, 5, 6, 0, time.UTC).Local().Format("2006-01-02 15:04:05")
		for _, file := range []string{"date-ISO.iso", "date-UDF102.iso", "date-VAT.iso", "date-Master.iso", "legacy-UDF102.iso"} {
			q, f, e := loadImage(filepath.Join(dir, file))
			if e != nil {
				t.Fatal(e)
			}
			replace(q, f, "", file, mmc.Status{})
			iup.Flush()
			if len(entries) != 1 || entries[0].cells[2] != want {
				t.Fatalf("%s: wrong list timestamp %v", file, entries)
			}
			t.Logf("%s list time %s", file, entries[0].cells[2])
		}
		replace(blank(), nil, "", "", mmc.Status{})
	}
}

// Exercise the real native form before any explicit project reset.
func checkFirstInsert(t *testing.T) {
	t.Helper()
	defer func() {
		watching = false
		mode = dataMode
		replace(blank(), nil, "", "", mmc.Status{})
		setDrives(nil)
	}()
	for i, name := range []string{"startup", "refresh from image target", "label", "format", "removed last file", "copy tab with files", "refresh after new project"} {
		if i != 0 {
			mode = dataMode
			replace(blank(), nil, "", "", mmc.Status{})
			setDrives(nil)
		}
		setDrives([]string{"test-drive"})
		drive.SetAttribute("VALUE", 1)
		switch name {
		case "refresh from image target":
			drive.SetAttribute("VALUE", 2)
		case "label":
			label.SetAttribute("VALUE", "自定名称")
		case "format":
			format.SetAttribute("VALUE", 4)
		case "removed last file", "copy tab with files":
			before := snapshotNow()
			if err := vol.Root.Folder("待写目录"); err != nil {
				t.Fatal(err)
			}
			remember(before)
			refresh()
			if name == "removed last file" {
				selectAll()
				editSelection(false)
				if dirtyProject() {
					t.Fatal("empty local project marked dirty")
				}
			} else {
				changeMode(copyMode)
			}
		case "refresh after new project":
			newProject()
			if !watching || pick() != "test-drive" {
				t.Fatal("new project stopped waiting on empty drive")
			}
		}
		reads := 0
		refreshDriveList([]string{"test-drive"}, func() { reads++ })
		if !canAttachDisc() {
			t.Errorf("%s: automatic insertion blocked", name)
		}
		if reads != 1 || pick() != "test-drive" {
			t.Errorf("%s: refresh skipped, dirty=%t entries=%d source=%q picked=%q", name, dirtyProject(), len(rows), dev, pick())
		} else {
			t.Logf("first insertion %s OK", name)
		}
	}
}

func checkMediaWakeup(t *testing.T, hwnd uintptr, send *syscall.LazyProc) {
	t.Helper()
	now := time.Now()
	watching = true
	nextPoll = now.Add(discPollInterval)
	defer func() { watching = false; nextPoll = time.Time{}; polling = false; busy = false; mode = dataMode }()
	win.SetAttribute("DF_MEDIA_PENDING", 0)
	if scanDue(now) {
		t.Fatal("timer fired too early")
	}
	for _, event := range []uintptr{0x8000, 0x8004, 7} { // arrival, removal, device list change
		polling = true
		// Real arrival/removal notifications carry a DEV_BROADCAST_VOLUME.
		// A null lParam is only defined for DBT_DEVNODES_CHANGED.
		volume := [5]uint32{20, 2, 0, 1 << 5, 1}
		var param unsafe.Pointer
		if event != 7 {
			param = unsafe.Pointer(&volume[0])
		}
		for i := 0; i < 2; i++ {
			if result, _, err := send.Call(hwnd, 0x219, event, uintptr(param)); result == 0 && err != syscall.Errno(0) {
				t.Fatalf("WM_DEVICECHANGE %d: %v", event, err)
			}
		}
		runtime.KeepAlive(&volume)
		if scanDue(now) {
			t.Fatal("overlapping poll")
		}
		polling = false
		busy = true
		if scanDue(now) {
			t.Fatal("scan during write")
		}
		busy = false
		modalDepth++
		duringDialog := scanDue(now)
		modalDepth--
		if duringDialog {
			t.Fatal("scan while a modal dialog is open")
		}
		mode = imagesMode
		if scanDue(now) {
			t.Fatal("scan while editing image")
		}
		mode = dataMode
		pending := win.GetInt("DF_MEDIA_PENDING")
		first, second := scanDue(now), scanDue(now)
		if !first || second {
			t.Fatalf("missed or duplicate device notification %d pending=%d seen=%v,%v watch=%v enabled=%q hwnd=%x win=%x busy=%v modal=%d", event, pending, first, second, watching, win.GetAttribute("DF_WATCHMEDIA"), hwnd, win.GetPtr("WID"), busy, modalDepth)
		}
	}
	if !scanDue(nextPoll) {
		t.Fatal("fallback timer disabled")
	}
	t.Log("native media notifications, busy guard, image mode and timer fallback OK")
}

// Use ordinary temporary files to observe handle lifetimes. No device I/O.
func checkDriveRemoval(t *testing.T) {
	t.Helper()
	defer func() { replace(blank(), nil, "", "", mmc.Status{}); setDrives(nil); previousFailed = "" }()
	fake := func(path string) *mmc.Drive {
		f, err := os.CreateTemp(t.TempDir(), "disc")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return &mmc.Drive{File: f, Path: path}
	}
	for _, edited := range []bool{false, true} {
		old := fake("drive-a")
		m := mmc.Status{State: 1, Profile: 0x1b, End: 320, Key: [32]byte{1}}
		q := blank()
		q.R, q.End = old, m.End
		if err := q.Root.Folder("盘内目录"); err != nil {
			t.Fatal(err)
		}
		setDrives([]string{old.Path})
		drive.SetAttribute("VALUE", 1)
		replace(q, old, old.Path, "测试光盘", m)
		if edited {
			before := snapshotNow()
			if err := vol.Root.Folder("待写目录"); err != nil {
				t.Fatal(err)
			}
			remember(before)
			refresh()
		}
		refreshDriveList(nil, func() { t.Fatal("read missing drive") })
		if _, err := old.File.Stat(); err == nil || reader != nil {
			t.Fatal("old drive still open")
		}
		if !edited {
			if dev != "" || len(entries) != 0 || offlineSource != "" {
				t.Fatal("stale directory")
			}
			continue
		}
		if ensureSource() == nil || len(entries) != 2 || !dirtyProject() {
			t.Fatal("offline state lost")
		}
		other := fake("drive-b")
		wrong := m
		wrong.Key[1] = 1
		if reconnectDrive(other.Path, other, wrong) == nil || reader != nil {
			t.Fatal("accepted a different disc")
		}
		other.Close()
		back := fake("drive-b")
		if err := reconnectDrive(back.Path, back, m); err != nil {
			t.Fatal(err)
		}
		if vol.R != back || dev != back.Path || len(entries) != 2 {
			t.Fatal("did not restore original disc")
		}
		undoEdit()
		if vol.R != back || len(entries) != 1 {
			t.Fatal("undo restored stale reader")
		}
	}
	// A successful test write must keep even an unedited source tree.
	trial := fake("trial")
	state := mmc.Status{State: 1, Profile: 9, End: 320, Key: [32]byte{3}}
	q := blank()
	q.R, q.End = trial, state.End
	if e := q.Root.Folder("保持"); e != nil {
		t.Fatal(e)
	}
	replace(q, trial, trial.Path, "试写", state)
	trial.Close()
	releaseProjectDrive(trial.Path, true)
	if reader != nil || offlineSource != trial.Path || vol != q || vol.Root.Find("保持") == nil {
		t.Fatal("trial discarded unedited project")
	}
	if err := reconnectDrive(trial.Path, fake(trial.Path), state); err != nil {
		t.Fatal(err)
	}
	// A write attempt releases the original handle before opening the
	// drive exclusively. If that fails, a blank target must stay local.
	target := fake("write-target")
	replace(blank(), target, target.Path, "测试空白盘", mmc.Status{Profile: 0x1b})
	if err := vol.Root.Folder("未写入"); err != nil {
		t.Fatal(err)
	}
	changed = true
	target.Close()
	finishDisconnect(target.Path)
	if reader != nil || vol.R != nil || dev != "" || offlineSource != "" || !dirtyProject() || vol.Root.Find("未写入") == nil {
		t.Fatal("failure to open blank target lost the local project")
	}
	replace(blank(), nil, "", "", mmc.Status{})
	setDrives(nil)
	prev := watching
	defer func() { watching = prev }()
	for _, auto := range []bool{true, false} {
		watching = auto
		newProject()
		if watching != auto {
			t.Fatal("new project changed discovery mode without a drive")
		}
	}
	t.Log("device loss, original-disc undo, blank target failure and initial discovery OK")
}
func checkBDChoices(t *testing.T) {
	t.Helper()
	defer func() { replace(blank(), nil, "", "", mmc.Status{}); setDrives(nil) }()
	for _, profile := range []int{0x41, 0x43} {
		replace(blank(), nil, "", "", mmc.Status{})
		setDrives([]string{"test-drive"})
		s := mmc.Status{Profile: profile, Valid: true, Free: 4096, Total: 4096, Track: 1}
		acceptDisc("test-drive", nil, s, blank(), nil, 0, true)
		if selectedRevision() != 0x250 || dirtyProject() || advancedBD {
			t.Fatal("blank BD did not default to 2.50")
		}
		saved := prefs
		prefs.seal, prefs.verify = true, false
		seal, verify := effectiveOptions(s)
		prefs = saved
		if s.Random() && (seal || !verify || recordingFormat() != "UDF 2.50（随机写入）") || !s.Random() && (!seal || verify || recordingFormat() != "UDF 2.50 VAT") {
			t.Fatal("wrong effective options or layout", recordingFormat())
		}
		for i, rev := range formatRevisions {
			if rev == 0 {
				continue
			}
			format.SetAttribute("VALUE", i+1)
			if (checkFormat(s, projectRevision(), false) == nil) != (rev == 0x250) {
				t.Fatalf("missing BD warning %x", rev)
			}
			advancedBD = true
			if checkFormat(s, projectRevision(), false) != nil {
				t.Fatalf("advanced BD choice %x blocked", rev)
			}
			advancedBD = false
		}
		advancedBD = true
		s.Key[0]++
		acceptDisc("test-drive", nil, s, blank(), nil, 0, true)
		if advancedBD || selectedRevision() != 0x260 {
			t.Fatal("advanced BD preference leaked or explicit choice changed")
		}
	}
	t.Log("BD default, six UDF choices, advanced warning and disc-change reset OK")
}
