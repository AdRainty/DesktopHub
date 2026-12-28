package app

import (
	"context"
	"database/sql"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/scheduler"
	"desktophub/internal/search"
	"desktophub/internal/startup"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"

	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type shortcuts struct {
	mu        sync.Mutex
	hot       sync.Mutex
	catalog   search.Catalog
	inventory platform.Inventory
	custom    []search.Item
	window    *platform.Launcher
	scanning  atomic.Bool
	apps      atomic.Int32
	hotErr    string
}

func (h *Hub) startLauncher() {
	s := &h.quick
	done := startup.Begin("快速访问与热键")
	s.window = &platform.Launcher{Shell: h.shell, Search: &s.catalog, Ctx: h.ctx, Theme: h.cfg.Theme, Execute: func(v search.Item, mode string) {
		if e := h.execute(v, mode); e != nil {
			platform.Alert(e.Error())
		}
	}}
	s.window.IconDir = filepath.Join(h.root, "site-icons")
	s.window.WebsiteIcons = h.cfg.WebsiteIcons
	s.window.IconsChanged = h.panel.IconsChanged
	err := h.shell.Call(func() error {
		if e := s.window.Init(); e != nil {
			return e
		}
		return s.window.Hotkey.Register(h.shell.Handle, h.cfg.Hotkey)
	})
	if err != nil {
		s.hotErr = err.Error()
	}
	done(err)
}

func (h *Hub) refreshLauncher() {
	h.shell.Do(h.quick.window.RefreshCatalog)
}

func (h *Hub) loadShortcuts() error {
	h.quick.mu.Lock()
	err := h.reload()
	h.quick.mu.Unlock()
	h.refreshLauncher()
	h.Binding().Rescan()
	return err
}

// Release COM, shell extensions and temporary registry enumeration resources at the end of each scan.
func discover(ctx context.Context) (platform.Inventory, error) {
	var v platform.Inventory
	exe, e := os.Executable()
	if e != nil {
		return v, e
	}
	sub, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	raw, e := exec.CommandContext(sub, exe, "--inventory").Output()
	if e != nil {
		return v, e
	}
	e = json.Unmarshal(raw, &v)
	return v, e
}
func (a *API) Rescan() {
	h := a.h
	s := &h.quick
	if h.ctx.Err() != nil || !s.scanning.CompareAndSwap(false, true) {
		return
	}
	h.wg.Go(func() {
		done := startup.Begin("应用扫描")
		defer func() {
			s.scanning.Store(false)
			h.panel.Refresh()
		}()
		v, scanErr := discover(h.ctx)
		if scanErr != nil {
			done(scanErr)
			if h.ctx.Err() == nil {
				h.db.Record("应用扫描失败", scanErr.Error())
			}
			return
		}
		s.mu.Lock()
		s.inventory = v
		err := h.reload()
		s.mu.Unlock()
		s.apps.Store(int32(len(v.Apps) - v.Only))
		done(err)
		if err != nil {
			h.db.Record("快捷项异常", err.Error())
		}
		h.db.Record("应用扫描", fmt.Sprintf("共 %d 条，其中 %d 条仅登记", len(v.Apps), v.Only))
		h.bus.Publish("search", len(v.Apps))
		h.refreshLauncher()
	})
}
func (h *Hub) reload() error {
	s := &h.quick
	custom := []search.Item{}
	rows, err := h.db.Query("SELECT data FROM shortcuts ORDER BY rowid DESC")
	if err != nil {
		return err
	}
	for rows.Next() {
		var raw []byte
		var v search.Item
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		if json.Unmarshal(raw, &v) == nil && validKind(v.Kind) {
			v.Source = "自定义"
			custom = append(custom, v)
		}
	}
	if err = rows.Close(); err != nil {
		return err
	}
	s.custom = custom
	items := append(search.Commands(), custom...)
	items = append(items, s.inventory.Apps...)
	u := map[string]search.Usage{}
	rows, err = h.db.Query("SELECT id,hits,last,file FROM usage ORDER BY last DESC")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		var v search.Usage
		if err = rows.Scan(&key, &v.Hits, &v.Last, &raw); err != nil {
			return err
		}
		u[key] = v
		if raw != "" {
			var f search.Item
			if json.Unmarshal([]byte(raw), &f) == nil && f.IsFile() {
				f.Source = "最近文件"
				items = append(items, f)
			}
		}
	}
	s.catalog.Replace(items, u)
	return rows.Err()
}
func validKind(k string) bool {
	return k == "网址" || k == "应用" || k == "文件" || k == "文件夹"
}
func (a *API) SaveShortcut(v search.Item) error {
	if !validKind(v.Kind) {
		return errors.New("类型无效")
	}
	h := a.h
	s := &h.quick
	s.mu.Lock()
	defer s.mu.Unlock()
	v.Name = strings.TrimSpace(v.Name)
	v.Target = strings.TrimSpace(v.Target)
	v.Icon = strings.TrimSpace(v.Icon)
	v.Source = "自定义"
	v.Last = 0
	v.Hits = 0
	if v.ID == "" {
		v.ID = uuid.NewString()
	} else if _, e := uuid.Parse(v.ID); e != nil {
		return errors.New("无效标识")
	}
	if err := platform.Validate(v); err != nil {
		return err
	}
	if err := platform.ValidateIcon(v); err != nil {
		return err
	}
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if _, e = h.db.Exec("INSERT OR REPLACE INTO shortcuts VALUES(?,?)", v.ID, raw); e != nil {
		return e
	}
	return h.reload()
}
func (a *API) DeleteShortcut(id string) error {
	h := a.h
	h.quick.mu.Lock()
	defer h.quick.mu.Unlock()
	if _, e := uuid.Parse(id); e != nil {
		return e
	}
	if _, e := h.db.Exec("DELETE FROM shortcuts WHERE id=?", id); e != nil {
		return e
	}
	if _, e := h.db.Exec("DELETE FROM usage WHERE id=?", id); e != nil {
		return e
	}
	return h.reload()
}
func (a *API) ClearUsage() error {
	h := a.h
	h.quick.mu.Lock()
	defer h.quick.mu.Unlock()
	if _, err := h.db.Exec("DELETE FROM usage"); err != nil {
		return err
	}
	return h.reload()
}
func (a *API) Shortcuts() map[string]any {
	s := &a.h.quick
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"inventory": s.inventory, "custom": s.custom}
}
func (a *API) Hotkey(key string) error {
	h := a.h
	s := &h.quick
	s.hot.Lock()
	defer s.hot.Unlock()
	h.mu.Lock()
	capture := h.cfg.Capture
	h.mu.Unlock()
	if err := platform.CheckDistinctKeys(key, capture.SnipKey, capture.RecordKey); err != nil {
		return err
	}
	set := func(k string) error {
		return h.shell.Call(func() error { return s.window.Hotkey.Register(h.shell.Handle, k) })
	}
	if err := set(key); err != nil {
		return err
	}
	h.mu.Lock()
	old := h.cfg.Hotkey
	v := h.cfg
	v.Hotkey = key
	err := h.save(v)
	if err == nil {
		s.hotErr = ""
	}
	h.mu.Unlock()
	if err != nil {
		set(old)
	}
	return err
}
func (a *API) Quick() { h := a.h; h.shell.Do(func() { h.quick.window.Toggle() }) }

func (a *API) WebsiteIcons(enabled bool) error {
	h := a.h
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.cfg
	c.WebsiteIcons = enabled
	return h.save(c)
}

// Only return icons for IDs in the catalog. The WebView cannot ask this
// endpoint to fetch an arbitrary URL or read an arbitrary local file.
func (a *API) ShortcutIcons(ids []string) map[string]platform.IconView {
	out := make(map[string]platform.IconView)
	s := &a.h.quick
	if s.window == nil || s.window.Icons == nil {
		return out
	}
	for _, id := range ids {
		if v, ok := s.catalog.Lookup(id); ok {
			if icon := s.window.Icons.View(v); icon.Data != "" {
				out[id] = icon
			}
		}
	}
	return out
}
func (a *API) Open(id string) error {
	v, ok := a.h.quick.catalog.Lookup(id)
	if !ok {
		return errors.New("项目已变更，请刷新")
	}
	return a.h.execute(v, "open")
}

func (a *API) ShortcutMenu(id string) ([]platform.Action, error) {
	v, ok := a.h.quick.catalog.Lookup(id)
	if !ok || !validKind(v.Kind) {
		return nil, errors.New("快捷项已变更，请刷新")
	}
	return platform.ShortcutActions(v), nil
}

// Recheck the catalog and permitted actions on selection. Never accept a
// program path, verb or arbitrary command line from the panel.
func (a *API) ShortcutAction(id, action string) error {
	v, ok := a.h.quick.catalog.Lookup(id)
	if ok && validKind(v.Kind) && action != "" {
		for _, entry := range platform.ShortcutActions(v) {
			if action == entry.ID {
				return a.h.execute(v, action)
			}
		}
	}
	return errors.New("该项目不支持此操作，请刷新后重试")
}

func (h *Hub) execute(v search.Item, mode string) error {
	if mode == "copy" {
		return h.shell.Copy(v.Target)
	}
	if mode == "folder" {
		if !platform.Local(v.Target) {
			return errors.New("此项没有本机目录")
		}
		return platform.Launch(search.File(filepath.Dir(v.Target), true, 0, 0))
	}
	if mode != "open" {
		started, err := platform.LaunchAlternate(v, mode)
		if err != nil || !started {
			return err
		}
		return h.recordUse(v)
	}
	if v.Kind == "命令" {
		switch v.Target {
		case "snip", "record":
			if e := h.Binding().CaptureAction(v.Target); e != nil {
				return e
			}
		case "shutdown":
			h.action("schedule")
		case "keepalive":
			h.action("power")
		case "file", "bookmark":
			h.shell.Do(func() { h.quick.window.Show(v.Target + " ") })
		case "settings", "shortcuts", "home", "logs", "plugins":
			h.action(v.Target)
		default:
			if !strings.HasPrefix(v.Target, "shutdown ") {
				return errors.New("无效命令")
			}
			at := strings.TrimPrefix(v.Target, "shutdown ")
			if !platform.Confirm("将今天的关机时间设为 " + at + "？") {
				return nil
			}
			if e := h.Binding().Plan("set", time.Now().Format(scheduler.Date), at, 0); e != nil {
				return e
			}
			h.action("schedule")
			return nil
		}
	} else if validKind(v.Kind) {
		if e := platform.Launch(v); e != nil {
			return e
		}
	} else {
		return errors.New("没有可靠的启动入口")
	}
	return h.recordUse(v)
}
func (h *Hub) recordUse(v search.Item) error {
	if h.pending("shortcuts") {
		return nil // Built-in commands can run before the history store opens.
	}
	s := &h.quick
	s.mu.Lock()
	defer s.mu.Unlock()
	var u search.Usage
	var file string
	if v.IsFile() && v.Source != "自定义" {
		raw, _ := json.Marshal(v)
		file = string(raw)
	}
	e := h.db.QueryRow("INSERT INTO usage VALUES(?,1,?,?) ON CONFLICT(id) DO UPDATE SET hits=hits+1,last=excluded.last,file=excluded.file RETURNING hits,last", v.ID, time.Now().UnixMilli(), file).Scan(&u.Hits, &u.Last)
	if e != nil && e != sql.ErrNoRows {
		return e
	}
	s.catalog.Used(v.ID, u)
	if file != "" {
		if _, err := h.db.Exec("DELETE FROM usage WHERE file<>'' AND id NOT IN (SELECT id FROM usage WHERE file<>'' ORDER BY last DESC LIMIT 100)"); err != nil {
			return err
		}
		if err := h.reload(); err != nil {
			return err
		}
	}
	h.panel.Refresh()
	return nil
}
func (h *Hub) quickState(hotErr string, loading bool) map[string]any {
	s := &h.quick
	return map[string]any{"recent": s.catalog.Search(context.Background(), "", 9), "scanning": loading || s.scanning.Load(), "apps": s.apps.Load(), "hotErr": hotErr}
}
