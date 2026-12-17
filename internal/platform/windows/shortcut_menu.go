package platform

import (
	"desktophub/internal/search"
	"path/filepath"
	"strings"

	"github.com/lxn/win"
)

// Use the same cells for hovering, opening, and the context menu. Skip both
// margins and the unused cells on the last row of an expanded grid.
func (l *Launcher) itemAt(x, y int) int {
	idx := -1
	if l.query == "" {
		if x >= 10 && x < l.width-10 && y >= 82 && y < 82+88*l.rows {
			// Cell starts are rounded down in paint.
			col := ((x-9)*l.cols - 1) / (l.width - 20)
			idx = (l.offset+(y-82)/88)*l.cols + col
		}
	} else if x >= 8 && x < l.width-8 && y >= 58 && y < 58+54*l.rows {
		idx = l.offset + (y-58)/54
	}
	if idx < 0 || idx >= len(l.items) {
		return -1
	}
	return idx
}

func (l *Launcher) selectionPoint() win.POINT {
	x, y := 58, 58+54*(l.current-l.offset)+31
	if l.query == "" && l.cols > 0 {
		x = 10 + (2*(l.current%l.cols)+1)*(l.width-20)/(2*l.cols)
		y = 82 + 88*(l.current/l.cols-l.offset) + 48
	}
	pt := win.POINT{X: l.px(x), Y: l.px(y)}
	win.ClientToScreen(l.hwnd, &pt)
	return pt
}

func applicationTarget(v search.Item) bool {
	if v.Kind != "应用" && v.Kind != "文件" {
		return false
	}
	ext := filepath.Ext(v.Target)
	return (strings.EqualFold(ext, ".exe") || strings.EqualFold(ext, ".lnk")) && Local(v.Target)
}

func openWithTarget(v search.Item) bool {
	return v.IsFile() && !applicationTarget(v) && Local(v.Target)
}

func shortcutActions(v search.Item, hasCode bool) []Action {
	open := Action{Title: "打开", ID: "open"}
	switch v.Kind {
	case "命令":
		return []Action{{Title: "执行", ID: "open"}}
	case "网址":
		return []Action{open, {Title: "复制网址", ID: "copy"}}
	case "应用", "文件", "文件夹":
	default:
		return nil
	}
	if !Local(v.Target) {
		if v.Kind == "应用" && v.Source == "应用列表" && strings.HasPrefix(v.Target, `shell:AppsFolder\`) {
			return []Action{open, {Title: "复制应用标识", ID: "copy"}}
		}
		return nil
	}
	items := []Action{open}
	if applicationTarget(v) {
		items = append(items, Action{Title: "以管理员身份运行", ID: "runas"})
	} else if openWithTarget(v) {
		if hasCode {
			items = append(items, Action{Title: "用 VS Code 打开", ID: "code"})
		}
		if v.Kind == "文件" {
			items = append(items, Action{Title: "打开方式…", ID: "openwith"})
		}
		items = append(items, Action{Title: "选择其他程序…", ID: "pickapp"})
	}
	return append(items, Action{}, Action{Title: "打开所在目录", ID: "folder"}, Action{Title: "复制路径", ID: "copy"})
}

func ShortcutActions(v search.Item) []Action {
	return shortcutActions(v, openWithTarget(v) && codeExecutable() != "")
}

func (l *Launcher) itemMenu(i int, pt win.POINT) {
	if l.menuOpen || l.loading || i < 0 || i >= len(l.items) {
		return
	}
	// TrackPopupMenu runs a nested message loop. Bind the action to the row
	// that was clicked even if a new query or a hide arrives in the meantime.
	v, batch := l.items[i], l.batch
	l.menuOpen = true
	l.choose(i)
	win.UpdateWindow(l.hwnd)
	mode := popupAction(l.hwnd, pt, ShortcutActions(v))
	l.menuOpen = false
	if l.hwnd == 0 || batch != l.batch || !win.IsWindowVisible(l.hwnd) {
		return
	}
	if mode != "" {
		l.runItem(v, mode)
	} else if win.GetForegroundWindow() != l.hwnd {
		l.hide()
	} else {
		win.SetFocus(l.edit)
	}
}
