package mmc

import (
	"crypto/sha256"
	"discforge/internal/buildinfo"
	"fmt"
	"runtime"
	"strings"
)

func (d *Drive) Capacity() (int, error) {
	b := make([]byte, 8)
	if e := d.cmd([]byte{0x25, 0, 0, 0, 0, 0, 0, 0, 0, 0}, b, false); e != nil {
		return 0, e
	}
	if be.Uint32(b[4:]) != B || be.Uint32(b) > 1<<30 {
		return 0, fmt.Errorf("无法确认 2048 字节扇区容量")
	}
	return int(be.Uint32(b)) + 1, nil
}
func (d *Drive) readonly(profile int, reason error) (s Status, e error) {
	end, e := d.Capacity()
	if e != nil || end < 32 {
		return s, fmt.Errorf("无法读取介质：%v，容量：%v", reason, e)
	}
	s = Status{State: 2, Profile: profile, Track: 1, Starts: []int{0}, End: end, ReadOnly: true}
	b := make([]byte, 16*B)
	if _, e = d.ReadAt(b, 16*B); e != nil {
		return s, e
	}
	hash := sha256.New()
	hash.Write(b)
	hash.Write([]byte(fmt.Sprint(end)))
	d.sampleUDF(hash, 0, end, b)
	copy(s.Key[:], hash.Sum(nil))
	return s, nil
}
func (d *Drive) Diagnostics() string {
	var report strings.Builder
	fmt.Fprintf(&report, "DiscForge %s   %s/%s   %s\n", buildinfo.Version, runtime.GOOS, runtime.GOARCH, d.Path)
	b := make([]byte, 36)
	if e := d.cmd([]byte{0x12, 0, 0, 0, 36, 0}, b, false); e == nil {
		fmt.Fprintf(&report, "厂商 %s    型号 %s    固件 %s\n", b[8:16], b[16:32], b[32:36])
	} else {
		fmt.Fprintln(&report, e)
	}
	if s, e := d.Probe(); e == nil {
		fmt.Fprintln(&report, s.Report())
		if e = s.Writable(); e != nil {
			fmt.Fprintln(&report, e)
		}
	} else {
		fmt.Fprintln(&report, e)
	}
	for _, q := range []struct {
		name string
		op   byte
		n    int
	}{{"配置", 0x46, 8}, {"盘片", 0x51, 34}, {"目录", 0x43, 804}, {"格式容量", 0x23, 252}} {
		b, e := d.get(q.op, 0, 0, q.n)
		if e != nil {
			fmt.Fprintln(&report, q.name, e)
			continue
		}
		if len(b) > 64 {
			b = b[:64]
		}
		fmt.Fprintf(&report, "\n%s [%02x]  % x\n", q.name, q.op, b)
	}
	return report.String()
}

// ModelName exposes the standard INQUIRY vendor/product fields only.
func (d *Drive) ModelName() string {
	b := make([]byte, 36)
	if e := d.cmd([]byte{0x12, 0, 0, 0, 36, 0}, b, false); e != nil || b[0]&31 != 5 {
		return ""
	}
	return strings.Join(strings.Fields(strings.Map(func(c rune) rune {
		if c < 32 || c > 126 {
			return ' '
		}
		return c
	}, string(b[8:16])+" "+string(b[16:32]))), " ")
}
