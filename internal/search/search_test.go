package search

import (
	"context"
	"testing"
)

func TestRanking(t *testing.T) {
	v := New("计算器", "calc.exe", "应用", "测试")
	w := New("计算机", "pc", "应用", "测试")
	w.Pinned = true
	c := Catalog{}
	c.Replace([]Item{v, w}, map[string]Usage{})
	for _, q := range []string{"jisuanqi", "jsq", "算器", "计器", "calc"} {
		r := c.Search(context.Background(), q, 10)
		if len(r) != 1 || r[0].ID != v.ID {
			t.Fatal(q, r)
		}
	}
	if c.Search(context.Background(), "计算", 2)[0].ID != w.ID {
		t.Fatal("pin")
	}
	if c.Search(context.Background(), "shutdown 21:30", 2)[0].Target != "shutdown 21:30" {
		t.Fatal("command")
	}
}
func TestSystemCommands(t *testing.T) {
	c := Catalog{}
	c.Replace(Commands(), map[string]Usage{})
	for query, command := range map[string]string{
		"截图": "snip", "jietu": "snip", "snip": "snip", "record": "record", "录屏": "record", "luping": "record",
		"插件市场": "plugins", "chajian": "plugins", "plugins": "plugins", "widget": "plugins",
	} {
		got := c.Search(context.Background(), query, 1)
		if len(got) != 1 || got[0].Target != command {
			t.Fatalf("%s -> %v", query, got)
		}
	}
}
