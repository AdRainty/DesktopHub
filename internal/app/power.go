package app

import (
	"context"
	"desktophub/internal/config"
	"desktophub/internal/keepalive"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/scheduler"
	"errors"
	"fmt"
	"github.com/lxn/win"

	"time"
)

func (h *Hub) initPower() error {
	driver := platform.Power{Dry: h.dry}
	h.planner = &scheduler.Engine{Schedule: h.cfg.Schedule, DB: h.db.DB, Bus: &h.bus, Execute: driver.Shutdown, Record: h.db.Record, Dry: h.dry}
	if e := h.planner.Load(); e != nil {
		return e
	}
	h.power = &keepalive.Controller{Bus: &h.bus, Driver: driver}
	h.power.Connect()
	h.shell.Message = h.message
	return nil
}
func (h *Hub) message(_ win.HWND, m uint32, w, l uintptr) bool {
	switch m {
	case win.WM_COPYDATA:
		return h.files.ipc.Receive(w, l)
	case win.WM_HOTKEY:
		select {
		case <-h.ready:
		default:
			return false
		}
		if h.quick.window != nil && h.quick.window.Hotkey.Matches(w) {
			h.quick.window.Toggle()
		} else if h.quick.window != nil {
			h.quick.window.Dismiss()
			h.screen.Hotkey(w)
		}
		return true
	case 0x02B1: // WM_WTSSESSION_CHANGE
		change := platform.SessionChange(w, l)
		if change.Pause != "" {
			h.screen.Interrupt()
		}
		h.mu.Lock()
		h.bus.Publish("session", change)
		h.mu.Unlock()
		h.wake()
	case 0x0218, 0x001e: // WM_POWERBROADCAST / WM_TIMECHANGE
		if m == 0x0218 && (w == 4 || w == 6 || w == 7 || w == 18) {
			if w == 4 {
				h.screen.Interrupt()
			}
			h.mu.Lock()
			h.power.Sleep(w == 4)
			h.mu.Unlock()
		}
		h.wake()
	case win.WM_DISPLAYCHANGE:
		h.screen.Interrupt()
	case win.WM_ENDSESSION:
		if w != 0 {
			h.screen.Interrupt()
		}
		h.mu.Lock()
		h.power.EndSession(w != 0, platform.EndSessionReason(w != 0, l))
		if w == 0 {
			h.planner.Cancel("Windows 取消关机")
		}
		h.mu.Unlock()
	}
	return false
}
func (h *Hub) wake() {
	select {
	case h.changed <- struct{}{}:
	default:
	}
}
func (h *Hub) startPower() {
	if err := platform.SessionEvents(h.shell.Handle, true); err != nil {
		h.db.Record("会话通知不可用", err.Error()+" · 将定期复核")
	}
	h.bus.On("plan", func(any) { h.wake(); h.panel.Refresh() })
	h.bus.On("reminder", func(any) { h.panel.Refresh(); go h.action("schedule") })
	h.bus.On("failed", func(v any) { go platform.Alert(v.(string)); h.panel.Refresh() })
	h.bus.On("keepalive", func(v any) {
		entry := v.(keepalive.Entry)
		h.db.Record(entry.Event, entry.Detail)
		h.panel.Refresh()
	})
	h.mu.Lock()
	h.power.Configure(h.cfg.Power)
	h.mu.Unlock()
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		h.powerLoop(h.ctx)
	}()
}

func (h *Hub) powerLoop(ctx context.Context) {
	for ctx.Err() == nil {
		h.mu.Lock()
		if ctx.Err() != nil {
			h.mu.Unlock()
			return
		}
		now := time.Now()
		if err := h.planner.Tick(now); err != nil {
			h.db.Record("调度失败", err.Error())
		}
		h.power.Sync(now)
		wait := h.power.NextCheck(time.Now())
		if p := h.planner.Next(now); !p.Time.IsZero() {
			d := time.Until(p.Time)
			if d > 0 && d < wait {
				wait = d
			}
		}
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-h.changed:
		case <-time.After(wait):
		}
	}
}
func (a *API) Schedule(c config.Schedule) error {
	h := a.h
	if c.CatchUp && !h.dry && !platform.Confirm("开启补偿后，当天已错过的计划可能在重启或唤醒时立即关机。确认开启？") {
		return errors.New("已取消")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	v := h.cfg
	v.Schedule = c
	if err := h.save(v); err != nil {
		return err
	}
	h.planner.Schedule = c
	h.planner.Reset()
	h.db.Record("计划配置", fmt.Sprintf("每日 %s，启用 %t，每周 %v，提醒 %v，补偿 %t", c.Daily, c.Enabled, c.Weekly, c.Reminders, c.CatchUp))
	return nil
}
func (a *API) Power(c config.Power) error {
	h := a.h
	if err := c.Validate(); err != nil {
		return err
	}
	if c.Input() && c.Enabled && !h.dry {
		input := "发送零位移鼠标事件"
		if c.Mode == "scroll" {
			input = "按下并释放一次 Scroll Lock，会切换滚动锁定，可能影响 Excel 方向键"
			if c.RestoreScrollLock {
				input = "连按两次 Scroll Lock 以恢复原状态，应用仍可能收到按键"
			}
		}
		if !platform.Confirm(fmt.Sprintf("仅限管理员允许的会话。空闲满 %d 秒后%s。锁屏或断开后暂停。\n\n确认已获授权并启用？", int(c.Delay()/time.Second), input)) {
			return errors.New("已取消")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	v := h.cfg
	v.Power = c
	if err := h.save(v); err != nil {
		return err
	}
	h.power.Configure(c)
	h.wake()
	return nil
}
func (a *API) Plan(action, day, at string, n int) error {
	h := a.h
	if !h.dry {
		if action == "now" && !platform.Confirm("确认立即关闭这台 Windows 电脑？请先保存工作。") {
			return errors.New("已取消")
		}
		if action == "authorize" && !platform.Confirm("授权 Desktop Hub 在计划时间实际关闭这台 Windows 电脑？授权保存在本地，可随时撤销。") {
			return errors.New("已取消")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	switch action {
	case "authorize", "revoke":
		return h.planner.Authorize(action == "authorize")
	case "set":
		return h.planner.Set(now, day, at)
	case "skip":
		return h.planner.Set(now, now.Format(scheduler.Date), "")
	case "delay":
		return h.planner.Delay(now, n)
	case "now":
		return h.planner.Run(now, "手动关机")
	}
	return errors.New("未知计划操作")
}
func (h *Hub) powerMenu() []platform.Action {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := "自动关机已暂停"
	p := h.planner.Next(time.Now())
	if !p.Time.IsZero() {
		next = "计划 " + p.Key()
		if !h.planner.State(time.Now()).Authorized {
			next += " (待授权)"
		}
	}
	power := "开启保活"
	if h.cfg.Power.Enabled {
		power = "关闭保活"
	}
	return []platform.Action{{Title: next, ID: "schedule"}, {Title: "修改今日时间…", ID: "schedule"}, {Title: "延迟 15 分钟", ID: "delay"}, {Title: "跳过今天", ID: "skip"}, {Title: power, ID: "toggle"}}
}
