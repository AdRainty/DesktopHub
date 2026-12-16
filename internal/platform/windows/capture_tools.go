package platform

import (
	"context"
	"desktophub/internal/config"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/lxn/win"
)

type CaptureStatus struct {
	Phase, Directory, LastFile, Issue, SnipIssue, RecordIssue string
	Pins                                                      int
}

// ScreenTools is owned by Shell's window thread. The panel and tray can read
// a published snapshot without blocking the shell on app or database locks.
type ScreenTools struct {
	Shell                 *Shell
	Context               context.Context
	DefaultDir            string
	Changed               func()
	readPixels            func(*surface, image.Rectangle, bool) error
	cfg                   config.Capture
	status                CaptureStatus
	snapshot              atomic.Pointer[CaptureStatus]
	keys                  [2]Hotkey
	class                 *uint16
	editCallback          uintptr
	editor                *selection
	pins                  map[win.HWND]*pinned
	video                 *recording
	controls              *recordControls
	saves                 sync.WaitGroup
	graphicsReady, closed bool
}

func (t *ScreenTools) Status() CaptureStatus {
	if v := t.snapshot.Load(); v != nil {
		return *v
	}
	return CaptureStatus{}
}

func (t *ScreenTools) publish() {
	t.status.Pins = len(t.pins)
	s := t.status
	t.snapshot.Store(&s)
	if t.Changed != nil {
		t.Changed()
	}
}

func (t *ScreenTools) Init(cfg config.Capture) error {
	t.readPixels = (*surface).grab
	t.pins = map[win.HWND]*pinned{}
	t.keys = [2]Hotkey{{slot: 1}, {slot: 2}}
	t.class = str(t.Shell.Name + "ScreenTools")
	wc := win.WNDCLASSEX{LpszClassName: t.class, HInstance: win.GetModuleHandle(nil), Style: win.CS_DBLCLKS, HCursor: systemCursor(win.IDC_ARROW), LpfnWndProc: syscall.NewCallback(t.proc)}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if win.RegisterClassEx(&wc) == 0 {
		t.class = nil
		t.status.Issue = "无法注册截图窗口"
		t.publish()
		return errors.New(t.status.Issue)
	}
	t.editCallback = syscall.NewCallback(t.input)
	return t.Reload(cfg)
}

// Reload applies settings already stored on disk. A key in use by another
// program must not prevent use via the tray or the other shortcut.
func (t *ScreenTools) Reload(cfg config.Capture) error {
	if t.closed || t.class == nil {
		return errors.New("截图服务不可用")
	}
	t.cfg = cfg
	t.status.Directory = cfg.Directory
	if t.status.Directory == "" {
		t.status.Directory = t.DefaultDir
	}
	t.status.SnipIssue, t.status.RecordIssue = "", ""
	var issues []error
	for i, key := range []string{cfg.SnipKey, cfg.RecordKey} {
		if !strings.EqualFold(t.keys[i].key, key) {
			t.keys[i].Close()
		}
	}
	for i, key := range []string{cfg.SnipKey, cfg.RecordKey} {
		if key == "" {
			continue
		}
		if err := t.keys[i].Register(t.Shell.Handle, key); err != nil {
			issues = append(issues, err)
			if i == 0 {
				t.status.SnipIssue = err.Error()
			} else {
				t.status.RecordIssue = err.Error()
			}
		}
	}
	t.publish()
	return errors.Join(issues...)
}

// Configure handles swaps and restores the previous registrations on failure.
func (t *ScreenTools) Configure(cfg config.Capture) error {
	if t.closed || t.class == nil {
		return errors.New("截图服务不可用")
	}
	if t.video != nil || t.editor != nil {
		return errCaptureBusy
	}
	old := t.cfg
	if err := t.Reload(cfg); err != nil {
		// Existing conflicts shouldn't block unrelated FPS or path changes.
		if (t.status.SnipIssue == "" || old.SnipKey == cfg.SnipKey) && (t.status.RecordIssue == "" || old.RecordKey == cfg.RecordKey) {
			return nil
		}
		t.Reload(old)
		return err
	}
	return nil
}

func (t *ScreenTools) Hotkey(id uintptr) bool {
	mode := ""
	switch {
	case t.keys[0].Matches(id):
		mode = "snip"
	case t.keys[1].Matches(id):
		mode = "record"
	default:
		return false
	}
	if t.editor != nil {
		t.cancelSelection()
	} else if mode == "record" && t.video != nil {
		t.stopVideo()
	} else if err := t.Action(mode); err != nil {
		t.notify("截图与录屏", err.Error())
	}
	return true
}

func (t *ScreenTools) Action(action string) error {
	if t.closed || t.Context.Err() != nil || t.class == nil {
		return errors.New("截图服务不可用")
	}
	switch action {
	case "snip", "record":
		if t.editor != nil || t.video != nil {
			return errCaptureBusy
		}
		if !t.graphicsReady {
			if win.GdiplusStartup(&win.GdiplusStartupInput{GdiplusVersion: 1}, nil) != 0 {
				return errors.New("GDI+ 初始化失败")
			}
			t.graphicsReady = true
		}
		area := virtualScreen()
		src, err := newSurface(area.Size())
		if err != nil {
			return err
		}
		dwmFlush.Call()
		if err = t.readPixels(src, area, false); err != nil {
			src.close()
			return err
		}
		var mouse win.POINT
		win.GetCursorPos(&mouse)
		return t.selectImage(action, src, area.Min, image.Pt(int(mouse.X), int(mouse.Y)).Sub(area.Min))
	case "pause":
		if t.video == nil || (t.status.Phase != "recording" && t.status.Phase != "paused") {
			return errors.New("录屏未就绪")
		}
		if t.video.togglePause() {
			t.status.Phase = "paused"
		} else {
			t.status.Phase = "recording"
		}
		t.publish()
		t.updateControls()
	case "stop":
		if t.video == nil {
			return errors.New("当前没有录屏")
		}
		t.stopVideo()
	case "cancel":
		t.cancelSelection()
	case "unpin":
		for h := range t.pins {
			t.unpin(h)
		}
	default:
		return errors.New("未知截图操作")
	}
	return nil
}

func (t *ScreenTools) popup(title string, r image.Rectangle, ex uint32) win.HWND {
	return win.CreateWindowEx(win.WS_EX_TOOLWINDOW|win.WS_EX_TOPMOST|ex, t.class, str(title), win.WS_POPUP|win.WS_CLIPCHILDREN,
		int32(r.Min.X), int32(r.Min.Y), int32(r.Dx()), int32(r.Dy()), 0, 0, win.GetModuleHandle(nil), nil)
}

func (t *ScreenTools) proc(h win.HWND, m uint32, w, l uintptr) uintptr {
	if m == win.WM_ERASEBKGND {
		return 1
	}
	if e := t.editor; e != nil && h == e.h {
		return e.proc(m, w, l)
	}
	if pin := t.pins[h]; pin != nil {
		return t.pinProc(h, pin, m, w, l)
	}
	if bar := t.controls; bar != nil && (h == bar.h || h == bar.border) {
		return t.controlProc(h, m, w, l)
	}
	return win.DefWindowProc(h, m, w, l)
}

func (t *ScreenTools) notify(title, msg string) {
	info := win.NOTIFYICONDATA{HWnd: t.Shell.Handle, UID: 1, UFlags: win.NIF_INFO, DwInfoFlags: win.NIIF_INFO | win.NIIF_NOSOUND}
	info.CbSize = uint32(unsafe.Sizeof(info))
	copy(info.SzInfoTitle[:len(info.SzInfoTitle)-1], syscall.StringToUTF16(title))
	copy(info.SzInfo[:len(info.SzInfo)-1], syscall.StringToUTF16(msg))
	win.Shell_NotifyIcon(win.NIM_MODIFY, &info)
}

func (t *ScreenTools) result(path string, err error) {
	if t.closed {
		return
	}
	t.status.Issue = ""
	if path != "" {
		t.status.LastFile = path
		t.notify("已保存 "+filepath.Base(path), filepath.Dir(path))
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		t.status.Issue = err.Error()
		if path != "" {
			t.status.Issue = fmt.Sprintf("已保存部分录屏。%v", err)
		}
		t.notify("截图与录屏", t.status.Issue)
	}
	t.publish()
}

func (t *ScreenTools) saveImage(src *surface, owner *selection) {
	img, dir := src.rgba(), t.status.Directory
	t.saves.Add(1)
	go func() {
		defer t.saves.Done()
		path, err := savePNG(dir, img)
		t.Shell.Do(func() {
			if owner != nil && t.editor == owner {
				if err == nil {
					// Publish idle and the new file in the same snapshot.
					owner.close()
					t.status.Phase = ""
				} else {
					owner.saving = false
					owner.problem = "保存失败，可重试或复制图片。" + err.Error()
					owner.refresh()
				}
			}
			t.result(path, err)
		})
	}()
}

func (t *ScreenTools) cancelSelection() {
	if t.editor != nil {
		t.editor.close()
		t.status.Phase = ""
		t.publish()
	}
}

func (t *ScreenTools) Interrupt() {
	t.cancelSelection()
	t.stopVideo()
}

func (t *ScreenTools) Close() {
	t.closed = true
	t.Interrupt()
	for i := range t.keys {
		t.keys[i].Close()
	}
	for h := range t.pins {
		t.unpin(h)
	}
	if t.class != nil {
		unregister(t.class, win.GetModuleHandle(nil))
		t.class = nil
	}
	if t.graphicsReady {
		win.GdiplusShutdown()
		t.graphicsReady = false
	}
}

// Wait is called outside the window thread, after Close. Let MF finalize the
// container and pending PNG writes complete before the process exits.
func (t *ScreenTools) Wait() {
	t.saves.Wait()
}
