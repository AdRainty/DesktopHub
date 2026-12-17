package app

import (
	"desktophub/internal/config"
	"desktophub/internal/search"
	"encoding/json"
	"errors"
)

// Only this list can be called over the private child pipes.
func (h *Hub) dispatch(method string, args []json.RawMessage) (any, error) {
	invalid := errors.New("参数无效")
	decode := func(ptr ...any) bool {
		if len(args) != len(ptr) {
			return false
		}
		for i, p := range ptr {
			if string(args[i]) == "null" || json.Unmarshal(args[i], p) != nil {
				return false
			}
		}
		return true
	}
	api := h.Binding()
	var s, d, t string
	var n int
	switch method {
	case "State":
		return api.State(), nil
	case "History":
		return api.History(), nil
	case "PowerHistory":
		if len(args) != 0 {
			return nil, invalid
		}
		return h.db.PowerHistory()
	case "ShutdownHistory":
		if len(args) != 0 {
			return nil, invalid
		}
		return api.ShutdownHistory()
	case "Plugins", "InspectPlugin", "PluginAction":
		return h.pluginRequest(method, args)
	case "Shortcuts":
		return api.Shortcuts(), nil
	case "ShortcutMenu":
		if !decode(&s) || len(s) > 64 {
			return nil, invalid
		}
		return api.ShortcutMenu(s)
	case "ShortcutAction":
		if !decode(&s, &d) || len(s) > 64 || len(d) > 16 {
			return nil, invalid
		}
		return nil, api.ShortcutAction(s, d)
	case "ShortcutIcons":
		var ids []string
		if !decode(&ids) || len(ids) > 128 {
			return nil, invalid
		}
		return api.ShortcutIcons(ids), nil
	case "ClearUsage":
		return nil, api.ClearUsage()
	case "Quick":
		api.Quick()
		return nil, nil
	case "CaptureAction":
		if !decode(&s) {
			return nil, invalid
		}
		return nil, api.CaptureAction(s)
	case "CaptureOptions":
		var v config.Capture
		if !decode(&v) {
			return nil, invalid
		}
		return nil, api.CaptureOptions(v)
	case "Rescan":
		api.Rescan()
		return nil, nil
	case "Theme", "DeleteShortcut", "Open", "Hotkey", "FileQuery":
		if !decode(&s) {
			return nil, invalid
		}
		return nil, map[string]func(string) error{"Theme": api.Theme, "DeleteShortcut": api.DeleteShortcut, "Open": api.Open, "Hotkey": api.Hotkey, "FileQuery": api.FileQuery}[method](s)
	case "Startup", "WebsiteIcons":
		var v bool
		if !decode(&v) {
			return nil, invalid
		}
		if method == "WebsiteIcons" {
			return nil, api.WebsiteIcons(v)
		}
		return nil, api.Startup(v)
	case "Power":
		v := config.Power{ScrollInterval: config.DefaultScrollInterval}
		if !decode(&v) {
			return nil, invalid
		}
		return nil, api.Power(v)
	case "Schedule":
		var v config.Schedule
		if !decode(&v) {
			return nil, invalid
		}
		return nil, api.Schedule(v)
	case "Plan":
		if !decode(&s, &d, &t, &n) {
			return nil, invalid
		}
		return nil, api.Plan(s, d, t, n)
	case "Index":
		var v config.Index
		if !decode(&v, &s) {
			return nil, invalid
		}
		return nil, api.Index(v, s)
	case "SaveShortcut":
		var v search.Item
		if !decode(&v) {
			return nil, invalid
		}
		return nil, api.SaveShortcut(v)
	case "Transfer":
		if !decode(&s, &d) {
			return nil, invalid
		}
		return nil, api.Transfer(s, d)
	default:
		return nil, errors.New("未知界面操作")
	}
}
