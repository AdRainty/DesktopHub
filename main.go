package main

import (
	"context"
	"desktophub/internal/app"
	"desktophub/internal/config"
	"desktophub/internal/panel"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/startup"
	"desktophub/internal/storage"
	"embed"
	"encoding/json"
	"flag"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

//go:embed all:frontend/dist
var assets embed.FS

var testReady func(context.Context, string, string)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--plugin-host" {
		if platform.RunPluginHost() != nil {
			os.Exit(1)
		}
		return
	}
	if e := run(); e != nil {
		platform.Alert(e.Error())
	}
}
func run() error {
	portable := flag.Bool("portable", false, "store under data")
	dry := flag.Bool("dry-run", false, "isolated simulation")
	smoke := flag.Duration("smoke", 0, "isolated simulation with automatic exit")
	background := flag.Bool("background", false, "start in tray")
	inventory := flag.Bool("inventory", false, "internal application catalog worker")
	child := flag.Bool("panel", false, "internal UI")
	flag.Parse()
	if *inventory {
		return json.NewEncoder(os.Stdout).Encode(platform.Discover(context.Background()))
	}
	if testReady != nil {
		*smoke = 75 * time.Second
	}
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
	if *child {
		client := &panel.Client{}
		slog.SetDefault(slog.New(slog.NewJSONHandler(&storage.Log{Path: filepath.Join(dir, "ui.log")}, nil)))
		domReady := startup.Begin("WebView2")
		return wails.Run(&options.App{EnableFraudulentWebsiteDetection: true, Title: "Desktop Hub", Width: 1060, Height: 738, MinWidth: 780, MinHeight: 560,
			AssetServer: &assetserver.Options{Assets: assets}, OnStartup: client.Start, Bind: []interface{}{client},
			OnDomReady: func(ctx context.Context) {
				domReady(nil)
				slog.Info("WebView2 就绪")
				if testReady != nil {
					testReady(ctx, dir, name)
				}
			},
			Windows: &windows.Options{WebviewUserDataPath: filepath.Join(dir, "WebView2"), WindowClassName: name + "Main"}})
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
	slog.Info("Desktop Hub 启动", "pid", os.Getpid(), "background", *background, "dry", *dry)
	h, e := app.New(dir, name, *dry, *portable)
	if e != nil {
		return e
	}
	ctx := context.Background()
	if *smoke > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *smoke)
		defer cancel()
	}
	return h.Run(ctx, *background, testReady != nil)
}
