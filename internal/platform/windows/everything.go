package platform

import (
	"context"
	"desktophub/internal/search"
	"encoding/binary"
	"errors"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"
)

// Everything SDK ipc/everything_ipc.h. Query2W requests full path, size and modified time.
const requestFields = 0x54

type Everything struct {
	Reply   win.HWND
	seq     atomic.Uint32
	pending sync.Map
}

func everythingWindow() win.HWND {
	h := win.FindWindow(str("EVERYTHING_TASKBAR_NOTIFICATION"), nil)
	if h == 0 {
		return 0
	}
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return 0
	}
	defer windows.CloseHandle(proc)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil {
		return 0
	}
	name := strings.ToLower(filepath.Base(windows.UTF16ToString(buf[:n])))
	if name != "everything.exe" && name != "everything64.exe" {
		return 0
	}
	return h
}
func (e *Everything) Available() bool { return everythingWindow() != 0 }

type copyData struct {
	Tag  uintptr
	Size uint32
	Data uintptr
}
type response struct {
	source win.HWND
	result chan []byte
}

func (e *Everything) Receive(sender, ptr uintptr) bool {
	// Copy the OS-marshalled payload from this window's own address space while WM_COPYDATA is active.
	var data copyData
	if windows.ReadProcessMemory(windows.CurrentProcess(), ptr, (*byte)(unsafe.Pointer(&data)), unsafe.Sizeof(data), nil) != nil || data.Size < 20 || data.Size > 4<<20 {
		return false
	}
	pending, ok := e.pending.Load(uint32(data.Tag))
	if !ok {
		return false
	}
	r := pending.(response)
	if sender != 0 && sender != uintptr(r.source) {
		return false
	}
	b := make([]byte, data.Size)
	if windows.ReadProcessMemory(windows.CurrentProcess(), data.Data, &b[0], uintptr(len(b)), nil) != nil {
		return false
	}
	select {
	case r.result <- b:
		return true
	default:
		return false
	}
}
func (e *Everything) Query(ctx context.Context, raw string, limit int) ([]search.Item, error) {
	h := everythingWindow()
	if h == 0 {
		return nil, errors.New("Everything 未运行")
	}
	return e.query(ctx, h, raw, limit)
}
func (e *Everything) query(ctx context.Context, h win.HWND, raw string, limit int) ([]search.Item, error) {
	q := search.Parse(raw)
	text := ""
	if q.Ext != "" {
		text = "ext:" + q.Ext + " "
	}
	if q.Text != "" {
		text += "\"" + strings.ReplaceAll(q.Text, "\"", "") + "\""
	}
	if len(text) > 2048 || strings.ContainsRune(text, 0) {
		return nil, errors.New("查询无效")
	}
	token := e.seq.Add(1)
	r := response{h, make(chan []byte, 1)}
	e.pending.Store(token, r)
	defer e.pending.Delete(token)
	limit = min(max(1, limit), 200)
	var b []byte
	for _, v := range []uint32{uint32(e.Reply), token, 4, 0, uint32(limit), requestFields, 1} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	for _, v := range utf16.Encode([]rune(text + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	var result uintptr
	data := struct {
		Tag  uintptr
		Size uint32
		Data *byte
	}{18, uint32(len(b)), &b[0]}
	ok, _, _ := user.NewProc("SendMessageTimeoutW").Call(uintptr(h), win.WM_COPYDATA, uintptr(e.Reply), uintptr(unsafe.Pointer(&data)), 2, 200, uintptr(unsafe.Pointer(&result)))
	if ok == 0 || result == 0 {
		return nil, errors.New("Everything 拒绝查询或超时")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case payload := <-r.result:
		return parseEverything(payload, limit)
	case <-time.After(350 * time.Millisecond):
		return nil, errors.New("Everything 未响应")
	}
}
func parseEverything(b []byte, limit int) ([]search.Item, error) {
	read := binary.LittleEndian.Uint32
	bad := errors.New("Everything IPC 数据无效")
	if len(b) < 20 || read(b[12:]) != requestFields {
		return nil, bad
	}
	n := int(read(b[4:]))
	if n > limit || len(b) < 20+n*8 {
		return nil, bad
	}
	found := make([]search.Item, 0, n)
	for j := 0; j < n; j++ {
		row := b[20+8*j:]
		off := int(read(row[4:]))
		if off < 20+n*8 || off+4 > len(b) {
			return nil, bad
		}
		size := int(read(b[off:]))
		start := off + 4
		end := start + size*2
		if size > 32767 || end+18 > len(b) || binary.LittleEndian.Uint16(b[end:]) != 0 {
			return nil, bad
		}
		units := make([]uint16, size)
		for k := range units {
			units[k] = binary.LittleEndian.Uint16(b[start+k*2:])
			if units[k] == 0 {
				return nil, bad
			}
		}
		path := string(utf16.Decode(units))
		if !Local(path) {
			continue
		}
		fileSize := int64(binary.LittleEndian.Uint64(b[end+2:]))
		modified := int64(binary.LittleEndian.Uint64(b[end+10:]))/10000000 - 11644473600
		item := search.File(path, read(row)&1 != 0, max(0, fileSize), modified)
		item.Source = "Everything"
		found = append(found, item)
	}
	return found, nil
}
