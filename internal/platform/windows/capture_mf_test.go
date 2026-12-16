package platform

import (
	"bytes"
	"context"
	"desktophub/internal/capture"
	"errors"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/lxn/win"
)

// Encode moving synthetic color blocks only. No desktop or microphone access.
func TestMP4Synthetic(t *testing.T) {
	dir := os.Getenv("HUB_MEDIA_TEST")
	if dir == "" {
		t.Skip("set HUB_MEDIA_TEST to an output directory on a Windows media host")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	stop, err := startMedia()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	r := image.Rect(0, 0, 593, 375)
	size, err := capture.VideoSize(r)
	if err != nil {
		t.Fatal(err)
	}
	src, err := newSurface(r.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	path := filepath.Join(dir, "选区编码测试.mp4")
	w, err := newMP4(path, size, 24)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 48; n++ {
		for y := 0; y < src.size.Y; y++ {
			for x := 0; x < src.size.X; x++ {
				i := 4 * (y*src.size.X + x)
				b, g, red := byte(28), byte(35), byte(227)
				if y >= src.size.Y/2 {
					b, g, red = 224, 47, 26
				}
				if x >= n*10 && x < n*10+44 {
					b, g, red = 39, 224, 45
				}
				src.pixels[i], src.pixels[i+1], src.pixels[i+2] = b, g, red
			}
		}
		if err = w.frame(src, time.Duration(n)*time.Second/24, time.Second/24); err != nil {
			w.close()
			t.Fatal(err)
		}
	}
	if err = w.close(); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Size() < 1024 {
		t.Fatal("missing MP4", err)
	}
	t.Log(stat.Size(), "bytes", path)
}

func TestRecordingInterrupted(t *testing.T) {
	if os.Getenv("HUB_MEDIA_TEST") == "" {
		t.Skip("requires Windows Media Foundation")
	}
	// Pre-cancel, cancellation during recording, and a later source error.
	for _, mode := range []string{"canceled", "exit", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "canceled" {
				cancel()
			}
			frames := 0
			failure := errors.New("lost source")
			rec := newRecording(ctx, image.Rect(-100, 3, 220, 183), dir, 24, func(s *surface) error {
				frames++
				if frames == 5 {
					if mode == "disconnect" {
						return failure
					}
					cancel()
				}
				s.pixels[1] = byte(frames * 20)
				return nil
			})
			path, err := rec.run(func() {})
			files, _ := os.ReadDir(dir)
			switch mode {
			case "canceled":
				if !errors.Is(err, context.Canceled) || frames != 0 || len(files) != 0 {
					t.Fatal(frames, path, err)
				}
				return
			case "disconnect":
				if !errors.Is(err, failure) {
					t.Fatal(err)
				}
			case "exit":
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(files) != 1 || filepath.Ext(path) != ".mp4" || filepath.Base(path) != files[0].Name() {
				t.Fatalf("%v %s", files, path)
			}
			data, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(data, []byte("moov")) || !bytes.Contains(data, []byte("mdat")) {
				t.Fatalf("unfinalized file %d %v", len(data), err)
			}
		})
	}
}

// Optional real-time throughput check, using the real color conversion and
// encoder but replacing the desktop read with a moving block in memory.
func TestFullHDRecording(t *testing.T) {
	dir := os.Getenv("HUB_VIDEO_BENCH")
	if dir == "" {
		t.Skip("opt-in real-time recording check")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := 0
	var peak uint64
	initial := WorkingSet()
	start := time.Now()
	rec := newRecording(ctx, image.Rect(0, 0, 1920, 1080), dir, 24, func(s *surface) error {
		if frames == 0 {
			start = time.Now()
		}
		x := (frames * 13) % 1700
		fillUI(s.dc, image.Rect(0, 0, 1920, 1080), 0x173454, 0)
		fillUI(s.dc, image.Rect(x, 385, x+220, 605), 0xfea531, 4)
		win.GdiFlush()
		frames++
		if frames%12 == 0 {
			peak = max(peak, WorkingSet())
			if frames%24 == 0 {
				t.Logf("frame %d: %.2f MiB", frames, float64(WorkingSet())/(1<<20))
			}
		}
		if time.Since(start) >= 5*time.Second {
			cancel()
		}
		return nil
	})
	path, err := rec.run(func() {})
	elapsed := time.Since(start)
	t.Logf("after finalization: %.2f MiB", float64(WorkingSet())/(1<<20))
	if err != nil || frames < 2 {
		t.Fatalf("frames %d, %v", frames, err)
	}
	t.Logf("%d frames, %.3f seconds incl. finalization, %.1f fps, initial / sampled peak %.2f / %.2f MiB, %s", frames, elapsed.Seconds(), float64(frames)/elapsed.Seconds(), float64(initial)/(1<<20), float64(peak)/(1<<20), path)
}
