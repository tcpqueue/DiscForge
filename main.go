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
	vol                                                                                                      = disc.New("ISO", "DATA")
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
					notify("操作未完成")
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
func pick() string { return drive.GetAttribute("VALUESTRING") }
func drives() {
	drive.SetAttribute("REMOVEITEM", "ALL")
	for i, p := range mmc.Drives() {
		drive.SetAttribute(strconv.Itoa(i+1), p)
	}
	drive.SetAttribute("VALUE", "1")
}
func replace(q *disc.Volume, r io.Closer, path, name string, s mmc.Status) {
	if reader != nil {
		reader.Close()
	}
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
func selected() *disc.Node {
	i := files.GetInt("VALUE")
	if i < 1 || i > len(at().Kids) {
		return nil
	}
	return at().Kids[i-1]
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
	files.SetAttribute("REMOVEITEM", "ALL")
	for i, n := range at().Kids {
		tag := size(n.Size)
		if n.Dir {
			tag = "文件夹"
		}
		if n.Source != "" {
			tag = "待写入   " + tag
		}
		files.SetAttribute(strconv.Itoa(i+1), "  "+n.Name+"      ·      "+tag)
	}
	count, total, pending := 0, 0, 0
	vol.Root.Walk(func(n *disc.Node) {
		if !n.Dir {
			count++
			total += n.Size
			if n.Source != "" {
				pending += n.Size
			}
		}
	})
	text := fmt.Sprintf("共 %d 个文件    %s     ｜     新增 %s", count, size(total), size(pending))
	cap := 2295104 * disc.B
	if dev != "" {
		cap = medium.Free * disc.B
		text += "     ｜     可用 " + size(cap)
	}
	if changed {
		text += "     •   有未写入的修改"
	}
	summary.SetAttribute("TITLE", text)
	if cap > 0 {
		bar.SetAttribute("VALUE", fmt.Sprintf("%.4f", float64(pending)/float64(cap)))
	} else {
		bar.SetAttribute("VALUE", "0")
	}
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
	}, func() { replace(q, f, "", "镜像   "+p, mmc.Status{}) })
}
func readViews(d *mmc.Drive, s mmc.Status) (*disc.Volume, error) {
	iso, udf, e := disc.ScanSessions(d, s.Starts)
	if e != nil {
		return nil, e
	}
	q, e := disc.Open(d, s.Start, s.End)
	if !iso || !udf {
		return q, e
	}
	if e != nil {
		return nil, e
	}
	post("检测到混合盘，仅支持导出和转存")
	for i := len(s.Starts) - 1; i >= 0; i-- {
		var x *disc.Volume
		if q.Format == "UDF" {
			x, e = disc.OpenISO(d, s.Starts[i])
		} else {
			end, err := d.RecordedEnd(i+1, s.Starts[i])
			if err != nil {
				continue
			}
			x, e = disc.OpenUDF(d, end)
		}
		if e == nil {
			q.MergeOther(x)
			return q, nil
		}
	}
	post("另一个文件系统未能载入，请核对轨道")
	return q, nil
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
			q = disc.New("ISO", "DATA")
		} else {
			q, e = readViews(d, m)
			if e != nil {
				d.Close()
				return fmt.Errorf("%s\n%v", m.Report(), e)
			}
		}
		return nil
	}, func() { replace(q, d, p, p+"   "+m.String(), m); notify(m.Report()) })
}
func add(p string) {
	if p == "" || busy {
		return
	}
	d := at()
	var n *disc.Node
	task("正在统计待写入内容…", func() error { var e error; n, e = d.Add(p); return e }, func() {
		changed = true
		if n.Name != filepath.Base(p) {
			notify("已调整光盘名称：" + n.Name)
		}
	})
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
	var list []*disc.Node
	if all {
		list = vol.Root.Kids
	} else if n := selected(); n != nil {
		list = []*disc.Node{n}
	}
	if len(list) == 0 {
		return
	}
	dst := pathDialog("DIR", "选择导出位置，将新建子目录")
	if dst == "" {
		return
	}
	var dir string
	q := disc.New("ISO", "DATA")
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
			replace(q, nil, "", "转存副本   "+dir, mmc.Status{})
			changed = true
			message("已转存至 " + dir + "。请换空白 DVD+R，选择目标光驱后直接点“写入光盘”。")
		}
		notify("已导出至 " + dir)
	})
}
func recoverNames() {
	if dev == "" || len(medium.Starts) < 2 {
		message("需要有历史轨道的光盘")
		return
	}
	count := 0
	task("按文件扇区和长度匹配历史名称…", func() error {
		var old []*disc.Volume
		for _, l := range medium.Starts[:len(medium.Starts)-1] {
			if q, e := disc.OpenISO(vol.R, l); e == nil {
				old = append(old, q)
			}
		}
		count = vol.Recover(old)
		return nil
	}, func() {
		if count > 0 {
			changed = true
		}
		message(fmt.Sprintf("恢复了 %d 个名称。写入前可以继续检查。", count))
	})
}
func burn() {
	syncInput()
	p := pick()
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
	rate := []int{0, 0, 2, 4, 8, 16}[speed.GetInt("VALUE")]
	msg := fmt.Sprintf("目标 %s     格式 %s     卷标 %s\n\n实验性 DVD+R 写入尚未经实盘验证。只用测试盘，先备份。写入不可撤销，隐藏不释放空间。写入后自动回读。", p, vol.Format, vol.Label)
	if final {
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
		if e = d.Burn(s, f, final, rate, post); e != nil {
			return e
		}
		if after {
			if e = d.Eject(); e != nil {
				post("回读通过，自动弹出失败")
			}
		}
		return nil
	}, func() {
		replace(disc.New("ISO", "DATA"), nil, "", "新建项目", mmc.Status{})
		message("写入完成，逐扇区回读校验通过。")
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
	message(t)
}
func buildUI() {
	drive = combo().SetAttribute("VISIBLECOLUMNS", "11")
	drives()
	format = combo("ISO9660 + Joliet", "UDF 2.01 VAT").SetAttribute("VISIBLECOLUMNS", "12")
	label = iup.Text().SetAttributes("VISIBLECOLUMNS=10,VALUE=DATA")
	speed = combo("自动速度", "2x", "4x", "8x", "16x")
	seal = iup.Toggle("封盘")
	eject = iup.Toggle("完成后弹出").SetAttribute("VALUE", "ON")
	files = iup.List().SetAttributes("EXPAND=YES,VISIBLELINES=4,SHOWDROPDOWN=NO,SPACING=5,CANFOCUS=YES")
	files.SetCallback("DBLCLICK_CB", iup.DblclickFunc(func(_ H, i int, _ string) int {
		if !busy && i > 0 && i <= len(at().Kids) {
			n := at().Kids[i-1]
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
	details = iup.Text().SetAttributes("READONLY=YES,MULTILINE=YES,VISIBLELINES=2,EXPAND=HORIZONTAL,SCROLLBAR=VERTICAL")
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
	actions := row(btn("新建项目", func() {
		if resetOK() {
			replace(disc.New("ISO", "DATA"), nil, "", "新建项目", mmc.Status{})
		}
	}), btn("打开镜像…", func() {
		if resetOK() {
			openImage(pathDialog("OPEN", "打开 ISO 或 UDF 镜像"))
		}
	}), btn("项目信息", diagnose), btn("光驱工具…", manage), btn("恢复长文件名", recoverNames), iup.Fill(), btn("导出全部", func() { export(true, false) }), btn("转存到新盘", func() { export(true, true) }))
	toolbar := row(btn("上一级", func() {
		if len(stack) > 1 {
			stack = stack[:len(stack)-1]
			refresh()
		}
	}), crumb, btn("添加文件…", func() { add(pathDialog("OPEN", "添加文件")) }), btn("添加目录…", func() { add(pathDialog("DIR", "添加文件夹")) }), btn("新建目录", func() {
		a := askName()
		if a != "" {
			if e := at().Folder(a); e != nil {
				message(e.Error())
			} else {
				changed = true
				refresh()
			}
		}
	}), btn("导出选中", func() { export(false, false) }), btn("移除 / 隐藏", func() {
		if n := selected(); n != nil && confirm("从项目移除 "+n.Name+"？\n原盘上的项目将在写入后隐藏。") {
			at().Remove(n.Name)
			changed = true
			refresh()
		}
	}))
	bottom := row(iup.Label("卷标"), label, format, speed.SetAttribute("VISIBLECOLUMNS", "6"), seal, eject, iup.Fill(), btn("保存镜像…", save), btn("写入光盘…", burn).SetAttribute("FONTSTYLE", "Bold"))
	body = iup.Vbox(header, actions, source, iup.Label("").SetAttribute("SEPARATOR", "HORIZONTAL"), toolbar, files, summary, bar, bottom).SetAttributes("MARGIN=0x0,GAP=9")
	win = iup.Dialog(iup.Vbox(body, footer, details).SetAttributes("MARGIN=15x12,GAP=8")).SetAttribute("TITLE", title).SetAttributes("RASTERSIZE=1030x685,MINSIZE=930x570,RESIZE=YES")
	iup.SetHandle("main", win)
	win.SetCallback("CLOSE_CB", iup.CloseFunc(func(H) int {
		if busy || !resetOK() {
			return iup.IGNORE
		}
		return iup.CLOSE
	}))
	var drops []string
	win.SetCallback("DROPFILES_CB", iup.DropFilesFunc(func(_ H, p string, left, x, y int) int {
		if busy {
			return iup.IGNORE
		}
		drops = append(drops, p)
		if left == 0 {
			paths := drops
			drops = nil
			d := at()
			changed = true
			task("正在添加…", func() error {
				for _, path := range paths {
					if _, e := d.Add(path); e != nil {
						return e
					}
				}
				return nil
			}, func() {})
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
	iup.SetGlobal("UTF8MODE", "YES")
	iup.SetGlobal("UTF8MODE_FILE", "YES")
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
				footer.SetAttribute("TITLE", "超过 90 秒没有进度，请检查光驱，写入期间请勿拔线。")
			}
		}
		return iup.DEFAULT
	}))
	timer.SetAttribute("RUN", "YES")
	if len(os.Args) > 1 {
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
