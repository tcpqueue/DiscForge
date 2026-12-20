// The installed helper has no setuid bit. The desktop can start it through
// the operating system's interactive authorization agent for a single drive.
package main

import (
	"bufio"
	"context"
	"discforge/disc"
	"discforge/mmc"
	"encoding/binary"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

func caller(raw string) (uint32, uint32, error) {
	uid, e := strconv.ParseUint(raw, 10, 32)
	if e != nil || uid >= 1<<32-1 || strconv.FormatUint(uid, 10) != raw {
		return 0, 0, fmt.Errorf("缺少有效的授权用户编号")
	}
	// The packaged helper uses libc/NSS. Pipe ownership is not proof
	// of a caller's primary group (e.g. a passed or inherited descriptor).
	u, e := user.LookupId(raw)
	if e != nil {
		return 0, 0, e
	}
	gid, e := strconv.ParseUint(u.Gid, 10, 32)
	if e != nil || gid >= 1<<32-1 {
		return 0, 0, fmt.Errorf("无效的用户组")
	}
	return uint32(uid), uint32(gid), nil
}

// Keep the parent root-owned. Its search-only ACL lets the authorized
// user reach the disc but never substitute a symlink for the mount point.
func allowCaller(path string, uid uint32) error {
	if uid == 0 {
		return nil
	}
	const none = ^uint32(0)
	acl := make([]byte, 4+5*8)
	binary.LittleEndian.PutUint32(acl, 2)
	for i, a := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{1, 7, none}, {2, 1, uid}, {4, 0, none}, {16, 1, none}, {32, 0, none},
	} {
		p := acl[4+8*i:]
		binary.LittleEndian.PutUint16(p, a.tag)
		binary.LittleEndian.PutUint16(p[2:], a.perm)
		binary.LittleEndian.PutUint32(p[4:], a.id)
	}
	if e := unix.Setxattr(path, "system.posix_acl_access", acl, 0); e != nil {
		return fmt.Errorf("无法隔离挂载目录的访问权限：%w", e)
	}
	return nil
}

func run() (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGPIPE)
	defer stop()
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		return fmt.Errorf("需要系统授权与一个光驱编号")
	}
	uid, gid, e := caller(os.Getenv("PKEXEC_UID"))
	if e != nil {
		return e
	}
	n, e := strconv.Atoi(os.Args[1])
	if e != nil || n < 0 || n > 255 {
		return fmt.Errorf("无效设备编号")
	}
	dev := fmt.Sprintf("/dev/sr%d", n)
	// Authorization may have completed after the desktop cancelled.
	// Do not start an optical probe if the controller is already gone.
	poll := []unix.PollFd{{Fd: int32(os.Stdin.Fd()), Events: unix.POLLIN}}
	if _, e = unix.Poll(poll, 0); e != nil {
		return e
	}
	if poll[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
		return context.Canceled
	}
	d, e := mmc.OpenQuiet(dev)
	if e != nil {
		return e
	}
	defer d.Close()
	d.Context = ctx
	var st syscall.Stat_t
	if e = syscall.Fstat(int(d.File.Fd()), &st); e != nil {
		return e
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFBLK || st.Rdev != uint64(11<<8|n) {
		return fmt.Errorf("只允许系统光驱")
	}
	if e = d.Ready(); e != nil {
		return e
	}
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
	if e = d.Close(); e != nil {
		return e
	}
	parent, e := os.MkdirTemp("/run", "discforge-udf-")
	if e != nil {
		return e
	}
	defer os.Remove(parent)
	if e = allowCaller(parent, uid); e != nil {
		return e
	}
	dir := filepath.Join(parent, "disc")
	if e = os.Mkdir(dir, 0700); e != nil {
		return e
	}
	defer os.Remove(dir)
	flags := uintptr(syscall.MS_RDONLY | syscall.MS_NODEV | syscall.MS_NOSUID | syscall.MS_NOEXEC)
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = syscall.Mount(dev, dir, "udf", flags, fmt.Sprintf("bs=2048,session=%d,iocharset=utf8,uid=%d,gid=%d", lba, uid, gid)); e != nil {
		return e
	}
	mounted := true
	defer func() {
		if !mounted {
			return
		}
		// Parent vanished or termination signal. Try an ordinary unmount
		// first. A detached mount can never acknowledge an explicit release.
		x := syscall.Unmount(dir, 0)
		if x == syscall.EBUSY {
			x = syscall.Unmount(dir, syscall.MNT_DETACH)
		}
		if x != nil && x != syscall.EINVAL && x != syscall.ENOENT {
			err = x
		}
	}()
	if _, e = fmt.Println(dir); e != nil {
		return e
	}
	requests := make(chan struct{})
	go func() {
		defer close(requests)
		s := bufio.NewScanner(os.Stdin)
		for s.Scan() {
			if s.Text() != "unmount" {
				return
			}
			select {
			case requests <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-requests:
			if !ok {
				return nil
			}
			x := syscall.Unmount(dir, 0)
			switch x {
			case nil, syscall.EINVAL, syscall.ENOENT:
				mounted = false
				return nil
			case syscall.EBUSY:
				_, e = fmt.Println("busy")
			default:
				_, e = fmt.Println("error")
			}
			if e != nil {
				return e
			}
		}
	}
}

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
