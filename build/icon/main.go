// Generate the tray and executable icon from the dashboard's panel glyph.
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

func rounded(x, y, w, h, r float64) bool {
	dx := max(0, math.Abs(x)-w+r)
	dy := max(0, math.Abs(y)-h+r)
	return dx*dx+dy*dy <= r*r
}
func tile(n int, recording bool) []byte {
	im := image.NewNRGBA(image.Rect(0, 0, n, n))
	r, g, blue := 47, 94, 210
	if recording {
		r, g, blue = 222, 37, 65
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var a, b int
			for j := 0; j < 4; j++ {
				for i := 0; i < 4; i++ {
					u := (float64(4*x+i)+.5)*16/float64(n) - 32
					v := (float64(4*y+j)+.5)*16/float64(n) - 32
					if recording {
						if u*u+v*v <= 28*28 {
							a++
							if u*u+v*v > 22*22 {
								b++
							}
						}
					} else if rounded(u, v, 31, 31, 14) {
						a++
						if rounded(u, v, 20, 18, 6) && (!rounded(u, v, 16, 14, 3) || math.Abs(v+5) < 2 || v > -5 && math.Abs(u+6) < 2) {
							b++
						}
					}
				}
			}
			if a > 0 {
				im.SetNRGBA(x, y, color.NRGBA{uint8(r + (255-r)*b/a), uint8(g + (255-g)*b/a), uint8(blue + (255-blue)*b/a), uint8(255 * a / 16)})
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, im); err != nil {
		panic(err)
	}
	return out.Bytes()
}
func main() {
	writeIcon("build/windows/hub.ico", false)
	writeIcon("build/windows/record.ico", true)
}
func writeIcon(path string, recording bool) {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	out := make([]byte, 6+16*len(sizes))
	out[2] = 1
	out[4] = byte(len(sizes))
	for i, n := range sizes {
		buf := tile(n, recording)
		row := out[6+i*16:]
		row[0], row[1], row[4], row[6] = byte(n), byte(n), 1, 32
		binary.LittleEndian.PutUint32(row[8:], uint32(len(buf)))
		binary.LittleEndian.PutUint32(row[12:], uint32(len(out)))
		out = append(out, buf...)
	}
	if err := os.WriteFile(path, out, 0644); err != nil {
		panic(err)
	}
}
