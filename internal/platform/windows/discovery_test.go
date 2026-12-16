package platform

import (
	"context"
	"desktophub/internal/search"
	"os"
	"testing"
)

func TestInventory(t *testing.T) {
	if os.Getenv("HUB_CHECK_INVENTORY") != "1" {
		t.Skip("explicit local inventory test")
	}
	v := Discover(context.Background())
	t.Logf("uninstall=%d paths=%d links=%d store=%d distinct=%d only=%d", v.Registered, v.Paths, v.Links, v.Store, len(v.Apps), v.Only)
	if v.Registered == 0 || v.Paths == 0 || v.Links == 0 {
		t.Fatal("missing source")
	}
}
func TestTargets(t *testing.T) {
	for _, raw := range []string{"file:///a", "javascript:alert(1)", "https://a:b@test", "https://a/\n", "https://a/\""} {
		if Validate(search.New("bad", raw, "网址", "")) == nil {
			t.Fatal(raw)
		}
	}
	if err := Validate(search.New("test", "https://example.org/a?b=c&d=e", "网址", "")); err != nil {
		t.Fatal(err)
	}
	if exePath(`C:\test\unins000.exe,0`) != "" || Local(`\\server\app.exe`) {
		t.Fatal("unsafe path")
	}
}
