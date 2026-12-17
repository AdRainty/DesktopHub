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

func TestPowerHistoryFilterAndRetention(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, name := range []string{"程序启动", "保活配置", "保活", "会话通知不可用", "保活会话", "保活输入"} {
		d.Record(name, name)
	}
	// Filtering must happen before limiting the results to 100.
	if _, err := d.Exec(`WITH RECURSIVE series(n) AS (
		VALUES(1) UNION ALL SELECT n+1 FROM series WHERE n<120)
		INSERT INTO activity(event,detail) SELECT '其他事件',n FROM series`); err != nil {
		t.Fatal(err)
	}
	rows, err := d.PowerHistory()
	if err != nil || len(rows) != 6 || rows[0].Event != "保活输入" || rows[5].Event != "程序启动" {
		t.Fatal(rows, err)
	}
	if _, err := d.Exec(`WITH RECURSIVE series(n) AS (
		VALUES(1) UNION ALL SELECT n+1 FROM series WHERE n<4200)
		INSERT INTO activity(event,detail) SELECT '保活输入',n FROM series`); err != nil {
		t.Fatal(err)
	}
	d.pulses.Store(128)
	d.Record("保活输入", "最新输入")
	for event, want := range map[string]int{"保活输入": 4096, "保活配置": 1, "保活会话": 1, "其他事件": 120} {
		var n int
		if err := d.QueryRow("SELECT count(*) FROM activity WHERE event=?", event).Scan(&n); err != nil || n != want {
			t.Errorf("%s: kept %d, expected %d, err %v", event, n, want, err)
		}
	}
	rows, err = d.PowerHistory()
	if err != nil || len(rows) != 100 || rows[0].Detail != "最新输入" || rows[1].Detail != "4200" {
		t.Fatal("history order", len(rows), err)
	}
}
