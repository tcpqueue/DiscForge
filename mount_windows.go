package main

import (
	"context"
	"fmt"
)

func prepareWrite(ctx context.Context, _ string) error { return ctx.Err() }
func releaseMounted()                                  {}
func releaseForDevice(string) error                    { return nil }
func mount(p string, unmount bool) (string, error) {
	if unmount {
		return "Windows 由系统管理挂载。可使用弹出按钮。", nil
	}
	if len(p) != 2 || p[1] != ':' {
		return "", fmt.Errorf("无效盘符")
	}
	return p + "\\", nil
}
func sessionUDF(_ context.Context, p string) (string, error) { return mount(p, false) }
