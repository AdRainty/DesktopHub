//go:build e2e

package main

import (
	"context"
	platform "desktophub/internal/platform/windows"
	_ "embed"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

//go:embed tests/webview.js
var checks string

//go:embed build/windows/hub.ico
var testSiteIcon []byte

func init() {
	testReady = func(ctx context.Context, root, name string) {
		dir := filepath.Dir(root)
		if err := os.WriteFile(filepath.Join(root, "test-site.ico"), testSiteIcon, 0600); err != nil {
			slog.Error("test icon", "error", err)
		}
		runtime.EventsOn(ctx, "test-report", func(data ...interface{}) {
			if len(data) == 0 {
				return
			}
			status, _ := data[0].(string)
			slog.Info("WebView2 test", "result", data)
			switch status {
			case "pass", "fail":
				runtime.Quit(ctx)
			case "file":
				os.WriteFile(filepath.Join(dir, "simulation-files", "本机测试.txt"), []byte("test"), 0600)
			case "page0", "page1", "page2", "page3", "page4", "page5", "page6", "page7", "page8", "capture-dark", "power-scroll", "power-log", "dark", "plugins-installed", "plugins-detail", "plugins-dark", "plugins-import", "plugins-narrow":
				if e := platform.Capture(name+"Main", filepath.Join(dir, status+".png")); e != nil {
					slog.Warn("capture", "error", e)
					runtime.EventsEmit(ctx, "snapshot-error", status)
					return
				}
				runtime.EventsEmit(ctx, "snapshot-saved", status)
			}
		})
		runtime.WindowShow(ctx)
		time.AfterFunc(600*time.Millisecond, func() { runtime.WindowExecJS(ctx, checks) })
	}
}
