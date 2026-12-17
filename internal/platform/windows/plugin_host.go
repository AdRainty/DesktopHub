package platform

import (
	"desktophub/internal/plugins"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/lxn/win"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

//go:embed plugin_host.html
var pluginShell string

const (
	pluginShow          = win.WM_APP + 28
	pluginDrag          = win.WM_APP + 29
	pluginFocus         = win.WM_APP + 30
	pluginReceipt       = win.WM_APP + 31
	pluginResize        = win.WM_APP + 32
	pluginResetSize     = win.WM_APP + 33
	pluginTheme         = win.WM_APP + 34
	pluginServiceCall   = win.WM_APP + 35
	pluginServiceReply  = win.WM_APP + 36
	noRedirectionBitmap = 0x00200000
)

type pluginWindow struct {
	h        win.HWND
	web      *edge.Chromium
	link     *serviceBridge
	boot     plugins.Boot
	out      *json.Encoder
	ready    bool
	failed   bool
	resizing bool
	gesture  *resizeGesture
	pending  *plugins.Event
}

// Each plugin has its own process and STA. This entry point never constructs
// a Wails application, connects to either SQLite database or registers hotkeys.
func RunPluginHost() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dec := json.NewDecoder(os.Stdin)
	p := &pluginWindow{out: json.NewEncoder(os.Stdout)}
	// The pipe is JSON, not markup. Preserve the UTF-8 storage quota even
	// when the state contains many angle brackets or ampersands.
	p.out.SetEscapeHTML(false)
	if err := dec.Decode(&p.boot); err != nil {
		return err
	}
	if err := initSTA(); err != nil {
		return err
	}
	defer ole.CoUninitialize()

	class := str("DesktopHubPlugin." + p.boot.ID)
	inst := win.GetModuleHandle(nil)
	wc := win.WNDCLASSEX{HInstance: inst, LpszClassName: class, HCursor: systemCursor(win.IDC_ARROW), LpfnWndProc: syscall.NewCallback(p.proc)}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if win.RegisterClassEx(&wc) == 0 {
		return errors.New("插件窗口注册失败")
	}
	defer unregister(class, inst)
	p.h = win.CreateWindowEx(win.WS_EX_TOOLWINDOW|noRedirectionBitmap, class, str("Desktop Hub · "+p.boot.Name), win.WS_POPUP|win.WS_THICKFRAME|win.WS_CLIPCHILDREN, 0, 0, 320, 200, 0, 0, inst, nil)
	if p.h == 0 {
		return errors.New("插件窗口创建失败")
	}
	defer func() {
		if p.h != 0 {
			win.DestroyWindow(p.h)
		}
	}()
	p.position()
	p.boot.Occupied = nil
	if p.boot.Connection != nil {
		if err := p.openService(); err != nil {
			return err
		}
		defer p.link.close()
	}
	if err := p.load(); err != nil {
		return err
	}
	defer p.web.ShuttingDown()
	h := p.h
	go func() {
		var action string
		for dec.Decode(&action) == nil {
			if action == "theme:light" || action == "theme:dark" || action == "theme:system" {
				var mode uintptr
				if action == "theme:light" {
					mode = 1
				} else if action == "theme:dark" {
					mode = 2
				}
				win.PostMessage(h, pluginTheme, mode, 0)
			} else if action == "show" {
				win.PostMessage(h, pluginShow, 0, 0)
			} else if kind, number, ok := strings.Cut(action, ":"); ok && (kind == "saved" || kind == "rejected") {
				id, err := strconv.ParseUint(number, 10, 32)
				if err == nil && id != 0 {
					var saved uintptr
					if kind == "saved" {
						saved = 1
					}
					win.PostMessage(h, pluginReceipt, uintptr(id), saved)
				}
			}
		}
		win.PostMessage(h, win.WM_CLOSE, 0, 0)
	}()
	var msg win.MSG
	var pin runtime.Pinner
	pin.Pin(&msg)
	defer pin.Unpin()
	for win.GetMessage(&msg, 0, 0, 0) > 0 {
		win.TranslateMessage(&msg)
		win.DispatchMessage(&msg)
	}
	if !p.ready || p.failed {
		return errors.New("插件窗口未正常运行")
	}
	return nil
}

func (p *pluginWindow) load() error {
	c := edge.NewChromium()
	c.DataPath = p.boot.Profile
	c.SetErrorCallback(func(error) { os.Exit(1) })
	c.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	c.ProcessFailedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2ProcessFailedEventArgs) {
		p.failed = true
		win.PostMessage(p.h, win.WM_CLOSE, 0, 0)
	}
	c.MessageCallback = func(raw string, _ *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		source, err := args.GetSource()
		if err == nil && source == "about:blank" {
			p.message(raw)
		}
	}
	c.WebResourceRequestedCallback = func(_ *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		r, err := c.Environment().CreateWebResourceResponse(nil, 403, "Offline", "Content-Type: text/plain")
		if err != nil {
			os.Exit(1)
		}
		defer r.Release()
		if args.PutResponse(r) != nil {
			os.Exit(1)
		}
	}
	if !c.Embed(uintptr(p.h)) {
		return errors.New("无法加载插件视图")
	}
	c.AddWebResourceRequestedFilter("*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)
	s, err := c.GetSettings()
	if err != nil {
		return err
	}
	if err = errors.Join(s.PutAreHostObjectsAllowed(false), s.PutAreDefaultContextMenusEnabled(false), s.PutAreDevToolsEnabled(false), s.PutAreDefaultScriptDialogsEnabled(false), s.PutIsStatusBarEnabled(false), s.PutIsZoomControlEnabled(false)); err != nil {
		return err
	}
	_ = c.PutIsGeneralAutofillEnabled(false)
	_ = c.PutIsPasswordAutosaveEnabled(false)
	_ = c.AllowExternalDrag(false)
	c.SetBackgroundColour(0, 0, 0, 0)
	if v3 := c.GetController().GetICoreWebView2Controller3(); v3 != nil {
		_ = v3.PutShouldDetectMonitorScaleChanges(true)
	}
	p.web = c
	c.Resize()
	// Marshal escapes HTML delimiters and line separators. The iframe has an
	// opaque origin, no host objects and no application bridge.
	p.boot.Profile = ""
	data, err := json.Marshal(p.boot)
	if err != nil {
		return err
	}
	c.NavigateToString(strings.Replace(pluginShell, "__DESKTOP_HUB_PLUGIN__", string(data), 1))
	p.boot.Page = ""
	p.boot.State = nil
	return nil
}

func (p *pluginWindow) showReady() {
	if !p.ready {
		// Show without taking focus. The first ShowWindow may inherit a
		// hidden startup mode from a background launch of the main app.
		z := win.HWND(win.HWND_TOP)
		if p.boot.Restore {
			z = win.HWND_BOTTOM
		}
		if !win.SetWindowPos(p.h, z, 0, 0, 0, 0, win.SWP_SHOWWINDOW|win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOACTIVATE) || p.web.Show() != nil {
			p.failed = true
			win.PostMessage(p.h, win.WM_CLOSE, 0, 0)
			return
		}
		p.web.Resize()
		p.ready = true
		p.postString("theme:" + p.boot.Theme)
		if p.link != nil {
			win.SetTimer(p.h, 2, 1800, 0)
		}
		p.savePlacement()
		p.send(plugins.Event{Type: "ready"})
	}
}

func (p *pluginWindow) message(raw string) {
	if len(raw) > plugins.MaxState+100 {
		return
	}
	var msg struct {
		Type          string
		State         json.RawMessage
		Data          json.RawMessage
		Request       uint32
		Permit, Token string
		Value         int
		X, Y          int32
	}
	if json.Unmarshal([]byte(raw), &msg) != nil {
		return
	}
	switch msg.Type {
	case "service":
		if p.link != nil && msg.Request != 0 {
			if rejected := p.link.handle(msg.Request, msg.Data, msg.Permit, msg.Token); rejected != "" {
				p.postString(rejected)
			}
		}
	case "ready":
		p.showReady()
	case "error":
		if !p.failed {
			p.send(plugins.Event{Type: "error"})
		}
	case "drag":
		win.PostMessage(p.h, pluginDrag, 0, 0)
	case "resize":
		if msg.Value >= win.HTLEFT && msg.Value <= win.HTBOTTOMRIGHT && msg.X >= 0 && msg.Y >= 0 && msg.X <= 32767 && msg.Y <= 32767 {
			win.PostMessage(p.h, pluginResize, uintptr(msg.Value), uintptr(msg.X)|uintptr(msg.Y)<<16)
		}
	case "resetSize":
		win.PostMessage(p.h, pluginResetSize, 0, 0)
	case "close":
		win.PostMessage(p.h, win.WM_CLOSE, 0, 0)
	case "opacity":
		if msg.Value >= 20 && msg.Value <= 100 {
			p.boot.Placement.Opacity = msg.Value
			p.savePlacement()
		}
	case "state":
		if p.link == nil && len(msg.State) > 0 && len(msg.State) <= plugins.MaxState {
			// Bound disk writes during typing. The last value is also flushed on close.
			if p.pending == nil {
				win.SetTimer(p.h, 1, 200, 0)
			} else if p.pending.Request != 0 {
				// A superseded snapshot never reaches the database.
				p.receipt(p.pending.Request, false)
			}
			p.pending = &plugins.Event{Type: "state", State: msg.State, Request: msg.Request}
		}
	}
}

func (p *pluginWindow) send(e plugins.Event) {
	if p.out.Encode(e) != nil {
		win.PostMessage(p.h, win.WM_CLOSE, 0, 0)
	}
}
func (p *pluginWindow) flush() {
	if p.pending != nil {
		win.KillTimer(p.h, 1)
		p.send(*p.pending)
		p.pending = nil
	}
}

// Return only the result and a numeric request ID, never a database error or
// any other plugin's data. WebView2 objects must be accessed on the UI thread.
func (p *pluginWindow) receipt(request uint32, saved bool) {
	if request == 0 {
		return
	}
	kind := "rejected:"
	if saved {
		kind = "saved:"
	}
	p.postString(kind + strconv.FormatUint(uint64(request), 10))
}

func (p *pluginWindow) postString(data string) {
	if p.web == nil {
		return
	}
	view, err := p.web.GetController().GetCoreWebView2()
	if err != nil || view == nil {
		return
	}
	defer view.Release()
	_ = view.PostWebMessageAsString(data)
}

func (p *pluginWindow) position() {
	v := &p.boot.Placement
	if v.Opacity < 20 || v.Opacity > 100 {
		v.Opacity = 86
		if p.boot.Connection != nil {
			v.Opacity = 98
		}
	}
	pt := win.POINT{X: v.X, Y: v.Y}
	if !v.Set {
		win.GetCursorPos(&pt)
	}
	mon, _, _ := monitorFromPoint.Call(uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32, 2)
	var mi win.MONITORINFO
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if !win.GetMonitorInfo(win.HMONITOR(mon), &mi) {
		return
	}
	work := mi.RcWork
	dpi := uint32(96)
	if dpiForMonitor.Find() == nil {
		var dy uint32
		dpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dpi)), uintptr(unsafe.Pointer(&dy)))
	}
	scale := func(n int) int32 { return widgetPixels(n, dpi) }
	width, height := v.Size(p.boot.Width, p.boot.Height)
	w, h := min(scale(width), work.Right-work.Left), min(scale(height), work.Bottom-work.Top)
	x, y := v.X, v.Y
	if !v.Set {
		var occupied []win.RECT
		for _, other := range p.boot.Occupied {
			if other.Set {
				occupied = append(occupied, win.RECT{Left: other.X, Top: other.Y, Right: other.X + scale(other.Width), Bottom: other.Y + scale(other.Height)})
			}
		}
		for _, other := range p.boot.Occupied {
			if !other.Set {
				occupied = append(occupied, freeWidgetRect(work, occupied, scale(other.Width), scale(other.Height), scale(16)))
			}
		}
		r := freeWidgetRect(work, occupied, w, h, scale(16))
		x, y = r.Left, r.Top
	}
	x = max(work.Left, min(work.Right-w, x))
	y = max(work.Top, min(work.Bottom-h, y))
	win.SetWindowPos(p.h, 0, x, y, w, h, win.SWP_NOZORDER|win.SWP_NOACTIVATE)
}

// Place new widgets from the upper right down, starting a column to the
// left as necessary. Only cascade when the available space is exhausted.
func freeWidgetRect(work win.RECT, occupied []win.RECT, w, h, gap int32) win.RECT {
	xs := []int32{max(work.Left, work.Right-w-gap)}
	ys := []int32{min(work.Bottom-h, work.Top+gap)}
	for _, r := range occupied {
		xs = append(xs, r.Left-w-gap)
		ys = append(ys, r.Bottom+gap)
	}
	slices.Sort(xs)
	slices.Reverse(xs)
	slices.Sort(ys)
	for _, x := range xs {
		for _, y := range ys {
			if x < work.Left || y < work.Top || x+w > work.Right || y+h > work.Bottom {
				continue
			}
			if !slices.ContainsFunc(occupied, func(r win.RECT) bool {
				return x < r.Right+gap && x+w+gap > r.Left && y < r.Bottom+gap && y+h+gap > r.Top
			}) {
				return win.RECT{Left: x, Top: y, Right: x + w, Bottom: y + h}
			}
		}
	}
	d := gap * int32(1+2*len(occupied))
	x, y := max(work.Left, work.Right-w-d), min(work.Bottom-h, work.Top+d)
	return win.RECT{Left: x, Top: y, Right: x + w, Bottom: y + h}
}

func (p *pluginWindow) savePlacement() {
	var r win.RECT
	if !p.ready || !win.GetWindowRect(p.h, &r) {
		return
	}
	v := &p.boot.Placement
	v.Set, v.X, v.Y = true, r.Left, r.Top
	p.send(plugins.Event{Type: "placement", Placement: *v})
}

func (p *pluginWindow) proc(h win.HWND, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case win.WM_NCCALCSIZE, win.WM_NCPAINT:
		// Preserve the frameless transparent client while Windows handles
		// the native sizing loop, cursor tracking and cancellation.
		return 0
	case win.WM_NCACTIVATE:
		return 1
	case win.WM_GETMINMAXINFO:
		if l != 0 {
			info := *(**win.MINMAXINFO)(unsafe.Pointer(&l))
			p.trackLimits(h, info)
		}
		return 0
	case win.WM_DPICHANGED:
		if p.ready && l != 0 {
			r := *(**win.RECT)(unsafe.Pointer(&l))
			win.SetWindowPos(h, 0, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, win.SWP_NOZORDER|win.SWP_NOACTIVATE)
		}
		return 0
	case win.WM_ERASEBKGND:
		return 1
	case win.WM_ACTIVATE:
		if p.link != nil && p.ready {
			if uint16(w) == win.WA_INACTIVE {
				win.SetTimer(h, 2, 1800, 0)
			} else {
				win.KillTimer(h, 2)
				serviceMemoryTarget(p.web, false)
			}
		}
	case win.WM_SIZE:
		if p.web != nil {
			p.web.Resize()
		}
	case win.WM_MOVE:
		if p.web != nil {
			_ = p.web.NotifyParentWindowPositionChanged()
		}
	case win.WM_SETFOCUS, win.WM_ENABLE:
		// A file dialog may restore focus before re-enabling its owner.
		// Wait until the modal transition has unwound and recheck ownership.
		if p.ready && (msg == win.WM_SETFOCUS || w != 0) {
			win.PostMessage(h, pluginFocus, 0, 0)
		}
	case pluginFocus:
		if p.web != nil && p.ready && win.IsWindowEnabled(h) && win.IsWindowVisible(h) && win.GetFocus() == h {
			// Chromium.Focus treats a transient MoveFocus rejection as fatal.
			// Leave focus to the next click if the controller is still busy.
			_ = p.web.GetController().MoveFocus(edge.COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
		}
		return 0
	case pluginTheme:
		if w <= 2 {
			p.boot.Theme = [3]string{"system", "light", "dark"}[w]
			if p.ready {
				p.postString("theme:" + p.boot.Theme)
			}
		}
		return 0
	case pluginReceipt:
		p.receipt(uint32(w), l == 1)
		return 0
	case pluginServiceCall, pluginServiceReply:
		if p.link != nil {
			p.link.dispatch(p, msg)
		}
		return 0
	case win.WM_ENTERSIZEMOVE:
		p.resizing = false
	case win.WM_SIZING:
		p.resizing = true
		if p.gesture != nil && l != 0 {
			var pt win.POINT
			if win.GetCursorPos(&pt) {
				r := *(**win.RECT)(unsafe.Pointer(&l))
				*r = p.gesture.bounds(pt)
				return 1
			}
		}
	case win.WM_EXITSIZEMOVE:
		var r win.RECT
		if p.ready && win.GetWindowRect(h, &r) {
			p.captureBounds(r, win.GetDpiForWindow(h))
			p.position()
			p.savePlacement()
		}
		p.resizing = false
	case win.WM_DISPLAYCHANGE, win.WM_SETTINGCHANGE:
		if p.ready {
			p.position()
			p.savePlacement()
		}
	case pluginShow:
		if !win.IsWindowEnabled(h) {
			return 0
		}
		p.position()
		win.SetWindowPos(h, win.HWND_TOP, 0, 0, 0, 0, win.SWP_SHOWWINDOW|win.SWP_NOMOVE|win.SWP_NOSIZE)
		win.SetForegroundWindow(h)
	case pluginResize:
		if p.ready && p.gesture == nil && win.IsWindowEnabled(h) && w >= win.HTLEFT && w <= win.HTBOTTOMRIGHT && win.GetKeyState(win.VK_LBUTTON) < 0 {
			p.startResize(h, w, win.POINT{X: int32(uint16(l)), Y: int32(uint16(l >> 16))})
		}
		return 0
	case pluginResetSize:
		if p.ready && win.IsWindowEnabled(h) {
			p.boot.Placement.Width, p.boot.Placement.Height = 0, 0
			p.position()
			p.savePlacement()
		}
		return 0
	case pluginDrag:
		if p.ready && win.IsWindowEnabled(h) && win.GetKeyState(win.VK_LBUTTON) < 0 {
			win.ReleaseCapture()
			win.SendMessage(h, win.WM_SYSCOMMAND, 0xf010+win.HTCAPTION, 0)
		}
	case win.WM_TIMER:
		if p.link != nil && w == 2 {
			win.KillTimer(h, 2)
			if win.GetForegroundWindow() != h {
				serviceMemoryTarget(p.web, true)
			}
			return 0
		}
		if w == 1 {
			p.flush()
			return 0
		}
	case win.WM_CLOSE:
		var browsers []windows.Handle
		if p.link != nil {
			if p.link.browser.embedding {
				// Embed runs a nested WebView2 message pump. Defer destruction.
				p.link.closing = true
				p.link.cancel()
				return 0
			}
			browsers = []windows.Handle{serviceBrowserHandle(p.web), serviceBrowserHandle(p.link.browser.web)}
			p.link.close()
		}
		p.flush()
		if p.web != nil {
			p.web.ShuttingDown()
			if p.link != nil {
				(*webCOM)(unsafe.Pointer(p.web.GetController())).call(controllerClose)
			}
		}
		win.DestroyWindow(h)
		waitServiceBrowsers(browsers...)
		return 0
	case win.WM_DESTROY:
		p.h = 0
		win.PostQuitMessage(0)
		return 0
	}
	return win.DefWindowProc(h, msg, w, l)
}
