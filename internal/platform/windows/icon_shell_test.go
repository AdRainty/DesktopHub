package platform

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/go-ole/go-ole"
	"github.com/lxn/win"
)

func TestShellIcons(t *testing.T) {
	root := os.Getenv("HUB_ICON_TEST")
	if root == "" {
		t.Skip("opt-in Windows shell icon test")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := initSTA(); err != nil {
		t.Fatal(err)
	}
	defer ole.CoUninitialize()
	examples := map[string][2]string{
		"folder": {"文件夹", root},
		"exe":    {"应用", filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")},
		"text":   {"文件", filepath.Join(root, "sample.txt")},
	}
	if err := os.WriteFile(examples["text"][1], []byte("Desktop Hub"), 0600); err != nil {
		t.Fatal(err)
	}
	if id := os.Getenv("HUB_TEST_APP_ID"); id != "" {
		examples["app"] = [2]string{"应用", appsPrefix + id}
	}
	for label, args := range examples {
		h := shellIcon(args[1], args[0])
		if h == 0 {
			t.Error("no icon for", label)
			continue
		}
		pix := iconPixels(h, 48)
		win.DestroyIcon(h)
		if pix == nil {
			t.Error("empty icon for", label)
			continue
		}
		f, err := os.Create(filepath.Join(root, label+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, pix); err != nil {
			t.Error(err)
		}
		f.Close()
	}
}
