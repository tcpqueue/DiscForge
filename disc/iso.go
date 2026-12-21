package disc

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

func both(b []byte, i, n int) { w(b, i, n); be.PutUint32(b[i+4:], uint32(n)) }
func dual(b []byte, i, n int) { s(b, i, n); be.PutUint16(b[i+2:], uint16(n)) }

const ISORecordingFormat = "ISO9660 + Joliet + Rock Ridge"

type tree struct {
	planned        map[*Node][]Extent
	j              bool
	dirs           []*Node
	idx, loc, size map[*Node]int
	tab            [2]int
	length         int
	ce             int
	extra          []byte
}

func (t *tree) name(n *Node) []byte {
	if t.j {
		if escapeVersion(n.Name, n.Dir) {
			need(jolietBytes(n.Name, n.Dir) <= maxJolietBytes, "带版本后缀的 Joliet 文件名过长")
			return wide(n.Name + ";1")
		}
		return wide(n.Name)
	}
	id := t.idx[n]
	if n.Dir {
		return []byte(fmt.Sprintf("D%07d", id))
	}
	return []byte(fmt.Sprintf("F%07d.DAT;1", id))
}
func (t *tree) table(order binary.ByteOrder) []byte {
	var b []byte
	for _, d := range t.dirs {
		a := t.name(d)
		if d.parent == d {
			a = []byte{0}
		}
		r := make([]byte, 8+(len(a)+1)&^1)
		r[0] = byte(len(a))
		order.PutUint32(r[2:], uint32(t.loc[d]))
		order.PutUint16(r[6:], uint16(t.idx[d.parent]))
		copy(r[8:], a)
		b = append(b, r...)
	}
	return b
}
func (t *tree) rec(d *Node, name []byte, x Extent, more, rr bool) []byte {
	b := make([]byte, 33+len(name)+(1-len(name)%2))
	if d.Dir {
		x = Extent{t.loc[d], t.size[d]}
		b[25] = 2
	}
	if more {
		b[25] |= 128
	}
	both(b, 2, x.LBA)
	both(b, 10, x.Size)
	if !d.Time.IsZero() {
		tm := d.Time.UTC()
		need(tm.Year() >= 1900 && tm.Year() <= 2155, "ISO9660 修改时间超出可记录范围："+d.Name)
		copy(b[18:], []byte{byte(tm.Year() - 1900), byte(tm.Month()), byte(tm.Day()), byte(tm.Hour()), byte(tm.Minute()), byte(tm.Second()), 0})
	}
	dual(b, 28, 1)
	b[32] = byte(len(name))
	copy(b[33:], name)
	if rr && !t.j {
		if name[0] == 0 && d == d.parent {
			b = append(b, 'S', 'P', 7, 1, 190, 239, 0)
			b = append(b, []byte("ER\x12\x01\x0a\x00\x00\x01RRIP_1991A")...)
		}
		px := make([]byte, 36)
		copy(px, "PX\x24\x01")
		mode := 0100644
		links := 1
		if d.Dir {
			mode = 040755
			links = 2
			for _, k := range d.Kids {
				if k.Dir {
					links++
				}
			}
		}
		both(px, 4, mode)
		both(px, 12, links)
		b = append(b, px...)
		if name[0] > 1 {
			nm := []byte{}
			str := d.Name
			for len(str) > 250 {
				nm = append(nm, 'N', 'M', 255, 1, 1)
				nm = append(nm, str[:250]...)
				str = str[250:]
			}
			nm = append(nm, 'N', 'M', byte(len(str)+5), 1, 0)
			nm = append(nm, str...)
			if len(nm)+len(b) > 254 {
				ce := make([]byte, 28)
				copy(ce, "CE\x1c\x01")
				off := len(t.extra) % B
				if off+len(nm) > B {
					t.extra = append(t.extra, make([]byte, B-off)...)
					off = 0
				}
				both(ce, 4, t.ce+len(t.extra)/B)
				both(ce, 12, off)
				both(ce, 20, len(nm))
				t.extra = append(t.extra, nm...)
				b = append(b, ce...)
			} else {
				b = append(b, nm...)
			}
		}
	}
	if len(b)%2 != 0 {
		b = append(b, 0)
	}
	need(len(b) <= 254, "目录记录超长")
	b[0] = byte(len(b))
	return b
}
func (t *tree) dir(d *Node) []byte {
	var b []byte
	add := func(r []byte) {
		if len(b)%B+len(r) > B {
			b = append(b, make([]byte, B-len(b)%B)...)
		}
		b = append(b, r...)
	}
	add(t.rec(d, []byte{0}, Extent{}, false, true))
	add(t.rec(d.parent, []byte{1}, Extent{}, false, true))
	kids := append([]*Node{}, d.Kids...)
	sort.Slice(kids, func(i, j int) bool { return bytes.Compare(t.name(kids[i]), t.name(kids[j])) < 0 })
	for _, k := range kids {
		xs := k.Ext
		if x, ok := t.planned[k]; ok {
			xs = x
		}
		if len(xs) == 0 {
			xs = []Extent{{}}
		}
		for i, x := range xs {
			add(t.rec(k, t.name(k), x, i < len(xs)-1, true))
		}
	}
	return b
}
func (t *tree) desc(label string, end int) []byte {
	b := make([]byte, B)
	copy(b, "\x01CD001\x01")
	for _, p := range [][2]int{{8, 72}, {190, 813}} {
		for i := p[0]; i < p[1]; i++ {
			b[i] = ' '
		}
	}
	copy(b[8:], "DISCFORGE")
	if t.j {
		b[0] = 2
		copy(b[88:], "%/E")
		copy(b[40:], wide(label + strings.Repeat(" ", 16))[:32])
	} else {
		for i, c := range []rune(strings.ToUpper(label)) {
			if i >= 32 {
				break
			}
			if c > 127 {
				c = '_'
			}
			b[40+i] = byte(c)
		}
	}
	both(b, 80, end)
	dual(b, 120, 1)
	dual(b, 124, 1)
	dual(b, 128, B)
	both(b, 132, t.length)
	w(b, 140, t.tab[0])
	be.PutUint32(b[148:], uint32(t.tab[1]))
	copy(b[156:], t.rec(t.dirs[0], []byte{0}, Extent{}, false, false))
	for _, p := range []int{813, 830, 847, 864} {
		copy(b[p:], "0000000000000000")
		if p < 847 {
			copy(b[p:], time.Now().UTC().Format("20060102150405")+"00")
		}
	}
	b[881] = 1
	return b
}
func (a *writer) iso(v *Volume) {
	start := a.pos
	pos := start + 19
	var trees []*tree
	planned := map[*Node][]Extent{}
	v.Root.Walk(func(n *Node) {
		if n.needsData() {
			planned[n] = make([]Extent, (int64(n.Size)+0x3ffff7ff)/0x3ffff800)
		}
	})
	for _, j := range []bool{false, true} {
		t := &tree{planned: planned, j: j, dirs: []*Node{v.Root}, idx: map[*Node]int{v.Root: 1}, loc: map[*Node]int{}, size: map[*Node]int{}}
		id := 0
		for i := 0; i < len(t.dirs); i++ {
			kids := t.dirs[i].Kids
			if j {
				kids = append([]*Node(nil), kids...)
				sort.Slice(kids, func(x, y int) bool { return bytes.Compare(t.name(kids[x]), t.name(kids[y])) < 0 })
			}
			for _, k := range kids {
				if k.Dir {
					t.dirs = append(t.dirs, k)
					t.idx[k] = len(t.dirs)
				} else {
					id++
					t.idx[k] = id
				}
			}
		}
		need(len(t.dirs) < 65536, "目录过多")
		t.length = len(t.table(le))
		for i := range t.tab {
			t.tab[i] = pos
			pos += blocks(t.length)
		}
		for _, d := range t.dirs {
			t.loc[d] = pos
			t.size[d] = blocks(len(t.dir(d))) * B
			pos += t.size[d] / B
		}
		t.ce = pos
		pos += blocks(len(t.extra))
		t.extra = nil
		trees = append(trees, t)
	}
	// A dry layout avoids buffering payloads or requiring a seekable burner.
	end := pos
	v.Root.Walk(func(n *Node) {
		if n.needsData() {
			left := n.Size
			for i := range planned[n] {
				l := left
				if l > 0x3ffff800 {
					l = 0x3ffff800
				}
				planned[n][i] = Extent{end, l}
				end += blocks(l)
				left -= l
			}
		}
	})
	end = start + ((end - start + 31) &^ 31)
	if end < start+320 {
		end = start + 320
	}
	a.put(make([]byte, 16*B))
	for _, t := range trees {
		a.put(t.desc(v.Label, end))
	}
	a.put([]byte("\xffCD001\x01"))
	for _, t := range trees {
		a.put(t.table(le))
		a.put(t.table(be))
		for _, d := range t.dirs {
			need(a.pos == t.loc[d], "目录定位错误")
			a.put(t.dir(d))
		}
		a.put(t.extra)
	}
	need(a.pos == pos, "ISO 布局错误")
	a.files(v)
	a.put(make([]byte, (end-a.pos)*B))
}
func rrInfo(r io.ReaderAt, tail []byte, depth int, budget *int, modified *time.Time, end int, nameDone *bool) string {
	need(depth <= 4, "Rock Ridge 目录引用超深")
	var a string
	var ceLBA, ceOff, ceSize int
	for len(tail) >= 4 {
		n := int(tail[2])
		if n < 4 || n > len(tail) {
			break
		}
		switch string(tail[:2]) {
		case "NM":
			if !*nameDone && n >= 5 && tail[4]&6 == 0 {
				need(len(a)+n-5 <= 1024, "Rock Ridge 文件名过长")
				a += string(tail[5:n])
				*nameDone = tail[4]&1 == 0
			}
		case "TF":
			if ts := rrModified(tail[:n]); !ts.IsZero() {
				*modified = ts
			}
		case "CE":
			if n >= 28 {
				off, size := u(tail, 12), u(tail, 20)
				*budget -= off + size + 64
				need(off < B && size > 0 && size <= 65536 && *budget >= 0, "目录延续区异常")
				lba := u(tail, 4)
				need(lba >= 0 && lba <= end-blocks(off+size), "目录延续区超出卷范围")
				need(ceSize == 0, "重复的 Rock Ridge 延续区")
				ceLBA, ceOff, ceSize = lba, off, size
			}
		case "ST":
			tail = nil
			continue
		}
		tail = tail[n:]
	}
	if ceSize != 0 {
		a += rrInfo(r, read(r, ceLBA, ceOff+ceSize)[ceOff:], depth+1, budget, modified, end, nameDone)
		need(len(a) <= 1024, "Rock Ridge 文件名过长")
	}
	return a
}
func OpenISO(r io.ReaderAt, start int) (*Volume, error) { return OpenISOAt(r, start, 1<<31-1) }

// OpenISOAt bounds descriptor and directory reads to the selected track's
// upper limit. Multi-session files may still refer to earlier extents.
func OpenISOAt(r io.ReaderAt, start, end int) (*Volume, error) { return openISO(r, start, end, nil) }

// OpenRockRidge reads primary directory records first, falling back to
// Joliet when the primary tree has no alternate Rock Ridge names.
func OpenRockRidge(r io.ReaderAt, start int) (*Volume, error) {
	return OpenRockRidgeAt(r, start, 1<<31-1)
}
func OpenRockRidgeAt(r io.ReaderAt, start, end int) (*Volume, error) {
	found := false
	v, e := openISO(r, start, end, &found)
	if e == nil && found {
		return v, nil
	}
	return OpenISOAt(r, start, end)
}
func openISO(r io.ReaderAt, start, end int, rr *bool) (v *Volume, err error) {
	defer classifyParse(&err)
	defer caught(&err)
	need(start >= 0 && end > 0 && end <= 1<<31-1 && start <= end-17, "ISO 会话记录范围异常")
	v = New("ISO", "")
	v.R = r
	v.Start = start
	var desc, primary []byte
	j := false
	for i := 16; i < 80 && start+i < end; i++ {
		b := read(r, start+i, B)
		if string(b[1:6]) != "CD001" || b[0] == 255 {
			break
		}
		if b[0] == 1 && primary == nil {
			primary = b
			desc = b
		}
		if b[0] == 2 && string(b[88:90]) == "%/" && (b[90] == '@' || b[90] == 'C' || b[90] == 'E') && h(b, 128) == B {
			v.joliet = true
			if rr == nil {
				desc = b
				j = true
			}
			if primary != nil {
				break
			}
		}
	}
	need(desc != nil && h(desc, 128) == B, "无有效 ISO9660 目录")
	v.Label = strings.TrimSpace(string(desc[40:72]))
	if j {
		v.Label = strings.TrimSpace(text(desc[40:72]))
	}
	v.Root.Time = isoTime(desc[174:181])
	v.End = u(desc, 80)
	if v.End <= start {
		v.End += start
	}
	need(v.End >= start+17 && v.End <= end, "ISO 卷长度异常")
	v.rockRidge = detectRockRidge(r, primary, v.End)
	seen := map[int]bool{}
	budget := 128 << 20
	var walk func(*Node, int, int, int)
	walk = func(d *Node, l, size, depth int) {
		budget -= size
		need(size > 0 && l+blocks(size) <= v.End, "ISO 目录超出卷范围")
		need(depth < 100 && !seen[l] && budget >= 0, "目录循环或过大")
		seen[l] = true
		b := read(r, l, size)
		var last *Node
		for p := 0; p < len(b); {
			n := int(b[p])
			if n == 0 {
				p += B - p%B
				continue
			}
			need(n >= 34 && n <= len(b)-p && n <= B-p%B, "ISO 目录记录长度无效")
			q := b[p : p+n]
			p += n
			z := int(q[32])
			need(z > 0 && 33+z+(1-z%2) <= n, "ISO 文件名越界")
			name := q[33 : 33+z]
			if z == 1 && name[0] < 2 {
				continue
			}
			a := string(name)
			modified := isoTime(q[18:25])
			if j {
				a = text(name)
				if q[25]&2 == 0 {
					a = strings.TrimSuffix(a, ";1")
				}
			} else {
				if long := rrInfo(r, q[33+z+(1-z%2):], 0, &budget, &modified, v.End, new(bool)); long != "" {
					a = long
					v.rockRidge = true
					if rr != nil {
						*rr = true
					}
				} else if q[25]&2 == 0 && strings.HasSuffix(a, ";1") {
					a = strings.TrimSuffix(strings.TrimSuffix(a, ";1"), ".")
				}
			}
			budget -= 256 + len(a)
			need(budget >= 0 && (u(q, 10) == 0 || u(q, 2)+blocks(u(q, 10)) <= v.End), "ISO 文件区域越界或目录过大")
			k := &Node{Name: a, Dir: q[25]&2 != 0, Time: modified}
			if last != nil {
				need(last.Name == a && !k.Dir, "分段文件记录不连续")
				k = last
			} else {
				d.Kids = append(d.Kids, k)
			}
			last = nil
			if k.Dir {
				walk(k, u(q, 2), u(q, 10), depth+1)
			} else {
				k.Ext = append(k.Ext, Extent{u(q, 2), u(q, 10)})
				k.Size += u(q, 10)
				if q[25]&128 != 0 {
					last = k
				}
			}
		}
		need(last == nil, "文件记录不完整")
	}
	walk(v.Root, u(desc, 158), u(desc, 166), 0)
	return
}

// Joliet and Rock Ridge use different directory trees. Check the primary
// root's SUSP records even when the displayed file names come from Joliet.
// A missing or unreadable optional extension must not hide a valid volume.
func detectRockRidge(r io.ReaderAt, p []byte, end int) bool {
	if p == nil || h(p, 128) != B || p[156] < 34 || u(p, 166) < 41 {
		return false
	}
	root := u(p, 158)
	if root <= 0 || root >= end {
		return false
	}
	var sector [B]byte
	if n, e := r.ReadAt(sector[:], int64(root)*B); e != nil || n != B {
		return false
	}
	n := int(sector[0])
	if n < 41 || sector[32] != 1 || sector[33] != 0 {
		return false
	}
	tail := sector[34:n]
	if !bytes.HasPrefix(tail, []byte{'S', 'P', 7, 1, 190, 239}) {
		return false
	}
	for depth := 0; depth <= 4; depth++ {
		var ce []byte
		for len(tail) >= 4 {
			size := int(tail[2])
			if size < 4 || size > len(tail) || tail[3] != 1 {
				return false
			}
			b := tail[:size]
			switch string(b[:2]) {
			case "ER":
				if size >= 8 && 8+int(b[4]) <= size {
					id := string(b[8 : 8+int(b[4])])
					if id == "RRIP_1991A" || id == "IEEE_P1282" || id == "IEEE_1282" {
						return true
					}
				}
			case "RR":
				if size == 5 {
					return true
				}
			case "PX":
				if size == 36 || size == 44 {
					return true
				}
			case "ST":
				tail = nil
				continue
			case "CE":
				if size == 28 {
					ce = b
				}
			}
			tail = tail[size:]
		}
		if ce == nil || depth == 4 {
			return false
		}
		at, off, count := u(ce, 4), u(ce, 12), u(ce, 20)
		if off >= B || count <= 0 || count > 65536 || at > end-blocks(off+count) {
			return false
		}
		tail = make([]byte, count)
		if n, e := r.ReadAt(tail, int64(at)*B+int64(off)); e != nil || n != len(tail) {
			return false
		}
	}
	return false
}
