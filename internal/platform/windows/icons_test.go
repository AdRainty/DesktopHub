package platform

import (
	"context"
	"desktophub/internal/favicon"
	"desktophub/internal/search"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lxn/win"
)

func TestIconSelection(t *testing.T) {
	web := search.New("Assistant", "https://example.org/private?user=test", "网址", "自定义")
	if itemIcon(web).path != "https://example.org/favicon.ico" {
		t.Fatal("website origin")
	}
	web.Icon = "https://assets.example.org/square.png"
	if itemIcon(web).path != web.Icon || ValidateIcon(web) != nil {
		t.Fatal("custom image link")
	}
	web.Icon = "https://user:pass@example.org/icon"
	if itemIcon(web).path != "" || ValidateIcon(web) == nil {
		t.Fatal("accepted credentials in icon")
	}
	if Validate(web) != nil {
		t.Fatal("a broken icon blocked a valid bookmark")
	}
	web.Icon = ""
	web.Source = "本机索引"
	if itemIcon(web).path != "" {
		t.Fatal("not a saved URL")
	}
	for _, v := range []search.Item{
		search.File("C:\\data\\chat", true, 0, 1),
		search.File("C:\\data\\sample.ico", false, 12, 3),
		search.New("App", appsPrefix+"Demo.Test!App", "应用", "应用列表"),
	} {
		if itemIcon(v).path != v.Target {
			t.Error("lost real location", v.Target)
		}
		if v.Kind == "文件夹" && strings.Contains(detail(v), "KiB") {
			t.Error("folder size")
		}
		v.Icon = "自定"
		if itemIcon(v).path != "" {
			t.Error("text override ignored")
		}
		v.Icon = "C:\\data\\custom.png"
		if itemIcon(v).path != v.Icon {
			t.Error("manual file ignored")
		}
	}
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	im.Set(0, 0, color.White)
	if iconPlate(im) != "dark" {
		t.Fatal("invisible white icon")
	}
	im.Set(0, 0, color.Black)
	if iconPlate(im) != "light" {
		t.Fatal("invisible black icon")
	}
}

func TestIconQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := newIcons(ctx, t.TempDir(), false, nil)
	defer c.close()
	for i := 0; i < 300; i++ {
		v := search.New("site", "https://example.org/", "网址", "自定义")
		v.Icon = "https://example.org/" + string(rune(20000+i)) + ".png"
		c.View(v)
		c.View(v)
		if i%20 == 0 {
			c.SetOnline(false)
		}
	}
	c.mu.Lock()
	if len(c.entries) > iconLimit {
		t.Error("cache grew without bound")
	}
	c.mu.Unlock()
	c.SetOnline(true)
	c.mu.Lock()
	if len(c.entries) != 0 {
		t.Error("stale icon jobs after mode change")
	}
	c.mu.Unlock()
}

type iconList []search.Item

func (rows iconList) Search(context.Context, string, int) []search.Item { return rows }

// Opt-in, takes a picture of our own launcher only. Use installed app IDs
// supplied by the tester. No search history, desktop pixels or user files.
func TestLauncherIconWindow(t *testing.T) {
	dir, app := os.Getenv("HUB_ICON_TEST"), os.Getenv("HUB_TEST_APP_ID")
	if dir == "" || app == "" {
		t.Skip("opt-in shell application fixture")
	}
	cache := filepath.Join(dir, "site-icons")
	folder := filepath.Join(dir, "ChatGPT")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	text := filepath.Join(folder, "ChatGPT.txt")
	if err := os.WriteFile(text, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	web := search.New("ChatGPT Web", "https://chatgpt.com/", "网址", "自定义")
	rows := iconList{
		search.New("ChatGPT", appsPrefix+app, "应用", "应用列表"),
		web,
		search.File(folder, true, 0, 0),
		search.File(text, false, 4, 0),
	}
	s := &Shell{Name: "DesktopHub_TestIconWindow", Menu: func() []Action { return nil }, Action: func(string) {}}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	l := &Launcher{Shell: s, Search: rows, Theme: "light", Ctx: t.Context(), IconDir: cache}
	call := func(fn func() error) {
		if err := s.Call(fn); err != nil {
			t.Fatal(err)
		}
	}
	call(l.Init)
	defer s.Call(func() error { l.Close(); return nil })
	call(func() error { l.Show("C"); return nil })
	wait := func(item search.Item) IconView {
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			if v := l.Icons.View(item); strings.HasPrefix(v.Data, "data:image/png;base64,") {
				return v
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("missing image for %q (%s)", item.Name, item.Kind)
		return IconView{}
	}
	snap := func(name string) {
		time.Sleep(150 * time.Millisecond)
		call(func() error {
			if !win.IsWindowVisible(l.hwnd) || len(l.items) != len(rows) {
				t.Error("launcher hidden or not ready")
				return nil
			}
			l.choose(2)
			win.UpdateWindow(l.hwnd)
			win.UpdateWindow(l.edit)
			return snapshot(l.hwnd, filepath.Join(dir, name+".png"))
		})
	}
	a, folderIcon, fileIcon := wait(rows[0]), wait(rows[2]), wait(rows[3])
	if a.Data == folderIcon.Data || fileIcon.Data == folderIcon.Data {
		t.Fatal("incorrect icon reuse")
	}
	if l.Icons.View(web).Data != "" {
		t.Fatal("expected offline globe")
	}
	snap("launcher-icons")
	if override := os.Getenv("HUB_PUBLIC_ICON"); override != "" {
		web.Icon = override
		if !strings.HasPrefix(override, "https://chatgpt.com/") || favicon.Load(t.Context(), cache, itemIcon(web).path, true) == nil {
			t.Fatal("invalid public test icon")
		}
		// Cache is offline. The explicit URL must now render from disk.
		call(func() error { l.items[1] = web; l.repaint(); return nil })
		_ = wait(web)
		snap("launcher-custom")
		call(func() error { l.Theme = "dark"; l.setStyle(l.dpi); l.repaint(); return nil })
		snap("launcher-dark")
	}
}
