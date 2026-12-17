package platform

import (
	"context"
	"desktophub/internal/keepalive"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var kernel = windows.NewLazySystemDLL("kernel32.dll")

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
func (p Power) Idle() (time.Duration, error) {
	v := [2]uint32{8, 0}
	r, _, e := user.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&v)))
	if r == 0 {
		return 0, powerError("GetLastInputInfo", e)
	}
	tick, _, _ := kernel.NewProc("GetTickCount64").Call()
	return time.Duration(uint32(tick)-v[1]) * time.Millisecond, nil
}
func (p Power) Request(auto bool) (keepalive.PowerRequest, error) {
	if p.Dry {
		return keepalive.PowerRequest{Label: "模拟电源请求", Release: func() error { return nil }}, nil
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
			release := func() error {
				ok, _, err := kernel.NewProc("PowerClearRequest").Call(h, 1)
				closeErr := windows.CloseHandle(windows.Handle(h))
				if ok == 0 {
					return powerError("PowerClearRequest", err)
				}
				return closeErr
			}
			return keepalive.PowerRequest{Label: "系统电源请求生效", Release: release}, nil
		}
		windows.CloseHandle(windows.Handle(h))
		err = powerError("PowerSetRequest", e)
	} else {
		err = powerError("PowerCreateRequest", err)
	}
	if !auto {
		return keepalive.PowerRequest{}, err
	}
	stop, done := make(chan struct{}), make(chan error, 1)
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		fn := kernel.NewProc("SetThreadExecutionState")
		ok, _, e := fn.Call(0x80000001)
		if ok == 0 {
			ready <- powerError("SetThreadExecutionState", e)
			return
		}
		ready <- nil
		<-stop
		if ok, _, e := fn.Call(0x80000000); ok == 0 {
			done <- powerError("SetThreadExecutionState", e)
		}
	}()
	if e := <-ready; e != nil {
		return keepalive.PowerRequest{}, errors.Join(err, e)
	}
	return keepalive.PowerRequest{
		Label: "线程电源请求生效", Detail: "回退原因 · " + err.Error(),
		Release: func() error { close(stop); return <-done },
	}, nil
}
