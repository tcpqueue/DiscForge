package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

// UnmountOptical is used only after confirming a write or maintenance job.
// Match the kernel device number, including when the mount source is a
// /dev/disk/by-* alias. Never pass paths from the mount table to a shell.
func UnmountOptical(ctx context.Context, p string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	n, e := strconv.Atoi(strings.TrimPrefix(p, "/dev/sr"))
	if e != nil || n < 0 || n > 255 || p != "/dev/sr"+strconv.Itoa(n) {
		return fmt.Errorf("无效的目标光驱")
	}
	var st unix.Stat_t
	if e = unix.Lstat(p, &st); e != nil {
		return e
	}
	if st.Mode&unix.S_IFMT != unix.S_IFBLK || unix.Major(st.Rdev) != 11 || int(unix.Minor(st.Rdev)) != n {
		return fmt.Errorf("无法确认目标光驱 %s", p)
	}
	check := func() (bool, error) {
		data, err := os.ReadFile("/proc/self/mountinfo")
		if err != nil {
			return false, fmt.Errorf("无法检查目标光驱挂载状态：%w", err)
		}
		return opticalMount(string(data), n)
	}
	return unmountForWrite(ctx, p, check, requestUnmount)
}

func opticalMount(data string, number int) (bool, error) {
	dev := "11:" + strconv.Itoa(number)
	seen := false
	for _, line := range strings.Split(data, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		a := strings.Fields(left)
		if len(a) < 3 || a[2] != dev {
			continue
		}
		b := strings.Fields(right)
		if !ok || len(a) < 6 || len(b) < 3 || a[3] != "/" || (b[0] != "udf" && b[0] != "iso9660") || seen {
			return false, fmt.Errorf("目标光盘有多个挂载点或挂载方式不受支持，请检查后手动卸载")
		}
		seen = true
	}
	return seen, nil
}

func requestUnmount(ctx context.Context, p string) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return err
	}
	path := dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/" + strings.TrimPrefix(p, "/dev/"))
	obj := conn.Object("org.freedesktop.UDisks2", path)
	// No force, lazy unmount, eject or change to system mount policies.
	return obj.CallWithContext(ctx, "org.freedesktop.UDisks2.Filesystem.Unmount", 0, map[string]dbus.Variant{}).Err
}

func unmountForWrite(ctx context.Context, p string, check func() (bool, error), unmount func(context.Context, string) error) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	mounted, err := check()
	if err != nil || !mounted {
		return err
	}
	call, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if e := call.Err(); e != nil {
		return e
	}
	err = unmount(call, p)
	if e := call.Err(); e != nil {
		return fmt.Errorf("自动卸载已取消或超时，未开始写入：%w", e)
	}
	if err != nil {
		var remote dbus.Error
		if !errors.As(err, &remote) {
			return fmt.Errorf("无法通过系统自动卸载 %s，请检查 UDisks2：%w", p, err)
		}
		switch remote.Name {
		case "org.freedesktop.UDisks2.Error.NotMounted":
			// Another process may have finished the unmount; verify below.
		case "org.freedesktop.UDisks2.Error.DeviceBusy":
			return fmt.Errorf("光盘 %s 正被占用，请关闭使用该盘的文件或窗口后重试。未开始写入", p)
		case "org.freedesktop.UDisks2.Error.NotAuthorized", "org.freedesktop.UDisks2.Error.NotAuthorizedCanObtain", "org.freedesktop.UDisks2.Error.NotAuthorizedDismissed":
			return fmt.Errorf("系统未授权卸载 %s，请允许卸载或在文件管理器中手动卸载后重试", p)
		default:
			return fmt.Errorf("系统无法自动卸载 %s，请手动卸载后重试：%w", p, err)
		}
	}
	mounted, err = check()
	if err != nil {
		return err
	}
	if mounted {
		return fmt.Errorf("目标光盘 %s 仍处于挂载状态，已停止写入准备。请关闭占用该盘的程序后重试", p)
	}
	return ctx.Err()
}
