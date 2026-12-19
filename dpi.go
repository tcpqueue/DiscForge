package main

import (
	"fmt"
	"github.com/gen2brain/iup-go/iup"
	"math"
	"runtime"
	"strconv"
	"strings"
)

// IUP's native fonts are in points. Only its raster attributes and our
// canvas coordinates need scaling. GTK returns logical DPI, after GDK_SCALE.
var uiScale = 1.0
var headH, itemH = 34, 38

const fieldHeight = 34

func px(n int) int           { return int(math.Round(float64(n) * uiScale)) }
func pixels(w, h int) string { return fmt.Sprintf("%dx%d", px(w), px(h)) }
func initDPI()               { uiScale = currentDPI() / 96; headH, itemH = px(34), px(38) }
func layout(attrs string) string {
	parts := strings.Split(attrs, ",")
	for i, attr := range parts {
		k, v, ok := strings.Cut(attr, "=")
		if !ok {
			continue
		}
		switch k {
		case "RASTERSIZE", "MINSIZE", "MARGIN", "PADDING", "GAP", "SPACING":
			dims := strings.Split(v, "x")
			for j, d := range dims {
				if n, e := strconv.Atoi(d); e == nil {
					dims[j] = strconv.Itoa(px(n))
				}
			}
			parts[i] = k + "=" + strings.Join(dims, "x")
		}
	}
	return strings.Join(parts, ",")
}
func windowSize() string {
	var w, h int
	fmt.Sscanf(iup.GetGlobal("SCREENSIZE"), "%dx%d", &w, &h)
	width, height := px(980), px(660)
	if preferences.Width > 0 && preferences.Height > 0 {
		width, height = px(preferences.Width), px(preferences.Height)
	}
	if w > px(875) && w < width {
		width = w
	}
	if h > px(540) && h < height {
		height = h
	}
	return fmt.Sprintf("RASTERSIZE=%dx%d,MINSIZE=%s,RESIZE=YES", width, height, pixels(875, 540))
}

// Keep original (96 DPI) sizes on each widget. Recompute from the originals
// on every transition, without rounding back and forth or remapping widgets.
var bindings = map[H]string{}
var bindingLayout bool
var brandText H

func scaled(h H, s string) H {
	if bindingLayout {
		for _, p := range strings.Split(s, ",") {
			k, _, _ := strings.Cut(p, "=")
			switch k {
			case "RASTERSIZE", "MARGIN", "PADDING", "GAP", "SPACING":
				if bindings[h] != "" {
					bindings[h] += ","
				}
				bindings[h] += p
			}
		}
	}
	return h.SetAttributes(layout(s))
}
func raster(h H, w, height int) H { return scaled(h, fmt.Sprintf("RASTERSIZE=%dx%d", w, height)) }
func setTextScale(h H) {
	if runtime.GOOS == "windows" {
		pt, style := 10, ""
		switch h {
		case heading:
			pt, style = 16, "Bold "
		case brandText:
			pt, style = 12, "Bold "
		case primary:
			style = "Bold "
		}
		h.SetAttribute("FONT", fmt.Sprintf("Microsoft YaHei UI, %s-%d", style, int(math.Round(float64(pt)*uiScale*96/72))))
	}
	for j := 0; j < iup.GetChildCount(h); j++ {
		setTextScale(iup.GetChild(h, j))
	}
	// Rebind images on native controls such as the logo label.
	if k := h.GetAttribute("IMAGE"); strings.HasPrefix(k, "df-") || strings.HasPrefix(k, "on-") {
		h.SetAttribute("IMAGE", k)
	}
}
func currentDPI() float64 {
	if runtime.GOOS == "windows" && win != 0 {
		if n := win.GetInt("DF_WINDOWDPI"); n > 0 {
			return float64(n)
		}
	}
	n, _ := strconv.ParseFloat(strings.ReplaceAll(iup.GetGlobal("SCREENDPI"), ",", "."), 64)
	if n < 72 || n > 576 || math.IsNaN(n) {
		return 96
	}
	return n
}
func monitorDPI() {
	if win == 0 {
		return
	}
	scale := currentDPI() / 96
	if math.Abs(scale-uiScale) < 0.001 {
		return
	}
	rescale(scale)
}
func rescale(scale float64) {
	var w, h int
	fmt.Sscanf(win.GetAttribute("RASTERSIZE"), "%dx%d", &w, &h)
	ratio := scale / uiScale
	uiScale = scale
	headH, itemH = px(34), px(38)
	installGlyphs()
	if runtime.GOOS == "windows" {
		iup.SetGlobal("DEFAULTFONT", fmt.Sprintf("Microsoft YaHei UI, -%d", int(math.Round(40*scale/3))))
	}
	setTextScale(win)
	for h, s := range bindings {
		h.SetAttributes(layout(s))
	}
	win.SetAttribute("ICON", "df-logo").SetAttribute("MINSIZE", pixels(875, 540))
	if runtime.GOOS != "windows" && w > 0 && h > 0 {
		win.SetAttribute("RASTERSIZE", fmt.Sprintf("%dx%d", int(math.Round(float64(w)*ratio)), int(math.Round(float64(h)*ratio))))
	}
	fitForm()
	iup.Refresh(win)
	fitTable()
	redraw()
	iup.Redraw(win, 1)
}
