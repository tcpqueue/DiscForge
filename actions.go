package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"os"
	"path/filepath"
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
		return iup.Button(name).SetAttribute("PADDING", "12x6").SetCallback("ACTION", iup.ActionFunc(func(H) int { result = name; return iup.CLOSE }))
	}
	box := iup.Vbox(iup.Label("当前设备  "+p), action("诊断当前盘片"), action("浏览其他轨道"), action("只读挂载 UDF"), action("卸载文件系统"), action("修复未关闭会话"), action("快速擦除可擦写盘"), action("取消")).SetAttributes("GAP=7,MARGIN=18x14,NORMALIZESIZE=HORIZONTAL")
	dlg = iup.Dialog(box)
	dlg.SetAttribute("TITLE", "光驱工具")
	defer dlg.Destroy()
	iup.Popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	switch result {
	case "", "取消":
		return
	case "浏览其他轨道":
		history()
		return
	case "只读挂载 UDF", "卸载文件系统":
		var txt string
		task(result, func() error { var e error; txt, e = mount(p, result == "卸载文件系统"); return e }, func() { message(txt) })
		return
	}
	var status mmc.Status
	task("检查 "+p, func() error {
		d, e := mmc.Open(p, false)
		if e != nil {
			return e
		}
		defer d.Close()
		status, e = d.Probe()
		return e
	}, func() {
		if result == "诊断当前盘片" {
			message(status.Report())
			return
		}
		erase := result == "快速擦除可擦写盘"
		warn := "关闭末次轨道和会话会永久改变盘片，请先保存数据。"
		if erase {
			warn = "将永久清除目录，所有数据均可能丢失。只支持 CD-RW 和顺序 DVD-RW。"
		}
		if changed {
			message("当前有未保存的修改，请先保存并新建项目。")
			return
		}
		if !confirm(p + "   " + status.String() + "\n" + warn + "\n是否继续" + result + "？") {
			return
		}
		replace(disc.New("ISO", "DATA"), nil, "", "新建项目", mmc.Status{})
		task(result, func() error {
			d, e := mmc.Open(p, true)
			if e != nil {
				return e
			}
			defer d.Close()
			return d.Maintenance(status, erase)
		}, func() { message("操作完成，请重新读取光盘。") })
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
	dlg := iup.Dialog(iup.Vbox(opts, goBtn).SetAttributes("GAP=10,MARGIN=16x16")).SetAttribute("TITLE", "只读历史目录")
	defer dlg.Destroy()
	iup.Popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	if !ok {
		return
	}
	i := opts.GetInt("VALUE") - 1
	if i < 0 {
		return
	}
	x := medium.Starts[i]
	var q *disc.Volume
	task("载入历史目录…", func() error {
		var e error
		q, e = disc.OpenISO(vol.R, x)
		if e != nil {
			end := medium.End
			if i+1 < len(medium.Starts) {
				d, ok := vol.R.(*mmc.Drive)
				if !ok {
					return fmt.Errorf("需要光驱")
				}
				end, e = d.RecordedEnd(i+1, x)
				if e != nil {
					return e
				}
			}
			q, e = disc.OpenUDF(vol.R, end)
		}
		return e
	}, func() {
		r := reader
		reader = nil
		replace(q, r, "", fmt.Sprintf("历史目录   轨道 %d  ·  请使用导出或转存", i+1), medium)
	})
}
func askName() string {
	input := iup.Text().SetAttributes("VISIBLECOLUMNS=35").SetAttribute("VALUE", time.Now().Format("2006-01-02"))
	value := ""
	ok := iup.Button("确定").SetCallback("ACTION", iup.ActionFunc(func(H) int { value = val(input); return iup.CLOSE }))
	dlg := iup.Dialog(iup.Vbox(input, ok).SetAttributes("GAP=8,MARGIN=12x12")).SetAttribute("TITLE", "新建目录")
	defer dlg.Destroy()
	iup.Popup(dlg, iup.CENTERPARENT, iup.CENTERPARENT)
	return value
}
func saveImage(p string) {
	if vol.Format != "UDF" {
		task("生成 ISO9660 镜像并校验…", func() error {
			if e := ensureSource(); e != nil {
				return e
			}
			return vol.Save(p)
		}, func() { notify("已保存 " + p) })
		return
	}
	option := iup.Alarm(title, "只读镜像可用于 Windows 虚拟光驱。VAT 镜像用于测试多次追加，Windows 虚拟光驱可能无法挂载。", "只读镜像", "VAT 镜像", "取消")
	if option != 1 && option != 2 {
		return
	}
	task("正在生成 UDF 镜像并校验…", func() error {
		if option == 1 {
			if e := ensureSource(); e != nil {
				return e
			}
			return vol.MasterUDF(p)
		}
		if e := ensureSource(); e != nil {
			return e
		}
		return vol.Save(p)
	}, func() { notify("已保存 " + p) })
}
func smokeCheck() error {
	dir, e := os.MkdirTemp("", "discforge-ui-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	p := filepath.Join(dir, "中文文件.txt")
	if e = os.WriteFile(p, []byte("hello"), 0600); e != nil {
		return e
	}
	if _, e = vol.Root.Add(p); e != nil {
		return e
	}
	refresh()
	if files.GetInt("COUNT") != 1 {
		return fmt.Errorf("文件列表测试失败")
	}
	for i, kind := range []string{"ISO", "UDF"} {
		format.SetAttribute("VALUE", i+1)
		syncInput()
		if vol.Format != kind {
			return fmt.Errorf("选择格式错误")
		}
		path := filepath.Join(dir, kind+".iso")
		if e = vol.Save(path); e != nil {
			return e
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		st, _ := f.Stat()
		q, e := disc.Open(f, 0, int(st.Size()/disc.B))
		f.Close()
		if e != nil {
			return e
		}
		if len(q.Root.Kids) != 1 || !strings.Contains(q.Root.Kids[0].Name, "中文") {
			return fmt.Errorf("目录异常")
		}
	}
	return nil
}

// Poll only an explicitly selected device. A unit attention can mean the
// medium changed. Never silently replace a project with pending changes.
var nextPoll time.Time
var polling bool

func poll() {
	if busy || polling || dev == "" || time.Now().Before(nextPoll) {
		return
	}
	p := dev
	key := medium.Key
	polling = true
	nextPoll = time.Now().Add(5 * time.Second)
	go func() {
		d, e := mmc.Open(p, false)
		if e == nil {
			e = d.Ready()
			d.Close()
		}
		jobs <- func() {
			polling = false
			if busy || dev != p || key != medium.Key {
				return
			}
			if e != nil {
				notify("光驱状态变化，请重新读取盘片。")
				nextPoll = time.Now().Add(30 * time.Second)
			}
		}
	}()
}
