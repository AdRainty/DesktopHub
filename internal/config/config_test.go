package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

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
