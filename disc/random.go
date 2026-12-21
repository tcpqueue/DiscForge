package disc

import (
	"bytes"
	"crypto/sha256"
	"discforge/internal/storage"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Random-access media hold immutable generations. Each generation owns
// a new directory, allocation bitmap, integrity descriptor and both VDSs.
// Previously recorded extents are never reused. Only the three fixed
// anchor packets are changed after the new generation has been verified.
const (
	randomBase   = 288
	randomMarker = "DiscForge.COW.1"
)

type RandomUDF struct {
	foreignLimit            int
	treeKey                 [32]byte
	End, Capacity, Revision int
	Key                     [32]byte
	setID                   [128]byte
	next                    int
}

func (v *Volume) RandomWritable() bool {
	return v.random != nil && !v.Partial && !v.Mixed && v.Format == "UDF" && v.End == v.random.End && v.Start == 0 && v.UDFRevision() == v.random.Revision
}

// Reserve the final two anchor packets, including any leading padding.
func RandomLimit(capacity int) int { return (capacity - 257) &^ 31 }

func (p RandomUDF) Anchor(at int) []byte {
	b := make([]byte, B)
	w(b, 16, 16*B)
	w(b, 20, p.End-64)
	w(b, 24, 16*B)
	w(b, 28, p.End-32)
	randomTag(b[:512], 2, at, p.Revision)
	return b
}

func randomTag(b []byte, id, loc, rev int) {
	if rev < 0x200 {
		tag102(b, id, loc)
	} else {
		tag(b, id, loc)
	}
}

// Inspect only the known data-disc layout. Never derive a free-space
// address from a third-party partition, a lone anchor, or trailing zeros.
func InspectRandomUDF(r io.ReaderAt, capacity int) (p RandomUDF, err error) {
	defer caught(&err)
	need(capacity >= 768 && capacity <= 70000000 && capacity%16 == 0, "不可用的可擦写盘容量")
	p.Capacity = capacity
	a := read(r, 256, B)
	need(good(a) && h(a, 0) == 2 && u(a, 12) == 256, "UDF 主锚点无效")
	start := u(a, 20)
	p.End = start + 64
	need(start >= randomBase+32 && start%32 == 0 && p.End <= RandomLimit(capacity) && u(a, 28) == start+32, "UDF 目录边界异常")
	main, backup := read(r, start, 6*B), read(r, start+32, 6*B)
	l, d := main[2*B:], main[3*B:]
	p.Revision = h(l, 240)
	need(knownRevision(p.Revision) && string(d[228:228+len(randomMarker)]) == randomMarker && u(d, 248) == capacity && u(d, 252) == p.End, "非映刻可追加 UDF 布局")
	for _, pos := range []int{256, capacity - 257, capacity - 1} {
		b := a
		if pos != 256 {
			b = read(r, pos, B)
		}
		need(bytes.Equal(b, p.Anchor(pos)), "UDF 锚点不一致，禁止继续写入")
	}
	checkDescriptor := func(b []byte, loc, id, size int) {
		version := 3
		if p.Revision < 0x200 {
			version = 2
		}
		need(good(b) && h(b, 0) == id && h(b, 2) == version && u(b, 12) == loc && h(b, 10) == size-16, "UDF 目录描述符损坏")
	}
	maps := 1
	if p.Revision >= 0x250 {
		maps = 2
	}
	for i, id := range []int{1, 4, 6, 5, 7, 8} {
		size := 512
		if id == 6 {
			size = 446 + (maps-1)*64
		}
		if id == 7 {
			size = 24
		}
		b, c := main[i*B:][:B], backup[i*B:][:B]
		checkDescriptor(b, start+i, id, size)
		checkDescriptor(c, start+32+i, id, size)
		need(bytes.Equal(b[16:], c[16:]), "UDF 主备描述符不匹配")
	}
	copy(p.setID[:], main[72:200])
	need(u(l, 212) == B && l[242] == 2 && u(l, 268) == maps && u(l, 436) == start+16 && h(l, 256) == maps-1, "UDF 逻辑卷布局不匹配")
	need(u(d, 184) == 4 && u(d, 188) == randomBase && u(d, 192) == start-randomBase && bitmapFits(d), "UDF 可写分区越界")
	li := read(r, start+16, B)
	checkDescriptor(li, start+16, 9, 126+maps*8)
	p.next = u(li, 40)
	need(u(li, 28) == 1 && u(li, 32) == 0 && u(li, 72) == maps && u(li, 76) == 46 && u(li, 80+maps*4) == u(d, 192) && p.next >= 16 && int64(p.next) < 0xffff0000 && u(li, 44) == 0, "UDF 卷完整性记录无效")
	checkDescriptor(read(r, start+17, B), start+17, 8, 512)
	vrs := read(r, 16, 3*B)
	ns := "NSR03"
	if p.Revision < 0x200 {
		ns = "NSR02"
	}
	need(string(vrs[1:6]) == "BEA01" && string(vrs[B+1:B+6]) == ns && string(vrs[2*B+1:2*B+6]) == "TEA01", "UDF 卷识别序列无效")
	hash := sha256.New()
	hash.Write(main)
	hash.Write(li)
	hash.Write(a)
	copy(p.Key[:], hash.Sum(nil))
	return p, nil
}

// This opt-in is restricted to the live random recording path. Images
// and historical views stay read-only even when they contain this layout.
func (v *Volume) BindRandomUDF(p RandomUDF) (err error) {
	defer caught(&err)
	need(!v.Recovered() && v.v != nil && v.v.plain && !v.Sparable() && !v.Partial && !v.Mixed && v.Start == 0 && v.End == p.End && v.UDFRevision() == p.Revision && v.v.base == randomBase && v.v.limit == p.End-64-randomBase && v.v.metadata == (p.Revision >= 0x250), "UDF 项目与目标盘不一致")
	actual, e := InspectRandomUDF(v.R, p.Capacity)
	check(e)
	need(actual == p, "可追加目录已改变")
	p.validateAllocation(v.R)
	maps := 1
	if v.v.metadata {
		maps = 2
	}
	li := read(v.R, p.End-48, B)
	nf, nd := 0, 0
	ids := map[int]bool{}
	v.Root.Walk(func(n *Node) {
		id, ok := v.v.identity[n]
		need(ok && !ids[id] && id < p.next && (id >= 16 || n == v.Root && id == 0) && n.Inline == nil, "UDF 文件标识异常")
		ids[id] = true
		if n.Dir {
			nd++
		} else {
			nf++
		}
	})
	need(nf == u(li, 112+maps*8) && nd == u(li, 116+maps*8), "UDF 目录不完整")
	v.random = &p
	return nil
}

type plannedRandom struct {
	joined
	layout RandomUDF
}

func (r plannedRandom) ReadAt(b []byte, off int64) (int, error) {
	if off%B == 0 && len(b) <= B {
		pos := int(off / B)
		if pos == 256 || pos == r.layout.Capacity-257 || pos == r.layout.Capacity-1 {
			return copy(b, r.layout.Anchor(pos)), nil
		}
	}
	return r.joined.ReadAt(b, off)
}

// Only the new extent is staged on disk. Overlay the proposed anchors
// while reopening and hashing the result before exclusive device access.
func (v *Volume) PrepareRandomUDF(f *os.File, start, capacity int) (plan RandomUDF, err error) {
	defer caught(&err)
	need(v.Format == "UDF" && !v.Mixed && !v.Partial && knownRevision(v.UDFRevision()), "需要完整的 UDF 项目")
	need(start == v.End && start%32 == 0 && capacity%16 == 0 && capacity >= 768 && capacity <= 70000000 && RandomLimit(capacity)-start >= 96, "可擦写盘写入位置或容量无效")
	check(v.ValidateLabel())
	if start == 0 {
		need((v.R == nil || v.detached) && v.v == nil, "新盘只能写入独立项目")
	} else {
		need(v.RandomWritable() && v.random.Capacity == capacity, "仅支持追加到匹配的可擦写数据卷")
		if v.random.Foreign() {
			check(v.random.ValidateAllocation(v.R))
		} else {
			p, e := InspectRandomUDF(v.R, capacity)
			check(e)
			need(*v.random == p, "原 UDF 盘片已改变")
			p.validateAllocation(v.R)
		}
	}
	info, e := f.Stat()
	check(e)
	need(info.Size() == 0, "请使用新的空白临时文件")
	_, e = f.Seek(0, 0)
	check(e)
	c := v.Clone()
	var bytesToWrite, contentSize int64
	c.Root.Walk(func(n *Node) {
		need(!n.Mounted && !n.Other, "请先转存挂载或混合目录")
		if n.Dir {
			return
		}
		if n.Source != "" || n.repack {
			need(n.Size >= 0 && n.Size/B <= capacity, "文件过大")
			bytesToWrite += int64(blocks(n.Size)) * B
			contentSize += int64(n.Size)
		} else {
			need(start != 0 && n.Inline == nil, "文件来源无效")
			for _, x := range n.Ext {
				need(x.LBA >= randomBase && x.LBA+blocks(x.Size) <= start-64, "旧文件越界")
			}
		}
	})
	need(bytesToWrite <= int64(RandomLimit(capacity)-start)*B, "光盘剩余容量不足")
	size, e := c.EstimateRandom(start, capacity)
	check(e)
	check(storage.Check(filepath.Dir(f.Name()), size))
	c.Root.link()
	a := &writer{out: f, pos: start, meter: c.Progress.Start("正在生成可擦写盘数据", contentSize)}
	plan = c.writeGeneration(a, capacity)
	check(f.Sync())
	preview := plannedRandom{joined{v.R, f, int64(start) * B}, plan}
	onDisc, e := InspectRandomUDF(preview, capacity)
	check(e)
	need(onDisc.End == plan.End && onDisc.Revision == plan.Revision, "UDF 生成结果不匹配")
	q, e := OpenUDF(preview, plan.End)
	check(e)
	check(q.BindRandomUDF(onDisc))
	need(q.Label == c.Label, "UDF 卷标不一致")
	q.Context = c.Context
	verifyTree(c.Root, q, preview, c.Progress)
	return onDisc, nil
}

func (v *Volume) EstimateRandom(start, capacity int) (size int64, err error) {
	defer caught(&err)
	need(start == v.End && (start == 0 || v.random != nil) && capacity >= 768 && capacity <= 70000000 && RandomLimit(capacity)-start >= 96, "可擦写盘写入位置或容量无效")
	c := v.Clone()
	c.Progress = nil
	c.Root.link()
	a := &writer{pos: start}
	c.writeGeneration(a, capacity)
	return int64(a.pos-start) * B, nil
}

// Volume descriptor sequences are outside the current physical partition.
func (v *Volume) writeGeneration(a *writer, capacity int) RandomUDF {
	rev := v.UDFRevision()
	p := RandomUDF{Capacity: capacity, Revision: rev, next: 16}
	hdr := initial(v.Label, capacity, rev)
	if a.pos == 0 {
		copy(p.setID[:], hdr[96*B+72:96*B+200])
		first := make([]byte, randomBase*B)
		copy(first[16*B:], hdr[16*B:19*B])
		if rev < 0x200 {
			copy(first[17*B+1:], "NSR02")
		}
		a.put(first)
	} else {
		p.setID, p.next = v.random.setID, v.random.next
	}
	a.files(v)
	align := func() {
		if pad := (-a.pos) & 31; pad != 0 {
			a.put(make([]byte, pad*B))
		}
	}
	align()
	meta := rev >= 0x250
	offset := a.pos - randomBase
	if meta {
		offset = 0
	}
	entries, nf, nd := v.randomDirectory(offset, &p, hdr)
	first, count := a.pos-randomBase, len(entries)/B
	a.put(entries)
	metaFE := 0
	if meta {
		a.put(entries)
		metaFE = a.pos - randomBase
		now := time.Now()
		a.put(metaFile(metaFE, 250, first, count, now))
		a.put(metaFile(metaFE+1, 251, first+count, count, now))
		bits := spaceBitmap(count, rev, 0)
		bitmap := efe(metaFE+2, 252, 0, 0, len(bits), 0, now, nil, []Extent{{metaFE + 3, len(bits)}}, 0)
		s(bitmap, 32, 0)
		s(bitmap, 34, 0)
		w(bitmap, 212, 8)
		a.put(tag(bitmap[:224], 266, metaFE+2))
		a.put(bits)
	}
	// All blocks inside this snapshot are occupied or reserved. The unused
	// area beyond it is consumed by the next generation, never by an OS allocator.
	bitmapPos := a.pos - randomBase
	limit := (bitmapPos + blocks(24+(bitmapPos+7)/8) + 31) &^ 31
	if bitmapPos+blocks(24+(limit+7)/8) > limit {
		limit += 32
	}
	bits := spaceBitmap(limit, rev, bitmapPos)
	a.put(bits)
	align()
	need(a.pos == randomBase+limit, "分区空间位图边界错误")
	p.End = a.pos + 64
	if v.random != nil {
		need(p.End <= v.random.Limit(), "本次追加超出原盘连续空闲区")
	}
	need(p.End <= RandomLimit(capacity), "可擦写盘剩余空间不足以保存目录和副本")
	p.writeDescriptors(a, hdr, limit, offset, metaFE, count, bitmapPos, len(bits), nf, nd)
	need(a.pos == p.End, "目录位置异常")
	return p
}

func spaceBitmap(n, rev, loc int) []byte {
	b := make([]byte, 24+(n+7)/8)
	w(b, 16, n)
	w(b, 20, len(b)-24)
	randomTag(b[:24], 264, loc, rev)
	return b
}

func (v *Volume) MatchesGeneration(p RandomUDF) bool {
	if !v.RandomWritable() {
		return false
	}
	p.treeKey = v.random.treeKey
	return *v.random == p
}

// ValidateAllocation checks the existing maps again after locking the drive.
func (p RandomUDF) ValidateAllocation(r io.ReaderAt) (err error) {
	defer caught(&err)
	if p.Foreign() {
		_, e := p.OpenForeign(r)
		return e
	}
	p.validateAllocation(r)
	return nil
}

// All space inside an immutable generation is marked occupied. Reject
// edited free-space maps and mismatched metadata copies before appending.
// This scan runs on open and prepare, never in the idle polling loop.
func randomBitmap(d []byte) (size, loc int) {
	// In versions through 1.2.4 our own COW marker used an offset
	// four bytes early. Never apply this exception to foreign media.
	need(u(d, 56) == 0 && bytes.Equal(d[72:96], make([]byte, 24)), "分区有其他空间表")
	if u(d, 60) != 0 {
		need(u(d, 68) == 0 && bytes.HasPrefix(d[228:], []byte(randomMarker)), "位图指针冲突")
		return u(d, 60), u(d, 64)
	}
	return u(d, 64), u(d, 68)
}
func bitmapFits(d []byte) bool {
	n, pos := randomBitmap(d)
	return n == 24+(u(d, 192)+7)/8 && pos+blocks(n) <= u(d, 192)
}
func (p RandomUDF) validateAllocation(r io.ReaderAt) {
	main := p.End - 64
	d := read(r, main+3, B)
	limit := main - randomBase
	size, loc := randomBitmap(d)
	n := 24 + (limit+7)/8
	need(size == n && loc+blocks(n) <= limit && limit-loc-blocks(n) < 32, "UDF 空间位图位置错误")
	need(bytes.Equal(read(r, randomBase+loc, n), spaceBitmap(limit, p.Revision, loc)), "UDF 可用空间位图异常")
	if p.Revision < 0x250 {
		return
	}
	l := read(r, main+2, B)
	file := u(l, 486)
	need(file+3 < limit && u(l, 490) == file+1 && u(l, 494) == file+2 && l[504] == 1, "UDF 元数据文件位置错误")
	entries := read(r, randomBase+file, 3*B)
	for i := 0; i < 3; i++ {
		q := entries[i*B:][:B]
		need(good(q) && h(q, 0) == 266 && u(q, 12) == file+i && q[27] == byte(250+i) && h(q, 34) == 0 && u(q, 212) == 8, "UDF 元数据描述符不完整")
	}
	count := u(entries, 216) / B
	first := u(entries, 220)
	need(count >= 32 && count <= 1<<17 && count%32 == 0 && first%32 == 0 && first+2*count == file && u(entries, B+220) == first+count && u(entries, B+216) == count*B, "UDF 元数据副本位置错误")
	bitmap := spaceBitmap(count, p.Revision, 0)
	need(u(entries, 2*B+216) == len(bitmap) && u(entries, 2*B+220) == file+3 && file+3+blocks(len(bitmap)) == loc && bytes.Equal(read(r, randomBase+file+3, len(bitmap)), bitmap), "UDF 元数据位图异常")
	for i := 0; i < count; i += 16 {
		addr := randomBase + first + i
		need(bytes.Equal(read(r, addr, 16*B), read(r, addr+count, 16*B)), "UDF 元数据副本不一致")
	}
}
