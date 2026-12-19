package main

import (
	"bufio"
	"bytes"
	"fmt"
	"github.com/godbus/dbus/v5"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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
	for p := range sessions {
		closeSession(p)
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
	in   io.WriteCloser
	ref  mountRef
	done chan struct{}
	err  error
}

var sessions = map[string]*sessionMount{}

func sessionUDF(p string) (string, error) {
	mountMu.Lock()
	defer mountMu.Unlock()
	if m := sessions[p]; m != nil {
		select {
		case <-m.done:
		default:
			if currentMount(p, true) == m.ref {
				return m.ref.path, nil
			}
		}
		if e := closeSession(p); e != nil {
			return "", e
		}
	}
	if !strings.HasPrefix(p, "/dev/sr") {
		return "", fmt.Errorf("无效光驱")
	}
	if q := currentMount(p, true); q.path != "" {
		return "", fmt.Errorf("该光驱已挂载 UDF，请先卸载再指定会话")
	}
	cmd := exec.Command("/usr/bin/pkexec", "--disable-internal-agent", "/usr/lib/discforge/udfmount", strings.TrimPrefix(p, "/dev/sr"))
	in, e := cmd.StdinPipe()
	if e != nil {
		return "", e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		in.Close()
		return "", e
	}
	var errText bytes.Buffer
	cmd.Stderr = &errText
	if e = cmd.Start(); e != nil {
		in.Close()
		return "", e
	}
	s, e := bufio.NewReader(out).ReadString('\n')
	path := strings.TrimSpace(s)
	ref := currentMount(p, true)
	if e != nil || !strings.HasPrefix(path, "/run/discforge-udf-") || ref.path != path {
		in.Close()
		cmd.Wait()
		return "", fmt.Errorf("未取得授权或挂载失败。请确认已安装映刻挂载助手，桌面已运行 polkit 认证代理。%s", errText.String())
	}
	m := &sessionMount{in: in, ref: ref, done: make(chan struct{})}
	sessions[p] = m
	go func() { m.err = cmd.Wait(); close(m.done) }()
	return path, nil
}
func closeSession(p string) error {
	m := sessions[p]
	if m == nil {
		return nil
	}
	delete(sessions, p)
	m.in.Close()
	<-m.done
	return m.err
}
