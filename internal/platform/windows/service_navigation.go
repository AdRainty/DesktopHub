package platform

import (
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// Stable WebView2.h ABI. The edge wrapper does not expose these methods;
// importing the separate generated pkg/webview2 package installs invalid
// non-word callbacks at package init on Windows. Keep this adapter minimal.
const (
	viewAddNavigationStarting = 7
	viewGetBrowserPID         = 37
	// ICoreWebView2_19, including the inherited ICoreWebView2 through
	// ICoreWebView2_18 slots. QueryInterface is mandatory on older runtimes.
	viewGetMemoryTarget       = 119
	viewPutMemoryTarget       = 120
	viewAddNewWindowRequested = 44
	controllerClose           = 24
	navigationGetURI          = 3
	navigationPutCancel       = 8
	newWindowPutHandled       = 6
)

var webView19, _ = windows.GUIDFromString("{6921f954-79b0-437f-a997-c85811897c68}")

// An idle desktop widget must still run its date rollover and receive IPC.
// Use WebView2's best-effort inactive target, not process working-set tricks.
func serviceMemoryTarget(c *edge.Chromium, low bool) bool {
	if c == nil || c.GetController() == nil {
		return false
	}
	view, err := c.GetController().GetCoreWebView2()
	if err != nil {
		return false
	}
	defer view.Release()
	var extended *webCOM
	if (*webCOM)(unsafe.Pointer(view)).call(0, uintptr(unsafe.Pointer(&webView19)), uintptr(unsafe.Pointer(&extended))) != nil || extended == nil {
		return false
	}
	defer extended.call(2)
	var desired uint32
	if low {
		desired = 1
	}
	var current uint32
	if extended.call(viewGetMemoryTarget, uintptr(unsafe.Pointer(&current))) != nil {
		return false
	}
	return current == desired || extended.call(viewPutMemoryTarget, uintptr(desired)) == nil
}

// Wait on the private WebView2 browser's lifetime signal, without opening
// it for termination or interfering with any other browser profile.
func serviceBrowserHandle(c *edge.Chromium) windows.Handle {
	if c == nil || c.GetController() == nil {
		return 0
	}
	view, err := c.GetController().GetCoreWebView2()
	if err != nil {
		return 0
	}
	defer view.Release()
	var pid uint32
	if (*webCOM)(unsafe.Pointer(view)).call(viewGetBrowserPID, uintptr(unsafe.Pointer(&pid))) != nil || pid == 0 {
		return 0
	}
	h, _ := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	return h
}

func waitServiceBrowsers(handles ...windows.Handle) {
	live := make([]windows.Handle, 0, len(handles))
	for _, h := range handles {
		if h != 0 {
			live = append(live, h)
			defer windows.CloseHandle(h)
		}
	}
	if len(live) > 0 {
		_, _ = windows.WaitForMultipleObjects(live, true, 1700)
	}
}

type webCOM struct{ vtbl *[121]uintptr }

//go:uintptrescapes
func (o *webCOM) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return syscall.Errno(hr)
	}
	return nil
}

// The controller owns these two handlers for its entire lifetime. Go retains
// them until Close, which unregisters all handlers on the STA.
type webEvent struct {
	vtbl    *[4]uintptr
	browser *serviceBrowser
}

var webIdentity = syscall.NewCallback(func(this *webEvent, iid *windows.GUID, out *unsafe.Pointer) uintptr {
	if out == nil || iid == nil {
		return 0x80004003
	}
	*out = nil
	if *iid != (windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}) {
		return 0x80004002
	}
	*out = unsafe.Pointer(this)
	return 0
})
var webRef = syscall.NewCallback(func(_ *webEvent) uintptr { return 1 })
var navVTable = [4]uintptr{webIdentity, webRef, webRef, syscall.NewCallback(func(ev *webEvent, _ uintptr, args *webCOM) uintptr {
	var raw *uint16
	err := args.call(navigationGetURI, uintptr(unsafe.Pointer(&raw)))
	uri := windows.UTF16PtrToString(raw)
	if raw != nil {
		windows.CoTaskMemFree(unsafe.Pointer(raw))
	}
	if ev.browser.navigationStarting(uri, err) != 0 {
		_ = args.call(navigationPutCancel, 1)
	}
	return 0
})}
var popupVTable = [4]uintptr{webIdentity, webRef, webRef, syscall.NewCallback(func(_ *webEvent, _ uintptr, args *webCOM) uintptr {
	_ = args.call(newWindowPutHandled, 1)
	return 0
})}

func (b *serviceBrowser) guardNavigation(view *edge.ICoreWebView2) bool {
	c := (*webCOM)(unsafe.Pointer(view))
	var token int64
	b.navigation = &webEvent{&navVTable, b}
	b.popup = &webEvent{&popupVTable, b}
	return c.call(viewAddNavigationStarting, uintptr(unsafe.Pointer(b.navigation)), uintptr(unsafe.Pointer(&token))) == nil &&
		c.call(viewAddNewWindowRequested, uintptr(unsafe.Pointer(b.popup)), uintptr(unsafe.Pointer(&token))) == nil
}
