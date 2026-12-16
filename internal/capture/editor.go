package capture

import "image"

type Tool int

const (
	Select Tool = iota
	Box
	Oval
	Arrow
	Pen
	Marker
	Mosaic
	Text
)

type Mark struct {
	Tool   Tool
	Ink    uint32 // RGB
	Width  int
	Points []image.Point
	Text   string
}

type Handle int

const (
	Left Handle = 1 << iota
	Top
	Right
	Bottom
	Move
	Create
	Paint
)

type Editor struct {
	Bounds, Rect image.Rectangle
	Tool         Tool
	Ink          uint32
	Width        int
	Marks        []Mark
	Draft        Mark
	Drag         Handle
	redo         []Mark
	origin       image.Point
	before       image.Rectangle
}

func Clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }
func ClampPoint(p image.Point, b image.Rectangle) image.Point {
	return image.Pt(Clamp(p.X, b.Min.X, b.Max.X), Clamp(p.Y, b.Min.Y, b.Max.Y))
}

// Handle points are on the crop boundary, including the exclusive maximum.
func (e *Editor) Handles() [8]image.Point {
	a, b := e.Rect.Min, e.Rect.Max
	mid := a.Add(e.Rect.Size().Div(2))
	return [8]image.Point{a, {X: mid.X, Y: a.Y}, {X: b.X, Y: a.Y}, {X: b.X, Y: mid.Y}, b, {X: mid.X, Y: b.Y}, {X: a.X, Y: b.Y}, {X: a.X, Y: mid.Y}}
}

func (e *Editor) Hit(p image.Point, pad int) Handle {
	r := e.Rect
	if r.Empty() || !p.In(r.Inset(-pad-1)) {
		return Create
	}
	if e.Tool != Select && p.In(r) {
		return Paint
	}
	var h Handle
	if p.X <= r.Min.X+pad && p.X < r.Min.X+r.Dx()/2 {
		h |= Left
	} else if p.X >= r.Max.X-pad {
		h |= Right
	}
	if p.Y <= r.Min.Y+pad && p.Y < r.Min.Y+r.Dy()/2 {
		h |= Top
	} else if p.Y >= r.Max.Y-pad {
		h |= Bottom
	}
	if h != 0 {
		return h
	}
	return Move
}

func (e *Editor) Begin(p image.Point, pad int) {
	e.Drag = e.Hit(p, pad)
	e.origin = p
	e.before = e.Rect
	switch e.Drag {
	case Create:
		e.Rect = image.Rectangle{Min: p, Max: p}
	case Paint:
		e.Draft = Mark{Tool: e.Tool, Ink: e.Ink, Width: e.Width, Points: []image.Point{p}}
	}
}

func (e *Editor) Update(p image.Point) {
	p = ClampPoint(p, e.Bounds)
	a, b := e.before.Min, e.before.Max
	switch e.Drag {
	case 0:
		return
	case Create:
		e.Rect = image.Rectangle{Min: e.origin, Max: p}.Canon()
	case Move:
		shift := ClampPoint(p.Sub(e.origin), image.Rectangle{Min: e.Bounds.Min.Sub(a), Max: e.Bounds.Max.Sub(b)})
		e.Rect = e.before.Add(shift)
	case Paint:
		pts := e.Draft.Points
		p = ClampPoint(p, image.Rectangle{Min: e.Rect.Min, Max: e.Rect.Max.Sub(image.Pt(1, 1))})
		if e.Draft.Tool != Pen && e.Draft.Tool != Marker {
			pts = pts[:1]
		}
		if p != pts[len(pts)-1] && len(pts) < 65536 {
			pts = append(pts, p)
		}
		e.Draft.Points = pts
	default:
		if e.Drag&Left != 0 {
			a.X = p.X
		}
		if e.Drag&Top != 0 {
			a.Y = p.Y
		}
		if e.Drag&Right != 0 {
			b.X = p.X
		}
		if e.Drag&Bottom != 0 {
			b.Y = p.Y
		}
		e.Rect = image.Rectangle{Min: a, Max: b}.Canon()
	}
}

func (e *Editor) End(p image.Point) {
	e.Update(p)
	if e.Drag == Paint {
		m := e.Draft
		if len(m.Points) > 1 || m.Tool == Pen || m.Tool == Marker {
			e.Add(m)
		}
	} else if e.Drag != 0 {
		if e.Rect.Empty() {
			e.Rect = e.before
		} else if e.Drag == Create {
			e.Marks = nil
			e.redo = nil
			e.Tool = Select
		}
	}
	e.Draft = Mark{}
	e.Drag = 0
}
func (e *Editor) CancelDrag() {
	if e.Drag != 0 {
		e.Rect = e.before
		e.Drag = 0
		e.Draft = Mark{}
	}
}
func (e *Editor) Add(m Mark)    { e.Marks = append(e.Marks, m); e.redo = nil }
func (e *Editor) CanRedo() bool { return len(e.redo) > 0 }
func (e *Editor) Undo() {
	if n := len(e.Marks); n > 0 {
		e.redo = append(e.redo, e.Marks[n-1])
		e.Marks = e.Marks[:n-1]
	}
}
func (e *Editor) Redo() {
	if n := len(e.redo); n > 0 {
		e.Marks = append(e.Marks, e.redo[n-1])
		e.redo = e.redo[:n-1]
	}
}

// Dock a panel on a real monitor, keeping it clear of the selection when
// possible. Near a screen edge, try the opposite side before moving inside.
func Dock(area, screen image.Rectangle, size image.Point, gap int) image.Rectangle {
	p := area.Max.Add(image.Pt(-size.X, gap))
	if p.Y+size.Y > screen.Max.Y-gap {
		p.Y = area.Min.Y - size.Y - gap
		if p.Y < screen.Min.Y+gap {
			p.Y = area.Max.Y - size.Y - gap
		}
	}
	p = ClampPoint(p, image.Rectangle{Min: screen.Min.Add(image.Pt(gap, gap)), Max: screen.Max.Sub(size).Sub(image.Pt(gap, gap))})
	return image.Rectangle{Min: p, Max: p.Add(size)}
}
