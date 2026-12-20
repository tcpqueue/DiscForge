package app

import (
	"discforge/disc"
	"discforge/internal/storage"
	"discforge/internal/transfer"
	"fmt"
	"os"
	"strings"
)

type WriteOptions struct {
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
		base, e := target.ReadProject(s)
		if e != nil {
			return e
		}
		if e = base.CheckMedium(s.Starts, s.End, func(i, p int) (int, error) { return target.RecordedEnd(i+1, p) }); e != nil {
			return e
		}
		if base.HistoryTrack() != 0 {
			return fmt.Errorf("混合盘请在桌面程序中复核追加范围")
		}
		merged, renamed, e := base.WithPending(v)
		if e != nil {
			return e
		}
		if renamed != 0 {
			return fmt.Errorf("存在同名文件，请先重命名或在桌面程序处理")
		}
		v = merged
	} else if v.End > 0 {
		v, e = v.Standalone()
		if e != nil {
			return e
		}
	} else {
		v = v.Clone()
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
	if c.Mounts != nil {
		if e = c.Release(opt.Target); e != nil {
			return e
		}
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	d, e := c.Open(opt.Target, true)
	if e != nil {
		return e
	}
	defer d.Close()
	d.Context, d.Progress, d.OnPhase = ctx, opt.Progress, job.Enter
	d.WriteProgress = opt.WriteProgress
	if opt.Trial {
		return d.TrialRecording(r, opt.Speed, opt.Progress.Stage)
	}
	return d.WriteRecording(r, opt.Speed, true, opt.Progress.Stage)
}
