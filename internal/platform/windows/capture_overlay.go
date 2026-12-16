package platform

import (
	"desktophub/internal/capture"
	"fmt"
	"image"

	"github.com/lxn/win"
)

func (e *selection) badge(p image.Point, label string, bg uint32, center bool) {
	width := 22
	for _, r := range label {
		if r > 127 {
			width += 14
		} else {
			width += 8
		}
	}
	size := image.Pt(min(e.monitor.Dx()-6, e.px(width)), e.px(27))
	if center {
		p.X -= size.X / 2
	}
	p = capture.ClampPoint(p, image.Rectangle{Min: e.monitor.Min.Add(image.Pt(3, 3)), Max: e.monitor.Max.Sub(size).Sub(image.Pt(3, 3))})
	r := image.Rectangle{Min: p, Max: p.Add(size)}
	fillUI(e.stage.dc, r, bg, e.px(5))
	uiText(e.stage.dc, r, label, 0xffffff, e.font, toolCenter)
}

var gpDash = gdip.NewProc("GdipSetPenDashStyle")

func (e *selection) guides() {
	r := e.ed.Rect
	dc := e.stage.dc
	g := startPaths(dc)
	color := uint32(0xff000000 | guideBlue)
	if e.video {
		color = 0xfffa4056
	}
	lineWidth := max(1, e.px(2))
	dashed := g.pen(color, float32(max(1, e.px(1))))
	gpDash.Call(dashed, 1)
	line := func(x, y, x2, y2 int) {
		if x2 > x || y2 > y {
			g.line(dashed, []win.POINT{point32(image.Pt(x, y)), point32(image.Pt(x2, y2))})
		}
	}
	w, h := e.original.size.X, e.original.size.Y
	if r.Empty() && e.ed.Drag == 0 {
		p := e.mouse
		line(0, p.Y, w, p.Y)
		line(p.X, 0, p.X, h)
	} else if e.ed.Drag != capture.Paint {
		for _, p := range []image.Point{r.Min, r.Max} {
			line(0, p.Y, r.Min.X, p.Y)
			line(r.Max.X, p.Y, w, p.Y)
			line(p.X, 0, p.X, r.Min.Y)
			line(p.X, r.Max.Y, p.X, h)
		}
	}
	gpDeletePen.Call(dashed)
	if !r.Empty() {
		pen := g.pen(color, float32(lineWidth))
		g.outline(pen, r, false)
		gpDeletePen.Call(pen)
		if e.ed.Drag != capture.Paint && e.ed.Tool == capture.Select {
			for _, p := range e.ed.Handles() {
				g.dot(0xffffffff, p, e.px(10))
				g.dot(color, p, e.px(8))
			}
		}
	}
	g.close()
	if r.Empty() && e.ed.Drag == 0 {
		label := "拖动框选截图    ·    Ctrl+A 全屏    ·    Esc 取消"
		if e.video {
			label = "拖动框选录屏区域    ·    Enter 开始    ·    Esc 取消"
		}
		e.badge(image.Pt(e.monitor.Min.X+e.monitor.Dx()/2, e.monitor.Min.Y+e.px(25)), label, toolDark, true)
	} else if !r.Empty() {
		p := r.Min.Sub(image.Pt(0, e.px(36)))
		if p.Y < e.monitor.Min.Y {
			p.Y = r.Min.Y + e.px(8)
		}
		e.badge(p, fmt.Sprintf("%d × %d px", r.Dx(), r.Dy()), toolDark, false)
	}
	if (r.Empty() || e.ed.Drag != 0 && e.ed.Drag != capture.Paint && e.ed.Drag != capture.Move) && e.mouse.In(e.ed.Bounds) {
		e.magnifier()
	}
}

func (e *selection) magnifier() {
	p := e.mouse
	cell := e.px(8)
	w, h := 15*cell, 11*cell
	size := image.Pt(w, h+e.px(28))
	q := p.Add(image.Pt(e.px(20), e.px(20)))
	if q.X+size.X >= e.monitor.Max.X {
		q.X = p.X - size.X - e.px(20)
	}
	if q.Y+size.Y >= e.monitor.Max.Y {
		q.Y = p.Y - size.Y - e.px(20)
	}
	q = capture.ClampPoint(q, image.Rectangle{Min: e.monitor.Min.Add(image.Pt(2, 2)), Max: e.monitor.Max.Sub(size).Sub(image.Pt(2, 2))})
	r := image.Rectangle{Min: q, Max: q.Add(size)}
	dc := e.stage.dc
	fillUI(dc, r.Inset(-2), 0xffffff, 2)
	fillUI(dc, r, toolDark, 0)
	src := image.Rect(p.X-7, p.Y-5, p.X+8, p.Y+6)
	visible := src.Intersect(e.ed.Bounds)
	dst := q.Add(visible.Min.Sub(src.Min).Mul(cell))
	win.SetStretchBltMode(dc, win.COLORONCOLOR)
	win.StretchBlt(dc, int32(dst.X), int32(dst.Y), int32(visible.Dx()*cell), int32(visible.Dy()*cell), e.original.dc, int32(visible.Min.X), int32(visible.Min.Y), int32(visible.Dx()), int32(visible.Dy()), win.SRCCOPY)
	g := startPaths(dc)
	pen := g.pen(0xff2189fa, 2)
	g.outline(pen, image.Rect(7*cell, 5*cell, 8*cell, 6*cell).Add(q), false)
	gpDeletePen.Call(pen)
	g.close()
	i := (p.Y*e.original.size.X + p.X) * 4
	c := e.original.pixels[i : i+3]
	uiText(dc, image.Rect(q.X, q.Y+h, r.Max.X, r.Max.Y), fmt.Sprintf("#%02X%02X%02X", c[2], c[1], c[0]), 0xffffff, e.font, toolCenter)
}

func (e *selection) paint() {
	var ps win.PAINTSTRUCT
	dc := win.BeginPaint(e.h, &ps)
	defer win.EndPaint(e.h, &ps)
	e.stage.blit(image.Point{}, e.dim, e.ed.Bounds)
	e.stage.compose(e.original, &e.ed)
	e.guides()
	e.toolbar()
	if e.saving {
		e.badge(image.Pt(e.monitor.Min.X+e.monitor.Dx()/2, e.monitor.Min.Y+e.px(20)), "正在保存截图…", toolDark, true)
	} else if e.problem != "" {
		e.badge(image.Pt(e.monitor.Min.X+e.monitor.Dx()/2, e.monitor.Min.Y+e.px(20)), e.problem, 0xa82338, true)
	}
	win.BitBlt(dc, 0, 0, int32(e.stage.size.X), int32(e.stage.size.Y), e.stage.dc, 0, 0, win.SRCCOPY)
}
