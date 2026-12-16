package favicon

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
)

const maxEdge = 512
const displayEdge = 64

func decode(data []byte) image.Image {
	var img image.Image
	if len(data) >= 6 && bytes.Equal(data[:4], []byte{0, 0, 1, 0}) {
		img = decodeICO(data)
	} else {
		img = raster(data)
	}
	if img == nil {
		return nil
	}
	return fit(img)
}

func raster(data []byte) image.Image {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Width > maxEdge || cfg.Height < 1 || cfg.Height > maxEdge {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Size() != image.Pt(cfg.Width, cfg.Height) {
		return nil
	}
	return img
}

// Favor a 64 px frame, then larger or smaller alternatives. ICO entries
// contain either a PNG or a Windows DIB with a second, one-bit transparency mask.
func decodeICO(data []byte) image.Image {
	le := binary.LittleEndian
	n := int(le.Uint16(data[4:]))
	if n < 1 || n > 64 || len(data) < 6+16*n {
		return nil
	}
	var best image.Image
	score := -1
	for i := 0; i < n; i++ {
		entry := data[6+i*16:][:16]
		w, h := int(entry[0]), int(entry[1])
		if w == 0 {
			w = 256
		}
		if h == 0 {
			h = 256
		}
		off, size := int(le.Uint32(entry[12:])), int(le.Uint32(entry[8:]))
		if off < 6+16*n || size < 8 || off > len(data) || size > len(data)-off {
			continue
		}
		rank := min(w, h)
		if rank >= displayEdge {
			rank = 512 - rank
		}
		if rank <= score {
			continue
		}
		part := data[off : off+size]
		var img image.Image
		if bytes.HasPrefix(part, []byte("\x89PNG\r\n\x1a\n")) {
			img = raster(part)
		} else {
			img = dib(part, w, h)
		}
		if img != nil && img.Bounds().Size() == image.Pt(w, h) {
			best, score = img, rank
		}
		if rank == 512-displayEdge {
			break
		}
	}
	return best
}

// Parse uncompressed BITMAPINFOHEADER frames in Go. No downloaded bytes are
// handed to the Shell or used as a Windows resource.
func dib(b []byte, w, h int) image.Image {
	le := binary.LittleEndian
	if len(b) < 40 || le.Uint32(b) != 40 || int(le.Uint32(b[4:])) != w || int(le.Uint32(b[8:])) != 2*h ||
		le.Uint16(b[12:]) != 1 || le.Uint32(b[16:]) != 0 {
		return nil
	}
	bits := int(le.Uint16(b[14:]))
	colors := 0
	switch bits {
	case 1, 4, 8:
		colors = 1 << bits
		if used := le.Uint32(b[32:]); used > 0 && used < uint32(colors) {
			colors = int(used)
		}
	case 24, 32:
	default:
		return nil
	}
	start := 40 + 4*colors
	stride, maskStride := (w*bits+31)/32*4, (w+31)/32*4
	end := start + stride*h
	if end > len(b) {
		return nil
	}
	hasMask := end+h*maskStride <= len(b)
	alpha := false
	if bits == 32 {
		for i := start + 3; i < end; i += 4 {
			if b[i] != 0 {
				alpha = true
				break
			}
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := h - y - 1
		for x := 0; x < w; x++ {
			i := start + row*stride + x*bits/8
			if bits <= 8 {
				index := int(b[i]>>(8-bits-x*bits%8)) & ((1 << bits) - 1)
				if index >= colors {
					return nil
				}
				i = 40 + 4*index
			}
			a := byte(255)
			if alpha {
				a = b[i+3]
			} else if hasMask && b[end+row*maskStride+x/8]&(0x80>>(x%8)) != 0 {
				a = 0
			}
			out.SetNRGBA(x, y, color.NRGBA{R: b[i+2], G: b[i+1], B: b[i], A: a})
		}
	}
	return out
}

// Average premultiplied colors when shrinking a large icon. Pad rectangular
// pictures to a square so neither the dashboard nor Win32 stretches them.
func fit(src image.Image) image.Image {
	r := src.Bounds()
	side := max(r.Dx(), r.Dy())
	if side <= displayEdge && r.Dx() == r.Dy() {
		return src
	}
	dst := min(displayEdge, side)
	out := image.NewRGBA(image.Rect(0, 0, dst, dst))
	ox, oy := (side-r.Dx())/2, (side-r.Dy())/2
	for y := 0; y < dst; y++ {
		for x := 0; x < dst; x++ {
			var red, g, b, a, count uint32
			for sy := y * side / dst; sy < (y+1)*side/dst; sy++ {
				for sx := x * side / dst; sx < (x+1)*side/dst; sx++ {
					rr, gg, bb, aa := src.At(r.Min.X+sx-ox, r.Min.Y+sy-oy).RGBA()
					red += rr
					g += gg
					b += bb
					a += aa
					count++
				}
			}
			out.SetRGBA(x, y, color.RGBA{R: byte(red / count >> 8), G: byte(g / count >> 8), B: byte(b / count >> 8), A: byte(a / count >> 8)})
		}
	}
	return out
}
