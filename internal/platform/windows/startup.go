package platform

import (
	"errors"
	"golang.org/x/sys/windows/registry"
	"os"
	"strings"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func Startup(portable bool, change *bool) (bool, error) {
	exe, e := os.Executable()
	if e != nil {
		return false, e
	}
	value := "\"" + exe + "\" --background"
	if portable {
		value += " --portable"
	}
	access := uint32(registry.QUERY_VALUE)
	if change != nil {
		access |= registry.SET_VALUE
	}
	key, e := registry.OpenKey(registry.CURRENT_USER, runKey, access)
	if errors.Is(e, registry.ErrNotExist) && change != nil && *change {
		key, _, e = registry.CreateKey(registry.CURRENT_USER, runKey, access)
	}
	if e != nil {
		return false, e
	}
	defer key.Close()
	current, _, e := key.GetStringValue("DesktopHub")
	if e != nil && !errors.Is(e, registry.ErrNotExist) {
		return false, e
	}
	if current != "" && !strings.EqualFold(current, value) {
		return false, errors.New("已有其他位置的 DesktopHub 启动项，未覆盖")
	}
	if change == nil || *change == (current != "") {
		return current != "", nil
	}
	if *change {
		return true, key.SetStringValue("DesktopHub", value)
	}
	return false, key.DeleteValue("DesktopHub")
}
