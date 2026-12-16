package platform

import "testing"

func TestHotkey(t *testing.T) {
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
