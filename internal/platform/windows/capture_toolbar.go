package platform

import (
	"desktophub/internal/capture"
	"fmt"
	"image"

	"github.com/lxn/win"
)

const (
	guideBlue  = 0x2189fa
	toolBlue   = 0x1967db
	toolInk    = 0x25334a
	toolPanel  = 0xfafcff
	toolDark   = 0x162335
	toolCenter = win.DT_CENTER | win.DT_VCENTER | win.DT_SINGLELINE | win.DT_END_ELLIPSIS
)

type screenButton struct {
	id, kind, label  string
	tool             capture.Tool
	color            uint32
	index            int
	r                image.Rectangle
	disabled, active bool
}

var drawTools = []struct {
	id, label string
	tool      capture.Tool
}{
	{"select", "移动选区", capture.Select},
	{"box", "矩形  Ctrl+1", capture.Box},
	{"oval", "椭圆  Ctrl+2", capture.Oval},
	{"arrow", "箭头  Ctrl+3", capture.Arrow},
	{"pen", "画笔  Ctrl+4", capture.Pen},
	{"marker", "荧光笔  Ctrl+5", capture.Marker},
	{"mosaic", "马赛克  Ctrl+6", capture.Mosaic},
	{"text", "文字  Ctrl+7", capture.Text},
}
var swatches = []uint32{0xf04444, 0xfb8328, 0xffcf2c, 0x18bd76, 0x2189fa, 0x925bea, 0xffffff, 0x18202e}

func (e *selection) panelRect() image.Rectangle {
	w, h := 504, 42
	if e.ed.Tool != capture.Select && !e.video {
		h += 34
	}
	return capture.Dock(e.ed.Rect, e.monitor, image.Pt(e.px(w), e.px(h)), e.px(10))
}

func (e *selection) layoutButtons() {
	e.buttons = e.buttons[:0]
	if e.ed.Drag != 0 || e.ed.Rect.Empty() {
		return
	}
	origin := e.panelRect().Min
	add := func(x, y, w, h int, b screenButton) {
		b.r = image.Rect(e.px(x), e.px(y), e.px(x+w), e.px(y+h)).Add(origin)
		e.buttons = append(e.buttons, b)
	}
	if e.video {
		add(362, 4, 34, 34, screenButton{id: "cancel", label: "取消  Esc"})
		add(401, 5, 98, 32, screenButton{id: "start", label: "开始录制  Enter"})
		return
	}
	x := 4
	for _, tool := range drawTools {
		add(x, 4, 34, 34, screenButton{id: tool.id, label: tool.label, kind: "tool", tool: tool.tool, active: tool.tool == e.ed.Tool})
		x += 34
	}
	x += 10
	for i, info := range [][2]string{{"undo", "撤销  Ctrl+Z"}, {"redo", "重做  Ctrl+Y"}, {"cancel", "取消  Esc"}, {"pin", "贴到屏幕  Ctrl+T"}, {"save", "保存 PNG  Ctrl+S"}, {"copy", "复制截图  Enter"}} {
		if i == 2 {
			x += 10
		}
		disabled := (i == 0 && len(e.ed.Marks) == 0 && e.editFont == 0) || (i == 1 && !e.ed.CanRedo())
		add(x, 4, 34, 34, screenButton{id: info[0], label: info[1], disabled: disabled})
		x += 34
	}
	if e.ed.Tool == capture.Select {
		return
	}
	if e.ed.Tool != capture.Mosaic {
		for i, c := range swatches {
			add(7+29*i, 42, 29, 30, screenButton{id: fmt.Sprintf("ink%d", i), kind: "ink", label: fmt.Sprintf("#%06X", c), color: c, active: c == e.ed.Ink})
		}
	}
	for i := 0; i < 3; i++ {
		add(252+31*i, 42, 31, 30, screenButton{id: fmt.Sprintf("width%d", i), kind: "width", index: i, label: [3]string{"小号", "中号", "大号"}[i], active: i == e.thickness})
	}
}

func (e *selection) hitButton(p image.Point) string {
	for _, b := range e.buttons {
		if p.In(b.r) && !b.disabled {
			return b.id
		}
	}
	if len(e.buttons) > 0 && p.In(e.panelRect()) {
		return "panel"
	}
	return ""
}

func (e *selection) toolbar() {
	if len(e.buttons) == 0 {
		return
	}
	r := e.panelRect()
	dc := e.stage.dc
	fillUI(dc, r.Inset(-1), 0xb9c8da, e.px(9))
	fillUI(dc, r, toolPanel, e.px(8))
	if e.video {
		stop := "托盘停止"
		if key := e.owner.cfg.RecordKey; key != "" && e.owner.status.RecordIssue == "" {
			stop = key + " 停止"
		}
		uiText(dc, image.Rect(r.Min.X+e.px(6), r.Min.Y, r.Min.X+e.px(360), r.Max.Y), fmt.Sprintf("无声 MP4  ·  %d FPS  ·  %s", e.owner.cfg.FPS, stop), toolInk, e.font, toolCenter)
	} else {
		for _, x := range []int{281, 359} {
			fillUI(dc, image.Rect(e.px(x), e.px(10), e.px(x)+1, e.px(32)).Add(r.Min), 0xd5deea, 0)
		}
		if e.ed.Tool != capture.Select {
			fillUI(dc, image.Rect(e.px(10), e.px(41), r.Dx()-e.px(10), e.px(41)+1).Add(r.Min), 0xdce4ef, 0)
			hint := "右键返回移动"
			if e.ed.Tool == capture.Text {
				hint = "单击输入 · 回车完成"
			}
			if e.ed.Tool == capture.Mosaic {
				uiText(dc, image.Rect(0, e.px(42), e.px(245), r.Dy()).Add(r.Min), "拖动框选马赛克区域", toolInk, e.font, toolCenter)
			}
			uiText(dc, image.Rect(e.px(350), e.px(42), r.Dx(), r.Dy()).Add(r.Min), hint, 0x586982, e.font, toolCenter)
		}
	}
	hover := e.hitButton(e.mouse)
	var hovered screenButton
	for _, b := range e.buttons {
		c := uint32(toolInk)
		if hover == b.id {
			hovered = b
		}
		switch {
		case b.disabled:
			c = 0xb8c2d1
		case b.id == "start":
			bg := uint32(0xd63747)
			if hover == b.id {
				bg = 0xb91c34
			}
			fillUI(dc, b.r, bg, e.px(6))
			uiText(dc, b.r, "●  开始录制", 0xffffff, e.font, toolCenter)
			continue
		case b.id == "copy":
			bg := uint32(toolBlue)
			if hover == b.id {
				bg = 0x104fb5
			}
			fillUI(dc, b.r.Inset(e.px(1)), bg, e.px(6))
			c = 0xffffff
		case b.active && b.kind != "ink":
			fillUI(dc, b.r.Inset(e.px(1)), 0xdcecff, e.px(6))
			c = toolBlue
		case hover == b.id:
			fillUI(dc, b.r.Inset(e.px(1)), 0xe6edf8, e.px(5))
			c = toolBlue
		}
		e.drawGlyph(b, c)
	}
	if hovered.id != "" && e.pressed == "" {
		p := hovered.r.Min.Add(image.Pt(hovered.r.Dx()/2, r.Max.Y-hovered.r.Min.Y+e.px(5)))
		if p.Y+e.px(28) >= e.monitor.Max.Y {
			p.Y = r.Min.Y - e.px(32)
		}
		e.badge(p, hovered.label, toolDark, true)
	}
}

// Original 24-unit line symbols, scaled to the monitor. No dependency on a
// particular build of Segoe MDL2 or on externally installed icon fonts.
func (e *selection) drawGlyph(b screenButton, color uint32) {
	g := startPaths(e.stage.dc)
	defer g.close()
	center := b.r.Min.Add(b.r.Size().Div(2))
	argb := uint32(0xff000000) | color
	if b.kind == "ink" {
		if b.active {
			g.dot(0xff1967db, center, e.px(24))
			g.dot(0xffffffff, center, e.px(20))
		}
		g.dot(0xffccd6e5, center, e.px(17))
		g.dot(0xff000000|b.color, center, e.px(15))
		return
	}
	if b.kind == "width" {
		g.dot(argb, center, e.px(4+b.index*4))
		return
	}
	pen := g.pen(argb, max(1.4, float32(e.dpi)*1.75/96))
	defer gpDeletePen.Call(pen)
	pos := func(x, y int) image.Point { return center.Add(image.Pt(e.px(x)-e.px(12), e.px(y)-e.px(12))) }
	path := func(coords ...int) {
		var pts []win.POINT
		for i := 0; i < len(coords); i += 2 {
			pts = append(pts, point32(pos(coords[i], coords[i+1])))
		}
		g.line(pen, pts)
	}
	rect := func(x, y, w, h int) image.Rectangle { return image.Rectangle{Min: pos(x, y), Max: pos(x+w, y+h)} }
	switch b.id {
	case "select":
		path(12, 3, 12, 21)
		path(3, 12, 21, 12)
		path(9, 6, 12, 3, 15, 6)
		path(9, 18, 12, 21, 15, 18)
		path(6, 9, 3, 12, 6, 15)
		path(18, 9, 21, 12, 18, 15)
	case "box":
		g.outline(pen, rect(3, 5, 18, 14), false)
	case "oval":
		g.outline(pen, rect(3, 4, 18, 16), true)
	case "arrow":
		path(4, 20, 20, 4)
		path(10, 4, 20, 4, 20, 14)
	case "pen":
		path(4, 20, 5, 15, 16, 4, 18, 3, 21, 6, 20, 8, 9, 19, 4, 20)
		path(14, 6, 18, 10)
	case "marker":
		path(4, 16, 8, 12, 7, 10, 15, 2, 22, 9, 14, 17, 12, 16, 8, 20, 4, 16)
		path(8, 12, 12, 16)
		path(3, 21, 20, 21)
	case "mosaic":
		g.outline(pen, rect(4, 4, 16, 16), false)
		for y := 0; y < 3; y++ {
			for x := 0; x < 3; x++ {
				if (x+y)%2 == 0 {
					g.outline(pen, rect(5+x*5, 5+y*5, 4, 4), false)
				}
			}
		}
	case "text":
		path(4, 8, 4, 4, 20, 4, 20, 8)
		path(12, 4, 12, 20)
		path(8, 20, 16, 20)
	case "undo":
		path(9, 4, 3, 10, 9, 16)
		path(4, 10, 13, 10, 17, 11, 20, 14, 21, 19)
	case "redo":
		path(15, 4, 21, 10, 15, 16)
		path(20, 10, 11, 10, 7, 11, 4, 14, 3, 19)
	case "cancel":
		path(5, 5, 19, 19)
		path(5, 19, 19, 5)
	case "pin":
		path(12, 3, 21, 12)
		path(13, 5, 8, 9, 4, 9, 15, 20, 15, 16, 19, 11)
		path(9, 15, 3, 21)
	case "save":
		path(4, 4, 16, 4, 20, 8, 20, 20, 4, 20, 4, 4)
		path(8, 4, 8, 10, 15, 10, 15, 4)
		path(8, 20, 8, 14, 16, 14, 16, 20)
	case "copy":
		g.outline(pen, rect(8, 8, 12, 13), false)
		path(5, 16, 3, 16, 3, 3, 15, 3, 15, 5)
	}
}
