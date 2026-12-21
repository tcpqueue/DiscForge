package mmc

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var getDriveType = kernel.NewProc("GetDriveTypeW")
var logicalDrives = kernel.NewProc("GetLogicalDrives")

func opticalPath(path string) bool {
	if len(path) != 2 || path[0] < 'A' || path[0] > 'Z' || path[1] != ':' {
		return false
	}
	w, _ := syscall.UTF16PtrFromString(path + "\\")
	typ, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(w)))
	return typ == 5
}

func Drives() []string {
	var a []string
	used := map[string]bool{}
	mask, _, _ := logicalDrives.Call()
	for l := 'A'; l <= 'Z'; l++ {
		if mask != 0 && mask&(1<<(l-'A')) == 0 {
			continue
		}
		p := string(l) + ":"
		if opticalPath(p) {
			a = append(a, p)
			target := cdTarget(p)
			if target != "" {
				used[target] = true
			}
		}
	}
	for _, name := range deviceNames("") {
		if !isCDName(name) {
			continue
		}
		if target := cdTarget(name); target != "" && !used[target] {
			a = append(a, name)
			used[target] = true
		}
	}
	return a
}
func Open(path string, write bool) (*Drive, error) { return openOpticalHandle(path, write) }

type pass struct {
	Len                                        uint16
	Status, Path, Target, Lun, Size, Sense, In byte
	Transfer, Timeout                          uint32
	Offset                                     uintptr
	SenseOffset                                uint32
	CDB                                        [16]byte
}

// SCSI_PASS_THROUGH includes pointer alignment before DataBufferOffset.
const passSize = 44 + 3*(unsafe.Sizeof(uintptr(0))-4)

var _ [passSize]byte = [unsafe.Sizeof(pass{})]byte{}
var _ [20 + 2*unsafe.Sizeof(uintptr(0))]byte = [unsafe.Offsetof(pass{}.CDB)]byte{}

func (d *Drive) send(c, b []byte, out bool) error {
	buf := make([]byte, 128+len(b))
	p := (*pass)(unsafe.Pointer(&buf[0]))
	p.Len = uint16(unsafe.Sizeof(*p))
	p.Size = byte(len(c))
	p.Sense = 64
	p.In = 2
	p.Transfer = uint32(len(b))
	p.Timeout = commandTimeout(c[0])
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
	runtime.KeepAlive(d)
	if n < uint32(unsafe.Sizeof(*p)) || n > uint32(len(buf)) {
		return fmt.Errorf("未收到完整的光驱响应头")
	}
	if p.Status != 0 {
		var sense []byte
		if p.SenseOffset == 64 && p.Sense <= 64 && int(n) >= 64+int(p.Sense) {
			sense = buf[64 : 64+int(p.Sense)]
		}
		if e := commandFailure(c[0], p.Status, sense); e != nil {
			return e
		}
	}
	return passReply(c[0], b, buf, int(n), int(p.Transfer), int(p.Offset), out)
}

func OpenQuiet(path string) (*Drive, error) { return Open(path, false) }

var queryDOS = kernel.NewProc("QueryDosDeviceW")

// Only use exact optical-device names published by the OS. Never pass a
// user-supplied arbitrary device path through to CreateFile.
func deviceNames(alias string) []string {
	var p *uint16
	if alias != "" {
		p, _ = syscall.UTF16PtrFromString(alias)
	}
	buf := make([]uint16, 32768)
	n, _, _ := queryDOS.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || n > uintptr(len(buf)) {
		return nil
	}
	var out []string
	for data := buf[:n]; len(data) > 0 && data[0] != 0; {
		i := 0
		for i < len(data) && data[i] != 0 {
			i++
		}
		out = append(out, syscall.UTF16ToString(data[:i]))
		if i == len(data) {
			break
		}
		data = data[i+1:]
	}
	return out
}
func isCDName(s string) bool {
	if len(s) < 6 || !strings.EqualFold(s[:5], "CdRom") {
		return false
	}
	n, e := strconv.Atoi(s[5:])
	return e == nil && n >= 0 && n <= 255 && strconv.Itoa(n) == s[5:]
}
func cdTarget(name string) string {
	paths := deviceNames(name)
	if len(paths) == 0 {
		return ""
	}
	const prefix = "\\Device\\"
	p := paths[0]
	if len(p) <= len(prefix) || !strings.EqualFold(p[:len(prefix)], prefix) || !isCDName(p[len(prefix):]) {
		return ""
	}
	return strings.ToLower(p)
}

// Only an invalid file object at the class lock qualifies for IMAPI2.
// Never retry failed commands or a rejected volume lock on a second path.
func recorderForLockError(err error, id []byte, target string) (uint32, bool) {
	if err != windows.ERROR_INVALID_HANDLE || len(id) != 12 || binary.LittleEndian.Uint32(id) != 2 {
		return 0, false
	}
	num := binary.LittleEndian.Uint32(id[4:])
	if num > 255 || !strings.EqualFold(target, fmt.Sprintf("\\Device\\CdRom%d", num)) {
		return 0, false
	}
	return num, true
}

func openOpticalHandle(path string, write bool) (*Drive, error) {
	letter := opticalPath(path)
	if !letter && (!isCDName(path) || cdTarget(path) == "" || !strings.EqualFold(cdTarget(path), "\\Device\\"+path)) {
		return nil, fmt.Errorf("未找到系统光驱")
	}
	p, _ := syscall.UTF16PtrFromString("\\\\.\\" + path)
	h, e := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 3, nil, 3, 0, 0)
	if e != nil {
		return nil, e
	}
	var n uint32
	var id [12]byte
	e = syscall.DeviceIoControl(h, 0x2d1080, nil, 0, &id[0], 12, &n, nil)
	verified := e == nil && n == 12
	if e == nil && (!verified || binary.LittleEndian.Uint32(id[:]) != 2) || e != nil && !letter {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("设备类型并非可确认的光驱")
	}
	var query, desc [64]byte
	query[0] = 1 // StorageAdapterProperty
	limit := 0
	if syscall.DeviceIoControl(h, 0x2d1400, &query[0], 12, &desc[0], 64, &n, nil) == nil && n >= 12 {
		limit = int(binary.LittleEndian.Uint32(desc[8:]))
	}
	if write {
		for _, code := range []uint32{0x90018, 0x90020} {
			if e = syscall.DeviceIoControl(h, code, nil, 0, nil, 0, &n, nil); e != nil {
				syscall.CloseHandle(h)
				return nil, fmt.Errorf("无法锁定或卸载光盘卷，请关闭正在使用该盘的程序后重试：%w", e)
			}
		}
		// ExclusiveAccessLockDevice without IGNORE_VOLUME. The OS releases
		// this per-file-object lock on handle cleanup, including process exit.
		var lock [72]byte
		lock[0] = 1
		copy(lock[8:], "DiscForge")
		e = syscall.DeviceIoControl(h, 0x2c05c, &lock[0], 72, nil, 0, &n, nil)
		if e != nil && e != syscall.Errno(1) && e != syscall.Errno(50) {
			syscall.CloseHandle(h)
			if verified && e == windows.ERROR_INVALID_HANDLE {
				target := cdTarget(path)
				number, ok := recorderForLockError(e, id[:], target)
				if !ok {
					return nil, fmt.Errorf("无法核对光驱编号，请刷新后重试")
				}
				return openRecorder(path, target, number, limit)
			}
			return nil, fmt.Errorf("光驱独占锁失败：%w", e)
		}
	}
	return (&Drive{File: os.NewFile(uintptr(h), path), Path: path, write: write, maxTransfer: limit}).protectTray()
}
