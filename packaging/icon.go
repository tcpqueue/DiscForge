//go:build ignore

package main

import (
	"bytes"
	"discforge/internal/art"
	"encoding/binary"
	"image"
	"image/png"
	"log"
	"os"
)

func main() {
	var ico bytes.Buffer
	ico.Write([]byte{0, 0, 1, 0, 5, 0})
	var contents bytes.Buffer
	for _, n := range []int{16, 32, 48, 128, 256} {
		im := &image.NRGBA{Pix: art.Pixels("logo", n, 0xffffff), Stride: 4 * n, Rect: image.Rect(0, 0, n, n)}
		var data bytes.Buffer
		if err := png.Encode(&data, im); err != nil {
			log.Fatal(err)
		}
		if n == 256 {
			if err := os.WriteFile("packaging/discforge.png", data.Bytes(), 0644); err != nil {
				log.Fatal(err)
			}
		}
		ico.Write([]byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0})
		binary.Write(&ico, binary.LittleEndian, uint32(data.Len()))
		binary.Write(&ico, binary.LittleEndian, uint32(86+contents.Len()))
		contents.Write(data.Bytes())
	}
	ico.Write(contents.Bytes())
	if err := os.WriteFile("packaging/discforge.ico", ico.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}
