package main

import (
	"math"
	"testing"
)

func TestThemeReadability(t *testing.T) {
	luminance := func(s string) float64 {
		c := rgbColor(s)
		scale := func(n uint32) float64 {
			v := float64(n&255) / 255
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*scale(c>>16) + 0.7152*scale(c>>8) + 0.0722*scale(c) + 0.05
	}
	for _, p := range []palette{light, night, accessible("0 0 0", "255 255 255", "255 238 0", "0 0 0")} {
		check := func(fg, bg string) {
			a, b := luminance(fg), luminance(bg)
			if math.Max(a, b)/math.Min(a, b) < 4.5 {
				t.Errorf("%s / %s", fg, bg)
			}
		}
		for _, fg := range []string{p.text, p.subtle, p.link, p.caution, p.danger} {
			check(fg, p.paper)
		}
		check(p.onBrand, p.brand)
		if !p.contrast {
			check(p.text, p.selected)
			check(p.subtle, p.selected)
			check(p.link, p.selected)
		}
	}
}
