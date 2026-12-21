package mmc

import (
	"bytes"
	"errors"
	"fmt"
)

// Some drives reject MODE SENSE(10) but provide the same page via (6).
// Only retry explicit command rejection. A deferred failure or short
// transfer is never evidence that another command is safe to try.
func (d *Drive) modeSense(code byte, size int) ([]byte, error) {
	b, e := d.get(0x5a, 8, int(code)<<24, size)
	if e == nil {
		return b, nil
	}
	var sense *SenseError
	if !errors.As(e, &sense) || sense.Deferred || sense.Operation != 0x5a || sense.Status != 2 || sense.Key != 5 || sense.ASCQ != 0 || (sense.ASC != 0x20 && sense.ASC != 0x24) {
		return nil, e
	}
	raw := make([]byte, 255)
	if e = d.cmd([]byte{0x1a, 8, code, 0, 255, 0}, raw, false); e != nil {
		return nil, e
	}
	n := 1 + int(raw[0])
	i := 4 + int(raw[3])
	if n > len(raw) || i+2 > n || raw[i]&0x7f != code || i+2+int(raw[i+1]) > n {
		return nil, fmt.Errorf("旧式光驱模式页 %02X 无效", code)
	}
	// Normalize the header. The page body is identical.
	b = make([]byte, n+4)
	be.PutUint16(b, uint16(len(b)-2))
	b[2], b[3], b[7] = raw[1], raw[2], raw[3]
	copy(b[8:], raw[4:n])
	return b, nil
}

// A zeroed header by itself is never proof of an empty recorded disc.
// This is only a candidate. Every sector is checked on the locked handle.
func (d *Drive) blankCandidate(cap int) bool {
	page, e := d.modeSense(0x2a, 256)
	if e != nil || page[3]&0x80 != 0 {
		return false
	}
	i := 8 + int(be.Uint16(page[6:]))
	size := 2 + int(be.Uint16(page))
	if size > len(page) || i+4 > size || page[i]&0x7f != 0x2a || page[i+1] < 2 || i+2+int(page[i+1]) > size {
		return false
	}
	var zero, buf [B]byte
	for _, x := range []int{256, cap / 2, cap - 257, cap - 1} {
		if _, e = d.ReadAt(buf[:], int64(x)*B); e != nil || !bytes.Equal(buf[:], zero[:]) {
			return false
		}
	}
	return true
}
