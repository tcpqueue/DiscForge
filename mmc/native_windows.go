package mmc

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

func Drives() []string {
	var a []string
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")
	for l := 'A'; l <= 'Z'; l++ {
		p := string(l) + ":"
		w, _ := syscall.UTF16PtrFromString(p + "\\")
		if t, _, _ := proc.Call(uintptr(unsafe.Pointer(w))); t == 5 {
			a = append(a, p)
		}
	}
	return a
}
func Open(path string, write bool) (*Drive, error) {
	valid := false
	for _, p := range Drives() {
		if path == p {
			valid = true
		}
	}
	if !valid {
		return nil, fmt.Errorf("未找到光驱")
	}
	p, _ := syscall.UTF16PtrFromString("\\\\.\\" + path)
	h, e := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 3, nil, 3, 0, 0)
	if e != nil {
		return nil, e
	}
	if write {
		var n uint32
		for _, code := range []uint32{0x90018, 0x90020} {
			if e = syscall.DeviceIoControl(h, code, nil, 0, nil, 0, &n, nil); e != nil {
				syscall.CloseHandle(h)
				return nil, e
			}
		}
	}
	return &Drive{File: os.NewFile(uintptr(h), path), Path: path, write: write}, nil
}

type pass struct {
	Len                                        uint16
	Status, Path, Target, Lun, Size, Sense, In byte
	Transfer, Timeout                          uint32
	Offset                                     uintptr
	SenseOffset                                uint32
	CDB                                        [16]byte
}

func (d *Drive) send(c, b []byte, out bool) error {
	buf := make([]byte, 128+len(b))
	p := (*pass)(unsafe.Pointer(&buf[0]))
	p.Len = uint16(unsafe.Sizeof(*p))
	p.Size = byte(len(c))
	p.Sense = 64
	p.In = 2
	p.Transfer = uint32(len(b))
	p.Timeout = 300
	p.SenseOffset = 64
	copy(p.CDB[:], c)
	if len(b) > 0 {
		p.Offset = 128
		p.In = 1
		if out {
			p.In = 0
			copy(buf[128:], b)
		}
	}
	var n uint32
	if e := syscall.DeviceIoControl(syscall.Handle(d.File.Fd()), 0x4d004, &buf[0], uint32(len(buf)), &buf[0], uint32(len(buf)), &n, nil); e != nil {
		return e
	}
	if p.Status != 0 || int(p.Transfer) != len(b) && (out || c[0] == 0x28) {
		return fmt.Errorf("光驱命令 %02X 失败，感测 %02x/%02x/%02x", c[0], buf[66], buf[76], buf[77])
	}
	if !out {
		copy(b, buf[128:])
	}
	return nil
}

func OpenQuiet(path string) (*Drive, error) { return Open(path, false) }
