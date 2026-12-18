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

// Explicit offline guest check. Use only a dedicated read-only test disc.
// All generated data is kept in a newly created directory.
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
	d, e := mmc.Open(device, false)
	if e != nil {
		return e
	}
	defer d.Close()
	d.Ready()
	fmt.Println("DF-INQUIRY", strings.Split(d.Diagnostics(), "\n")[1])
	s, e := d.Probe()
	if e != nil {
		return e
	}
	fmt.Println("DF-DRIVE", s.String(), s.End, s.ReadOnly)
	if s.Writable() == nil {
		return fmt.Errorf("请使用只读测试盘")
	}
	q, e := readViews(d, s)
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
