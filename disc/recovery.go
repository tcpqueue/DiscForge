package disc

import (
	"bytes"
	"fmt"
	"io"
)

// Recovered volumes are suitable for export, never as the source of an
// in-place append. The backup can predate an interrupted directory switch.
func (v *Volume) Recovered() bool { return v.v != nil && v.v.recovered }

func anchorAt(r io.ReaderAt, at, start, end int) (a []byte, err error) {
	defer caught(&err)
	need(at >= start+256 && at < end, "UDF 锚点超出会话")
	a = read(r, at, B)
	need(good(a) && h(a, 0) == 2 && h(a, 10) == 496 && u(a, 12) == at, "UDF 锚点无效")
	return a, nil
}

func readSequence(r io.ReaderAt, anchor []byte, off, start, end int) (l, d []byte, err error) {
	defer caught(&err)
	length, pos := u(anchor, off), u(anchor, off+4)
	need(length > 0 && length%B == 0 && pos >= start && pos+length/B <= end, "UDF 描述符序列超出记录区")
	for i := 0; i < length/B && i < 256; i++ {
		b := read(r, pos+i, B)
		need(good(b) && u(b, 12) == pos+i, "UDF 卷描述符校验或位置错误")
		switch h(b, 0) {
		case 6:
			need(h(b, 10) >= 430 && u(b, 264) >= 6 && u(b, 264) <= 16+h(b, 10)-440 && b[211] <= 127, "UDF 逻辑卷描述符不完整")
			if l == nil || u(b, 16) > u(l, 16) {
				l = b
			}
		case 5:
			need(h(b, 10) >= 496, "UDF 分区描述符不完整")
			if d == nil || u(b, 16) > u(d, 16) {
				d = b
			}
		}
		if h(b, 0) == 8 {
			break
		}
	}
	need(l != nil && d != nil && u(l, 212) == B && (l[440] == 1 && l[441] == 6 && h(l, 444) == h(d, 22) || sparingMap(l, d)), "不支持的 UDF 分区")
	return l, d, nil
}

// Count physical sectors requested while decoding metadata, including
// continuations, VAT, small fragmented directories and all recovery attempts.
// Once the tree is open, streaming file data uses the original ReaderAt.
type udfTreeReader struct {
	io.ReaderAt
	remaining int
	mapChecks int // shared by all trees, including backup attempts
}

func (r *udfTreeReader) ReadAt(p []byte, off int64) (int, error) {
	n := blocks(len(p))
	if n > r.remaining {
		return 0, fmt.Errorf("UDF 目录和分配表读取量过大")
	}
	r.remaining -= n
	return r.ReaderAt.ReadAt(p, off)
}

// Use only the current session and its exact recorded end. In particular,
// a damaged final VAT never authorizes walking backwards to an older one.
func openUDFAt(r io.ReaderAt, start, end int, latest bool) (*Volume, error) {
	if start < 0 || int64(start) >= 1<<31 || int64(end) <= int64(start)+256 || int64(end) >= 1<<31 {
		return nil, fmt.Errorf("UDF 记录范围异常")
	}
	// An anchor alone may point to a previous filesystem after a switch to ISO.
	var vrs [16 * B]byte
	if _, e := r.ReadAt(vrs[:], int64(start+16)*B); e != nil {
		return nil, e
	}
	bea, nsr := false, false
	for i := 0; i < len(vrs); i += B {
		switch string(vrs[i+1 : i+6]) {
		case "BEA01":
			bea = true
		case "NSR02", "NSR03":
			if bea {
				nsr = true
			}
		case "TEA01":
			bea = false
		}
	}
	if !nsr {
		return nil, fmt.Errorf("缺少 UDF 卷识别序列")
	}
	a, e := anchorAt(r, start+256, start, end)
	recovered := e != nil
	backups := 0
	if recovered {
		a = nil
		for _, pos := range []int{end - 1, end - 257} {
			backup, err := anchorAt(r, pos, start, end)
			if err != nil {
				continue
			}
			if a != nil && !bytes.Equal(a[16:32], backup[16:32]) {
				return nil, fmt.Errorf("备用锚点指向不同目录，无法确认当前记录")
			}
			a = backup
			backups++
		}
		if a == nil {
			return nil, fmt.Errorf("找不到有效的 UDF 锚点：%w", e)
		}
	}
	tree := &udfTreeReader{ReaderAt: r, remaining: (128 << 20) / B}
	openTree := func(l, d []byte) (*Volume, error) {
		v, err := readUDFTree(tree, start, end, latest, l, d, false)
		if err == nil || u(l, 268) != 2 || string(l[451:474]) != "*UDF Metadata Partition" || l[504]&1 == 0 {
			return v, err
		}
		// Discard the entire failed tree before trying an intact mirror.
		recovered = true
		mirror, x := readUDFTree(tree, start, end, latest, l, d, true)
		if x != nil {
			return nil, fmt.Errorf("UDF 元数据：%w，镜像副本：%w", err, x)
		}
		return mirror, nil
	}
	var v *Volume
	l, d, e := readSequence(r, a, 16, start, end)
	primaryValid := e == nil
	if primaryValid {
		v, e = openTree(l, d)
	}
	if e != nil {
		rL, rD, x := readSequence(r, a, 24, start, end)
		if x == nil && primaryValid {
			// Match the same partition, generation, volume and map, allowing
			// only the FSD and metadata file locations to differ.
			if !bytes.Equal(d[16:512], rD[16:512]) || !bytes.Equal(l[16:252], rL[16:252]) || !bytes.Equal(l[256:486], rL[256:486]) || !bytes.Equal(l[494:510], rL[494:510]) {
				return nil, fmt.Errorf("备用描述符与主卷不一致：%w", e)
			}
		}
		if x == nil {
			v, x = openTree(rL, rD)
		}
		if x != nil {
			return nil, fmt.Errorf("UDF 主目录：%w，备用目录：%w", e, x)
		}
		recovered = true
	}
	// A VAT is confirmed by the final ICB. A physical partition needs
	// both trailing anchors to agree when the primary was lost.
	if backups == 1 && v.v.plain {
		return nil, fmt.Errorf("仅有一个备用锚点，无法确认当前目录")
	}
	if recovered {
		v.v.recovered, v.v.protected, v.v.unsupported = true, true, true
	}
	return v, nil
}
