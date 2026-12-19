package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"unsafe"
)

func systemPalette() palette {
	user := windows.NewLazySystemDLL("user32.dll")
	hc := struct {
		Size, Flags uint32
		Scheme      uintptr
	}{}
	hc.Size = uint32(unsafe.Sizeof(hc))
	ok, _, _ := user.NewProc("SystemParametersInfoW").Call(0x42, uintptr(hc.Size), uintptr(unsafe.Pointer(&hc)), 0)
	if ok != 0 && hc.Flags&1 != 0 {
		sys := user.NewProc("GetSysColor")
		color := func(n uintptr) string {
			c, _, _ := sys.Call(n)
			return fmt.Sprintf("%d %d %d", c&255, c>>8&255, c>>16&255)
		}
		return accessible(color(5), color(8), color(13), color(14))
	}
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if e == nil {
		defer k.Close()
		if n, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil && n == 0 {
			return night
		}
	}
	return light
}
func themeFrame() {
	if !theme.dark || theme.contrast {
		return
	}
	proc := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	if proc.Find() == nil {
		dark := int32(1)
		proc.Call(win.GetPtr("WID"), 20, uintptr(unsafe.Pointer(&dark)), 4)
	}
}
