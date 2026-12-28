package app

import (
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/plugins"
	"desktophub/internal/startup"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func (h *Hub) startPlugins() error {
	done := startup.Begin("插件数据库")
	m, err := plugins.Open(h.root, h.panel.PluginsChanged)
	done(err)
	if err != nil {
		return err
	}
	h.mu.Lock()
	theme := h.cfg.Theme
	h.mu.Unlock()
	m.SetTheme(theme)
	if h.ctx.Err() == nil {
		done := startup.Begin("恢复已启用插件")
		m.Resume()
		done(nil)
	}
	h.mu.Lock()
	if h.cfg.Theme != theme {
		m.SetTheme(h.cfg.Theme)
	}
	h.plugins = m
	h.mu.Unlock()
	return nil
}

func (h *Hub) pluginRequest(method string, args []json.RawMessage) (any, error) {
	m := h.plugins
	if m == nil {
		return nil, errors.New("插件数据不可用，请检查数据目录和诊断日志")
	}
	var op, value string
	switch method {
	case "Plugins":
		if len(args) == 0 {
			return m.List(), nil
		}
	case "InspectPlugin":
		if len(args) != 1 || json.Unmarshal(args[0], &value) != nil || !platform.SafeRoot(value) {
			return nil, errors.New("请选择本机插件包或文件夹，不支持网络路径和链接")
		}
		if info, err := os.Lstat(value); err == nil && info.IsDir() {
			for _, name := range []string{"manifest.json", "index.html"} {
				if !platform.SafeEntry(filepath.Join(value, name), true) {
					return nil, errors.New("请提供本机普通文件 " + name)
				}
			}
		}
		return m.Inspect(value)
	case "PluginAction":
		if len(args) == 2 && json.Unmarshal(args[0], &op) == nil && json.Unmarshal(args[1], &value) == nil {
			if err := m.Action(op, value); err != nil {
				return nil, err
			}
			return m.List(), nil
		}
	}
	return nil, errors.New("插件操作参数无效")
}
