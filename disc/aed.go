package disc

import "io"

// UDF §2.3.11. Long data ADs refer to partition 0. The AED itself is
// addressable in the supplied partition (the metadata file for UDF 2.50+).
// Only the final slot of a non-terminal block is a continuation.
func chainFile(header []byte, ext []Extent, base, first, part, rev int) ([]byte, []byte) {
	head, stride, recorded := 216, 16, 72
	if h(header, 0) == 261 {
		head, stride, recorded = 176, 8, 64
	}
	entry := append([]byte(nil), header[:head]...)
	var chain []byte
	count := 0
	current := entry
	inEntry := true
	for {
		slots := (B - len(current)) / stride
		take := len(ext)
		if take > slots {
			take = slots - 1
		}
		for _, x := range ext[:take] {
			need(x.Size > 0 && x.Size < 1<<30 && x.LBA >= base, "无效的文件分配区段")
			var buf [16]byte
			ad(buf[:], x.Size, x.LBA-base, 0)
			current = append(current, buf[:stride]...)
			count += blocks(x.Size)
		}
		ext = ext[take:]
		if len(ext) > 0 {
			var buf [16]byte
			le.PutUint32(buf[:], 0xc0000000|B)
			next := first + len(chain)/B
			if !inEntry {
				next++
			}
			w(buf[:], 4, next)
			s(buf[:], 8, part)
			current = append(current, buf[:stride]...)
		}
		if inEntry {
			inEntry = false
			entry = current
			w(entry, head-4, len(entry)-head)
		} else {
			w(current, 20, len(current)-24)
			randomTag(current, 258, first+len(chain)/B, rev)
			chain = append(chain, current...)
			chain = append(chain, make([]byte, B-len(current))...)
		}
		if len(ext) == 0 {
			break
		}
		need(len(chain) < 1024*B, "UDF 分配链过长")
		current = make([]byte, 24)
	}
	le.PutUint64(entry[recorded:], uint64(count))
	randomTag(entry, h(entry, 0), u(entry, 12), rev)
	return entry, chain
}

// Validate every continuation in its own address space before using offsets.
// UDF permits a CRC over only the AED header or over the header plus ADs.
func (v *vat) allocationDescriptors(r io.ReaderAt, q []byte, typ, owner int, emit func(int, int, int)) {
	stride := 8
	if typ == 1 {
		stride = 16
	}
	seen := map[int]bool{}
	for len(q) > 0 {
		need(len(q) >= stride, "UDF 分配描述符不完整")
		word := le.Uint32(q)
		length, lba := int(word&0x3fffffff), u(q, 4)
		part := owner
		if typ == 1 {
			part = h(q, 8)
		}
		q = q[stride:]
		if word>>30 == 3 {
			need(len(q) == 0 && length >= 24 && length <= B && len(seen) < 1024, "分配链位置或长度无效")
			pos := v.loc(lba, part)
			need(!seen[pos], "分配链循环")
			seen[pos] = true
			v.extentBudget--
			need(v.extentBudget >= 0, "UDF 分配链过多")
			b := read(r, pos, B)
			size := u(b, 20)
			need(good(b) && h(b, 0) == 258 && u(b, 12) == lba && u(b, 16) == 0 && size >= stride && size%stride == 0 && size <= length-24 && (h(b, 10) == 8 || h(b, 10) == 8+size), "UDF 分配链校验失败")
			q = b[24 : 24+size]
			continue
		}
		need(word>>30 == 0 && length > 0, "不支持稀疏或未记录区段")
		emit(lba, part, length)
	}
}
