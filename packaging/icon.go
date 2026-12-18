//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func main() {
	var ico bytes.Buffer
	ico.Write([]byte{0, 0, 1, 0, 5, 0})
	var contents bytes.Buffer
	for _, n := range []int{16, 32, 48, 128, 256} {
		im := image.NewRGBA(image.Rect(0, 0, n, n))
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				a, b := (float64(x)+.5)/float64(n)-.5, (float64(y)+.5)/float64(n)-.5
				r := math.Hypot(a, b)
				u := math.Atan2(b, a)
				if math.Hypot(math.Max(0, math.Abs(a)-.28), math.Max(0, math.Abs(b)-.28)) > .2 {
					continue
				}
				c := color.RGBA{16, 48, 87, 255}
				if r < .366 && r > .10 {
					v := math.Pow(math.Cos(u+.9), 6)
					c = color.RGBA{byte(68 + 172*v), byte(165 + 82*v), byte(217 + 38*v), 255}
					if r < .153 {
						c = color.RGBA{206, 243, 252, 255}
					}
				}
				if math.Abs(a-.22) < .14 && math.Abs(b-.22) < .034 || math.Abs(a-.22) < .034 && math.Abs(b-.22) < .14 {
					c = color.RGBA{255, 255, 255, 255}
				} else if math.Hypot(a-.22, b-.22) < .18 {
					c = color.RGBA{0, 141, 117, 255}
				}
				im.Set(x, y, c)
			}
		}
		var data bytes.Buffer
		png.Encode(&data, im)
		if n == 256 {
			os.WriteFile("packaging/discforge.png", data.Bytes(), 0644)
		}
		ico.Write([]byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0})
		binary.Write(&ico, binary.LittleEndian, uint32(data.Len()))
		binary.Write(&ico, binary.LittleEndian, uint32(86+contents.Len()))
		contents.Write(data.Bytes())
	}
	ico.Write(contents.Bytes())
	os.WriteFile("packaging/discforge.ico", ico.Bytes(), 0644)
}
