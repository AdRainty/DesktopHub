package storage

import (
	"desktophub/internal/config"
	"desktophub/internal/eventbus"
	"os"
	"path/filepath"
	"testing"
)

func TestMigration(t *testing.T) {
	root := t.TempDir()
	d, e := Open(root)
	if e != nil {
		t.Fatal(e)
	}
	d.Record("test", "ok")
	d.Close()
	d, e = Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if d.History()[0].Detail != "ok" {
		t.Fatal("lost record")
	}
}
func TestRecovery(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s")
	s, _, e := config.Load(p)
	if e != nil || !s.Schedule.Enabled {
		t.Fatal(e)
	}
	s.Theme = "dark"
	if e = config.Save(p, s); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(p, []byte("{"), 0600)
	s, m, e := config.Load(p)
	if e != nil || m == "" || s.Schedule.Enabled || s.Theme != "system" {
		t.Fatal(s, m, e)
	}
}
func TestSync(t *testing.T) {
	var b eventbus.Bus
	n := 0
	b.On("a", func(v any) { n = v.(int); b.Publish("b", nil) })
	b.On("b", func(any) { n++ })
	b.Publish("a", 1)
	if n != 2 {
		t.Fatal(n)
	}
}
