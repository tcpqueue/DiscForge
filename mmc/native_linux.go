package mmc

import (
	"fmt"
	"github.com/godbus/dbus/v5"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func Drives() []string { a, _ := filepath.Glob("/dev/sr[0-9]*"); return a }
func Open(path string, write bool) (*Drive, error) {
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(p, "/dev/sr") {
		return nil, fmt.Errorf("不是光驱")
	}
	flags := syscall.O_NONBLOCK
	if write {
		flags |= syscall.O_RDWR | syscall.O_EXCL
	}
	f, e := os.OpenFile(p, flags, 0)
	if os.IsPermission(e) {
		return authorizedDrive(p, write)
	}
	if e != nil {
		return nil, e
	}
	return &Drive{File: f, Path: p, write: write}, nil
}

type sg struct {
	ID, Direction                int32
	Len, Max                     byte
	Vectors                      uint16
	Size                         uint32
	Data, Command, Sense         *byte
	Timeout, Flags, Pack         uint32
	User                         uintptr
	Status, Masked, Msg, Written byte
	Host, Driver                 uint16
	Residual                     int32
	Duration, Info               uint32
}

func (d *Drive) send(c, b []byte, out bool) error {
	var sense [64]byte
	q := sg{ID: 'S', Direction: -1, Len: byte(len(c)), Max: 64, Size: uint32(len(b)), Command: &c[0], Sense: &sense[0], Timeout: 300000}
	if len(b) > 0 {
		q.Data = &b[0]
		q.Direction = -3
		if out {
			q.Direction = -2
		}
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, d.File.Fd(), 0x2285, uintptr(unsafe.Pointer(&q)))
	runtime.KeepAlive(d)
	runtime.KeepAlive(b)
	runtime.KeepAlive(c)
	if errno != 0 {
		return errno
	}
	if q.Status != 0 || q.Host != 0 || q.Driver != 0 || q.Residual != 0 && (out || c[0] == 0x28) {
		return fmt.Errorf("光驱命令 %02X 失败，状态 %02x，感测 %02x/%02x/%02x", c[0], q.Status, sense[2], sense[12], sense[13])
	}
	return nil
}

// Ask the system agent for a descriptor. Never change device modes or groups.
func authorizedDrive(p string, write bool) (*Drive, error) {
	conn, e := dbus.SystemBus()
	if e != nil {
		return nil, e
	}
	o := conn.Object("org.freedesktop.UDisks2", dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/"+filepath.Base(p)))
	mode := "r"
	flags := syscall.O_NONBLOCK | syscall.O_CLOEXEC
	if write {
		mode = "rw"
		flags |= syscall.O_EXCL
	}
	var fd dbus.UnixFD
	e = o.Call("org.freedesktop.UDisks2.Block.OpenDevice", 0, mode, map[string]dbus.Variant{"flags": dbus.MakeVariant(int32(flags))}).Store(&fd)
	if e != nil || fd < 0 {
		return nil, fmt.Errorf("未取得光驱权限，请检查 UDisks2 和光驱访问权限：%v", e)
	}
	f := os.NewFile(uintptr(fd), p)
	st, e := f.Stat()
	orig, err := os.Stat(p)
	if e != nil || err != nil || !os.SameFile(st, orig) {
		f.Close()
		return nil, fmt.Errorf("授权设备不匹配")
	}
	return &Drive{File: f, Path: p, write: write}, nil
}

func OpenQuiet(path string) (*Drive, error) {
	if filepath.Dir(path) != "/dev" || !strings.HasPrefix(path, "/dev/sr") {
		return nil, fmt.Errorf("无效光驱")
	}
	f, e := os.OpenFile(path, syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	return &Drive{File: f, Path: path}, nil
}
