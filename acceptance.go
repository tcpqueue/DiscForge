//go:build acceptance

package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Hold the worker at each stage until the real UI timer has processed it.
// A blocked event loop or a disabled file list fails the offline smoke test.
func checkActivity() error {
	release := make(chan struct{})
	defer close(release)
	complete := false
	task("读取测试", func() error {
		reportWriteProgress("写入测试", 0, 10000*2048, 1385000)
		for i := 1; i < 10000; i++ {
			if i == 9999 {
				time.Sleep(400 * time.Millisecond)
			}
			reportWriteProgress("写入测试", int64(i)*2048, 10000*2048, 1385000)
		}
		<-release
		reportProgress("校验测试", 1, 2)
		<-release
		return nil
	}, func() { complete = true })
	deadline := time.Now().Add(12 * time.Second)
	step := 0
	for !complete && time.Now().Before(deadline) {
		iup.LoopStep()
		if !busy {
			continue
		}
		if step == 0 && current.stage == "写入测试" && current.done == 9999*2048 || step == 1 && current.stage == "校验测试" && current.done == 1 {
			if step == 0 {
				speed, _ := current.rate.Estimate(time.Now(), current.done, current.total)
				if speed <= 0 || current.oneX != 1385000 {
					return fmt.Errorf("写入速度未更新")
				}
			} else if current.oneX != 0 {
				return fmt.Errorf("校验阶段残留写入倍速")
			}
			if (win.GetInt("VISIBLE") != 0 && activity.GetInt("VISIBLE") == 0) || files.GetInt("ACTIVE") == 0 || label.GetInt("ACTIVE") != 0 || drive.GetInt("ACTIVE") != 0 || format.GetInt("ACTIVE") != 0 {
				return fmt.Errorf("任务控件状态异常 window=%s progress=%s list=%s panel=%s label=%s", win.GetAttribute("VISIBLE"), activity.GetAttribute("VISIBLE"), files.GetAttribute("ACTIVE"), bottomPanel.GetAttribute("ACTIVE"), label.GetAttribute("ACTIVE"))
			}
			select {
			case release <- struct{}{}:
				step++
			default:
			}
		}
		time.Sleep(time.Millisecond)
	}
	if !complete || step != 2 || busy || activity.GetInt("VISIBLE") != 0 || label.GetInt("ACTIVE") == 0 || drive.GetInt("ACTIVE") == 0 {
		return fmt.Errorf("后台任务或界面响应测试失败，阶段 %d", step)
	}
	beginTask("取消测试")
	reportProgress("正在格式化", 0, 65536)
	updateActivity()
	last = time.Now().Add(-91 * time.Second)
	reportProgress("正在格式化", 0, 65536)
	updateActivity()
	if !strings.Contains(footer.GetAttribute("TITLE"), "超过 90 秒") {
		return fmt.Errorf("格式化进度停滞时缺少提示")
	}
	reportProgress("正在格式化", 1, 65536)
	updateActivity()
	if footer.GetAttribute("TITLE") != "" {
		return fmt.Errorf("进度恢复后仍有停滞提示")
	}
	fmt.Println("DF-STALL-WARNING OK")
	stop := cancelTask.GetCallback("FLAT_ACTION")
	if stop == 0 {
		return fmt.Errorf("缺少取消按钮操作")
	}
	stopAction(cancelTask)
	if running.Context().Err() == nil {
		return fmt.Errorf("取消按钮未停止任务")
	}
	endTask()
	refresh()
	fmt.Println("DF-ACTIVITY OK")
	return nil
}

// Explicit offline guest check. Use only a dedicated read-only test disc.
// All generated data is kept in a newly created directory.
func smokeCheck() error {
	if e := checkActivity(); e != nil {
		return e
	}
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
	if len(entries) != 1 {
		return fmt.Errorf("文件列表测试失败")
	}
	for i, rev := range formatRevisions {
		kind := "ISO"
		if rev != 0 {
			kind = "UDF"
		}
		format.SetAttribute("VALUE", i+1)
		syncInput()
		if vol.Format != kind {
			return fmt.Errorf("选择格式错误")
		}
		path := filepath.Join(dir, fmt.Sprintf("%s-%x.iso", kind, rev))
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
		if q.UDFRevision() != rev || len(q.Root.Kids) != 1 || !strings.Contains(q.Root.Kids[0].Name, "中文") {
			return fmt.Errorf("目录异常")
		}
	}
	return nil
}

func runAcceptance(started time.Time) bool {
	if os.Args[1] == "--acceptance" || os.Args[1] == "--smoke" {
		fmt.Println("DF-WINDOW", time.Since(started))
	}
	if len(os.Args) == 4 && os.Args[1] == "--acceptance" {
		if e := acceptance(os.Args[2], os.Args[3]); e != nil {
			log.Fatal(e)
		}
		fmt.Println("DF-ACCEPT OK")
		return true
	}
	if os.Args[1] == "--smoke" {
		for i := 0; i < 10; i++ {
			iup.LoopStep()
		}
		if e := smokeCheck(); e != nil {
			log.Fatal(e)
		}
		fmt.Println("UI OK")
		return true
	}

	return false
}

func acceptance(dir, device string) error {
	if e := os.Mkdir(dir, 0700); e != nil {
		return e
	}
	var paths []string
	sample := time.Date(2024, 2, 29, 16, 5, 6, 123456000, time.UTC)
	for i, n := range []string{"保留.txt", "隐藏.txt", "新增.txt"} {
		p := filepath.Join(dir, n)
		if e := os.WriteFile(p, []byte(fmt.Sprintf("DiscForge-%d\n", i)), 0600); e != nil {
			return e
		}
		when := sample.Add(time.Duration(i) * time.Hour)
		if e := os.Chtimes(p, when, when); e != nil {
			return e
		}
		paths = append(paths, p)
	}
	for _, kind := range []string{"ISO", "UDF"} {
		v := disc.New(kind, "光盘测试")
		if e := v.Root.Stage(paths[:2]); e != nil {
			return e
		}
		replace(v, nil, "", "虚拟机验收 "+kind, mmc.Status{})
		for i := 0; i < 4; i++ {
			iup.LoopStep()
		}
		selectAll()
		if len(selectedNodes()) != 2 {
			return fmt.Errorf("多选失败")
		}
		remember(snapshotNow())
		v.Root.Remove("隐藏.txt")
		undoEdit()
		if len(vol.Root.Kids) != 2 {
			return fmt.Errorf("撤销失败")
		}
		p := filepath.Join(dir, kind+".iso")
		if e := vol.Save(p); e != nil {
			return e
		}
		q, f, e := loadImage(p)
		if e != nil {
			return e
		}
		defer f.Close()
		if !q.Root.Remove("隐藏.txt") {
			return fmt.Errorf("隐藏失败")
		}
		if e = q.Root.Stage(paths[2:]); e != nil {
			return e
		}
		if kind == "ISO" {
			backup, e := appendImage(q, p)
			if e != nil {
				return e
			}
			orig, r, e := loadImage(backup)
			if e != nil {
				return e
			}
			r.Close()
			if orig.Root.Find("隐藏.txt") == nil {
				return fmt.Errorf("原文件备份不符")
			}
		} else {
			p = filepath.Join(dir, "VAT.iso")
			if e = q.Save(p); e != nil {
				return e
			}
			if e = q.MasterUDF(filepath.Join(dir, "Master.iso")); e != nil {
				return e
			}
		}
		r, h, e := loadImage(p)
		if e != nil {
			return e
		}
		defer h.Close()
		if len(r.Root.Kids) != 2 || r.Root.Find("隐藏.txt") != nil || r.Root.Find("新增.txt") == nil || r.Root.Find("保留.txt") == nil {
			return fmt.Errorf("追加目录不符")
		}
		// Check actual list cells, including the original file, after a second save.
		replace(r, h, "", "镜像时间验收", mmc.Status{})
		if len(entries) != 2 {
			return fmt.Errorf("文件列表行数不符")
		}
		for _, row := range entries {
			want := sample
			if row.cells[0] == "新增.txt" {
				want = want.Add(2 * time.Hour)
			}
			if row.cells[2] != want.Local().Format("2006-01-02 15:04:05") {
				return fmt.Errorf("重新打开后的修改时间不符：%s %s", kind, row.cells[2])
			}
		}
		fmt.Println("DF-MTIME", kind, "OK", entries[0].cells[2], entries[1].cells[2])
		exportDir := filepath.Join(dir, kind)
		if e = os.Mkdir(exportDir, 0700); e != nil {
			return e
		}
		for _, n := range r.Root.Kids {
			if e = n.Export(r.R, exportDir); e != nil {
				return e
			}
		}
		fmt.Println("DF-EDIT", kind, "OK multi-select undo create append hide reopen export")
	}
	if device == "-" {
		return nil
	}
	t := time.Now()
	paths = mmc.Drives()
	fmt.Println("DF-ENUMERATE", len(paths), time.Since(t))
	d, e := mmc.Open(device, false)
	if e != nil {
		return e
	}
	defer d.Close()
	d.Ready()
	fmt.Println("DF-INQUIRY", strings.Split(d.Diagnostics(), "\n")[1])
	t = time.Now()
	s, e := d.Probe()
	fmt.Println("DF-PROBE", time.Since(t))
	if e != nil {
		return e
	}
	fmt.Println("DF-DRIVE", s.String(), s.End, s.ReadOnly)
	if s.Writable() == nil {
		return fmt.Errorf("请使用只读测试盘")
	}
	t = time.Now()
	q, e := readViews(d, s)
	fmt.Println("DF-DIRECTORY", time.Since(t))
	if e != nil {
		return e
	}
	dest := filepath.Join(dir, "cd")
	if e = os.Mkdir(dest, 0700); e != nil {
		return e
	}
	count := 0
	for _, k := range q.Root.Kids {
		if e = k.Export(q.R, dest); e != nil {
			return e
		}
		k.Walk(func(n *disc.Node) {
			if !n.Dir {
				count++
			}
		})
	}
	fmt.Println("DF-SCSI-EXPORT", count)
	return nil
}

func acceptanceRequested() bool {
	return len(os.Args) > 1 && (os.Args[1] == "--smoke" || os.Args[1] == "--acceptance")
}
