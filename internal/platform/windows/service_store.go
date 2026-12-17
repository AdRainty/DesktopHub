package platform

import (
	"desktophub/internal/config"
	"desktophub/internal/connection"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Encrypt only the approved account settings, never request or response bodies.
type serviceStore struct{ root string }

func (s serviceStore) path() string { return filepath.Join(s.root, connection.SnapshotFile) }

func protectService(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 128<<10 {
		return nil, errors.New("插件数据大小无效")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	native := unsafe.Slice(out.Data, int(out.Size))
	defer clear(native)
	return append([]byte(nil), native...), nil
}

func (s serviceStore) Load() (connection.Data, error) {
	var d connection.Data
	sealed, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	raw, err := protectService(sealed, false)
	if err != nil {
		return d, err
	}
	defer clear(raw)
	err = json.Unmarshal(raw, &d)
	return d, err
}

func (s serviceStore) Save(d connection.Data) error {
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	if !d.Config.Remember {
		d.Token = ""
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed, err := protectService(raw, true)
	if err != nil {
		return err
	}
	if len(sealed) > 128<<10 {
		return errors.New("插件本地数据过大")
	}
	return config.Atomic(s.path(), sealed)
}
