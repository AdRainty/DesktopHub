package keepalive

import (
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakePower struct {
	session                  Session
	idle                     time.Duration
	sessionErr, idleErr, err error
	releaseErr               error
	fallback                 string
	result                   PulseResult
	sent                     []config.Power
	power                    bool
	after                    time.Duration
}

func (d *fakePower) Session() (Session, error)    { return d.session, d.sessionErr }
func (d *fakePower) Idle() (time.Duration, error) { return d.idle, d.idleErr }
func (d *fakePower) Request(bool) (PowerRequest, error) {
	d.power = true
	return PowerRequest{Label: "电源请求生效", Detail: d.fallback, Release: func() error { d.power = false; return d.releaseErr }}, nil
}
func (d *fakePower) Pulse(p config.Power) (PulseResult, error) {
	d.sent = append(d.sent, p)
	d.idle = d.after
	return d.result, d.err
}

func fixture(t *testing.T) (*Controller, *fakePower, *[]Entry) {
	t.Helper()
	d := &fakePower{session: Session{Active: true}}
	c := &Controller{Bus: &eventbus.Bus{}, Driver: d}
	var history []Entry
	c.Bus.On("keepalive", func(v any) { history = append(history, v.(Entry)) })
	c.Connect()
	p := config.Default().Power
	p.Mode = "scroll"
	p.Enabled = true
	c.Configure(p)
	return c, d, &history
}

func TestContinuousIdleAndEveryAttempt(t *testing.T) {
	c, d, log := fixture(t)
	now := time.Now()
	if len(d.sent) != 0 || c.Status != "等待用户空闲" {
		t.Fatal("must not type on enable")
	}
	d.idle = 239 * time.Second
	c.Sync(now)
	if len(d.sent) != 0 || c.NextCheck(now) != time.Second {
		t.Fatal("next check at 240s", c.NextCheck(now))
	}
	d.idle = 0
	c.Sync(now.Add(time.Second))
	if len(d.sent) != 0 {
		t.Fatal("activity must postpone input")
	}
	d.idle = 4 * time.Minute
	d.after = 31 * time.Millisecond
	due := now.Add(241 * time.Second)
	c.Sync(due)
	d.idle = 9 * time.Minute // Some drivers accept the event without resetting idle.
	c.Sync(due.Add(239 * time.Second))
	if len(d.sent) != 1 || d.sent[0].Mode != "scroll" || c.NextCheck(due.Add(239*time.Second)) != time.Second {
		t.Fatal("spacing", d.sent)
	}
	c.Sync(due.Add(240 * time.Second))
	if len(d.sent) != 2 || c.Stats.Sent != 2 {
		t.Fatalf("stats %+v", c.Stats)
	}
	n := 0
	for _, r := range *log {
		if r.Event == "保活输入" {
			n++
			for _, word := range []string{"Scroll Lock", "240 秒", "发送前空闲", "即时空闲 31 毫秒"} {
				if !strings.Contains(r.Detail, word) {
					t.Errorf("no %s in %s", word, r.Detail)
				}
			}
		}
	}
	if n != 2 {
		t.Fatal("consecutive attempts missing", *log)
	}
}

func TestSwitchIntervalAndPostponeWithoutBurst(t *testing.T) {
	c, d, _ := fixture(t)
	p := c.Config
	p.ScrollInterval = 251
	p.Interval = 17
	p.RestoreScrollLock = true
	c.Configure(p)
	d.idle = 250 * time.Second
	now := time.Now()
	c.Sync(now)
	if len(d.sent) != 0 || c.NextCheck(now) != time.Second {
		t.Fatal("custom interval rounded")
	}
	d.idle = 251 * time.Second
	c.Sync(now.Add(time.Second))
	d.idle = 10 * time.Hour
	c.Sync(now.Add(10 * time.Hour))
	c.Sync(now.Add(10 * time.Hour))
	if len(d.sent) != 2 || !d.sent[0].RestoreScrollLock {
		t.Fatal("missed intervals must not replay", d.sent)
	}
	p.Mode = "input"
	c.Configure(p)
	d.idle = 17 * time.Second
	c.Sync(now.Add(11 * time.Hour))
	if len(d.sent) != 3 || d.sent[2].Mode != "input" {
		t.Fatal("mouse interval", d.sent)
	}
	p.Enabled = false
	c.Configure(p)
	d.idle = time.Hour
	c.Sync(now.Add(12 * time.Hour))
	if len(d.sent) != 3 {
		t.Fatal("input while disabled")
	}
}

func TestPowerLockSuspendAndShutdown(t *testing.T) {
	c, d, _ := fixture(t)
	p := c.Config
	p.Mode = "auto"
	c.Configure(p)
	if !d.power {
		t.Fatal("no power request")
	}
	c.Bus.Publish("session", SessionEvent{Detail: "其他信息"})
	if !d.power {
		t.Fatal("neutral notification released request")
	}
	c.Bus.Publish("session", SessionEvent{Pause: "会话已锁定", Detail: "锁屏"})
	if d.power || c.Status != "会话已锁定" {
		t.Fatal(c.Status)
	}
	c.Sync(time.Now()) // WTS may still report the previous desktop.
	if d.power {
		t.Fatal("lock did not hold")
	}
	c.Sleep(true)
	c.Bus.Publish("session", SessionEvent{Refresh: true})
	c.Bus.Publish("shutdown", nil)
	c.Sleep(false)
	if d.power {
		t.Fatal("wake overrode pending shutdown")
	}
	c.Bus.Publish("failed", nil)
	if !d.power {
		t.Fatal("failed shutdown did not restore request")
	}
	c.EndSession(true, "结束")
	c.Sync(time.Now())
	if d.power {
		t.Fatal("end session did not hold")
	}
	c.EndSession(false, "取消")
	if !d.power {
		t.Fatal("Windows cancellation did not restore request")
	}
	p.Mode = "scroll"
	c.Configure(p)
	c.Bus.Publish("session", SessionEvent{Pause: "会话已断开"})
	d.idle = time.Hour
	c.Sync(time.Now())
	if len(d.sent) != 0 || d.power {
		t.Fatal("disconnected input")
	}
	d.session = Session{State: "会话已锁定", Detail: "会话已锁定 · Flags=0"}
	c.Bus.Publish("session", SessionEvent{Refresh: true})
	if len(d.sent) != 0 || c.Status != "会话已锁定" {
		t.Fatal("connected but still locked")
	}
}

func TestPulseDiagnosticsAndErrorRecovery(t *testing.T) {
	c, d, log := fixture(t)
	now := time.Now()
	d.sessionErr = errors.New("WTS 5")
	c.Sync(now)
	if c.Status != "会话查询失败" || !strings.Contains((*log)[len(*log)-1].Detail, "WTS 5") {
		t.Fatal(*log)
	}
	d.sessionErr = nil
	d.idleErr = errors.New("idle 42")
	c.Sync(now)
	c.Sync(now)
	if !strings.Contains((*log)[len(*log)-1].Detail, "idle 42") {
		t.Fatal(*log)
	}
	d.idleErr = nil
	for i, tc := range []struct {
		result PulseResult
		err    error
		text   string
	}{
		{PulseResult{}, errors.New("Win32 5"), "Win32 5"},
		{PulseResult{Skipped: "操作中", Sampled: true}, nil, "检查时空闲 0 秒 · 跳过 · 操作中"},
		{PulseResult{Simulated: true}, nil, "未发送输入"},
		{PulseResult{}, nil, "Windows 已接收"},
	} {
		d.result, d.err, d.idle = tc.result, tc.err, time.Hour
		c.Sync(now.Add(time.Duration(i) * 4 * time.Minute))
		if !strings.Contains(c.Stats.Last, tc.text) {
			t.Fatal(c.Stats)
		}
	}
	s := c.Stats
	if s.Failed != 1 || s.Sent != 1 || s.Simulated != 1 || s.Skipped != 1 || s.LastAt == "" {
		t.Fatal(s)
	}
}

func TestPowerFallbackAndReleaseDiagnostics(t *testing.T) {
	c, driver, log := fixture(t)
	driver.fallback = "PowerSetRequest Win32 5"
	driver.releaseErr = errors.New("PowerClearRequest Win32 6")
	p := c.Config
	p.Mode = "auto"
	c.Configure(p)
	c.Bus.Publish("shutdown", nil)
	var fallback, release bool
	for _, entry := range *log {
		fallback = fallback || strings.Contains(entry.Detail, driver.fallback)
		release = release || strings.Contains(entry.Detail, driver.releaseErr.Error())
		if strings.Contains(entry.Detail, "已释放电源请求") {
			t.Fatal("failed release reported as successful", entry)
		}
	}
	if !fallback || !release || int(c.Stats.LogCount) != len(*log) {
		t.Fatal(*log, c.Stats)
	}
}
