package mmc

import (
	"errors"
	"fmt"
)

var (
	ErrNoMedia       = errors.New("光驱中没有光盘")
	ErrMediumChanged = errors.New("盘片已更换，请重新读取")
)

// SenseError retains both wire values and the classified cause. Never treat a
// delayed failure as a response to a particular command or retry it.
type SenseError struct {
	Operation, Status, Key, ASC, ASCQ byte
	Deferred                          bool
	cause                             error
}

func (s *SenseError) Unwrap() error { return s.cause }
func (s *SenseError) Error() string {
	desc := "光驱命令失败"
	if s.Deferred {
		desc = "光驱报告先前操作的延迟错误"
	}
	if s.cause != nil {
		desc += "，" + s.cause.Error()
	}
	return fmt.Sprintf("%s，命令 %02X，状态 %02x，感测 %02x/%02x/%02x", desc, s.Operation, s.Status, s.Key, s.ASC, s.ASCQ)
}

// Additional sense codes from https://www.t10.org/lists/asc-num.htm
func senseCause(a, q byte) error {
	switch a {
	case 0x3a:
		return ErrNoMedia
	case 0x28:
		return ErrMediumChanged
	case 4:
		switch q {
		case 1:
			return errors.New("光驱正在准备")
		case 4:
			return errors.New("光驱正在格式化")
		case 7:
			return errors.New("光驱正在处理任务")
		case 8:
			return errors.New("光驱正在执行长时间写入")
		}
		return errors.New("光驱尚未就绪")
	case 0x0c:
		return errors.New("写入失败")
	case 0x11:
		return errors.New("无法恢复读取错误")
	case 0x20:
		return errors.New("设备不支持此命令")
	case 0x21:
		return errors.New("扇区地址超出范围")
	case 0x24:
		return errors.New("光驱拒绝命令参数")
	case 0x26:
		return errors.New("设备不接受参数列表")
	case 0x27:
		return errors.New("介质写保护")
	case 0x29:
		return errors.New("设备已复位，请重新读取")
	case 0x30:
		return errors.New("介质类型或格式不兼容")
	case 0x53:
		return errors.New("装载或弹出介质失败")
	case 0x73:
		if q == 3 {
			return errors.New("激光功率校准失败")
		}
	}
	return nil
}
