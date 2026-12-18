// Package mmc speaks SCSI Multimedia Commands directly, without a shell.
package mmc

import (
	"bytes"
	"crypto/sha256"
	"discforge/disc"
	"encoding/binary"
	"fmt"
	"hash"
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
	// Optional byte counters. The string callback remains available to CLI clients.
	Progress func(stage string, done, total int64)
	mock     func([]byte, []byte, bool) error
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

// Allow variable-length status replies, but never use an absent field
// as a zero. Sector reads and every outgoing transfer must be complete.
func checkTransfer(op byte, b []byte, n int, out bool) error {
	min := len(b)
	if !out {
		switch op {
		case 0x46:
			min = 8
		case 0x51:
			min = 12
		case 0x52:
			min = 32
		case 0x43:
			min = 4
		case 0x23:
			min = 4
		case 0x5a:
			min = 8
		}
	}
	if n < min || n > len(b) {
		return fmt.Errorf("光驱命令 %02X 数据长度异常，收到 %d 字节，至少需要 %d 字节", op, n, min)
	}
	if out {
		return nil
	}
	switch op {
	case 0x51, 0x52:
		if int(be.Uint16(b))+2 < min {
			return fmt.Errorf("光驱声明的状态数据过短")
		}
	case 0x46:
		if be.Uint32(b) < 4 {
			return fmt.Errorf("光驱声明的功能数据过短")
		}
		if len(b) > 8 && be.Uint32(b) > 4 && n < 12 {
			return fmt.Errorf("光驱功能描述符被截断")
		}
	case 0x23:
		if int(b[3])+4 > n {
			return fmt.Errorf("格式容量表被截断")
		}
	case 0x43:
		if int(be.Uint16(b))+2 > n {
			return fmt.Errorf("轨道表被截断")
		}
	case 0x5a:
		i := 8 + int(be.Uint16(b[6:]))
		if i+2 > n || i+2+int(b[i+1]) > n {
			return fmt.Errorf("写入参数页被截断")
		}
	}
	return nil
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
	if off < 0 || off > (1<<32)*B-int64(len(p)) {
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
	randomUDF                                              *disc.RandomUDF
	Unformatted                                            bool
	Total                                                  int
	ReadOnly                                               bool
	Profile, State, Session, Track, Start, End, Next, Free int
	Valid, Open                                            bool
	Starts                                                 []int
	Key                                                    [32]byte
}

func (s Status) String() string {
	p := map[int]string{0x12: "DVD-RAM", 0x15: "DVD-R DL", 0x2b: "DVD+R DL", 0x1b: "DVD+R", 0x1a: "DVD+RW", 0x2a: "DVD+RW DL", 0x11: "DVD-R", 0x13: "DVD-RW", 0x14: "DVD-RW", 8: "CD-ROM", 9: "CD-R", 10: "CD-RW", 0x10: "DVD-ROM", 0x41: "BD-R", 0x43: "BD-RE"}[s.Profile]
	if p == "" {
		p = fmt.Sprintf("MMC %04x", s.Profile)
	}
	if s.Unformatted {
		return p + " · 尚未格式化"
	}
	state := []string{"空白", "可追加", "已封盘", "未知"}[s.State]
	if s.Random() && s.State == 2 {
		state = "仅可读取"
	}
	return fmt.Sprintf("%s · %s · %d 条已录轨道 · 剩余 %.1f MiB", p, state, len(s.Starts), float64(s.Free)/512)
}
func (s Status) Report() string {
	var a []string
	for i, x := range s.Starts {
		a = append(a, fmt.Sprintf("轨道 %d    起点 %d", i+1, x))
	}
	return fmt.Sprintf("%s\n末次会话状态 %d  •  记录末端 %d  •  下一写入位置 %d\n%s", s, s.Session, s.End, s.Next, strings.Join(a, "\n"))
}

// A UDF volume recognition sequence and end anchor can be identical
// across unrelated discs of the same size. Sample the primary descriptor
// (including the volume set identifier) as well. Missing or unreadable
// optional samples must not prevent recovery of a damaged disc.
func (d *Drive) sampleUDF(h hash.Hash, start, end int, first []byte) {
	if end <= start+256 || string(first[1:6]) != "BEA01" {
		return
	}
	buf := make([]byte, B)
	if _, e := d.ReadAt(buf, int64(start+256)*B); e != nil || binary.LittleEndian.Uint16(buf) != 2 {
		return
	}
	lba := int(binary.LittleEndian.Uint32(buf[20:]))
	if lba <= start || lba >= end {
		return
	}
	if _, e := d.ReadAt(buf, int64(lba)*B); e == nil && binary.LittleEndian.Uint16(buf) == 1 {
		h.Write(buf)
	}
}

func (d *Drive) Probe() (s Status, err error) {
	c, e := d.get(0x46, 0, 0, 8)
	if e != nil {
		return d.readonly(0, e)
	}
	s.Profile = int(be.Uint16(c[6:]))
	info, e := d.get(0x51, 0, 0, 34)
	if e != nil {
		return d.readonly(s.Profile, e)
	}
	s.State = int(info[2] & 3)
	s.Session = int(info[2] >> 2 & 3)
	s.Track = int(info[6]) + 256*int(info[11])
	s.Open = s.Session == 1
	hash := sha256.New()
	hash.Write(info[:16])
	hash.Write(c[6:8])
	if s.Random() && info[2]&16 != 0 {
		return d.randomStatus(s, info)
	}
	if s.Random() {
		s.ReadOnly = true
	}
	if s.State != 0 {
		toc, e := d.get(0x43, 0, 0, 804)
		if s.Open && s.sequential() && (e != nil || be.Uint16(toc) < 18) {
			return d.openTrackStatus(s, info)
		}
		if e != nil {
			return s, e
		}
		end := int(be.Uint16(toc)) + 2
		if end > len(toc) || end < 12 || (end-4)%8 != 0 {
			return s, fmt.Errorf("TOC 长度异常")
		}
		hash.Write(toc[:end])
		for i := 4; i+8 <= end; i += 8 {
			l := int(be.Uint32(toc[i+4:]))
			if toc[i+2] == 170 {
				if i+8 != end {
					return s, fmt.Errorf("轨道表结束位置异常")
				}
				s.End = l
			} else {
				if len(s.Starts) > 0 && l <= s.Start {
					return s, fmt.Errorf("轨道起点顺序异常")
				}
				s.Starts = append(s.Starts, l)
				s.Start = l
			}
		}
		// Some read-only virtual DVDs return the last LBA in the TOC
		// instead of the first sector after it. Never infer a write address.
		if s.Profile == 0x10 && s.State == 2 && s.End > s.Start {
			if blocks, err := d.Capacity(); err == nil && blocks == s.End+1 {
				s.End = blocks
			}
		}
		if s.sequential() && len(s.Starts) > 0 {
			if last, e := d.RecordedEnd(len(s.Starts), s.Start); e == nil && last <= s.End {
				s.End = last
			}
		}
		if s.End <= s.Start || len(s.Starts) == 0 {
			if s.Open && s.sequential() {
				return d.openTrackStatus(s, info)
			}
			return s, fmt.Errorf("未找到完整数据轨道")
		}
		b := make([]byte, B)
		prev := -1
		for _, l := range []int{16, s.Start + 16, s.End - 1} {
			if l == prev {
				hash.Write(b)
				continue
			} // preserve the medium fingerprint
			prev = l
			if _, e = d.ReadAt(b, int64(l)*B); e != nil {
				if s.Open && s.sequential() {
					return d.openTrackStatus(s, info)
				}
				return s, e
			}
			hash.Write(b)
			if l == 16 || l == s.Start+16 {
				d.sampleUDF(hash, l-16, s.End, b)
			}
		}
	}
	if s.State < 2 {
		track := s.Track
		if (s.plus() || s.Profile == 0x41) && !s.Open {
			track = 255
		}
		t, e := d.get(0x52, 1, track, 36)
		if e != nil {
			return s, e
		}
		s.Valid = t[7]&1 != 0 && t[6]&0x40 != 0 && t[5]&0x10 == 0
		if track == 255 && t[2] > 0 && t[2] < 255 && int(t[2]) == s.Track+1 {
			s.Track++
		}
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
func (d *Drive) transfer(stage string, blocks, total int, last *time.Time, status func(string)) {
	if d.Progress != nil {
		d.Progress(stage, int64(blocks)*B, int64(total)*B)
	} else if status != nil && (blocks == total || time.Since(*last) >= time.Second) {
		status(fmt.Sprintf("%s  %d%%", stage, 100*blocks/total))
		*last = time.Now()
	}
}

func (d *Drive) Burn(expect Status, f *os.File, final bool, speed int, progress func(string)) error {
	return d.BurnVerified(expect, f, final, speed, true, progress)
}
func (d *Drive) BurnVerified(expect Status, f *os.File, final bool, speed int, verify bool, progress func(string)) error {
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
	if s.randomUDF != nil || !s.sameTarget(expect) {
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
	if e = d.setup(s, final, speed); e != nil {
		return e
	}
	if s.Random() {
		b := make([]byte, 7)
		if _, e = f.ReadAt(b, 16*B); e != nil || string(b) != "\x01CD001\x01" {
			return fmt.Errorf("可擦写盘的 UDF 写入需要可验证的目录更新计划")
		}
	}
	blocks := 16
	if s.block() > blocks {
		blocks = s.block()
	}
	if count%blocks != 0 {
		return fmt.Errorf("数据长度不符合光驱块大小")
	}
	b := make([]byte, B*blocks)
	last := time.Time{}
	d.transfer("正在写入光盘", 0, count, &last, progress)
	for n := 0; n < count; n += blocks {
		if _, e = io.ReadFull(f, b); e != nil {
			return e
		}

		if e = d.writeBlocks(s.Next+n, b); e != nil {
			return fmt.Errorf("写入扇区 %d 失败，可能已部分写入：%w", s.Next+n, e)
		}
		d.transfer("正在写入光盘", n+blocks, count, &last, progress)
	}
	progress("正在同步光驱缓存，请勿断电")
	if e = d.cmd([]byte{0x35, 0, 0, 0, 0, 0, 0, 0, 0, 0}, nil, false); e != nil {
		return e
	}
	if !s.Random() {
		progress("正在关闭会话，请勿断电")
	}
	if e = d.finish(s, final); e != nil {
		return e
	}
	if !verify && !s.Random() {
		return nil
	}
	last = time.Time{}
	d.transfer("正在回读校验光盘", 0, count, &last, progress)
	if _, e = f.Seek(0, 0); e != nil {
		return e
	}
	got := make([]byte, len(b))
	for n := 0; n < count; n += blocks {
		if _, e = io.ReadFull(f, b); e != nil {
			return e
		}
		if _, e = d.ReadAt(got, int64(s.Next+n)*B); e != nil {
			return fmt.Errorf("已写入，回读失败：%w", e)
		}
		if !bytes.Equal(b, got) {
			return fmt.Errorf("已写入，回读不匹配：%d", s.Next+n)
		}
		d.transfer("正在回读校验光盘", n+blocks, count, &last, progress)
	}
	if s.Random() && s.Next > 0 {
		progress("校验完成，切换 ISO 目录")
		return d.commitISO(f)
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
	if s.ReadOnly || s.Key != expect.Key || s.Profile != expect.Profile {
		return fmt.Errorf("介质已更换")
	}
	if erase {
		if s.Profile != 0x0a && s.Profile != 0x14 {
			return fmt.Errorf("快速擦除仅限 CD-RW / 顺序 DVD-RW")
		}
		return d.cmd([]byte{0xa1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, nil, false)
	}
	if !s.sequential() || !s.Open || s.State != 1 || s.Track <= 0 || s.Track > 254 {
		return fmt.Errorf("只能修复具有有效末轨的未关闭会话")
	}
	t, e := d.get(0x52, 1, s.Track, 36)
	if e != nil {
		return e
	}
	if int(t[2]) != s.Track || t[6]&0x40 != 0 || t[7]&2 == 0 || t[5]&16 != 0 || be.Uint32(t[28:]) <= be.Uint32(t[8:]) {
		return fmt.Errorf("末轨无有效记录，停止操作")
	}
	return d.finish(s, false)
}

// RecordedEnd returns the first sector after user data, excluding link blocks.
func (d *Drive) RecordedEnd(track, start int) (int, error) {
	t, e := d.get(0x52, 1, track, 36)
	if e != nil {
		return 0, e
	}
	if (int(t[2]) != 0 && int(t[2]) != track) || int(be.Uint32(t[8:])) != start || t[6]&64 != 0 {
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

func (d *Drive) openTrackStatus(s Status, info []byte) (Status, error) {
	if s.Track < 1 || s.Track > 254 || s.State != 1 {
		return s, fmt.Errorf("没有可检查的末轨")
	}
	b, e := d.get(0x52, 1, s.Track, 36)
	if e != nil {
		return s, e
	}
	if int(b[2]) != s.Track || b[7]&2 == 0 || b[6]&64 != 0 || b[5]&16 != 0 {
		return s, fmt.Errorf("末次轨道不完整或已损坏，无法确认可修复状态")
	}
	s.Start = int(be.Uint32(b[8:]))
	s.End = int(be.Uint32(b[28:])) + 1
	if s.End <= s.Start || s.End > 70000000 {
		return s, fmt.Errorf("记录范围不可信")
	}
	s.Starts = []int{s.Start}
	s.Valid = false
	s.Next = int(be.Uint32(b[12:]))
	s.Free = int(be.Uint32(b[16:]))
	s.Key = sha256.Sum256(append(append([]byte{byte(s.Profile)}, info...), b...))
	return s, nil
}
