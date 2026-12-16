package provider

import (
	"context"
	"desktophub/internal/search"
	"sync"
	"time"
)

type Remote interface {
	Available() bool
	Query(context.Context, string, int) ([]search.Item, error)
}
type Files struct {
	Native       search.SearchProvider
	Everything   Remote
	mu           sync.Mutex
	mode, reason string
	retry        time.Time
}

func (f *Files) Set(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = mode
	f.reason = ""
	f.retry = time.Time{}
}
func (f *Files) Active() (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mode == "native" {
		return "本机索引", ""
	}
	if time.Now().Before(f.retry) {
		return "本机索引", f.reason
	}
	if f.Everything.Available() {
		return "Everything", ""
	}
	return "本机索引", "未检测到可用 Everything 实例"
}
func (f *Files) Search(ctx context.Context, q string, limit int) []search.Item {
	if name, _ := f.Active(); name == "Everything" {
		v, err := f.Everything.Query(ctx, q, limit)
		if err == nil {
			return v
		}
		if ctx.Err() != nil {
			return nil
		}
		f.mu.Lock()
		f.reason = err.Error()
		f.retry = time.Now().Add(30 * time.Second)
		f.mu.Unlock()
	}
	return f.Native.Search(ctx, q, limit)
}
