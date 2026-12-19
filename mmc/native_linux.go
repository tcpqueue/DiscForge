package mmc

import (
	"fmt"
	"github.com/godbus/dbus/v5"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

func opticalDevice(p string) (int, bool) {
	n, e := strconv.Atoi(strings.TrimPrefix(p, "/dev/sr"))
	return n, e == nil && n >= 0 && n <= 255 && p == "/dev/sr"+strconv.Itoa(n)
}
func checkedDrive(f *os.File, p string, write bool) (*Drive, error) {
	n, ok := opticalDevice(p)
	var st syscall.Stat_t
	if !ok || syscall.Fstat(int(f.Fd()), &st) != nil || st.Mode&syscall.S_IFMT != syscall.S_IFBLK || st.Rdev != uint64(11<<8|n) {
		f.Close()
		return nil, fmt.Errorf("设备不是系统光驱")
	}
	return (&Drive{File: f, Path: p, write: write}).protectTray()
}
func Drives() []string {
	paths, _ := filepath.Glob("/dev/sr[0-9]*")
	var a []string
	for _, p := range paths {
		if _, ok := opticalDevice(p); ok {
			a = append(a, p)
		}
	}
	return a
}
func Open(path string, write bool) (*Drive, error) {
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if _, ok := opticalDevice(p); !ok {
		return nil, fmt.Errorf("不是光驱")
	}
	flags := syscall.O_NONBLOCK | syscall.O_NOFOLLOW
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
	return checkedDrive(f, p, write)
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

// Linux sg_io_hdr_t is 64 bytes on ILP32 and 88 on LP64.
const sgSize = 64 + 6*(unsafe.Sizeof(uintptr(0))-4)

var _ [sgSize]byte = [unsafe.Sizeof(sg{})]byte{}
var _ [24 + 5*unsafe.Sizeof(uintptr(0))]byte = [unsafe.Offsetof(sg{}.Status)]byte{}

func (d *Drive) send(c, b []byte, out bool) error {
	var sense [64]byte
	q := sg{ID: 'S', Direction: -1, Len: byte(len(c)), Max: 64, Size: uint32(len(b)), Command: &c[0], Sense: &sense[0], Timeout: commandTimeout(c[0]) * 1000}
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
	if q.Host != 0 || (q.Driver != 0 && q.Driver != 8) || int(q.Written) > len(sense) {
		return fmt.Errorf("光驱命令 %02X 传输失败，主机 %04x，驱动 %04x", c[0], q.Host, q.Driver)
	}
	if q.Status != 0 || q.Driver != 0 {
		if e := commandFailure(c[0], q.Status, sense[:q.Written]); e != nil {
			return e
		}
	}
	return checkTransfer(c[0], b, len(b)-int(q.Residual), out)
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
	return checkedDrive(f, p, write)
}

func OpenQuiet(path string) (*Drive, error) {
	if _, ok := opticalDevice(path); !ok {
		return nil, fmt.Errorf("无效光驱")
	}
	f, e := os.OpenFile(path, syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, e
	}
	return checkedDrive(f, path, false)
}
