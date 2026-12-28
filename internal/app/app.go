package app

import (
	"context"
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"desktophub/internal/keepalive"
	"desktophub/internal/panel"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/plugins"
	"desktophub/internal/scheduler"
	"desktophub/internal/startup"
	"desktophub/internal/storage"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Hub struct {
	panel               panel.Owner
	autostart           bool
	files               fileService
	launcherReady       chan struct{}
	loading             map[string]bool
	resetConsent        bool
	quick               shortcuts
	screen              platform.ScreenTools
	plugins             *plugins.Manager
	planner             *scheduler.Engine
	power               *keepalive.Controller
	changed             chan struct{}
	wg                  sync.WaitGroup
	mu                  sync.Mutex // settings, loading flags, plugin publication
	powerMu             sync.Mutex // planner and keepalive; acquire after mu if both are needed
	ctx                 context.Context
	cancel              context.CancelFunc
	root, path, warning string
	dry, portable       bool
	cfg                 config.Settings
	db                  *storage.DB
	bus                 eventbus.Bus
	shell               *platform.Shell
}
type API struct{ h *Hub }

func (h *Hub) Binding() *API { return &API{h} }
func New(root, name string, dry, portable bool) (*Hub, error) {
	h := &Hub{launcherReady: make(chan struct{}), root: root, path: filepath.Join(root, "settings.json"), dry: dry, portable: portable}
	var err error
	done := startup.Begin("配置")
	_, settingsErr := os.Stat(h.path)
	h.cfg, h.warning, err = config.Load(h.path)
	done(err)
	if err != nil {
		return nil, err
	}
	h.resetConsent = !dry && (h.warning != "" || settingsErr != nil)
	h.panel.Dispatch = h.dispatch
	if dry {
		h.panel.Args = append(h.panel.Args, "--dry-run")
	}
	if portable {
		h.panel.Args = append(h.panel.Args, "--portable")
	}
	h.shell = &platform.Shell{Name: name, Menu: h.menu, Action: h.action, Message: h.message}
	h.changed = make(chan struct{}, 1)
	h.power = &keepalive.Controller{Bus: &h.bus, Driver: platform.Power{Dry: dry}}
	h.power.Connect()
	return h, nil
}
func (h *Hub) Run(ctx context.Context, background, exitWithUI bool) error {
	defer h.Stop()
	h.panel.OnExit = func(err error) {
		if err != nil && !h.pending("store") {
			h.db.Record("界面已退出", err.Error())
		} else if err != nil {
			slog.Warn("界面已退出", "err", err)
		}
		if exitWithUI {
			h.cancel()
		}
	}
	if err := h.start(ctx); err != nil {
		return err
	}
	if !background {
		if e := h.panel.Show("home"); e != nil {
			return e
		}
	}
	if err := h.startServices(); err != nil {
		return err
	}
	<-h.ctx.Done()
	return nil
}
func (h *Hub) start(ctx context.Context) error {
	defer close(h.launcherReady)
	h.ctx, h.cancel = context.WithCancel(ctx)
	h.prepareDashboard()
	if e := startup.Measure("系统托盘", h.shell.Start); e != nil {
		return e
	}
	h.bus.On("config", func(any) { h.panel.Refresh() })
	h.bus.On("shutdown", func(any) { h.shell.Do(h.screen.Interrupt) })
	h.prepareIndex()
	h.startLauncher()
	return nil
}
func (h *Hub) Stop() {
	if h.cancel != nil {
		h.cancel()
		h.panel.Close()
		// No worker may publish a plugin manager, register a hotkey or
		// start a watcher after its owner has been closed.
		h.wg.Wait()
		if h.plugins != nil {
			h.plugins.Close()
		}
		h.shell.Call(func() error { h.screen.Close(); return nil })
		h.screen.Wait()
		h.files.index.Close()
		platform.SessionEvents(h.shell.Handle, false)
		h.powerMu.Lock()
		h.power.Stop("退出")
		h.powerMu.Unlock()
		if h.quick.window != nil {
			h.shell.Call(func() error { h.quick.window.Close(); return nil })
		}
		h.shell.Close()
	}
	if h.db != nil {
		h.db.Close()
	}
}
func (h *Hub) menu() []platform.Action {
	items := []platform.Action{{Title: "快速访问", ID: "quick"}, {Title: "打开 Desktop Hub", ID: "home"}}
	if !h.pending("capture") {
		items = append(items, h.captureMenu()...)
	}
	if !h.pending("power") {
		items = append(items, h.powerMenu()...)
	}
	items = append(items, platform.Action{Title: "文件索引", ID: "index"}, platform.Action{Title: "插件市场", ID: "plugins"})
	return append(items, platform.Action{Title: "通用设置", ID: "settings"}, platform.Action{Title: "退出", ID: "quit"})
}
func (h *Hub) action(id string) {
	<-h.launcherReady
	if h.ctx.Err() != nil {
		return
	}
	if id == "quick" {
		h.Binding().Quick()
		return
	}
	switch id {
	case "snip", "record", "pause", "stop", "cancel", "unpin":
		if err := h.Binding().CaptureAction(id); err != nil {
			platform.Alert(err.Error())
		}
		return
	}
	if id == "toggle" || id == "skip" || id == "delay" {
		var err error
		if id == "toggle" {
			h.mu.Lock()
			c := h.cfg.Power
			h.mu.Unlock()
			c.Enabled = !c.Enabled
			err = h.Binding().Power(c)
		} else {
			err = h.Binding().Plan(id, "", "", 15)
		}
		if err != nil {
			platform.Alert(err.Error())
		}
		return
	}
	if id == "quit" {
		h.cancel()
		return
	}
	if err := h.panel.Show(id); err != nil {
		platform.Alert(err.Error())
	}
}
func (h *Hub) save(c config.Settings) error {
	if err := config.Save(h.path, c); err != nil {
		return err
	}
	prev := h.cfg
	h.cfg = c
	if h.plugins != nil && prev.Theme != c.Theme {
		h.plugins.SetTheme(c.Theme)
	}
	if w := h.quick.window; w != nil {
		if w.Icons != nil && prev.WebsiteIcons != c.WebsiteIcons {
			w.Icons.SetOnline(c.WebsiteIcons)
		}
		if prev.Theme != c.Theme {
			h.shell.Do(func() { w.Theme = c.Theme })
		}
	}
	h.bus.Publish("config", c)
	return nil
}
func (a *API) Theme(v string) error {
	h := a.h
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cfg
	c.Theme = v
	return h.save(c)
}
func (a *API) State() map[string]any {
	h := a.h
	h.mu.Lock()
	loading, cfg, autostart, hotErr := maps.Clone(h.loading), h.cfg, h.autostart, h.quick.hotErr
	h.mu.Unlock()
	state := map[string]any{
		"loading": loading, "cfg": cfg, "root": h.root, "dry": h.dry, "portable": h.portable,
		"autostart": autostart, "warning": h.warning, "memory": platform.WorkingSet(), "idle": idle(),
		"capture": h.screen.Status(), "files": h.indexState(loading["index"]),
		"quick": h.quickState(hotErr, loading["shortcuts"]),
	}
	if loading["power"] {
		state["powerStats"] = keepalive.Stats{}
		state["power"] = "正在启动…"
		state["plan"] = scheduler.Snapshot{}
	} else {
		h.powerMu.Lock()
		state["plan"], state["power"], state["powerStats"] = h.planner.State(time.Now()), h.power.Status, h.power.Stats
		h.powerMu.Unlock()
	}
	return state
}
func idle() int {
	d, e := (platform.Power{}).Idle()
	if e != nil {
		return -1
	}
	return int(d.Seconds())
}
func (a *API) History() []storage.Entry { return a.h.db.History() }
