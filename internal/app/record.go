package app

import (
	"context"
	"discforge/disc"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"discforge/mmc"
	"fmt"
	"os"
	"strings"
)

type WriteOptions struct {
	CopyTarget                               *CopyTarget
	AllowAutoSpeed                           bool
	SpeedFallback                            func()
	Target, Source, Temp                     string
	Append, Trial, Final, AllowNonstandardBD bool
	Speed                                    int
	CheckSource                              func() error
	Progress                                 disc.Progress
	WriteProgress                            func(stage string, done, total, oneX int64)
}

func (c Controller) Present(path string) bool {
	for _, p := range c.List() {
		if p == path {
			return true
		}
	}
	return false
}

// CopyTarget captures the exact destination shown to the user. The
// confirmation applies to this one copy, never to a subsequent medium.
type CopyTarget struct {
	Path          string
	Medium        mmc.Status
	Label, Format string
	Revision      int
}

func (p *CopyTarget) matches(path string, s mmc.Status) bool {
	q := p.Medium
	return p.Path == path && q.Key != [32]byte{} && q.Key == s.Key &&
		q.Profile == s.Profile && q.State == s.State && q.Track == s.Track &&
		q.Total == s.Total && q.Next == s.Next && q.End == s.End &&
		q.Free == s.Free && q.CheckBlank == s.CheckBlank
}

func appendBase(d *mmc.Drive, s mmc.Status) (*disc.Volume, error) {
	base, e := d.ReadProject(s)
	if e != nil {
		return nil, e
	}
	if e = base.CheckMedium(s.Starts, s.End, func(i, p int) (int, error) { return d.RecordedEnd(i+1, p) }); e != nil {
		return nil, e
	}
	if base.HistoryTrack() != 0 {
		return nil, fmt.Errorf("混合盘请在桌面程序中复核追加范围")
	}
	return base, nil
}

func (c Controller) InspectCopyTarget(ctx context.Context, path string) (CopyTarget, error) {
	p := CopyTarget{Path: path}
	if e := ctx.Err(); e != nil {
		return p, e
	}
	d, e := c.Open(path, false)
	if e != nil {
		return p, e
	}
	defer d.Close()
	d.Context = ctx
	s, e := d.Probe()
	if e != nil {
		return p, e
	}
	if e = s.Writable(); e != nil {
		return p, e
	}
	if e = d.CheckRecordingMode(s); e != nil {
		return p, e
	}
	p.Medium = s
	if s.State != 0 {
		base, e := appendBase(d, s)
		if e != nil {
			return p, e
		}
		p.Label, p.Format, p.Revision = base.Label, base.FormatName(), base.UDFRevision()
	}
	return p, ctx.Err()
}

// A blank Blu-ray defaults to 2.50. An existing volume always keeps its
// own revision. An advanced confirmation may retain the source revision.
func (p *CopyTarget) CopyRevision(src *disc.Volume, allowOther bool) int {
	if p.Medium.State != 0 {
		return p.Revision
	}
	if p.Medium.BluRay() && !allowOther {
		return 0x250
	}
	return src.UDFRevision()
}

// Record stages all source data before acquiring exclusive access. Reading
// another drive never requires releasing or writing to the source device.
func (c Controller) Record(job *Task, v *disc.Volume, opt WriteOptions) error {
	if opt.Target == "" || strings.EqualFold(opt.Source, opt.Target) {
		return fmt.Errorf("请指定与来源不同的目标光驱")
	}
	if opt.Trial && opt.Final {
		return fmt.Errorf("试写不能封盘")
	}
	if v == nil || v.Partial || v.Mixed || v.Recovered() || len(v.Root.Kids) == 0 {
		return fmt.Errorf("需要完整的非空项目")
	}
	if opt.CopyTarget != nil {
		if opt.Source == "" || opt.CheckSource == nil || v.End == 0 || v.R == nil || opt.Trial || opt.Final {
			return fmt.Errorf("请重新选择双光驱复制的来源和目标")
		}
		if e := opt.CheckSource(); e != nil {
			return e
		}
	}
	if !c.Present(opt.Target) {
		return fmt.Errorf("未找到指定光驱")
	}
	ctx := job.Context()
	if e := job.Enter(transfer.Reading); e != nil {
		return e
	}
	target, e := c.Open(opt.Target, false)
	if e != nil {
		return e
	}
	defer target.Close()
	target.Context = ctx
	s, e := target.Probe()
	if e != nil {
		return e
	}
	if e = s.Writable(); e != nil {
		return e
	}
	if opt.CopyTarget != nil && !opt.CopyTarget.matches(opt.Target, s) {
		return mmc.ErrMediumChanged
	}
	if opt.Append != (s.State != 0) {
		return fmt.Errorf("目标盘状态与操作不符，已有记录必须显式指定追加")
	}
	if e = target.CheckRecordingMode(s); e != nil {
		return e
	}
	if opt.Trial {
		if e = target.CheckTrial(s); e != nil {
			return e
		}
	}
	if opt.Append {
		base, e := appendBase(target, s)
		if e != nil {
			return e
		}
		if p := opt.CopyTarget; p != nil {
			if base.Label != p.Label || base.FormatName() != p.Format || base.UDFRevision() != p.Revision {
				return mmc.ErrMediumChanged
			}
			v, e = base.WithDiscCopy(v)
			if e != nil {
				return e
			}
		} else {
			merged, renamed, e := base.WithPending(v)
			if e != nil {
				return e
			}
			if renamed != 0 {
				return fmt.Errorf("存在同名文件，请先重命名或在桌面程序处理")
			}
			v = merged
		}
	} else if v.End > 0 {
		v, e = v.Standalone()
		if e != nil {
			return e
		}
	} else {
		v = v.Clone()
	}
	if p := opt.CopyTarget; p != nil && !opt.Append {
		if rev := p.CopyRevision(v, opt.AllowNonstandardBD); rev != v.UDFRevision() {
			if e = v.SetUDFRevision(rev); e != nil {
				return e
			}
		}
	}
	if s.NonStandardBD(v.UDFRevision()) && !opt.AllowNonstandardBD {
		return fmt.Errorf("蓝光盘推荐 UDF 2.50，其他版本存在兼容风险")
	}
	v.Context, v.Progress = ctx, opt.Progress
	if e = job.Enter(transfer.Staging); e != nil {
		return e
	}
	lease, e := storage.LeaseDir(opt.Temp)
	if e != nil {
		return e
	}
	defer lease.Close()
	f, e := os.CreateTemp(lease.Dir, "track-*")
	if e != nil {
		return e
	}
	defer f.Close()
	r, e := s.PrepareRecording(v, f, opt.Final)
	if e != nil {
		return e
	}
	if opt.CheckSource != nil {
		if e = opt.CheckSource(); e != nil {
			return e
		}
	}
	if e = target.Close(); e != nil {
		return e
	}
	d, e := c.Exclusive(ctx, opt.Target)
	if e != nil {
		return e
	}
	defer d.Close()
	d.Context, d.Progress, d.OnPhase = ctx, opt.Progress, job.Enter
	d.WriteProgress = opt.WriteProgress
	d.AllowAutoSpeed, d.SpeedFallback = opt.AllowAutoSpeed, opt.SpeedFallback
	if opt.Trial {
		return d.TrialRecording(r, opt.Speed, opt.Progress.Stage)
	}
	return d.WriteRecording(r, opt.Speed, true, opt.Progress.Stage)
}
