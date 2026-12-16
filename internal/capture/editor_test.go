package capture

import (
	"bytes"
	"image"
	"testing"
)

func TestDragAndClamp(t *testing.T) {
	e := Editor{Bounds: image.Rect(-1280, -100, 1920, 1080)}
	e.Begin(image.Pt(700, 450), 5)
	e.End(image.Pt(-20, 10))
	if e.Rect != image.Rect(-20, 10, 700, 450) {
		t.Fatal(e.Rect)
	}
	cases := []Handle{Top | Left, Top, Top | Right, Right, Right | Bottom, Bottom, Bottom | Left, Left}
	for i, p := range e.Handles() {
		if h := e.Hit(p, 6); h != cases[i] {
			t.Errorf("handle %d = %d", i, h)
		}
	}
	e.Begin(e.Rect.Min, 5)
	e.Update(image.Pt(-2000, -200))
	if e.Rect.Min != e.Bounds.Min {
		t.Fatal("out of bounds", e.Rect)
	}
	e.CancelDrag()
	e.Begin(image.Pt(500, 300), 5)
	e.End(image.Pt(-3000, -3000))
	if e.Rect.Min != e.Bounds.Min || e.Rect.Size() != image.Pt(720, 440) {
		t.Fatal("move", e.Rect)
	}
	e.Begin(e.Rect.Max, 5)
	e.End(e.Rect.Min)
	if e.Rect.Empty() {
		t.Fatal("zero-size resize discarded selection")
	}
}
func TestAnnotationHistory(t *testing.T) {
	e := Editor{Bounds: image.Rect(0, 0, 1000, 1000), Rect: image.Rect(100, 100, 400, 400), Tool: Pen, Width: 3}
	e.Begin(image.Pt(271, 200), 5)
	e.Update(image.Pt(275, 240))
	e.End(image.Pt(500, 500))
	if len(e.Marks) != 1 || e.Marks[0].Points[2] != image.Pt(399, 399) {
		t.Fatal(e.Marks)
	}
	e.Undo()
	e.Undo()
	if len(e.Marks) != 0 || !e.CanRedo() {
		t.Fatal("undo")
	}
	e.Redo()
	if len(e.Marks) != 1 || e.CanRedo() {
		t.Fatal("redo")
	}
	e.Undo()
	e.Tool = Box
	e.Begin(image.Pt(230, 230), 5)
	e.End(image.Pt(110, 110))
	if e.CanRedo() || len(e.Marks) != 1 || e.Marks[0].Tool != Box {
		t.Fatal("redo invalidation")
	}
	e.Begin(image.Pt(800, 800), 5)
	e.CancelDrag()
	if len(e.Marks) != 1 {
		t.Fatal("canceled replacement removed marks")
	}
}
func TestToolbarStaysOnDisplay(t *testing.T) {
	screen := image.Rect(-1500, -180, -10, 900)
	size := image.Pt(756, 114)
	for _, area := range []image.Rectangle{image.Rect(-40, -50, -19, 400), image.Rect(-1550, 640, -1460, 880), screen, image.Rect(-1490, -180, -690, -130)} {
		ui := Dock(area, screen, size, 12)
		if !ui.In(screen) || ui.Size() != size {
			t.Fatalf("unexpected toolbar %v", ui)
		}
		if area != screen && area.Overlaps(ui) {
			t.Fatal("obscures crop", ui)
		}
	}
}
func TestVideoPaddingAndColor(t *testing.T) {
	s, err := VideoSize(image.Rect(-50, 5, 543, 380))
	if err != nil || s != image.Pt(594, 376) {
		t.Fatal(s, err)
	}
	for _, bad := range []image.Rectangle{image.Rect(0, 0, 63, 900), image.Rect(0, 0, 900, 10), image.Rect(0, 0, 4096, 4096), image.Rect(0, 0, 4100, 100)} {
		if _, err := VideoSize(bad); err == nil {
			t.Fatal(bad)
		}
	}
	// Only one source pixel is present. All four Y samples and both chroma
	// bytes must be derived from it without an out-of-range read.
	for _, test := range []struct{ pixel, expected []byte }{
		{[]byte{0, 0, 255, 0}, []byte{82, 82, 82, 82, 90, 240}},
		{[]byte{0, 0, 0, 255}, []byte{16, 16, 16, 16, 128, 128}},
		{[]byte{255, 255, 255, 0}, []byte{235, 235, 235, 235, 128, 128}},
	} {
		dst := make([]byte, 6)
		NV12(dst, test.pixel, 1, 1)
		if !bytes.Equal(dst, test.expected) {
			t.Errorf("%v != %v", dst, test.expected)
		}
	}
	dst := make([]byte, 24)
	src := make([]byte, 3*3*4)
	src[len(src)-2] = 255
	NV12(dst, src, 3, 3)
	for _, i := range []int{10, 11, 14, 15} {
		if dst[i] != 82 {
			t.Fatalf("missing pad %v", dst)
		}
	}
}

func BenchmarkNV12FullHD(b *testing.B) {
	src, dst := make([]byte, 1920*1080*4), make([]byte, 1920*1080*3/2)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		NV12(dst, src, 1920, 1080)
	}
}
