//go:build windows && pluginintegration

package plugins

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/widget.js
var widgetChecks string

// Use the built EXE, not the test executable. All manifests, transient state
// and WebView2 profile data belong to the test. No installed copy is started.
func useRealHost(t *testing.T, m *Manager, probe bool) {
	t.Helper()
	exe, err := filepath.Abs("../../out/DesktopHub.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatal("run build.ps1 first", err)
	}
	m.launch = func(ctx context.Context, b Boot, commands <-chan string, emit func(Event)) (func() error, error) {
		if probe {
			id, _ := json.Marshal(b.ID)
			b.Page += "<script>" + widgetChecks + "\ncheckWidget(" + string(id) + ");</script>"
		}
		return runHost(ctx, exe, b, commands, emit)
	}
}

func awaitSaved(t *testing.T, m *Manager, id string, match func(string) bool) {
	t.Helper()
	var state string
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) {
		it := item(t, m, id)
		if it.Issue != "" || !it.Enabled {
			t.Fatalf("plugin failed: %+v", it)
		}
		if err := m.db.QueryRow("SELECT state FROM installed WHERE id=?", id).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(state, `"failed":`) {
			t.Fatal(state)
		}
		if it.Running && match(state) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no verified state for %s, last state %s", id, state)
}

func TestWidgetInteractions(t *testing.T) {
	m := openTest(t, t.TempDir())
	useRealHost(t, m, true)
	preview, err := m.Inspect("../../examples/weekday")
	if err != nil {
		t.Fatal(err)
	}
	act(t, m, "import", preview.Digest)
	for _, it := range m.List() {
		t.Run(it.ID, func(t *testing.T) {
			if it.Source == Builtin {
				act(t, m, "install", it.ID)
			}
			act(t, m, "enable", it.ID)
			defer func() {
				act(t, m, "disable", it.ID)
				m.wg.Wait()
				act(t, m, "remove", it.ID)
			}()
			awaitSaved(t, m, it.ID, func(s string) bool { return s == `{"checked":"`+it.ID+`"}` })
		})
	}
}

func TestWidgetRestore(t *testing.T) {
	dir, source := t.TempDir(), t.TempDir()
	m := openTest(t, dir)
	useRealHost(t, m, false)
	const id = "sample.restore"
	// Exercise JSON transport close to the byte cap, including script text.
	writePlugin(t, source, metadata(id, "1.0.0"), `<script>
if (!hub.state.data) {
  hub.save({data:"</scr"+"ipt><>&".repeat(4500)});
} else {
  hub.save({restored:hub.state.data === "</scr"+"ipt><>&".repeat(4500)});
}
</script>`)
	p, err := m.Inspect(source)
	if err != nil {
		t.Fatal(err)
	}
	act(t, m, "import", p.Digest)
	act(t, m, "enable", id)
	awaitSaved(t, m, id, func(s string) bool { return len(s) > 31000 })
	act(t, m, "show", id)
	m.Close()
	m = openTest(t, dir)
	useRealHost(t, m, false)
	m.Resume()
	awaitSaved(t, m, id, func(s string) bool { return s == `{"restored":true}` })
	var layout string
	var placement Placement
	if err := m.db.QueryRow("SELECT placement FROM installed WHERE id=?", id).Scan(&layout); err != nil || json.Unmarshal([]byte(layout), &placement) != nil || !placement.Set || placement.Opacity != 86 {
		t.Fatal("position missing", layout, err)
	}
	act(t, m, "disable", id)
	m.wg.Wait()
	act(t, m, "remove", id)
}

func TestWidgetIndependentPlacement(t *testing.T) {
	dir := t.TempDir()
	m := openTest(t, dir)
	useRealHost(t, m, false)
	const clock, note = "hub.clock", "hub.note"
	act(t, m, "install", clock)
	act(t, m, "install", note)
	act(t, m, "enable", clock)
	awaitSaved(t, m, clock, func(string) bool { return true })
	read := func(id string) Placement {
		t.Helper()
		var raw string
		var p Placement
		if err := m.db.QueryRow("SELECT placement FROM installed WHERE id=?", id).Scan(&raw); err != nil || json.Unmarshal([]byte(raw), &p) != nil || !p.Set {
			t.Fatal(id, err, raw)
		}
		return p
	}
	first := read(clock)
	m.Close()
	m = openTest(t, dir)
	useRealHost(t, m, false)
	m.Resume()
	act(t, m, "enable", note)
	awaitSaved(t, m, note, func(string) bool { return true })
	awaitSaved(t, m, clock, func(string) bool { return true })
	c, n := read(clock), read(note)
	t.Logf("clock %v, note %v", c, n)
	if first != c || (c.X < n.X+320 && c.X+316 > n.X && c.Y < n.Y+248 && c.Y+185 > n.Y) {
		t.Fatal("unexpected placement", first, c, n)
	}
}

func TestWidgetSaveConfirmation(t *testing.T) {
	dir, source := t.TempDir(), t.TempDir()
	const id = "sample.confirm"
	m := openTest(t, dir)
	useRealHost(t, m, false)
	writePlugin(t, source, metadata(id, "1.0.0"), `<script>
window.addEventListener("load", async () => {
  try {
    if (hub.state.committed) {
      await hub.saveAndWait({restored:true});
    } else {
      await hub.saveAndWait({phase:1});
      await hub.saveAndWait({phase:2});
      hub.save({committed:true});
    }
  } catch (e) {hub.save({failed:e.message})}
});
</script>`)
	p, err := m.Inspect(source)
	if err != nil {
		t.Fatal(err)
	}
	act(t, m, "import", p.Digest)
	act(t, m, "enable", id)
	awaitSaved(t, m, id, func(raw string) bool { return raw == `{"committed":true}` })
	m.Close()
	m = openTest(t, dir)
	useRealHost(t, m, false)
	m.Resume()
	awaitSaved(t, m, id, func(raw string) bool { return raw == `{"restored":true}` })
}

func TestWidgetResizedViewport(t *testing.T) {
	dir, source := t.TempDir(), t.TempDir()
	const id = "sample.size"
	m := openTest(t, dir)
	writePlugin(t, source, metadata(id, "1.0.0"), `<script>
window.addEventListener("load", () => {
  const observer = new ResizeObserver(() => {
    if (Math.abs(innerWidth-538)<=2 && Math.abs(innerHeight-328)<=2) {
      observer.disconnect()
      hub.save({fits:true})
    } else {
      hub.save({width:innerWidth,height:innerHeight})
    }
  })
  observer.observe(document.documentElement)
})
</script>`)
	p, err := m.Inspect(source)
	if err != nil {
		t.Fatal(err)
	}
	act(t, m, "import", p.Digest)
	layout, _ := json.Marshal(Placement{Set: true, X: 10, Y: 10, Width: 540, Height: 368, Opacity: 90})
	if _, err = m.db.Exec("UPDATE installed SET enabled=1,placement=? WHERE id=?", string(layout), id); err != nil {
		t.Fatal(err)
	}
	m.Close()
	m = openTest(t, dir)
	useRealHost(t, m, false)
	m.Resume()
	awaitSaved(t, m, id, func(raw string) bool { return raw == `{"fits":true}` })
}
