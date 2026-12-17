package platform

import (
	"context"
	"encoding/binary"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"os"
	"testing"
	"unsafe"
)

func TestNativePower(t *testing.T) {
	if os.Getenv("HUB_CHECK_POWER") != "1" {
		t.Skip("requires interactive session")
	}
	p := Power{}
	if _, e := p.Idle(); e != nil {
		t.Fatal(e)
	}
	session, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	t.Log(session.Detail)
	if _, err := inputBlocked(); err != nil {
		t.Fatal(err)
	}
	req, e := p.Request(false)
	if e != nil {
		t.Fatal(e)
	}
	if err := req.Release(); err != nil {
		t.Fatal(err)
	}
	t.Log("acquired then released", req.Label)
}
func TestIPCWindow(t *testing.T) {
	if os.Getenv("HUB_GUI_TEST") == "" {
		t.Skip("requires interactive session")
	}
	shell := &Shell{Name: "DesktopHub_IPCTest", Action: func(string) {}, Menu: func() []Action { return nil }}
	var ipc Everything
	shell.Message = func(h win.HWND, msg uint32, w, l uintptr) bool {
		if msg != win.WM_COPYDATA {
			return false
		}
		var packet copyData
		if windows.ReadProcessMemory(windows.CurrentProcess(), l, (*byte)(unsafe.Pointer(&packet)), unsafe.Sizeof(packet), nil) != nil {
			return false
		}
		if packet.Tag != 18 {
			return ipc.Receive(w, l)
		}
		if packet.Size < 30 || packet.Size > 4096 {
			return false
		}
		b := make([]byte, packet.Size)
		if windows.ReadProcessMemory(windows.CurrentProcess(), packet.Data, &b[0], uintptr(len(b)), nil) != nil {
			return false
		}
		get := binary.LittleEndian.Uint32
		if get(b) != uint32(h) || get(b[16:]) != 12 || get(b[20:]) != requestFields {
			return false
		}
		raw := make([]byte, 20)
		binary.LittleEndian.PutUint32(raw[12:], requestFields)
		data := struct {
			Tag  uintptr
			Size uint32
			Data *byte
		}{uintptr(get(b[4:])), 20, &raw[0]}
		return win.SendMessage(h, msg, uintptr(h), uintptr(unsafe.Pointer(&data))) != 0
	}
	if err := shell.Start(); err != nil {
		t.Fatal(err)
	}
	defer shell.Close()
	ipc.Reply = shell.Handle
	items, e := ipc.query(context.Background(), shell.Handle, "测试 ext:pdf", 12)
	if e != nil || len(items) != 0 {
		t.Fatal(e, items)
	}
}
