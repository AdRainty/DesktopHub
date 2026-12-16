package app

import (
	"desktophub/internal/config"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/search/nativeindex"
	"desktophub/internal/search/provider"
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type fileService struct {
	engine provider.Files
	index  nativeindex.Index
	ipc    platform.Everything
}

func (h *Hub) startIndex() {
	f := &h.files
	f.ipc.Reply = h.shell.Handle
	f.index.DB = h.db.DB
	f.index.Data = h.root
	f.index.Notify = func() {
		if h.ctx.Err() == nil {
			h.bus.Publish("index", nil)
		}
	}
	h.bus.On("index", func(any) { runtime.EventsEmit(h.ctx, "refresh") })
	f.engine.Native = &f.index
	f.engine.Everything = &f.ipc
	h.quick.catalog.Files = &f.engine
	if e := h.applyIndex(h.cfg.Index, false); e != nil {
		h.db.Record("索引失败", e.Error())
	}
}
func (h *Hub) applyIndex(c config.Index, rebuild bool) error {
	h.files.engine.Set(c.Backend)
	if h.dry && len(c.Roots) == 0 {
		root := filepath.Join(filepath.Dir(h.root), "simulation-files")
		if e := os.MkdirAll(root, 0700); e != nil {
			return e
		}
		c.Roots = []string{root}
	}
	return h.files.index.Start(h.ctx, c, rebuild)
}
func (a *API) Index(c config.Index, action string) error {
	h := a.h
	h.mu.Lock()
	defer h.mu.Unlock()
	switch action {
	case "pause":
		c = h.cfg.Index
		c.Paused = true
	case "resume", "rebuild":
		c = h.cfg.Index
		c.Paused = false
	case "save":
		if len(c.Roots) > 64 {
			return errors.New("最多 64 个根目录")
		}
		for _, p := range c.Roots {
			if !platform.SafeRoot(p) {
				return errors.New("目录不可用，禁止网络共享和重解析点")
			}
			if f, e := os.Stat(p); e != nil || !f.IsDir() {
				return errors.New("请选择有效的目录")
			}
		}
	default:
		return errors.New("未知索引操作")
	}
	old := h.cfg.Index
	reset := action == "rebuild" || !reflect.DeepEqual(old.Roots, c.Roots) || !reflect.DeepEqual(old.Exclude, c.Exclude) || !reflect.DeepEqual(old.Extensions, c.Extensions) || old.Hidden != c.Hidden
	v := h.cfg
	v.Index = c
	if err := h.save(v); err != nil {
		return err
	}
	if err := h.applyIndex(c, reset); err != nil {
		return err
	}
	h.db.Record("索引配置", action+" · "+c.Backend)
	return nil
}
func (h *Hub) indexState() map[string]any {
	f := &h.files
	name, reason := f.engine.Active()
	return map[string]any{"active": name, "reason": reason, "status": f.index.Status()}
}
func (a *API) FileQuery(q string) error {
	if strings.ContainsAny(q, "\x00\n\r") || len(q) > 1024 {
		return errors.New("查询过长或无效")
	}
	h := a.h
	h.shell.Do(func() { h.quick.window.Show("file " + q) })
	return nil
}
