package config

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCaptureMigration(t *testing.T) {
	c := Default()
	c.Schedule.Enabled = false
	c.Schedule.Daily = "21:05"
	c.Power.Interval = 75
	c.Hotkey = "Shift+F6"
	raw, _ := json.Marshal(c)
	var previous map[string]json.RawMessage
	json.Unmarshal(raw, &previous)
	delete(previous, "Capture")
	raw, _ = json.Marshal(previous)
	next, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(c, next) {
		t.Fatalf("migration changed settings %+v %v", next, err)
	}
	next.Capture = Capture{FPS: 15}
	raw, _ = json.Marshal(next)
	round, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(next, round) {
		t.Fatal("disabled keys or cursor not preserved", round, err)
	}
	for _, bad := range []int{-1, 0, 1, 16, 999999} {
		round.Capture.FPS = bad
		if round.Validate() == nil {
			t.Fatal("accepted fps", bad)
		}
	}
}

func TestWebsiteIconSettingMigration(t *testing.T) {
	c := Default()
	c.Schedule.Enabled = false
	raw, _ := json.Marshal(c)
	var old map[string]json.RawMessage
	json.Unmarshal(raw, &old)
	delete(old, "WebsiteIcons")
	raw, _ = json.Marshal(old)
	next, err := Decode(raw)
	if err != nil || !reflect.DeepEqual(next, c) {
		t.Fatal("website icon migration", err)
	}
	c.WebsiteIcons = false
	raw, _ = json.Marshal(c)
	if next, err = Decode(raw); err != nil || next.WebsiteIcons {
		t.Fatal("offline setting not preserved")
	}
}

func TestDistributionDefaults(t *testing.T) {
	s, e := Read(filepath.Join("..", "..", "config", "default.json"))
	if e != nil || !reflect.DeepEqual(s, Default()) {
		t.Fatal(e, s)
	}
}

func TestScrollLockMigration(t *testing.T) {
	old := Default()
	old.Power = Power{Mode: "input", Enabled: true, Interval: 75}
	raw, _ := json.Marshal(old)
	var legacy map[string]any
	json.Unmarshal(raw, &legacy)
	delete(legacy["Power"].(map[string]any), "ScrollInterval")
	delete(legacy["Power"].(map[string]any), "RestoreScrollLock")
	raw, _ = json.Marshal(legacy)
	got, err := Decode(raw)
	old.Power.ScrollInterval = 240
	if err != nil || !reflect.DeepEqual(got, old) {
		t.Fatalf("legacy settings: %+v %v", got.Power, err)
	}
	got.Power.Mode = "scroll"
	got.Power.RestoreScrollLock = true
	for _, seconds := range []int{15, 240, 251, 3600} {
		got.Power.ScrollInterval = seconds
		raw, _ = json.Marshal(got)
		round, err := Decode(raw)
		if err != nil || round.Power != got.Power || int(round.Power.Delay().Seconds()) != seconds {
			t.Fatalf("round trip %d: %#v %v", seconds, round.Power, err)
		}
	}
	for _, bad := range []int{-1, 0, 14, 3601} {
		got.Power.ScrollInterval = bad
		if got.Validate() == nil {
			t.Errorf("invalid interval accepted: %d", bad)
		}
	}
	got.Power.ScrollInterval = 240
	got.Power.Mode = "keyboard"
	if got.Validate() == nil {
		t.Error("unexpected input mode accepted")
	}
}
func TestInvalidDoesNotReplace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "test.json")
	c := Default()
	if e := Save(p, c); e != nil {
		t.Fatal(e)
	}
	c.Schedule.Daily = "25:00"
	if e := Save(p, c); e == nil {
		t.Fatal("accepted invalid time")
	}
	v, e := Read(p)
	if e != nil || v.Schedule.Daily != "20:00" {
		t.Fatal(v, e)
	}
}
