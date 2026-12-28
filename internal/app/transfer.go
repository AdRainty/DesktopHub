package app

import (
	"desktophub/internal/config"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/scheduler"
	"desktophub/internal/search"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"

	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *API) Startup(enable bool) error {
	h := a.h
	if h.dry {
		return errors.New("模拟模式不修改启动项")
	}
	if enable && !platform.Confirm("允许当前用户登录 Windows 时启动 Desktop Hub 并隐藏到托盘？") {
		return errors.New("已取消")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	active, e := platform.Startup(h.portable, &enable)
	if e != nil {
		return e
	}
	h.autostart = active
	h.db.Record("登录启动", fmt.Sprint(active))
	return nil
}

type historyItem struct {
	ID         string
	Hits, Last int64
	File       string
}
type backup struct {
	Version   int
	Shortcuts []search.Item
	Dates     map[string]string
	Usage     []historyItem
}

func (h *Hub) exportData() ([]byte, error) {
	h.powerMu.Lock()
	defer h.powerMu.Unlock()
	h.quick.mu.Lock()
	defer h.quick.mu.Unlock()
	b := backup{Version: 1, Shortcuts: h.quick.custom, Dates: h.planner.State(time.Now()).Dates}
	rows, e := h.db.Query("SELECT id,hits,last,file FROM usage")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var v historyItem
		if err := rows.Scan(&v.ID, &v.Hits, &v.Last, &v.File); err != nil {
			return nil, err
		}
		b.Usage = append(b.Usage, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.MarshalIndent(b, "", "  ")
}
func parseBackup(data []byte) (backup, error) {
	var b backup
	err := json.Unmarshal(data, &b)
	bad := errors.New("备份内容无效")
	if err != nil || b.Version != 1 || b.Dates == nil || b.Shortcuts == nil {
		return b, bad
	}
	for _, v := range b.Shortcuts {
		if _, e := uuid.Parse(v.ID); e != nil || !validKind(v.Kind) || v.Source != "自定义" || v.Name == "" || v.Target == "" {
			return b, bad
		}
		if v.Kind == "网址" {
			if err := platform.Validate(v); err != nil {
				return b, err
			}
		} else if !platform.Local(v.Target) {
			return b, bad
		}
	}
	for day, at := range b.Dates {
		if _, e := time.Parse(scheduler.Date, day); e != nil || at != "" && !config.ValidTime(at) {
			return b, bad
		}
	}
	for _, r := range b.Usage {
		if len(r.ID) > 64 || r.Hits < 0 || r.Last < 0 {
			return b, bad
		}
		if r.File != "" {
			var v search.Item
			if json.Unmarshal([]byte(r.File), &v) != nil || !v.IsFile() || !platform.Local(v.Target) || v.ID != r.ID || v.Args != "" || v.Dir != "" {
				return b, bad
			}
		}
	}
	return b, nil
}
func (h *Hub) restore(b backup) error {
	h.powerMu.Lock()
	defer h.powerMu.Unlock()
	h.quick.mu.Lock()
	defer h.quick.mu.Unlock()
	if h.planner.State(time.Now()).Pending {
		return errors.New("正在执行关机，请稍后重试")
	}
	tx, e := h.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("DELETE FROM plans; DELETE FROM shortcuts; DELETE FROM usage; DELETE FROM state WHERE name='authorized'"); e != nil {
		return e
	}
	for _, v := range b.Shortcuts {
		data, _ := json.Marshal(v)
		if _, e = tx.Exec("INSERT INTO shortcuts VALUES(?,?)", v.ID, data); e != nil {
			return e
		}
	}
	for day, at := range b.Dates {
		if _, e = tx.Exec("INSERT INTO plans VALUES(?,?)", day, at); e != nil {
			return e
		}
	}
	for _, v := range b.Usage {
		if _, e = tx.Exec("INSERT INTO usage VALUES(?,?,?,?)", v.ID, v.Hits, v.Last, v.File); e != nil {
			return e
		}
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	if e = h.planner.Load(); e != nil {
		return e
	}
	h.planner.Reset()
	if e = h.reload(); e != nil {
		return e
	}
	h.db.Record("恢复数据", "快捷项、日期计划与使用记录已恢复")
	return nil
}
func (h *Hub) importConfig(c config.Settings) error {
	h.quick.hot.Lock()
	defer h.quick.hot.Unlock()
	if e := validateCapture(c); e != nil {
		return e
	}
	if h.screen.Status().Phase != "" {
		return errors.New("请先完成当前截图或录屏再导入配置")
	}
	for _, root := range c.Index.Roots {
		if !platform.SafeRoot(root) {
			return errors.New("导入配置含不可用目录")
		}
	}
	c.Power.Enabled = false
	c.Schedule.Enabled = false
	h.mu.Lock()
	h.powerMu.Lock()
	if err := h.planner.Authorize(false); err != nil {
		h.powerMu.Unlock()
		h.mu.Unlock()
		return err
	}
	if err := h.save(c); err != nil {
		h.powerMu.Unlock()
		h.mu.Unlock()
		return err
	}
	h.power.Configure(c.Power)
	h.planner.Schedule = c.Schedule
	h.planner.Reset()
	h.powerMu.Unlock()
	e := h.applyIndex(c.Index, true)
	h.mu.Unlock()
	var launcherErr error
	keysErr := h.shell.Call(func() error {
		// Release the old binding first so an import may swap shortcuts.
		h.quick.window.Hotkey.Close()
		screenErr := h.screen.Reload(c.Capture)
		launcherErr = h.quick.window.Hotkey.Register(h.shell.Handle, c.Hotkey)
		return errors.Join(screenErr, launcherErr)
	})
	h.mu.Lock()
	h.quick.hotErr = ""
	if launcherErr != nil {
		h.quick.hotErr = launcherErr.Error()
	}
	h.mu.Unlock()
	if e != nil {
		return e
	}
	if keysErr != nil {
		return fmt.Errorf("配置已导入，快捷键需重新设置 %w", keysErr)
	}
	h.db.Record("导入设置", "已暂停自动关机和保活")
	return nil
}
func (a *API) Transfer(kind, path string) error {
	h := a.h
	var e error
	if kind == "settings" || kind == "backup" || kind == "keepalive" {
		if !platform.Local(path) || !strings.EqualFold(filepath.Ext(path), ".json") || strings.HasPrefix(strings.ToLower(filepath.Clean(path)), strings.ToLower(h.root)+"\\") {
			return errors.New("请在数据目录外另存为本机 JSON 文件")
		}
		var data []byte
		if kind == "keepalive" {
			data, e = h.exportPower()
		} else if kind == "settings" {
			h.mu.Lock()
			data, e = json.MarshalIndent(h.cfg, "", "  ")
			h.mu.Unlock()
		} else {
			data, e = h.exportData()
		}
		if e != nil {
			return e
		}
		return config.Atomic(path, data)
	}
	if kind != "load" && kind != "restore" {
		return errors.New("操作无效")
	}
	if !platform.Local(path) {
		return errors.New("仅支持本机目录")
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, (32<<20)+1))
	if e != nil {
		return e
	}
	if len(data) > 32<<20 {
		return errors.New("超过 32 MB 限制")
	}
	if kind == "load" {
		c, err := config.Decode(data)
		if err != nil {
			return err
		}
		if !platform.Confirm("确认导入并替换设置？将暂停关机和保活、重建索引。仅导入可信文件。") {
			return errors.New("已取消")
		}
		return h.importConfig(c)
	}
	b, e := parseBackup(data)
	if e != nil {
		return e
	}
	if !platform.Confirm("确认替换已有快捷项、日期计划和使用记录？将撤销关机授权。请只使用自己的可信备份。") {
		return errors.New("已取消")
	}
	return h.restore(b)
}
