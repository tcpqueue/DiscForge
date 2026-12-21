package mmc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestRecorderForLockError(t *testing.T) {
	var id [12]byte
	id[0] = 2
	binary.LittleEndian.PutUint32(id[4:], 7)
	const target = "\\Device\\CdRom7"
	invalid := windows.ERROR_INVALID_HANDLE
	if n, ok := recorderForLockError(invalid, id[:], "\\device\\cdrom7"); !ok || n != 7 {
		t.Fatal("correct recorder rejected")
	}
	for _, err := range []error{nil, windows.ERROR_ACCESS_DENIED, windows.ERROR_SHARING_VIOLATION, windows.ERROR_BUSY, windows.ERROR_NOT_SUPPORTED} {
		if _, ok := recorderForLockError(err, id[:], target); ok {
			t.Fatalf("fallback on %v", err)
		}
	}
	for _, path := range []string{"", "\\Device\\CdRom0", "\\Device\\CdRom07", "\\Device\\Harddisk7"} {
		if _, ok := recorderForLockError(invalid, id[:], path); ok {
			t.Fatalf("accepted %q", path)
		}
	}
	if _, ok := recorderForLockError(invalid, id[:8], target); ok {
		t.Fatal("short ID accepted")
	}
	id[0] = 7
	if _, ok := recorderForLockError(invalid, id[:], target); ok {
		t.Fatal("non-CD device accepted")
	}
}

func TestRecorderReply(t *testing.T) {
	buf := bytes.Repeat([]byte{0xab}, B)
	dst := make([]byte, B)
	const senseHR = 0x00aa0200
	recovered := []byte{0x72, 1, 0, 0, 0, 0, 0, 0}
	for _, tc := range []struct {
		hr, n uint32
		sense []byte
	}{
		{0, B - 1, nil}, {0, B + 1, nil}, {senseHR, B, nil}, {senseHR, B - 1, recovered},
		{0x80070006, B, nil}, {senseHR, B, []byte{0x73, 1, 0, 0, 0, 0, 0, 0}},
	} {
		if err := recorderReply(0x28, tc.hr, tc.sense, dst, buf, tc.n, false); err == nil || !bytes.Equal(dst, make([]byte, B)) {
			t.Fatalf("published failed read: %+v", tc)
		}
	}
	if err := recorderReply(0x28, senseHR, recovered, dst, buf, B, false); err != nil || !bytes.Equal(buf, dst) {
		t.Fatal("complete recovered read", err)
	}
	if err := recorderReply(0x2a, senseHR, recovered, dst, buf, 0, true); err == nil {
		t.Fatal("ignored write error")
	}
	if err := recorderReply(0x23, 0, nil, dst, buf, 4, false); err == nil {
		t.Fatal("truncated capacity response accepted")
	}
	if err := recorderReply(0, 0xc0aa0202, nil, nil, nil, 0, false); !errors.Is(err, ErrNoMedia) {
		t.Fatal(err)
	}
	var wait *driveWait
	if err := recorderReply(0, 0xc0aa0206, nil, nil, nil, 0, false); !errors.As(err, &wait) {
		t.Fatal(err)
	}
	if err := recorderReply(0x2a, 0xc0aa0206, nil, dst, buf, 0, true); err == nil || errors.As(err, &wait) {
		t.Fatal("busy write marked retryable")
	}
}

// Use a process-local COM stand-in; never issue a physical write during tests.
func TestRecorderSimulatedWrite(t *testing.T) {
	var table [22]uintptr
	rec := &imapiObject{&table}
	data := bytes.Repeat([]byte{0x5a, 0xc2}, 16*B)
	buf := alignedTransfer(len(data))
	calls := 0
	valid := false
	table[sendToDevice] = syscall.NewCallback(func(self *imapiObject, cdb *byte, nc uintptr, sense *byte, timeout uintptr, p *byte, n uintptr) uintptr {
		calls++
		valid = self == rec && *cdb == 0x2a && nc == 10 && sense != nil && timeout == uintptr(commandTimeout(0x2a)) &&
			n == uintptr(len(data)) && uintptr(unsafe.Pointer(p))%uintptr(syscall.Getpagesize()) == 0 && bytes.Equal(unsafe.Slice(p, n), data)
		return 0x80070006 // A failing command must not switch transports or retry.
	})
	req := recorderCommand{cdb: []byte{0x2a, 0, 0, 0, 0, 0, 0, 0, 32, 0}, data: data, out: true}
	if err := rec.transfer(req, buf[:len(buf)-1]); err == nil || calls != 0 {
		t.Fatal("exceeded transfer limit")
	}
	if err := rec.transfer(req, buf); err == nil || calls != 1 || !valid {
		t.Fatalf("write: calls=%d valid=%t error=%v", calls, valid, err)
	}
}
