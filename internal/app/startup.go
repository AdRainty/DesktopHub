package app

import (
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/search"
	"desktophub/internal/startup"
	"desktophub/internal/storage"
)

func (h *Hub) prepareDashboard() {
	h.loading = map[string]bool{
		"store": true, "power": true, "shortcuts": true, "index": true,
		"capture": true, "plugins": true, "autostart": !h.dry,
	}
	h.quick.catalog.Replace(search.Commands(), map[string]search.Usage{})
}

// Never wait for a worker in a shell callback or the panel RPC loop:
// that worker may itself need the window thread.
func (h *Hub) pending(feature string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.loading[feature]
}

func (h *Hub) loaded(feature string) {
	h.mu.Lock()
	delete(h.loading, feature)
	h.mu.Unlock()
	h.panel.Refresh()
}

func (h *Hub) background(feature, name string, run func() error) {
	h.wg.Go(func() {
		if h.ctx.Err() != nil {
			return
		}
		// Optional modules report their own degraded state. A failure must
		// not leave the page permanently marked as loading.
		startup.Measure(name, run)
		h.loaded(feature)
	})
}

func (h *Hub) openStore() error {
	if err := startup.Measure("主数据库", func() error {
		var err error
		h.db, err = storage.Open(h.root)
		return err
	}); err != nil {
		return err
	}
	return startup.Measure("关机计划与授权", h.initPower)
}

// The owner runs this only after the launcher is live and the foreground
// panel has been launched. Neither UI runs on this goroutine.
func (h *Hub) startServices() error {
	h.mu.Lock()
	cfg := h.cfg
	h.mu.Unlock()
	if !h.dry {
		h.background("autostart", "登录启动", func() error {
			enabled, err := platform.Startup(h.portable, nil)
			h.mu.Lock()
			h.autostart = enabled
			h.mu.Unlock()
			return err
		})
	}
	h.background("capture", "截图与录屏", func() error { return h.startCapture(cfg.Capture) })
	h.background("plugins", "插件市场与恢复", h.startPlugins)
	if err := h.openStore(); err != nil {
		return err
	}
	if h.ctx.Err() != nil {
		return nil
	}
	h.loaded("store")
	h.background("power", "定时关机与会话保活", func() error { return h.startPower(cfg.Power) })
	h.background("index", "文件索引初始化", func() error {
		h.files.index.DB = h.db.DB
		err := h.applyIndex(cfg.Index, false)
		if err != nil {
			h.db.Record("索引失败", err.Error())
		}
		h.quick.catalog.SetFiles(&h.files.engine)
		h.refreshLauncher()
		return err
	})
	h.background("shortcuts", "常用项与快捷方式", h.loadShortcuts)
	h.db.Record("程序启动", "Windows amd64")
	return nil
}
