package disc

import "time"

// In UDF 2.50+ directory addresses are relative to a mirrored metadata
// file. User data stays in partition zero on every revision.
func (v *Volume) randomDirectory(offset int, p *RandomUDF, hdr []byte) ([]byte, int, int) {
	rev := p.Revision
	part := 0
	if rev >= 0x250 {
		part = 1
	}
	ids, unique := map[*Node]int{}, map[*Node]int{}
	nf, nd := 0, 0
	v.Root.Walk(func(n *Node) {
		ids[n] = offset + 1 + nf + nd
		if n.Dir {
			nd++
		} else {
			nf++
		}
		if n != v.Root {
			if v.v != nil {
				if uid, found := v.v.identity[n]; found {
					unique[n] = uid
					return
				}
			}
			unique[n] = p.next
			p.next++
		}
	})
	need(nf+nd <= 65536 && int64(p.next) < 0xffff0000, "UDF 项目过多")
	buf := make([]byte, (1+nf+nd)*B)
	fs := buf[:512]
	copy(fs, hdr[272*B:])
	if part == 0 && rev < 0x200 {
		s(fs, 28, 2)
		s(fs, 30, 2)
	}
	ad(fs[400:], B, ids[v.Root], part)
	fs[442] = 2
	randomTag(fs, 256, offset, rev)
	v.Root.Walk(func(n *Node) {
		id := ids[n]
		var entry []byte
		if n.Dir {
			loc := offset + len(buf)/B
			var data []byte
			add := func(k *Node, parent bool) {
				pos := loc + len(data)/B
				b := fileIdentifier(k, parent, len(data), ids[k], part, unique[k])
				randomTag(b, 257, pos, rev)
				data = append(data, b...)
			}
			add(n.parent, true)
			for _, k := range n.Kids {
				add(k, false)
			}
			need(len(data) <= 32<<20 && len(buf)+len(data) <= 192<<20, "UDF 目录过大")
			entry = fe102(n, id, unique[n], []Extent{{randomBase + loc, len(data)}}, len(data))
			buf = append(buf, data...)
			buf = append(buf, make([]byte, blocks(len(data))*B-len(data))...)
		} else {
			if part == 1 {
				entry = efe(id, 5, ids[n.parent], unique[n], n.Size, 1, n.Time, nil, nil, randomBase)
			} else {
				entry = fe102(n, id, unique[n], nil, n.Size)
			}
			var chain []byte
			entry, chain = chainFile(entry, n.Ext, randomBase, offset+len(buf)/B, part, rev)
			need(len(buf)+len(chain) <= 192<<20, "UDF 目录过大")
			buf = append(buf, chain...)
		}
		randomTag(entry, h(entry, 0), id, rev)
		copy(buf[(id-offset)*B:], entry)
	})
	buf = append(buf, make([]byte, ((-len(buf)/B)&31)*B)...)
	return buf, nf, nd
}

func (p RandomUDF) writeDescriptors(a *writer, hdr []byte, limit, offset, metaFE, count, bitmapPos, bitmapBytes, nf, nd int) {
	rev := p.Revision
	maps := 1
	if rev >= 0x250 {
		maps = 2
	}
	integrity := a.pos + 16
	area := make([]byte, 64*B)
	for _, i := range []int{0, 32} {
		for j, src := range []int{96, 100, 97, 98, 99, 101} {
			b := area[(i+j)*B:][:512]
			copy(b, hdr[src*B:])
			id := h(b, 0)
			if id != 8 {
				w(b, 16, j+1)
			}
			switch id {
			case 1:
				if rev < 0x200 {
					s(b, 62, 2)
				}
				copy(b[72:200], p.setID[:])
			case 4:
				s(b, 44, rev)
			case 6:
				b[242] = 2
				ad(b[248:], B, offset, maps-1)
				w(b, 264, 6+(maps-1)*64)
				w(b, 268, maps)
				w(b, 432, 16*B)
				w(b, 436, integrity)
				clearBytes(b[446:])
				if maps == 2 {
					b[446], b[447] = 2, 64
					reg(b[450:], "*UDF Metadata Partition")
					s(b, 474, rev)
					s(b, 482, 1)
					w(b, 486, metaFE)
					w(b, 490, metaFE+1)
					w(b, 494, metaFE+2)
					w(b, 498, 32)
					s(b, 502, 32)
					b[504] = 1
				}
				b = b[:446+(maps-1)*64]
			case 5:
				if rev < 0x200 {
					copy(b[25:], "+NSR02")
				}
				w(b, 60, bitmapBytes)
				w(b, 64, bitmapPos)
				w(b, 184, 4)
				w(b, 188, randomBase)
				w(b, 192, limit)
				copy(b[228:], randomMarker)
				w(b, 248, p.Capacity)
				w(b, 252, p.End)
			case 7:
				clearBytes(b[20:])
				b = b[:24]
			}
			randomTag(b, id, a.pos+i+j, rev)
		}
	}
	li := area[16*B:][:126+maps*8]
	stamp(li[16:], time.Now())
	w(li, 28, 1)
	w(li, 40, p.next)
	w(li, 72, maps)
	w(li, 76, 46)
	w(li, 80+4*maps, limit)
	if maps == 2 {
		w(li, 92, count)
	}
	implementation := li[80+8*maps:]
	reg(implementation, "*DiscForge")
	w(implementation, 32, nf)
	w(implementation, 36, nd)
	putRevisions(implementation[40:], rev)
	randomTag(li, 9, integrity, rev)
	randomTag(area[17*B:17*B+512], 8, integrity+1, rev)
	a.put(area)
}
