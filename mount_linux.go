package main

import (
	"fmt"
	"github.com/godbus/dbus/v5"
	"path/filepath"
)

func mount(p string, unmount bool) (string, error) {
	conn, e := dbus.SystemBus()
	if e != nil {
		return "", e
	}
	o := conn.Object("org.freedesktop.UDisks2", dbus.ObjectPath("/org/freedesktop/UDisks2/block_devices/"+filepath.Base(p)))
	options := map[string]dbus.Variant{}
	if unmount {
		return "已卸载", o.Call("org.freedesktop.UDisks2.Filesystem.Unmount", 0, options).Err
	}
	options["options"] = dbus.MakeVariant("ro")
	options["fstype"] = dbus.MakeVariant("udf")
	var path string
	e = o.Call("org.freedesktop.UDisks2.Filesystem.Mount", 0, options).Store(&path)
	return fmt.Sprintf("只读挂载到 %s", path), e
}
