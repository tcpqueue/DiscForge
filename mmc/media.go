package mmc

import (
	"bytes"
	"crypto/sha256"
	"discforge/disc"
	"discforge/internal/transfer"
	"encoding/binary"
	"fmt"
	"os"
)

func (s Status) CD() bool    { return s.Profile == 9 || s.Profile == 10 }
func (s Status) minus() bool { return s.Profile == 0x11 || s.Profile == 0x14 || s.Profile == 0x15 }
func (s Status) plus() bool  { return s.Profile == 0x1b || s.Profile == 0x2b }
func (s Status) Random() bool {
	switch s.Profile {
	case 0x12, 0x13, 0x1a, 0x2a, 0x43:
		return true
	}
	return false
}

// writeUnit is one optical speed multiple in user bytes per second.
// Data CDs carry 75 2048-byte sectors/s, excluding raw sector overhead.
func (s Status) writeUnit() int64 {
	switch {
	case s.CD():
		return 75 * B
	case s.BluRay():
		return 4495625
	case s.minus() || s.plus() || s.Random():
		return 1385000
	}
	return 0
}

func (s Status) sequential() bool { return s.CD() || s.minus() || s.plus() || s.Profile == 0x41 }
func (s Status) block() int {
	if s.CD() {
		return 1
	}
	if s.Profile == 0x41 || s.Profile == 0x43 {
		return 32
	}
	return 16
}
func (s Status) BackgroundFormatting() bool {
	return s.Profile == 0x1a && (s.Background == BackgroundPaused || s.Background == BackgroundRunning)
}
func (s Status) CanResumeBackground() bool {
	return s.Profile == 0x1a && s.Background == BackgroundPaused && !s.ReadOnly && s.Key != [32]byte{}
}

// The full medium key includes the changing format status. Only use this
// comparison AFTER a verified restart, never to authorize a write.
func (s Status) sameDVDLayout(q Status) bool {
	if s.Profile != 0x1a || q.Profile != s.Profile || (q.Background != BackgroundComplete && q.Background != BackgroundRunning) || q.Unformatted || q.ReadOnly || q.Open || q.Total < 320 {
		return false
	}
	if s.Unformatted {
		return q.State == 0 && q.Valid
	}
	if s.Total != q.Total || s.State != q.State || s.End != q.End || s.dvdHeader == [32]byte{} || s.dvdHeader != q.dvdHeader {
		return false
	}
	if s.randomUDF != nil {
		return q.randomUDF != nil && s.randomUDF.Key == q.randomUDF.Key
	}
	return q.randomUDF == nil
}
func (s Status) Writable() error {
	if s.CanResumeBackground() {
		return fmt.Errorf("DVD+RW 后台格式化已暂停，请在光驱工具中选择“继续后台格式化”")
	}
	if s.BackgroundFormatting() && s.Background != BackgroundRunning {
		return fmt.Errorf("DVD+RW 后台格式化已暂停，暂时无法写入")
	}
	if s.ReadOnly {
		return fmt.Errorf("只读设备或盘片，请导出或转存")
	}
	if s.Unformatted {
		return fmt.Errorf("此介质尚未格式化，请先在光驱工具中初始化")
	}
	if (!s.sequential() && !s.Random()) || s.State > 1 || s.Open || !s.Valid ||
		s.State == 0 && s.Next != 0 || s.Next < s.End || s.Next%s.block() != 0 || s.Free <= 0 ||
		s.Next+s.Free > 70000000 || s.Profile == 0x1b && s.Next+s.Free > 2400000 ||
		!s.Random() && ((s.Session != 0 && s.Session != 3) || s.Track < 1 || s.Track > 254) {
		return fmt.Errorf("无可确认的写入位置或会话未关闭，请检查盘片。%s", s)
	}
	return nil
}
func (d *Drive) setup(s Status, final bool, speed int) error {
	return d.setupMode(s, final, speed, nil)
}
func (d *Drive) setupMode(s Status, final bool, speed int, trial *trialMode) error {
	if s.Random() && final {
		return fmt.Errorf("可随机写入介质不支持封盘")
	}
	if s.CD() || s.minus() {
		// MODE SENSE(10) with DBD, then MODE SELECT(10) page 05 only.
		b, e := d.modeSense(5, 128)
		if e != nil {
			return e
		}
		i := 8 + int(be.Uint16(b[6:]))
		if i+16 > len(b) || b[i]&0x3f != 5 || b[i+1] < 14 || i+2+int(b[i+1]) > len(b) {
			return fmt.Errorf("驱动器不提供写入参数页")
		}
		selectData := make([]byte, 10+int(b[i+1]))
		p := selectData[8:]
		// Preserve page-specific fields. Override only the recording mode, data layout and packet parameters.
		copy(p, b[i:i+len(p)])
		bufe := p[2] & 0x40
		p[0] = 5
		p[1] = b[i+1]
		p[4] = 8
		if s.CD() {
			p[2] = bufe | 1
			p[3] = 4
			p[5] = 0
			be.PutUint32(p[10:], 0)
			be.PutUint16(p[14:], 150)
		} else {
			p[2] = bufe | 0x20
			p[3] = 0x25
			p[5] = 16
			be.PutUint32(p[10:], 16)
		}
		if !final {
			p[3] |= 0xc0
		}
		if trial != nil {
			trial.selected = true
			p[2] |= 16
		}
		if e = d.cmd([]byte{0x55, 0x10, 0, 0, 0, 0, 0, 0, byte(len(selectData)), 0}, selectData, true); e != nil {
			return e
		}
		t, e := d.get(0x52, 1, s.Track, 36)
		if e != nil {
			return e
		}
		if t[7]&1 == 0 || t[6]&64 == 0 || t[5]&trackDamage != 0 || int(be.Uint32(t[12:])) != s.Next || int(be.Uint32(t[16:])) < s.Free || t[2] != 0 && int(t[2]) != s.Track {
			return fmt.Errorf("写入模式切换后起点变化，请重新读取")
		}
	}
	return d.setSpeed(s, speed)
}

// A drive can acknowledge MODE SELECT without applying the requested
// bits. Verify actual mode before sending data and again before closing.
func (d *Drive) confirmWriteMode(s Status, final bool) error {
	if !s.CD() && !s.minus() {
		return nil
	}
	page, err := d.page(5)
	if err != nil {
		return err
	}
	want := byte(0xc0)
	if final {
		want = 0
	}
	if len(page) < 16 || page[2]&0x10 != 0 || page[3]&0xc0 != want {
		return fmt.Errorf("光驱未确认正式写入和封盘设置")
	}
	return nil
}

func (d *Drive) finish(s Status, final bool) error {
	if s.Random() {
		return nil
	}
	if s.CD() {
		return d.cmd([]byte{0x5b, 0, 2, 0, 0, 0, 0, 0, 0, 0}, nil, false)
	}
	return d.closeTrack(s.Track, final && !s.minus())
}
func (d *Drive) flush() error { return d.cmd([]byte{0x35, 0, 0, 0, 0, 0, 0, 0, 0, 0}, nil, false) }
func (d *Drive) writeBlocks(l int, b []byte) error {
	if !d.canWrite() || l < 0 || len(b)%B != 0 || len(b) == 0 || len(b) > 32*B {
		return fmt.Errorf("写入参数错误")
	}
	c := []byte{0x2a, 0, 0, 0, 0, 0, 0, 0, byte(len(b) / B), 0}
	be.PutUint32(c[2:], uint32(l))
	return d.cmd(c, b, true)
}

var erased = []byte("DiscForge erased v1")

func (d *Drive) randomStatus(s Status, info []byte) (Status, error) {
	f, e := d.get(0x23, 0, 0, 260)
	if e != nil {
		return s, e
	}
	if f[3] < 8 || int(f[3])+4 > len(f) {
		return s, fmt.Errorf("格式容量表不完整")
	}
	hash := sha256.New()
	hash.Write([]byte{byte(s.Profile)})
	// A background format may finish while staging or verifying. Normalize
	// only the two ready states, preserving every other identity bit.
	id := [16]byte(info[:16])
	if s.Profile == 0x1a && s.Background == BackgroundRunning {
		id[7] |= 3
	}
	hash.Write(id[:])
	hash.Write(f)
	if f[8]&3 == 1 {
		s.Unformatted = true
		s.State = 0
		copy(s.Key[:], hash.Sum(nil))
		return s, nil
	}
	if f[8]&3 != 2 {
		return s, fmt.Errorf("没有已格式化的介质")
	}
	cap, e := d.Capacity()
	if e != nil {
		return s, e
	}
	if cap < 320 || cap > 70000000 || cap > int(be.Uint32(f[4:])) {
		return s, fmt.Errorf("介质容量不一致")
	}
	s.Total = cap
	h := make([]byte, 32*B)
	if _, e = d.ReadAt(h, 0); e != nil {
		return s, e
	}
	hash.Write(h)
	if s.Profile == 0x1a {
		s.dvdHeader = sha256.Sum256(h)
	}
	copy(s.Key[:], hash.Sum(nil))
	empty := bytes.Equal(h, make([]byte, len(h)))
	if empty && (s.State == 2 || s.State == 3) && !s.Open && !s.ReadOnly && cap%s.block() == 0 && be.Uint32(f[8:])&0xffffff == B && d.blankCandidate(cap) {
		s.CheckBlank = true
		s.State = 0
	}
	s.Open = false
	if (s.State == 0 && empty) || (bytes.Equal(h[:len(erased)], erased) && bytes.Equal(h[len(erased):], make([]byte, len(h)-len(erased)))) {
		s.State = 0
		s.Valid = true
		s.Free = cap
		return s, nil
	}
	s.Starts = []int{0}
	s.State = 2
	s.End = cap
	desc := h[16*B:]
	if string(desc[1:6]) == "BEA01" {
		p, err := disc.InspectRandomUDF(d, cap)
		if err != nil {
			p, err = disc.InspectForeignUDF(d, cap)
		}
		if err != nil {
			// Unsupported, incomplete or inconsistent layouts stay readable.
			d.sampleUDF(hash, 0, cap, desc)
			copy(s.Key[:], hash.Sum(nil))
			return s, nil
		}
		hash.Write(p.Key[:])
		copy(s.Key[:], hash.Sum(nil))
		s.randomUDF = &p
		s.End, s.Next, s.Free = p.End, p.End, p.Limit()-p.End
		s.State, s.Valid = 1, true
		return s, nil
	}
	if string(desc[:7]) != "\x01CD001\x01" {
		return s, nil
	}
	end := int(binary.LittleEndian.Uint32(desc[80:]))
	if end < 32 || end > cap || end != int(be.Uint32(desc[84:])) {
		return s, nil
	}
	for i := 16; i < 32; i++ {
		id := string(h[B*i+1 : B*i+6])
		if id == "NSR02" || id == "NSR03" {
			return s, nil
		}
	}
	s.End = end
	s.Next = (end + 31) &^ 31
	s.Free = cap - s.Next
	s.Valid = true
	s.State = 1
	return s, nil
}

// Commit only after the new extents were read back. Preserve the system
// area and other sectors. Do not retry if a drive reports a partial write.
func (d *Drive) commitISO(f *os.File, s Status, before os.FileInfo, original, verified []byte) error {
	info, e := f.Stat()
	if e != nil {
		return e
	}
	current := make([]byte, 3*B)
	if _, e = f.ReadAt(current, 16*B); e != nil {
		return e
	}
	if info.Size() != before.Size() || !info.ModTime().Equal(before.ModTime()) || !bytes.Equal(current, verified) ||
		string(current[:7]) != "\x01CD001\x01" {
		return fmt.Errorf("暂存目录已变化，未切换目录")
	}
	again, e := d.Probe()
	if e != nil || !s.sameTarget(again) || again.Writable() != nil {
		return fmt.Errorf("目标光盘已变化，未切换目录")
	}
	b := make([]byte, 32*B)
	if _, e = d.ReadAt(b, 0); e != nil {
		return e
	}
	if !bytes.Equal(b, original) {
		return fmt.Errorf("原目录已变化，停止切换")
	}
	copy(b[16*B:], verified)
	// Overwrite only the packet containing the descriptors.
	start := 16
	if s.block() == 32 {
		start = 0
	}
	if e = d.writeBlocks(start, b[start*B:]); e != nil {
		return e
	}
	if e := d.flush(); e != nil {
		return e
	}
	got := make([]byte, len(b))
	if _, e := d.ReadAt(got, 0); e != nil {
		return e
	}
	if !bytes.Equal(got, b) {
		return fmt.Errorf("目录切换后回读不一致")
	}
	return nil
}
func (d *Drive) Initialize(expect Status, progress func(string)) error {
	if progress == nil {
		progress = func(string) {}
	}
	if !d.canWrite() || !expect.Random() {
		return fmt.Errorf("未取得可擦写盘独占访问权")
	}
	s, e := d.Probe()
	if e != nil {
		return e
	}
	if s.Key != expect.Key || s.Profile != expect.Profile || s.Background != expect.Background || s.ReadOnly {
		return fmt.Errorf("介质发生变化或只读")
	}
	if s.Unformatted || s.BackgroundFormatting() {
		return d.format(s, progress)
	}
	if s.Total < 320 || s.Total%s.block() != 0 {
		return fmt.Errorf("容量未对齐")
	}
	buf := make([]byte, 32*B)
	last := transfer.Sampler{}
	if e = d.enter(transfer.Writing); e != nil {
		return e
	}
	d.transfer("正在清空光盘", 0, s.Total, &last, progress, 0)
	// Preserve the first packet until the rest of the medium is durable.
	step := 32
	if d.maxTransfer != 0 && d.maxTransfer < 32*B {
		step = s.block()
		if d.maxTransfer < step*B {
			return fmt.Errorf("单次传输不足一个记录块")
		}
	}
	write := func(start, end int) error {
		for i := start; i < end; {
			if start >= 32 {
				if e := d.checkpoint(i != 32); e != nil {
					return e
				}
			}
			cnt := step
			if cnt > end-i {
				cnt = end - i
			}
			if i == 0 {
				copy(buf, erased)
			}
			if e := d.writeBlocks(i, buf[:cnt*B]); e != nil {
				return e
			}
			if i == 0 {
				for k := range erased {
					buf[k] = 0
				}
			}
			i += cnt
			done := i - 32
			if start == 0 {
				done = s.Total
			} else if start < 32 {
				done = s.Total - 32 + i - start
			}
			d.transfer("正在清空光盘", done, s.Total, &last, progress, 0)
		}
		return nil
	}
	if e = write(32, s.Total); e != nil {
		return e
	}
	if e = d.flush(); e != nil {
		return e
	}
	if e = d.enter(transfer.Finalizing); e != nil {
		return fmt.Errorf("介质已部分清空，未写入空白标记：%w", e)
	}
	if step < 32 {
		// The erase marker at LBA zero is always the final packet.
		if e = write(step, 32); e != nil {
			return e
		}
		if e = d.flush(); e != nil {
			return e
		}
	}
	if e = write(0, step); e != nil {
		return e
	}
	progress("正在同步并检查空白盘")
	if e = d.flush(); e != nil {
		return e
	}
	q, e := d.Probe()
	if e != nil {
		return e
	}
	if q.State != 0 || !q.Valid {
		return fmt.Errorf("未能确认清空后的目录")
	}
	return nil
}
