package mmc

import (
	"discforge/internal/transfer"
	"errors"
	"fmt"
	"time"
)

// An interrupted track is not blank. Do not run setupMode, which also
// changes the packet format and requires an empty track.
func (d *Drive) repairMode() error {
	p, e := d.page(5)
	if e != nil {
		return e
	}
	if len(p) < 16 || p[2]&0x10 != 0 {
		return fmt.Errorf("无法确认光驱写入参数，未关闭会话")
	}
	if p[3]&0xc0 == 0xc0 {
		return nil
	}
	buf := make([]byte, 8+len(p))
	copy(buf[8:], p)
	buf[8] &= 0x3f
	buf[11] |= 0xc0
	c := []byte{0x55, 0x10, 0, 0, 0, 0, 0, 0, 0, 0}
	be.PutUint16(c[7:], uint16(len(buf)))
	if e = d.cmd(c, buf, true); e != nil {
		return e
	}
	q, e := d.page(5)
	if e != nil {
		return e
	}
	if len(q) < 16 || q[3]&0xc0 != 0xc0 || q[2]&0x10 != 0 {
		return fmt.Errorf("光驱未确认保留追加能力，未关闭会话")
	}
	return nil
}

func commandTimeout(op byte) uint32 {
	switch op {
	case 0x04, 0xa1:
		return 4 * 60 * 60 // Some older firmware blocks even with IMMED.
	case 0x35, 0x5b:
		return 30 * 60
	}
	return 300
}

type driveWait struct {
	msg      string
	progress int // sense progress indication, in 65536ths, or -1
}

func (w *driveWait) Error() string { return w.msg }

// Only a current NOT READY status for an operation in progress is retryable.
// Never replay a destructive command or swallow a disc change.
func waitSense(s []byte, msg string) *driveWait {
	progress := -1
	if len(s) >= 18 && s[0]&127 == 0x70 && s[7] >= 10 && s[15]&128 != 0 {
		progress = int(be.Uint16(s[16:]))
	}
	if len(s) >= 8 && s[0]&127 == 0x72 {
		for i := 8; i+2 <= len(s) && i+2 <= 8+int(s[7]); {
			end := i + 2 + int(s[i+1])
			if end > len(s) || end > 8+int(s[7]) {
				break
			}
			if end-i == 8 {
				switch s[i] {
				case 0x02: // Sense-key-specific: SKSV, progress, reserved.
					if s[i+4]&0x80 != 0 {
						progress = int(be.Uint16(s[i+5 : i+7]))
					}
				case 0x0a: // Progress indication occupies the last two bytes.
					progress = int(be.Uint16(s[i+6 : end]))
				}
			}
			i = end
		}
	}
	return &driveWait{msg, progress}
}
func (d *Drive) waitMaintenance(s Status, blank bool, report func(string), deadline time.Time, interval time.Duration) error {
	return d.waitResult(s, blank, report, deadline, interval, nil)
}
func (d *Drive) waitResult(s Status, blank bool, report func(string), deadline time.Time, interval time.Duration, result *Status) error {
	stage := "正在格式化光盘"
	if blank {
		stage = "正在擦除光盘"
	} else if s.BackgroundFormatting() {
		stage = "正在继续 DVD+RW 后台格式化"
	}
	for time.Now().Before(deadline) {
		if e := transfer.Err(d.Context); e != nil {
			if s.BackgroundFormatting() {
				return fmt.Errorf("已停止等待，光驱可能仍在后台格式化，请勿断电、退盘或重复操作：%w", e)
			}
			return fmt.Errorf("已停止等待，硬件可能仍在格式化或擦除，请勿断电、退盘或重复操作：%w", e)
		}
		e := d.Ready()
		if e == nil {
			if s.Profile == 0x1a {
				info, err := d.get(0x51, 0, 0, 34)
				if err != nil {
					return err
				}
				switch BackgroundState(info[7] & 3) {
				case BackgroundRunning:
					// Explicit resume may return as soon as the drive is ready and
					// the existing directory can be checked. Erase still waits.
					if result != nil && !s.Unformatted {
						break
					}
					report("正在后台格式化 DVD+RW，请勿断电")
					time.Sleep(interval)
					continue
				case BackgroundComplete:
				default:
					return fmt.Errorf("光驱未确认 DVD+RW 后台格式化完成，停止操作")
				}
			}
			q, err := d.Probe()
			if err != nil {
				return fmt.Errorf("操作后无法复查光盘：%w", err)
			}
			if !blank && s.BackgroundFormatting() {
				// Restarting an interrupted format is expected to preserve recorded data.
				if !s.sameDVDLayout(q) || q.Background == BackgroundRunning && q.Writable() != nil {
					return fmt.Errorf("后台格式化结束，但无法核对原盘布局。请刷新检查，暂勿写入")
				}
				if result != nil {
					*result = q
				}
				return nil
			}
			if q.Profile != s.Profile || q.ReadOnly || q.Unformatted || q.BackgroundFormatting() || q.Open ||
				blank && (q.State != 0 || !q.Valid) || !blank && q.Total < 320 {
				return fmt.Errorf("光驱未确认操作结果，请重新读取盘片")
			}
			if !blank && q.State != 0 {
				return fmt.Errorf("已格式化，但无法确认盘面空白，保持只读，请重新检查")
			}
			return nil
		}
		var waiting *driveWait
		if !errors.As(e, &waiting) {
			return fmt.Errorf("光驱未就绪，停止操作：%w", e)
		}
		if waiting.progress >= 0 {
			if d.Progress != nil {
				d.Progress(stage, int64(waiting.progress), 65536)
			} else {
				report(fmt.Sprintf("%s %d%%", stage, waiting.progress*100/65536))
			}
		} else {
			report(stage + "，等待光驱就绪")
		}
		time.Sleep(interval)
	}
	return fmt.Errorf("等待光驱完成操作超时，请勿断电或重复操作，待设备就绪后重新检查")
}

// Format types and MMC profiles are separate namespaces. Never use DVD-RW
// Quick Grow Last Border (13h) to initialize a new volume.
func formatDescriptor(s Status, f []byte) ([]byte, error) {
	choices := map[int][]byte{0x12: {0}, 0x13: {0x10, 0, 0x15}, 0x1a: {0x26}, 0x43: {0x30}}
	if len(f) < 12 || int(f[3])+4 > len(f) || f[3]%8 != 0 || (f[8]&3 != 1 && !(s.Profile == 0x1a && s.Background == BackgroundPaused && f[8]&3 == 2)) {
		return nil, fmt.Errorf("格式容量或当前介质状态异常")
	}
	for _, typ := range choices[s.Profile] {
		for i := 12; i+8 <= int(f[3])+4; i += 8 {
			if f[i+4]>>2 != typ || be.Uint32(f[i:]) == 0 {
				continue
			}
			arg := make([]byte, 12)
			arg[1], arg[3] = 0x82, 8 // FOV and IMMED
			copy(arg[4:], f[i:i+8])
			arg[8] = typ << 2
			if typ == 0x26 {
				arg[9], arg[10], arg[11] = 0, 0, 0
				if s.Background == BackgroundPaused {
					arg[11] = 1
				}
			}
			return arg, nil
		}
	}
	return nil, fmt.Errorf("光驱没有提供安全的初始化格式，不使用扩展边界命令")
}

// ResumeBackground only authorizes the DVD+RW restart command. It cannot
// fall through to initialization or erase if the disc changed during consent.
func (d *Drive) ResumeBackground(expect Status, report func(string)) (Status, error) {
	var result Status
	if !d.canWrite() || !expect.CanResumeBackground() {
		return result, fmt.Errorf("无法继续后台格式化，请重新检测 DVD+RW")
	}
	if e := transfer.Err(d.Context); e != nil {
		return result, e
	}
	s, e := d.Probe()
	if e != nil {
		return result, e
	}
	if !s.CanResumeBackground() || !s.sameTarget(expect) {
		return result, ErrMediumChanged
	}
	if report == nil {
		report = func(string) {}
	}
	e = d.issueFormat(s, report, &result)
	return result, e
}

func (d *Drive) format(s Status, report func(string)) error {
	return d.issueFormat(s, report, nil)
}
func (d *Drive) issueFormat(s Status, report func(string), result *Status) error {
	if s.Profile == 0x2a {
		return fmt.Errorf("双层 DVD+RW 请先用光驱厂商工具格式化")
	}
	if s.Profile == 0x1a && s.Background == BackgroundRunning {
		if e := d.enter(transfer.Maintenance); e != nil {
			return e
		}
		return d.waitMaintenance(s, false, report, time.Now().Add(4*time.Hour), time.Second)
	}
	f, e := d.get(0x23, 0, 0, 260)
	if e != nil {
		return e
	}
	arg, e := formatDescriptor(s, f)
	if e != nil {
		return e
	}
	if (result != nil || s.BackgroundFormatting()) && (!s.CanResumeBackground() || arg[8] != 0x26<<2 || arg[9] != 0 || arg[10] != 0 || arg[11] != 1) {
		return fmt.Errorf("未能确认 DVD+RW 后台格式化恢复指令，已停止操作")
	}
	if e = d.enter(transfer.Maintenance); e != nil {
		return e
	}
	if s.BackgroundFormatting() {
		report("正在继续 DVD+RW 后台格式化，请勿退盘或断电")
	} else {
		report("格式化介质，请勿中断供电")
	}
	if e = transfer.Err(d.Context); e != nil {
		return e
	}
	if e = d.cmd([]byte{4, 0x11, 0, 0, 0, 0}, arg, true); e != nil {
		return e
	}
	return d.waitResult(s, false, report, time.Now().Add(4*time.Hour), time.Second, result)
}
