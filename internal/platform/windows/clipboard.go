package platform

import (
	"errors"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"unsafe"
)

func (s *Shell) Copy(text string) error {
	return s.Call(func() error {
		units, e := windows.UTF16FromString(text)
		if e != nil {
			return e
		}
		failed := errors.New("无法写入剪贴板")
		mem := win.GlobalAlloc(2, uintptr(2*len(units)))
		if mem == 0 {
			return failed
		}
		p := win.GlobalLock(mem)
		if p == nil {
			win.GlobalFree(mem)
			return failed
		}
		copy(unsafe.Slice((*uint16)(p), len(units)), units)
		win.GlobalUnlock(mem)
		if !win.OpenClipboard(s.Handle) {
			win.GlobalFree(mem)
			return failed
		}
		defer win.CloseClipboard()
		if !win.EmptyClipboard() || win.SetClipboardData(win.CF_UNICODETEXT, win.HANDLE(mem)) == 0 {
			win.GlobalFree(mem)
			return failed
		}
		return nil
	})
}
