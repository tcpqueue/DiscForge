package mmc

import (
	"discforge/internal/buildinfo"
	"fmt"
	"runtime"
	"sort"
	"strings"
)

// Return only explicitly selected fields. Neither raw response payloads nor
// path-bearing OS errors, disc IDs, serial numbers or labels are exported.
func (d *Drive) SanitizedReport() string {
	var out strings.Builder
	fmt.Fprintf(&out, "DiscForge %s  %s/%s\n", buildinfo.Version, runtime.GOOS, runtime.GOARCH)
	if name := d.ModelName(); name != "" {
		fmt.Fprintf(&out, "光驱型号 %s\n", name)
	}
	s, e := d.Probe()
	if e == nil {
		fmt.Fprintf(&out, "介质 %04X  %s\n", s.Profile, s)
	} else {
		fmt.Fprintln(&out, "介质状态不可用")
	}
	fmt.Fprintf(&out, "46h 功能编号（* 当前） %s\n", d.featureList())
	if s.Track > 0 {
		if b, e := d.get(0x52, 1, s.Track, 36); e == nil {
			fmt.Fprintf(&out, "52h 轨道 %d  模式 %X  Damage=%t  NWA有效=%t  剩余扇区=%d\n", b[2], b[5]&15, b[5]&32 != 0, b[7]&1 != 0, be.Uint32(b[16:]))
		} else {
			fmt.Fprintln(&out, "52h 轨道信息不可用")
		}
	} else {
		fmt.Fprintln(&out, "52h 无当前轨道")
	}
	if p, e := d.page(5); e == nil && len(p) >= 5 {
		fmt.Fprintf(&out, "5Ah/05h BUFE=%t  Test Write=%t  写入类型=%x  数据类型=%x\n", p[2]&64 != 0, p[2]&16 != 0, p[2]&15, p[4]&15)
	} else {
		fmt.Fprintln(&out, "5Ah/05h 写入参数不可用")
	}
	fmt.Fprintf(&out, "ACh 写入速度 kB/s %s\nADh MID %s\n", d.speeds(), d.mediaID(s))
	return out.String()
}

const unavailable = "不可用"

func (d *Drive) featureList() string {
	head, e := d.get(0x46, 0, 0, 8)
	if e != nil {
		return unavailable
	}
	size := uint64(be.Uint32(head)) + 4
	if size <= 8 || size > 65535 {
		return unavailable
	}
	b, e := d.get(0x46, 0, 0, int(size))
	if e != nil || uint64(be.Uint32(b))+4 != size {
		return unavailable
	}
	fields := []string{}
	for i := 8; i < len(b); {
		if i+4 > len(b) || i+4+int(b[i+3]) > len(b) {
			return unavailable
		}
		item := fmt.Sprintf("%04X", be.Uint16(b[i:]))
		if b[i+2]&1 != 0 {
			item += "*"
		}
		fields = append(fields, item)
		i += 4 + int(b[i+3])
	}
	return strings.Join(fields, " ")
}
func (d *Drive) speeds() string {
	b := make([]byte, 8+64*16)
	if d.cmd([]byte{0xac, 0, 0, 0, 0, 0, 0, 0, 0, 64, 3, 0}, b, false) != nil {
		return unavailable
	}
	n := int(be.Uint32(b)) + 4
	if n > len(b) || n < 24 || (n-8)%16 != 0 {
		return unavailable
	}
	seen := map[int]bool{}
	var list []int
	for i := 8; i < n; i += 16 {
		v := int(be.Uint32(b[i+12:]))
		if v > 0 && v < 1000000 && !seen[v] {
			list = append(list, v)
			seen[v] = true
		}
	}
	if len(list) == 0 {
		return unavailable
	}
	sort.Ints(list)
	return fmt.Sprint(list)
}

// Media-family offsets follow MMC READ DISC STRUCTURE (also used in
// dvd+rw-mediainfo). Only the pressed manufacturer and media type fields.
func (d *Drive) mediaID(s Status) string {
	var medium, format byte
	switch {
	case s.BluRay():
		medium = 1
	case s.minus() || s.Profile == 0x13:
		format = 14
	case s.plus() || s.Profile == 0x1a || s.Profile == 0x2a:
		format = 17
	default:
		return unavailable
	}
	c := []byte{0xad, medium, 0, 0, 0, 0, 0, format, 0, 4, 0, 0}
	h := make([]byte, 4)
	if d.cmd(c, h, false) != nil {
		return unavailable
	}
	length := int(be.Uint16(h)) + 2
	if length < 4 {
		return unavailable
	}
	if length > 260 {
		length = 260
	}
	b := make([]byte, length)
	be.PutUint16(c[8:], uint16(length))
	if d.cmd(c, b, false) != nil || be.Uint16(b) != be.Uint16(h) {
		return unavailable
	}
	var a, z []byte
	switch {
	case medium == 1 && len(b) >= 113 && string(b[4:6]) == "DI":
		a, z = b[104:110], b[110:113]
	case format == 17 && len(b) >= 34:
		a, z = b[23:31], b[31:34]
	case format == 14 && len(b) >= 35 && b[20] == 3 && b[28] == 4:
		a, z = b[21:27], b[29:35]
	default:
		return unavailable
	}
	for _, q := range [][]byte{a, z} {
		for _, c := range q {
			if c != 0 && (c < 32 || c > 126) {
				return unavailable
			}
		}
	}
	name := strings.Trim(string(a), " \x00")
	if name == "" {
		return unavailable
	}
	return name + "/" + strings.Trim(string(z), " \x00")
}
