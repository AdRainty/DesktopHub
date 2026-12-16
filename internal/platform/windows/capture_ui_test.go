package platform

import (
	"context"
	"desktophub/internal/config"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/lxn/win"
)

// The test supplies pixels to the editor and reads only its own test window.
// No screen-wide reads, global input injection or clipboard writes.
func fixture() (*surface, error) {
	s, err := newSurface(image.Pt(920, 620))
	if err != nil {
		return nil, err
	}
	for y := 0; y < s.size.Y; y++ {
		for x := 0; x < s.size.X; x++ {
			i := (y*s.size.X + x) * 4
			s.pixels[i], s.pixels[i+1], s.pixels[i+2] = byte(220+y/20), byte(110+x/10), byte(79+x/11)
		}
	}
	fillUI(s.dc, image.Rect(214, 165, 706, 436), 0xf9fbff, 16)
	f := screenFont(22, 600)
	uiText(s.dc, image.Rect(242, 182, 666, 222), "Desktop Hub    /    周报", toolInk, f, win.DT_VCENTER|win.DT_SINGLELINE)
	win.DeleteObject(win.HGDIOBJ(f))
	for i, h := range []int{68, 102, 83, 133, 109, 156, 129} {
		fillUI(s.dc, image.Rect(245+i*63, 400-h, 289+i*63, 400), 0x3971ce, 4)
	}
	win.GdiFlush()
	return s, nil
}

func TestCaptureUI(t *testing.T) {
	dir := os.Getenv("HUB_SCREEN_TEST")
	if dir == "" {
		t.Skip("requires an opt-in Windows desktop")
	}
	shell := &Shell{Name: "DesktopHub_ScreenTest", Menu: func() []Action { return nil }, Action: func(string) {}}
	if err := shell.Start(); err != nil {
		t.Fatal(err)
	}
	defer shell.Close()
	tools := &ScreenTools{Shell: shell, Context: context.Background(), DefaultDir: dir}
	call := func(f func() error) {
		t.Helper()
		if err := shell.Call(f); err != nil {
			t.Fatal(err)
		}
	}
	call(func() error {
		if err := tools.Init(config.Capture{FPS: 24}); err != nil {
			return err
		}
		if win.GdiplusStartup(&win.GdiplusStartupInput{GdiplusVersion: 1}, nil) != 0 {
			return errors.New("GDI+")
		}
		tools.graphicsReady = true
		return nil
	})
	defer func() { call(func() error { tools.Close(); return nil }); tools.Wait() }()
	call(func() error {
		// A second registration fails cleanly without losing either working key.
		keys := config.Capture{FPS: 24, SnipKey: "Ctrl+Shift+F17", RecordKey: "Ctrl+Shift+F18"}
		if err := tools.Configure(keys); err != nil {
			return err
		}
		other := Hotkey{slot: 3}
		if err := other.Register(shell.Handle, "Ctrl+Shift+F19"); err != nil {
			return err
		}
		defer other.Close()
		bad := keys
		bad.SnipKey = other.key
		if tools.Configure(bad) == nil || tools.keys[0].key != keys.SnipKey || tools.keys[1].key != keys.RecordKey {
			return errors.New("hotkey rollback")
		}
		keys.SnipKey, keys.RecordKey = keys.RecordKey, keys.SnipKey
		if err := tools.Configure(keys); err != nil {
			return err
		}
		if tools.keys[0].id == tools.keys[1].id || tools.keys[0].key != keys.SnipKey || tools.keys[1].key != keys.RecordKey {
			return errors.New("swapped hotkeys")
		}
		return nil
	})
	offset := image.Pt(50, 50)
	selectImage := func(mode string) {
		call(func() error {
			src, err := fixture()
			if err != nil {
				return err
			}
			return tools.selectImage(mode, src, offset, image.Pt(470, 310))
		})
	}
	send := func(h win.HWND, m uint32, p image.Point) {
		win.SendMessage(h, m, 0, uintptr(uint16(p.X))|uintptr(uint16(p.Y))<<16)
	}
	drag := func(e *selection, pts ...image.Point) {
		send(e.h, win.WM_LBUTTONDOWN, pts[0])
		for _, p := range pts[1:] {
			send(e.h, win.WM_MOUSEMOVE, p)
		}
		send(e.h, win.WM_LBUTTONUP, pts[len(pts)-1])
	}
	click := func(e *selection, id string) {
		for _, b := range e.buttons {
			if b.id == id {
				drag(e, b.r.Min.Add(b.r.Size().Div(2)))
				return
			}
		}
		t.Errorf("missing button %s", id)
	}
	snap := func(e *selection, name string) error {
		e.refresh()
		win.UpdateWindow(e.h)
		return snapshot(e.h, filepath.Join(dir, name+".png"))
	}
	bounds := image.Rect(161, 111, 754, 486)
	selectImage("snip")
	call(func() error {
		e := tools.editor
		if err := snap(e, "capture-ready"); err != nil {
			return err
		}
		drag(e, bounds.Max, bounds.Min)
		if e.ed.Rect != bounds {
			return fmt.Errorf("reversed selection %v", e.ed.Rect)
		}
		drag(e, bounds.Max, bounds.Max.Add(image.Pt(22, 30)))
		if e.ed.Rect.Dx() != 615 {
			return errors.New("handle resize")
		}
		drag(e, e.ed.Rect.Max, bounds.Max)
		if err := snap(e, "capture-selected"); err != nil {
			return err
		}
		click(e, "box")
		drag(e, image.Pt(548, 231), image.Pt(616, 409))
		click(e, "arrow")
		drag(e, image.Pt(475, 203), image.Pt(565, 259))
		click(e, "pen")
		drag(e, image.Pt(300, 265), image.Pt(314, 255), image.Pt(322, 265), image.Pt(346, 245))
		click(e, "oval")
		drag(e, image.Pt(227, 318), image.Pt(302, 418))
		click(e, "marker")
		click(e, "ink2")
		drag(e, image.Pt(432, 206), image.Pt(486, 206))
		click(e, "mosaic")
		drag(e, image.Pt(240, 182), image.Pt(393, 217))
		click(e, "text")
		click(e, "ink7")
		drag(e, image.Pt(555, 181))
		if e.editFont == 0 {
			return errors.New("text edit not shown")
		}
		win.SendMessage(e.edit, win.WM_SETTEXT, 0, uintptr(unsafe.Pointer(str("重点回顾"))))
		win.SendMessage(e.edit, win.WM_KEYDOWN, win.VK_RETURN, 0)
		if len(e.ed.Marks) != 7 || e.ed.Marks[6].Text != "重点回顾" {
			return fmt.Errorf("marks %v", e.ed.Marks)
		}
		click(e, "undo")
		if len(e.ed.Marks) != 6 || !e.ed.CanRedo() {
			return errors.New("undo")
		}
		click(e, "redo")
		if len(e.ed.Marks) != 7 {
			return errors.New("redo")
		}
		send(e.h, win.WM_MOUSEMOVE, image.Pt(504, 260))
		if err := snap(e, "capture-annotated"); err != nil {
			return err
		}
		click(e, "pin")
		if len(tools.pins) != 1 || tools.editor != nil {
			return errors.New("pin")
		}
		for h, pin := range tools.pins {
			if pin.src.size != bounds.Size() {
				return errors.New("pin size")
			}
			dib := make([]byte, 40+len(pin.src.pixels))
			pin.src.writeDIB(dib)
			if binary.LittleEndian.Uint32(dib[4:8]) != 593 || binary.LittleEndian.Uint32(dib[8:12]) != 375 || dib[40] != pin.src.pixels[374*593*4] || dib[43] != 255 {
				return errors.New("clipboard DIB")
			}
			win.SendMessage(h, win.WM_MOUSEWHEEL, 120<<16, 0)
			if pin.zoom != 110 {
				return errors.New("zoom")
			}
			pin.resize(h, 100)
			tools.saveImage(pin.src, nil)
		}
		return nil
	})
	tools.Wait()
	call(func() error { return nil })
	saved := tools.Status().LastFile
	f, err := os.Open(saved)
	if err != nil {
		t.Fatal(err, tools.Status())
	}
	im, err := png.Decode(f)
	f.Close()
	if err != nil || im.Bounds().Size() != bounds.Size() {
		t.Fatal("PNG", err)
	}
	red, green, blue, _ := im.At(0, 0).RGBA()
	if red>>8 != 79+161/11 || green>>8 != 110+161/10 || blue>>8 != 220+111/20 {
		t.Fatal("border leaked", red, green, blue)
	}
	red, green, blue, _ = im.At(548-161, 320-111).RGBA()
	if red>>8 < 220 || green>>8 > 100 || blue>>8 > 100 {
		t.Fatal("box not rendered", red, green, blue)
	}
	t.Log("image", saved)
	var source win.HWND
	call(func() error {
		for h := range tools.pins {
			source = h
			win.UpdateWindow(h)
		}
		return nil
	})
	selectImage("record")
	call(func() error {
		e := tools.editor
		drag(e, bounds.Min, bounds.Max)
		if err := snap(e, "capture-region"); err != nil {
			return err
		}
		win.SendMessage(e.h, win.WM_KEYDOWN, win.VK_ESCAPE, 0)
		if tools.editor != nil || tools.video != nil {
			return errors.New("escape started capture")
		}
		return nil
	})
	var reads atomic.Int32
	selectImage("record")
	call(func() error {
		tools.readPixels = func(s *surface, r image.Rectangle, cursor bool) error {
			if source == 0 || r != bounds.Add(offset) || cursor {
				return errors.New("unexpected frame source or extent")
			}
			reads.Add(1)
			return s.grabWindow(source, image.Rectangle{Max: bounds.Size()}, false)
		}
		e := tools.editor
		drag(e, bounds.Min, bounds.Min.Add(image.Pt(20, 30)))
		click(e, "start")
		if e.problem == "" || tools.video != nil {
			return errors.New("invalid selection started capture")
		}
		drag(e, bounds.Max, bounds.Min)
		click(e, "start")
		return nil
	})
	waitFor := func(phase string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for tools.Status().Phase != phase && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if tools.Status().Phase != phase {
			t.Fatal("expected", phase, tools.Status())
		}
	}
	waitFor("recording")
	time.Sleep(600 * time.Millisecond)
	call(func() error {
		if tools.controls == nil || tools.controls.h == 0 {
			return errors.New("missing controls")
		}
		bar := tools.controls
		if err := snapshot(bar.h, filepath.Join(dir, "capture-control.png")); err != nil {
			return err
		}
		send(bar.h, win.WM_LBUTTONUP, image.Pt(bar.px(135), bar.px(24)))
		return nil
	})
	waitFor("paused")
	before := reads.Load()
	time.Sleep(400 * time.Millisecond)
	if reads.Load() != before {
		t.Fatal("read while paused")
	}
	call(func() error { return tools.Action("pause") })
	waitFor("recording")
	time.Sleep(600 * time.Millisecond)
	call(func() error {
		if !tools.Hotkey(tools.keys[1].id) {
			return errors.New("record hotkey did not stop video")
		}
		return nil
	})
	waitFor("")
	st := tools.Status()
	if st.Issue != "" || filepath.Ext(st.LastFile) != ".mp4" || reads.Load() <= before {
		t.Fatal(st)
	}
	t.Log("video", st.LastFile, "frames", reads.Load())
	call(func() error {
		win.SendMessage(source, win.WM_KEYDOWN, win.VK_ESCAPE, 0)
		if len(tools.pins) != 0 {
			return errors.New("pin did not close")
		}
		return nil
	})
	selectImage("snip")
	call(func() error {
		e := tools.editor
		drag(e, bounds.Min, bounds.Max)
		tools.status.Directory = saved // an existing file cannot be used as a directory
		click(e, "save")
		if e.problem == "" || tools.editor != e {
			return errors.New("save failure discarded editor")
		}
		tools.status.Directory = dir
		click(e, "save")
		return nil
	})
	tools.Wait()
	waitFor("")
	if s := tools.Status(); s.Issue != "" || filepath.Ext(s.LastFile) != ".png" || s.LastFile == saved {
		t.Fatal("retry save", s)
	}
}
