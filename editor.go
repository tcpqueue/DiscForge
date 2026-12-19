package main

import (
	"discforge/disc"
	"discforge/internal/app"
	"discforge/mmc"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var target, hint, undoButton H
var imagePath string
var rows []*disc.Node
var sorting int
var reverse, rendering, watching bool
var logFile *os.File
var edits app.History[snapshot]

type snapshot struct {
	v     *disc.Volume
	path  []string
	dirty bool
}

func snapshotNow() snapshot {
	a := snapshot{v: vol.Clone(), dirty: changed}
	for _, n := range stack[1:] {
		a.path = append(a.path, n.Name)
	}
	return a
}
func remember(a snapshot) { edits.Push(a); changed = true }
func undoEdit()           { moveEdit(false) }
func redoEdit()           { moveEdit(true) }
func moveEdit(redo bool) {
	if busy || redo && len(edits.Future) == 0 || !redo && len(edits.Past) == 0 {
		return
	}
	if a, ok := edits.Move(redo, snapshotNow()); ok {
		restoreSnapshot(a)
	}
}
func restoreSnapshot(a snapshot) {
	vol = a.v
	vol.Context = nil
	changed = a.dirty
	stack = []*disc.Node{vol.Root}
	for _, p := range a.path {
		if k := at().Find(p); k != nil {
			stack = append(stack, k)
		}
	}
	refresh()
}
func today() string       { return "光盘" + time.Now().Format("20060102") }
func blank() *disc.Volume { return disc.New("ISO", today()) }
func newProject() {
	if resetOK() {
		mode = dataMode
		// Keep waiting for a disc in an empty drive. Detach from a loaded
		// source so creating a new project cannot immediately reopen it.
		watching = dev == "" && (pick() != "" || watching && len(known) == 0) && canAttachDisc()
		if !watching {
			drive.SetAttribute("VALUE", len(known)+1)
		}
		previousFailed = ""
		replace(blank(), nil, "", "新建项目", mmc.Status{})
	}
}
func selectedNodes() (out []*disc.Node) {
	if !listVisible() {
		return
	}
	for i, v := range selection {
		if v && i < len(rows) {
			out = append(out, rows[i])
		}
	}
	return
}
func selectIndex(i int) { chooseRow(i, false, false) }
func dest() *disc.Node {
	if list := selectedNodes(); len(list) == 1 && list[0].Dir {
		return list[0]
	}
	return at()
}
func showTarget() {
	defer updatePrimary()
	if rendering || busy {
		return
	}
	a := selectedNodes()
	s := ""
	if len(a) > 0 {
		s = fmt.Sprintf("已选 %d 项", len(a))
	}
	if len(a) == 1 && a[0].Dir && mode != copyMode {
		s = "添加到 " + a[0].Name
	}
	target.SetAttribute("TITLE", s)
	if exportButton != 0 {
		enable(exportButton, len(a) > 0)
		enable(removeButton, len(a) > 0)
	}
}

func mark(n *disc.Node) string {
	switch {
	case n.Mounted:
		return "系统挂载"
	case n.Original != nil:
		return "替换同名文件"
	case n.Source != "" || n.NewDir:
		return "待刻录"
	case n.Pending():
		return "合并目录"
	case n.Other:
		return "另一文件系统"
	}
	return "已存储"
}
func sortBy(field int) func() {
	return func() {
		old := selectedNodes()
		reverse = field == sorting && !reverse
		sorting = field
		renderFiles()
		keep := map[*disc.Node]bool{}
		for _, n := range old {
			keep[n] = true
		}
		for i, v := range rows {
			if keep[v] {
				selection[i] = true
				cursor = i
				anchor = i
			}
		}
		showTarget()
		redraw()
	}
}
func renderFiles() {
	rendering = true

	rows = append([]*disc.Node(nil), at().Kids...)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if reverse {
			a, b = b, a
		}
		switch sorting {
		case 1:
			if a.Size != b.Size {
				return a.Size < b.Size
			}
		case 2:
			if !a.Time.Equal(b.Time) {
				return a.Time.Before(b.Time)
			}
		case 3:
			if mark(a) != mark(b) {
				return mark(a) < mark(b)
			}
		default:
			if a.Dir != b.Dir {
				return a.Dir
			}
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	entries = make([]tableEntry, len(rows))
	for i, n := range rows {
		entries[i] = displayItem(n)
	}
	selection = make([]bool, len(rows))
	cursor, anchor, hover, offset = -1, -1, -1, 0
	insideDrop = false
	holdSelection = false
	fitTable()
	rendering = false
	showTarget()
}
func editSelection(hide bool) {
	list := selectedNodes()
	if len(list) == 0 {
		return
	}
	if hide && !confirm(fmt.Sprintf("隐藏选中的 %d 项？写入后它们将从新目录消失。一次性光盘不会释放空间。", len(list))) {
		return
	}
	prior := snapshotNow()
	modified := false
	for _, n := range list {
		if hide {
			at().Remove(n.Name)
			modified = true
		} else if n.Pending() {
			at().Discard(n)
			modified = true
		}
	}
	if modified {
		remember(prior)
		if canAttachDisc() && len(vol.Root.Kids) == 0 {
			changed = false
		}
		refresh()
	} else {
		notify("选中项已经在盘上。需要从新目录移除时请选择“隐藏”。")
	}
}
func review(title, text string, ask bool) bool {
	if hiddenWait {
		return false
	}
	ok := false
	content := iup.Text().SetAttributes("MULTILINE=YES,READONLY=YES,EXPAND=YES,SCROLLBAR=YES").SetAttribute("VALUE", text)
	done := func(name string, y bool) H {
		return iup.Button(name).SetAttribute("PADDING", pixels(14, 5)).SetCallback("ACTION", iup.ActionFunc(func(H) int { ok = y; return iup.CLOSE }))
	}
	copyBtn := btn("复制", func() { c := iup.Clipboard(); c.SetAttribute("TEXT", text); c.Destroy() })
	cancel := done("关闭", false)
	line := row(copyBtn, iup.Fill(), cancel)
	if ask {
		cancel.SetAttribute("TITLE", "取消")
		iup.Insert(line, cancel, done("继续", true))
	}
	dlg := iup.Dialog(iup.Vbox(content, line).SetAttributes(layout("MARGIN=14x12,GAP=8"))).SetAttribute("TITLE", title).SetAttributes(layout("RASTERSIZE=700x390,PARENTDIALOG=main"))
	defer dlg.Destroy()
	dialogKeys(dlg, cancel, cancel)
	popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	return ok
}
func checkChanges() bool {
	if vol.Format != "ISO" && vol.Format != "UDF" {
		message("请选择文件系统版本。")
		return false
	}
	if e := vol.ValidateLabel(); e != nil {
		message(e.Error())
		return false
	}
	a := vol.Root.Changes()
	return len(a) == 0 || review("请核对名称和替换项", strings.Join(a, "\n"), true)
}
func addPaths(d *disc.Node, paths []string) {
	if len(paths) == 0 || paths[0] == "" || busy {
		return
	}
	a := snapshotNow()
	task("正在检查文件和目录…", func() error { return d.StageContext(vol.Context, paths) }, func() {
		remember(a)
		if d != at() {
			stack = append(stack, d)
		}
		if c := vol.Root.Changes(); len(c) > 0 {
			notify(fmt.Sprintf("有 %d 个改名或替换项，写入前会提示确认。", len(c)))
		}
	})
}
func pickFiles() {
	f := iup.FileDlg().SetAttributes("DIALOGTYPE=OPEN,MULTIPLEFILES=YES,PARENTDIALOG=main").SetAttribute("TITLE", "添加文件")
	defer f.Destroy()
	popup(f, iup.CENTERPARENT, iup.CENTERPARENT)
	if f.GetInt("STATUS") < 0 {
		return
	}
	a := strings.Split(val(f), "|")
	if len(a) == 1 {
		addPaths(dest(), a)
		return
	}
	var paths []string
	for _, p := range a[1:] {
		if p != "" {
			if !filepath.IsAbs(p) {
				p = filepath.Join(a[0], p)
			}
			paths = append(paths, p)
		}
	}
	addPaths(dest(), paths)
}
func folder() {
	d := dest()
	a := askName()
	if a == "" {
		return
	}
	before := snapshotNow()
	if e := d.Folder(a); e != nil {
		message(e.Error())
		return
	}
	remember(before)
	if d != at() {
		stack = append(stack, d)
	}
	refresh()
	for i, n := range rows {
		if n.Name == a {
			selectIndex(i)
			break
		}
	}
}
func up() {
	if len(stack) > 1 {
		stack = stack[:len(stack)-1]
		refresh()
	} else {
		clearSelection()
		redraw()
		showTarget()
	}
}
func wireList() {

	var drops []string
	drop := iup.DropFilesFunc(func(h H, p string, left, x, y int) int {
		if busy {
			drops = nil
			return iup.IGNORE
		}
		drops = append(drops, p)
		if left == 0 {
			d := at()
			if h == files {
				if i := rowAt(y); i >= 0 && i < len(rows) && rows[i].Dir {
					d = rows[i]
				}
			}
			a := drops
			drops = nil
			if mode == imagesMode && !listVisible() {
				if len(a) == 1 && resetOK() {
					openImage(a[0])
				}
			} else if mode != copyMode {
				addPaths(d, a)
			}
		}
		return iup.DEFAULT
	})
	files.SetCallback("DROPFILES_CB", drop)
	win.SetCallback("DROPFILES_CB", drop)
}
func openFolder(p string) {
	if hiddenWait {
		return
	}
	cmd := exec.Command("xdg-open", p)
	if runtime.GOOS == "windows" {
		cmd = exec.Command("explorer.exe", p)
	}
	if e := cmd.Start(); e == nil {
		go cmd.Wait()
	}
}
func initLog() {
	home, e := os.UserHomeDir()
	if e != nil {
		return
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = filepath.Join(home, ".local", "share")
	}
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		return
	}
	dir := filepath.Join(base, "discforge", "logs")
	if os.MkdirAll(dir, 0700) == nil {
		logFile, _ = os.OpenFile(filepath.Join(dir, time.Now().Format("2006-01-02")+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	}
}
