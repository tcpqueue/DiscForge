package disc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"io"
)

// A bridge is eligible only for a new sequential ISO session. Both original
// views stay on the previous track. Ordinary image and history opens never
// receive this permission.
func (v *Volume) BridgeAppend() bool {
	return v.bridge && v.Format == "ISO" && v.historyTrack > 0 && !v.Mixed && !v.Partial
}

// Keep a fingerprint of the original metadata independent of edits to the
// in-memory project. Reparse using the same reader on the pre-write check.
type bridgeReader struct {
	io.ReaderAt
	digest hash.Hash
}

func (r *bridgeReader) ReadAt(p []byte, off int64) (int, error) {
	n, e := r.ReaderAt.ReadAt(p, off)
	if e == nil {
		var hdr [16]byte
		binary.LittleEndian.PutUint64(hdr[:], uint64(off))
		binary.LittleEndian.PutUint64(hdr[8:], uint64(n))
		r.digest.Write(hdr[:])
		r.digest.Write(p[:n])
	}
	return n, e
}
func (r *bridgeReader) ScanErr() error { return scanErr(r.ReaderAt) }

func openBridge(source io.ReaderAt, start, end int) (v *Volume, err error) {
	defer caught(&err)
	r := &bridgeReader{source, sha256.New()}
	udf, e := openUDFAt(r, start, end, true)
	check(e)
	uvol := udf.v
	need(uvol.plain && !uvol.protected && !uvol.unsupported && !uvol.importUnsafe && !udf.Recovered() && !udf.Sparable() && !udf.Partial && !uvol.metadata, "桥接 UDF 已保护或布局不支持")
	need(uvol.base > start+256 && uvol.limit > 0 && uvol.base+uvol.limit <= end-1, "桥接分区超出本次会话")
	a, e := anchorAt(r, start+256, start, end)
	check(e)
	z, e := anchorAt(r, end-1, start, end)
	check(e)
	need(bytes.Equal(a[16:32], z[16:32]), "桥接卷锚点不一致")
	if end-257 > start+256 && end-257 >= uvol.base+uvol.limit {
		tail := read(r, end-257, B)
		if h(tail, 0) == 2 {
			need(good(tail) && u(tail, 12) == end-257 && bytes.Equal(a[16:32], tail[16:32]), "备用锚点不一致")
		}
	}
	l, d, e := readSequence(r, a, 16, start, end)
	check(e)
	need(u(d, 184) == 2 && h(d, 20)&1 != 0 && u(l, 264) == 6 && h(l, 256) == 0, "仅接受顺序写入的单物理分区桥接盘")
	x, y, size := u(a, 20), u(a, 28), u(a, 16)/B
	need(size > 0 && size <= 256 && u(a, 16) == u(a, 24) && x >= start+32 && x+size <= y && y+size <= start+256, "桥接主备卷范围异常")
	seen := map[int]bool{}
	for i := 0; i < size; i++ {
		main, backup := read(r, x+i, B), read(r, y+i, B)
		id := h(main, 0)
		need((id == 1 || id == 4 || id == 5 || id == 6 || id == 7 || id == 8) && !seen[id] && good(main) && good(backup) && h(backup, 0) == id && u(main, 12) == x+i && u(backup, 12) == y+i && h(main, 10) == h(backup, 10) && bytes.Equal(main[16:], backup[16:]), "桥接卷描述符不完整或主备不一致")
		seen[id] = true
		if id == 8 {
			break
		}
	}
	need(seen[1] && seen[5] && seen[6] && seen[8], "桥接卷描述符缺失")
	loc := u(l, 436)
	need(loc >= y+size && u(l, 432) >= 2*B && u(l, 432)%B == 0 && loc+u(l, 432)/B <= start+256, "桥接卷完整性序列越界")
	li, term := read(r, loc, B), read(r, loc+1, B)
	need(good(li) && h(li, 0) == 9 && h(li, 10) >= 118 && u(li, 12) == loc && u(li, 28) == 1 && u(li, 32) == 0 && u(li, 72) == 1 && u(li, 76) == 46 && u(li, 84) == uvol.limit && good(term) && h(term, 0) == 8 && u(term, 12) == loc+1, "桥接卷未关闭或完整性记录异常")
	fs := read(r, uvol.base+u(l, 252), B)
	need(u(fs, 448) == 0 && u(fs, 464) == 0, "桥接卷有多个文件集或系统流")
	checkBridgeRecognition(r, start, end)
	iso, e := OpenISOAt(r, start, end)
	check(e)
	need(iso.End == end && iso.Label == udf.Label, "桥接两侧容量或卷标不一致")
	check(iso.ValidateLabel())
	nf, nd := matchBridge(iso.Root, udf.Root)
	need(nf == u(li, 120) && nd == u(li, 124), "桥接两侧目录计数不一致")
	if iso.joliet {
		var found bool
		rr, e := openISO(r, start, end, &found)
		check(e)
		need(rr.End == end, "ISO 主目录边界不一致")
		matchBridge(rr.Root, udf.Root)
	}
	iso.R = source
	iso.bridge = true
	copy(iso.bridgeKey[:], r.digest.Sum(nil))
	return iso, nil
}

// Names must agree exactly and be unambiguous in the case-insensitive UI.
// Equal lengths alone do not prove that two names reference the same data.
func matchBridge(a, b *Node) (files, dirs int) {
	need(a.Name == b.Name && a.Dir == b.Dir && a.Size == b.Size && len(a.Kids) == len(b.Kids), "桥接目录不一致")
	if !a.Dir {
		need(a.Size == 0 || sameExtents(a.Ext, b.Ext), "桥接文件区间不同")
		return 1, 0
	}
	dirs = 1
	byName := make(map[string]*Node, len(b.Kids))
	for _, n := range b.Kids {
		key := historyKey(n.Name)
		need(valid(n.Name) && jolietBytes(n.Name, n.Dir) <= maxJolietBytes && byName[key] == nil, "桥接目录重名或名称不兼容")
		byName[key] = n
	}
	for _, k := range a.Kids {
		key := historyKey(k.Name)
		other := byName[key]
		need(other != nil, "桥接目录缺失或重名")
		delete(byName, key)
		f, d := matchBridge(k, other)
		files += f
		dirs += d
	}
	return
}

// ISO browsing is deliberately tolerant. Import cannot silently select one
// of several primary or supplementary descriptors, or a truncated sequence.
func checkBridgeRecognition(r io.ReaderAt, start, end int) {
	vrs := read(r, start+16, 16*B)
	pvd, svd, terminated := false, false, false
	for i := 0; i < len(vrs); i += B {
		d := vrs[i : i+B]
		if string(d[1:6]) != "CD001" {
			continue
		}
		need(!terminated && d[6] == 1, "桥接 ISO 卷描述符次序错误")
		switch d[0] {
		case 1:
			need(!pvd, "多个 ISO 主卷描述符")
			pvd = true
		case 2:
			need(pvd && !svd && string(d[88:90]) == "%/" && (d[90] == '@' || d[90] == 'C' || d[90] == 'E'), "桥接盘含未知的附加目录")
			svd = true
		case 255:
			terminated = true
			continue
		default:
			need(false, "仅支持数据盘桥接目录")
		}
		need(u(d, 80) == int(binary.BigEndian.Uint32(d[84:])) && (u(d, 80) == end || u(d, 80) == end-start) && h(d, 128) == B && binary.BigEndian.Uint16(d[130:]) == B && d[156] >= 34 && u(d, 158) > start && u(d, 158) < end, "桥接 ISO 容量或主目录无效")
	}
	need(pvd && terminated, "桥接 ISO 主卷或终止描述符缺失")
}
