package platform

import (
	"crypto/rand"
	"desktophub/internal/connection"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
	"github.com/wailsapp/go-webview2/pkg/edge"
)

// The sign-in window and approved same-origin operations share only this
// WebView2 profile. The login page has neither host objects nor web messaging.
// No code reads a cookie or attaches a raw Cookie header to a request.
type serviceBrowser struct {
	root                      string
	h, button                 win.HWND
	class                     *uint16
	callback                  uintptr
	font                      win.HFONT
	web                       *edge.Chromium
	profile, site             string
	job                       *serviceCall
	marker                    string
	served, embedding, failed bool
	navigation, popup         *webEvent
}

const serviceRoute = "/.desktop-hub-service-"
const loginButtonID = 101

//go:embed service_fetch.js
var serviceFetch string

var profileName = regexp.MustCompile(`^[A-Za-z0-9]{20,64}$`)

func (b *serviceBrowser) start(job serviceCall) {
	r := job.req
	if b.job != nil || !profileName.MatchString(r.Profile) {
		job.answer <- connection.WebResponse{Kind: "network"}
		return
	}
	if b.web != nil && (b.profile != r.Profile || b.site != r.Site || b.failed) {
		b.destroy()
	}
	if b.web == nil {
		b.removeRetiredProfiles(r.Profile)
		if err := b.open(r); err != nil {
			b.destroy()
			job.answer <- connection.WebResponse{Kind: "network"}
			return
		}
	}
	b.job = &job
	win.KillTimer(b.h, 2)
	serviceMemoryTarget(b.web, false)
	settings, err := b.web.GetSettings()
	if err != nil {
		b.fail()
		return
	}
	defer settings.Release()
	if err = settings.PutIsWebMessageEnabled(r.Action == "request"); err != nil {
		b.fail()
		return
	}
	switch r.Action {
	case "login":
		b.caption(r.Site)
		if b.web.Show() != nil {
			b.fail()
			return
		}
		win.ShowWindow(b.h, win.SW_RESTORE)
		win.SetForegroundWindow(b.h)
		b.web.Resize()
		start := r.LoginPath
		if start == "" {
			start = "/"
		}
		b.web.Navigate(r.Site + start)
	case "clear":
		manager, err := b.web.GetCookieManager()
		if err != nil {
			b.fail()
			return
		}
		defer manager.Release()
		if manager.DeleteAllCookies() != nil {
			b.fail()
			return
		}
		b.finish(connection.WebResponse{Kind: "cleared"})
		b.destroy()
		b.removeRetiredProfiles("")
	case "request":
		if !strings.HasPrefix(r.Path, "/") || strings.HasPrefix(r.Path, "//") || !json.Valid(r.Body) {
			b.fail()
			return
		}
		b.served = false
		b.marker = r.Site + serviceRoute + rand.Text()
		if win.SetTimer(b.h, 1, 22000, 0) == 0 {
			b.fail()
			return
		}
		b.web.Navigate(b.marker)
	default:
		b.fail()
	}
}

func (b *serviceBrowser) fail() { b.finish(connection.WebResponse{Kind: "network"}) }

// A profile is never reused after its account scope changes or the user
// explicitly clears the session. Only GC former random subdirectories of
// this plugin. A lock held by an exiting browser is retried on the next open.
func (b *serviceBrowser) removeRetiredProfiles(active string) {
	root, err := os.OpenRoot(b.root)
	if err != nil {
		return
	}
	defer root.Close()
	dir, err := root.Open("Sessions")
	if err != nil {
		return
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && profileName.MatchString(entry.Name()) && entry.Name() != active {
			_ = root.RemoveAll(filepath.Join("Sessions", entry.Name()))
		}
	}
}

func (b *serviceBrowser) finish(result connection.WebResponse) {
	if b.job == nil {
		return
	}
	win.KillTimer(b.h, 1)
	if b.job.req.Action == "login" {
		win.ShowWindow(b.h, win.SW_HIDE)
		_ = b.web.Hide()
		if result.Kind == "cancel" && !b.failed {
			// A cancelled login page must not keep running in the background.
			b.web.Navigate("about:blank")
		}
	}
	b.job.answer <- result
	b.job = nil
	b.marker = ""
	b.served = false
	win.SetTimer(b.h, 2, 1800, 0)
}

func (b *serviceBrowser) open(r connection.WebRequest) error {
	bad := errors.New("无法创建插件网页登录窗口")
	b.failed = false
	b.profile, b.site = r.Profile, r.Site
	inst := win.GetModuleHandle(nil)
	class := str("DesktopHubServiceLogin")
	if b.callback == 0 {
		b.callback = syscall.NewCallback(b.proc)
	}
	wc := win.WNDCLASSEX{HInstance: inst, LpszClassName: class, HCursor: systemCursor(win.IDC_ARROW), LpfnWndProc: b.callback, HbrBackground: win.HBRUSH(win.COLOR_WINDOW + 1)}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if win.RegisterClassEx(&wc) == 0 {
		return bad
	}
	b.class = class
	w, h := win.GetSystemMetrics(win.SM_CXSCREEN), win.GetSystemMetrics(win.SM_CYSCREEN)
	width, height := min(w*9/10, 1100), min(h*8/10, 800)
	b.h = win.CreateWindowEx(0, class, str("插件 · 网页登录"), win.WS_OVERLAPPEDWINDOW|win.WS_CLIPCHILDREN, (w-width)/2, (h-height)/2, width, height, 0, 0, inst, nil)
	if b.h == 0 {
		return bad
	}
	dpi := win.GetDpiForWindow(b.h)
	b.button = win.CreateWindowEx(0, str("BUTTON"), str("已完成登录，返回验证"), win.WS_CHILD|win.WS_VISIBLE|win.WS_TABSTOP|win.BS_DEFPUSHBUTTON, widgetPixels(8, dpi), widgetPixels(5, dpi), widgetPixels(196, dpi), widgetPixels(29, dpi), b.h, loginButtonID, inst, nil)
	if b.button == 0 {
		return bad
	}
	b.font = screenFont(int(widgetPixels(14, dpi)), 500)
	win.SendMessage(b.button, win.WM_SETFONT, uintptr(b.font), 1)
	c := edge.NewChromium()
	c.DataPath = filepath.Join(b.root, "Sessions", r.Profile)
	c.SetErrorCallback(func(error) { os.Exit(1) })
	c.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	c.ProcessFailedCallback = func(_ *edge.ICoreWebView2, _ *edge.ICoreWebView2ProcessFailedEventArgs) {
		if b.web == c {
			b.failed = true
			b.fail()
		}
	}
	c.MessageCallback = b.receive
	c.WebResourceRequestedCallback = b.serve
	b.embedding = true
	ok := c.Embed(uintptr(b.h))
	b.embedding = false
	if !ok || c.GetController() == nil {
		return bad
	}
	b.web = c
	if c.Hide() != nil {
		return bad
	}
	c.SetPadding(edge.Rect{Top: widgetPixels(39, dpi)})
	c.AddWebResourceRequestedFilter("*"+serviceRoute+"*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_DOCUMENT)
	s, err := c.GetSettings()
	if err != nil {
		return bad
	}
	defer s.Release()
	if errors.Join(s.PutAreHostObjectsAllowed(false), s.PutAreDevToolsEnabled(false), s.PutIsWebMessageEnabled(false), s.PutAreDefaultContextMenusEnabled(false), s.PutIsStatusBarEnabled(false)) != nil {
		return bad
	}
	_ = c.AllowExternalDrag(false)
	_ = c.PutIsGeneralAutofillEnabled(false)
	_ = c.PutIsPasswordAutosaveEnabled(false)
	// Use only the WebView2 interfaces missing from the edge wrapper.
	view, err := c.GetController().GetCoreWebView2()
	if err != nil {
		return bad
	}
	defer view.Release()
	if !b.guardNavigation(view) {
		return bad
	}
	return nil
}

func (b *serviceBrowser) destroy() {
	if b.job != nil {
		b.finish(connection.WebResponse{Kind: "cancel"})
	}
	if b.web != nil {
		b.web.ShuttingDown()
		ctl := b.web.GetController()
		(*webCOM)(unsafe.Pointer(ctl)).call(controllerClose)
		ctl.Release()
		b.web = nil
	}
	if b.h != 0 {
		win.DestroyWindow(b.h)
		b.h = 0
		b.button = 0
	}
	if b.font != 0 {
		win.DeleteObject(win.HGDIOBJ(b.font))
		b.font = 0
	}
	if b.class != nil {
		unregister(b.class, win.GetModuleHandle(nil))
		b.class = nil
	}
	b.navigation, b.popup = nil, nil
}

func (b *serviceBrowser) caption(origin string) {
	win.SendMessage(b.h, win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(str(origin+"   ·   插件网页登录"))))
}

func (b *serviceBrowser) navigationStarting(target string, err error) uintptr {
	if err == nil && target == "about:blank" && b.job == nil {
		return 0
	}
	if err == nil && target != "" && target == b.marker && !b.served {
		return 0
	}
	if err == nil && b.job != nil && b.job.req.Action == "login" {
		u, err := url.Parse(target)
		// Permit normal HTTPS SSO redirects. The native title always shows
		// the actual authority, never an account, query string or token.
		if err == nil && u.User == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme+"://"+u.Host == b.site) {
			b.caption(u.Scheme + "://" + u.Host)
			return 0
		}
	}
	return 1
}

func (b *serviceBrowser) proc(h win.HWND, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case win.WM_CLOSE, win.WM_COMMAND:
		if b.job != nil && b.job.req.Action == "login" {
			if msg == win.WM_CLOSE {
				b.finish(connection.WebResponse{Kind: "cancel"})
			} else if uint16(w) == loginButtonID && win.HWND(l) == b.button {
				b.finish(connection.WebResponse{Kind: "closed"})
			}
		}
		return 0
	case win.WM_TIMER:
		if w == 2 {
			win.KillTimer(h, 2)
			if b.job == nil && !b.failed {
				serviceMemoryTarget(b.web, true)
			}
			return 0
		}
		if w == 1 && b.marker != "" {
			b.fail()
			return 0
		}
	case win.WM_SIZE:
		if b.web != nil {
			b.web.Resize()
		}
	case win.WM_MOVE:
		if b.web != nil {
			_ = b.web.NotifyParentWindowPositionChanged()
		}
	}
	return win.DefWindowProc(h, msg, w, l)
}

// Deliver a single non-cacheable page at an unpredictable same-origin URL.
// No arbitrary URL, method or script is accepted from the plugin frame.
// A refresh or back navigation cannot issue a second registration.
func (b *serviceBrowser) serve(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
	uri, err := req.GetUri()
	if err != nil || b.job == nil || uri != b.marker || uri == "" || b.served {
		return
	}
	b.served = true
	path := b.job.req.Path
	payload, _ := json.Marshal([]string{path, string(b.job.req.Body)})
	nonce := rand.Text()
	html := `<!doctype html><meta charset="utf-8"><script nonce="` + nonce + `">` + strings.Replace(serviceFetch, "__DATA__", string(payload), 1) + `</script>`
	headers := "Content-Type: text/html; charset=utf-8\r\nCache-Control: no-store\r\nReferrer-Policy: no-referrer\r\nContent-Security-Policy: default-src 'none'; script-src 'nonce-" + nonce + "'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"
	// In edge v1.0.22 CreateWebResourceResponse shadows its stream
	// variable. Attach the body explicitly or the browser gets a blank page.
	response, err := b.web.Environment().CreateWebResourceResponse(nil, 200, "OK", headers)
	if err != nil {
		b.fail()
		return
	}
	defer response.Release()
	if response.PutByteContent([]byte(html)) != nil || args.PutResponse(response) != nil {
		b.fail()
	}
}

func (b *serviceBrowser) receive(raw string, sender *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
	if b.job == nil || b.marker == "" || !b.served {
		return
	}
	src, err := args.GetSource()
	if err != nil || src != b.marker {
		return
	}
	active, err := sender.GetSource()
	if err != nil || active != src {
		return
	}
	var result connection.WebResponse
	if len(raw) > 7<<20 || json.Unmarshal([]byte(raw), &result) != nil {
		b.fail()
		return
	}
	b.finish(result)
}
