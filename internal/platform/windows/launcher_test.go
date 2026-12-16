package platform

import (
	"context"
	"desktophub/internal/search"
	"errors"
	"github.com/lxn/win"
	"image"
	"image/png"
	"os"
	"testing"
	"time"
	"unsafe"
)

// Capture only our client area, using an opt-in interactive Windows test.
func snapshot(h win.HWND, path string) error {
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
	win.BitBlt(m, 0, 0, w, y, dc, 0, 0, win.SRCCOPY)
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
func TestLauncherWindow(t *testing.T) {
	path := os.Getenv("HUB_GUI_TEST")
	if path == "" {
		t.Skip("requires interactive session")
	}
	s := &Shell{Name: "DesktopHub_TestQuick", Menu: func() []Action { return nil }, Action: func(string) {}}
	if e := s.Start(); e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := &search.Catalog{}
	c.Replace(search.Commands(), map[string]search.Usage{})
	result := make(chan search.Item, 1)
	l := &Launcher{Shell: s, Search: c, Theme: "light", Ctx: context.Background(), Execute: func(v search.Item, _ string) { result <- v }}
	if e := s.Call(l.Init); e != nil {
		t.Fatal(e)
	}
	defer s.Call(func() error { l.Close(); return nil })
	call := func(f func()) {
		if e := s.Call(func() error { f(); return nil }); e != nil {
			t.Fatal(e)
		}
	}
	call(func() {
		if e := l.Hotkey.Register(s.Handle, "Ctrl+Alt+Shift+F9"); e != nil {
			t.Error(e)
		}
		var other Hotkey
		if other.Register(s.Handle, "Ctrl+Alt+Shift+F9") == nil {
			other.Close()
			t.Error("hotkey conflict undetected")
		}
		l.Toggle()
		if !win.IsWindowVisible(l.hwnd) {
			t.Error("hidden")
		}
		win.UpdateWindow(l.hwnd)
	})

	call(func() {
		if !win.IsWindowVisible(l.hwnd) {
			l.Show("")
		}
		win.UpdateWindow(l.hwnd)
		if e := snapshot(l.hwnd, path+"/quick.png"); e != nil {
			t.Error(e)
		}
		l.Toggle()
		if win.IsWindowVisible(l.hwnd) {
			t.Error("toggle hide")
		}
		start := time.Now()
		l.Toggle()
		win.UpdateWindow(l.hwnd)
		win.UpdateWindow(l.edit)
		t.Log("warm through UpdateWindow", time.Since(start), "focused", win.GetFocus() == l.edit)
		win.SendMessage(l.edit, win.WM_KEYDOWN, win.VK_RIGHT, 0)
		if l.current != 1 {
			t.Error("arrow")
		}
		win.SendMessage(l.edit, win.WM_KEYDOWN, win.VK_ESCAPE, 0)
		if win.IsWindowVisible(l.hwnd) {
			t.Error("escape")
		}
		l.Show("ds")
	})
	time.Sleep(190 * time.Millisecond)
	call(func() {
		if e := snapshot(l.hwnd, path+"/results.png"); e != nil {
			t.Error(e)
		}
		win.SendMessage(l.edit, win.WM_KEYDOWN, win.VK_RETURN, 0)
	})
	select {
	case v := <-result:
		if v.Target != "shutdown" {
			t.Error(v.Target)
		}
	case <-time.After(time.Second):
		t.Fatal("enter")
	}
}
