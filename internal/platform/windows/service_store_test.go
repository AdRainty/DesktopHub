package platform

import (
	"bytes"
	"desktophub/internal/connection"
	"desktophub/internal/plugins"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServiceDPAPI(t *testing.T) {
	s := serviceStore{t.TempDir()}
	d := connection.Data{Config: connection.Settings{Account: "private-test-user", Remember: true}, Token: "token-placeholder-test"}
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	sealed, err := os.ReadFile(s.path())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(d.Token)) || bytes.Contains(sealed, []byte(d.Config.Account)) {
		t.Fatal("plaintext on disk")
	}
	if got, err := s.Load(); err != nil || got.Token != d.Token || got.Config.Account != d.Config.Account {
		t.Fatal("DPAPI round trip")
	}
	d.Config.Remember = false
	if err = s.Save(d); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(); err != nil || got.Token != "" {
		t.Fatal("non-persistent token saved")
	}
	sealed[len(sealed)-1] ^= 1
	if err = os.WriteFile(s.path(), sealed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("tampering not rejected")
	}
}

func TestServiceUntrustedBoot(t *testing.T) {
	id := "sample.test"
	root := filepath.Join(t.TempDir(), connection.Directory(id))
	policy := &connection.Policy{TokenHeader: "x-personal-token", Routes: []connection.Route{{Name: "query", Channel: "api", Method: "GET", Path: "/items"}}}
	for _, variant := range []plugins.Boot{
		{ID: id, Profile: root, Page: "bad"},
		{ID: id, Connection: policy, Profile: "../relative", Page: "bad"},
		{ID: "other.test", Connection: policy, Profile: root, Page: "bad"},
		{ID: id, Connection: policy, Profile: root, Page: ""},
	} {
		variant.Digest = strings.Repeat("a", 64)
		p := pluginWindow{boot: variant}
		if p.openService() == nil || p.link != nil {
			t.Fatal("service accepted untrusted boot")
		}
	}
}

func TestServiceProfileBoundaries(t *testing.T) {
	dir := t.TempDir()
	b := serviceBrowser{root: dir}
	const active = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	const old = "BCDEFGHIJKLMNOPQRSTUVWXYZA"
	for _, name := range []string{active, old, "other"} {
		if err := os.MkdirAll(filepath.Join(dir, "Sessions", name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	b.removeRetiredProfiles(active)
	if _, err := os.Stat(filepath.Join(dir, "Sessions", old)); !os.IsNotExist(err) {
		t.Fatal("retired profile not cleaned")
	}
	for _, name := range []string{active, "other"} {
		if _, err := os.Stat(filepath.Join(dir, "Sessions", name)); err != nil {
			t.Fatal("removed active or unrelated profile")
		}
	}
}
