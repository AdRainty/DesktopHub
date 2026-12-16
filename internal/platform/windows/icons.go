package platform

import (
	"bytes"
	"context"
	"desktophub/internal/favicon"
	"desktophub/internal/search"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-ole/go-ole"
	"github.com/lxn/win"
)

type iconKey struct{ kind, path string }

// Validate edits separately from launches. An old icon descriptor or an
// unavailable website image must never make a valid saved target unopenable.
func ValidateIcon(v search.Item) error {
	if v.Kind == "网址" && (len(v.Icon) > 32000 || (utf8.RuneCountInString(v.Icon) > 2 && !Local(v.Icon) && favicon.Address(v.Target, v.Icon) == "")) {
		return errors.New("网址图标请使用一至两个字、本机文件或不含凭据的公网 HTTP / HTTPS 图片链接")
	}
	return nil
}

func itemIcon(v search.Item) iconKey {
	if v.Kind == "命令" || v.Kind == "仅登记" || v.Icon != "" && utf8.RuneCountInString(v.Icon) <= 2 {
		return iconKey{}
	}
	if v.Icon != "" && filepath.IsAbs(v.Icon) {
		return iconKey{"自定义", v.Icon}
	}
	if v.Kind == "网址" && v.Source == "自定义" {
		return iconKey{"网址", favicon.Address(v.Target, v.Icon)}
	}
	if v.IsFile() || v.Kind == "应用" {
		return iconKey{v.Kind, v.Target}
	}
	return iconKey{}
}

// The WebView receives only normalized pixels for known catalog IDs.
type IconView struct {
	Data  string
	Plate string
}

type iconEntry struct {
	key     iconKey
	view    IconView
	handle  win.HICON
	touched uint64
	expires time.Time // zero while in flight
	ctx     context.Context
}

const iconLimit = 192

// Separate queues keep a slow website from delaying Shell icons. All HICON
// reads and eviction share the same lock, never held across Shell or HTTP calls.
type IconCache struct {
	mu           sync.Mutex
	ctx          context.Context
	cancel       context.CancelFunc
	webContext   context.Context
	cancelWeb    context.CancelFunc
	dir          string
	online       bool
	seq          uint64
	entries      map[iconKey]*iconEntry
	files, sites chan *iconEntry
	notify       func()
	refresh      *time.Timer
}

func newIcons(ctx context.Context, dir string, online bool, notify func()) *IconCache {
	ctx, cancel := context.WithCancel(ctx)
	c := &IconCache{ctx: ctx, cancel: cancel, dir: dir, online: online, notify: notify, entries: make(map[iconKey]*iconEntry),
		files: make(chan *iconEntry, iconLimit), sites: make(chan *iconEntry, 64)}
	c.webContext, c.cancelWeb = context.WithCancel(ctx)
	go c.worker(c.files)
	go c.worker(c.sites)
	return c
}

func (c *IconCache) SetOnline(online bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.online == online {
		return
	}
	c.cancelWeb()
	c.webContext, c.cancelWeb = context.WithCancel(c.ctx)
	c.online = online
	for k, e := range c.entries {
		if k.kind == "网址" {
			c.remove(e)
		}
	}
	c.changed()
}

func (c *IconCache) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel()
	if c.refresh != nil {
		c.refresh.Stop()
	}
	for _, e := range c.entries {
		c.remove(e)
	}
}

func (c *IconCache) remove(e *iconEntry) {
	if e.handle != 0 {
		win.DestroyIcon(e.handle)
	}
	delete(c.entries, e.key)
}

func (c *IconCache) changed() {
	if c.notify == nil || c.refresh != nil {
		return
	}
	c.refresh = time.AfterFunc(35*time.Millisecond, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.refresh = nil
		if c.ctx.Err() == nil {
			c.notify()
		}
	})
}

func (c *IconCache) request(key iconKey) *iconEntry {
	if key.path == "" || c.ctx.Err() != nil {
		return nil
	}
	c.seq++
	if e := c.entries[key]; e != nil {
		if e.expires.IsZero() || time.Now().Before(e.expires) {
			e.touched = c.seq
			return e
		}
		c.remove(e)
	}
	ctx, q := c.ctx, c.files
	if key.kind == "网址" {
		ctx, q = c.webContext, c.sites
	}
	if len(q) == cap(q) {
		return nil
	}
	if len(c.entries) >= iconLimit {
		var oldest *iconEntry
		for _, e := range c.entries {
			if !e.expires.IsZero() && (oldest == nil || e.touched < oldest.touched) {
				oldest = e
			}
		}
		if oldest == nil {
			return nil
		}
		c.remove(oldest)
	}
	e := &iconEntry{key: key, ctx: ctx, touched: c.seq}
	c.entries[key] = e
	q <- e
	return e
}

func (c *IconCache) View(v search.Item) IconView {
	k := itemIcon(v)
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.request(k); e != nil {
		return e.view
	}
	return IconView{}
}

func (c *IconCache) draw(cv canvas, v search.Item, x, y int) bool {
	k := itemIcon(v)
	if k.path == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.request(k)
	if e == nil || e.handle == 0 {
		return false
	}
	side := 32
	if e.view.Plate != "" {
		bg := win.COLORREF(0x39332e)
		if e.view.Plate == "light" {
			bg = 0xf8f8f8
		}
		cv.box(x, y, side, side, bg, 8)
		x += 3
		y += 3
		side -= 6
	}
	return win.DrawIconEx(cv.dc, cv.px(x), cv.px(y), e.handle, cv.px(side), cv.px(side), 0, 0, win.DI_NORMAL)
}

func (c *IconCache) worker(queue <-chan *iconEntry) {
	for {
		select {
		case <-c.ctx.Done():
			return
		case e := <-queue:
			if e.ctx.Err() != nil {
				continue
			}
			c.mu.Lock()
			online := c.online
			c.mu.Unlock()
			handle, view := loadIconEntry(e.ctx, e.key, c.dir, online)
			c.mu.Lock()
			if e.ctx.Err() != nil || c.entries[e.key] != e {
				if handle != 0 {
					win.DestroyIcon(handle)
				}
			} else {
				e.handle, e.view = handle, view
				ttl := 15 * time.Minute
				if handle == 0 {
					ttl = 5 * time.Minute
				}
				e.expires = time.Now().Add(ttl)
				c.changed()
			}
			c.mu.Unlock()
		}
	}
}

func loadIconEntry(ctx context.Context, k iconKey, dir string, online bool) (win.HICON, IconView) {
	var img image.Image
	if k.kind == "网址" {
		img = favicon.Load(ctx, dir, k.path, online)
		if img == nil {
			return 0, IconView{}
		}
	} else if k.kind == "自定义" {
		if !Local(k.path) {
			return 0, IconView{}
		}
		switch strings.ToLower(filepath.Ext(k.path)) {
		case ".png", ".ico", ".jpg", ".jpeg", ".gif":
			img = favicon.ReadFile(k.path)
			if img == nil {
				return 0, IconView{}
			}
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var h win.HICON
	if img == nil {
		if err := initSTA(); err != nil {
			return 0, IconView{}
		}
		defer ole.CoUninitialize()
		h = shellIcon(k.path, k.kind)
		if h == 0 {
			return 0, IconView{}
		}
		pixels := iconPixels(h, 32)
		if pixels == nil {
			win.DestroyIcon(h)
			return 0, IconView{}
		}
		img = pixels
	} else {
		h = imageIcon(img)
		if h == 0 {
			return 0, IconView{}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		win.DestroyIcon(h)
		return 0, IconView{}
	}
	return h, IconView{Data: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), Plate: iconPlate(img)}
}

// Monochrome transparent marks (e.g. white packaged app logos) need contrast
// on both theme backgrounds. Leave full-color Shell icons untouched.
func iconPlate(img image.Image) string {
	r := img.Bounds()
	light, dark, opaque := 0, 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			red, g, b, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			opaque++
			if min(red, g, b)*10 > a*8 {
				light++
			}
			if max(red, g, b)*10 < a*3 {
				dark++
			}
		}
	}
	if opaque*10 >= r.Dx()*r.Dy()*9 {
		return ""
	}
	if light*10 > opaque*9 {
		return "dark"
	}
	if dark*10 > opaque*9 {
		return "light"
	}
	return ""
}
