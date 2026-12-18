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
)

var owned = map[string]string{}

func existingUDF(dev string) string {
	b, _ := os.ReadFile("/proc/self/mounts")
	for _, line := range strings.Split(string(b), "\n") {
		a := strings.Fields(line)
		if len(a) > 3 && a[0] == dev && a[2] == "udf" {
			return strings.NewReplacer("\\040", " ", "\\011", "\t", "\\134", "\\").Replace(a[1])
		}
	}
	return ""
}
func releaseMounted() {
	for p := range sessions {
		closeSession(p)
	}
	for p, m := range owned {
		if existingUDF(p) == m {
			mount(p, true)
		}
	}
}
func mount(p string, unmount bool) (string, error) {
	if unmount && sessions[p] != nil {
		return "已卸载", closeSession(p)
	}
	if !unmount {
		if path := existingUDF(p); path != "" {
			return path, nil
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
	if path == "" || path != existingUDF(p) {
		return "", fmt.Errorf("未确认 UDF 挂载目录")
	}
	owned[p] = path
	return path, nil
}

type sessionMount struct {
	in   io.WriteCloser
	proc *exec.Cmd
	path string
}

var sessions = map[string]*sessionMount{}

func sessionUDF(p string) (string, error) {
	if m := sessions[p]; m != nil {
		return m.path, nil
	}
	if !strings.HasPrefix(p, "/dev/sr") {
		return "", fmt.Errorf("无效光驱")
	}
	if q := existingUDF(p); q != "" {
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
	if e != nil || !strings.HasPrefix(path, "/run/discforge-udf-") || existingUDF(p) != path {
		in.Close()
		cmd.Wait()
		return "", fmt.Errorf("未取得授权或挂载失败。%s", errText.String())
	}
	sessions[p] = &sessionMount{in, cmd, path}
	return path, nil
}
func closeSession(p string) error {
	m := sessions[p]
	if m == nil {
		return nil
	}
	delete(sessions, p)
	m.in.Close()
	return m.proc.Wait()
}
