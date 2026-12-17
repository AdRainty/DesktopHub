package plugins

import (
	"context"
	"desktophub/internal/connection"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const connectedManifest = `{"apiVersion":2,"id":"example.connected","name":"Test","version":"1.0.0","author":"test","description":"Connection test","category":"test","width":400,"height":405,"connection":{"tokenHeader":"x-example-token","routes":[{"name":"search","channel":"api","method":"GET","path":"/search/{id}"}]}}`

func TestConnectionIsolation(t *testing.T) {
	dir := t.TempDir()
	m := openTest(t, dir)
	source := t.TempDir()
	var manifest Manifest
	if json.Unmarshal([]byte(connectedManifest), &manifest) != nil {
		t.Fatal("bad test manifest")
	}
	writePlugin(t, source, manifest, "<h1>approved</h1>")
	p, err := m.Inspect(source)
	if err != nil {
		t.Fatal(err)
	}
	if p.Connection == nil || len(p.Connection.Routes) != 1 {
		t.Fatal("missing permissions")
	}
	act(t, m, "import", p.Digest)
	m.SetTheme("dark")
	w := fake(m)
	act(t, m, "enable", p.ID)
	root := filepath.Join(dir, connection.Directory(p.ID))
	if w.boot.Profile != root || w.boot.Connection == nil || w.boot.Digest != p.Digest || w.boot.Page != p.Page || w.boot.Theme != "dark" {
		t.Fatal("invalid service boot")
	}
	w.emit(Event{Type: "ready"})
	w.emit(Event{Type: "state", State: json.RawMessage(`{"sensitive":true}`)})
	var state string
	if err := m.db.QueryRow("SELECT state FROM installed WHERE id=?", p.ID).Scan(&state); err != nil || state != "{}" {
		t.Fatal("connected widget stored public data")
	}
	if err := os.MkdirAll(filepath.Join(root, "Sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{connection.SnapshotFile, "other"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	act(t, m, "disable", p.ID)
	m.wg.Wait()
	if _, err := os.Stat(filepath.Join(root, connection.SnapshotFile)); err != nil {
		t.Fatal("disable lost config")
	}
	writePlugin(t, source, metadata(p.ID, "2.0.0"), "offline")
	if _, err := m.Inspect(source); err == nil {
		t.Fatal("silent downgrade")
	}
	act(t, m, "remove", p.ID)
	for _, name := range []string{connection.SnapshotFile, "Sessions"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal("connection retained")
		}
	}
	if _, err := os.Stat(filepath.Join(root, "other")); err != nil {
		t.Fatal("unrelated file removed")
	}
}
func TestConnectionManifest(t *testing.T) {
	for _, pair := range [][2]string{{"example.connected", "hub.retired"}, {`"apiVersion":2`, `"apiVersion":1`}, {"x-example-token", "Cookie"}, {"/search/{id}", "//outside.test"}, {"GET", "DELETE"}, {`"path":`, `"unknown":`}} {
		if _, err := parse([]byte(strings.Replace(connectedManifest, pair[0], pair[1], 1)), []byte("plugin")); err == nil {
			t.Fatalf("accepted %s", pair[1])
		}
	}
}
func TestRetiredBuiltinDoesNotRun(t *testing.T) {
	dir := t.TempDir()
	m := openTest(t, dir)
	raw, _ := json.Marshal(metadata("hub.retired", "1.0.1"))
	legacy, err := parse(raw, []byte("legacy"))
	if err != nil {
		t.Fatal(err)
	}
	if err = m.install(legacy, Builtin); err != nil {
		t.Fatal(err)
	}
	if _, err = m.db.Exec("UPDATE installed SET enabled=1 WHERE id=?", legacy.ID); err != nil {
		t.Fatal(err)
	}
	m.Close()
	m = openTest(t, dir)
	w := fake(m)
	m.Resume()
	if w.boot.ID != "" || len(m.List()) != len(m.builtin) {
		t.Fatal("retired built-in restored")
	}
}
func TestLivePluginTheme(t *testing.T) {
	m := openTest(t, t.TempDir())
	received := make(chan string, 8)
	m.launch = func(ctx context.Context, b Boot, cmd <-chan string, emit func(Event)) (func() error, error) {
		if b.Theme != "light" {
			t.Fatal("initial theme")
		}
		return func() error {
			for {
				select {
				case <-ctx.Done():
					return nil
				case v := <-cmd:
					if v == "close" {
						return nil
					}
					received <- v
				}
			}
		}, nil
	}
	m.SetTheme("light")
	act(t, m, "install", "hub.note")
	act(t, m, "enable", "hub.note")
	for _, theme := range []string{"dark", "system", "light"} {
		m.SetTheme(theme)
		select {
		case v := <-received:
			if v != "theme:"+theme {
				t.Fatal(v)
			}
		case <-time.After(time.Second):
			t.Fatal("missing live theme")
		}
	}
}
