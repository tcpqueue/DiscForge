package disc

import (
	"crypto/rand"
	"fmt"
	"io"
	"time"
)

type vat struct {
	tree                                 *udfTreeReader
	packet                               int
	spares                               map[int]int
	revision                             int
	master                               *mastered102
	unsupported, recovered, importUnsafe bool
	protected                            bool
	base, limit, prev, root, next        int
	recordedEnd, extentBudget            int
	mapping                              []int
	identity                             map[*Node]int
	header                               []byte
	plain, metadata                      bool
}

func crc(b []byte) uint16 {
	var c uint16
	for _, x := range b {
		c ^= uint16(x) << 8
		for i := 0; i < 8; i++ {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}
func sum(b []byte) byte {
	var c byte
	for i, x := range b[:16] {
		if i != 4 {
			c += x
		}
	}
	return c
}
func tag(b []byte, id, loc int) []byte {
	s(b, 0, id)
	s(b, 2, 3)
	s(b, 6, 1)
	s(b, 8, int(crc(b[16:])))
	s(b, 10, len(b)-16)
	w(b, 12, loc)
	b[4] = sum(b)
	return b
}
func good(b []byte) bool {
	return len(b) >= 16 && (h(b, 2) == 2 || h(b, 2) == 3) && 16+h(b, 10) <= len(b) && sum(b) == b[4] && int(crc(b[16:16+h(b, 10)])) == h(b, 8)
}
func cs(a string) []byte {
	ascii := true
	for _, r := range a {
		if r > 255 {
			ascii = false
			break
		}
	}
	if !ascii {
		return append([]byte{16}, wide(a)...)
	}
	b := []byte{8}
	for _, r := range a {
		b = append(b, byte(r))
	}
	return b
}
func decode(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if b[0] == 16 {
		return text(b[1:])
	}
	need(b[0] == 8, "UDF 字符集不支持")
	var r []rune
	for _, c := range b[1:] {
		r = append(r, rune(c))
	}
	return string(r)
}
func ds(b []byte, a string) {
	e := cs(a)
	need(len(e) < len(b), "UDF 卷标过长")
	copy(b, e)
	b[len(b)-1] = byte(len(e))
}
func stamp(b []byte, t time.Time) {
	if t.IsZero() {
		copy(b[:12], make([]byte, 12))
		return
	}
	t = t.UTC()
	need(t.Year() >= 1 && t.Year() <= 9999, "UDF 时间超出可记录范围")
	s(b, 0, 4096)
	s(b, 2, t.Year())
	copy(b[4:], []byte{byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second())})
	micros := t.Nanosecond() / 1000
	b[9], b[10], b[11] = byte(micros/10000), byte(micros/100%100), byte(micros%100)
}
func reg(b []byte, name string) {
	copy(b[1:], name)
	if name != "*DiscForge" {
		s(b, 24, 0x201)
	}
	if name != "*OSTA UDF Compliant" {
		b[26] = 4
		b[27] = 5
	}
}
func ad(b []byte, size, lba, part int) { w(b, 0, size); w(b, 4, lba); s(b, 8, part) }
func charset(b []byte)                 { copy(b[1:], "OSTA Compressed Unicode") }
func initial(label string, cap, rev int) []byte {
	b := make([]byte, 273*B)
	for i, x := range []string{"BEA01", "NSR03", "TEA01"} {
		q := b[(16+i)*B:]
		copy(q[1:], x)
		q[6] = 1
	}
	at := func(i int, n int) []byte { return b[i*B : i*B+n] }
	id := make([]byte, 8)
	_, e := rand.Read(id)
	check(e)
	for _, i := range []int{96, 240} {
		p := at(i, 512)
		w(p, 16, 1)
		ds(p[24:56], label)
		s(p, 56, 1)
		s(p, 58, 1)
		s(p, 60, 2)
		s(p, 62, 3)
		w(p, 64, 1)
		w(p, 68, 1)
		ds(p[72:200], fmt.Sprintf("%xDiscForge", id))
		charset(p[200:])
		charset(p[264:])
		stamp(p[376:], time.Now())
		reg(p[388:], "*DiscForge")
		s(p, 488, 1)
		tag(p, 1, i)
		l := at(i+1, 510)
		w(l, 16, 2)
		charset(l[20:])
		ds(l[84:212], label)
		w(l, 212, B)
		reg(l[216:], "*OSTA UDF Compliant")
		s(l, 240, rev)
		ad(l[248:], B, 0, 1)
		w(l, 264, 70)
		w(l, 268, 2)
		reg(l[272:], "*DiscForge")
		w(l, 432, B)
		w(l, 436, 128)
		copy(l[440:], []byte{1, 6, 1, 0, 0, 0, 2, 64})
		reg(l[450:], "*UDF Virtual Partition")
		s(l, 474, rev)
		s(l, 482, 1)
		tag(l, 6, i+1)
		d := at(i+2, 512)
		w(d, 16, 3)
		s(d, 20, 1)
		copy(d[25:], "+NSR03")
		w(d, 184, 2)
		w(d, 188, 272)
		w(d, 192, cap-272)
		reg(d[196:], "*DiscForge")
		tag(d, 5, i+2)
		z := at(i+3, 56)
		w(z, 16, 4)
		w(z, 20, 4)
		for j, pair := range [][2]int{{20, 76}, {112, 16}, {129, 111}, {257, 15}} {
			w(z, 24+8*j, pair[1]*B)
			w(z, 28+8*j, pair[0])
		}
		tag(z, 7, i+3)
		x := at(i+4, 512)
		w(x, 16, 5)
		reg(x[20:], "*UDF LV Info")
		s(x, 44, rev)
		charset(x[52:])
		ds(x[116:244], label)
		reg(x[352:], "*DiscForge")
		tag(x, 4, i+4)
		tag(at(i+5, 512), 8, i+5)
	}
	l := at(128, 142)
	stamp(l[16:], time.Now())
	w(l, 40, 17)
	w(l, 72, 2)
	w(l, 76, 46)
	w(l, 80, cap-275)
	w(l, 84, -1)
	w(l, 88, cap-272)
	w(l, 92, -1)
	reg(l[96:], "*DiscForge")
	w(l, 132, 1)
	putRevisions(l[136:], rev)
	tag(l, 9, 128)
	a := at(256, 512)
	w(a, 16, 16*B)
	w(a, 20, 96)
	w(a, 24, 16*B)
	w(a, 28, 240)
	tag(a, 2, 256)
	f := at(272, 512)
	stamp(f[16:], time.Now())
	s(f, 28, 3)
	s(f, 30, 3)
	w(f, 32, 1)
	w(f, 36, 1)
	charset(f[48:])
	ds(f[112:240], label)
	charset(f[240:])
	ds(f[304:336], label)
	ad(f[400:], B, 1, 1)
	reg(f[416:], "*OSTA UDF Compliant")
	s(f, 440, rev)
	tag(f, 256, 0)
	return b
}
func (v *vat) loc(id, part int) int {
	if part == 1 {
		need(id >= 0 && id < len(v.mapping), "逻辑块超出分区映射")
		id = v.mapping[id]
	} else {
		need(part == 0, "未知分区")
	}
	need(id >= 0 && id < v.limit && v.base+id < v.recordedEnd, "UDF 分区引用越界")
	if v.packet > 0 {
		off := id % v.packet
		if dst, ok := v.spares[id-off]; ok {
			return dst + off
		}
	}
	return v.base + id
}
func (v *vat) entry(r io.ReaderAt, id, part int) []byte {
	b := read(r, v.loc(id, part), B)
	need(good(b) && (h(b, 0) == 261 || h(b, 0) == 266) && u(b, 12) == id, "UDF 文件项校验失败")
	need(h(b, 10) >= 160 && (h(b, 0) != 266 || h(b, 10) >= 200), "UDF 文件项头部不完整")
	return b
}
func (v *vat) payload(r io.ReaderAt, b []byte, n *Node, owner int) []byte {
	head := 176
	if h(b, 0) == 266 {
		head = 216
	}
	p := head + u(b, head-8)
	stop := p + u(b, head-4)
	need(p >= head && stop >= p && stop <= 16+h(b, 10) && stop <= len(b), "UDF 分配描述符超出校验范围")
	q := b[p:stop]
	rawSize := le.Uint64(b[56:])
	need(rawSize <= uint64(^uint(0)>>1), "文件长度超出系统支持范围")
	size := int(rawSize)
	need(size >= 0 && int64(size) <= 1<<43, "文件长度异常")
	typ := h(b, 34) & 7
	if typ == 3 {
		need(size <= len(q), "内嵌文件不完整")
		if n != nil {
			n.Inline = q[:size]
			n.Size = size
		}
		return q[:size]
	}
	need(typ == 0 || typ == 1, "不支持此分配描述符")
	var out []byte
	left := size
	v.allocationDescriptors(r, q, typ, owner, func(lba, part, length int) {
		need(left > 0, "UDF 存在多余的文件区段")
		if length > left {
			length = left
		}
		left -= length
		for length > 0 {
			cnt := length
			addr := v.loc(lba, part)
			if part == 0 {
				need(blocks(length) <= v.limit-lba, "文件超出分区")
			}
			if part == 1 || len(v.spares) > 0 {
				// A direct allocation only needs an endpoint check. Within a
				// sparable packet every block has the same displacement.
				step := 1
				if part == 0 {
					step = v.packet
				}
				cnt = minsize(length, (step-lba%step)*B)
				for cnt < length {
					if v.tree != nil {
						if v.tree.mapChecks%4096 == 0 {
							check(scanErr(v.tree.ReaderAt))
						}
						v.tree.mapChecks++
						need(v.tree.mapChecks <= 16<<20, "UDF 映射检查量过大")
					}
					if v.loc(lba+cnt/B, part) != addr+cnt/B {
						break
					}
					cnt += minsize(step*B, length-cnt)
				}
			}
			need((v.packet > 0 || addr+blocks(cnt) <= v.base+v.limit) && addr+blocks(cnt) <= v.recordedEnd, "文件区域越界")
			if n != nil {
				v.extentBudget--
				need(v.extentBudget >= 0, "UDF 文件区段过多")
				n.Ext = append(n.Ext, Extent{addr, cnt})
				n.Size += cnt
			} else {
				need(len(out)+cnt <= 32<<20, "元数据过大")
				out = append(out, read(r, addr, cnt)...)
			}
			length -= cnt
			lba += blocks(cnt)
		}
	})
	need(left == 0, "分配表不完整")
	return out
}
func OpenUDF(r io.ReaderAt, end int) (vol *Volume, err error) {
	return OpenUDFAt(r, 0, end)
}
func OpenUDFAt(r io.ReaderAt, start, end int) (vol *Volume, err error) {
	defer classifyParse(&err)
	return openUDFAt(r, start, end, false)
}
func readUDFTree(r *udfTreeReader, start, end int, latest bool, l, d []byte, mirror bool) (vol *Volume, err error) {
	defer classifyParse(&err)
	defer caught(&err)
	v := &vat{tree: r, recordedEnd: end, extentBudget: 1 << 20, base: u(d, 188), limit: u(d, 192), identity: map[*Node]int{}, plain: u(l, 268) == 1}
	vol = New("UDF", decode(l[84:84+int(l[211])]))
	vol.R = r.ReaderAt
	vol.Start = start
	v.revision = h(l, 240)
	if start > 0 && !latest {
		v.protected = true
	}
	vol.End = end
	vol.v = v
	if l[242]&3 != 0 || !knownRevision(v.revision) {
		v.protected = true
	}
	if sparingMap(l, d) {
		v.readSparing(r, l, start)
	} else if !v.plain && u(l, 268) == 2 && string(l[451:474]) == "*UDF Metadata Partition" {
		v.readMetadata(r, l, d, mirror)
	} else if !v.plain {
		if !knownRevision(v.revision) || v.revision < 0x150 || h(l, 474) != v.revision {
			v.protected = true
		}
		need(u(l, 268) == 2 && u(l, 264) == 70 && l[446] == 2 && l[447] == 64 && string(l[451:473]) == "*UDF Virtual Partition" && h(l, 484) == h(d, 22) && u(d, 184) == 2, "不支持该 UDF 虚拟分区布局")
		v.prev = end - 1 - v.base
		need(v.base >= start+257 && v.prev >= 1 && v.prev < v.limit, "VAT 超出原分区范围")
		b := v.entry(r, v.prev, 0)
		need(v.revision == 0x150 && b[27] == 0 && h(b, 0) == 261 && h(b, 2) == 2 || v.revision >= 0x200 && b[27] == 248, "最后一扇区不是 VAT，拒绝回退旧目录")
		uid := 160
		if h(b, 0) == 266 {
			uid = 200
		}
		v.next = u(b, uid)
		if u(b, uid+4) != 0 || h(b, 20) != 4 || uid == 160 && u(b, 112) != 0 || uid == 200 && (u(b, 136) != 0 || u(b, 152) != 0) || v.revision >= 0x200 && u(b, uid+8) != 0 {
			v.protected = true
		}
		data := v.payload(r, b, nil, 0)
		sz := 0
		if v.revision == 0x150 {
			data = vol.readVAT150(b, data)
		} else {
			need(len(data) >= 152, "VAT 头部不完整")
			sz = h(data, 0)
			need(sz >= 152 && sz <= len(data) && sz == 152+h(data, 2) && (len(data)-sz)%4 == 0 && h(data, 144) <= 0x250 && data[131] <= 127, "不支持的 VAT 修订版")
			v.header = append([]byte(nil), data[:sz]...)
			vol.Label = decode(data[4 : 4+int(data[131])])
		}
		if !v.writableVAT() {
			v.protected = true
		}
		need(len(data) > sz && len(data)-sz <= 32<<20, "VAT 映射表无效")
		v.mapping = make([]int, 0, (len(data)-sz)/4)
		for i := sz; i < len(data); i += 4 {
			v.mapping = append(v.mapping, u(data, i))
		}
	}
	f := read(r, v.loc(u(l, 252), h(l, 256)), B)
	need(good(f) && h(f, 0) == 256 && u(f, 12) == u(l, 252) && h(f, 10) >= 496, "文件集校验失败")
	if f[442]&3 != 0 || h(f, 440) != v.revision {
		v.protected = true
	}
	if _, importing := r.ReaderAt.(*foreignReader); importing {
		need(u(f, 448) == 0, "不支持多文件集导入")
		if u(f, 464) != 0 {
			need(u(f, 464) == B && h(f, 472) == 0, "系统流目录无效")
			entry := v.entry(r, u(f, 468), 0)
			need(h(entry, 0) == 266 && entry[27] == 13 && h(entry, 34)&7 == 3 && u(entry, 136) == 0 && u(entry, 152) == 0 && u(entry, 208) == 0, "系统流目录不受支持")
			parent := v.payload(r, entry, nil, 0)
			need(len(parent) == 40 && h(parent, 0) == 257 && good(parent) && parent[18] == 10 && parent[19] == 0, "非空系统流目录不能导入")
		}
	}
	v.root = u(f, 404)
	seen := map[int]bool{}
	unique := map[int]bool{}
	var walk func(*Node, int, int, int)
	walk = func(n *Node, id, part, depth int) {
		need(depth < 100, "UDF 目录过深")
		q := v.entry(r, id, part)
		n.id = id
		off := 160
		if h(q, 0) == 266 {
			off = 200
		}
		v.identity[n] = u(q, off)
		eaOffset := 112
		if off == 200 {
			eaOffset = 136
		}
		if u(q, off+4) != 0 || u(q, off+8) != 0 || u(q, eaOffset) != 0 || (off == 200 && u(q, 152) != 0) || h(q, 20) != 4 || (q[27] == 5 && h(q, 48) != 1) || part != 0 || h(q, 34)&(1<<10|1<<11|1<<13) != 0 {
			v.importUnsafe = true
		}
		if h(q, 0) != 261 || u(q, off+4) != 0 || u(q, 168) != 0 || u(q, 112) != 0 || q[27] == 5 && h(q, 48) != 1 || h(q, 20) != 4 || part != 0 {
			v.unsupported = true
		}
		if !v.plain {
			uid := v.identity[n]
			ea := 112
			if off == 200 {
				ea = 136
			}
			if u(q, off+4) != 0 || u(q, off+8) != 0 || u(q, ea) != 0 || h(q, 20) != 4 ||
				q[27] == 5 && h(q, 48) != 1 || off == 200 && u(q, 152) != 0 ||
				unique[uid] || uid >= v.next || uid < 16 && (n != vol.Root || uid != 0) {
				v.protected = true
			}
			unique[uid] = true
		}
		need(q[27] == 4 || q[27] == 5, "不支持特殊文件")
		n.Dir = q[27] == 4
		n.Time = udfModified(q)
		if !n.Dir {
			v.payload(r, q, n, part)
			return
		}
		need(!seen[id], "UDF 目录循环")
		seen[id] = true
		b := v.payload(r, q, nil, part)
		for len(b) > 0 {
			need(len(b) >= 38 && h(b, 0) == 257, "UDF 目录项无效")
			i := 38 + h(b, 36)
			e := i + int(b[19])
			size := (e + 3) &^ 3
			need(h(b, 36)%4 == 0 && size <= len(b) && size == 16+h(b, 10) && good(b[:size]), "UDF 目录项长度或校验错误")
			if b[18]&^byte(10) != 0 || h(b, 28) != 0 {
				v.importUnsafe = true
				v.unsupported = true
			}
			if b[18]&12 == 0 {
				k := &Node{Name: decode(b[i:e])}
				n.Kids = append(n.Kids, k)
				walk(k, u(b, 24), h(b, 28), depth+1)
			}
			b = b[size:]
		}
	}
	walk(vol.Root, v.root, h(f, 408), 0)
	v.tree = nil // release the scan cache and cancellation context
	need(vol.Root.Dir, "无根目录")
	if !v.plain {
		need(h(f, 408) == 1, "非虚拟根目录")
	}
	return
}
func efe(id, kind, parent, unique, size, links int, tm time.Time, data []byte, ext []Extent, base int) []byte {
	b := make([]byte, 216)
	s(b, 20, 4)
	s(b, 24, 1)
	b[27] = byte(kind)
	w(b, 28, parent)
	if kind != 248 {
		s(b, 32, 1)
	}
	w(b, 36, -1)
	w(b, 40, -1)
	w(b, 44, 0x7ca5)
	need(links <= 65535, "子目录过多")
	s(b, 48, links)
	le.PutUint64(b[56:], uint64(size))
	le.PutUint64(b[64:], uint64(size))
	for i := 80; i < 128; i += 12 {
		stamp(b[i:], tm)
	}
	w(b, 128, 1)
	reg(b[168:], "*DiscForge")
	w(b, 200, unique)
	if data != nil {
		s(b, 34, 3)
		b = append(b, data...)
	} else {
		s(b, 34, 1)
		for _, x := range ext {
			q := make([]byte, 16)
			ad(q, x.Size, x.LBA-base, 0)
			b = append(b, q...)
		}
		w(b, 72, blocks(size))
	}
	w(b, 212, len(b)-216)
	need(len(b) <= B, "文件区段过多")
	return tag(b, 266, id)
}
func (a *writer) udf(vol *Volume, cap int) {
	var anchor []byte
	start := a.pos
	v := vol.v
	if v == nil {
		need(start == 0 && cap > 320, "新 UDF 必须从空白盘开始")
		prefix := initial(vol.Label, cap, vol.UDFRevision())
		anchor = prefix[256*B : 256*B+512]
		a.put(prefix)
		v = &vat{revision: vol.UDFRevision(), root: 1, base: 272, limit: cap - 272, mapping: []int{0, 1}, prev: -1, next: 16, identity: map[*Node]int{}, header: make([]byte, 152)}
		s(v.header, 0, 152)
		putRevisions(v.header[144:], v.revision)
	} else {
		need(v.writableVAT(), "此 UDF 版本、分区或保护状态不支持 VAT 追加")
		anchor = read(vol.R, vol.Start+256, 512)
		need(good(anchor) && h(anchor, 0) == 2 && u(anchor, 12) == vol.Start+256, "原卷锚点异常，不能追加")
	}
	a.files(vol)
	files, dirs := 0, 0
	vol.Root.Walk(func(n *Node) {
		if n.Dir {
			dirs++
		} else {
			files++
		}
		if n == vol.Root {
			n.id = v.root
		} else {
			n.id = len(v.mapping)
			v.mapping = append(v.mapping, 0)
			if _, ok := v.identity[n]; !ok {
				v.next++
				v.identity[n] = v.next
			}
		}
	})
	vol.Root.Walk(func(n *Node) {
		kind := 5
		size := n.Size
		xs := n.Ext
		links := 1
		var data []byte
		if n.Dir {
			kind = 4
			var buf []byte
			var offsets []int
			fid := func(k *Node, parent bool) {
				if k.Dir && !parent {
					links++
				}
				q := fileIdentifier(k, parent, len(buf), k.id, 1, v.identity[k])
				offsets = append(offsets, len(buf))
				buf = append(buf, q...)
			}
			fid(n.parent, true)
			for _, k := range n.Kids {
				fid(k, false)
			}
			size = len(buf)
			offsets = append(offsets, size)
			for i, p := range offsets[:len(offsets)-1] {
				loc := n.id
				if size > B-216 {
					loc = a.pos - v.base + p/B
				}
				if v.revision == 0x150 {
					tag102(buf[p:offsets[i+1]], 257, loc)
				} else {
					tag(buf[p:offsets[i+1]], 257, loc)
				}
			}
			if size > B-216 {
				xs = []Extent{{a.put(buf), size}}
			} else {
				data = buf
			}
		}
		var entry []byte
		if kind == 5 && len(xs) > (B-216)/16 {
			head := efe(n.id, kind, n.parent.id, v.identity[n], size, links, n.Time, nil, nil, v.base)
			var chain []byte
			entry, chain = chainFile(head, xs, v.base, a.pos-v.base, 0, v.revision)
			a.put(chain)
		} else {
			entry = efe(n.id, kind, n.parent.id, v.identity[n], size, links, n.Time, data, xs, v.base)
		}
		v.mapping[n.id] = a.pos - v.base
		if v.revision == 0x150 {
			entry = fe150(entry, nil)
		}
		a.put(entry)
	})
	b := append([]byte{}, v.header...)
	if v.revision != 0x150 {
		clearBytes(b[4:132])
		ds(b[4:132], vol.Label)
		w(b, 132, v.prev)
		w(b, 136, files)
		w(b, 140, dirs)
	}
	for _, l := range v.mapping {
		b = append(b, byte(l), byte(l>>8), byte(l>>16), byte(l>>24))
	}
	inline := B - 216
	if v.revision == 0x150 {
		tail := make([]byte, 36)
		reg(tail, "*UDF Virtual Alloc Tbl")
		s(tail, 24, 0x150)
		w(tail, 32, v.prev)
		b = append(b, tail...)
		inline = B - 176 - 220
	}
	size := len(b)
	var xs []Extent
	if size > inline {
		xs = []Extent{{a.put(b), size}}
		b = nil
	}
	// UDF 2.01 §6.10.1.3. N is the last recorded sector (inclusive).
	// Reserve the entire closing area before writing either descriptor.
	const closingBlocks = 257
	end := vol.trackEnd(start, a.pos+closingBlocks)
	if end < start+320 {
		end = start + 320
	}
	need(end <= cap && end <= v.base+v.limit, "剩余空间不足以写入 UDF 会话和末端锚点")
	n := end - 1
	a.put(make([]byte, (n-256-a.pos)*B))
	a.put(relocatedTag(anchor, n-256))
	a.put(make([]byte, 254*B))

	// Some virtual optical drives report a lead-out one sector early.
	// Both ICBs refer to the same generation and the same previous VAT.
	// Only the partition-relative tag location and its checksum differ.
	entry := efe(n-v.base, 248, 0, v.next+1, size, 0, time.Now(), b, xs, v.base)
	if v.revision == 0x150 {
		entry[27] = 0
		for _, id := range []int{n - 1 - v.base, n - v.base} {
			w(entry, 12, id)
			a.put(fe150(entry, vatExtension(id, v.next+1, files, dirs, vol.Label)))
		}
		return
	}
	a.put(relocatedTag(entry, n-1-v.base))
	a.put(entry)
}

// The descriptor CRC excludes its 16-byte tag. Preserve the serial number,
// version and payload when writing a copy at a different logical address.
func relocatedTag(src []byte, location int) []byte {
	b := append([]byte(nil), src...)
	w(b, 12, location)
	b[4] = sum(b)
	return b
}
