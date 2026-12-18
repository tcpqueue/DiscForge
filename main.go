// DiscForge uses IUP native controls. Both platforms use the same widget tree.
package main

import (
	"discforge/disc"
	"discforge/mmc"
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

const title = "光盘工坊  ·  DiscForge"

var (
	win, body, drive, format, label, files, crumb, summary, source, footer, details, speed, seal, eject, bar H
	vol                                                                                                      = blank()
	stack                                                                                                    = []*disc.Node{vol.Root}
	medium                                                                                                   mmc.Status
	dev                                                                                                      string
	reader                                                                                                   io.Closer
	changed, busy                                                                                            bool
	jobs                                                                                                     = make(chan func(), 100)
	last                                                                                                     time.Time
)

func at() *disc.Node        { return stack[len(stack)-1] }
func message(s string)      { iup.Message(title, s) }
func confirm(s string) bool { return iup.Alarm(title, s, "继续", "取消", "") == 1 }
func notify(s string) {
	if logFile != nil {
		fmt.Fprintln(logFile, time.Now().Format(time.RFC3339), s)
	}
	footer.SetAttribute("FGCOLOR", "40 72 92")
	if strings.Contains(s, "\n") {
		details.SetAttribute("APPEND", s)
		s = strings.Split(s, "\n")[0]
	}
	footer.SetAttribute("TITLE", s)
	details.SetAttribute("APPEND", time.Now().Format("15:04:05")+"   "+s)
	last = time.Now()
}
func post(s string) { jobs <- func() { notify(s) } }
func task(status string, fn func() error, done func()) {
	if busy {
		return
	}
	busy = true
	body.SetAttribute("ACTIVE", "NO")
	notify(status)
	go func() {
		var e error
		defer func() {
			if x := recover(); x != nil {
				e = fmt.Errorf("%v", x)
			}
			jobs <- func() {
				busy = false
				body.SetAttribute("ACTIVE", "YES")
				if e != nil {
					notify("操作未完成\n" + e.Error())
					message(e.Error())
				} else {
					notify("操作完成")
					done()
				}
				refresh()
			}
		}()
		e = fn()
	}()
}
func btn(name string, action func()) H {
	return iup.Button(name).SetAttributes("PADDING=10x5").SetCallback("ACTION", iup.ActionFunc(func(H) int {
		if !busy {
			action()
		}
		return iup.DEFAULT
	}))
}
func row(h ...H) H { return iup.Hbox(h...).SetAttributes("MARGIN=0x0,GAP=7,ALIGNMENT=ACENTER") }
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
	iup.Popup(f, iup.CENTERPARENT, iup.CENTERPARENT)
	if f.GetInt("STATUS") < 0 {
		return ""
	}
	return val(f)
}

const imageChoice = "生成 / 追加镜像…"

func pick() string {
	s := drive.GetAttribute("VALUESTRING")
	if s == imageChoice {
		return ""
	}
	return s
}
func drives() { setDrives(mmc.Drives()); previousFailed = ""; nextPoll = time.Time{} }

var known []string

func setDrives(a []string) {
	old := pick()
	keepImage := imagePath != "" && drive.GetAttribute("VALUESTRING") == imageChoice
	known = a
	sel := 1
	drive.SetAttribute("REMOVEITEM", "ALL")
	for i, p := range a {
		drive.SetAttribute(strconv.Itoa(i+1), p)
		if p == old {
			sel = i + 1
		}
	}
	drive.SetAttribute(strconv.Itoa(len(a)+1), imageChoice)
	if keepImage {
		sel = len(a) + 1
	}
	drive.SetAttribute("VALUE", sel)
}
func replace(q *disc.Volume, r io.Closer, path, name string, s mmc.Status) {
	if reader != nil {
		reader.Close()
	}
	historyEdits = nil
	imagePath = ""
	vol = q
	reader = r
	dev = path
	medium = s
	stack = []*disc.Node{q.Root}
	seal.SetAttribute("VALUE", "OFF")
	source.SetAttribute("TITLE", name)
	label.SetAttribute("VALUE", q.Label)
	if q.Format == "UDF" {
		format.SetAttribute("VALUE", "2")
		if q.Writable() {
			format.SetAttribute("2", "UDF 2.01 VAT")
		} else {
			format.SetAttribute("2", "UDF 只读")
		}
		format.SetAttribute("VALUE", "2")
	} else {
		format.SetAttribute("2", "UDF 2.01 VAT")
		format.SetAttribute("VALUE", "1")
	}
	changed = false
	refresh()
}
func resetOK() bool {
	return !changed || confirm("当前有未保存的修改。要放弃这些修改吗？")
}

func size(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1<<20 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
}
func refresh() {
	path := "光盘根目录"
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
	text := fmt.Sprintf("共 %d 个文件    %s     ｜     新增 %s", count, size(total), size(pending))
	used := vol.End * disc.B
	capacity := 2295104 * disc.B
	if dev != "" {
		used = medium.Next * disc.B
		if used == 0 {
			used = medium.End * disc.B
		}
		capacity = used + medium.Free*disc.B
	}
	if dev == "" {
		text += "    ｜    参考 DVD 容量 "
	} else {
		text += "    ｜    容量 "
	}
	text += size(used) + " + " + size(pending) + " / " + size(capacity)
	color := "35 92 128"
	fraction := float64(0)
	if capacity > 0 {
		fraction = float64(used+pending) / float64(capacity)
	}
	if used+pending > capacity {
		color = "186 40 32"
		fraction = 1
		text += "   超出容量"
	}
	if changed {
		text += "   • 未写入"
	}
	summary.SetAttribute("TITLE", text).SetAttribute("FGCOLOR", color)
	bar.SetAttribute("VALUE", fmt.Sprintf("%.4f", fraction))
	undoButton.SetAttribute("ACTIVE", map[bool]string{true: "YES", false: "NO"}[len(historyEdits) > 0])
	note := ""
	if medium.Unformatted {
		note = "盘片尚未格式化。可在光驱工具中初始化可擦写盘。"
	} else if vol.Partial {
		note = "仅部分目录可读，请在光驱工具中合并挂载目录，或浏览其他轨道。"
	} else if dev != "" && medium.Open {
		note = "末次会话未关闭，请先导出备份。可在光驱工具中检查修复条件。"
	} else if !vol.Writable() || vol.Mixed {
		note = "此目录仅供读取，请导出全部或转存到新盘。"
	} else if dev != "" && medium.Writable() != nil {
		note = "此盘当前不能追加，可导出或转存。"
	} else if vol.Format == "UDF" && vol.End > 0 {
		note = "UDF 虚拟分区，追加前请备份并确认盘片已正常关闭。"
	}
	hint.SetAttribute("TITLE", note)
	hint.SetAttribute("VISIBLE", map[bool]string{true: "YES", false: "NO"}[note != ""])
	hint.SetAttribute("FLOATING", map[bool]string{true: "NO", false: "YES"}[note != ""])
	iup.Refresh(win)
	if vol.End > 0 {
		format.SetAttribute("ACTIVE", "NO")
	} else {
		format.SetAttribute("ACTIVE", "YES")
	}
}
func openImage(p string) {
	if p == "" {
		return
	}
	var q *disc.Volume
	var f *os.File
	task("读取镜像目录…", func() error {
		var e error
		f, e = os.Open(p)
		if e != nil {
			return e
		}
		st, e := f.Stat()
		if e == nil {
			q, e = disc.Open(f, 0, int(st.Size()/disc.B))
		}
		if e != nil {
			f.Close()
		}
		return e
	}, func() {
		replace(q, f, "", "镜像   "+p, mmc.Status{})
		imagePath = p
		watching = false
		drive.SetAttribute("VALUE", len(known)+1)
	})
}
func readViews(d *mmc.Drive, s mmc.Status) (*disc.Volume, error) {
	return disc.ReadSessions(d, s.Starts, s.End, func(i, x int) (int, error) { return d.RecordedEnd(i+1, x) })
}
func ensureSource() error {
	if d, ok := vol.R.(*mmc.Drive); ok {
		s, e := d.Probe()
		if e != nil {
			return e
		}
		if s.Key != medium.Key {
			return fmt.Errorf("盘片已经更换。请重新读取光盘。")
		}
	}
	return nil
}
func readDrive() {
	p := pick()
	if p == "" {
		message("没有检测到光驱。请连接设备后刷新。")
		return
	}
	if !resetOK() {
		return
	}
	var q *disc.Volume
	var d *mmc.Drive
	var m mmc.Status
	watching = true
	task("读取介质和轨道…", func() error {
		var e error
		d, e = mmc.Open(p, false)
		if e != nil {
			return e
		}
		m, e = d.Probe()
		if e != nil {
			d.Close()
			return e
		}
		post(m.String())
		if m.State == 0 {
			q = blank()
		} else {
			q, e = readViews(d, m)
			if e != nil {
				d.Close()
				return fmt.Errorf("%s\n%v\n请使用光驱工具检查诊断结果、读取挂载目录或修复未关闭会话。", m.Report(), e)
			}
		}
		return nil
	}, func() { replace(q, d, p, p+"   "+m.String(), m); notify(m.Report()) })
}

func syncInput() {
	vol.Label = strings.TrimSpace(val(label))
	if vol.End == 0 {
		vol.Format = "ISO"
		if format.GetInt("VALUE") == 2 {
			vol.Format = "UDF"
		}
	}
}
func save() {
	syncInput()
	if !checkChanges() {
		return
	}
	if imagePath != "" && changed && vol.Format == "ISO" {
		switch iup.Alarm(title, "追加到当前镜像前，将在同目录保留一份原镜像备份。", "追加到原镜像", "另存为", "取消") {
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
	saveImage(p)
}
func export(all, transfer bool) {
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
	q := blank()
	task("正在导出到新目录…", func() error {
		var e error
		if e := ensureSource(); e != nil {
			return e
		}
		dir, e = os.MkdirTemp(dst, "光盘导出-")
		if e != nil {
			return e
		}
		for _, n := range list {
			if e = n.Export(vol.R, dir); e != nil {
				return fmt.Errorf("已导出部分内容至 %s\n%v", dir, e)
			}
			if transfer {
				if _, e = q.Root.Add(filepath.Join(dir, n.Name)); e != nil {
					return e
				}
			}
		}
		return nil
	}, func() {
		if transfer {
			if dev != "" {
				if d, ok := reader.(*mmc.Drive); ok {
					if e := d.Eject(); e != nil {
						notify(e.Error())
					}
				}
			}
			watching = false
			replace(q, nil, "", "转存副本   "+dir, mmc.Status{})
			changed = true
			message("已转存至 " + dir + "。请换空白 DVD+R，选择目标光驱后直接点“写入光盘”。")
		}
		notify("已导出至 " + dir)
		if !transfer {
			openFolder(dir)
		}
	})
}
func recoverNames() {
	if dev == "" || len(medium.Starts) < 2 {
		message("需要有历史轨道的光盘")
		return
	}
	before := snapshotNow()
	var preview []string
	count := 0
	task("按文件扇区和长度匹配历史名称…", func() error {
		var old []*disc.Volume
		for _, l := range medium.Starts[:len(medium.Starts)-1] {
			if q, e := disc.OpenISO(vol.R, l); e == nil {
				old = append(old, q)
			}
		}
		if e := ensureSource(); e != nil {
			return e
		}
		names := map[*disc.Node]string{}
		vol.Root.Walk(func(n *disc.Node) { names[n] = n.Name })
		count = vol.Recover(old)
		vol.Root.Walk(func(n *disc.Node) {
			if n.Name != names[n] {
				preview = append(preview, names[n]+" → "+n.Name)
			}
		})
		return nil
	}, func() {
		if count > 0 {
			remember(before)
			if !review("历史名称恢复预览", strings.Join(preview, "\n"), true) {
				undoEdit()
				return
			}
		}
		message(fmt.Sprintf("恢复了 %d 个名称。写入前可以继续检查。", count))
	})
}
func burn() {
	syncInput()
	if !checkChanges() {
		return
	}
	if vol.Mixed {
		message("混合格式盘请转存到新盘。")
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
	if dev != p && dev != "" || dev == "" && vol.End > 0 {
		message("请先转存为新项目，或选择原光驱。")
		return
	}
	if len(vol.Root.Kids) == 0 && !changed {
		message("请添加文件")
		return
	}
	final := val(seal) == "ON"
	after := val(eject) == "ON"
	rate := []int{0, 0, -1, -2, 2, 4, 8, 16}[speed.GetInt("VALUE")]
	check := val(verify) == "ON"
	verifyText := "关闭"
	if check {
		verifyText = "开启"
	}
	msg := fmt.Sprintf("目标 %s     格式 %s     卷标 %s\n\n%s\n速度 %s     回读校验 %s\n\n实验性写入尚未经实盘验证，请只用已备份的测试盘。写入不可撤销，隐藏不释放空间。", p, vol.Format, vol.Label, summary.GetAttribute("TITLE"), speed.GetAttribute("VALUESTRING"), verifyText)
	if medium.Random() {
		if final {
			message("可擦写盘请取消封盘。")
			return
		}
		msg += "\n可随机写入的盘片会强制回读校验，再更新原目录。"
	} else if final {
		msg += "\n\n已选择封盘，之后不能再追加。"
	} else {
		msg += "\n\n仅关闭本次会话，保留追加能力。"
	}
	if !confirm(msg) {
		return
	}
	task("检查目标盘…", func() error {
		var s mmc.Status
		if dev != "" {
			s = medium
		} else {
			d, e := mmc.Open(p, false)
			if e != nil {
				return e
			}
			s, e = d.Probe()
			d.Close()
			if e != nil {
				return e
			}
			if s.State != 0 {
				if e := ensureSource(); e != nil {
					return e
				}
				return fmt.Errorf("新项目只能写入空白盘，请先读取光盘再追加")
			}
		}
		if e := s.Writable(); e != nil {
			return e
		}
		if vol.Format == "UDF" && s.Profile != 0x1b {
			return fmt.Errorf("UDF 实盘写入目前限单层 DVD+R，其他介质请选 ISO9660")
		}
		if !vol.Writable() {
			return fmt.Errorf("该 UDF 盘受保护或分区不支持追加，请转存")
		}
		if s.State != 0 {
			if e := ensureSource(); e != nil {
				return e
			}
			iso, udf, err := disc.ScanSessions(vol.R, s.Starts)
			if err != nil {
				return err
			}
			if iso && udf {
				return fmt.Errorf("混合盘必须转存，已阻止写入")
			}
			if e := vol.CheckAppend(); e != nil {
				return e
			}
		}
		f, e := os.CreateTemp("", "discforge-*")
		if e != nil {
			return e
		}
		defer os.Remove(f.Name())
		defer f.Close()
		post("生成独立的追加会话并校验…")
		if e = vol.Prepare(f, s.Next, s.Next+s.Free); e != nil {
			return e
		}
		if dev != "" {
			reader.Close()
			defer func() {
				if r, err := mmc.Open(p, false); err == nil {
					reader = r
					vol.R = r
				}
			}()
		}
		d, e := mmc.Open(p, true)
		if e != nil {
			return fmt.Errorf("无法独占光驱，请先卸载挂载目录并重新读取：%w", e)
		}
		defer d.Close()
		if e = d.BurnVerified(s, f, final, rate, check, post); e != nil {
			return e
		}
		if after {
			if e = d.Eject(); e != nil {
				post("写入完成，自动弹出失败")
				after = false
			}
		}
		return nil
	}, func() {
		replace(blank(), nil, "", "新建项目", mmc.Status{})
		watching = true
		previousFailed = ""
		text := "写入完成。"
		if check {
			text += "逐扇区回读校验通过。"
		}
		if !after {
			text += "\n系统文件管理器可能仍显示旧目录，请弹出后重新放入。"
			jobs <- readDrive
		}
		message(text)
	})
}
func diagnose() {
	t := source.GetAttribute("TITLE") + "\n" + vol.Format + "   " + vol.Label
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
func buildUI() {
	drive = combo().SetAttribute("VISIBLECOLUMNS", "11")
	drives()
	format = combo("ISO9660 + Joliet", "UDF 2.01 VAT").SetAttribute("VISIBLECOLUMNS", "12")
	label = iup.Text().SetAttributes("VISIBLECOLUMNS=13").SetAttribute("VALUE", today())
	speed = combo("自动速度", "最低速", "最高速", "2x", "4x", "8x", "16x")
	seal = iup.Toggle("封盘")
	eject = iup.Toggle("完成后弹出").SetAttribute("VALUE", "ON")
	files = iup.List().SetAttributes("MULTIPLE=YES,EXPAND=YES,VISIBLELINES=4,SHOWDROPDOWN=NO,SPACING=5,CANFOCUS=YES")
	files.SetCallback("DBLCLICK_CB", iup.DblclickFunc(func(_ H, i int, _ string) int {
		if !busy && i > 0 && i <= len(rows) {
			n := rows[i-1]
			if n.Dir {
				stack = append(stack, n)
				refresh()
			} else {
				message(n.Name + "\n" + size(n.Size) + "\n" + n.Source)
			}
		}
		return iup.DEFAULT
	}))
	crumb = iup.Label("").SetAttribute("EXPAND", "HORIZONTAL")
	summary = iup.Label("").SetAttribute("EXPAND", "HORIZONTAL")
	source = iup.Label("新建项目").SetAttributes("EXPAND=HORIZONTAL,FGCOLOR=\"30 86 132\",ELLIPSIS=YES")
	footer = iup.Label("就绪").SetAttributes("EXPAND=HORIZONTAL,ELLIPSIS=YES")
	details = iup.Text().SetAttributes("READONLY=YES,MULTILINE=YES,VISIBLELINES=4,FLOATING=YES,VISIBLE=NO,EXPAND=HORIZONTAL,SCROLLBAR=VERTICAL")
	bar = iup.ProgressBar().SetAttributes("EXPAND=HORIZONTAL,RASTERSIZE=x7")
	header := row(iup.Label("光盘工坊").SetAttribute("FONTSTYLE", "Bold").SetAttribute("FONTSIZE", "17"), iup.Fill(), drive, btn("刷新", drives), btn("读取光盘", readDrive), btn("弹出", func() {
		p := pick()
		d, e := mmc.Open(p, false)
		if e == nil {
			defer d.Close()
			e = d.Eject()
		}
		if e != nil {
			message(e.Error())
		}
	}))
	actions := row(btn("新建项目", newProject), btn("打开镜像…", chooseImage), btn("项目信息", diagnose), btn("光驱工具…", manage), btn("恢复长文件名", recoverNames), iup.Fill(), btn("导出全部", func() { export(true, false) }), btn("转存到新盘", func() { export(true, true) }))
	undoButton = btn("撤销", undoEdit)
	toolbar := row(btn("上一级", up), crumb, btn("添加文件…", pickFiles), btn("添加目录…", func() { addPaths(dest(), []string{pathDialog("DIR", "添加文件夹")}) }), btn("新建目录", folder), btn("不刻录所选", func() { editSelection(false) }), btn("隐藏", func() { editSelection(true) }), undoButton)
	target = iup.Label("").SetAttributes("EXPAND=HORIZONTAL,ELLIPSIS=YES")
	hint = iup.Label("").SetAttributes("EXPAND=HORIZONTAL,FGCOLOR=\"172 80 8\",ELLIPSIS=YES")
	columns := row(btn("名称 ↕", sortBy(0)), btn("大小 ↕", sortBy(1)), btn("修改时间 ↕", sortBy(2)), btn("说明 ↕", sortBy(3)), iup.Fill(), btn("全选", func() { files.SetAttribute("VALUE", strings.Repeat("+", len(rows))); showTarget() }), btn("导出选中", func() { export(false, false) }))
	verify = iup.Toggle("回读校验").SetAttribute("VALUE", "ON")
	more = iup.Toggle("详细日志")
	more.SetCallback("VALUECHANGED_CB", iup.ValueChangedFunc(func(H) int {
		on := val(more) == "ON"
		if on {
			details.SetAttributes("FLOATING=NO,VISIBLE=YES")
		} else {
			details.SetAttributes("FLOATING=YES,VISIBLE=NO")
		}
		iup.Refresh(win)
		return iup.DEFAULT
	}))
	bottom := row(iup.Label("卷标"), label, format, speed.SetAttribute("VISIBLECOLUMNS", "7"), seal, verify, eject, iup.Fill(), btn("保存镜像…", save), btn("写入光盘…", burn).SetAttribute("FONTSTYLE", "Bold"))
	body = iup.Vbox(header, actions, source, hint, iup.Label("").SetAttribute("SEPARATOR", "HORIZONTAL"), toolbar, columns, files, target, summary, bar, bottom).SetAttributes("MARGIN=0x0,GAP=7")

	win = iup.Dialog(iup.Vbox(body, row(footer, more), details).SetAttributes("MARGIN=15x12,GAP=8")).SetAttribute("TITLE", title).SetAttributes("RASTERSIZE=1110x700,MINSIZE=1000x610,RESIZE=YES")
	iup.SetHandle("main", win)
	win.SetCallback("CLOSE_CB", iup.CloseFunc(func(H) int {
		if busy {
			message("任务执行中，请等待完成再关闭窗口。")
			return iup.IGNORE
		}
		if !resetOK() {
			return iup.IGNORE
		}
		return iup.CLOSE
	}))
	wireList()
	drive.SetCallback("VALUECHANGED_CB", iup.ValueChangedFunc(func(H) int {
		if !busy {
			if drive.GetAttribute("VALUESTRING") == imageChoice {
				watching = false
				if changed {
					save()
				} else {
					chooseImage()
				}
			} else if !changed && pick() != "" {
				readDrive()
			}
		}
		return iup.DEFAULT
	}))

	refresh()
}
func main() {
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
	initLog()
	if logFile != nil {
		defer logFile.Close()
	}
	watching = len(os.Args) == 1
	buildUI()
	iup.ShowXY(win, iup.CENTER, iup.CENTER)
	iup.BindFileDrag(files, dragFile)
	defer func() {
		for _, p := range staged {
			os.RemoveAll(p)
		}
	}()
	timer := iup.Timer()
	defer timer.Destroy()
	timer.SetAttribute("TIME", "120")
	timer.SetCallback("ACTION_CB", iup.TimerActionFunc(func(H) int {
		select {
		case fn := <-jobs:
			fn()
		default:
			poll()
			if busy && time.Since(last) > 90*time.Second {
				footer.SetAttribute("FGCOLOR", "190 45 30").SetAttribute("TITLE", "超过 90 秒没有进度，请检查光驱，写入期间请勿拔线。")
			}
		}
		return iup.DEFAULT
	}))
	timer.SetAttribute("RUN", "YES")
	if len(os.Args) > 1 {
		if len(os.Args) == 4 && os.Args[1] == "--acceptance" {
			if e := acceptance(os.Args[2], os.Args[3]); e != nil {
				log.Fatal(e)
			}
			fmt.Println("DF-ACCEPT OK")
			return
		}
		if os.Args[1] == "--smoke" {
			for i := 0; i < 10; i++ {
				iup.LoopStep()
			}
			if e := smokeCheck(); e != nil {
				log.Fatal(e)
			}
			fmt.Println("UI OK")
			return
		}
		openImage(os.Args[1])
	}
	iup.MainLoop()
	if reader != nil {
		reader.Close()
	}
}
