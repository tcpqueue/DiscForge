package main

import (
	"discforge/disc"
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

var target, verify, hint, more, undoButton H
var imagePath string
var rows []*disc.Node
var sorting int
var reverse, rendering, watching bool
var logFile *os.File
var historyEdits []snapshot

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
func remember(a snapshot) {
	if len(historyEdits) >= 12 {
		historyEdits = historyEdits[1:]
	}
	historyEdits = append(historyEdits, a)
	changed = true
}
func undoEdit() {
	if len(historyEdits) == 0 {
		return
	}
	a := historyEdits[len(historyEdits)-1]
	historyEdits = historyEdits[:len(historyEdits)-1]
	vol = a.v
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
		watching = false
		replace(blank(), nil, "", "新建项目", mmc.Status{})
	}
}
func selectedNodes() (out []*disc.Node) {
	for i, c := range val(files) {
		if c == '+' && i < len(rows) {
			out = append(out, rows[i])
		}
	}
	return
}
func selectIndex(i int) {
	if i < 0 || i >= len(rows) {
		return
	}
	files.SetAttribute("VALUE", strings.Repeat("-", i)+"+"+strings.Repeat("-", len(rows)-i-1))
	files.SetAttribute("TOPITEM", i+1)
	showTarget()
}
func dest() *disc.Node {
	if list := selectedNodes(); len(list) == 1 && list[0].Dir {
		return list[0]
	}
	return at()
}
func showTarget() {
	if rendering || busy {
		return
	}
	to := "当前目录"
	if n := dest(); n != at() {
		to = n.Name
	}
	target.SetAttribute("TITLE", fmt.Sprintf("已选 %d 项    ｜    新文件放到  %s", len(selectedNodes()), to))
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
	return func() { reverse = field == sorting && !reverse; sorting = field; refresh() }
}
func renderFiles() {
	rendering = true
	files.SetAttribute("REMOVEITEM", "ALL")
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
	for i, n := range rows {
		typ := size(n.Size)
		name := n.Name
		if n.Dir {
			typ = "文件夹"
			name += " /"
		}
		date := ""
		if !n.Time.IsZero() {
			date = n.Time.Local().Format("2006-01-02 15:04")
		}
		files.SetAttribute(fmt.Sprint(i+1), "  "+name+"       ·       "+typ+"       ·       "+date+"       ·       "+mark(n))
	}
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
		refresh()
	} else {
		notify("选中项已经在盘上。需要从新目录移除时请选择“隐藏”。")
	}
}
func review(title, text string, ask bool) bool {
	ok := false
	content := iup.Text().SetAttributes("MULTILINE=YES,READONLY=YES,EXPAND=YES,SCROLLBAR=YES").SetAttribute("VALUE", text)
	done := func(name string, y bool) H {
		return iup.Button(name).SetAttribute("PADDING", "14x5").SetCallback("ACTION", iup.ActionFunc(func(H) int { ok = y; return iup.CLOSE }))
	}
	copyBtn := btn("复制", func() { c := iup.Clipboard(); c.SetAttribute("TEXT", text); c.Destroy() })
	var line H
	if !ask {
		line = row(copyBtn, iup.Fill(), done("关闭", false))
	} else {
		line = row(copyBtn, iup.Fill(), done("继续", true), done("取消", false))
	}
	dlg := iup.Dialog(iup.Vbox(content, line).SetAttributes("MARGIN=14x12,GAP=8")).SetAttribute("TITLE", title).SetAttributes("RASTERSIZE=700x390,PARENTDIALOG=main")
	defer dlg.Destroy()
	iup.Popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	return ok
}
func checkChanges() bool {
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
	task("正在检查文件和目录…", func() error { return d.Stage(paths) }, func() {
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
	iup.Popup(f, iup.CENTERPARENT, iup.CENTERPARENT)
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
		files.SetAttribute("VALUE", strings.Repeat("-", len(rows)))
		showTarget()
	}
}
func wireList() {
	files.SetCallback("VALUECHANGED_CB", iup.ValueChangedFunc(func(H) int { showTarget(); return iup.DEFAULT }))
	files.SetCallback("K_ANY", iup.KAnyFunc(func(_ H, c int) int {
		if !busy && c == iup.K_DEL {
			editSelection(false)
			return iup.IGNORE
		}
		return iup.DEFAULT
	}))
	files.SetCallback("BUTTON_CB", iup.ButtonFunc(func(h H, b, down, x, y int, _ string) int {
		if b != iup.BUTTON3 || down == 0 || busy {
			return iup.DEFAULT
		}
		i := iup.ConvertXYToPos(h, x, y) - 1
		if i >= 0 && i < len(rows) {
			if v := val(files); i >= len(v) || v[i] != '+' {
				selectIndex(i)
			}
		}
		item := func(name string, fn func()) H {
			return iup.Item(name).SetCallback("ACTION", iup.ActionFunc(func(H) int { jobs <- fn; return iup.DEFAULT }))
		}
		m := iup.Menu(item("复制到电脑…", func() { export(false, false) }), item("不刻录所选", func() { editSelection(false) }), item("隐藏所选", func() { editSelection(true) }), item("新建目录…", folder))
		defer m.Destroy()
		iup.Popup(m, iup.MOUSEPOS, iup.MOUSEPOS)
		return iup.IGNORE
	}))
	var drops []string
	drop := iup.DropFilesFunc(func(h H, p string, left, x, y int) int {
		if busy {
			return iup.IGNORE
		}
		drops = append(drops, p)
		if left == 0 {
			d := at()
			if h == files {
				if i := iup.ConvertXYToPos(files, x, y) - 1; i >= 0 && i < len(rows) && rows[i].Dir {
					d = rows[i]
				}
			}
			a := drops
			drops = nil
			addPaths(d, a)
		}
		return iup.DEFAULT
	})
	files.SetCallback("DROPFILES_CB", drop)
	win.SetCallback("DROPFILES_CB", drop)
}
func openFolder(p string) {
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
