package app

import (
	"testing"
	"time"
)

func TestDashboardBeforeServices(t *testing.T) {
	h, err := New(t.TempDir(), "test", true, true)
	if err != nil {
		t.Fatal(err)
	}
	h.prepareDashboard()
	// No database or WebView is required for the first panel state. Hold
	// the same locks that inventory and power setup can take on a slow PC.
	h.quick.mu.Lock()
	defer h.quick.mu.Unlock()
	h.powerMu.Lock()
	defer h.powerMu.Unlock()
	state := make(chan map[string]any, 1)
	go func() { state <- h.Binding().State() }()
	select {
	case s := <-state:
		if !s["loading"].(map[string]bool)["power"] || !s["quick"].(map[string]any)["scanning"].(bool) {
			t.Fatal("unfinished services were reported as ready")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("initial panel state waited for a background module")
	}
	items := h.quick.catalog.Search(t.Context(), "settings", 1)
	if len(items) != 1 || items[0].Kind != "命令" || items[0].Target != "settings" {
		t.Fatal("built-in commands unavailable during startup", items)
	}
	for _, method := range []string{"History", "Plugins", "Shortcuts"} {
		if _, err := h.dispatch(method, nil); err == nil {
			t.Errorf("%s accessed an uninitialized service", method)
		}
	}
	if err := h.Binding().Plan("skip", "", "", 0); err == nil {
		t.Fatal("plan changed before authorization was loaded")
	}
	h.loaded("shortcuts")
	if h.loadingFor("Shortcuts") || !h.loadingFor("Plugins") {
		t.Fatal("feature readiness should be independent")
	}
}
