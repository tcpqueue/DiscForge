package mmc

import (
	"discforge/disc"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func (s Status) CanCompact() bool {
	return s.Random() && !s.BackgroundFormatting() && s.Valid && !s.ReadOnly && s.State == 1 && !s.Open && s.randomUDF != nil && !s.randomUDF.Foreign() && s.Total >= 768
}
func (s Status) RecordedBytes() int64 {
	if s.Random() && s.Total > 0 {
		return int64(s.Total) * B
	}
	return int64(s.End) * B
}
func (d *Drive) Confirm(s Status) error {
	q, e := d.Probe()
	if e != nil {
		return e
	}
	if !q.sameTarget(s) {
		return ErrMediumChanged
	}
	return nil
}

// Compact performs a verified offline rebuild. No erase is sent until the
// complete physical backup has been compared with the locked medium, and
// the first generation of the replacement has been prepared and verified.
// Never discard the raw backup (including hidden/deleted data).
func (d *Drive) Compact(s Status, path string, stage *os.File, status func(string)) (int64, error) {
	if !d.canWrite() || !s.CanCompact() || stage == nil {
		return 0, fmt.Errorf("需要独占访问映刻可追加的随机 UDF 卷")
	}
	if e := d.Confirm(s); e != nil {
		return 0, e
	}
	v, e := d.ReadProject(s)
	if e != nil {
		return 0, e
	}
	if !v.RandomWritable() || v.Recovered() {
		return 0, fmt.Errorf("主目录或分配信息不完整，拒绝整理")
	}
	q, e := v.Standalone()
	if e != nil {
		return 0, e
	}
	size, e := q.EstimateRandom(0, s.Total)
	if e != nil {
		return 0, e
	}
	if size >= int64(s.End)*B {
		return 0, fmt.Errorf("没有可回收的空间")
	}
	total := s.RecordedBytes()
	if e = storage.CheckPair(filepath.Dir(path), total, filepath.Dir(stage.Name()), size); e != nil {
		return 0, e
	}
	if e = d.enter(transfer.Staging); e != nil {
		return 0, e
	}
	progress := disc.Progress(d.Progress)
	var checked os.FileInfo
	e = storage.VerifiedOutput(d.Context, path, func(out io.Writer) error {
		return transfer.CopyN(d.Context, progress.Start("正在备份整张光盘", total).Track(out), io.NewSectionReader(d, 0, total), total)
	}, func(tmp *os.File) error {
		info, err := tmp.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != total {
			return fmt.Errorf("备份长度无效")
		}
		if err = disc.CompareSectors(d.Context, d, total, tmp, info.Size(), progress); err != nil {
			return fmt.Errorf("备份与原盘比对失败：%w", err)
		}
		checked = info
		return nil
	})
	if e != nil {
		return 0, e
	}
	f, e := os.Open(path)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return 0, e
	}
	if !os.SameFile(checked, info) || !info.ModTime().Equal(checked.ModTime()) || info.Size() != total {
		return 0, fmt.Errorf("备份文件已改变，取消整理")
	}
	q.Context, q.Progress, q.R = d.Context, progress, f
	blank := Status{Profile: s.Profile, Valid: true, Total: s.Total, Free: s.Total}
	r, e := blank.PrepareRecording(q, stage, false)
	if e != nil {
		return 0, e
	}
	r.payload = nil // Reclaim always uses full readback.
	if r.plan == nil || int64(r.plan.End)*B != size {
		return 0, fmt.Errorf("整理计划长度不一致")
	}
	if e = stage.Sync(); e != nil {
		return 0, e
	}
	hash, e := trackDigestContext(d.Context, stage, size)
	if e != nil {
		return 0, e
	}
	if hash != r.digest {
		return 0, fmt.Errorf("整理暂存校验失败")
	}
	now, e := os.Lstat(path)
	if e != nil || !os.SameFile(info, now) || !info.ModTime().Equal(now.ModTime()) || now.Size() != total {
		return 0, fmt.Errorf("备份已改变，取消整理")
	}
	if e = d.Confirm(s); e != nil {
		return 0, e
	}
	// Initialize and WriteRecording independently re-probe under the same lock.
	if e = d.Initialize(s, status); e != nil {
		return 0, fmt.Errorf("整理中止，请保留备份 %s：%w", path, e)
	}
	actual, e := d.Probe()
	if e != nil || actual.Profile != s.Profile || actual.Total != s.Total || actual.State != 0 || !actual.Random() || actual.Writable() != nil {
		return 0, fmt.Errorf("清空后未确认原介质，请保留备份 %s", path)
	}
	r.target = actual
	if e = d.WriteRecording(r, 0, true, status); e != nil {
		return 0, fmt.Errorf("重写未完成，请保留备份 %s：%w", path, e)
	}
	result, e := d.Probe()
	if e != nil || result.randomUDF == nil || !result.CanCompact() || result.End != r.plan.End || result.randomUDF.Key != r.plan.Key {
		return 0, fmt.Errorf("整理后未确认目录，请保留备份 %s", path)
	}
	return int64(s.End-result.End) * B, nil
}
