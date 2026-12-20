package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"os"
	"path/filepath"
)

// Use the system's mounted view if an external disc uses an unsupported
// UDF layout. A mounted view can only be exported or transferred.
func importMounted(p string) {
	if dirtyProject() {
		if dev != p {
			message("请先保存其他来源的修改。")
			return
		}
		if !confirm("将保留待写项目并合并系统目录，之后仅可导出或转存。是否继续？") {
			return
		}
	}
	var q *disc.Volume
	var m mmc.Status
	var d *mmc.Drive
	task("读取系统挂载目录…", func() (err error) {
		dir, e := backend.Mount(p, false)
		if e != nil {
			return e
		}
		d, e = backend.Open(p, false)
		if e != nil {
			return e
		}
		d.Context = vol.Context
		defer func() {
			d.Context = nil
			if err != nil {
				d.Close()
			}
		}()
		m, e = d.Probe()
		if err := d.ScanErr(); err != nil {
			return err
		}
		if e != nil {
			return e
		}
		src := disc.New("UDF", today())
		src.Mixed = true
		src.End = m.End
		src.R = d
		list, e := os.ReadDir(dir)
		if e != nil {
			return e
		}
		for _, item := range list {
			path := filepath.Join(dir, item.Name())
			node, e := src.Root.AddContext(vol.Context, path)
			if e != nil {
				return e
			}
			node.Walk(func(n *disc.Node) { n.Mounted = true })
		}
		if dev == p {
			if medium.Key != m.Key {
				return fmt.Errorf("盘片已更换，请重新读取")
			}
			q = vol.Clone()
			q.R = d
			if err := q.MergeOther(src); err != nil {
				return err
			}
			q.Partial = false
		} else {
			q = src
		}
		return d.ScanErr()
	}, func() {
		dirty := dirtyProject()
		if dev == p {
			q.Label = val(label)
		}
		replace(q, d, p, p+"   系统挂载目录 · 可导出或转存", m)
		changed = dirty
	})
}
