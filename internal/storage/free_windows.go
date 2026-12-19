package storage

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var getFree = kernel.NewProc("GetDiskFreeSpaceExW")
var moveFile = kernel.NewProc("MoveFileExW")

func available(dir string) (uint64, error) {
	path, e := filepath.Abs(dir)
	if e != nil {
		return 0, e
	}
	if path[len(path)-1] != '\\' {
		path += "\\"
	}
	p, e := syscall.UTF16PtrFromString(path)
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
func SyncDir(dir string) error { return nil }
func Replace(from, to string) error {
	a, e := syscall.UTF16PtrFromString(from)
	if e != nil {
		return e
	}
	b, e := syscall.UTF16PtrFromString(to)
	if e != nil {
		return e
	}
	const replaceExisting, writeThrough = 1, 8
	if ok, _, err := moveFile.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), replaceExisting|writeThrough); ok == 0 {
		return err
	}
	return nil
}
