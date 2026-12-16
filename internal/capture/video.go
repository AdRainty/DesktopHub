// Package capture contains geometry, editing state and pixel transforms shared
// by the Windows capture tools. Coordinates are physical pixels, max exclusive.
package capture

import (
	"errors"
	"image"
)

// VideoSize keeps the exact region private. 4:2:0 needs even dimensions, so
// repeat the final column/row when necessary instead of reading past the edge.
func VideoSize(r image.Rectangle) (image.Point, error) {
	if r.Dx() < 64 || r.Dy() < 64 || r.Dx() > 4096 || r.Dy() > 4096 || r.Dx()*r.Dy() > 4096*2304 {
		return image.Point{}, errors.New("录屏选区至少 64 × 64，最长边 4096，面积不超过 4096 × 2304")
	}
	return image.Pt((r.Dx()+1)&^1, (r.Dy()+1)&^1), nil
}

// NV12 converts a tightly packed BGRX region to limited-range BT.601.
// The destination is an even-sized Y plane followed by interleaved UV.
func NV12(dst, src []byte, w, h int) {
	stride := (w + 1) &^ 1
	uv := stride * ((h + 1) &^ 1)
	for y := 0; y < h; y += 2 {
		a, b := y*w*4, min(y+1, h-1)*w*4
		out := y * stride
		for x := 0; x < w; x += 2 {
			next := min(x+1, w-1) * 4
			i, j, k, l := a+4*x, a+next, b+4*x, b+next
			b1, g1, r1 := int(src[i]), int(src[i+1]), int(src[i+2])
			b2, g2, r2 := int(src[j]), int(src[j+1]), int(src[j+2])
			b3, g3, r3 := int(src[k]), int(src[k+1]), int(src[k+2])
			b4, g4, r4 := int(src[l]), int(src[l+1]), int(src[l+2])
			dst[out+x] = luma(r1, g1, b1)
			dst[out+x+1] = luma(r2, g2, b2)
			dst[out+x+stride] = luma(r3, g3, b3)
			dst[out+x+stride+1] = luma(r4, g4, b4)
			r, g, blue := r1+r2+r3+r4, g1+g2+g3+g4, b1+b2+b3+b4
			dst[uv+x] = byte(((-38*r - 74*g + 112*blue + 512) >> 10) + 128)
			dst[uv+x+1] = byte(((112*r - 94*g - 18*blue + 512) >> 10) + 128)
		}
		uv += stride
	}
}

func luma(r, g, b int) byte { return byte(((66*r + 129*g + 25*b + 128) >> 8) + 16) }
