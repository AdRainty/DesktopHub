package platform

import (
	"image"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

var parseIconItem = windows.NewLazySystemDLL("shell32.dll").NewProc("SHParseDisplayName")

// CreateIconIndirect copies both bitmaps. The input image has already been
// decoded and size-limited; GDI only sees premultiplied BGRA pixels.
func imageIcon(img image.Image) win.HICON {
	r := img.Bounds()
	s, err := newSurface(r.Size())
	if err != nil {
		return 0
	}
	defer s.close()
	mask := win.CreateBitmap(int32(r.Dx()), int32(r.Dy()), 1, 1, nil)
	if mask == 0 {
		return 0
	}
	defer win.DeleteObject(win.HGDIOBJ(mask))
	visible := false
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			red, g, b, a := img.At(r.Min.X+x, r.Min.Y+y).RGBA()
			i := (y*r.Dx() + x) * 4
			s.pixels[i], s.pixels[i+1], s.pixels[i+2], s.pixels[i+3] = byte(b>>8), byte(g>>8), byte(red>>8), byte(a>>8)
			visible = visible || a >= 256
		}
	}
	if !visible {
		return 0
	}
	win.SelectObject(s.dc, s.old)
	return win.CreateIconIndirect(&win.ICONINFO{FIcon: 1, HbmColor: s.bitmap, HbmMask: mask})
}

const appsPrefix = "shell:AppsFolder\\"

// The caller owns the HICON and runs in a background COM apartment.
func shellIcon(path, kind string) win.HICON {
	read := func(name *uint16, attr, flags uint32) win.HICON {
		var info win.SHFILEINFO
		if win.SHGetFileInfo(name, attr, &info, uint32(unsafe.Sizeof(info)), win.SHGFI_ICON|flags) != 0 {
			return info.HIcon
		}
		return 0
	}
	if kind == "应用" && strings.HasPrefix(path, appsPrefix) {
		if !appID.MatchString(strings.TrimPrefix(path, appsPrefix)) {
			return 0
		}
		var pidl *uint16
		hr, _, _ := parseIconItem.Call(uintptr(unsafe.Pointer(str(path))), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
		if int32(hr) < 0 || pidl == nil {
			return 0
		}
		defer win.CoTaskMemFree(uintptr(unsafe.Pointer(pidl)))
		return read(pidl, 0, win.SHGFI_PIDL)
	}
	if !Local(path) {
		return 0
	}
	// Resolve the whole item first so .lnk, .exe, .ico and customized folders
	// retain their own icon. Use an association only if Windows can't find it.
	if h := read(str(path), 0, 0); h != 0 {
		return h
	}
	if kind == "文件夹" {
		return read(str("folder"), windows.FILE_ATTRIBUTE_DIRECTORY, win.SHGFI_USEFILEATTRIBUTES)
	}
	if kind == "文件" {
		return read(str("item"+filepath.Ext(path)), windows.FILE_ATTRIBUTE_NORMAL, win.SHGFI_USEFILEATTRIBUTES)
	}
	return 0
}

// Derive premultiplied alpha from black and white backgrounds. Older icons
// sometimes use only a mask, leaving the alpha channel empty when drawn.
func iconPixels(h win.HICON, size int) *image.RGBA {
	s, err := newSurface(image.Pt(2*size, size))
	if err != nil {
		return nil
	}
	defer s.close()
	for y := 0; y < size; y++ {
		row := s.pixels[y*size*8:][:size*8]
		clear(row[:size*4])
		for j := size * 4; j < len(row); j++ {
			row[j] = 255
		}
	}
	for _, x := range []int{0, size} {
		if !win.DrawIconEx(s.dc, int32(x), 0, h, int32(size), int32(size), 0, 0, win.DI_NORMAL) {
			return nil
		}
	}
	win.GdiFlush()
	pix := image.NewRGBA(image.Rect(0, 0, size, size))
	visible := false
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			i := (y*size + x) * 4
			j := (y*2*size + x) * 4
			b, w := s.pixels[j:], s.pixels[j+size*4:]
			a := byte(255 - max(0, int(w[0])-int(b[0])))
			pix.Pix[i], pix.Pix[i+1], pix.Pix[i+2], pix.Pix[i+3] = min(b[2], a), min(b[1], a), min(b[0], a), a
			visible = visible || a != 0
		}
	}
	if !visible {
		return nil
	}
	return pix
}
