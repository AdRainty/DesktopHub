package platform

import (
	"desktophub/internal/config"
	"desktophub/internal/keepalive"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"github.com/lxn/win"
)

// Keep the list of possible synthetic events closed. No caller can specify
// a virtual key, a scan code, or an arbitrary sequence.
type inputGuard struct {
	session func() (keepalive.Session, error)
	idle    func() (time.Duration, error)
	blocked func() (bool, error)
	held    func() bool
	send    sendInputs
}

type sendInputs func(count int, data unsafe.Pointer, size uintptr) (int, error)

var sendInput = user.NewProc("SendInput")
var keyState = user.NewProc("GetAsyncKeyState")

func nativeSend(count int, data unsafe.Pointer, size uintptr) (int, error) {
	n, _, err := sendInput.Call(uintptr(count), uintptr(data), size)
	return int(n), err
}

// Respect Windows' block on simulated input resetting the screen saver.
// This is a read-only check, never a change to system policy.
func inputBlocked() (bool, error) {
	const spiGetBlockSendInputResets = 0x1026
	var blocked int32
	ok, _, err := user.NewProc("SystemParametersInfoW").Call(spiGetBlockSendInputResets, 0, uintptr(unsafe.Pointer(&blocked)), 0)
	if ok == 0 {
		return true, powerError("SPI_GETBLOCKSENDINPUTRESETS", err)
	}
	return blocked != 0, nil
}

func heldForInput() bool {
	// Don't form a shortcut or interrupt a drag. No hook or keystroke log.
	for _, k := range [...]uintptr{win.VK_SCROLL, win.VK_SHIFT, win.VK_CONTROL, win.VK_MENU, win.VK_LWIN, win.VK_RWIN, win.VK_LBUTTON, win.VK_RBUTTON, win.VK_MBUTTON} {
		if v, _, _ := keyState.Call(k); int16(v) < 0 {
			return true
		}
	}
	return false
}

func (p Power) Pulse(cfg config.Power) (keepalive.PulseResult, error) {
	if p.Dry {
		return keepalive.PulseResult{Simulated: true}, nil
	}
	return (inputGuard{session: p.Session, idle: p.Idle, blocked: inputBlocked, held: heldForInput, send: nativeSend}).pulse(cfg)
}

func (g inputGuard) pulse(cfg config.Power) (keepalive.PulseResult, error) {
	var r keepalive.PulseResult
	if !cfg.Enabled || !cfg.Input() || cfg.Validate() != nil {
		return r, errors.New("输入策略无效或未启用")
	}
	// The session or foreground input may have changed since the timer fired.
	s, err := g.session()
	if err != nil {
		return r, err
	}
	if !s.Active {
		r.Skipped = s.Detail
		return r, nil
	}
	blocked, err := g.blocked()
	if err != nil {
		return r, err
	}
	if blocked {
		r.Skipped = "Windows 已限制模拟输入重置屏幕保护计时"
		return r, nil
	}
	if g.held() {
		r.Skipped = "按键或鼠标按钮仍按住"
		return r, nil
	}
	r.Before, err = g.idle()
	if err != nil {
		return r, err
	}
	r.Sampled = true
	if r.Before < cfg.Delay() {
		r.Skipped = "检测到用户操作"
		return r, nil
	}
	if cfg.Mode == "input" {
		click := win.MOUSE_INPUT{Type: win.INPUT_MOUSE, Mi: win.MOUSEINPUT{DwFlags: win.MOUSEEVENTF_MOVE}}
		if n, e := g.send(1, unsafe.Pointer(&click), unsafe.Sizeof(click)); n != 1 {
			return r, powerError("SendInput 0/1", e)
		}
		return r, nil
	}
	return r, sendScrollLock(g.send, cfg.RestoreScrollLock)
}

func sendScrollLock(send sendInputs, restore bool) error {
	down := win.KEYBD_INPUT{Type: win.INPUT_KEYBOARD, Ki: win.KEYBDINPUT{WVk: win.VK_SCROLL}}
	up := down
	up.Ki.DwFlags = win.KEYEVENTF_KEYUP
	entries := [4]win.KEYBD_INPUT{down, up, down, up}
	count := 2
	if restore {
		count = 4
	}
	n, err := send(count, unsafe.Pointer(&entries[0]), unsafe.Sizeof(down))
	if n == count {
		return nil
	}
	failure := powerError(fmt.Sprintf("SendInput %d/%d", n, count), err)
	if n == 0 {
		return failure
	}
	// Only release a down transition that actually reached Windows. Never
	// retry a full pulse, which could toggle the user's setting again.
	if n%2 != 0 {
		if m, e := send(1, unsafe.Pointer(&up), unsafe.Sizeof(up)); m != 1 {
			return fmt.Errorf("%v，%v，请检查 Scroll Lock", failure, powerError("补发抬键", e))
		}
	}
	return fmt.Errorf("%w，部分输入被接收，请检查 Scroll Lock 状态", failure)
}
