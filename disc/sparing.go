package disc

import (
	"bytes"
	"io"
)

// UDF 2.60 §2.2.9. A sparing table maps a logical packet start to an
// absolute sector; a replacement packet may be outside the partition.
func sparingMap(l, d []byte) bool {
	return u(l, 268) == 1 && u(l, 264) == 64 && l[440] == 2 && l[441] == 64 && string(l[445:468]) == "*UDF Sparable Partition" && h(l, 478) == h(d, 22)
}
func (v *vat) spareTable(r io.ReaderAt, at, size, start int) (data []byte, m map[int]int, err error) {
	defer caught(&err)
	need(at >= start && at <= v.recordedEnd-blocks(size), "备用表超出介质")
	b := read(r, at, size)
	count := h(b, 48)
	need(good(b) && h(b, 0) == 0 && u(b, 12) == at && string(b[17:35]) == "*UDF Sparing Table" && 56+8*count <= size && h(b, 10) == 40+8*count, "备用表校验失败")
	m = make(map[int]int)
	used := map[int]bool{}
	var last uint32
	for i := 0; i < count; i++ {
		pos := 56 + 8*i
		src, dst := le.Uint32(b[pos:]), u(b, pos+4)
		need((i == 0 || src >= last) && dst >= start && dst%v.packet == 0 && dst <= v.recordedEnd-v.packet && !used[dst], "备用扇区地址重复或越界")
		used[dst] = true
		last = src
		if src >= 0xfffffff0 {
			continue
		}
		from := int(src)
		_, dup := m[from]
		need(from >= 0 && from%v.packet == 0 && from <= v.limit-v.packet && !dup, "替换源扇区重复或越界")
		m[from] = dst
	}
	return b[48 : 56+8*count], m, nil
}
func (v *vat) readSparing(r io.ReaderAt, l []byte, start int) {
	v.protected, v.unsupported = true, true
	v.packet = h(l, 480)
	count, size := int(l[482]), u(l, 484)
	need(v.packet > 0 && v.packet <= 128 && v.packet&(v.packet-1) == 0 && v.base >= start && v.base%v.packet == 0 && v.limit > 0 && v.limit%v.packet == 0 && v.base <= v.recordedEnd-v.limit, "可替换分区范围无效")
	need(count >= 1 && count <= 4 && size >= 56 && size <= 65551 && h(l, 256) == 0, "备用表参数异常")
	var best []byte
	var highest uint32
	conflict := false
	visited := map[int]bool{}
	for i := 0; i < count; i++ {
		at := u(l, 488+4*i)
		need(!visited[at], "备用表位置重复")
		visited[at] = true
		b, m, e := v.spareTable(r, at, size, start)
		if e != nil {
			v.recovered = true
			continue
		}
		seq := le.Uint32(b[4:])
		if best == nil || seq > highest {
			best, highest, v.spares, conflict = b, seq, m, false
		} else if seq == highest && !bytes.Equal(best, b) {
			conflict = true
		}
	}
	need(best != nil && !conflict, "没有有效的备用表或同代副本相互冲突")
}
func (v *Volume) Sparable() bool { return v.v != nil && v.v.packet != 0 }
