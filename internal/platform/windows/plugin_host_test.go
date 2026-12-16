package platform

import (
	"testing"

	"github.com/lxn/win"
)

func TestWidgetLayout(t *testing.T) {
	// Negative work area simulates the monitor to the left of the primary.
	for _, work := range []win.RECT{{Left: -1280, Top: -120, Right: 0, Bottom: 690}, {Right: 1366, Bottom: 730}} {
		used := []win.RECT{}
		for i := 0; i < 6; i++ {
			w, h := int32(306+i*6), int32(185+i*10)
			r := freeWidgetRect(work, used, w, h, 16)
			if r.Left < work.Left || r.Top < work.Top || r.Right > work.Right || r.Bottom > work.Bottom || r.Right-r.Left != w || r.Bottom-r.Top != h {
				t.Fatalf("widget %d outside work area: %v", i, r)
			}
			for _, prev := range used {
				if prev.Left < r.Right && prev.Right > r.Left && prev.Top < r.Bottom && prev.Bottom > r.Top {
					t.Fatalf("overlap %v / %v", prev, r)
				}
			}
			used = append(used, r)
		}
	}
	work := win.RECT{Left: 5, Top: 20, Right: 285, Bottom: 200}
	if got := freeWidgetRect(work, []win.RECT{work}, 280, 180, 16); got != work {
		t.Fatal("small desktop", got)
	}
}
