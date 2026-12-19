package main

import (
	"discforge/internal/art"
	"github.com/gen2brain/iup-go/iup"
)

var icons = map[int]map[string]H{}

func cacheGlyph(key, kind string, n int, c uint32) {
	size := px(n)
	if icons[size] == nil {
		icons[size] = map[string]H{}
	}
	if icons[size][key] == 0 {
		icons[size][key] = iup.ImageRGBA(size, size, art.Pixels(kind, size, c))
	}
	iup.SetHandle(key, icons[size][key])
}
func installGlyphs() {
	for _, kind := range []string{"data", "image", "copy", "tool", "log", "add", "folder", "up", "undo", "menu", "eject", "refresh", "options", "export", "delete"} {
		cacheGlyph("df-"+kind, kind, 18, rgbColor(ink))
		if kind == "data" || kind == "image" || kind == "copy" {
			cacheGlyph("on-"+kind, kind, 18, rgbColor(theme.onBrand))
		}
	}
	for k, col := range map[string]uint32{"dir": 1, "file": 0x95a5b9, "sheet": 0x2aad78, "word": 0x4788ef, "pdf": 0xe96359, "picture": 0x9269d8} {
		cacheGlyph("row-"+k, k, 19, col)
	}
	cacheGlyph("df-logo", "logo", 26, 0xffffff)
}
