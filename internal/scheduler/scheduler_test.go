package scheduler

import (
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"desktophub/internal/keepalive"
	"desktophub/internal/storage"
	"errors"
	"testing"
	"time"
)

var due = time.Date(2026, 12, 14, 20, 0, 0, 0, time.Local)

func engine(t *testing.T) *Engine {
	d, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	e := &Engine{DB: d.DB, Bus: &eventbus.Bus{}, Dry: true, Schedule: config.Default().Schedule, Execute: func() error { return nil }, Record: d.Record}
	if err = e.Load(); err != nil {
		t.Fatal(err)
	}
	return e
}
func TestPriorityDelay(t *testing.T) {
	e := engine(t)
	now := due.Add(-time.Hour)
	day := now.Format(Date)
	e.Schedule.Weekly[0] = "21:30"
	if e.Next(now).Time.Hour() != 21 {
		t.Fatal("weekly")
	}
	if err := e.Set(now, day, ""); err != nil || e.Next(now).Time.Day() != 15 {
		t.Fatal(err)
	}
	if err := e.Set(now, day, "23:55"); err != nil || e.Next(now).Time.Hour() != 23 {
		t.Fatal(err)
	}
	if err := e.Delay(now, 15); err != nil || e.Next(now).Key() != "2026-12-15 00:10" {
		t.Fatal(err)
	}
	if err := e.Load(); err != nil || e.Next(now).Key() != "2026-12-15 00:10" {
		t.Fatal(err)
	}
	e.Schedule.Enabled = false
	if !e.Next(now).Time.IsZero() {
		t.Fatal("pause")
	}
}
func TestClock(t *testing.T) {
	for _, tc := range []struct {
		name  string
		gap   time.Duration
		catch bool
		want  int
	}{
		{"normal", 15 * time.Second, false, 1}, {"resume", time.Hour, false, 0}, {"missed", 0, false, 0}, {"catch", 0, true, 1}, {"clock forward", 4 * time.Hour, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := engine(t)
			count := 0
			e.Execute = func() error { count++; return nil }
			e.Schedule.CatchUp = tc.catch
			if tc.gap > 0 {
				e.Tick(due.Add(-tc.gap))
			}
			if err := e.Tick(due); err != nil {
				t.Fatal(err)
			}
			e.Tick(due.Add(time.Second))
			if count != tc.want {
				t.Fatal(count)
			}
			if tc.want > 0 {
				e.Load()
				e.last = time.Time{}
				e.Tick(due)
				if count != 1 {
					t.Fatal("duplicate")
				}
			}
		})
	}
}
func TestReminderEdit(t *testing.T) {
	e := engine(t)
	n := 0
	e.Bus.On("reminder", func(any) { n++ })
	e.Tick(due.Add(-9 * time.Minute))
	e.Tick(due.Add(-8 * time.Minute))
	if n != 1 {
		t.Fatal(n)
	}
	e.Schedule.Daily = "21:00"
	e.Reset()
	e.Tick(due)
	if e.reminder != "" || len(e.done) != 0 {
		t.Fatal("stale")
	}
}

type driver struct {
	held, active bool
	pulses       int
	idle         time.Duration
}

func (d *driver) Session() (keepalive.Session, error) {
	return keepalive.Session{Active: d.active}, nil
}
func (d *driver) Request(bool) (keepalive.PowerRequest, error) {
	d.held = true
	return keepalive.PowerRequest{Label: "ok", Release: func() error { d.held = false; return nil }}, nil
}
func (d *driver) Idle() (time.Duration, error) { return d.idle, nil }
func (d *driver) Pulse(config.Power) (keepalive.PulseResult, error) {
	d.pulses++
	return keepalive.PulseResult{}, nil
}
func TestPowerSequence(t *testing.T) {
	e := engine(t)
	d := &driver{active: true}
	c := keepalive.Controller{Driver: d, Bus: e.Bus}
	c.Connect()
	c.Configure(config.Power{Enabled: true, Mode: "auto", Interval: 60})
	if !d.held {
		t.Fatal("no request")
	}
	e.Execute = func() error {
		if d.held {
			t.Fatal("still held")
		}
		return errors.New("denied")
	}
	if e.Run(due, "manual") == nil || !d.held {
		t.Fatal("not restored")
	}
	d.active = false
	e.Bus.Publish("session", keepalive.SessionEvent{Pause: "会话已锁定"})
	if d.held {
		t.Fatal("locked")
	}
	d.active = true
	e.Bus.Publish("session", keepalive.SessionEvent{Refresh: true})
	c.Configure(config.Power{Enabled: true, Mode: "input", Interval: 60})
	if d.pulses != 0 {
		t.Fatal("user active")
	}
	d.idle = time.Minute
	c.Sync(due)
	c.Sync(due.Add(10 * time.Second))
	if d.pulses != 1 {
		t.Fatal(d.pulses)
	}
}
func TestUnapproved(t *testing.T) {
	e := engine(t)
	e.Dry = false
	e.Load()
	e.Execute = func() error { t.Fatal("unapproved"); return nil }
	e.Tick(due.Add(-time.Second))
	e.Tick(due)
}
