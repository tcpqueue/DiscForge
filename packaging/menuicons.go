//go:build ignore

// Generate Linux launcher icons from the window logo at each native size.
package main

import (
	"discforge/internal/art"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
)

func writeIcon(path string, size int) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	im := &image.NRGBA{Pix: art.Pixels("logo", size, 0xffffff), Stride: 4 * size, Rect: image.Rect(0, 0, size, size)}
	if err := png.Encode(f, im); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run packaging/menuicons.go <share>")
	}
	for _, size := range []int{16, 22, 24, 32, 48, 64, 96, 128, 256} {
		subdir := fmt.Sprintf("%dx%d", size, size)
		path := filepath.Join(os.Args[1], "icons", "hicolor", subdir, "apps", "discforge.png")
		if err := writeIcon(path, size); err != nil {
			log.Fatal(err)
		}
	}
}
