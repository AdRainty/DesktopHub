package platform

import (
	"context"
	"desktophub/internal/capture"
	"errors"
	"image"
	"os"
	"runtime"
	"sync"
	"time"
)

// A worker owns the DC and the encoder. Pausing waits for any in-flight read,
// then parks the worker until a resume/stop signal. Timestamps exclude pauses.
type recording struct {
	area            image.Rectangle
	dir             string
	fps             int
	ctx             context.Context
	cancel          context.CancelFunc
	changed         chan struct{}
	mu              sync.Mutex
	began, pausedAt time.Time
	pausedFor       time.Duration
	read            func(*surface) error
}

func newRecording(ctx context.Context, area image.Rectangle, dir string, fps int, read func(*surface) error) *recording {
	ctx, cancel := context.WithCancel(ctx)
	return &recording{area: area, dir: dir, fps: fps, ctx: ctx, cancel: cancel, changed: make(chan struct{}, 1),
		read: read}
}

func (r *recording) togglePause() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.began.IsZero() || r.ctx.Err() != nil {
		return false
	}
	if r.pausedAt.IsZero() {
		r.pausedAt = time.Now()
	} else {
		r.pausedFor += time.Since(r.pausedAt)
		r.pausedAt = time.Time{}
	}
	select {
	case r.changed <- struct{}{}:
	default:
	}
	return !r.pausedAt.IsZero()
}

func (r *recording) elapsed() (time.Duration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.began.IsZero() {
		return 0, false
	}
	if !r.pausedAt.IsZero() {
		return r.pausedAt.Sub(r.began) - r.pausedFor, true
	}
	return time.Since(r.began) - r.pausedFor, false
}

func (r *recording) run(ready func()) (string, error) {
	defer r.cancel()
	size, err := capture.VideoSize(r.area)
	if err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	shutdown, err := startMedia()
	if err != nil {
		return "", err
	}
	defer shutdown()
	frame, err := newSurface(r.area.Size())
	if err != nil {
		return "", err
	}
	defer frame.close()
	var captureErr error
	path, err := saveCapture(r.dir, "录屏", ".mp4", func(f *os.File) error {
		if err := f.Close(); err != nil {
			return err
		}
		if r.ctx.Err() != nil {
			return context.Canceled
		}
		writer, err := newMP4(f.Name(), size, r.fps)
		if err != nil {
			return err
		}
		count, err := r.loop(frame, writer, ready)
		if e := writer.close(); e != nil {
			return e
		}
		if count == 0 {
			if err == nil {
				return context.Canceled
			}
			return err
		}
		// A later capture failure (e.g. session disconnect) must not discard
		// an otherwise finalized recording.
		captureErr = err
		return nil
	})
	if err != nil {
		return "", err
	}
	return path, captureErr
}

func (r *recording) loop(frame *surface, writer *mp4Writer, ready func()) (int, error) {
	interval := time.Second / time.Duration(r.fps)
	timer := time.NewTimer(0)
	defer timer.Stop()
	count := 0
	for {
		select {
		case <-r.ctx.Done():
			return count, nil
		case <-r.changed:
		case <-timer.C:
		}
		r.mu.Lock()
		if !r.pausedAt.IsZero() {
			timer.Stop()
			r.mu.Unlock()
			continue
		}
		if r.ctx.Err() != nil {
			r.mu.Unlock()
			return count, nil
		}
		now := time.Now()
		if r.began.IsZero() {
			r.began = now
		}
		stamp := now.Sub(r.began) - r.pausedFor
		err := r.read(frame)
		r.mu.Unlock()
		if err != nil {
			return count, err
		}
		if err = writer.frame(frame, stamp, interval); err != nil {
			return count, err
		}
		count++
		if count == 1 {
			ready()
		}
		timer.Reset(max(0, interval-time.Since(now)))
	}
}

var errCaptureBusy = errors.New("已有选区或正在录屏，请先完成当前操作")
