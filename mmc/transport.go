package mmc

import (
	"errors"
	"fmt"
)

// Windows buffers SCSI_PASS_THROUGH responses separately from the caller's
// destination. Validate the returned bytes before publishing any of them.
func passReply(op byte, dst, packet []byte, returned, transfer, offset int, out bool) error {
	if returned < 0 || returned > len(packet) || transfer < 0 || transfer > len(dst) {
		return fmt.Errorf("光驱返回的数据长度异常")
	}
	if out || len(dst) == 0 {
		return checkTransfer(op, dst, transfer, out)
	}
	if offset != 128 || len(packet)-offset < len(dst) || returned-offset < transfer {
		return fmt.Errorf("光驱返回的数据不完整")
	}
	data := packet[offset : offset+len(dst)]
	if err := checkTransfer(op, data, transfer, false); err != nil {
		return err
	}
	copy(dst, data[:transfer])
	return nil
}

var errNoStreaming = errors.New("光驱不支持此调速命令")

var errUnreadableSector = errors.New("扇区不可读")

func commandFailure(op, status byte, sense []byte) error {
	var key, asc, ascq byte
	// Only current sense can identify a rejected SET STREAMING. A deferred
	// error may belong to a preceding operation, so never retry it.
	if len(sense) >= 14 && sense[0]&0x7e == 0x70 && sense[7] >= 6 {
		key, asc, ascq = sense[2]&15, sense[12], sense[13]
	} else if len(sense) >= 8 && sense[0]&0x7e == 0x72 {
		key, asc, ascq = sense[1]&15, sense[2], sense[3]
	} else {
		return fmt.Errorf("光驱命令 %02X 失败，状态 %02x，感测信息 % x", op, status, sense)
	}
	s := &SenseError{Operation: op, Status: status, Key: key, ASC: asc, ASCQ: ascq, Deferred: sense[0]&1 != 0, cause: senseCause(asc, ascq)}
	if s.Deferred || status != 2 {
		if s.cause != nil {
			s.cause = errors.New(s.cause.Error())
		}
		return s
	}
	// A recovered sector read is usable only after the native transport
	// also verifies the full transfer. Never ignore a deferred or write error.
	if op == 0x28 && status == 2 && key == 1 {
		return nil
	}
	if op == 0x28 && status == 2 && (key == 3 && asc == 0x11 || key == 5 && asc == 0x21) {
		s.cause = errUnreadableSector
		return s
	}
	if op == 0 && status == 2 && key == 2 && asc == 4 && (ascq == 1 || ascq == 4 || ascq == 7 || ascq == 8) {
		s.cause = waitSense(sense, "光驱正在处理任务")
		return s
	}
	if (op == 0xb6 || op == 0xbb) && status == 2 && key == 5 && (ascq == 0 && (asc == 0x20 || asc == 0x24 || asc == 0x26) || asc == 0x26 && ascq == 1) {
		s.cause = errNoStreaming
		return s
	}
	return s
}

func (d *Drive) setSpeed(s Status, speed int) error {
	e := d.requestSpeed(s, speed)
	if d.AllowAutoSpeed && errors.Is(e, errNoStreaming) {
		if d.SpeedFallback != nil {
			d.SpeedFallback()
		}
		return nil
	}
	return e
}
func (d *Drive) requestSpeed(s Status, speed int) error {
	if speed == 0 {
		return nil
	}
	unit := 1385
	if s.CD() {
		unit = 176
	} else if s.Profile >= 0x40 {
		unit = 4495
	}
	const unlimited = 0x10000000
	if speed < -2 || speed > (unlimited-1)/unit {
		return fmt.Errorf("无效速度")
	}
	rate := speed * unit
	if speed == -1 {
		rate = unit
	}
	if speed == -2 {
		rate = unlimited
	}

	// SET CD SPEED reserves FFFFh for maximum. A 16x BD request already
	// needs 71920 kB/s. Use a 32-bit SET STREAMING performance descriptor.
	if !s.CD() {
		end := s.Next + s.Free
		if s.Random() {
			end = s.Total
		}
		if end < 1 || end > 70000000 {
			return fmt.Errorf("无法确认调速范围")
		}
		data := make([]byte, 28)
		be.PutUint32(data[8:], uint32(end-1))
		be.PutUint32(data[12:], unlimited)
		be.PutUint32(data[16:], 1000)
		be.PutUint32(data[20:], uint32(rate))
		be.PutUint32(data[24:], 1000)
		c := make([]byte, 12)
		c[0], c[10] = 0xb6, byte(len(data))
		if err := d.cmd(c, data, true); !errors.Is(err, errNoStreaming) {
			return err
		}
	}
	if speed == -2 {
		rate = 0xffff
	} else if rate >= 0xffff {
		return fmt.Errorf("%w，传统调速命令无法指定 %d×，请选择较低速度或自动", errNoStreaming, speed)
	}
	c := []byte{0xbb, 0, 255, 255, 0, 0, 0, 0, 0, 0, 0, 0}
	be.PutUint16(c[4:], uint16(rate))
	return d.cmd(c, nil, false)
}
