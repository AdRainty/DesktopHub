package plugins

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"desktophub/internal/connection"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

const (
	Builtin    = "builtin"
	Local      = "local"
	maxRunning = 6
)

type Item struct {
	Manifest
	Source    string `json:"source"`
	Digest    string `json:"sha256"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	Stopping  bool   `json:"stopping"`
	Update    string `json:"update,omitempty"`
	Issue     string `json:"issue,omitempty"`
}

type Preview struct {
	Package
	Previous string `json:"previous,omitempty"`
}

type Placement struct {
	Set     bool
	X, Y    int32
	Opacity int
	// Zero dimensions follow the manifest, including pre-resize layouts.
	Width  int `json:",omitempty"`
	Height int `json:",omitempty"`
}

const (
	MinWidgetWidth  = 240
	MinWidgetHeight = 140
	maxWidgetSize   = 16384
)

func (p Placement) validSize() bool {
	return p.Width == 0 && p.Height == 0 ||
		p.Width >= MinWidgetWidth && p.Width <= maxWidgetSize &&
			p.Height >= MinWidgetHeight && p.Height <= maxWidgetSize
}

// Size returns the selected size in logical pixels. A malformed stored size
// should never strand an otherwise valid widget outside the work area.
func (p Placement) Size(width, height int) (int, int) {
	if p.Width != 0 && p.validSize() {
		return p.Width, p.Height
	}
	return width, height
}

type Boot struct {
	Profile        string
	ID, Name, Page string
	Theme          string
	Width, Height  int
	Occupied       []Placement
	Restore        bool
	Connection     *connection.Policy `json:",omitempty"`
	Digest         string             `json:",omitempty"`
	Permit         string             `json:",omitempty"`
	Placement      Placement
	State          json.RawMessage
}

// Events from a child never carry the target ID. Its owning session determines
// which row may be changed. No panel APIs or arbitrary app actions are routed.
type Event struct {
	Type      string          `json:"type"`
	State     json.RawMessage `json:"state,omitempty"`
	Request   uint32          `json:"request,omitempty"`
	Placement Placement       `json:"placement,omitempty"`
}

type session struct {
	commands chan string
	cancel   context.CancelFunc
	timer    *time.Timer
	stopping bool
	ready    bool
}

type Manager struct {
	theme   string
	profile string
	mu      sync.Mutex
	db      *sql.DB
	builtin map[string]Package
	items   map[string]Item
	active  map[string]*session
	pending *Package
	changed func()
	launch  launcher
	closed  bool
	wg      sync.WaitGroup
}

func Open(root string, changed func()) (*Manager, error) {
	catalog, err := builtins()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "plugins.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	m := &Manager{theme: "system", db: db, items: map[string]Item{}, builtin: map[string]Package{}, active: map[string]*session{}, changed: changed, launch: startProcess}
	m.profile = filepath.Join(root, "PluginWebView2")
	for _, p := range catalog {
		m.builtin[p.ID] = p
	}
	if _, err = db.Exec("PRAGMA busy_timeout=3000; PRAGMA trusted_schema=OFF;" + schema); err == nil {
		err = m.load()
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return m, nil
}

func (m *Manager) load() error {
	rows, err := m.db.Query("SELECT id,source,manifest,digest,enabled FROM installed")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, meta string
		var it Item
		if err = rows.Scan(&id, &it.Source, &meta, &it.Digest, &it.Enabled); err != nil {
			return err
		}
		if json.Unmarshal([]byte(meta), &it.Manifest) != nil || it.ID != id || !version.MatchString(it.Version) || !identifier.MatchString(id) || (it.Source == Builtin) != strings.HasPrefix(id, "hub.") {
			return errors.New("已安装插件的清单损坏")
		}
		// Never resume a retired built-in from its old SQLite page. Leave
		// its data untouched for people using the previous release.
		if _, ok := m.builtin[id]; it.Source == Builtin && !ok {
			continue
		}
		it.Installed = true
		m.items[id] = it
	}
	return rows.Err()
}

func (m *Manager) List() []Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Item, 0, len(m.items)+len(m.builtin))
	for id, it := range m.items {
		if s := m.active[id]; s != nil {
			it.Stopping = s.stopping
		}
		if b, ok := m.builtin[id]; ok && compareVersion(b.Version, it.Version) > 0 {
			it.Update = b.Version
		}
		out = append(out, it)
	}
	for id, p := range m.builtin {
		if _, ok := m.items[id]; !ok {
			out = append(out, Item{Manifest: p.Manifest, Digest: p.Digest, Source: Builtin})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source == Local
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *Manager) check(p Package, source string) error {
	if strings.HasPrefix(p.ID, "hub.") && source != Builtin {
		return errors.New("hub. 是内置插件保留的 ID 前缀")
	}
	if it, ok := m.items[p.ID]; ok {
		if it.Source != source {
			return errors.New("插件来源冲突")
		}
		if (it.Connection != nil) != (p.Connection != nil) {
			return errors.New("插件的联网权限发生变化，请先卸载旧版本")
		}
		if it.Enabled || m.active[p.ID] != nil {
			return errors.New("请先停用这个插件，等待窗口关闭后再更新")
		}
		if it.Digest == p.Digest {
			return errors.New("已安装相同内容的插件")
		}
		if compareVersion(p.Version, it.Version) <= 0 {
			return fmt.Errorf("已安装 v%s，请导入更高版本", it.Version)
		}
	}
	return nil
}

// Inspect keeps a bounded in-memory snapshot, so replacing the source file
// between the review and confirmation steps cannot substitute different code.
func (m *Manager) Inspect(path string) (Preview, error) {
	p, err := ReadLocal(path)
	if err != nil {
		return Preview{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Preview{}, errors.New("插件市场已关闭")
	}
	if err = m.check(p, Local); err != nil {
		return Preview{}, err
	}
	m.pending = &p
	return Preview{Package: p, Previous: m.items[p.ID].Version}, nil
}

func (m *Manager) install(p Package, source string) error {
	if err := m.check(p, source); err != nil {
		return err
	}
	raw, _ := json.Marshal(p.Manifest)
	_, err := m.db.Exec(`INSERT INTO installed(id,source,manifest,page,digest) VALUES(?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET manifest=excluded.manifest,page=excluded.page,digest=excluded.digest,enabled=0`,
		p.ID, source, string(raw), p.Page, p.Digest)
	if err != nil {
		return err
	}
	m.items[p.ID] = Item{Manifest: p.Manifest, Source: source, Digest: p.Digest, Installed: true}
	return nil
}

// Theme changes use the existing control pipe, without restarting a widget
// or disturbing a login or unsent form.
func (m *Manager) SetTheme(theme string) {
	if theme != "system" && theme != "light" && theme != "dark" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.theme == theme {
		return
	}
	m.theme = theme
	for id, s := range m.active {
		if s.stopping {
			continue
		}
		select {
		case s.commands <- "theme:" + theme:
		default:
			// A full pipe can hold a burst of resize/show commands.
			// Retry only the latest theme while the same widget is active.
			go m.deliverTheme(id, s, theme)
		}
	}
}

func (m *Manager) deliverTheme(id string, s *session, theme string) {
	for i := 0; i < 10; i++ {
		time.Sleep(40 * time.Millisecond)
		m.mu.Lock()
		if m.closed || m.active[id] != s || s.stopping || m.theme != theme {
			m.mu.Unlock()
			return
		}
		select {
		case s.commands <- "theme:" + theme:
			m.mu.Unlock()
			return
		default:
			m.mu.Unlock()
		}
	}
}

func (m *Manager) notify() {
	if m.changed != nil {
		m.changed()
	}
}

func (m *Manager) Action(action, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("插件市场已关闭")
	}
	switch action {
	case "install":
		p, ok := m.builtin[id]
		if !ok {
			return errors.New("内置插件不存在")
		}
		return m.install(p, Builtin)
	case "import", "discard":
		p := m.pending
		if p == nil || p.Digest != id {
			return errors.New("预览已过期，请重新选择插件包")
		}
		m.pending = nil
		if action == "discard" {
			return nil
		}
		return m.install(*p, Local)
	}
	it, ok := m.items[id]
	if !ok {
		return errors.New("请先安装插件")
	}
	s := m.active[id]
	if s != nil && s.stopping {
		return errors.New("正在停止插件，请稍候")
	}
	switch action {
	case "enable":
		if s != nil {
			return errors.New("插件已启用")
		}
		return m.start(it, false)
	case "show":
		if s == nil || !s.ready {
			return errors.New("插件尚未就绪")
		}
		select {
		case s.commands <- "show":
			return nil
		default:
			return errors.New("插件窗口繁忙")
		}
	case "disable":
		if _, err := m.db.Exec("UPDATE installed SET enabled=0 WHERE id=?", id); err != nil {
			return err
		}
		it.Enabled = false
		it.Running = false
		it.Issue = ""
		m.items[id] = it
		if s != nil {
			s.stop()
		}
	case "remove":
		if s != nil || it.Enabled {
			return errors.New("请先停用插件再卸载")
		}
		if it.Connection != nil {
			if err := m.removeConnection(id); err != nil {
				return errors.New("插件连接数据仍在使用或无法删除，请稍候再试")
			}
		}
		if _, err := m.db.Exec("DELETE FROM installed WHERE id=?", id); err != nil {
			return err
		}
		delete(m.items, id)
	default:
		return errors.New("未知插件操作")
	}
	return nil
}

// Only remove our named files inside the private plugin directory.
func (m *Manager) removeConnection(id string) error {
	name := connection.Directory(id)
	root, err := os.OpenRoot(filepath.Dir(m.profile))
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return os.ErrInvalid
	}
	private, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	defer func() {
		private.Close()
		// Keep any unrelated user files. Remove only an empty directory.
		_ = root.Remove(name)
	}()
	// WebView2 can hold a cache handle briefly after the widget process
	// exits. Keep settings until the profile can be removed.
	for attempt := 0; ; attempt++ {
		err = errors.Join(private.RemoveAll("UI"), private.RemoveAll("Sessions"))
		if err == nil {
			break
		}
		if attempt >= 13 {
			return err
		}
		time.Sleep(time.Duration(min(8, attempt+1)) * 40 * time.Millisecond)
	}
	if err = private.Remove(connection.SnapshotFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (m *Manager) Resume() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	for _, it := range m.items {
		if it.Enabled && m.active[it.ID] == nil {
			if err := m.start(it, true); err != nil {
				m.failed(it, err.Error())
			}
		}
	}
}

// Previously placed windows reserve their space even during startup, before
// their child process has reported ready. Do not enumerate unrelated windows.
func (m *Manager) occupied(id string) ([]Placement, error) {
	rows, err := m.db.Query("SELECT id,placement FROM installed WHERE enabled=1 AND id<>? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Placement
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, err
		}
		it, ok := m.items[key]
		if !ok {
			continue
		}
		var pos Placement
		if json.Unmarshal([]byte(raw), &pos) == nil && (pos.Set || m.active[key] != nil) {
			pos.Width, pos.Height = pos.Size(it.Width, it.Height)
			out = append(out, pos)
		}
	}
	return out, rows.Err()
}

func (m *Manager) start(it Item, restore bool) error {
	if len(m.active) >= maxRunning {
		return fmt.Errorf("最多同时运行 %d 个插件，请先停用其他插件", maxRunning)
	}
	var meta, page, layout, state string
	if err := m.db.QueryRow("SELECT manifest,page,placement,state FROM installed WHERE id=?", it.ID).Scan(&meta, &page, &layout, &state); err != nil {
		return err
	}
	p, err := parse([]byte(meta), []byte(page))
	if err != nil || p.ID != it.ID || p.Digest != it.Digest {
		return errors.New("插件校验失败，请卸载后重新安装")
	}
	boot := Boot{Theme: m.theme, ID: it.ID, Name: it.Name, Width: it.Width, Height: it.Height, Restore: restore, Page: page, State: json.RawMessage(state)}
	boot.Profile = m.profile
	if p.Connection != nil {
		if it.Source != Local || it.Connection == nil || p.API != 2 {
			return errors.New("插件连接声明无效")
		}
		boot.Connection, boot.Digest, boot.State = p.Connection, p.Digest, json.RawMessage("{}")
		boot.Profile = filepath.Join(filepath.Dir(m.profile), connection.Directory(p.ID))
	}
	if !json.Valid(boot.State) || len(state) > MaxState || json.Unmarshal([]byte(layout), &boot.Placement) != nil {
		return errors.New("插件数据无效")
	}
	if !boot.Placement.Set {
		if boot.Occupied, err = m.occupied(it.ID); err != nil {
			return err
		}
	}
	if !restore {
		if _, err = m.db.Exec("UPDATE installed SET enabled=1 WHERE id=?", it.ID); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{commands: make(chan string, 4), cancel: cancel}
	wait, err := m.launch(ctx, boot, s.commands, func(e Event) { m.event(it.ID, s, e) })
	if err != nil {
		cancel()
		m.failed(it, "无法启动插件进程")
		return err
	}
	m.active[it.ID] = s
	it.Enabled = true
	it.Issue = ""
	m.items[it.ID] = it
	s.timer = time.AfterFunc(20*time.Second, cancel)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		err := wait()
		cancel()
		m.mu.Lock()
		s.timer.Stop()
		delete(m.active, it.ID)
		closed := m.closed
		if !closed && !s.stopping {
			issue := ""
			if err != nil || !s.ready {
				issue = "插件启动失败或异常退出，请检查 WebView2 和插件包"
			}
			m.failed(m.items[it.ID], issue)
		}
		m.mu.Unlock()
		if !closed {
			m.notify()
		}
	}()
	return nil
}

func (m *Manager) failed(it Item, reason string) {
	it.Enabled, it.Running, it.Issue = false, false, reason
	m.items[it.ID] = it
	if _, err := m.db.Exec("UPDATE installed SET enabled=0 WHERE id=?", it.ID); err != nil {
		slog.Warn("无法保存插件停用状态", "id", it.ID)
	}
}

func (s *session) stop() {
	if s.stopping {
		return
	}
	s.stopping = true
	s.timer.Stop()
	s.timer = time.AfterFunc(3*time.Second, s.cancel)
	select {
	case s.commands <- "close":
	default:
		s.cancel()
	}
}

func (m *Manager) event(id string, s *session, e Event) {
	const saveIssue = "保存插件数据失败，请检查数据目录"
	m.mu.Lock()
	notify := false
	defer func() {
		m.mu.Unlock()
		if notify {
			m.notify()
		}
	}()
	if m.active[id] != s {
		return
	}
	it := m.items[id]
	var err error
	switch e.Type {
	case "ready":
		if s.stopping || s.ready {
			return
		}
		s.timer.Stop()
		s.ready = true
		it.Running = true
	case "state":
		if it.Connection != nil {
			return
		}
		if len(e.State) <= MaxState && json.Valid(e.State) {
			var result sql.Result
			result, err = m.db.Exec("UPDATE installed SET state=? WHERE id=?", string(e.State), id)
			if err == nil && e.Request != 0 {
				var n int64
				n, err = result.RowsAffected()
				if err == nil && n != 1 {
					err = sql.ErrNoRows
				}
			}
		} else {
			if e.Request == 0 {
				return
			}
			err = errors.New("插件数据无效")
		}
		if e.Request != 0 && !s.stopping {
			kind := "saved"
			if err != nil {
				kind = "rejected"
			}
			// Do not block other windows or shutdown if this pipe is full.
			select {
			case s.commands <- fmt.Sprintf("%s:%d", kind, e.Request):
			default:
			}
		}
		if err == nil {
			if it.Issue != saveIssue {
				return
			}
			it.Issue = ""
		}
	case "placement":
		v := e.Placement
		if !v.Set || v.Opacity < 20 || v.Opacity > 100 || !v.validSize() {
			return
		}
		raw, _ := json.Marshal(v)
		_, err = m.db.Exec("UPDATE installed SET placement=? WHERE id=?", string(raw), id)
		if err == nil {
			return
		}
	case "error":
		it.Issue = "插件脚本出错，请检查插件内容"
	default:
		return
	}
	if err != nil {
		it.Issue = saveIssue
	}
	m.items[id] = it
	notify = !m.closed
}

func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	for _, s := range m.active {
		s.stop()
	}
	m.mu.Unlock()
	m.wg.Wait()
	m.db.Close()
}
