package app

import (
	"context"
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"desktophub/internal/keepalive"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/plugins"
	"desktophub/internal/scheduler"
	"desktophub/internal/storage"

	"desktophub/internal/panel"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Hub struct {
	panel               panel.Owner
	autostart           bool
	files               fileService
	ready               chan struct{}
	quick               shortcuts
	screen              platform.ScreenTools
	plugins             *plugins.Manager
	planner             *scheduler.Engine
	power               *keepalive.Controller
	changed             chan struct{}
	wg                  sync.WaitGroup
	mu                  sync.Mutex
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
	h := &Hub{ready: make(chan struct{}), root: root, path: filepath.Join(root, "settings.json"), dry: dry, portable: portable}
	var err error
	_, settingsErr := os.Stat(h.path)
	h.cfg, h.warning, err = config.Load(h.path)
	if err != nil {
		return nil, err
	}
	h.db, err = storage.Open(root)
	if err != nil {
		return nil, err
	}
	h.panel.Dispatch = h.dispatch
	if dry {
		h.panel.Args = append(h.panel.Args, "--dry-run")
	}
	if portable {
		h.panel.Args = append(h.panel.Args, "--portable")
	}
	h.shell = &platform.Shell{Name: name, Menu: h.menu, Action: h.action}
	h.changed = make(chan struct{}, 1)
	if err = h.initPower(); err != nil {
		h.db.Close()
		return nil, err
	}
	if !h.dry && (h.warning != "" || settingsErr != nil && h.planner.State(time.Now()).Authorized) {
		if err = h.planner.Authorize(false); err != nil {
			h.db.Close()
			return nil, err
		}
	}
	return h, nil
}
func (h *Hub) Run(ctx context.Context, background, exitWithUI bool) error {
	defer h.Stop()
	h.panel.OnExit = func(err error) {
		if err != nil {
			h.db.Record("界面已退出", err.Error())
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
	<-h.ctx.Done()
	return nil
}
func (h *Hub) start(ctx context.Context) error {
	defer close(h.ready)
	h.ctx, h.cancel = context.WithCancel(ctx)
	if e := h.shell.Start(); e != nil {
		return e
	}
	if !h.dry {
		enabled, err := platform.Startup(h.portable, nil)
		h.autostart = enabled
		if err != nil {
			h.db.Record("读取登录启动", err.Error())
		}
	}
	h.startIndex()
	h.startLauncher()
	h.startCapture()
	h.startPower()
	h.startPlugins()
	h.db.Record("程序启动", "Windows amd64")
	h.bus.On("config", func(any) { h.panel.Refresh() })
	return nil
}
func (h *Hub) Stop() {
	if h.cancel != nil {
		h.cancel()
		h.panel.Close()
		if h.plugins != nil {
			h.plugins.Close()
		}
		h.shell.Call(func() error { h.screen.Close(); return nil })
		h.screen.Wait()
		h.files.index.Close()
		h.wg.Wait()
		platform.SessionEvents(h.shell.Handle, false)
		h.mu.Lock()
		h.power.Stop("退出")
		h.mu.Unlock()
		if h.quick.window != nil {
			h.shell.Call(func() error { h.quick.window.Close(); return nil })
		}
		h.shell.Close()
	}
	h.db.Close()
}
func (h *Hub) menu() []platform.Action {
	items := []platform.Action{{Title: "快速访问", ID: "quick"}, {Title: "打开 Desktop Hub", ID: "home"}}
	items = append(items, h.captureMenu()...)
	items = append(items, h.powerMenu()...)
	items = append(items, platform.Action{Title: "文件索引", ID: "index"}, platform.Action{Title: "插件市场", ID: "plugins"})
	return append(items, platform.Action{Title: "通用设置", ID: "settings"}, platform.Action{Title: "退出", ID: "quit"})
}
func (h *Hub) action(id string) {
	<-h.ready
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
	<-a.h.ready
	h := a.h
	h.mu.Lock()
	defer h.mu.Unlock()
	return map[string]any{"capture": h.screen.Status(), "autostart": h.autostart, "files": h.indexState(), "quick": h.quickState(), "cfg": h.cfg, "root": h.root, "dry": h.dry, "portable": h.portable, "warning": h.warning, "memory": platform.WorkingSet(), "plan": h.planner.State(time.Now()), "power": h.power.Status, "powerStats": h.power.Stats, "idle": idle()}
}
func idle() int {
	d, e := (platform.Power{}).Idle()
	if e != nil {
		return -1
	}
	return int(d.Seconds())
}
func (a *API) History() []storage.Entry { return a.h.db.History() }
