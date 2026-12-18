// Package mmc speaks SCSI Multimedia Commands directly, without a shell.
package mmc

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const B = 2048

var be = binary.BigEndian

type Drive struct {
	File  *os.File
	Path  string
	write bool
	mock  func([]byte, []byte, bool) error
}

func (d *Drive) Close() error {
	if d.File != nil {
		return d.File.Close()
	}
	return nil
}
func (d *Drive) cmd(c, b []byte, out bool) error {
	if d.mock != nil {
		return d.mock(c, b, out)
	}
	return d.send(c, b, out)
}
func (d *Drive) get(op, mode byte, addr, n int) ([]byte, error) {
	c := make([]byte, 10)
	c[0] = op
	c[1] = mode
	be.PutUint32(c[2:], uint32(addr))
	be.PutUint16(c[7:], uint16(n))
	b := make([]byte, n)
	e := d.cmd(c, b, false)
	return b, e
}
func (d *Drive) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := 0
	for len(p) > 0 {
		first := int(off % B)
		count := (len(p) + first + B - 1) / B
		if count > 16 {
			count = 16
		}
		c := make([]byte, 10)
		c[0] = 0x28
		be.PutUint32(c[2:], uint32(off/B))
		be.PutUint16(c[7:], uint16(count))
		b := make([]byte, count*B)
		if e := d.cmd(c, b, false); e != nil {
			return n, e
		}
		l := copy(p, b[first:])
		n += l
		p = p[l:]
		off += int64(l)
	}
	return n, nil
}

type Status struct {
	Profile, State, Session, Track, Start, End, Next, Free int
	Valid, Open                                            bool
	Starts                                                 []int
	Key                                                    [32]byte
}

func (s Status) String() string {
	p := map[int]string{0x1b: "DVD+R", 0x1a: "DVD+RW", 0x11: "DVD-R", 0x13: "DVD-RW", 0x14: "DVD-RW", 8: "CD-ROM", 9: "CD-R", 10: "CD-RW", 0x10: "DVD-ROM", 0x41: "BD-R", 0x43: "BD-RE"}[s.Profile]
	if p == "" {
		p = fmt.Sprintf("MMC %04x", s.Profile)
	}
	return fmt.Sprintf("%s · %s · %d 条已录轨道 · 剩余 %.1f MiB", p, []string{"空白", "可追加", "已封盘", "未知"}[s.State], len(s.Starts), float64(s.Free)/512)
}
func (s Status) Report() string {
	var a []string
	for i, x := range s.Starts {
		a = append(a, fmt.Sprintf("轨道 %d    起点 %d", i+1, x))
	}
	return fmt.Sprintf("%s\n末次会话状态 %d  •  记录末端 %d  •  下一写入位置 %d\n%s", s, s.Session, s.End, s.Next, strings.Join(a, "\n"))
}
func (d *Drive) Probe() (s Status, err error) {
	c, e := d.get(0x46, 0, 0, 8)
	if e != nil {
		return s, e
	}
	s.Profile = int(be.Uint16(c[6:]))
	info, e := d.get(0x51, 0, 0, 34)
	if e != nil {
		return s, e
	}
	s.State = int(info[2] & 3)
	s.Session = int(info[2] >> 2 & 3)
	s.Track = int(info[6]) + 256*int(info[11])
	s.Open = s.Session == 1
	hash := sha256.New()
	hash.Write(info[:16])
	if s.State != 0 {
		toc, e := d.get(0x43, 0, 0, 804)
		if e != nil {
			return s, e
		}
		end := int(be.Uint16(toc)) + 2
		if end > len(toc) || end < 12 {
			return s, fmt.Errorf("TOC 长度异常")
		}
		hash.Write(toc[:end])
		for i := 4; i+8 <= end; i += 8 {
			l := int(be.Uint32(toc[i+4:]))
			if toc[i+2] == 170 {
				s.End = l
			} else {
				s.Starts = append(s.Starts, l)
				s.Start = l
			}
		}
		if s.Profile == 0x1b && len(s.Starts) > 0 {
			if last, e := d.RecordedEnd(len(s.Starts), s.Start); e == nil && last <= s.End {
				s.End = last
			}
		}
		if s.End <= s.Start || len(s.Starts) == 0 {
			return s, fmt.Errorf("未找到完整数据轨道")
		}
		for _, l := range []int{16, s.Start + 16, s.End - 1} {
			b := make([]byte, B)
			if _, e = d.ReadAt(b, int64(l)*B); e != nil {
				return s, e
			}
			hash.Write(b)
		}
	}
	if s.State < 2 {
		track := s.Track
		if s.Profile == 0x1b && !s.Open {
			track = 255
		}
		t, e := d.get(0x52, 1, track, 36)
		if e != nil {
			return s, e
		}
		s.Valid = t[7]&1 != 0 && t[6]&0x40 != 0 && t[5]&0x10 == 0
		if t[2] != 0 && t[2] != 255 && int(t[2]) != s.Track {
			s.Valid = false
		}
		s.Next = int(be.Uint32(t[12:]))
		s.Free = int(be.Uint32(t[16:]))
		hash.Write(t[:20])
	}
	copy(s.Key[:], hash.Sum(nil))
	return s, nil
}
func (s Status) Writable() error {
	if s.Profile != 0x1b || s.State > 1 || s.Open || (s.Session != 0 && s.Session != 3) || !s.Valid || s.State == 0 && s.Next != 0 || s.Next < s.End || s.Next%16 != 0 || s.Track < 1 || s.Track > 254 || s.Free <= 0 || s.Free > 2400000 || s.Next+s.Free > 2400000 {
		return fmt.Errorf("只允许单层 DVD+R 空白盘或有有效空白轨道的可追加盘。请先在原系统正常弹出。%s", s)
	}
	return nil
}
func (d *Drive) Eject() error { return d.cmd([]byte{0x1b, 0, 0, 0, 2, 0}, nil, false) }
func (d *Drive) closeTrack(n int, final bool) error {
	cmd := []byte{0x5b, 0, 1, 0, 0, byte(n), 0, 0, 0, 0}
	if e := d.cmd(cmd, nil, false); e != nil {
		return e
	}
	cmd[2] = 2
	cmd[5] = 0
	if final {
		cmd[2] = 6
	}
	return d.cmd(cmd, nil, false)
}
func (d *Drive) Burn(expect Status, f *os.File, final bool, speed int, progress func(string)) error {
	if !d.write {
		return fmt.Errorf("未独占光驱")
	}
	s, e := d.Probe()
	if e != nil {
		return e
	}
	if e = s.Writable(); e != nil {
		return e
	}
	if s.Key != expect.Key || s.Next != expect.Next {
		return fmt.Errorf("盘片或写入位置已变化")
	}
	stat, e := f.Stat()
	if e != nil {
		return e
	}
	count := int(stat.Size() / B)
	if count < 320 || stat.Size()%(16*B) != 0 || count > s.Free {
		return fmt.Errorf("轨道不完整或空间不足")
	}
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	if speed > 0 {
		c := []byte{0xbb, 0, 255, 255, 0, 0, 0, 0, 0, 0, 0, 0}
		be.PutUint16(c[4:], uint16(speed*1385))
		if e = d.cmd(c, nil, false); e != nil {
			return e
		}
	}
	b := make([]byte, B*16)
	c := []byte{0x2a, 0, 0, 0, 0, 0, 0, 0, 16, 0}
	last := time.Time{}
	for n := 0; n < count; n += 16 {
		if _, e = io.ReadFull(f, b); e != nil {
			return e
		}
		be.PutUint32(c[2:], uint32(s.Next+n))
		if time.Since(last) > time.Second {
			progress(fmt.Sprintf("写入中  %d%%", 100*n/count))
			last = time.Now()
		}
		if e = d.cmd(c, b, true); e != nil {
			return fmt.Errorf("写入扇区 %d 失败，可能已部分写入：%w", s.Next+n, e)
		}
	}
	progress("正在同步缓存和关闭会话，请勿断电")
	if e = d.cmd([]byte{0x35, 0, 0, 0, 0, 0, 0, 0, 0, 0}, nil, false); e != nil {
		return e
	}
	if e = d.closeTrack(s.Track, final); e != nil {
		return e
	}
	progress("会话已关闭，正在逐扇区回读校验")
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	got := make([]byte, len(b))
	for n := 0; n < count; n += 16 {
		if _, e = io.ReadFull(f, b); e != nil {
			return e
		}
		if _, e = d.ReadAt(got, int64(s.Next+n)*B); e != nil {
			return fmt.Errorf("已写入，回读失败：%w", e)
		}
		if !bytes.Equal(b, got) {
			return fmt.Errorf("已写入，回读不匹配：%d", s.Next+n)
		}
		if time.Since(last) > time.Second {
			progress(fmt.Sprintf("回读校验  %d%%", 100*n/count))
			last = time.Now()
		}
	}
	return nil
}

// Maintenance rechecks the exact medium after the confirmation dialog.
func (d *Drive) Maintenance(expect Status, erase bool) error {
	if !d.write {
		return fmt.Errorf("需要独占访问")
	}
	s, e := d.Probe()
	if e != nil {
		return e
	}
	if s.Key != expect.Key || s.Profile != expect.Profile {
		return fmt.Errorf("介质已更换")
	}
	if erase {
		if s.Profile != 0x0a && s.Profile != 0x14 {
			return fmt.Errorf("快速擦除仅限 CD-RW / 顺序 DVD-RW")
		}
		return d.cmd([]byte{0xa1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, nil, false)
	}
	if s.Profile != 0x1b || !s.Open || s.State != 1 || s.Track <= 0 || s.Track > 254 {
		return fmt.Errorf("仅能修复未关闭会话的单层 DVD+R")
	}
	t, e := d.get(0x52, 1, s.Track, 36)
	if e != nil {
		return e
	}
	if t[6]&0x40 != 0 || t[7]&2 == 0 {
		return fmt.Errorf("末轨无有效记录，停止操作")
	}
	return d.closeTrack(s.Track, false)
}

// RecordedEnd returns the first sector after user data, excluding link blocks.
func (d *Drive) RecordedEnd(track, start int) (int, error) {
	t, e := d.get(0x52, 1, track, 36)
	if e != nil {
		return 0, e
	}
	if int(be.Uint32(t[8:])) != start || t[6]&64 != 0 {
		return 0, fmt.Errorf("轨道起点或状态不匹配")
	}
	end := start + int(be.Uint32(t[24:]))
	if t[7]&2 != 0 {
		end = int(be.Uint32(t[28:])) + 1
	}
	if end <= start || end > 1<<30 {
		return 0, fmt.Errorf("无效的末扇区")
	}
	return end, nil
}

// Ready uses TEST UNIT READY, without reading sectors.
func (d *Drive) Ready() error { return d.cmd([]byte{0, 0, 0, 0, 0, 0}, nil, false) }
