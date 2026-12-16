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

func TestDistributionDefaults(t *testing.T) {
	s, e := Read(filepath.Join("..", "..", "config", "default.json"))
	if e != nil || !reflect.DeepEqual(s, Default()) {
		t.Fatal(e, s)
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
