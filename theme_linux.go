package main

import (
	"github.com/gen2brain/iup-go/iup"
	"os"
	"strings"
)

func systemPalette() palette {
	name := strings.ToLower(os.Getenv("GTK_THEME"))
	dark := strings.Contains(name, "dark") || darkBackground(iup.GetGlobal("DLGBGCOLOR"))
	if strings.Contains(name, "highcontrast") || strings.Contains(name, "high-contrast") {
		if dark {
			return accessible("0 0 0", "255 255 255", "255 238 0", "0 0 0")
		}
		return accessible("255 255 255", "0 0 0", "0 0 0", "255 255 255")
	}
	if dark {
		return night
	}
	return light
}
func themeFrame() {}
