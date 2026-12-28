package app

import (
	"bytes"
	"context"
	"desktophub/internal/config"
	"desktophub/internal/keepalive"
	platform "desktophub/internal/platform/windows"
	"desktophub/internal/storage"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A deterministic Windows idle sample with the production dry-run driver.
// Leave the actual scheduler, clock, event bus and database in the loop.
type idleSession struct{ platform.Power }

func (idleSession) Idle() (time.Duration, error)        { return time.Hour, nil }
func (idleSession) Session() (keepalive.Session, error) { return keepalive.Session{Active: true}, nil }

func TestPowerTimer(t *testing.T) {
	if os.Getenv("HUB_CHECK_POWER") != "1" {
		t.Skip("opt-in wall clock test")
	}
	h, err := newTestHub(t.TempDir(), "test", true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Second)
	defer cancel()
	h.planner.Schedule.Enabled = false
	h.power.Driver = idleSession{platform.Power{Dry: true}}
	var samples []time.Time
	h.bus.On("keepalive", func(v any) {
		row := v.(keepalive.Entry)
		if row.Event == "保活输入" {
			samples = append(samples, time.Now())
			if len(samples) == 2 {
				cancel()
			}
		}
		h.db.Record(row.Event, row.Detail)
	})
	p := h.cfg.Power
	p.Mode, p.Enabled, p.ScrollInterval = "scroll", true, 17
	h.power.Configure(p)
	h.powerLoop(ctx)
	history, err := h.db.PowerHistory()
	if err != nil || len(samples) != 2 || h.power.Stats.Simulated != 2 || len(history) < 2 || history[0].Event != "保活输入" || history[1].Event != "保活输入" {
		t.Fatal("expected two consecutive dry-run entries", history, err)
	}
	delta := samples[1].Sub(samples[0])
	t.Log("interval between simulated attempts", delta)
	if delta < 17*time.Second-50*time.Millisecond || delta > 19*time.Second {
		t.Fatal("17-second cadence was not respected")
	}
}

func TestPowerDiagnosticsScope(t *testing.T) {
	root, dest := t.TempDir(), t.TempDir()
	h, err := newTestHub(root, "test", true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.db.Close()
	h.cfg.Index.Roots = []string{`C:\PRIVATE-INDEX`}
	h.cfg.Capture.Directory = `C:\PRIVATE-CAPTURE`
	h.cfg.Power.Mode, h.cfg.Power.ScrollInterval = "scroll", 251
	h.power.Status = "等待用户空闲"
	h.power.Stats = keepalive.Stats{Simulated: 2, Last: "演练完成"}
	h.db.Record("保活配置", "Scroll Lock")
	h.db.Record("打开", "PRIVATE-LAUNCHER")
	h.db.Record("保活会话", "锁屏")
	for _, method := range []string{"PowerHistory", "ShutdownHistory"} {
		if _, err := h.dispatch(method, []json.RawMessage{json.RawMessage(`"arbitrary"`)}); err == nil {
			t.Fatal("unexpected arguments accepted", method)
		}
	}
	result, err := h.dispatch("PowerHistory", nil)
	if err != nil || len(result.([]storage.Entry)) != 2 {
		t.Fatal(result, err)
	}
	api := h.Binding()
	for _, path := range []string{filepath.Join(root, "settings.json"), filepath.Join(dest, "diagnostics.txt"), "relative.json"} {
		if err := api.Transfer("keepalive", path); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
	path := filepath.Join(dest, "diagnostics.json")
	if err := api.Transfer("keepalive", path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("PRIVATE-")) {
		t.Fatal("unrelated data in diagnostics", err)
	}
	var report struct {
		Generated string
		DryRun    bool
		Power     config.Power
		Status    string
		Stats     keepalive.Stats
		Events    []storage.Entry
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.RFC3339, report.Generated); err != nil || !report.DryRun || report.Power != h.cfg.Power ||
		report.Status != h.power.Status || report.Stats != h.power.Stats || len(report.Events) != 2 || report.Events[0].Detail != "锁屏" {
		t.Fatal(report, err)
	}
}

func TestPowerSettingCompatibility(t *testing.T) {
	h, err := newTestHub(t.TempDir(), "test", true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer h.db.Close()
	save := func(raw string) error {
		_, err := h.dispatch("Power", []json.RawMessage{json.RawMessage(raw)})
		return err
	}
	if err := save(`{"Mode":"input","Interval":73}`); err != nil || h.cfg.Power.ScrollInterval != 240 {
		t.Fatal("legacy setting", h.cfg.Power, err)
	}
	if err := save(`{"Mode":"scroll","Interval":73,"ScrollInterval":251,"RestoreScrollLock":true}`); err != nil {
		t.Fatal(err)
	}
	if err := save(`{"Mode":"scroll","Interval":73,"ScrollInterval":1}`); err == nil {
		t.Fatal("too short")
	}
	stored, err := config.Read(h.path)
	if err != nil || stored.Power != h.cfg.Power || stored.Power.Interval != 73 || stored.Power.ScrollInterval != 251 || !stored.Power.RestoreScrollLock {
		t.Fatal(stored.Power, err)
	}
}
