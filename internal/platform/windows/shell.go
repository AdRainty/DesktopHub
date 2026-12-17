package platform

import (
	"errors"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"log/slog"
	"runtime"
	"syscall"
	"unsafe"
)

var user = windows.NewLazySystemDLL("user32.dll")
var appendMenu = user.NewProc("AppendMenuW")
var loadCursorW = user.NewProc("LoadCursorW")
var loadIconW = user.NewProc("LoadIconW")

// MAKEINTRESOURCE encodes numbers in pointer arguments. Pass those IDs to
// User32 as integers; converting them to Go pointers trips checkptr.
func systemCursor(id uintptr) win.HCURSOR {
	h, _, _ := loadCursorW.Call(0, id)
	return win.HCURSOR(h)
}
func resourceIcon(instance win.HINSTANCE, id uintptr) win.HICON {
	h, _, _ := loadIconW.Call(uintptr(instance), id)
	return win.HICON(h)
}

func str(s string) *uint16 { v, _ := windows.UTF16PtrFromString(s); return v }
func Alert(msg string) {
	win.MessageBox(0, str(msg), str("Desktop Hub"), win.MB_ICONWARNING|win.MB_TOPMOST)
}
func Confirm(msg string) bool {
	return win.MessageBox(0, str(msg), str("Desktop Hub"), win.MB_YESNO|win.MB_DEFBUTTON2|win.MB_ICONWARNING|win.MB_TOPMOST) == win.IDYES
}

const (
	trayMsg     = win.WM_APP + 1
	activateMsg = win.WM_APP + 2
	workMsg     = win.WM_APP + 3
)

func Instance(name string) (func(), error) {
	h, e := windows.CreateMutex(nil, false, str("Local\\"+name))
	if errors.Is(e, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(h)
		w := win.FindWindow(str(name), nil)
		if w != 0 {
			win.PostMessage(w, activateMsg, 0, 0)
		}
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	return func() { windows.CloseHandle(h) }, nil
}

type Action struct{ Title, ID string }
type Shell struct {
	Name      string
	Menu      func() []Action
	Action    func(string)
	Message   func(win.HWND, uint32, uintptr, uintptr) bool
	Handle    win.HWND
	jobs      chan func()
	done      chan struct{}
	recording bool
}

func (s *Shell) Start() error {
	ready := make(chan error, 1)
	s.jobs = make(chan func(), 64)
	s.done = make(chan struct{})
	go s.loop(ready)
	return <-ready
}
func (s *Shell) Close() { win.PostMessage(s.Handle, win.WM_CLOSE, 0, 0); <-s.done }
func (s *Shell) Do(fn func()) {
	select {
	case <-s.done:
		return
	case s.jobs <- fn:
		win.PostMessage(s.Handle, workMsg, 0, 0)
	}
}
func (s *Shell) popup() {
	var p win.POINT
	win.GetCursorPos(&p)
	win.SetForegroundWindow(s.Handle)
	if id := popupAction(s.Handle, p, s.Menu()); id != "" {
		go s.Action(id)
	}
}

func popupAction(owner win.HWND, p win.POINT, items []Action) string {
	if len(items) == 0 {
		return ""
	}
	m := win.CreatePopupMenu()
	if m == 0 {
		return ""
	}
	defer win.DestroyMenu(m)
	for i, a := range items {
		var flags uintptr
		if a.ID == "" {
			flags = 1
		}
		if a.Title == "" {
			flags = 0x800
		}
		if ok, _, _ := appendMenu.Call(uintptr(m), flags, uintptr(i+1), uintptr(unsafe.Pointer(str(a.Title)))); ok == 0 {
			return ""
		}
	}
	id := win.TrackPopupMenu(m, win.TPM_RETURNCMD|win.TPM_RIGHTBUTTON|win.TPM_NONOTIFY, p.X, p.Y, 0, owner, nil)
	win.PostMessage(owner, win.WM_NULL, 0, 0)
	if id > 0 && int(id) <= len(items) {
		return items[id-1].ID
	}
	return ""
}
func (s *Shell) loop(ready chan error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)
	taskbar := win.RegisterWindowMessage(str("TaskbarCreated"))
	instance := win.GetModuleHandle(nil)
	icon := resourceIcon(instance, 1)
	if icon == 0 {
		icon = resourceIcon(0, 32512)
	}
	n := win.NOTIFYICONDATA{UID: 1, UFlags: win.NIF_MESSAGE | win.NIF_ICON | win.NIF_TIP, UCallbackMessage: trayMsg, HIcon: icon}
	n.CbSize = uint32(unsafe.Sizeof(n))
	copy(n.SzTip[:], syscall.StringToUTF16("Desktop Hub"))
	proc := func(h win.HWND, msg uint32, w, l uintptr) uintptr {
		switch msg {
		case taskbar:
			if taskbar != 0 && !win.Shell_NotifyIcon(win.NIM_ADD, &n) {
				slog.Warn("托盘恢复失败")
			}
			if s.recording {
				s.Recording(true)
			}
		case activateMsg:
			go s.Action("home")
		case trayMsg:
			if l == win.WM_RBUTTONUP {
				s.popup()
			} else if l == win.WM_LBUTTONUP {
				go s.Action("home")
			}
		case workMsg:
			select {
			case f := <-s.jobs:
				f()
			default:
			}
		case win.WM_DESTROY:
			win.Shell_NotifyIcon(win.NIM_DELETE, &n)
			win.PostQuitMessage(0)
		default:
			if s.Message != nil && s.Message(h, msg, w, l) {
				if msg == win.WM_COPYDATA {
					return 1
				}
				return 0
			}
			return win.DefWindowProc(h, msg, w, l)
		}
		return 0
	}
	wc := win.WNDCLASSEX{HInstance: instance, LpszClassName: str(s.Name), LpfnWndProc: syscall.NewCallback(proc)}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if win.RegisterClassEx(&wc) == 0 {
		ready <- errors.New("注册消息窗口失败")
		return
	}
	defer unregister(wc.LpszClassName, instance)
	s.Handle = win.CreateWindowEx(win.WS_EX_TOOLWINDOW, wc.LpszClassName, str("Hub host"), 0, 0, 0, 0, 0, 0, 0, instance, nil)
	if s.Handle == 0 {
		ready <- errors.New("创建消息窗口失败")
		return
	}
	n.HWnd = s.Handle
	if !win.Shell_NotifyIcon(win.NIM_ADD, &n) {
		win.DestroyWindow(s.Handle)
		ready <- errors.New("系统托盘不可用")
		return
	}
	ready <- nil
	// GetMessage may dispatch synchronous sent messages before returning a posted message.
	// Pin the output buffer across nested Go callbacks and stack growth.
	var msg win.MSG
	var pin runtime.Pinner
	pin.Pin(&msg)
	defer pin.Unpin()
	for win.GetMessage(&msg, 0, 0, 0) > 0 {
		win.TranslateMessage(&msg)
		win.DispatchMessage(&msg)
	}
}
func unregister(name *uint16, instance win.HINSTANCE) {
	user.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(name)), uintptr(instance))
}
func WorkingSet() uint64 {
	var info struct {
		Size, Faults  uint32
		Peak, Current uintptr
		Other         [6]uintptr
	}
	info.Size = uint32(unsafe.Sizeof(info))
	r, _, _ := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&info)), uintptr(info.Size))
	if r == 0 {
		return 0
	}
	return uint64(info.Current)
}
