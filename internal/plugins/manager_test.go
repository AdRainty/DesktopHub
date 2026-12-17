package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func openTest(t *testing.T, dir string) *Manager {
	t.Helper()
	m, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}
func act(t *testing.T, m *Manager, op, id string) {
	t.Helper()
	if err := m.Action(op, id); err != nil {
		t.Fatal(op, id, err)
	}
}
func item(t *testing.T, m *Manager, id string) Item {
	t.Helper()
	for _, it := range m.List() {
		if it.ID == id {
			return it
		}
	}
	t.Fatal("missing plugin", id)
	return Item{}
}

func TestBuiltinsOfflineAndNoCodeInCatalogue(t *testing.T) {
	m := openTest(t, t.TempDir())
	list := m.List()
	if len(list) != 6 {
		t.Fatalf("catalogue contains %d", len(list))
	}
	m.launch = func(context.Context, Boot, <-chan string, func(Event)) (func() error, error) {
		t.Fatal("install ran code")
		return nil, nil
	}
	for _, entry := range list {
		if entry.Source != Builtin || entry.Installed || !strings.HasPrefix(entry.ID, "hub.") {
			t.Fatal(entry)
		}
		act(t, m, "install", entry.ID)
		if it := item(t, m, entry.ID); !it.Installed || it.Enabled || it.Running {
			t.Fatal(it)
		}
		if m.Action("install", entry.ID) == nil {
			t.Fatal("duplicate install")
		}
		act(t, m, "remove", entry.ID)
		if item(t, m, entry.ID).Installed {
			t.Fatal("still installed")
		}
	}
	for _, op := range []string{"run", "install", "enable", "disable", "remove", "import", "show"} {
		if m.Action(op, "unknown") == nil {
			t.Fatal("accepted", op)
		}
	}
}

func TestReviewUpdateAndIdentity(t *testing.T) {
	m := openTest(t, t.TempDir())
	dir := t.TempDir()
	p := metadata("hub.clock", "99.1.1")
	writePlugin(t, dir, p, "<script>test()</script>")
	if _, err := m.Inspect(dir); err == nil {
		t.Fatal("builtin shadowed")
	}
	p.ID = "example.preview"
	p.Version = "1.2.0"
	writePlugin(t, dir, p, "<script>reviewed()</script>")
	preview, err := m.Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(preview)
	if strings.Contains(string(raw), "reviewed") {
		t.Fatal("script leaked into preview")
	}
	act(t, m, "discard", preview.Digest)
	if m.Action("import", preview.Digest) == nil {
		t.Fatal("reused discarded import")
	}
	preview, err = m.Inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	writePlugin(t, dir, p, "<script>swapped()</script>")
	if m.Action("import", "wrong") == nil {
		t.Fatal("installed different package")
	}
	act(t, m, "import", preview.Digest)
	var body string
	if err = m.db.QueryRow("SELECT page FROM installed WHERE id=?", p.ID).Scan(&body); err != nil || body != preview.Page {
		t.Fatal(body, err)
	}
	if _, err = m.Inspect(dir); err == nil {
		t.Fatal("changed the package under same version")
	}
	p.Version = "1.0.9"
	writePlugin(t, dir, p, "older")
	if _, err = m.Inspect(dir); err == nil {
		t.Fatal("downgrade accepted")
	}
	if _, err = m.db.Exec(`UPDATE installed SET state='{"count":42}',placement='{"X":123}' WHERE id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	p.Version = "1.10.1"
	writePlugin(t, dir, p, "newer")
	up, err := m.Inspect(dir)
	if err != nil || up.Previous != "1.2.0" {
		t.Fatal(err, up.Previous)
	}
	act(t, m, "import", up.Digest)
	got := item(t, m, p.ID)
	if got.Version != p.Version || got.Enabled || got.Source != Local {
		t.Fatal(got)
	}
	var state, placement string
	if err = m.db.QueryRow("SELECT state,placement FROM installed WHERE id=?", p.ID).Scan(&state, &placement); err != nil || state != `{"count":42}` || placement != `{"X":123}` {
		t.Fatal(state, placement, err)
	}
	act(t, m, "remove", p.ID)
	if len(m.List()) != 6 {
		t.Fatal("local package survived uninstall")
	}
}

type fakeWindow struct {
	boot  Boot
	emit  func(Event)
	done  chan error
	shown chan bool
}

func fake(m *Manager) *fakeWindow {
	w := &fakeWindow{done: make(chan error, 1), shown: make(chan bool, 1)}
	m.launch = func(ctx context.Context, b Boot, cmd <-chan string, emit func(Event)) (func() error, error) {
		w.boot = b
		w.emit = emit
		return func() error {
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case err := <-w.done:
					return err
				case action := <-cmd:
					if action == "show" {
						w.shown <- true
					} else {
						return nil
					}
				}
			}
		}, nil
	}
	return w
}

func TestLifecyclePersistenceAndIsolation(t *testing.T) {
	dir := t.TempDir()
	m := openTest(t, dir)
	w := fake(m)
	const id = "hub.note"
	act(t, m, "install", id)
	act(t, m, "install", "hub.text")
	act(t, m, "enable", id)
	if w.boot.Restore || w.boot.Page == "" || string(w.boot.State) != "{}" {
		t.Fatal("bad boot")
	}
	for _, op := range []string{"show", "enable", "remove"} {
		if m.Action(op, id) == nil {
			t.Fatal("invalid transition", op)
		}
	}
	w.emit(Event{Type: "ready"})
	if !item(t, m, id).Running {
		t.Fatal("not running")
	}
	act(t, m, "show", id)
	select {
	case <-w.shown:
	case <-time.After(time.Second):
		t.Fatal("not shown")
	}
	v := Placement{Set: true, X: -1940, Y: 55, Opacity: 77, Width: 534, Height: 302}
	w.emit(Event{Type: "placement", Placement: v})
	w.emit(Event{Type: "placement", Placement: Placement{Set: true, Opacity: 101}})
	w.emit(Event{Type: "placement", Placement: Placement{Set: true, Opacity: 90, Width: 536, Height: -1}})
	occupied, err := m.occupied("hub.text")
	if err != nil || len(occupied) != 1 || occupied[0] != v {
		t.Fatal("lost resized footprint", occupied, err)
	}
	if w, h := (Placement{Width: 99999999}).Size(280, 182); w != 280 || h != 182 {
		t.Fatal("invalid layout did not fall back to manifest")
	}
	const data = `{"text":"本机便签"}`
	w.emit(Event{Type: "state", State: json.RawMessage(data)})
	for _, invalid := range []string{"", "not json", `"` + strings.Repeat("X", MaxState) + `"`} {
		w.emit(Event{Type: "state", State: json.RawMessage(invalid)})
	}
	m.Close()
	m = openTest(t, dir)
	w = fake(m)
	m.Resume()
	if !w.boot.Restore || w.boot.ID != id || w.boot.Placement != v || string(w.boot.State) != data {
		t.Fatal("state did not survive restart")
	}
	var other string
	if err := m.db.QueryRow("SELECT state FROM installed WHERE id='hub.text'").Scan(&other); err != nil || other != "{}" {
		t.Fatal(other, err)
	}
	w.emit(Event{Type: "ready"})
	act(t, m, "disable", id)
	m.wg.Wait()
	w.emit(Event{Type: "state", State: json.RawMessage(`"late"`)})
	if it := item(t, m, id); it.Enabled || it.Running || it.Stopping {
		t.Fatal(it)
	}
	act(t, m, "enable", id)
	if string(w.boot.State) != data {
		t.Fatal("accepted stale state")
	}
	w.emit(Event{Type: "ready"})
	w.done <- nil
	m.wg.Wait()
	if it := item(t, m, id); it.Enabled || it.Issue != "" {
		t.Fatal(it)
	}
	act(t, m, "remove", id)
	act(t, m, "install", id)
	act(t, m, "enable", id)
	if string(w.boot.State) != "{}" {
		t.Fatal("uninstall retained plugin data")
	}
	w.done <- errors.New("crash")
	m.wg.Wait()
	if it := item(t, m, id); it.Enabled || it.Issue == "" {
		t.Fatal("crash loop", it)
	}
	m.Close()
	m = openTest(t, dir)
	w = fake(m)
	m.Resume()
	if w.boot.ID != "" {
		t.Fatal("crashed plugin restarted")
	}
}

func TestCorruptSnapshotCannotStart(t *testing.T) {
	m := openTest(t, t.TempDir())
	id := "hub.clock"
	act(t, m, "install", id)
	if _, err := m.db.Exec("UPDATE installed SET page='changed' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	w := fake(m)
	if m.Action("enable", id) == nil || w.boot.ID != "" {
		t.Fatal("launched modified code")
	}
}

func TestBuiltinUpdateRequiresStopAndConsent(t *testing.T) {
	m := openTest(t, t.TempDir())
	const id = "hub.clock"
	act(t, m, "install", id)
	prev := item(t, m, id)
	w := fake(m)
	act(t, m, "enable", id)
	w.emit(Event{Type: "ready"})
	w.emit(Event{Type: "state", State: json.RawMessage(`{"twelve":true}`)})
	v := prev.Manifest
	v.Version = "1.10.0"
	meta, _ := json.Marshal(v)
	updated, err := parse(meta, []byte("updated clock"))
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.builtin[id] = updated
	m.mu.Unlock()
	if m.Action("install", id) == nil {
		t.Fatal("updated running clock")
	}
	if it := item(t, m, id); it.Update != v.Version || it.Version != prev.Version {
		t.Fatal(it)
	}
	act(t, m, "disable", id)
	m.wg.Wait()
	act(t, m, "enable", id)
	if w.boot.Page == updated.Page {
		t.Fatal("applied update without consent")
	}
	act(t, m, "disable", id)
	m.wg.Wait()
	act(t, m, "install", id)
	if it := item(t, m, id); it.Update != "" || it.Version != v.Version || it.Enabled {
		t.Fatal(it)
	}
	act(t, m, "enable", id)
	if w.boot.Page != updated.Page || string(w.boot.State) != `{"twelve":true}` {
		t.Fatal("lost settings on update")
	}
}

func TestStartupFailureAndReentrantNotification(t *testing.T) {
	m := openTest(t, t.TempDir())
	const id = "hub.note"
	act(t, m, "install", id)
	m.launch = func(context.Context, Boot, <-chan string, func(Event)) (func() error, error) {
		return nil, errors.New("cannot create process")
	}
	if m.Action("enable", id) == nil {
		t.Fatal("launch error ignored")
	}
	if it := item(t, m, id); it.Enabled || it.Issue == "" {
		t.Fatal(it)
	}
	w := fake(m)
	m.changed = func() { _ = m.List() }
	act(t, m, "enable", id)
	w.emit(Event{Type: "ready"})
	if it := item(t, m, id); !it.Running || it.Issue != "" {
		t.Fatal(it)
	}
	w.emit(Event{Type: "error"})
	if item(t, m, id).Issue == "" {
		t.Fatal("script failure missing")
	}
}

func TestStateReceiptFollowsCommit(t *testing.T) {
	m := openTest(t, t.TempDir())
	const id = "hub.note"
	act(t, m, "install", id)
	s := &session{commands: make(chan string, 4), ready: true}
	m.active[id] = s
	defer delete(m.active, id)
	write := func(source *session, request uint32, raw, wantReceipt, wantState string) {
		t.Helper()
		m.event(id, source, Event{Type: "state", Request: request, State: json.RawMessage(raw)})
		var got string
		select {
		case got = <-s.commands:
		default:
		}
		if got != wantReceipt {
			t.Fatalf("receipt %q, want %q", got, wantReceipt)
		}
		var state string
		if err := m.db.QueryRow("SELECT state FROM installed WHERE id=?", id).Scan(&state); err != nil || state != wantState {
			t.Fatalf("state %q after %q: %v", state, got, err)
		}
	}
	write(s, 0, "1", "", "1")
	write(s, 1, "2", "saved:1", "2")
	write(&session{}, 2, "3", "", "2")
	if _, err := m.db.Exec("CREATE TEMP TRIGGER deny_write BEFORE UPDATE OF state ON installed BEGIN SELECT RAISE(ABORT,'offline'); END"); err != nil {
		t.Fatal(err)
	}
	write(s, 3, "3", "rejected:3", "2")
	if item(t, m, id).Issue == "" {
		t.Fatal("missing write failure")
	}
	if _, err := m.db.Exec("DROP TRIGGER deny_write"); err != nil {
		t.Fatal(err)
	}
	write(s, 4, "4", "saved:4", "4")
	if item(t, m, id).Issue != "" {
		t.Fatal("stale write failure")
	}
	write(s, 5, "{", "rejected:5", "4")
	write(s, 6, strings.Repeat(" ", MaxState)+"0", "rejected:6", "4")
}
