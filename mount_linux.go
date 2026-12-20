package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"github.com/godbus/dbus/v5"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var mountMu sync.Mutex

type mountRef struct{ id, path string }

var owned = map[string]mountRef{}
var unquoteMount = strings.NewReplacer("\\040", " ", "\\011", "\t", "\\012", "\n", "\\134", "\\")

func findMount(data, dev string, udfOnly bool) mountRef {
	for _, line := range strings.Split(data, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		a, b := strings.Fields(left), strings.Fields(right)
		if len(a) >= 5 && len(b) >= 2 && unquoteMount.Replace(b[1]) == dev && (!udfOnly || b[0] == "udf") {
			return mountRef{a[0], unquoteMount.Replace(a[4])}
		}
	}
	return mountRef{}
}
func currentMount(dev string, udfOnly bool) mountRef {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	return findMount(string(b), dev, udfOnly)
}
func releaseMounted() {
	mountMu.Lock()
	defer mountMu.Unlock()
	for _, cancel := range pendingMounts {
		cancel()
	}
	for p, m := range sessions {
		delete(sessions, p)
		m.in.Close()
	}
	for p := range owned {
		releaseLocked(p)
	}
}
func releaseForDevice(p string) error {
	mountMu.Lock()
	defer mountMu.Unlock()
	return releaseLocked(p)
}

// Only an explicit unmount action may operate on another program's mount.
func releaseLocked(p string) error {
	if pendingMounts[p] != nil {
		return fmt.Errorf("光驱正在等待挂载授权，请先取消挂载")
	}
	if err := closeSession(p); err != nil {
		return err
	}
	if ref, ok := owned[p]; ok {
		if ref == currentMount(p, true) {
			if _, err := mountLocked(p, true); err != nil {
				return err
			}
		}
		delete(owned, p)
	}
	if m := currentMount(p, false); m.path != "" {
		return fmt.Errorf("光驱仍挂载在 %s，请先在文件管理器中卸载", m.path)
	}
	return nil
}
func mount(p string, unmount bool) (string, error) {
	mountMu.Lock()
	defer mountMu.Unlock()
	return mountLocked(p, unmount)
}
func mountLocked(p string, unmount bool) (string, error) {
	if pendingMounts[p] != nil {
		return "", fmt.Errorf("光驱正在等待挂载授权")
	}
	if unmount && sessions[p] != nil {
		return "已卸载", closeSession(p)
	}
	if !unmount {
		if ref := currentMount(p, true); ref.path != "" {
			return ref.path, nil
		}
	}
	conn, e := dbus.SystemBus()
	if e != nil {
		return "", e
	}
	o := conn.Object("org.freedesktop.UDisks2", dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/"+filepath.Base(p)))
	options := map[string]dbus.Variant{}
	if unmount {
		e = o.Call("org.freedesktop.UDisks2.Filesystem.Unmount", 0, options).Err
		if e == nil {
			delete(owned, p)
		}
		return "已卸载", e
	}
	options["options"] = dbus.MakeVariant("ro,nosuid,nodev,noexec")
	options["fstype"] = dbus.MakeVariant("udf")
	var path string
	e = o.Call("org.freedesktop.UDisks2.Filesystem.Mount", 0, options).Store(&path)
	if e != nil {
		return "", fmt.Errorf("系统未能挂载 UDF。可尝试光驱工具中的历史轨道。%w", e)
	}
	ref := currentMount(p, true)
	if path == "" || path != ref.path {
		return "", fmt.Errorf("未确认 UDF 挂载目录")
	}
	owned[p] = ref
	return path, nil
}

type sessionMount struct {
	in    io.WriteCloser
	ref   mountRef
	reply chan string
	done  chan struct{}
	err   error
}

var sessions = map[string]*sessionMount{}
var pendingMounts = map[string]context.CancelFunc{}

// Do not hold mountMu across the desktop authorization prompt. Only the
// startup phase is scoped to the task, a successful session outlives it.
func sessionUDF(ctx context.Context, p string) (string, error) {
	if !strings.HasPrefix(p, "/dev/sr") {
		return "", fmt.Errorf("无效光驱")
	}
	mountMu.Lock()
	if pendingMounts[p] != nil {
		mountMu.Unlock()
		return "", fmt.Errorf("正在等待该光驱的授权")
	}
	if m := sessions[p]; m != nil {
		select {
		case <-m.done:
			delete(sessions, p)
			m.in.Close()
		default:
			if currentMount(p, true) == m.ref {
				mountMu.Unlock()
				return m.ref.path, nil
			}
			if e := closeSession(p); e != nil {
				mountMu.Unlock()
				return "", e
			}
		}
	}
	if currentMount(p, true).path != "" {
		mountMu.Unlock()
		return "", fmt.Errorf("该光驱已挂载 UDF，请先卸载再指定会话")
	}
	startup, cancel := context.WithCancel(ctx)
	pendingMounts[p] = cancel
	mountMu.Unlock()
	defer func() { mountMu.Lock(); delete(pendingMounts, p); mountMu.Unlock(); cancel() }()
	if e := startup.Err(); e != nil {
		return "", e
	}
	cmd := exec.Command("/usr/bin/pkexec", "--disable-internal-agent", "/usr/lib/discforge/udfmount", strings.TrimPrefix(p, "/dev/sr"))
	m, e := startSession(startup, cmd)
	if e != nil {
		return "", e
	}
	mountMu.Lock()
	defer mountMu.Unlock()
	if e = startup.Err(); e != nil {
		m.in.Close()
		return "", e
	}
	ref := currentMount(p, true)
	if ref.path != m.ref.path || !strings.HasPrefix(ref.path, "/run/discforge-udf-") || filepath.Base(ref.path) != "disc" || filepath.Dir(filepath.Dir(ref.path)) != "/run" {
		m.in.Close()
		return "", fmt.Errorf("未确认私有挂载路径，请检查挂载助手版本")
	}
	m.ref = ref
	sessions[p] = m
	return ref.path, nil
}

func startSession(ctx context.Context, cmd *exec.Cmd) (*sessionMount, error) {
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		return nil, e
	}
	var errText bytes.Buffer
	cmd.Stderr = &errText
	if e = cmd.Start(); e != nil {
		in.Close()
		out.Close()
		return nil, e
	}
	m := &sessionMount{in: in, done: make(chan struct{}), reply: make(chan string, 1)}
	go func() {
		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			m.reply <- scanner.Text()
		}
		m.err = cmd.Wait()
		if m.err != nil {
			m.err = fmt.Errorf("挂载助手执行失败：%w %s", m.err, strings.TrimSpace(errText.String()))
		}
		close(m.done)
	}()
	select {
	case <-ctx.Done():
		// Closing stdin also releases a privileged child we cannot signal.
		in.Close()
		_ = cmd.Process.Signal(os.Interrupt)
		return nil, ctx.Err()
	case <-m.done:
		in.Close()
		if m.err != nil {
			return nil, m.err
		}
		return nil, fmt.Errorf("未取得授权或挂载失败，请检查 polkit 认证代理")
	case path := <-m.reply:
		m.ref.path = path
		return m, nil
	}
}
func closeSession(p string) error {
	m := sessions[p]
	if m == nil {
		return nil
	}
	select {
	case <-m.done:
	default:
		if _, e := io.WriteString(m.in, "unmount\n"); e != nil {
			return fmt.Errorf("无法通知挂载助手：%w", e)
		}
	}
	select {
	case msg := <-m.reply:
		if msg == "busy" {
			return fmt.Errorf("挂载目录仍被占用，请关闭文件管理器及使用光盘的程序，再重试卸载")
		}
		return fmt.Errorf("无法卸载光盘，已停止操作")
	case <-time.After(5 * time.Second):
		return fmt.Errorf("卸载尚未完成，请稍后重试")
	case <-m.done:
		delete(sessions, p)
		m.in.Close()
		if m.err != nil {
			return m.err
		}
		if currentMount(p, true) == m.ref {
			return fmt.Errorf("光盘仍处于挂载状态")
		}
		return nil
	}
}
