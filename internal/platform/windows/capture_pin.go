package platform

import (
	"desktophub/internal/capture"
	"errors"
	"image"
	"unsafe"

	"github.com/lxn/win"
)

type pinned struct {
	src    *surface
	zoom   int
	drag   bool
	anchor image.Point
}

func (t *ScreenTools) pin(src *surface, origin image.Point) error {
	h := t.popup("Desktop Hub · 贴图", image.Rectangle{Min: origin, Max: origin.Add(src.size)}, 0)
	if h == 0 {
		return errors.New("无法创建贴图")
	}
	t.pins[h] = &pinned{src: src, zoom: 100}
	win.ShowWindow(h, win.SW_SHOW)
	win.SetForegroundWindow(h)
	win.SetFocus(h)
	win.UpdateWindow(h)
	t.publish()
	return nil
}
func (t *ScreenTools) unpin(h win.HWND) {
	if pin := t.pins[h]; pin != nil {
		delete(t.pins, h)
		win.DestroyWindow(h)
		pin.src.close()
		t.publish()
	}
}
func (pin *pinned) resize(h win.HWND, zoom int) {
	zoom = capture.Clamp(zoom, 10, 400)
	var r win.RECT
	win.GetWindowRect(h, &r)
	w, hgt := max(1, pin.src.size.X*zoom/100), max(1, pin.src.size.Y*zoom/100)
	if w > 32767 || hgt > 32767 {
		return
	}
	x, y := (int(r.Left)+int(r.Right)-w)/2, (int(r.Top)+int(r.Bottom)-hgt)/2
	pin.zoom = zoom
	win.SetWindowPos(h, win.HWND_TOPMOST, int32(x), int32(y), int32(w), int32(hgt), win.SWP_NOACTIVATE)
	win.InvalidateRect(h, nil, false)
}

func pinMenu(h win.HWND) int {
	menu := win.CreatePopupMenu()
	if menu == 0 {
		return 0
	}
	defer win.DestroyMenu(menu)
	for i, label := range []string{"复制原图\tCtrl+C", "保存 PNG\tCtrl+S", "还原尺寸\t100%", "关闭贴图\tEsc"} {
		appendMenu.Call(uintptr(menu), 0, uintptr(i+1), uintptr(unsafe.Pointer(str(label))))
	}
	var pt win.POINT
	win.GetCursorPos(&pt)
	win.SetForegroundWindow(h)
	return int(win.TrackPopupMenu(menu, win.TPM_RIGHTBUTTON|win.TPM_RETURNCMD, pt.X, pt.Y, 0, h, nil))
}
func (t *ScreenTools) pinProc(h win.HWND, pin *pinned, m uint32, w, l uintptr) uintptr {
	action := 0
	switch m {
	case win.WM_PAINT:
		var ps win.PAINTSTRUCT
		dc := win.BeginPaint(h, &ps)
		var r win.RECT
		win.GetClientRect(h, &r)
		win.SetStretchBltMode(dc, win.HALFTONE)
		win.StretchBlt(dc, 0, 0, r.Right, r.Bottom, pin.src.dc, 0, 0, int32(pin.src.size.X), int32(pin.src.size.Y), win.SRCCOPY)
		win.EndPaint(h, &ps)
	case win.WM_SETCURSOR:
		win.SetCursor(systemCursor(win.IDC_SIZEALL))
		return 1
	case win.WM_LBUTTONDOWN:
		pin.drag = true
		pin.anchor = localPoint(l)
		win.SetCapture(h)
	case win.WM_MOUSEMOVE:
		if pin.drag {
			d := localPoint(l).Sub(pin.anchor)
			var r win.RECT
			win.GetWindowRect(h, &r)
			win.SetWindowPos(h, win.HWND_TOPMOST, r.Left+int32(d.X), r.Top+int32(d.Y), 0, 0, win.SWP_NOSIZE|win.SWP_NOACTIVATE)
		}
	case win.WM_LBUTTONUP, win.WM_CAPTURECHANGED:
		pin.drag = false
		if m == win.WM_LBUTTONUP {
			win.ReleaseCapture()
		}
	case win.WM_MOUSEWHEEL:
		d := 10
		if int16(w>>16) < 0 {
			d = -10
		}
		pin.resize(h, pin.zoom+d)
	case win.WM_RBUTTONUP:
		action = pinMenu(h)
	case win.WM_CLOSE, win.WM_LBUTTONDBLCLK:
		action = 4
	case win.WM_KEYDOWN:
		if l&(1<<30) != 0 {
			return 0
		}
		if w == win.VK_ESCAPE {
			action = 4
		}
		if win.GetKeyState(win.VK_CONTROL) < 0 {
			if w == 'C' {
				action = 1
			}
			if w == 'S' {
				action = 2
			}
		}
	default:
		return win.DefWindowProc(h, m, w, l)
	}
	if t.pins[h] != pin {
		return 0
	}
	switch action {
	case 1:
		if err := pin.src.copyImage(t.Shell.Handle); err != nil {
			t.notify("复制贴图失败", err.Error())
		}
	case 2:
		t.saveImage(pin.src, nil)
	case 3:
		pin.resize(h, 100)
	case 4:
		t.unpin(h)
	}
	return 0
}
