package main

import (
	"discforge/disc"
	"discforge/internal/buildinfo"
	"discforge/mmc"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"os"
	"path/filepath"
	"strings"
)

const (
	dataMode = iota
	imagesMode
	copyMode
)

var (
	mode                                                                                                                        int
	nav                                                                                                                         [3]H
	navTitle                                                                                                                    = [3]string{"数据刻录", "镜像管理", "复制光盘"}
	navIcon                                                                                                                     = [3]string{"data", "image", "copy"}
	heading, primary, settings, exportButton, removeButton, addButton, folderButton, upButton                                   H
	bottomPanel, bottomLine, toolsRow, capacityRow, formLabel, formatBox, driveBox, imageBox, imageName, copyBox, copyTo, usage H
	journal                                                                                                                     strings.Builder
	sourceName                                                                                                                  = "新建项目"
)

func yn(v bool) string {
	if v {
		return "YES"
	}
	return "NO"
}
func visible(h H, on bool) {
	h.SetAttribute("FLOATING", yn(!on)).SetAttribute("VISIBLE", yn(on))
}
func enable(h H, on bool) { h.SetAttribute("ACTIVE", yn(on)) }
func textLabel(s string) H {
	return iup.Label(s).SetAttributes("ELLIPSIS=YES,ALIGNMENT=ALEFT:ACENTER").SetAttribute("FGCOLOR", ink).SetAttribute("BGCOLOR", paper)
}
func secondary(s string) H { return textLabel(s).SetAttribute("FGCOLOR", muted) }
func tint(parent H, c string) H {
	return iup.BackgroundBox(parent).SetAttribute("BGCOLOR", c).SetAttribute("BACKCOLOR", c).SetAttribute("BACKIMAGE", "df-pixel").SetAttributes("BORDER=NO,EXPAND=YES")
}
func spacer(w, h int) H { return raster(iup.Space(), w, h) }

var stopAction iup.FlatActionFunc

func flat(s, icon, tip string, f func()) H {
	b := scaled(iup.FlatButton(s), "BORDERWIDTH=0,PADDING=8x5,SPACING=6,FOCUSFEEDBACK=YES,ALIGNMENT=ACENTER:ACENTER")
	b.SetAttribute("BGCOLOR", paper).SetAttribute("FGCOLOR", ink).SetAttribute("HLCOLOR", theme.hover).SetAttribute("PSCOLOR", theme.pressed)
	if icon != "" {
		b.SetAttribute("IMAGE", "df-"+icon)
	}
	if tip != "" {
		b.SetAttribute("TIP", tip)
	}
	b.SetCallback("FLAT_ACTION", iup.FlatActionFunc(func(button H) int {
		if !busy {
			f()
		}
		return iup.DEFAULT
	}))
	return b
}
func iconButton(icon, tip string, fn func()) H {
	return raster(flat("", icon, tip, fn), 32, 32)
}
func changeMode(i int) {
	defer iup.SetFocus(files)
	if mode == i {
		return
	}
	mode = i
	if mode == copyMode && len(vol.Root.Kids) == 0 && canAttachDisc() && pick() == "" && len(known) > 0 {
		drive.SetAttribute("VALUE", 1)
		watching = true
		previousFailed = ""
	}
	refresh()
}
func sidebarUI() H {
	name := iup.Label("映刻").SetAttribute("FGCOLOR", ink).SetAttribute("BGCOLOR", sidebar).SetAttributes("FONTSTYLE=Bold,FONTSIZE=12")
	logo := iup.Label("").SetAttribute("IMAGE", "df-logo").SetAttribute("BGCOLOR", sidebar)
	brandText = name
	brand := scaled(row(spacer(6, 0), logo, name), "GAP=9")
	side := func(s, icon string, f func()) H {
		return scaled(flat(s, icon, "", f), "RASTERSIZE=160x40,ALIGNMENT=ALEFT:ACENTER,PADDING=14x5,SPACING=11").SetAttribute("BGCOLOR", sidebar).SetAttribute("HLCOLOR", theme.hover)
	}
	for i := range nav {
		j := i
		nav[i] = side(navTitle[i], navIcon[i], func() { changeMode(j) })
	}
	tools := side("光驱工具", "tool", manage)
	logs := side("操作日志", "log", func() {
		s := journal.String()
		if s == "" {
			s = "暂无操作记录"
		}
		review("操作日志", s, false)
	})
	col := scaled(iup.Vbox(brand, spacer(0, 20), nav[0], nav[1], nav[2], iup.Fill(), tools, logs), "MARGIN=12x18,GAP=4")
	return tint(col, sidebar).SetAttribute("EXPAND", "VERTICAL")
}

type command struct {
	name string
	fn   func()
}

func menu(items ...command) {
	choices := make([]H, 0, len(items))
	for _, item := range items {
		if item.name == "" {
			choices = append(choices, iup.Separator())
			continue
		}
		f := item.fn
		project := vol
		opt := iup.Item(item.name).SetCallback("ACTION", iup.ActionFunc(func(H) int {
			jobs <- func() {
				if !busy && project == vol && f != nil {
					f()
				}
			}
			return iup.DEFAULT
		}))
		enable(opt, f != nil)
		choices = append(choices, opt)
	}
	m := iup.Menu(choices...)
	defer m.Destroy()
	popup(m, iup.MOUSEPOS, iup.MOUSEPOS)
}
func addDir() { addPaths(dest(), []string{pathDialog("DIR", "添加文件夹")}) }
func selectExport() {
	if len(selectedNodes()) == 0 {
		return
	}
	export(false, false)
}
func selectRemove() {
	for _, n := range selectedNodes() {
		if !n.Pending() {
			editSelection(true)
			return
		}
	}
	editSelection(false)
}
func selectionMenu() {
	items := []command{{"导出所选…", selectExport}, {"全选", selectAll}}
	if mode != copyMode {
		items = append(items, command{}, command{"不刻录所选", func() { editSelection(false) }}, command{"隐藏所选…", func() { editSelection(true) }}, command{"新建文件夹…", folder})
	}
	menu(items...)
}
func shortcut(_ H, c int) int {
	if busy {
		if c == iup.K_ESC {
			requestStop(false)
			return iup.IGNORE
		}
		return iup.DEFAULT
	}
	if iup.XKeyBase(c) == iup.K_F5 {
		refreshMedia()
		return iup.IGNORE
	}
	if !iup.IsCtrlXKey(c) {
		return iup.DEFAULT
	}
	switch iup.XKeyBase(c) {
	case 'y', 'Y', 'z', 'Z':
		if mode == copyMode || iup.GetFocus() == label {
			return iup.DEFAULT
		}
		if iup.XKeyBase(c) == 'y' || iup.XKeyBase(c) == 'Y' || iup.IsShiftXKey(c) {
			redoEdit()
		} else {
			undoEdit()
		}
	case 'n', 'N':
		newProject()
	case 'o', 'O':
		chooseImage()
	case 's', 'S':
		if listVisible() {
			save()
		}
	default:
		return iup.DEFAULT
	}
	return iup.IGNORE
}
func about() {
	message("映刻  DiscForge  " + buildinfo.Version + "\n\nISO9660、Joliet、Rock Ridge 和 UDF 数据光盘工具\n免费开源，允许商用")
}
func projectMenu() {
	if !listVisible() {
		menu(command{"新建项目", newProject}, command{"打开镜像…", chooseImage}, command{"打开项目草稿…", chooseProject}, command{"关于映刻", about})
		return
	}
	list := []command{{"新建项目\tCtrl+N", newProject}, {"打开镜像…\tCtrl+O", chooseImage}, {"打开项目草稿…", chooseProject}, {"另存项目草稿…", saveProject}, {"保存镜像…\tCtrl+S", save}}
	if listVisible() && mode != copyMode {
		list = append(list, command{}, command{"添加文件…", pickFiles}, command{"添加文件夹…", addDir}, command{"新建文件夹…", folder}, command{"撤销\tCtrl+Z", undoEdit}, command{"重做\tCtrl+Y", redoEdit})
	}
	if vol.Format == "ISO" && vol.R != nil && mode != copyMode {
		list = append(list, command{"恢复长文件名（优先 Rock Ridge）…", recoverNames})
	}
	if len(vol.Root.Kids) > 0 {
		list = append(list, command{}, command{"全选", selectAll}, command{"导出全部…", func() { export(true, false) }}, command{"转存到新盘…", func() { export(true, true) }})
	}
	list = append(list, command{}, command{"校验、试写与维护…", archiveTools}, command{"项目信息", diagnose}, command{"刻录设置…", configure}, command{"关于映刻", about})
	menu(list...)
}

var rates = []string{"自动速度", "最低速", "最高速", "2x", "4x", "8x", "16x"}
var prefs = struct {
	rate                int
	seal, verify, eject bool
}{0, false, true, true}

func configure() {
	rate := combo(rates...).SetAttribute("VISIBLECOLUMNS", 12).SetAttribute("VALUE", prefs.rate+1)
	option := func(text string, checked bool) H {
		b := iup.Toggle(text)
		if checked {
			b.SetAttribute("VALUE", "ON")
		}
		return b
	}
	seal, verify := effectiveOptions(medium)
	a, b, c := option("封盘，之后不能再追加", seal), option("刻录后回读校验", verify), option("完成后弹出光盘", prefs.eject)
	if medium.Random() {
		enable(a, false)
		enable(b, false)
		a.SetAttribute("TITLE", "当前盘片不支持封盘")
		b.SetAttribute("TITLE", "刻录后回读校验（当前盘片必选）")
	}
	var advanced H
	fallback := option("指定速度不受支持时，允许使用光驱默认速度", preferences.AllowAutoSpeed)
	controls := []H{row(iup.Label("刻录速度"), iup.Fill(), rate), fallback, b}
	var quick H
	if medium.Random() && !medium.ForeignUDF() {
		quick = option("快速校验（完整校验目录，小文件全读，大文件抽检）", preferences.QuickVerify)
		controls = append(controls, quick)
	}
	controls = append(controls, c, a)
	dir := preferences.Stage
	field := raster(iup.Text().SetAttribute("READONLY", "YES"), 260, fieldHeight)
	showDir := func() {
		name := dir
		if name == "" {
			name = "系统默认（用户缓存）"
		}
		if env := os.Getenv("DISCFORGE_TEMP"); env != "" {
			name = "环境变量指定  " + env
		}
		field.SetAttribute("VALUE", name).SetAttribute("TIP", name)
	}
	showDir()
	selectDir := btn("选择…", func() {
		if p := pathDialog("DIR", "选择刻录与拖出暂存目录"); p != "" {
			dir = p
			showDir()
		}
	})
	revert := btn("默认", func() { dir = ""; showDir() })
	enable(selectDir, os.Getenv("DISCFORGE_TEMP") == "")
	enable(revert, os.Getenv("DISCFORGE_TEMP") == "")
	controls = append(controls, row(iup.Label("暂存目录"), field, selectDir, revert))
	if dev != "" && medium.BluRay() {
		advanced = option("高级选项  允许蓝光使用其他 UDF 版本", advancedBD)
		controls = append(controls, advanced, secondary("其他设备可能无法读取。此设置仅对当前盘片生效。"))
	}
	ok := false
	done := func(text string, apply bool) H {
		return scaled(iup.Button(text), "PADDING=14x4").SetCallback("ACTION", iup.ActionFunc(func(H) int { ok = apply; return iup.CLOSE }))
	}
	cancel, approve := done("取消", false), done("确定", true)
	controls = append(controls, spacer(0, 5), row(iup.Fill(), cancel, approve))
	dlg := iup.Dialog(iup.Vbox(controls...).SetAttributes(layout("MARGIN=22x20,GAP=15"))).SetAttributes("PARENTDIALOG=main,RESIZE=NO").SetAttribute("TITLE", "刻录设置")
	defer dlg.Destroy()
	dialogKeys(dlg, approve, cancel)
	popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	if ok {
		if e := setStage(dir); e != nil {
			message(e.Error())
			return
		}
		defer refresh()
		if n := rate.GetInt("VALUE"); n > 0 && n <= len(rates) {
			prefs.rate = n - 1
		}
		if !medium.Random() {
			prefs.seal = val(a) == "ON"
			prefs.verify = val(b) == "ON"
		}
		prefs.eject = val(c) == "ON"
		preferences.AllowAutoSpeed = val(fallback) == "ON"
		if quick != 0 {
			preferences.QuickVerify = val(quick) == "ON"
		}
		if advanced != 0 {
			advancedBD = val(advanced) == "ON"
		}
		if e := storePreferences(); e != nil {
			message("保存设置失败：" + e.Error())
		}
	}
}
func ejectDrive() {
	p := pick()
	if p == "" {
		message("请先选择光驱。")
		return
	}
	task("正在弹出光盘…", func() error {
		if err := backend.Release(p); err != nil {
			return err
		}
		d, e := backend.Open(p, false)
		if e != nil {
			return e
		}
		defer d.Close()
		return d.Eject()
	}, func() {
		delete(askedBackground, p)
		disconnectDrive(p)
		if offlineSource == "" {
			notify("光盘已弹出")
		}
	})
}
func refreshMedia() {
	var paths []string
	task("正在查找光驱…", func() error { paths = backend.List(); return nil }, func() {
		refreshDriveList(paths, readDrive)
	})
}

func refreshDriveList(paths []string, read func()) {
	updateDriveChoices(paths)
	previousFailed = ""
	switch {
	case len(paths) == 0:
		notify("未检测到光驱，请检查连接。")
	case pick() == "":
		notify("光驱列表已刷新，请选择目标光驱。")
	case offlineSource == "" && dirtyProject() && !canAttachDisc():
		notify("已保留当前目录和待写入的修改。换盘前请先保存项目。")
	default:
		read()
	}
}
func primaryAction() {
	if mode == dataMode && dev != "" && dev == pick() && medium.BackgroundFormatting() && medium.Writable() != nil {
		if offlineSource == "" && medium.CanResumeBackground() && askBackground(dev, medium) {
			resumeBackground(dev, medium)
		}
		return
	}
	switch mode {
	case imagesMode:
		if imagePath == "" {
			chooseImage()
		} else {
			save()
		}
	case copyMode:
		if len(vol.Root.Kids) == 0 {
			readDrive()
			return
		}
		if copyTo.GetInt("VALUE") == 3 {
			copyDrive()
			return
		}
		transfer := copyTo.GetInt("VALUE") == 2
		export(transfer || len(selectedNodes()) == 0, transfer)
	default:
		if pick() == "" || imagePath != "" {
			save()
		} else if dev != "" && (medium.Writable() != nil || !vol.Writable()) && vol.End > 0 {
			export(true, true)
		} else {
			burn()
		}
	}
}
func bottomUI() H {
	// Keep both rows on the same grid, including their trailing actions.
	const caption, source, name, kind, gap = 68, 330, 154, 248, 8
	const actions = name + kind - source
	formRow := func(children ...H) H {
		return scaled(iup.Hbox(children...), "MARGIN=0x0,GAP=8,ALIGNMENT=ACENTER")
	}
	fieldTitle := func(s string) H { return raster(textLabel(s), caption, fieldHeight) }
	formLabel = fieldTitle("刻录目标")
	reload := raster(flat("", "refresh", "刷新并读取光盘", refreshMedia), fieldHeight, fieldHeight)
	eject := raster(flat("", "eject", "弹出光盘", ejectDrive), fieldHeight, fieldHeight)
	driveBox = formRow(formChoice(drive, source), scaled(iup.Hbox(reload, eject), "GAP=4,MARGIN=0x0"))
	imageName = iup.Text().SetAttribute("READONLY", "YES")
	imageBox = formRow(formText(imageName, source), raster(flat("浏览…", "", "打开已有镜像文件", chooseImage), actions, fieldHeight))
	formatBox = formRow(fieldTitle("光盘名称"), formText(label, name), formChoice(format, kind))
	copyTo = formChoice(combo("电脑文件夹", "新光盘（先转存）", "另一台光驱（直接复制）"), name+gap+kind)
	copyTo.SetCallback("VALUECHANGED_CB", iup.ValueChangedFunc(func(H) int { updatePrimary(); return iup.DEFAULT }))
	copyBox = formRow(fieldTitle("复制到"), copyTo)
	settings = raster(flat("设置", "options", "刻录速度、封盘、校验与弹出", configure), 110, fieldHeight)
	primary = scaled(flat("开始刻录", "", "", primaryAction), "RASTERSIZE=110x34,FONTSTYLE=Bold").SetAttribute("BGCOLOR", accent).SetAttribute("HLCOLOR", accent).SetAttribute("PSCOLOR", accent).SetAttribute("FGCOLOR", theme.onBrand)
	line1 := formRow(formLabel, driveBox, imageBox, iup.Fill(), settings)
	line2 := formRow(formatBox, copyBox, iup.Fill(), primary)
	return scaled(iup.Vbox(line1, line2), "MARGIN=0x0,GAP=12")
}
func buildUI() {
	bindingLayout = true
	defer func() { bindingLayout = false }()
	initTheme()
	installGlyphs()
	iup.SetHandle("df-pixel", iup.ImageRGBA(1, 1, []byte{0, 0, 0, 0}))
	drive = combo()
	setDrives(nil)
	format = combo().SetAttribute("VISIBLEITEMS", 7)
	showFormats(vol)
	label = iup.Text().SetAttribute("VALUE", vol.Label)
	onMetadataEdit := iup.ValueChangedFunc(func(H) int {
		if !busy && primary != 0 {
			updatePrimary()
		}
		return iup.DEFAULT
	})
	label.SetCallback("VALUECHANGED_CB", onMetadataEdit)
	format.SetCallback("VALUECHANGED_CB", iup.ValueChangedFunc(func(H) int {
		if !busy && !bindingLayout && primary != 0 && dev != "" && vol.End == 0 {
			refresh()
		} else {
			updatePrimary()
		}
		return iup.DEFAULT
	}))
	files = fileView()
	heading = textLabel(navTitle[0]).SetAttributes("FONTSIZE=16,FONTSTYLE=Bold")
	footer = scaled(secondary(""), "EXPAND=HORIZONTAL,RASTERSIZE=1x24")
	moreButton = iconButton("menu", "更多操作", projectMenu)
	header := row(heading, spacer(10, 1), footer, moreButton)
	crumb = scaled(textLabel("根目录"), "EXPAND=HORIZONTAL,RASTERSIZE=1x28")
	upButton = iconButton("up", "返回上一级", up)
	addButton = flat("添加文件", "add", "添加一个或多个文件", pickFiles)
	folderButton = iconButton("folder", "添加文件夹", addDir)
	removeButton = iconButton("delete", "移除待刻录项或隐藏已存储项", selectRemove)
	exportButton = iconButton("export", "导出所选", selectExport)
	undoButton = iconButton("undo", "撤销上一次编辑", undoEdit)
	toolsRow = row(upButton, crumb, addButton, folderButton, exportButton, removeButton, undoButton)
	scaled(toolsRow, "GAP=4")
	target = scaled(secondary(""), "EXPAND=HORIZONTAL,RASTERSIZE=1x24")
	summary = secondary("")
	usage = secondary("")
	bar = scaled(iup.ProgressBar(), "EXPAND=NO,RASTERSIZE=110x6")
	capacityRow = row(summary, target, bar, usage)
	hint = scaled(secondary(""), "EXPAND=HORIZONTAL,RASTERSIZE=1x22").SetAttribute("FGCOLOR", theme.caution)
	bottomLine = scaled(iup.Canvas(), "CANFOCUS=NO,BORDER=NO,EXPAND=HORIZONTAL,RASTERSIZE=x1").SetCallback("ACTION", iup.CanvasActionFunc(func(h H, _, _ float64) int {
		iup.DrawBegin(h)
		w, _ := iup.DrawGetSize(h)
		box(h, 0, 0, w, px(1), edge)
		iup.DrawEnd(h)
		return iup.DEFAULT
	}))
	bottomPanel = bottomUI()
	activity = scaled(iup.Canvas(), "CANFOCUS=NO,BORDER=NO,EXPAND=HORIZONTAL,RASTERSIZE=x37,DRAWTEXTCLIP=YES,DRAWTEXTELLIPSIS=YES").SetAttribute("BGCOLOR", paper)
	activity.SetCallback("ACTION", iup.CanvasActionFunc(paintProgress))
	cancelTask = raster(flat("取消", "", "请求停止当前任务", func() { requestStop(false) }), 94, fieldHeight)
	stopAction = func(H) int { requestStop(false); return iup.DEFAULT }
	cancelTask.SetCallback("FLAT_ACTION", stopAction)
	taskRow = row(activity, cancelTask)
	visible(taskRow, false)
	visible(activity, false)
	sidePanel = sidebarUI()
	content := scaled(iup.Vbox(header, toolsRow, files, capacityRow, hint, taskRow, bottomLine, bottomPanel), "MARGIN=24x20,GAP=10")
	body = scaled(iup.Hbox(sidePanel, tint(content, paper)), "GAP=0,MARGIN=0x0")
	win = iup.Dialog(body).SetAttributes(windowSize()).SetAttribute("SHRINK", "YES").SetAttribute("DF_AUTODPI", "YES").SetAttribute("DF_WATCHMEDIA", "YES").SetAttribute("TITLE", title).SetAttribute("ICON", "df-logo")
	iup.SetHandle("main", win)
	win.SetCallback("SHOW_CB", iup.ShowFunc(func(_ H, state int) int {
		if state == iup.SHOW {
			fitForm()
			iup.Refresh(win)
		}
		return iup.DEFAULT
	}))
	win.SetCallback("K_ANY", iup.KAnyFunc(shortcut))
	win.SetCallback("CLOSE_CB", iup.CloseFunc(func(H) int {
		if dragging && !busy {
			closing = true
			return iup.IGNORE
		}
		if busy {
			requestStop(true)
			return iup.IGNORE
		}
		if !resetOK() {
			return iup.IGNORE
		}
		return iup.CLOSE
	}))
	wireList()
	drive.SetCallback("VALUECHANGED_CB", iup.ValueChangedFunc(func(H) int {
		if busy || updatingDrives {
			return iup.DEFAULT
		}
		if pick() == "" {
			watching = false
			// Changing the output must not discard the loaded source.
		} else if offlineSource != "" || !dirtyProject() || canAttachDisc() {
			readDrive()
		} else if pick() != dev {
			sel := len(known) + 1
			for i, name := range known {
				if name == dev {
					sel = i + 1
					break
				}
			}
			updatingDrives = true
			drive.SetAttribute("VALUE", sel)
			updatingDrives = false
			notify("当前有未保存的修改，请先保存再切换光驱。")
		}
		updatePrimary()
		return iup.DEFAULT
	}))
	refresh()
}
func updatePrimary() {
	if primary == 0 || busy {
		return
	}
	text := "开始刻录"
	ready := len(vol.Root.Kids) > 0 || changed || vol.End > 0 && dirtyProject()
	switch mode {
	case imagesMode:
		text = "保存镜像"
		if imagePath == "" {
			text = "打开镜像"
			ready = true
		}
	case copyMode:
		text = "开始复制"
		if len(vol.Root.Kids) == 0 {
			text = "读取光盘"
			ready = pick() != ""
		} else if copyTo.GetInt("VALUE") == 3 {
			text = "双光驱复制"
		} else if copyTo.GetInt("VALUE") == 2 {
			text = "转存新盘"
		} else if len(selectedNodes()) > 0 {
			text = "复制所选"
		} else {
			text = "复制全部"
		}
	default:
		if pick() == "" || imagePath != "" {
			text = "创建镜像"
			if imagePath != "" {
				text = "保存镜像"
			}
		} else if dev != "" && (medium.Writable() != nil || !vol.Writable()) && vol.End > 0 {
			text = "转存新盘"
		}
	}
	if formatIssue() != nil {
		ready = false
	}
	if mode == dataMode && dev != "" && dev == pick() && medium.BackgroundFormatting() && medium.Writable() != nil {
		text, ready = "等待格式化", false
		if medium.CanResumeBackground() {
			text, ready = resumeAction, true
		}
	}
	if offlineSource != "" && mode != imagesMode {
		ready = false
		text = "等待原光盘"
	}
	primary.SetAttribute("TITLE", text)
	enable(primary, ready)
	if ready {
		primary.SetAttribute("BGCOLOR", accent).SetAttribute("FGCOLOR", theme.onBrand)
	} else {
		primary.SetAttribute("BGCOLOR", theme.disabled).SetAttribute("FGCOLOR", muted)
	}
}
func updateWorkspace(count, total, pending int) {
	for i, b := range nav {
		bg, fg, hl, icon := sidebar, ink, theme.hover, "df-"+navIcon[i]
		if i == mode {
			bg, fg, hl, icon = accent, theme.onBrand, accent, "on-"+navIcon[i]
		}
		b.SetAttribute("IMAGE", icon).SetAttribute("BGCOLOR", bg).SetAttribute("HLCOLOR", hl).SetAttribute("FGCOLOR", fg)
	}
	heading.SetAttribute("TITLE", navTitle[mode])
	has := listVisible()
	ui := has && (len(stack) > 1 || len(rows) > 0 || len(edits.Past) > 0 || len(edits.Future) > 0)
	visible(bottomLine, has)
	visible(bottomPanel, has)
	visible(toolsRow, ui)
	visible(capacityRow, ui)
	visible(addButton, ui && mode != copyMode)
	visible(folderButton, ui && mode != copyMode)
	visible(removeButton, ui && mode != copyMode)
	visible(undoButton, ui && mode != copyMode)
	enable(upButton, len(stack) > 1)
	enable(undoButton, len(edits.Past) > 0)
	image := mode == imagesMode || imagePath != ""
	visible(driveBox, !image)
	visible(imageBox, image && has)
	visible(formLabel, has)
	visible(primary, has)
	caption := "刻录目标"
	if mode == copyMode {
		caption = "来源光驱"
	}
	if image {
		caption = "镜像文件"
		imageName.SetAttribute("VALUE", filepath.Base(imagePath))
		if imagePath == "" {
			imageName.SetAttribute("VALUE", "未选择镜像")
		}
		imageName.SetAttribute("TIP", imagePath)
	}
	formLabel.SetAttribute("TITLE", caption)
	visible(formatBox, mode != copyMode && has)
	visible(copyBox, mode == copyMode)
	visible(settings, mode == dataMode && !image && (dev == "" || medium.Writable() == nil && vol.Writable()))
	enable(format, vol.End == 0)
	enable(label, has)
	text := fmt.Sprintf("%d 个文件    %s", count, size(total))
	if dirtyProject() {
		text += "    待写入 " + size(pending)
	}
	summary.SetAttribute("TITLE", text)
	used := vol.End * disc.B
	capacity := 2295104 * disc.B
	if dev != "" {
		if medium.Next > 0 {
			used = medium.Next * disc.B
		} else {
			used = medium.End * disc.B
		}
		capacity = used + medium.Free*disc.B
	}
	used += pending
	ratio := 0.0
	if capacity > 0 {
		ratio = float64(used) / float64(capacity)
	}
	c := muted
	if ratio > 1 {
		ratio = 1
		c = theme.danger
	}
	bar.SetAttribute("VALUE", fmt.Sprintf("%.4f", ratio))
	free := size(used) + " / " + size(capacity)
	if dev == "" {
		free = "DVD 参考容量  4.38 GiB"
	} else if medium.BackgroundFormatting() && medium.Writable() != nil {
		free = "后台格式化进行中"
		if medium.Background == mmc.BackgroundPaused {
			free = "后台格式化已暂停"
		}
	} else if medium.Unformatted {
		free = "尚未格式化"
	} else if medium.ReadOnly {
		free = "只读光盘"
	} else if medium.Free == 0 {
		if medium.State == 2 {
			free = "已关闭或空间已满"
		} else if medium.Valid {
			free = "空间已满"
		} else {
			free = "剩余容量未知"
		}
	}
	usage.SetAttribute("TITLE", free).SetAttribute("FGCOLOR", c)
	visible(bar, ui && mode == dataMode && (dev == "" || medium.Free > 0))
	visible(usage, ui && (dev != "" || mode == dataMode))
	note := ""
	issue := formatIssue()
	switch {
	case !has:
	case offlineSource != "":
		note = "原光盘已断开，列表保留了未保存的修改。请重新连接光驱并放入原盘。"
	case medium.CanResumeBackground():
		note = "DVD+RW 后台格式化已暂停。可在光驱工具中继续，保留已有文件。"
	case medium.BackgroundFormatting() && medium.Background == mmc.BackgroundRunning:
		note = "DVD+RW 正在后台格式化，尚不可写。请勿退盘或断电。"
		if medium.Writable() == nil && vol.Writable() && issue == nil {
			note = "DVD+RW 正在后台格式化，已可刻录。请勿退盘或断电。"
		} else if issue != nil {
			note = issue.Error()
		}
	case medium.BackgroundFormatting():
		note = "DVD+RW 后台格式化已暂停，当前光驱无法继续。"
	case medium.CheckBlank:
		note = "光驱报告已有记录。刻录前将检查全盘，发现非零或不可读扇区即停止。"
	case medium.Unformatted && medium.Profile == 0x2a:
		note = "双层 DVD+RW 请先使用光驱厂商工具完成格式化。"
	case medium.Unformatted:
		note = "盘片尚未格式化，可在光驱工具中初始化。"
	case vol.Recovered():
		note = "已从 UDF 副本读出目录，仅供恢复。请将需要的文件导出并核对内容。"
	case vol.Partial:
		note = "部分目录无法读取。请在光驱工具中合并挂载目录或浏览其他轨道。"
	case dev != "" && medium.Open:
		note = "末次会话未关闭。请先导出文件，再检查修复条件。"
	case vol.Mixed:
		note = "合并视图或末次格式不明确，仅可导出或转存。"
	case mode == dataMode && dev != "" && medium.Writable() != nil:
		note = "此盘无法追加，可以转存到新盘。"
	case issue != nil:
		note = issue.Error()
	case mode == dataMode && vol.HistoryTrack() > 0:
		note = fmt.Sprintf("混合盘沿用第 %d 条轨道的 %s。早期文件可在光驱工具中查看。", vol.HistoryTrack(), vol.FormatName())
	case mode == dataMode && dev != "" && !vol.Writable():
		note = "当前文件系统仅可读取，请转存到新盘。"
	case mode == dataMode && dev != "" && medium.NonStandardBD(projectRevision()):
		note = "当前蓝光 UDF 版本可能无法在其他设备上读取。推荐使用 UDF 2.50。"
	case mode == dataMode && dev != "" && medium.Random() && (vol.RandomWritable() || vol.End == 0 && selectedRevision() > 0):
		note = "UDF 数据盘会保留旧文件区，校验通过后再切换目录。"
		if medium.ForeignUDF() {
			note = "第三方 UDF。首次追加会核对空闲区并转换目录，请先备份重要文件。"
		}
	case mode == dataMode && used > capacity:
		note = "超出参考容量，请核对目标介质。"
	}
	hint.SetAttribute("TITLE", note)
	visible(hint, note != "")
	updatePrimary()
	iup.Refresh(win)
	redraw()
}
