package app

import (
	"context"
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"desktophub/internal/keepalive"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/scheduler"
	"desktophub/internal/storage"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"log/slog"
	"path/filepath"
	"sync"
	"time"
)

type Hub struct {
	files               fileService
	ready               chan struct{}
	quick               shortcuts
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
	h.cfg, h.warning, err = config.Load(h.path)
	if err != nil {
		return nil, err
	}
	h.db, err = storage.Open(root)
	if err != nil {
		return nil, err
	}
	h.shell = &platform.Shell{Name: name, Menu: h.menu, Action: h.action}
	h.changed = make(chan struct{}, 1)
	if err = h.initPower(); err != nil {
		h.db.Close()
		return nil, err
	}
	return h, nil
}
func (h *Hub) Start(ctx context.Context) {
	defer close(h.ready)
	h.ctx, h.cancel = context.WithCancel(ctx)
	if e := h.shell.Start(); e != nil {
		platform.Alert(e.Error())
		runtime.Quit(ctx)
		return
	}
	h.startIndex()
	h.startLauncher()
	h.startPower()
	h.db.Record("程序启动", "Windows amd64")
	h.bus.On("config", func(any) { runtime.EventsEmit(h.ctx, "refresh") })
}
func (h *Hub) Stop(context.Context) {
	if h.cancel != nil {
		h.cancel()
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
	items = append(items, h.powerMenu()...)
	items = append(items, platform.Action{Title: "文件索引", ID: "index"})
	return append(items, platform.Action{Title: "通用设置", ID: "settings"}, platform.Action{Title: "退出", ID: "quit"})
}
func (h *Hub) action(id string) {
	if id == "quick" {
		h.Binding().Quick()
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
		runtime.Quit(h.ctx)
		return
	}
	runtime.WindowUnminimise(h.ctx)
	runtime.WindowShow(h.ctx)
	runtime.EventsEmit(h.ctx, "page", id)
}
func (h *Hub) save(c config.Settings) error {
	if err := config.Save(h.path, c); err != nil {
		return err
	}
	h.cfg = c
	h.shell.Do(func() { h.quick.window.Theme = c.Theme })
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
	return map[string]any{"files": h.indexState(), "quick": h.quickState(), "cfg": h.cfg, "root": h.root, "dry": h.dry, "portable": h.portable, "warning": h.warning, "memory": platform.WorkingSet(), "plan": h.planner.State(time.Now()), "power": h.power.Status, "idle": idle()}
}
func idle() int {
	d, e := (platform.Power{}).Idle()
	if e != nil {
		return -1
	}
	return int(d.Seconds())
}
func (a *API) History() []storage.Entry { return a.h.db.History() }
func (a *API) Ready()                   { slog.Info("界面已就绪") }
