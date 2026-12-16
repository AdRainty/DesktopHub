package platform

import (
	"context"
	"desktophub/internal/search"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

func Local(path string) bool {
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || strings.ContainsAny(path[2:], ":\x00\r\n") {
		return false
	}
	t := windows.GetDriveType(str(path[:2] + "\\"))
	return t == windows.DRIVE_FIXED || t == windows.DRIVE_REMOVABLE || t == windows.DRIVE_RAMDISK
}
func Folder(id *windows.KNOWNFOLDERID) string {
	p, e := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY)
	if e != nil || !Local(p) {
		return ""
	}
	return p
}
func RegistryString(k registry.Key, name string) string {
	v, _, e := k.GetStringValue(name)
	if e != nil {
		return ""
	}
	if strings.Contains(v, "%") {
		if ex, err := registry.ExpandString(v); err == nil {
			v = ex
		}
	}
	return strings.TrimSpace(v)
}

var suffix = regexp.MustCompile(`,\s*-?\d+$`)
var uninstall = regexp.MustCompile(`(?i)(unins\d*|uninstall(er)?|卸载|移除|setup|update|installer|msiexec)(\.exe|\.lnk)?$`)

func exePath(raw string) string {
	p := strings.Trim(strings.TrimSpace(suffix.ReplaceAllString(raw, "")), "\"")
	if !Local(p) || !strings.EqualFold(filepath.Ext(p), ".exe") || uninstall.MatchString(filepath.Base(p)) {
		return ""
	}
	if f, e := os.Stat(p); e != nil || f.IsDir() {
		return ""
	}
	return filepath.Clean(p)
}

type Inventory struct {
	Apps                                  []search.Item
	Registered, Paths, Links, Store, Only int
}

func Discover(ctx context.Context) Inventory {
	out := Inventory{Apps: []search.Item{}}
	seen := map[string]int{}
	names := map[string]int{}
	var records []search.Item
	add := func(v search.Item) {
		if v.Name == "" || strings.ContainsRune(v.Name, 0) {
			return
		}
		name := strings.ToLower(v.Name)
		if idx, ok := seen[v.ID]; ok {
			if !strings.EqualFold(out.Apps[idx].Name, v.Name) {
				out.Apps[idx].Keywords += " " + v.Name
			}
			names[name] = idx
			return
		}
		if idx, ok := names[name]; ok && v.Kind == "仅登记" {
			out.Apps[idx].Keywords += " " + v.Name
			return
		}
		seen[v.ID] = len(out.Apps)
		names[name] = len(out.Apps)
		out.Apps = append(out.Apps, v)
		if v.Kind == "仅登记" {
			out.Only++
		}
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_CommonPrograms, windows.FOLDERID_Desktop, windows.FOLDERID_PublicDesktop} {
		root := Folder(id)
		if root == "" {
			continue
		}
		desktop := id == windows.FOLDERID_Desktop || id == windows.FOLDERID_PublicDesktop
		filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if e != nil {
				return nil
			}
			if d.IsDir() {
				if path != root && (desktop || Reparse(path)) {
					return fs.SkipDir
				}
				return nil
			}
			ext := filepath.Ext(path)
			if !strings.EqualFold(ext, ".lnk") && !strings.EqualFold(ext, ".exe") {
				return nil
			}
			name := strings.TrimSuffix(d.Name(), ext)
			if uninstall.MatchString(name) {
				return nil
			}
			src := "开始菜单"
			if desktop {
				src = "桌面"
			}
			out.Links++
			add(search.New(name, path, "应用", src))
			return nil
		})
	}
	for _, hive := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			for _, base := range []string{"App Paths", "Uninstall"} {
				k, err := registry.OpenKey(hive, `SOFTWARE\Microsoft\Windows\CurrentVersion\`+base, registry.ENUMERATE_SUB_KEYS|view)
				if err != nil {
					continue
				}
				subs, _ := k.ReadSubKeyNames(-1)
				for _, sub := range subs {
					if ctx.Err() != nil {
						break
					}
					child, e := registry.OpenKey(k, sub, registry.QUERY_VALUE|view)
					if e != nil {
						continue
					}
					if base == "App Paths" {
						if p := exePath(RegistryString(child, "")); p != "" {
							out.Paths++
							add(search.New(strings.TrimSuffix(sub, filepath.Ext(sub)), p, "应用", "App Paths"))
						}
					} else {
						name := RegistryString(child, "DisplayName")
						component, _, _ := child.GetIntegerValue("SystemComponent")
						if name != "" && component != 1 {
							out.Registered++
							path := exePath(RegistryString(child, "DisplayIcon"))
							if path == "" {
								dir := strings.Trim(RegistryString(child, "InstallLocation"), "\"")
								if Local(dir) && filepath.Base(name) == name {
									path = exePath(filepath.Join(dir, name+".exe"))
								}
							}
							if path != "" {
								records = append(records, search.New(name, path, "应用", "注册表"))
							} else {
								records = append(records, search.New(name, name, "仅登记", "注册表"))
							}
						}
					}
					child.Close()
				}
				k.Close()
			}
		}
	}
	storeApps(ctx, func(name, target string) { out.Store++; add(search.New(name, target, "应用", "应用列表")) })
	for _, v := range records {
		if v.Kind == "应用" {
			add(v)
		}
	}
	for _, v := range records {
		if v.Kind == "仅登记" {
			add(v)
		}
	}
	return out
}
func Reparse(p string) bool {
	a, e := windows.GetFileAttributes(str(p))
	return e != nil || a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

var appID = regexp.MustCompile(`^[a-zA-Z0-9._-]+![a-zA-Z0-9._-]+$`)

// CoInitializeEx returns S_FALSE (1) on a thread already initialized for STA.
// go-ole wraps this success code in OleError; it still requires CoUninitialize.
func initSTA() error {
	e := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED)
	if code, ok := e.(*ole.OleError); ok && code.Code() == 1 {
		return nil
	}
	return e
}
func storeApps(ctx context.Context, add func(string, string)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := initSTA(); err != nil {
		slog.Warn("com", "err", err)
		return
	}
	defer ole.CoUninitialize()
	obj, e := oleutil.CreateObject("Shell.Application")
	if e != nil {
		slog.Warn("apps", "err", e)
		return
	}
	defer obj.Release()
	shell, e := obj.QueryInterface(ole.IID_IDispatch)
	if e != nil {
		slog.Warn("apps", "err", e)
		return
	}
	defer shell.Release()
	folder, e := oleutil.CallMethod(shell, "NameSpace", "shell:AppsFolder")
	if e != nil || folder.ToIDispatch() == nil {
		slog.Warn("folder", "err", e)
		return
	}
	defer folder.Clear()
	items, e := oleutil.CallMethod(folder.ToIDispatch(), "Items")
	if e != nil || items.ToIDispatch() == nil {
		slog.Warn("items", "err", e)
		return
	}
	defer items.Clear()
	count, e := oleutil.GetProperty(items.ToIDispatch(), "Count")
	if e != nil {
		slog.Warn("apps", "err", e)
		return
	}
	defer count.Clear()
	slog.Debug("AppsFolder", "count", count.Val)
	consume := func(v *ole.VARIANT) error {
		defer v.Clear()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		item := v.ToIDispatch()
		if item == nil {
			return nil
		}
		path, e := oleutil.GetProperty(item, "Path")
		if e != nil {
			return nil
		}
		defer path.Clear()
		id := path.ToString()
		if !appID.MatchString(id) {
			return nil
		}
		name, e := oleutil.GetProperty(item, "Name")
		if e == nil {
			defer name.Clear()
			add(name.ToString(), "shell:AppsFolder\\"+id)
		}
		return nil
	}
	for i := 0; i < int(count.Val) && ctx.Err() == nil; i++ {
		v, err := oleutil.CallMethod(items.ToIDispatch(), "Item", i)
		if err != nil && i == 0 {
			slog.Warn("item", "err", err)
		}
		if err == nil {
			consume(v)
		}
	}
}
