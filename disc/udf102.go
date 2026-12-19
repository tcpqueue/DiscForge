package disc

import (
	"bytes"
	"time"
)

// A mastered DVD has one immutable file system per session. Sectors and
// descriptors in every previous session remain untouched. The new directory
// can reference a file entry from an earlier session in the same partition.
type mastered102 struct {
	next  int
	setID [128]byte
}

func (v *Volume) MasteredSession() bool {
	return v.v != nil && v.v.master != nil && !v.Mixed && !v.Partial
}

// Author only the single physical partition layout with a closed integrity
// descriptor, a consistent terminal anchor, and ordinary, unaliased entries.
// Standalone images and historical views are never enabled by OpenUDFAt.
func (v *Volume) enableMastered(starts []int) {
	if v == nil || v.Mixed || v.Partial || v.v == nil || !v.v.plain || v.v.unsupported || len(starts) == 0 || starts[0] != 0 || v.Start != starts[len(starts)-1] || v.v.base != 288 || v.End-v.Start < 576 || (v.End-v.Start)%16 != 0 {
		return
	}
	m, e := v.inspectMaster()
	if e == nil {
		v.v.master = m
	}
}
func (v *Volume) inspectMaster() (m *mastered102, err error) {
	defer caught(&err)
	start, end := v.Start, v.End
	rev := v.UDFRevision()
	need(rev == 0x102 || rev == 0x150, "该物理分区版本不支持追加")
	r := v.R
	checkBlock := func(pos, id int) []byte {
		b := read(r, pos, B)
		need(good(b) && h(b, 0) == id && h(b, 2) == 2 && u(b, 12) == pos, "UDF 会话描述符无效")
		return b
	}
	for i, code := range []string{"BEA01", "NSR02", "TEA01"} {
		need(string(read(r, start+16+i, B)[1:6]) == code, "卷识别序列异常")
	}
	a := checkBlock(start+256, 2)
	need(u(a, 20) == start+32 && end-u(a, 28) >= 272 && end-u(a, 28) < 288 && u(a, 16) == 16*B && u(a, 24) == 16*B, "非标准卷描述符位置")
	for _, at := range []int{end - 257, end - 1} {
		need(bytes.Equal(a[16:32], checkBlock(at, 2)[16:32]), "末端锚点不一致")
	}
	m = &mastered102{}
	for i, id := range []int{1, 4, 6, 5, 7, 8} {
		b := checkBlock(start+32+i, id)
		dup := checkBlock(u(a, 28)+i, id)
		need(bytes.Equal(b[16:512], dup[16:512]), "卷描述符副本不一致")
		switch id {
		case 1:
			copy(m.setID[:], b[72:200])
		case 6:
			need(h(b, 240) == rev && b[242] == 2 && u(b, 252) == start && h(b, 256) == 0 && u(b, 264) == 6 && u(b, 436) == start+64, "不是受支持的已制作会话")
		case 5:
			need(h(b, 22) == 0 && u(b, 184) == 1 && u(b, 192)+288 == u(a, 28), "物理分区边界异常")
		}
	}
	l := checkBlock(start+64, 9)
	need(u(l, 28) == 1 && u(l, 32) == 0 && u(l, 72) == 1 && u(l, 76) == 46 && u(l, 84) == v.v.limit && h(l, 128) == rev && h(l, 130) == rev && h(l, 132) == rev, "卷完整性记录异常")
	f := read(r, start+288, B)
	need(good(f) && u(f, 12) == start && h(f, 0) == 256 && h(f, 440) == rev && f[442] == 2 && u(f, 448) == 0, "文件集异常")
	m.next = u(l, 40)
	need(m.next >= 16 && int64(m.next) < 0xfff00000 && u(l, 44) == 0, "文件编号异常")
	nf, nd := 0, 0
	ids := map[int]bool{}
	v.Root.Walk(func(n *Node) {
		uid := v.v.identity[n]
		need(!ids[uid] && uid < m.next && (uid >= 16 || n == v.Root && uid == 0), "文件编号重复")
		ids[uid] = true
		if n.Dir {
			nd++
		} else {
			nf++
		}
	})
	need(u(l, 120) == nf && u(l, 124) == nd, "目录不完整")
	return m, nil
}

func tag102(b []byte, id, loc int) {
	tag(b, id, loc)
	s(b, 2, 2)
	b[4] = sum(b)
}

// fileIdentifier creates the common FID body. The caller sets the tag
// once the directory's actual block location and revision are known.
func fileIdentifier(k *Node, parent bool, offset, id, part, unique int) []byte {
	name := cs(k.Name)
	flag := byte(0)
	if k.Dir {
		flag = 2
	}
	if parent {
		flag = 10
		name = nil
	}
	need(len(name) <= 255, "UDF 文件名过长")
	size := (38 + len(name) + 3) &^ 3
	// UDF 2.60 §§2.3.4.4-5: if the next 16-byte tag would cross a block,
	// grow this record with an entire EntityID, not 4-12 zero bytes.
	extra := 0
	if B-(offset+size)%B < 16 {
		extra = 32
	}
	b := make([]byte, size+extra)
	if extra != 0 {
		s(b, 36, extra)
		reg(b[38:70], "*DiscForge")
	}
	s(b, 16, 1)
	b[18] = flag
	b[19] = byte(len(name))
	ad(b[20:], B, id, part)
	w(b, 32, unique)
	copy(b[38+extra:], name)
	return b
}
func fe102(n *Node, loc, uid int, ext []Extent, size int) []byte {
	b := make([]byte, 176+8*len(ext))
	need(len(b) <= B, "文件区段过多")
	s(b, 20, 4)
	s(b, 24, 1)
	b[27] = 5
	links := 1
	if n.Dir {
		b[27] = 4
		for _, k := range n.Kids {
			if k.Dir {
				links++
			}
		}
	}
	need(links <= 65535, "子目录过多")
	w(b, 36, -1)
	w(b, 40, -1)
	w(b, 44, 0x14a5)
	s(b, 48, links)
	le.PutUint64(b[56:], uint64(size))
	for _, i := range []int{72, 84, 96} {
		stamp(b[i:], n.Time)
	}
	w(b, 108, 1)
	reg(b[128:], "*DiscForge")
	w(b, 160, uid)
	w(b, 172, len(ext)*8)
	count := 0
	for i, x := range ext {
		need(x.LBA >= 288 && x.Size > 0 && x.Size < 1<<30, "UDF 文件位置无效")
		w(b, 176+i*8, x.Size)
		w(b, 180+i*8, x.LBA-288)
		count += blocks(x.Size)
	}
	w(b, 64, count)
	tag102(b, 261, loc)
	return b
}

func (a *writer) addMastered(v *Volume, capacity int) {
	start := a.pos
	m := v.v.master
	rev := v.UDFRevision()
	need(v.MasteredSession() && start >= v.End && (start%16 == 0 || v.trackBlock == 1), "无法生成独立会话")
	ids, ident := map[*Node]int{}, map[*Node]int{}
	nf, nd, next, fe := 0, 0, m.next, start+2
	var dirs, files []*Node
	v.Root.Walk(func(n *Node) {
		uid, old := v.v.identity[n]
		if !old {
			uid = next
			next++
		}
		ident[n] = uid
		if n.Dir {
			nd++
			dirs = append(dirs, n)
		} else {
			nf++
			if old {
				need(n.Source == "" && !n.repack && n.id >= 0 && n.id < v.v.limit, "旧文件引用无效")
				ids[n] = n.id
				return
			}
			need((n.Source != "" || n.repack) && !n.Mounted, "缺少新增文件来源")
			files = append(files, n)
		}
		ids[n] = fe
		fe++
	})
	need(nf+nd <= 65536 && int64(next) < 0xffff0000, "会话项目数超限")
	// Plan directories first so both copies of the VDS are final before output.
	pos := 288 + fe
	data := map[*Node][]byte{}
	for _, n := range dirs {
		var buf []byte
		add := func(k *Node, parent bool) {
			b := fileIdentifier(k, parent, len(buf), ids[k], 0, ident[k])
			tag102(b, 257, pos-288+len(buf)/B)
			buf = append(buf, b...)
		}
		add(n.parent, true)
		for _, k := range n.Kids {
			add(k, false)
		}
		data[n] = buf
		pos += blocks(len(buf))
		need(pos-start <= 65536, "会话目录过大")
	}
	firstData := pos
	// The old extents remain the read source during an image repack.
	planned := make(map[*Node][]Extent, len(files))
	for _, n := range files {
		for left := n.Size; left > 0; {
			cnt := minsize(left, 0x3ffff800)
			planned[n] = append(planned[n], Extent{pos, cnt})
			pos += blocks(cnt)
			left -= cnt
			need(pos <= capacity, "容量不足")
		}
	}
	end := v.trackEnd(start, pos+280)
	if end < start+768 {
		end = start + 768
	}
	need(end <= capacity, "光盘剩余空间不足")
	hdr := initial(v.Label, capacity, 0x201)
	if start == 0 {
		copy(m.setID[:], hdr[96*B+72:96*B+200])
	}
	prefix := make([]byte, 290*B)
	copy(prefix[16*B:19*B], hdr[16*B:19*B])
	copy(prefix[17*B+1:], "NSR02")
	reserve := end - 280
	partSize := reserve - 288
	descriptors := func(dst []byte, lba int) {
		for i, entry := range []struct{ src, id, length int }{{96, 1, 512}, {100, 4, 512}, {97, 6, 446}, {98, 5, 512}, {99, 7, 24}, {101, 8, 512}} {
			b := dst[i*B : i*B+entry.length]
			copy(b, hdr[entry.src*B:])
			if entry.id != 8 {
				w(b, 16, i+1)
			}
			switch entry.id {
			case 1:
				copy(b[72:200], m.setID[:])
				s(b, 62, 2)
			case 4:
				s(b, 44, rev)
			case 6:
				s(b, 240, rev)
				b[242] = 2
				ad(b[248:], 2*B, start, 0)
				w(b, 264, 6)
				w(b, 268, 1)
				w(b, 432, 16*B)
				w(b, 436, start+64)
			case 5:
				copy(b[25:], "+NSR02")
				w(b, 184, 1)
				w(b, 188, 288)
				w(b, 192, partSize)
			case 7:
				w(b, 20, 0)
			}
			tag102(b, entry.id, lba+i)
		}
	}
	descriptors(prefix[32*B:], start+32)
	l := prefix[64*B : 64*B+134]
	stamp(l[16:], time.Now())
	w(l, 28, 1)
	w(l, 40, next)
	w(l, 72, 1)
	w(l, 76, 46)
	w(l, 84, partSize)
	reg(l[88:], "*DiscForge")
	w(l, 120, nf)
	w(l, 124, nd)
	for i := 128; i <= 132; i += 2 {
		s(l, i, rev)
	}
	tag102(l, 9, start+64)
	tag102(prefix[65*B:65*B+512], 8, start+65)
	anchor := func(b []byte, at int) {
		w(b, 16, 16*B)
		w(b, 20, start+32)
		w(b, 24, 16*B)
		w(b, 28, reserve)
		tag102(b[:512], 2, at)
	}
	anchor(prefix[256*B:], start+256)
	f := prefix[288*B : 288*B+512]
	copy(f, hdr[272*B:])
	s(f, 28, 2)
	s(f, 30, 2)
	ad(f[400:], B, ids[v.Root], 0)
	s(f, 440, rev)
	f[442] = 2
	tag102(f, 256, start)
	tag102(prefix[289*B:289*B+512], 8, start+1)
	a.put(prefix)
	pos = 288 + fe
	v.Root.Walk(func(n *Node) {
		if n.Dir {
			z := len(data[n])
			a.put(fe102(n, ids[n], ident[n], []Extent{{pos, z}}, z))
			pos += blocks(z)
		} else if n.Source != "" || n.repack {
			a.put(fe102(n, ids[n], ident[n], planned[n], n.Size))
		}
	})
	for _, n := range dirs {
		a.put(data[n])
	}
	need(a.pos == firstData, "数据区偏移异常")
	// Old file entries are reused verbatim, including inline files. Only new
	// input streams are written to the session.
	for _, n := range files {
		a.files(&Volume{Root: n, R: v.R, Context: v.Context})
	}
	need(a.pos <= reserve, "数据越界")
	a.put(make([]byte, (reserve-a.pos)*B))
	tail := make([]byte, 280*B)
	descriptors(tail, reserve)
	anchor(tail[23*B:], end-257)
	anchor(tail[279*B:], end-1)
	a.put(tail)
}
