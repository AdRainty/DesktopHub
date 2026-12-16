package platform

import (
	"desktophub/internal/capture"
	"image"
	"math"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// Only the capture UI needs GDI+. The flat API gives anti-aliased paths and
// translucent ink without a C++ runtime or an additional WebView.
var (
	gdip          = windows.NewLazySystemDLL("gdiplus.dll")
	gpCreate      = gdip.NewProc("GdipCreateFromHDC")
	gpDelete      = gdip.NewProc("GdipDeleteGraphics")
	gpSmooth      = gdip.NewProc("GdipSetSmoothingMode")
	gpPen         = gdip.NewProc("GdipCreatePen1")
	gpDeletePen   = gdip.NewProc("GdipDeletePen")
	gpCaps        = gdip.NewProc("GdipSetPenLineCap197819")
	gpJoin        = gdip.NewProc("GdipSetPenLineJoin")
	gpLines       = gdip.NewProc("GdipDrawLinesI")
	gpEllipse     = gdip.NewProc("GdipDrawEllipseI")
	gpRect        = gdip.NewProc("GdipDrawRectangleI")
	gpBrush       = gdip.NewProc("GdipCreateSolidFill")
	gpDeleteBrush = gdip.NewProc("GdipDeleteBrush")
	gpPolygon     = gdip.NewProc("GdipFillPolygonI")
	gpDisk        = gdip.NewProc("GdipFillEllipseI")
)

type graphics uintptr

func startPaths(dc win.HDC) graphics {
	var g graphics
	gpCreate.Call(uintptr(dc), uintptr(unsafe.Pointer(&g)))
	gpSmooth.Call(uintptr(g), 4)
	return g
}
func (g graphics) close() { gpDelete.Call(uintptr(g)) }

func (g graphics) pen(color uint32, width float32) uintptr {
	var pen uintptr
	gpPen.Call(uintptr(color), uintptr(math.Float32bits(width)), 2, uintptr(unsafe.Pointer(&pen)))
	gpCaps.Call(pen, 2, 2, 2)
	gpJoin.Call(pen, 2)
	return pen
}
func (g graphics) solid(color uint32) uintptr {
	var b uintptr
	gpBrush.Call(uintptr(color), uintptr(unsafe.Pointer(&b)))
	return b
}

func (g graphics) line(pen uintptr, pts []win.POINT) {
	gpLines.Call(uintptr(g), pen, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
}

func (g graphics) dot(color uint32, p image.Point, d int) {
	b := g.solid(color)
	gpDisk.Call(uintptr(g), b, uintptr(p.X-d/2), uintptr(p.Y-d/2), uintptr(d), uintptr(d))
	gpDeleteBrush.Call(b)
}

func (g graphics) outline(pen uintptr, r image.Rectangle, oval bool) {
	fn := gpRect
	if oval {
		fn = gpEllipse
	}
	fn.Call(uintptr(g), pen, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()))
}

func point32(p image.Point) win.POINT { return win.POINT{X: int32(p.X), Y: int32(p.Y)} }

func (g graphics) stroke(m capture.Mark) {
	a, b := m.Points[0], m.Points[len(m.Points)-1]
	w := m.Width
	color := m.Ink | 0xff000000
	if m.Tool == capture.Marker {
		w = 4*w + 6
		color = m.Ink | 0x68000000
	}
	if len(m.Points) == 1 {
		if m.Tool == capture.Pen || m.Tool == capture.Marker {
			g.dot(color, a, w)
		}
		return
	}
	pen := g.pen(color, float32(w))
	defer gpDeletePen.Call(pen)
	switch m.Tool {
	case capture.Box, capture.Oval:
		g.outline(pen, image.Rectangle{Min: a, Max: b}.Canon(), m.Tool == capture.Oval)
	case capture.Arrow:
		dx, dy := float64(b.X-a.X), float64(b.Y-a.Y)
		n := math.Hypot(dx, dy)
		if n == 0 {
			return
		}
		length := min(float64(4*w+8), n)
		dx, dy = dx*length/n, dy*length/n
		// End the shaft at the arrowhead, keeping the tip at the release point.
		pos := func(side, along float64) win.POINT {
			return win.POINT{X: int32(math.Round(float64(b.X) - dx*along - dy*side)), Y: int32(math.Round(float64(b.Y) - dy*along + dx*side))}
		}
		g.line(pen, []win.POINT{point32(a), pos(0, 0.75)})
		pts := []win.POINT{point32(b), pos(-0.43, 1), pos(0, 0.76), pos(0.43, 1)}
		brush := g.solid(color)
		gpPolygon.Call(uintptr(g), brush, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)), 0)
		gpDeleteBrush.Call(brush)
	default:
		pts := make([]win.POINT, len(m.Points))
		for i, p := range m.Points {
			pts[i] = point32(p)
		}
		g.line(pen, pts)
	}
}

func colorRef(rgb uint32) win.COLORREF {
	return win.COLORREF((rgb&255)<<16 | (rgb & 0xff00) | (rgb>>16)&255)
}
func rect32(r image.Rectangle) win.RECT {
	return win.RECT{Left: int32(r.Min.X), Top: int32(r.Min.Y), Right: int32(r.Max.X), Bottom: int32(r.Max.Y)}
}

func fillUI(dc win.HDC, r image.Rectangle, rgb uint32, round int) {
	if r.Empty() {
		return
	}
	b := brush(colorRef(rgb))
	defer win.DeleteObject(win.HGDIOBJ(b))
	v := rect32(r)
	if round <= 0 {
		fillRect.Call(uintptr(dc), uintptr(unsafe.Pointer(&v)), uintptr(b))
		return
	}
	old := win.SelectObject(dc, win.HGDIOBJ(b))
	pen := win.SelectObject(dc, win.GetStockObject(win.NULL_PEN))
	win.RoundRect(dc, v.Left, v.Top, v.Right, v.Bottom, int32(2*round), int32(2*round))
	win.SelectObject(dc, pen)
	win.SelectObject(dc, old)
}

func screenFont(px, weight int) win.HFONT {
	lf := win.LOGFONT{LfHeight: -int32(px), LfWeight: int32(weight), LfQuality: 4}
	copy(lf.LfFaceName[:], syscall.StringToUTF16("Microsoft YaHei UI"))
	return win.CreateFontIndirect(&lf)
}

func uiText(dc win.HDC, r image.Rectangle, text string, rgb uint32, font win.HFONT, flags uint32) {
	v := rect32(r)
	old := win.SelectObject(dc, win.HGDIOBJ(font))
	win.SetBkMode(dc, win.TRANSPARENT)
	win.SetTextColor(dc, colorRef(rgb))
	win.DrawTextEx(dc, str(text), -1, &v, win.DT_NOPREFIX|flags, nil)
	win.SelectObject(dc, old)
}

func (s *surface) pixelate(r image.Rectangle, step int) {
	win.GdiFlush()
	// Each block samples only the marked pixels, even on partial edge blocks.
	for y := r.Min.Y; y < r.Max.Y; y += step {
		y2 := min(y+step, r.Max.Y)
		for x := r.Min.X; x < r.Max.X; x += step {
			x2 := min(x+step, r.Max.X)
			count := (x2 - x) * (y2 - y)
			var b, g, red int
			for j := y; j < y2; j++ {
				for i := 4 * (j*s.size.X + x); i < 4*(j*s.size.X+x2); i += 4 {
					b += int(s.pixels[i])
					g += int(s.pixels[i+1])
					red += int(s.pixels[i+2])
				}
			}
			b, g, red = b/count, g/count, red/count
			for j := y; j < y2; j++ {
				for i := 4 * (j*s.size.X + x); i < 4*(j*s.size.X+x2); i += 4 {
					s.pixels[i], s.pixels[i+1], s.pixels[i+2] = byte(b), byte(g), byte(red)
				}
			}
		}
	}
}

// The same composition is used for preview, clipboard, pinning and export.
// No guides, handles or toolbars have been drawn at this point.
func (s *surface) compose(src *surface, ed *capture.Editor) {
	r := ed.Rect
	if r.Empty() {
		return
	}
	s.blit(r.Min, src, r)
	if len(ed.Marks) == 0 && ed.Drag != capture.Paint {
		return
	}
	saved := win.SaveDC(s.dc)
	defer win.RestoreDC(s.dc, saved)
	clip := rect32(r)
	win.IntersectClipRect(s.dc, clip.Left, clip.Top, clip.Right, clip.Bottom)
	paint := func(m capture.Mark) {
		if len(m.Points) == 0 {
			return
		}
		p := m.Points[0]
		switch m.Tool {
		case capture.Text:
			font := screenFont(m.Width, 600)
			uiText(s.dc, image.Rectangle{Min: p, Max: r.Max}, m.Text, m.Ink, font, win.DT_EDITCONTROL|win.DT_WORDBREAK)
			win.DeleteObject(win.HGDIOBJ(font))
		case capture.Mosaic:
			area := image.Rectangle{Min: p, Max: m.Points[len(m.Points)-1]}.Canon()
			s.pixelate(r.Intersect(area), m.Width*3+5)
		default:
			g := startPaths(s.dc)
			g.stroke(m)
			g.close()
		}
	}
	for _, m := range ed.Marks {
		paint(m)
	}
	if ed.Drag == capture.Paint {
		paint(ed.Draft)
	}
}
