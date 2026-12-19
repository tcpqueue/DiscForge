package disc

import (
	"io"
	"os"
	"time"
)

// UDF 2.50/2.60 §2.2.10 & §2.2.13. The Metadata File is allocated
// in the physical partition. Its blocks have a separate address space.
func (v *vat) readMetadata(r io.ReaderAt, l, d []byte, mirror bool) {
	need((v.revision == 0x250 || v.revision == 0x260) && u(l, 264) == 70 && l[446] == 2 && l[447] == 64 && h(l, 484) == h(d, 22) && h(l, 256) == 1, "不支持的元数据分区映射")
	v.metadata, v.protected, v.plain, v.unsupported = true, true, true, true
	unit, align := u(l, 498), h(l, 502)
	need(unit > 0 && unit%32 == 0 && align > 0 && unit%align == 0 && u(l, 486) != u(l, 490), "元数据分区参数无效")

	file, kind := u(l, 486), byte(250)
	if mirror {
		file, kind = u(l, 490), 251
	}
	need(file >= 0 && file < v.limit && file < v.recordedEnd-v.base, "元数据文件位置超出记录区")
	b := v.entry(r, file, 0)
	need(b[27] == kind && h(b, 34)&7 == 0, "元数据文件类型或分配方式不受支持")
	head := 176
	if h(b, 0) == 266 {
		head = 216
	}
	p, n := head+u(b, head-8), u(b, head-4)
	need(n > 0 && n%8 == 0 && p+n <= 16+h(b, 10), "元数据区段表越界")
	v.allocationDescriptors(r, b[p:p+n], 0, 0, func(start, part, size int) {
		need(size > 0 && size < 1<<30 && size%B == 0 && size/B%unit == 0 && start%align == 0 && len(v.mapping)+size/B <= 1<<20, "元数据分区区段无效")
		need(start+size/B <= v.limit && v.base+start+size/B <= v.recordedEnd, "元数据文件超出光盘")
		for i := 0; i < size/B; i++ {
			v.mapping = append(v.mapping, start+i)
		}
	})
	need(uint64(len(v.mapping))*B == le.Uint64(b[56:]), "元数据文件长度不一致")
}

// File entries for the metadata and mirror files use short allocation
// descriptors in partition 0. Neither is a child of the root directory.
func metaFile(id, kind, start, count int, tm time.Time) []byte {
	q := efe(id, kind, 0, 0, count*B, 0, tm, nil, []Extent{{start, count * B}}, 0)
	s(q, 32, 0)
	s(q, 34, 0)
	w(q, 212, 8)
	return tag(q[:224], 266, id)
}

// The staging VAT has already streamed the file bodies into their final
// physical locations. Repack only descriptors and directories. Keep a second,
// disjoint copy of the metadata, with the duplicate flag in the map.
func (v *Volume) masterMetadata(f *os.File, m []int) {
	const base = 272
	rev := v.UDFRevision()
	need(len(m) >= 2 && len(m) <= 65537, "元数据文件项数量异常")
	prefix := read(f, 0, (base+1)*B)
	meta := make([]byte, len(m)*B)
	copy(meta, prefix[base*B:])
	meta[442] = 2
	tag(meta[:512], 256, 0)
	nf, nd, dataEnd := 0, 0, 1
	large := map[int][]Extent{}
	v.Root.Walk(func(n *Node) {
		if n.Dir {
			nd++
			return
		}
		nf++
		if len(n.Ext) > (B-216)/16 {
			large[n.id] = n.Ext
		}
		for _, x := range n.Ext {
			if end := x.LBA - base + blocks(x.Size); end > dataEnd {
				dataEnd = end
			}
		}
	})
	for id := 1; id < len(m); id++ {
		q := read(f, base+m[id], B)
		need(good(q) && h(q, 0) == 266 && u(q, 12) == id, "待转换的扩展文件项无效")
		if q[27] == 4 && h(q, 34)&7 != 3 {
			size := u(q, 56)
			need(size > 0 && size <= 32<<20 && len(meta)+size <= 192<<20 && u(q, 212) == 16 && u(q, 216) == size, "目录长度异常")
			buf := read(f, base+u(q, 220), size)
			loc := len(meta) / B
			for p := 0; p < size; {
				fid := buf[p:]
				need(good(fid) && h(fid, 0) == 257, "目录文件标识符损坏")
				n := 16 + h(fid, 10)
				tag(fid[:n], 257, loc+p/B)
				p += n
			}
			meta = append(meta, buf...)
			meta = append(meta, make([]byte, blocks(size)*B-size)...)
			s(q, 34, 0)
			w(q, 212, 8)
			w(q, 220, loc)
			clearBytes(q[224:])
			tag(q[:224], 266, id)
		}
		if ext := large[id]; len(ext) > 0 {
			var chain []byte
			q, chain = chainFile(q, ext, base, len(meta)/B, 1, rev)
			need(len(meta)+len(chain) <= 192<<20, "元数据过大")
			meta = append(meta, chain...)
		}
		copy(meta[id*B:], q)
	}
	count := (len(meta)/B + 31) &^ 31
	meta = append(meta, make([]byte, count*B-len(meta))...)
	first := (dataEnd + 31) &^ 31
	mirror := first + count
	last := mirror + count
	end := (base + last + 1 + 257 + 15) &^ 15
	need(end <= maxUDFImageBlocks, "元数据副本超出镜像容量")
	check(f.Truncate(int64(base+dataEnd) * B))
	check(f.Truncate(int64(end) * B))
	write := func(at int, b []byte) { _, err := f.WriteAt(b, int64(at)*B); check(err) }
	now := time.Now()
	write(base, metaFile(0, 250, first, count, now))
	write(base+first, meta)
	write(base+mirror, meta)
	write(base+last, metaFile(last, 251, mirror, count, now))
	for _, at := range []int{96, 240} {
		l := prefix[(at+1)*B:][:510]
		l[242] = 2
		clearBytes(l[446:])
		l[446], l[447] = 2, 64
		reg(l[450:], "*UDF Metadata Partition")
		s(l, 474, rev)
		s(l, 482, 1)
		w(l, 486, 0)
		w(l, 490, last)
		w(l, 494, -1)
		w(l, 498, 32)
		s(l, 502, 16)
		l[504] = 1
		tag(l, 6, at+1)
		d := prefix[(at+2)*B:][:512]
		w(d, 184, 1)
		w(d, 192, last+1)
		tag(d, 5, at+2)
	}
	l := prefix[128*B:][:142]
	w(l, 28, 1)
	w(l, 40, 17+nf+nd)
	w(l, 80, 0)
	w(l, 84, 0)
	w(l, 88, last+1)
	w(l, 92, count)
	w(l, 128, nf)
	w(l, 132, nd)
	tag(l, 9, 128)
	write(0, prefix[:base*B])
	for _, p := range []int{end - 257, end - 1} {
		write(p, relocatedTag(prefix[256*B:256*B+512], p))
	}
	check(f.Sync())
	q, e := OpenUDF(f, end)
	check(e)
	need(q.v.metadata && q.UDFRevision() == rev, "元数据分区版本校验失败")
	q.Context = v.Context
	verifyTree(v.Root, q, f, v.Progress)
}
func clearBytes(buf []byte) {
	for i := range buf {
		buf[i] = 0
	}
}
