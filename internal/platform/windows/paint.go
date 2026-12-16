package platform

import (
	"desktophub/internal/search"
	"fmt"
	"github.com/lxn/win"
	"strings"
	"unsafe"
)

func brush(c win.COLORREF) win.HBRUSH { return win.CreateBrushIndirect(&win.LOGBRUSH{LbColor: c}) }

var fillRect = user.NewProc("FillRect")

type canvas struct {
	*Launcher
	dc win.HDC
}

func (c canvas) box(x, y, w, h int, color win.COLORREF, radius int) {
	b := brush(color)
	defer win.DeleteObject(win.HGDIOBJ(b))
	rect := win.RECT{Left: c.px(x), Top: c.px(y), Right: c.px(x + w), Bottom: c.px(y + h)}
	if radius == 0 {
		fillRect.Call(uintptr(c.dc), uintptr(unsafe.Pointer(&rect)), uintptr(b))
		return
	}
	old := win.SelectObject(c.dc, win.HGDIOBJ(b))
	pen := win.SelectObject(c.dc, win.GetStockObject(win.NULL_PEN))
	win.RoundRect(c.dc, rect.Left, rect.Top, rect.Right, rect.Bottom, c.px(radius*2), c.px(radius*2))
	win.SelectObject(c.dc, pen)
	win.SelectObject(c.dc, old)
}
func (c canvas) text(s string, x, y, w, h, font int, color win.COLORREF, align uint32) {
	rect := win.RECT{Left: c.px(x), Top: c.px(y), Right: c.px(x + w), Bottom: c.px(y + h)}
	win.SetTextColor(c.dc, color)
	win.SelectObject(c.dc, win.HGDIOBJ(c.fonts[font]))
	if align&win.DT_WORDBREAK == 0 {
		align |= win.DT_VCENTER | win.DT_SINGLELINE
	}
	win.DrawTextEx(c.dc, str(s), -1, &rect, win.DT_NOPREFIX|win.DT_END_ELLIPSIS|align, nil)
}
func (c canvas) icon(v search.Item, x, y int) {
	path := iconPath(v)
	if path != "" {
		icon, ok := c.icons[path]
		if !ok {
			if len(c.icons) >= 128 {
				for k, i := range c.icons {
					if i != 0 {
						win.DestroyIcon(i)
					}
					delete(c.icons, k)
					break
				}
			}
			var info win.SHFILEINFO
			flags := uint32(win.SHGFI_ICON)
			if strings.HasPrefix(path, ".") {
				flags |= win.SHGFI_USEFILEATTRIBUTES
			}
			if win.SHGetFileInfo(str(path), 128, &info, uint32(unsafe.Sizeof(info)), flags) != 0 {
				icon = info.HIcon
			}
			c.icons[path] = icon
		}
		if icon != 0 {
			win.DrawIconEx(c.dc, c.px(x), c.px(y), icon, c.px(32), c.px(32), 0, 0, win.DI_NORMAL)
			return
		}
	}
	colors := []win.COLORREF{0xce6031, 0x947613, 0xad557c, 0x3157cd, 0x80552b, 0xb04e52, 0x4d9029, 0x7140af}
	title := v.Icon
	if title == "" || len([]rune(title)) > 2 {
		title = string([]rune(v.Name + " ")[0])
	}
	c.box(x, y, 32, 32, colors[int([]rune(v.Name + " ")[0])%len(colors)], 8)
	font := 3
	if v.Kind == "命令" {
		if glyph := map[string]string{"snip": "\ue8c6", "record": "\ue714", "shutdown": "\ue7e8", "keepalive": "\ue83d", "file": "\ue721", "bookmark": "\ue734", "shortcuts": "\ue945", "settings": "\ue713", "logs": "\ue9f9", "home": "\ue80f"}[v.Target]; glyph != "" {
			title = glyph
			font = 4
		}
	}
	c.text(title, x, y, 32, 32, font, 0xffffff, win.DT_CENTER)
}
func (l *Launcher) paint(h win.HWND) {
	var ps win.PAINTSTRUCT
	target := win.BeginPaint(h, &ps)
	defer win.EndPaint(h, &ps)
	var r win.RECT
	win.GetClientRect(h, &r)
	if r.Right < 1 || r.Bottom < 1 || l.dpi == 0 || l.cols < 1 {
		return
	}
	dc := win.CreateCompatibleDC(target)
	defer win.DeleteDC(dc)
	bmp := win.CreateCompatibleBitmap(target, r.Right, r.Bottom)
	defer win.DeleteObject(win.HGDIOBJ(bmp))
	old := win.SelectObject(dc, win.HGDIOBJ(bmp))
	defer win.SelectObject(dc, old)
	win.SetBkMode(dc, win.TRANSPARENT)
	c := canvas{l, dc}
	w := l.width
	c.box(0, 0, w+1, l.unit(r.Bottom)+2, l.bg, 0)
	c.box(w-49, 10, 36, 36, l.accent, 18)
	c.text("H", w-49, 10, 36, 36, 2, 0xffffff, win.DT_CENTER)
	if l.query == "" {
		label := "最近使用"
		if len(l.items) > 0 && l.items[0].Pinned {
			label = "置顶与最近使用"
		} else if len(l.items) > 0 && l.items[0].Last == 0 {
			label = "常用入口"
		}
		c.text(label, 14, 54, 220, 26, 1, l.ink, 0)
		if len(l.items) > l.cols {
			t := fmt.Sprintf("展开 (%d)", len(l.items))
			if l.expanded {
				t = "收起"
			}
			c.text(t, w-110, 54, 96, 26, 0, l.muted, win.DT_RIGHT)
		}
		for j := 0; j < l.rows*l.cols; j++ {
			i := j + l.offset*l.cols
			if i >= len(l.items) {
				break
			}
			item := l.items[i]
			col := j % l.cols
			x := 10 + col*(w-20)/l.cols
			y := 82 + j/l.cols*88
			width := (col+1)*(w-20)/l.cols - col*(w-20)/l.cols
			if i == l.current {
				c.box(x, y, width, 86, l.sel, 8)
			}
			c.icon(item, x+(width-32)/2, y+8)
			c.text(item.Name, x+3, y+45, width-6, 39, 0, l.ink, win.DT_CENTER|win.DT_WORDBREAK)
		}
	} else {
		c.box(12, 55, w-24, 1, l.sel, 0)
		if len(l.items) == 0 {
			label := "未找到匹配项"
			if l.loading {
				label = "正在搜索…"
			}
			c.text(label, 18, 58, w-36, 54, 1, l.muted, 0)
		}
		for j := 0; j < l.rows; j++ {
			i := l.offset + j
			if i >= len(l.items) {
				break
			}
			item := l.items[i]
			y := 58 + j*54
			if i == l.current {
				c.box(8, y, w-16, 52, l.sel, 8)
			}
			c.icon(item, 20, y+10)
			c.text(item.Name, 64, y+3, w-190, 24, 3, l.ink, 0)
			c.text(detail(item), 64, y+26, w-86, 22, 0, l.muted, 0)
			c.text(item.Source, w-135, y+3, 114, 24, 0, l.muted, win.DT_RIGHT)
		}
		c.text("Enter 打开    Ctrl + Enter 所在目录    Shift + Enter 复制路径    Esc 关闭", 18, 59+l.rows*54, w-36, 30, 0, l.muted, 0)
	}
	win.BitBlt(target, 0, 0, r.Right, r.Bottom, dc, 0, 0, win.SRCCOPY)
}
