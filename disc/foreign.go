package disc

import (
	"bytes"
	"crypto/sha256"
	"hash"
	"io"
	"math/bits"
)

// A foreign partition is imported once, by writing a separate generation
// entirely inside its verified free tail. Never infer free space from the
// length of the last visible file. The old bitmap and VDS are not edited.
func (p RandomUDF) Foreign() bool { return p.foreignLimit != 0 }
func (p RandomUDF) Limit() int {
	if p.Foreign() {
		return p.foreignLimit
	}
	return RandomLimit(p.Capacity)
}
func (v *Volume) OriginalGeneration() RandomUDF {
	if v.random == nil {
		return RandomUDF{}
	}
	return *v.random
}
func InspectForeignUDF(r io.ReaderAt, capacity int) (p RandomUDF, err error) {
	defer caught(&err)
	p, _, _, _, _ = foreignLayout(r, capacity)
	return
}

func foreignLayout(r io.ReaderAt, cap int) (p RandomUDF, l, d, li, bitmap []byte) {
	need(cap >= 768 && cap <= 70000000 && cap%16 == 0, "第三方 UDF 容量无效")
	p.Capacity = cap
	hash := sha256.New()
	a, e := anchorAt(r, 256, 0, cap)
	check(e)
	for _, pos := range []int{cap - 257, cap - 1} {
		q, e := anchorAt(r, pos, 0, cap)
		check(e)
		need(bytes.Equal(q[16:32], a[16:32]), "第三方 UDF 锚点不一致")
		hash.Write(q)
	}
	hash.Write(a)
	l, d, e = readSequence(r, a, 16, 0, cap)
	check(e)
	p.Revision = h(l, 240)
	need(knownRevision(p.Revision) && p.Revision <= 0x201 && u(l, 268) == 1 && u(l, 264) == 6 && l[440] == 1 && l[242]&3 == 0 && h(l, 256) == 0, "仅支持未保护的单物理分区 UDF")
	need((u(d, 184) == 4 || u(d, 184) == 3) && h(d, 20)&1 == 1 && !bytes.HasPrefix(d[228:], []byte(randomMarker)), "分区不支持导入")
	base, n := u(d, 188), u(d, 192)
	need(base > 256 && n > 0 && base+n <= cap-257, "分区范围异常")
	// Exclude anchors, both descriptor extents and the integrity sequence.
	areas := [][2]int{{16, 32}, {256, 257}, {base, base + n}, {cap - 257, cap - 256}, {cap - 1, cap}}
	for _, pair := range [][2]int{{u(a, 20), u(a, 16)}, {u(a, 28), u(a, 24)}, {u(l, 436), u(l, 432)}} {
		x, size := pair[0], pair[1]
		y := x + size/B
		need(x >= 32 && size%B == 0 && size > 0 && size <= 256*B && y <= cap, "卷描述符范围异常")
		for _, other := range areas {
			need(y <= other[0] || x >= other[1], "卷描述符区域重叠")
		}
		areas = append(areas, [2]int{x, y})
	}
	need(u(a, 16) == u(a, 24), "主备序列长度不同")
	seen := map[int]bool{}
	for i := 0; i < u(a, 16)/B; i++ {
		x, y := u(a, 20)+i, u(a, 28)+i
		q, z := read(r, x, B), read(r, y, B)
		id := h(q, 0)
		need(!seen[id] && (id == 1 || id == 4 || id == 5 || id == 6 || id == 7 || id == 8) && good(q) && good(z) && h(z, 0) == id && u(q, 12) == x && u(z, 12) == y && h(q, 10) == h(z, 10) && bytes.Equal(q[16:], z[16:]), "第三方 UDF 主备卷描述符不匹配")
		seen[id] = true
		hash.Write(q)
		if id == 1 {
			need(h(q, 10) == 496, "主卷描述符不完整")
			copy(p.setID[:], q[72:200])
		}
		if id == 8 {
			break
		}
	}
	need(seen[1] && seen[5] && seen[6] && seen[8], "卷描述符不完整")
	vrs := read(r, 16, 16*B)
	ns := "NSR02"
	if p.Revision >= 0x200 {
		ns = "NSR03"
	}
	need(string(vrs[1:6]) == "BEA01" && string(vrs[B+1:B+6]) == ns && string(vrs[2*B+1:2*B+6]) == "TEA01", "UDF 识别序列不匹配")
	for i := 3; i < 16; i++ {
		need(string(vrs[i*B+1:i*B+6]) != "CD001", "第三方混合卷不可原位转换")
	}
	hash.Write(vrs)
	loc := u(l, 436)
	li = read(r, loc, B)
	need(good(li) && h(li, 0) == 9 && h(li, 10) >= 118 && u(li, 12) == loc && u(li, 28) == 1 && u(li, 32) == 0 && u(li, 72) == 1 && u(li, 76) == 46 && u(li, 84) == n && u(l, 432) >= 2*B, "第三方 UDF 未正常关闭或容量不符")
	term := read(r, loc+1, B)
	need(good(term) && h(term, 0) == 8 && u(term, 12) == loc+1, "无法确认最后的卷完整性记录")
	hash.Write(li)
	p.next = u(li, 40)
	need(p.next >= 16 && int64(p.next) < 0xffff0000 && u(li, 44) == 0 && h(li, 128) <= p.Revision && h(li, 130) <= p.Revision, "第三方 UDF 修订版或标识无效")
	size, pos := u(d, 64), u(d, 68)
	need(u(d, 56) == 0 && u(d, 60) == 0 && bytes.Equal(d[72:96], make([]byte, 24)) && size >= 24+(n+7)/8 && size <= blocks(24+(n+7)/8)*B && pos+blocks(size) <= n, "需要唯一的未分配空间位图")
	b := read(r, base+pos, size)
	need(good(b) && h(b, 0) == 264 && u(b, 12) == pos && u(b, 16) == n && u(b, 20) == (n+7)/8, "空间位图校验失败")
	hash.Write(b)
	bitmap = b[24 : 24+(n+7)/8]
	free, high := 0, 0
	for i, m := range bitmap {
		if i == len(bitmap)-1 && n%8 != 0 {
			m &= byte(1<<(n%8) - 1)
		}
		free += bits.OnesCount8(m)
		if m != 255 {
			for j := 0; j < 8 && i*8+j < n; j++ {
				if m&(1<<j) == 0 {
					high = i*8 + j + 1
				}
			}
		}
	}
	need(free == u(li, 80), "空间位图与剩余容量不一致")
	claim(bitmap, n, pos, blocks(size))
	p.End = (base + high + 64 + 31) &^ 31
	p.foreignLimit = (base + n) &^ 31
	need(p.End >= randomBase+32 && p.End+96 <= p.foreignLimit && p.foreignLimit <= RandomLimit(cap), "没有足够的连续空闲区")
	copy(p.Key[:], hash.Sum(nil))
	return
}

// Mark occupied sectors in a private copy so a second reference (including
// file data overlapping a directory or bitmap) cannot pass this check.
func claim(bitmap []byte, n, pos, count int) {
	need(pos >= 0 && count > 0 && pos+count <= n, "UDF 分配越界")
	for i := pos; i < pos+count; i++ {
		mask := byte(1 << (i % 8))
		need(bitmap[i/8]&mask == 0, "UDF 目录、文件与位图冲突")
		bitmap[i/8] |= mask
	}
}

type foreignReader struct {
	io.ReaderAt
	base, n int
	bitmap  []byte
	digest  hash.Hash
}

func (f *foreignReader) ReadAt(b []byte, off int64) (int, error) {
	need(off%B == 0, "UDF 目录未对齐")
	claim(f.bitmap, f.n, int(off/B)-f.base, blocks(len(b)))
	n, e := f.ReaderAt.ReadAt(b, off)
	if e == nil {
		f.digest.Write(b[:n])
	}
	return n, e
}

// Load the tree only on open and validation, never while polling the tray.
func (p RandomUDF) OpenForeign(r io.ReaderAt) (vol *Volume, err error) {
	defer caught(&err)
	q, l, d, li, bitmap := foreignLayout(r, p.Capacity)
	q.treeKey = p.treeKey
	need(q == p, "第三方 UDF 盘片已变化")
	cache := &directoryReader{source: r, end: p.Capacity}
	fr := &foreignReader{cache, u(d, 188), u(d, 192), bitmap, sha256.New()}
	v, e := readUDFTree(&udfTreeReader{ReaderAt: fr, remaining: (128 << 20) / B}, 0, p.Capacity, false, l, d, false)
	check(e)
	need(!v.v.protected && !v.v.importUnsafe && !v.v.metadata && !v.Sparable(), "第三方目录有不支持的属性或保护")
	ids := map[int]bool{}
	nf, nd := 0, 0
	v.Root.Walk(func(n *Node) {
		id, ok := v.v.identity[n]
		need(ok && !ids[id] && id < p.next && (id >= 16 || n == v.Root && id == 0), "UDF 文件标识不唯一")
		ids[id] = true
		if n.Dir {
			names := make(map[string]bool, len(n.Kids))
			for _, child := range n.Kids {
				key := historyKey(child.Name)
				need(!names[key] && valid(child.Name), "第三方 UDF 目录存在重名或不兼容的文件名")
				names[key] = true
			}
			nd++
			return
		}
		nf++
		if n.Inline != nil {
			n.repack = true
		}
		for _, x := range n.Ext {
			claim(bitmap, fr.n, x.LBA-fr.base, blocks(x.Size))
			if x.LBA < randomBase {
				n.repack = true
			}
		}
	})
	need(nf == u(li, 120) && nd == u(li, 124) && nf+nd <= 65536, "UDF 目录计数不匹配")
	copy(q.treeKey[:], fr.digest.Sum(nil))
	need(p.treeKey == [32]byte{} || q.treeKey == p.treeKey, "原 UDF 目录已改变")
	v.R = r
	v.random = &q
	v.End = q.End
	return v, nil
}
