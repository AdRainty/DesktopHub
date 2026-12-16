package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"golang.org/x/sys/windows"
	"path/filepath"
	"strings"
)

func DefaultRoots() []string {
	var paths []string
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_Documents, windows.FOLDERID_Downloads} {
		if p := Folder(id); p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}
func SafeEntry(path string, hidden bool) bool {
	a, e := windows.GetFileAttributes(str(path))
	return e == nil && a&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 && (hidden || a&windows.FILE_ATTRIBUTE_HIDDEN == 0)
}
func SafeRoot(p string) bool {
	if !Local(p) {
		return false
	}
	for p = filepath.Clean(p); ; p = filepath.Dir(p) {
		if !SafeEntry(p, true) {
			return false
		}
		if filepath.Dir(p) == p {
			return true
		}
	}
}

// Watch uses one directory handle per root. Each outstanding read is drained before closing.
func Watch(ctx context.Context, root string, send func(string)) error {
	h, e := windows.CreateFile(str(root), windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	ready, e := windows.CreateEvent(nil, 1, 0, nil)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(ready)
	stop, e := windows.CreateEvent(nil, 1, 0, nil)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(stop)
	done := make(chan struct{})
	cancel := context.AfterFunc(ctx, func() { windows.SetEvent(stop); close(done) })
	defer func() {
		if !cancel() {
			<-done
		}
	}()
	buf := make([]byte, 64*1024)
	for ctx.Err() == nil {
		ov := windows.Overlapped{HEvent: ready}
		windows.ResetEvent(ready)
		e = windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, 0x1f, nil, &ov, 0)
		if e != nil && e != windows.ERROR_IO_PENDING {
			return e
		}
		n, err := windows.WaitForMultipleObjects([]windows.Handle{stop, ready}, false, windows.INFINITE)
		var count uint32
		if err != nil || n == 0 {
			windows.CancelIoEx(h, &ov)
			windows.GetOverlappedResult(h, &ov, &count, true)
			return err
		}
		if e = windows.GetOverlappedResult(h, &ov, &count, true); e != nil {
			return e
		}
		if count == 0 {
			send("")
			continue
		}
		for data := buf[:count]; len(data) >= 12; {
			offset, length := binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[8:])
			if length > uint32(len(data)-12) || length%2 != 0 {
				return errors.New("目录事件损坏")
			}
			units := make([]uint16, length/2)
			for j := range units {
				units[j] = binary.LittleEndian.Uint16(data[12+j*2:])
			}
			name := windows.UTF16ToString(units)
			if filepath.IsLocal(name) && !strings.ContainsRune(name, ':') {
				send(filepath.Join(root, name))
			}
			if offset == 0 || offset >= uint32(len(data)) {
				break
			}
			data = data[offset:]
		}
	}
	return nil
}
