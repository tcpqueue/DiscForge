package storage

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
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

// A volume serial can be zero or cloned. Resolve the open directory
// instead, including mount points and links. SMB has no local volume GUID.
func volumeID(dir string) (string, error) {
	f, e := os.Open(dir)
	if e != nil {
		return "", e
	}
	defer f.Close()
	const volumeNameGUID = 1
	const fileNameOpened = 8
	buf := make([]uint16, 512)
	for _, flags := range []uint32{volumeNameGUID, fileNameOpened} {
		for {
			n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &buf[0], uint32(len(buf)), flags)
			if err != nil || n == 0 || n > 32768 {
				break
			}
			if int(n) >= len(buf) {
				buf = make([]uint16, n+1)
				continue
			}
			if id := volumeKey(windows.UTF16ToString(buf[:n])); id != "" {
				return id, nil
			}
			break
		}
	}
	// Some network redirectors and virtual filesystems cannot report
	// either name. Compare absolute directory paths case-insensitively.
	return fallbackVolumeID(dir)
}

func fallbackVolumeID(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return "path:" + strings.ToLower(abs), nil
}

func volumeKey(path string) string {
	path = strings.ToLower(path)
	const guid = `\\?\volume{`
	if strings.HasPrefix(path, guid) {
		id, _, ok := strings.Cut(path[len(guid):], `}\`)
		if ok && len(id) == 36 {
			return "guid:" + id
		}
	}
	const unc = `\\?\unc\`
	if strings.HasPrefix(path, unc) {
		server, rest, _ := strings.Cut(path[len(unc):], `\`)
		share, _, _ := strings.Cut(rest, `\`)
		if server != "" && share != "" {
			return "unc:" + server + `\` + share
		}
	}
	return ""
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
