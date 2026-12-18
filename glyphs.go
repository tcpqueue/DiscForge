package main

import (
	"github.com/gen2brain/iup-go/iup"
	"math"
)

// Shared 24-unit grid for the small native toolbar and file-type images.
func glyph(kind string, n int, c uint32) H {
	const ss = 4
	n = px(n)
	side := n * ss
	p := make([]uint32, side*side)
	sample := func(col uint32, hit func(x, y float64) bool) {
		for j := 0; j < side; j++ {
			for i := 0; i < side; i++ {
				if hit((float64(i)+.5)*24/float64(side), (float64(j)+.5)*24/float64(side)) {
					p[j*side+i] = col
				}
			}
		}
	}
	dot := func(x, y, r float64, col uint32) {
		sample(col, func(a, b float64) bool { return math.Hypot(a-x, b-y) <= r })
	}
	circle := func(x, y, r float64) {
		sample(c, func(a, b float64) bool { return math.Abs(math.Hypot(a-x, b-y)-r) < .88 })
	}
	line := func(x, y, u, v float64) {
		dx, dy := u-x, v-y
		sample(c, func(a, b float64) bool {
			t := math.Min(1, math.Max(0, ((a-x)*dx+(b-y)*dy)/(dx*dx+dy*dy)))
			return math.Hypot(a-x-dx*t, b-y-dy*t) < .9
		})
	}
	path := func(v ...float64) {
		for i := 0; i+3 < len(v); i += 2 {
			line(v[i], v[i+1], v[i+2], v[i+3])
		}
	}
	rect := func(x, y, w, h, r float64, col uint32) {
		sample(col, func(a, b float64) bool {
			return math.Hypot(math.Max(0, math.Abs(a-x-w/2)-w/2+r), math.Max(0, math.Abs(b-y-h/2)-h/2+r)) <= r
		})
	}
	page := func() { path(5, 2.5, 14, 2.5, 19, 7.5, 19, 21.5, 5, 21.5, 5, 2.5); path(14, 2.5, 14, 8, 19, 8) }
	disc := func() { circle(12, 12, 9.5); circle(12, 12, 2.25); path(6, 10, 7.3, 7.8, 9.3, 6.3) }
	switch kind {
	case "data":
		disc()
	case "image":
		page()
		circle(12, 14.5, 3.5)
		dot(12, 14.5, .85, c)
	case "copy":
		circle(9, 10, 7)
		circle(9, 10, 1.5)
		dot(15, 15, 7.5, 0)
		circle(15, 15, 6.6)
		circle(15, 15, 1.5)
	case "tool":
		path(13, 5, 12, 9, 15, 12, 19, 11, 21, 9, 21, 12, 18, 15, 14, 15, 7, 22, 3, 18, 10, 11, 10, 7, 13, 4, 15, 3, 13, 5)
	case "log":
		page()
		line(8, 11, 15, 11)
		line(8, 15, 15, 15)
	case "add":
		line(12, 4, 12, 20)
		line(4, 12, 20, 12)
	case "folder":
		path(2, 19, 2, 5, 9, 5, 11, 8, 22, 8, 22, 19, 2, 19)
		line(8.8, 13.5, 15.2, 13.5)
		line(12, 10.5, 12, 16.5)
	case "up":
		path(4, 11, 12, 3, 20, 11)
		line(12, 3, 12, 21)
	case "undo":
		path(9, 4, 3, 10, 9, 16)
		path(3, 10, 14, 10, 18, 11, 20, 14, 20, 17, 19, 20)
	case "menu":
		for _, x := range []float64{5, 12, 19} {
			dot(x, 12, 1.65, c)
		}
	case "eject":
		path(3, 15, 12, 5, 21, 15, 3, 15)
		line(3, 19, 21, 19)
	case "refresh":
		path(20, 10, 18, 6, 14, 4, 10, 4, 6, 6, 4, 10)
		path(15, 10, 20, 10, 20, 5)
		path(4, 14, 6, 18, 10, 20, 14, 20, 18, 18, 20, 14)
		path(9, 14, 4, 14, 4, 19)
	case "options":
		line(3, 7, 7, 7)
		line(13, 7, 21, 7)
		circle(10, 7, 3)
		line(3, 17, 12, 17)
		line(18, 17, 21, 17)
		circle(15, 17, 3)
	case "export":
		path(3, 15, 3, 20, 21, 20, 21, 15)
		line(12, 3, 12, 15)
		path(7, 10, 12, 15, 17, 10)
	case "delete":
		path(5, 6, 6, 21, 18, 21, 19, 6)
		line(3, 6, 21, 6)
		path(8, 6, 8, 3, 16, 3, 16, 6)
		line(10, 10, 10, 17)
		line(14, 10, 14, 17)
	case "dir":
		rect(1, 4, 10, 11, 1.8, 0xf4ac2d)
		rect(1, 6, 22, 14.5, 2, 0xf5b642)
		rect(1, 8, 22, 12.5, 2, 0xffcc65)
	case "file", "sheet", "pdf", "word", "picture":
		rect(4, 1.5, 16, 21, 2, c)
		rect(7, 6, 10, 1.4, .6, 0xffffff)
		rect(7, 10, 10, 1.4, .6, 0xffffff)
		rect(7, 14, 6, 1.4, .6, 0xffffff)
		if kind == "sheet" {
			rect(7, 7, 10, 10, .7, 0xffffff)
			for _, x := range []float64{8.1, 12.7} {
				for _, y := range []float64{8.1, 11, 13.9} {
					rect(x, y, 3.2, 2, .2, c)
				}
			}
		}
	case "logo":
		dot(12, 12, 11, 0x2878ee)
		dot(12, 12, 8.9, 0x4998ff)
		dot(12, 12, 5, 0x2974e5)
		dot(12, 12, 2.6, 0xffffff)
		c = 0xd7ecff
		path(5, 10, 6.4, 7.4, 9, 5.4)
	}
	pixels := make([]byte, n*n*4)
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			var r, g, b, a int
			for y := j * ss; y < (j+1)*ss; y++ {
				for x := i * ss; x < (i+1)*ss; x++ {
					u := p[y*side+x]
					if u != 0 {
						a++
						r += int(u >> 16)
						g += int(u >> 8 & 255)
						b += int(u & 255)
					}
				}
			}
			k := (j*n + i) * 4
			if a > 0 {
				pixels[k] = byte(r / a)
				pixels[k+1] = byte(g / a)
				pixels[k+2] = byte(b / a)
				pixels[k+3] = byte(255 * a / (ss * ss))
			}
		}
	}
	return iup.ImageRGBA(n, n, pixels)
}

var icons = map[int]map[string]H{}

func cacheGlyph(key, kind string, n int, c uint32) {
	size := px(n)
	if icons[size] == nil {
		icons[size] = map[string]H{}
	}
	if icons[size][key] == 0 {
		icons[size][key] = glyph(kind, n, c)
	}
	iup.SetHandle(key, icons[size][key])
}
func installGlyphs() {
	for _, kind := range []string{"data", "image", "copy", "tool", "log", "add", "folder", "up", "undo", "menu", "eject", "refresh", "options", "export", "delete"} {
		cacheGlyph("df-"+kind, kind, 18, 0x435067)
		if kind == "data" || kind == "image" || kind == "copy" {
			cacheGlyph("on-"+kind, kind, 18, 0xffffff)
		}
	}
	for k, col := range map[string]uint32{"dir": 1, "file": 0x95a5b9, "sheet": 0x2aad78, "word": 0x4788ef, "pdf": 0xe96359, "picture": 0x9269d8} {
		cacheGlyph("row-"+k, k, 19, col)
	}
	cacheGlyph("df-logo", "logo", 26, 0xffffff)
}
