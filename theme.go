package main

import (
	"fmt"
	"os"
	"strings"
)

type palette struct {
	paper, text, subtle, brand, onBrand, panel, line, link      string
	hover, pressed, selected, disabled, border, caution, danger string
	contrast, dark                                              bool
}

var light = palette{
	"255 255 255", "34 43 56", "81 94 112", "28 96 193", "255 255 255", "243 245 248", "224 229 236", "23 86 178",
	"236 242 250", "221 231 245", "216 234 255", "232 236 241", "120 132 148", "137 72 12", "171 39 36", false, false,
}
var night = palette{
	"32 34 38", "241 244 249", "190 202 218", "143 193 255", "12 31 59", "41 44 50", "72 79 91", "157 205 255",
	"51 56 65", "62 73 88", "40 70 105", "55 61 71", "150 161 177", "255 207 137", "255 163 154", false, true,
}

func accessible(bg, text, sel, selText string) palette {
	return palette{bg, text, text, sel, selText, bg, text, text, bg, bg, sel, bg, text, text, text, true, darkBackground(bg)}
}

var theme = light
var paper, ink, muted, accent, sidebar, edge, blueText = light.paper, light.text, light.subtle, light.brand, light.panel, light.line, light.link

func initTheme() {
	switch strings.ToLower(os.Getenv("DISCFORGE_THEME")) {
	case "dark":
		theme = night
	case "light":
		theme = light
	case "contrast":
		theme = accessible("0 0 0", "255 255 255", "255 238 0", "0 0 0")
	default:
		theme = systemPalette()
	}
	paper, ink, muted, accent, sidebar, edge, blueText = theme.paper, theme.text, theme.subtle, theme.brand, theme.panel, theme.line, theme.link
}
func rgbColor(s string) uint32 {
	var r, g, b uint32
	fmt.Sscanf(s, "%d %d %d", &r, &g, &b)
	// The icon renderer reserves 0 for fully transparent pixels.
	if r+g+b == 0 {
		return 1
	}
	return r<<16 | g<<8 | b
}
func darkBackground(s string) bool {
	var r, g, b int
	n, _ := fmt.Sscanf(s, "%d %d %d", &r, &g, &b)
	return n == 3 && 299*r+587*g+114*b < 128000
}
