package platform

import (
	"errors"
	"image"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

// A top-down, tightly packed BGRX DIB. Created, painted and released on one OS
// thread. GdiFlush must precede direct access to pixels written by GDI.
type surface struct {
	dc     win.HDC
	bitmap win.HBITMAP
	old    win.HGDIOBJ
	pixels []byte
	size   image.Point
}

func newSurface(size image.Point) (*surface, error) {
	if size.X <= 0 || size.Y <= 0 || size.X > 32767 || size.Y > 32767 || size.X*size.Y > 48<<20 {
		return nil, errors.New("画面尺寸超出限制，请减小桌面分辨率或选区")
	}
	var bits unsafe.Pointer
	info := win.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(win.BITMAPINFOHEADER{})), BiWidth: int32(size.X), BiHeight: -int32(size.Y), BiPlanes: 1, BiBitCount: 32}
	s := &surface{size: size, dc: win.CreateCompatibleDC(0)}
	if s.dc != 0 {
		s.bitmap = win.CreateDIBSection(s.dc, &info, 0, &bits, 0, 0)
		if s.bitmap != 0 && bits != nil {
			s.old = win.SelectObject(s.dc, win.HGDIOBJ(s.bitmap))
			if s.old != 0 && s.old != ^win.HGDIOBJ(0) {
				s.pixels = unsafe.Slice((*byte)(bits), size.X*size.Y*4)
				return s, nil
			}
		}
	}
	s.close()
	return nil, errors.New("创建屏幕图像失败，系统图形资源不足")
}

func (s *surface) close() {
	if s == nil {
		return
	}
	if s.dc != 0 {
		win.SelectObject(s.dc, s.old)
		win.DeleteDC(s.dc)
	}
	if s.bitmap != 0 {
		win.DeleteObject(win.HGDIOBJ(s.bitmap))
	}
	*s = surface{}
}

func (s *surface) blit(dst image.Point, src *surface, r image.Rectangle) bool {
	return win.BitBlt(s.dc, int32(dst.X), int32(dst.Y), int32(r.Dx()), int32(r.Dy()), src.dc, int32(r.Min.X), int32(r.Min.Y), win.SRCCOPY)
}

func (s *surface) crop(r image.Rectangle) (*surface, error) {
	if r.Empty() || !r.In(image.Rectangle{Max: s.size}) {
		return nil, errors.New("截图范围无效")
	}
	out, err := newSurface(r.Size())
	if err != nil {
		return nil, err
	}
	if !out.blit(image.Point{}, s, r) {
		out.close()
		return nil, errors.New("无法提取截图")
	}
	return out, nil
}

func (s *surface) rgba() *image.RGBA {
	win.GdiFlush()
	out := image.NewRGBA(image.Rectangle{Max: s.size})
	for i := 0; i < len(s.pixels); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = s.pixels[i+2], s.pixels[i+1], s.pixels[i], 255
	}
	return out
}

func virtualScreen() image.Rectangle {
	p := image.Pt(int(win.GetSystemMetrics(win.SM_XVIRTUALSCREEN)), int(win.GetSystemMetrics(win.SM_YVIRTUALSCREEN)))
	size := image.Pt(int(win.GetSystemMetrics(win.SM_CXVIRTUALSCREEN)), int(win.GetSystemMetrics(win.SM_CYVIRTUALSCREEN)))
	return image.Rectangle{Min: p, Max: p.Add(size)}
}

var getCursorInfo = user.NewProc("GetCursorInfo")
var dwmFlush = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmFlush")

func (s *surface) grab(area image.Rectangle, cursor bool) error {
	return s.grabWindow(0, area, cursor)
}

func (s *surface) grabWindow(window win.HWND, area image.Rectangle, cursor bool) error {
	if area.Size() != s.size {
		return errors.New("取帧尺寸不匹配")
	}
	screen := win.GetDC(window)
	if screen == 0 {
		return errors.New("当前桌面不可访问")
	}
	ok := win.BitBlt(s.dc, 0, 0, int32(area.Dx()), int32(area.Dy()), screen, int32(area.Min.X), int32(area.Min.Y), win.SRCCOPY|win.CAPTUREBLT)
	win.ReleaseDC(window, screen)
	if !ok {
		return errors.New("无法读取选区，请检查会话或桌面状态")
	}
	if cursor {
		s.drawCursor(area.Min)
	}
	win.GdiFlush()
	return nil
}

func (s *surface) drawCursor(origin image.Point) {
	var cur struct {
		size, flags uint32
		handle      win.HCURSOR
		pos         win.POINT
	}
	cur.size = uint32(unsafe.Sizeof(cur))
	ok, _, _ := getCursorInfo.Call(uintptr(unsafe.Pointer(&cur)))
	if ok == 0 || cur.flags&1 == 0 {
		return
	}
	var info win.ICONINFO
	if !win.GetIconInfo(win.HICON(cur.handle), &info) {
		return
	}
	if info.HbmMask != 0 {
		defer win.DeleteObject(win.HGDIOBJ(info.HbmMask))
	}
	if info.HbmColor != 0 {
		defer win.DeleteObject(win.HGDIOBJ(info.HbmColor))
	}
	win.DrawIconEx(s.dc, cur.pos.X-int32(origin.X)-int32(info.XHotspot), cur.pos.Y-int32(origin.Y)-int32(info.YHotspot), win.HICON(cur.handle), 0, 0, 0, 0, win.DI_NORMAL)
}
