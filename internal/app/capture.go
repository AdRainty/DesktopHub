package app

import (
	"desktophub/internal/config"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/search"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func (h *Hub) startCapture() {
	s := &h.screen
	s.Context = h.ctx
	s.Shell = h.shell
	s.DefaultDir = platform.DefaultCaptureDir(h.root, h.portable || h.dry)
	s.Changed = h.panel.Refresh
	if err := h.shell.Call(func() error { return s.Init(h.cfg.Capture) }); err != nil {
		h.db.Record("截图与录屏", err.Error())
	}
	h.bus.On("shutdown", func(any) { h.shell.Do(s.Interrupt) })
}

func (h *Hub) captureMenu() []platform.Action {
	status := h.screen.Status()
	items := []platform.Action{}
	switch status.Phase {
	case "":
		items = append(items, platform.Action{Title: "框选截图", ID: "snip"}, platform.Action{Title: "区域录屏", ID: "record"})
	case "snip", "record":
		items = append(items, platform.Action{Title: "取消框选", ID: "cancel"})
	case "recording", "paused", "starting":
		items = append(items, platform.Action{Title: "停止录屏并保存", ID: "stop"})
		if status.Phase != "starting" {
			label := "暂停录屏"
			if status.Phase == "paused" {
				label = "继续录屏"
			}
			items = append(items, platform.Action{Title: label, ID: "pause"})
		}
	case "finishing":
		items = append(items, platform.Action{Title: "正在保存录屏…"})
	}
	if status.Pins > 0 {
		items = append(items, platform.Action{Title: "关闭全部贴图", ID: "unpin"})
	}
	return items
}

func (a *API) CaptureAction(action string) error {
	h := a.h
	if action == "lastFolder" {
		path := h.screen.Status().LastFile
		if path == "" || !platform.SafeRoot(filepath.Dir(path)) {
			return errors.New("最近保存的目录不可用")
		}
		return platform.Launch(search.File(filepath.Dir(path), true, 0, 0))
	}
	if action == "folder" {
		dir := h.screen.Status().Directory
		if err := platform.EnsureCaptureDir(dir); err != nil {
			return err
		}
		return platform.Launch(search.File(dir, true, 0, 0))
	}
	return h.shell.Call(func() error {
		if action == "snip" || action == "record" {
			h.quick.window.Dismiss()
		}
		return h.screen.Action(action)
	})
}

func validateCapture(c config.Settings) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := platform.CheckDistinctKeys(c.Hotkey, c.Capture.SnipKey, c.Capture.RecordKey); err != nil {
		return err
	}
	if dir := c.Capture.Directory; dir != "" {
		if !platform.SafeRoot(dir) {
			return errors.New("请选择可用的本机目录，不支持网络路径和链接目录")
		}
		if f, e := os.Stat(dir); e != nil || !f.IsDir() {
			return errors.New("保存目录不可用")
		}
	}
	return nil
}

func (a *API) CaptureOptions(opts config.Capture) error {
	h := a.h
	h.quick.hot.Lock()
	defer h.quick.hot.Unlock()
	opts.SnipKey = strings.TrimSpace(opts.SnipKey)
	opts.RecordKey = strings.TrimSpace(opts.RecordKey)
	h.mu.Lock()
	cfg := h.cfg
	h.mu.Unlock()
	old := cfg.Capture
	cfg.Capture = opts
	if err := validateCapture(cfg); err != nil {
		return err
	}
	if err := h.shell.Call(func() error { return h.screen.Configure(opts) }); err != nil {
		return err
	}
	h.mu.Lock()
	cfg = h.cfg
	cfg.Capture = opts
	err := h.save(cfg)
	h.mu.Unlock()
	if err != nil {
		h.shell.Call(func() error { return h.screen.Reload(old) })
	}
	return err
}
