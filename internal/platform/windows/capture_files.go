package platform

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

func DefaultCaptureDir(root string, portable bool) string {
	if !portable {
		if p := Folder(windows.FOLDERID_Pictures); p != "" && SafeRoot(p) {
			return filepath.Join(p, "Desktop Hub")
		}
	}
	return filepath.Join(root, "Captures")
}

func EnsureCaptureDir(dir string) error {
	dir = filepath.Clean(dir)
	if !SafeRoot(filepath.Dir(dir)) {
		return errors.New("请在截图与录屏中选择可用的本机保存目录")
	}
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return fmt.Errorf("创建保存目录失败 %w", err)
	}
	if f, e := os.Stat(dir); e != nil || !f.IsDir() || !SafeRoot(dir) {
		return errors.New("保存目录无效，请选择本机非链接目录")
	}
	return nil
}

// Keep the real extension for Media Foundation. Publish only once finalized,
// without ever replacing an existing file, including when two saves race.
func saveCapture(dir, prefix, ext string, write func(*os.File) error) (string, error) {
	if err := EnsureCaptureDir(dir); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(dir, ".hub-part-*"+ext)
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	base := filepath.Join(dir, prefix+"_"+time.Now().Format("20060102_150405.000"))
	if err = write(temp); err != nil {
		return "", err
	}
	for n := 1; n <= 100; n++ {
		path := base + ext
		if n > 1 {
			path = fmt.Sprintf("%s_%d%s", base, n, ext)
		}
		err = windows.MoveFile(str(temp.Name()), str(path))
		if err == nil {
			return path, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
	return "", errors.New("保存失败，文件已存在")
}

func savePNG(dir string, img *image.RGBA) (string, error) {
	return saveCapture(dir, "截图", ".png", func(f *os.File) error {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		err := enc.Encode(f, img)
		if err == nil {
			err = f.Sync()
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		return err
	})
}

// CF_DIB uses bottom-up BGRX and a BITMAPINFOHEADER without a file header.
func (s *surface) writeDIB(dst []byte) {
	win.GdiFlush()
	header := win.BITMAPINFOHEADER{BiSize: uint32(unsafe.Sizeof(win.BITMAPINFOHEADER{})), BiWidth: int32(s.size.X), BiHeight: int32(s.size.Y), BiPlanes: 1, BiBitCount: 32, BiSizeImage: uint32(len(s.pixels))}
	copy(dst, unsafe.Slice((*byte)(unsafe.Pointer(&header)), header.BiSize))
	row := 4 * s.size.X
	dst = dst[header.BiSize:]
	for y := 0; y < s.size.Y; y++ {
		off := (s.size.Y - 1 - y) * row
		copy(dst[y*row:], s.pixels[off:off+row])
		// Unused alpha is inconsistent between captures and GDI primitives.
		for i := y*row + 3; i < (y+1)*row; i += 4 {
			dst[i] = 255
		}
	}
}

func (s *surface) copyImage(owner win.HWND) error {
	n := int(unsafe.Sizeof(win.BITMAPINFOHEADER{})) + len(s.pixels)
	mem := win.GlobalAlloc(2, uintptr(n))
	if mem == 0 {
		return errors.New("复制图像时内存不足")
	}
	defer func() {
		if mem != 0 {
			win.GlobalFree(mem)
		}
	}()
	p := win.GlobalLock(mem)
	if p == nil {
		return errors.New("无法分配剪贴板图像")
	}
	s.writeDIB(unsafe.Slice((*byte)(p), n))
	win.GlobalUnlock(mem)
	for i := 0; !win.OpenClipboard(owner); i++ {
		if i == 4 {
			return errors.New("剪贴板正被占用，请稍后重试")
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer win.CloseClipboard()
	if !win.EmptyClipboard() || win.SetClipboardData(win.CF_DIB, win.HANDLE(mem)) == 0 {
		return errors.New("复制图像失败")
	}
	mem = 0 // System now owns it.
	return nil
}
