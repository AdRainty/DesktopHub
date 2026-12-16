package platform

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureSave(t *testing.T) {
	dir := DefaultCaptureDir(t.TempDir(), true)
	bad := errors.New("interrupted")
	_, err := saveCapture(dir, "截图", ".png", func(f *os.File) error {
		defer f.Close()
		_, _ = f.WriteString("partial")
		return bad
	})
	entries, readErr := os.ReadDir(dir)
	if !errors.Is(err, bad) || readErr != nil || len(entries) != 0 {
		t.Fatalf("partial file %v %v %v", entries, err, readErr)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(1, 0, color.RGBA{R: 250, G: 135, B: 99, A: 255})
	first, err := savePNG(dir, img)
	if err != nil {
		t.Fatal(err)
	}
	second, err := savePNG(dir, img)
	if err != nil || first == second || filepath.Dir(first) != dir {
		t.Fatal(first, second, err)
	}
	f, err := os.Open(first)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := png.Decode(f)
	if err != nil || got.Bounds() != img.Bounds() || color.RGBAModel.Convert(got.At(1, 0)) != img.RGBAAt(1, 0) {
		t.Fatal("invalid PNG", err)
	}
	for _, path := range []string{first, ".", "", "\\\\not-a-real-network\\share", "D:\\path:ads"} {
		if EnsureCaptureDir(path) == nil {
			t.Fatal("invalid directory accepted", path)
		}
	}
}

func TestControlPlacement(t *testing.T) {
	screen := image.Rect(-1600, -80, 0, 820)
	size := image.Pt(240, 48)
	for _, area := range []image.Rectangle{image.Rect(-1200, -80, -300, 820), image.Rect(-1000, -80, -50, 820), image.Rect(-1300, 120, -50, 820), image.Rect(-1600, -80, -50, 720)} {
		got := controlPlacement(area, screen, size, 8)
		if !got.In(screen) || got.Overlaps(area) {
			t.Fatalf("%v obscured by %v", area, got)
		}
	}
}
