package storage

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var getFree = kernel.NewProc("GetDiskFreeSpaceExW")
var moveFile = kernel.NewProc("MoveFileExW")

// Win32 APIs called directly do not get the os package's extended-path
// conversion. Use an absolute path, including for Windows 7 and UNC shares.
func winPath(path string, dir bool) (*uint16, error) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	if len(abs) >= 248 && !strings.HasPrefix(abs, `\\?\`) && !strings.HasPrefix(abs, `\\.\`) {
		if strings.HasPrefix(abs, `\\`) {
			abs = `\\?\UNC\` + abs[2:]
		} else {
			abs = `\\?\` + abs
		}
	}
	if dir && !strings.HasSuffix(abs, `\`) {
		abs += `\`
	}
	return syscall.UTF16PtrFromString(abs)
}
func checkPublish(dir string) error { return nil }
func volumeID(dir string) (uint64, error) {
	f, e := os.Open(dir)
	if e != nil {
		return 0, e
	}
	defer f.Close()
	var info syscall.ByHandleFileInformation
	if e = syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &info); e != nil {
		return 0, e
	}
	return uint64(info.VolumeSerialNumber), nil
}

func available(dir string) (uint64, error) {
	p, e := winPath(dir, true)
	if e != nil {
		return 0, e
	}
	var n uint64
	if ok, _, err := getFree.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&n)), 0, 0); ok == 0 {
		return 0, err
	}
	return n, nil
}

// Windows flushes the file handle before closing and uses a write-through rename.
func SyncDir(dir string) error      { return nil }
func Replace(from, to string) error { return move(from, to, 1) }
func Publish(from, to string) error { return move(from, to, 0) }
func move(from, to string, flags uintptr) error {
	a, e := winPath(from, false)
	if e != nil {
		return e
	}
	b, e := winPath(to, false)
	if e != nil {
		return e
	}
	const writeThrough = 8
	if ok, _, err := moveFile.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), flags|writeThrough); ok == 0 {
		return err
	}
	return nil
}
