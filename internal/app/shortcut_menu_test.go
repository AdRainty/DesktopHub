package app

import (
	"desktophub/internal/search"
	"encoding/json"
	"testing"
)

func TestPanelShortcutAllowlist(t *testing.T) {
	h := &Hub{}
	v := search.File(t.TempDir(), true, 0, 0)
	h.quick.catalog.Replace([]search.Item{v}, nil)
	id, _ := json.Marshal(v.ID)
	if _, err := h.dispatch("ShortcutMenu", []json.RawMessage{id}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"runas", "openwith", "arbitrary", "", "open & other"} {
		name, _ := json.Marshal(a)
		if _, err := h.dispatch("ShortcutAction", []json.RawMessage{id, name}); err == nil {
			t.Fatal("accepted unsupported action", a)
		}
	}
	if _, err := h.dispatch("ShortcutAction", []json.RawMessage{id, json.RawMessage(`"open"`), json.RawMessage(`"path"`)}); err == nil {
		t.Fatal("accepted extra parameters")
	}
	h.quick.catalog.Replace(nil, nil)
	if err := h.Binding().ShortcutAction(v.ID, "copy"); err == nil {
		t.Fatal("accepted removed item")
	}
	if _, err := h.Binding().ShortcutMenu(v.ID); err == nil {
		t.Fatal("menu for removed item")
	}
}
