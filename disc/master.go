package disc

import (
	"discforge/internal/storage"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Standalone discards all old partition identities. Every visible file is
// streamed again and verified, even if its original extents remain readable.
func (v *Volume) Standalone() (*Volume, error) {
	if v == nil || v.Mixed || v.Partial || v.Recovered() || v.Root == nil {
		return nil, fmt.Errorf("来源不完整或已恢复，请先导出需要保留的文件")
	}
	c := v.Clone()
	c.v, c.random, c.Start, c.End, c.newRevision = nil, nil, 0, 0, v.UDFRevision()
	c.historyFormat, c.historyEnd, c.historyTrack = "", 0, 0
	c.bridge, c.bridgeKey = false, [32]byte{}
	c.detached = true
	c.Root.Walk(func(n *Node) {
		n.Original = nil
		if !n.Dir && n.Source == "" {
			n.repack = true
		}
	})
	return c, nil
}

// CanMasterUDF allows the UDF view of a bridge, but not a merged history.
func (v *Volume) CanMasterUDF() bool {
	return v.Format == "UDF" && !v.Partial && !v.Recovered() && (!v.Mixed || v.bridge)
}

// MasterUDF creates a closed physical-partition image suitable for read-only
// virtual DVD drives. It is never used for appendable media.
func (v *Volume) MasterUDF(path string) (err error) {
	defer caught(&err)
	need(v.Format == "UDF", "请选择 UDF")
	need(v.CanMasterUDF(), "来源不完整或混合目录，请先导出可读文件")
	check(storage.NewOutput(path))
	rev := v.UDFRevision()
	need(knownRevision(rev), "无法按此原始 UDF 版本另存，请先转存到新项目")
	source := *v
	source.Mixed, source.bridge = false, false
	c, e := source.Standalone()
	check(e)
	if rev < 0x200 {
		return c.Save(path)
	}
	size, e := c.EstimateTrack(0, maxUDFImageBlocks, 16)
	check(e)
	// A metadata image duplicates descriptors and directory blocks.
	// The VAT layout already includes the first set and trailing anchors.
	if rev >= 0x250 {
		var payload int64
		c.Root.Walk(func(n *Node) {
			if n.needsData() {
				payload += int64(blocks(n.Size)) * B
			}
		})
		size += size - payload + 96*B
	}
	check(storage.Check(filepath.Dir(path), size))
	f, e := os.CreateTemp(filepath.Dir(path), ".discforge-master-*")
	check(e)
	defer os.Remove(f.Name())
	defer f.Close()
	finish := func() {
		check(f.Sync())
		check(f.Close())
		check(v.beforePublish())
		check(storage.Publish(f.Name(), path))
	}
	c.layout(f, 0, maxUDFImageBlocks)
	c.Progress.Stage("正在整理只读 UDF 目录")
	st, e := f.Stat()
	check(e)
	count := int(st.Size() / B)
	vatVol, e := OpenUDF(f, count)
	check(e)
	need(!vatVol.Recovered(), "临时 UDF 主目录校验失败，仅副本可读")
	if rev >= 0x250 {
		c.masterMetadata(f, vatVol.v.mapping)
		finish()
		return nil
	}
	m := vatVol.v.mapping
	write := func(pos int, b []byte) { _, e := f.WriteAt(b, int64(pos)*B); check(e) }
	patch := func(pos int, size int, id int, edit func([]byte)) {
		q := read(f, pos, B)
		edit(q)
		tag(q[:size], id, pos)
		write(pos, q)
	}
	last := 0
	nf, nd := 0, 0
	for id, loc := range m {
		if id == 0 {
			continue
		}
		if loc > last {
			last = loc
		}
		q := read(f, 272+loc, B)
		need(good(q) && h(q, 0) == 266, "无效文件项")
		parent := u(q, 28)
		w(q, 28, m[parent])
		s(q, 32, 0)
		if q[27] == 4 {
			nd++
			size := u(q, 56)
			buf := q[216 : 216+minsize(size, B-216)]
			at := loc
			outside := h(q, 34) != 3
			if outside {
				at = u(q, 220)
				buf = read(f, at+272, size)
			}
			for p := 0; p < size; {
				fid := buf[p:]
				n := h(fid, 10) + 16
				need(good(fid) && h(fid, 0) == 257, "目录校验失败")
				w(fid, 24, m[u(fid, 24)])
				s(fid, 28, 0)
				tag(fid[:n], 257, at+p/B)
				p += n
			}
			if outside {
				write(at+272, buf)
			}
		} else {
			nf++
		}
		tag(q[:16+h(q, 10)], 266, loc)
		write(loc+272, q)
	}
	end := (272 + last + 1 + 257 + 15) &^ 15
	check(f.Truncate(int64(273+last) * B))
	check(f.Truncate(int64(end) * B))
	for _, start := range []int{96, 240} {
		patch(start+1, 446, 6, func(b []byte) { s(b, 256, 0); w(b, 264, 6); w(b, 268, 1); copy(b[446:], make([]byte, B-446)) })
		patch(start+2, 512, 5, func(b []byte) { w(b, 184, 1); w(b, 192, last+1) })
	}
	q := read(f, 272, B)
	w(q, 404, m[1])
	s(q, 408, 0)
	tag(q[:512], 256, 0)
	write(272, q)
	patch(128, 134, 9, func(b []byte) {
		w(b, 28, 1)
		w(b, 40, 17+nd+nf)
		w(b, 72, 1)
		w(b, 80, 0)
		w(b, 84, last+1)
		copy(b[88:], b[96:])
		w(b, 120, nf)
		w(b, 124, nd)
	})
	for _, p := range []int{end - 257, end - 1} {
		anchor := read(f, 256, B)
		tag(anchor[:512], 2, p)
		write(p, anchor)
	}
	check(f.Sync())
	qv, e := OpenUDF(f, end)
	check(e)
	need(qv.UDFRevision() == rev, "镜像版本校验失败")
	qv.Context = c.Context
	verifyTree(c.Root, qv, io.ReaderAt(f), c.Progress)
	finish()
	return
}
func minsize(a, b int) int {
	if a < b {
		return a
	}
	return b
}
