package platform

import (
	"desktophub/internal/search"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only the executable is taken from registration. Never replay a registry
// command or pass a filename through cmd.exe, PowerShell or a PATH shim.
func codeCandidate(path string) string {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if !strings.EqualFold(filepath.Base(path), "Code.exe") {
		return ""
	}
	return exePath(path)
}

func codeExecutable() string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			key, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\Code.exe`, registry.QUERY_VALUE|view)
			if err != nil {
				continue
			}
			path := RegistryString(key, "")
			key.Close()
			if p := codeCandidate(path); p != "" {
				return p
			}
		}
	}
	for _, keyName := range []string{`Applications\Code.exe\shell\open\command`, `Directory\shell\VSCode\command`, `*\shell\VSCode\command`} {
		key, err := registry.OpenKey(registry.CLASSES_ROOT, keyName, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		cmd := RegistryString(key, "")
		key.Close()
		if parts, err := windows.DecomposeCommandLine(cmd); err == nil && len(parts) > 0 {
			if p := codeCandidate(parts[0]); p != "" {
				return p
			}
		}
	}
	for _, base := range []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if p := codeCandidate(filepath.Join(base, "Microsoft VS Code", "Code.exe")); p != "" {
			return p
		}
	}
	// A custom installation may expose only its bin directory on PATH.
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		dir = filepath.Clean(dir)
		if strings.EqualFold(filepath.Base(dir), "bin") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), "Microsoft VS Code") {
			if p := codeCandidate(filepath.Join(filepath.Dir(dir), "Code.exe")); p != "" {
				return p
			}
		}
	}
	return ""
}

var shOpenWithDialog = windows.NewLazySystemDLL("shell32.dll").NewProc("SHOpenWithDialog")

func systemOpenWith(target string) error {
	const oaifExec = 0x4
	info := struct {
		File, Class *uint16
		Flags       uint32
	}{File: str(target), Flags: oaifExec}
	hr, _, _ := shOpenWithDialog.Call(0, uintptr(unsafe.Pointer(&info)))
	switch uint32(hr) {
	case 0:
		return nil
	case 1, 0x800704c7, 0x80004004:
		return windows.ERROR_CANCELLED
	default:
		return fmt.Errorf("无法显示系统打开方式 (0x%08X)，可使用「选择其他程序」", uint32(hr))
	}
}

func pickExecutable() (string, error) {
	path := make([]uint16, 32768)
	filter := utf16.Encode([]rune("应用程序 (*.exe)\x00*.exe\x00\x00"))
	dialog := win.OPENFILENAME{
		LpstrTitle: str("选择用于打开此项目的程序"), LpstrFilter: &filter[0], NFilterIndex: 1,
		LpstrFile: &path[0], NMaxFile: uint32(len(path)),
		Flags: win.OFN_EXPLORER | win.OFN_FILEMUSTEXIST | win.OFN_PATHMUSTEXIST | win.OFN_NOCHANGEDIR | win.OFN_HIDEREADONLY | win.OFN_DONTADDTORECENT | win.OFN_NODEREFERENCELINKS,
	}
	dialog.LStructSize = uint32(unsafe.Sizeof(dialog))
	if !win.GetOpenFileName(&dialog) {
		if code := win.CommDlgExtendedError(); code != 0 {
			return "", fmt.Errorf("无法打开程序选择框 (0x%X)", code)
		}
		return "", windows.ERROR_CANCELLED
	}
	return windows.UTF16ToString(path), nil
}

type shortcutTools struct {
	code     func() string
	pick     func() (string, error)
	openWith func(string) error
	confirm  func(string) bool
	execute  func(verb, file, args, dir string) error
}

func LaunchAlternate(v search.Item, mode string) (bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := initSTA(); err != nil {
		return false, err
	}
	defer ole.CoUninitialize()
	tools := shortcutTools{code: codeExecutable, pick: pickExecutable, openWith: systemOpenWith, confirm: Confirm, execute: shellLaunch}
	err := tools.run(v, mode)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return false, nil
	}
	return err == nil, err
}

func (t shortcutTools) run(v search.Item, mode string) error {
	if err := Validate(v); err != nil {
		return err
	}
	switch mode {
	case "runas":
		if !applicationTarget(v) {
			return errors.New("仅支持本机程序和应用快捷方式以管理员身份运行")
		}
		message := "以管理员身份运行以下程序？\n\n" + v.Target
		if v.Args != "" {
			message += "\n参数  " + v.Args
		}
		if v.Dir != "" {
			message += "\n工作目录  " + v.Dir
		}
		if !t.confirm(message) {
			return windows.ERROR_CANCELLED
		}
		return t.execute("runas", v.Target, v.Args, v.Dir)
	case "openwith":
		if !openWithTarget(v) || v.Kind != "文件" {
			return errors.New("系统打开方式仅支持普通文件")
		}
		return t.openWith(v.Target)
	case "code", "pickapp":
		if !openWithTarget(v) {
			return errors.New("请选择本机文件或文件夹")
		}
		var program string
		if mode == "code" {
			program = t.code()
			if program == "" {
				return errors.New("找不到 VS Code，请使用「选择其他程序」")
			}
		} else {
			var err error
			program, err = t.pick()
			if err != nil {
				return err
			}
		}
		if !strings.EqualFold(filepath.Ext(program), ".exe") || !Local(program) {
			return errors.New("请选择本机的 EXE 应用程序")
		}
		if err := Validate(search.New("打开程序", program, "应用", "")); err != nil {
			return err
		}
		// The absolute file/folder path is exactly one argument. The selected
		// application receives no arguments from another shortcut.
		return t.execute("open", program, windows.EscapeArg(v.Target), "")
	default:
		return errors.New("不支持此打开方式")
	}
}
