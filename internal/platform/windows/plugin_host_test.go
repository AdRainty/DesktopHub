package platform

import (
	"runtime"
	"testing"

	"github.com/lxn/win"
	"github.com/wailsapp/go-webview2/pkg/edge"
)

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
