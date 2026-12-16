package platform

import (
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"unsafe"

	"github.com/lxn/win"
)

// Each Windows window station owns a separate clipboard. A short-lived test
// process creates a private non-interactive one and never switches the user's
// active desktop. Fail closed before opening a clipboard if isolation fails.
func TestCaptureClipboard(t *testing.T) {
	if os.Getenv("HUB_CLIPBOARD_TEST") != "1" {
		t.Skip("opt-in private window station")
	}
	if os.Getenv("HUB_CLIPBOARD_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCaptureClipboard$", "-test.timeout=10s")
		cmd.Env = append(os.Environ(), "HUB_CLIPBOARD_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	getStation := user.NewProc("GetProcessWindowStation")
	old, _, _ := getStation.Call()
	// CWF_CREATE_ONLY; read attributes, clipboard access, create desktop.
	create := user.NewProc("CreateWindowStationW")
	name := str(fmt.Sprintf("DesktopHubClipboard%d", os.Getpid()))
	station, _, err := create.Call(uintptr(unsafe.Pointer(name)), 1, 0x0e, 0)
	if station == 0 {
		// A standard user may only be allowed to create an unnamed station.
		station, _, err = create.Call(0, 1, 0x0e, 0)
	}
	if station == 0 || station == old {
		t.Fatal("private station unavailable; refusing to access an existing clipboard", err)
	}
	defer user.NewProc("CloseWindowStation").Call(station)
	setStation := user.NewProc("SetProcessWindowStation")
	if ok, _, err := setStation.Call(station); ok == 0 {
		t.Fatal("cannot use private station", err)
	}
	defer setStation.Call(old)
	desk, _, err := user.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(str("HubClipboard"))), 0, 0, 0, 0x83, 0)
	if desk == 0 {
		t.Fatal("private desktop failed", err)
	}
	defer user.NewProc("CloseDesktop").Call(desk)
	thread := uintptr(win.GetCurrentThreadId())
	getDesktop := user.NewProc("GetThreadDesktop")
	previous, _, _ := getDesktop.Call(thread)
	setDesktop := user.NewProc("SetThreadDesktop")
	if ok, _, err := setDesktop.Call(desk); ok == 0 {
		t.Fatal("cannot use private desktop", err)
	}
	defer setDesktop.Call(previous)
	current, _, _ := getStation.Call()
	active, _, _ := getDesktop.Call(thread)
	var flags [3]uint32
	var size uint32
	ok, _, _ := user.NewProc("GetUserObjectInformationW").Call(current, 1, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), uintptr(unsafe.Pointer(&size)))
	if current != station || active != desk || ok == 0 || size != 12 || flags[2]&1 != 0 {
		t.Fatal("not an isolated station")
	}
	h := win.CreateWindowEx(0, str("STATIC"), nil, win.WS_POPUP, 0, 0, 4, 4, 0, 0, win.GetModuleHandle(nil), nil)
	if h == 0 {
		t.Fatal("clipboard owner")
	}
	defer win.DestroyWindow(h)
	src, err := newSurface(image.Pt(2, 1))
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	copy(src.pixels, []byte{65, 180, 230, 0, 255, 0, 0, 0})
	if err := src.copyImage(h); err != nil {
		t.Fatal(err)
	}
	if !win.OpenClipboard(h) {
		t.Fatal("open private clipboard")
	}
	defer win.CloseClipboard()
	data := win.HGLOBAL(win.GetClipboardData(win.CF_DIB))
	if data == 0 {
		t.Fatal("missing DIB")
	}
	raw := win.GlobalLock(data)
	if raw == nil {
		t.Fatal("cannot lock DIB")
	}
	defer win.GlobalUnlock(data)
	b := unsafe.Slice((*byte)(raw), 48)
	if binary.LittleEndian.Uint32(b) != 40 || binary.LittleEndian.Uint32(b[4:]) != 2 || b[40] != 65 || b[42] != 230 || b[43] != 255 || b[44] != 255 {
		t.Fatal("invalid DIB")
	}
}
