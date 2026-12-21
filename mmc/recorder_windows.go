package mmc

// The file object of a mounted CDFS volume is not always a valid CD-ROM
// class lock owner, even after FSCTL_LOCK_VOLUME and FSCTL_DISMOUNT_VOLUME.
// In that case let the selected Windows recorder own both the lock and
// the transport. The MMC commands, medium checks and write plan stay in Go.

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createCOM  = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	automation = windows.NewLazySystemDLL("oleaut32.dll")
	allocBSTR  = automation.NewProc("SysAllocString")
	freeBSTR   = automation.NewProc("SysFreeString")
)

// imapi2.h. IDiscMaster2 and IDiscRecorder2 derive from IDispatch.
// IDiscRecorder2Ex derives directly from IUnknown.
const (
	queryInterface         = 0
	releaseInterface       = 2
	masterItem             = 8
	masterCount            = 9
	acquireExclusive       = 9
	releaseExclusive       = 10
	initializeRecorder     = 13
	legacyDeviceNumber     = 21
	sendNoData             = 3
	sendToDevice           = 4
	getFromDevice          = 5
	maxPageAlignedTransfer = 20
)

type imapiObject struct{ table *[22]uintptr }

func imapiGUID(id uint32) windows.GUID {
	return windows.GUID{Data1: 0x27354100 + id, Data2: 0x7f64, Data3: 0x5b0f, Data4: [8]byte{0x8f, 0, 0x5d, 0x77, 0xaf, 0xbe, 0x26, 0x1e}}
}

// The caller converts buffer pointers to uintptr in the call expression.
// Keep them off the movable Go stack until the synchronous COM call returns.
//
//go:uintptrescapes
func (o *imapiObject) call(method int, args ...uintptr) uint32 {
	hr, _, _ := syscall.SyscallN(o.table[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	runtime.KeepAlive(o)
	return uint32(hr)
}
func (o *imapiObject) release() { o.call(releaseInterface) }

func newIMAPI(class, iface uint32) (*imapiObject, error) {
	cls, iid := imapiGUID(class), imapiGUID(iface)
	var obj *imapiObject
	hr, _, _ := createCOM.Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&obj)))
	if uint32(hr) != 0 || obj == nil {
		return nil, fmt.Errorf("无法打开 Windows 光驱接口 IMAPI2 (0x%08X)", uint32(hr))
	}
	return obj, nil
}

func (o *imapiObject) isRecorder(number uint32) bool {
	var got int32 = -1
	return o.call(legacyDeviceNumber, uintptr(unsafe.Pointer(&got))) == 0 && got >= 0 && uint32(got) == number
}

func findRecorder(number uint32) (*imapiObject, error) {
	master, err := newIMAPI(0x2e, 0x30)
	if err != nil {
		return nil, err
	}
	defer master.release()
	var count int32
	if master.call(masterCount, uintptr(unsafe.Pointer(&count))) != 0 || count < 1 || count > 256 {
		return nil, fmt.Errorf("Windows 未返回有效的光驱列表")
	}
	// Enumeration order is unrelated to the device number. Never pick the
	// first drive or match by model, which can be shared by two drives.
	for i := int32(0); i < count; i++ {
		var name uintptr
		if master.call(masterItem, uintptr(i), uintptr(unsafe.Pointer(&name))) != 0 || name == 0 {
			continue
		}
		rec, err := newIMAPI(0x2d, 0x33)
		if err != nil {
			freeBSTR.Call(name)
			return nil, err
		}
		hr := rec.call(initializeRecorder, name)
		freeBSTR.Call(name)
		if hr == 0 && rec.isRecorder(number) {
			return rec, nil
		}
		rec.release()
	}
	return nil, fmt.Errorf("未找到与当前盘符对应的 Windows 光驱，请刷新后重试")
}

func (o *imapiObject) acquire() error {
	owner, _ := syscall.UTF16PtrFromString("DiscForge")
	name, _, _ := allocBSTR.Call(uintptr(unsafe.Pointer(owner)))
	if name == 0 {
		return fmt.Errorf("无法分配光驱会话名称")
	}
	defer freeBSTR.Call(name)
	// VARIANT_FALSE: fail if the volume cannot be dismounted.
	if hr := o.call(acquireExclusive, 0, name); hr != 0 {
		return fmt.Errorf("Windows 未授予独占访问，请关闭正在使用该盘的程序后重试 (IMAPI2 0x%08X)", hr)
	}
	return nil
}

type recorderCommand struct {
	cdb, data []byte
	out       bool
}

type recorderSession struct {
	request chan recorderCommand
	reply   chan error
}

// One OS thread owns the apartment, all its objects and the exclusive lock.
// Drive.mu serializes command/reply pairs and keeps Close out of a transfer.
func openRecorder(path, target string, number uint32, limit int) (*Drive, error) {
	s := &recorderSession{make(chan recorderCommand), make(chan error)}
	d := &Drive{Path: path, write: true, maxTransfer: limit, session: s}
	go func() { s.reply <- s.serve(d, target, number) }()
	if err := <-s.reply; err != nil {
		return nil, err
	}
	return d.protectTray()
}
func (s *recorderSession) close() error {
	close(s.request)
	return <-s.reply
}
func (s *recorderSession) send(c, b []byte, out bool) error {
	s.request <- recorderCommand{c, b, out}
	return <-s.reply
}
func (s *recorderSession) serve(d *Drive, target string, number uint32) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if e := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); e != nil && e != syscall.Errno(windows.S_FALSE) {
		return fmt.Errorf("Windows 光驱接口初始化失败：%w", e)
	}
	defer windows.CoUninitialize()
	rec, e := findRecorder(number)
	if e != nil {
		return e
	}
	defer rec.release()
	iid := imapiGUID(0x32)
	var ex *imapiObject
	if hr := rec.call(queryInterface, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&ex))); hr != 0 || ex == nil {
		return fmt.Errorf("系统光驱不支持直接传输命令 (IMAPI2 0x%08X)", hr)
	}
	defer ex.release()
	if cdTarget(d.Path) != target {
		return ErrMediumChanged
	}
	if e = rec.acquire(); e != nil {
		return e
	}
	defer func() {
		if hr := rec.call(releaseExclusive); hr != 0 {
			err = errors.Join(err, fmt.Errorf("释放光驱独占访问失败 (IMAPI2 0x%08X)", hr))
		}
	}()
	if !rec.isRecorder(number) || cdTarget(d.Path) != target {
		return ErrMediumChanged
	}
	var max uint32
	if ex.call(maxPageAlignedTransfer, uintptr(unsafe.Pointer(&max))) != 0 || max < B {
		return fmt.Errorf("无法确认光驱传输上限")
	}
	if max > 32*B {
		max = 32 * B
	}
	if d.maxTransfer == 0 || d.maxTransfer > int(max) {
		d.maxTransfer = int(max)
	}
	buf := alignedTransfer(d.maxTransfer)
	s.reply <- nil
	for req := range s.request {
		s.reply <- ex.transfer(req, buf)
	}
	return nil
}

func alignedTransfer(n int) []byte {
	page := syscall.Getpagesize()
	raw := make([]byte, n+page-1)
	start := int(-uintptr(unsafe.Pointer(&raw[0])) & uintptr(page-1))
	return raw[start : start+n]
}

func (o *imapiObject) transfer(q recorderCommand, buf []byte) error {
	c, b := q.cdb, q.data
	if len(c) < 6 || len(c) > 16 || len(b) > len(buf) || q.out && len(b) == 0 {
		return fmt.Errorf("光驱命令或缓冲区长度异常")
	}
	var sense [18]byte
	var received, hr uint32
	timeout := uintptr(commandTimeout(c[0]))
	switch {
	case len(b) == 0:
		hr = o.call(sendNoData, uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), uintptr(unsafe.Pointer(&sense[0])), timeout)
	case q.out:
		copy(buf, b)
		hr = o.call(sendToDevice, uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), uintptr(unsafe.Pointer(&sense[0])), timeout, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(b)))
	default:
		hr = o.call(getFromDevice, uintptr(unsafe.Pointer(&c[0])), uintptr(len(c)), uintptr(unsafe.Pointer(&sense[0])), timeout, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&received)))
	}
	return recorderReply(c[0], hr, sense[:], b, buf, received, q.out)
}

func recorderReply(op byte, hr uint32, sense, dst, buf []byte, n uint32, out bool) error {
	switch hr {
	case 0:
	case 0x00aa0200: // S_IMAPI_COMMAND_HAS_SENSE_DATA is not success.
		if e := commandFailure(op, 2, sense); e != nil {
			return e
		}
	case 0xc0aa0202:
		return ErrNoMedia
	case 0xc0aa0205, 0xc0aa0206, 0xc0aa0207:
		if op == 0 {
			return &driveWait{"光驱正在处理任务", -1}
		}
		fallthrough
	default:
		return fmt.Errorf("光驱命令 %02X 失败 (IMAPI2 0x%08X)", op, hr)
	}
	if out || len(dst) == 0 {
		return nil
	}
	if len(dst) > len(buf) || uint64(n) > uint64(len(dst)) {
		return fmt.Errorf("光驱返回的数据长度异常")
	}
	if err := checkTransfer(op, buf[:len(dst)], int(n), false); err != nil {
		return err
	}
	copy(dst, buf[:n])
	return nil
}
