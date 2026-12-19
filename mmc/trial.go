package mmc

import (
	"discforge/internal/transfer"
	"fmt"
)

// Page 2Ah byte 3 bit 2 advertises Test Write; page 05h byte 2 bit 4
// controls it. Never infer simulation from the success of MODE SELECT.
func (d *Drive) page(code byte) ([]byte, error) {
	b, e := d.get(0x5a, 8, int(code)<<24, 256)
	if e != nil {
		return nil, e
	}
	i := 8 + int(be.Uint16(b[6:]))
	if i+2 > len(b) || b[i]&0x7f != code || i+2+int(b[i+1]) > len(b) {
		return nil, fmt.Errorf("无有效模式页 %02X", code)
	}
	return b[i : i+2+int(b[i+1])], nil
}
func (s Status) TrialProfile() bool { return s.CD() || s.Profile == 0x11 || s.Profile == 0x14 }
func (d *Drive) CheckTrial(s Status) error {
	if !s.TrialProfile() {
		return fmt.Errorf("仅支持声明试写能力的 CD-R/RW、DVD-R 和顺序 DVD-RW")
	}
	b, e := d.page(0x2a)
	if e != nil {
		return e
	}
	if len(b) < 4 || b[3]&4 == 0 {
		return fmt.Errorf("未检测到 Test Write 能力，停止试写")
	}
	return nil
}
func (d *Drive) restoreMode(prev []byte) error {
	b := make([]byte, 8+len(prev))
	copy(b[8:], prev)
	b[8] &= 0x3f
	b[10] &^= 0x10
	c := []byte{0x55, 0x10, 0, 0, 0, 0, 0, 0, 0, 0}
	be.PutUint16(c[7:], uint16(len(b)))
	if e := d.cmd(c, b, true); e != nil {
		return e
	}
	q, e := d.page(5)
	if e != nil {
		return e
	}
	if len(q) < 3 || q[2]&16 != 0 {
		return fmt.Errorf("试写位仍然有效")
	}
	return nil
}

// TrialRecording uses a real drive and a verified staging plan. It never
// requests track/session closure, ejection or a fallback to real recording.
func (d *Drive) TrialRecording(r *Recording, speed int, report func(string)) (err error) {
	if !d.canWrite() || r == nil || r.stage == nil || r.staged == nil || r.plan != nil {
		return fmt.Errorf("需要独占光驱和有效的顺序试写计划")
	}
	if e := d.CheckTrial(r.target); e != nil {
		return e
	}
	old, e := d.page(5)
	if e != nil {
		return e
	}
	if len(old) < 16 {
		return fmt.Errorf("写入参数页不完整")
	}
	st, e := r.stage.Stat()
	if e != nil {
		return e
	}
	if st.Size() != r.staged.Size() || !st.ModTime().Equal(r.staged.ModTime()) {
		return fmt.Errorf("试写暂存文件已变化")
	}
	if e = d.enter(transfer.Writing); e != nil {
		return e
	}
	trial := &trialMode{}
	defer func() {
		if !trial.selected {
			return
		}
		if e := d.restoreMode(old); e != nil {
			err = fmt.Errorf("未能恢复写入参数，请重新连接光驱：%w；试写结果 %v", e, err)
		}
	}()
	return d.burnVerified(r.target, r.stage, r.final, speed, false, report, nil, trial)
}

type trialMode struct{ selected bool }
