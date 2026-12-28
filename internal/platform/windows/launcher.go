package platform

import (
	"context"
	"desktophub/internal/search"
	"errors"
	"fmt"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"syscall"
	"time"
	"unsafe"
)

type Launcher struct {
	Shell                       *Shell
	Search                      search.SearchProvider
	Execute                     func(search.Item, string)
	Theme                       string
	Ctx                         context.Context
	Hotkey                      Hotkey
	hwnd, edit                  win.HWND
	old                         uintptr
	dpi, width, cols, rows      int
	bounds                      win.RECT
	items                       []search.Item
	query                       string
	current, offset             int
	expanded, ime, loading      bool
	menuOpen                    bool
	queued                      string
	cancel                      context.CancelFunc
	batch                       int
	fonts                       [5]win.HFONT
	Icons                       *IconCache
	IconDir                     string
	WebsiteIcons                bool
	IconsChanged                func()
	brush                       win.HBRUSH
	bg, ink, muted, sel, accent win.COLORREF
}

func (l *Launcher) Init() error {
	inst := win.GetModuleHandle(nil)
	wc := win.WNDCLASSEX{LpszClassName: str(l.Shell.Name + "Quick"), HInstance: inst, Style: 0x20000, HCursor: systemCursor(win.IDC_ARROW), LpfnWndProc: syscall.NewCallback(l.proc)}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if win.RegisterClassEx(&wc) == 0 {
		return errors.New("无法注册快速访问窗口")
	}
	l.hwnd = win.CreateWindowEx(win.WS_EX_TOOLWINDOW|win.WS_EX_TOPMOST, wc.LpszClassName, str("Desktop Hub · 快速访问"), win.WS_POPUP|win.WS_CLIPCHILDREN, 0, 0, 800, 180, 0, 0, inst, nil)
	if l.hwnd == 0 {
		return errors.New("快速访问窗口创建失败")
	}
	l.edit = win.CreateWindowEx(0, str("EDIT"), nil, win.WS_CHILD|win.WS_VISIBLE|win.ES_AUTOHSCROLL, 16, 14, 705, 38, l.hwnd, 100, inst, nil)
	if l.edit == 0 {
		return errors.New("无法创建搜索框")
	}
	win.SendMessage(l.edit, win.EM_SETLIMITTEXT, 512, 0)
	l.old = win.SetWindowLongPtr(l.edit, win.GWLP_WNDPROC, syscall.NewCallback(l.input))
	if l.old == 0 {
		return errors.New("搜索框初始化失败")
	}
	l.setStyle(96)
	window := l.hwnd
	l.Icons = newIcons(l.Ctx, l.IconDir, l.WebsiteIcons, func() {
		win.InvalidateRect(window, nil, false)
		if l.IconsChanged != nil {
			l.IconsChanged()
		}
	})
	return nil
}
func (l *Launcher) Close() {
	if l.cancel != nil {
		l.cancel()
	}
	l.Hotkey.Close()
	if l.Icons != nil {
		l.Icons.close()
	}
	if l.hwnd != 0 {
		win.DestroyWindow(l.hwnd)
		unregister(str(l.Shell.Name+"Quick"), win.GetModuleHandle(nil))
		l.hwnd = 0
	}
	l.cleanup()
}
func (l *Launcher) cleanup() {
	for _, f := range l.fonts {
		if f != 0 {
			win.DeleteObject(win.HGDIOBJ(f))
		}
	}
	if l.brush != 0 {
		win.DeleteObject(win.HGDIOBJ(l.brush))
	}
}
func (l *Launcher) px(n int) int32   { return int32(n * l.dpi / 96) }
func (l *Launcher) unit(n int32) int { return int(n) * 96 / max(1, l.dpi) }
func (l *Launcher) setStyle(dpi int) {
	l.dpi = max(96, dpi)
	dark := l.Theme == "dark"
	if l.Theme == "system" {
		k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
		if e == nil {
			v, _, err := k.GetIntegerValue("AppsUseLightTheme")
			dark = err == nil && v == 0
			k.Close()
		}
	}
	l.bg, l.ink, l.muted, l.sel, l.accent = 0xfafafa, 0x302821, 0x796c61, 0xeee7e2, 0xce5b34
	if dark {
		l.bg, l.ink, l.muted, l.sel, l.accent = 0x282422, 0xfff9f5, 0xc8bfb8, 0x453b35, 0xfab789
	}
	l.cleanup()
	l.brush = brush(l.bg)
	for i, size := range []int{13, 14, 22, 16, 19} {
		font := win.LOGFONT{LfHeight: -l.px(size), LfWeight: 400, LfQuality: 5}
		if i == 1 || i == 3 {
			font.LfWeight = 600
		}
		face := "Microsoft YaHei UI"
		if i == 4 {
			face = "Segoe MDL2 Assets"
		}
		copy(font.LfFaceName[:], syscall.StringToUTF16(face))
		l.fonts[i] = win.CreateFontIndirect(&font)
	}
	win.SendMessage(l.edit, win.WM_SETFONT, uintptr(l.fonts[2]), 1)

}
func (l *Launcher) Toggle() {
	if win.IsWindowVisible(l.hwnd) {
		l.hide()
		return
	}
	l.Show("")
}
func (l *Launcher) Dismiss() {
	if l.hwnd != 0 && win.IsWindowVisible(l.hwnd) {
		l.hide()
	}
}
func (l *Launcher) Show(q string) {
	if l.hwnd == 0 {
		return
	}
	var pt win.POINT
	win.GetCursorPos(&pt)
	mon, _, _ := user.NewProc("MonitorFromPoint").Call(uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32, 2)
	mi := win.MONITORINFO{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if !win.GetMonitorInfo(win.HMONITOR(mon), &mi) {
		return
	}
	l.bounds = mi.RcWork
	win.SetWindowPos(l.hwnd, 0, l.bounds.Left+1, l.bounds.Top+1, 0, 0, win.SWP_NOSIZE|win.SWP_NOZORDER|win.SWP_NOACTIVATE)
	l.setStyle(int(win.GetDpiForWindow(l.hwnd)))
	l.width = min(800, l.unit(l.bounds.Right-l.bounds.Left)-24)
	l.cols = max(1, (l.width-20)/85)
	win.MoveWindow(l.edit, l.px(16), l.px(12), l.px(l.width-82), l.px(36), true)
	l.ime = false
	win.SendMessage(l.edit, win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(str(q))))
	win.SendMessage(l.edit, win.EM_SETSEL, uintptr(len(syscall.StringToUTF16(q))-1), 0xffff)
	l.update(q)
	win.ShowWindow(l.hwnd, win.SW_SHOW)
	win.SetForegroundWindow(l.hwnd)
	win.SetFocus(l.edit)
	win.InvalidateRect(l.edit, nil, true)
	win.UpdateWindow(l.edit)
}
func (l *Launcher) hide() {
	if l.cancel != nil {
		l.cancel()
	}
	l.batch++
	win.ShowWindow(l.hwnd, win.SW_HIDE)
}
func (l *Launcher) layout() {
	maxHeight := l.unit(l.bounds.Bottom-l.bounds.Top) * 2 / 3
	h := 0
	if l.query == "" {
		l.rows = 1
		if l.expanded {
			l.rows = min((len(l.items)+l.cols-1)/l.cols, max(1, (maxHeight-90)/88))
		}
		h = 90 + 88*l.rows
	} else {
		l.rows = max(1, min(len(l.items), min(8, (maxHeight-94)/54)))
		h = 94 + 54*l.rows
	}
	x := l.bounds.Left + (l.bounds.Right-l.bounds.Left-l.px(l.width))/2
	y := l.bounds.Top + min((l.bounds.Bottom-l.bounds.Top)/4, l.bounds.Bottom-l.bounds.Top-l.px(h)-6)
	win.SetWindowPos(l.hwnd, win.HWND_TOPMOST, x, y, l.px(l.width), l.px(h), win.SWP_NOACTIVATE)
	l.repaint()
}
func (l *Launcher) repaint() { win.InvalidateRect(l.hwnd, nil, false) }

// Refresh an open search after a provider comes online. Do not reset a user's
// selection, interrupt composition or change the target of a queued Enter.
func (l *Launcher) RefreshCatalog() {
	if l.hwnd != 0 && win.IsWindowVisible(l.hwnd) && !l.ime && !l.menuOpen && l.queued == "" && !l.expanded && l.current == 0 {
		l.update(l.query)
	}
}

func (l *Launcher) update(q string) {
	if l.cancel != nil {
		l.cancel()
	}
	l.query = q
	l.queued = ""
	l.current = 0
	l.offset = 0
	l.expanded = false
	l.batch++
	l.items = nil
	l.loading = q != ""
	if q == "" {
		l.items = l.Search.Search(l.Ctx, "", 99)
		l.layout()
		return
	}
	l.layout()
	ctx, cancel := context.WithCancel(l.Ctx)
	l.cancel = cancel
	gen := l.batch
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(45 * time.Millisecond):
		}
		found := l.Search.Search(ctx, q, 60)
		if ctx.Err() != nil {
			return
		}
		l.Shell.Do(func() {
			if gen != l.batch || l.hwnd == 0 {
				return
			}
			l.items = found
			l.loading = false
			l.layout()
			if l.queued != "" {
				mode := l.queued
				l.queued = ""
				l.run(mode)
			}
		})
	}()
}
func (l *Launcher) choose(i int) {
	if len(l.items) == 0 {
		return
	}
	l.current = min(max(i, 0), len(l.items)-1)
	step := 1
	if l.query == "" {
		step = l.cols
		if l.current >= step && !l.expanded {
			l.expanded = true
			l.layout()
		}
	}
	row := l.current / step
	l.offset = max(0, min(l.offset, row))
	if row >= l.offset+l.rows {
		l.offset = row - l.rows + 1
	}
	l.repaint()
}
func (l *Launcher) run(mode string) {
	if l.loading {
		l.queued = mode
		return
	}
	if l.current >= len(l.items) {
		return
	}
	l.runItem(l.items[l.current], mode)
}
func (l *Launcher) runItem(v search.Item, mode string) {
	if mode == "open" && v.Kind == "命令" && (v.Target == "file" || v.Target == "bookmark") {
		l.Show(v.Target + " ")
		return
	}
	if mode != "open" && !v.IsFile() && v.Kind != "应用" && !(mode == "copy" && v.Kind == "网址") {
		return
	}
	l.hide()
	go l.Execute(v, mode)
}
func (l *Launcher) input(h win.HWND, m uint32, w, p uintptr) uintptr {
	switch m {
	case win.WM_PAINT:
		r := win.CallWindowProc(l.old, h, m, w, p)
		if !l.ime && win.SendMessage(h, win.WM_GETTEXTLENGTH, 0, 0) == 0 && l.width > 100 {
			dc := win.GetDC(h)
			win.SetBkMode(dc, win.TRANSPARENT)
			canvas{l, dc}.text("搜索应用、文件、网址或命令", 3, 0, l.width-90, 31, 2, l.muted, 0)
			win.ReleaseDC(h, dc)
		}
		return r
	case 0x10d:
		l.ime = true
		win.InvalidateRect(h, nil, true)
	case 0x10e:
		l.ime = false
		win.InvalidateRect(h, nil, true)
	case win.WM_CONTEXTMENU:
		// Windows sends (-1,-1) for Shift+F10 and the keyboard menu key.
		// A right-click in the edit control still gets its own text menu.
		if uint32(p) == 0xffffffff && !l.ime && !l.loading && len(l.items) > 0 {
			l.itemMenu(l.current, l.selectionPoint())
			return 0
		}
	case win.WM_CHAR:
		if !l.ime && (w == 13 || w == 27 || w == 9) {
			return 0
		}
	case win.WM_KEYDOWN:
		if !l.ime {
			step := 1
			if l.query == "" {
				step = l.cols
			}
			switch w {
			case win.VK_ESCAPE:
				l.hide()
				return 0
			case win.VK_RETURN:
				mode := "open"
				if win.GetKeyState(win.VK_CONTROL) < 0 {
					mode = "folder"
				} else if win.GetKeyState(win.VK_SHIFT) < 0 {
					mode = "copy"
				}
				l.run(mode)
				return 0
			case win.VK_DOWN:
				l.choose(l.current + step)
				return 0
			case win.VK_UP:
				l.choose(l.current - step)
				return 0
			case win.VK_RIGHT, win.VK_TAB:
				if l.query == "" {
					l.choose(l.current + 1)
					return 0
				}
			case win.VK_LEFT:
				if l.query == "" {
					l.choose(l.current - 1)
					return 0
				}
			}
		}
	}
	return win.CallWindowProc(l.old, h, m, w, p)
}
func (l *Launcher) proc(h win.HWND, m uint32, w, p uintptr) uintptr {
	switch m {
	case win.WM_CLOSE:
		l.hide()
		return 0
	case win.WM_ACTIVATE:
		if w&0xffff == 0 && !l.menuOpen && win.IsWindowVisible(h) {
			l.hide()
		}
		return 0
	case win.WM_ERASEBKGND:
		return 1
	case win.WM_CTLCOLOREDIT:
		win.SetTextColor(win.HDC(w), l.ink)
		win.SetBkColor(win.HDC(w), l.bg)
		return uintptr(l.brush)
	case win.WM_PAINT:
		l.paint(h)
		return 0
	case win.WM_COMMAND:
		if w>>16 == win.EN_CHANGE && p == uintptr(l.edit) {
			var b [514]uint16
			win.SendMessage(l.edit, win.WM_GETTEXT, 514, uintptr(unsafe.Pointer(&b[0])))
			l.update(windows.UTF16ToString(b[:]))
			win.InvalidateRect(l.edit, nil, true)
		}
		return 0
	case win.WM_MOUSEWHEEL:
		d := 1
		if int16(w>>16) > 0 {
			d = -1
		}
		if l.query == "" {
			d *= l.cols
		}
		l.choose(l.current + d)
		return 0
	case win.WM_RBUTTONUP:
		pt := win.POINT{X: int32(int16(p)), Y: int32(int16(p >> 16))}
		idx := l.itemAt(l.unit(pt.X), l.unit(pt.Y))
		if idx >= 0 && win.ClientToScreen(h, &pt) {
			l.itemMenu(idx, pt)
		}
		return 0
	case win.WM_LBUTTONUP, win.WM_MOUSEMOVE:
		if l.menuOpen {
			return 0
		}
		x, y := l.unit(int32(int16(p))), l.unit(int32(int16(p>>16)))
		click := m == win.WM_LBUTTONUP
		if y < 56 && x > l.width-58 && click {
			l.hide()
			go l.Shell.Action("settings")
			return 0
		}
		if l.query == "" && y >= 56 && y < 82 && x > l.width-112 && click && len(l.items) > l.cols {
			l.expanded = !l.expanded
			l.offset = 0
			l.current = 0
			l.layout()
			return 0
		}
		if idx := l.itemAt(x, y); idx >= 0 {
			l.choose(idx)
			if click {
				l.run("open")
			}
		}
		return 0
	}
	return win.DefWindowProc(h, m, w, p)
}
func detail(v search.Item) string {
	if v.Kind == "文件夹" && v.Modified > 0 {
		return fmt.Sprintf("文件夹  ·  %s  ·  %s", time.Unix(v.Modified, 0).Format("2006-01-02 15:04"), v.Target)
	}
	if v.IsFile() && v.Modified > 0 {
		return fmt.Sprintf("%.1f KiB  ·  %s  ·  %s", float64(v.Size)/1024, time.Unix(v.Modified, 0).Format("2006-01-02 15:04"), v.Target)
	}
	if v.Kind == "命令" {
		return v.Alias
	}
	return v.Target
}
