//go:build e2e

package platform

import (
	"errors"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"image"
	"image/png"
	"os"
	"unsafe"
)

func Capture(name, path string) error {
	h := win.FindWindow(str(name), nil)
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	if pid != windows.GetCurrentProcessId() {
		return errors.New("missing app window")
	}
	return snapshotMain(h, path)
}

// Capture only our client area, using an opt-in interactive Windows test.
func snapshotMain(h win.HWND, path string) error {
	var r win.RECT
	win.GetClientRect(h, &r)
	w, y := r.Right, r.Bottom
	dc := win.GetDC(h)
	defer win.ReleaseDC(h, dc)
	m := win.CreateCompatibleDC(dc)
	defer win.DeleteDC(m)
	b := win.CreateCompatibleBitmap(dc, w, y)
	defer win.DeleteObject(win.HGDIOBJ(b))
	old := win.SelectObject(m, win.HGDIOBJ(b))
	user.NewProc("PrintWindow").Call(uintptr(h), uintptr(m), 3)
	win.SelectObject(m, old)
	im := image.NewRGBA(image.Rect(0, 0, int(w), int(y)))
	info := win.BITMAPINFO{}
	info.BmiHeader = win.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(info.BmiHeader)), BiWidth: w, BiHeight: -y, BiBitCount: 32, BiPlanes: 1}
	if win.GetDIBits(dc, b, 0, uint32(y), &im.Pix[0], &info, 0) == 0 {
		return errors.New("GetDIBits")
	}
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+2], im.Pix[i+3] = im.Pix[i+2], im.Pix[i], 255
	}
	f, e := os.Create(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return png.Encode(f, im)
}
