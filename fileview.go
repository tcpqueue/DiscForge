package main

import (
	"discforge/disc"
	"github.com/gen2brain/iup-go/iup"
	"path/filepath"
	"strings"
)

const (
	white    = "255 255 255"
	ink      = "34 43 56"
	muted    = "103 114 130"
	accent   = "46 126 240"
	sidebar  = "243 245 248"
	edge     = "229 233 239"
	blueText = "33 105 209"
)

type tableEntry struct {
	icon    string
	cells   [4]string
	pending bool
}

var entries []tableEntry
var hover, anchor, cursor, clickRow = -1, -1, -1, -1
var viewW, viewH, offset int
var insideDrop, holdSelection bool
var selection []bool

func displayItem(n *disc.Node) tableEntry {
	k := "file"
	typ := size(n.Size)
	if n.Dir {
		k = "dir"
		typ = "文件夹"
	} else {
		switch strings.ToLower(filepath.Ext(n.Name)) {
		case ".xls", ".xlsx", ".csv", ".ods", ".et":
			k = "sheet"
		case ".doc", ".docx", ".odt", ".wps":
			k = "word"
		case ".pdf":
			k = "pdf"
		case ".jpg", ".jpeg", ".png", ".bmp", ".gif":
			k = "picture"
		}
	}
	date := "—"
	if !n.Time.IsZero() {
		date = n.Time.Local().Format("2006-01-02 15:04:05")
	}
	return tableEntry{"row-" + k, [4]string{n.Name, typ, date, mark(n)}, n.Pending()}
}
func listOffsets(w int) [5]int {
	return [5]int{0, w - px(381), w - px(279), w - px(97), w}
}
func listVisible() bool { return mode != imagesMode || imagePath != "" }
func empty() bool       { return len(entries) == 0 || !listVisible() }
func box(h H, x, y, w, t int, color string) {
	if w <= 0 || t <= 0 {
		return
	}
	h.SetAttribute("DRAWSTYLE", "FILL").SetAttribute("DRAWCOLOR", color)
	iup.DrawRectangle(h, x, y, x+w-1, y+t-1)
}
func caption(h H, s string, x, y, w, height int, color string) {
	if w < 3 {
		return
	}
	h.SetAttribute("DRAWCOLOR", color)
	iup.DrawText(h, s, x, y, w, height)
}
func dropZone() (int, int, int, int) {
	w, h := px(390), px(192)
	if w > viewW-px(30) {
		w = viewW - px(30)
	}
	if h > viewH-px(20) {
		h = viewH - px(20)
	}
	return (viewW - w) / 2, (viewH - h) / 2, w, h
}
func drawEmpty(h H) {
	x, y, w, t := dropZone()
	c, bg := "199 207 219", "244 246 249"
	if insideDrop {
		c, bg = accent, "233 242 255"
	}
	for i := px(4); i < w-px(4); i += px(8) {
		box(h, x+i, y, px(5), px(1), c)
		box(h, x+i, y+t, px(5), px(1), c)
	}
	for i := px(4); i < t-px(4); i += px(8) {
		box(h, x, y+i, px(1), px(5), c)
		box(h, x+w, y+i, px(1), px(5), c)
	}
	cx, cy := viewW/2, viewH/2-px(24)
	r := px(26)
	if t < px(150) {
		r = px(18)
	}
	h.SetAttribute("DRAWCOLOR", bg)
	iup.DrawArc(h, cx-r, cy-r, cx+r, cy+r, 0, 360)
	if mode == dataMode || mode == imagesMode && listVisible() {
		box(h, cx-px(10), cy-px(1), px(21), px(2), ink)
		box(h, cx-px(1), cy-px(10), px(2), px(21), ink)
	} else {
		icon := "df-image"
		if mode == copyMode {
			icon = "df-data"
		}
		iup.DrawImage(h, icon, cx-px(9), cy-px(9), px(18), px(18))
	}
	h.SetAttribute("DRAWTEXTALIGNMENT", "ACENTER")
	a, b := "添加文件", "或将文件和文件夹拖到这里"
	if mode == imagesMode && !listVisible() {
		a, b = "选择镜像文件", "或将 ISO、UDF 镜像拖到这里"
	}
	if mode == copyMode {
		a, b = "读取光盘", "放入光盘后选择下方的光驱"
	}
	if len(stack) > 1 && listVisible() {
		a, b = "这个文件夹是空的", "点击添加文件，或返回上一级"
		if mode == copyMode {
			b = "点击返回上一级"
		}
	}
	caption(h, a, x, cy+px(32), w, px(22), ink)
	if t >= px(134) {
		caption(h, b, x, cy+px(59), w, px(22), muted)
	}
	h.SetAttribute("DRAWTEXTALIGNMENT", "ALEFT")
}
func paintTable(h H, _, _ float64) int {
	iup.DrawBegin(h)
	defer iup.DrawEnd(h)
	viewW, viewH = iup.DrawGetSize(h)
	w := viewW
	box(h, 0, 0, w, viewH, white)
	if empty() && busy {
		h.SetAttribute("DRAWTEXTALIGNMENT", "ACENTER")
		caption(h, current.stage, 0, viewH/2-px(12), w, px(24), muted)
		h.SetAttribute("DRAWTEXTALIGNMENT", "ALEFT")
		return iup.DEFAULT
	}
	if empty() {
		drawEmpty(h)
		return iup.DEFAULT
	}
	xs := listOffsets(w)
	box(h, 0, 0, w, headH, "247 248 250")
	box(h, 0, headH-1, w, 1, edge)
	for i, s := range []string{"名称", "大小", "修改时间", "状态"} {
		caption(h, s, xs[i]+px(11), px(6), xs[i+1]-xs[i]-px(14), px(22), muted)
		if i == sorting {
			sw, _ := iup.DrawGetTextSize(h, s)
			x := xs[i] + sw + px(18)
			for j := 0; j < px(4); j++ {
				y := px(15) + j
				if reverse {
					y = px(19) - j
				}
				box(h, x-j, y, 2*j+1, 1, muted)
			}
		}
	}
	for i := offset; i < len(entries); i++ {
		y := headH + (i-offset)*itemH
		if y >= viewH {
			break
		}
		row := entries[i]
		if selection[i] {
			box(h, 0, y, w, itemH, "224 238 255")
		} else if i == hover {
			box(h, 0, y, w, itemH, "244 248 253")
		}
		iup.DrawImage(h, row.icon, px(11), y+px(9), px(19), px(19))
		for j, t := range row.cells {
			left, c := xs[j]+px(11), muted
			if j == 0 {
				left += px(28)
				c = ink
			}
			if j == 3 && row.pending {
				c = blueText
			}
			caption(h, t, left, y+px(8), xs[j+1]-left-px(6), px(23), c)
		}
	}
	return iup.DEFAULT
}
func redraw() {
	if viewW > 0 {
		iup.Update(files)
	}
}
func pageRows() int {
	n := (viewH - headH) / itemH
	if n < 1 {
		return 1
	}
	return n
}
func scrollTo(i int) {
	if m := len(entries) - pageRows(); i > m {
		i = m
	}
	if i < 0 || empty() {
		i = 0
	}
	offset = i
	files.SetAttribute("POSY", i)
	redraw()
}
func fitTable() {
	n := len(entries)
	if empty() {
		n = 0
	}
	if n < pageRows() {
		n = pageRows()
	}
	files.SetAttribute("YMAX", n).SetAttribute("DY", pageRows()).SetAttribute("LINEY", 1)
	scrollTo(offset)
}
func rowAt(y int) int {
	if y < headH || empty() {
		return -1
	}
	i := offset + (y-headH)/itemH
	if i >= len(entries) {
		return -1
	}
	return i
}
func selectAll() {
	if empty() {
		return
	}
	for i := range selection {
		selection[i] = true
	}
	showTarget()
	redraw()
}
func clearSelection() {
	for i := range selection {
		selection[i] = false
	}
}
func chooseRow(i int, ctrl, shift bool) {
	if i < 0 || i >= len(selection) {
		clearSelection()
		anchor = -1
		cursor = -1
		showTarget()
		redraw()
		return
	}
	if !ctrl {
		clearSelection()
	}
	if shift && anchor >= 0 {
		a, b := anchor, i
		if a > b {
			a, b = b, a
		}
		for j := a; j <= b; j++ {
			selection[j] = true
		}
	} else {
		selection[i] = !selection[i]
		anchor = i
	}
	cursor = i
	if i < offset {
		scrollTo(i)
	} else if i >= offset+pageRows() {
		scrollTo(i - pageRows() + 1)
	}
	showTarget()
	redraw()
}
func activateRow(i int) {
	if i < 0 || i >= len(rows) {
		return
	}
	n := rows[i]
	if n.Dir {
		stack = append(stack, n)
		refresh()
	} else {
		text := n.Name + "\n" + size(n.Size)
		if n.Source != "" {
			text += "\n" + n.Source
		}
		message(text)
	}
}
func openEmpty() {
	switch {
	case mode == imagesMode && !listVisible():
		chooseImage()
	case mode == copyMode && len(stack) > 1:
		up()
	case mode == copyMode:
		readDrive()
	default:
		pickFiles()
	}
}
func inZone(x, y int) bool {
	a, b, w, t := dropZone()
	return empty() && x >= a && y >= b && x < a+w && y < b+t
}
func tableMouse(h H, b, down, x, y int, status string) int {
	if busy {
		return iup.IGNORE
	}
	i := rowAt(y)
	if down == 0 {
		if b == iup.BUTTON1 && holdSelection && i == clickRow && i >= 0 {
			chooseRow(i, false, false)
		}
		holdSelection = false
		return iup.DEFAULT
	}
	iup.SetFocus(h)
	holdSelection = false
	if b == iup.BUTTON3 {
		if i >= 0 && !selection[i] {
			chooseRow(i, false, false)
		}
		if i >= 0 {
			selectionMenu()
		} else {
			projectMenu()
		}
		return iup.IGNORE
	}
	if b != iup.BUTTON1 {
		return iup.DEFAULT
	}
	if empty() {
		if inZone(x, y) && !iup.IsDouble(status) {
			jobs <- openEmpty
		}
		return iup.DEFAULT
	}
	if y < headH {
		for j, a := range listOffsets(viewW) {
			if x < a && j > 0 {
				sortBy(j - 1)()
				break
			}
		}
		return iup.DEFAULT
	}
	if iup.IsDouble(status) {
		activateRow(i)
		return iup.DEFAULT
	}
	ctrl, shift := iup.IsControl(status), iup.IsShift(status)
	clickRow = i
	if i >= 0 && selection[i] && !ctrl && !shift {
		holdSelection = true
	} else {
		chooseRow(i, ctrl, shift)
	}
	return iup.DEFAULT
}
func listKey(h H, c int) int {
	if busy {
		return iup.IGNORE
	}
	if shortcut(h, c) == iup.IGNORE {
		return iup.IGNORE
	}
	key := iup.XKeyBase(c)
	if iup.IsCtrlXKey(c) {
		switch key {
		case 'a', 'A':
			selectAll()
			return iup.IGNORE
		case 'z', 'Z':
			if mode != copyMode {
				undoEdit()
			}
			return iup.IGNORE

		}
	}
	if key == iup.K_BS {
		up()
		return iup.IGNORE
	}
	if empty() {
		if key == iup.K_CR {
			openEmpty()
			return iup.IGNORE
		}
		return iup.DEFAULT
	}
	i := cursor
	switch key {
	case iup.K_DEL:
		if mode != copyMode {
			editSelection(false)
		}
		return iup.IGNORE
	case iup.K_CR:
		activateRow(i)
		return iup.IGNORE
	case iup.K_HOME:
		i = 0
	case iup.K_END:
		i = len(rows) - 1
	case iup.K_DOWN:
		i++
	case iup.K_UP:
		i--
	case iup.K_PGDN:
		i += pageRows()
	case iup.K_PGUP:
		i -= pageRows()
	default:
		return iup.DEFAULT
	}
	if i < 0 {
		i = 0
	}
	if i >= len(rows) {
		i = len(rows) - 1
	}
	chooseRow(i, false, iup.IsShiftXKey(c))
	return iup.IGNORE
}
func fileView() H {
	h := iup.Canvas().SetAttributes("EXPAND=YES,BORDER=NO,SCROLLBAR=VERTICAL,YAUTOHIDE=YES,CANFOCUS=YES,DRAWTEXTELLIPSIS=YES,DRAWTEXTCLIP=YES,DRAWTEXTALIGNMENT=ALEFT").SetAttribute("BGCOLOR", white)
	h.SetCallback("ACTION", iup.CanvasActionFunc(paintTable))
	h.SetCallback("RESIZE_CB", iup.ResizeFunc(func(_ H, w, t int) int { viewW, viewH = w, t; fitTable(); return iup.DEFAULT }))
	h.SetCallback("SCROLL_CB", iup.ScrollFunc(func(_ H, _ int, _, y float64) int { scrollTo(int(y + .5)); return iup.DEFAULT }))
	h.SetCallback("WHEEL_CB", iup.WheelFunc(func(_ H, d float64, _, _ int, _ string) int { scrollTo(offset - int(3*d)); return iup.DEFAULT }))
	h.SetCallback("K_ANY", iup.KAnyFunc(listKey))
	h.SetCallback("BUTTON_CB", iup.ButtonFunc(tableMouse))
	h.SetCallback("MOTION_CB", iup.MotionFunc(func(h H, x, y int, s string) int {
		if busy {
			return iup.DEFAULT
		}
		i := rowAt(y)
		z := inZone(x, y)
		if i != hover || z != insideDrop {
			hover, insideDrop = i, z
			if z {
				h.SetAttribute("CURSOR", "HAND")
			} else {
				h.SetAttribute("CURSOR", "ARROW")
			}
			if i >= 0 {
				h.SetAttribute("TIP", entries[i].cells[0])
			} else {
				h.SetAttribute("TIP", "")
			}
			redraw()
		}
		return iup.DEFAULT
	}))
	h.SetCallback("LEAVEWINDOW_CB", iup.LeaveWindowFunc(func(h H) int { hover = -1; insideDrop = false; holdSelection = false; redraw(); return iup.DEFAULT }))
	return h
}
