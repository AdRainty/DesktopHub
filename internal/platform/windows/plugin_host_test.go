package platform

import (
	"desktophub/internal/plugins"
	"runtime"
	"testing"

	"github.com/lxn/win"
	"github.com/wailsapp/go-webview2/pkg/edge"
)

func TestResizeGesture(t *testing.T) {
	g := resizeGesture{initial: win.RECT{Left: -300, Top: 10, Right: 200, Bottom: 410}, press: win.POINT{X: -10, Y: 200},
		limits: win.MINMAXINFO{PtMinTrackSize: win.POINT{X: 240, Y: 140}, PtMaxTrackSize: win.POINT{X: 800, Y: 650}}}
	for _, tc := range []struct {
		hit                      uintptr
		left, top, right, bottom int32
	}{
		{win.HTLEFT, -280, 10, 200, 410}, {win.HTRIGHT, -300, 10, 220, 410},
		{win.HTTOP, -300, 40, 200, 410}, {win.HTBOTTOM, -300, 10, 200, 440},
		{win.HTTOPLEFT, -280, 40, 200, 410}, {win.HTTOPRIGHT, -300, 40, 220, 410},
		{win.HTBOTTOMLEFT, -280, 10, 200, 440}, {win.HTBOTTOMRIGHT, -300, 10, 220, 440},
	} {
		g.hit = tc.hit
		if r := g.bounds(win.POINT{X: 10, Y: 230}); r != (win.RECT{Left: tc.left, Top: tc.top, Right: tc.right, Bottom: tc.bottom}) {
			t.Errorf("edge %d moved the wrong boundary: %+v", tc.hit, r)
		}
	}
	g.hit = win.HTTOPLEFT
	if r := g.bounds(win.POINT{X: 2000, Y: -2000}); r.Left != -40 || r.Top != -240 || r.Right != 200 || r.Bottom != 410 {
		t.Fatal("size limits should keep the opposite corner anchored", r)
	}
}

func TestWidgetResize(t *testing.T) {
	p := pluginWindow{boot: plugins.Boot{Width: 320, Height: 248}}
	r := win.RECT{Left: -1340, Top: 80, Right: -600, Bottom: 580}
	p.captureBounds(r, 120)
	v := &p.boot.Placement
	if !v.Set || v.X != -1340 || v.Y != 80 || v.Width != 0 || v.Height != 0 {
		t.Fatal("moving first window should preserve default size", *v)
	}
	p.resizing = true
	p.captureBounds(r, 120)
	if v.Width != 592 || v.Height != 400 || widgetPixels(v.Width, 120) != 740 || widgetPixels(v.Height, 144) != 600 {
		t.Fatal("incorrect logical dimensions", *v)
	}
	p.resizing = false
	p.captureBounds(win.RECT{Right: 480, Bottom: 320}, 96)
	if v.Width != 592 || v.Height != 400 || v.X != 0 || v.Y != 0 {
		t.Fatal("new display should retain preferred size", *v)
	}
}

func TestWidgetModalFocus(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Reproduce a modal picker returning focus while the owner is disabled.
	// No controller is attached. Touching it synchronously would panic.
	h := win.CreateWindowEx(win.WS_EX_TOOLWINDOW, str("STATIC"), nil,
		win.WS_POPUP|win.WS_DISABLED, 0, 0, 280, 180, 0, 0, win.GetModuleHandle(nil), nil)
	if h == 0 {
		t.Fatal("could not create test owner")
	}
	defer win.DestroyWindow(h)
	p := pluginWindow{h: h, ready: true, web: &edge.Chromium{}}
	var msg win.MSG
	queued := func() bool { return win.PeekMessage(&msg, h, pluginFocus, pluginFocus, win.PM_REMOVE) }
	p.proc(h, win.WM_ENABLE, 0, 0)
	if queued() {
		t.Fatal("tried to focus a disabled window")
	}
	p.proc(h, win.WM_SETFOCUS, 0, 0)
	if !queued() {
		t.Fatal("expected a deferred focus check")
	}
	p.proc(h, pluginFocus, 0, 0)
	p.proc(h, pluginShow, 0, 0)
	if win.IsWindowVisible(h) {
		t.Fatal("show interrupted a modal dialog")
	}
	win.EnableWindow(h, true)
	p.proc(h, win.WM_ENABLE, 1, 0)
	if !queued() {
		t.Fatal("missing focus recheck after enabling owner")
	}
	p.proc(h, pluginFocus, 0, 0)
}

func TestWidgetLayout(t *testing.T) {
	// Negative work area simulates the monitor to the left of the primary.
	for _, work := range []win.RECT{{Left: -1280, Top: -120, Right: 0, Bottom: 690}, {Right: 1366, Bottom: 730}} {
		used := []win.RECT{}
		for i := 0; i < 6; i++ {
			w, h := int32(306+i*6), int32(185+i*10)
			r := freeWidgetRect(work, used, w, h, 16)
			if r.Left < work.Left || r.Top < work.Top || r.Right > work.Right || r.Bottom > work.Bottom || r.Right-r.Left != w || r.Bottom-r.Top != h {
				t.Fatalf("widget %d outside work area: %v", i, r)
			}
			for _, prev := range used {
				if prev.Left < r.Right && prev.Right > r.Left && prev.Top < r.Bottom && prev.Bottom > r.Top {
					t.Fatalf("overlap %v / %v", prev, r)
				}
			}
			used = append(used, r)
		}
	}
	work := win.RECT{Left: 5, Top: 20, Right: 285, Bottom: 200}
	if got := freeWidgetRect(work, []win.RECT{work}, 280, 180, 16); got != work {
		t.Fatal("small desktop", got)
	}
}
