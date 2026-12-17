package platform

import (
	"desktophub/internal/keepalive"
	"fmt"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

var wts = windows.NewLazySystemDLL("wtsapi32.dll")

func powerError(api string, err error) error {
	if code, ok := err.(syscall.Errno); ok && code != 0 {
		return fmt.Errorf("%s 失败（Win32 %d）%w", api, code, err)
	}
	return fmt.Errorf("%s 失败，系统未提供错误码", api)
}

// Only the fixed prefix of WTSINFOEXW level 1 is needed on amd64. Never
// read or log names, domains, or input contents.
type sessionInfo struct{ Level, Pad, ID, State, Flags uint32 }

func readSession(s *sessionInfo, size uint32) (keepalive.Session, error) {
	if s == nil || size < uint32(unsafe.Sizeof(*s)) || s.Level != 1 {
		return keepalive.Session{}, fmt.Errorf("WTSInfoEx 数据格式异常，长度 %d", size)
	}
	x := keepalive.Session{}
	switch {
	case s.State == 4:
		x.State = "会话已断开"
	case s.State != 0:
		x.State = "会话未就绪"
	case s.Flags == 0:
		x.State = "会话已锁定"
	case s.Flags == 1:
		x.State, x.Active = "会话已解锁", true
	default:
		x.State = "锁定状态未知"
	}
	x.Detail = fmt.Sprintf("%s · WTSInfoEx 会话 %d，State=%d，Flags=%d", x.State, s.ID, s.State, s.Flags)
	return x, nil
}

func (Power) Session() (keepalive.Session, error) {
	var info *sessionInfo
	var size uint32
	ok, _, err := wts.NewProc("WTSQuerySessionInformationW").Call(0, 0xffffffff, 25, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 {
		return keepalive.Session{}, powerError("WTSQuerySessionInformationW", err)
	}
	if info != nil {
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(info)))
	}
	return readSession(info, size)
}

func SessionEvents(h win.HWND, on bool) error {
	if on {
		v, _, err := wts.NewProc("WTSRegisterSessionNotification").Call(uintptr(h), 0)
		if v == 0 {
			return powerError("WTSRegisterSessionNotification", err)
		}
	} else {
		wts.NewProc("WTSUnRegisterSessionNotification").Call(uintptr(h))
	}
	return nil
}

// A change in remote-control status, for example, is not a disconnection.
func SessionChange(code, id uintptr) keepalive.SessionEvent {
	var e keepalive.SessionEvent
	var name string
	switch code {
	case 1:
		name, e.Refresh = "控制台已连接", true
	case 2:
		name, e.Pause = "控制台已断开", "会话已断开"
	case 3:
		name, e.Refresh = "远程会话已连接", true
	case 4:
		name, e.Pause = "远程会话已断开", "会话已断开"
	case 5:
		name, e.Refresh = "用户登录", true
	case 6:
		name, e.Pause = "用户注销", "会话已注销"
	case 7:
		name, e.Pause = "锁屏", "会话已锁定"
	case 8:
		name, e.Refresh = "解锁", true
	case 9:
		name = "远程控制状态变化"
	case 10:
		name = "会话创建"
	case 11:
		name, e.Pause = "会话终止", "会话已终止"
	case 15:
		name, e.Refresh = "桌面已就绪", true
	default:
		name = "其他会话通知"
	}
	e.Detail = fmt.Sprintf("%s · WM_WTSSESSION_CHANGE 0x%02X · 会话 %d", name, code, uint32(id))
	return e
}

func EndSessionReason(ending bool, flags uintptr) string {
	var detail string
	switch {
	case !ending:
		detail = "Windows 取消会话结束"
	case flags&0x80000000 != 0:
		detail = "Windows 正在注销"
	case flags&1 != 0:
		detail = "Windows 请求关闭应用"
	default:
		detail = "Windows 正在结束会话（可能关机或重启）"
	}
	return fmt.Sprintf("%s · WM_ENDSESSION 0x%08X", detail, uint32(flags))
}
