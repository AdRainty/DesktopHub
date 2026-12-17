package app

import (
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/plugins"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func (h *Hub) startPlugins() {
	m, err := plugins.Open(h.root, h.panel.PluginsChanged)
	if err != nil {
		// A damaged plugin store must not take down the tray or the scheduler.
		h.db.Record("插件市场不可用", err.Error())
		return
	}
	h.plugins = m
	m.SetTheme(h.cfg.Theme)
	m.Resume()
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
