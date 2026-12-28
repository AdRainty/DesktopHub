package app

import (
	"desktophub/internal/scheduler"
	"desktophub/internal/search"
	"testing"
	"time"
)

func TestPortableBackup(t *testing.T) {
	h, e := newTestHub(t.TempDir(), "test", true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer h.db.Close()
	api := h.Binding()
	item := search.New("官网", "https://example.org", "网址", "")
	item.ID = ""
	item.Pinned = true
	if e = api.SaveShortcut(item); e != nil {
		t.Fatal(e)
	}
	id := h.quick.custom[0].ID
	if e = api.Plan("skip", "", "", 0); e != nil {
		t.Fatal(e)
	}
	raw, e := h.exportData()
	if e != nil {
		t.Fatal(e)
	}
	b, e := parseBackup(raw)
	if e != nil {
		t.Fatal(e)
	}
	if e = api.DeleteShortcut(id); e != nil {
		t.Fatal(e)
	}
	if e = h.restore(b); e != nil {
		t.Fatal(e)
	}
	if _, ok := h.quick.catalog.Lookup(id); !ok {
		t.Fatal("missing shortcut")
	}
	if _, ok := h.planner.State(time.Now()).Dates[time.Now().Format(scheduler.Date)]; !ok {
		t.Fatal("missing plan")
	}
	b.Shortcuts = append(b.Shortcuts, b.Shortcuts[0])
	if e = h.restore(b); e == nil {
		t.Fatal("duplicate not rejected")
	}
	if n := len(h.quick.custom); n != 1 {
		t.Fatal(n)
	}
	if _, e := parseBackup([]byte("{}")); e == nil {
		t.Fatal("empty backup")
	}
}
