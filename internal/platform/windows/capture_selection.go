package platform

import (
	"desktophub/internal/capture"
	"errors"
	"image"
	"strings"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

type selection struct {
	owner                *ScreenTools
	h, edit              win.HWND
	oldInput             uintptr
	font, editFont       win.HFONT
	original, dim, stage *surface
	offset, mouse        image.Point
	monitor              image.Rectangle
	dpi                  int
	video, ime, saving   bool
	ed                   capture.Editor
	thickness            int
	buttons              []screenButton
	pressed, problem     string
	text                 capture.Mark
}

var dpiForMonitor = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
var monitorFromPoint = user.NewProc("MonitorFromPoint")

func screenAt(p image.Point) (image.Rectangle, int) {
	mon, _, _ := monitorFromPoint.Call(uintptr(uint32(p.X))|uintptr(uint32(p.Y))<<32, 2)
	var mi win.MONITORINFO
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if mon == 0 || !win.GetMonitorInfo(win.HMONITOR(mon), &mi) {
		return virtualScreen(), 96
	}
	x, y := uint32(96), uint32(96)
	if dpiForMonitor.Find() == nil {
		dpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)))
	}
	r := mi.RcMonitor
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)), max(96, int(x))
}

func (t *ScreenTools) selectImage(mode string, src *surface, offset, mouse image.Point) error {
	e := &selection{owner: t, video: mode == "record", offset: offset, mouse: mouse, original: src, thickness: 1}
	e.ed = capture.Editor{Bounds: image.Rectangle{Max: src.size}, Ink: 0xf04444}
	var err error
	if e.dim, err = newSurface(src.size); err == nil {
		e.stage, err = newSurface(src.size)
	}
	if err != nil {
		e.close()
		return err
	}
	win.GdiFlush()
	for i := 0; i < len(src.pixels); i += 4 {
		// A navy veil hides unselected content without obscuring it completely.
		for c, base := range [3]byte{20, 13, 8} {
			e.dim.pixels[i+c] = byte(int(src.pixels[i+c])*43/100) + base
		}
	}
	e.h = t.popup("Desktop Hub · 框选", e.ed.Bounds.Add(offset), 0)
	if e.h == 0 {
		e.close()
		return errors.New("无法创建框选窗口")
	}
	t.editor = e
	e.setMonitor(mouse)
	e.edit = win.CreateWindowEx(win.WS_EX_CLIENTEDGE, str("EDIT"), nil, win.WS_CHILD|win.ES_MULTILINE|win.ES_AUTOVSCROLL|win.ES_WANTRETURN, 0, 0, 0, 0, e.h, 101, win.GetModuleHandle(nil), nil)
	if e.edit == 0 {
		e.close()
		return errors.New("创建文字标注框失败")
	}
	win.SendMessage(e.edit, win.EM_SETLIMITTEXT, 2048, 0)
	e.oldInput = win.SetWindowLongPtr(e.edit, win.GWLP_WNDPROC, t.editCallback)
	if e.oldInput == 0 {
		e.close()
		return errors.New("文字标注初始化失败")
	}
	t.status.Phase, t.status.Issue = mode, ""
	t.publish()
	win.SetWindowPos(e.h, win.HWND_TOPMOST, int32(offset.X), int32(offset.Y), int32(src.size.X), int32(src.size.Y), win.SWP_SHOWWINDOW)
	win.SetForegroundWindow(e.h)
	win.SetFocus(e.h)
	e.cursor()
	e.refresh()
	win.UpdateWindow(e.h)
	return nil
}

func (e *selection) setMonitor(p image.Point) {
	screen, dpi := screenAt(p.Add(e.offset))
	e.monitor = screen.Sub(e.offset).Intersect(e.ed.Bounds)
	if e.monitor.Empty() {
		e.monitor = e.ed.Bounds
	}
	dpi = min(dpi, max(60, (e.monitor.Dx()-16)*96/525))
	if dpi != e.dpi {
		e.dpi = dpi
		if e.font != 0 {
			win.DeleteObject(win.HGDIOBJ(e.font))
		}
		e.font = screenFont(max(11, e.px(13)), 500)
		e.setWidth()
	}
}
func (e *selection) px(n int) int { return (n*e.dpi + 48) / 96 }
func (e *selection) setWidth() {
	widths := [3]int{2, 4, 7}
	if e.ed.Tool == capture.Text {
		widths = [3]int{18, 24, 34}
	}
	e.ed.Width = max(1, e.px(widths[e.thickness]))
}
func (e *selection) close() {
	e.owner.editor = nil
	if e.h != 0 {
		if e.oldInput != 0 {
			win.SetWindowLongPtr(e.edit, win.GWLP_WNDPROC, e.oldInput)
		}
		win.DestroyWindow(e.h)
		e.h = 0
	}
	if e.font != 0 {
		win.DeleteObject(win.HGDIOBJ(e.font))
	}
	if e.editFont != 0 {
		win.DeleteObject(win.HGDIOBJ(e.editFont))
	}
	e.original.close()
	e.stage.close()
	e.dim.close()
}
func (e *selection) refresh() {
	if e.h != 0 {
		e.layoutButtons()
		win.InvalidateRect(e.h, nil, false)
	}
}

func (e *selection) beginText(p image.Point) {
	e.text = capture.Mark{Tool: capture.Text, Ink: e.ed.Ink, Width: e.ed.Width, Points: []image.Point{p}}
	e.editFont = screenFont(e.ed.Width, 600)
	win.SendMessage(e.edit, win.WM_SETFONT, uintptr(e.editFont), 1)
	win.SendMessage(e.edit, win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(str(""))))
	w := max(e.px(90), e.ed.Rect.Max.X-p.X+8)
	height := max(e.ed.Width*2, min(e.ed.Width*4, e.ed.Rect.Max.Y-p.Y+8))
	q := capture.ClampPoint(p.Sub(image.Pt(4, 4)), image.Rectangle{Min: e.monitor.Min, Max: e.monitor.Max.Sub(image.Pt(w, height))})
	win.MoveWindow(e.edit, int32(q.X), int32(q.Y), int32(w), int32(height), true)
	win.ShowWindow(e.edit, win.SW_SHOW)
	win.SetFocus(e.edit)
	e.refresh()
}

func (e *selection) endText(commit bool) {
	if e.editFont == 0 {
		return
	}
	if commit {
		var b [2050]uint16
		win.SendMessage(e.edit, win.WM_GETTEXT, uintptr(len(b)), uintptr(unsafe.Pointer(&b[0])))
		e.text.Text = windows.UTF16ToString(b[:])
		if strings.TrimSpace(e.text.Text) != "" {
			e.ed.Add(e.text)
		}
	}
	e.ime = false
	win.ShowWindow(e.edit, win.SW_HIDE)
	win.SendMessage(e.edit, win.WM_SETFONT, 0, 0)
	win.DeleteObject(win.HGDIOBJ(e.editFont))
	e.editFont = 0
	win.SetFocus(e.h)
	e.refresh()
}

func (t *ScreenTools) input(h win.HWND, m uint32, w, l uintptr) uintptr {
	e := t.editor
	if e == nil || h != e.edit {
		return win.DefWindowProc(h, m, w, l)
	}
	switch m {
	case 0x10d:
		e.ime = true
	case 0x10e:
		e.ime = false
	case win.WM_KEYDOWN:
		if !e.ime && (w == 'S' || w == 'T') && win.GetKeyState(win.VK_CONTROL) < 0 {
			e.endText(true)
			e.key(w)
			return 0
		}
		if !e.ime && (w == win.VK_ESCAPE || w == win.VK_RETURN && win.GetKeyState(win.VK_SHIFT) >= 0) {
			e.endText(w == win.VK_RETURN)
			return 0
		}
	case win.WM_CHAR:
		if e.editFont == 0 || w == win.VK_ESCAPE {
			return 0
		}
	}
	return win.CallWindowProc(e.oldInput, h, m, w, l)
}

func (e *selection) finish(action string) error {
	t := e.owner
	if e.ed.Rect.Empty() || e.ed.Drag != 0 {
		return nil
	}
	if e.video {
		area := e.ed.Rect.Add(e.offset)
		if _, err := capture.VideoSize(area); err != nil {
			return err
		}
		if err := EnsureCaptureDir(t.status.Directory); err != nil {
			return err
		}
		e.close()
		t.startVideo(area)
		return nil
	}
	e.stage.compose(e.original, &e.ed)
	out, err := e.stage.crop(e.ed.Rect)
	if err != nil {
		return err
	}
	defer func() {
		if out != nil {
			out.close()
		}
	}()
	switch action {
	case "save":
		if err := EnsureCaptureDir(t.status.Directory); err != nil {
			return err
		}
		e.saving = true
		t.saveImage(out, e)
		return nil
	case "pin":
		if err := t.pin(out, e.ed.Rect.Min.Add(e.offset)); err != nil {
			return err
		}
		out = nil // transferred to the pinned window
	case "copy":
		if err = out.copyImage(t.Shell.Handle); err != nil {
			return err
		}
	default:
		return errors.New("截图操作无效")
	}
	t.cancelSelection()
	return nil
}

func (e *selection) action(id string) {
	e.problem = ""
	switch id {
	case "cancel":
		e.owner.cancelSelection()
	case "undo":
		e.ed.Undo()
	case "redo":
		e.ed.Redo()
	case "save", "pin", "copy", "start":
		if err := e.finish(id); err != nil {
			e.problem = err.Error()
		}
	default:
		for _, b := range e.buttons {
			if b.id != id {
				continue
			}
			switch b.kind {
			case "tool":
				if e.ed.Tool == b.tool {
					e.ed.Tool = capture.Select
				} else {
					e.ed.Tool = b.tool
				}
			case "ink":
				e.ed.Ink = b.color
			case "width":
				e.thickness = b.index
			}
			e.setWidth()
			break
		}
	}
	e.refresh()
}

func (e *selection) key(w uintptr) {
	if w == win.VK_ESCAPE {
		e.owner.cancelSelection()
		return
	}
	if e.ed.Drag != 0 || e.pressed != "" {
		return
	}
	ctrl := win.GetKeyState(win.VK_CONTROL) < 0
	if ctrl && w == 'A' {
		e.ed.Rect = e.monitor
		e.refresh()
		return
	}
	if e.ed.Rect.Empty() {
		return
	}
	if w == win.VK_RETURN {
		e.action("copy")
		return
	}
	if w >= win.VK_LEFT && w <= win.VK_DOWN {
		move := map[uintptr]image.Point{win.VK_LEFT: {X: -1}, win.VK_UP: {Y: -1}, win.VK_RIGHT: {X: 1}, win.VK_DOWN: {Y: 1}}[w]
		next := e.ed.Rect.Add(move)
		if next.In(e.ed.Bounds) {
			e.ed.Rect = next
			e.refresh()
		}
		return
	}
	if !ctrl || e.video {
		return
	}
	if id := map[uintptr]string{'C': "copy", 'S': "save", 'T': "pin", 'Z': "undo", 'Y': "redo", '1': "box", '2': "oval", '3': "arrow", '4': "pen", '5': "marker", '6': "mosaic", '7': "text"}[w]; id != "" {
		e.action(id)
	}
}

func (e *selection) press(p image.Point) {
	e.endText(true)
	e.problem = ""
	e.mouse = p
	if id := e.hitButton(p); id != "" {
		e.pressed = id
		win.SetCapture(e.h)
		return
	}
	if e.ed.Tool == capture.Text && p.In(e.ed.Rect) {
		e.beginText(p)
		return
	}
	e.setMonitor(p)
	e.ed.Begin(p, e.px(5))
	win.SetCapture(e.h)
	e.refresh()
}
func (e *selection) release(p image.Point) {
	e.mouse = p
	id := e.pressed
	e.pressed = ""
	if e.ed.Drag != 0 {
		e.ed.End(p)
		e.setMonitor(p)
	}
	win.ReleaseCapture()
	if id != "" && id == e.hitButton(p) {
		e.action(id)
	} else {
		e.refresh()
	}
}

func (e *selection) cursor() {
	shape := win.IDC_CROSS
	hit := e.ed.Drag
	if hit == 0 {
		hit = e.ed.Hit(e.mouse, e.px(5))
	}
	switch hit {
	case capture.Move:
		shape = win.IDC_SIZEALL
	case capture.Left, capture.Right:
		shape = win.IDC_SIZEWE
	case capture.Top, capture.Bottom:
		shape = win.IDC_SIZENS
	case capture.Top | capture.Left, capture.Bottom | capture.Right:
		shape = win.IDC_SIZENWSE
	case capture.Top | capture.Right, capture.Bottom | capture.Left:
		shape = win.IDC_SIZENESW
	case capture.Paint:
		if e.ed.Tool == capture.Text {
			shape = win.IDC_IBEAM
		}
	}
	if e.hitButton(e.mouse) != "" {
		shape = win.IDC_HAND
	}
	win.SetCursor(systemCursor(uintptr(shape)))
}

func localPoint(l uintptr) image.Point { return image.Pt(int(int16(l)), int(int16(l>>16))) }

func (e *selection) proc(m uint32, w, l uintptr) uintptr {
	if e.saving && (m == win.WM_LBUTTONDOWN || m == win.WM_LBUTTONUP || m == win.WM_LBUTTONDBLCLK || m == win.WM_KEYDOWN && w != win.VK_ESCAPE) {
		return 0
	}
	switch m {
	case win.WM_PAINT:
		e.paint()
	case win.WM_KEYDOWN:
		e.key(w)
	case win.WM_SETCURSOR:
		if win.HWND(w) == e.h {
			e.cursor()
			return 1
		}
		return win.DefWindowProc(e.h, m, w, l)
	case win.WM_MOUSEMOVE:
		p := localPoint(l)
		if p == e.mouse {
			return 0
		}
		old := e.hitButton(e.mouse)
		e.mouse = p
		if e.ed.Drag != 0 {
			e.ed.Update(p)
		}
		if e.ed.Rect.Empty() && !p.In(e.monitor) {
			e.setMonitor(p)
		}
		e.cursor()
		if e.ed.Rect.Empty() || e.ed.Drag != 0 || old != e.hitButton(p) {
			e.refresh()
		}
	case win.WM_LBUTTONDOWN:
		e.press(localPoint(l))
	case win.WM_LBUTTONUP:
		e.release(localPoint(l))
	case win.WM_LBUTTONDBLCLK:
		if !e.video && e.ed.Tool == capture.Select && localPoint(l).In(e.ed.Rect) && e.hitButton(localPoint(l)) == "" {
			e.action("copy")
		} else {
			e.press(localPoint(l))
		}
	case win.WM_CAPTURECHANGED, win.WM_CANCELMODE:
		if e.ed.Drag != 0 || e.pressed != "" {
			e.ed.CancelDrag()
			e.pressed = ""
			e.refresh()
		}
	case win.WM_RBUTTONUP:
		if e.editFont != 0 {
			e.endText(false)
		} else if e.ed.Tool != capture.Select {
			e.ed.Tool = capture.Select
			e.refresh()
		} else {
			e.owner.cancelSelection()
		}
	case win.WM_CLOSE, win.WM_DISPLAYCHANGE:
		e.owner.cancelSelection()
	default:
		return win.DefWindowProc(e.h, m, w, l)
	}
	return 0
}
