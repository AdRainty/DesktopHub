package platform

import "testing"

func TestHotkey(t *testing.T) {
	if CheckDistinctKeys("Alt+Space", " Shift + Ctrl + s ", "Ctrl+Shift+S") == nil {
		t.Fatal("equivalent shortcut accepted")
	}
	if err := CheckDistinctKeys("Alt+Space", "", ""); err != nil {
		t.Fatal("disabled", err)
	}
	for _, v := range []string{"Alt+Space", "Ctrl+Alt+K", "Shift+F1"} {
		if _, _, e := parseKey(v); e != nil {
			t.Fatal(e)
		}
	}
	for _, v := range []string{"Alt+Alt+X", "X", "Win+F12", "Alt+"} {
		if _, _, e := parseKey(v); e == nil {
			t.Fatal(v)
		}
	}
}
