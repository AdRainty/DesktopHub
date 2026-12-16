package app

import (
	"desktophub/internal/config"
	"desktophub/internal/search"
	"desktophub/internal/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMissingConfigRevokesStaleConsent(t *testing.T) {
	root := t.TempDir()
	d, e := storage.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = d.Exec("INSERT INTO state VALUES('authorized','yes')"); e != nil {
		t.Fatal(e)
	}
	d.Close()
	h, e := New(root, "test", false, true)
	if e != nil {
		t.Fatal(e)
	}
	defer h.db.Close()
	if h.planner.State(time.Now()).Authorized {
		t.Fatal("stale consent")
	}
}
func TestTransferRoundTrip(t *testing.T) {
	root := t.TempDir()
	h, e := New(root, "test", true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer h.db.Close()
	api := h.Binding()
	h.quick.custom = []search.Item{}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := api.Transfer("settings", path); err != nil {
		t.Fatal(err)
	}
	if v, err := config.Read(path); err != nil || !v.Schedule.Enabled {
		t.Fatal(v, err)
	}
	if err := api.Transfer("backup", path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "authorized") {
		t.Fatal("exported permission")
	}
	if _, err := parseBackup(raw); err != nil {
		t.Fatal(err)
	}
	if err := api.Transfer("backup", h.path); err == nil {
		t.Fatal("overwrote live data")
	}
}
