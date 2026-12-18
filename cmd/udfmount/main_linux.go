// The installed helper has no setuid bit. The desktop can start it through
// the operating system's interactive authorization agent for a single drive.
package main

import (
	"discforge/disc"
	"discforge/mmc"
	"fmt"
	"io"
	"os"
	"strconv"
	"syscall"
)

func run() error {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		return fmt.Errorf("需要系统授权与一个光驱编号")
	}
	n, e := strconv.Atoi(os.Args[1])
	if e != nil || n < 0 || n > 255 {
		return fmt.Errorf("无效设备编号")
	}
	dev := fmt.Sprintf("/dev/sr%d", n)
	d, e := mmc.OpenQuiet(dev)
	if e != nil {
		return e
	}
	defer d.Close()
	var st syscall.Stat_t
	if e = syscall.Fstat(int(d.File.Fd()), &st); e != nil {
		return e
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFBLK || st.Rdev != uint64(11<<8|n) {
		return fmt.Errorf("只允许系统光驱")
	}
	d.Ready()
	s, e := d.Probe()
	if e != nil {
		return e
	}
	lba := -1
	for _, x := range s.Starts {
		_, u, e := disc.ScanSessions(d, []int{x})
		if e == nil && u {
			lba = x
			break
		}
	}
	if lba < 0 {
		return fmt.Errorf("未找到 UDF 卷识别序列")
	}
	// Never accept a caller-supplied mount path, options, or session LBA.
	dir, e := os.MkdirTemp("/run", "discforge-udf-")
	if e != nil {
		return e
	}
	defer os.Remove(dir)
	flags := uintptr(syscall.MS_RDONLY | syscall.MS_NODEV | syscall.MS_NOSUID | syscall.MS_NOEXEC)
	if e = syscall.Mount(dev, dir, "udf", flags, fmt.Sprintf("bs=2048,session=%d,iocharset=utf8", lba)); e != nil {
		return e
	}
	defer syscall.Unmount(dir, syscall.MNT_DETACH)
	fmt.Println(dir)
	_, e = io.Copy(io.Discard, os.Stdin)
	return e
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
