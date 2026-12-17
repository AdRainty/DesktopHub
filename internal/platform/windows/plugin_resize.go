package platform

import (
	"desktophub/internal/plugins"
	"unsafe"

	"github.com/lxn/win"
)

func widgetPixels(n int, dpi uint32) int32 {
	return int32((n*int(max(96, dpi)) + 48) / 96)
}

type resizeGesture struct {
	hit     uintptr
	press   win.POINT
	initial win.RECT
	limits  win.MINMAXINFO
}

func (p *pluginWindow) startResize(h win.HWND, hit uintptr, pt win.POINT) {
	g := &resizeGesture{hit: hit, press: pt}
	if !win.ClientToScreen(h, &g.press) || !win.GetWindowRect(h, &g.initial) {
		return
	}
	p.trackLimits(h, &g.limits)
	p.gesture = g
	defer func() { p.gesture = nil }()
	win.ReleaseCapture()
	win.SendMessage(h, win.WM_NCLBUTTONDOWN, hit, uintptr(uint16(g.press.X))|uintptr(uint16(g.press.Y))<<16)
}

// WebView2 forwards mouse-down asynchronously. When the system sizing loop
// starts, part or all of a quick drag may already have happened. Anchor the
// opposite edge once and always measure from the original mouse-down.
func (g *resizeGesture) bounds(at win.POINT) win.RECT {
	r := g.initial
	lo, hi := g.limits.PtMinTrackSize, g.limits.PtMaxTrackSize
	clamp := func(n, a, b int32) int32 {
		if b < a {
			return max(a, n)
		}
		return max(a, min(b, n))
	}
	dx, dy := at.X-g.press.X, at.Y-g.press.Y
	switch g.hit {
	case win.HTLEFT, win.HTTOPLEFT, win.HTBOTTOMLEFT:
		r.Left = r.Right - clamp(r.Right-r.Left-dx, lo.X, hi.X)
	case win.HTRIGHT, win.HTTOPRIGHT, win.HTBOTTOMRIGHT:
		r.Right = r.Left + clamp(r.Right-r.Left+dx, lo.X, hi.X)
	}
	switch g.hit {
	case win.HTTOP, win.HTTOPLEFT, win.HTTOPRIGHT:
		r.Top = r.Bottom - clamp(r.Bottom-r.Top-dy, lo.Y, hi.Y)
	case win.HTBOTTOM, win.HTBOTTOMLEFT, win.HTBOTTOMRIGHT:
		r.Bottom = r.Top + clamp(r.Bottom-r.Top+dy, lo.Y, hi.Y)
	}
	return r
}

// Store logical dimensions only on a resize. Moving a default-sized window
// or temporarily restricting it to a smaller screen must not pin its size.
func (p *pluginWindow) captureBounds(r win.RECT, dpi uint32) {
	v := &p.boot.Placement
	v.Set, v.X, v.Y = true, r.Left, r.Top
	if p.resizing {
		scale := int(max(96, dpi))
		v.Width = max(plugins.MinWidgetWidth, (int(r.Right-r.Left)*96+scale/2)/scale)
		v.Height = max(plugins.MinWidgetHeight, (int(r.Bottom-r.Top)*96+scale/2)/scale)
	}
}

func (p *pluginWindow) trackLimits(h win.HWND, info *win.MINMAXINFO) {
	dpi := win.GetDpiForWindow(h)
	// Large widgets need more space for their controls. Small manifests
	// retain the same minimum as the package validator.
	info.PtMinTrackSize = win.POINT{
		X: widgetPixels(max(plugins.MinWidgetWidth, min(320, p.boot.Width*2/3)), dpi),
		Y: widgetPixels(max(plugins.MinWidgetHeight, min(300, p.boot.Height*2/3)), dpi),
	}
	var mi win.MONITORINFO
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if win.GetMonitorInfo(win.MonitorFromWindow(h, win.MONITOR_DEFAULTTONEAREST), &mi) {
		r := mi.RcWork
		info.PtMaxTrackSize = win.POINT{X: r.Right - r.Left, Y: r.Bottom - r.Top}
		info.PtMinTrackSize.X = min(info.PtMinTrackSize.X, info.PtMaxTrackSize.X)
		info.PtMinTrackSize.Y = min(info.PtMinTrackSize.Y, info.PtMaxTrackSize.Y)
	}
}
