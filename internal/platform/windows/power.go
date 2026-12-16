package platform

import (
	"context"
	"errors"
	"fmt"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")
var wts = windows.NewLazySystemDLL("wtsapi32.dll")

type Power struct{ Dry bool }

func (p Power) Shutdown() error {
	if p.Dry {
		return nil
	}
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "shutdown.exe"), "/s", "/t", "0")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Windows 拒绝或未完成关机，请检查权限和挂起的关机请求 (%w)", err)
	}
	return nil
}
func (p Power) Active() bool {
	// WTSInfoEx Level 1 on amd64: Level, padding, SessionId, SessionState, SessionFlags.
	var info *struct{ Level, Pad, ID, State, Flags uint32 }
	var size uint32
	ok, _, _ := wts.NewProc("WTSQuerySessionInformationW").Call(0, 0xffffffff, 25, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || info == nil {
		return false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	return size >= 20 && info.Level == 1 && info.State == 0 && info.Flags == 1
}
func (p Power) Idle() (time.Duration, error) {
	v := [2]uint32{8, 0}
	r, _, e := user.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&v)))
	if r == 0 {
		return 0, e
	}
	tick, _, _ := kernel.NewProc("GetTickCount64").Call()
	return time.Duration(uint32(tick)-v[1]) * time.Millisecond, nil
}
func (p Power) Pulse() error {
	if p.Dry {
		return nil
	}
	if !p.Active() {
		return errors.New("会话不可用")
	}
	idle, e := p.Idle()
	if e != nil || idle < 15*time.Second {
		return errors.New("用户操作中，已跳过")
	}
	in := struct {
		Type  uint32
		Input win.MOUSEINPUT
	}{Input: win.MOUSEINPUT{DwFlags: 1}}
	if win.SendInput(1, unsafe.Pointer(&in), int32(unsafe.Sizeof(in))) != 1 {
		return errors.New("系统未接受输入")
	}
	return nil
}
func (p Power) Request(auto bool) (func(), string, error) {
	if p.Dry {
		return func() {}, "模拟电源请求", nil
	}
	reason := struct {
		Version, Flags uint32
		Text           *uint16
		Padding        [3]uintptr
	}{Flags: 1, Text: str("Desktop Hub 用户启用会话保活")}
	h, _, err := kernel.NewProc("PowerCreateRequest").Call(uintptr(unsafe.Pointer(&reason)))
	runtime.KeepAlive(reason)
	if h != 0 && h != ^uintptr(0) {
		ok, _, e := kernel.NewProc("PowerSetRequest").Call(h, 1)
		if ok != 0 {
			return func() { kernel.NewProc("PowerClearRequest").Call(h, 1); windows.CloseHandle(windows.Handle(h)) }, "系统电源请求生效", nil
		}
		windows.CloseHandle(windows.Handle(h))
		err = e
	}
	if !auto {
		return nil, "", err
	}
	stop, done := make(chan struct{}), make(chan struct{})
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		fn := kernel.NewProc("SetThreadExecutionState")
		ok, _, e := fn.Call(0x80000001)
		if ok == 0 {
			ready <- e
			return
		}
		ready <- nil
		<-stop
		fn.Call(0x80000000)
	}()
	if e := <-ready; e != nil {
		return nil, "", e
	}
	return func() { close(stop); <-done }, "线程电源请求生效", nil
}
func SessionEvents(h win.HWND, on bool) bool {
	if on {
		v, _, _ := wts.NewProc("WTSRegisterSessionNotification").Call(uintptr(h), 0)
		return v != 0
	}
	wts.NewProc("WTSUnRegisterSessionNotification").Call(uintptr(h))
	return true
}
