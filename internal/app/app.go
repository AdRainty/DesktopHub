package app

import (
	"context"
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/storage"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"log/slog"
	"path/filepath"
	"sync"
)

type Hub struct {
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
	h := &Hub{root: root, path: filepath.Join(root, "settings.json"), dry: dry, portable: portable}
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
	return h, nil
}
func (h *Hub) Start(ctx context.Context) {
	h.ctx, h.cancel = context.WithCancel(ctx)
	if e := h.shell.Start(); e != nil {
		platform.Alert(e.Error())
		runtime.Quit(ctx)
		return
	}
	h.db.Record("程序启动", "Windows amd64")
	h.bus.On("config", func(any) { runtime.EventsEmit(h.ctx, "refresh") })
}
func (h *Hub) Stop(context.Context) {
	if h.cancel != nil {
		h.cancel()
		h.shell.Close()
	}
	h.db.Close()
}
func (h *Hub) menu() []platform.Action {
	return []platform.Action{{Title: "打开 Desktop Hub", ID: "home"}, {Title: "通用设置", ID: "settings"}, {Title: "退出", ID: "quit"}}
}
func (h *Hub) action(id string) {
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
	defer h.mu.Unlock()
	return map[string]any{"cfg": h.cfg, "root": h.root, "dry": h.dry, "portable": h.portable, "warning": h.warning, "memory": platform.WorkingSet()}
}
func (a *API) History() []storage.Entry { return a.h.db.History() }
func (a *API) Ready()                   { slog.Info("界面已就绪") }
