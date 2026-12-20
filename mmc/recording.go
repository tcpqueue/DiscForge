package mmc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"discforge/internal/transfer"
	"fmt"
	"io"
	"os"

	"discforge/disc"
)

// A recording keeps its medium, geometry, layout and close policy together.
// Never infer an update procedure from arbitrary sectors in a caller's file.
type Recording struct {
	target   Status
	stage    *os.File
	staged   os.FileInfo
	final    bool
	revision int
	plan     *disc.RandomUDF
	digest   [32]byte
}

func (r *Recording) prepared() (*Recording, error) {
	info, e := r.stage.Stat()
	if e != nil {
		return nil, e
	}
	r.staged = info
	return r, nil
}

func (s Status) sameTarget(t Status) bool {
	return s.Key == t.Key && s.Profile == t.Profile && s.State == t.State && s.Track == t.Track &&
		s.Next == t.Next && s.End == t.End && s.Total == t.Total && s.Free == t.Free
}

func (d *Drive) ReadProject(s Status) (*disc.Volume, error) {
	project := s.Writable() == nil && s.State == 1 && !s.Random()
	v, e := disc.ReadDirectory(d, s.Starts, s.End, func(i, x int) (int, error) { return d.RecordedEnd(i+1, x) }, project)
	if e != nil {
		return nil, e
	}
	if s.randomUDF != nil && !v.Recovered() {
		if e = v.BindRandomUDF(*s.randomUDF); e != nil {
			// A damaged bitmap or mirror must not prevent file recovery.
			v.Partial = true
		}
	}
	return v, nil
}

func (s Status) BluRay() bool { return s.Profile == 0x41 || s.Profile == 0x43 }

// NonStandardBD identifies data layouts outside UDF 2.60 section 6.16.
// These are ordinary data volumes, never BD pseudo-overwrite (LOW).
func (s Status) NonStandardBD(rev int) bool {
	return s.BluRay() && rev != 0 && rev != 0x250
}

func (s Status) CheckUDF(rev int, final bool) error {
	if e := s.Writable(); e != nil {
		return e
	}
	switch rev {
	case 0x102, 0x150, 0x200, 0x201, 0x250, 0x260:
	default:
		return fmt.Errorf("不支持该 UDF 版本")
	}
	if s.Random() {
		if final {
			return fmt.Errorf("可随机写入的 UDF 光盘不能封盘")
		}
		if s.Total%s.block() != 0 || disc.RandomLimit(s.Total)-s.Next < 96 {
			return fmt.Errorf("可擦写盘容量不足或未对齐")
		}
		if s.State != 0 && (s.randomUDF == nil || s.randomUDF.Revision != rev) {
			return fmt.Errorf("已有光盘的分区布局或版本不支持此项追加，请先转存")
		}
	}
	return nil
}

func (s Status) PrepareRecording(v *disc.Volume, f *os.File, final bool) (*Recording, error) {
	if e := s.Writable(); e != nil {
		return nil, e
	}
	if v == nil || f == nil || !v.Writable() || v.Mixed || v.Partial || (s.State == 0) != (v.End == 0) {
		return nil, fmt.Errorf("项目与目标盘不匹配或只读")
	}
	if s.Random() && final {
		return nil, fmt.Errorf("可随机写入介质不支持封盘")
	}
	if s.State != 0 && (v.End <= s.Start || v.End > s.End || v.R == nil) {
		return nil, fmt.Errorf("原光盘范围异常")
	}
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if info.Size() != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("需要新的空白临时文件")
	}
	if _, e = f.Seek(0, 0); e != nil {
		return nil, e
	}
	r := &Recording{target: s, stage: f, final: final, revision: v.UDFRevision()}
	if v.Format == "UDF" {
		if e := s.CheckUDF(r.revision, final); e != nil {
			return nil, e
		}
		if s.Random() {
			if s.State != 0 && !v.MatchesGeneration(*s.randomUDF) {
				return nil, fmt.Errorf("原盘或目录代次已改变")
			}
			p, e := v.PrepareRandomUDF(f, s.Next, s.Total)
			if e != nil {
				return nil, e
			}
			r.plan = &p
			h := sha256.New()
			if e = transfer.CopyN(v.Context, h, io.NewSectionReader(f, 0, int64(p.End-s.Next)*B), int64(p.End-s.Next)*B); e != nil {
				return nil, e
			}
			copy(r.digest[:], h.Sum(nil))
			return r.prepared()
		}
		if v.RandomWritable() {
			return nil, fmt.Errorf("不能将可擦写目录作为顺序会话")
		}
	} else if s.randomUDF != nil || v.Format != "ISO" {
		return nil, fmt.Errorf("文件系统与目标盘不匹配")
	}
	if e := v.PrepareTrack(f, s.Next, s.Next+s.Free, s.block()); e != nil {
		return nil, e
	}
	if s.Random() && s.Next > 0 {
		info, err := f.Stat()
		if err != nil {
			return nil, err
		}
		r.digest, err = trackDigestContext(v.Context, f, info.Size())
		if err != nil {
			return nil, err
		}
	}
	return r.prepared()
}
func trackDigest(f *os.File, size int64) (digest [32]byte, err error) {
	return trackDigestContext(nil, f, size)
}
func trackDigestContext(ctx context.Context, f *os.File, size int64) (digest [32]byte, err error) {
	h := sha256.New()
	err = transfer.CopyN(ctx, h, io.NewSectionReader(f, 0, size), size)
	copy(digest[:], h.Sum(nil))
	return
}

func (d *Drive) WriteRecording(r *Recording, speed int, verify bool, status func(string)) error {
	if !d.canWrite() || r == nil || r.stage == nil {
		return fmt.Errorf("需要独占光驱和完整写入计划")
	}
	// Refuse truncated, extended or modified temporary tracks before the first
	// write, including sequential media where a partial write is irreversible.
	info, e := r.stage.Stat()
	if e != nil {
		return e
	}
	if r.staged == nil || info.Size() != r.staged.Size() || !info.ModTime().Equal(r.staged.ModTime()) {
		return fmt.Errorf("刻录临时文件已改变，请重新生成")
	}
	if status == nil {
		status = func(string) {}
	}
	if r.plan != nil {
		return d.writeRandomUDF(r, speed, status)
	}
	return d.burnVerified(r.target, r.stage, r.final, speed, verify, status, &r.digest, nil)
}

// Check before staging an image and again on the exclusive handle.
func (d *Drive) CheckRecordingMode(s Status) error {
	if s.Profile == 0x41 {
		// GET CONFIGURATION with RT=one, feature 0038 (BD pseudo-overwrite).
		b, e := d.get(0x46, 2, 0x38<<16, 12)
		if e != nil || be.Uint16(b[6:]) != 0x41 || !(be.Uint32(b) == 4 || be.Uint32(b) >= 8 && be.Uint16(b[8:]) == 0x38 && b[10]&1 == 0) {
			return fmt.Errorf("仅支持能确认未启用伪覆写的 BD-R SRM 光盘")
		}
	}
	return nil
}

func (d *Drive) writeRandomUDF(r *Recording, speed int, status func(string)) error {
	s, e := d.Probe()
	if e != nil {
		return e
	}
	if !s.Random() || !s.sameTarget(r.target) {
		return fmt.Errorf("介质或可用空间已改变：%w", ErrMediumChanged)
	}
	if e = s.CheckUDF(r.revision, r.final); e != nil {
		return e
	}
	if s.randomUDF != nil {
		if e = s.randomUDF.ValidateAllocation(d); e != nil {
			return e
		}
	}
	p := r.plan
	count := p.End - s.Next
	fi, e := r.stage.Stat()
	if e != nil {
		return e
	}
	if p.Capacity != s.Total || p.Revision != r.revision || p.End > disc.RandomLimit(s.Total) || count < 96 || count%32 != 0 || fi.Size() != int64(count)*B {
		return fmt.Errorf("可擦写盘目录或数据长度不符")
	}
	if d.maxTransfer > 0 && d.maxTransfer < s.block()*B {
		return fmt.Errorf("光驱单次传输上限不足以写入完整记录块")
	}
	if e = d.enter(transfer.Writing); e != nil {
		return e
	}
	if e = d.setup(s, false, speed); e != nil {
		return e
	}
	block := s.block()
	buf, got := make([]byte, block*B), make([]byte, block*B)
	last := transfer.Sampler{}
	var digest [32]byte
	for _, verify := range []bool{false, true} {
		h := sha256.New()
		msg := "正在写入光盘"
		oneX := s.writeUnit()
		if verify {
			oneX = 0
			if e = d.enter(transfer.Verifying); e != nil {
				return e
			}
			msg = "正在回读校验光盘"
		}
		d.transfer(msg, 0, count, &last, status, oneX)
		for off := 0; off < count; off += block {
			if e = d.checkpoint(!verify && off > 0); e != nil {
				return e
			}
			if _, e = r.stage.ReadAt(buf, int64(off)*B); e != nil {
				return e
			}
			lba := s.Next + off
			if !verify {
				if e = d.writeBlocks(lba, buf); e != nil {
					return fmt.Errorf("扇区 %d 写入失败，尚未切换目录：%w", lba, e)
				}
			} else {
				if _, e = d.ReadAt(got, int64(lba)*B); e != nil {
					return e
				}
				if !bytes.Equal(buf, got) {
					return fmt.Errorf("扇区 %d 回读不匹配，尚未切换目录", lba)
				}
				h.Write(got)
			}
			d.transfer(msg, off+block, count, &last, status, oneX)
		}
		if !verify {
			status("正在同步光驱缓存，请勿断电")
			if e = d.flush(); e != nil {
				return e
			}
		} else {
			copy(digest[:], h.Sum(nil))
		}
	}
	if digest != r.digest {
		return fmt.Errorf("临时数据已变化，停止更新目录")
	}
	if s.Next > 0 {
		again, e := d.Probe()
		if e != nil || !again.sameTarget(s) {
			return fmt.Errorf("原盘片或目录已改变，停止切换")
		}
	}
	if e = d.enter(transfer.Finalizing); e != nil {
		return e
	}
	status("校验完成，正在更新 UDF 备用锚点和主锚点，请勿断电")
	// The primary anchor remains valid until both redundant copies have
	// been flushed and read back. A torn commit is never auto-retried.
	for _, pos := range []int{s.Total - 257, s.Total - 1, 256} {
		start := pos / block * block
		if _, e = d.ReadAt(buf, int64(start)*B); e != nil {
			return fmt.Errorf("无法读取锚点 %d，请重新检查光盘：%w", pos, e)
		}
		copy(buf[(pos-start)*B:], p.Anchor(pos))
		if e = d.writeBlocks(start, buf); e != nil {
			return fmt.Errorf("锚点 %d 更新中断，请重新读取光盘：%w", pos, e)
		}
		if e = d.flush(); e != nil {
			return fmt.Errorf("锚点 %d 同步失败：%w", pos, e)
		}
		if _, e = d.ReadAt(got, int64(start)*B); e != nil {
			return e
		}
		if !bytes.Equal(buf, got) {
			return fmt.Errorf("锚点 %d 回读不匹配，请停止追加", pos)
		}
	}
	actual, e := disc.InspectRandomUDF(d, s.Total)
	if e != nil || actual != *p {
		return fmt.Errorf("已写入但新目录未通过复查，请重新读盘")
	}
	return nil
}
