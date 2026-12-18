package main

import (
	"discforge/mmc"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/gen2brain/iup-go/iup"
)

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
	u := syscall.NewLazyDLL("user32.dll")
	titlePtr, _ := syscall.UTF16PtrFromString(name)
	hwnd, _, _ := u.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(titlePtr)))
	if hwnd == 0 {
		t.Fatal("no window")
	}
	send := u.NewProc("SendMessageW")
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
	gate := make(chan struct{})
	finished := false
	task("读取测试", func() error { reportProgress("写入测试", 32, 64); <-gate; return nil }, func() { finished = true })
	skipped := true
	task("冲突操作", func() error { return nil }, func() { skipped = false })
	iup.Flush()
	send.Call(files.GetPtr("WID"), 0x020a, uintptr(0xff88)<<16, 0) // WM_MOUSEWHEEL, -120
	iup.Flush()
	if offset == 0 || files.GetInt("ACTIVE") == 0 || label.GetInt("ACTIVE") != 0 || drive.GetInt("ACTIVE") != 0 || format.GetInt("ACTIVE") != 0 {
		close(gate)
		t.Fatalf("busy UI did not scroll or edits remained enabled: offset %d", offset)
	}
	close(gate)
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
