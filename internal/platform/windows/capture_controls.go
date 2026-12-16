package platform

import (
	"desktophub/internal/capture"
	"fmt"
	"image"
	"time"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

type recordControls struct {
	h, border win.HWND
	font      win.HFONT
	dpi       int
}

func (t *ScreenTools) startVideo(area image.Rectangle) {
	read, cursor := t.readPixels, t.cfg.Cursor
	r := newRecording(t.Context, area, t.status.Directory, t.cfg.FPS, func(s *surface) error { return read(s, area, cursor) })
	t.video = r
	t.status.Phase = "starting"
	t.publish()
	t.showControls(r.area)
	// Ensure the selector has left the compositor before the first frame.
	dwmFlush.Call()
	t.saves.Add(1)
	go func() {
		defer t.saves.Done()
		path, err := r.run(func() {
			t.Shell.Do(func() {
				if t.video == r && !t.closed && t.status.Phase == "starting" {
					t.status.Phase = "recording"
					t.publish()
					t.updateControls()
				}
			})
		})
		t.Shell.Do(func() {
			if t.video != r {
				return
			}
			t.hideControls()
			t.video = nil
			t.status.Phase = ""
			t.result(path, err)
		})
	}()
}

func (t *ScreenTools) stopVideo() {
	if t.video == nil {
		return
	}
	t.video.cancel()
	t.status.Phase = "finishing"
	t.publish()
	t.hideControls()
}

func (bar *recordControls) px(n int) int { return (n*bar.dpi + 48) / 96 }

func controlPlacement(area, screen image.Rectangle, size image.Point, gap int) image.Rectangle {
	r := capture.Dock(area, screen, size, gap)
	if !r.Overlaps(area) {
		return r
	}
	// Try the side for a full-height but narrow selection.
	for _, x := range []int{area.Max.X + gap, area.Min.X - size.X - gap} {
		moved := r.Add(image.Pt(x-r.Min.X, 0))
		if moved.In(screen) {
			return moved
		}
	}
	return r
}

func (t *ScreenTools) showControls(area image.Rectangle) {
	mon, dpi := screenAt(area.Max.Sub(image.Pt(1, 1)))
	bar := &recordControls{dpi: dpi}
	t.controls = bar
	pad := bar.px(2)
	edge := area.Inset(-pad)
	// The actual HWND region is a ring entirely outside the captured pixels.
	if area != mon {
		bar.border = t.popup("Desktop Hub · 录屏边框", edge, win.WS_EX_NOACTIVATE|win.WS_EX_LAYERED|win.WS_EX_TRANSPARENT)
		if bar.border != 0 {
			ring := win.CreateRectRgn(0, 0, int32(edge.Dx()), int32(edge.Dy()))
			inner := win.CreateRectRgn(int32(pad), int32(pad), int32(edge.Dx()-pad), int32(edge.Dy()-pad))
			ok := ring != 0 && inner != 0 && win.CombineRgn(ring, ring, inner, win.RGN_DIFF) > 0
			win.DeleteObject(win.HGDIOBJ(inner))
			if ok {
				r, _, _ := user.NewProc("SetWindowRgn").Call(uintptr(bar.border), uintptr(ring), 0)
				ok = r != 0
			}
			if ok {
				user.NewProc("SetLayeredWindowAttributes").Call(uintptr(bar.border), 0, 235, 2)
				win.ShowWindow(bar.border, win.SW_SHOWNOACTIVATE)
			} else {
				win.DeleteObject(win.HGDIOBJ(ring))
				win.DestroyWindow(bar.border)
				bar.border = 0
			}
		}
	}
	size := image.Pt(bar.px(244), bar.px(44))
	r := controlPlacement(area, mon, size, bar.px(9))
	bar.h = t.popup("Desktop Hub · 录屏控制", r, win.WS_EX_NOACTIVATE)
	if bar.h != 0 && r.Overlaps(area) {
		// WDA_EXCLUDEFROMCAPTURE only has exclude (not blackout) semantics
		// starting with Windows 10 version 2004. Older hosts use the tray.
		var ok uintptr
		if windows.RtlGetVersion().BuildNumber >= 19041 {
			ok, _, _ = user.NewProc("SetWindowDisplayAffinity").Call(uintptr(bar.h), 0x11)
		}
		if ok == 0 {
			win.DestroyWindow(bar.h)
			bar.h = 0
		}
	}
	if bar.h != 0 {
		bar.font = screenFont(bar.px(14), 600)
		win.ShowWindow(bar.h, win.SW_SHOWNOACTIVATE)
		win.SetTimer(bar.h, 1, 500, 0)
		win.UpdateWindow(bar.h)
	}
	t.Shell.Recording(true)
}

func (t *ScreenTools) hideControls() {
	if bar := t.controls; bar != nil {
		t.controls = nil
		if bar.h != 0 {
			win.KillTimer(bar.h, 1)
			win.DestroyWindow(bar.h)
		}
		if bar.border != 0 {
			win.DestroyWindow(bar.border)
		}
		if bar.font != 0 {
			win.DeleteObject(win.HGDIOBJ(bar.font))
		}
		t.Shell.Recording(false)
	}
}

func (t *ScreenTools) updateControls() {
	if bar := t.controls; bar != nil {
		if bar.h != 0 {
			win.InvalidateRect(bar.h, nil, false)
		}
		if bar.border != 0 {
			win.InvalidateRect(bar.border, nil, false)
		}
	}
}

func (t *ScreenTools) controlProc(h win.HWND, m uint32, w, l uintptr) uintptr {
	bar := t.controls
	switch m {
	case win.WM_TIMER:
		if h == bar.h {
			win.InvalidateRect(h, nil, false)
		}
	case win.WM_CLOSE, win.WM_DISPLAYCHANGE:
		t.stopVideo()
	case win.WM_LBUTTONUP:
		if h == bar.h {
			p := localPoint(l)
			switch {
			case p.X >= bar.px(172):
				t.stopVideo()
			case p.X >= bar.px(102):
				_ = t.Action("pause")
			}
		}
	case win.WM_PAINT:
		var ps win.PAINTSTRUCT
		dc := win.BeginPaint(h, &ps)
		defer win.EndPaint(h, &ps)
		elapsed, paused := t.video.elapsed()
		color := uint32(0xf43f54)
		label := "暂停"
		if paused {
			label = "继续"
			color = 0xffb629
		}
		if h == bar.border {
			fillUI(dc, image.Rectangle{Max: t.video.area.Size().Add(image.Pt(bar.px(2)*2, bar.px(2)*2))}, color, 0)
			return 0
		}
		rect := func(x, y, w, h int) image.Rectangle {
			return image.Rect(bar.px(x), bar.px(y), bar.px(x+w), bar.px(y+h))
		}
		fillUI(dc, rect(0, 0, 244, 44), toolDark, 0)
		fillUI(dc, rect(11, 17, 10, 10), color, 5*bar.dpi/96)
		seconds := int(elapsed / time.Second)
		stamp := fmt.Sprintf("%02d:%02d:%02d", seconds/3600, (seconds/60)%60, seconds%60)
		if t.status.Phase == "starting" {
			stamp = "准备中"
		}
		uiText(dc, rect(24, 0, 78, 44), stamp, 0xffffff, bar.font, toolCenter)
		fillUI(dc, rect(104, 6, 62, 32), 0x344861, bar.px(6))
		uiText(dc, rect(104, 6, 62, 32), label, 0xffffff, bar.font, toolCenter)
		fillUI(dc, rect(172, 6, 66, 32), 0xd62943, bar.px(6))
		uiText(dc, rect(172, 6, 66, 32), "■ 停止", 0xffffff, bar.font, toolCenter)
	default:
		return win.DefWindowProc(h, m, w, l)
	}
	return 0
}

// Keep a visible stop entry even if there is no safe place for a control bar.
func (s *Shell) Recording(active bool) {
	s.recording = active
	info := win.NOTIFYICONDATA{HWnd: s.Handle, UID: 1, UFlags: win.NIF_TIP | win.NIF_ICON}
	info.CbSize = uint32(unsafe.Sizeof(info))
	title := "Desktop Hub"
	info.HIcon = resourceIcon(win.GetModuleHandle(nil), 1)
	if active {
		title = "Desktop Hub · 正在录屏，右键停止"
		info.HIcon = resourceIcon(win.GetModuleHandle(nil), 2)
	}
	if info.HIcon == 0 {
		info.HIcon = resourceIcon(0, 32512)
	}
	copy(info.SzTip[:], windows.StringToUTF16(title))
	win.Shell_NotifyIcon(win.NIM_MODIFY, &info)
}
