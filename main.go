package main

import (
	"context"
	"desktophub/internal/app"
	"desktophub/internal/config"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/storage"
	"embed"
	"flag"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if e := run(); e != nil {
		platform.Alert(e.Error())
	}
}
func run() error {
	portable := flag.Bool("portable", false, "store under data")
	dry := flag.Bool("dry-run", false, "isolated simulation")
	smoke := flag.Duration("smoke", 0, "isolated simulation with automatic exit")
	flag.Parse()
	if *smoke > 0 {
		*dry = true
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "portable.flag")); err == nil {
		*portable = true
	}
	dir, e := config.Dir(*portable)
	if e != nil {
		return e
	}
	name := "DesktopHub_7F8A7C39"
	if *dry {
		dir = filepath.Join(filepath.Dir(exe), "simulation")
		name += "_Dry"
	}
	closeInstance, e := platform.Instance(name)
	if e != nil || closeInstance == nil {
		return e
	}
	defer closeInstance()
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(&storage.Log{Path: filepath.Join(dir, "hub.log")}, nil)))
	h, e := app.New(dir, name, *dry, *portable)
	if e != nil {
		return e
	}
	return wails.Run(&options.App{StartHidden: *smoke > 0, Title: "Desktop Hub", Width: 1060, Height: 738, MinWidth: 780, MinHeight: 560,
		AssetServer: &assetserver.Options{Assets: assets}, HideWindowOnClose: true, OnStartup: func(ctx context.Context) {
			h.Start(ctx)
			if *smoke > 0 {
				time.AfterFunc(*smoke, func() { runtime.Quit(ctx) })
			}
		}, OnShutdown: h.Stop, Bind: []interface{}{h.Binding()},
		OnDomReady: func(ctx context.Context) { slog.Info("WebView2 就绪") },
		Windows:    &windows.Options{WebviewUserDataPath: filepath.Join(dir, "WebView2"), WindowClassName: name + "Main"}})
}
